# terraform-provider-moshlabs

A custom Terraform provider that replaces two "pure computation, called everywhere" HCL modules —
`system-context` (platform/account/environment/service scoping) and `system-resource` (delimited resource
naming) — with data sources. Both are straight ports of the original module logic — same
coalesce/merge/filter semantics, same naming rules — computed once in Go and exposed as a single data
source read, instead of a module call that fans out into more nested module calls. The originals live
in the private [`moshlabsdotnet/terraform-modules`](https://github.com/moshlabsdotnet/terraform-modules)
repo (`modules/system-context`, `modules/system-resource`).

Published to the Terraform Registry as [`moshlabsdotnet/moshlabs`](https://registry.terraform.io/providers/moshlabsdotnet/moshlabs).

```hcl
terraform {
  required_providers {
    moshlabs = {
      source  = "moshlabsdotnet/moshlabs"
      version = "~> 2.0"
    }
  }
}

provider "moshlabs" {
  platform = "core"
  backend  = { gcs = { bucket = "acme-context" } } # or { s3 = { bucket, region } }
}
```

`platform` and `backend` are only required when `moshlabs_context` is used.

**Why:** these two modules are called at 100+ sites combined across the module tree, and neither is a
cheap passthrough — `system-context` instantiates up to 4 more nested modules per call, and
`system-resource` adds another `system-context` call on top of that. At scale this measurably bloats
`terraform plan`'s graph-construction time (specifically `TransitiveReductionTransformer`, which scales
with vertex/edge count). Collapsing each cascade into one data source read removes those extra graph
vertices without changing the values any downstream module sees.

## Status

Live and published. Every `module "context"` and `module "resource"` call site under
`terraform-modules/modules/` (65+ and 49 directories respectively) has been migrated to
`data "moshlabs_context" "context"` / `data "moshlabs_resource" "resource"`. `modules/system-context`
and `modules/system-resource` themselves are still on disk in `terraform-modules` but have no remaining
callers there — candidates for deletion once downstream consumers have had a chance to pick up this provider too.

v2 makes contexts persisted: the `moshlabs_context` resource manages one entry in the organization's
`context.json` in the backend bucket, and the `moshlabs_context` data source is a pure read of it.
`moshlabs_resource` has no side effects, so it stays a data source.

## `moshlabs_context`

Rules enforced on every write: [docs/guides/context-taxonomy.md](docs/guides/context-taxonomy.md).

**Resource** — one entry in `context.json`, always under the provider's `platform`.

| Attribute | Type | Notes |
|---|---|---|
| `init` | object, optional | A higher-scope context to build on (another resource's `context`, or a data source). Only its coordinates are used; the parent must exist. |
| `account` / `environment` / `service` | string, optional | This context's position, set directly or inherited from `init`. Changing it replaces the context. |
| `metadata` | map(string), optional | Own-scope keys only; anything else is an error. `ecosystem`/`cloud` are immutable. |
| `annotations` | map(string), optional | `<dns-prefix>/<path>` keys, e.g. `cloud.moshlabs.net/gcp/project_id`. Only the key format is validated. |
| `id` | computed | `platform[/account[/environment[/service]]]`; also the import id. |
| `context` | computed object | Resolved `platform`/`account`/`environment`/`service`/`scope`/`metadata`/`annotations`/`labels`. Pass it to modules, `moshlabs_resource`, or a child's `init`. |

**Data source** — read-only lookup; errors if the context doesn't exist.

| Attribute | Type | Notes |
|---|---|---|
| `platform` | string, optional | Defaults to the provider's; any platform in the organization can be read. |
| `account` / `environment` / `service` | string, optional | `account` may be omitted when `environment` is set. |
| `scope` | string, optional | Which level of the located context to return. Defaults to the deepest coordinate set. |

Outputs match the resource's `context` object, at the top level.

Writes are read → validate the whole document → conditional put (GCS generation / S3 ETag), retried on
concurrent modification. `make testacc` runs the Terraform acceptance tests against an in-memory store.

## `moshlabs_resource`

Builds a consistently-delimited resource name — `{account?}-{environment?}-{service?}-{name}` — the
same convention `system-resource` implements. `root_scope` controls how much of the hierarchy is
included and is (deliberately, matching the original) counterintuitive: `"account"` includes the *most*
context (account+environment+service — "this resource must be uniquely named at the account level"),
`"service"` includes the *least* (just service). Default is `"environment"`.

| Attribute | Type | Notes |
|---|---|---|
| `context` | object | Typically the whole output of a `moshlabs_context` data source — only `account`/`environment`/`service` are read; `metadata` is accepted so the whole context object can be passed through, but unused. |
| `name` | string, optional | The resource-specific suffix. Dots and underscores become dashes. Required unless `scoped = false`. |
| `delimiter` | string, optional | Defaults to `"-"`. |
| `scoped` | bool, optional | Defaults to `true`. Prepends the account/environment/service prefix. |
| `root_scope` | string, optional | `"account"`, `"environment"` (default), or `"service"`. |

Computed output: `result` — the final name. (Not `name`, since `name` is already the input attribute for
the resource-specific suffix — the original module gets away with reusing "name" for both because HCL
variables and outputs are different namespaces; a flat provider schema doesn't have that luxury.)

Every value in [resource_naming_test.go](internal/provider/resource_naming_test.go) that matches a
`modules/system-resource/tests/main.tftest.hcl` fixture name (`StandardAccount`, `Delimiter`,
`RootScopeAccount`, etc.) is a direct port of that fixture — same inputs, same expected output — plus
additional edge cases (null-level handling when `root_scope` requests a level the context doesn't have,
`scoped = false` without a name, invalid `root_scope`) that were verified empirically against the live
`system-resource` module before being encoded as tests.

## `moshlabs_reference`

Resolves `[platform:][path][#name]` to exactly one context, relative to `from`. Syntax:
[docs/guides/references.md](docs/guides/references.md).

| Attribute | Type | Notes |
|---|---|---|
| `ref` | string | e.g. `billing#invoices` (sibling), `./billing` (child), `../..#events`, `core:ledger`, `/acme-prod/prod/api`. |
| `from` | object, optional | The starting context (`var.context`, a `moshlabs_context`, or another reference's `context`). Only `platform`/`account`/`environment`/`service` are read. Defaults to the provider's platform. |
| `canonical` | computed | `platform[/account[/environment[/service]]][#name]` — equal iff same resource. |
| `name` | computed | The `#name` part, or null. |
| `context` | computed object | The resolved context, same shape as the `moshlabs_context` resource's `context`. |
| `resource` | computed object | `name`/`delimiter`/`scoped`/`root_scope`/`result` — what `moshlabs_resource` returns for `context` + `#name` with its defaults. `result` is null when that yields no name. |

## `moshlabs_state`

Manages a Terraform state v4 JSON document holding a single output, shaped exactly like a real
`terraform apply` would produce — backs the `system-state` module in `terraform-modules`. Meant to
be written to disk (e.g. via a `local_file` resource) and read elsewhere with
`terraform_remote_state { backend = "local" }`, so an already-known value — typically another root
module's real output, like `moshlabs-platform/iac/main.tf`'s `output "platform"` — can be consumed
without re-running the module graph that originally computed it. This is the same
`TransitiveReductionTransformer` graph-size problem `moshlabs_context`/`moshlabs_resource` solve, from a
different angle: instead of collapsing a fan-out module call into one data source read, a shim state file
lets a downstream root skip walking the source graph entirely.

**This is a resource, not a data source.** `moshlabs_resource` is a pure function of its inputs, safe to
recompute on every read; a real state
file's `lineage` and `serial` are lifecycle facts (assigned once, incremented on change) that a stateless
data source has nowhere to remember between reads. `terraform_version` is threaded down from the
provider's own `Configure`, populated from the actual calling Terraform's `ConfigureRequest.TerraformVersion`.

| Attribute | Type | Notes |
|---|---|---|
| `name` | string, required | The output key the value is stored under, e.g. `"platform"`. |
| `value` | dynamic (any shape), required | The value to emit as the output's value. |
| `sensitive` | bool, optional+computed | Defaults to `true`. |
| `terraform_version` | string, optional+computed | Recorded in the document. Defaults to the actual Terraform version running the apply — set explicitly to pin an override (e.g. below whatever will eventually read the file back, since a state whose recorded version is *newer* than the reader's own is a hard read error). |
| `serial` | number, optional+computed | `1` on first create; increments by one on every subsequent apply where `name`/`value`/`sensitive` actually changed. Not normally set explicitly. |
| `lineage` | string, optional+computed | A real random UUID assigned once at create and kept stable for the life of the resource — set explicitly only to pin it (e.g. to match a real state file this resource is standing in for). |

Computed output: `json` — the rendered document.

**Type fidelity is best-effort, by design.** Without the caller's original variable/output type
declaration, `moshlabs_state` can't recover whether a keyed collection was declared `map(string)` or
`object(...)` upstream, or whether an ordered one was `list(...)` or `tuple(...)` — that distinction only
exists in a real apply's type-checked evaluation, not in the value alone. Every keyed collection is always
encoded as an `"object"` type and every ordered collection as a `"tuple"` type: both are the more
permissive member of their pair, so anything a consumer could do with the narrower type, they can still do
with these. A `null` is always recorded as type `"string"`, regardless of the field's real type.

**`serial`/`terraform_version`/`json` need a custom `ModifyPlan`, not just `UseStateForUnknown`.** The
obvious first attempt — `UseStateForUnknown` on `serial` so an unset config value keeps showing the prior
state instead of `(known after apply)` — turns out to actively break auto-incrementing: by the time
`Update()` runs, the plan has *already* resolved the unset config to the prior state's value, so there's
no way left to tell "user re-affirmed this value" apart from "user left it unset, please increment it" —
`Update()` then returns an incremented serial that contradicts what core already told the user to expect,
and Terraform rejects the apply as an inconsistent provider result. The fix lives in `ModifyPlan`
([internal/provider/state_resource.go](internal/provider/state_resource.go)): compare planned vs. prior
`name`/`value`/`sensitive` directly, and only mark `serial`/`terraform_version`/`json` unknown (freeing
`Update()` to recompute them) when something is actually changing; otherwise pin them to the prior state
explicitly. `Update()`/`Create()` read the "did the user explicitly set this" checks from `req.Config`
rather than `req.Plan` for the same reason — `req.Plan` has already had `UseStateForUnknown` (on
`lineage`, which *should* always carry forward) applied to it, so it can't be used to detect "unset" either.

See [internal/provider/state.go](internal/provider/state.go) for the value/type walker,
[internal/provider/state_resource.go](internal/provider/state_resource.go) for the resource lifecycle, and
[internal/provider/state_test.go](internal/provider/state_test.go) /
[internal/provider/state_resource_test.go](internal/provider/state_resource_test.go) for the behavior
they're pinned to — the full create/update/no-op/override lifecycle is additionally covered end-to-end in
`terraform-modules`' `modules/system-state/tests/main.tftest.hcl`.

## Local development

`make test` runs the Go unit tests; `make build` just compiles; both work standalone, no Terraform CLI
config needed. Regenerate docs after any schema change with
`go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs@v0.25.0 generate --provider-name moshlabs`
and commit the `docs/` diff — CI enforces this.

### Switching consuming configs between the local build and the published release

The Makefile manages one CLI-config file — `.local.tfrc` (gitignored) — that both Terraform and
OpenTofu read. Point them at it once:

```sh
export TF_CLI_CONFIG_FILE=/path/to/terraform-provider-moshlabs/.local.tfrc   # add to ~/.zshrc
```

Then flip modes from this repo, and it takes effect for `terraform`/`tofu` runs anywhere:

| Command | Effect |
|---|---|
| `make local`  | `go install`s the provider and writes a `dev_overrides` config. `terraform init` still resolves the real release (for the lock file), but `plan`/`apply` transparently run your local build — with a "development overrides are in effect" banner so you can't forget. No consuming-repo lockfile edits needed. Re-run after each code change to reinstall. |
| `make remote` | Writes a plain passthrough config. Consuming configs resolve `moshlabsdotnet/moshlabs` from the registry as normal. Leaving `TF_CLI_CONFIG_FILE` permanently set to `.local.tfrc` in this mode is identical to not setting it. |
| `make status` | Shows `LOCAL` / `REMOTE` / `UNSET`, and warns if `TF_CLI_CONFIG_FILE` isn't pointing at the switch file. |

`make local` skips `terraform init` for the moshlabs provider, so for a config that *also* has other
providers to install you still `terraform init` once (in `remote` mode, or with the other providers
already installed) before switching to `local` for the plan/apply loop.

### `make mirror` — the offline / pre-release variant

`make local` needs the release to exist on the registry (so `init` can resolve *something* to lock).
When that's not true — fully offline, or testing an unreleased `MIRROR_VERSION` before tagging it —
use `make mirror` instead: it stages the binary into a `filesystem_mirror` under `.mirror/` (gitignored)
and writes that into the same `.local.tfrc`. `make remote` reverts it the same way.

```sh
make mirror MIRROR_VERSION=0.2.0   # defaults to the latest git tag
```

**After a code change in mirror mode**, re-run `make mirror`, then in the consuming repo delete the
stale `provider "registry.terraform.io/moshlabsdotnet/moshlabs" { ... }` block from its
`.terraform.lock.hcl` (its checksum won't match the rebuilt binary) and re-run `terraform init` there.
`dev_overrides` (`make local`) doesn't have this problem — it bypasses the lock file entirely.

**Pointing any of this at a real environment reads real state and calls real provider APIs.** `plan` is
non-destructive but not a toy — it needs real credentials and refreshes real resources. Never `apply`
a local build against anything you don't intend to change.

## Releasing

Releases are cut by GoReleaser in GitHub Actions ([.github/workflows/release.yml](.github/workflows/release.yml)),
triggered by pushing a `vX.Y.Z` tag:

```sh
git tag v0.2.0
git push origin v0.2.0
```

The workflow cross-compiles every target, builds a GPG-signed `SHA256SUMS`, and publishes a GitHub
Release. The Terraform Registry watches this repo and ingests each new tag automatically. Signing
requires two repo secrets — `GPG_PRIVATE_KEY` (ASCII-armored) and `PASSPHRASE` — whose public half is
registered under the `moshlabsdotnet` namespace on registry.terraform.io.

## Open follow-ups

- When to delete `modules/system-context` and `modules/system-resource` from `terraform-modules`: safe
  once no downstream consumer still sources them.

## License

Licensed under the Apache License, Version 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).

This provider was scaffolded from HashiCorp's `terraform-provider-scaffolding-framework`
(MPL-2.0) and relicensed to Apache-2.0. It links `terraform-plugin-framework` and related
HashiCorp libraries, which remain under the Mozilla Public License 2.0.
