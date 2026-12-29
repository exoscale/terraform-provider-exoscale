package database

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	v3 "github.com/exoscale/egoscale/v3"

	"github.com/exoscale/terraform-provider-exoscale/pkg/config"
	providerConfig "github.com/exoscale/terraform-provider-exoscale/pkg/provider/config"
	"github.com/exoscale/terraform-provider-exoscale/pkg/utils"
	"github.com/exoscale/terraform-provider-exoscale/pkg/validators"
)

const readReplicaIntegrationType = "read_replica"

var _ resource.Resource = &PGReadReplicaResource{}
var _ resource.ResourceWithImportState = &PGReadReplicaResource{}

func NewPGReadReplicaResource() resource.Resource {
	return &PGReadReplicaResource{}
}

type PGReadReplicaResource struct {
	client *v3.Client
}

type PGReadReplicaResourceModel struct {
	ID                    types.String   `tfsdk:"id"`
	Name                  types.String   `tfsdk:"name"`
	Zone                  types.String   `tfsdk:"zone"`
	SourceService         types.String   `tfsdk:"source_service"`
	Plan                  types.String   `tfsdk:"plan"`
	IPFilter              types.Set      `tfsdk:"ip_filter"`
	TerminationProtection types.Bool     `tfsdk:"termination_protection"`
	State                 types.String   `tfsdk:"state"`
	ReplicationStatus     types.String   `tfsdk:"replication_status"`
	ReplicationActive     types.Bool     `tfsdk:"replication_active"`
	CreatedAt             types.String   `tfsdk:"created_at"`
	URI                   types.String   `tfsdk:"uri"`
	Timeouts              timeouts.Value `tfsdk:"timeouts"`
}

func (r *PGReadReplicaResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	r.client = req.ProviderData.(*providerConfig.ExoscaleProviderConfig).ClientV3
}

func (r *PGReadReplicaResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dbaas_pg_read_replica"
}

func (r *PGReadReplicaResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage a read replica of an Exoscale [PostgreSQL Database Service](https://community.exoscale.com/product/dbaas/service-specific/postgresql/how-to/read-replicas/). " +
			"The replica is a PostgreSQL service of its own, kept current from `source_service` by streaming replication, and may live in another zone. " +
			"To promote it, run `exo dbaas read-replica promote`, then take it out of this resource with a `removed` block and import it as an `exoscale_dbaas` resource. " +
			"A replica promoted outside Terraform is dropped from the state, never destroyed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The name of the read replica service.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "❗ The name of the read replica service.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"zone": schema.StringAttribute{
				MarkdownDescription: "❗ The Exoscale [Zone](https://www.exoscale.com/datacenters/) of the read replica. It may differ from the zone of `source_service`.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.OneOf(config.Zones...),
				},
			},
			"source_service": schema.StringAttribute{
				MarkdownDescription: "❗ The name of the PostgreSQL service to replicate.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"plan": schema.StringAttribute{
				MarkdownDescription: "The plan of the read replica (`exo dbaas type show pg --plans` for reference).",
				Required:            true,
			},
			"ip_filter": schema.SetAttribute{
				ElementType:         types.StringType,
				MarkdownDescription: "A list of CIDR blocks to allow incoming connections from.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(validators.IsCIDRNetworkValidator{Min: 0, Max: 128}),
				},
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.UseStateForUnknown(),
				},
			},
			"termination_protection": schema.BoolAttribute{
				MarkdownDescription: "The termination protection of the read replica.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"state": schema.StringAttribute{
				MarkdownDescription: "The state of the read replica service.",
				Computed:            true,
			},
			"replication_status": schema.StringAttribute{
				MarkdownDescription: "The status of the replication from `source_service`, as the API reports it. It may read `starting` while the replica is current; `replication_active` says whether it replicates.",
				Computed:            true,
			},
			"replication_active": schema.BoolAttribute{
				MarkdownDescription: "Whether the replica is replicating from `source_service`.",
				Computed:            true,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "The creation date of the read replica.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"uri": schema.StringAttribute{
				MarkdownDescription: "The read replica's URI, stripped of credentials.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.BlockAll(ctx),
		},
	}
}

