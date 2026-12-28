package provider

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"runtime/debug"
	"time"

	retryablehttp "github.com/hashicorp/go-retryablehttp"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/logging"

	exov2 "github.com/exoscale/egoscale/v2"
	exov3 "github.com/exoscale/egoscale/v3"
	"github.com/exoscale/egoscale/v3/credentials"

	"github.com/exoscale/terraform-provider-exoscale/pkg/config"
	providerConfig "github.com/exoscale/terraform-provider-exoscale/pkg/provider/config"
	"github.com/exoscale/terraform-provider-exoscale/pkg/resources/ai"
	"github.com/exoscale/terraform-provider-exoscale/pkg/resources/anti_affinity_group"
	"github.com/exoscale/terraform-provider-exoscale/pkg/resources/block_storage"
	"github.com/exoscale/terraform-provider-exoscale/pkg/resources/database"
	"github.com/exoscale/terraform-provider-exoscale/pkg/resources/domain"
	elasticip "github.com/exoscale/terraform-provider-exoscale/pkg/resources/elastic_ip"
	"github.com/exoscale/terraform-provider-exoscale/pkg/resources/iam"
	"github.com/exoscale/terraform-provider-exoscale/pkg/resources/instance"
	"github.com/exoscale/terraform-provider-exoscale/pkg/resources/instance_pool"
	"github.com/exoscale/terraform-provider-exoscale/pkg/resources/kms"
	"github.com/exoscale/terraform-provider-exoscale/pkg/resources/nlb"
	privatenetwork "github.com/exoscale/terraform-provider-exoscale/pkg/resources/private_network"
	"github.com/exoscale/terraform-provider-exoscale/pkg/resources/security_group"
	"github.com/exoscale/terraform-provider-exoscale/pkg/resources/sks"
	"github.com/exoscale/terraform-provider-exoscale/pkg/resources/sos_bucket_policy"
	"github.com/exoscale/terraform-provider-exoscale/pkg/resources/ssh_key"
	"github.com/exoscale/terraform-provider-exoscale/pkg/resources/template"
	"github.com/exoscale/terraform-provider-exoscale/pkg/resources/vpc"
	"github.com/exoscale/terraform-provider-exoscale/pkg/resources/zones"
	"github.com/exoscale/terraform-provider-exoscale/version"
)

const (
	DefaultEnvironment = "api"

	KeyAttrName         = "key"
	SecretAttrName      = "secret"
	EnvironmentAttrName = "environment"
	SOSEndpointAttrName = "sos_endpoint"
	TimeoutAttrName     = "timeout"
)

var _ provider.Provider = &ExoscaleProvider{}

type ExoscaleProvider struct{}

type ExoscaleProviderModel struct {
	Key         types.String  `tfsdk:"key"`
	Secret      types.String  `tfsdk:"secret"`
	Environment types.String  `tfsdk:"environment"`
	Timeout     types.Float64 `tfsdk:"timeout"`
	SOSEndpoint types.String  `tfsdk:"sos_endpoint"`
}

func (p *ExoscaleProvider) Metadata(ctx context.Context, req provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "exoscale"
}

func (p *ExoscaleProvider) Schema(ctx context.Context, req provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			KeyAttrName: schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Exoscale API key",
			},
			SecretAttrName: schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "Exoscale API secret",
			},
			EnvironmentAttrName: schema.StringAttribute{
				Optional: true,
			},
			SOSEndpointAttrName: schema.StringAttribute{
				Optional: true,
			},
			TimeoutAttrName: schema.Float64Attribute{
				Optional: true,
				MarkdownDescription: fmt.Sprintf(
					"Timeout in seconds for waiting on compute resources to become available (by default: %.0f)",
					config.DefaultTimeout.Seconds()),
			},
		},
	}
}

