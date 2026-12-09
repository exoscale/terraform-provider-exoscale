//go:build local_integration

package anti_affinity_group_test

import (
	"flag"
	"testing"

	"github.com/exoscale/terraform-provider-exoscale/pkg/testutils"
)

var flagAccount = flag.String("account", "", "account name substring in exoscale.toml (defaults to "+testutils.DefaultLocalAccount+")")

func TestAntiAffinityGroupLocal(t *testing.T) {
	testutils.RunLocal(t, *flagAccount, "TestAntiAffinityGroup", TestAntiAffinityGroup)
}
