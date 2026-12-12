//go:build local_integration

package sks_test

import (
	"flag"
	"testing"

	"github.com/exoscale/terraform-provider-exoscale/pkg/testutils"
)

var flagAccount = flag.String("account", "", "account name substring in exoscale.toml (defaults to "+testutils.DefaultLocalAccount+")")

// The TestXxxLocal functions below mirror the corresponding acceptance tests,
// but pull the API credentials from ~/.config/exoscale/exoscale.toml via the
// -account flag

func TestAccResourceSKSNodepoolLocal(t *testing.T) {
	testutils.RunLocal(t, *flagAccount, "TestAccResourceSKSNodepool", TestAccResourceSKSNodepool)
}

func TestAccResourceSKSClusterLocal(t *testing.T) {
	testutils.RunLocal(t, *flagAccount, "TestAccResourceSKSCluster", TestAccResourceSKSCluster)
}

func TestAccResourceSKSClusterWithAuditLocal(t *testing.T) {
	testutils.RunLocal(t, *flagAccount, "TestAccResourceSKSClusterWithAudit", TestAccResourceSKSClusterWithAudit)
}

func TestAccResourceSKSClusterWithKarpenterLocal(t *testing.T) {
	testutils.RunLocal(t, *flagAccount, "TestAccResourceSKSClusterWithKarpenter", TestAccResourceSKSClusterWithKarpenter)
}

func TestAccResourceSKSClusterWithAllowedNetworksLocal(t *testing.T) {
	testutils.RunLocal(t, *flagAccount, "TestAccResourceSKSClusterWithAllowedNetworks", TestAccResourceSKSClusterWithAllowedNetworks)
}

func TestAccResourceSKSKubeconfigLocal(t *testing.T) {
	testutils.RunLocal(t, *flagAccount, "TestAccResourceSKSKubeconfig", TestAccResourceSKSKubeconfig)
}

func TestAccDataSourceSKSNodepoolLocal(t *testing.T) {
	testutils.RunLocal(t, *flagAccount, "TestAccDataSourceSKSNodepool", TestAccDataSourceSKSNodepool)
}

func TestAccDataSourceSKSNodepoolListLocal(t *testing.T) {
	testutils.RunLocal(t, *flagAccount, "TestAccDataSourceSKSNodepoolList", TestAccDataSourceSKSNodepoolList)
}

func TestAccDataSourceSKSClusterLocal(t *testing.T) {
	testutils.RunLocal(t, *flagAccount, "TestAccDataSourceSKSCluster", TestAccDataSourceSKSCluster)
}

func TestAccDataSourceSKSClusterListLocal(t *testing.T) {
	testutils.RunLocal(t, *flagAccount, "TestAccDataSourceSKSClusterList", TestAccDataSourceSKSClusterList)
}
