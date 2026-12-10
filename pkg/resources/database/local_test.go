//go:build local_integration

package database_test

import (
	"flag"
	"testing"

	"github.com/exoscale/terraform-provider-exoscale/pkg/testutils"
)

var flagAccount = flag.String("account", "", "account name substring in exoscale.toml (defaults to "+testutils.DefaultLocalAccount+")")

// TestDatabaseLocal mirrors TestDatabase but pulls credentials from
// ~/.config/exoscale/exoscale.toml via the -account flag. Run with:
//
//	go test -tags=local_integration -run TestDatabaseLocal \
//	  -timeout 60m ./pkg/resources/database/ -account=<name>
func TestDatabaseLocal(t *testing.T) {
	testutils.RunLocal(t, *flagAccount, "TestDatabase", TestDatabase)
}
