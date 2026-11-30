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
  mode, enabled modules, board/superagent settings and static plugin entries.
  Topology/module flags and env values such as `--dsn`/`KEEL_DSN`/`--store`/
  `--config-file`/`KEEL_BOARD_*`/`KEEL_SUPERAGENT_*` are not a second source;
  secrets remain environment references. `keel start` bootstraps a SQLite lite
  file on first run; `keel serve` requires one.
- Add a strict, typed TOML deployment schema with an explicit version,
  unknown-field rejection and fail-closed validation. No YAML/JSON/Viper
  implicit merge. The existing tenant `config.toml` (assembly rows/capture
  policy) remains a separate document referenced by `[assembly] file`; it never
  selects the process topology.
- Define the **full lite profile** selected from `keel.toml`:
  - core harness: sessions, events, checkpoints, files, blobs, runs, SSE
  - kernel SQLite log/leases/run pins/blob refs
  - placement SQLite admission/promotion/queue
  - identity SQLite: accounts, bots, roles, profiles, grants, quota, API keys
  - board module with its own SQLite adapter/file and Keel identity/blob/sync
  - superagent module with control-database SQLite tables and a process-local
    writer lease (the existing `superagentstore` contract uses the control DB)
- Define module gating: a module that is disabled is not assembled and opens no
  storage; a module that is enabled and cannot run on the selected profile
  fails startup with a typed error. A pre-existing HTTP route may answer a
  typed disabled response without loading the module.
- Define the single-process SQLite profile truthfully: no cross-process leases,
  no database LISTEN/NOTIFY, no multi-process write coordination. MCP remains
  optional and outside this profile's acceptance claim; extracting it into its
  own service/plugin is a follow-up change.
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
