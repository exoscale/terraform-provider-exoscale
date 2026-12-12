//go:build local_integration

package ai_test

import (
	"flag"
	"testing"

	"github.com/exoscale/terraform-provider-exoscale/pkg/testutils"
)

var flagAccount = flag.String("account", "", "account name substring in exoscale.toml (defaults to "+testutils.DefaultLocalAccount+")")

func TestAIModelLocal(t *testing.T) {
	testutils.RunLocal(t, *flagAccount, "TestAIModel", TestAIModel)
}

func TestAIDeploymentLocal(t *testing.T) {
	testutils.RunLocal(t, *flagAccount, "TestAIDeployment", TestAIDeployment)
}

func TestAIAPIKeyLocal(t *testing.T) {
	testutils.RunLocal(t, *flagAccount, "TestAIAPIKey", TestAIAPIKey)
}
