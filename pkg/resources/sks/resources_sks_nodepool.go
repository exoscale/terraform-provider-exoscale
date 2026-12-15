package sks

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	exoscale "github.com/exoscale/egoscale/v3"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/exoscale/terraform-provider-exoscale/pkg/config"
	providerConfig "github.com/exoscale/terraform-provider-exoscale/pkg/provider/config"
	"github.com/exoscale/terraform-provider-exoscale/pkg/utils"
)

const (
	defaultSKSNodepoolDiskSize       int64 = 50
	defaultSKSNodepoolInstancePrefix       = "pool"

	sksNodepoolAddonStorageLVM = "storage-lvm"
)

const markdownDescriptionNodepoolResource = `Manage Exoscale [Scalable Kubernetes Service (SKS)](https://community.exoscale.com/product/compute/containers/) Node Pools.

Corresponding data source: [exoscale_sks_nodepool](../data-sources/sks_nodepool.md).`

var _ resource.Resource = &ResourceNodepool{}
var _ resource.ResourceWithImportState = &ResourceNodepool{}
var _ resource.ResourceWithUpgradeState = &ResourceNodepool{}

type ResourceNodepool struct {
	client *exoscale.Client
}

func NewResourceNodepool() resource.Resource {
	return &ResourceNodepool{}
}

type kubeletGCModel struct {
	MinAge        types.String `tfsdk:"min_age"`
	HighThreshold types.Int64  `tfsdk:"high_threshold"`
	LowThreshold  types.Int64  `tfsdk:"low_threshold"`
}

func kubeletGCAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"min_age":        types.StringType,
		"high_threshold": types.Int64Type,
		"low_threshold":  types.Int64Type,
	}
}

type cpuManagerModel struct {
	Policy          types.String `tfsdk:"policy"`
	PolicyOptions   types.Set    `tfsdk:"policy_options"`
	ReconcilePeriod types.String `tfsdk:"reconcile_period"`
}

func cpuManagerAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"policy":           types.StringType,
		"policy_options":   types.SetType{ElemType: types.StringType},
		"reconcile_period": types.StringType,
	}
}

type reservedResourcesModel struct {
	CPU              types.String `tfsdk:"cpu"`
	EphemeralStorage types.String `tfsdk:"ephemeral_storage"`
	Memory           types.String `tfsdk:"memory"`
}

func reservedResourcesAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"cpu":               types.StringType,
		"ephemeral_storage": types.StringType,
		"memory":            types.StringType,
	}
}

type vpcModel struct {
	ID        types.String `tfsdk:"id"`
	SubnetIDs types.List   `tfsdk:"subnet_ids"`
}

func vpcAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"id":         types.StringType,
		"subnet_ids": types.ListType{ElemType: types.StringType},
	}
}

type ResourceNodepoolModel struct {
	ID                   types.String `tfsdk:"id"`
	ClusterID            types.String `tfsdk:"cluster_id"`
	Zone                 types.String `tfsdk:"zone"`
	AntiAffinityGroupIDs types.Set    `tfsdk:"anti_affinity_group_ids"`
	CreatedAt            types.String `tfsdk:"created_at"`
	CPUManager           types.Object `tfsdk:"cpu_manager"`
	DeployTargetID       types.String `tfsdk:"deploy_target_id"`
	Description          types.String `tfsdk:"description"`
	DiskSize             types.Int64  `tfsdk:"disk_size"`
	InstancePoolID       types.String `tfsdk:"instance_pool_id"`
	InstancePrefix       types.String `tfsdk:"instance_prefix"`
	InstanceType         types.String `tfsdk:"instance_type"`
	IPForwarding         types.Bool   `tfsdk:"ip_forwarding"`
	KubeletMaxPods       types.Int64  `tfsdk:"kubelet_max_pods"`
	KubeReserved         types.Object `tfsdk:"kube_reserved"`
	Labels               types.Map    `tfsdk:"labels"`
	Name                 types.String `tfsdk:"name"`
	NvidiaDraDriver      types.Bool   `tfsdk:"nvidia_dra_driver"`
	NvidiaMigProfile     types.String `tfsdk:"nvidia_mig_profile"`
	IPv6                 types.Bool   `tfsdk:"ipv6"`
	PrivateNetworkIDs    types.Set    `tfsdk:"private_network_ids"`
	SecurityGroupIDs     types.Set    `tfsdk:"security_group_ids"`
	Size                 types.Int64  `tfsdk:"size"`
	State                types.String `tfsdk:"state"`
	StorageLVM           types.Bool   `tfsdk:"storage_lvm"`
	SystemReserved       types.Object `tfsdk:"system_reserved"`
	Taints               types.Map    `tfsdk:"taints"`
	TemplateID           types.String `tfsdk:"template_id"`
	Version              types.String `tfsdk:"version"`

	KubeletImageGC types.Object `tfsdk:"kubelet_image_gc"`
	VPC            types.Object `tfsdk:"vpc"`

	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

func (r *ResourceNodepool) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sks_nodepool"
}

