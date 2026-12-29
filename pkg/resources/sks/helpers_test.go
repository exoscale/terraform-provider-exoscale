package sks

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	egoscale "github.com/exoscale/egoscale/v3"
	"github.com/exoscale/egoscale/v3/credentials"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeSKSVersionsTransport struct {
	versions []string
}

func (t *fakeSKSVersionsTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	body, err := json.Marshal(map[string]any{
		"sks-cluster-versions": t.versions,
	})
	if err != nil {
		return nil, err
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(bytes.NewReader(body)),
		Header:     make(http.Header),
	}, nil
}

func TestResolveSKSClusterVersion(t *testing.T) {
	t.Parallel()

	fakeClusterVersions := []string{"1.36.1", "1.35.2", "1.34.5"}

	client, err := egoscale.NewClient(
		credentials.NewStaticCredentials("foo", "bar"),
		egoscale.ClientOptWithHTTPClient(&http.Client{
			Transport: &fakeSKSVersionsTransport{fakeClusterVersions},
		}),
	)
	if err != nil {
		t.Fatalf("failed to create egoscale dummy client: %v", err)
	}

	ctx := context.Background()

	tests := []struct {
		name            string
		inputVersion    string
		expectedVersion string
		errorMsg        string
	}{
		{
			name:            "major.minor resolves to corresponding major.minor.patch",
			inputVersion:    strings.Join(strings.Split(fakeClusterVersions[1], ".")[:2], "."),
			expectedVersion: fakeClusterVersions[1],
		},
		{
			name:            "empty version resolves to latest version",
			inputVersion:    "",
			expectedVersion: fakeClusterVersions[0],
		},
		{
			name:            "major.minor.patch is returned as-is",
			inputVersion:    fakeClusterVersions[1],
			expectedVersion: fakeClusterVersions[1],
		},
		{
			name:         "unsupported major.minor throws error",
			inputVersion: "1.2",
			errorMsg:     "the SKS cluster version 1.2 is not supported",
		},
		{
			name:         "version fits no format",
			inputVersion: "foo",
			errorMsg:     "error resolving the provided SKS cluster version: foo",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := resolveSKSClusterVersion(ctx, client, tt.inputVersion)
			assert.Equal(t, tt.expectedVersion, result)
			if tt.errorMsg != "" {
				assert.ErrorContains(t, err, tt.errorMsg)
			}
		})
	}
}

func TestSKSNodepoolMIGProfiles(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		family    string
		profile   string
		expected  *egoscale.NvidiaMigProfiles
		expectErr bool
	}{
		{
			name:     "a30 family",
			family:   string(egoscale.InstanceTypeFamilyGpua30),
			profile:  "2g.12gb",
			expected: &egoscale.NvidiaMigProfiles{A3024gb: egoscale.NvidiaMigProfileA3024gb("2g.12gb")},
		},
		{
			name:     "rtxpro6000 family",
			family:   string(egoscale.InstanceTypeFamilyGpurtx6000pro),
			profile:  "1g.24gb+me.all",
			expected: &egoscale.NvidiaMigProfiles{Rtxpro600096gb: egoscale.NvidiaMigProfileRtxpro600096gb("1g.24gb+me.all")},
		},
		{
			name:      "non-GPU family",
			family:    string(egoscale.InstanceTypeFamilyStandard),
			profile:   "2g.12gb",
			expectErr: true,
		},
		{
			name:      "non-MIG GPU family",
			family:    string(egoscale.InstanceTypeFamilyGpua5000),
			profile:   "2g.12gb",
			expectErr: true,
		},
		{
			name:      "invalid profile for family",
			family:    string(egoscale.InstanceTypeFamilyGpua30),
			profile:   "1g.24gb", // an rtxpro6000 value
			expectErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := sksNodepoolMIGProfiles(tt.family, tt.profile)
			if tt.expectErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.expected, got)
		})
	}
}

