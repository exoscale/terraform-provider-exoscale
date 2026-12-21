package iam

import (
	"context"
	"errors"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	exoscale "github.com/exoscale/egoscale/v2"
	exoapi "github.com/exoscale/egoscale/v2/api"

	"github.com/exoscale/terraform-provider-exoscale/pkg/config"
	providerConfig "github.com/exoscale/terraform-provider-exoscale/pkg/provider/config"
)

const ResourceAPIKeyDescription = `Manage Exoscale [IAM](https://community.exoscale.com/product/security/iam/) API Key.
`

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &ResourceAPIKey{}
var _ resource.ResourceWithImportState = &ResourceAPIKey{}

func NewResourceAPIKey() resource.Resource {
	return &ResourceAPIKey{}
}

// ResourceAPIKey defines the IAM Organization Policy resource implementation.
type ResourceAPIKey struct {
	client *exoscale.Client
	env    string
}

// ResourceAPIKeyModel describes the IAM Organization Policy resource data model.
type ResourceAPIKeyModel struct {
	ID     types.String `tfsdk:"id"`
	Key    types.String `tfsdk:"key"`
	Name   types.String `tfsdk:"name"`
	Secret types.String `tfsdk:"secret"`

	SecretWO types.String `tfsdk:"secret_wo"`

	RoleID types.String `tfsdk:"role_id"`

	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

func (r *ResourceAPIKey) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_iam_api_key"
}

func (r *ResourceAPIKey) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: ResourceAPIKeyDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of this resource.",
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "❗ IAM API Key name.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"role_id": schema.StringAttribute{
				MarkdownDescription: "❗ IAM API role ID.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"key": schema.StringAttribute{
				MarkdownDescription: "The IAM API Key to match.",
				Computed:            true,
			},
			"secret": schema.StringAttribute{
				MarkdownDescription: "Secret for the IAM API Key. Set only when the API generated the secret, i.e. `secret_wo` was not provided. Stays null after an import.",
				Computed:            true,
				Sensitive:           true,
			},
			"secret_wo": schema.StringAttribute{
				MarkdownDescription: "Optional customer-provided secret for the IAM API key. When set, the key is created with this secret, which is never returned by the API nor stored in the Terraform state (`secret` stays null). When unset, the API generates the secret (see `secret`). Write-only: it requires Terraform 1.11 or later (OpenTofu 1.11+).",
				Optional:            true,
				Sensitive:           true,
				WriteOnly:           true,
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{
				Read: true,
			}),
		},
	}
}

func (r *ResourceAPIKey) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	r.client = req.ProviderData.(*providerConfig.ExoscaleProviderConfig).ClientV2
	r.env = req.ProviderData.(*providerConfig.ExoscaleProviderConfig).Environment
}

func (r *ResourceAPIKey) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ResourceAPIKeyModel

	// Read Terraform plan data into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	// Write-only attributes are only available in the config.
	var data ResourceAPIKeyModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Set timeout
	t, diags := plan.Timeouts.Create(ctx, config.DefaultTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, t)
	defer cancel()

	ctx = exoapi.WithEndpoint(ctx, exoapi.NewReqEndpoint(r.env, config.DefaultZone))

	key := exoscale.APIKey{
		Name:   plan.Name.ValueStringPointer(),
		RoleID: plan.RoleID.ValueStringPointer(),
	}

	// A customer-provided secret replaces the API-generated one and is never stored in the state.
	secretWO := !data.SecretWO.IsNull() && !data.SecretWO.IsUnknown() && data.SecretWO.ValueString() != ""
	if secretWO {
		secret := data.SecretWO.ValueString()
		key.Secret = &secret
	}

	newKey, secret, err := r.client.CreateAPIKey(ctx, config.DefaultZone, &key)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to create IAM API Key",
			err.Error(),
		)
		return
	}

	plan.ID = types.StringPointerValue(newKey.Key)
	if secretWO {
		// The secret was provided by the customer: it is never returned by the API
		// and must not end up in the state, so keep the computed attribute null.
		plan.Secret = types.StringNull()
	} else {
		plan.Secret = types.StringValue(secret)
	}

	// Read created policy
	r.read(ctx, &resp.Diagnostics, &plan)
	if resp.Diagnostics.HasError() {
		return
	}

	// Save data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)

	tflog.Trace(ctx, "resource created", map[string]any{
		"id": plan.ID,
	})
}

func (r *ResourceAPIKey) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data ResourceAPIKeyModel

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

	ctx = exoapi.WithEndpoint(ctx, exoapi.NewReqEndpoint(r.env, config.DefaultZone))

	clearState := r.read(ctx, &resp.Diagnostics, &data)
	if resp.Diagnostics.HasError() {
		return
	}

	if clearState {
		// Delete resource because it does not exist
		resp.State.RemoveResource(ctx)
	} else {
		// Save updated data into Terraform state
		resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	}

	tflog.Trace(ctx, "resource read done", map[string]any{
		"id": data.ID,
	})
}

// Update is NOOP becauses all arguments require restart..
func (r *ResourceAPIKey) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
}

func (r *ResourceAPIKey) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data ResourceAPIKeyModel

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

	ctx = exoapi.WithEndpoint(ctx, exoapi.NewReqEndpoint(r.env, config.DefaultZone))

	err := r.client.DeleteAPIKey(
		ctx,
		config.DefaultZone,
		&exoscale.APIKey{Key: data.ID.ValueStringPointer()},
	)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to delete API Key",
			err.Error(),
		)
		return
	}

	tflog.Trace(ctx, "resource deleted", map[string]any{
		"id": data.ID,
	})
}

func (r *ResourceAPIKey) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	var data ResourceAPIKeyModel

	// Set timeouts (quirk https://github.com/hashicorp/terraform-plugin-framework-timeouts/issues/46)
	var timeouts timeouts.Value
	resp.Diagnostics.Append(resp.State.GetAttribute(ctx, path.Root("timeouts"), &timeouts)...)
	if resp.Diagnostics.HasError() {
		return
	}
	data.Timeouts = timeouts

	data.ID = types.StringValue(req.ID)

	// Save data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)

	tflog.Trace(ctx, "resource imported", map[string]any{
		"id": data.ID,
	})
}

func (r *ResourceAPIKey) read(
	ctx context.Context,
	d *diag.Diagnostics,
	data *ResourceAPIKeyModel,
) (clearState bool) {
	apiKey, err := r.client.GetAPIKey(
		ctx,
		config.DefaultZone,
		data.ID.ValueString(),
	)
	if err != nil {
		if errors.Is(err, exoapi.ErrNotFound) {
			return true
		}
		d.AddError(
			"Unable to get IAM Role",
			err.Error(),
		)
		return false
	}

	data.Key = types.StringPointerValue(apiKey.Key)
	data.Name = types.StringPointerValue(apiKey.Name)
	data.RoleID = types.StringPointerValue(apiKey.RoleID)
	// A customer-provided secret is write-only: it is never returned by the API and must never be stored.
	data.SecretWO = types.StringNull()

	return false
}
