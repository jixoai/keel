# Design: keel-sqlite-parity-hardening

## Decision 1: keep modernc.org/sqlite

`liustack/sqlite v0.4.1` was evaluated on 2026-12-03 as a possible replacement.
It is an embeddable pure-Go driver, but it does not provide the properties Keel
needs:

| Gate | liustack v0.4.1 | Keel requirement | Verdict |
|---|---|---|---|
| Exported authorizer | none | `sqlite-tenant-guard` MUST deny DDL/tenant_meta writes on runtime connections | blocker |
| DSN compatibility | different parameter dialect | existing `_pragma`, `_txlock`, `_time_integer_format` wiring | blocker |
| Error codes | `Code()` semantics differ | `SQLITE_CONSTRAINT_UNIQUE/PRIMARYKEY` must map to `ErrConflict` | blocker |
| Driver-name coexistence | registers `sqlite` | keel-board already links modernc `sqlite`; duplicate registration panics | blocker |
| Concurrency | no true concurrent writes / pub-sub; group commit only autocommit | Keel writes are explicit `BEGIN IMMEDIATE` | no benefit |
| Per-connection memory | not established | 2 MiB page cache, bounded FD count | not demonstrated |
| Windows commit | not established | Windows lite artifact | not demonstrated |
| Go version coupling | not established | pinned Go 1.27.x | not demonstrated |

Result: **no engine replacement**. Only the WAL governance ideas are borrowed:
bound WAL growth, checkpoint on the write side, and stop writing after a sync
failure. The gate is recorded as a spec requirement so a future proposal cannot
skip it.

## Decision 2: WAL governor shape

```
write slot released
        |
        v
MaybeCheckpointWAL()  (non-blocking; one in-flight check per DB)
        |
        v
PRAGMA wal_checkpoint(PASSIVE)  -> busy, log_frames, checkpointed
        |
        +-- bytes = log_frames * page_size; update gauge
        |
        +-- bytes <= limit  -> done
        |
        +-- bytes < retry_at -> done (backoff)
        |
        +-- bytes > limit  -> PRAGMA wal_checkpoint(RESTART), 100ms budget
                                |
                                +-- ok      -> clear backoff
                                +-- busy    -> retry_at = bytes + limit/4
                                +-- error   -> latch (if SQLITE_IOERR)
                                                + retry_at = bytes + limit/4
```

- The check runs on a dedicated one-connection pool, so it never consumes one of
  the tenant's 1–2 main connections.
- `wal_limit = 0` disables the size-triggered path; close still uses TRUNCATE
  because shutdown must leave the smallest possible WAL.
- `RESTART` may block behind readers. The governor uses a 100ms context; the
  write slot is already released, so a slow reader cannot stall writers.
- A reader holding an old snapshot prevents RESTART from resetting the log; the
  WAL can then grow for that reader's lifetime. The governor reports
  `busy`/`timeout` and backs off; the spec deliberately does not promise an
  absolute bound independent of readers.
- On failure the next attempt waits until the WAL grew by another `limit/4`
  beyond the failed size. That is the “增长 1/4 上限” backoff and prevents a
  busy-loop. A measure/RESTART I/O error also feeds `noteSyncFailure` and always
  sets the backoff, so a persistent error cannot retry on every write release.
- Commit ordering is unchanged: the governor never writes rows and never
  reorders commits. It only checkpoints frames that are already durable.

## Decision 3: sync-failure fail-closed

- Detection boundary: `SQLITE_IOERR` (primary result code 10), including its
  extended codes. This is the error family SQLite returns for WAL/main-database
  write or fsync failures. If modernc wraps a platform error without this code,
  the file is not latched; that limitation is documented rather than hidden.
- On detection with `fail_closed_on_sync_error=true` (default), the `*DB` sets a
  latch. Every subsequent call returns a typed error that satisfies both
  `errors.Is(err, ErrSyncFailed)` and `errors.Is(err, storage.ErrTransient)`.
- Tenant files: the store LRU drops the latched handle when its refcount reaches
  zero; the next access runs the normal open/migrate/identity path on a fresh
  handle. Already-reported commits are not rolled back: SQLite only reports a
  commit error when the commit did not succeed.
- Control file: there is no transparent rebuild. All calls fail-closed until the
  process restarts; `sqlite_sync_failures_total` is incremented at detection and
  `keel serve` logs `close sqlite store` on the shutdown path. The metrics
  endpoint may already be down when that log is written, so the log is the
  operator signal for close-time failures.
- `fail_closed_on_sync_error=false` keeps the original error and the metric but
  does not latch. It is an explicit operator escape hatch, never a silent path.

## Decision 4: capability decisions

The matrix lives in code (`internal/store/sqlite_capability_matrix.go`) and is
mirrored in `docs/SQLITE.md`. Each row carries status, reason and review date.
The conformance test walks the matrix and asserts the observable behavior, and a
second test compares the docs table with the code table (surface set, status,
reason and review date) so a row or decision cannot drift. Statuses:

- `implemented`: a supported SQLite path exists; the test runs it.
- `accepted-501`: the surface stays refused; the test asserts the typed
  `ErrUnsupported` (mapped to HTTP 501 by the central handler) or a 501 route
  with the command `not_wired` code.
- `accepted-capability`: there is no request route to refuse; the test asserts
  the named capability bit is false and startup logs the reason
  (`triggers.catchup=false`). The status must never be described as a 501 route.
- `not-applicable`: the concept does not exist in the SQLite profile (for
  example RLS bypass or cross-process leases); the test asserts the capability
  bit is false or the operation is explicitly refused.

## Decision 5: metrics

Use the existing `internal/metrics` registry. Add one fixed set:

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `sqlite_wal_bytes` | gauge | `db_kind` | last measured WAL size in bytes |
| `sqlite_checkpoint_total` | counter | `db_kind`, `result` | checkpoint attempts (`ok|busy|error|timeout`) |
| `sqlite_sync_failures_total` | counter | none | detected sync/I-O failures |

`db_kind` is a closed vocabulary: `control|tenant|board|plugin`. The adapter
derives it from the schema; no tenant id, session id or path is ever a label.
Unknown values are dropped instead of creating unbounded series.

## Rollback order

1. Metrics wiring (no behavior change).
2. Capability matrix + docs (assertions only).
3. Fail-closed latch (config-off restores previous behavior).
4. WAL governor (`wal_limit=0` restores previous periodic behavior; close
   TRUNCATE is the only unconditional change).

No schema migration is involved, so rollback never needs a data rewrite.
