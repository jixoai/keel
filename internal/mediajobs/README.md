# mediajobs

External media job journal and bounded worker for `POST /v1/media/jobs`
(jixoai/keel#487).

## Persistence choice (first version)

The first version uses a tenant-scoped **file journal** instead of a DB table:

```
<root>/<tenant>/<jobId>.json          # job fact
<root>/<tenant>/idem-<sha256>.json    # clientJobId idempotency claim
```

`root` resolves to `$KEEL_HOME/media-jobs`, then
`$KEEL_CAS_DIR/media-jobs`, then `os.TempDir()/keel-media-jobs` with a warning.

Why not a DB table: adding one requires a PostgreSQL `schema.sql` table plus RLS
registration, a SQLite tenant-schema version bump/migration, and two store
implementations (PG + SQLite) with concurrency/tenant tests. The provider's own
`VideoJobJournal` (under the layerfs root) already owns the billable task id and
crash-replay semantics; the external journal only has to persist the public job
fact and idempotency key. A single serve process is the only writer, so the file
journal gives the same restart recovery without a migration.

Trade-offs:

- One serving process per journal. Multi-node deployments sharing a DB would
  need a DB-backed implementation; the API and worker contract do not change.
- Atomic writes use temp file + fsync + rename + directory fsync. A crash after
  the idempotency claim but before the job write leaves a claim with no job;
  that submit fails instead of creating a second billable task.
- Records are retained: deleting one would reopen the `clientJobId` window.

## Restart recovery

`queued` and `running` jobs are re-enqueued on `Start`. The worker executes the
existing `mediaadapter.VideoTool` with:

- `agentcore.WithToolRunScope(tenant, session)`
- `mediaadapter.WithToolCallID(jobId)`
- `mediaadapter.WithArtifactSession(session)`

`(session, jobId)` is exactly the provider `VideoJobJournal` key, so a restart
polls the journaled task id instead of submitting a second billable task.
Shutdown leaves in-flight jobs `running`; it never fabricates a terminal
failure.
