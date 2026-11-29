---
page_title: "Context taxonomy"
subcategory: ""
description: |-
  The rules the moshlabs provider enforces on context.json.
---

# Context taxonomy

`context.json` lives at the root of the provider's backend bucket and holds every context in one organization. `moshlabs_context` resources validate the whole document on every write, so it is always valid. Writes use conditional puts (GCS generation / S3 ETag) and retry on concurrent modification.

## Hierarchy

| Rule | |
|---|---|
| Scopes | `platform` > `account` > `environment` > `service`. The organization is not a scope: one `context.json` is one organization. |
| Parents | A child can only be created once its parent exists. An environment needs an account; a service needs an environment. |
| Deletes | A context with children cannot be deleted. |
| Identity | `platform[/account[/environment[/service]]]`. Changing any coordinate replaces the context. |

## Names

| Scope | Pattern | Uniqueness |
|---|---|---|
| platform | `^[a-z][a-z0-9-]{0,11}$` | Organization |
| account | `^[a-z]([a-z0-9-]*[a-z0-9])?$`, ≤63 | Organization (across platforms) |
| environment | `^[a-z]([a-z0-9-]{0,16}[a-z0-9])?$` | Platform (across accounts) |
| service | `^[a-z0-9][a-z0-9-]{1,38}[a-z0-9]$` | Environment |

## Metadata

Each context stores only its own scope's keys. Any other key, or an empty value, is an error. `platform` and `scope` are reserved.

| Scope | Key | Rule |
|---|---|---|
| platform | `organization` | Required. Same value on every platform. |
| platform | `status` | Required. `ACTIVE` or `INACTIVE`. |
| platform | `control_plane` | Required. Every platform names the same control plane, which must exist. |
| account | `ecosystem` | Required, immutable. `production` or `development`. |
| account | `cloud` | Required, immutable. `gcp` or `aws`. |
| account | `region` | Optional. |
| environment | `region` | Optional. Overrides the account region. |
| service | `version` | Optional. |

Resolved metadata cascades from the platform down. Every declared key of every resolved scope is present; unset optional keys are `null`.

## Annotations

Opaque `map(string)` data for downstream consumers, like Kubernetes annotations. Only the key format is validated: `<dns-prefix>/<path>`, where the prefix is a lowercase DNS subdomain and each `/`-separated path segment matches `[a-z0-9]([a-z0-9_.-]*[a-z0-9])?` (≤63). Consumers that require a key validate it themselves.

Resolved annotations cascade from the platform down; a lower scope may override an inherited key. Annotations never become labels.

## Labels

| Scope | Adds |
|---|---|
| platform | `platform`, `scope`, `terraform = "true"` |
| account | `account`, `ecosystem` |
| environment | `environment` |
| service | `service`, `env` |

Keys and values are lowercased; `_` becomes `-` in keys and `.` becomes `-` in values.
