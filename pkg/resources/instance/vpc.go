package instance

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"

	exoscale "github.com/exoscale/egoscale/v3"
	"github.com/exoscale/terraform-provider-exoscale/pkg/utils"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// vpcIPAuto lets the platform pick the IPv4 (or IPv6) address of a VPC
// interface.
const vpcIPAuto = "auto"

// VPCModel maps the `vpc` block of exoscale_compute_instance.
type VPCModel struct {
	ID         types.String `tfsdk:"id"`
	Interfaces types.List   `tfsdk:"interfaces"`
}

// Types returns nested data model types to be used for conversion.
func (m VPCModel) Types() map[string]attr.Type {
	return map[string]attr.Type{
		"id":         types.StringType,
		"interfaces": types.ListType{ElemType: vpcInterfaceType},
	}
}

// VPCInterfaceModel maps an element of `vpc.interfaces`.
type VPCInterfaceModel struct {
	SubnetID             types.String `tfsdk:"subnet_id"`
	IPv4Address          types.String `tfsdk:"ipv4_address"`
	IPv4AddressAllocated types.String `tfsdk:"ipv4_address_allocated"`
	IPv6Address          types.String `tfsdk:"ipv6_address"`
	IPv6AddressAllocated types.String `tfsdk:"ipv6_address_allocated"`
}

// Types returns nested data model types to be used for conversion.
func (m VPCInterfaceModel) Types() map[string]attr.Type {
	return map[string]attr.Type{
		"subnet_id":              types.StringType,
		"ipv4_address":           types.StringType,
		"ipv4_address_allocated": types.StringType,
		"ipv6_address":           types.StringType,
		"ipv6_address_allocated": types.StringType,
	}
}

var (
	vpcType          = types.ObjectType{AttrTypes: VPCModel{}.Types()}
	vpcInterfaceType = types.ObjectType{AttrTypes: VPCInterfaceModel{}.Types()}
)

// requestedIP returns the address to request when attaching an interface,
// nil letting the platform pick one (or none, if the subnet has no block of
// that address family).
func requestedIP(address types.String) net.IP {
	if address.IsNull() || address.IsUnknown() || address.ValueString() == vpcIPAuto {
		return nil
	}

	return net.ParseIP(address.ValueString())
}

// requestedIPv4 returns the IPv4 address to request when attaching the
// interface, nil letting the platform pick one.
func (m VPCInterfaceModel) requestedIPv4() net.IP {
	return requestedIP(m.IPv4Address)
}

// requestedIPv6 returns the IPv6 address to request when attaching the
// interface, nil letting the platform pick one.
func (m VPCInterfaceModel) requestedIPv6() net.IP {
	return requestedIP(m.IPv6Address)
}

// ipValue returns the (canonical) string value of an address allocated by
// the API, null if there is none.
func ipValue(ip net.IP) types.String {
	if ip == nil {
		return types.StringNull()
	}

	return types.StringValue(ip.String())
}

// ipOrAuto returns the address value describing an allocated address: the
// address itself, or "auto" when none is allocated.
func ipOrAuto(ip net.IP) types.String {
	if ip == nil {
		return types.StringValue(vpcIPAuto)
	}

	return types.StringValue(ip.String())
}

// canonicalIP returns the canonical form of a configured address (e.g.
// "fd00::1" for "fd00:0::0001"), so that it compares with the API ones.
func canonicalIP(address types.String) types.String {
	if ip := requestedIP(address); ip != nil {
		return types.StringValue(ip.String())
	}

	return address
}

// addressUnchanged tells whether the planned address describes the
// allocated one: the platform picks it ("auto", or null for an address
// unknown to the prior provider versions), or it is the same address.
func addressUnchanged(planned, allocated types.String) bool {
	if planned.IsUnknown() {
		return false
	}
	if planned.IsNull() || planned.ValueString() == vpcIPAuto {
		return true
	}

	ip := net.ParseIP(planned.ValueString())

	return ip != nil && ip.Equal(net.ParseIP(allocated.ValueString()))
}

