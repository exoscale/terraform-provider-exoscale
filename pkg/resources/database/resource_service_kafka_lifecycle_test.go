package database

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestKafkaV3Lifecycle(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var writes []map[string]any
	var reads, deletes int
	var service map[string]any
	if err := json.Unmarshal([]byte(kafkaTestService), &service); err != nil {
		t.Fatal(err)
	}
	r := kafkaTestResource(t, func(w http.ResponseWriter, req *http.Request) bool {
		if req.URL.Path != "/v2/dbaas-kafka/repro" && (req.Method != http.MethodDelete || req.URL.Path != "/v2/dbaas-service/repro") {
			return false
		}
		mu.Lock()
		defer mu.Unlock()
		switch req.Method {
		case http.MethodPost, http.MethodPut:
			var body map[string]any
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			writes = append(writes, body)
			maps.Copy(service, body)
			service["version"] = body["version"].(string) + ".1"
			fmt.Fprint(w, `{"state":"success"}`)
		case http.MethodGet:
			reads++
			response := maps.Clone(service)
			if reads == 1 {
				response["state"] = "rebuilding"
			}
			if err := json.NewEncoder(w).Encode(response); err != nil {
				t.Error(err)
			}
		case http.MethodDelete:
			if req.URL.Path != "/v2/dbaas-service/repro" {
				t.Errorf("delete endpoint changed: %s", req.URL.Path)
			}
			deletes++
			fmt.Fprint(w, `{"state":"success"}`)
		default:
			t.Errorf("unexpected method: %s", req.Method)
		}
		return true
	})
	data := kafkaTestModel(t)
	var diagnostics diag.Diagnostics
	r.createKafka(t.Context(), &data, &diagnostics)
	if diagnostics.HasError() {
		t.Fatal(diagnostics)
	}
	if data.CA.ValueString() != "test-ca" || data.Nodes.ValueInt64() != 3 || strings.Contains(data.URI.ValueString(), "@") {
		t.Fatalf("incorrect created state: CA=%s nodes=%s uri=%s", data.CA, data.Nodes, data.URI)
	}
	mu.Lock()
	if reads != 2 {
		t.Errorf("create returned before running: %d service reads", reads)
	}
	mu.Unlock()
	plan := data
	kafka := *data.Kafka
	plan.Kafka = &kafka
	plan.TerminationProtection = types.BoolValue(false)
	plan.Kafka.Version = types.StringValue("4.3")
	plan.Kafka.EnableCertAuth, plan.Kafka.EnableSASLAuth = types.BoolValue(false), types.BoolValue(true)
	plan.Kafka.EnableKafkaConnect, plan.Kafka.EnableKafkaREST, plan.Kafka.EnableSchemaRegistry = types.BoolValue(false), types.BoolValue(false), types.BoolValue(false)
	plan.Kafka.IpFilter = types.SetValueMust(types.StringType, nil)
	plan.Kafka.Settings = types.StringValue(`{"auto_create_topics_enable":false,"group_initial_rebalance_delay_ms":0,"new_setting":0}`)
	plan.Kafka.ConnectSettings = types.StringValue(`{"new_setting":0,"producer_linger_ms":0}`)
	plan.Kafka.RestSettings = types.StringValue(`{"consumer_enable_auto_commit":false,"new_setting":0,"producer_linger_ms":0}`)
	plan.Kafka.SchemaRegistrySettings = types.StringValue(`{"leader_eligibility":false,"new_setting":0}`)
	r.updateKafka(t.Context(), &data, &plan, &diagnostics)
	if diagnostics.HasError() || data.Kafka.Version.ValueString() != "4.3" {
		t.Fatalf("upgrade failed: %v, version %s", diagnostics, data.Kafka.Version)
	}
	imported := ServiceResourceModel{Id: data.Id, Name: data.Name, Zone: data.Zone}
	if clear := r.readKafka(t.Context(), &imported, &diagnostics); clear || diagnostics.HasError() {
		t.Fatalf("refresh failed: clear=%v, diagnostics=%v", clear, diagnostics)
	}
	if imported.Plan != data.Plan || imported.Kafka.Version.ValueString() != "4.3" || !imported.Kafka.IpFilter.Equal(plan.Kafka.IpFilter) {
		t.Fatalf("import refresh lost identity, version or empty filter: %+v", imported.Kafka)
	}
	for name, pair := range map[string][2]types.String{
		"Kafka": {imported.Kafka.Settings, plan.Kafka.Settings}, "Connect": {imported.Kafka.ConnectSettings, plan.Kafka.ConnectSettings},
		"REST": {imported.Kafka.RestSettings, plan.Kafka.RestSettings}, "Registry": {imported.Kafka.SchemaRegistrySettings, plan.Kafka.SchemaRegistrySettings},
	} {
		if !pair[0].Equal(pair[1]) {
			t.Errorf("%s settings changed on refresh: got %s, want %s", name, pair[0], pair[1])
		}
	}
	state := kafkaTestState(t, r, data)
	deleted := resource.DeleteResponse{State: state}
	r.Delete(t.Context(), resource.DeleteRequest{State: state}, &deleted)
	if deleted.Diagnostics.HasError() {
		t.Fatal(deleted.Diagnostics)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(writes) != 2 || deletes != 1 {
		t.Fatalf("unexpected mutations: writes=%d deletes=%d", len(writes), deletes)
	}
	for _, body := range writes {
		if body["kafka-settings"].(map[string]any)["group_initial_rebalance_delay_ms"] != float64(0) ||
			body["kafka-connect-settings"].(map[string]any)["producer_linger_ms"] != float64(0) ||
			body["kafka-rest-settings"].(map[string]any)["producer_linger_ms"] != float64(0) ||
			body["schema-registry-settings"].(map[string]any)["leader_eligibility"] != false {
			t.Errorf("zero or false setting lost in request: %v", body)
		}
	}
	updated := writes[1]
	for _, field := range []string{"kafka-connect-enabled", "kafka-rest-enabled", "schema-registry-enabled", "termination-protection"} {
		if updated[field] != false {
			t.Errorf("explicit false missing for %s: %v", field, updated)
		}
	}
	if ips, ok := updated["ip-filter"].([]any); !ok || ips == nil || len(ips) != 0 {
		t.Errorf("empty filter was not sent as []: %v", updated["ip-filter"])
	}
	if updated["authentication-methods"].(map[string]any)["certificate"] != false {
		t.Error("certificate authentication was not disabled")
	}
}
