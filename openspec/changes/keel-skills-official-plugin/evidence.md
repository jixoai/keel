# Evidence — keel-skills-official-plugin

Run date: 2026-12-03 (local macOS arm64, Go 1.27.3).

## Changed symbols

- `internal/pluginpkg/builtin/keel.skills.yaml` — builtin manifest.
- `internal/harnessext/skills.go` — `SkillsPluginID`, `SkillsOptions`,
  `NewSkillsPlugin`, four Internal tools.
- `cmd/keel/serve.go` — builtin factory wired to `opts.Skills` (the existing library).
- `internal/skills/support.go` — `ResolveSupportFile`, `ListSupportFiles`,
  `MaxSupportFileBytes`; typed errors for path/size/text.
- `internal/toolsurface/skills.go` — `view` accepts `file`/`filePath`, returns
  `linkedFiles`; `CodeFileTooLarge`, `CodeFileNotText`.
- `internal/toolsurface/toolsurface_test.go`, `internal/skills/support_test.go`,
  `internal/harnessext/skills_test.go`, `internal/harnessext/plugin_builtin_test.go`.

## Gates

```
$ go build ./cmd/keel
BUILD-OK

$ go test ./internal/skills ./internal/toolsurface ./internal/harnessext ./internal/pluginpkg -count=1
ok  github.com/jixoai/keel/internal/skills       0.346s
ok  github.com/jixoai/keel/internal/toolsurface  0.389s
ok  github.com/jixoai/keel/internal/harnessext   7.800s
ok  github.com/jixoai/keel/internal/pluginpkg    0.408s

$ go vet ./cmd/keel ./internal/skills ./internal/toolsurface ./internal/harnessext ./internal/pluginpkg
(clean)

$ openspec validate keel-skills-official-plugin --strict
Change 'keel-skills-official-plugin' is valid
```

`node scripts/plugin-catalog.mjs --check` is green after the coordinated catalog merge
(see the memory evidence; `keel.skills` is a builtin manifest, not a sidecar package).

## Notes

- The four internal tool names are declared names; the model-facing surface remains the
  harness-owned `skills` aggregate tool (`ls`/`view`/`manage`/`sources`).
- `verifypkg` checks installed sidecar packages only; it does not exercise a builtin
  manifest. The builtin manifest is validated by `Manifest()` at boot and by
  `TestBuiltinManifestsDescribeTheirPlugins`.