// decodeVPCBlock decodes the `vpc` block: nil when there is none (or it is not
// known yet).
func decodeVPCBlock(ctx context.Context, list types.List) (*VPCModel, []VPCInterfaceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	if list.Length(basetypes.CollectionLengthOptions{
		UnhandledNullAsZero:    true,
		UnhandledUnknownAsZero: true,
	}) == 0 {
		return nil, nil, diags
	}

	var vpcs []VPCModel
	diags.Append(list.ElementsAs(ctx, &vpcs, false)...)
	if diags.HasError() {
		return nil, nil, diags
	}
	vpc := vpcs[0]

	var ifaces []VPCInterfaceModel
	if !vpc.Interfaces.IsNull() && !vpc.Interfaces.IsUnknown() {
		diags.Append(vpc.Interfaces.ElementsAs(ctx, &ifaces, false)...)
	}

	return &vpc, ifaces, diags
}

// vpcList encodes the `vpc` block, an empty list (no block) when vpcID is
// null.
func vpcList(ctx context.Context, vpcID types.String, ifaces []VPCInterfaceModel) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics

	if vpcID.IsNull() {
		return types.ListValueMust(vpcType, []attr.Value{}), diags
	}

	if ifaces == nil {
		ifaces = []VPCInterfaceModel{}
	}

	interfaces, dg := types.ListValueFrom(ctx, vpcInterfaceType, ifaces)
	diags.Append(dg...)
	if diags.HasError() {
		return types.ListValueMust(vpcType, []attr.Value{}), diags
	}

	list, dg := types.ListValueFrom(ctx, vpcType, []VPCModel{{ID: vpcID, Interfaces: interfaces}})
	diags.Append(dg...)

	return list, diags
}

// vpcInterfaceUnchanged tells whether the planned interface leaves the current
// one as is: same subnet, and same IPv4 and IPv6 addresses unless the platform
// picks them.
func vpcInterfaceUnchanged(current, planned VPCInterfaceModel) bool {
	if planned.SubnetID.IsUnknown() || !planned.SubnetID.Equal(current.SubnetID) {
		return false
	}

	return addressUnchanged(planned.IPv4Address, current.IPv4AddressAllocated) &&
		addressUnchanged(planned.IPv6Address, current.IPv6AddressAllocated)
}

// keptVPCInterfaces returns how many of the current interfaces are kept as
// they are. The interfaces are strictly ordered: from the first position at
// which the planned interface differs from the current one, every current
// interface is detached and every planned interface is (re)attached, in order.
func keptVPCInterfaces(current, planned []VPCInterfaceModel) int {
	kept := 0
	for kept < len(current) && kept < len(planned) && vpcInterfaceUnchanged(current[kept], planned[kept]) {
		kept++
	}

	return kept
}

// vpcChanges returns the interfaces to detach (from the current VPC) and to
// attach (to the planned one), in that order. A nil VPC is no VPC block.
func vpcChanges(
	currentVPC *VPCModel, current []VPCInterfaceModel,
	plannedVPC *VPCModel, planned []VPCInterfaceModel,
) (kept int, detach, attach []VPCInterfaceModel) {
	if currentVPC != nil && plannedVPC != nil && !plannedVPC.ID.IsUnknown() && plannedVPC.ID.Equal(currentVPC.ID) {
		kept = keptVPCInterfaces(current, planned)
	}

	if currentVPC != nil {
		detach = current[min(kept, len(current)):]
	}
	if plannedVPC != nil {
		attach = planned[min(kept, len(planned)):]
	}

	return kept, detach, attach
}

