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

// TestResourceNodepoolValidateConfig checks that a "static" CPU manager policy
// without a CPU reservation, policy options with a non-"static" policy, and
// empty cpu_manager/kube_reserved/system_reserved blocks are rejected at plan
// time.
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

	cpuManager := func(policy any, policyOptions ...tftypes.Value) tftypes.Value {
		options := tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, nil)
		if len(policyOptions) > 0 {
			options = tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, policyOptions)
		}

		return tftypes.NewValue(cpuManagerType, map[string]tftypes.Value{
			"policy":           tftypes.NewValue(tftypes.String, policy),
			"policy_options":   options,
			"reconcile_period": tftypes.NewValue(tftypes.String, nil),
		})
	}
	reserved := func(typ tftypes.Type, cpu, memory any) tftypes.Value {
		return tftypes.NewValue(typ, map[string]tftypes.Value{
			"cpu":               tftypes.NewValue(tftypes.String, cpu),
			"ephemeral_storage": tftypes.NewValue(tftypes.String, nil),
			"memory":            tftypes.NewValue(tftypes.String, memory),
		})
	}
	emptyBlock := func(typ tftypes.Type) tftypes.Value {
		objType, ok := typ.(tftypes.Object)
		require.True(t, ok, "%s is not an object type", typ)

		attrs := make(map[string]tftypes.Value, len(objType.AttributeTypes))
		for name, attrType := range objType.AttributeTypes {
			attrs[name] = tftypes.NewValue(attrType, nil)
		}

		return tftypes.NewValue(typ, attrs)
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
			name:      "none policy with policy options",
			values:    map[string]tftypes.Value{"cpu_manager": cpuManager("none", tftypes.NewValue(tftypes.String, "distribute-cpus-across-numa"))},
			wantError: true,
		},
		{
			name:      "missing policy with policy options",
			values:    map[string]tftypes.Value{"cpu_manager": cpuManager(nil, tftypes.NewValue(tftypes.String, "full-pcpus-only"))},
			wantError: true,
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
				"kube_reserved": reserved(kubeReservedType, "200m", nil),
			},
		},
		{
			name: "static policy with system_reserved cpu",
			values: map[string]tftypes.Value{
				"cpu_manager":     cpuManager("static"),
				"system_reserved": reserved(systemReservedType, "100m", nil),
			},
		},
		{
			name: "static policy with policy options and reservation",
			values: map[string]tftypes.Value{
				"cpu_manager":   cpuManager("static", tftypes.NewValue(tftypes.String, "full-pcpus-only")),
				"kube_reserved": reserved(kubeReservedType, "200m", nil),
			},
		},
		{
			name: "static policy with memory-only reservation",
			values: map[string]tftypes.Value{
				"cpu_manager":   cpuManager("static"),
				"kube_reserved": reserved(kubeReservedType, nil, "512Mi"),
			},
			wantError: true,
		},
		{
			name: "static policy with unknown kube_reserved cpu",
			values: map[string]tftypes.Value{
				"cpu_manager":   cpuManager("static"),
				"kube_reserved": reserved(kubeReservedType, tftypes.UnknownValue, nil),
			},
		},
		{
			name:      "empty cpu_manager block",
			values:    map[string]tftypes.Value{"cpu_manager": emptyBlock(cpuManagerType)},
			wantError: true,
		},
		{
			name:      "empty kube_reserved block",
			values:    map[string]tftypes.Value{"kube_reserved": emptyBlock(kubeReservedType)},
			wantError: true,
		},
		{
			name:      "empty system_reserved block",
			values:    map[string]tftypes.Value{"system_reserved": emptyBlock(systemReservedType)},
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
