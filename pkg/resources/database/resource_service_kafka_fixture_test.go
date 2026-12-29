package database

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	v3 "github.com/exoscale/egoscale/v3"
	"github.com/exoscale/egoscale/v3/credentials"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

const kafkaTestService = `{
	"name":"repro","plan":"business-4","state":"running","version":"4.2.1",
	"created-at":"2026-12-29T00:00:00Z","updated-at":"2026-12-29T00:00:00Z",
	"disk-size":100,"node-cpu-count":2,"node-memory":4096,"node-count":3,
	"uri":"kafka://user:password@broker.example.net:9092","termination-protection":false,
	"ip-filter":[],"authentication-methods":{"certificate":false,"sasl":false},
	"kafka-connect-enabled":false,"kafka-rest-enabled":false,"schema-registry-enabled":false,
	"kafka-settings":{"auto_create_topics_enable":false,"group_initial_rebalance_delay_ms":0},
	"kafka-connect-settings":{"producer_linger_ms":0},
	"kafka-rest-settings":{"consumer_enable_auto_commit":false,"producer_linger_ms":0},
	"schema-registry-settings":{"leader_eligibility":false}
}`

const kafkaTestSchema = `{"settings":{
	"kafka":{"type":"object","properties":{"auto_create_topics_enable":{"type":"boolean"},"group_initial_rebalance_delay_ms":{"type":"integer","minimum":0}},"additionalProperties":true},
	"kafka-connect":{"type":"object","properties":{"producer_linger_ms":{"type":"integer","minimum":0}},"additionalProperties":true},
	"kafka-rest":{"type":"object","properties":{"consumer_enable_auto_commit":{"type":"boolean"},"producer_linger_ms":{"type":"integer","minimum":0}},"additionalProperties":true},
	"schema-registry":{"type":"object","properties":{"leader_eligibility":{"type":"boolean"}},"additionalProperties":true}
}}`

func kafkaTestResource(t *testing.T, handle func(http.ResponseWriter, *http.Request) bool) *ServiceResource {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if !strings.HasPrefix(r.Header.Get("Authorization"), "EXO2-HMAC-SHA256 credential=EXOtest,") {
			t.Error("request missing configured credentials")
		}
		if handle != nil && handle(w, r) {
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /v2/zone":
			fmt.Fprintf(w, `{"zones":[{"name":"bg-sof-1","api-endpoint":%q}]}`, server.URL+"/v2")
		case "GET /v2/dbaas-settings-kafka":
			fmt.Fprint(w, kafkaTestSchema)
		case "GET /v2/dbaas-ca-certificate":
			fmt.Fprint(w, `{"certificate":"test-ca"}`)
		case "GET /v2/dbaas-kafka/repro":
			fmt.Fprint(w, kafkaTestService)
		case "POST /v2/dbaas-kafka/repro", "PUT /v2/dbaas-kafka/repro", "DELETE /v2/dbaas-service/repro":
			fmt.Fprint(w, `{"state":"success"}`)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(server.Close)
	client, err := v3.NewClient(credentials.NewStaticCredentials("EXOtest", "test-secret"),
		v3.ClientOptWithEndpoint(v3.Endpoint(server.URL+"/v2")), v3.ClientOptWithHTTPClient(server.Client()))
	if err != nil {
		t.Fatal(err)
	}
	return &ServiceResource{clientV3: client}
}

func kafkaTestModel(t *testing.T) ServiceResourceModel {
	t.Helper()
	var service kafkaService
	if err := json.Unmarshal([]byte(kafkaTestService), &service); err != nil {
		t.Fatal(err)
	}
	settings := func(value *map[string]any) types.String {
		body, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return types.StringValue(string(body))
	}
	return ServiceResourceModel{
		Id: types.StringValue("repro"), Name: types.StringValue("repro"), Type: types.StringValue("kafka"),
		Plan: types.StringValue("business-4"), Zone: types.StringValue("bg-sof-1"),
		TerminationProtection: types.BoolValue(true),
		MaintenanceDOW:        types.StringUnknown(), MaintenanceTime: types.StringUnknown(),
		Timeouts: timeouts.Value{Object: types.ObjectNull(map[string]attr.Type{
			"create": types.StringType, "read": types.StringType, "update": types.StringType, "delete": types.StringType,
		})},
		Kafka: &ResourceKafkaModel{
			Version: types.StringValue("4.2"), EnableCertAuth: types.BoolValue(true), EnableSASLAuth: types.BoolValue(false),
			EnableKafkaConnect: types.BoolValue(true), EnableKafkaREST: types.BoolValue(true), EnableSchemaRegistry: types.BoolValue(true),
			IpFilter: types.SetValueMust(types.StringType, []attr.Value{types.StringValue("192.0.2.1/32")}),
			Settings: settings(service.KafkaSettings), ConnectSettings: settings(service.KafkaConnectSettings),
			RestSettings: settings(service.KafkaRestSettings), SchemaRegistrySettings: settings(service.SchemaRegistrySettings),
		},
	}
}

func kafkaTestState(t *testing.T, r *ServiceResource, data ServiceResourceModel) tfsdk.State {
	t.Helper()
	var schema resource.SchemaResponse
	r.Schema(t.Context(), resource.SchemaRequest{}, &schema)
	state := tfsdk.State{Schema: schema.Schema, Raw: tftypes.NewValue(schema.Schema.Type().TerraformType(t.Context()), nil)}
	if diagnostics := state.Set(t.Context(), &data); diagnostics.HasError() {
		t.Fatal(diagnostics)
	}
	return state
}