// describeVPCChanges describes for the user the attachments an update
// performs, "" if none.
func describeVPCChanges(kept int, detach, attach []VPCInterfaceModel) string {
	if len(detach) == 0 && len(attach) == 0 {
		return ""
	}

	address := func(requested, allocated types.String) string {
		if v := allocated; !v.IsNull() && !v.IsUnknown() && v.ValueString() != "" {
			return v.ValueString()
		}
		if v := requested; !v.IsNull() && !v.IsUnknown() && v.ValueString() != vpcIPAuto {
			return v.ValueString()
		}
		return vpcIPAuto
	}
	// The IPv6 address is only mentioned when there is one (or one is
	// requested), most subnets having no IPv6 block. Likewise, the IPv4 one is
	// left out when the interface is known to only have an IPv6 address.
	addresses := func(m VPCInterfaceModel) string {
		ipv4 := address(m.IPv4Address, m.IPv4AddressAllocated)
		if ipv6 := address(m.IPv6Address, m.IPv6AddressAllocated); ipv6 != vpcIPAuto {
			if ipv4 == vpcIPAuto && !m.IPv4AddressAllocated.IsUnknown() {
				return ipv6
			}
			return ipv4 + ", " + ipv6
		}
		return ipv4
	}

	reattached := map[string]bool{}
	for _, a := range attach {
		for _, d := range detach {
			if a.SubnetID.Equal(d.SubnetID) {
				reattached[d.SubnetID.ValueString()] = true
			}
		}
	}

	var lines []string
	for _, d := range detach {
		if !reattached[d.SubnetID.ValueString()] {
			lines = append(lines, fmt.Sprintf("detach subnet %s (%s)", d.SubnetID.ValueString(), addresses(d)))
		}
	}
	for i, a := range attach {
		verb := "attach"
		if reattached[a.SubnetID.ValueString()] {
			verb = "reattach"
		}
		lines = append(lines, fmt.Sprintf(
			"%s subnet %s as interfaces[%d] (%s)",
			verb, a.SubnetID.ValueString(), kept+i, addresses(a),
		))
	}

	return "The following VPC subnet attachments will be changed:\n  - " +
		strings.Join(lines, "\n  - ")
}

// isPublicAttachment tells whether an attachment has a public IPv4 or IPv6
// address.
func isPublicAttachment(subnet exoscale.InstanceVpcSubnets) bool {
	// The not-nil checks are needed because net.IP(nil).IsPrivate()
	// would just return false. An attachment without an IP is
	// an API bug and therefore should not be skipped and appear
	// to the user.
	return (subnet.Ipv4 != nil && !subnet.Ipv4.IsPrivate()) ||
		(subnet.Ipv6 != nil && !subnet.Ipv6.IsPrivate())
}

// vpcInterfacesFromAPI returns the VPC ID and the subnet attachments of the
// instance as known by the API. Attachments unmanaged by terraform
// default are left out.
func vpcInterfacesFromAPI(
	instance *exoscale.Instance,
	isManagedByTF func(subnetID string) bool,
) (string, []exoscale.InstanceVpcSubnets) {
	if instance.Vpc == nil {
		return "", nil
	}

	var subnets []exoscale.InstanceVpcSubnets
	for _, subnet := range instance.Vpc.Subnets {
		if isPublicAttachment(subnet) && (isManagedByTF == nil || !isManagedByTF(subnet.ID.String())) {
			continue
		}
		subnets = append(subnets, subnet)
	}

	return instance.Vpc.ID.String(), subnets
}

func hasSubnet(ifaces ...[]VPCInterfaceModel) func(string) bool {
	return func(subnetID string) bool {
		for _, list := range ifaces {
			for _, iface := range list {
				if iface.SubnetID.ValueString() == subnetID {
					return true
				}
			}
		}
		return false
	}
}

// interfacesFromAPI converts API attachments to interfaces. The IPv4 and
// IPv6 addresses of the matching prior interface are kept as long as they
// still describe the attachment (e.g. "auto"), the allocated ones (or "auto"
// when the subnet has no block of that address family) are used otherwise.
func interfacesFromAPI(subnets []exoscale.InstanceVpcSubnets, prior []VPCInterfaceModel) []VPCInterfaceModel {
	// A null prior address comes from a state written before the attribute
	// existed: no address was requested.
	priorAddress := func(v types.String) types.String {
		if v.IsNull() {
			return types.StringValue(vpcIPAuto)
		}
		return v
	}

	ifaces := make([]VPCInterfaceModel, len(subnets))
	for i, subnet := range subnets {
		ifaces[i] = VPCInterfaceModel{
			SubnetID:             types.StringValue(subnet.ID.String()),
			IPv4Address:          ipOrAuto(subnet.Ipv4),
			IPv4AddressAllocated: ipValue(subnet.Ipv4),
			IPv6Address:          ipOrAuto(subnet.Ipv6),
			IPv6AddressAllocated: ipValue(subnet.Ipv6),
		}

		for _, p := range prior {
			if vpcInterfaceUnchanged(ifaces[i], p) {
				ifaces[i].IPv4Address = priorAddress(p.IPv4Address)
				ifaces[i].IPv6Address = priorAddress(p.IPv6Address)
				break
			}
		}
	}

	return ifaces
}

