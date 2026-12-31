# Tasks: keel-builtin-skills

> Issue #762. Each task is checked only with evidence in the tree and green gates.

## 1. Embedded built-in manuals

- [x] 1.1 Add `internal/builtinskills` with `//go:embed skills`, `Names()`, `Bundles()`,
      `Skills()`, `Root()` and `SourceBuiltin="builtin"`. The tree materializes once per
      process into a content-addressed temp root, is byte-complete checked and repaired,
      and marks every skill `Source=builtin`.
      Evidence: `internal/builtinskills/builtinskills.go`, `builtinskills_test.go`.
- [x] 1.2 Write the eight self-contained manuals with all six required sections
      (`What it is`, `When to use`, `How to use`, `Boundaries and forbidden`, `Example
      commands`, `On failure`), agentskills-compliant frontmatter and copy-pasteable
      commands: `keel-overview`, `keel-cli`, `keel-settings`, `keel-models`, `keel-skills`,
      `keel-bots-teams`, `keel-access-sandbox`, `keel-board-sessions`.
      Evidence: `internal/builtinskills/skills/*/SKILL.md`,
      `TestBuiltinManualsAreCompleteAndAgentskillsCompliant`.

## 2. Discovery precedence and source attribution

- [x] 2.1 `internal/host`: `DisableBuiltinSkills` policy and `discoverSkills(cfg)` that
      appends unshadowed built-ins after configured roots; same-name configured skills
      override without collision warnings; `New`/`RefreshSkills` share the path; materialize
      failure is a non-fatal warning.
      Evidence: `internal/host/builtin_skills_test.go`.
- [x] 2.2 `internal/skills`: `Skill.Source` and conditional `<source>` in
      `FormatForPrompt`; PI byte parity for skills without a source.
- [x] 2.3 `internal/toolsurface` and `internal/servicehost`: `ls`/`view` carry `source`
      for built-ins (never for ordinary skills); default assembly indexes all built-ins;
      `skills.enabled=false` removes them; refresh preserves them.
      Evidence: `internal/toolsurface/builtin_skills_test.go`,
      `internal/servicehost/builtin_skills_test.go`.
- [x] 2.4 Skill library/API/CLI/web: built-ins listed with `trust=builtin`,
      `source=builtin` and logical path `builtin/<name>`; writes refuse
      `builtin_read_only` (409); tenant override shadows and removal restores; Settings
      page labels `builtin` and hides write actions; `keel skills list` shows builtin trust
      and `keel skills show` prints `source: builtin`.
      Evidence: `internal/skilllib/builtin_skills_test.go`,
      `internal/harnessapi/builtin_skills_test.go`, `cmd/keel/skills.go`.

## 3. OwnerBot default wiring and self-configuration

- [x] 3.1 `cmd/keel/serve.go` loads built-ins into `skilllib.New(Options{Builtins: ...})`;
      the default servicehost assembly exposes all built-ins to `skills ls`/`view` and the
      prompt index; `ownerBotRoleInstruction` directs loading `keel-overview` first and the
      task-specific manuals next, plus self-config via `owner update_bot botId=owner`.
      Evidence: `cmd/keel/serve.go`, `cmd/keel/owner_bot.go`,
      `TestDefaultAssemblyIndexesBuiltinSkills`.
- [x] 3.2 OwnerBot E2E: scripted model calls `skills ls`, `skills view keel-settings`,
      `owner update_bot botId=owner` with a new provider/model/instruction and
      `owner list_bots`, then a second session resolves the new default model and instruction
      with the built-in index still present.
      Evidence: `cmd/keel/owner_bot_builtin_skills_e2e_test.go`
      (`go test ./cmd/keel -run TestOwnerBotUsesBuiltinSkillsAndSelfConfiguresE2E -count=1`).
- [x] 3.3 Lite-serve acceptance: real `runServe` settings wire lists all built-ins
      read-only with body; `keel skills list/show` show builtin; seeded Owner Bot Harness
      has `skills` and `owner` tools and built-in guidance.
      Evidence: `cmd/keel/builtin_skills_lite_e2e_test.go`
      (`go test ./cmd/keel -run TestLiteServeBuiltinSkillsVisibleAndReadOnlyE2E -count=1`).

## 4. Anti-drift truth gates

- [x] 4.1 Route gate: every method/path reference in the manuals resolves against the real
      harnessapi/httpapi/accessgate route tables and pinned board routes; query strings are
      stripped and path parameters supported.
      Evidence: `internal/builtinskills/consistency_test.go`
      (`TestManualRouteReferencesExist`).
- [x] 4.2 Permission-key gate, tool-action gate and owner-action gate: every backticked
      dotted permission token exists in `access.Keys()` (explicit non-key allowlist), and
      every JSON tool/owner action example belongs to the closed action sets.
      Evidence: `internal/builtinskills/consistency_test.go`
      (`TestManualPermissionKeysAreReal`, `TestManualToolActionExamplesMatchClosedSets`,
      `TestManualOwnerActionExamplesUseOnlyClosedOwnerSet`).
- [x] 4.3 CLI grammar gate: extract `keel ...` commands from manuals and validate against
      the real usage text produced by `run()` help for the top-level and every group.
      Evidence: `cmd/keel/builtin_skills_gate_test.go`
      (`go test ./cmd/keel -run TestBuiltinManual -count=1`).

## 5. Final gates and delivery

- [x] 5.1 Focused Go tests green (builtinskills, skills, host, toolsurface, skilllib,
      harnessapi, servicehost, new cmd/keel tests).
- [x] 5.2 `gofmt` changed Go files; `git diff --check` clean.
- [x] 5.3 OpenSpec change validates strictly: `openspec validate keel-builtin-skills --strict`.
- [x] 5.4 Citations re-locked and lock files restored before commit; explicit git add of
      changed paths; commit and PR with `Refs #762`.
