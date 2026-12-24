# Proposal: keel-skills-projection

> Issue: `jixoai/keel#390` — **[T1][skills] bash 侧 skills 文件投影（cron 与 skills 正交）**
> (Owner ruling 2026-12-16: skills do not carry cron; cron and skills are orthogonal).
> Baseline: `origin/main` @ `4c47e8ea`. **Design only.** This change adds no production
> code and no behavioral delta claim. Implementation waits for the `keel-bash-modules`
> bash slice (`task/keel-bash-slice1*`, quarry49) to land first.

## Why

The skill library, the model's `skills` tool and the prompt index all work; the shell
does not see skills at all:

- **Host storage already exists and is tenant-scoped** (`internal/skilllib`): the tenant
  library holds immutable content-addressed versions
  (`<SkillsRoot>/<tenant>/.versions/<bundle-hash>/…`), a materialised copy discovery
  reads (`<SkillsRoot>/<tenant>/active/<name>/…`, `SKILL.md` plus `references/`,
  `templates/`, `scripts/`, `assets/`) and an atomic index
  (`<SkillsRoot>/<tenant>/.registry.json`). Discovery additionally walks deployment-wide
  read roots (`KEEL_SKILLS_ROOTS`, project roots) and appends the tenant `active/` root
  (`cmd/keel/serve.go:1081-1097`; `internal/skilllib/library.go:1-30`).
- **The model can read a skill, the shell cannot.** `skills ls|view|manage|sources`
  (`internal/toolsurface/skills.go`) and the prompt index (`internal/host/prompt.go`,
  `skills.FormatForPrompt`) show a skill's **host** path; `/skill:<name>` pins a skill
  body as a system-prompt section via a durable `skill.loaded` event
  (`internal/harnessapi/commands.go:1206-1214`, `internal/agent/skills_preload.go`).
- **The bash tool runs in a virtual gbash shell with no host binaries and no network**
  (`internal/bashbridge/sandbox.go`, `docs/GBASH-CONTRACT.md`). Its session mounts the
  session workspace at `/workspace` (layerfs, writable, captured by `fs.capture`) and
  nothing else. `SessionOptions.ExtraMounts` exists, but only `internal/sandbox/runner.go`
  calls `NewSessionWithOptions`; the model `bash` path goes
  `toolsurface bash → harnessext keel.shell → jobqueue.Manager → m.bridge.NewSession`
  (`internal/jobqueue/manager.go:464,645`) with zero options, so there is **no per-session
  mount seam on the production bash path today**.
- **A cron task cannot declare a skill.** `TriggerSpec` (`internal/harnessext/triggers.go:63-116`)
  has `prompt`, `schedule`, `kind`, `botId` — no skill reference. A fire commits
  `rt.spec.Prompt` as the turn text (`triggers.go:1083-1096`). The v1 schedules are not
  migrated (`jixoai/fde2e-omni-v2` `pack/omni/keel.pack` `templates.schedules: []`); that
  is the orthogonal design, not a gap. The v1 skill bodies still reference v1-only tools
  (`cronjob_manage`, `attachment_search`, `note-manager`), which are a migration hazard
  (see `design.md` §6).

The Owner's requirement: a cron task declares "use skill X"; the prompt gets the skill's
`SKILL.md` as context **and** bash can read the skill's files, both from one registry.

## Goals

1. **One skill registry.** The bash view and the prompt index resolve from the same
   tenant skill set (skill library `active/` + the tenant's configured discovery roots,
   deduplicated first-wins exactly like `skills.Discover`). The cron task declaration
   resolves the **skill-library subset** of that set: deployment-root registry skills are
   projected and prompt-indexed, but are not declarable in `TriggerSpec.skills` (400; see
   `design.md` §4.1/§4.3). No second index, no copy of skill content in a trigger.
2. **Bash sees skills at a fixed, read-only sandbox path** (`/skills/<name>/SKILL.md` +
   support files), with `KEEL_SKILLS_DIR=/skills` in the session env, per-tenant and
   per-exec isolated, updated on the next exec after install/update/remove.
3. **A cron task can declare skills** (`TriggerSpec.skills`); a fire pins them into the
   turn through the existing durable `skill.loaded` path (same body, same hash, same
   `allowed-tools` semantics as `/skill:<name>`), fail-closed when a declared skill is
   missing at fire time.
4. **A documented v1 migration path**: do not migrate schedules; migrate skill content
   and create cron tasks that declare the skills they use.
