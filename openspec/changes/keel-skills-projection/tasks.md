# Tasks: keel-skills-projection

> Design-only change (issue `jixoai/keel#390`, Owner ruling 2026-12-16: cron and skills are
> orthogonal). A task is checked only when its evidence exists in the tree and the gates
> named on it were run. Every implementation task is **blocked on**
> `keel-bash-modules` slice 1b (`task/keel-bash-slice1*`, quarry49) landing — at fetch time
> (`origin/main` @ `4c47e8ea`) no such branch or PR exists on `origin`; this is recorded
> evidence, not a claim that the slice is absent forever.

## 0. Contract freeze (this change)

- [x] 0.1 Freeze the host storage facts (library layout, bundle limits, discovery roots,
      hash identity) from `internal/skilllib`, `internal/skills`, `cmd/keel/serve.go`.
      Evidence: `design.md` §2.
- [x] 0.2 Answer the bash visibility question: directory projection at `/skills` (read-only
      in-memory snapshot) recommended; workdir-relative `.keel/skills` refused by the mount
      overlap rule; CLI deferred to the injected `keel` command.
      Evidence: `design.md` §3.1–§3.5, proposal "Relationship to the bash slice".
- [x] 0.3 Freeze the permission model (read-only for all; `skill.read` gate; no per-skill
      writable in v1), lifecycle (per-exec snapshot, next exec sees installs) and isolation
      (tenant from session identity; one FS per execution).
      Evidence: `design.md` §3.6–§3.8.
- [x] 0.4 Freeze the cron declaration semantics: `TriggerSpec.skills`, validation in
      `prepareRuntime`, durable `skill.loaded` pin at fire, fail-closed on a missing skill,
      same registry for prompt and bash.
      Evidence: `design.md` §4; `specs/trigger-crud/spec.md`.
- [x] 0.5 Write the v1 migration path: no schedule migration, skill content migration,
      new cron tasks with `skills`, v1 `cronjob_manage` content hazard.
      Evidence: `design.md` §6.
- [x] 0.6 Record the dependency/file-collision assessment against `keel-bash-slice1*` and
      the other open PRs.
      Evidence: `design.md` §7, issue #390 comment.
- [x] 0.7 Spec deltas validate strictly.
      Evidence: `openspec validate keel-skills-projection --strict`.

## 1. Prerequisite: bash slice 1b seam (quarry49)

- [ ] 1.1 `keel-bash-modules` slice 1b lands a per-session `SessionOptions` seam on the
      model bash path (`jobqueue → bridge.NewSession`) — the same hook its injected `keel`
      command needs. If it ships a different shape, task 2.1 attaches to that shape; the
      capability in `design.md` §3.4 is required, the name is not.
- [ ] 1.2 Confirm with quarry49 that slice 1b does not add a `skill` verb to
      `internal/modulecli` (this change does not need one).

## 2. Projection (after 1.1)

- [ ] 2.1 Add a per-session `SessionOptions` provider hook on `bashbridge` (or use the hook
      slice 1b shipped), resolved after `workspace.Mount(ctx)` so the session identity is
      readable; provider `ExtraMounts`/`BaseEnv` merge with the existing overlap validation.
      Evidence: `internal/bashbridge` tests: provider runs for `NewSession` (jobqueue path),
      `sandbox run` bridge has no provider, provider error fails the session closed.
- [ ] 2.2 Add the tenant skill resolver + read-only projection builder: resolve the same
      registry as discovery (`host.Skills()`), read the host raw bytes, seed an in-memory
      `gbfs.SeededMemory` FS keyed relative to the mount root (`/<name>/SKILL.md`,
      `/<name>/references/…`; gbash maps the inner FS root to the mount point, see
      `design.md` §3.3) and wrap in `gbfs.Snapshot`; visible set = prompt-visible skills
      plus explicit pins (§3.4 seam); 32 MiB whole-tree cap with skip+log.
      Evidence: unit tests: tree layout, support files, cap, load failure absence, raw
      bytes hash equality with the resolved registry `Skill.Hash`.
- [ ] 2.3 Measure snapshot cost per exec (~1 MB expected for the 22 skills in
      `jixoai/fde2e-omni-v2/pack/omni/templates/skills`); add a `(tenant, digest)` seed
      cache if the per-exec build exceeds the measured budget, keeping one `SnapshotFS`
      per session.
      Evidence: benchmark/test numbers.
