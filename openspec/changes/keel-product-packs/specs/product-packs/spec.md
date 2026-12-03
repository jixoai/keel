# product-packs

## Purpose

Keel 的产品组合包契约：用静态 `keel.pack` 清单把预置插件、身份/技能/计划模板与 companion 服务组合成一次审批、可升级、可卸载的产品安装；插件静态、状态在数据库、外部服务只拥有临时运行状态，包内所有可执行内容都由 hash 固定。

## ADDED Requirements

### Requirement: Pack is a static prebuilt composition with hashed artifacts

A pack MUST be a local, prebuilt `keel.pack` manifest shipped with the distribution. The
manifest MUST declare a content hash for every plugin package (`plugins[].hash`), every
skill bundle (`skills[].hash`) and the companion executable (`companion.execHash`). The
canonical pack `hash` MUST be computed over the normalized manifest including those entry
hashes, and a pack revision MUST change when any declared artifact hash changes. Preflight
MUST recompute the actual bytes and MUST refuse a missing or mismatched entry hash before
any mutation. Applying a pack MUST validate the declared plugin set against the static
plugin inventory and MUST NOT download, build, compile or execute pack-supplied code other
than the declared companion. A pack that names a missing required plugin, an incompatible
plugin version, an unknown field or a mismatched content hash MUST fail closed. Optional
plugins MAY be absent or fail after activation; the pack MUST become visibly degraded,
never silently smaller.

#### Scenario: prebuilt pack applies from the distribution
- **WHEN** the distribution ships `packs/lens/keel.pack` and its plugin packages, skill bundles and companion, and every entry hash matches
- **THEN** apply validates the inventory and applies the pack without any network fetch or build

#### Scenario: package bytes changed after packing
- **WHEN** a plugin package or skill bundle on disk no longer matches its declared `hash`
- **THEN** preflight refuses the pack with the field and expected/actual hash, and no plugin, template or companion is changed

#### Scenario: missing required plugin fails closed
- **WHEN** a pack names a required plugin that is not in the static inventory
- **THEN** apply is refused with a field-level diagnostic and no plugin, template or companion is changed

### Requirement: Preflight is read-only and complete

Before opening an approval, Keel MUST preflight the pack hash and every entry hash; plugin
inventory, version and engine gate; plugin/skill/schedule/account ownership overlap with
another applied pack; template cross-references and account username collisions; the Bot
`defaultModel` against the configured model catalog; harness tools against the union of the
current runtime tool surface and the tools declared by the pack's own prebuilt plugin
manifests; harness and permission-group permission keys against the closed registry; the permission
group member accounts; the skill bundle name/hash; the companion executable hash, data
directory, port inside the registered loopback service range and free port; and the
caller's effective grants for every effect (`pack.manage` plus the per-effect keys). A
preflight failure MUST NOT open a decision and MUST NOT mutate anything.

#### Scenario: default model is not configured
- **WHEN** a Bot template names a `defaultModel` whose provider/model is not configured
- **THEN** preflight reports the field and apply never creates the Bot

#### Scenario: two packs claim one plugin
- **WHEN** an applied pack already owns a plugin id declared by the incoming pack
- **THEN** preflight refuses the overlap and neither pack is changed

### Requirement: One pack-level approval bound to the content hash

Apply, upgrade and uninstall MUST each require exactly one durable pack-level approval. The
decision MUST live in the `keel.pack.approval.v1` namespace and MUST be bound to the pack
id, version, revision and content hash (and to `purgeData` for uninstall), so an approval
for one pack content cannot authorize another. The pack path MUST NOT open a separate
approval per plugin; a single-plugin install outside a pack MUST keep the existing
per-plugin approval. Pack approval MUST NOT reuse a `keel.plugin.approval.v1` decision.

#### Scenario: one approval covers the whole pack
- **WHEN** a pack with ten plugins is applied
- **THEN** the operator answers one pack-level question that lists the pack hash, plugin ids/versions with content hashes, template counts and companion descriptor

