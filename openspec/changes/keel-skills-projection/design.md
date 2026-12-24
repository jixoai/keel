# Design: keel-skills-projection

Status: **design-only** (issue `jixoai/keel#390`). This document freezes the contract; the
code lands after `keel-bash-modules` slice 1b (quarry49) merges. Sections marked *(later
slice)* are recorded, not implemented.

## 1. Vocabulary

| term | meaning |
| --- | --- |
| **tenant skill registry** | the single resolved skill set for one tenant: the tenant library `active/` copies plus the deployment-level discovery roots configured for the deployment, deduplicated first-wins exactly as `skills.Discover` does. |
| **skill library** | `internal/skilllib.Library`, tenant-scoped: immutable versions, active copies, `.registry.json` index. |
| **projection** | the read-only filesystem view of the tenant skill registry mounted into a gbash session. |
| **projected path** | `/skills/<name>/SKILL.md` and `/skills/<name>/{references,templates,scripts,assets}/…` inside the sandbox. |
| **skill declaration** | `TriggerSpec.skills`: the skill names a cron task uses. |

## 2. Host storage (already exists; frozen here)

The host storage is the existing tenant skill library. This change adds no storage and no
second index.

```
<SkillsRoot>/<tenant>/.versions/<bundle-hash>/…   immutable content-addressed versions
<SkillsRoot>/<tenant>/active/<name>/SKILL.md      materialised active copy (discovery reads this)
<SkillsRoot>/<tenant>/active/<name>/references/…  support roots: references, templates, scripts, assets
<SkillsRoot>/<tenant>/active/<name>/templates/…
<SkillsRoot>/<tenant>/active/<name>/scripts/…
<SkillsRoot>/<tenant>/active/<name>/assets/…
<SkillsRoot>/<tenant>/.registry.json              subscriptions, pins, versions, active hash
<SkillsRoot>/sources/…                            subscription sources (local, trusted/untrusted)
```

- `SkillsRoot` is `KEEL_SKILLS_ROOT` → `$KEEL_HOME/skills` → `~/.keel/skills`
  (`cmd/keel/serve.go:1081-1086`, `cmd/keel/main.go:defaultSkillsRoot`).
- Bundle limits (`internal/skills/bundle.go:43-49`): `MaxBundleFiles = 256`,
  `MaxBundleBytes = 8 MiB`, `MaxBundleFileBytes = 2 MiB`; hidden names, `node_modules`
  and symlinks are refused by `skills.LoadBundle`.
- A skill directory holds `SKILL.md` (YAML frontmatter + Markdown body; parsed by
  `skills.ParseSKILLMD`, `internal/skills/skills.go:98-100`) and optionally files under
  the four support roots (`internal/skills/support.go:43`). The parsed body is
  normalized and frontmatter-stripped (`internal/skills/skills.go:317-341`); the skill's
  raw `SKILL.md` bytes are what `skills.Discover` reads from disk
  (`internal/skills/skills.go:527-533`) and what `Skill.Hash = ContentHash(raw)` covers
  (`internal/skills/skills.go:143, 343-348`, `ContentHash` = SHA-256 of the byte-exact
  file). A library bundle exposes the same raw bytes through
  `Bundle.ReadFile("SKILL.md")` (`internal/skills/bundle.go:301-314`; loaded by
  `skills.LoadBundle`, `internal/skills/bundle.go:117`) and carries the same content
  hash in `Bundle.Skill.Hash` (`internal/skills/bundle.go:268-282`). The model-facing
  `skills view` tool returns `name`/`description`/`path`/`body`/`linkedFiles` with a
  normalized body and **no hash** (`internal/toolsurface/skills.go:192-198`); this
  change does not alter the `skills` tool's read/write semantics. The projection and
  raw-byte assertions therefore use the host raw `SKILL.md` bytes / `skills.Skill.Hash`,
  never `skills view` output. `skills view` reads one support file up to
  `MaxSupportFileBytes` (1 MiB) as text.
- Deployment-wide read roots: `opts.ProjectRoots` + `KEEL_SKILLS_ROOTS`
  (`cmd/keel/serve.go:1091-1094`; on desktop the packaged root comes from the sibling
  repository `jixoai/fde2e-omni-v2` at `pack/omni/templates/skills` and is passed in
  through these roots), and the tenant `active` root appended last.
  `skills.Discover` keeps the first skill per name and reports collisions as warnings
  (`internal/skills/skills.go:360-387, 518-555`).