5. **Acceptance evidence**: cron fire → prompt has the skill body → bash reads the skill
   file → output conforms; a bash write to the read-only projection has no effect; a
   skill not enabled for the tenant/session is not visible.

## What Changes

- New capability `skills-projection` (spec delta): the projection source, sandbox path,
  read-only enforcement, isolation, lifecycle, permission gate, and the deferred CLI rule.
- `trigger-crud` delta: `TriggerSpec.skills` (create/patch/status), validation at
  registration, and fire-time pinning through durable `skill.loaded` events.
- Design contract in `design.md` for the bash session seam: a per-session options provider
  on `bashbridge` (shared with `keel-bash-modules` slice 1b) and a read-only in-memory
  snapshot filesystem (portable to Windows, unlike gbash `HostFS`).

## Non-goals

- No new shell, no host binary, no network in gbash (`docs/GBASH-CONTRACT.md`). Issue
  #621's session-bash host-executable policy is a separate boundary owned by
  `keel-bash-host-exec`: `/skills` read-only snapshot and the `skill.read` gate do not
  claim host-file confidentiality when host executables can read host paths.
- **No writable skill projection from bash in v1.** Skills are immutable, content-addressed
  bundles; `active/` is a copy whose hash must match the recorded version (a drift is a
  `modified` conflict, `skilllib`). Authoring stays on `skills manage` (`skill.manage`) and
  `keel skills install/update`. "Per-skill writable" is explicitly refused, not deferred
  silently.
- No change to the `skills` tool's existing read/write semantics.
- No projection into `sandbox run` (a sandbox is a device view, mounts are declared, and
  a sandbox run does not mount the session workspace; `keel-sandbox` §2).
- No `keel skill` CLI requirement in v1: gbash has no host `keel` binary and no network;
  a CLI needs the injected in-process `keel` command from `keel-bash-modules` slice 1b and
  is therefore an optional follow-up over the same registry. Directory projection is the
  contract that acceptance depends on.
- No migration of v1 schedules (`templates.schedules` stays empty); no new store table
  for skills (they are files); no change to cron semantics themselves.
- No per-tenant override of deployment-wide read roots; no cross-tenant skill sharing.

## Relationship to the bash slice (`keel-bash-modules` / quarry49)

- At fetch time (`origin/main` @ `4c47e8ea`) there is **no `task/keel-bash-slice1*`
  branch or PR on `origin`** (127 branches enumerated; the only open quarry49 PRs are
  #392 CI and #388 shell-nav, neither touching `internal/bashbridge`, `internal/jobqueue`,
  `internal/skills` or `internal/skilllib`). Slice 1a of `keel-bash-modules` is already
  merged (`internal/modulecli`, `cmd/keel/*_cli.go`, #367/#378).
- Slice 1b (proposal §7 of `keel-bash-modules`) will add the injected in-process `keel`
  command to the agent shell and will need a per-session `SessionOptions` seam on the
  `jobqueue → bridge.NewSession` path. This change needs **the same seam** for the skills
  mount. The design proposes one additive provider
  (`bashbridge.Config.SessionOptions func(ctx) (SessionOptions, error)`) and asks slice 1b
  to own it; this change then only registers a providers (mount + env).
- This change never touches `internal/modulecli` and never adds a CLI verb; it does not
  collide with slice 1b's command-table work.
- Work ordering is fixed by #390: design first (this change), code after slice 1b merges.

## Capabilities

### New Capabilities

- `skills-projection`: the read-only bash view of the tenant's skills, the single
  registry, isolation, lifecycle and permission gate.

### Modified Capabilities

- `trigger-crud`: `TriggerSpec.skills`, create/patch validation and status reporting; a
  fire pins declared skills through durable `skill.loaded` events.

## Impact (paths only; no code in this change)

- `openspec/changes/keel-skills-projection/**` (this change).
- Later implementation: `internal/skills` or a new `internal/skillprojection` (build the
  read-only snapshot), `internal/bashbridge` (session-options provider, snapshot mount),
  `internal/jobqueue` (pass the provider through the session), `cmd/keel/serve.go` (wire
  the provider), `internal/harnessext/triggers.go` + `internal/harnessapi/ext.go`
  (`TriggerSpec.skills`, validation, fire pin), `internal/agent/skills_preload.go`
  (unchanged; reuse), `internal/toolsurface/bash.go` (description mentions `/skills`).
