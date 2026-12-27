package database_test

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/exoscale/terraform-provider-exoscale/pkg/testutils"
)

func testResourcePgReadReplica(t *testing.T) {
	testResourceReadReplica(t, "pg")
}

func testResourceMysqlReadReplica(t *testing.T) {
	testResourceReadReplica(t, "mysql")
}

func testResourceReadReplica(t *testing.T, serviceType string) {
	t.Parallel()

	primaryName := acctest.RandomWithPrefix(testutils.Prefix)
	replicaName := acctest.RandomWithPrefix(testutils.Prefix)
	replicaResourceName := fmt.Sprintf("exoscale_dbaas_%s_read_replica.test", serviceType)

	config := func(ipFilter string) string {
		return fmt.Sprintf(`
resource "exoscale_dbaas" "primary" {
  name                   = %[1]q
  type                   = %[5]q
  plan                   = "startup-4"
  zone                   = %[3]q
  termination_protection = false

  %[5]s = {
    ip_filter = [%[4]q]
  }
}

resource "exoscale_dbaas_%[5]s_read_replica" "test" {
  name                   = %[2]q
  zone                   = %[3]q
  source_service         = exoscale_dbaas.primary.name
  plan                   = "startup-4"
  ip_filter              = [%[4]q]
  termination_protection = false
}
`, primaryName, replicaName, testutils.TestZoneName, ipFilter, serviceType)
	}

	resource.Test(t, resource.TestCase{
		PreCheck: func() { testutils.AccPreCheck(t) },
		CheckDestroy: resource.ComposeAggregateTestCheckFunc(
			CheckServiceDestroy(serviceType, replicaName),
			CheckServiceDestroy(serviceType, primaryName),
		),
		ProtoV6ProviderFactories: testutils.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// Create
				Config: config("1.2.3.4/32"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(replicaResourceName, "id", replicaName),
					resource.TestCheckResourceAttr(replicaResourceName, "source_service", primaryName),
					resource.TestCheckResourceAttr(replicaResourceName, "state", "running"),
					resource.TestCheckResourceAttr(replicaResourceName, "ip_filter.#", "1"),
					resource.TestCheckTypeSetElemAttr(replicaResourceName, "ip_filter.*", "1.2.3.4/32"),
					resource.TestCheckResourceAttrSet(replicaResourceName, "replication_status"),
					resource.TestCheckResourceAttr(replicaResourceName, "replication_active", "true"),
					resource.TestCheckResourceAttrSet(replicaResourceName, "created_at"),
				),
			},
			{
				// Update in place
				Config: config("5.6.7.8/32"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(replicaResourceName, "ip_filter.#", "1"),
					resource.TestCheckTypeSetElemAttr(replicaResourceName, "ip_filter.*", "5.6.7.8/32"),
					resource.TestCheckResourceAttr(replicaResourceName, "source_service", primaryName),
				),
			},
			{
				// Import
				ResourceName:            replicaResourceName,
				ImportStateId:           fmt.Sprintf("%s@%s", replicaName, testutils.TestZoneName),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"replication_status", "replication_active", "state"},
			},
		},
	})
}