- The **tenant skill registry** for a session is exactly what discovery produced for that
  tenant: `host.Skills()` (`internal/host/host.go:64, 237`). The `skills` tool merges the
  library list into the same set (`internal/toolsurface/skills.go:95-113`); the prompt
  index advertises `visibleSkills` (`DisableModelInvocation == false`,
  `internal/host/host.go:250-258`).

**Rule.** Projection, prompt index and `skills ls|view` all read this same tenant skill
registry; a cron skill declaration reads its **skill-library subset** (deployment-root
registry skills are projected and prompt-indexed but cannot be declared; §4.1/§4.3). No
component may build a second list of skills.

## 3. Bash visibility — recommendation

**Recommended: directory projection as the primary contract (read-only mount at `/skills`),
CLI deferred.** The CLI option is explicitly *not* required for acceptance and is recorded
as an optional later adapter (see §3.5).

### 3.1 Why not `.keel/skills` under the workdir

The issue text suggests a path "workdir 下 `.keel/skills/<id>/`". That path cannot be a
mount in the current bridge for three independent reasons:

1. `bashbridge.NewSessionWithOptions` refuses any extra mount that equals, is inside, or
   contains an existing mount (`internal/bashbridge/sandbox.go:190-203`, `isWithin`). The
   session workspace is mounted at `/workspace` (`internal/bashbridge/workspace.go:18`), so
   `/workspace/.keel/skills` is rejected as "overlaps mount /workspace".
2. Seeding the skill files into the workspace filesystem instead would make them
   writable by the model and put them into the session's `fs.capture` snapshot (layerfs
   index), polluting the session's content and file manifest.
3. `mountFactory` reserves `/` and `/bin`, `/usr/bin`, `/tmp`
   (`internal/bashbridge/workspace.go:101-128`, `internal/layerfs/gbashfs/mount.go:111-128`);
   a sibling top-level mount is the only safe place.

**Decision:** mount the projection at `/skills` (a sibling of `/workspace`, reserved for
this purpose; not `/`, `/bin`, `/usr/bin`, `/tmp`, and not overlapping `/workspace`).
Expose the stable env variable `KEEL_SKILLS_DIR=/skills` to the session. `WorkDir` stays
the workspace mount (`/workspace`); scripts resolve skills through `$KEEL_SKILLS_DIR`
or the documented absolute `/skills/<name>/…` path.

The prompt index (`skills.FormatForPrompt`, `internal/skills/skills.go:581-613`) still
prints `<location>` as the host path — that is existing behavior and is not changed by
this change; the sandbox path is a second, additive location documented in the bash tool
description (`internal/toolsurface/bash.go`) and the system prompt.

### 3.2 What the projection contains

For every skill in the session's tenant skill registry (the resolution in §2):

```
/skills/<name>/SKILL.md
/skills/<name>/references/...
/skills/<name>/templates/...
/skills/<name>/scripts/...
/skills/<name>/assets/...
```

- Projection bytes are the host raw bytes: `SKILL.md` is copied byte-for-byte (no
  normalization, trimming or frontmatter stripping), from the library active bundle
  (`Bundle.ReadFile("SKILL.md")` and the other bundle files) or, for a deployment-root
  skill, from the host file under `Skill.Path` that discovery hashed into `Skill.Hash`.
- The projected visible set is the run's visible set: registry skills with
  `disable-model-invocation: false` (`internal/host/host.go:250-258`) plus skills
  explicitly pinned by the run (explicit-pin seam in §3.4).
- Only the current `active/` content is projected; versions, `.registry.json`,
  `.versions/`, sources and hidden files are never projected.
- Total projection is bounded: each bundle is already capped by `MaxBundleBytes` (8 MiB)
  and `MaxBundleFiles` (256); the projection adds a hard whole-tree cap of 32 MiB. A
  skill whose files would exceed the remaining cap is skipped (not partially projected)
  and a server-side warning is logged; the skill remains visible in `skills ls`/prompt.
- Files keep their slash-path relative layout and mode bits; symlinks are absent by
  construction (`LoadBundle` refuses them).
- A skill whose active copy cannot be loaded (broken/drifted beyond discovery) is absent,
  matching what `skills.Discover` already does.

### 3.3 How the bash process sees it

`SessionOptions` already carries `ExtraMounts []ExtraMount` and `BaseEnv map[string]string`
(`internal/bashbridge/sandbox.go:140-166`). An `ExtraMount` accepts any `gbfs.Factory` or
`gbfs.FileSystem` through the opaque `FS any` (`mountFactory`,
`internal/bashbridge/workspace.go:101-128`). The design uses that seam unchanged:

