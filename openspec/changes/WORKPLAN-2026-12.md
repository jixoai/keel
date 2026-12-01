# Keel Workplan — 2026-12 (current: after v0.8.0)

> Program-level plan, not a change. Task truth stays in each change's `tasks.md`.
> Baseline: `v0.8.0` / `main@c83a15cc`, Release run `46636179513`, CI green;
> `keel-runtime-architecture`, `runtime-foundation`, `keel-release-slim` and
> `plugin-product-contracts` archived.

## Residual inventory

| ID | Residual | Where | Disposition |
|---|---|---|---|
| R1 | Namespaced plugin metadata + project file roots | `plugin-product-contracts` (17/17) | **Done**, archived 2026-12-01 |
| R2 | storage-dialects 3.x reconciliation | `keel-storage-dialects` | Checked 2026-12-01 against runtime-architecture evidence |
| R3 | storage-dialects 4.1-4.4 | same change | 4.2/4.3 done; 4.4 final gates evidenced by v0.8.0 CI/release; 4.1 moves to R5 |
| R4 | SQLite plugin inventory/audit persistence | `cmd/keel/serve.go` | **Done**: control v4 inventory/audit, lite lifecycle E2E |
| R5 | Static process plugins in the product graph + durable plugin-action tasks | `[[plugins]]` still fail-closed | New `keel-plugin-runtime`; owns storage 4.1 |
| R6 | `[mcp].token_env` has no consumer | deployment config | **Done**: removed in alpha zero-compat |
| R7 | SQLite PG-only surfaces | `docs/SQLITE.md` | Implemented model settings/secrets/MCP OAuth/app contexts; remaining surfaces keep the typed 501 matrix |
| R8 | Daemon hardening | isolate-only handoff; Windows child rebind | New `keel-daemon-hardening` |
| R9 | Platform verification | Windows CI has no sqlite tags; Linux smoke absent | Real-machine lite+daemon matrix |
| R10 | Docs/release truth | site/README/docs | **Done in v0.8.0 lane** (site rewrite pending merge of `feat/docs-080`) |
| R11 | Release version `(dirty)` | release workflow asset injection | Fixed with `-buildvcs=false` in release-slim |
| R12 | v0.7.0 tag CI red | superseded by v0.7.1 | Do not rewrite a published tag |
| R13 | Binary size | v0.7.1 full archive 100 MB, lite 33.6 MB (macOS arm64) | **Done**: v0.8.0 thin `keel` 33.3 MB, `keel-full` 105.0 MB, `keel-lite` 35.3 MB; PG runtime 71.2 MB downloaded on demand |
| R14 | No in-app updater UI / mirror | `keel update` CLI only; NSH `nsh/updater` exists but has no runtime mirror override | **Done**: Go self-update service + custom UI + gh-proxy/custom mirror, shipped in v0.8.0 |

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

### Lane B — project file roots, all adapters (`plugin-product-contracts` 2.1-2.8)

`ProjectHandle`/`ScopedRoot`, `[project] product` path origin, local + layerfs +
remote adapters behind one backend interface, full traversal/symlink/quota/
atomic-replace semantics, `dataRoot` lifecycle, in-process capability and
sidecar path marker, export/import/purge, docs and tests. No typed-unavailable
deferral: if a backend lacks a capability, the adapter declares it and only
plugins requiring that capability are refused.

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

## Phase 2 — v0.8 close (delivered 2026-12-01)

- `plugin-product-contracts` 2.3/2.5-2.8 and 3.1-3.3 — **done**, archived.
- `keel-storage-dialects` 4.2/4.3 done; 4.4 gates evidenced by v0.8.0 CI/release;
  4.1 moves to Phase 3 (no product dispatcher exists yet, so a task table there
  would be an unused claim).
- Linux and Windows real-machine lite+daemon smoke — Windows deferred to Owner's
  real machine; macOS verified; Linux CI builds and tests run.
- Release v0.8.0 with SHA/RSS/restart evidence and clean `version` — **done**,
  tag `v0.8.0` @ `c83a15cc`, Release run `46636179513`.

### Lane F — binary size and thin distribution (parallel)

`release-slim`: compress the embedded web payload, keep lite PostgreSQL-free,
ship split full/lite archives, add a thin full app that downloads a checksummed
PostgreSQL runtime with the same mirror/proxy rules, and record before/after
sizes. macOS first; Windows real-machine later.

### Lane G — updater and mirror (parallel)

`updater`: reusable self-update service, custom Settings UI, GitHub Releases
check/download/install, `gh-proxy` prefix or `{url}` mirror templates, persisted
mirror/manifest config, and an NSH-native adapter where `nsh/updater` is
available. The current Go .app uses the Keel service; NSH's updater cannot
override its origin at runtime, so it cannot be the sole implementation.

OpenSpec change: `openspec/changes/keel-distribution-updater/` (runtime packaging
and app updater; see `b1b52f7c` for the measured slim packaging).

## Phase 3 — v0.9 runtime hardening

- `keel-plugin-runtime`: `[[plugins]]` static process plugin assembly, supervisor,
  drain, storage namespace, kernel-restart survival; owns the durable
  plugin-action task contract moved from `keel-storage-dialects` 4.1
  (state/lease/idempotency/unknown outcome + reclaimer, with a real dispatcher).
  Change created 2026-12-01: `openspec/changes/keel-plugin-runtime/` (0/19).
- `keel-daemon-hardening`: in-process listener ownership/hot swap, orphan
  adoption, Windows bounded rebind real-machine gate, config reload.
- SQLite parity expansion only after an explicit implement-vs-501 decision.

## Decisions already made (no Owner input needed)

- Implement local, layerfs and remote project roots completely; no "local only"
  or typed-unavailable stopping point. A missing capability is declared per
  adapter, not used to skip the adapter.
- Remove `[mcp].token_env` in alpha zero-compatibility instead of keeping a
  parsed-but-unused field.
- The current Go .app remains the update target; add an NSH-native adapter only
  where the native module is available. Do not pretend `nsh/updater` can
  accelerate GitHub through a runtime mirror it does not support.
- Windows compilation stays green; real Windows runtime verification is
  deferred to the Owner's Windows machine.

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
Parallel lanes: projectroot-full, updater, storage-parity, release-slim,
docs-release. Each branch commits independently; integration rebases in the
order projectroot → storage → updater → release → docs.

## Gates

- `openspec validate --all --strict`
- default tests, tagged SQLite suites, race, Windows CI, Linux/Windows real smoke
- metadata round-trip/hash/lifecycle
- scoped-root traversal/symlink/quota/atomic/export
- SQLite plugin inventory restart durability
- release SHA, RSS, daemon idle restart <=1s, clean `version`
