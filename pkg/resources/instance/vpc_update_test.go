package instance

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	exoscale "github.com/exoscale/egoscale/v3"
	"github.com/exoscale/egoscale/v3/credentials"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"
)

// vpcCall is an attach or detach call received by the mock API.
type vpcCall struct {
	action string // e.g. "PUT /vpc/vpc/subnet/a/attach"
	body   map[string]any
}

// mockVPCAPI returns a client of a mock API on which every operation succeeds
// at once, except those on the given "METHOD /path" routes, which fail with
// the given status. The calls received are returned by the function.
func mockVPCAPI(t *testing.T, failures map[string]int) (*exoscale.Client, func() []vpcCall) {
	t.Helper()

	var (
		mu    sync.Mutex
		calls []vpcCall
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := vpcCall{action: r.Method + " " + r.URL.Path}
		if err := json.NewDecoder(r.Body).Decode(&call.body); err != nil {
			t.Errorf("%s: invalid JSON body: %v", call.action, err)
		}
		mu.Lock()
		calls = append(calls, call)
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		if status, ok := failures[call.action]; ok {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"message":"mock failure"}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"op","state":"success"}`))
	}))
	t.Cleanup(server.Close)

	client, err := exoscale.NewClient(
		credentials.NewStaticCredentials("EXOtest", "secret"),
		exoscale.ClientOptWithEndpoint(exoscale.Endpoint(server.URL)),
	)
	require.NoError(t, err)

	return client, func() []vpcCall {
		mu.Lock()
		defer mu.Unlock()
		return calls
	}
}

func vpcCallActions(calls []vpcCall) []string {
	actions := []string{}
	for _, c := range calls {
		actions = append(actions, strings.TrimPrefix(c.action, "PUT /vpc/testvpc/subnet/"))
	}
	return actions
}

func TestUpdateVPC(t *testing.T) {
	ctx := context.Background()

	model := func(ifaces ...VPCInterfaceModel) *ResourceModel {
		list, diags := vpcList(ctx, types.StringValue("testvpc"), ifaces)
		require.False(t, diags.HasError())
		return &ResourceModel{VPC: list}
	}

	instance := &exoscale.Instance{ID: exoscale.UUID("instance"), Vpc: &exoscale.InstanceVpc{
		ID: exoscale.UUID("testvpc"),
		Subnets: []exoscale.InstanceVpcSubnets{
			{ID: exoscale.UUID("a"), Ipv4: net.ParseIP("10.0.0.5")},
			{ID: exoscale.UUID("b"), Ipv4: net.ParseIP("10.0.1.5"), Ipv6: net.ParseIP("fd00:1::5")},
			{ID: exoscale.UUID("c"), Ipv6: net.ParseIP("fd00:2::5")},
		},
	}}
	state := model(
		iface6("a", "auto", ""),
		iface6("b", "auto", "fd00:1::5"),
		iface6("c", "auto", "fd00:2::5"),
	)
	// "a" is kept, "b" and "c" are swapped.
	plan := model(
		iface6("a", "auto", ""),
		iface6("c", "fd00:2:0::0007", ""),
		iface6("b", "auto", ""),
	)

	t.Run("detach everything, then attach in order", func(t *testing.T) {
		client, calls := mockVPCAPI(t, nil)
		require.False(t, updateVPC(ctx, client, instance, plan, state).HasError())

		got := calls()
		require.Equal(t, []string{"b/detach", "c/detach", "c/attach", "b/attach"}, vpcCallActions(got))

		ref := map[string]any{"id": "instance"}
		require.Equal(t, map[string]any{"instance": ref}, got[0].body)
		// An explicit address is sent, "auto" ones are left out.
		require.Equal(t, map[string]any{"instance": ref, "ipv6": "fd00:2::7"}, got[2].body)
		require.Equal(t, map[string]any{"instance": ref}, got[3].body)
	})

	t.Run("no change", func(t *testing.T) {
		client, calls := mockVPCAPI(t, nil)
		require.False(t, updateVPC(ctx, client, instance, state, state).HasError())
		require.Empty(t, calls())
	})

	// verifies that the update doesn't fail even if a detach call returns 404
	t.Run("already detached", func(t *testing.T) {
		client, calls := mockVPCAPI(t, map[string]int{"PUT /vpc/testvpc/subnet/b/detach": http.StatusNotFound})
		require.False(t, updateVPC(ctx, client, instance, plan, state).HasError())
		require.Equal(t, []string{"b/detach", "c/detach", "c/attach", "b/attach"}, vpcCallActions(calls()))
	})

	// if the first detach fails, the subsequent operations aren't executed
	// so the attachment to subnet c is untouched.
	t.Run("detach failure", func(t *testing.T) {
		client, calls := mockVPCAPI(t, map[string]int{"PUT /vpc/testvpc/subnet/b/detach": http.StatusBadRequest})
		diags := updateVPC(ctx, client, instance, plan, state)
		require.Equal(t, 1, diags.ErrorsCount())
		require.Equal(t, "unable to detach VPC subnet b", diags.Errors()[0].Summary())
		require.Equal(t, []string{"b/detach"}, vpcCallActions(calls()))
	})

	// If an attach call fails the update doesn't continue.
	// This prevents interfaces from being attached out of order.
	t.Run("attach failure", func(t *testing.T) {
		client, calls := mockVPCAPI(t, map[string]int{"PUT /vpc/testvpc/subnet/c/attach": http.StatusBadRequest})
		diags := updateVPC(ctx, client, instance, plan, state)
		require.Equal(t, 1, diags.ErrorsCount())
		require.Equal(t, "unable to attach VPC subnet c", diags.Errors()[0].Summary())
		// The detached interfaces are not restored.
		require.Equal(t, []string{"b/detach", "c/detach", "c/attach"}, vpcCallActions(calls()))
	})
}

// TestUpdateVPCPublicAttachment verifies that an attachment with a public
// address made outside of Terraform is left alone until it is listed in the
// configuration, and managed like any other from then on.
func TestUpdateVPCPublicAttachment(t *testing.T) {
	ctx := context.Background()

	model := func(ifaces ...VPCInterfaceModel) *ResourceModel {
		list, diags := vpcList(ctx, types.StringValue("testvpc"), ifaces)
		require.False(t, diags.HasError())
		return &ResourceModel{VPC: list}
	}
	a := iface6("a", "auto", "")
	b := iface6("b", "auto", "")
	public := iface6("public", "auto", "")

	attachments := []struct {
		name   string
		subnet exoscale.InstanceVpcSubnets
	}{
		{"public IPv4", exoscale.InstanceVpcSubnets{Ipv4: net.ParseIP("194.182.160.5")}},
		{"public IPv6", exoscale.InstanceVpcSubnets{Ipv6: net.ParseIP("2a04:c43::5")}},
		{"private IPv4, public IPv6", exoscale.InstanceVpcSubnets{Ipv4: net.ParseIP("10.0.2.5"), Ipv6: net.ParseIP("2a04:c43::5")}},
	}

	tests := []struct {
		name        string
		state, plan *ResourceModel
		want        []string
	}{
		{"unmanaged, other interface changed", model(a, b), model(a, iface6("b", "fd00:1::7", "")), []string{"b/detach", "b/attach"}},
		{"unmanaged, others removed", model(a, b), &ResourceModel{VPC: types.ListNull(vpcType)}, []string{"a/detach", "b/detach"}},
		{"adopted in place", model(a, b), model(a, public, b), []string{}},
		{"adopted at another position", model(a, b), model(a, b, public), []string{"public/detach", "b/detach", "b/attach", "public/attach"}},
		{"managed, then removed", model(a, public, b), model(a, b), []string{"public/detach", "b/detach", "b/attach"}},
	}

	for _, attachment := range attachments {
		subnet := attachment.subnet
		subnet.ID = exoscale.UUID("public")
		instance := &exoscale.Instance{ID: exoscale.UUID("instance"), Vpc: &exoscale.InstanceVpc{
			ID: exoscale.UUID("testvpc"),
			Subnets: []exoscale.InstanceVpcSubnets{
				{ID: exoscale.UUID("a"), Ipv4: net.ParseIP("10.0.0.5")},
				subnet,
				{ID: exoscale.UUID("b"), Ipv4: net.ParseIP("10.0.1.5"), Ipv6: net.ParseIP("fd00:1::5")},
			},
		}}

		for _, tt := range tests {
			t.Run(attachment.name+"/"+tt.name, func(t *testing.T) {
				client, calls := mockVPCAPI(t, nil)
				require.False(t, updateVPC(ctx, client, instance, tt.plan, tt.state).HasError())
				require.Equal(t, tt.want, vpcCallActions(calls()))
			})
		}
	}
}
