package database

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	v3 "github.com/exoscale/egoscale/v3"

	"github.com/exoscale/terraform-provider-exoscale/pkg/utils"
	"github.com/exoscale/terraform-provider-exoscale/pkg/validators"
)

type ResourceKafkaModel struct {
	EnableCertAuth         types.Bool   `tfsdk:"enable_cert_auth"`
	EnableKafkaConnect     types.Bool   `tfsdk:"enable_kafka_connect"`
	EnableKafkaREST        types.Bool   `tfsdk:"enable_kafka_rest"`
	EnableSASLAuth         types.Bool   `tfsdk:"enable_sasl_auth"`
	EnableSchemaRegistry   types.Bool   `tfsdk:"enable_schema_registry"`
	IpFilter               types.Set    `tfsdk:"ip_filter"`
	Settings               types.String `tfsdk:"kafka_settings"`
	ConnectSettings        types.String `tfsdk:"kafka_connect_settings"`
	RestSettings           types.String `tfsdk:"kafka_rest_settings"`
	SchemaRegistrySettings types.String `tfsdk:"schema_registry_settings"`
	Version                types.String `tfsdk:"version"`
}

var ResourceKafkaSchema = schema.SingleNestedAttribute{
	Optional:            true,
	MarkdownDescription: "*kafka* database service type specific arguments. Structure is documented below.",
	Attributes: map[string]schema.Attribute{
		"enable_cert_auth": schema.BoolAttribute{
			MarkdownDescription: "Enable certificate-based authentication method.",
			Optional:            true,
			Computed:            true,
		},
		"enable_kafka_connect": schema.BoolAttribute{
			MarkdownDescription: "Enable Kafka Connect.",
			Optional:            true,
			Computed:            true,
		},
		"enable_kafka_rest": schema.BoolAttribute{
			MarkdownDescription: "Enable Kafka REST.",
			Optional:            true,
			Computed:            true,
		},
		"enable_sasl_auth": schema.BoolAttribute{
			MarkdownDescription: "Enable SASL-based authentication method.",
			Optional:            true,
			Computed:            true,
		},
		"enable_schema_registry": schema.BoolAttribute{
			MarkdownDescription: "Enable Schema Registry.",
			Optional:            true,
			Computed:            true,
		},
		"ip_filter": schema.SetAttribute{
			ElementType:         types.StringType,
			MarkdownDescription: "A list of CIDR blocks to allow incoming connections from.",
			Optional:            true,
			Computed:            true,
			Validators: []validator.Set{
				setvalidator.ValueStringsAre(validators.IsCIDRNetworkValidator{Min: 0, Max: 128}),
			},
		},
		"kafka_settings": schema.StringAttribute{
			MarkdownDescription: "Kafka configuration settings in JSON format (`exo dbaas type show kafka --settings=kafka` for reference).",
			Optional:            true,
			Computed:            true,
		},
		"kafka_connect_settings": schema.StringAttribute{
			MarkdownDescription: "Kafka Connect configuration settings in JSON format (`exo dbaas type show kafka --settings=kafka-connect` for reference).",
			Optional:            true,
			Computed:            true,
		},
		"kafka_rest_settings": schema.StringAttribute{
			MarkdownDescription: "Kafka REST configuration settings in JSON format (`exo dbaas type show kafka --settings=kafka-rest` for reference).",
			Optional:            true,
			Computed:            true,
		},
		"schema_registry_settings": schema.StringAttribute{
			MarkdownDescription: "Schema Registry configuration settings in JSON format (`exo dbaas type show kafka --settings=schema-registry` for reference)",
			Optional:            true,
			Computed:            true,
		},
		"version": schema.StringAttribute{
			MarkdownDescription: "Kafka major version (`exo dbaas type show kafka` for reference). Changing this upgrades the existing service to a supported newer version.",
			Optional:            true,
			Computed:            true,
		},
	},
}

