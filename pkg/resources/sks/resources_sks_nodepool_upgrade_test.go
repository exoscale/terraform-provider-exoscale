package sks

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// TestResourceNodepoolUpgradeState runs the v0->v1 state upgrader on an
// all-null v0 state: the upgraded model must initialize every object
// attribute with a typed null. Zero-value types.Object fields fail the
// framework's state type validation, which would break the plan of any user
// upgrading from a previous provider version.
func TestResourceNodepoolUpgradeState(t *testing.T) {
	ctx := context.Background()

	r := &ResourceNodepool{}
	schemaResp := resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("unexpected schema error: %v", schemaResp.Diagnostics)
	}

	upgrader, ok := r.UpgradeState(ctx)[0]
	if !ok {
		t.Fatal("missing v0 state upgrader")
	}
	if upgrader.PriorSchema == nil {
		t.Fatal("missing v0 prior schema")
	}

	priorType := upgrader.PriorSchema.Type().TerraformType(ctx)
	priorObjType, ok := priorType.(tftypes.Object)
	if !ok {
		t.Fatalf("unexpected prior schema type: %T", priorType)
	}

	// An all-null v0 state value.
	attrs := map[string]tftypes.Value{}
	for name, typ := range priorObjType.AttributeTypes {
		attrs[name] = tftypes.NewValue(typ, nil)
	}

	req := resource.UpgradeStateRequest{
		State: &tfsdk.State{
			Schema: *upgrader.PriorSchema,
			Raw:    tftypes.NewValue(priorObjType, attrs),
		},
	}
	resp := resource.UpgradeStateResponse{
		State: tfsdk.State{Schema: schemaResp.Schema},
	}

	upgrader.StateUpgrader(ctx, req, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected upgrader error: %v", resp.Diagnostics)
	}

	var model ResourceNodepoolModel
	if diags := resp.State.Get(ctx, &model); diags.HasError() {
		t.Fatalf("unexpected error reading the upgraded state: %v", diags)
	}

	for name, obj := range map[string]types.Object{
		"cpu_manager":      model.CPUManager,
		"kube_reserved":    model.KubeReserved,
		"system_reserved":  model.SystemReserved,
		"kubelet_image_gc": model.KubeletImageGC,
		"vpc":              model.VPC,
	} {
		if !obj.IsNull() {
			t.Errorf("%s: expected a null object, got %#v", name, obj)
		}
	}
}