func (r *PGReadReplicaResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data PGReadReplicaResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	t, diags := data.Timeouts.Create(ctx, config.DefaultTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, t)
	defer cancel()

	client, err := utils.SwitchClientZone(ctx, r.client, v3.ZoneName(data.Zone.ValueString()))
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to init client, got error: %s", err))
		return
	}

	request := v3.CreateDBAASServicePGRequest{
		Plan: data.Plan.ValueString(),
		Integrations: []v3.CreateDBAASServicePGRequestIntegrations{
			{
				Type:          v3.CreateDBAASServicePGRequestIntegrationsTypeReadReplica,
				SourceService: v3.DBAASServiceName(data.SourceService.ValueString()),
			},
		},
	}

	if !data.IPFilter.IsUnknown() {
		request.IPFilter = setToStrings(ctx, data.IPFilter, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	if !data.TerminationProtection.IsUnknown() {
		request.TerminationProtection = data.TerminationProtection.ValueBoolPointer()
	}

	if err := utils.Wait(ctx, client)(client.CreateDBAASServicePG(ctx, data.Name.ValueString(), request)); err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to create read replica, got error: %s", err))
		return
	}

	service, err := waitForDBAASServiceReadyForFn(ctx, client.GetDBAASServicePG, data.Name.ValueString(), func(s *v3.DBAASServicePG) bool {
		return s.State == v3.EnumServiceStateRunning
	})
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to wait for read replica to be running, got error: %s", err))
		return
	}

	if findReadReplicaIntegration(data.Name.ValueString(), service.Integrations) == nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Service %q was created without a read replica integration", data.Name.ValueString()))
		return
	}

	data.ID = data.Name
	readPGReadReplica(ctx, service, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	tflog.Trace(ctx, "resource created", map[string]any{"id": data.ID.ValueString()})
}

func (r *PGReadReplicaResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data PGReadReplicaResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	t, diags := data.Timeouts.Read(ctx, config.DefaultTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, t)
	defer cancel()

	client, err := utils.SwitchClientZone(ctx, r.client, v3.ZoneName(data.Zone.ValueString()))
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to init client, got error: %s", err))
		return
	}

	service, err := client.GetDBAASServicePG(ctx, data.ID.ValueString())
	if errors.Is(err, v3.ErrNotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to read read replica, got error: %s", err))
		return
	}

	// Without its integration the service is no longer a replica: it was promoted. Dropping it
	// from the state, rather than planning a replacement, keeps Terraform from destroying what
	// may now be the primary.
	if findReadReplicaIntegration(data.ID.ValueString(), service.Integrations) == nil {
		resp.Diagnostics.AddWarning(
			"Read replica promoted",
			fmt.Sprintf("Service %q in zone %q is no longer a read replica, so it was removed from the state. Import it as an exoscale_dbaas resource to keep managing it.", data.ID.ValueString(), data.Zone.ValueString()),
		)
		resp.State.RemoveResource(ctx)
		return
	}

	readPGReadReplica(ctx, service, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *PGReadReplicaResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan PGReadReplicaResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	t, diags := plan.Timeouts.Update(ctx, config.DefaultTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, t)
	defer cancel()

	client, err := utils.SwitchClientZone(ctx, r.client, v3.ZoneName(state.Zone.ValueString()))
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to init client, got error: %s", err))
		return
	}

	// The API clears the IP filter when the field is left out, so it is always sent.
	ipFilter := plan.IPFilter
	if ipFilter.IsUnknown() {
		ipFilter = state.IPFilter
	}
	request := v3.UpdateDBAASServicePGRequest{
		IPFilter: setToStrings(ctx, ipFilter, &resp.Diagnostics),
	}
	if resp.Diagnostics.HasError() {
		return
	}

	if !plan.Plan.Equal(state.Plan) {
		request.Plan = plan.Plan.ValueString()
	}

	if !plan.TerminationProtection.IsUnknown() && !plan.TerminationProtection.Equal(state.TerminationProtection) {
		request.TerminationProtection = plan.TerminationProtection.ValueBoolPointer()
	}

	if err := utils.Wait(ctx, client)(client.UpdateDBAASServicePG(ctx, state.ID.ValueString(), request)); err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to update read replica, got error: %s", err))
		return
	}

	service, err := client.GetDBAASServicePG(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to read read replica, got error: %s", err))
		return
	}

	plan.ID = state.ID
	readPGReadReplica(ctx, service, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *PGReadReplicaResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data PGReadReplicaResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	t, diags := data.Timeouts.Delete(ctx, config.DefaultTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, t)
	defer cancel()

	client, err := utils.SwitchClientZone(ctx, r.client, v3.ZoneName(data.Zone.ValueString()))
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to init client, got error: %s", err))
		return
	}

	// Never delete a service that was promoted since the last refresh.
	service, err := client.GetDBAASServicePG(ctx, data.ID.ValueString())
	if errors.Is(err, v3.ErrNotFound) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to read read replica, got error: %s", err))
		return
	}
	if findReadReplicaIntegration(data.ID.ValueString(), service.Integrations) == nil {
		resp.Diagnostics.AddError(
			"Read replica promoted",
			fmt.Sprintf("Service %q in zone %q is no longer a read replica, so it was not deleted. Remove it from the state, and delete it as an exoscale_dbaas resource if that is what you want.", data.ID.ValueString(), data.Zone.ValueString()),
		)
		return
	}

	if err := utils.Wait(ctx, client)(client.DeleteDBAASServicePG(ctx, data.ID.ValueString())); err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to delete read replica, got error: %s", err))
		return
	}

	tflog.Trace(ctx, "resource deleted", map[string]any{"id": data.ID.ValueString()})
}

