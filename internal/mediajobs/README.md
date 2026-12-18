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
`$KEEL_CAS_DIR/media-jobs`, then the per-user cache directory (with a warning
only when it falls back to a per-user temp path). The root is created/chmodded
0700; job files are 0600.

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
  the idempotency claim but before the job write leaves a dangling claim; it is
  released and reclaimed after the 10-minute stale window instead of burning
  `clientJobId` forever. Reclaim is serialized per client key inside the
  process; a multi-process writer on one root would need an inter-process lock.
- Records are retained: deleting one would reopen the `clientJobId` window.
- The journal stores the caller input needed for restart (bounded by the 1 MiB
  request cap), so it may contain caller-supplied `data:` or presigned URLs.
  The directory is 0700, files are 0600, and the input is never returned by the
  status route or logged. Provider URLs/keys are not stored.
- The recovery ticker currently scans all historical job files every 5s. This is
  a recorded follow-up: move to an incremental `queued/running` index once the
  history grows.
- `claims` keeps one mutex per client key for the process lifetime (bounded by
  distinct keys, not job count). A reference-counted cleanup is a follow-up.
- Session validation is tenant-level (exists + owned by the tenant), not
  caller-to-session: a principal with `media.invoke` can bind a same-tenant
  peer session. Adding a `session.read`/owner-relation check is a follow-up; it
  is intentionally not widened in this change.

## Restart recovery

`queued` and `running` jobs are re-enqueued on `Start`, but only for the
configured `ServingTenant`: a shared journal root may contain other tenants, and
this process must never execute them with its own model/credential
configuration. The worker executes the existing `mediaadapter.VideoTool` with:

- `agentcore.WithToolRunScope(tenant, session)`
- `mediaadapter.WithToolCallID(jobId)`
- `mediaadapter.WithArtifactSession(session)`

`(session, jobId)` is exactly the provider `VideoJobJournal` key, so a restart
polls the journaled task id instead of submitting a second billable task.
Shutdown leaves in-flight jobs `running`; it never fabricates a terminal
failure.

## Session and artifact readability

- A supplied `session` must be a UUID that exists in the job's tenant
  (`SessionExists`); otherwise submit returns 404 `session_not_found`.
- A `sha256:` image/reference input must be owned by that `(tenant, session)`
  (`ValidateReference`); otherwise submit returns 400.
- With no session, the job id is the layerfs owner. Artifacts are read through
  `GET|HEAD /v1/media/jobs/{id}/artifacts/{index|blobId}`, which checks the job's
  tenant and the layerfs owner marker; the session artifact route is not
  promised for such jobs.