func (p *ExoscaleProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var data ExoscaleProviderModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)

	var key string
	if data.Key.IsNull() {
		key = providerConfig.GetMultiEnvDefault([]string{
			"EXOSCALE_KEY",
			"EXOSCALE_API_KEY",
			"CLOUDSTACK_KEY",
			"CLOUDSTACK_API_KEY",
		}, "")
	} else {
		key = data.Key.ValueString()
	}

	var secret string
	if data.Secret.IsNull() {
		secret = providerConfig.GetMultiEnvDefault([]string{
			"EXOSCALE_SECRET",
			"EXOSCALE_SECRET_KEY",
			"EXOSCALE_API_SECRET",
			"CLOUDSTACK_SECRET",
			"CLOUDSTACK_SECRET_KEY",
		}, "")
	} else {
		secret = data.Secret.ValueString()
	}

	var environment string
	if data.Environment.IsNull() {
		environment = providerConfig.GetMultiEnvDefault([]string{
			"EXOSCALE_API_ENVIRONMENT",
		}, DefaultEnvironment)
	} else {
		environment = data.Environment.ValueString()
	}

	var sosEndpoint string
	if data.SOSEndpoint.IsNull() {
		sosEndpoint = providerConfig.GetMultiEnvDefault([]string{
			"EXOSCALE_SOS_ENDPOINT",
			"EXOSCALE_STORAGE_API_ENDPOINT",
		}, "")
	} else {
		sosEndpoint = data.SOSEndpoint.ValueString()
	}

	var timeout float64
	if data.Timeout.IsNull() {
		var err error
		timeout, err = providerConfig.GetTimeout()

		if err != nil {
			resp.Diagnostics.AddError(err.Error(), "")
		}
	} else {
		timeout = data.Timeout.ValueFloat64()
	}

	exov2.UserAgent = UserAgent

	baseConfig := providerConfig.BaseConfig{
		Key:         key,
		Secret:      secret,
		Timeout:     time.Duration(int64(timeout) * int64(time.Second)),
		Environment: environment,
		SOSEndpoint: sosEndpoint,
	}

	v2opts := []exov2.ClientOpt{
		exov2.ClientOptWithTimeout(baseConfig.Timeout),
		exov2.ClientOptWithHTTPClient(func() *http.Client {
			rc := retryablehttp.NewClient()
			rc.Logger = LeveledTFLogger{Verbose: logging.IsDebugOrHigher()}
			hc := rc.StandardClient()
			if logging.IsDebugOrHigher() {
				hc.Transport = logging.NewSubsystemLoggingHTTPTransport("exoscale", hc.Transport)
			}
			return hc
		}()),
	}
	// Honour EXOSCALE_API_ENDPOINT for the v2 client too, as the v3 one below
	// already does. Without this a single apply splits across two API hosts.
	if ep := os.Getenv("EXOSCALE_API_ENDPOINT"); ep != "" {
		v2opts = append(v2opts, exov2.ClientOptWithAPIEndpoint(ep))
	}

	clv2, err := exov2.NewClient(baseConfig.Key, baseConfig.Secret, v2opts...)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "")

		return
	}

	_ = clv2

	// Exoscale v3 client
	creds := credentials.NewStaticCredentials(
		key,
		secret,
	)

	opts := []exov3.ClientOpt{
		exov3.ClientOptWithLogHandler(&TflogHandler{}),
	}
	if ep := os.Getenv("EXOSCALE_API_ENDPOINT"); ep != "" {
		opts = append(opts, exov3.ClientOptWithEndpoint(exov3.Endpoint(ep)), exov3.ClientOptWithUserAgent(UserAgent))
	}

	rc := retryablehttp.NewClient()
	rc.Logger = nil
	rc.CheckRetry = retryablehttp.ErrorPropagatedRetryPolicy
	opts = append(opts, exov3.ClientOptWithHTTPClient(rc.StandardClient()))

	clv3, err := exov3.NewClient(creds, opts...)
	if err != nil {
		resp.Diagnostics.AddError(err.Error(), "unable to initialize Exoscale API V3 client")
	}

	resp.DataSourceData = &providerConfig.ExoscaleProviderConfig{
		Config:      baseConfig,
		ClientV2:    clv2,
		ClientV3:    clv3,
		Environment: environment,
		SOSEndpoint: sosEndpoint,
	}

	resp.ResourceData = &providerConfig.ExoscaleProviderConfig{
		Config:      baseConfig,
		ClientV2:    clv2,
		ClientV3:    clv3,
		Environment: environment,
		SOSEndpoint: sosEndpoint,
	}
}

