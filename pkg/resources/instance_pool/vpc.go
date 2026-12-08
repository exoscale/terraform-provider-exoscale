package instance_pool

import (
	"context"
	"net"
	"slices"
	"strings"

	exoscale "github.com/exoscale/egoscale/v3"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// VPCModel maps the `vpc` block of exoscale_instance_pool.
type VPCModel struct {
	ID        types.String `tfsdk:"id"`
	SubnetIDs types.List   `tfsdk:"subnet_ids"`
}

// Types returns nested data model types to be used for conversion.
func (m VPCModel) Types() map[string]attr.Type {
	return map[string]attr.Type{
		"id":         types.StringType,
		"subnet_ids": types.ListType{ElemType: types.StringType},
	}
}

var vpcType = types.ObjectType{AttrTypes: VPCModel{}.Types()}

// noVPC is the value of the `vpc` block when there is none.
func noVPC() types.List {
	return types.ListValueMust(vpcType, []attr.Value{})
}

// vpcSubnets decodes the `vpc` block: nil when there is none (or it is not
// known yet). The subnet IDs are in the configured order, unknown ones being
// left out.
func vpcSubnets(ctx context.Context, list types.List) (*VPCModel, []string, diag.Diagnostics) {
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

	var ids []string
	if !vpc.SubnetIDs.IsNull() && !vpc.SubnetIDs.IsUnknown() {
		var values []types.String
		diags.Append(vpc.SubnetIDs.ElementsAs(ctx, &values, false)...)
		for _, v := range values {
			if !v.IsUnknown() {
				ids = append(ids, v.ValueString())
			}
		}
	}

	return &vpc, ids, diags
}

// vpcList encodes the `vpc` block, an empty list (no block) when vpcID is
// empty.
func vpcList(ctx context.Context, vpcID string, subnetIDs []string) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics

	if vpcID == "" {
		return noVPC(), diags
	}

	if subnetIDs == nil {
		subnetIDs = []string{}
	}

	subnets, dg := types.ListValueFrom(ctx, types.StringType, subnetIDs)
	diags.Append(dg...)
	if diags.HasError() {
		return noVPC(), diags
	}

	list, dg := types.ListValueFrom(ctx, vpcType, []VPCModel{{ID: types.StringValue(vpcID), SubnetIDs: subnets}})
	diags.Append(dg...)

	return list, diags
}

// isPublicSubnet tells whether a subnet has public IPv4 addresses. The
// address space prevails: the IPv4 block is only checked without one, as a
// private subnet may use a non RFC 1918 block (e.g. 100.64.0.0/10).
func isPublicSubnet(subnet *exoscale.Subnet) bool {
	if subnet.AddressSpace != "" {
		return subnet.AddressSpace != exoscale.SubnetAddressSpacePrivate
	}

	// A subnet without a (valid) block is an API bug and therefore should
	// not be skipped and appear to the user.
	ip, _, err := net.ParseCIDR(subnet.Ipv4Block)

	return err == nil && !ip.IsPrivate()
}

// splitVisibleAndHiddenSubnets splits the subnets of the pool VPC as known by the API into
// the ones Terraform manages, and the ones it leaves alone: the subnets with
// public IPv4 addresses, unless 'isManaged' returns true for them (they are
// listed in the configuration or in the state).
func splitVisibleAndHiddenSubnets(
	vpc *exoscale.InstancePoolVpc,
	isManaged func(id string) bool,
	subnets map[string]*exoscale.Subnet,
) (visible, hidden []string) {
	if vpc == nil {
		return nil, nil
	}

	for _, subnet := range vpc.Subnets {
		id := subnet.ID.String()
		if isManaged(id) {
			visible = append(visible, id)
			continue
		}

		details, ok := subnets[id]
		if ok && isPublicSubnet(details) {
			hidden = append(hidden, id)
		} else {
			visible = append(visible, id)
		}
	}

	return visible, hidden
}

func getSubnets(ctx context.Context, client *exoscale.Client, vpc *exoscale.InstancePoolVpc) (map[string]*exoscale.Subnet, error) {
	if vpc == nil {
		return nil, nil
	}

	list, err := client.ListSubnets(ctx, vpc.ID)
	if err != nil {
		return nil, err
	}

	subnets := make(map[string]*exoscale.Subnet, len(list.Subnets))
	for _, s := range list.Subnets {
		subnets[s.ID.String()] = &exoscale.Subnet{
			ID:           s.ID,
			AddressSpace: exoscale.SubnetAddressSpace(s.AddressSpace),
			Ipv4Block:    s.Ipv4Block,
		}
	}

	return subnets, nil
}

// containsAny returns a function telling whether an ID is in one of the lists.
func containsAny(lists ...[]string) func(string) bool {
	return func(id string) bool {
		for _, list := range lists {
			if slices.Contains(list, id) {
				return true
			}
		}
		return false
	}
}

