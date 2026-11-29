# Proposal: keel-product-packs

## Why

Lens is a product, not a single plugin: it is a set of plugins, Bot/TeamBot identity
templates, permission groups, skills, schedules and a companion service. Keel can install
one plugin package at a time, asks one durable approval per plugin, has no template
application, records no pack provenance and has no contract for a companion process. The
result is a manual, multi-approval setup that cannot deliver Lens's "one pack, out of the
box" installation, and cannot upgrade or remove a product safely.

The pack is deliberately **not** a new plugin runtime. Keel's plugin model stays static:
plugins are prebuilt packages shipped with the distribution, state is durable in the
database, and external services own only ephemeral runtime state. A pack is a composition
manifest plus template application, not a loader that fetches or executes code.

## What Changes

- Add a first-class static `keel.pack` manifest (schema `keel.pack/1`): `id`, `version`,
  `revision`, `hash`, `source`, `plugins[]` (`id`, `version`, `optional`),
  `templates.{bots,team_bots,roles,profiles,permission_groups,skills,schedules,ui}` and
  `companion{id,version,exec,health,port,start_order,data_ownership}`.
- Add pack inventory, apply, upgrade and uninstall APIs. Apply is idempotent, preflighted
  and transactional; one pack-level durable approval is bound to the pack content hash.
  The pack path reuses the existing plugin install/enable machinery and the existing
  identity and skill APIs, plus the trigger-definition service for schedules — it does not
  add an execution primitive.
- Track template ownership (`owner=pack:<id>` plus `revision`). Install creates only
  missing resources. Upgrade performs a three-way diff (previous template, live resource,
  incoming template): unmodified managed fields are updated, user edits are preserved and
  conflicts are reported, never silently overwritten. Uninstall removes pack-managed
  templates, keeps user-edited ones, and preserves companion data unless an explicit
  `purgeData` / `--purge-data` is approved.
- Supervise the pack companion: process group, environment allowlist, health checks, port
  binding inside the configured range, start order and bounded restart. Keel does **not**
  own the companion database's backup, migration or schema; `data_ownership` declares that
  boundary and Keel only deletes declared data on an explicit purge.
- **BREAKING**: delete the never-consumed `provides.agents` and `provides.agent_teams`
  manifest fields. Identity templates live only in the pack's `templates.bots` and
  `templates.team_bots`; there is no compatibility shim and no plugin-supplied Bot/TeamBot
  creation path.
- Surface pack provenance in `GET /v1/plugins` as `pack: {id, version, revision}` and the
  source form `pack:<id>@<version>`; a pack-owned plugin cannot be uninstalled
  individually while its pack is applied.

Non-goals: downloading or installing plugins at runtime; a new pack scripting or hook
language; fullscreen `keel.ui.product` (a separate follow-up); companion DB backup,
migration or schema ownership; CA/USB browser support.

## Capabilities

### New Capabilities

- `product-packs`: static pack manifest, pack-level approval, idempotent apply, template
  ownership and three-way upgrade, provenance, companion supervision and the
  data-ownership boundary.

### Modified Capabilities

None. The removed `provides.agents`/`agent_teams` fields were never in the plugin-system
behavior contract and had no runtime consumer; the pack capability owns identity templates.

## Impact

- `internal/pluginpkg/manifest.go`: remove `provides.agents`/`provides.agent_teams`
  parsing and validation.
- New `internal/packpkg` (strict manifest parse, content hash, template shapes) and
  `internal/packs` (plan, apply, three-way diff, companion supervisor).
- `internal/harnessext` plugin manager: pack ownership/provenance on `PluginView`,
  refuse individual uninstall of a pack-owned plugin. No new plugin loading path.
- `internal/store`: `packs`, `pack_resources` and companion state tables; migrations.
- `internal/harnessapi`: `GET /v1/packs`, `GET /v1/packs/{id}`,
  `POST /v1/packs/{id}/apply|upgrade|uninstall`; pack approval through the existing
  durable decision primitive; `GET /v1/plugins` provenance.
- `cmd/keel/serve.go`: boot reconciliation of applied packs; companion supervision start
  and shutdown; no orphan processes after apply failure or uninstall.
- Distribution: `keel-lens` ships the pack file and its prebuilt plugin packages; dev/alpha
  may continue to use `POST /v1/plugins/install` for single plugins (not a product form).
- Depends on `keel-durable-triggers-embedding` for `templates.schedules`; a deployment
  without the trigger-definition service fails the pack apply closed, never skipping the
  schedules silently.
- Docs: `docs/PLUGIN-EXTENSIBILITY.md`, `docs/HARNESS.md`, Lens integration notes.
