package instance_test

import (
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	v3 "github.com/exoscale/egoscale/v3"

	"github.com/exoscale/terraform-provider-exoscale/pkg/testutils"
)

type vpcInterfaceSpec struct {
	Subnet string
	IP     string
	IPv6   string // left out of the configuration when empty
}

type vpcTestdataSpec struct {
	testutils.TestdataSpec
	Interfaces []vpcInterfaceSpec
	DualSubnet bool
}

func testResourceVPC(t *testing.T) {
	t.Parallel()

	var (
		testInstance v3.Instance
		spec         = vpcTestdataSpec{
			TestdataSpec: testutils.TestdataSpec{
				ID:   time.Now().UnixNano(),
				Zone: testutils.TestZoneName,
			},
		}
		a = vpcInterfaceSpec{Subnet: "a", IP: "10.0.0.22"}
		b = vpcInterfaceSpec{Subnet: "b", IP: "auto"}
	)

	config := func(ifaces ...vpcInterfaceSpec) string {
		spec.Interfaces = ifaces
		return testutils.ParseTestdataConfig("./testdata/017.instance_vpc.tf.tmpl", &spec)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.AccPreCheck(t) },
		ProtoV6ProviderFactories: testutils.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutils.CheckInstanceDestroyV3(&testInstance),
		Steps: []resource.TestStep{
			// Create attached to [a, b].
			{
				Config: config(a, b),
				Check: resource.ComposeAggregateTestCheckFunc(
					testutils.CheckInstanceExistsV3(instanceResource, &testInstance),
					resource.TestCheckResourceAttr(instanceResource, "ip_forwarding", "true"),
					resource.TestCheckResourceAttrPair(instanceResource, "vpc.0.id", "exoscale_vpc.test_vpc", "id"),
					resource.TestCheckResourceAttr(instanceResource, "vpc.0.interfaces.#", "2"),
					resource.TestCheckResourceAttrPair(instanceResource, "vpc.0.interfaces.0.subnet_id", "exoscale_vpc_subnet.test_a", "id"),
					resource.TestCheckResourceAttr(instanceResource, "vpc.0.interfaces.0.ipv4_address_allocated", "10.0.0.22"),
					resource.TestCheckResourceAttrPair(instanceResource, "vpc.0.interfaces.1.subnet_id", "exoscale_vpc_subnet.test_b", "id"),
					resource.TestCheckResourceAttr(instanceResource, "vpc.0.interfaces.1.ipv4_address", "auto"),
					resource.TestCheckResourceAttrSet(instanceResource, "vpc.0.interfaces.1.ipv4_address_allocated"),
				),
			},
			// Import: an "auto" address is imported as the allocated one.
			{
				ResourceName: instanceResource,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return s.RootModule().Resources[instanceResource].Primary.ID + "@" + spec.Zone, nil
				},
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"vpc.0.interfaces.1.ipv4_address",
					"timeouts",
				},
			},
			// Swap: both are reattached, the fixed IP is reused.
			{
				Config: config(b, a),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(instanceResource, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(instanceResource, "vpc.0.interfaces.0.subnet_id", "exoscale_vpc_subnet.test_b", "id"),
					resource.TestCheckResourceAttrPair(instanceResource, "vpc.0.interfaces.1.subnet_id", "exoscale_vpc_subnet.test_a", "id"),
					resource.TestCheckResourceAttr(instanceResource, "vpc.0.interfaces.1.ipv4_address_allocated", "10.0.0.22"),
				),
			},
			// Detach the last interface.
			{
				Config: config(b),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(instanceResource, "vpc.0.interfaces.#", "1"),
					resource.TestCheckResourceAttrPair(instanceResource, "vpc.0.interfaces.0.subnet_id", "exoscale_vpc_subnet.test_b", "id"),
				),
			},
			// Removing the block detaches everything.
			{
				Config: config(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(instanceResource, "vpc.#", "0"),
				),
			},
		},
	})
}

