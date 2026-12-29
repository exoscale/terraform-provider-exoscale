package instance

import (
	"context"
	"net"
	"testing"

	exoscale "github.com/exoscale/egoscale/v3"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"
)

func iface(subnet, ip, allocated string) VPCInterfaceModel {
	m := VPCInterfaceModel{
		SubnetID:             types.StringValue(subnet),
		IPv4Address:          types.StringValue(ip),
		IPv4AddressAllocated: types.StringUnknown(),
	}
	if allocated != "" {
		m.IPv4AddressAllocated = types.StringValue(allocated)
	}
	return m
}

func subnetIDs(ifaces []VPCInterfaceModel) []string {
	ids := []string{}
	for _, i := range ifaces {
		ids = append(ids, i.SubnetID.ValueString())
	}
	return ids
}

func TestVPCChanges(t *testing.T) {
	vpc := &VPCModel{ID: types.StringValue("vpc")}
	otherVPC := &VPCModel{ID: types.StringValue("other")}

	a := iface("a", "10.0.0.22", "10.0.0.22")
	b := iface("b", "auto", "10.0.1.131")
	c := iface("c", "auto", "10.0.2.5")
	current := []VPCInterfaceModel{a, b, c}

	tests := []struct {
		name           string
		currentVPC     *VPCModel
		current        []VPCInterfaceModel
		plannedVPC     *VPCModel
		planned        []VPCInterfaceModel
		kept           int
		detach, attach []string
	}{
		{"unchanged", vpc, current, vpc, []VPCInterfaceModel{iface("a", "10.0.0.22", ""), iface("b", "auto", ""), iface("c", "auto", "")}, 3, []string{}, []string{}},
		{"auto to allocated IP", vpc, current, vpc, []VPCInterfaceModel{a, iface("b", "10.0.1.131", ""), c}, 3, []string{}, []string{}},
		{"swap", vpc, current[:2], vpc, []VPCInterfaceModel{b, a}, 0, []string{"a", "b"}, []string{"b", "a"}},
		{"insert in the middle", vpc, current[:2], vpc, []VPCInterfaceModel{a, c, b}, 1, []string{"b"}, []string{"c", "b"}},
		{"remove the first", vpc, current, vpc, []VPCInterfaceModel{b, c}, 0, []string{"a", "b", "c"}, []string{"b", "c"}},
		{"remove the last", vpc, current, vpc, []VPCInterfaceModel{a, b}, 2, []string{"c"}, []string{}},
		{"append", vpc, current[:2], vpc, current, 2, []string{}, []string{"c"}},
		{"IP change", vpc, current, vpc, []VPCInterfaceModel{a, iface("b", "10.0.1.7", ""), c}, 1, []string{"b", "c"}, []string{"b", "c"}},
		{"VPC change", vpc, current[:1], otherVPC, []VPCInterfaceModel{a}, 0, []string{"a"}, []string{"a"}},
		{"block added", nil, nil, vpc, current[:1], 0, []string{}, []string{"a"}},
		{"block removed", vpc, current, nil, nil, 0, []string{"a", "b", "c"}, []string{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kept, detach, attach := vpcChanges(tt.currentVPC, tt.current, tt.plannedVPC, tt.planned)
			require.Equal(t, tt.kept, kept)
			require.Equal(t, tt.detach, subnetIDs(detach))
			require.Equal(t, tt.attach, subnetIDs(attach))
		})
	}
}

func TestDescribeVPCChanges(t *testing.T) {
	a := iface("a", "10.0.0.22", "10.0.0.22")
	b := iface("b", "auto", "10.0.1.131")
	c := iface("c", "auto", "10.0.2.5")

	require.Empty(t, describeVPCChanges(2, nil, nil))
	require.Equal(t,
		"The following VPC subnet attachments will be changed:\n"+
			"  - detach subnet c (10.0.2.5)\n"+
			"  - reattach subnet b as interfaces[0] (10.0.1.131)\n"+
			"  - reattach subnet a as interfaces[1] (10.0.0.22)",
		describeVPCChanges(0, []VPCInterfaceModel{a, b, c}, []VPCInterfaceModel{b, a}),
	)
	require.Equal(t,
		"The following VPC subnet attachments will be changed:\n"+
			"  - attach subnet c as interfaces[1] (auto)",
		describeVPCChanges(1, nil, []VPCInterfaceModel{iface("c", "auto", "")}),
	)
}