func TestSKSNodepoolMIGProfile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		input    *egoscale.NvidiaMigProfiles
		expected string
	}{
		{
			name:     "nil",
			input:    nil,
			expected: "",
		},
		{
			name:     "empty struct",
			input:    &egoscale.NvidiaMigProfiles{},
			expected: "",
		},
		{
			name:     "a30 set",
			input:    &egoscale.NvidiaMigProfiles{A3024gb: egoscale.NvidiaMigProfileA3024gb("4g.24gb")},
			expected: "4g.24gb",
		},
		{
			name:     "rtxpro6000 set",
			input:    &egoscale.NvidiaMigProfiles{Rtxpro600096gb: egoscale.NvidiaMigProfileRtxpro600096gb("2g.48gb+gfx")},
			expected: "2g.48gb+gfx",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.expected, sksNodepoolMIGProfile(tt.input))
		})
	}
}

func TestSKSNodepoolMIGProfilesRoundTrip(t *testing.T) {
	t.Parallel()

	profiles, err := sksNodepoolMIGProfiles(string(egoscale.InstanceTypeFamilyGpurtx6000pro), "2g.48gb-me")
	require.NoError(t, err)
	require.Equal(t, "2g.48gb-me", sksNodepoolMIGProfile(profiles))
}

func TestParseSKSNodepoolTaintV3(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		input     string
		expected  *egoscale.SKSNodepoolTaint
		expectErr bool
	}{
		{
			name:     "valid",
			input:    "test:NoSchedule",
			expected: &egoscale.SKSNodepoolTaint{Value: "test", Effect: "NoSchedule"},
		},
		{
			name:      "missing effect",
			input:     "test",
			expectErr: true,
		},
		{
			name:      "empty value",
			input:     ":NoSchedule",
			expectErr: true,
		},
		{
			name:      "empty effect",
			input:     "test:",
			expectErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseSKSNodepoolTaintV3(tt.input)
			if tt.expectErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.expected, got)
		})
	}
}

func TestSKSNodepoolInstanceTypeFamily(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "standard", sksNodepoolInstanceTypeFamily("standard.medium"))
	assert.Equal(t, "gpua30", sksNodepoolInstanceTypeFamily("GPUA30.huge"))
}

func TestSKSNodepoolCPUManager(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	obj, diags := sksNodepoolCPUManager(ctx, nil)
	assert.False(t, diags.HasError())
	assert.True(t, obj.IsNull())

	obj, diags = sksNodepoolCPUManager(ctx, &egoscale.CPUManager{
		Policy:          egoscale.CPUManagerPolicyStatic,
		PolicyOptions:   []string{"distribute-cpus-across-numa"},
		ReconcilePeriod: "10s",
	})
	assert.False(t, diags.HasError())
	assert.False(t, obj.IsNull())

	var model cpuManagerModel
	assert.False(t, obj.As(ctx, &model, basetypes.ObjectAsOptions{}).HasError())
	assert.Equal(t, "static", model.Policy.ValueString())
	assert.Equal(t, "10s", model.ReconcilePeriod.ValueString())

	var policyOptions []string
	assert.False(t, model.PolicyOptions.ElementsAs(ctx, &policyOptions, false).HasError())
	assert.Equal(t, []string{"distribute-cpus-across-numa"}, policyOptions)

	// The API omits "policy-options" when the nodepool has no options, so
	// the attribute reads back as null (the resource schema rejects empty
	// sets, which the user cannot express anyway).
	obj, diags = sksNodepoolCPUManager(ctx, &egoscale.CPUManager{
		Policy: egoscale.CPUManagerPolicyNone,
	})
	assert.False(t, diags.HasError())
	assert.False(t, obj.As(ctx, &model, basetypes.ObjectAsOptions{}).HasError())
	assert.True(t, model.PolicyOptions.IsNull())
}