#### Scenario: changed pack content needs a new approval
- **WHEN** the pack file or any declared artifact changes after approval but keeps the same id and version
- **THEN** the content hash differs and the previous approval is refused

### Requirement: Idempotent, ordered and rollback-safe apply

Apply MUST be idempotent: repeating the same pack hash MUST NOT create duplicate plugins or
templates and MUST NOT re-open an approval that is still valid. Apply MUST use a
deterministic order: plugin install/update from prebuilt packages with the declared
expected hash, plugin enable, accounts, roles, profiles, permission groups (grants then
members), bots, team bots, skills, schedules, companion last. A Profile MUST be created
after its Account and Role exist; permission-group membership MUST use account ids and
follow account creation. Required plugin failure MUST compensate the effects of that
attempt and leave the previously applied pack revision intact. Optional-plugin failure MUST
be reported as degradation. A failed attempt MUST NOT leave a running companion or an
enabled plugin that belongs to the failed revision.

#### Scenario: apply twice
- **WHEN** the same pack hash is applied twice
- **THEN** the second apply reports no writes, no duplicate resources and no new approval requirement

#### Scenario: required plugin fails
- **WHEN** a required plugin fails to enable during apply
- **THEN** the attempt is rolled back, the previous pack revision remains applied and no companion is left running

### Requirement: Template ownership and three-way upgrade

Pack-created resources MUST be recorded in `pack_resources` keyed by
`(tenant, pack_id, kind, template_id)` with the server-assigned resource id, applied
revision and managed field values. Pack ownership MUST NOT be represented as a new `owner`
column on identity or skill rows; a trigger definition MAY carry `owner=pack:<id>` because
that owner field already exists. Install MUST create only missing resources. Upgrade MUST
compare, per managed field, the previous applied value, the live value and the incoming
value: an unmodified field MUST be updated; a user-modified field MUST be preserved; a
field changed by both sides to different values MUST be reported as a conflict and MUST NOT
be overwritten. Fields the template does not declare MUST remain user-owned. An existing
resource with the same id, name or username that is not recorded as pack-owned MUST be
reported as a conflict, never adopted.

#### Scenario: user edit survives upgrade
- **WHEN** a user changes a pack-owned Bot's instruction and the new pack revision does not change that field
- **THEN** the upgrade keeps the user instruction and updates only the unmodified managed fields

#### Scenario: both sides changed a field
- **WHEN** the user and the new pack revision change the same managed field to different values
- **THEN** the upgrade writes nothing to that field and reports a conflict with both values

### Requirement: Uninstall preserves data unless purge is explicit

Uninstall MUST remove pack-owned templates through each owning API's real verb; no
account-delete API exists, so account removal is a state transition, never a row delete.
Removal order MUST be the reverse of creation:

| kind | remove operation |
|---|---|
| accounts | `POST /v1/accounts/{id}/disable {disabled:true}` — row, username, group membership and audit retained; no new credential can be issued |
| bots | `POST /v1/bots/{id}/archive` |
| team_bots | `POST /v1/team-bots/{id}/archive` |
| profiles, roles, permission_groups | `DELETE` (profile.manage, role.manage, permission.manage) |
| skills | `DELETE /v1/settings/skills/{name}` |
| schedules | delete the trigger definition with `owner=pack:<id>` |

Before each delete/archive the uninstall MUST run a reference check and MUST skip, never
force, a template referenced by a live non-pack-owned resource: a Bot row still holds
`profile_id` after archive (archiving does not release the FK), a retained Profile still
references its Account and Role, and a pack Role referenced by a retained Profile MUST be
retained. A skipped template is reported `retained` with `{kind, id,
reason: referenced_by:<kind>:<id>}`, the pack becomes `degraded` and remaining templates
proceed; uninstall MUST NOT delete a referencer to make a delete succeed.

Removal MUST be idempotent: an already-disabled (`disabled_at` set), archived
(`archived:true`) or absent (`ErrNotFound`) template counts as removed; re-running the same
pack hash performs no write and opens no new approval. `pack_resources` rows are marked
removed with the revision rather than dropped, so re-apply can recreate them. Template
state transitions MUST NOT purge account rows, usernames, skill files or audit history;
only the companion `dataDir` follows `purgeData`/`data_ownership`.

