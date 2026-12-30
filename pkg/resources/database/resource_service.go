package database

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	exoscale "github.com/exoscale/egoscale/v2"
	exoapi "github.com/exoscale/egoscale/v2/api"
	v3 "github.com/exoscale/egoscale/v3"

	"github.com/exoscale/terraform-provider-exoscale/pkg/config"
	providerConfig "github.com/exoscale/terraform-provider-exoscale/pkg/provider/config"
	"github.com/exoscale/terraform-provider-exoscale/pkg/utils"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &ServiceResource{}
var _ resource.ResourceWithImportState = &ServiceResource{}
var _ resource.ResourceWithModifyPlan = &ServiceResource{}

func NewServiceResource() resource.Resource {
	return &ServiceResource{}
}

// ServiceResource defines the DBaaS Service resource implementation.
type ServiceResource struct {
	client   *exoscale.Client
	clientV3 *v3.Client
	env      string
}

// ServiceResourceModel describes the generic DBaaS Service resource data model.
type ServiceResourceModel struct {
	Id                    types.String `tfsdk:"id"`
	CreatedAt             types.String `tfsdk:"created_at"`
	DiskSize              types.Int64  `tfsdk:"disk_size"`
	MaintenanceDOW        types.String `tfsdk:"maintenance_dow"`
	MaintenanceTime       types.String `tfsdk:"maintenance_time"`
	Name                  types.String `tfsdk:"name"`
	NodeCPUs              types.Int64  `tfsdk:"node_cpus"`
	NodeMemory            types.Int64  `tfsdk:"node_memory"`
	Nodes                 types.Int64  `tfsdk:"nodes"`
	Plan                  types.String `tfsdk:"plan"`
	State                 types.String `tfsdk:"state"`
	CA                    types.String `tfsdk:"ca_certificate"`
	TerminationProtection types.Bool   `tfsdk:"termination_protection"`
	Type                  types.String `tfsdk:"type"`
	UpdatedAt             types.String `tfsdk:"updated_at"`
	Zone                  types.String `tfsdk:"zone"`
	URI                   types.String `tfsdk:"uri"`

	Pg         *ResourcePgModel         `tfsdk:"pg"`
	Mysql      *ResourceMysqlModel      `tfsdk:"mysql"`
	Valkey     *ResourceValkeyModel     `tfsdk:"valkey"`
	Kafka      *ResourceKafkaModel      `tfsdk:"kafka"`
	Opensearch *ResourceOpensearchModel `tfsdk:"opensearch"`
	Grafana    *ResourceGrafanaModel    `tfsdk:"grafana"`
	Clickhouse *ResourceClickhouseModel `tfsdk:"clickhouse"`
	Thanos     *ResourceThanosModel     `tfsdk:"thanos"`

	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

func (r *ServiceResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dbaas"
}

func (r *ServiceResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage Exoscale [Database Services (DBaaS)](https://community.exoscale.com/product/dbaas/).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of this resource.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "The creation date of the database service.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"disk_size": schema.Int64Attribute{
				MarkdownDescription: "The disk size of the database service.",
				Computed:            true,
			},
			"maintenance_dow": schema.StringAttribute{
				MarkdownDescription: "The day of week to perform the automated database service maintenance (`never`, `monday`, `tuesday`, `wednesday`, `thursday`, `friday`, `saturday`, `sunday`).",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.String{
					stringvalidator.AlsoRequires(path.Expressions{
						path.MatchRoot("maintenance_time"),
					}...),
					stringvalidator.OneOf(
						"never",
						"monday",
						"tuesday",
						"wednesday",
						"thursday",
						"friday",
						"saturday",
						"sunday",
					),
				},
			},
			"maintenance_time": schema.StringAttribute{
				MarkdownDescription: "The time of day to perform the automated database service maintenance (`HH:MM:SS`)",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.String{
					stringvalidator.AlsoRequires(path.Expressions{
						path.MatchRoot("maintenance_dow"),
					}...),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "❗ The name of the database service.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"node_cpus": schema.Int64Attribute{
				MarkdownDescription: "The number of CPUs of the database service.",
				Computed:            true,
			},
			"node_memory": schema.Int64Attribute{
				MarkdownDescription: "The amount of memory of the database service.",
				Computed:            true,
			},
			"nodes": schema.Int64Attribute{
				MarkdownDescription: "The number of nodes of the database service.",
				Computed:            true,
			},
			"plan": schema.StringAttribute{
				MarkdownDescription: "The plan of the database service (use the [Exoscale CLI](https://github.com/exoscale/cli/) - `exo dbaas type show <TYPE> --plans` - for reference).",
				Required:            true,
			},
			"state": schema.StringAttribute{
				MarkdownDescription: "The current state of the database service.",
				Computed:            true,
			},
			"ca_certificate": schema.StringAttribute{
				MarkdownDescription: "CA Certificate required to reach a DBaaS service through a TLS-protected connection.",
				Computed:            true,
				Sensitive:           true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"termination_protection": schema.BoolAttribute{
				MarkdownDescription: "The database service protection boolean flag against termination/power-off.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "The type of the database service (`clickhouse`, `kafka`, `mysql`, `opensearch`, `pg`, `valkey`, `grafana`, `thanos`).",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.OneOf(ServicesList...),
				},
			},
			"updated_at": schema.StringAttribute{
				MarkdownDescription: "The date of the latest database service update.",
				Computed:            true,
			},
			"zone": schema.StringAttribute{
				MarkdownDescription: "❗ The Exoscale [Zone](https://www.exoscale.com/datacenters/) name.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.OneOf(config.Zones...),
				},
			},
			"uri": schema.StringAttribute{
				MarkdownDescription: "The service uri stripped from credentials",
				Computed:            true,
			},

			"grafana":    ResourceGrafanaSchema,
			"kafka":      ResourceKafkaSchema,
			"mysql":      ResourceMysqlSchema,
			"opensearch": ResourceOpensearchSchema,
			"pg":         ResourcePgSchema,
			"thanos":     ResourceThanosSchema,
			"valkey":     ResourceValkeySchema,
			"clickhouse": ResourceClickhouseSchema,
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.BlockAll(ctx),
		},
		Version: 1,
	}
}