func TestSKSNodepoolReservedResources(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	obj, diags := sksNodepoolReservedResources(ctx, nil)
	assert.False(t, diags.HasError())
	assert.True(t, obj.IsNull())

	obj, diags = sksNodepoolReservedResources(ctx, &egoscale.ReservedResources{
		CPU:              "200m",
		EphemeralStorage: "1Gi",
		Memory:           "512Mi",
	})
	assert.False(t, diags.HasError())
	assert.False(t, obj.IsNull())

	var model reservedResourcesModel
	assert.False(t, obj.As(ctx, &model, basetypes.ObjectAsOptions{}).HasError())
	assert.Equal(t, "200m", model.CPU.ValueString())
	assert.Equal(t, "1Gi", model.EphemeralStorage.ValueString())
	assert.Equal(t, "512Mi", model.Memory.ValueString())

	// Unset reservations are stored as null attributes, not empty strings.
	obj, diags = sksNodepoolReservedResources(ctx, &egoscale.ReservedResources{CPU: "200m"})
	assert.False(t, diags.HasError())
	assert.False(t, obj.IsNull())
	assert.False(t, obj.As(ctx, &model, basetypes.ObjectAsOptions{}).HasError())
	assert.Equal(t, "200m", model.CPU.ValueString())
	assert.True(t, model.EphemeralStorage.IsNull())
	assert.True(t, model.Memory.IsNull())
}

func TestCheckCPUManagerPolicy(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	cpuManager := func(policy types.String, policyOptions ...string) types.Object {
		var options types.Set
		if len(policyOptions) == 0 {
			options = types.SetNull(types.StringType)
		} else {
			var diags diag.Diagnostics
			options, diags = types.SetValueFrom(ctx, types.StringType, policyOptions)
			require.False(t, diags.HasError())
		}

		obj, diags := types.ObjectValueFrom(ctx, cpuManagerAttrTypes(), cpuManagerModel{
			Policy:          policy,
			PolicyOptions:   options,
			ReconcilePeriod: types.StringNull(),
		})
		require.False(t, diags.HasError())
		return obj
	}

	reserved := func(cpu types.String) types.Object {
		obj, diags := types.ObjectValueFrom(ctx, reservedResourcesAttrTypes(), reservedResourcesModel{
			CPU:              cpu,
			EphemeralStorage: types.StringNull(),
			Memory:           types.StringNull(),
		})
		require.False(t, diags.HasError())
		return obj
	}

	tests := []struct {
		name           string
		cpuManager     types.Object
		kubeReserved   types.Object
		systemReserved types.Object
		expectErr      bool
	}{
		{
			name:       "no cpu_manager block",
			cpuManager: types.ObjectNull(cpuManagerAttrTypes()),
		},
		{
			name:       "none policy without reservation",
			cpuManager: cpuManager(types.StringValue("none")),
		},
		{
			name:       "none policy with policy options",
			cpuManager: cpuManager(types.StringValue("none"), "distribute-cpus-across-numa"),
			expectErr:  true,
		},
		{
			name:       "null policy with policy options",
			cpuManager: cpuManager(types.StringNull(), "full-pcpus-only"),
			expectErr:  true,
		},
		{
			name:         "static policy with kube_reserved cpu",
			cpuManager:   cpuManager(types.StringValue("static")),
			kubeReserved: reserved(types.StringValue("200m")),
		},
		{
			name:           "static policy with system_reserved cpu",
			cpuManager:     cpuManager(types.StringValue("static")),
			systemReserved: reserved(types.StringValue("100m")),
		},
		{
			name:         "static policy with policy options and reservation",
			cpuManager:   cpuManager(types.StringValue("static"), "full-pcpus-only"),
			kubeReserved: reserved(types.StringValue("200m")),
		},
		{
			name:       "static policy without reservation",
			cpuManager: cpuManager(types.StringValue("static")),
			expectErr:  true,
		},
		{
			name:         "static policy with memory-only reservation",
			cpuManager:   cpuManager(types.StringValue("static")),
			kubeReserved: reserved(types.StringNull()),
			expectErr:    true,
		},
		{
			name:         "static policy with unknown kube_reserved cpu",
			cpuManager:   cpuManager(types.StringValue("static")),
			kubeReserved: reserved(types.StringUnknown()),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var diags diag.Diagnostics
			checkCPUManagerPolicy(ctx, ResourceNodepoolModel{
				CPUManager:     tt.cpuManager,
				KubeReserved:   tt.kubeReserved,
				SystemReserved: tt.systemReserved,
			}, &diags)
			if tt.expectErr {
				assert.True(t, diags.HasError())
			} else {
				assert.False(t, diags.HasError())
			}
		})
	}
}