// vpcFromAPI returns the `vpc` block value for the VPC of the pool and the
// managed subnets, no block if there are none.
func vpcFromAPI(ctx context.Context, vpc *exoscale.InstancePoolVpc, visible []string) (types.List, diag.Diagnostics) {
	if vpc == nil || len(visible) == 0 {
		return noVPC(), nil
	}

	return vpcList(ctx, vpc.ID.String(), visible)
}

// poolVPCObject returns the `vpc` attribute of the data sources for the VPC
// of the pool, null if there is none. All the subnets are listed, public ones
// included: no state decides which are managed.
func poolVPCObject(ctx context.Context, vpc *exoscale.InstancePoolVpc) (types.Object, diag.Diagnostics) {
	if vpc == nil {
		return types.ObjectNull(vpcType.AttrTypes), nil
	}

	subnets, diags := types.ListValueFrom(ctx, types.StringType, poolSubnetIDs(vpc))
	if diags.HasError() {
		return types.ObjectNull(vpcType.AttrTypes), diags
	}

	obj, dg := types.ObjectValueFrom(ctx, vpcType.AttrTypes, VPCModel{
		ID:        types.StringValue(vpc.ID.String()),
		SubnetIDs: subnets,
	})
	diags.Append(dg...)

	return obj, diags
}

// subnetRefs converts subnet IDs to the subnet references of an API request,
// all of which are a struct holding only the subnet ID.
func subnetRefs[T ~struct {
	ID exoscale.UUID `json:"id" validate:"required"`
}](ids []string) []T {
	refs := make([]T, len(ids))
	for i, id := range ids {
		refs[i] = T{ID: exoscale.UUID(id)}
	}

	return refs
}

// createRequestVPC returns the VPC to request at the pool creation, nil if
// there is none.
func createRequestVPC(ctx context.Context, model *ResourceModel) (*exoscale.CreateInstancePoolRequestVpc, diag.Diagnostics) {
	vpc, ids, diags := vpcSubnets(ctx, model.VPC)
	if diags.HasError() || vpc == nil {
		return nil, diags
	}

	return &exoscale.CreateInstancePoolRequestVpc{
		ID:      exoscale.UUID(vpc.ID.ValueString()),
		Subnets: subnetRefs[exoscale.CreateInstancePoolRequestVpcSubnets](ids),
	}, diags
}

// updateRequestVPC returns the VPC to request at the pool update, nil if
// there is none: the API then detaches the pool from its VPC, so it must be
// sent along with every update. The API replaces all the subnets, so the
// unmanaged ones have to be sent in the request at their current position,
// so that they will not be detached or reattached.
func updateRequestVPC(
	ctx context.Context,
	model *ResourceModel,
	currentVPC *exoscale.InstancePoolVpc,
	hidden []string,
) (*exoscale.UpdateInstancePoolRequestVpc, diag.Diagnostics) {
	vpc, ids, diags := vpcSubnets(ctx, model.VPC)
	if diags.HasError() {
		return nil, diags
	}

	var vpcID exoscale.UUID
	switch {
	case vpc != nil:
		vpcID = exoscale.UUID(vpc.ID.ValueString())
	case len(hidden) > 0 && currentVPC != nil:
		// If there is no VPC block, there can still be an unmanaged public subnet attachment
		// and so we simply return to the API what we received.
		vpcID = currentVPC.ID
	default:
		// There is no VPC block (anymore) and there are no unmanaged/hidden attachments.
		// Therefore we can return nil, which will detach everything.
		return nil, diags
	}

	if currentVPC != nil && currentVPC.ID == vpcID {
		ids = pinHidden(poolSubnetIDs(currentVPC), containsAny(hidden), ids)
	}
	if len(ids) == 0 {
		return nil, diags
	}

	return &exoscale.UpdateInstancePoolRequestVpc{
		ID:      vpcID,
		Subnets: subnetRefs[exoscale.UpdateInstancePoolRequestVpcSubnets](ids),
	}, diags
}

// poolSubnetIDs returns the IDs of the subnets of the pool VPC, in the API
// order.
func poolSubnetIDs(vpc *exoscale.InstancePoolVpc) []string {
	if vpc == nil {
		return nil
	}

	ids := make([]string, len(vpc.Subnets))
	for i, subnet := range vpc.Subnets {
		ids[i] = subnet.ID.String()
	}

	return ids
}

// pinHidden returns the subnets to request for the planned ones: the hidden
// subnets of 'current' (see splitVisibleAndHiddenSubnets) keep their position, so that they
// will not be detached or reattached by the API. The 'planned' ones fill
// the other positions in order.
func pinHidden(current []string, isHidden func(string) bool, planned []string) []string {
	pinned := map[int]string{}
	for i, id := range current {
		if isHidden(id) {
			pinned[i] = id
		}
	}

	subnets := make([]string, 0, len(planned)+len(pinned))
	next := 0
	for i := 0; next < len(planned); i++ {
		if id, ok := pinned[i]; ok {
			subnets = append(subnets, id)
			delete(pinned, i)
			continue
		}
		subnets = append(subnets, planned[next])
		next++
	}

	// This loop makes sure that the remaining pinned subnets are appended to the list.
	// (the pinned hidden subnets are a subset of the 'current' state)
	for i := range current {
		if id, ok := pinned[i]; ok {
			subnets = append(subnets, id)
		}
	}

	return subnets
}