func (r *ResourceNodepool) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// Version 1: kubelet_image_gc moved from an SDKv2 TypeSet(MaxItems: 1)
		// (array-shaped in state) to a framework SingleNestedAttribute
		// (object-shaped). See UpgradeState below.
		Version: 1,

		Description:         "Manage Exoscale Scalable Kubernetes Service (SKS) Node Pools.",
		MarkdownDescription: markdownDescriptionNodepoolResource,

		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The SKS node pool ID.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"cluster_id": schema.StringAttribute{
				Description:         "❗ The parent exoscale_sks_cluster ID.",
				MarkdownDescription: "❗ The parent [exoscale_sks_cluster](./sks_cluster.md) ID.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"zone": schema.StringAttribute{
				Description:         "❗ The Exoscale zone name.",
				MarkdownDescription: "❗ The Exoscale [Zone](https://www.exoscale.com/datacenters/) name.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.OneOf(config.Zones...),
				},
			},
			"anti_affinity_group_ids": schema.SetAttribute{
				Description:         "A list of exoscale_anti_affinity_group (IDs) to be attached to the managed instances.",
				MarkdownDescription: "A list of [exoscale_anti_affinity_group](./anti_affinity_group.md) (IDs) to be attached to the managed instances.",
				ElementType:         types.StringType,
				Optional:            true,
			},
			"created_at": schema.StringAttribute{
				Description:         "The pool creation date.",
				MarkdownDescription: "The pool creation date.",
				Computed:            true,
			},
			"cpu_manager": schema.SingleNestedAttribute{
				Description:         "Configuration for this nodepool's CPU manager (kubelet settings). Removing the block clears the CPU manager settings on the nodepool.",
				MarkdownDescription: "Configuration for this nodepool's [CPU manager](https://kubernetes.io/docs/tasks/administer-cluster/cpu-manager-policy/) (kubelet settings). Removing the block clears the CPU manager settings on the nodepool.",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"policy": schema.StringAttribute{
						Description:         "The CPU management policy used by the kubelet ('static' grants exclusive CPUs to Guaranteed pods requesting integer CPU limits; 'none' does not).",
						MarkdownDescription: "The CPU management policy used by the kubelet (`static` grants exclusive CPUs to [Guaranteed](https://kubernetes.io/docs/concepts/workloads/pods/pod-qos/) pods requesting integer CPU limits; `none` does not).",
						Optional:            true,
						Computed:            true,
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.UseStateForUnknown(),
						},
						Validators: []validator.String{
							stringvalidator.OneOf("static", "none"),
						},
					},
					"policy_options": schema.SetAttribute{
						Description:         "CPU manager policy options refining the behavior of the 'static' policy (only valid with 'static').",
						MarkdownDescription: "CPU manager policy options refining the behavior of the `static` policy (only valid with `static`).",
						ElementType:         types.StringType,
						Optional:            true,
						Computed:            true,
						PlanModifiers: []planmodifier.Set{
							setplanmodifier.UseStateForUnknown(),
						},
					},
					"reconcile_period": schema.StringAttribute{
						Description:         "The CPU manager reconcile period used by the kubelet (k8s duration format, e.g. '10s').",
						MarkdownDescription: "The CPU manager reconcile period used by the kubelet (k8s duration format, e.g. `10s`).",
						Optional:            true,
						Computed:            true,
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.UseStateForUnknown(),
						},
					},
				},
			},
			"deploy_target_id": schema.StringAttribute{
				Description:         "A deploy target ID.",
				MarkdownDescription: "A deploy target ID.",
				Optional:            true,
			},
			"description": schema.StringAttribute{
				Description:         "A free-form text describing the pool.",
				MarkdownDescription: "A free-form text describing the pool.",
				Optional:            true,
			},
			"disk_size": schema.Int64Attribute{
				Description:         "The managed instances disk size (GiB; default: '50').",
				MarkdownDescription: "The managed instances disk size (GiB; default: `50`).",
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(defaultSKSNodepoolDiskSize),
			},
			"instance_pool_id": schema.StringAttribute{
				Description:         "The underlying exoscale_instance_pool ID.",
				MarkdownDescription: "The underlying [exoscale_instance_pool](./instance_pool.md) ID.",
				Computed:            true,
			},
			"instance_prefix": schema.StringAttribute{
				Description:         "The string used to prefix the managed instances name (default 'pool').",
				MarkdownDescription: "The string used to prefix the managed instances name (default `pool`).",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(defaultSKSNodepoolInstancePrefix),
			},
			"instance_type": schema.StringAttribute{
				Description:         "The managed compute instances type ('<family>.<size>', e.g. 'standard.medium'; use the Exoscale CLI - 'exo compute instance-type list' - for the list of available types).",
				MarkdownDescription: "The managed compute instances type (`<family>.<size>`, e.g. `standard.medium`; use the [Exoscale CLI](https://github.com/exoscale/cli/) - `exo compute instance-type list` - for the list of available types).",
				Required:            true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(`\.`), `invalid value, expected format "FAMILY.SIZE"`),
				},
			},
			"ip_forwarding": schema.BoolAttribute{
				Description:         "Allow the managed instances to act as routers in their VPC (boolean; default: 'false'). A change only applies to the instances created afterwards.",
				MarkdownDescription: "Allow the managed instances to act as routers in their VPC (boolean; default: `false`). A change only applies to the instances created afterwards.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"kubelet_image_gc": schema.SingleNestedAttribute{
				Description:         "Configuration for this nodepool's kubelet image garbage collector.",
				MarkdownDescription: "Configuration for this nodepool's kubelet image garbage collector.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.UseStateForUnknown(),
				},
				Attributes: map[string]schema.Attribute{
					"min_age": schema.StringAttribute{
						Description:         "The minimum age for an unused image before it is garbage collected (k8s duration format, eg. 1h)",
						MarkdownDescription: "The minimum age for an unused image before it is garbage collected (k8s duration format, eg. 1h)",
						Optional:            true,
						Computed:            true,
					},
					"high_threshold": schema.Int64Attribute{
						Description:         "The percent of disk usage after which image garbage collection is always run",
						MarkdownDescription: "The percent of disk usage after which image garbage collection is always run",
						Optional:            true,
						Computed:            true,
					},
					"low_threshold": schema.Int64Attribute{
						Description:         "The percent of disk usage before which image garbage collection is never run",
						MarkdownDescription: "The percent of disk usage before which image garbage collection is never run",
						Optional:            true,
						Computed:            true,
					},
				},
			},
			"kubelet_max_pods": schema.Int64Attribute{
				Description:         "The maximum number of pods per node (default is 110).",
				MarkdownDescription: "The maximum number of pods per node (default is 110).",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"kube_reserved": schema.SingleNestedAttribute{
				Description:         "Resources reserved for kube components. Removing the block clears the reservations on the nodepool.",
				MarkdownDescription: "Resources reserved for [kube components](https://kubernetes.io/docs/tasks/administer-cluster/reserve-compute-resources/). Removing the block clears the reservations on the nodepool.",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"cpu": schema.StringAttribute{
						Description:         "The CPU reservation, e.g. '200m'.",
						MarkdownDescription: "The CPU reservation, e.g. `200m`.",
						Optional:            true,
						Computed:            true,
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.UseStateForUnknown(),
						},
					},
					"ephemeral_storage": schema.StringAttribute{
						Description:         "The ephemeral storage reservation, e.g. '1Gi'.",
						MarkdownDescription: "The ephemeral storage reservation, e.g. `1Gi`.",
						Optional:            true,
						Computed:            true,
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.UseStateForUnknown(),
						},
					},
					"memory": schema.StringAttribute{
						Description:         "The memory reservation, e.g. '512Mi'.",
						MarkdownDescription: "The memory reservation, e.g. `512Mi`.",
						Optional:            true,
						Computed:            true,
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.UseStateForUnknown(),
						},
					},
				},
			},
			"labels": schema.MapAttribute{
				Description:         "A map of key/value labels.",
				MarkdownDescription: "A map of key/value labels.",
				ElementType:         types.StringType,
				Optional:            true,
			},
			"name": schema.StringAttribute{
				Description:         "The SKS node pool name.",
				MarkdownDescription: "The SKS node pool name.",
				Required:            true,
			},
			"nvidia_dra_driver": schema.BoolAttribute{
				Description:         "Expose the managed GPUs with the NVIDIA Dynamic Resource Allocation (DRA) driver instead of the NVIDIA device plugin (boolean; default: 'false'). Requires a GPU instance type and Kubernetes 1.34 or later.",
				MarkdownDescription: "Expose the managed GPUs with the NVIDIA [Dynamic Resource Allocation (DRA)](https://kubernetes.io/docs/concepts/scheduling-eviction/dynamic-resource-allocation/) driver instead of the NVIDIA device plugin (boolean; default: `false`). Requires a GPU instance type and Kubernetes 1.34 or later.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"nvidia_mig_profile": schema.StringAttribute{
				Description: "The NVIDIA Multi-Instance GPU (MIG) profile to enable on the managed GPUs. " +
					"The GPU family is inferred from 'instance_type': 'gpua30.*' accepts '2g.12gb', '1g.6gb+me', '1g.6gb', '2g.12gb+me', '4g.24gb'; " +
					"'gpurtx6000pro.*' accepts '1g.24gb-me', '1g.24gb', '2g.48gb-me', '2g.48gb', '4g.96gb+gfx', '1g.24gb+me', '2g.48gb+me.all', '1g.24gb+gfx', '1g.24gb+me.all', '4g.96gb', '2g.48gb+gfx'.",
				MarkdownDescription: "The NVIDIA [Multi-Instance GPU (MIG)](https://docs.nvidia.com/datacenter/tesla/mig-user-guide/) profile to enable on the managed GPUs. " +
					"The GPU family is inferred from `instance_type`: `gpua30.*` accepts `2g.12gb`, `1g.6gb+me`, `1g.6gb`, `2g.12gb+me`, `4g.24gb`; " +
					"`gpurtx6000pro.*` accepts `1g.24gb-me`, `1g.24gb`, `2g.48gb-me`, `2g.48gb`, `4g.96gb+gfx`, `1g.24gb+me`, `2g.48gb+me.all`, `1g.24gb+gfx`, `1g.24gb+me.all`, `4g.96gb`, `2g.48gb+gfx`.",
				Optional: true,
			},
			"ipv6": schema.BoolAttribute{
				Description:         "Enable IPV6 for the nodepool nodes",
				MarkdownDescription: "Enable IPV6 for the nodepool nodes",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"private_network_ids": schema.SetAttribute{
				Description:         "A list of exoscale_private_network (IDs) to be attached to the managed instances. Private Networks are deprecated in favor of VPC.",
				MarkdownDescription: "A list of [exoscale_private_network](./private_network.md) (IDs) to be attached to the managed instances. Private Networks are deprecated in favor of [VPC](https://community.exoscale.com/product/networking/vpc/).",
				ElementType:         types.StringType,
				Optional:            true,
			},
			"security_group_ids": schema.SetAttribute{
				Description:         "A list of [exoscale_security_group](./security_group.md) (IDs) to be attached to the managed instances.",
				MarkdownDescription: "A list of exoscale_security_group (IDs) to be attached to the managed instances.",
				ElementType:         types.StringType,
				Optional:            true,
			},
			"size": schema.Int64Attribute{
				Required: true,
			},
			"state": schema.StringAttribute{
				Description:         "The current pool state.",
				MarkdownDescription: "The current pool state.",
				Computed:            true,
			},
			"storage_lvm": schema.BoolAttribute{
				Description:         "Create nodes with non-standard partitioning for persistent storage (requires min 100G of disk space) (may only be set at creation time).",
				MarkdownDescription: "Create nodes with non-standard partitioning for persistent storage (requires min 100G of disk space) (may only be set at creation time).",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"system_reserved": schema.SingleNestedAttribute{
				Description:         "Resources reserved for system components. Removing the block clears the reservations on the nodepool.",
				MarkdownDescription: "Resources reserved for [system components](https://kubernetes.io/docs/tasks/administer-cluster/reserve-compute-resources/). Removing the block clears the reservations on the nodepool.",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"cpu": schema.StringAttribute{
						Description:         "The CPU reservation, e.g. '200m'.",
						MarkdownDescription: "The CPU reservation, e.g. `200m`.",
						Optional:            true,
						Computed:            true,
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.UseStateForUnknown(),
						},
					},
					"ephemeral_storage": schema.StringAttribute{
						Description:         "The ephemeral storage reservation, e.g. '1Gi'.",
						MarkdownDescription: "The ephemeral storage reservation, e.g. `1Gi`.",
						Optional:            true,
						Computed:            true,
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.UseStateForUnknown(),
						},
					},
					"memory": schema.StringAttribute{
						Description:         "The memory reservation, e.g. '512Mi'.",
						MarkdownDescription: "The memory reservation, e.g. `512Mi`.",
						Optional:            true,
						Computed:            true,
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.UseStateForUnknown(),
						},
					},
				},
			},
			"taints": schema.MapAttribute{
				Description:         `A map of key/value Kubernetes taints ('taints = { <key> = "<value>:<effect>" }').`,
				MarkdownDescription: `A map of key/value Kubernetes [taints](https://kubernetes.io/docs/concepts/scheduling-eviction/taint-and-toleration/) ('taints = { <key> = "<value>:<effect>" }').`,
				ElementType:         types.StringType,
				Optional:            true,
			},
			"template_id": schema.StringAttribute{
				Description:         "The managed instances template ID.",
				MarkdownDescription: "The managed instances template ID.",
				Computed:            true,
			},
			"version": schema.StringAttribute{
				Description:         "The managed instances version.",
				MarkdownDescription: "The managed instances version.",
				Computed:            true,
			},
			"vpc": schema.SingleNestedAttribute{
				Description:         "The VPC to attach the managed instances to. Removing it detaches them from the VPC.",
				MarkdownDescription: "The [VPC](https://community.exoscale.com/product/networking/vpc/) to attach the managed instances to. Removing it detaches them from the VPC.",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"id": schema.StringAttribute{
						Description:         "The exoscale_vpc (ID) the subnets belong to.",
						MarkdownDescription: "The [exoscale_vpc](./vpc.md) (ID) the subnets belong to.",
						Required:            true,
					},
					"subnet_ids": schema.ListAttribute{
						Description:         "A list of exoscale_vpc_subnet (IDs) to attach the managed instances to, in this order.",
						MarkdownDescription: "A list of [exoscale_vpc_subnet](./vpc_subnet.md) (IDs) to attach the managed instances to, in this order.",
						ElementType:         types.StringType,
						Required:            true,
						Validators: []validator.List{
							listvalidator.SizeAtLeast(1),
							listvalidator.UniqueValues(),
						},
					},
				},
			},
		},

		Blocks: map[string]schema.Block{
			"timeouts": timeouts.BlockAll(ctx),
		},
	}
}

