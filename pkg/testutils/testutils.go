package testutils

import (
	"bytes"
	"fmt"
	"os"
	"testing"
	"text/template"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	egoscale "github.com/exoscale/egoscale/v2"
	v3 "github.com/exoscale/egoscale/v3"
	"github.com/exoscale/egoscale/v3/credentials"

	"github.com/exoscale/terraform-provider-exoscale/pkg/config"
	"github.com/exoscale/terraform-provider-exoscale/pkg/provider"
)

const (
	Prefix                         = "test-terraform-exoscale"
	TestUsername                   = "test-exo-username"
	TestDescription                = "Created by the terraform-exoscale provider"
	TestZoneName                   = "bg-sof-1"
	TestInstanceTemplateName       = "Linux Ubuntu 22.04 LTS 64-bit"
	TestInstanceTemplateUsername   = "ubuntu"
	TestInstanceTemplateFilter     = "featured"
	TestInstanceTemplateVisibility = "public"

	TestInstanceTypeIDTiny   = "b6cd1ff5-3a2f-4e9d-a4d1-8988c1191fe8"
	TestInstanceTypeIDSmall  = "21624abb-764e-4def-81d7-9fc54b5957fb"
	TestInstanceTypeIDMedium = "b6e9d1e8-89fc-4db3-aaa4-9b4c5b1d0844"

	EnvBetaFeatures = "EXOSCALE_TEST_BETA_FEATURES"
)

// TestdataSpec embeds ID/Zone into testdata templates.
type TestdataSpec struct {
	ID   int64
	Zone string
}

func (s *TestdataSpec) testdataSpec() *TestdataSpec {
	return s
}

// TestdataSpecEmbedder is implemented by *TestdataSpec and by pointers to
// structs embedding a TestdataSpec, which add their own fields to the
// testdata templates.
type TestdataSpecEmbedder interface {
	testdataSpec() *TestdataSpec
}

func ResourceName(id int64) string {
	return fmt.Sprintf("terraform-provider-test-%d", id)
}

// ParseTestdataConfig loads configuration template and replaces Zone and test ID placeholders.
// To reduce some error handling boilerplate funcion panics on failure to parse the template.
func ParseTestdataConfig(path string, spec TestdataSpecEmbedder) string {
	tpl, err := template.ParseFiles(path)
	if err != nil {
		panic(err)
	}

	buf := &bytes.Buffer{}
	err = tpl.Execute(buf, spec)
	if err != nil {
		panic(err)
	}

	return buf.String()
}

func APIClient() (*egoscale.Client, error) {
	client, err := egoscale.NewClient(
		os.Getenv("EXOSCALE_API_KEY"),
		os.Getenv("EXOSCALE_API_SECRET"),
	)
	if err != nil {
		return nil, err
	}
	return client, nil
}

func APIClientV3() (*v3.Client, error) {

	creds := credentials.NewStaticCredentials(
		os.Getenv("EXOSCALE_API_KEY"),
		os.Getenv("EXOSCALE_API_SECRET"),
	)

	var opts []v3.ClientOpt
	if ep := os.Getenv("EXOSCALE_API_ENDPOINT"); ep != "" {
		opts = append(opts, v3.ClientOptWithEndpoint(v3.Endpoint(ep)))
	}

	client, err := v3.NewClient(creds, opts...)

	if err != nil {
		return nil, err
	}

	return client, nil
}

func AccPreCheck(t *testing.T) {
	key := os.Getenv("EXOSCALE_API_KEY")
	secret := os.Getenv("EXOSCALE_API_SECRET")
	if key == "" || secret == "" {
		t.Fatal("EXOSCALE_API_KEY and EXOSCALE_API_SECRET must be set for acceptance tests")
	}
}

func TestEnvironment() string {
	env := os.Getenv("EXOSCALE_API_ENVIRONMENT")
	if env == "" {
		env = config.DefaultEnvironment
	}

	return env
}

// AttrFromState returns the value of the attribute a for the resource r from the current global state s.
func AttrFromState(s *terraform.State, r, a string) (string, error) {
	res, err := resFromState(s, r)
	if err != nil {
		return "", err
	}

	v, ok := res.Attributes[a]
	if !ok {
		return "", fmt.Errorf("resource %q has no attribute %q", r, a)
	}

	return v, nil
}

// resFromState returns the state of the resource r from the current global state s.
func resFromState(s *terraform.State, r string) (*terraform.InstanceState, error) {
	res, ok := s.RootModule().Resources[r]
	if !ok {
		return nil, fmt.Errorf("no resource %q found in state", r)
	}

	return res.Primary, nil
}

// TestAccProtoV6ProviderFactories are used to instantiate a provider during
// acceptance testing. The factory function will be invoked for every Terraform
// CLI command executed to create a provider server to which the CLI can
// reattach.
var TestAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"exoscale": providerserver.NewProtocol6WithError(&provider.ExoscaleProvider{}),
}

// TestZone returns the zone the SKS acceptance tests run in. It defaults to
// TestZoneName, but honours EXOSCALE_ZONE
func TestZone() string {
	if z := os.Getenv("EXOSCALE_ZONE"); z != "" {
		return z
	}

	return TestZoneName
}