- **Mount point:** `/skills`.
- **Filesystem:** a read-only snapshot of the tenant skill tree, built from the resolved
  skill registry at session creation:
  1. read every file of every resolved skill from the host as raw bytes (the same bytes
     discovery hashed into `Skill.Hash`; bounded as §3.2);
  2. seed an in-memory gbash FS (`gbfs.SeededMemory`,
     `github.com/ewhauser/gbash@v0.0.41/fs/initial_files.go:38-42`) with initial-file
     keys **relative to the mount root**: `/<name>/SKILL.md`, `/<name>/references/…`.
     gbash's `MountableFS.routeLocked` strips the mount point and routes the remainder
     to the mounted filesystem
     (`github.com/ewhauser/gbash@v0.0.41/fs/mountable.go:524-535`), and `namespacedFS`
     forwards that relative path unchanged
     (`.../fs/mountable.go:637-650`). Keys must therefore be `/<name>/…`, not
     `/skills/<name>/…`: the latter would resolve inside the inner FS to
     `/skills/<name>/…` and `cat /skills/<name>/SKILL.md` would be ENOENT;
  3. wrap it in `gbfs.Snapshot(source)` (`.../fs/fs.go:75-80`), whose `SnapshotFS`
     refuses every write-intent `OpenFile` (`.../fs/snapshot.go:31-36`) and every
     mutation (`symlink`, `link`, `chmod`, `chown`, `chtimes`, `mkdir`, `remove`,
     `rename`; `.../fs/snapshot.go:58-88`) with `fs.ErrPermission`
     (`.../fs/snapshot.go:98-100`).
- **Why not `gbfs.Host` / `bashbridge.HostMount`:** `HostFS` is a read-only host
  directory view but is POSIX-only; `bashbridge.HostMount` returns `ErrHostUnsupported`
  on Windows and js (`HostDevicesSupported`,
  `internal/bashbridge/sandbox.go:60-61`; the platform variable is at `52-53`).
  The product ships native Windows (`keel-native-windows`); the projection must exist on
  every platform. The in-memory snapshot is portable and its tree carries no host root
  path (host-file confidentiality is a separate boundary, §3.6).
- **Why `Snapshot` and not `Reusable`:** `Reusable` gives each session a writable
  overlay above the base (`fs/reusable.go`), which would let a write succeed in-session.
  Read-only must be an actual refusal.
- **Environment:** the per-session `BaseEnv` carries `KEEL_SKILLS_DIR=/skills`. The
  model's `bash {env:...}` argument is allow-listed to `PATH`, `HOME`, `TMPDIR`, `TEMP`,
  `TMP`, locale, `TZ`, `TERM`, `NO_COLOR`, `FORCE_COLOR`, `COLUMNS`, `LINES`
  (`internal/harnessext/shell.go:193-198`), so the model cannot override or unset it.

### 3.4 The per-session seam (the only bashbridge change)

Today the model bash path has no place to hand `SessionOptions` to the bridge:
`jobqueue.Manager.runSync` and `runJob` call `m.bridge.NewSession(flushCtx)`
(`internal/jobqueue/manager.go:464,645`), which is `NewSessionWithOptions(ctx,
SessionOptions{})` (`internal/bashbridge/bridge.go:145-147`). `NewSessionWithOptions`
is otherwise only called by `internal/sandbox/runner.go:206`.

Design adds one additive hook on the bridge config:

```go
// bashbridge.Config
// SessionOptions, when non-nil, supplies per-session options for every session the
// bridge creates (the model bash tool and its background jobs). The context carries
// the run's SessionIdentity (bashbridge.WithSessionIdentity), exactly like the
// workspace provider reads it.
SessionOptions func(ctx context.Context) (SessionOptions, error)
```

- `NewSessionWithOptions` calls the provider after `b.workspace.Mount(ctx)` and merges:
  provider's `ExtraMounts` and `BaseEnv` are appended/merged over the bridge defaults,
  caller-supplied `ExtraMounts` are appended last; the existing overlap validation
  covers both. Errors from the provider fail the session (fail closed, typed message).
- `internal/sandbox/runner.go` builds its own `bashbridge.New(bashbridge.Config{})`
  (`internal/sandbox/runner.go:205`), so a sandbox `run` gets no projection.
