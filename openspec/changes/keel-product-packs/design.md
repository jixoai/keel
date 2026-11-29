# Design: keel-product-packs

## 1. Pack is data, not a loader

The distribution lays out a pack file next to the plugin packages it names:

```
<dist>/packs/lens/keel.pack
<dist>/plugins/keel.browser-use/
<dist>/plugins/keel.lens-core/...
```

Apply reads the pack, validates every declared plugin against the static inventory and
refuses to download, build or execute anything the pack does not ship. There is no pack
script, hook or install command. The only executable the pack names is the companion
descriptor, and that process is supervised by Keel (section 6), not interpreted as a
script.

## 2. Manifest

```yaml
schema: keel.pack/1
id: lens
version: 1.2.0
revision: 7                 # monotonic pack content revision
hash: sha256:...            # canonical hash over the normalized manifest minus hash
source:
  type: builtin             # builtin | local
  path: packs/lens          # packaging origin, informational

plugins:
  - { id: keel.lens-core, version: 1.2.0 }
  - { id: keel.browser-use, version: 1.2.0, optional: true }

templates:
  roles:
    - id: lens.analyst
      name: Lens Analyst
      instruction: "..."
  profiles:
    - id: lens.analyst.profile
      role: lens.analyst
      account: lens.analyst            # created bot account / existing account ref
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
      roster: [{ bot: lens.analyst, role: member }]
  permission_groups:
    - id: lens.operators
      name: Lens Operators
      grants: [{ key: session.read, scope: team }]
      members: [lens.analyst]
  skills:
    - id: lens.geo
      sourceDir: skills/lens.geo       # a prebuilt skill bundle inside the pack
  schedules:
    - id: lens.geo.weekly
      kind: cron
      schedule: "0 9 * * 1"
      prompt: "Run the weekly GEO report"
      botId: lens.analyst
      enabled: true
  ui:
    - id: lens.workspace
      title: Lens
      route: /lens
      surface: iframe
      entry: ui/index.html             # served from the owning plugin
      permission: session.read

companion:
  id: lens-core
  version: 1.2.0
  exec: ["./lens-core", "--listen", "127.0.0.1:13760"]
  health: { url: "http://127.0.0.1:13760/health", intervalSec: 10, timeoutSec: 2, failures: 3 }
  port: 13760
  start_order: 10
  data_ownership: pack               # pack | none
```

Rules:

- Unknown fields, duplicate ids, a second YAML document, an empty template list entry and
  a hash mismatch are field-level validation errors; the pack is never partially parsed.
- `hash` is SHA-256 over the canonical JSON form of the normalized manifest with `hash`
  removed. `revision` is monotonic; a changed manifest MUST change the hash.
- `plugins[].id` must exist in the static inventory at the declared version. `optional`
  means "a missing/failed optional plugin degrades the pack, it does not fail it".
- Template `id` is the stable resource identity inside the pack namespace. Cross-template
  references use these ids (`role`, `profile`, `botId`), resolved after creation.
- Template field sets intentionally mirror the owning APIs: Bot = name/profile/model/harness,
  Role = name/instruction, Profile = account/role, PermissionGroup = name/grants/members,
  Skill = a prebuilt bundle under the pack, Schedule = the trigger-definition fields, UI =
  a surface/nav declaration served by an installed plugin.
- No secret value and no shell string belongs in a pack. `exec` is an argv array; env
  names, not values, may be named.

## 3. Approval and lifecycle

One pack-level durable decision authorizes one action on one content hash:

1. **Plan** (`GET /v1/packs/{id}`) returns the desired revision, plugin effects, template
   effects, companion descriptor and preflight findings.
2. **Preflight** is read-only: pack hash, plugin presence/version/engine gate, template id
   collisions, permission keys, port availability, companion executable and data
   directory, and the caller's effective grants for every effect.
3. **Approval** opens one decision whose prompt names the pack id/version/revision/hash,
   the exact plugin ids/versions, template counts, companion exec/port/data ownership and
   `purgeData` when applicable. The decision id includes the content hash, so an approval
   for one pack revision cannot authorize another.
4. **Apply** executes in a fixed order: required plugin install (only from the prebuilt
   package directory; already-correct packages are left alone), plugin enable in declared
   order, templates in dependency order (roles → profiles → permission_groups → bots →
   team_bots → skills → schedules → ui), companion start last.
5. **Record** writes the pack state and per-resource results in one final transaction
   after all required steps succeed. A failed required step runs compensating actions and
   leaves the previously applied pack revision intact.

The pack path does not open per-plugin decisions; it calls the manager operations directly
with an audit actor naming the pack decision. A single-plugin install outside a pack keeps
the existing per-plugin approval. Optional-plugin failure yields `degraded` with the
diagnostic, never a silent skip.

