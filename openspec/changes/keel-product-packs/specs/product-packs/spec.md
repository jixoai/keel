# product-packs

## Purpose

Keel 的产品组合包契约：用静态 `keel.pack` 清单把预置插件、身份/技能/计划模板与 companion 服务组合成一次审批、可升级、可卸载的产品安装，同时保持插件静态、状态在数据库、外部服务只拥有临时运行状态。

## ADDED Requirements

### Requirement: Pack is a static prebuilt composition manifest

A pack MUST be a local, prebuilt `keel.pack` manifest shipped with the distribution. Applying a pack MUST validate the declared plugin set against the static plugin inventory and MUST NOT download, build, compile or execute pack-supplied code. A pack that names a missing required plugin, an incompatible plugin version, an unknown field or a mismatched content hash MUST fail closed before any mutation. Optional plugins MAY be absent or fail after activation; the pack MUST become visibly degraded, never silently smaller.

#### Scenario: prebuilt pack applies from the distribution
- **WHEN** the distribution ships `packs/lens/keel.pack` and its plugin packages, and the pack hash matches
- **THEN** apply validates the inventory and applies the pack without any network fetch or build

#### Scenario: missing required plugin fails closed
- **WHEN** a pack names a required plugin that is not in the static inventory
- **THEN** apply is refused with a field-level diagnostic and no plugin, template or companion is changed

### Requirement: One pack-level approval bound to the content hash

Apply, upgrade and uninstall MUST each require exactly one durable pack-level approval. The decision MUST be bound to the pack id, version, revision and content hash (and to `purgeData` for uninstall), so an approval for one pack content cannot authorize another. The pack path MUST NOT open a separate approval per plugin; a single-plugin install outside a pack MUST keep the existing per-plugin approval.

#### Scenario: one approval covers the whole pack
- **WHEN** a pack with ten plugins is applied
- **THEN** the operator answers one pack-level question that lists the pack hash, plugin ids/versions, template counts and companion descriptor

#### Scenario: changed pack content needs a new approval
- **WHEN** the pack file changes after approval but keeps the same id and version
- **THEN** the content hash differs and the previous approval is refused

### Requirement: Idempotent, ordered and rollback-safe apply

Apply MUST be idempotent: repeating the same pack hash MUST NOT create duplicate plugins or templates and MUST NOT re-open an approval that is still valid. Required plugin failure MUST compensate the effects of that attempt and leave the previously applied pack revision intact. Optional-plugin failure MUST be reported as degradation. Apply MUST use a deterministic order: install (from prebuilt packages), enable, identity/skill/schedule/UI templates, companion last. A failed attempt MUST NOT leave a running companion or an enabled plugin that belongs to the failed revision.

#### Scenario: apply twice
- **WHEN** the same pack hash is applied twice
- **THEN** the second apply reports no writes, no duplicate resources and no new approval requirement

#### Scenario: required plugin fails
- **WHEN** a required plugin fails to enable during apply
- **THEN** the attempt is rolled back, the previous pack revision remains applied and no companion is left running

### Requirement: Template ownership and three-way upgrade

Pack-created templates MUST carry a server-set `owner=pack:<id>` and the applied revision. Install MUST create only missing resources. Upgrade MUST compare, per managed field, the previous template value, the live value and the incoming value: an unmodified field MUST be updated; a user-modified field MUST be preserved; a field changed by both sides to different values MUST be reported as a conflict and MUST NOT be overwritten. Fields the template does not declare MUST remain user-owned. An existing resource with the same id that is not pack-owned MUST be reported as a conflict, never adopted.

#### Scenario: user edit survives upgrade
- **WHEN** a user changes a pack-owned Bot's instruction and the new pack revision does not change that field
- **THEN** the upgrade keeps the user instruction and updates only the unmodified managed fields

#### Scenario: both sides changed a field
- **WHEN** the user and the new pack revision change the same managed field to different values
- **THEN** the upgrade writes nothing to that field and reports a conflict with both values

### Requirement: Uninstall preserves data unless purge is explicit

Uninstall MUST remove unmodified pack-owned templates, retain user-edited templates and report them, and MUST preserve companion data by default. Companion data MAY be deleted only when the operator explicitly approved `purgeData` and `data_ownership` permits it; `data_ownership: none` MUST never be deleted by Keel. Uninstall MUST stop the companion and leave no enabled or orphaned pack process.

#### Scenario: default uninstall keeps Lens data
- **WHEN** a pack is uninstalled without `purgeData`
- **THEN** the companion is stopped, pack plugins are disabled/removed, the companion data directory is retained and the result says so

#### Scenario: explicit purge
- **WHEN** the approved uninstall names `purgeData: true` and the companion declares `data_ownership: pack`
- **THEN** the declared companion data directory is deleted after the process stops, and the deletion is audited

### Requirement: Companion supervision is liveness only

Keel MUST supervise the declared companion process: argv execution without a shell, environment allowlist, process group, declared port inside the configured range, start order, health probe, bounded restart and bounded logs. Keel MUST NOT own the companion database's backup, migration or schema; those remain the companion's responsibility under `data_ownership`. Health failure MUST be visible and restart MUST be bounded; a persistent failure MUST NOT silently delete data or roll back templates.

#### Scenario: companion health failure
- **WHEN** the companion fails its health probe past the threshold
- **THEN** the pack is marked degraded, the failure and restart count are visible, and restart uses bounded backoff

#### Scenario: Keel does not migrate the companion database
- **WHEN** a new pack version ships a companion schema change
- **THEN** Keel starts the declared companion version but performs no backup, migration or schema write

### Requirement: Pack provenance is visible and owned plugins are protected

`GET /v1/plugins` MUST expose the owning pack (`pack: {id, version, revision}`) and the source form `pack:<id>@<version>` for every pack-owned plugin. While a pack is applied, an individual uninstall of one of its plugins MUST be refused with a typed pack-owned error; the operator MUST uninstall the pack or disable the plugin (which is reported as pack degradation).

#### Scenario: plugin inventory shows the pack
- **WHEN** a client reads `GET /v1/plugins` after a pack apply
- **THEN** each pack plugin carries its pack id, version and revision

#### Scenario: individual uninstall is refused
- **WHEN** an operator tries to uninstall one plugin owned by an applied pack
- **THEN** the call is refused with a typed pack-owned error and the pack is unchanged

### Requirement: Identity templates replace plugin agent fields

Bot and TeamBot templates MUST live in the pack's `templates.bots` and `templates.team_bots` and MUST be created through the existing identity APIs. The plugin manifest MUST NOT accept `provides.agents` or `provides.agent_teams`; those fields MUST be removed, and there MUST be no compatibility path that creates a Bot or TeamBot from a plugin manifest.

#### Scenario: old manifest field is rejected
- **WHEN** a plugin manifest declares `provides.agents` or `provides.agent_teams`
- **THEN** validation rejects the manifest with a field-level error

#### Scenario: pack creates the Lens Bot and Team
- **WHEN** a pack declares one Bot and one TeamBot template
- **THEN** apply creates exactly one Bot and one TeamBot through the identity APIs, with pack ownership recorded
