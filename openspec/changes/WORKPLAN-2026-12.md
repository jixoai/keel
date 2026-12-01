# Keel Workplan — 2026-12 (after v0.7.1)

> Program-level plan, not a change. Task truth stays in each change's `tasks.md`.
> Baseline: `v0.7.1` / `main@18ab4cb7`, CI green; `keel-runtime-architecture`
> archived and its main specs synced.

## Residual inventory

| ID | Residual | Where | Disposition |
|---|---|---|---|
| R1 | Namespaced plugin metadata + project file roots | `plugin-product-contracts` (0/17) | Do now; two independent lanes |
| R2 | storage-dialects 3.x reconciliation | `keel-storage-dialects` | Checked 2026-12-01 against runtime-architecture evidence |
| R3 | storage-dialects 4.1-4.4 | same change | Finish: durable plugin actions, SQLite module surface, PG escape-hatch removal, final gates |
| R4 | SQLite plugin inventory/audit persistence | `cmd/keel/serve.go` | P0 prerequisite for R1 lifecycle |
| R5 | Static process plugins in the product graph | `[[plugins]]` still fail-closed | New `keel-plugin-runtime`; defer if no product carrier |
| R6 | `[mcp].token_env` has no consumer | deployment config | Removed in alpha zero-compat (no parsed-but-unused field) |
| R7 | SQLite PG-only surfaces | `docs/SQLITE.md` | Implement or declare permanent 501 per surface |
| R8 | Daemon hardening | isolate-only handoff; Windows child rebind | New `keel-daemon-hardening` |
| R9 | Platform verification | Windows CI has no sqlite tags; Linux smoke absent | Real-machine lite+daemon matrix |
| R10 | Docs/release truth | site v0.6.2; stale RUNBOOK/CLI help | Fix in v0.8 release lane |
| R11 | Release version `(dirty)` | release workflow asset injection | `-buildvcs=false` or build before copying assets |
| R12 | v0.7.0 tag CI red | superseded by v0.7.1 | Do not rewrite a published tag |

Frozen / folded: `keel-ecosystem` (68 open, Owner freeze), `runtime-foundation`
(folded; archived 2026-12-01 with `--skip-specs`).

## Phase 0 — reconcile and govern

1. `keel-storage-dialects`: 3.1/3.2/3.4/3.5/3.6 checked with runtime evidence;
   keep 4.1-4.4 open.
2. Archive `runtime-foundation` with `--skip-specs` (no duplicate spec merge).
3. Keep `keel-ecosystem` frozen; do not reopen without a PI parity audit.
4. Update MAINLINE with this workplan and the v0.7.1 baseline.

Exit: active changes are only real work; no duplicate schema/migration plan.

## Phase 1 — v0.8 core

### Lane A — plugin metadata (`plugin-product-contracts` 1.1-1.6)

`ProductMetadata` on `pluginpkg.Manifest`, YAML->canonical JSON, namespace and
size/depth limits, content hash, install/enable/update/uninstall preservation,
`PluginView.metadata`, both plugin APIs, conformance tests.

### Lane B — project file roots, local adapter (`plugin-product-contracts` 2.1-2.2, 2.4)

`ProjectHandle`/`ScopedRoot`, `[project] product` path origin, local adapter
(traversal/symlink/NUL refusal, 0700, atomic replace, quota, list/stat/remove),
`dataRoot` layout. layerfs/remote may fail closed typed in the first slice.

### Lane C — SQLite plugin inventory (P0 prerequisite)

Persist plugin inventory and lifecycle audit on SQLite; restart keeps
install/enable/disable/uninstall state. Required before metadata and dataRoot
lifecycle claims on SQLite.

### Lane D — MCP token (done)

`[mcp].token_env` and the unused `Secrets.MCPToken` field are removed. MCP auth
stays in `mcp.json` headers/`env:` references; there is no parsed-but-unused
config path. Strict TOML decoding now rejects the old key.

### Lane E — release/docs truth

site downloads/index/release at the current version; remove stale RUNBOOK/CLI
statements; `-buildvcs=false`; automated asset SHA + lite smoke.

Exit: metadata API/hash/lifecycle green; local scoped root green; SQLite
inventory durable; docs match the release.

## Phase 2 — v0.8 close

- `plugin-product-contracts` 2.3/2.5-2.8 and 3.1-3.3.
- `keel-storage-dialects` 4.1-4.4 with an explicit SQLite unsupported matrix.
- Linux and Windows real-machine lite+daemon smoke.
- Release v0.8.0 with SHA/RSS/restart evidence and clean `version`.

## Phase 3 — v0.9 runtime hardening

- `keel-plugin-runtime`: `[[plugins]]` static process plugin assembly, supervisor,
  drain, storage namespace, kernel-restart survival.
- `keel-daemon-hardening`: in-process listener ownership/hot swap, orphan
  adoption, Windows bounded rebind real-machine gate, config reload.
- SQLite parity expansion only after an explicit implement-vs-501 decision.

## Orchestration

| Lane | Files | Rule |
|---|---|---|
| A | `internal/pluginpkg`, `harnessext`, `harnessapi/plugins.go` | parallel |
| B | new project-root package, config, plugin bridge | parallel |
| C | `internal/store`, `sqliteadapter`, `cmd/keel/serve.go` | schema serialized; before A/B lifecycle |
| D | `deploymentconfig`, `cmd/keel/serve.go` | independent |
| E | `site/`, `docs/`, release workflow | independent |

One worktree per change; independent subagent review (no Codex); serialize
SQLite schema edits; `cmd/keel/serve.go` is a hotspot and merges in order.

## Gates

- `openspec validate --all --strict`
- default tests, tagged SQLite suites, race, Windows CI, Linux/Windows real smoke
- metadata round-trip/hash/lifecycle
- scoped-root traversal/symlink/quota/atomic/export
- SQLite plugin inventory restart durability
- release SHA, RSS, daemon idle restart <=1s, clean `version`
