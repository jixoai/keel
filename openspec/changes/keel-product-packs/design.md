# Design: keel-product-packs

## 1. Pack is data, not a loader

The distribution lays out a pack file next to the plugin packages it names:

```
<dist>/packs/lens/keel.pack
<dist>/packs/lens/skills/lens.geo/SKILL.md
<dist>/packs/lens/companion/lens-core
<dist>/plugins/keel.browser-use/
<dist>/plugins/keel.lens-core/...
```

Apply reads the pack, validates every declared artifact against the static distribution
and refuses to download, build, compile or interpret anything the pack does not ship.
There is no pack script, hook or install command. The only executable the pack names is
the companion descriptor, and that process is supervised by Keel (section 7), not
interpreted as a script.

## 2. Manifest and content identity

```yaml
schema: keel.pack/1
id: lens
version: 1.2.0
revision: 7                 # monotonic pack content revision
hash: sha256:...            # canonical hash over the normalized manifest minus hash
source:
  type: builtin             # builtin | local (pack provenance, informational)
  path: packs/lens          # packaging origin

plugins:
  - id: keel.lens-core
    version: 1.2.0
    hash: sha256:...        # plugin package tree hash (pluginpkg.HashTree)
  - id: keel.browser-use
    version: 1.2.0
    optional: true
    hash: sha256:...

templates:
  accounts:
    - id: lens.analyst.account
      username: lens-analyst
      displayName: Lens Analyst
      kind: bot              # accounts are bot/service-kind; no password in a pack
  roles:
    - id: lens.analyst.role
      name: Lens Analyst
      instruction: "..."
  profiles:
    - id: lens.analyst.profile
      account: lens.analyst.account   # templates.accounts id
      role: lens.analyst.role         # templates.roles id
  bots:
    - id: lens.analyst
      name: Lens
      profile: lens.analyst.profile
      modelKind: text
      defaultModel: { providerId: local, modelId: "..." }
      harness: { tools: [browser, embedding], context: { permissions: [file.read] } }
  team_bots:
    - id: lens.team
      name: Lens Team
      mission: "..."
      roster: [{ bot: lens.analyst, role: member }]
  permission_groups:
    - id: lens.operators
      name: Lens Operators
      grants: [{ key: session.read, scope: team }]
      members: [lens.analyst.account]  # account template ids, never Bot ids
  skills:
    - id: lens.geo
      sourceDir: skills/lens.geo      # prebuilt bundle inside the pack
      hash: sha256:...                # skills.Bundle.Hash
  schedules:
    - id: lens.geo.weekly
      kind: cron
      schedule: "0 9 * * 1"
      prompt: "Run the weekly GEO report"
      botId: lens.analyst
      enabled: true

companion:
  id: lens-core
  version: 1.2.0
  exec: ["./companion/lens-core", "--listen", "127.0.0.1:13760"]
  execHash: sha256:...        # SHA-256 of the executable file resolve(exec[0])
  env: [LENS_DB_URL]          # names only; values come from the host secret/env seam
  dataDir: companion-data     # relative to the pack data root, no ".." segments
  port: 13760
  start_order: 10
  health:
    path: /health             # URL is derived: http://127.0.0.1:<port><path>
    intervalSec: 10
    timeoutSec: 2
    failures: 3
  data_ownership: pack        # pack | none
```

Rules:

- Unknown fields, duplicate ids, a second YAML document, an empty template list entry and
  a hash syntax error are field-level validation errors; the pack is never partially
  parsed.
- `hash` is `sha256:<lowercase hex>` over the canonical JSON form of the normalized
  manifest with `hash` removed (object keys sorted lexicographically at every level, arrays
  in declared order, UTF-8, no insignificant whitespace). Because the normalized manifest
  contains `plugins[].hash`, `skills[].hash` and `companion.execHash`, the pack hash covers
  the identity of the executable bytes; it is not a hash of YAML text alone. `revision` is
  monotonic and a changed manifest or entry hash MUST change the pack hash.
