package database

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	v3 "github.com/exoscale/egoscale/v3"
	"github.com/exoscale/egoscale/v3/credentials"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestKafkaVersionUpdate(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		version     types.String
		auth        bool
		async       bool
		putStatus   int
		operation   string
		readStatus  int
		neverReady  bool
		wantError   string
		wantVersion string
		wantRequest bool
	}{
		{name: "version only", version: types.StringValue("4.3"), wantVersion: "4.3", wantRequest: true},
		{name: "version and authentication", version: types.StringValue("4.3"), auth: true, wantVersion: "4.3", wantRequest: true},
		{name: "wait for operation and running target version", version: types.StringValue("4.3"), async: true, wantVersion: "4.3", wantRequest: true},
		{name: "unchanged version is not sent", version: types.StringValue("4.2"), auth: true, wantVersion: "4.2", wantRequest: true},
		{name: "unknown version is not sent", version: types.StringUnknown(), auth: true, wantVersion: "4.2", wantRequest: true},
		{name: "null version is not sent", version: types.StringNull(), auth: true, wantVersion: "4.2", wantRequest: true},
		{name: "no changes", version: types.StringValue("4.2"), wantVersion: "4.2"},
		{name: "API rejects upgrade", version: types.StringValue("4.3"), putStatus: http.StatusBadRequest, wantError: "Client Error", wantVersion: "4.2", wantRequest: true},
		{name: "operation fails", version: types.StringValue("4.3"), operation: `{"state":"failure","message":"upgrade rejected"}`, wantError: "upgrade rejected", wantVersion: "4.2", wantRequest: true},
		{name: "non-version operation fails", version: types.StringValue("4.2"), auth: true, operation: `{"state":"failure","message":"settings rejected"}`, wantError: "settings rejected", wantVersion: "4.2", wantRequest: true},
		{name: "operation has no state", version: types.StringValue("4.3"), operation: `{}`, wantError: "no state", wantVersion: "4.2", wantRequest: true},
		{name: "pending operation has no ID", version: types.StringValue("4.3"), operation: `{"state":"pending"}`, wantError: "no ID", wantVersion: "4.2", wantRequest: true},
		{name: "service read fails", version: types.StringValue("4.3"), readStatus: http.StatusServiceUnavailable, wantError: "Client Error", wantVersion: "4.2", wantRequest: true},
		{name: "upgrade times out", version: types.StringValue("4.3"), neverReady: true, wantError: "context deadline exceeded", wantVersion: "4.2", wantRequest: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			var bodies []map[string]any
			var operationReads, serviceReads int
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/v2/dbaas-settings-kafka":
					fmt.Fprint(w, `{}`)
				case r.Method == http.MethodPut && r.URL.Path == "/v2/dbaas-kafka/repro":
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Error(err)
					}
					bodies = append(bodies, body)
					if tc.putStatus != 0 {
						w.WriteHeader(tc.putStatus)
						fmt.Fprint(w, `{"message":"upgrade rejected"}`)
					} else if tc.operation != "" {
						fmt.Fprint(w, tc.operation)
					} else if tc.async {
						fmt.Fprint(w, `{"id":"upgrade","state":"pending"}`)
					} else {
						fmt.Fprint(w, `{"state":"success"}`)
					}
				case r.Method == http.MethodGet && r.URL.Path == "/v2/operation/upgrade":
					operationReads++
					if operationReads == 1 {
						fmt.Fprint(w, `{"id":"upgrade","state":"pending"}`)
					} else {
						fmt.Fprint(w, `{"id":"upgrade","state":"success"}`)
					}
				case r.Method == http.MethodGet && r.URL.Path == "/v2/dbaas-kafka/repro":
					serviceReads++
					if tc.readStatus != 0 {
						w.WriteHeader(tc.readStatus)
						fmt.Fprint(w, `{"message":"read failed"}`)
						return
					}
					version, state := tc.wantVersion, "running"
					if tc.neverReady || (tc.async && serviceReads == 1) {
						version = "4.2"
					} else if tc.async && serviceReads == 2 {
						version, state = "4.3", "rebuilding"
					} else if tc.async {
						version = "4.3.1"
					}
					fmt.Fprintf(w, `{"version":%q,"state":%q}`, version, state)
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusBadRequest)
				}
			}))
			defer server.Close()
			client, err := v3.NewClient(credentials.NewStaticCredentials("EXOtest", "test-secret"), v3.ClientOptWithEndpoint(v3.Endpoint(server.URL+"/v2")), v3.ClientOptWithHTTPClient(server.Client()))
			if err != nil {
				t.Fatal(err)
			}
			state := ServiceResourceModel{
				Id: types.StringValue("repro"),
				Kafka: &ResourceKafkaModel{
					Version: types.StringValue("4.2"), EnableCertAuth: types.BoolValue(false),
					IpFilter: types.SetValueMust(types.StringType, []attr.Value{types.StringValue("192.0.2.1/32")}),
				},
			}
			plan := state
			kafka := *state.Kafka
			plan.Kafka = &kafka
			plan.Kafka.Version = tc.version
			plan.Kafka.EnableCertAuth = types.BoolValue(tc.auth)
			timeout := 12 * time.Second
			if tc.neverReady {
				timeout = 100 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			var diagnostics diag.Diagnostics
			(&ServiceResource{clientV3: client}).updateKafka(ctx, &state, &plan, &diagnostics)
			if tc.wantError != "" {
				if !diagnostics.HasError() || !strings.Contains(fmt.Sprint(diagnostics), tc.wantError) {
					t.Fatalf("expected error containing %q, got %v", tc.wantError, diagnostics)
				}
			} else if diagnostics.HasError() {
				t.Fatal(diagnostics)
			}
			if got := state.Kafka.Version.ValueString(); got != tc.wantVersion {
				t.Errorf("state version = %q, want %q", got, tc.wantVersion)
			}
			mu.Lock()
			defer mu.Unlock()
			if !tc.wantRequest {
				if len(bodies) != 0 {
					t.Fatalf("unexpected updates: %v", bodies)
				}
				return
			}
			if len(bodies) != 1 {
				t.Fatalf("PUT count = %d, want 1", len(bodies))
			}
			body := bodies[0]
			if _, ok := body["ip-filter"]; ok {
				t.Errorf("unchanged filter sent during upgrade: %v", body)
			}
			if tc.version.IsNull() || tc.version.IsUnknown() || tc.version.ValueString() == "4.2" {
				if _, ok := body["version"]; ok {
					t.Errorf("unchanged or unknown version sent: %v", body)
				}
			} else if body["version"] != "4.3" {
				t.Errorf("version missing from update: %v", body)
			}
			if tc.auth {
				auth, ok := body["authentication-methods"].(map[string]any)
				if !ok || auth["certificate"] != true {
					t.Errorf("authentication change lost: %v", body)
				}
			}
			if tc.async && (operationReads != 2 || serviceReads != 3) {
				t.Errorf("returned before upgrade completed: operation reads=%d, service reads=%d", operationReads, serviceReads)
			}
		})
	}
}
