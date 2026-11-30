# Design: keel-lite-profile

## 1. Configuration format decision

For Keel the canonical deployment format is **TOML parsed into typed Go
structs**:

- TOML has comments, explicit tables and no significant indentation. It maps
  naturally onto the Go structs that already define the runtime options.
- The loader uses `github.com/pelletier/go-toml/v2` (or an equivalent strict
  decoder), disallows unknown fields, validates a required schema version and
  resolves paths before any service is constructed.
- Viper is deliberately not used: its implicit merging, global state and weak
  type coercion make a fail-closed deployment contract hard to prove.
- YAML remains the plugin manifest format (`plugin.yaml`); JSON remains machine
  APIs. JSON is not a human deployment format because it cannot carry comments.
- A `.go` config file is not a runtime format. Go code is the embedding API:
  `keel.Options`/library options stay available to embedders, while a built
  binary reads TOML. If computed configuration is ever needed, CUE/HCL/Starlark
  should be evaluated as a separate feature; none is needed today.
- Secrets never appear in `keel.toml`. A value names an environment variable
  (for example `dsn_env = "KEEL_DSN"`), and `.env.team`/`.env.personal` remain
  the only secret stores.

### Two config files, not one

- `keel.toml` (this change): process/deployment topology — server, storage,
  modules, plugins, external services.
- `config.toml` (existing assembly loader): tenant assembly rows and run
  policy (capture/compaction), with rotation/hash semantics tied to the tenant
  ledger.

They must not be merged. `config.toml` is a tenant-policy document whose
rotation creates ledger anchors; putting process topology into it would make a
tenant policy edit able to change the database backend. `keel.toml` is read
once at process boot (with a bounded reload only if a future change asks for
it).

## 2. `keel.toml` schema (v1)

```toml
version = 1

[server]
addr = "127.0.0.1:13750"
tenant = "00000000-0000-0000-0000-000000000001"
auth = "required"          # required | local-only | off
web_dir = "/opt/keel/web"

[assembly]
file = "/var/lib/keel/config.toml"   # tenant policy; never process topology

[storage]
backend = "sqlite"         # sqlite | postgres
profile = "single"         # single | cluster
sqlite_control = "/var/lib/keel/control.db"
sqlite_tenants = "/var/lib/keel/tenants"
sqlite_busy_timeout = "5s"
# postgres_dsn_env = "KEEL_DSN"

[modules]
identity = true
placement = true

[modules.board]
enabled = true
profile = "single"
sqlite_path = "/var/lib/keel/board.db"
sqlite_busy_timeout = "5s"
file_hosts = ["files.example.com"]
provider_hosts = ["api.github.com"]

[modules.superagent]
enabled = true
source = "github"
github_repo = "jixoai/keel"
github_token_env = "KEEL_SUPERAGENT_GITHUB_TOKEN"
orchestrator_bot = "superagent-orchestrator"
worker_bot = "superagent-worker"
interval = "30s"
slots = 2
human_slots = 1

[mcp]
config = "/opt/keel/mcp.json"   # optional; empty disables MCP
```


Validation rules:

- `version` is required and must equal the loader's supported version.
- `storage.backend=sqlite` requires `profile=single`, a control path and a
  tenant directory. `profile=cluster` with SQLite is rejected before opening a
  file.
- `storage.backend=postgres` requires a DSN environment reference; a SQLite
  path plus a PostgreSQL DSN is rejected.
- `[assembly] file` is optional (a missing file is empty tenant policy); it is
  a document path, never a topology selector.
- An enabled module whose code/schema is absent from the build (for example a
  lite binary without `keel_board_sqlite`) fails startup; it is not skipped.
- A disabled module is not assembled and opens no storage. A pre-existing HTTP
  route may answer a typed disabled response instead of disappearing, but no
  module code/tool/storage is active.
- Board enabled requires its own storage source and the board SQLite
  capability; it never inherits the core storage handle. Superagent enabled
  requires a source, both bot handles, the board module, and control schema v3.
- Unknown fields, duplicate module/plugin ids, relative paths without a base,
  and unknown auth/module values fail startup.

## 3. Precedence and compatibility

The file is the single source of deployment topology:

```
built-in defaults < keel.toml
```

- `--config <path>` (or `KEEL_CONFIG`) selects only the config file path.
  `--config-file`/`KEEL_CONFIG_FILE` no longer selects a second document for
  `keel serve`; the tenant assembly path moves to `[assembly] file`.
- `--dsn`, `KEEL_DSN`, `--tenant`, `--auth`, `--store`, `KEEL_BOARD_*`,
  `KEEL_SUPERAGENT_*` and equivalent topology/module env values are removed
  from `keel serve`; leaving them as overrides would recreate the dual-source
  problem this change removes. Secret values keep environment references
  (`*_env`), which are values, not topology precedence layers.