func (r *PGReadReplicaResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	name, zone, err := parseZonedImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Unexpected Import Identifier", fmt.Sprintf("Expected import identifier with format: name@zone. Got: %q", req.ID))
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), name)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), name)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("zone"), zone)...)
}

// findReadReplicaIntegration returns the integration that makes replicaName a read replica:
// the one of type read_replica whose destination is replicaName. On a primary, integrations
// point the other way, so this returns nil.
func findReadReplicaIntegration(replicaName string, integrations []v3.DBAASIntegration) *v3.DBAASIntegration {
	for i := range integrations {
		if integrations[i].Type == readReplicaIntegrationType && integrations[i].Dest == replicaName {
			return &integrations[i]
		}
	}
	return nil
}

func readPGReadReplica(ctx context.Context, service *v3.DBAASServicePG, data *PGReadReplicaResourceModel, diagnostics *diag.Diagnostics) {
	data.Name = types.StringValue(string(service.Name))
	data.Plan = types.StringValue(service.Plan)
	data.State = types.StringValue(string(service.State))
	data.CreatedAt = types.StringValue(service.CreatedAT.String())

	if integration := findReadReplicaIntegration(string(service.Name), service.Integrations); integration != nil {
		data.SourceService = types.StringValue(integration.Source)
		data.ReplicationStatus = types.StringValue(integration.Status)
		data.ReplicationActive = types.BoolValue(integration.ISActive != nil && *integration.ISActive)
	}

	ipFilter, dg := types.SetValueFrom(ctx, types.StringType, service.IPFilter)
	diagnostics.Append(dg...)
	data.IPFilter = ipFilter

	data.TerminationProtection = types.BoolPointerValue(service.TerminationProtection)

	data.URI = types.StringNull()
	if service.URI != "" {
		uri, err := uriWitoutCreds(&service.URI)
		if err != nil {
			diagnostics.AddError("Client Error", fmt.Sprintf("Unable to parse read replica URI, got error: %s", err))
			return
		}
		data.URI = types.StringPointerValue(uri)
	}
}

func setToStrings(ctx context.Context, set types.Set, diagnostics *diag.Diagnostics) []string {
	out := []string{}
	if set.IsNull() || set.IsUnknown() {
		return out
	}
	diagnostics.Append(set.ElementsAs(ctx, &out, false)...)
	return out
}
