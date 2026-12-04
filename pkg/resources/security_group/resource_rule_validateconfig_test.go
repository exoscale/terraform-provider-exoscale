package security_group

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

func TestRuleValidateConfig(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := &ResourceRule{}

	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())

	for _, tc := range []struct {
		name   string
		config map[string]any
		errors []string
	}{
		{
			name:   "all without port nor icmp",
			config: map[string]any{"protocol": "all"},
		},
		{
			name:   "ALL with port range",
			config: map[string]any{"protocol": "ALL", "start_port": int64(80), "end_port": int64(80)},
			errors: []string{"start_port", "end_port"},
		},
		{
			name:   "esp with icmp",
			config: map[string]any{"protocol": "esp", "icmp_type": int64(8), "icmp_code": int64(0)},
			errors: []string{"icmp_type", "icmp_code"},
		},
		{
			name:   "ah with port range",
			config: map[string]any{"protocol": "AH", "start_port": int64(80), "end_port": int64(81)},
			errors: []string{"start_port", "end_port"},
		},
		{
			name:   "gre with port range",
			config: map[string]any{"protocol": "GRE", "start_port": int64(80), "end_port": int64(81)},
			errors: []string{"start_port", "end_port"},
		},
		{
			name:   "ipip with icmp",
			config: map[string]any{"protocol": "IPIP", "icmp_type": int64(8), "icmp_code": int64(0)},
			errors: []string{"icmp_type", "icmp_code"},
		},
		{
			name:   "tcp with port range",
			config: map[string]any{"protocol": "TCP", "start_port": int64(80), "end_port": int64(80)},
		},
		{
			name:   "default protocol with port range",
			config: map[string]any{"start_port": int64(80), "end_port": int64(80)},
		},
		{
			name:   "icmp with icmp",
			config: map[string]any{"protocol": "ICMP", "icmp_type": int64(8), "icmp_code": int64(0)},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// tfsdk.Config has no SetAttribute: build the value as a state.
			state := tfsdk.State{
				Schema: schemaResp.Schema,
				Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
			}
			for attr, value := range tc.config {
				require.False(t, state.SetAttribute(ctx, path.Root(attr), value).HasError(), attr)
			}

			resp := resource.ValidateConfigResponse{}
			r.ValidateConfig(
				ctx,
				resource.ValidateConfigRequest{Config: tfsdk.Config(state)},
				&resp,
			)

			require.Len(t, resp.Diagnostics.Errors(), len(tc.errors), resp.Diagnostics.Errors())
			for _, attr := range tc.errors {
				found := false
				for _, d := range resp.Diagnostics.Errors() {
					if d.Summary() == attr+" not accepted with protocol "+tc.config["protocol"].(string) {
						found = true
					}
				}
				require.True(t, found, attr)
			}
		})
	}
}