// testResourceVPCIPv6 attaches an instance to an IPv4-only and to a dual
// subnet.
func testResourceVPCIPv6(t *testing.T) {
	t.Parallel()

	if os.Getenv(testutils.EnvBetaFeatures) == "" {
		t.Skipf("env %s not set; skipping VPC IPv6 (private beta) acceptance tests "+
			"(set it if the organization is enrolled in the private betas)", testutils.EnvBetaFeatures)
	}

	const dualSubnet = "exoscale_vpc_subnet.test_dual"

	var (
		testInstance v3.Instance
		spec         = vpcTestdataSpec{
			TestdataSpec: testutils.TestdataSpec{
				ID:   time.Now().UnixNano(),
				Zone: testutils.TestZoneName,
			},
			DualSubnet: true,
		}
		a = vpcInterfaceSpec{Subnet: "a", IP: "10.0.0.22"}
	)

	dual := func(ipv6 string) vpcInterfaceSpec {
		return vpcInterfaceSpec{Subnet: "dual", IP: "10.0.2.22", IPv6: ipv6}
	}
	config := func(ifaces ...vpcInterfaceSpec) string {
		spec.Interfaces = ifaces
		return testutils.ParseTestdataConfig("./testdata/017.instance_vpc.tf.tmpl", &spec)
	}
	expectUpdate := resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{
			plancheck.ExpectResourceAction(instanceResource, plancheck.ResourceActionUpdate),
		},
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.AccPreCheck(t) },
		ProtoV6ProviderFactories: testutils.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutils.CheckInstanceDestroyV3(&testInstance),
		Steps: []resource.TestStep{
			// Create attached to [a, dual], with a fixed IPv6 address.
			{
				Config: config(a, dual("fd00:2::22")),
				Check: resource.ComposeAggregateTestCheckFunc(
					testutils.CheckInstanceExistsV3(instanceResource, &testInstance),
					resource.TestCheckResourceAttr(instanceResource, "vpc.0.interfaces.#", "2"),
					// The IPv4-only subnet allocates no IPv6 address.
					resource.TestCheckResourceAttrPair(instanceResource, "vpc.0.interfaces.0.subnet_id", "exoscale_vpc_subnet.test_a", "id"),
					resource.TestCheckResourceAttr(instanceResource, "vpc.0.interfaces.0.ipv4_address_allocated", "10.0.0.22"),
					resource.TestCheckResourceAttr(instanceResource, "vpc.0.interfaces.0.ipv6_address", "auto"),
					resource.TestCheckNoResourceAttr(instanceResource, "vpc.0.interfaces.0.ipv6_address_allocated"),
					resource.TestCheckResourceAttrPair(instanceResource, "vpc.0.interfaces.1.subnet_id", dualSubnet, "id"),
					resource.TestCheckResourceAttr(instanceResource, "vpc.0.interfaces.1.ipv4_address_allocated", "10.0.2.22"),
					resource.TestCheckResourceAttr(instanceResource, "vpc.0.interfaces.1.ipv6_address", "fd00:2::22"),
					resource.TestCheckResourceAttr(instanceResource, "vpc.0.interfaces.1.ipv6_address_allocated", "fd00:2::22"),
				),
			},
			// Import.
			{
				ResourceName: instanceResource,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return s.RootModule().Resources[instanceResource].Primary.ID + "@" + spec.Zone, nil
				},
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"timeouts"},
			},
			// Leaving ipv6_address out ("auto") keeps the allocated address.
			{
				Config:           config(a, dual("")),
				ConfigPlanChecks: expectUpdate,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(instanceResource, "vpc.0.interfaces.1.ipv6_address", "auto"),
					resource.TestCheckResourceAttr(instanceResource, "vpc.0.interfaces.1.ipv6_address_allocated", "fd00:2::22"),
				),
			},
			// Swap: both are reattached, the platform picks the IPv6 address.
			{
				Config:           config(dual(""), a),
				ConfigPlanChecks: expectUpdate,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(instanceResource, "vpc.0.interfaces.0.subnet_id", dualSubnet, "id"),
					resource.TestCheckResourceAttr(instanceResource, "vpc.0.interfaces.0.ipv4_address_allocated", "10.0.2.22"),
					resource.TestCheckResourceAttr(instanceResource, "vpc.0.interfaces.0.ipv6_address", "auto"),
					resource.TestMatchResourceAttr(instanceResource, "vpc.0.interfaces.0.ipv6_address_allocated", regexp.MustCompile(`^fd00:2:`)),
					resource.TestCheckResourceAttrPair(instanceResource, "vpc.0.interfaces.1.subnet_id", "exoscale_vpc_subnet.test_a", "id"),
					resource.TestCheckNoResourceAttr(instanceResource, "vpc.0.interfaces.1.ipv6_address_allocated"),
				),
			},
			// Request another IPv6 address on the attached instance.
			{
				Config:           config(dual("fd00:2::23"), a),
				ConfigPlanChecks: expectUpdate,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(instanceResource, "vpc.0.interfaces.0.ipv4_address_allocated", "10.0.2.22"),
					resource.TestCheckResourceAttr(instanceResource, "vpc.0.interfaces.0.ipv6_address", "fd00:2::23"),
					resource.TestCheckResourceAttr(instanceResource, "vpc.0.interfaces.0.ipv6_address_allocated", "fd00:2::23"),
				),
			},
		},
	})
}
