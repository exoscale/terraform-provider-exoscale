package iam_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"testing"
	"text/template"

	v3 "github.com/exoscale/egoscale/v3"
	"github.com/exoscale/egoscale/v3/credentials"

	"github.com/exoscale/terraform-provider-exoscale/pkg/testutils"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func testResourceAPIKey(t *testing.T) {
	t.Parallel()

	var (
		roleName         string = acctest.RandomWithPrefix(testutils.Prefix + "-role")
		apiKeyName       string = acctest.RandomWithPrefix(testutils.Prefix + "-api-key")
		fullResourceName string = "exoscale_iam_api_key.test"
	)

	// Role
	tpl1, err := template.ParseFiles("../../testutils/testdata/resource_iam_role.tmpl")
	if err != nil {
		t.Fatal(err)
	}

	data1 := testutils.ResourceIAMRole{
		ResourceName: "test",
		Name:         roleName,
		Description:  "foo bar",
		Editable:     true,
		Labels:       map[string]string{"foo": "bar"},

		Policy: &testutils.ResourceIAMOrgPolicyModel{
			DefaultServiceStrategy: "allow",
			Services: map[string]testutils.ResourceIAMPolicyServicesModel{
				"sos": {
					Type: "rules",
					Rules: []testutils.ResourceIAMPolicyServiceRules{
						{
							Action:     "deny",
							Expression: "test",
						},
					},
				},
			},
		},
	}

	buf := &bytes.Buffer{}
	err = tpl1.Execute(buf, &data1)
	if err != nil {
		t.Fatal(err)
	}
	configCreate := buf.String() + "\n"

	// API Key
	tpl2, err := template.ParseFiles("../../testutils/testdata/resource_iam_api_key.tmpl")
	if err != nil {
		t.Fatal(err)
	}

	data2 := testutils.ResourceAPIKeyModel{
		ResourceName: "test",
		Name:         apiKeyName,
		RoleID:       "exoscale_iam_role.test.id",
	}

	buf = &bytes.Buffer{}
	err = tpl2.Execute(buf, &data2)
	if err != nil {
		t.Fatal(err)
	}
	configCreate += buf.String()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.AccPreCheck(t) },
		ProtoV6ProviderFactories: testutils.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create
			{
				Config: configCreate,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(fullResourceName, "name", apiKeyName),
					resource.TestCheckResourceAttrSet(fullResourceName, "role_id"),
					resource.TestCheckResourceAttrSet(fullResourceName, "key"),
					resource.TestCheckResourceAttrSet(fullResourceName, "secret"),
				),
			},
			{
				// Import
				ResourceName: fullResourceName,
				ImportStateIdFunc: func() resource.ImportStateIdFunc {
					return func(s *terraform.State) (string, error) {
						return s.RootModule().Resources[fullResourceName].Primary.ID, nil
					}
				}(),
				ImportState:       true,
				ImportStateVerify: true,
				// Secret is not available after creation so we are ignoring it.
				ImportStateVerifyIgnore: []string{"secret"},
			},
		},
	})
}

