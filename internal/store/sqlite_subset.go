package store

// sqliteSubset is the Store surface the SQLite implementation provides. It is
// an interface rather than the concrete backend so the default PostgreSQL
// binary does not link modernc.org/sqlite: sqlite_backend.go and sqlite_open.go
// carry a `sqlite` build tag, and a build without it keeps the PostgreSQL
// artifact at its existing size. A `-tags sqlite` build (the future lite
// artifact) supplies the implementation and the adapter-backed Open.
//
// The method set is exactly the supported subset documented in
// sqlite_backend.go. Store methods dispatch to it only when sqlite is non-nil;
// everything else reaches the failClosedDB and returns ErrUnsupported.

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type sqliteSubset interface {
	migrate(context.Context) error
	checkReady(context.Context) error
	close() error

	createTenantReport(context.Context, uuid.UUID, string) (bool, error)
	getTenant(context.Context, uuid.UUID) (TenantRecord, bool, error)
	tenantExists(context.Context, uuid.UUID) (bool, error)

	createSession(context.Context, uuid.UUID, uuid.UUID) error
	getSessionOwnership(context.Context, uuid.UUID, uuid.UUID) (SessionOwnership, error)

	appendEvent(context.Context, uuid.UUID, uuid.UUID, string, []byte, string) (int64, bool, error)
	loadEvents(context.Context, uuid.UUID, uuid.UUID, int64, int) ([]Event, error)
	latestEventSeq(context.Context, uuid.UUID, uuid.UUID) (int64, error)

	saveCheckpoint(context.Context, uuid.UUID, uuid.UUID, CheckpointRecord) error
	loadCheckpoint(context.Context, uuid.UUID, uuid.UUID) (Checkpoint, bool, error)
	checkpointByRequest(context.Context, uuid.UUID, uuid.UUID, string) (Checkpoint, bool, error)

	upsertTaskCardRow(context.Context, TaskCardRow) error
	getTaskCardRow(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (TaskCardRow, error)
	getTaskCardRowByID(context.Context, uuid.UUID, uuid.UUID) (TaskCardRow, error)
	listTaskCardRows(context.Context, uuid.UUID, *uuid.UUID, *uuid.UUID, string) ([]TaskCardRow, error)
	listTaskCardRowsInCreationOrder(context.Context, uuid.UUID, uuid.UUID, int) ([]TaskCardRow, error)

	createSubmission(context.Context, SubmissionRow) (SubmissionRow, bool, error)
	getSubmissionByRequest(context.Context, uuid.UUID, uuid.UUID, string) (SubmissionRow, error)
	listSubmissions(context.Context, uuid.UUID, uuid.UUID) ([]SubmissionRow, error)

	// Run/queue/lease surface. Tenant-scoped methods resolve exactly one tenant
	// file; claimRun, countPendingRuns and listSupervisorRuns are the explicit
	// operator scans over every initialized tenant file (see sqlite_runs.go).
	enqueueRun(context.Context, uuid.UUID, uuid.UUID) error
	claimRun(context.Context, time.Duration) (Run, error)
	renewLease(context.Context, uuid.UUID, uuid.UUID, time.Duration) error
	finishRunAfter(context.Context, uuid.UUID, uuid.UUID, int64, int64, error, int, int) (string, error)
	getRun(context.Context, uuid.UUID, uuid.UUID) (Run, error)
	requeueRun(context.Context, uuid.UUID, uuid.UUID) (RequeueOutcome, error)
	cancelQueuedRun(context.Context, uuid.UUID, uuid.UUID, string) (bool, string, error)
	parkRun(context.Context, uuid.UUID, uuid.UUID, string) (bool, error)
	countPendingRuns(context.Context) (int64, error)
	listSupervisorRuns(context.Context, int, *SupervisorCursor) ([]SupervisorRun, error)
}