// currentVPCInterfaces returns the interfaces the planned ones are compared
// to: the API attachments managed by Terraform (those in the state) or about
// to be (those in the plan), in interface order. Without an instance from the
// API, the state is used as is.
func currentVPCInterfaces(
	instance *exoscale.Instance,
	stateVPC *VPCModel,
	state, planned []VPCInterfaceModel,
) (*VPCModel, []VPCInterfaceModel) {
	if instance == nil {
		return stateVPC, state
	}

	vpcID, subnets := vpcInterfacesFromAPI(instance, hasSubnet(state, planned))
	if len(subnets) == 0 {
		return nil, nil
	}

	return &VPCModel{ID: types.StringValue(vpcID)}, interfacesFromAPI(subnets, state)
}

// refreshVPC sets the `vpc` block of the model from the API. The configured
// IP addresses are kept as long as they still describe the attachment.
func refreshVPC(ctx context.Context, model *ResourceModel, instance *exoscale.Instance) diag.Diagnostics {
	_, current, diags := decodeVPCBlock(ctx, model.VPC)
	if diags.HasError() {
		return diags
	}

	// Attachments hitherto unmanaged only show up once adopted.
	// (adopted means, the user created an element in `interfaces` for it)
	vpcID, subnets := vpcInterfacesFromAPI(instance, hasSubnet(current))
	if len(subnets) == 0 {
		model.VPC = types.ListValueMust(vpcType, []attr.Value{})
		return diags
	}

	ifaces := interfacesFromAPI(subnets, current)

	obj, dg := vpcList(ctx, types.StringValue(vpcID), ifaces)
	diags.Append(dg...)
	if !diags.HasError() {
		model.VPC = obj
	}

	return diags
}

// applyVPCComputed fills in the allocated IPv4 and IPv6 addresses left
// unknown by the plan.
func applyVPCComputed(ctx context.Context, model *ResourceModel, instance *exoscale.Instance) diag.Diagnostics {
	vpc, planned, diags := decodeVPCBlock(ctx, model.VPC)
	if diags.HasError() || vpc == nil {
		return diags
	}

	_, subnets := vpcInterfacesFromAPI(instance, func(string) bool { return true })
	for i := range planned {
		var attached *exoscale.InstanceVpcSubnets
		for j := range subnets {
			if subnets[j].ID.String() == planned[i].SubnetID.ValueString() {
				attached = &subnets[j]
				break
			}
		}

		if planned[i].IPv4AddressAllocated.IsUnknown() {
			planned[i].IPv4AddressAllocated = types.StringNull()
			if attached != nil {
				planned[i].IPv4AddressAllocated = ipValue(attached.Ipv4)
			}
		}
		if planned[i].IPv6AddressAllocated.IsUnknown() {
			planned[i].IPv6AddressAllocated = types.StringNull()
			if attached != nil {
				planned[i].IPv6AddressAllocated = ipValue(attached.Ipv6)
			}
		}
	}

	model.VPC, diags = vpcList(ctx, vpc.ID, planned)

	return diags
}