`templates.schedules` applies through the trigger-definition service introduced by
`keel-durable-triggers-embedding`. If that capability is not present in the deployment,
apply fails closed with an explicit unsupported-effect error; it never silently drops a
declared schedule.

## 4. Ownership and three-way upgrade

- Each created resource is recorded in `pack_resources` with `(tenant, pack_id, kind,
  resource_id)`, the template hash, the last applied field set and `revision`.
- Pack-created identity objects carry `owner=pack:<id>` and the applied revision. The
  owner is server-set, immutable and never accepted from a client.
- The **managed field set** is exactly the set of fields the incoming template declares.
  Fields a user adds that the template does not declare are user-owned and always kept.
- Upgrade computes, per managed field: `base` = previous template value, `current` = live
  value read through the owning API, `incoming` = new template value.
  - `current == base`: apply `incoming`.
  - `current != base` and `incoming == base`: keep the user edit.
  - `current != base`, `incoming != base`, `current != incoming`: conflict; do not write;
    report `{kind, id, field, base, current, incoming}`.
  - `current == incoming`: no-op.
- Creating a resource whose id already exists but is not pack-owned is a conflict, not an
  adoption. Silently taking over a user resource is forbidden.
- The apply result lists `created`, `updated`, `unchanged`, `conflicts` and `retained`
  resources; a conflict does not abort unrelated resources, but it makes the pack
  `degraded` and is visible in `GET /v1/packs/{id}`.

## 5. Uninstall and data

- Uninstall requires its own pack-level decision and names the data choice in the prompt
  (`purgeData: true`, CLI `--purge-data`).
- Order: stop companion, disable pack plugins, uninstall pack-managed plugins (the
  existing "disable before uninstall" rule still applies), remove unmodified pack-owned
  templates, keep user-edited templates and report them as `retained`, remove pack records.
- Companion data is preserved by default. `data_ownership: pack` means Keel may delete the
  declared companion data directory only when `purgeData: true` was approved; Keel still
  never backs up, migrates or inspects the companion schema. `data_ownership: none` means
  Keel never deletes it, even with `purgeData`.
- A failed uninstall must not leave an enabled pack plugin or a running companion; the
  supervisor stop is retried and reported, and the pack stays visible as `failed` with the
  remaining effects.

## 6. Companion supervision

- Keel starts the companion after the pack's plugins are enabled. `start_order` orders
  companions if a deployment ever carries more than one; one companion per pack in v1.
- Process: argv exec (no shell), working directory under the pack's data directory, env
  allowlist, process group, stdout/stderr captured as bounded logs. Secrets are injected
  by name from the existing secret/environment seam, never logged.
- Port: the declared port must be inside the configured service range and free at
  preflight. A port conflict fails apply before any mutation. Keel does not allocate a
  random port behind the pack's back; the descriptor is the contract.
- Health: periodic HTTP probe with interval/timeout/failure threshold. Health failure is
  visible (`degraded`, last error, restart count) and triggers bounded restart with
  backoff. Repeated failure does not roll back templates or delete data.
- Shutdown: SIGTERM to the process group, bounded grace, then SIGKILL; no orphan process
  on apply failure, uninstall, or `keel serve` shutdown.
- Keel owns liveness only. Backup, migration and schema evolution are the companion's
  (Lens's) tools, per `data_ownership`.

## 7. Provenance and plugin ownership

- `GET /v1/plugins` adds `pack: {id, version, revision}` for a pack-owned plugin, and the
  package source renders as `pack:<id>@<version>` (the original package source is kept in
  the audit detail, not overwritten).
- While a pack is applied, an individual `POST /v1/plugins/{id}/uninstall` for one of its
  plugins is refused with a typed `pack_owned` error; the operator uninstalls the pack or
  disables the plugin (a disabled plugin is allowed and reported as a pack degradation).
- Boot reconciliation re-reads applied packs, verifies the on-disk hash and plugin set,
  and marks a mismatch `degraded` without mutating user resources. It never re-applies
  templates silently.

## 8. Failure and observability

- Pack states: `applied`, `degraded`, `failed`, `uninstalling`, `uninstalled`.
- Audit rows for plan/apply/upgrade/uninstall, each plugin effect, companion
  start/stop/restart/health failure, and purge. No pack secret, no template body and no
  companion environment value is stored in audit.
- Apply is idempotent: re-running the same pack hash produces no writes, no new decision
  when the previous decision is still valid, and no duplicate resources.
- No compatibility shims: old `provides.agents`/`agent_teams` manifests are rejected at
  validation; there is no fallback that creates Bots from plugin fields.
