package database

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestKafkaV3ComputedCreate(t *testing.T) {
	t.Parallel()
	r := kafkaTestResource(t, func(w http.ResponseWriter, req *http.Request) bool {
		if req.Method != http.MethodPost {
			return false
		}
		var body map[string]any
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if len(body) != 5 || body["plan"] != "business-4" {
			t.Errorf("computed create request changed: %v", body)
		}
		for _, field := range []string{"kafka-connect-enabled", "kafka-rest-enabled", "schema-registry-enabled", "termination-protection"} {
			if body[field] != false {
				t.Errorf("existing computed boolean default changed for %s: %v", field, body)
			}
		}
		fmt.Fprint(w, `{"state":"success"}`)
		return true
	})
	data := kafkaTestModel(t)
	data.TerminationProtection = types.BoolUnknown()
	data.Kafka = &ResourceKafkaModel{
		Version: types.StringUnknown(), IpFilter: types.SetUnknown(types.StringType),
		EnableCertAuth: types.BoolUnknown(), EnableSASLAuth: types.BoolUnknown(), EnableKafkaConnect: types.BoolUnknown(),
		EnableKafkaREST: types.BoolUnknown(), EnableSchemaRegistry: types.BoolUnknown(),
		Settings: types.StringUnknown(), ConnectSettings: types.StringUnknown(), RestSettings: types.StringUnknown(), SchemaRegistrySettings: types.StringUnknown(),
	}
	var diagnostics diag.Diagnostics
	r.createKafka(t.Context(), &data, &diagnostics)
	if diagnostics.HasError() {
		t.Fatal(diagnostics)
	}
	expected := kafkaTestModel(t)
	if data.Kafka.Version.ValueString() != "4.2" || data.Kafka.IpFilter.IsNull() || len(data.Kafka.IpFilter.Elements()) != 0 || data.TerminationProtection.ValueBool() {
		t.Fatalf("computed create values incorrect: %+v", data)
	}
	if !data.Kafka.Settings.Equal(expected.Kafka.Settings) || !data.Kafka.ConnectSettings.Equal(expected.Kafka.ConnectSettings) ||
		!data.Kafka.RestSettings.Equal(expected.Kafka.RestSettings) || !data.Kafka.SchemaRegistrySettings.Equal(expected.Kafka.SchemaRegistrySettings) {
		t.Errorf("computed settings lost zero or false values: %+v", data.Kafka)
	}
}

func TestKafkaV3ReadErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
		status     int
		clear      bool
	}{
		{name: "gone", status: http.StatusNotFound, body: `{"message":"not found"}`, clear: true},
		{name: "permission denied", status: http.StatusForbidden, body: `{"message":"permission denied"}`},
		{name: "unavailable", status: http.StatusServiceUnavailable, body: `{"message":"unavailable"}`},
		{name: "null response", status: http.StatusOK, body: `null`},
		{name: "invalid response", status: http.StatusOK, body: `{`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := kafkaTestResource(t, func(w http.ResponseWriter, req *http.Request) bool {
				if req.URL.Path != "/v2/dbaas-kafka/repro" {
					return false
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
				return true
			})
			data := kafkaTestModel(t)
			var diagnostics diag.Diagnostics
			if clear := r.readKafka(t.Context(), &data, &diagnostics); clear != tc.clear || diagnostics.HasError() == tc.clear {
				t.Errorf("clear=%v diagnostics=%v", clear, diagnostics)
			}
		})
	}
}

func TestKafkaV3RejectsInvalidSettings(t *testing.T) {
	t.Parallel()
	for _, settings := range []string{`{`, `{"auto_create_topics_enable":"not a boolean"}`, `{"group_initial_rebalance_delay_ms":-1}`} {
		t.Run(settings, func(t *testing.T) {
			var writes atomic.Int32
			r := kafkaTestResource(t, func(_ http.ResponseWriter, req *http.Request) bool {
				if req.Method == http.MethodPost || req.Method == http.MethodPut {
					writes.Add(1)
				}
				return false
			})
			data := kafkaTestModel(t)
			data.Kafka.Settings = types.StringValue(settings)
			var diagnostics diag.Diagnostics
			r.createKafka(t.Context(), &data, &diagnostics)
			if !diagnostics.HasError() || writes.Load() != 0 {
				t.Errorf("invalid settings reached create: writes=%d, diagnostics=%v", writes.Load(), diagnostics)
			}
			prior := kafkaTestModel(t)
			diagnostics = nil
			r.updateKafka(t.Context(), &prior, &data, &diagnostics)
			if !diagnostics.HasError() || writes.Load() != 0 {
				t.Errorf("invalid settings reached update: writes=%d, diagnostics=%v", writes.Load(), diagnostics)
			}
		})
	}
}

func TestKafkaV3DeleteFailure(t *testing.T) {
	t.Parallel()
	r := kafkaTestResource(t, func(w http.ResponseWriter, req *http.Request) bool {
		if req.Method != http.MethodDelete {
			return false
		}
		fmt.Fprint(w, `{"state":"failure","message":"delete rejected"}`)
		return true
	})
	state := kafkaTestState(t, r, kafkaTestModel(t))
	response := resource.DeleteResponse{State: state}
	r.Delete(t.Context(), resource.DeleteRequest{State: state}, &response)
	if !response.Diagnostics.HasError() || !strings.Contains(fmt.Sprint(response.Diagnostics), "delete rejected") {
		t.Errorf("delete failure lost: %v", response.Diagnostics)
	}
}

func TestKafkaV3CreateFailures(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, route, body, wantError string
		status                       int
	}{
		{name: "operation fails", route: "POST /v2/dbaas-kafka/repro", body: `{"state":"failure","message":"create rejected"}`, wantError: "create rejected"},
		{name: "service powered off", route: "GET /v2/dbaas-kafka/repro", body: `{"state":"poweroff"}`, wantError: "poweroff"},
		{name: "schema unavailable", route: "GET /v2/dbaas-settings-kafka", status: http.StatusForbidden, body: `{"message":"schema denied"}`, wantError: "schema denied"},
		{name: "CA unavailable", route: "GET /v2/dbaas-ca-certificate", status: http.StatusForbidden, body: `{"message":"CA denied"}`, wantError: "CA denied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := kafkaTestResource(t, func(w http.ResponseWriter, req *http.Request) bool {
				if req.Method+" "+req.URL.Path != tc.route {
					return false
				}
				if tc.status != 0 {
					w.WriteHeader(tc.status)
				}
				fmt.Fprint(w, tc.body)
				return true
			})
			data := kafkaTestModel(t)
			var diagnostics diag.Diagnostics
			r.createKafka(t.Context(), &data, &diagnostics)
			if !diagnostics.HasError() || !strings.Contains(fmt.Sprint(diagnostics), tc.wantError) {
				t.Errorf("create failure lost: %v", diagnostics)
			}
		})
	}
}