- This is the **same seam** `keel-bash-modules` slice 1b needs to inject the `keel`
  command into the session command view. Slice 1b should own it (one provider, both
  features attach). This change only registers the skills provider.
- **Explicit-pin visibility channel (slice 1b seam).** The provider only receives
  `SessionIdentity` (`internal/bashbridge/layerworkspace.go:26-57`), which carries
  tenant/session/task/call/job/capture mode — not the turn's pinned skills. The
  visible-set rule (§3.2, §3.8) needs the run's explicit pins to be visible to the
  provider without the provider re-deriving them. The provider is invoked from the
  attempt's tool-call context (`cmd/keel/serve.go:371-391` stamps
  `bashbridge.SessionIdentity` from the run scope; `internal/agent/runner.go:958-964`
  stamps `agentcore.ToolRunScope` with the attempt identity), and slice 1b owns
  the `SessionOptions` seam; therefore slice 1b adds the pin channel: an additive
  `PinnedSkills []string` (or equivalent) on the run/tool context or `SessionIdentity`,
  populated when a turn has pending `skill.loaded` pins (`internal/agent/skills_preload.go:51-114`,
  produced by `/skill:<name>` or a trigger declaration), and read by the provider.
  Until slice 1b ships it, the explicit-pin clause is a marked seam, not something the
  provider invents. The default visible set is still `visibleSkills`
  (`internal/host/host.go:250-258`); pins only **add** `disable-model-invocation`
  skills, never remove a visible one.
- **Host-exec boundary (#621).** Issue `jixoai/keel#621` (Owner ruling 2026-12-23: a
  session `bash` defaults to host executables governed by the permission system; design
  change `keel-bash-host-exec` in flight) means bash can run host processes that read
  host skill directories directly. The `/skills` snapshot and
  the `skill.read` gate are **not** a host-file confidentiality boundary: they gate
  the projection surface, while host filesystem reachability is governed by #621's
  host-exec policy. The `SessionOptions` seam above is shared with #621's
  command-visibility/policy machinery (`keel-bash-modules` slice 1b owns the shared
  `bashbridge` session options/policy seam); this change neither modifies #621's files
  nor claims its boundary. A deployment that must hide host skill dirs relies on
  #621's permission policy, not on `/skills` being read-only.

### 3.5 CLI (`keel skill ls|cat`) — deferred, optional

- gbash has no host binaries and no network (`internal/bashbridge/doc.go:15-17`), so a
  CLI inside bash can only be an in-process injected command — the reserved `keel`
  command from `keel-bash-modules` proposal §7 (slice 1b, not landed).
- A CLI is *additive*, not a replacement: it cannot serve `source`/`cp`/template/asset
  reads the way a directory can, and it would duplicate the read path.
- If added later, `keel skill ls|cat` MUST read the same registry and the same
  projection, check `skill.read`, and never become a write path (writes stay `skills
  manage`). It MUST NOT be the only surface; acceptance never depends on it.
- No verb is added to `internal/modulecli`'s closed table by this change.

### 3.6 Permission model

- **Read-only, always, in v1.** The hard gate is the filesystem: `SnapshotFS` refuses
  every write-class operation. A bash write attempt fails with a permission error; the
  host library bytes and the library's recorded hash are untouched.
- **Read gate:** a projection is built only when the session's principal holds
  `skill.read` at tenant scope (the same key `skills ls|view` requires;
  `internal/access/keys.go:117-118`, `internal/toolsurface/permissions.go`). The provider
  resolves the principal the way the run's tool authorizer does (`toolauth.Authorizer`,
  `internal/toolauth/authorizer.go`) and returns no mount + no `KEEL_SKILLS_DIR` when the
  key is absent. `bash`'s own key stays `shell.exec`.
- **No per-skill writable projection.** Authoring is `skills manage`
  (`skill.manage`) or `keel skills install|update|remove`. A writable bind would let bash
  edit the `active/` copy behind the immutable version hash and create a silent
  `modified` conflict; a "write-back" path would need a new versioned API and trust
  semantics, which is not in this change (and is refused as a v1 goal).
- **No host-path disclosure in the sandbox tree:** the sandbox only sees
  `/skills/<name>/…`; the snapshot is in-memory so no `HostFS` root path exists in the
  sandbox tree at all. This is a property of the projection tree, not a host-file
  confidentiality boundary: with #621 host executables a session bash can read host
  paths according to its host-exec policy (§3.4).

### 3.7 Lifecycle

