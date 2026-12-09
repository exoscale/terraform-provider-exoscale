package instance_pool_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	v3 "github.com/exoscale/egoscale/v3"

	"github.com/exoscale/terraform-provider-exoscale/pkg/testutils"
)

type vpcTestdataSpec struct {
	testutils.TestdataSpec
	Description string
	VPC         string
	Subnets     []string
}

// checkVPC checks that the pool is attached, in the state and through the
// API, to the given subnets of the VPC in order, or to no VPC when vpc is
// empty. The pool must have been fetched by CheckInstancePoolExists first.
func checkVPC(pool *v3.InstancePool, vpc string, subnets ...string) resource.TestCheckFunc {
	if vpc == "" {
		return resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckNoResourceAttr(poolResource, "vpc.id"),
			func(s *terraform.State) error {
				if pool.Vpc != nil {
					return fmt.Errorf("instance pool is attached to VPC %s, expected none", pool.Vpc.ID)
				}
				return nil
			},
		)
	}

	checks := []resource.TestCheckFunc{
		resource.TestCheckResourceAttrPair(poolResource, "vpc.id", vpc, "id"),
		resource.TestCheckResourceAttr(poolResource, "vpc.subnet_ids.#", fmt.Sprint(len(subnets))),
		func(s *terraform.State) error {
			if pool.Vpc == nil {
				return fmt.Errorf("instance pool is not attached to any VPC")
			}

			vpcID, err := testutils.AttrFromState(s, vpc, "id")
			if err != nil {
				return err
			}
			if pool.Vpc.ID.String() != vpcID {
				return fmt.Errorf("instance pool is attached to VPC %s, expected %s", pool.Vpc.ID, vpcID)
			}

			if len(pool.Vpc.Subnets) != len(subnets) {
				return fmt.Errorf("instance pool is attached to %d subnets, expected %d", len(pool.Vpc.Subnets), len(subnets))
			}
			for i, subnet := range subnets {
				id, err := testutils.AttrFromState(s, subnet, "id")
				if err != nil {
					return err
				}
				if got := pool.Vpc.Subnets[i].ID.String(); got != id {
					return fmt.Errorf("subnet %d of the instance pool is %s, expected %s (%s)", i, got, id, subnet)
				}
			}

			return nil
		},
	}
	for i, subnet := range subnets {
		checks = append(checks, resource.TestCheckResourceAttrPair(poolResource, fmt.Sprintf("vpc.subnet_ids.%d", i), subnet, "id"))
	}

	return resource.ComposeAggregateTestCheckFunc(checks...)
}

func testResourceVPC(t *testing.T) {
	t.Parallel()

	var (
		instancePool v3.InstancePool

		spec = vpcTestdataSpec{
			TestdataSpec: testutils.TestdataSpec{
				ID:   time.Now().UnixNano(),
				Zone: testutils.TestZoneName,
			},
		}

		vpc   = "exoscale_vpc.test"
		other = "exoscale_vpc.other"
		a     = "exoscale_vpc_subnet.test_a"
		b     = "exoscale_vpc_subnet.test_b"
		c     = "exoscale_vpc_subnet.other_c"
	)

	config := func(vpc string, subnets ...string) string {
		spec.VPC = vpc
		spec.Subnets = subnets
		return testutils.ParseTestdataConfig("./testdata/011.resource_vpc.tf.tmpl", &spec)
	}

	expectUpdate := resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{
			plancheck.ExpectResourceAction(poolResource, plancheck.ResourceActionUpdate),
		},
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.AccPreCheck(t) },
		ProtoV6ProviderFactories: testutils.TestAccProtoV6ProviderFactories,
		CheckDestroy:             testutils.CheckInstancePoolDestroy(&instancePool),
		Steps: []resource.TestStep{
			// 1 Create attached to [a, b].
			{
				Config: config("test", "test_a", "test_b"),
				Check: resource.ComposeAggregateTestCheckFunc(
					testutils.CheckInstancePoolExists(poolResource, &instancePool),
					checkVPC(&instancePool, vpc, a, b),
				),
			},

			// 2 Import: <ID>@<ZONE>.
			{
				ResourceName: poolResource,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return s.RootModule().Resources[poolResource].Primary.ID + "@" + spec.Zone, nil
				},
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					// The pool may still be scaling when the test imports it.
					"state",
					"timeouts",
				},
			},

			// 3 Updating something else keeps the subnets: the API detaches the
			// ones left out of the update request.
			{
				Config: func() string {
					spec.Description = "updated"
					return config("test", "test_a", "test_b")
				}(),
				ConfigPlanChecks: expectUpdate,
				Check: resource.ComposeAggregateTestCheckFunc(
					testutils.CheckInstancePoolExists(poolResource, &instancePool),
					resource.TestCheckResourceAttr(poolResource, "description", "updated"),
					checkVPC(&instancePool, vpc, a, b),
				),
			},

			// 4 Swap: the order is kept, in place.
			{
				Config:           config("test", "test_b", "test_a"),
				ConfigPlanChecks: expectUpdate,
				Check: resource.ComposeAggregateTestCheckFunc(
					testutils.CheckInstancePoolExists(poolResource, &instancePool),
					checkVPC(&instancePool, vpc, b, a),
				),
			},

			// 5 Detach the last subnet.
			{
				Config:           config("test", "test_b"),
				ConfigPlanChecks: expectUpdate,
				Check: resource.ComposeAggregateTestCheckFunc(
					testutils.CheckInstancePoolExists(poolResource, &instancePool),
					checkVPC(&instancePool, vpc, b),
				),
			},

			// 6 Move to another VPC.
			{
				Config:           config("other", "other_c"),
				ConfigPlanChecks: expectUpdate,
				Check: resource.ComposeAggregateTestCheckFunc(
					testutils.CheckInstancePoolExists(poolResource, &instancePool),
					checkVPC(&instancePool, other, c),
				),
			},

			// 7 Removing the VPC detaches everything.
			{
				Config:           config(""),
				ConfigPlanChecks: expectUpdate,
				Check: resource.ComposeAggregateTestCheckFunc(
					testutils.CheckInstancePoolExists(poolResource, &instancePool),
					checkVPC(&instancePool, ""),
				),
			},

			// 8 Attach again to an existing pool.
			{
				Config:           config("test", "test_a"),
				ConfigPlanChecks: expectUpdate,
				Check: resource.ComposeAggregateTestCheckFunc(
					testutils.CheckInstancePoolExists(poolResource, &instancePool),
					checkVPC(&instancePool, vpc, a),
				),
			},
		},
	})
}