func (p *ExoscaleProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		func() datasource.DataSource {
			return &zones.ZonesDataSource{}
		},
		anti_affinity_group.NewDataSource,
		database.NewDataSourceURI,
		iam.NewDataSourceOrgPolicy,
		iam.NewDataSourceRole,
		iam.NewDataSourceAPIKey,
		block_storage.NewDataSourceVolume,
		block_storage.NewDataSourceSnapshot,
		kms.NewDataSourceKMSKeyStore,
		elasticip.NewDataSource,
		instance.NewDataSource,
		instance.NewDataSourceList,
		instance_pool.NewDataSource,
		instance_pool.NewDataSourceList,
		nlb.NewDataSource,
		nlb.NewDataSourceServiceList,
		sos_bucket_policy.NewDataSourceSOSBucketPolicy,
		security_group.NewDataSource,
		sks.NewDataSource,
		sks.NewDataSourceClusterList,
		sks.NewDataSourceNodepool,
		sks.NewDataSourceNodepoolList,
		privatenetwork.NewDataSource,
		domain.NewDataSource,
		domain.NewDataSourceRecord,
		vpc.NewDataSource,
		vpc.NewDataSourceSubnet,
		template.NewDataSourceTemplate,
	}
}

func (p *ExoscaleProvider) Resources(ctx context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		anti_affinity_group.NewResource,

		database.DeprecatedNewResource,
		database.NewServiceResource,
		database.NewMysqlUserResource,
		database.NewKafkaUserResource,
		database.NewKafkaTopicACLResource,
		database.NewKafkaSchemaRegistryACLResource,
		database.NewOpensearchUserResource,
		database.NewPGUserResource,
		database.NewPGReadReplicaResource,
		database.NewMysqlReadReplicaResource,
		database.NewValkeyUserResource,
		database.NewClickhouseUserResource,
		database.NewPGDatabaseResource,
		database.NewPGConnectionPoolResource,
		database.NewMysqlDatabaseResource,
		database.NewExternalEndpointPrometheusResource,
		database.NewExternalEndpointDatadogResource,
		database.NewExternalEndpointOpensearchResource,
		database.NewExternalEndpointElasticsearchResource,
		database.NewExternalEndpointRsyslogResource,
		database.NewExternalIntegrationResource,

		iam.NewResourceOrgPolicy,
		iam.NewResourceRole,
		iam.NewResourceAPIKey,

		block_storage.NewResourceVolume,
		block_storage.NewResourceSnapshot,

		sos_bucket_policy.NewResourceSOSBucketPolicy,

		security_group.NewResource,
		security_group.NewResourceRule,

		sks.NewResourceCluster,
		sks.NewResourceNodepool,
		sks.NewResourceKubeconfig,

		privatenetwork.NewResource,

		kms.NewResourceKMSKey,
		kms.NewResourceKMSKeyStore,

		domain.NewResource,
		domain.NewResourceRecord,

		vpc.NewResource,
		vpc.NewResourceSubnet,
		vpc.NewResourceRoute,

		template.NewResourceTemplate,

		elasticip.NewResource,

		instance.NewResource,
		instance_pool.NewResource,

		nlb.NewResource,
		nlb.NewResourceService,

		ssh_key.NewResource,

		ai.NewResourceAIModel,
		ai.NewResourceAIDeployment,
		ai.NewResourceAIAPIKey,
	}
}

func New() func() provider.Provider {
	return func() provider.Provider {
		return &ExoscaleProvider{}
	}
}

var UserAgent = fmt.Sprintf("Exoscale-Terraform-Provider/%s (%s) Terraform-framework/%s %s",
	version.Version,
	version.Commit,
	getModVersion("github.com/hashicorp/terraform-plugin-framework"),
	exov2.UserAgent,
)

func getModVersion(module string) string {
	// Read Build info
	bi, ok := debug.ReadBuildInfo()
	if ok {
		for _, mod := range bi.Deps {
			if mod.Path == module {
				return mod.Version
			}
		}
	}
	return "err"
}

// LeveledTFLogger is a thin wrapper around stdlib.log that satisfies retryablehttp.LeveledLogger interface.
type LeveledTFLogger struct {
	Verbose bool
}

func (l LeveledTFLogger) Error(msg string, keysAndValues ...any) {
	log.Println("[ERROR]", msg, keysAndValues)
}
func (l LeveledTFLogger) Info(msg string, keysAndValues ...any) {
	log.Println("[INFO]", msg, keysAndValues)
}
func (l LeveledTFLogger) Debug(msg string, keysAndValues ...any) {
	if l.Verbose {
		log.Println("[DEBUG]", msg, keysAndValues)
	}
}
func (l LeveledTFLogger) Warn(msg string, keysAndValues ...any) {
	log.Println("[WARN]", msg, keysAndValues)
}
