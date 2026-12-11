//go:build local_integration

package block_storage_test

import (
	"flag"
	"testing"

	"github.com/exoscale/terraform-provider-exoscale/pkg/testutils"
)

var flagAccount = flag.String("account", "", "account name substring in exoscale.toml (defaults to "+testutils.DefaultLocalAccount+")")

func TestBlockStorageLocal(t *testing.T) {
	testutils.RunLocal(t, *flagAccount, "TestBlockStorage", TestBlockStorage)
}