func TestRemoteVPCInterfacesSkipsPublicIPs(t *testing.T) {
	instance := &exoscale.Instance{Vpc: &exoscale.InstanceVpc{
		ID: exoscale.UUID("vpc"),
		Subnets: []exoscale.InstanceVpcSubnets{
			{ID: exoscale.UUID("a"), Ipv4: net.ParseIP("10.0.0.22")},
			{ID: exoscale.UUID("public"), Ipv4: net.ParseIP("194.182.160.1")},
			{ID: exoscale.UUID("b"), Ipv4: net.ParseIP("192.168.1.1")},
		},
	}}

	vpcID, subnets := vpcInterfacesFromAPI(instance, nil)
	require.Equal(t, "vpc", vpcID)
	require.Len(t, subnets, 2)
	require.Equal(t, exoscale.UUID("a"), subnets[0].ID)
	require.Equal(t, exoscale.UUID("b"), subnets[1].ID)

	vpcID, subnets = vpcInterfacesFromAPI(&exoscale.Instance{}, nil)
	require.Empty(t, vpcID)
	require.Empty(t, subnets)
}

func TestVPCInterfacesNoBlock(t *testing.T) {
	ctx := context.Background()

	for _, list := range []types.List{
		types.ListNull(vpcType),
		types.ListUnknown(vpcType),
		types.ListValueMust(vpcType, []attr.Value{}),
	} {
		vpc, ifaces, diags := decodeVPCBlock(ctx, list)
		require.False(t, diags.HasError())
		require.Nil(t, vpc)
		require.Nil(t, ifaces)
	}

	list, diags := vpcList(ctx, types.StringValue("vpc"), []VPCInterfaceModel{iface("a", "auto", "10.0.0.1")})
	require.False(t, diags.HasError())
	vpc, ifaces, diags := decodeVPCBlock(ctx, list)
	require.False(t, diags.HasError())
	require.Equal(t, "vpc", vpc.ID.ValueString())
	require.Equal(t, []string{"a"}, subnetIDs(ifaces))

	list, diags = vpcList(ctx, types.StringNull(), nil)
	require.False(t, diags.HasError())
	require.Empty(t, list.Elements())
}

// adoptionInstance is attached to a private subnet a, then to a subnet p
// unmanaged by default.
func adoptionInstance() *exoscale.Instance {
	return &exoscale.Instance{
		ID: exoscale.UUID("instance"),
		Vpc: &exoscale.InstanceVpc{
			ID: exoscale.UUID("vpc"),
			Subnets: []exoscale.InstanceVpcSubnets{
				{ID: exoscale.UUID("a"), Ipv4: net.ParseIP("10.0.0.22")},
				{ID: exoscale.UUID("p"), Ipv4: net.ParseIP("194.182.160.5")},
			},
		},
	}
}

func TestRemoteVPCInterfacesKeep(t *testing.T) {
	_, subnets := vpcInterfacesFromAPI(adoptionInstance(), func(string) bool { return false })
	require.Len(t, subnets, 1)

	_, subnets = vpcInterfacesFromAPI(adoptionInstance(), func(id string) bool { return id == "p" })
	require.Len(t, subnets, 2)
}