// createKafka function handles Kafka specific part of database resource creation logic.
func (r *ServiceResource) createKafka(ctx context.Context, data *ServiceResourceModel, diagnostics *diag.Diagnostics) {
	client, err := utils.SwitchClientZone(ctx, r.clientV3, v3.ZoneName(data.Zone.ValueString()))
	if err != nil {
		diagnostics.AddError("Client Error", fmt.Sprintf("Unable to init client, got error: %s", err))
		return
	}
	service := v3.CreateDBAASServiceKafkaRequest{
		Plan:                  data.Plan.ValueString(),
		TerminationProtection: data.TerminationProtection.ValueBoolPointer(),
	}

	if !data.MaintenanceDOW.IsUnknown() && !data.MaintenanceTime.IsUnknown() {
		service.Maintenance = &v3.CreateDBAASServiceKafkaRequestMaintenance{
			Dow:  v3.CreateDBAASServiceKafkaRequestMaintenanceDow(data.MaintenanceDOW.ValueString()),
			Time: data.MaintenanceTime.ValueString(),
		}
	}

	if data.Kafka != nil {
		service.KafkaConnectEnabled = data.Kafka.EnableKafkaConnect.ValueBoolPointer()
		service.KafkaRestEnabled = data.Kafka.EnableKafkaREST.ValueBoolPointer()
		service.SchemaRegistryEnabled = data.Kafka.EnableSchemaRegistry.ValueBoolPointer()

		if !data.Kafka.Version.IsUnknown() {
			service.Version = data.Kafka.Version.ValueString()
		}

		if !data.Kafka.EnableCertAuth.IsUnknown() || !data.Kafka.EnableSASLAuth.IsUnknown() {
			service.AuthenticationMethods = &v3.CreateDBAASServiceKafkaRequestAuthenticationMethods{
				Certificate: data.Kafka.EnableCertAuth.ValueBoolPointer(),
				Sasl:        data.Kafka.EnableSASLAuth.ValueBoolPointer(),
			}
		}

		if !data.Kafka.IpFilter.IsUnknown() {
			obj := []string{}
			if len(data.Kafka.IpFilter.Elements()) > 0 {
				dg := data.Kafka.IpFilter.ElementsAs(ctx, &obj, false)
				if dg.HasError() {
					diagnostics.Append(dg...)
					return
				}
			}

			service.IPFilter = obj
		}

		settingsSchema, err := getKafkaSettingsSchema(ctx, client)
		if err != nil {
			diagnostics.AddError("Client Error", fmt.Sprintf("Unable to read database settings schema, got error: %s", err))
			return
		}

		if !data.Kafka.Settings.IsUnknown() {
			if err := validateKafkaSettings(data.Kafka.Settings.ValueString(), settingsSchema.Kafka, &service.KafkaSettings); err != nil {
				diagnostics.AddError("Validation error", fmt.Sprintf("invalid settings: %s", err))
				return
			}
		}

		if !data.Kafka.ConnectSettings.IsUnknown() {
			if err := validateKafkaSettings(data.Kafka.ConnectSettings.ValueString(), settingsSchema.KafkaConnect, &service.KafkaConnectSettings); err != nil {
				diagnostics.AddError("Validation error", fmt.Sprintf("invalid Kafka Connect settings: %s", err))
				return
			}
		}

		if !data.Kafka.RestSettings.IsUnknown() {
			if err := validateKafkaSettings(data.Kafka.RestSettings.ValueString(), settingsSchema.KafkaRest, &service.KafkaRestSettings); err != nil {
				diagnostics.AddError("Validation error", fmt.Sprintf("invalid Kafka REST settings: %s", err))
				return
			}
		}

		if !data.Kafka.SchemaRegistrySettings.IsUnknown() {
			if err := validateKafkaSettings(data.Kafka.SchemaRegistrySettings.ValueString(), settingsSchema.SchemaRegistry, &service.SchemaRegistrySettings); err != nil {
				diagnostics.AddError("Validation error", fmt.Sprintf("invalid Schema Registry settings: %s", err))
				return
			}
		}
	}

	operation, err := client.CreateDBAASServiceKafka(ctx, data.Name.ValueString(), service)
	if err != nil {
		diagnostics.AddError("Client Error", fmt.Sprintf("Unable to create database service kafka, got error: %s", err))
		return
	}
	if err := waitKafkaOperation(ctx, client, operation); err != nil {
		diagnostics.AddError("Client Error", fmt.Sprintf("Unable to create database service kafka, got error: %s", err))
		return
	}

	tflog.Info(ctx, "DB Service created, waiting for the service to be in 'running' state")

	apiService, err := waitKafkaService(ctx, client, data.Id.ValueString(), "")
	if err != nil {
		diagnostics.AddError("Client Error", fmt.Sprintf("Waiting for Kafka service to be running: %s", err))
		return
	}

	// Fill in unknown values.
	caCert, err := client.GetDBAASCACertificate(ctx)
	if err != nil {
		diagnostics.AddError("Client Error", fmt.Sprintf("Unable to get CA Certificate: %s", err))
		return
	}
	data.CA = types.StringValue(caCert.Certificate)

	data.CreatedAt = types.StringValue(apiService.CreatedAT.String())
	data.DiskSize = types.Int64Value(apiService.DiskSize)
	data.NodeCPUs = types.Int64Value(apiService.NodeCPUCount)
	data.NodeMemory = types.Int64Value(apiService.NodeMemory)
	data.Nodes = types.Int64Value(apiService.NodeCount)
	data.State = types.StringValue(string(apiService.State))
	data.UpdatedAt = types.StringValue(apiService.UpdatedAT.String())

	uri, err := kafkaURI(apiService.URI)
	if err != nil {
		diagnostics.AddError(err.Error(), "")
		return
	}
	data.URI = types.StringPointerValue(uri)

	if data.TerminationProtection.IsUnknown() {
		data.TerminationProtection = types.BoolPointerValue(apiService.TerminationProtection)
	}

	if data.MaintenanceDOW.IsUnknown() && data.MaintenanceTime.IsUnknown() {
		data.MaintenanceDOW = types.StringNull()
		data.MaintenanceTime = types.StringNull()
		if apiService.Maintenance != nil {
			data.MaintenanceDOW = types.StringValue(string(apiService.Maintenance.Dow))
			data.MaintenanceTime = types.StringValue(apiService.Maintenance.Time)
		}
	}

	if data.Kafka != nil {
		if data.Kafka.EnableKafkaConnect.IsUnknown() {
			data.Kafka.EnableKafkaConnect = types.BoolPointerValue(apiService.KafkaConnectEnabled)
		}
		if data.Kafka.EnableKafkaREST.IsUnknown() {
			data.Kafka.EnableKafkaREST = types.BoolPointerValue(apiService.KafkaRestEnabled)
		}
		if data.Kafka.EnableSchemaRegistry.IsUnknown() {
			data.Kafka.EnableSchemaRegistry = types.BoolPointerValue(apiService.SchemaRegistryEnabled)
		}
		if data.Kafka.EnableSASLAuth.IsUnknown() {
			data.Kafka.EnableSASLAuth = types.BoolNull()
			if apiService.AuthenticationMethods != nil {
				data.Kafka.EnableSASLAuth = types.BoolPointerValue(apiService.AuthenticationMethods.Sasl)
			}
		}
		if data.Kafka.EnableCertAuth.IsUnknown() {
			data.Kafka.EnableCertAuth = types.BoolNull()
			if apiService.AuthenticationMethods != nil {
				data.Kafka.EnableCertAuth = types.BoolPointerValue(apiService.AuthenticationMethods.Certificate)
			}
		}
		if data.Kafka.IpFilter.IsUnknown() {
			data.Kafka.IpFilter = types.SetNull(types.StringType)
			if apiService.IPFilter != nil {
				v, dg := types.SetValueFrom(ctx, types.StringType, apiService.IPFilter)
				if dg.HasError() {
					diagnostics.Append(dg...)
					return
				}

				data.Kafka.IpFilter = v
			}
		}

		if data.Kafka.Version.IsUnknown() {
			data.Kafka.Version = types.StringNull()
			if apiService.Version != "" {
				version := strings.SplitN(apiService.Version, ".", 3)
				data.Kafka.Version = types.StringValue(strings.Join(version[:min(2, len(version))], "."))
			}
		}

		if data.Kafka.Settings.IsUnknown() {
			data.Kafka.Settings = types.StringNull()
			if apiService.KafkaSettings != nil {
				settings, err := json.Marshal(*apiService.KafkaSettings)
				if err != nil {
					diagnostics.AddError("Validation error", fmt.Sprintf("invalid settings: %s", err))
					return
				}
				data.Kafka.Settings = types.StringValue(string(settings))
			}
		}

		if data.Kafka.ConnectSettings.IsUnknown() {
			data.Kafka.ConnectSettings = types.StringNull()
			if apiService.KafkaConnectSettings != nil {
				settings, err := json.Marshal(*apiService.KafkaConnectSettings)
				if err != nil {
					diagnostics.AddError("Validation error", fmt.Sprintf("invalid settings: %s", err))
					return
				}
				data.Kafka.ConnectSettings = types.StringValue(string(settings))
			}
		}

		if data.Kafka.RestSettings.IsUnknown() {
			data.Kafka.RestSettings = types.StringNull()
			if apiService.KafkaRestSettings != nil {
				settings, err := json.Marshal(*apiService.KafkaRestSettings)
				if err != nil {
					diagnostics.AddError("Validation error", fmt.Sprintf("invalid settings: %s", err))
					return
				}
				data.Kafka.RestSettings = types.StringValue(string(settings))
			}
		}

		if data.Kafka.SchemaRegistrySettings.IsUnknown() {
			data.Kafka.SchemaRegistrySettings = types.StringNull()
			if apiService.SchemaRegistrySettings != nil {
				settings, err := json.Marshal(*apiService.SchemaRegistrySettings)
				if err != nil {
					diagnostics.AddError("Validation error", fmt.Sprintf("invalid settings: %s", err))
					return
				}
				data.Kafka.SchemaRegistrySettings = types.StringValue(string(settings))
			}
		}
	}
}