func (r *ServiceResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	r.clientV3 = req.ProviderData.(*providerConfig.ExoscaleProviderConfig).ClientV3
	r.client = req.ProviderData.(*providerConfig.ExoscaleProviderConfig).ClientV2
	r.env = req.ProviderData.(*providerConfig.ExoscaleProviderConfig).Environment
}

// ModifyPlan reconciles attributes that the DBaaS API recomputes rather
// than the user fully controlling through config.
//
// ip_filter is handled by resolving it directly from config: the Update
// logic (see e.g. updateMysql) always sends an empty list when ip_filter is
// omitted, and sends the configured value otherwise. That's a fully
// deterministic function of config alone, so instead of guessing from the
// plan's default unknown value, we compute the same outcome here and set
// it directly - no comparison against state needed for this one.
//
// updated_at, disk_size, node_cpus, node_memory, nodes and state are
// different: the API bumps or transitions them as a side effect of any
// real update (e.g. a plan/tier resize), with no config-driven answer to
// resolve them to. Pin them to state only when nothing else is changing,
// including the resolved ip_filter. Otherwise mark them unknown so the
// real post-update values are accepted, even when the framework initially
// saw an unchanged plan and retained the previous values.
func (r *ServiceResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		// Create or destroy: nothing to reconcile against.
		return
	}

	var planData, stateData, configData ServiceResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &planData)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &stateData)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &configData)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// A known empty set, not null: the DBaaS API reports a cleared
	// ip_filter back as a non-nil, empty list, and the Update/Read logic
	// (e.g. updateMysql/readMysql) stores whatever the API reports, so a
	// known-empty set is what a real clear actually ends up producing in
	// state.
	// TODO(egoscale): ip-filter is `omitempty` in every UpdateDBAASService*Request
	// struct, so the empty set resolved below is dropped from the request body and
	// the API keeps the previous filter: clearing ip_filter shows a plan diff that
	// never applies. Once egoscale marks ip-filter as nullable (like feature-gates
	// on the sks cluster update) and the API treats null as "unchanged", the empty
	// list will be sent as [] and the clear will work.
	emptyIPFilter := types.SetValueMust(types.StringType, []attr.Value{})

	// Shallow-copy planData so we can resolve/neutralize fields for
	// comparison without mutating planData itself. The nested engine
	// blocks are pointers, so each one that's touched needs its own
	// shallow copy too, otherwise normalized.Mysql and planData.Mysql
	// would alias the same struct and mutating one would silently mutate
	// the other.
	normalized := planData
	if normalized.Mysql != nil && configData.Mysql != nil && configData.Mysql.IpFilter.IsNull() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("mysql").AtName("ip_filter"), emptyIPFilter)...)
		mysql := *normalized.Mysql
		mysql.IpFilter = emptyIPFilter
		normalized.Mysql = &mysql
	}
	if normalized.Pg != nil && configData.Pg != nil && configData.Pg.IpFilter.IsNull() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("pg").AtName("ip_filter"), emptyIPFilter)...)
		pg := *normalized.Pg
		pg.IpFilter = emptyIPFilter
		normalized.Pg = &pg
	}
	if normalized.Opensearch != nil && configData.Opensearch != nil && configData.Opensearch.IpFilter.IsNull() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("opensearch").AtName("ip_filter"), emptyIPFilter)...)
		opensearch := *normalized.Opensearch
		opensearch.IpFilter = emptyIPFilter
		normalized.Opensearch = &opensearch
	}
	if normalized.Kafka != nil && configData.Kafka != nil && configData.Kafka.IpFilter.IsNull() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("kafka").AtName("ip_filter"), emptyIPFilter)...)
		kafka := *normalized.Kafka
		kafka.IpFilter = emptyIPFilter
		normalized.Kafka = &kafka
	}
	if normalized.Grafana != nil && configData.Grafana != nil && configData.Grafana.IpFilter.IsNull() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("grafana").AtName("ip_filter"), emptyIPFilter)...)
		grafana := *normalized.Grafana
		grafana.IpFilter = emptyIPFilter
		normalized.Grafana = &grafana
	}
	if normalized.Valkey != nil && configData.Valkey != nil && configData.Valkey.IPFilter.IsNull() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("valkey").AtName("ip_filter"), emptyIPFilter)...)
		valkey := *normalized.Valkey
		valkey.IPFilter = emptyIPFilter
		normalized.Valkey = &valkey
	}
	if normalized.Clickhouse != nil && configData.Clickhouse != nil && configData.Clickhouse.IPFilter.IsNull() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("clickhouse").AtName("ip_filter"), emptyIPFilter)...)
		clickhouse := *normalized.Clickhouse
		clickhouse.IPFilter = emptyIPFilter
		normalized.Clickhouse = &clickhouse
	}
	if normalized.Thanos != nil && configData.Thanos != nil && configData.Thanos.IPFilter.IsNull() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("thanos").AtName("ip_filter"), emptyIPFilter)...)
		thanos := *normalized.Thanos
		thanos.IPFilter = emptyIPFilter
		normalized.Thanos = &thanos
	}
	if resp.Diagnostics.HasError() {
		return
	}

	normalized.UpdatedAt = stateData.UpdatedAt
	normalized.DiskSize = stateData.DiskSize
	normalized.NodeCPUs = stateData.NodeCPUs
	normalized.NodeMemory = stateData.NodeMemory
	normalized.Nodes = stateData.Nodes
	normalized.State = stateData.State
	normalized.URI = stateData.URI

	if !reflect.DeepEqual(normalized, stateData) {
		// Resolving ip_filter can introduce a change after framework unknown marking.
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("updated_at"), types.StringUnknown())...)
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("disk_size"), types.Int64Unknown())...)
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("node_cpus"), types.Int64Unknown())...)
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("node_memory"), types.Int64Unknown())...)
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("nodes"), types.Int64Unknown())...)
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("state"), types.StringUnknown())...)
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("uri"), types.StringUnknown())...)
		return
	}

	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("updated_at"), stateData.UpdatedAt)...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("disk_size"), stateData.DiskSize)...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("node_cpus"), stateData.NodeCPUs)...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("node_memory"), stateData.NodeMemory)...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("nodes"), stateData.Nodes)...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("state"), stateData.State)...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("uri"), stateData.URI)...)
}