func TestVPCAdoption(t *testing.T) {
	ctx := context.Background()
	instance := adoptionInstance()
	vpc := &VPCModel{ID: types.StringValue("vpc")}
	a := iface("a", "10.0.0.22", "10.0.0.22")

	stateModel := func(ifaces ...VPCInterfaceModel) *ResourceModel {
		list, diags := vpcList(ctx, types.StringValue("vpc"), ifaces)
		require.False(t, diags.HasError())
		return &ResourceModel{VPC: list}
	}

	t.Run("not configured stays hidden", func(t *testing.T) {
		model := stateModel(a)
		require.False(t, refreshVPC(ctx, model, instance).HasError())
		_, ifaces, _ := decodeVPCBlock(ctx, model.VPC)
		require.Equal(t, []string{"a"}, subnetIDs(ifaces))

		currentVPC, current := currentVPCInterfaces(instance, vpc, []VPCInterfaceModel{a}, []VPCInterfaceModel{a})
		kept, detach, attach := vpcChanges(currentVPC, current, vpc, []VPCInterfaceModel{a})
		require.Equal(t, 1, kept)
		require.Empty(t, detach)
		require.Empty(t, attach)
	})

	t.Run("adopt in place", func(t *testing.T) {
		state := stateModel(a)
		plan := stateModel(a, iface("p", "auto", ""))

		warning, diags := planVPC(ctx, plan, state, instance)
		require.False(t, diags.HasError())
		require.Empty(t, warning)

		_, planned, _ := decodeVPCBlock(ctx, plan.VPC)
		require.Equal(t, "194.182.160.5", planned[1].IPv4AddressAllocated.ValueString())
	})

	t.Run("adopt with reorder", func(t *testing.T) {
		state := stateModel(a)
		plan := stateModel(iface("p", "auto", ""), iface("a", "10.0.0.22", ""))

		warning, diags := planVPC(ctx, plan, state, instance)
		require.False(t, diags.HasError())
		require.Contains(t, warning, "reattach subnet p as interfaces[0]")
		require.Contains(t, warning, "reattach subnet a as interfaces[1]")
	})

	t.Run("adopted stays managed", func(t *testing.T) {
		p := iface("p", "auto", "194.182.160.5")
		model := stateModel(a, p)
		require.False(t, refreshVPC(ctx, model, instance).HasError())
		_, ifaces, _ := decodeVPCBlock(ctx, model.VPC)
		require.Equal(t, []string{"a", "p"}, subnetIDs(ifaces))
		require.Equal(t, "auto", ifaces[1].IPv4Address.ValueString())

		currentVPC, current := currentVPCInterfaces(instance, vpc, []VPCInterfaceModel{a, p}, []VPCInterfaceModel{a})
		_, detach, attach := vpcChanges(currentVPC, current, vpc, []VPCInterfaceModel{a})
		require.Equal(t, []string{"p"}, subnetIDs(detach))
		require.Empty(t, attach)
	})
}

func iface6(subnet, ip, allocated string) VPCInterfaceModel {
	m := iface(subnet, "auto", "")
	m.IPv6Address = types.StringValue(ip)
	if allocated != "" {
		m.IPv6AddressAllocated = types.StringValue(allocated)
	}
	return m
}

func TestVPCChangesIPv6(t *testing.T) {
	vpc := &VPCModel{ID: types.StringValue("vpc")}
	current := []VPCInterfaceModel{iface6("a", "auto", "fd00::5")}

	tests := []struct {
		name    string
		planned VPCInterfaceModel
		kept    int
	}{
		{"auto", iface6("a", "auto", ""), 1},
		{"same address", iface6("a", "fd00::5", ""), 1},
		{"same address, non canonical", iface6("a", "fd00:0::0005", ""), 1},
		{"null (prior provider versions)", iface("a", "auto", ""), 1},
		{"address change", iface6("a", "fd00::6", ""), 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kept, _, _ := vpcChanges(vpc, current, vpc, []VPCInterfaceModel{tt.planned})
			require.Equal(t, tt.kept, kept)
		})
	}
}

func TestDescribeVPCChangesIPv6(t *testing.T) {
	dual := iface6("d", "auto", "fd00::5")
	dual.IPv4AddressAllocated = types.StringValue("10.0.0.5")

	require.Equal(t,
		"The following VPC subnet attachments will be changed:\n"+
			"  - detach subnet d (10.0.0.5, fd00::5)\n"+
			"  - attach subnet e as interfaces[0] (auto, fd00::7)",
		describeVPCChanges(0, []VPCInterfaceModel{dual}, []VPCInterfaceModel{iface6("e", "fd00::7", "")}),
	)

	v6Only := iface6("v6", "auto", "fd00::5")
	v6Only.IPv4Address = types.StringNull()
	v6Only.IPv4AddressAllocated = types.StringNull()

	require.Equal(t,
		"The following VPC subnet attachments will be changed:\n"+
			"  - detach subnet v6 (fd00::5)",
		describeVPCChanges(0, []VPCInterfaceModel{v6Only}, nil),
	)
}

