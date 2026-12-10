---
page_title: sks cluster data sources migration guide
description: |-
    migrating exoscale_sks_cluster and exoscale_sks_cluster_list data sources from provider version ~> 0.79.x to ~> 0.80.x
---

# Migrating SKS Cluster Data Sources from v0.79.x to v0.80.x

This guide covers the migration of the `exoscale_sks_cluster` and `exoscale_sks_cluster_list` data sources from provider version ~> 0.79.x to ~> 0.80.x.

## Overview

The `addons` attribute was removed from the `exoscale_sks_cluster` resource in a previous release, replaced by the `exoscale_ccm`, `exoscale_csi`, `metrics_server` and `enable_karpenter` booleans. From v0.80.0, the `exoscale_sks_cluster` and `exoscale_sks_cluster_list` data sources follow: `addons` is removed, and the same four booleans are exposed instead.

A configuration that still references `addons` fails at plan with an error such as:

```
Error: Unsupported attribute

This object has no argument, nested block, or exported attribute named "addons".
```

Since these are data sources, they are fully re-read on every `plan`/`apply`: only the configuration needs to change, and no `terraform state` operation is needed.

~> **Note:** Before migrating your configuration you need to ensure you use the latest version of Terraform and have a clean configuration.

## What has Changed

### `addons` Replaced by One Boolean per Add-on

| `addons` value                         | Replacement attribute |
|----------------------------------------|-----------------------|
| `exoscale-cloud-controller`            | `exoscale_ccm`        |
| `exoscale-container-storage-interface` | `exoscale_csi`        |
| `metrics-server`                       | `metrics_server`      |
| `karpenter`                            | `enable_karpenter`    |

Each attribute is `true` when the add-on is deployed on the cluster, `false` otherwise.

**Before (v0.79.x):**
```hcl
data "exoscale_sks_cluster" "my_cluster" {
  zone = "ch-gva-2"
  name = "my-cluster"
}

output "ccm_enabled" {
  value = contains(data.exoscale_sks_cluster.my_cluster.addons, "exoscale-cloud-controller")
}
```

**After (v0.80.x):**
```hcl
data "exoscale_sks_cluster" "my_cluster" {
  zone = "ch-gva-2"
  name = "my-cluster"
}

output "ccm_enabled" {
  value = data.exoscale_sks_cluster.my_cluster.exoscale_ccm
}
```

The same applies to every item of `exoscale_sks_cluster_list`'s `clusters` attribute:

**Before (v0.79.x):**
```hcl
data "exoscale_sks_cluster_list" "all" {
  zone = "ch-gva-2"
}

locals {
  clusters_with_csi = [
    for c in data.exoscale_sks_cluster_list.all.clusters : c.name
    if contains(c.addons, "exoscale-container-storage-interface")
  ]
}
```

**After (v0.80.x):**
```hcl
data "exoscale_sks_cluster_list" "all" {
  zone = "ch-gva-2"
}

locals {
  clusters_with_csi = [
    for c in data.exoscale_sks_cluster_list.all.clusters : c.name
    if c.exoscale_csi
  ]
}
```

## Migration Steps

### 1. Update Provider Version

```hcl
terraform {
  required_providers {
    exoscale = {
      source  = "exoscale/exoscale"
      version = "~> 0.80.0"
    }
  }
}
```

### 2. Update Your Configuration

Replace every reference to `addons` on an `exoscale_sks_cluster` data source, or on an item of an `exoscale_sks_cluster_list` data source's `clusters`, with the matching boolean from the table above.

### 3. Verify Changes

After updating your configuration:

1. Run `terraform init -upgrade` to upgrade the provider.
2. Run `terraform plan` to verify there are no errors and no unexpected changes.

## Additional Resources
- [exoscale_sks_cluster Data Source](https://registry.terraform.io/providers/exoscale/exoscale/latest/docs/data-sources/sks_cluster)
- [exoscale_sks_cluster_list Data Source](https://registry.terraform.io/providers/exoscale/exoscale/latest/docs/data-sources/sks_cluster_list)