- Each bash execution creates a new gbash session (`runSync` per call, `runJob` per
  background job), so the provider resolves the registry and builds the snapshot **per
  execution**.
- Install / update / pin / unpin / remove through `skilllib` (or the settings page / the
  `skills manage` tool) is visible to the **next** bash execution, with no restart and no
  refresh call. `host.RefreshSkills` (`internal/host/host.go:209-227`) already updates the
  prompt on the library's `OnChange`.
- A background job keeps the snapshot it was started with (a skill installed after the
  job starts is not seen by that job); a new execution sees it. This is deterministic and
  matches the "snapshot per exec" model.
- Snapshot seeds may be cached by `(tenant, digest of sorted (name, hash))`; each session
  still receives its own `SnapshotFS` instance (cwd state must not be shared).

### 3.8 Isolation

- **Tenant:** the provider reads the tenant from `bashbridge.SessionIdentity` stamped on
  the tool-call context (`cmd/keel/serve.go:371-391`), never from model arguments. Only
  `<SkillsRoot>/<tenant>/active` and the deployment-wide read roots are considered. No
  other tenant's directory is ever walked; a tenant B skill is absent from tenant A's
  `/skills`.
- **Session:** one read-only snapshot per execution. Because the tree is read-only there
  is no cross-session mutation path; the host library is never mutated by bash. The
  workspace mount (`/workspace`) is untouched, so `fs.capture` sees only workspace writes
  and never skill files.
- **Sandbox runs:** no projection (`internal/sandbox/runner.go` has no provider), so a
  sandbox device view stays the declared mounts only (`keel-sandbox` §2).

## 4. Cron task declaring a skill

### 4.1 Declaration

`TriggerSpec` (`internal/harnessext/triggers.go:63-116`) gains:

```go
// Skills names skill registry entries this trigger uses (optional). Each name
// must resolve in the owner tenant's skill registry; the fire pins their
// SKILL.md bodies as the turn's <loaded_skills> context.
Skills []string `json:"skills,omitempty"`
```

- Validation lives in `prepareRuntime` (`triggers.go:541-…`, the single registration
  validator per `trigger-crud`). Each name is trimmed (`strings.TrimSpace`) and
  duplicate trimmed names collapse to the first occurrence, preserving order. An empty
  or whitespace-only name (`""`, `"   "`) is `ErrInvalidTrigger` → 400; so is an
  unknown name or a name that is not a skill in the owner tenant's skill library
  (below). Nothing is registered on any validation failure.
- **Library scope of declarations.** A declaration resolves in the owner tenant's
  **skill library** — the library subset of the tenant registry, the same
  `skilllib.Library.Show` lookup `/skill:<name>` uses (`commands.go:1191-1213`). A
  deployment-root registry skill (read from `ProjectRoots`/`KEEL_SKILLS_ROOTS`, not in
  the tenant library) is projected in `/skills` and advertised in the prompt, but it is
  **not declarable** in `TriggerSpec.skills` (nor via `/skill:<name>`), because the pin
  needs the library record's `CurrentHash`, logical `location` (`active/<name>`) and
  `allowedTools`. Declaring one is `ErrInvalidTrigger` → 400. A tenantless
  manual/webhook trigger has no tenant at registration and validates the names against
  the caller's tenant library at fire time (missing/blank → fail closed, §4.2.4).
- `PATCH /v1/triggers/{id}` gains `skills` to its mutable field set
  (`internal/harnessapi/ext.go:307-318, 326-…`; `trigger-crud` requirement "PATCH
  accepts exactly the mutable fields"). `POST` rejects unknown fields as before;
  `skills` is now a known field. `PATCH` runs the same validation (trim, dedupe,
  blank/unknown/non-library → 400); `skills: []` clears the declaration. Status
  responses (`GET/POST/PATCH`) serialize the embedded `TriggerSpec.skills`
  (`json:"skills,omitempty"`): the field is present with the normalized array when
  declared and omitted when no skill is declared.

### 4.2 Prompt injection (fire)

At fire (`TriggerEngine.Fire`, `triggers.go:923-…`), after the bot and tenant are
resolved and before/with the turn commit:

1. Resolve each declared skill from the owner tenant's skill library (the same
   `skilllib.Library.Show` lookup `/skill:<name>` uses, §4.1) — the library subset of
   the registry the prompt index and the projection read. Produce the exact payload the
   `/skill:<name>` command already writes (`internal/harnessapi/commands.go:1206-1214`):
   `name`, `description` (bounded 1024), `hash` (the library's `CurrentHash` / bundle
   hash), `location` (logical `active/<name>`), `body` (bounded), `allowedTools`.