func TestRemoteVPCInterfacesSkipsPublicIPv6(t *testing.T) {
	instance := &exoscale.Instance{Vpc: &exoscale.InstanceVpc{
		ID: exoscale.UUID("vpc"),
		Subnets: []exoscale.InstanceVpcSubnets{
			{ID: exoscale.UUID("v6"), Ipv6: net.ParseIP("fd00::5")},
			{ID: exoscale.UUID("public"), Ipv6: net.ParseIP("2a04:c43::5")},
			{ID: exoscale.UUID("dual"), Ipv4: net.ParseIP("10.0.0.5"), Ipv6: net.ParseIP("fd00:1::5")},
		},
	}}

	_, subnets := vpcInterfacesFromAPI(instance, nil)
	require.Len(t, subnets, 2)
	require.Equal(t, exoscale.UUID("v6"), subnets[0].ID)
	require.Equal(t, exoscale.UUID("dual"), subnets[1].ID)
}

func TestInterfacesFromAPIIPv6(t *testing.T) {
	subnets := []exoscale.InstanceVpcSubnets{
		{ID: exoscale.UUID("v4"), Ipv4: net.ParseIP("10.0.0.5")},
		{ID: exoscale.UUID("v6"), Ipv6: net.ParseIP("fd00::5")},
		{ID: exoscale.UUID("dual"), Ipv4: net.ParseIP("10.0.1.5"), Ipv6: net.ParseIP("fd00:1::5")},
	}

	t.Run("no prior", func(t *testing.T) {
		ifaces := interfacesFromAPI(subnets, nil)

		require.Equal(t, "10.0.0.5", ifaces[0].IPv4Address.ValueString())
		require.Equal(t, "auto", ifaces[0].IPv6Address.ValueString())
		require.True(t, ifaces[0].IPv6AddressAllocated.IsNull())

		require.Equal(t, "auto", ifaces[1].IPv4Address.ValueString())
		require.True(t, ifaces[1].IPv4AddressAllocated.IsNull())
		require.Equal(t, "fd00::5", ifaces[1].IPv6Address.ValueString())
		require.Equal(t, "fd00::5", ifaces[1].IPv6AddressAllocated.ValueString())

		require.Equal(t, "fd00:1::5", ifaces[2].IPv6AddressAllocated.ValueString())
	})

	t.Run("prior state without ipv6_address", func(t *testing.T) {
		prior := []VPCInterfaceModel{
			iface("v4", "auto", "10.0.0.5"),
			iface("v6", "auto", ""),
			iface("dual", "10.0.1.5", "10.0.1.5"),
		}
		ifaces := interfacesFromAPI(subnets, prior)

		for i, want := range []string{"auto", "auto", "10.0.1.5"} {
			require.Equal(t, want, ifaces[i].IPv4Address.ValueString())
			require.Equal(t, "auto", ifaces[i].IPv6Address.ValueString())
		}
	})

	t.Run("prior with an IPv6 address", func(t *testing.T) {
		ifaces := interfacesFromAPI(subnets[1:2], []VPCInterfaceModel{iface6("v6", "fd00:0::5", "")})
		require.Equal(t, "fd00:0::5", ifaces[0].IPv6Address.ValueString())
	})
}

func TestPlanVPCIPv6(t *testing.T) {
	ctx := context.Background()

	list, diags := vpcList(ctx, types.StringValue("vpc"), []VPCInterfaceModel{
		iface6("a", "fd00:0::0005", ""),
		iface6("b", "auto", ""),
	})
	require.False(t, diags.HasError())
	plan := &ResourceModel{VPC: list}

	warning, diags := planVPC(ctx, plan, &ResourceModel{VPC: types.ListNull(vpcType)}, nil)
	require.False(t, diags.HasError())
	require.Contains(t, warning, "attach subnet a as interfaces[0] (auto, fd00::5)")

	_, planned, _ := decodeVPCBlock(ctx, plan.VPC)
	require.Equal(t, "fd00::5", planned[0].IPv6AddressAllocated.ValueString())
	require.True(t, planned[0].IPv4AddressAllocated.IsUnknown())
	require.True(t, planned[1].IPv6AddressAllocated.IsUnknown())

	request, diags := createInstanceRequestVpc(ctx, plan)
	require.False(t, diags.HasError())
	require.Equal(t, net.ParseIP("fd00::5"), request.Subnets[0].Ipv6)
	require.Nil(t, request.Subnets[0].Ipv4)
	require.Nil(t, request.Subnets[1].Ipv6)
}

