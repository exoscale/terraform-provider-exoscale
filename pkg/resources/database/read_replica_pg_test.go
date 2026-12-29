package database

import (
	"testing"

	"github.com/stretchr/testify/assert"

	v3 "github.com/exoscale/egoscale/v3"
)

func TestFindReadReplicaIntegration(t *testing.T) {
	t.Parallel()

	replication := v3.DBAASIntegration{Type: "read_replica", Source: "primary", Dest: "replica", Status: "running"}
	datadog := v3.DBAASIntegration{Type: "datadog", Source: "replica", Dest: "endpoint"}
	otherReplica := v3.DBAASIntegration{Type: "read_replica", Source: "primary", Dest: "other-replica"}

	tests := []struct {
		name         string
		service      string
		integrations []v3.DBAASIntegration
		want         *v3.DBAASIntegration
	}{
		{"replica", "replica", []v3.DBAASIntegration{datadog, replication}, &replication},
		{"promoted replica", "replica", []v3.DBAASIntegration{datadog}, nil},
		{"no integrations", "replica", nil, nil},
		{"primary with replicas", "primary", []v3.DBAASIntegration{replication, otherReplica}, nil},
		{"another service's replication", "replica", []v3.DBAASIntegration{otherReplica}, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, findReadReplicaIntegration(tt.service, tt.integrations))
		})
	}
}
