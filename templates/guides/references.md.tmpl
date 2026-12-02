---
page_title: "References"
subcategory: ""
description: |-
  The reference syntax moshlabs_reference resolves: one string, exactly one context.
---

# References

A reference names one context in `context.json`, plus an optional resource name, relative to a starting context. The tree is `platform` > `account` > `environment` > `service`. Every reference resolves to exactly one context or fails; nothing falls back.

```
ref       = [ platform ":" ] [ path ] [ "#" name ]
path      = "/" [ account [ "/" environment [ "/" service ] ] ]
          | "./" segment { "/" segment }
          | { ".." "/" } [ segment { "/" segment } ]
```

## Pieces

| Piece | Meaning |
|---|---|
| *(empty)* | The starting context. |
| `#name` | A resource named `name` at the resolved context. `[a-z0-9-]`, 1-63, no leading/trailing hyphen. |
| `sibling` | A leading segment is a sibling of the starting context, at its scope. Accounts and environments are looked up across the whole platform (their names are unique there); services within the same environment. Platforms have no siblings. |
| `./child` | A child of the starting context. |
| `..` | Parent. Leading only; cannot climb above the platform. A segment after `..` is a child of that parent. |
| `/` | Platform root. |
| `/account/...` | Absolute. Account names are unique across the organization, so the account sets the platform. |
| `platform:` | Resolve in another platform (see below). With an absolute path, only checks the account belongs to it. |

Segments after the first are always children, validated against that scope's [naming rule](context-taxonomy.md#names). Services have no children.

`/`, `:`, `#` and `.` never appear in context names, so every piece is identified by position and delimiter, never by value.

## Platform inference

`platform:` with a relative or empty path finds the target platform's equivalent of the starting context, down to the level the path needs, then applies the path.

| Level | Picks | Otherwise |
|---|---|---|
| account | The one account with the starting account's `ecosystem`. | Error. |
| environment | The environment with the starting environment's name, else the account's only environment. | Error. |
| service | The service with the starting service's name. | Error. |

Each error says to write the path absolute. A sibling account or environment is looked up by name, so it needs no inference.

## Canonical form

```
platform[/account[/environment[/service]]][#name]
```

Two references name the same resource if and only if their canonical forms are equal.

## Examples

From the service `app/app-dev/dev/orders`:

| Reference | Canonical |
|---|---|
| `` | `app/app-dev/dev/orders` |
| `#audit` | `app/app-dev/dev/orders#audit` |
| `billing` | `app/app-dev/dev/billing` |
| `billing#invoices` | `app/app-dev/dev/billing#invoices` |
| `../billing` | `app/app-dev/dev/billing` |
| `..#events` | `app/app-dev/dev#events` |
| `../..#events` | `app/app-dev#events` |
| `/#events` | `app#events` |
| `../../staging/billing` | `app/app-dev/staging/billing` |
| `/app-prod/prod/billing` | `app/app-prod/prod/billing` |
| `/core-prod/prod/ledger` | `core/core-prod/prod/ledger` |
| `core:ledger` | `core/core-dev/dev/ledger` |
| `core:ledger#tx` | `core/core-dev/dev/ledger#tx` |
| `core:..#events` | `core/core-dev/dev#events` |
| `core:../..#events` | `core/core-dev#events` |

From the environment `app/app-dev/dev`:

| Reference | Canonical |
|---|---|
| `staging` | `app/app-dev/staging` |
| `staging/billing` | `app/app-dev/staging/billing` |
| `prod/billing` | `app/app-prod/prod/billing` |
| `./billing` | `app/app-dev/dev/billing` |
| `core:prod/ledger` | `core/core-prod/prod/ledger` |

From the account `app/app-dev`:

| Reference | Canonical |
|---|---|
| `app-prod/prod` | `app/app-prod/prod` |
| `./dev/orders` | `app/app-dev/dev/orders` |
| `core:core-prod/prod` | `core/core-prod/prod` |

| From | Reference | Error |
|---|---|---|
| service | `billing/x` | `x` would be below service scope. |
| service | `./x` | `x` would be below service scope. |
| service | `../../../..` | Climbs above the platform. |
| service | `payments` | Context not found. |
| service | `foo:x` | Platform not found. |
| service | `core:` | No `orders` service in the inferred core environment. |
| service | `core:/app-prod/prod` | Account belongs to platform `app`, not `core`. |
| environment | `nope` | Environment not found in the platform. |
| platform | `core` | Platforms have no siblings; use `core:`. |

## Not part of a reference

Filters, subscription settings and discriminators between two resources on the same target are the consumer's inputs, not reference syntax. Physical (cloud) names are derived separately.