Companion data MAY be deleted only when the operator explicitly approved `purgeData` and
`data_ownership` permits it; `data_ownership: none` MUST never be deleted by Keel.
Uninstall MUST stop the companion and leave no enabled or orphaned pack process.

#### Scenario: default uninstall keeps Lens data
- **WHEN** a pack is uninstalled without `purgeData`
- **THEN** the companion is stopped, pack plugins are disabled/removed, the companion data directory is retained and the result says so

#### Scenario: pack account is removed
- **WHEN** a pack-owned Account is removed during uninstall
- **THEN** it is disabled, its row and audit remain, and a second uninstall reports it already removed with no write

#### Scenario: explicit purge
- **WHEN** the approved uninstall names `purgeData: true` and the companion declares `data_ownership: pack`
- **THEN** the declared companion data directory is deleted after the process stops, and the deletion is audited

### Requirement: Companion supervision is liveness only

Keel MUST supervise the declared companion process: argv execution without a shell,
executable-hash verification immediately before start, environment allowlist by name, a
safe relative data directory, process group, declared port inside the configured range,
derived health URL on that same port and loopback host, start order, health probe, bounded
restart and bounded logs. Keel MUST NOT own the companion database's backup, migration or
schema; those remain the companion's responsibility under `data_ownership`. A hash
mismatch MUST refuse the start. Health failure MUST be visible and restart MUST be bounded;
a persistent failure MUST NOT silently delete data or roll back templates.

#### Scenario: companion executable changed
- **WHEN** the companion file no longer matches `execHash` before start
- **THEN** Keel refuses to start it, marks the pack degraded and records the mismatch

#### Scenario: companion health failure
- **WHEN** the companion fails its health probe past the threshold
- **THEN** the pack is marked degraded, the failure and restart count are visible, and restart uses bounded backoff

#### Scenario: Keel does not migrate the companion database
- **WHEN** a new pack version ships a companion schema change
- **THEN** Keel starts the declared companion version but performs no backup, migration or schema write

### Requirement: Pack provenance is visible and owned plugins are protected

`GET /v1/plugins` MUST expose the owning pack as `pack: {id, version, revision}` for every
pack-owned plugin. The existing `source` object MUST keep the real package source and MUST
NOT be overwritten or extended with a `pack` source type. While a pack is applied, an
individual uninstall of one of its plugins MUST be refused with a typed pack-owned error;
the operator MUST uninstall the pack or disable the plugin (which is reported as pack
degradation).

#### Scenario: plugin inventory shows the pack
- **WHEN** a client reads `GET /v1/plugins` after a pack apply
- **THEN** each pack plugin carries its pack id, version and revision and its source still names the real package origin

#### Scenario: individual uninstall is refused
- **WHEN** an operator tries to uninstall one plugin owned by an applied pack
- **THEN** the call is refused with a typed pack-owned error and the pack is unchanged

### Requirement: Identity templates replace plugin agent fields

Account, Role, Profile, Bot and TeamBot templates MUST live in the pack's
`templates.accounts`, `templates.roles`, `templates.profiles`, `templates.bots` and
`templates.team_bots` and MUST be created through the existing identity APIs. A pack MUST
NOT declare UI templates: plugin UI belongs to the plugin manifest's UI contribution. The
plugin manifest MUST NOT accept `provides.agents` or `provides.agent_teams`; those fields
MUST be removed, and there MUST be no compatibility path that creates a Bot or TeamBot from
a plugin manifest.

#### Scenario: old manifest field is rejected
- **WHEN** a plugin manifest declares `provides.agents` or `provides.agent_teams`
- **THEN** validation rejects the manifest with a field-level error

#### Scenario: pack creates the Lens Bot and Team
- **WHEN** a pack declares one Account, Role, Profile, Bot and TeamBot template
- **THEN** apply creates them in dependency order through the identity APIs and records pack ownership in `pack_resources`