- [ ] 2.4 Register the provider in `cmd/keel/serve.go`: tenant from `bashbridge.SessionIdentity`,
      `skill.read` gate through the same authorizer seam as the tool path; mount `/skills`,
      `BaseEnv KEEL_SKILLS_DIR=/skills`.
      Evidence: serve tests: qualified session gets `/skills`; denied `skill.read` gets
      neither mount nor env var; `bash` tool description documents the path.
- [ ] 2.5 Read-only enforcement tests: append/rm/mkdir/ln/mv/chmod all fail with permission
      error; host hash unchanged; library reports no `modified`; `/workspace` writes still
      capture; `fs.capture` contains no `/skills` path.
      Evidence: bashbridge/integration tests + capture assertion.
- [ ] 2.6 Isolation tests: tenant B session never lists tenant A skills; no host path in
      the `ls /skills` tree or `$KEEL_SKILLS_DIR`; sandbox run has no `/skills`.
- [ ] 2.7 Lifecycle tests: install visible next exec; remove absent next exec; a background
      job keeps its start snapshot; in-flight execs unaffected by a concurrent install.
- [ ] 2.8 Visible-set rule: `disable-model-invocation` skills absent unless explicitly
      pinned (`/skill:<name>` or trigger declaration) through the additive explicit-pin
      channel slice 1b owns (`design.md` §3.4); uninstalled/other-tenant skills absent.

## 3. Cron task skill declaration (after 0.4; independent of 1.1)

- [ ] 3.1 `TriggerSpec.Skills []string` (`json:"skills,omitempty"`); validation in
      `prepareRuntime` (trim, dedupe preserving order, blank/unknown/non-library → 400;
      resolve in owner tenant's skill library; tenantless triggers defer to fire).
      `TriggerStatus` reports `skills` when declared (omitted when empty).
      Evidence: engine tests: valid stored, blank 400, unknown 400, non-library 400,
      duplicate normalized, status includes/omits skills.
- [ ] 3.2 `harnessapi/ext.go`: `skills` accepted on create (not an unknown field) and in the
      PATCH mutable field set (replace, not merge); `trigger-crud` conformance tests.
      Evidence: `POST`/`PATCH`/`GET` tests; `trigger-crud` spec cases.
- [ ] 3.3 Fire pin: resolve declared skills from the same registry, write durable
      `skill.loaded` events (same payload shape as the `/skill:<name>` path, dedupe key
      `trigger:<id>:<idempotencyKey>:skill:<name>`) before `StartTurn`; `user.message` text
      unchanged; bounded by `MaxLoadedSkillsBytes`; `allowed-tools` restriction applies.
      Evidence: fire test asserts event order + prompt section + hash equality + retry
      dedupe; engine test for `allowed-tools`.
- [ ] 3.4 Fail closed: a declared skill missing at fire → typed refusal, audit entry naming
      the skill, no `user.message`; `skills` API/engine tests.
- [ ] 3.5 End-to-end acceptance: cron trigger with `skills` → fire → prompt has
      `<loaded_skills>` → bash `cat /skills/<name>/SKILL.md` returns the host raw
      `SKILL.md` bytes whose SHA-256 equals the resolved registry `Skill.Hash` (not
      `skills view` output) → fixture skill's template/reference is used and the produced
      artifact follows it.
      Evidence: E2E test/transcript (no UI change; no screenshot required).

## 4. Optional CLI (deferred; only after slice 1b injects `keel`)

- [ ] 4.1 Decide with the Owner whether `keel skill ls|cat` is wanted at all. If yes, add
      it to the injected `keel` command over the same resolver/projection, gated by
      `skill.read`, with no write verb. Not required by acceptance.

## 5. v1 migration (docs/content, after 2.x + 3.x)

- [ ] 5.1 Document the migration recipe: do not migrate `templates.schedules`; migrate
      skill content through the library; create cron tasks new with `skills`; mapping table
      from `apps/bff/routes/schedules.mjs` fields; `repeat` stays product-owned.
- [ ] 5.2 Rewrite v1 skill-content references to nonexistent tools (`cronjob_manage`,
      `attachment_search`, `note-manager`) or provide equivalent plugins; verify a
      migrated cron run does not call a missing tool.

## 6. Review and archive

- [ ] 6.1 A/B/C review of the implementation slices (project-owned; no Codex).
- [ ] 6.2 Archive this change only after 2.x, 3.x and 5.x have evidence; `templates.schedules`
      remains empty.
