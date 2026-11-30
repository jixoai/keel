# Tasks: keel-lite-profile

## 1. Deployment config

- [ ] 1.1 Add a typed `keel.toml` v1 schema and strict loader (unknown fields,
      version, path resolution, duplicate plugin ids, backend/profile
      consistency). Keep it separate from the tenant `config.toml` assembly
      loader.
- [ ] 1.2 Add `--config`/`KEEL_CONFIG` only; remove storage/topology selection
      from `--dsn`, `KEEL_DSN`, `--tenant`, `--auth`, `--store` and their env
      fallbacks in `keel serve` (breaking).
- [ ] 1.3 Support secret references (`*_env`) and fail closed when a referenced
      environment value is missing. No secret values in the file.
- [ ] 1.4 Validate module/plugin gating: disabled modules are not mounted;
      enabled but unavailable modules fail startup with a typed error; no
      PostgreSQL fallback.
- [ ] 1.5 Config/CLI tests: valid sqlite/postgres files, unknown field,
      unsupported version, sqlite+cluster refusal, missing tag/module refusal,
      duplicate plugin id, missing secret.

## 2. Full lite module graph

- [ ] 2.1 Placement SQLite: schema v10, groups/session_placement/admission/
      promotion/queue_seq and runs placement columns; preserve PG semantics.
- [ ] 2.2 Identity SQLite: schema v11, accounts/bots/roles/profiles/grants/
      quota/API keys; sessions list joins, owner bot, board dependencies.
- [ ] 2.3 Superagent SQLite: schema v12, domain tables and process-local writer
      lease; no cross-process lease claim.
- [ ] 2.4 Board lite dependencies: core board sync/identity/blob SQLite paths,
      board's own SQLite file/adapter, module gating and `sqlite` +
      `keel_board_sqlite` artifact composition.
- [ ] 2.5 All SQLite Store writes routed through the per-tenant/control write
      coordinator; update the spec carve-out only when the inventory is zero.
- [ ] 2.6 Module graph assembly from `keel.toml`: core + identity + placement +
      board + superagent; MCP remains an external service; explicit disabled
      modules are absent.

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
- [ ] 3.4 Record process RSS and document the lite profile limits.
- [ ] 3.5 Kernel-only restart benchmark: control DB open/version check + HTTP
      listen ≤1s with DB/gateway/sidecars staying up.

## 4. Close-out

- [ ] 4.1 Full PG regression and SQLite parity matrix for the lite module set.
- [ ] 4.2 Remove the public PostgreSQL `Pool()/Acquire()` escape hatch; all
      callers use the contract or an explicit capability-gated branch.
- [ ] 4.3 Durable plugin-action contract: every mutating plugin action is a DB
      task with state/lease/idempotency and explicit unknown outcome; external
      services keep only ephemeral state.
- [ ] 4.4 Decide and document the remaining `WITH CHECK` enforcement gap and
      the single-process SQLite profile boundary.
- [ ] 4.5 Final gates (Linux/macOS/Windows as applicable, tagged builds, binary
      size, OpenSpec strict validation) and archive.
- [ ] 4.6 Cut the Keel release containing the lite profile; do not publish a
      lite claim before the full smoke is green.

## Dependencies and ordering

- 2.1–2.4 are serialized by tenant schema version (v10, v11, v12, v13); do not
  run their branches concurrently.
- 2.5 depends on the current all-writes coordinator branch; merge it first.
- 1.x can proceed in parallel with 2.5, but not with a schema branch.
- 3.x depends on 1.1–1.4 and the module implementations it exercises.
