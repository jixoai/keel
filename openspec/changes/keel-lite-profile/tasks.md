# Tasks: keel-lite-profile

## 1. Deployment config

- [ ] 1.1 Add a typed `keel.toml` v1 schema and strict loader (unknown fields,
      version, path resolution, duplicate ids, backend/profile consistency).
      Cover `[server]`, `[assembly] file`, `[storage]`, `[modules]`,
      `[modules.board]`, `[modules.superagent]` and `[mcp]`. Keep it separate
      from the tenant `config.toml` assembly loader.
- [ ] 1.2 Add `--config`/`KEEL_CONFIG` only for `keel serve`; remove topology
      selection from `--dsn`, `KEEL_DSN`, `--tenant`, `--auth`, `--store`,
      `--config-file`/`KEEL_CONFIG_FILE`, `KEEL_BOARD_*` and
      `KEEL_SUPERAGENT_*` in the serve path (breaking). The assembly path moves
      to `[assembly] file`.
- [ ] 1.3 Support secret references (`*_env`) and fail closed when a referenced
      environment value is missing. No secret values in the file.
- [ ] 1.4 Validate module/plugin gating: disabled modules are not assembled and
      open no storage; enabled but unavailable modules fail startup with a
      typed error; no PostgreSQL fallback; board never inherits core storage.
- [ ] 1.5 Bootstrap/default semantics: `keel serve` fails on a missing file;
      `keel start` writes a minimal SQLite lite `keel.toml` on first run;
      `keel admin`/`keel doctor` read the same deployment file.
- [ ] 1.6 Config/CLI tests: valid sqlite/postgres files, unknown field,
      unsupported version, sqlite+cluster refusal, missing tag/module refusal,
      duplicate id, missing secret, board/superagent missing settings.

## 2. Full lite module graph

- [ ] 2.1 Placement SQLite: tenant schema v10, groups/session_placement/
      admission/promotion/queue_seq and run placement columns; preserve PG
      semantics.
- [ ] 2.2 Identity SQLite: tenant schema v11, accounts/bots/roles/profiles/
      grants/quota/API keys; sessions list joins, owner bot, board dependencies.
- [ ] 2.3 Superagent SQLite: control schema v3 (the 11 `superagent_*` tables,
      including `superagent_board_links`), plus an injected process-local writer
      guard in `superagentstore` (PostgreSQL keeps its advisory lock). No
      cross-process lease claim; no tenant migration for these tables.
- [ ] 2.4 Board lite dependencies: board's own SQLite file/adapter,
      `board_tenant_sync_entries` and `board_tenant_blob_keys` in control
      schema v3, Keel identity/blob wiring, module gating and `sqlite` +
      `keel_board_sqlite` artifact composition.
- [ ] 2.5 All SQLite Store writes routed through the per-file write
      coordinator, including control-file writes. Update the spec carve-out
      only when the inventory is zero.
- [ ] 2.6 Module graph assembly from `keel.toml`: core + identity + placement +
      board + superagent; MCP stays optional and outside the lite acceptance
      claim; explicit disabled modules are absent.

## 3. Lite serve acceptance

- [ ] 3.1 `keel serve --config keel.toml` with SQLite starts without a
      PostgreSQL process; readiness is control-schema-only and does not wait
      for MCP/plugins.
- [ ] 3.2 End-to-end smoke: create a session, append events, identity login,
      board task, superagent domain operation, SSE wake, restart durability,
      cross-tenant isolation.
- [ ] 3.3 Config/module negative tests: disabled board/superagent, enabled but
      uncompiled module, missing SQLite path, second-process/shared-file
      refusal or documented unsupported behavior.
- [ ] 3.4 Record process RSS and document the lite profile limits, including
      the shared control-file write queue for superagent/board sync.
- [ ] 3.5 Kernel-only restart benchmark: control DB open/version check + HTTP
      listen ≤1s with DB/gateway/sidecars staying up.

## 4. Close-out

- [ ] 4.1 Full PG regression and SQLite parity matrix for the lite module set.
- [ ] 4.2 Remove the public PostgreSQL `Pool()/Acquire()` escape hatch; all
      callers use the contract or an explicit capability-gated branch.
- [ ] 4.3 Durable plugin-action contract: every mutating plugin action is a DB
      task with state/lease/idempotency and explicit unknown outcome; external
      services keep only ephemeral state.
- [ ] 4.4 Document the `WITH CHECK` boundary: repository paths fail closed;
      `TenantScoped`/`TenantTransaction` are trusted internal seams, not a
      plugin-facing SQL surface. Add a scope guard before exposing raw SQL to
      untrusted callers.
- [ ] 4.5 Final gates (Linux/macOS/Windows as applicable, tagged builds, binary
      size, OpenSpec strict validation) and archive.
- [ ] 4.6 Cut the Keel release containing the lite profile; do not publish a
      lite claim before the full smoke is green.

## Dependencies and ordering

- 2.1 (tenant v10), 2.2 (tenant v11), 2.3/2.4 (control v3) all edit
  `sqliteadapter/schema.go`; run them serially even though the tenant and
  control ledgers advance independently.
- 2.5 depends on the current all-writes coordinator branch; merge it first.
- 1.x can proceed in parallel with 2.5, but not with a schema branch.
- 3.x depends on 1.1–1.4 and the module implementations it exercises.
- Extracting MCP into its own service is a separate change; this profile must
  not claim it.
