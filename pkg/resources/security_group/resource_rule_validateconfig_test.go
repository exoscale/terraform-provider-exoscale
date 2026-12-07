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
		{
			name:   "icmpv6 with icmp",
			config: map[string]any{"protocol": "ICMPv6", "icmp_type": int64(128), "icmp_code": int64(0)},
		},
		{
			name:   "icmp with port range",
			config: map[string]any{"protocol": "ICMP", "start_port": int64(80), "end_port": int64(80)},
			errors: []string{"start_port", "end_port"},
		},
		{
			name:   "icmpv6 with port range",
			config: map[string]any{"protocol": "ICMPv6", "start_port": int64(80), "end_port": int64(81)},
			errors: []string{"start_port", "end_port"},
		},
		{
			name:   "udp with port range",
			config: map[string]any{"protocol": "UDP", "start_port": int64(53), "end_port": int64(53)},
		},
		{
			name:   "tcp with icmp",
			config: map[string]any{"protocol": "TCP", "icmp_type": int64(8), "icmp_code": int64(0)},
			errors: []string{"icmp_type", "icmp_code"},
		},
		{
			name:   "udp with icmp",
			config: map[string]any{"protocol": "udp", "icmp_type": int64(8), "icmp_code": int64(0)},
			errors: []string{"icmp_type", "icmp_code"},
		},
		{
			name:   "default protocol with icmp",
			config: map[string]any{"icmp_type": int64(8), "icmp_code": int64(0)},
			errors: []string{"icmp_type", "icmp_code"},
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
			// Without protocol, the summary names the TCP default.
			protocol := "TCP"
			if p, ok := tc.config["protocol"]; ok {
				protocol = p.(string)
			}
			for _, attr := range tc.errors {
				found := false
				for _, d := range resp.Diagnostics.Errors() {
					if d.Summary() == attr+" not accepted with protocol "+protocol {
						found = true
					}
				}
				require.True(t, found, attr)
			}
		})
	}
}