// planVPC fills in the allocated IPv4 and IPv6 addresses known at plan time, and
// returns a description of the attachment changes. instance is only needed
// (non-nil) when the plan adopts attachments missing from the state.
func planVPC(ctx context.Context, plan, state *ResourceModel, instance *exoscale.Instance) (string, diag.Diagnostics) {
	if plan.VPC.IsUnknown() {
		return "", nil
	}

	plannedVPC, planned, diags := decodeVPCBlock(ctx, plan.VPC)
	stateVPC, stateIfaces, dg := decodeVPCBlock(ctx, state.VPC)
	diags.Append(dg...)
	if diags.HasError() {
		return "", diags
	}
	currentVPC, current := currentVPCInterfaces(instance, stateVPC, stateIfaces, planned)

	kept, detach, attach := vpcChanges(currentVPC, current, plannedVPC, planned)

	if plannedVPC != nil && !plannedVPC.Interfaces.IsUnknown() {
		allocated := func(i int, requested, current types.String) types.String {
			switch {
			case i < kept:
				return current
			case requestedIP(requested) != nil:
				return canonicalIP(requested)
			default:
				return types.StringUnknown()
			}
		}
		for i := range planned {
			var currentIPv4, currentIPv6 types.String
			if i < kept {
				currentIPv4, currentIPv6 = current[i].IPv4AddressAllocated, current[i].IPv6AddressAllocated
			}
			planned[i].IPv4AddressAllocated = allocated(i, planned[i].IPv4Address, currentIPv4)
			planned[i].IPv6AddressAllocated = allocated(i, planned[i].IPv6Address, currentIPv6)
		}

		plan.VPC, dg = vpcList(ctx, plannedVPC.ID, planned)
		diags.Append(dg...)
		attach = planned[kept:]
	}

	return describeVPCChanges(kept, detach, attach), diags
}

// updateVPC detaches, then attaches the subnets for the instance to match
// the plan.
func updateVPC(
	ctx context.Context,
	client *exoscale.Client,
	instance *exoscale.Instance,
	plan, state *ResourceModel,
) diag.Diagnostics {
	plannedVPC, planned, diags := decodeVPCBlock(ctx, plan.VPC)
	stateVPC, stateIfaces, dg := decodeVPCBlock(ctx, state.VPC)
	diags.Append(dg...)
	if diags.HasError() {
		return diags
	}
	currentVPC, current := currentVPCInterfaces(instance, stateVPC, stateIfaces, planned)

	_, detach, attach := vpcChanges(currentVPC, current, plannedVPC, planned)

	// All the detachments come first, so that their IP addresses can be
	// reused by the attachments.
	for _, iface := range detach {
		err := utils.Wait(ctx, client)(client.DetachInstanceFromSubnet(
			ctx,
			exoscale.UUID(currentVPC.ID.ValueString()),
			exoscale.UUID(iface.SubnetID.ValueString()),
			exoscale.DetachInstanceFromSubnetRequest{Instance: &exoscale.InstanceRef{ID: instance.ID}},
		))
		if err != nil && !errors.Is(err, exoscale.ErrNotFound) {
			diags.AddError("unable to detach VPC subnet "+iface.SubnetID.ValueString(), err.Error())
			return diags
		}
	}

	for _, iface := range attach {
		err := utils.Wait(ctx, client)(client.AttachInstanceToSubnet(
			ctx,
			exoscale.UUID(plannedVPC.ID.ValueString()),
			exoscale.UUID(iface.SubnetID.ValueString()),
			exoscale.AttachInstanceToSubnetRequest{
				Instance: &exoscale.InstanceRef{ID: instance.ID},
				Ipv4:     iface.requestedIPv4(),
				Ipv6:     iface.requestedIPv6(),
			},
		))
		if err != nil {
			diags.AddError("unable to attach VPC subnet "+iface.SubnetID.ValueString(), err.Error())
			return diags
		}
	}

	return diags
}

// createInstanceRequestVpc returns the VPC attachments to request at the instance
// creation, nil if there are none.
func createInstanceRequestVpc(ctx context.Context, model *ResourceModel) (*exoscale.CreateInstanceRequestVpc, diag.Diagnostics) {
	vpc, ifaces, diags := decodeVPCBlock(ctx, model.VPC)
	if diags.HasError() || vpc == nil {
		return nil, diags
	}

	request := &exoscale.CreateInstanceRequestVpc{
		ID:      exoscale.UUID(vpc.ID.ValueString()),
		Subnets: make([]exoscale.CreateInstanceRequestVpcSubnets, len(ifaces)),
	}
	for i, iface := range ifaces {
		request.Subnets[i] = exoscale.CreateInstanceRequestVpcSubnets{
			ID:   exoscale.UUID(iface.SubnetID.ValueString()),
			Ipv4: iface.requestedIPv4(),
			Ipv6: iface.requestedIPv6(),
		}
	}

	return request, diags
}
