# Proposal: keel-lite-profile

## Why

The storage-dialects change has made the storage layer and the PostgreSQL-only
callers dialect-neutral, but Keel still cannot run as a lightweight SQLite
product. Topology is currently spread across `--dsn`, `--tenant`, `--auth`,
`KEEL_DSN` and other flags/env values; a `--store sqlite` switch would repeat
that mistake and make the deployment contract impossible to validate as one
unit. The owner requires a **config-file-driven** deployment, and the first lite
release must include the entire product surface: core harness, identity, board
and superagent, not a reduced demo.

SQLite is embedded in the Keel process, not a database service. Because the Go
process is the database front-end, it can own the pieces a separate database
would normally provide: in-process session wakeups, per-tenant write
coordination, and a truthful single-process profile. PostgreSQL remains the
multi-process/full-feature backend.

## What Changes

- **BREAKING**: `keel serve` is configured by a versioned `keel.toml`
  deployment file (default `$KEEL_HOME/keel.toml`); the file is the canonical
  source for storage backend/profile, server address, deployment tenant, auth
  mode, enabled modules and static plugins. Topology flags/env values such as
  `--dsn`/`KEEL_DSN`/`--store` are not a second source; secrets remain
  environment references.
- Add a strict, typed TOML deployment schema with an explicit version,
  unknown-field rejection and fail-closed validation. No YAML/JSON/Viper
  implicit merge. The existing tenant `config.toml` (assembly rows/capture
  policy) remains a separate document; it never selects the process topology.
- Define the **full lite profile** selected from `keel.toml`:
  - core harness: sessions, events, checkpoints, files, blobs, runs, SSE
  - kernel SQLite log/leases/run pins/blob refs
  - placement SQLite admission/promotion/queue
  - identity SQLite: accounts, bots, roles, profiles, grants, quota, API keys
  - board plugin with its own SQLite adapter and Keel identity/blob/sync
  - superagent plugin with SQLite domain tables and a process-local writer lease
- Define module gating: a module that is disabled is absent by configuration,
  not silently skipped after a failed boot; a module that is enabled and cannot
  run on the selected profile fails startup with a typed error.
- Define the single-process SQLite profile truthfully: no cross-process leases,
  no database LISTEN/NOTIFY, no multi-process write coordination. MCP stays an
  independent service with its own connection pool.
- Replace the old `keel serve --store sqlite` wording in the storage-dialects
  change with a config-selected lite smoke. There is no `--store` contract.

## Capabilities

### New Capabilities

- `deployment-config`: versioned strict TOML deployment file, validation,
  precedence/secrets and topology selection.
- `lite-profile`: config-selected full SQLite module graph, single-process
  semantics, readiness, module gating and no-PostgreSQL startup.

### Modified Capabilities

None. The storage-dialects change continues to own per-dialect schema and
storage semantics; this change owns deployment/profile assembly and the full
lite acceptance surface.

## Impact

- `cmd/keel` serve/bootstrap flags, config loading, readiness and module graph.
- A new deployment config loader (TOML, typed structs, strict decode) separate
  from `internal/configfile`/`internal/assembly` tenant config.
- SQLite completion work in placement, identity, superagent and board; schema
  versions must be serialized after the current v9.
- CI/release artifacts: `sqlite` + `keel_board_sqlite` build tags must be
  combined for a full lite binary; no silent runtime fallback.
- Compatibility: **none**. Existing topology flags/env values are replaced by
  `keel.toml`; a file that selects an unsupported module/backend combination
  fails at boot.
- Out of scope: multi-process SQLite, SQLite clustering, and moving MCP into
  the primary database.