func (r *ResourceNodepool) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	r.client = req.ProviderData.(*providerConfig.ExoscaleProviderConfig).ClientV3
}

func (r *ResourceNodepool) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	idParts := strings.SplitN(req.ID, "@", 2)
	if len(idParts) != 2 || idParts[0] == "" || idParts[1] == "" {
		resp.Diagnostics.AddError(
			"invalid import ID",
			fmt.Sprintf(`invalid ID %q, expected format "<CLUSTER-ID>/<NODEPOOL-ID>@<ZONE>"`, req.ID),
		)
		return
	}

	zone := idParts[1]
	if !slices.Contains(config.Zones, zone) {
		resp.Diagnostics.AddError("invalid value", "zone must be a valid exoscale zone")
		return
	}

	clusterAndNodepool := strings.SplitN(idParts[0], "/", 2)
	if len(clusterAndNodepool) != 2 || clusterAndNodepool[0] == "" || clusterAndNodepool[1] == "" {
		resp.Diagnostics.AddError(
			"invalid import ID",
			fmt.Sprintf(`invalid ID %q, expected format "<CLUSTER-ID>/<NODEPOOL-ID>@<ZONE>"`, req.ID),
		)
		return
	}
	clusterID, nodepoolID := clusterAndNodepool[0], clusterAndNodepool[1]

	// Set timeouts (quirk https://github.com/hashicorp/terraform-plugin-framework-timeouts/issues/46)
	var t timeouts.Value
	resp.Diagnostics.Append(resp.State.GetAttribute(ctx, path.Root("timeouts"), &t)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &ResourceNodepoolModel{
		ID:                   types.StringValue(nodepoolID),
		ClusterID:            types.StringValue(clusterID),
		Zone:                 types.StringValue(zone),
		Labels:               types.MapNull(types.StringType),
		Taints:               types.MapNull(types.StringType),
		AntiAffinityGroupIDs: types.SetNull(types.StringType),
		PrivateNetworkIDs:    types.SetNull(types.StringType),
		SecurityGroupIDs:     types.SetNull(types.StringType),
		CPUManager:           types.ObjectNull(cpuManagerAttrTypes()),
		KubeReserved:         types.ObjectNull(reservedResourcesAttrTypes()),
		SystemReserved:       types.ObjectNull(reservedResourcesAttrTypes()),
		KubeletImageGC:       types.ObjectNull(kubeletGCAttrTypes()),
		VPC:                  types.ObjectNull(vpcAttrTypes()),
		Timeouts:             t,
	})...)
}

// resourceNodepoolModelV0 mirrors the schema this resource had at version 0:
type resourceNodepoolModelV0 struct {
	ID                   types.String     `tfsdk:"id"`
	ClusterID            types.String     `tfsdk:"cluster_id"`
	Zone                 types.String     `tfsdk:"zone"`
	AntiAffinityGroupIDs types.Set        `tfsdk:"anti_affinity_group_ids"`
	CreatedAt            types.String     `tfsdk:"created_at"`
	DeployTargetID       types.String     `tfsdk:"deploy_target_id"`
	Description          types.String     `tfsdk:"description"`
	DiskSize             types.Int64      `tfsdk:"disk_size"`
	InstancePoolID       types.String     `tfsdk:"instance_pool_id"`
	InstancePrefix       types.String     `tfsdk:"instance_prefix"`
	InstanceType         types.String     `tfsdk:"instance_type"`
	KubeletImageGC       []kubeletGCModel `tfsdk:"kubelet_image_gc"`
	KubeletMaxPods       types.Int64      `tfsdk:"kubelet_max_pods"`
	Labels               types.Map        `tfsdk:"labels"`
	Name                 types.String     `tfsdk:"name"`
	NvidiaMigProfile     types.String     `tfsdk:"nvidia_mig_profile"`
	IPv6                 types.Bool       `tfsdk:"ipv6"`
	PrivateNetworkIDs    types.Set        `tfsdk:"private_network_ids"`
	SecurityGroupIDs     types.Set        `tfsdk:"security_group_ids"`
	Size                 types.Int64      `tfsdk:"size"`
	State                types.String     `tfsdk:"state"`
	StorageLVM           types.Bool       `tfsdk:"storage_lvm"`
	Taints               types.Map        `tfsdk:"taints"`
	TemplateID           types.String     `tfsdk:"template_id"`
	Version              types.String     `tfsdk:"version"`

	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

func (r *ResourceNodepool) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		// SDKv2 to Framework migration: kubelet_image_gc was stored as an
		// array (SDKv2 TypeSet(MaxItems: 1)); it is now a single object
		// attribute. Every other attribute is byte-compatible as-is.
		0: {
			PriorSchema: &schema.Schema{
				Attributes: map[string]schema.Attribute{
					"id":                      schema.StringAttribute{Computed: true},
					"cluster_id":              schema.StringAttribute{Required: true},
					"zone":                    schema.StringAttribute{Required: true},
					"anti_affinity_group_ids": schema.SetAttribute{ElementType: types.StringType, Optional: true},
					"created_at":              schema.StringAttribute{Computed: true},
					"deploy_target_id":        schema.StringAttribute{Optional: true},
					"description":             schema.StringAttribute{Optional: true},
					"disk_size":               schema.Int64Attribute{Optional: true, Computed: true},
					"instance_pool_id":        schema.StringAttribute{Computed: true},
					"instance_prefix":         schema.StringAttribute{Optional: true, Computed: true},
					"instance_type":           schema.StringAttribute{Required: true},
					"kubelet_max_pods":        schema.Int64Attribute{Optional: true, Computed: true},
					"labels":                  schema.MapAttribute{ElementType: types.StringType, Optional: true},
					"name":                    schema.StringAttribute{Required: true},
					"nvidia_mig_profile":      schema.StringAttribute{Optional: true},
					"ipv6":                    schema.BoolAttribute{Optional: true, Computed: true},
					"private_network_ids":     schema.SetAttribute{ElementType: types.StringType, Optional: true},
					"security_group_ids":      schema.SetAttribute{ElementType: types.StringType, Optional: true},
					"size":                    schema.Int64Attribute{Required: true},
					"state":                   schema.StringAttribute{Computed: true},
					"storage_lvm":             schema.BoolAttribute{Optional: true, Computed: true},
					"taints":                  schema.MapAttribute{ElementType: types.StringType, Optional: true},
					"template_id":             schema.StringAttribute{Computed: true},
					"version":                 schema.StringAttribute{Computed: true},
				},
				Blocks: map[string]schema.Block{
					"kubelet_image_gc": schema.ListNestedBlock{
						NestedObject: schema.NestedBlockObject{
							Attributes: map[string]schema.Attribute{
								"min_age":        schema.StringAttribute{Optional: true},
								"high_threshold": schema.Int64Attribute{Optional: true},
								"low_threshold":  schema.Int64Attribute{Optional: true},
							},
						},
					},
					"timeouts": timeouts.BlockAll(ctx),
				},
			},
			StateUpgrader: func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
				var priorState resourceNodepoolModelV0

				resp.Diagnostics.Append(req.State.Get(ctx, &priorState)...)
				if resp.Diagnostics.HasError() {
					return
				}

				upgraded := ResourceNodepoolModel{
					ID:                   priorState.ID,
					ClusterID:            priorState.ClusterID,
					Zone:                 priorState.Zone,
					AntiAffinityGroupIDs: priorState.AntiAffinityGroupIDs,
					CreatedAt:            priorState.CreatedAt,
					DeployTargetID:       priorState.DeployTargetID,
					Description:          priorState.Description,
					DiskSize:             priorState.DiskSize,
					InstancePoolID:       priorState.InstancePoolID,
					InstancePrefix:       priorState.InstancePrefix,
					InstanceType:         priorState.InstanceType,
					KubeletMaxPods:       priorState.KubeletMaxPods,
					Labels:               priorState.Labels,
					Name:                 priorState.Name,
					NvidiaMigProfile:     priorState.NvidiaMigProfile,
					IPv6:                 priorState.IPv6,
					PrivateNetworkIDs:    priorState.PrivateNetworkIDs,
					SecurityGroupIDs:     priorState.SecurityGroupIDs,
					Size:                 priorState.Size,
					State:                priorState.State,
					StorageLVM:           priorState.StorageLVM,
					Taints:               priorState.Taints,
					TemplateID:           priorState.TemplateID,
					Version:              priorState.Version,
					VPC:                  types.ObjectNull(vpcAttrTypes()),
					Timeouts:             priorState.Timeouts,
				}

				upgraded.KubeletImageGC = types.ObjectNull(kubeletGCAttrTypes())
				if len(priorState.KubeletImageGC) > 0 {
					obj, d := types.ObjectValueFrom(ctx, kubeletGCAttrTypes(), priorState.KubeletImageGC[0])
					resp.Diagnostics.Append(d...)
					upgraded.KubeletImageGC = obj
				}

				resp.Diagnostics.Append(resp.State.Set(ctx, upgraded)...)
			},
		},
	}
}