2. Persist one durable `skill.loaded` event per skill in the fired session, with a
   dedupe key bound to the fire's idempotency key (`trigger:<id>:<idempotencyKey>:skill:
   <name>`), **before** `StartTurn` commits the `user.message` (requestId is already
   `trigger:<id>:<idempotencyKey>`, `triggers.go:1030`). The runner's existing
   `pendingLoadedSkills` (`internal/agent/skills_preload.go:51-114`) projects them into
   the attempt's system prompt as `<loaded_skills>` for the next turn, with
   `MaxLoadedSkillsBytes = 256 KiB` cap and `allowed-tools` enforcement
   (`internal/agent/skill_tools.go`) unchanged. Ordering works because pending pins are
   all `skill.loaded` events newer than the newest committed assistant message; a fresh
   trigger session has none, and a retried/deduped fire writes each pin once.
3. The `user.message` text stays exactly `rt.spec.Prompt` — no rewriting, no skill text
   inside the user message. The prompt is auditable as before; the skill is a separate
   system-prompt section.
4. **Fail closed:** if a declared skill no longer resolves at fire time (removed,
   renamed, active copy broken), the fire is refused with a typed error and a recorded
   audit entry naming the missing skill; no `user.message` is committed and the trigger's
   retry/catch-up record shows the refusal. A cron task never silently runs without its
   declared skill.

The engine gets a small optional seam for the durable pin (an appender like its existing
optional `tasks` / `hooks` / audit seams); it does not gain a second event store.

### 4.3 One registry, two views

| view | resolved from | identity |
| --- | --- | --- |
| prompt index (`<skills>`/`<available_skills>`) | `host.Skills()` | `Skill.Hash` = `ContentHash(raw SKILL.md bytes)` |
| `skills` tool `ls`/`view` | discovery + `skilllib` merge | `skills view` reports `name`/`description`/`path`/`body` (normalized)/`linkedFiles` — no hash (`internal/toolsurface/skills.go:192-198`); the resolved `skills.Skill.Hash` is the registry content hash |
| bash `/skills` projection | same resolved set (raw host bytes; §3.2, §3.3) | `sha256(projected SKILL.md bytes)` == registry `Skill.Hash`; for a library skill `Bundle.Skill.Hash` equals the same raw-byte hash |
| cron task declaration | owner tenant's skill library (subset of the same registry; §4.1) | `skill.loaded.hash` == library record `CurrentHash` (bundle hash) |

The projection builder and the fire pin both call the same resolver function (the fire
pin restricted to the library subset). A test asserts the projected `SKILL.md` bytes
SHA-256 equals the resolved registry entry's `Skill.Hash` (and a library bundle's
`Bundle.Skill.Hash`, computed from the raw bytes — not `skills view` output, which
exposes no hash and returns a normalized body), and the trigger pin's `hash` equals the
library record's `CurrentHash` — one registry, using the two identity vocabularies
Keel already has (content hash vs bundle hash). There is no per-trigger copy of skill
content.

## 5. Acceptance scenarios (what the evidence must show)

Each scenario names the assertion, not an implementation detail.

1. **Cron fire → prompt → bash → conforming output** (the issue's headline scenario):
   - a cron trigger declares `skills: ["<name>"]` and fires;
   - the fired session has `skill.loaded` event(s) for `<name>` with hash H;
   - the attempt's system prompt contains `<loaded_skills><skill name="<name>"
     hash="H">…`, and the attempt's `user.message` text equals the trigger prompt;
   - inside that attempt, bash `cat /skills/<name>/SKILL.md` returns the host raw
     `SKILL.md` bytes whose SHA-256 equals the resolved registry `Skill.Hash`, and
     `echo $KEEL_SKILLS_DIR` is `/skills`;
   - `cat /skills/<name>/<support-file>` reads a bundled reference/template;
   - the produced artifact follows the skill's instruction (the test fixture skill
     requires a template/format only present in its `references/`/`templates/`).
2. **Read-only holds in bash:**
   - `echo x >> /skills/<name>/SKILL.md`, `rm -rf /skills/<name>`, `mkdir /skills/x`,
     `ln -s`, `mv` all fail (non-zero exit, permission error);
   - the host `active/<name>/SKILL.md` bytes and library record hash are unchanged, and
     `skills list --check` reports no `modified` conflict;
   - `/workspace` writes still succeed; the session's `fs.capture` contains no `/skills`
     paths.
3. **Unenabled skill is not visible:**
   - a skill installed only in another tenant is absent from `ls /skills` and from
     `/skills/<name>`;
   - a skill removed from the tenant library (or a never-installed name) is absent on
     the next exec;
   - a skill with `disable-model-invocation: true` is absent from the projection unless
     the run explicitly pins it (`/skill:<name>` or a trigger declaration).
4. **Permission gate:** with `skill.read` denied for the session principal, bash has no
   `/skills` and `KEEL_SKILLS_DIR` is unset (and the prompt index is still whatever the
   host assembly produced; this change does not alter prompt authorization).
5. **Lifecycle:** install a new skill while the process runs → the next `bash run` sees
   `/skills/<name>/`; a background job started before the install keeps its snapshot.
6. **Cron declaration errors:** create/patch with an unknown skill name → 400, nothing
   registered; a trigger whose skill is removed after registration fails its next fire
   with a refusal + audit, no turn committed.
7. **v1 migration (docs + fixture):** skills are migrated as content; a cron task is
   created new with `skills`; `templates.schedules` stays empty.

## 6. v1 migration path

Owner ruling: **do not migrate schedules**. The sibling repository
`jixoai/fde2e-omni-v2` is the source of the pack: `pack/omni/keel.pack` keeps
`"schedules": []` (`fde2e-omni-v2/pack/omni/keel.pack:193`); its `templates.skills` list
(22 bundles) already names the content bundles (`sourceDir`). (Cross-repo path: there
is no `pack/omni` directory in keel itself.) Migration steps for a v1 deployment:

1. **Skills content** → tenant skill registry: install each bundle through the existing
   write path (`POST /v1/settings/skills` / `keel skills install --dir`, or a pack apply
   when `templates.skills` hash coverage lands; on desktop the staged
   `fde2e-omni-v2/pack/omni/templates/skills` directory is a read root via
   `KEEL_SKILLS_ROOTS`). Once installed, the content is immediately available to the
   prompt index and the bash projection.
2. **Cron tasks** → created new (do not read v1 schedules into Keel):
   `POST /v1/triggers` with
   `{id, kind:"cron", schedule, prompt, botId, enabled, skills:[...]}`. Mapping from a
   v1 schedule record (`apps/bff/routes/schedules.mjs`, `BFF_SCHEDULE_STORE`):

   | v1 field | v2 field |
   | --- | --- |
   | `name` / `jobId` | `id` |
   | `schedule` (`Nm`/`Nh` or 5-field cron) | `kind:"interval"` + `schedule:"Nm"` / `kind:"cron"` + 5-field |
   | `prompt` | `prompt` |
   | `profileId` | `botId` |
   | `paused` / `completed` | `enabled:false` |
   | (skill the prompt used) | `skills:[...]` — declared explicitly, not inferred from prompt text |
   | `repeat` | product-owned in v1 BFF; not carried by `TriggerSpec` (out of scope) |

3. **Skill-content hazard:** the v1 skill bodies reference v1-only tools (`cronjob_manage
   {action:'list'|'update'|'pause'}`, `attachment_search`, `note-manager`) that do not
   exist in Keel's tool surface (the 11 builtin tools + plugins;
   `internal/toolsurface/surface.go`). Measured in
   `jixoai/fde2e-omni-v2/pack/omni/templates/skills` @ `e6b72fb`: 9 of the 22 skill roots
   contain at least one of those names (`cronjob_manage` 3 roots, `attachment_search` 8,
   `note-manager` 4). A migrated cron-fired model following such a skill would call a
   missing tool. Migrating content therefore includes rewriting those references to
   Keel's trigger HTTP surface/CLI or providing an equivalent plugin — a
   content/migration task, not a code need of this change.

## 7. Dependencies and conflicts with the bash slice

Observed at fetch time (`origin/main` @ `4c47e8ea`, 127 remote branches enumerated):
there is **no `task/keel-bash-slice1*` branch and no bash PR** on `origin`. Open quarry49
PRs are #392 (`task/keel-376-ci-speed`, CI docs/scripts) and #388
(`task/keel-381-shell-material`, web/design) — neither touches `internal/bashbridge`,
`internal/jobqueue`, `internal/skills`, `internal/skilllib` or `internal/harnessext`.
`keel-bash-modules` slice 1a is merged (#367/#378: `internal/modulecli`,
`cmd/keel/*_cli.go`, `internal/harnessapi/device_sandboxes.go`, `internal/store/sandboxes.go`,
`internal/accessgate`, `internal/access`).

Expected slice 1b file set (from `keel-bash-modules` proposal §7, not yet on origin):
`internal/bashbridge` (injected `keel` command, per-session `SessionOptions`), maybe
`internal/jobqueue` (session creation), `cmd/keel/serve.go` (bridge wiring), and
`internal/modulecli` (closed table gains `skill` only if a CLI is added — this change
does not ask for it).

This change's implementation footprint and overlap:

| surface | this change | slice 1b | conflict mitigation |
| --- | --- | --- | --- |
| `internal/bashbridge/sandbox.go` / `bridge.go` | add the `SessionOptions` provider hook; register the skills provider | adds command-view injection and likely the same hook | **slice 1b owns the hook**; this change lands after and only supplies a provider function; no parallel edit of the same function |
| `internal/jobqueue/manager.go` | none if the bridge hook is config-level | passes session options | design keeps jobqueue untouched by putting the hook on `Bridge.Config` |
| `cmd/keel/serve.go` | one wiring line (provider: skill resolver + `skill.read` gate) | adds bridge commands/`keel` wiring | disjoint lines; rebase after 1b. Note PR #393 also touches `serve.go` (unrelated) |
| `internal/modulecli`, `cmd/keel/*_cli.go` | none | CLI verbs | no overlap |
| `internal/harnessext/triggers.go`, `internal/harnessapi/ext.go` | `TriggerSpec.skills`, validation, fire pin | none | no overlap |
| `internal/skilllib`, `internal/skills` | read-only resolver; no write-semantics change | none | no overlap |
| new `internal/skillprojection` (or similar) | projection builder + tests | none | new package |

Blocking rule: no code for this change lands until slice 1b (or its `SessionOptions`
hook) is on `main`. If slice 1b's seam differs, the provider attaches to whatever seam
it shipped; the contract in §3.4 is the required capability, not a mandate on naming.

## 8. Open decisions (Owner; ≤3)

1. **Projection path.** Recommended: a sibling read-only mount `/skills` +
   `KEEL_SKILLS_DIR=/skills`. Alternative: `.keel/skills` relative to the workdir — this
   requires changing the bridge's mount-overlap rule and cannot be read-only inside the
   writable/captured workspace; not recommended.
2. **Writability.** Recommended: read-only for every projected skill in v1; authoring
   only through `skills manage` (`skill.manage`) and `keel skills`. Alternative: a
   per-skill `writable` opt-in, which needs a versioned write-back path and trust
   semantics (new work + risk of `modified` conflicts); not in v1.
3. **Projected visible set.** Recommended: the prompt-visible set (excludes
   `disable-model-invocation` skills) **plus** skills explicitly pinned by the run
   (`/skill:<name>` or a trigger declaration, over the explicit-pin seam in §3.4).
   Alternative: project every installed tenant skill including `disable-model-invocation`
   ones. (The cron declaration is always authoritative, like `/skill:<name>`.)

## 9. Risks

- **Per-session snapshot cost:** copying the skill bytes into an in-memory FS per exec is
  O(skill bytes) (~1 MB for the 22 omni skills, worst case bounded by the 32 MiB cap).
  Measure in task 2.3; if needed, cache the immutable seed by `(tenant, digest)` while
  still handing each session its own `SnapshotFS`.
- **`SessionOptions` provider ordering:** the provider runs after `workspace.Mount(ctx)`
  so it can read the session identity; if slice 1b calls it elsewhere the identity must
  already be on the context (it is stamped by `bashSessionBackend.Invoke` before the
  plugin manager).
- **Skill text drift:** 9 of the 22 pack skill roots contain references to v1-only tools
  `cronjob_manage` (3 roots), `attachment_search` (8) or `note-manager` (4) — measured in
  `jixoai/fde2e-omni-v2` `pack/omni/templates/skills` @ `e6b72fb`. The projection makes
  those bytes visible to bash, so a migrated cron run will genuinely read instructions
  that name nonexistent tools; the migration task must rewrite them (§6.3).
- **Prompt index host path:** `<location>` stays the host path; a future follow-up may
  add the sandbox path or switch to logical locations, but that is the skills tool's
  semantic surface and is out of scope here.
- **No `task/keel-bash-slice1*` visible:** coordinate with quarry49 before coding; the
  exact slice-1b hook name is unknown, so task 1.1 (contract) is checked only in this
  design, and implementation tasks are all unchecked.
