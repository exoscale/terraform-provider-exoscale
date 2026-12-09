package testutils

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// DefaultLocalAccount is the substring matched against the account name in
// the local exoscale.toml when -account is not provided to `go test`.
const DefaultLocalAccount = "owner-production"

// LoadLocalCreds reads an Exoscale account block from the local exoscale.toml
// whose name contains `account` and exports its credentials to the test
// process via t.Setenv: EXOSCALE_API_KEY, EXOSCALE_API_SECRET, and, when the
// block defines them, EXOSCALE_ZONE, EXOSCALE_API_ENDPOINT and EXOSCALE_API_ENVIRONMENT.
// The config file is resolved in
// the same order as the CLI: $EXOSCALE_CONFIG if set, otherwise
// $UserConfigDir/exoscale/exoscale.toml
// (e.g. ~/.config/exoscale/exoscale.toml on Linux,
// ~/Library/Application Support/exoscale/exoscale.toml on macOS).
//
// Also sets TF_ACC=1 if unset, so `resource.Test()` (which gates on the env
// var) runs without the caller having to remember to export it. A pre-set
// TF_ACC is respected.
//
// Use only from `_test.go` files gated by `//go:build local_integration`.
// Never link this into CI.
func LoadLocalCreds(t *testing.T, account string) {
	t.Helper()

	explicit := account != ""
	if account == "" {
		account = DefaultLocalAccount
	}

	if os.Getenv("TF_ACC") == "" {
		t.Setenv("TF_ACC", "1")
	}

	path, err := localConfigPath()
	if err != nil {
		t.Fatalf("LoadLocalCreds: %v", err)
	}
	toml, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("LoadLocalCreds: read %s: %v", path, err)
	}

	for _, block := range strings.Split(string(toml), "[[accounts]]")[1:] {
		if !strings.Contains(block, account) {
			continue
		}
		key := tomlStringValue(block, "key")
		secret := tomlStringValue(block, "secret")
		if key == "" || secret == "" {
			continue
		}
		t.Setenv("EXOSCALE_API_KEY", key)
		t.Setenv("EXOSCALE_API_SECRET", secret)
		if zone := tomlStringValue(block, "defaultZone"); zone != "" {
			t.Setenv("EXOSCALE_ZONE", zone)
		}
		if endpoint := tomlStringValue(block, "endpoint"); endpoint != "" {
			t.Setenv("EXOSCALE_API_ENDPOINT", endpoint)
		}
		if environment := tomlStringValue(block, "environment"); environment != "" {
			t.Setenv("EXOSCALE_API_ENVIRONMENT", environment)
		}
		return
	}

	if explicit {
		t.Fatalf("LoadLocalCreds: no account matching %q in %s", account, path)
	}
	// The default account is not in the local config: the caller probably
	// only wants the non-local tests, skip rather than fail.
	t.Skipf("LoadLocalCreds: no account matching the default %q in %s; pass -account=<name> to select an account", account, path)
}

// RunLocal loads the local account's credentials for t (see LoadLocalCreds)
// and then runs f as a subtest of t.
//
// The subtest indirection matters: LoadLocalCreds sets environment variables
// with t.Setenv, and since Go 1.24 a test that calls t.Setenv may not call
// t.Parallel. Acceptance tests call t.Parallel, so they must run on a
// different *testing.T than the one that loaded the credentials.
func RunLocal(t *testing.T, account, name string, f func(t *testing.T)) {
	t.Helper()

	LoadLocalCreds(t, account)
	t.Run(name, f)
}

// tomlStringValue extracts a single-quoted string value for `key` from a raw
// `[[accounts]]` block. Avoids pulling in a toml dependency for a one-off
// read of three fields.
func tomlStringValue(block, key string) string {
	prefix := key + " = '"
	for _, line := range strings.Split(block, "\n") {
		line = strings.TrimSpace(line)
		if after, ok := strings.CutPrefix(line, prefix); ok {
			return strings.TrimSuffix(after, "'")
		}
	}
	return ""
}

// localConfigPath returns the path to the local exoscale.toml. $EXOSCALE_CONFIG
// overrides; otherwise it lives under os.UserConfigDir() so the path matches
// the CLI's lookup on every platform.
func localConfigPath() (string, error) {
	if p := os.Getenv("EXOSCALE_CONFIG"); p != "" {
		return p, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "exoscale", "exoscale.toml"), nil
}