// readKafka function handles Kafka specific part of database resource Read logic.
// It is used in the dedicated Read action but also as a finishing step of Create, Update and Import.
func (r *ServiceResource) readKafka(ctx context.Context, data *ServiceResourceModel, diagnostics *diag.Diagnostics) (clearState bool) {

	client, err := utils.SwitchClientZone(ctx, r.clientV3, v3.ZoneName(data.Zone.ValueString()))
	if err != nil {
		diagnostics.AddError("Client Error", fmt.Sprintf("Unable to init client, got error: %s", err))
		return false
	}
	apiService, err := getKafkaService(ctx, client, data.Id.ValueString())
	if err != nil {
		if errors.Is(err, v3.ErrNotFound) {
			return true
		}
		diagnostics.AddError("Client Error", fmt.Sprintf("Unable to read database service kafka, got error: %s", err))
		return false
	}

	caCert, err := client.GetDBAASCACertificate(ctx)
	if err != nil {
		diagnostics.AddError("Client Error", fmt.Sprintf("Unable to get CA Certificate: %s", err))
		return false
	}
	data.CA = types.StringValue(caCert.Certificate)

	data.CreatedAt = types.StringValue(apiService.CreatedAT.String())
	data.DiskSize = types.Int64Value(apiService.DiskSize)
	data.NodeCPUs = types.Int64Value(apiService.NodeCPUCount)
	data.NodeMemory = types.Int64Value(apiService.NodeMemory)
	data.Nodes = types.Int64Value(apiService.NodeCount)
	data.State = types.StringValue(string(apiService.State))
	data.TerminationProtection = types.BoolPointerValue(apiService.TerminationProtection)
	data.UpdatedAt = types.StringValue(apiService.UpdatedAT.String())
	uri, err := kafkaURI(apiService.URI)
	if err != nil {
		diagnostics.AddError(err.Error(), "")
		return
	}
	data.URI = types.StringPointerValue(uri)

	if data.Plan.IsNull() || data.Plan.IsUnknown() {
		data.Plan = types.StringValue(apiService.Plan)
	}

	data.MaintenanceDOW = types.StringNull()
	data.MaintenanceTime = types.StringNull()
	if apiService.Maintenance != nil {
		data.MaintenanceDOW = types.StringValue(string(apiService.Maintenance.Dow))
		data.MaintenanceTime = types.StringValue(apiService.Maintenance.Time)
	}

	// Database block is required but it may be nil during import.
	if data.Kafka == nil {
		data.Kafka = &ResourceKafkaModel{}
	}

	data.Kafka.EnableKafkaConnect = types.BoolPointerValue(apiService.KafkaConnectEnabled)
	data.Kafka.EnableKafkaREST = types.BoolPointerValue(apiService.KafkaRestEnabled)
	data.Kafka.EnableSchemaRegistry = types.BoolPointerValue(apiService.SchemaRegistryEnabled)

	if apiService.AuthenticationMethods != nil {
		data.Kafka.EnableSASLAuth = types.BoolPointerValue(apiService.AuthenticationMethods.Sasl)
		data.Kafka.EnableCertAuth = types.BoolPointerValue(apiService.AuthenticationMethods.Certificate)
	}

	data.Kafka.IpFilter = types.SetNull(types.StringType)
	if apiService.IPFilter != nil {
		v, dg := types.SetValueFrom(ctx, types.StringType, apiService.IPFilter)
		if dg.HasError() {
			diagnostics.Append(dg...)
			return false
		}

		data.Kafka.IpFilter = v
	}

	data.Kafka.Version = types.StringNull()
	if apiService.Version != "" {
		version := strings.SplitN(apiService.Version, ".", 3)
		data.Kafka.Version = types.StringValue(strings.Join(version[:min(2, len(version))], "."))
	}

	data.Kafka.Settings = types.StringNull()
	if apiService.KafkaSettings != nil {
		settings, err := json.Marshal(*apiService.KafkaSettings)
		if err != nil {
			diagnostics.AddError("Validation error", fmt.Sprintf("invalid settings: %s", err))
			return false
		}
		data.Kafka.Settings = types.StringValue(string(settings))
	}

	data.Kafka.ConnectSettings = types.StringNull()
	if apiService.KafkaConnectSettings != nil {
		settings, err := json.Marshal(*apiService.KafkaConnectSettings)
		if err != nil {
			diagnostics.AddError("Validation error", fmt.Sprintf("invalid Kafka Connect settings: %s", err))
			return false
		}
		data.Kafka.ConnectSettings = types.StringValue(string(settings))
	}

	data.Kafka.RestSettings = types.StringNull()
	if apiService.KafkaRestSettings != nil {
		settings, err := json.Marshal(*apiService.KafkaRestSettings)
		if err != nil {
			diagnostics.AddError("Validation error", fmt.Sprintf("invalid Kafka REST settings: %s", err))
			return false
		}
		data.Kafka.RestSettings = types.StringValue(string(settings))
	}

	data.Kafka.SchemaRegistrySettings = types.StringNull()
	if apiService.SchemaRegistrySettings != nil {
		settings, err := json.Marshal(*apiService.SchemaRegistrySettings)
		if err != nil {
			diagnostics.AddError("Validation error", fmt.Sprintf("invalid Schema Registry settings: %s", err))
			return false
		}
		data.Kafka.SchemaRegistrySettings = types.StringValue(string(settings))
	}

	return false
}