func (r *ResourceNodepool) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ResourceNodepoolModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	timeout, diags := plan.Timeouts.Create(ctx, config.DefaultTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	client, err := utils.SwitchClientZone(
		ctx,
		r.client,
		exoscale.ZoneName(plan.Zone.ValueString()),
	)
	if err != nil {
		resp.Diagnostics.AddError("unable to change exoscale client zone", err.Error())
		return
	}

	cluster, err := client.GetSKSCluster(ctx, exoscale.UUID(plan.ClusterID.ValueString()))
	if err != nil {
		resp.Diagnostics.AddError("API returned an error while fetching SKS cluster", err.Error())
		return
	}

	createReq := exoscale.CreateSKSNodepoolRequest{}

	antiAffinityGroups := []exoscale.AntiAffinityGroup{}
	if !plan.AntiAffinityGroupIDs.IsNull() && !plan.AntiAffinityGroupIDs.IsUnknown() {
		var ids []string
		resp.Diagnostics.Append(plan.AntiAffinityGroupIDs.ElementsAs(ctx, &ids, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		for _, id := range ids {
			antiAffinityGroups = append(antiAffinityGroups, exoscale.AntiAffinityGroup{ID: exoscale.UUID(id)})
		}
	}
	createReq.AntiAffinityGroups = antiAffinityGroups

	if v := plan.DeployTargetID.ValueString(); v != "" {
		createReq.DeployTarget = &exoscale.DeployTarget{ID: exoscale.UUID(v)}
	}

	if v := plan.Description.ValueString(); v != "" {
		createReq.Description = v
	}

	createReq.DiskSize = plan.DiskSize.ValueInt64()
	createReq.InstancePrefix = plan.InstancePrefix.ValueString()

	if plan.IPv6.ValueBool() {
		createReq.PublicIPAssignment = exoscale.CreateSKSNodepoolRequestPublicIPAssignmentDual
	} else {
		createReq.PublicIPAssignment = exoscale.CreateSKSNodepoolRequestPublicIPAssignmentInet4
	}

	instanceType, err := utils.FindInstanceTypeByNameV3(ctx, client, plan.InstanceType.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("error retrieving instance type", err.Error())
		return
	}
	createReq.InstanceType = &exoscale.InstanceType{ID: instanceType.ID}

	createReq.IPForwarding = plan.IPForwarding.ValueBoolPointer()

	if b, ok := r.kubeletGCBlock(ctx, plan, &resp.Diagnostics); ok {
		createReq.KubeletImageGC = &exoscale.KubeletImageGC{
			MinAge:        b.MinAge.ValueString(),
			HighThreshold: b.HighThreshold.ValueInt64(),
			LowThreshold:  b.LowThreshold.ValueInt64(),
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}

	if cm, ok := r.cpuManagerBlock(ctx, plan, &resp.Diagnostics); ok {
		createReq.CPUManager = cm
	}
	if kr, ok := r.reservedResourcesBlock(ctx, plan.KubeReserved, &resp.Diagnostics); ok {
		createReq.KubeReserved = kr
	}
	if sr, ok := r.reservedResourcesBlock(ctx, plan.SystemReserved, &resp.Diagnostics); ok {
		createReq.SystemReserved = sr
	}
	if resp.Diagnostics.HasError() {
		return
	}

	r.checkCPUManagerPolicy(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if !plan.KubeletMaxPods.IsNull() && !plan.KubeletMaxPods.IsUnknown() {
		v := plan.KubeletMaxPods.ValueInt64()
		createReq.KubeletMaxPods = &v
	}

	if !plan.Labels.IsNull() && !plan.Labels.IsUnknown() && len(plan.Labels.Elements()) > 0 {
		labels := map[string]string{}
		resp.Diagnostics.Append(plan.Labels.ElementsAs(ctx, &labels, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		createReq.Labels = labels
	}

	createReq.Name = plan.Name.ValueString()

	createReq.NvidiaDraDriver = plan.NvidiaDraDriver.ValueBoolPointer()

	if profile := plan.NvidiaMigProfile.ValueString(); profile != "" {
		profiles, err := sksNodepoolMIGProfiles(sksNodepoolInstanceTypeFamily(plan.InstanceType.ValueString()), profile)
		if err != nil {
			resp.Diagnostics.AddError("invalid nvidia_mig_profile", err.Error())
			return
		}
		createReq.NvidiaMigProfiles = profiles
	}

	privateNetworks := []exoscale.PrivateNetwork{}
	if !plan.PrivateNetworkIDs.IsNull() && !plan.PrivateNetworkIDs.IsUnknown() {
		var ids []string
		resp.Diagnostics.Append(plan.PrivateNetworkIDs.ElementsAs(ctx, &ids, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		for _, id := range ids {
			privateNetworks = append(privateNetworks, exoscale.PrivateNetwork{ID: exoscale.UUID(id)})
		}
	}
	createReq.PrivateNetworks = privateNetworks

	securityGroups := []exoscale.SecurityGroup{}
	if !plan.SecurityGroupIDs.IsNull() && !plan.SecurityGroupIDs.IsUnknown() {
		var ids []string
		resp.Diagnostics.Append(plan.SecurityGroupIDs.ElementsAs(ctx, &ids, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		for _, id := range ids {
			securityGroups = append(securityGroups, exoscale.SecurityGroup{ID: exoscale.UUID(id)})
		}
	}
	createReq.SecurityGroups = securityGroups

	createReq.Size = plan.Size.ValueInt64()

	var addOns []string
	if plan.StorageLVM.ValueBool() {
		addOns = append(addOns, sksNodepoolAddonStorageLVM)
	}
	if len(addOns) > 0 {
		createReq.Addons = addOns
	}

	if !plan.Taints.IsNull() && !plan.Taints.IsUnknown() {
		var taintValues map[string]string
		resp.Diagnostics.Append(plan.Taints.ElementsAs(ctx, &taintValues, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		taints := make(exoscale.SKSNodepoolTaints, len(taintValues))
		for k, v := range taintValues {
			taint, err := parseSKSNodepoolTaintV3(v)
			if err != nil {
				resp.Diagnostics.AddError("invalid taint", fmt.Sprintf("invalid taint %q: %s", v, err))
				return
			}
			taints[k] = *taint
		}
		createReq.Taints = taints
	}

	createReq.Vpc = r.vpcRef(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	op, err := utils.WaitOperation(ctx, client)(client.CreateSKSNodepool(ctx, cluster.ID, createReq))
	if err != nil {
		resp.Diagnostics.AddError("API returned an error when creating SKS nodepool", err.Error())
		return
	}

	plan.ID = types.StringValue(op.Reference.ID.String())

	tflog.Debug(ctx, "create finished successfully", map[string]any{"id": plan.ID.ValueString()})

	cluster, err = client.GetSKSCluster(ctx, cluster.ID)
	if err != nil {
		resp.Diagnostics.AddError("API returned an error while fetching SKS cluster", err.Error())
		return
	}

	nodepool := findSKSNodepool(cluster, plan.ID.ValueString())
	if nodepool == nil {
		resp.Diagnostics.AddError("SKS nodepool not found after creation", plan.ID.ValueString())
		return
	}

	if diags := r.applyNodepoolComputed(ctx, nodepool, &plan); diags.HasError() {
		resp.Diagnostics.Append(diags...)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ResourceNodepool) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ResourceNodepoolModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	timeout, diags := state.Timeouts.Read(ctx, config.DefaultTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	client, err := utils.SwitchClientZone(
		ctx,
		r.client,
		exoscale.ZoneName(state.Zone.ValueString()),
	)
	if err != nil {
		resp.Diagnostics.AddError("unable to change exoscale client zone", err.Error())
		return
	}

	cluster, err := client.GetSKSCluster(ctx, exoscale.UUID(state.ClusterID.ValueString()))
	if err != nil {
		if errors.Is(err, exoscale.ErrNotFound) {
			// Parent SKS cluster doesn't exist anymore, so doesn't the SKS Nodepool.
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API returned an error while fetching SKS cluster", err.Error())
		return
	}

	nodepool := findSKSNodepool(cluster, state.ID.ValueString())
	if nodepool == nil {
		// Resource doesn't exist anymore, signaling the core to remove it from the state.
		resp.State.RemoveResource(ctx)
		return
	}

	if diags := r.applyNodepool(ctx, client, cluster, nodepool, &state); diags.HasError() {
		resp.Diagnostics.Append(diags...)
		return
	}

	tflog.Debug(ctx, "read finished successfully", map[string]any{"id": state.ID.ValueString()})

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ResourceNodepool) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ResourceNodepoolModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	timeout, diags := plan.Timeouts.Update(ctx, config.DefaultTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	client, err := utils.SwitchClientZone(
		ctx,
		r.client,
		exoscale.ZoneName(plan.Zone.ValueString()),
	)
	if err != nil {
		resp.Diagnostics.AddError("unable to change exoscale client zone", err.Error())
		return
	}

	cluster, err := client.GetSKSCluster(ctx, exoscale.UUID(plan.ClusterID.ValueString()))
	if err != nil {
		resp.Diagnostics.AddError("API returned an error while fetching SKS cluster", err.Error())
		return
	}

	nodepool := findSKSNodepool(cluster, state.ID.ValueString())
	if nodepool == nil {
		resp.Diagnostics.AddError("SKS nodepool not found", fmt.Sprintf("SKS Nodepool %q not found", state.ID.ValueString()))
		return
	}

	updateReq := exoscale.UpdateSKSNodepoolRequest{
		AntiAffinityGroups: nodepool.AntiAffinityGroups,
		DeployTarget:       nodepool.DeployTarget,
		Description:        nodepool.Description,
		DiskSize:           nodepool.DiskSize,
		InstancePrefix:     nodepool.InstancePrefix,
		InstanceType:       nodepool.InstanceType,
		IPForwarding:       nodepool.IPForwarding,
		KubeletMaxPods:     nodepool.KubeletMaxPods,
		Labels:             nodepool.Labels,
		Name:               nodepool.Name,
		NvidiaDraDriver:    nodepool.NvidiaDraDriver,
		NvidiaMigProfiles:  nodepool.NvidiaMigProfiles,
		PrivateNetworks:    nodepool.PrivateNetworks,
		PublicIPAssignment: exoscale.UpdateSKSNodepoolRequestPublicIPAssignment(nodepool.PublicIPAssignment),
		SecurityGroups:     nodepool.SecurityGroups,
		Taints:             nodepool.Taints,
		// The current VPC attachment, re-sent as is unless the plan modifies
		// it. If it's removed, we send an empty map
		Vpc: (*exoscale.UpdateSKSNodepoolRequestVpc)(nodepool.Vpc),
		// CPUManager, KubeReserved and SystemReserved are left nil (null, a
		// no-op for the API) unless the plan changes them: a changed value is
		// sent as is, a removed block is sent as an empty object, which the
		// API treats as a removal.
	}

	r.checkCPUManagerPolicy(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	var updated bool

	if !plan.AntiAffinityGroupIDs.Equal(state.AntiAffinityGroupIDs) {
		var ids []string
		if !plan.AntiAffinityGroupIDs.IsNull() && !plan.AntiAffinityGroupIDs.IsUnknown() {
			resp.Diagnostics.Append(plan.AntiAffinityGroupIDs.ElementsAs(ctx, &ids, false)...)
			if resp.Diagnostics.HasError() {
				return
			}
		}
		aags := make([]exoscale.AntiAffinityGroup, len(ids))
		for i, id := range ids {
			aags[i] = exoscale.AntiAffinityGroup{ID: exoscale.UUID(id)}
		}
		updateReq.AntiAffinityGroups = aags
		updated = true
	}

	if !plan.CPUManager.Equal(state.CPUManager) {
		if cm, ok := r.cpuManagerBlock(ctx, plan, &resp.Diagnostics); ok {
			updateReq.CPUManager = cm
		} else {
			// The block was removed from the configuration: send an empty
			// object so the API clears the CPU manager settings (null is a
			// no-op).
			updateReq.CPUManager = &exoscale.CPUManager{}
		}
		if resp.Diagnostics.HasError() {
			return
		}
		updated = true
	}

	if !plan.DeployTargetID.Equal(state.DeployTargetID) {
		updateReq.DeployTarget = &exoscale.DeployTarget{ID: exoscale.UUID(plan.DeployTargetID.ValueString())}
		updated = true
	}

	if !plan.Description.Equal(state.Description) {
		updateReq.Description = plan.Description.ValueString()
		updated = true
	}

	if !plan.DiskSize.Equal(state.DiskSize) {
		updateReq.DiskSize = plan.DiskSize.ValueInt64()
		updated = true
	}

	if !plan.InstancePrefix.Equal(state.InstancePrefix) {
		updateReq.InstancePrefix = plan.InstancePrefix.ValueString()
		updated = true
	}

	if !plan.InstanceType.Equal(state.InstanceType) {
		instanceType, err := utils.FindInstanceTypeByNameV3(ctx, client, plan.InstanceType.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("error retrieving instance type", err.Error())
			return
		}
		updateReq.InstanceType = instanceType
		updated = true
	}

	if !plan.IPForwarding.Equal(state.IPForwarding) {
		updateReq.IPForwarding = plan.IPForwarding.ValueBoolPointer()
		updated = true
	}

	if !plan.Labels.Equal(state.Labels) {
		labels := map[string]string{}
		if !plan.Labels.IsNull() && !plan.Labels.IsUnknown() {
			resp.Diagnostics.Append(plan.Labels.ElementsAs(ctx, &labels, false)...)
			if resp.Diagnostics.HasError() {
				return
			}
		}
		updateReq.Labels = labels
		updated = true
	}

	if !plan.Name.Equal(state.Name) {
		updateReq.Name = plan.Name.ValueString()
		updated = true
	}

	// Recompute the MIG profiles when either the profile itself or the instance
	// type (and thus the inferred GPU family) changes.
	if !plan.NvidiaMigProfile.Equal(state.NvidiaMigProfile) || !plan.InstanceType.Equal(state.InstanceType) {
		if profile := plan.NvidiaMigProfile.ValueString(); profile != "" {
			profiles, err := sksNodepoolMIGProfiles(sksNodepoolInstanceTypeFamily(plan.InstanceType.ValueString()), profile)
			if err != nil {
				resp.Diagnostics.AddError("invalid nvidia_mig_profile", err.Error())
				return
			}
			updateReq.NvidiaMigProfiles = profiles
		} else {
			updateReq.NvidiaMigProfiles = nil
		}
		updated = true
	}

	if !plan.NvidiaDraDriver.Equal(state.NvidiaDraDriver) {
		updateReq.NvidiaDraDriver = plan.NvidiaDraDriver.ValueBoolPointer()
		updated = true
	}

	if !plan.PrivateNetworkIDs.Equal(state.PrivateNetworkIDs) {
		var ids []string
		if !plan.PrivateNetworkIDs.IsNull() && !plan.PrivateNetworkIDs.IsUnknown() {
			resp.Diagnostics.Append(plan.PrivateNetworkIDs.ElementsAs(ctx, &ids, false)...)
			if resp.Diagnostics.HasError() {
				return
			}
		}
		pns := make([]exoscale.PrivateNetwork, len(ids))
		for i, id := range ids {
			pns[i] = exoscale.PrivateNetwork{ID: exoscale.UUID(id)}
		}
		updateReq.PrivateNetworks = pns
		updated = true
	}

	if !plan.SecurityGroupIDs.Equal(state.SecurityGroupIDs) {
		var ids []string
		if !plan.SecurityGroupIDs.IsNull() && !plan.SecurityGroupIDs.IsUnknown() {
			resp.Diagnostics.Append(plan.SecurityGroupIDs.ElementsAs(ctx, &ids, false)...)
			if resp.Diagnostics.HasError() {
				return
			}
		}
		sgs := make([]exoscale.SecurityGroup, len(ids))
		for i, id := range ids {
			sgs[i] = exoscale.SecurityGroup{ID: exoscale.UUID(id)}
		}
		updateReq.SecurityGroups = sgs
		updated = true
	}

	if !plan.KubeletImageGC.Equal(state.KubeletImageGC) {
		if b, ok := r.kubeletGCBlock(ctx, plan, &resp.Diagnostics); ok {
			updateReq.KubeletImageGC = &exoscale.KubeletImageGC{
				MinAge:        b.MinAge.ValueString(),
				HighThreshold: b.HighThreshold.ValueInt64(),
				LowThreshold:  b.LowThreshold.ValueInt64(),
			}
		} else {
			updateReq.KubeletImageGC = nil
		}
		if resp.Diagnostics.HasError() {
			return
		}
		updated = true
	}

	if !plan.KubeletMaxPods.Equal(state.KubeletMaxPods) {
		if !plan.KubeletMaxPods.IsNull() && !plan.KubeletMaxPods.IsUnknown() {
			v := plan.KubeletMaxPods.ValueInt64()
			updateReq.KubeletMaxPods = &v
		}
		updated = true
	}

	if !plan.KubeReserved.Equal(state.KubeReserved) {
		if kr, ok := r.reservedResourcesBlock(ctx, plan.KubeReserved, &resp.Diagnostics); ok {
			updateReq.KubeReserved = kr
		} else {
			// The block was removed from the configuration: send an empty
			// object so the API clears the kube component reservations (null
			// is a no-op).
			updateReq.KubeReserved = &exoscale.ReservedResources{}
		}
		if resp.Diagnostics.HasError() {
			return
		}
		updated = true
	}

	if !plan.SystemReserved.Equal(state.SystemReserved) {
		if sr, ok := r.reservedResourcesBlock(ctx, plan.SystemReserved, &resp.Diagnostics); ok {
			updateReq.SystemReserved = sr
		} else {
			// The block was removed from the configuration: send an empty
			// object so the API clears the system component reservations
			// (null is a no-op).
			updateReq.SystemReserved = &exoscale.ReservedResources{}
		}
		if resp.Diagnostics.HasError() {
			return
		}
		updated = true
	}

	if !plan.Taints.Equal(state.Taints) {
		taints := make(exoscale.SKSNodepoolTaints)
		if !plan.Taints.IsNull() && !plan.Taints.IsUnknown() {
			var taintValues map[string]string
			resp.Diagnostics.Append(plan.Taints.ElementsAs(ctx, &taintValues, false)...)
			if resp.Diagnostics.HasError() {
				return
			}
			for k, v := range taintValues {
				taint, err := parseSKSNodepoolTaintV3(v)
				if err != nil {
					resp.Diagnostics.AddError("invalid taint", fmt.Sprintf("invalid taint %q: %s", v, err))
					return
				}
				taints[k] = *taint
			}
		}
		updateReq.Taints = taints
		updated = true
	}

	if !plan.IPv6.Equal(state.IPv6) {
		if plan.IPv6.ValueBool() {
			updateReq.PublicIPAssignment = exoscale.UpdateSKSNodepoolRequestPublicIPAssignmentDual
		} else {
			updateReq.PublicIPAssignment = exoscale.UpdateSKSNodepoolRequestPublicIPAssignmentInet4
		}
		updated = true
	}

	if !plan.VPC.Equal(state.VPC) {
		if ref := r.vpcRef(ctx, plan, &resp.Diagnostics); ref != nil {
			updateReq.Vpc = (*exoscale.UpdateSKSNodepoolRequestVpc)(ref)
		} else {
			// The block was removed from the configuration: send an empty
			// object so the API detaches the nodepool from its VPC (null
			// is a no-op).
			updateReq.Vpc = &exoscale.UpdateSKSNodepoolRequestVpc{}
		}
		if resp.Diagnostics.HasError() {
			return
		}
		updated = true
	}

	if updated {
		if err := utils.Wait(ctx, client)(client.UpdateSKSNodepool(ctx, cluster.ID, nodepool.ID, updateReq)); err != nil {
			resp.Diagnostics.AddError("API returned an error when updating SKS nodepool", err.Error())
			return
		}
	}

	if !plan.Size.Equal(state.Size) {
		if err := utils.Wait(ctx, client)(client.ScaleSKSNodepool(
			ctx,
			cluster.ID,
			nodepool.ID,
			exoscale.ScaleSKSNodepoolRequest{
				Size: plan.Size.ValueInt64(),
			},
		)); err != nil {
			resp.Diagnostics.AddError("API returned an error when scaling SKS nodepool", err.Error())
			return
		}
	}

	tflog.Debug(ctx, "update finished successfully", map[string]any{"id": nodepool.ID.String()})

	cluster, err = client.GetSKSCluster(ctx, cluster.ID)
	if err != nil {
		resp.Diagnostics.AddError("API returned an error while fetching SKS cluster", err.Error())
		return
	}

	updatedNodepool := findSKSNodepool(cluster, state.ID.ValueString())
	if updatedNodepool == nil {
		resp.Diagnostics.AddError("SKS nodepool not found after update", state.ID.ValueString())
		return
	}

	if diags := r.applyNodepoolComputed(ctx, updatedNodepool, &plan); diags.HasError() {
		resp.Diagnostics.Append(diags...)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ResourceNodepool) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ResourceNodepoolModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	timeout, diags := state.Timeouts.Delete(ctx, config.DefaultTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	client, err := utils.SwitchClientZone(
		ctx,
		r.client,
		exoscale.ZoneName(state.Zone.ValueString()),
	)
	if err != nil {
		resp.Diagnostics.AddError("unable to change exoscale client zone", err.Error())
		return
	}

	cluster, err := client.GetSKSCluster(ctx, exoscale.UUID(state.ClusterID.ValueString()))
	if err != nil {
		resp.Diagnostics.AddError("API returned an error while fetching SKS cluster", err.Error())
		return
	}

	if err := utils.Wait(ctx, client)(client.DeleteSKSNodepool(ctx, cluster.ID, exoscale.UUID(state.ID.ValueString()))); err != nil {
		resp.Diagnostics.AddError("API returned an error when deleting SKS nodepool", err.Error())
		return
	}

	tflog.Debug(ctx, "delete finished successfully", map[string]any{"id": state.ID.ValueString()})
}

// kubeletGCBlock decodes the (at most one) "kubelet_image_gc" nested object from a model.
func (r *ResourceNodepool) kubeletGCBlock(ctx context.Context, m ResourceNodepoolModel, diags *diag.Diagnostics) (kubeletGCModel, bool) {
	if m.KubeletImageGC.IsNull() || m.KubeletImageGC.IsUnknown() {
		return kubeletGCModel{}, false
	}
	var block kubeletGCModel
	diags.Append(m.KubeletImageGC.As(ctx, &block, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return kubeletGCModel{}, false
	}

	return block, true
}

// cpuManagerBlock decodes the "cpu_manager" nested object from a model into an
// egoscale CPUManager, or (nil, false) if it is not set.
func (r *ResourceNodepool) cpuManagerBlock(ctx context.Context, m ResourceNodepoolModel, diags *diag.Diagnostics) (*exoscale.CPUManager, bool) {
	if m.CPUManager.IsNull() || m.CPUManager.IsUnknown() {
		return nil, false
	}

	var block cpuManagerModel
	diags.Append(m.CPUManager.As(ctx, &block, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return nil, false
	}

	var policyOptions []string
	if !block.PolicyOptions.IsNull() && !block.PolicyOptions.IsUnknown() {
		diags.Append(block.PolicyOptions.ElementsAs(ctx, &policyOptions, false)...)
		if diags.HasError() {
			return nil, false
		}
	}

	return &exoscale.CPUManager{
		Policy:          exoscale.CPUManagerPolicy(block.Policy.ValueString()),
		PolicyOptions:   policyOptions,
		ReconcilePeriod: block.ReconcilePeriod.ValueString(),
	}, true
}

// reservedResourcesBlock decodes a "kube_reserved" or "system_reserved" nested
// object from a model into an egoscale ReservedResources, or (nil, false) if
// it is not set.
func (r *ResourceNodepool) reservedResourcesBlock(ctx context.Context, block types.Object, diags *diag.Diagnostics) (*exoscale.ReservedResources, bool) {
	if block.IsNull() || block.IsUnknown() {
		return nil, false
	}

	var rr reservedResourcesModel
	diags.Append(block.As(ctx, &rr, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return nil, false
	}

	return &exoscale.ReservedResources{
		CPU:              rr.CPU.ValueString(),
		EphemeralStorage: rr.EphemeralStorage.ValueString(),
		Memory:           rr.Memory.ValueString(),
	}, true
}

// checkCPUManagerPolicy reports an error when the plan requests the "static"
// CPU manager policy without a CPU reservation in kube_reserved or
// system_reserved, which the API rejects.
func (r *ResourceNodepool) checkCPUManagerPolicy(ctx context.Context, m ResourceNodepoolModel, diags *diag.Diagnostics) {
	if m.CPUManager.IsNull() || m.CPUManager.IsUnknown() {
		return
	}

	var block cpuManagerModel
	diags.Append(m.CPUManager.As(ctx, &block, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return
	}

	if block.Policy.IsNull() || block.Policy.IsUnknown() || block.Policy.ValueString() != string(exoscale.CPUManagerPolicyStatic) {
		return
	}

	for _, attr := range []struct {
		name string
		obj  types.Object
	}{
		{"kube_reserved", m.KubeReserved},
		{"system_reserved", m.SystemReserved},
	} {
		if attr.obj.IsNull() || attr.obj.IsUnknown() {
			continue
		}

		var rr reservedResourcesModel
		diags.Append(attr.obj.As(ctx, &rr, basetypes.ObjectAsOptions{})...)
		if diags.HasError() {
			return
		}
		if !rr.CPU.IsNull() && !rr.CPU.IsUnknown() && rr.CPU.ValueString() != "" {
			return
		}
	}

	diags.AddError(
		`the "static" CPU manager policy requires a CPU reservation`,
		"when cpu_manager.policy is \"static\", kube_reserved.cpu or system_reserved.cpu must be set to a non-empty value (e.g. \"200m\")",
	)
}

// vpcRef decodes the "vpc" nested object from a model, nil if it is not set.
func (r *ResourceNodepool) vpcRef(ctx context.Context, m ResourceNodepoolModel, diags *diag.Diagnostics) *exoscale.VpcRef {
	if m.VPC.IsNull() || m.VPC.IsUnknown() {
		return nil
	}

	var vpc vpcModel
	diags.Append(m.VPC.As(ctx, &vpc, basetypes.ObjectAsOptions{})...)
	var subnetIDs []string
	diags.Append(vpc.SubnetIDs.ElementsAs(ctx, &subnetIDs, false)...)
	if diags.HasError() {
		return nil
	}

	ref := &exoscale.VpcRef{ID: exoscale.UUID(vpc.ID.ValueString())}
	for _, id := range subnetIDs {
		ref.Subnets = append(ref.Subnets, exoscale.VpcSubnetRef{ID: exoscale.UUID(id)})
	}

	return ref
}

// sksNodepoolVPC converts the nodepool VPC returned by the API to a "vpc" object.
func sksNodepoolVPC(ctx context.Context, ref *exoscale.VpcRef) (types.Object, diag.Diagnostics) {
	if ref == nil {
		return types.ObjectNull(vpcAttrTypes()), nil
	}

	subnetIDs := make([]string, len(ref.Subnets))
	for i, s := range ref.Subnets {
		subnetIDs[i] = s.ID.String()
	}
	subnets, diags := types.ListValueFrom(ctx, types.StringType, subnetIDs)

	obj, d := types.ObjectValueFrom(ctx, vpcAttrTypes(), vpcModel{
		ID:        types.StringValue(ref.ID.String()),
		SubnetIDs: subnets,
	})
	diags.Append(d...)

	return obj, diags
}

// sksNodepoolCPUManager converts the nodepool CPU manager returned by the API
// to a "cpu_manager" object. The API omits "policy-options" when the nodepool
// has no options, so an explicitly configured empty set cannot be read back
// from it: pass priorPolicyOptions (the previous state value, if any) to keep
// it.
func sksNodepoolCPUManager(ctx context.Context, cm *exoscale.CPUManager, priorPolicyOptions *types.Set) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics

	if cm == nil {
		return types.ObjectNull(cpuManagerAttrTypes()), diags
	}

	policyOptions := types.SetNull(types.StringType)
	switch {
	case len(cm.PolicyOptions) > 0:
		set, d := types.SetValueFrom(ctx, types.StringType, cm.PolicyOptions)
		diags.Append(d...)
		policyOptions = set
	case priorPolicyOptions != nil:
		policyOptions = *priorPolicyOptions
	}

	obj, d := types.ObjectValueFrom(ctx, cpuManagerAttrTypes(), cpuManagerModel{
		Policy:          utils.OptionalString(string(cm.Policy)),
		PolicyOptions:   policyOptions,
		ReconcilePeriod: utils.OptionalString(cm.ReconcilePeriod),
	})
	diags.Append(d...)

	return obj, diags
}

// sksNodepoolReservedResources converts the nodepool ReservedResources returned
// by the API to a "kube_reserved" or "system_reserved" object.
func sksNodepoolReservedResources(ctx context.Context, rr *exoscale.ReservedResources) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics

	if rr == nil {
		return types.ObjectNull(reservedResourcesAttrTypes()), diags
	}

	obj, d := types.ObjectValueFrom(ctx, reservedResourcesAttrTypes(), reservedResourcesModel{
		CPU:              utils.OptionalString(rr.CPU),
		EphemeralStorage: utils.OptionalString(rr.EphemeralStorage),
		Memory:           utils.OptionalString(rr.Memory),
	})
	diags.Append(d...)

	return obj, diags
}

// findSKSNodepool returns the nodepool with the given ID from cluster.Nodepools,
// or nil if it isn't found.
func findSKSNodepool(cluster *exoscale.SKSCluster, id string) *exoscale.SKSNodepool {
	for i := range cluster.Nodepools {
		if cluster.Nodepools[i].ID.String() == id {
			return &cluster.Nodepools[i]
		}
	}

	return nil
}

// setContainsString returns whether s (a types.Set of strings) contains v.
func setContainsString(ctx context.Context, s types.Set, v string) (bool, diag.Diagnostics) {
	var diags diag.Diagnostics

	if s.IsNull() || s.IsUnknown() {
		return false, diags
	}

	var values []string
	diags.Append(s.ElementsAs(ctx, &values, false)...)

	return slices.Contains(values, v), diags
}

func (r *ResourceNodepool) applyNodepoolComputed(
	ctx context.Context,
	nodepool *exoscale.SKSNodepool,
	model *ResourceNodepoolModel,
) diag.Diagnostics {
	var diags diag.Diagnostics

	model.ID = types.StringValue(nodepool.ID.String())
	model.CreatedAt = types.StringValue(nodepool.CreatedAT.String())

	model.InstancePoolID = types.StringNull()
	if nodepool.InstancePool != nil {
		model.InstancePoolID = types.StringValue(nodepool.InstancePool.ID.String())
	}

	model.State = types.StringValue(string(nodepool.State))

	model.TemplateID = types.StringNull()
	if nodepool.Template != nil {
		model.TemplateID = types.StringValue(nodepool.Template.ID.String())
	}

	model.Version = types.StringValue(nodepool.Version)

	if model.KubeletMaxPods.IsUnknown() {
		model.KubeletMaxPods = types.Int64Null()
		if nodepool.KubeletMaxPods != nil {
			model.KubeletMaxPods = types.Int64Value(*nodepool.KubeletMaxPods)
		}
	}

	if model.KubeletImageGC.IsUnknown() {
		model.KubeletImageGC = types.ObjectNull(kubeletGCAttrTypes())
		if nodepool.KubeletImageGC != nil {
			obj, d := types.ObjectValueFrom(ctx, kubeletGCAttrTypes(), kubeletGCModel{
				MinAge:        utils.OptionalString(nodepool.KubeletImageGC.MinAge),
				HighThreshold: types.Int64Value(nodepool.KubeletImageGC.HighThreshold),
				LowThreshold:  types.Int64Value(nodepool.KubeletImageGC.LowThreshold),
			})
			diags.Append(d...)
			model.KubeletImageGC = obj
		}
	} else if !model.KubeletImageGC.IsNull() {
		// The object is configured, but its nested attributes are
		// Optional+Computed too: fill in those left unknown.
		var block kubeletGCModel
		diags.Append(model.KubeletImageGC.As(ctx, &block, basetypes.ObjectAsOptions{})...)
		if diags.HasError() {
			return diags
		}

		if block.MinAge.IsUnknown() {
			block.MinAge = types.StringNull()
			if nodepool.KubeletImageGC != nil {
				block.MinAge = utils.OptionalString(nodepool.KubeletImageGC.MinAge)
			}
		}
		if block.HighThreshold.IsUnknown() {
			block.HighThreshold = types.Int64Null()
			if nodepool.KubeletImageGC != nil {
				block.HighThreshold = types.Int64Value(nodepool.KubeletImageGC.HighThreshold)
			}
		}
		if block.LowThreshold.IsUnknown() {
			block.LowThreshold = types.Int64Null()
			if nodepool.KubeletImageGC != nil {
				block.LowThreshold = types.Int64Value(nodepool.KubeletImageGC.LowThreshold)
			}
		}

		obj, d := types.ObjectValueFrom(ctx, kubeletGCAttrTypes(), block)
		diags.Append(d...)
		model.KubeletImageGC = obj
	}

	if model.CPUManager.IsUnknown() {
		obj, d := sksNodepoolCPUManager(ctx, nodepool.CPUManager, nil)
		diags.Append(d...)
		model.CPUManager = obj
	} else if !model.CPUManager.IsNull() {
		// The object is configured, but its nested attributes are
		// Optional+Computed too: fill in those left unknown.
		var block cpuManagerModel
		diags.Append(model.CPUManager.As(ctx, &block, basetypes.ObjectAsOptions{})...)
		if diags.HasError() {
			return diags
		}

		if block.Policy.IsUnknown() {
			block.Policy = types.StringNull()
			if nodepool.CPUManager != nil {
				block.Policy = utils.OptionalString(string(nodepool.CPUManager.Policy))
			}
		}
		if block.PolicyOptions.IsUnknown() {
			block.PolicyOptions = types.SetNull(types.StringType)
			if nodepool.CPUManager != nil && len(nodepool.CPUManager.PolicyOptions) > 0 {
				set, d := types.SetValueFrom(ctx, types.StringType, nodepool.CPUManager.PolicyOptions)
				diags.Append(d...)
				block.PolicyOptions = set
			}
		}
		if block.ReconcilePeriod.IsUnknown() {
			block.ReconcilePeriod = types.StringNull()
			if nodepool.CPUManager != nil {
				block.ReconcilePeriod = utils.OptionalString(nodepool.CPUManager.ReconcilePeriod)
			}
		}

		obj, d := types.ObjectValueFrom(ctx, cpuManagerAttrTypes(), block)
		diags.Append(d...)
		model.CPUManager = obj
	}

	for _, target := range []struct {
		model *types.Object
		api   *exoscale.ReservedResources
	}{
		{&model.KubeReserved, nodepool.KubeReserved},
		{&model.SystemReserved, nodepool.SystemReserved},
	} {
		if target.model.IsUnknown() {
			obj, d := sksNodepoolReservedResources(ctx, target.api)
			diags.Append(d...)
			*target.model = obj
		} else if !target.model.IsNull() {
			// The object is configured, but its nested attributes are
			// Optional+Computed too: fill in those left unknown.
			var block reservedResourcesModel
			diags.Append(target.model.As(ctx, &block, basetypes.ObjectAsOptions{})...)
			if diags.HasError() {
				return diags
			}

			if block.CPU.IsUnknown() {
				block.CPU = types.StringNull()
				if target.api != nil {
					block.CPU = utils.OptionalString(target.api.CPU)
				}
			}
			if block.EphemeralStorage.IsUnknown() {
				block.EphemeralStorage = types.StringNull()
				if target.api != nil {
					block.EphemeralStorage = utils.OptionalString(target.api.EphemeralStorage)
				}
			}
			if block.Memory.IsUnknown() {
				block.Memory = types.StringNull()
				if target.api != nil {
					block.Memory = utils.OptionalString(target.api.Memory)
				}
			}

			obj, d := types.ObjectValueFrom(ctx, reservedResourcesAttrTypes(), block)
			diags.Append(d...)
			*target.model = obj
		}
	}

	return diags
}

func (r *ResourceNodepool) applyNodepool(
	ctx context.Context,
	client *exoscale.Client,
	cluster *exoscale.SKSCluster,
	nodepool *exoscale.SKSNodepool,
	model *ResourceNodepoolModel,
) diag.Diagnostics {
	diags := r.applyNodepoolComputed(ctx, nodepool, model)
	if diags.HasError() {
		return diags
	}

	model.AntiAffinityGroupIDs = types.SetNull(types.StringType)
	if len(nodepool.AntiAffinityGroups) > 0 {
		aags, d := types.SetValueFrom(ctx, types.StringType, utils.AntiAffiniGroupsToAntiAffinityGroupIDs(nodepool.AntiAffinityGroups))
		diags.Append(d...)
		model.AntiAffinityGroupIDs = aags
	}

	if nodepool.Addons != nil {
		model.StorageLVM = types.BoolValue(slices.Contains(nodepool.Addons, sksNodepoolAddonStorageLVM))
	}

	if nodepool.DeployTarget != nil {
		model.DeployTargetID = types.StringValue(nodepool.DeployTarget.ID.String())
	}

	model.Description = utils.OptionalString(nodepool.Description)
	model.DiskSize = types.Int64Value(nodepool.DiskSize)
	model.InstancePrefix = types.StringValue(nodepool.InstancePrefix)

	instanceType, err := client.GetInstanceType(ctx, nodepool.InstanceType.ID)
	if err != nil {
		diags.AddError("error retrieving instance type", err.Error())
		return diags
	}
	model.InstanceType = types.StringValue(utils.InstanceTypeName(instanceType))
	model.IPForwarding = types.BoolValue(nodepool.IPForwarding != nil && *nodepool.IPForwarding)

	// The API omits "policy-options" when the nodepool has no options, so an
	// explicitly configured empty set cannot be read back from it: keep it
	// from the previous state (an empty set is the only value that the API
	// both omits and the user can express, so a previous non-empty set is
	// left to the API's response).
	var priorPolicyOptions *types.Set
	if nodepool.CPUManager != nil && len(nodepool.CPUManager.PolicyOptions) == 0 &&
		!model.CPUManager.IsNull() && !model.CPUManager.IsUnknown() {
		var prior cpuManagerModel
		diags.Append(model.CPUManager.As(ctx, &prior, basetypes.ObjectAsOptions{})...)
		if !diags.HasError() && !prior.PolicyOptions.IsNull() && !prior.PolicyOptions.IsUnknown() {
			var options []string
			diags.Append(prior.PolicyOptions.ElementsAs(ctx, &options, false)...)
			if !diags.HasError() && len(options) == 0 {
				priorPolicyOptions = &prior.PolicyOptions
			}
		}
	}
	cpuManager, d := sksNodepoolCPUManager(ctx, nodepool.CPUManager, priorPolicyOptions)
	diags.Append(d...)
	model.CPUManager = cpuManager

	model.KubeletImageGC = types.ObjectNull(kubeletGCAttrTypes())
	if nodepool.KubeletImageGC != nil {
		obj, d := types.ObjectValueFrom(ctx, kubeletGCAttrTypes(), kubeletGCModel{
			MinAge:        utils.OptionalString(nodepool.KubeletImageGC.MinAge),
			HighThreshold: types.Int64Value(nodepool.KubeletImageGC.HighThreshold),
			LowThreshold:  types.Int64Value(nodepool.KubeletImageGC.LowThreshold),
		})
		diags.Append(d...)
		model.KubeletImageGC = obj
	}

	model.KubeletMaxPods = types.Int64Null()
	if nodepool.KubeletMaxPods != nil {
		model.KubeletMaxPods = types.Int64Value(*nodepool.KubeletMaxPods)
	}

	kubeReserved, d := sksNodepoolReservedResources(ctx, nodepool.KubeReserved)
	diags.Append(d...)
	model.KubeReserved = kubeReserved

	systemReserved, d := sksNodepoolReservedResources(ctx, nodepool.SystemReserved)
	diags.Append(d...)
	model.SystemReserved = systemReserved

	labels := types.MapNull(types.StringType)
	if len(nodepool.Labels) > 0 {
		l, d := types.MapValueFrom(ctx, types.StringType, nodepool.Labels)
		diags.Append(d...)
		labels = l
	}
	model.Labels = labels

	model.Name = types.StringValue(nodepool.Name)
	model.NvidiaDraDriver = types.BoolValue(nodepool.NvidiaDraDriver != nil && *nodepool.NvidiaDraDriver)
	model.NvidiaMigProfile = utils.OptionalString(sksNodepoolMIGProfile(nodepool.NvidiaMigProfiles))

	model.PrivateNetworkIDs = types.SetNull(types.StringType)
	if len(nodepool.PrivateNetworks) > 0 {
		pns, d := types.SetValueFrom(ctx, types.StringType, utils.PrivateNetworksToPrivateNetworkIDs(nodepool.PrivateNetworks))
		diags.Append(d...)
		model.PrivateNetworkIDs = pns
	}

	{
		sgs := utils.SecurityGroupsToSecurityGroupIDs(nodepool.SecurityGroups)

		// When the parent cluster was created with `create_default_security_group`,
		// the API auto-attaches that SG to every nodepool. Hide it from state
		// unless the user's config explicitly lists it; otherwise Terraform would
		// see perpetual drift against a user config that doesn't mention it.
		if cluster.DefaultSecurityGroupID != nil {
			defaultID := cluster.DefaultSecurityGroupID.String()
			userIncludes, d := setContainsString(ctx, model.SecurityGroupIDs, defaultID)
			diags.Append(d...)
			if !userIncludes {
				filtered := sgs[:0]
				for _, id := range sgs {
					if id != defaultID {
						filtered = append(filtered, id)
					}
				}
				sgs = filtered
			}
		}

		model.SecurityGroupIDs = types.SetNull(types.StringType)
		if len(sgs) > 0 {
			sgSet, d := types.SetValueFrom(ctx, types.StringType, sgs)
			diags.Append(d...)
			model.SecurityGroupIDs = sgSet
		}
	}

	model.Size = types.Int64Value(nodepool.Size)

	model.Taints = types.MapNull(types.StringType)
	if len(nodepool.Taints) > 0 {
		taints := make(map[string]string, len(nodepool.Taints))
		for k, v := range nodepool.Taints {
			taints[k] = fmt.Sprintf("%s:%s", v.Value, v.Effect)
		}
		t, d := types.MapValueFrom(ctx, types.StringType, taints)
		diags.Append(d...)
		model.Taints = t
	}

	model.IPv6 = types.BoolValue(nodepool.PublicIPAssignment == exoscale.SKSNodepoolPublicIPAssignmentDual)

	vpc, d := sksNodepoolVPC(ctx, nodepool.Vpc)
	diags.Append(d...)
	model.VPC = vpc

	return diags
}