// TestApplyVPCComputedIPv6 verifies that an attachment without an IPv4
// is correctly written to the instance ResourceModel by applyVPCComputed
func TestApplyVPCComputedIPv6(t *testing.T) {
	ctx := context.Background()

	a := iface6("a", "auto", "")
	a.IPv6AddressAllocated = types.StringUnknown()
	list, diags := vpcList(ctx, types.StringValue("vpc"), []VPCInterfaceModel{a})
	require.False(t, diags.HasError())
	model := &ResourceModel{VPC: list}

	instance := &exoscale.Instance{Vpc: &exoscale.InstanceVpc{
		ID:      exoscale.UUID("vpc"),
		Subnets: []exoscale.InstanceVpcSubnets{{ID: exoscale.UUID("a"), Ipv6: net.ParseIP("fd00::5")}},
	}}
	require.False(t, applyVPCComputed(ctx, model, instance).HasError())

	_, ifaces, _ := decodeVPCBlock(ctx, model.VPC)
	require.True(t, ifaces[0].IPv4AddressAllocated.IsNull())
	require.Equal(t, "fd00::5", ifaces[0].IPv6AddressAllocated.ValueString())
}

// TestPlanVPCExistingIPv6 simulates the state of one attachment with dual address family.
// It validates the resulting plan for when there is no change, a change of IPv6 or when
// it is set to unknown.
func TestPlanVPCExistingIPv6(t *testing.T) {
	ctx := context.Background()

	toVPCModel := func(ifaces ...VPCInterfaceModel) *ResourceModel {
		list, diags := vpcList(ctx, types.StringValue("testvpc"), ifaces)
		require.False(t, diags.HasError())
		return &ResourceModel{VPC: list}
	}

	// testIface is an interface of a testIface subnet, as in the state.
	testIface := iface6("dual", "auto", "fd00::5")
	testIface.IPv4AddressAllocated = types.StringValue("10.0.0.5")

	// planned returns the interface state as it would be planned
	// when the user sets `ipv6` in the ipv6_address field.
	planned := func(ipv6 types.String) VPCInterfaceModel {
		m := iface6("dual", "auto", "")
		m.IPv6Address = ipv6
		m.IPv6AddressAllocated = types.StringUnknown()
		return m
	}

	t.Run("no change", func(t *testing.T) {
		state := toVPCModel(testIface)
		plan := toVPCModel(planned(types.StringValue("auto")))

		warning, diags := planVPC(ctx, plan, state, nil)
		require.False(t, diags.HasError())
		require.Empty(t, warning)
		require.True(t, plan.VPC.Equal(state.VPC))
	})

	t.Run("IPv6 address change", func(t *testing.T) {
		state := toVPCModel(testIface)
		plan := toVPCModel(planned(types.StringValue("fd00::7")))

		warning, diags := planVPC(ctx, plan, state, nil)
		require.False(t, diags.HasError())
		require.Contains(t, warning, "reattach subnet dual as interfaces[0] (auto, fd00::7)")

		_, ifaces, _ := decodeVPCBlock(ctx, plan.VPC)
		// The interface is reattached thus the allocated IPv4 is known after apply due to "auto".
		require.True(t, ifaces[0].IPv4AddressAllocated.IsUnknown())
		require.Equal(t, "fd00::7", ifaces[0].IPv6AddressAllocated.ValueString())
	})

	t.Run("IPv6 address known after apply", func(t *testing.T) {
		state := toVPCModel(testIface)
		plan := toVPCModel(planned(types.StringUnknown()))

		warning, diags := planVPC(ctx, plan, state, nil)
		require.False(t, diags.HasError())
		require.Contains(t, warning, "reattach subnet dual as interfaces[0] (auto)")

		_, ifaces, _ := decodeVPCBlock(ctx, plan.VPC)
		require.True(t, ifaces[0].IPv4AddressAllocated.IsUnknown())
		require.True(t, ifaces[0].IPv6AddressAllocated.IsUnknown())
	})
}

