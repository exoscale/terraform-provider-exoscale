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
// -account flag (see testutils.LoadLocalCreds). The zone the SKS tests run in
// is taken from the account's defaultZone, and its endpoint (e.g. ppapi) is
// honoured through EXOSCALE_API_ENDPOINT. Run one with:
//
//	go test -tags=local_integration -run TestAccResourceSKSNodepoolLocal \
//	  -timeout 60m ./pkg/resources/sks/ -account=<name>
//
// (an unanchored -run pattern like TestAccResourceSKSNodepool matches the
// Local entry point as well as the plain test, which is skipped when TF_ACC
// is not set in the environment; note that -account must come after the
// package path, as the go tool only passes unknown flags to the test binary
// in that position).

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
