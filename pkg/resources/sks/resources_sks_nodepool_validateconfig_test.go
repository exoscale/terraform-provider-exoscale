package sks

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestResourceNodepoolValidateConfig checks that a "static" CPU manager
// policy without a CPU reservation is rejected at plan time.
func TestResourceNodepoolValidateConfig(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	r := &ResourceNodepool{}
	schemaResp := resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())

	schemaType, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok, "resource schema type is %T", schemaResp.Schema.Type())
	cpuManagerType := schemaType.AttributeTypes["cpu_manager"]
	kubeReservedType := schemaType.AttributeTypes["kube_reserved"]
	systemReservedType := schemaType.AttributeTypes["system_reserved"]

	cpuManager := func(policy any) tftypes.Value {
		return tftypes.NewValue(cpuManagerType, map[string]tftypes.Value{
			"policy":           tftypes.NewValue(tftypes.String, policy),
			"policy_options":   tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, nil),
			"reconcile_period": tftypes.NewValue(tftypes.String, nil),
		})
	}
	reserved := func(typ tftypes.Type, cpu any) tftypes.Value {
		return tftypes.NewValue(typ, map[string]tftypes.Value{
			"cpu":               tftypes.NewValue(tftypes.String, cpu),
			"ephemeral_storage": tftypes.NewValue(tftypes.String, nil),
			"memory":            tftypes.NewValue(tftypes.String, nil),
		})
	}

	tests := []struct {
		name      string
		values    map[string]tftypes.Value
		wantError bool
	}{
		{
			name: "no cpu_manager block",
		},
		{
			name:   "none policy without reservation",
			values: map[string]tftypes.Value{"cpu_manager": cpuManager("none")},
		},
		{
			name:      "static policy without reservation",
			values:    map[string]tftypes.Value{"cpu_manager": cpuManager("static")},
			wantError: true,
		},
		{
			name: "static policy with kube_reserved cpu",
			values: map[string]tftypes.Value{
				"cpu_manager":   cpuManager("static"),
				"kube_reserved": reserved(kubeReservedType, "200m"),
			},
		},
		{
			name: "static policy with system_reserved cpu",
			values: map[string]tftypes.Value{
				"cpu_manager":     cpuManager("static"),
				"system_reserved": reserved(systemReservedType, "100m"),
			},
		},
		{
			name: "static policy with empty reservation",
			values: map[string]tftypes.Value{
				"cpu_manager":   cpuManager("static"),
				"kube_reserved": reserved(kubeReservedType, nil),
			},
			wantError: true,
		},
		{
			name:   "unknown policy",
			values: map[string]tftypes.Value{"cpu_manager": cpuManager(tftypes.UnknownValue)},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// Every attribute is null except the given ones.
			attrs := make(map[string]tftypes.Value, len(schemaType.AttributeTypes))
			for name, typ := range schemaType.AttributeTypes {
				attrs[name] = tftypes.NewValue(typ, nil)
			}
			for name, v := range tt.values {
				attrs[name] = v
			}

			req := resource.ValidateConfigRequest{Config: tfsdk.Config{
				Schema: schemaResp.Schema,
				Raw:    tftypes.NewValue(schemaType, attrs),
			}}
			resp := &resource.ValidateConfigResponse{}

			r.ValidateConfig(ctx, req, resp)

			if tt.wantError {
				assert.True(t, resp.Diagnostics.HasError(), "expected an error, got none")
			} else {
				assert.False(t, resp.Diagnostics.HasError(), "unexpected error: %v", resp.Diagnostics)
			}
		})
	}
}