func (r *ServiceResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		// SDKv2 to Framework migration requires state upgrade in database blocks
		// to remove array from database blocks.
		0: {
			PriorSchema: &schema.Schema{
				Attributes: map[string]schema.Attribute{
					"id":                     schema.StringAttribute{Computed: true},
					"created_at":             schema.StringAttribute{Computed: true},
					"disk_size":              schema.Int64Attribute{Computed: true},
					"maintenance_dow":        schema.StringAttribute{Computed: true, Optional: true},
					"maintenance_time":       schema.StringAttribute{Computed: true, Optional: true},
					"name":                   schema.StringAttribute{Required: true},
					"node_cpus":              schema.Int64Attribute{Computed: true},
					"node_memory":            schema.Int64Attribute{Computed: true},
					"nodes":                  schema.Int64Attribute{Computed: true},
					"plan":                   schema.StringAttribute{Required: true},
					"state":                  schema.StringAttribute{Computed: true},
					"ca_certificate":         schema.StringAttribute{Computed: true},
					"termination_protection": schema.BoolAttribute{Computed: true, Optional: true},
					"type":                   schema.StringAttribute{Required: true},
					"updated_at":             schema.StringAttribute{Computed: true},
					"zone":                   schema.StringAttribute{Required: true},
				},
				Blocks: map[string]schema.Block{
					"grafana": schema.ListNestedBlock{
						NestedObject: schema.NestedBlockObject{
							Attributes: ResourceGrafanaSchema.Attributes,
						},
					},
					"kafka": schema.ListNestedBlock{
						NestedObject: schema.NestedBlockObject{
							Attributes: ResourceKafkaSchema.Attributes,
						},
					},
					"mysql": schema.ListNestedBlock{
						NestedObject: schema.NestedBlockObject{
							Attributes: ResourceMysqlSchema.Attributes,
						},
					},
					"opensearch": schema.ListNestedBlock{
						NestedObject: schema.NestedBlockObject{
							Attributes: ResourceOpensearchSchema.Attributes,
						},
					},
					"pg": schema.ListNestedBlock{
						NestedObject: schema.NestedBlockObject{
							Attributes: ResourcePgSchema.Attributes,
						},
					},
					"valkey": schema.ListNestedBlock{
						NestedObject: schema.NestedBlockObject{
							Attributes: ResourceValkeySchema.Attributes,
						},
					},
					"clickhouse": schema.ListNestedBlock{
						NestedObject: schema.NestedBlockObject{
							Attributes: ResourceClickhouseSchema.Attributes,
						},
					},
					"thanos": schema.ListNestedBlock{
						NestedObject: schema.NestedBlockObject{
							Attributes: ResourceThanosSchema.Attributes,
						},
					},
					"timeouts": timeouts.BlockAll(ctx),
				},
			},
			StateUpgrader: func(
				ctx context.Context,
				req resource.UpgradeStateRequest,
				resp *resource.UpgradeStateResponse,
			) {
				priorState := struct {
					Id                    types.String              `tfsdk:"id"`
					CreatedAt             types.String              `tfsdk:"created_at"`
					DiskSize              types.Int64               `tfsdk:"disk_size"`
					MaintenanceDOW        types.String              `tfsdk:"maintenance_dow"`
					MaintenanceTime       types.String              `tfsdk:"maintenance_time"`
					Name                  types.String              `tfsdk:"name"`
					NodeCPUs              types.Int64               `tfsdk:"node_cpus"`
					NodeMemory            types.Int64               `tfsdk:"node_memory"`
					Nodes                 types.Int64               `tfsdk:"nodes"`
					Plan                  types.String              `tfsdk:"plan"`
					State                 types.String              `tfsdk:"state"`
					CA                    types.String              `tfsdk:"ca_certificate"`
					TerminationProtection types.Bool                `tfsdk:"termination_protection"`
					Type                  types.String              `tfsdk:"type"`
					UpdatedAt             types.String              `tfsdk:"updated_at"`
					Zone                  types.String              `tfsdk:"zone"`
					Pg                    []ResourcePgModel         `tfsdk:"pg"`
					Mysql                 []ResourceMysqlModel      `tfsdk:"mysql"`
					Valkey                []ResourceValkeyModel     `tfsdk:"valkey"`
					Kafka                 []ResourceKafkaModel      `tfsdk:"kafka"`
					Opensearch            []ResourceOpensearchModel `tfsdk:"opensearch"`
					Grafana               []ResourceGrafanaModel    `tfsdk:"grafana"`
					Clickhouse            []ResourceClickhouseModel `tfsdk:"clickhouse"`
					Thanos                []ResourceThanosModel     `tfsdk:"thanos"`
					Timeouts              timeouts.Value            `tfsdk:"timeouts"`
				}{}

				resp.Diagnostics.Append(req.State.Get(ctx, &priorState)...)
				if resp.Diagnostics.HasError() {
					return
				}

				upgradedStateData := ServiceResourceModel{
					Id:                    priorState.Id,
					CreatedAt:             priorState.CreatedAt,
					DiskSize:              priorState.DiskSize,
					MaintenanceDOW:        priorState.MaintenanceDOW,
					MaintenanceTime:       priorState.MaintenanceTime,
					Name:                  priorState.Name,
					NodeCPUs:              priorState.NodeCPUs,
					NodeMemory:            priorState.NodeMemory,
					Nodes:                 priorState.Nodes,
					Plan:                  priorState.Plan,
					State:                 priorState.State,
					CA:                    priorState.CA,
					TerminationProtection: priorState.TerminationProtection,
					Type:                  priorState.Type,
					UpdatedAt:             priorState.UpdatedAt,
					Zone:                  priorState.Zone,
					Timeouts:              priorState.Timeouts,
				}
				if len(priorState.Pg) > 0 {
					upgradedStateData.Pg = &priorState.Pg[0]
				}
				if len(priorState.Mysql) > 0 {
					upgradedStateData.Mysql = &priorState.Mysql[0]
				}
				if len(priorState.Valkey) > 0 {
					upgradedStateData.Valkey = &priorState.Valkey[0]
				}
				if len(priorState.Kafka) > 0 {
					upgradedStateData.Kafka = &priorState.Kafka[0]
				}
				if len(priorState.Opensearch) > 0 {
					upgradedStateData.Opensearch = &priorState.Opensearch[0]
				}
				if len(priorState.Grafana) > 0 {
					upgradedStateData.Grafana = &priorState.Grafana[0]
				}
				if len(priorState.Clickhouse) > 0 {
					upgradedStateData.Clickhouse = &priorState.Clickhouse[0]
				}
				if len(priorState.Thanos) > 0 {
					upgradedStateData.Thanos = &priorState.Thanos[0]
				}

				resp.Diagnostics.Append(resp.State.Set(ctx, upgradedStateData)...)
			},
		},
	}
}

