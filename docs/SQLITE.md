# SQLite lite profile

Status: build-tagged core plus tenant-local run-queue/lease slice (`-tags sqlite`).
PostgreSQL remains the default and the only backend wired into `cmd/runtime` and `keel
serve` until tasks 3.3/3.4 port every PostgreSQL-only caller. The commands reject a
SQLite DSN with `store.ErrUnsupported` (kernel gate `Store.RequirePostgres`) instead of
panicking on a nil pool.
`cmd/runtime`, `keel serve` and `keel admin` set `BackendPostgres` explicitly. Library and
test callers may omit `Backend` for a `postgres://` URL; a keyword or bare DSN must set it.

## File layout

SQLite is multi-file by owner decision (2026-11-29):

- **Control DB**: the file named by `Config.DSN` (`sqlite:<path>`). It contains
  `tenants`, the `tenant_databases` routing catalog (`cell`, `database_file`,
  `initialized`), and the `schema_migrations` ledger.
- **Tenant DBs**: one file per tenant/cell under `SQLiteTenantDir` (default
  `<control-db-path>.tenants`, so two control DBs in one directory never share tenant
  files). A tenant file contains `tenant_meta`, `sessions`, `events`, `checkpoints`,
  `checkpoint_requests`, `submissions`, `task_cards`, and `runs`. Every transaction for
  one tenant runs in that file; nothing spans files.

Only the control DB opens at boot. Tenant files open lazily and are kept in a
reference-counted LRU (`SQLiteMaxOpenTenants`, default 16; `SQLiteTenantIdleTimeout`,
default 5m). A busy handle is never evicted; the pool may temporarily exceed the cap
rather than close a file in use. Each tenant file is bounded to 2 connections
(`SQLiteTenantConns`, clamped 1–2) and ~2 MiB page cache per connection
(`PRAGMA cache_size=-2000`). In the suite, six tenant files with cap 1 and 2 connections
added 6 file descriptors over the control-only baseline; page cache is measured by the
adapter pragma test.

Readiness (`Store.CheckReady`) probes only the control DB and its schema version. It
does not open tenant files or wait for MCP/skill/plugin discovery or sidecars.

## Durability and WAL

- `journal_mode=WAL`, `foreign_keys=1`, `BEGIN IMMEDIATE` for write transactions,
  `synchronous=NORMAL` by default (process-restart durability). Use `FULL` for
  power-loss durability. `synchronous=OFF` is refused because it would falsify the
  adapter's `Durable=true` capability.
- `busy_timeout` is bounded; sub-millisecond values round up to 1 ms. A timeout surfaces
  as `ErrTransient`; the event append path retries it a bounded 4 times (PostgreSQL
  parity), other operations return it to the caller.
- Close checkpoints the WAL (`PRAGMA wal_checkpoint(PASSIVE)`) before closing and records
  checkpoint/close failures in `Store.CloseError()`; a busy checkpoint is not silently
  discarded.
- A committed event survives an abrupt process exit (WAL recovery); the test suite
  kills a child process after `AppendEvent` and reopens the files. Power-loss durability
  requires `FULL`.

## Backup and restore

Stop the writer (the `keel` process) before a filesystem-level backup, or use SQLite's
online backup on each file:

```sh
# Per file, while the process is stopped or the file is not being written:
sqlite3 control.db "PRAGMA wal_checkpoint(TRUNCATE);"
sqlite3 control.db ".backup 'backup/control.db'"
for f in control.db.tenants/*.db; do
  sqlite3 "$f" "PRAGMA wal_checkpoint(TRUNCATE);"
  sqlite3 "$f" ".backup 'backup/tenants/$(basename "$f")'"
done
```

Do not copy only the main `.db` file while WAL files may contain committed frames; copy
the control DB and all tenant files as a set. A tenant file is refused if its catalog row
says `initialized=1` but the file is missing, empty, or its `tenant_meta` does not match
the requested tenant. Restoring only some tenant files leaves those tenants failing
closed rather than serving an empty ledger.

## Migrations