// updateKafka function handles Kafka specific part of database resource Update logic.
func (r *ServiceResource) updateKafka(ctx context.Context, stateData *ServiceResourceModel, planData *ServiceResourceModel, diagnostics *diag.Diagnostics) {
	var updated bool

	client, err := utils.SwitchClientZone(ctx, r.clientV3, v3.ZoneName(planData.Zone.ValueString()))
	if err != nil {
		diagnostics.AddError("Client Error", fmt.Sprintf("Unable to init client, got error: %s", err))
		return
	}
	service := v3.UpdateDBAASServiceKafkaRequest{}

	if (!planData.MaintenanceDOW.Equal(stateData.MaintenanceDOW) && !planData.MaintenanceDOW.IsUnknown()) ||
		(!planData.MaintenanceTime.Equal(stateData.MaintenanceTime) && !planData.MaintenanceTime.IsUnknown()) {
		service.Maintenance = &v3.UpdateDBAASServiceKafkaRequestMaintenance{
			Dow:  v3.UpdateDBAASServiceKafkaRequestMaintenanceDow(planData.MaintenanceDOW.ValueString()),
			Time: planData.MaintenanceTime.ValueString(),
		}
		stateData.MaintenanceDOW = planData.MaintenanceDOW
		stateData.MaintenanceTime = planData.MaintenanceTime
		updated = true
	}

	if !planData.Plan.Equal(stateData.Plan) {
		service.Plan = planData.Plan.ValueString()
		stateData.Plan = planData.Plan
		updated = true
	}

	if !planData.TerminationProtection.Equal(stateData.TerminationProtection) {
		service.TerminationProtection = planData.TerminationProtection.ValueBoolPointer()
		stateData.TerminationProtection = planData.TerminationProtection
		updated = true
	}

	if planData.Kafka != nil {
		if stateData.Kafka == nil {
			stateData.Kafka = &ResourceKafkaModel{}
		}

		if !planData.Kafka.Version.IsNull() && !planData.Kafka.Version.IsUnknown() && !planData.Kafka.Version.Equal(stateData.Kafka.Version) {
			service.Version = planData.Kafka.Version.ValueString()
			updated = true
		}

		if !planData.Kafka.IpFilter.Equal(stateData.Kafka.IpFilter) {
			obj := []string{}
			if len(planData.Kafka.IpFilter.Elements()) > 0 {
				dg := planData.Kafka.IpFilter.ElementsAs(ctx, &obj, false)
				if dg.HasError() {
					diagnostics.Append(dg...)
					return
				}
			}
			service.IPFilter = obj
			stateData.Kafka.IpFilter = planData.Kafka.IpFilter
			updated = true
		}

		if !planData.Kafka.EnableKafkaConnect.Equal(stateData.Kafka.EnableKafkaConnect) {
			service.KafkaConnectEnabled = planData.Kafka.EnableKafkaConnect.ValueBoolPointer()
			stateData.Kafka.EnableKafkaConnect = planData.Kafka.EnableKafkaConnect
			updated = true
		}

		if !planData.Kafka.EnableKafkaREST.Equal(stateData.Kafka.EnableKafkaREST) {
			service.KafkaRestEnabled = planData.Kafka.EnableKafkaREST.ValueBoolPointer()
			stateData.Kafka.EnableKafkaREST = planData.Kafka.EnableKafkaREST
			updated = true
		}

		if !planData.Kafka.EnableSchemaRegistry.Equal(stateData.Kafka.EnableSchemaRegistry) {
			service.SchemaRegistryEnabled = planData.Kafka.EnableSchemaRegistry.ValueBoolPointer()
			stateData.Kafka.EnableSchemaRegistry = planData.Kafka.EnableSchemaRegistry
			updated = true
		}

		if !planData.Kafka.EnableCertAuth.Equal(stateData.Kafka.EnableCertAuth) || !planData.Kafka.EnableSASLAuth.Equal(stateData.Kafka.EnableSASLAuth) {
			service.AuthenticationMethods = &v3.UpdateDBAASServiceKafkaRequestAuthenticationMethods{
				Certificate: planData.Kafka.EnableCertAuth.ValueBoolPointer(),
				Sasl:        planData.Kafka.EnableSASLAuth.ValueBoolPointer(),
			}
			stateData.Kafka.EnableCertAuth = planData.Kafka.EnableCertAuth
			stateData.Kafka.EnableSASLAuth = planData.Kafka.EnableSASLAuth
			updated = true
		}

		settingsSchema, err := getKafkaSettingsSchema(ctx, client)
		if err != nil {
			diagnostics.AddError("Client Error", fmt.Sprintf("Unable to read database settings schema, got error: %s", err))
			return
		}

		if !planData.Kafka.Settings.Equal(stateData.Kafka.Settings) {
			if planData.Kafka.Settings.ValueString() != "" {
				if err := validateKafkaSettings(planData.Kafka.Settings.ValueString(), settingsSchema.Kafka, &service.KafkaSettings); err != nil {
					diagnostics.AddError("Validation error", fmt.Sprintf("invalid Kafka settings: %s", err))
					return
				}
			}
			stateData.Kafka.Settings = planData.Kafka.Settings
			updated = true
		}

		if !planData.Kafka.ConnectSettings.Equal(stateData.Kafka.ConnectSettings) {
			if planData.Kafka.ConnectSettings.ValueString() != "" {
				if err := validateKafkaSettings(planData.Kafka.ConnectSettings.ValueString(), settingsSchema.KafkaConnect, &service.KafkaConnectSettings); err != nil {
					diagnostics.AddError("Validation error", fmt.Sprintf("invalid Kafka Connect settings: %s", err))
					return
				}
			}
			stateData.Kafka.ConnectSettings = planData.Kafka.ConnectSettings
			updated = true
		}

		if !planData.Kafka.RestSettings.Equal(stateData.Kafka.RestSettings) {
			if planData.Kafka.RestSettings.ValueString() != "" {
				if err := validateKafkaSettings(planData.Kafka.RestSettings.ValueString(), settingsSchema.KafkaRest, &service.KafkaRestSettings); err != nil {
					diagnostics.AddError("Validation error", fmt.Sprintf("invalid Kafka settings: %s", err))
					return
				}
			}
			stateData.Kafka.RestSettings = planData.Kafka.RestSettings
			updated = true
		}

		if !planData.Kafka.SchemaRegistrySettings.Equal(stateData.Kafka.SchemaRegistrySettings) {
			if planData.Kafka.SchemaRegistrySettings.ValueString() != "" {
				if err := validateKafkaSettings(planData.Kafka.SchemaRegistrySettings.ValueString(), settingsSchema.SchemaRegistry, &service.SchemaRegistrySettings); err != nil {
					diagnostics.AddError("Validation error", fmt.Sprintf("invalid Kafka settings: %s", err))
					return
				}
			}
			stateData.Kafka.SchemaRegistrySettings = planData.Kafka.SchemaRegistrySettings
			updated = true
		}
	}

	if !updated {
		tflog.Info(ctx, "no updates detected", map[string]any{})
		return
	}

	operation, err := client.UpdateDBAASServiceKafka(ctx, planData.Id.ValueString(), service)
	if err != nil {
		diagnostics.AddError("Client Error", fmt.Sprintf("Unable to update database service kafka, got error: %s", err))
		return
	}
	if err := waitKafkaOperation(ctx, client, operation); err != nil {
		diagnostics.AddError("Client Error", fmt.Sprintf("Unable to update database service kafka, got error: %s", err))
		return
	}

	var apiService *v3.DBAASServiceKafka
	if service.Version != "" {
		apiService, err = waitKafkaService(ctx, client, stateData.Id.ValueString(), service.Version)
	} else {
		apiService, err = getKafkaService(ctx, client, stateData.Id.ValueString())
	}
	if err != nil {
		diagnostics.AddError("Client Error", fmt.Sprintf("Unable to read updated database service kafka: %s", err))
		return
	}
	if service.Version != "" {
		stateData.Kafka.Version = planData.Kafka.Version
	}

	// Fill in unknown values.
	stateData.NodeCPUs = types.Int64Value(apiService.NodeCPUCount)
	stateData.NodeMemory = types.Int64Value(apiService.NodeMemory)
	stateData.Nodes = types.Int64Value(apiService.NodeCount)
	stateData.State = types.StringValue(string(apiService.State))
	uri, err := kafkaURI(apiService.URI)
	if err != nil {
		diagnostics.AddError(err.Error(), "")
		return
	}
	stateData.URI = types.StringPointerValue(uri)
	if !apiService.UpdatedAT.IsZero() {
		stateData.UpdatedAt = types.StringValue(apiService.UpdatedAT.String())
	}
	if stateData.TerminationProtection.IsUnknown() {
		stateData.TerminationProtection = types.BoolPointerValue(apiService.TerminationProtection)
	}

	if stateData.Kafka == nil {
		return
	}

	if stateData.Kafka.Version.IsUnknown() {
		stateData.Kafka.Version = types.StringNull()
		if apiService.Version != "" {
			stateData.Kafka.Version = types.StringValue(apiService.Version)
		}
	}
	if stateData.Kafka.EnableKafkaConnect.IsUnknown() {
		stateData.Kafka.EnableKafkaConnect = types.BoolPointerValue(apiService.KafkaConnectEnabled)
	}
	if stateData.Kafka.EnableKafkaREST.IsUnknown() {
		stateData.Kafka.EnableKafkaREST = types.BoolPointerValue(apiService.KafkaRestEnabled)
	}
	if stateData.Kafka.EnableSchemaRegistry.IsUnknown() {
		stateData.Kafka.EnableSchemaRegistry = types.BoolPointerValue(apiService.SchemaRegistryEnabled)
	}
	if stateData.Kafka.EnableSASLAuth.IsUnknown() {
		stateData.Kafka.EnableSASLAuth = types.BoolNull()
		if apiService.AuthenticationMethods != nil {
			stateData.Kafka.EnableSASLAuth = types.BoolPointerValue(apiService.AuthenticationMethods.Sasl)
		}
	}
	if stateData.Kafka.EnableCertAuth.IsUnknown() {
		stateData.Kafka.EnableCertAuth = types.BoolNull()
		if apiService.AuthenticationMethods != nil {
			stateData.Kafka.EnableCertAuth = types.BoolPointerValue(apiService.AuthenticationMethods.Certificate)
		}
	}
	if stateData.Kafka.IpFilter.IsUnknown() {
		stateData.Kafka.IpFilter = types.SetNull(types.StringType)
		if apiService.IPFilter != nil {
			v, dg := types.SetValueFrom(ctx, types.StringType, apiService.IPFilter)
			if dg.HasError() {
				diagnostics.Append(dg...)
				return
			}
			stateData.Kafka.IpFilter = v
		}
	}
	if stateData.Kafka.Settings.IsUnknown() {
		stateData.Kafka.Settings = types.StringNull()
		if apiService.KafkaSettings != nil {
			settings, err := json.Marshal(*apiService.KafkaSettings)
			if err != nil {
				diagnostics.AddError("Validation error", fmt.Sprintf("invalid settings: %s", err))
				return
			}
			stateData.Kafka.Settings = types.StringValue(string(settings))
		}
	}
	if stateData.Kafka.ConnectSettings.IsUnknown() {
		stateData.Kafka.ConnectSettings = types.StringNull()
		if apiService.KafkaConnectSettings != nil {
			settings, err := json.Marshal(*apiService.KafkaConnectSettings)
			if err != nil {
				diagnostics.AddError("Validation error", fmt.Sprintf("invalid KafkaConnectSettings: %s", err))
				return
			}
			stateData.Kafka.ConnectSettings = types.StringValue(string(settings))
		}
	}
	if stateData.Kafka.RestSettings.IsUnknown() {
		stateData.Kafka.RestSettings = types.StringNull()
		if apiService.KafkaRestSettings != nil {
			settings, err := json.Marshal(*apiService.KafkaRestSettings)
			if err != nil {
				diagnostics.AddError("Validation error", fmt.Sprintf("invalid settings: %s", err))
				return
			}
			stateData.Kafka.RestSettings = types.StringValue(string(settings))
		}
	}
	if stateData.Kafka.SchemaRegistrySettings.IsUnknown() {
		stateData.Kafka.SchemaRegistrySettings = types.StringNull()
		if apiService.SchemaRegistrySettings != nil {
			settings, err := json.Marshal(*apiService.SchemaRegistrySettings)
			if err != nil {
				diagnostics.AddError("Validation error", fmt.Sprintf("invalid settings: %s", err))
				return
			}
			stateData.Kafka.SchemaRegistrySettings = types.StringValue(string(settings))
		}
	}
}