func testResourceAPIKeySecretWO(t *testing.T) {
	t.Parallel()

	var (
		roleName         string = acctest.RandomWithPrefix(testutils.Prefix + "-role")
		apiKeyName       string = acctest.RandomWithPrefix(testutils.Prefix + "-api-key")
		secretWO1        string = acctest.RandStringFromCharSet(43, acctest.CharSetAlphaNum)
		secretWO2        string = acctest.RandStringFromCharSet(43, acctest.CharSetAlphaNum)
		fullResourceName string = "exoscale_iam_api_key.test"
	)

	// Role
	tpl1, err := template.ParseFiles("../../testutils/testdata/resource_iam_role.tmpl")
	if err != nil {
		t.Fatal(err)
	}

	data1 := testutils.ResourceIAMRole{
		ResourceName: "test",
		Name:         roleName,
		Description:  "foo bar",
		Editable:     true,
		Labels:       map[string]string{"foo": "bar"},

		Policy: &testutils.ResourceIAMOrgPolicyModel{
			DefaultServiceStrategy: "allow",
			Services: map[string]testutils.ResourceIAMPolicyServicesModel{
				"sos": {
					Type: "rules",
					Rules: []testutils.ResourceIAMPolicyServiceRules{
						{
							Action:     "deny",
							Expression: "test",
						},
					},
				},
			},
		},
	}

	buf := &bytes.Buffer{}
	err = tpl1.Execute(buf, &data1)
	if err != nil {
		t.Fatal(err)
	}
	configRole := buf.String() + "\n"

	// API Key, created with a customer-provided write-only secret.
	tpl2, err := template.ParseFiles("../../testutils/testdata/resource_iam_api_key.tmpl")
	if err != nil {
		t.Fatal(err)
	}

	apiKeyConfig := func(secretWO string, version int) string {
		buf := &bytes.Buffer{}
		err := tpl2.Execute(buf, &testutils.ResourceAPIKeyModel{
			ResourceName:    "test",
			Name:            apiKeyName,
			RoleID:          "exoscale_iam_role.test.id",
			SecretWO:        secretWO,
			SecretWOVersion: version,
		})
		if err != nil {
			t.Fatal(err)
		}
		return configRole + buf.String()
	}
	configCreate := apiKeyConfig(secretWO1, 1)
	// Changing the secret alone is not visible to Terraform: the version is bumped with it.
	configRotate := apiKeyConfig(secretWO2, 2)

	var keyCreate string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.AccPreCheck(t) },
		ProtoV6ProviderFactories: testutils.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create with a customer-provided secret.
			{
				Config: configCreate,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(fullResourceName, "name", apiKeyName),
					resource.TestCheckResourceAttrSet(fullResourceName, "role_id"),
					resource.TestCheckResourceAttrSet(fullResourceName, "key"),
					// The customer-provided secret is write-only: it is never returned by the API
					// and must not end up in the state, so `secret` stays null too.
					resource.TestCheckNoResourceAttr(fullResourceName, "secret_wo"),
					resource.TestCheckNoResourceAttr(fullResourceName, "secret"),
					resource.TestCheckResourceAttr(fullResourceName, "secret_wo_version", "1"),
					testAccCheckAPIKeyWorksWithSecret(fullResourceName, secretWO1, &keyCreate),
				),
			},
			// Rotate: bumping the version replaces the key with one using the new secret.
			{
				Config: configRotate,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(fullResourceName, "secret_wo"),
					resource.TestCheckNoResourceAttr(fullResourceName, "secret"),
					resource.TestCheckResourceAttr(fullResourceName, "secret_wo_version", "2"),
					testAccCheckAPIKeyWorksWithSecret(fullResourceName, secretWO2, nil),
					func(s *terraform.State) error {
						if key := s.RootModule().Resources[fullResourceName].Primary.Attributes["key"]; key == keyCreate {
							return fmt.Errorf("expected the key to be replaced, still %s", key)
						}
						return nil
					},
				),
			},
			{
				// Import
				ResourceName: fullResourceName,
				ImportStateIdFunc: func() resource.ImportStateIdFunc {
					return func(s *terraform.State) (string, error) {
						return s.RootModule().Resources[fullResourceName].Primary.ID, nil
					}
				}(),
				ImportState:       true,
				ImportStateVerify: true,
				// The version is only known from the config.
				ImportStateVerifyIgnore: []string{"secret_wo_version"},
			},
		},
	})
}

// testAccCheckAPIKeyWorksWithSecret checks that the API key authenticates with the
// customer-provided secret, and stores the key in *key when key is not nil.
func testAccCheckAPIKeyWorksWithSecret(resourceName, secret string, key *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("resource not found: %s", resourceName)
		}
		apiKey := rs.Primary.Attributes["key"]
		if key != nil {
			*key = apiKey
		}

		var opts []v3.ClientOpt
		if ep := os.Getenv("EXOSCALE_API_ENDPOINT"); ep != "" {
			opts = append(opts, v3.ClientOptWithEndpoint(v3.Endpoint(ep)))
		}
		client, err := v3.NewClient(credentials.NewStaticCredentials(apiKey, secret), opts...)
		if err != nil {
			return err
		}

		if _, err := client.GetAPIKey(context.Background(), apiKey); err != nil {
			return fmt.Errorf("API key %s does not work with the provided secret: %w", apiKey, err)
		}
		return nil
	}
}
