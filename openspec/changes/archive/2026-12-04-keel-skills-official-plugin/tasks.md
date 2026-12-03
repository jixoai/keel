# Tasks: keel-skills-official-plugin

## 1. Builtin plugin entity

- [x] 1.1 Add `internal/pluginpkg/builtin/keel.skills.yaml` with id `keel.skills`,
  version `1.0.0`, `kind: in-process`, internal tool names
  `keel.skills.ls/view/manage/sources`, `source.type: builtin`.
- [x] 1.2 Add `internal/harnessext/skills.go` (`SkillsOptions`, `NewSkillsPlugin`,
  `SkillsBackend` adapter) registering the four internal tools; preserve typed
  `not_wired` when the library is absent.
- [x] 1.3 Wire the constructor in `cmd/keel/serve.go`'s builtin map and extend
  `internal/harnessext/plugin_builtin_test.go`.

## 2. Linked-file viewing

- [x] 2.1 Add a support-file resolver in `internal/skills`:
  relative path validation, support-root allowlist, `filepath.Rel` containment,
  symlink resolution, regular-file check, 1 MiB text limit.
- [x] 2.2 Extend `internal/toolsurface/skills.go`:
  `view` accepts `file`/`filePath`; plain view returns `linkedFiles`; errors are
  typed (`invalid_arguments`, `not_found`, `file_too_large`, `file_not_text`).
- [x] 2.3 Tests: happy path for each support root, `..`/absolute/symlink escape,
  missing file, oversized file, binary file, `linkedFiles` shape, existing
  `view`/`ls`/`manage` behavior unchanged.

## 3. Catalog and docs

- [x] 3.1 Update `plugins/keel.plugin-market/catalog.json`: `keel.skills` delivered,
  tools `keel.skills.ls/view/manage/sources`, `dsh.skill` coverage → delivered.
- [x] 3.2 Update `plugins/COVERAGE.md` §A/§E; run
  `node scripts/plugin-catalog.mjs --write` then `--check`.
- [x] 3.3 Document the plugin in `docs/PLUGIN-CATALOG.md`/`docs/PLUGIN-EXTENSIBILITY.md`
  only where the frozen text would otherwise lie; no contract change.

## 4. Verification

- [x] 4.1 `go test ./internal/skills ./internal/toolsurface ./internal/harnessext ./internal/pluginpkg`.
- [x] 4.2 `go run ./plugins/tools/verifypkg` (real manifests + handshake).
- [x] 4.3 `node scripts/plugin-catalog.mjs --check`.
- [x] 4.4 `openspec validate keel-skills-official-plugin --strict`.
- [x] 4.5 Record the exact test output and changed symbols in the PR body.
