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
manifest plus template application. The pack path adds no plugin loader, script
interpreter or install hook; its only executable is the declared companion, which Keel
supervises rather than interprets.

## What Changes

- Add a first-class static `keel.pack` manifest (schema `keel.pack/1`): `id`, `version`,
  `revision`, `hash`, `source`, `plugins[]` (`id`, `version`, `optional`, `hash`),
  `templates.{accounts,roles,profiles,bots,team_bots,permission_groups,skills,schedules}`
  and
  `companion{id,version,exec,execHash,env,dataDir,health,port,start_order,data_ownership}`.
- Make the pack hash cover executable content, not just the manifest text: every plugin
  entry carries the package tree hash, every skill entry carries the skill bundle hash,
  and the companion carries the executable hash. The canonical pack hash is computed over
  the normalized manifest including those entry hashes; preflight recomputes the actual
  bytes and refuses a mismatch before any mutation. Apply passes each expected hash to the
  plugin installer and verifies the installed content hash; the companion executable is
  re-hashed immediately before start.
- Add pack inventory, apply, upgrade and uninstall APIs. Apply is idempotent, preflighted
  and transactional; one pack-level durable approval is bound to the pack content hash and
  action (plus `purgeData` for uninstall), in its own `keel.pack.approval.v1` namespace.
  The pack path reuses the existing plugin install/update/enable machinery and the
  existing identity and skill APIs, plus the trigger-definition service for schedules — it
  adds no execution primitive.
- Track template ownership out of band in `pack_resources` (template key → resource id,
  applied revision, managed field values). Pack-created identity rows are not given a new
  `owner` column. Install creates only missing resources. Upgrade performs a three-way
  diff (previous template, live resource, incoming template): unmodified managed fields
  are updated, user edits are preserved and conflicts are reported, never silently
  overwritten.
- Remove `templates.ui` from the pack. Plugin UI is already owned by the plugin manifest
  (`provides.ui`, `contributes[].slot=keel.ui.*`); a pack-level UI list would duplicate
  that vocabulary and invent an owner. A pack's UI appears exactly when its plugin is
  enabled by the existing slot assembly.
- Supervise the pack companion: argv execution without a shell, executable-hash
  verification, environment allowlist by name, data directory, process group, health
  checks on the declared port, start order and bounded restart. Keel does **not** own the
  companion database's backup, migration or schema; `data_ownership` declares that
  boundary and Keel only deletes declared data on an explicit purge.
- **BREAKING**: delete the never-consumed `provides.agents` and `provides.agent_teams`
  manifest fields. Identity templates live only in the pack's `templates.accounts`,
  `templates.roles`, `templates.profiles`, `templates.bots` and `templates.team_bots`;
  there is no compatibility shim and no plugin-supplied Bot/TeamBot creation path.
- Surface pack provenance in `GET /v1/plugins` as `pack: {id, version, revision}`. The
  existing `source` object is not rewritten: a pack-owned plugin still reports the real
  package source (for example `local` + path), and `source.type` is not extended with a
  `pack` value. While a pack is applied, an individual uninstall of one of its plugins is
  refused with a typed `pack_owned` error.

Non-goals: downloading, building or installing plugins at runtime; a pack scripting or
hook language; fullscreen `keel.ui.product` (a separate follow-up); companion DB backup,
migration or schema ownership; CA/USB browser support.

## Capabilities

### New Capabilities

- `product-packs`: static pack manifest and entry hashes, content-hash approval, idempotent
  ordered apply, out-of-band template ownership and three-way upgrade, provenance,
  companion supervision and the data-ownership boundary.

### Modified Capabilities

- `plugin-system`: adds a pack-owned plugin lifecycle requirement with the `pack_owned`
  uninstall refusal and degradation on disable. Trigger registration is not touched by this
  change; the durable-triggers change owns that replacement. The removed `provides.agents`/`provides.agent_teams` fields were never in
  the plugin-system behavior contract and had no runtime consumer; the pack capability
  owns identity templates. The precise delta is in `specs/plugin-system/spec.md`.

## Impact

- `internal/packpkg` (new): strict `keel.pack/1` parsing, entry shape validation, canonical
  pack hash and cross-reference checks.
- `internal/packs` (new): preflight, plan, ordered apply, three-way diff, companion
  supervisor.
- `internal/pluginpkg/manifest.go`: remove `provides.agents`/`provides.agent_teams`
  parsing and validation.
- `internal/harnessext`: pack provenance on `PluginView`, typed `pack_owned` refusal in
  the uninstall path, expected-hash install/update calls. No new plugin loading path.
- `internal/store`: `packs`, `pack_resources` and companion runtime-state tables, with
  PostgreSQL and SQLite migrations and tenant scoping in both dialects.
- `internal/access`: add `pack.read`/`pack.manage` to the closed permission registry and
  the builtin grant sets; a pack lifecycle call also needs the per-effect keys it exercises.
- `internal/harnessapi`: `GET /v1/packs`, `GET /v1/packs/{id}`, `POST
  /v1/packs/{id}/apply|upgrade|uninstall`; `/v1/pack-approvals/{decisionId}`; pack
  provenance in `GET /v1/plugins`; all routes registered in the accessgate matrix.
- `cmd/keel/serve.go`: boot reconciliation, companion supervision and shutdown; no orphan
  processes after apply failure, uninstall or `keel serve` shutdown.
- Distribution: `keel-lens` ships `packs/lens/keel.pack`, its prebuilt plugin packages,
  skill bundles and companion executable. Dev/alpha may continue to use
  `POST /v1/plugins/install` for single plugins (not a product form).
- Depends on `keel-durable-triggers-embedding` for `templates.schedules`; a deployment
  without the trigger-definition service fails the pack apply closed, never skipping the
  schedules silently.
- Docs: `site/docs/harness/plugins/` (manifest/lifecycle/ui) in English and
  `site/docs/zh/harness/plugins/` in Chinese, plus the Lens pack integration note.
