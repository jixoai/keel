# Proposal: keel-skills-official-plugin

## Why

Keel already has the Agent Skills host layer (`internal/skills`), discovery, prompt
index and the `skills` aggregate tool (`ls` / `view` / `manage` / `sources`), but:

1. the official plugin catalog still lists `keel.skills` as **planned** and there is no
   builtin plugin entity, so a deployment cannot enable/disable/inspect the capability
   through the same plugin lifecycle as `keel.tasks` or `keel.spill`;
2. `skills view` returns only the `SKILL.md` body. HarnessAgent's `skill_view(name,
   file_path)` can read `references/`、`templates/`、`scripts/`、`assets/` on demand, which
   is what makes progressive disclosure work for large skills.

Omni v2 migrates 22 real skills with support files; without linked-file viewing the
model cannot follow a skill's references without bash/file tools, and the catalog
overstates what the plugin surface delivers.

## What Changes

- Add `internal/pluginpkg/builtin/keel.skills.yaml` (kind: in-process) and a
  `harnessext.NewSkillsPlugin` descriptor exposing `keel.skills.ls` / `.view` /
  `.manage` / `.sources` internal tools backed by the existing skill library.
- Wire the plugin in `cmd/keel/serve.go` and add it to the builtin plugin tests.
- Extend the model-facing `skills` aggregate tool's `view` action with an optional
  `file` argument:
  - only relative paths inside the skill directory's support roots
    (`references/`, `templates/`, `scripts/`, `assets/`) are accepted;
  - path traversal, absolute paths, symlink escapes and non-regular files are rejected;
  - text files up to 1 MiB are returned with `path`, `bytes` and `content`; larger or
    binary files return a typed error;
  - the plain `view` response also reports `linkedFiles` (the existing support files).
- Update `plugins/keel.plugin-market/catalog.json` and `plugins/COVERAGE.md`:
  `keel.skills` delivered with its published tool names; `dsh.skill` covered.
- Tests: linked-file resolution (happy path, traversal, symlink escape, size limit,
  missing file), aggregate tool action, harnessext plugin registration, builtin
  manifest validation, catalog check.

Non-goals: adding a skill marketplace, remote subscriptions, script execution from the
skill directory, or a second skill parser.

## Capabilities

### New Capabilities

- `skills-plugin`: the builtin plugin entity and linked-file viewing contract.

### Modified Capabilities

- `plugin-system` catalog status only (delivered vs planned); no behavior change to
  plugin loading.

## Impact

- `internal/toolsurface/skills.go`, `internal/skills` (support-file resolver),
  `internal/harnessext/skills.go`, `cmd/keel/serve.go`, builtin manifest.
- `plugins/keel.plugin-market/catalog.json` + `plugins/COVERAGE.md` (+ generated §H).
- No host protocol, event, schema or state change; no new dependency.
- Omni v2 can pin this branch and use linked-file viewing immediately.