Each control and tenant schema carries a distinct `PRAGMA application_id`; opening one as
the other is refused. `schema_migrations` stores the version and SHA-256 checksum of the
embedded migration text. On every open the adapter verifies `user_version`, the
`schema_migrations` row, and the checksum; an edited, missing, newer or foreign schema is
`ErrIncompatibleSchema` before any DDL runs. Migrations run in one `BEGIN IMMEDIATE`
transaction, so concurrent starts agree.

## CI

- Build the lite code with `-tags sqlite`: `go test -tags sqlite ./internal/store/...`,
  `go build -tags sqlite ./...`.
- The default PostgreSQL artifact does not link modernc.org/sqlite; this keeps the
  existing 4 MiB binary-size gate green. The lite artifact needs its own build/release
  lane (Phase 2/3).
- `cmd/runtime` and `cmd/keel` are PostgreSQL-only and fail typed on a SQLite DSN until
  the remaining PG-only callers are ported.

## Runs, queue and leases

Tenant-local run rows live in the tenant file (`runs`). The schema stores
`tenant_id`, `session_id`, `status` (`queued|pending|running|done|failed`), `lease_until`,
`owner`/`owner_epoch`, `attempts`, `cursor_seq`, `pending_input`, `last_error`,
`queue_seq`, and the microsecond timestamps, with the claim, lease, pending-depth,
supervisor-keyset, and queued-FIFO indexes. `maxAttempts` is passed per `FinishRun` call
and is not persisted (PostgreSQL never persists it either).

`EnqueueRun`, `RenewLease`, `FinishRun`/`FinishRunAfter`, `GetRun`, `RequeueRun`,
`CancelQueuedRun`, and `ParkRun` resolve exactly one tenant file. Each claim/lease
transition is one `BEGIN IMMEDIATE` transaction in that file: the authoritative
status/lease re-check and the `attempts+1` update are serialized by SQLite's writer lock,
so there is no `FOR UPDATE SKIP LOCKED` emulation and no unsafe read-then-write. A
takeover after lease expiry reports `Reclaimed`, increments attempts, and fences the old
attempt (`ErrStaleRun`); `FinishRunAfter` keeps PostgreSQL's retryable-failure,
read-through, cursor and attempt-budget semantics.

`ClaimRun`, `CountPendingRuns`, and `ListSupervisorRuns` are global operator readers in
the PostgreSQL API. In the multi-file layout they explicitly scan the control catalog's
initialized tenant files: each file is read on its own and a claim is still one
single-file transaction; no transaction spans files. Global claim fairness merges each
file's oldest candidate by `(updated_at, tenant_id, session_id)`; the supervisor list
merges per-file pages and sorts/truncates, preserving the global top-N and keyset order.
Cost is one file read per initialized tenant per call (a lite-profile limit). A missing
initialized tenant file fails the scan rather than being treated as an empty queue.

The kernel's fenced session-lease authority, placement admission/promotion (including
`queue_seq` assignment and group fairness/slots), the supervisor's event-JSON counters,
blobs/chunks/refs, and durable tasks are still PostgreSQL-only and return
`ErrUnsupported`. Porting the store queue does not make `keel serve --store sqlite`
viable yet.

## Unsupported in this slice

Kernel fenced session leases, placement admission/promotion, supervisor event-JSON
counters, blobs/chunks/refs, durable tasks (`tasks`), task events/projections,
submission status updates, checkpoint pruning, auth/accounts/roles/profiles/bots,
tenant config/quota/listing, model settings, MCP OAuth, plugins/board sync, usage,
external sessions, RLS tenant transactions, and every method not listed in
`internal/store/sqlite_backend.go`. They return `ErrUnsupported`; none runs PostgreSQL SQL
against SQLite. `keel serve --store sqlite` is intentionally absent.

## Attribution

modernc.org/sqlite is BSD-3-Clause; the SQLite engine itself is public domain. License
texts: `third_party/modernc-sqlite-LICENSE` and `third_party/sqlite-PUBLIC-DOMAIN`.