- Every plugin entry MUST declare `hash`, matching `pluginpkg.HashTree` of the package
  directory. Every skill entry MUST declare `hash`, matching `skills.LoadBundle`'s
  `Bundle.Hash`. The companion MUST declare `execHash`, matching SHA-256 of the resolved
  executable file. A declared hash that does not match the bytes on disk fails preflight.
  Omitting a hash is a validation error; `optional` only permits a missing plugin package,
  never an unverified one. The `sha256:` prefix is the manifest spelling: the value passed
  to `InstallRequest.ExpectedHash`/`UpdateRequest.ExpectedHash` is the bare lowercase hex
  digest those APIs already expect.
- `plugins[].id`/`version` must exist in the static inventory at the declared version.
  `optional` means "a missing or failed optional plugin degrades the pack, it does not fail
  it"; an optional package that is present is still hash-verified.
- Template `id` is the stable identity inside the pack namespace. Cross-template
  references use these ids (`account`, `role`, `profile`, `bot`, `botId`), resolved after
  creation. The server assigns the real UUID/text id and records the mapping in
  `pack_resources`.
- Template field sets intentionally mirror the owning APIs: Account =
  username/displayName/kind (no credential), Role = name/instruction, Profile =
  account/role, Bot = name/profile/modelKind/defaultModel/harness, TeamBot =
  name/mission/roster, PermissionGroup = name/grants/members, Skill = a prebuilt bundle
  (the template id MUST equal the bundle's declared skill name), Schedule = the
  trigger-definition fields, plus the pack-level fields above. There is no `templates.ui`:
  the plugin manifest's `provides.ui` and `contributes` own UI.
- No secret value and no shell string belongs in a pack. `exec` is an argv array.
  `companion.env` lists names only; `dataDir` is a relative path under the pack's data
  root and is rejected if absolute or containing `..`.

## 3. Preflight

Preflight is read-only and runs before a decision is opened or any mutation:

1. Pack hash, plugin entry hashes, skill bundle hashes and companion executable hash.
2. Plugin inventory presence/version/engine gate; whether a declared plugin is already
   owned by another applied pack (overlap fails closed); whether the same skill name or
   schedule id is owned by another applied pack.
3. Template ids and cross-references; account username collisions; role/profile/bot/
   team-bot references; `defaultModel` resolves to a configured provider/model in the
   model catalog; harness tool names exist in the union of the current runtime tool surface
   and the pack's statically declared plugin tools (`provides.tools`); harness permission
   keys exist in the closed registry; permission-group grant keys/scopes exist; group
   members are declared accounts. A tool present only in the pack set is satisfiable by
   enabling that plugin; `provider_types` in a pack plugin configures no provider instance.
   The plan returns `prerequisites: [{kind: plugin.tool|adapter|provider|model, key,
   source: current_surface|pack_manifest|config, satisfied, action}]`; `satisfied:false`
   blocks apply, and `pack_manifest` entries are re-checked after enable.
4. Port inside the deployment's registered loopback service range (default 13610–13799)
   and free; companion `exec` resolves under the pack directory, `execHash` matches the
   file, `dataDir` is safe and writable; health path starts with `/`.
5. The caller's effective grants for every effect. `pack.read` covers plan/GET;
   `pack.manage` covers every action plus the per-effect keys:

   | action | per-effect keys |
   |---|---|
   | apply | plugin.lifecycle.install, plugin.lifecycle.enable, account.manage, role.manage, profile.manage, permission.manage, account.permission.grant, bot.create, team_bot.manage, skill.manage, trigger.manage |
   | upgrade | same as apply; add `bot.manage` when a pack-owned Bot is updated or archived; add plugin.lifecycle.disable and plugin.lifecycle.uninstall only when the new revision disables or removes a declared plugin |
   | uninstall | plugin.lifecycle.disable, plugin.lifecycle.uninstall, account.manage, bot.manage, team_bot.manage, role.manage, profile.manage, permission.manage, skill.manage, trigger.manage |

   `bot.manage`/`team_bot.manage` are resource keys: beside the grant, the caller MUST own
   the relation. Apply creates a Bot under the operator's identity and records the owner
   tuple; if another operator runs uninstall, preflight MUST report `missing_relation` and
   finish an owner transfer before approval, otherwise archive will be denied. A missing
   key refuses before mutation.
6. Existing pack resources: an id collision with a resource that is not recorded as
   pack-owned is a conflict, never an adoption.

The plan returned by `GET /v1/packs/{id}` reports the desired revision, entry hashes,
plugin/effects/template counts, companion descriptor and every preflight finding. A plan
never applies anything.

## 4. Approval and lifecycle

One pack-level durable decision authorizes one action on one content hash:

1. **Plan** (`GET /v1/packs/{id}`) returns the desired revision, plugin effects, template
   effects, companion descriptor and preflight findings.
2. **Approval** opens one decision whose prompt names the pack id/version/revision/hash,
   the exact plugin ids/versions with short content hashes, template counts, companion
   exec/execHash/port/data ownership and `purgeData` when applicable. The decision lives in
   the `keel.pack.approval.v1` namespace and is answered through
   `/v1/pack-approvals/{decisionId}`; its derived id includes the action and content hash,
   so an approval for one pack revision cannot authorize another. This is a separate
   namespace from `keel.plugin.approval.v1`; a pack approval does not answer a per-plugin
   question.
3. **Apply** executes in a fixed order:
   1. plugin install or update from the prebuilt package directory with the declared
      `ExpectedHash` (same id and hash is left alone; a changed package uses `Update` with
      its expected hash);
   2. plugin enable in declared order;
   3. accounts → roles → profiles → permission_groups (create/grants then members) → bots →
      team_bots → skills → schedules;
   4. companion start last.
   Accounts precede profiles because a Profile is an Account+Role binding; permission
   group membership follows account creation and uses account ids, not Bot ids. Schedules
   require their Bot to exist.
4. **Record** writes the pack state and per-resource results in one final transaction
   after all required steps succeed. A failed required step runs compensating actions in
   reverse order and leaves the previously applied pack revision intact.

The pack path does not open per-plugin decisions; it calls the manager operations directly
with an audit actor naming the pack decision. A single-plugin install outside a pack keeps
the existing per-plugin approval. Optional-plugin failure yields `degraded` with the
diagnostic, never a silent skip.

`templates.schedules` applies through the trigger-definition service introduced by
`keel-durable-triggers-embedding`. If that capability is not present in the deployment,
apply fails closed with an explicit unsupported-effect error; it never silently drops a
declared schedule.

## 5. Ownership and three-way upgrade

- Ownership is a pack record, not a field on the identity row. Each created resource is
  recorded in `pack_resources` with `(tenant, pack_id, kind, template_id)`,
  `resource_id` (the server-assigned UUID/text id), the applied template hash, the last
  applied managed field values and `revision`. Identity, skill and plugin rows are not
  altered with an `owner` column; the trigger definition is the one owning API that
  already has `owner`, and a pack schedule is created with `owner=pack:<id>`.
- A pack template is identified by `(pack_id, kind, template_id)`; two applied packs may
  not own the same plugin id, skill name, schedule id or account username. Preflight
  reports the overlap.
- The **managed field set** is exactly the set of fields the incoming template declares.
  Fields a user adds that the template does not declare are user-owned and always kept.
- Upgrade computes, per managed field: `base` = previous applied value, `current` = live
  value read through the owning API, `incoming` = new template value.
  - `current == base`: apply `incoming`.
  - `current != base` and `incoming == base`: keep the user edit.
  - `current != base`, `incoming != base`, `current != incoming`: conflict; do not write;
    report `{kind, id, field, base, current, incoming}`.
  - `current == incoming`: no-op.
- Permission-group grants and members are compared as individual relations; a member the
  user added is user-owned and is not removed by upgrade.
- Creating a resource whose id/name already exists but is not recorded as pack-owned is a
  conflict, not an adoption. Silently taking over a user resource is forbidden.
- The apply result lists `created`, `updated`, `unchanged`, `conflicts` and `retained`
  resources; a conflict does not abort unrelated resources, but it makes the pack
  `degraded` and is visible in `GET /v1/packs/{id}`.

## 6. Uninstall and data

- Uninstall requires its own pack-level decision and names the data choice in the prompt
  (`purgeData: true`, CLI `--purge-data`).
- Order: stop companion, disable pack plugins, uninstall pack-managed plugins (the
  existing "disable before uninstall" rule still applies), remove unmodified pack-owned
  templates, keep user-edited templates and report them as `retained`, remove pack records.
- Companion data is preserved by default. `data_ownership: pack` means Keel may delete the
  declared companion data directory (`dataDir`) only when `purgeData: true` was approved;
  Keel still never backs up, migrates or inspects the companion schema. `data_ownership:
  none` means Keel never deletes it, even with `purgeData`.
- A failed uninstall must not leave an enabled pack plugin or a running companion; the
  supervisor stop is retried and reported, and the pack stays visible as `failed` with the
  remaining effects.

## 7. Companion supervision

- Keel starts the companion after the pack's plugins are enabled. `start_order` orders
  companions if a deployment ever carries more than one; one companion per pack in v1.
- Process: argv exec (no shell), working directory `<pack data root>/<dataDir>`, env
  allowlist from `companion.env` plus the host's fixed names (`KEEL_COMPANION_ID`,
  `KEEL_COMPANION_VERSION`, `KEEL_COMPANION_DATA_DIR`, `KEEL_COMPANION_PORT`), process
  group, stdout/stderr captured as bounded logs. Secret values are resolved by name from
  the existing secret/environment seam, never logged.