func (r *ServiceResource) ValidateConfig(
	ctx context.Context,
	req resource.ValidateConfigRequest,
	resp *resource.ValidateConfigResponse,
) {
	// To prevent issues with import we require that the database block is defined for chosen database type.
	var dbType types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("type"), &dbType)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// If `type` is not configured, return as attribute validator will catch error.
	if dbType.IsNull() || dbType.IsUnknown() {
		return
	}

	var dbObj types.Object
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(dbType.ValueString()), &dbObj)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if dbObj.IsNull() || dbObj.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root(dbType.ValueString()),
			"Attribute is required",
			fmt.Sprintf("Attribute %q must be defined when database type is %q", dbType.ValueString(), dbType.ValueString()),
		)
	}
}

func (r *ServiceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data ServiceResourceModel

	// Read Terraform plan data into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Set timeout
	t, diags := data.Timeouts.Create(ctx, config.DefaultTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, t)
	defer cancel()

	data.Id = data.Name
	ctx = exoapi.WithEndpoint(ctx, exoapi.NewReqEndpoint(r.env, data.Zone.ValueString()))

	switch data.Type.ValueString() {
	case "pg":
		r.createPg(ctx, &data, &resp.Diagnostics)
	case "mysql":
		r.createMysql(ctx, &data, &resp.Diagnostics)
	case "valkey":
		r.createValkey(ctx, &data, &resp.Diagnostics)
	case "kafka":
		r.createKafka(ctx, &data, &resp.Diagnostics)
	case "opensearch":
		r.createOpensearch(ctx, &data, &resp.Diagnostics)
	case "grafana":
		r.createGrafana(ctx, &data, &resp.Diagnostics)
	case "clickhouse":
		r.createClickhouse(ctx, &data, &resp.Diagnostics)
	case "thanos":
		r.createThanos(ctx, &data, &resp.Diagnostics)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	// Save data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)

	tflog.Trace(ctx, "resource created", map[string]any{
		"id": data.Id,
	})
}

func (r *ServiceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	tflog.Debug(ctx, "beginning read")
	var data ServiceResourceModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Set timeout
	t, diags := data.Timeouts.Read(ctx, config.DefaultTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, t)
	defer cancel()

	data.Id = data.Name
	ctx = exoapi.WithEndpoint(ctx, exoapi.NewReqEndpoint(r.env, data.Zone.ValueString()))

	var clearState bool
	switch data.Type.ValueString() {
	case "pg":
		clearState = r.readPg(ctx, &data, &resp.Diagnostics)
	case "mysql":
		clearState = r.readMysql(ctx, &data, &resp.Diagnostics)
	case "valkey":
		clearState = r.readValkey(ctx, &data, &resp.Diagnostics)
	case "kafka":
		clearState = r.readKafka(ctx, &data, &resp.Diagnostics)
	case "opensearch":
		clearState = r.readOpensearch(ctx, &data, &resp.Diagnostics)
	case "grafana":
		clearState = r.readGrafana(ctx, &data, &resp.Diagnostics)
	case "clickhouse":
		clearState = r.readClickhouse(ctx, &data, &resp.Diagnostics)
	case "thanos":
		clearState = r.readThanos(ctx, &data, &resp.Diagnostics)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	if clearState {
		// Delete resource because it does not exits
		resp.State.RemoveResource(ctx)
	} else {
		// Save updated data into Terraform state
		resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	}
	tflog.Trace(ctx, "resource read done", map[string]any{
		"id": data.Id,
	})
}

func (r *ServiceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var stateData, planData ServiceResourceModel

	// Read Terraform plan data into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &planData)...)
	// Read Terraform state data (for comparison) into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &stateData)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Set timeout
	t, diags := stateData.Timeouts.Update(ctx, config.DefaultTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, t)
	defer cancel()

	ctx = exoapi.WithEndpoint(ctx, exoapi.NewReqEndpoint(r.env, planData.Zone.ValueString()))

	switch planData.Type.ValueString() {
	case "pg":
		r.updatePg(ctx, &stateData, &planData, &resp.Diagnostics)
	case "mysql":
		r.updateMysql(ctx, &stateData, &planData, &resp.Diagnostics)
	case "valkey":
		r.updateValkey(ctx, &stateData, &planData, &resp.Diagnostics)
	case "kafka":
		r.updateKafka(ctx, &stateData, &planData, &resp.Diagnostics)
	case "opensearch":
		r.updateOpensearch(ctx, &stateData, &planData, &resp.Diagnostics)
	case "grafana":
		r.updateGrafana(ctx, &stateData, &planData, &resp.Diagnostics)
	case "clickhouse":
		r.updateClickhouse(ctx, &stateData, &planData, &resp.Diagnostics)
	case "thanos":
		r.updateThanos(ctx, &stateData, &planData, &resp.Diagnostics)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &stateData)...)

	tflog.Trace(ctx, "resource updated", map[string]any{
		"id": stateData.Id,
	})
}

func (r *ServiceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data ServiceResourceModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Set timeout
	t, diags := data.Timeouts.Delete(ctx, config.DefaultTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, t)
	defer cancel()

	ctx = exoapi.WithEndpoint(ctx, exoapi.NewReqEndpoint(r.env, data.Zone.ValueString()))

	switch data.Type.ValueString() {
	case "kafka":
		client, err := utils.SwitchClientZone(ctx, r.clientV3, v3.ZoneName(data.Zone.ValueString()))
		if err != nil {
			resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to init client, got error: %s", err))
			return
		}
		if err := utils.Wait(ctx, client)(client.DeleteDBAASService(ctx, data.Id.ValueString())); err != nil {
			resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to delete database service kafka, got error: %s", err))
			return
		}

	case "clickhouse":
		client, err := utils.SwitchClientZone(ctx, r.clientV3, v3.ZoneName(data.Zone.ValueString()))
		if err != nil {
			resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to init client, got error: %s", err))
			return
		}

		if err := utils.Wait(ctx, client)(client.DeleteDBAASServiceClickhouse(ctx, data.Id.ValueString())); err != nil {
			resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to delete database service clickhouse, got error: %s", err))
			return
		}

	case "thanos":
		client, err := utils.SwitchClientZone(ctx, r.clientV3, v3.ZoneName(data.Zone.ValueString()))
		if err != nil {
			resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to init client, got error: %s", err))
			return
		}

		if err := utils.Wait(ctx, client)(client.DeleteDBAASServiceThanos(ctx, data.Id.ValueString())); err != nil {
			resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to delete database service thanos, got error: %s", err))
			return
		}

	default:
		err := r.client.DeleteDatabaseService(ctx, data.Zone.ValueString(), &exoscale.DatabaseService{Name: data.Id.ValueStringPointer()})
		if err != nil {
			resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to delete database service, got error: %s", err))
			return
		}
	}

	tflog.Trace(ctx, "resource deleted", map[string]any{
		"id": data.Id,
	})
}

func (r *ServiceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	idParts := strings.Split(req.ID, "@")

	if len(idParts) != 2 || idParts[0] == "" || idParts[1] == "" {
		resp.Diagnostics.AddError(
			"Unexpected Import Identifier",
			fmt.Sprintf("Expected import identifier with format: name@zone. Got: %q", req.ID),
		)
		return
	}

	var data ServiceResourceModel

	// Set timeouts (quirk https://github.com/hashicorp/terraform-plugin-framework-timeouts/issues/46)
	var timeouts timeouts.Value
	resp.Diagnostics.Append(resp.State.GetAttribute(ctx, path.Root("timeouts"), &timeouts)...)
	if resp.Diagnostics.HasError() {
		return
	}
	data.Timeouts = timeouts

	data.Id = types.StringValue(idParts[0])
	data.Name = types.StringValue(idParts[0])
	data.Zone = types.StringValue(idParts[1])

	ctx = exoapi.WithEndpoint(ctx, exoapi.NewReqEndpoint(r.env, data.Zone.ValueString()))

	services, err := r.client.ListDatabaseServices(ctx, data.Zone.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to list Database Services: %s", err))
		return
	}

	for _, s := range services {
		if *s.Name == data.Id.ValueString() {
			data.Type = types.StringPointerValue(s.Type)
			data.Plan = types.StringPointerValue(s.Plan)
			break
		}
	}

	// Save data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)

	tflog.Trace(ctx, "resource imported", map[string]any{
		"id": data.Id,
	})
}

// We're renaming `exoscale_dbaas` to `exoscale_dbaas“
type DeprecatedServiceResource struct {
	Resource *ServiceResource
}

func (d *DeprecatedServiceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	d.Resource.Create(ctx, req, resp)
}

func (d *DeprecatedServiceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	d.Resource.Delete(ctx, req, resp)
}

func (d *DeprecatedServiceResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	d.Resource.Metadata(ctx, req, resp)
	resp.TypeName = req.ProviderTypeName + "_database"
}

func (d *DeprecatedServiceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	d.Resource.Read(ctx, req, resp)
}

func (d *DeprecatedServiceResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	d.Resource.Schema(ctx, req, resp)
	resp.Schema.DeprecationMessage = "This resource is renamed to exoscale_dbaas, reimport it after renaming it"
	resp.Schema.MarkdownDescription = "❗This resource is deprecated and renamed to exoscale_dbaas, do not use it to create new resources❗\n" + resp.Schema.MarkdownDescription
}

func (d *DeprecatedServiceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	d.Resource.Update(ctx, req, resp)
}

func (r *DeprecatedServiceResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.Resource.Configure(ctx, req, resp)
}

func (r *DeprecatedServiceResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return r.Resource.UpgradeState(ctx)
}

func (r *DeprecatedServiceResource) ValidateConfig(
	ctx context.Context,
	req resource.ValidateConfigRequest,
	resp *resource.ValidateConfigResponse,
) {
	r.Resource.ValidateConfig(ctx, req, resp)
}

func (r *DeprecatedServiceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	r.Resource.ImportState(ctx, req, resp)
}

func DeprecatedNewResource() resource.Resource {
	return &DeprecatedServiceResource{
		Resource: &ServiceResource{},
	}
}