// keptSubnets returns how many of the current subnets are kept as they are.
// The subnets are strictly ordered: from the first position at which the
// planned subnet differs from the current one, every current subnet is
// detached and every planned subnet is (re)attached, in order.
func keptSubnets(current, planned []string) int {
	kept := 0
	for kept < len(current) && kept < len(planned) && current[kept] == planned[kept] {
		kept++
	}

	return kept
}

// vpcChanges returns the subnets to detach (from the current VPC) and to
// attach (to the planned one), in that order, and the position of the first
// attached one. A nil VPC is no VPC block.
func vpcChanges(
	currentVPC *VPCModel, current []string,
	plannedVPC *VPCModel, planned []string,
) (kept int, detach, attach []string) {
	if currentVPC != nil && plannedVPC != nil && currentVPC.ID.Equal(plannedVPC.ID) {
		kept = keptSubnets(current, planned)
	}

	if currentVPC != nil {
		detach = current[min(kept, len(current)):]
	}
	if plannedVPC != nil {
		attach = planned[min(kept, len(planned)):]
	}

	return kept, detach, attach
}

// unknownSubnet stands for a planned subnet whose ID is not known yet.
const unknownSubnet = ""

// describeVPCChanges describes for the user the attachments an update
// performs, "" if none. hidden tells the subnets not managed by Terraform.
func describeVPCChanges(detach, attach []string, hidden func(string) bool) string {
	if len(detach) == 0 && len(attach) == 0 {
		return ""
	}

	reattached := map[string]bool{}
	for _, a := range attach {
		for _, d := range detach {
			if a == d {
				reattached[d] = true
			}
		}
	}

	name := func(id string) string {
		switch {
		case id == unknownSubnet:
			return "(known after apply)"
		case hidden(id):
			return id + " (not managed by Terraform)"
		}
		return id
	}

	var lines []string
	for _, d := range detach {
		if !reattached[d] {
			lines = append(lines, "detach subnet "+name(d))
		}
	}
	for _, a := range attach {
		verb := "attach"
		if reattached[a] {
			verb = "reattach"
		}
		lines = append(lines, verb+" subnet "+name(a))
	}

	return "The following VPC subnet attachments of the managed instances will be changed:\n  - " +
		strings.Join(lines, "\n  - ")
}

// apiVPC is the VPC of the pool as known by the API.
type apiVPC struct {
	ID string
	// All the subnets, in the API order.
	All []string
	// The subnets left alone by Terraform (see splitVisibleAndHiddenSubnets).
	Hidden []string
}

// planVPC returns a description of the attachment changes of the plan, "" if
// there is none or if it is not known yet. The changes are relative to the
// state, or to current when it is not nil (see poolVPCForPlan): then the
// whole list of subnets of the pool is compared to the one requested (see
// updateRequestVPC), the hidden subnets included.
func planVPC(ctx context.Context, plan, state *ResourceModel, current *apiVPC) (string, diag.Diagnostics) {
	if plan.VPC.IsUnknown() {
		return "", nil
	}

	plannedVPC, planned, diags := vpcSubnets(ctx, plan.VPC)
	currentVPC, currentSubnets, dg := vpcSubnets(ctx, state.VPC)
	diags.Append(dg...)
	if diags.HasError() {
		return "", diags
	}
	hidden := containsAny()
	if current != nil {
		currentVPC, currentSubnets = nil, nil
		if len(current.All) > 0 {
			currentVPC = &VPCModel{ID: types.StringValue(current.ID)}
			currentSubnets = current.All
		}
		hidden = containsAny(current.Hidden)
	}

	// The subnets are not known yet (e.g. a for expression on resources yet
	// to create): neither are the changes.
	if plannedVPC != nil && plannedVPC.SubnetIDs.IsUnknown() {
		return "", diags
	}

	// Subnets yet to create (unknown IDs) keep their position, as
	// unknownSubnet: they differ from any current subnet. An unknown VPC ID
	// differs from the current one.
	if plannedVPC != nil {
		planned = planned[:0]
		for _, v := range plannedVPC.SubnetIDs.Elements() {
			id := unknownSubnet
			if s, ok := v.(types.String); ok && !s.IsUnknown() {
				id = s.ValueString()
			}
			planned = append(planned, id)
		}
	}

	// The hidden subnets are requested at their position in the same VPC,
	// even without a block.
	if current != nil && len(current.Hidden) > 0 {
		switch {
		case plannedVPC == nil:
			plannedVPC = currentVPC
			planned = pinHidden(current.All, hidden, nil)
		case plannedVPC.ID.Equal(currentVPC.ID):
			planned = pinHidden(current.All, hidden, planned)
		}
	}

	_, detach, attach := vpcChanges(currentVPC, currentSubnets, plannedVPC, planned)

	return describeVPCChanges(detach, attach, hidden), diags
}