- Executable: `exec[0]` is resolved relative to the pack directory (or must be an absolute
  path inside it), and its SHA-256 must equal `execHash` at preflight and again immediately
  before `exec`. A mismatch refuses the start and marks the pack `degraded`; Keel never
  runs an unverified companion binary.
- Port: the declared port must be inside the configured service range and free at
  preflight. A port conflict fails apply before any mutation. Keel does not allocate a
  random port behind the pack's back; the descriptor is the contract.
- Health: `http://127.0.0.1:<port><health.path>` with the declared interval/timeout/
  failure threshold. There is no separate arbitrary health URL: the URL cannot point at a
  different host or port than the supervised process. Health failure is visible
  (`degraded`, last error, restart count) and triggers bounded restart with backoff.
  Repeated failure does not roll back templates or delete data.
- Shutdown: SIGTERM to the process group, bounded grace, then SIGKILL; no orphan process
  on apply failure, uninstall, or `keel serve` shutdown.
- Keel owns liveness only. Backup, migration and schema evolution are the companion's
  (Lens's) tools, per `data_ownership`.

## 8. Provenance and plugin ownership

- `GET /v1/plugins` adds `pack: {id, version, revision}` for a pack-owned plugin. The
  existing `source` object keeps the real package source; it is not overwritten and
  `source.type` gains no `pack` value. A display form `pack:<id>@<version>` may be rendered
  by a client from the `pack` field, but it is not stored in `source`.
- While a pack is applied, an individual `POST /v1/plugins/{id}/uninstall` for one of its
  plugins is refused with a typed `pack_owned` error; the operator uninstalls the pack or
  disables the plugin (a disabled plugin is allowed and reported as a pack degradation).
- Boot reconciliation re-reads applied packs, verifies the on-disk pack hash, plugin
  hashes and companion executable hash, and marks a mismatch `degraded` without mutating
  user resources. It never re-applies templates silently.

## 9. Failure and observability

- Pack states: `applied`, `degraded`, `failed`, `uninstalling`, `uninstalled`.
- Audit rows for plan/apply/upgrade/uninstall, each plugin effect, companion
  start/stop/restart/health failure, and purge. No pack secret, no template body and no
  companion environment value is stored in audit.
- Apply is idempotent: re-running the same pack hash produces no writes, no new decision
  when the previous decision is still valid, and no duplicate resources.
- No compatibility shims: old `provides.agents`/`agent_teams` manifests are rejected at
  validation; there is no fallback that creates Bots from plugin fields.
