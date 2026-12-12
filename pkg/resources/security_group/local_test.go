//go:build local_integration

package security_group_test

import (
	"flag"
	"testing"

	"github.com/exoscale/terraform-provider-exoscale/pkg/testutils"
)

var flagAccount = flag.String("account", "", "account name substring in exoscale.toml (defaults to "+testutils.DefaultLocalAccount+")")

func TestSecurityGroupLocal(t *testing.T) {
	testutils.RunLocal(t, *flagAccount, "TestSecurityGroup", TestSecurityGroup)
}

func TestSecurityGroupRulePortlessLocal(t *testing.T) {
	testutils.RunLocal(t, *flagAccount, "TestSecurityGroupRulePortless", TestSecurityGroupRulePortless)
}
