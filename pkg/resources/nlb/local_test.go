//go:build local_integration

package nlb_test

import (
	"flag"
	"testing"

	"github.com/exoscale/terraform-provider-exoscale/pkg/testutils"
)

var flagAccount = flag.String("account", "", "account name substring in exoscale.toml (defaults to "+testutils.DefaultLocalAccount+")")

func TestNLBLocal(t *testing.T) {
	testutils.RunLocal(t, *flagAccount, "TestNLB", TestNLB)
}
