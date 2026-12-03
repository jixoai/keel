# Evidence — keel-memory-official-plugin

Run date: 2026-12-03 (local macOS arm64, Node 26.14.0).

## Package

- `plugins/keel.memory/plugin.yaml` — `keel.memory` 1.0.0, sidecar, tools
  `memory`/`recall`, `permissions.fs: ["plugin-data"]`.
- `plugins/keel.memory/sidecar.mjs` — stdio gateway protocol, two NDJSON journals,
  final-budget batch semantics, exact-entry pinning, mkdir lock.
- `README.md`, `EXTENSIBILITY.md`, `extensibility.json`; tests under `test/`.

## Gates

```
$ node --test plugins/keel.memory/test/*.test.mjs
ℹ tests 62
ℹ pass 62
ℹ fail 0

$ go run ./plugins/tools/verifypkg
OK   plugins/keel.context-memory
OK   plugins/keel.memory
FAIL plugins/keel.oar
  spawn sidecar: gateway: spawn "keel-oar": executable file not found in $PATH
OK   plugins/keel.plugin-market
OK   plugins/keel.web-search
5 package(s) checked, 1 failure(s)

$ node scripts/plugin-catalog.mjs --check
plugin-catalog: OK (104 entries, §A/§B/§C mapped, §H current)

$ openspec validate keel-memory-official-plugin --strict
Change 'keel-memory-official-plugin' is valid
```

`keel.oar` is explicitly marked **DEFERRED** in its own manifest (it needs the
`keel-oar` binary and an agent_backend loader that this build does not ship); the failure
is pre-existing and unrelated to this change. The verifier now accepts every gateway
`SupportedProtocolVersions` revision, which also clears the three older official plugins
that still negotiate `2026-11-07`.

## Manual stdio (excerpt)

`initialize` negotiates `2026-11-29`; `tools/list` returns exactly `memory` + `recall`.
`add` to `user` returns `usage {chars:71, limit:1375, percent:5.2}`; an ambiguous
`patch` returns `isError:true`, `error.code:"old_text_not_found"` and
`current_entries`, with no write. A 20-op concurrent batch and a restart after
`SIGKILL` both preserve the journal contents (62-test suite).
