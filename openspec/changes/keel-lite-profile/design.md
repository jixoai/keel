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
addr = "127.0.0.1:13600"
tenant = "00000000-0000-0000-0000-000000000001"
auth = "required"          # required | local-only | off
web_dir = "/opt/keel/web"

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
board = true
superagent = true

[[plugins]]
id = "keel.board"
path = "/opt/keel/plugins/keel.board"
enabled = true

[[plugins]]
id = "keel.superagent"
path = "/opt/keel/plugins/keel.superagent"
enabled = true

[mcp]
config = "/opt/keel/mcp.json"   # empty disables MCP; MCP remains an external service
```

Validation rules:

- `version` is required and must equal the loader's supported version.
- `storage.backend=sqlite` requires `profile=single`, a control path and a
  tenant directory. `profile=cluster` with SQLite is rejected before opening a
  file.
- `storage.backend=postgres` requires a DSN environment reference; a SQLite
  path plus a PostgreSQL DSN is rejected.
- An enabled module whose code/schema is absent from the build (for example a
  lite binary without `keel_board_sqlite`) fails startup; it is not skipped.
- A disabled module is absent from the graph; its routes/tools are not mounted
  and its plugin is not assembled.
- Unknown fields, duplicate plugin ids, relative paths without a base, and
  unknown auth/module values fail startup.

## 3. Precedence and compatibility

The file is the single source of deployment topology:

```
built-in defaults < keel.toml < secret environment values
```

- `--config <path>` (or `KEEL_CONFIG`) selects only the config file path.
- `--dsn`, `KEEL_DSN`, `--tenant`, `--auth`, `--store` and equivalent topology
  flags are removed from `keel serve`; leaving them as overrides would recreate
  the dual-source problem this change removes.
- Non-topology operational flags may remain (for example log level); they must
  not change storage/module selection.
- A missing file is a startup error unless the command is explicitly a
  development bootstrap that writes a documented minimal file. There is no
  silent default backend.

This is a breaking CLI change and is intentionally not compatibility-shimmed.

## 4. Full lite module graph

`keel.toml` selects a graph, not a bag of flags. The full lite profile is:

```
server/HTTP/SSE
  store (SQLite control + tenant files)
    kernel SQLite (log, leases, run pins, blob refs)
    placement SQLite (groups, admission, promotion, queue)
    identity SQLite (accounts/bots/roles/profiles/grants/quota/API keys)
    board plugin (own SQLite file + Keel identity/blob/sync)
    superagent plugin (tenant SQLite tables + process-local writer lease)
    MCP host (external service/pool; never writes the primary DB)
```

Rules:

- Board keeps its own database file and adapter; board tables never live in
  Keel's control/tenant files and no transaction spans the two files.
- Superagent's writer lease is process-local in the single-process profile. It
  is a durability/ordering guard, not a cross-process lease; SQLite still
  declares `CrossProcessLeases=false`.
- SSE uses the in-process commit bus. PostgreSQL keeps trigger + LISTEN; SQLite
  has no database-level LISTEN.
- MCP is an external service. The lite process may host an MCP client/pool, but
  the pool state is ephemeral and never becomes a second primary store.
- Identity is required for the full lite product: sessions list/relations,
  owner bot, board auth and permissions all depend on accounts/bots/roles.
  Login uses the deployment tenant from `keel.toml`; there is no global
  cross-tenant username lookup.

## 5. Schema and migration order

SQLite schema changes are serialized because every tenant file carries one
adapter-owned migration ledger:

1. current: tenant v9 (kernel run integration)
2. placement: v10 (placement groups/session_placement/run columns/queue)
3. identity: v11 (accounts/bots/roles/profiles/grants/quota/API keys)
4. superagent: v12 (superagent domain tables)
5. board/core sync: v13 (board sync/identity/blob dependencies that live in
   Keel's tenant/control files; the board module keeps its own file/schema)

No two feature branches may edit the tenant/control schema concurrently. Each
migration is append-only, checksum-ledgered and has a vN-1 upgrade test.

## 6. Failure and readiness semantics

- Config validation completes before opening a store or binding a port.
- A selected SQLite profile reports readiness only after the control schema is
  valid; tenant files open lazily. Readiness never waits for MCP/skill/plugin
  discovery.
- An enabled module that fails to assemble is a startup failure with a typed
  error naming the module. A disabled module is never reported ready.
- A missing board/superagent SQLite capability in a tagged artifact is a
  startup error, not a silent PostgreSQL fallback.

## 7. Explicit boundaries

- Single-process only. Two processes on the same SQLite files are unsupported;
  no cross-process wakeups or write coordination is claimed.
- SQLite has no `WITH CHECK`; `TenantScoped` callbacks are trusted Go code and
  must use the scoped tenant id. The ATTACH/DETACH authorizer remains.
- No compatibility layer for the old flag/env topology. Alpha means a config
  migration is a documented breaking change, not a shim.