- Non-topology operational flags may remain (for example log level); they must
  not change storage/module selection.
- `keel serve` fails when the file is absent. `keel start` is the explicit
  bootstrap: on first run it writes a minimal `keel.toml` selecting the SQLite
  lite profile, then starts the server. The default product path is SQLite;
  PostgreSQL is an explicit file selection.
- `keel admin`/`keel doctor` read the same `--config`/`KEEL_CONFIG` file for
  the deployment they inspect. `keel db` remains a local PostgreSQL cluster
  management tool and takes its own DSN; it is not a server topology source.

This is a breaking CLI change and is intentionally not compatibility-shimmed.

## 4. Full lite module graph

`keel.toml` selects a graph, not a bag of flags. The full lite profile is:

```
server/HTTP/SSE
  store (SQLite control + tenant files)
    kernel SQLite (log, leases, run pins, blob refs)
    placement SQLite (groups, admission, promotion, queue)
    identity SQLite (accounts/bots/roles/profiles/grants/quota/API keys)
    board module (own SQLite file + Keel identity/blob/sync)
    superagent module (control-database tables + process-local writer lease)
    MCP host (optional; not part of the lite acceptance)
```

Rules:

- Board keeps its own database file and adapter; board tables never live in
  Keel's control/tenant files and no transaction spans the two files.
- Superagent's domain tables live in the control database, matching
  `superagentstore`'s existing `ControlDB()` contract. In single-process SQLite
  they therefore share the control-file write queue; this is a documented
  throughput boundary, not a cross-tenant transaction.
- Superagent's writer lease is process-local in the single-process profile. The
  lease is injected into `superagentstore` (PostgreSQL keeps its advisory lock;
  SQLite gets a process-local guard), so the adapter does not need to pretend
  the database provides a cross-process lease. `CrossProcessLeases` stays false,
  so no second process may claim the lease.
- SSE uses the in-process commit bus. PostgreSQL keeps trigger + LISTEN; SQLite
  has no database-level LISTEN.
- MCP is optional. Today's MCP host stays in-process for compatibility with the
  current surface, is excluded from the lite acceptance claim, and never
  becomes a second primary store. Extracting MCP into its own service/plugin is
  a follow-up change, not part of this one.
- Identity is required for the full lite product: sessions list/relations,
  owner bot, board auth and permissions all depend on accounts/bots/roles.
  Login uses the deployment tenant from `keel.toml`; there is no global
  cross-tenant username lookup.

## 5. Schema and migration order

SQLite schema changes are serialized because every file carries one
adapter-owned migration ledger:

1. current: tenant v9 (kernel run integration), control v2 (handoff audit)
2. placement: tenant v10 (placement groups/session_placement/run columns/queue)
3. identity: tenant v11 (accounts/bots/roles/profiles/grants/quota/API keys)
4. superagent/board sync: control v3 (the 11 `superagent_*` tables, including
   `superagent_board_links`, plus `board_tenant_sync_entries` and
   `board_tenant_blob_keys`)
5. board module: its own file/schema, owned by `keel-board`; no Keel tenant or
   control migration

The tenant and control ledgers advance independently. No two feature branches
may edit either schema concurrently. Each migration is append-only,
checksum-ledgered and has a vN-1 upgrade test.

## 6. Failure and readiness semantics

- Config validation completes before opening a store or binding a port.
- A selected SQLite profile reports readiness only after the control schema is
  valid; tenant files open lazily. Readiness never waits for MCP/skill/plugin
  discovery.
- An enabled module that fails to assemble is a startup failure with a typed
  error naming the module. A disabled module is never reported ready, opens no
  storage and contributes no routes/tools; an existing HTTP path may answer a
  typed disabled response (today's board `404 board_disabled`) without loading
  the module.
- A missing board/superagent SQLite capability in a tagged artifact is a
  startup error, not a silent PostgreSQL fallback.

## 7. Explicit boundaries

- Single-process only. Two processes on the same SQLite files are unsupported;
  no cross-process wakeups, leases or write coordination is claimed.
- SQLite has no `WITH CHECK`. Repository methods derive the tenant from the
  authenticated scope and carry the predicate; `TenantScoped`/
  `TenantTransaction` are trusted internal Go seams, not a plugin-facing query
  API. A future untrusted/plugin SQL surface must add a per-connection scope
  guard (for example a `temp` scope table plus triggers) before it can claim
  fail-closed tenant writes. The ATTACH/DETACH authorizer remains.
- No compatibility layer for the old flag/env topology. Alpha means a config
  migration is a documented breaking change, not a shim.