// TestRefreshVPCIPv6 verifies how drift is handled.
func TestRefreshVPCIPv6(t *testing.T) {
	ctx := context.Background()

	simulateIPv6SubnetChange := func(t *testing.T, prior VPCInterfaceModel, subnet exoscale.InstanceVpcSubnets) VPCInterfaceModel {
		t.Helper()

		list, diags := vpcList(ctx, types.StringValue("vpc"), []VPCInterfaceModel{prior})
		require.False(t, diags.HasError())
		model := &ResourceModel{VPC: list}

		require.False(t, refreshVPC(ctx, model, &exoscale.Instance{Vpc: &exoscale.InstanceVpc{
			ID:      exoscale.UUID("vpc"),
			Subnets: []exoscale.InstanceVpcSubnets{subnet},
		}}).HasError())

		_, ifaces, diags := decodeVPCBlock(ctx, model.VPC)
		require.False(t, diags.HasError())
		require.Len(t, ifaces, 1)
		return ifaces[0]
	}

	t.Run("explicit address drift", func(t *testing.T) {
		prior := iface6("a", "fd00::5", "fd00::5")
		got := simulateIPv6SubnetChange(t, prior, exoscale.InstanceVpcSubnets{ID: exoscale.UUID("a"), Ipv6: net.ParseIP("fd00::6")})

		require.Equal(t, "fd00::6", got.IPv6Address.ValueString())
		require.Equal(t, "fd00::6", got.IPv6AddressAllocated.ValueString())
		// The configured address no longer matches: it is planned again.
		require.False(t, vpcInterfaceUnchanged(got, prior))
	})

	t.Run("auto address drift", func(t *testing.T) {
		prior := iface6("a", "auto", "fd00::5")
		got := simulateIPv6SubnetChange(t, prior, exoscale.InstanceVpcSubnets{ID: exoscale.UUID("a"), Ipv6: net.ParseIP("fd00::6")})

		require.Equal(t, "auto", got.IPv6Address.ValueString())
		require.Equal(t, "fd00::6", got.IPv6AddressAllocated.ValueString())
		require.True(t, vpcInterfaceUnchanged(got, prior))
	})

	t.Run("no IPv6 block", func(t *testing.T) {
		got := simulateIPv6SubnetChange(t, iface6("a", "auto", ""), exoscale.InstanceVpcSubnets{ID: exoscale.UUID("a"), Ipv4: net.ParseIP("10.0.0.5")})

		require.Equal(t, "auto", got.IPv6Address.ValueString())
		require.True(t, got.IPv6AddressAllocated.IsNull())
		require.Equal(t, "10.0.0.5", got.IPv4AddressAllocated.ValueString())
	})
}

// TestNullUnknownVPC verifies that the state saved when Create fails half-way
// has no unknown VPC address left, which Terraform would refuse.
func TestNullUnknownVPC(t *testing.T) {
	ctx := context.Background()

	auto := iface6("a", "auto", "")
	auto.IPv6AddressAllocated = types.StringUnknown()
	explicit := iface6("b", "fd00::7", "fd00::7")

	list, diags := vpcList(ctx, types.StringValue("vpc"), []VPCInterfaceModel{auto, explicit})
	require.False(t, diags.HasError())

	model := nullUnknown(ctx, ResourceModel{VPC: list})

	value, err := model.VPC.ToTerraformValue(ctx)
	require.NoError(t, err)
	require.True(t, value.IsFullyKnown())

	_, ifaces, diags := decodeVPCBlock(ctx, model.VPC)
	require.False(t, diags.HasError())
	require.Len(t, ifaces, 2)
	require.True(t, ifaces[0].IPv4AddressAllocated.IsNull())
	require.True(t, ifaces[0].IPv6AddressAllocated.IsNull())
	require.Equal(t, "auto", ifaces[0].IPv6Address.ValueString())
	// The known values are kept.
	require.Equal(t, "fd00::7", ifaces[1].IPv6AddressAllocated.ValueString())
}
