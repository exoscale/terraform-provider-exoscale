---
page_title: security_group_rule migration guide
description: |-
    migrating security_group_rule resources from provider version ~> 0.78.x to ~> 0.79.x
---

# Migrating Security Group Rule from v0.78.x to v0.79.x

This guide covers the migration of the `exoscale_security_group_rule` resource from provider version ~> 0.78.x to ~> 0.79.x.

## Overview

The `AH`, `ESP`, `GRE`, `IPIP` and `ALL` protocols match no port and no ICMP type/code. Up to v0.78.x, a `start_port`/`end_port` or an `icmp_type`/`icmp_code` set with one of these protocols was not sent to Exoscale: the rule was created without it, but Terraform kept the value in its state.

From v0.79.0, `terraform plan` rejects such a rule, with an error such as:

```
Error: start_port not accepted with protocol ESP
```

`terraform plan` also rejects a rule whose port range or ICMP type/code does not match its protocol:

- a `start_port`/`end_port` with the `ICMP` and `ICMPv6` protocols,
- an `icmp_type`/`icmp_code` with the `TCP` and `UDP` protocols, `TCP` being the default when `protocol` is not set.

Only the configuration needs to change: no rule is recreated, and no `terraform state` operation is needed.

~> **Note:** Before migrating resources you need to ensure you use the latest version of Terraform and have a clean configuration.

## What has Changed

### No Port or ICMP Type/Code with `AH`, `ESP`, `GRE`, `IPIP` and `ALL`

Remove `start_port`, `end_port`, `icmp_type` and `icmp_code` from every `exoscale_security_group_rule` whose `protocol` is `AH`, `ESP`, `GRE`, `IPIP` or `ALL`. They had no effect on the rule.

**Before (v0.78.x):**
```hcl
resource "exoscale_security_group_rule" "my_rule" {
  security_group_id = exoscale_security_group.my_security_group.id
  type              = "INGRESS"
  protocol          = "ESP"
  cidr              = "203.0.113.0/24"
  start_port        = 500
  end_port          = 500
}
```

**After (v0.79.x):**
```hcl
resource "exoscale_security_group_rule" "my_rule" {
  security_group_id = exoscale_security_group.my_security_group.id
  type              = "INGRESS"
  protocol          = "ESP"
  cidr              = "203.0.113.0/24"
}
```

The next refresh drops the removed values from the Terraform state, so that it matches the rule on Exoscale. References to them, e.g. `exoscale_security_group_rule.my_rule.start_port`, now return `null`.

### No Port with `ICMP` and `ICMPv6`, No ICMP Type/Code with `TCP` and `UDP`

`ICMP` and `ICMPv6` rules match an ICMP type/code: remove `start_port` and `end_port` from them. `TCP` and `UDP` rules match a port range: remove `icmp_type` and `icmp_code` from them, including from the rules without `protocol`, which default to `TCP`.

**Before (v0.78.x):**
```hcl
resource "exoscale_security_group_rule" "my_rule" {
  security_group_id = exoscale_security_group.my_security_group.id
  type              = "INGRESS"
  protocol          = "ICMP"
  cidr              = "203.0.113.0/24"
  icmp_type         = 8
  icmp_code         = 0
  start_port        = 80
  end_port          = 80
}
```

**After (v0.79.x):**
```hcl
resource "exoscale_security_group_rule" "my_rule" {
  security_group_id = exoscale_security_group.my_security_group.id
  type              = "INGRESS"
  protocol          = "ICMP"
  cidr              = "203.0.113.0/24"
  icmp_type         = 8
  icmp_code         = 0
}
```

Rules whose port range or ICMP type/code matches their protocol are not affected.

## Migration Steps

### 1. Update Provider Version

```hcl
terraform {
  required_providers {
    exoscale = {
      source  = "exoscale/exoscale"
      version = "~> 0.79.0"
    }
  }
}
```

### 2. Update Your Configuration

For every `exoscale_security_group_rule` resource:

- with an `AH`, `ESP`, `GRE`, `IPIP` or `ALL` protocol, remove the `start_port`, `end_port`, `icmp_type` and `icmp_code` arguments,
- with an `ICMP` or `ICMPv6` protocol, remove the `start_port` and `end_port` arguments,
- with a `TCP` or `UDP` protocol, or no `protocol`, remove the `icmp_type` and `icmp_code` arguments,

as shown above.

### 3. Verify Changes

After updating your configuration:

1. Run `terraform init -upgrade` to upgrade the provider.
2. Run `terraform plan` to verify there are no changes.

You should see output similar to:

```
No changes. Your infrastructure matches the configuration.

Terraform has compared your real infrastructure against your configuration
and found no differences, so no changes are needed.
```

## Additional Resources
- [exoscale_security_group_rule Resource](https://registry.terraform.io/providers/exoscale/exoscale/latest/docs/resources/security_group_rule)
