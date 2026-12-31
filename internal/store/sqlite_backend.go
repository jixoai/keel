// SQLite implementation of the Store subset this slice genuinely supports.
//
// Layout: one control database (tenant registry + tenant-database catalog) and
// one file per tenant. Session, event, checkpoint, task-card and submission
// rows for a tenant all live in that tenant's file, so every supported
// transaction is atomic and never spans files. The control file is opened at
// boot; tenant files are opened lazily through a bounded, reference-counted LRU
// (sqlite_tenant_pool.go). A future cell router can use the catalog's cell
// column; this slice always writes 'default'. Durable plugin tasks will be rows
// in the same tenant file (state/lease/idempotency/unknown-outcome), never a
// shared ephemeral service database; plugin execution itself is not in this
// slice.
//
// The list is deliberately small and every method carries a tenant_id
// predicate in its own SQL. Methods not listed here are not routed to this
// file: the Store's pool is a failClosedDB in SQLite mode, so they return
// ErrUnsupported instead of running PostgreSQL SQL against SQLite.
//
// Supported (all SQLite-specific SQL, INTEGER Unix-microsecond times, TEXT
// UUID/JSON):
//
//	CreateTenant / CreateTenantReport / GetTenant / TenantExists   (control)
//	ListInitializedTenantIDs                                       (control)
//	TenantScoped / CreateSession / GetSessionOwnership             (tenant)
//	SessionFork / RecordSessionFork / ClearSessionFork /           (tenant)
//	EnsureSessionActive / DeleteSessionIfEmpty
//	GetSessionCheckpointPolicy / SetSessionCheckpointPolicy /      (tenant)
//	DeleteSessionCheckpointPolicy
//	AppendEvent / AppendEventDedup / LoadEvents / LatestEventSeq    (tenant)
//	SaveCheckpoint / LoadCheckpoint / CheckpointByRequest           (tenant)
//	UpsertTaskCardRow / GetTaskCardRow / GetTaskCardRowByID         (tenant)
//	ListTaskCardRows / ListTaskCardRowsInCreationOrder              (tenant)
//	ListChildTaskCardRows                                           (tenant)
//	CreateSubmission / GetSubmissionByRequest / ListSubmissions     (tenant)
//	EnqueueRun / GetRun / RenewLease / FinishRun / FinishRunAfter    (tenant)
//	RequeueRun / CancelQueuedRun / ParkRun                          (tenant)
//	ClaimRun / CountPendingRuns / ListSupervisorRuns  (explicit operator
//	                                                   scans over all
//	                                                   initialized tenant
//	                                                   files; one file per
//	                                                   claim transaction)
//	CreateTask / GetTask / SaveTask / ListTasks                     (tenant)
//	InsertTaskEventRow / ListSessionTaskEventRows /                  (tenant)
//	ListSessionTaskAttachmentEventRows / ListTaskEventRows /
//	ReplaceTaskSessionProjection / CountTaskEvents /
//	ApplyTaskProjection / TaskProjectionSeq / TaskLedgerSeq
//	CreateBlob / AppendChunk / CompleteBlob / BlobMetaOf            (tenant)
//	ReadChunkBatch / ReadChunkAt / AddRef / SetBlobExpiry /
//	MarkThumbPending / SetThumbReady / SetThumbFailed
//	AppendByteUsage / SumByteUsage / TenantStoredBytes              (tenant)
//	GetPluginState / PutPluginState / DeletePluginState /           (tenant)
//	ListPluginState / GetPluginConfig / PutPluginConfig /
//	PutPluginDependency / ListPluginDependencies
//	GetFileManifestEntry / ListFileManifestEntries /               (tenant)
//	UpsertFileManifestEntries / DeleteFileManifestEntry /
//	DeleteStaleFileManifestEntries / PutSessionSnapshot /
//	GetSessionSnapshot / GetSessionSnapshotAtOrBefore
//	CreateApprovalProvenance / GetApprovalProvenance /              (tenant)
//	ListApprovalProvenance / SaveApprovalProvenance
//	CreateNotification / GetNotification / ListNotifications /      (tenant)
//	SaveNotification / ClaimNotificationPush
//	GetNotificationAny / ListDueNotifications  (explicit operator scans
//	                                            over all initialized
//	                                            tenant files; no cross-file
//	                                            transaction)
//	ReleaseExpired / CASBlobExists / PendingThumbnails  (explicit operator
//	                                                     scans over all
//	                                                     initialized tenant
//	                                                     files; no cross-file
//	                                                     transaction)
//	Identity/auth/bots/roles/profiles/grants/relations/API keys/auth   (tenant)
//	  sessions/auth events/bootstrap/session ownership; sqlite_identity.go.
//	  Auth-session and bot-key lookups scan the initialized tenant catalog
//	  because the credential is presented before its tenant is known.
//	GetTenantQuota / SetTenantQuota                                (control)
//	Command invocation state machine (sqlite_command_invocations.go) (tenant)
//	  claim/claim-decision/renew/transition/get; the lease is a row deadline
//	  plus the tenant write slot, never a cross-process primitive.
//	Trigger catch-up cursor (sqlite_triggers.go)                    (tenant)
//	Subagent spawn-link projection and session info                  (tenant)
//	  (sqlite_subagent_links.go; the projection columns ride the sessions
//	  row, exactly like PostgreSQL).
//	External-session projection (sqlite_subagent_links.go)          (tenant)
//	Supervisor event-JSON counters (sqlite_supervision.go)          (tenant)
//	  json_extract over the tenant event ledger; no second table.
//	Checkpoint pruning (sqlite_checkpoints.go)                      (tenant)
//	  projections only; the event ledger is never deleted.
//	In-transaction blob references through the Store API (AddRefTx) (tenant)
//	  a tenant SAVEPOINT inside the caller's transaction (blob_refs.go).
//	Placement admission/promotion (internal/placement)              (tenant)
//	  placement.NewSQLiteStore runs its tenant-file SQL over this router.
//	Migrate / ProbeReady                                         (control)
//
// Everything else (board sync, operator-scoped (RLS bypass) transactions,
// PoolForTest, and every method not named above) is ErrUnsupported in SQLite
// mode. Plugin inventory/audit, model settings, tenant secrets, MCP OAuth
// credentials/pending and MCP app contexts have their own SQLite
// implementations (sqlite_plugin_inventory.go, sqlite_model_settings.go,
// sqlite_secrets.go, sqlite_mcp_oauth.go, sqlite_mcp_app_context.go).
// Placement admission/promotion lives in internal/placement and has its own
// tenant-file store over this backend (placement.NewSQLiteStore), so it never
// reaches this fail-closed pool. The kernel's fenced leases, run loadout pin,
// edge run wake and in-append blob references live in internal/kernel;
// its session transaction records refs directly, while
// Store.AddRefTx serves the PostgreSQL-shaped kernel path.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
	"github.com/jixoai/keel/internal/store/storage"
)

type sqliteBackend struct {
	control *sqliteadapter.DB
	tenants *tenantDBPool
	// writer is the per-tenant FIFO in front of SQLite's writer lock
	// (sqlite_write_coordinator.go). Every tenant write path takes its tenant's
	// slot before the first statement; reads never do.
	writer *tenantWriteCoordinator
	// controlWriter is the single FIFO for the control database file. Tenant
	// creation, first-open catalog updates, control migrations and
	// Store.ControlDB() writes queue here; no tenant queue is involved.
	controlWriter *controlWriteCoordinator
	// oauthLocks is the in-process MCP OAuth refresh lock set (one process is
	// the supported SQLite profile; no cross-process claim).
	oauthLocks *keyedLockSet
	// cdcActive counts live cdc/queue session-event watchers (cdc_watch.go).
	cdcActive atomic.Int32
	// identityCDCActive counts live identity cdc/queue watchers
	// (tenant_watch.go). It is a test/evidence seam.
	identityCDCActive atomic.Int32
	// beforeCDCLast is the test/evidence seam for the cdc watcher's startup
	// window: it runs after cdc.Watch and before queue.Last, so a test can
	// commit a write that the new watcher's baseline cannot see. Production
	// leaves it nil.
	beforeCDCLast func()
	// beforeIdentityCDCLast is the same startup seam for the identity watcher.
	beforeIdentityCDCLast func()
	// beforeCDCRecoveryRetry is the test/evidence seam for the recovery path:
	// it runs after a terminal queue.Follow error closed the CDC handle and
	// before the bounded backoff retries. A test cancels the watcher inside
	// this window to prove the deferred cleanup still drops the triggers with
	// currentDB nil (review P1). Production leaves it nil.
	beforeCDCRecoveryRetry func()
	// beforeBaseline is the test/evidence seam for the probe's startup window:
	// it runs after the probe connection is open and before the baseline
	// PRAGMA, so a test can commit a write the probe cannot observe. Production
	// leaves it nil.
	beforeBaseline func()
	// accessModeAuditFail is the access-mode transition audit seam: when set
	// and it returns an error, the audit insert inside the tenant transaction
	// fails and the whole mode change rolls back. Production leaves it nil.
	accessModeAuditFail func() error
	closeOnce           sync.Once
	closeErr            error
}

var _ sqliteSubset = (*sqliteBackend)(nil)

// migrate applies the control schema with the control file's write slot held,
// so it serializes with tenant creation and other control writes. The adapter's
// own Migrate, run while the control file is being opened, precedes the
// coordinator (there is no backend yet); this entry point covers later calls.
func (b *sqliteBackend) migrate(ctx context.Context) error {
	return b.withControlWrite(ctx, func(storage.DB) error { return b.control.Migrate(ctx) })
}

// controlDB returns the coordinated control-file handle. The handoff audit is a
// control-level table set, so its registry gets this handle and never a tenant
// file; its Exec/Begin calls take the control-file slot.
func (b *sqliteBackend) controlDB() storage.DB { return coordinatedControlDB{backend: b} }

// probeReady probes only the control database. Readiness is the kernel-only
// target: control open + schema version + HTTP listen; it must not wait for
// tenant files, MCP/skill/plugin discovery or sidecars.
//
// It reports the state/duration report too: the control database's ping, schema
// version and table contract mapped onto the same ReadyState vocabulary the
// PostgreSQL probe reports.
func (b *sqliteBackend) probeReady(ctx context.Context) ReadyReport {
	report := b.control.ProbeReady(ctx)
	state := ReadyOK
	switch report.State {
	case sqliteadapter.ReadyPing:
		state = ReadyPing
	case sqliteadapter.ReadySchema:
		state = ReadySchema
	case sqliteadapter.ReadyMigration:
		state = ReadyMigration
	}
	measured := make([]ReadyStep, 0, len(report.Measured))
	for _, step := range report.Measured {
		switch ReadyStep(step) {
		case ReadyStepPing, ReadyStepSchema, ReadyStepMigration, ReadyStepTotal:
			measured = append(measured, ReadyStep(step))
		}
	}
	return ReadyReport{
		State: state,
		Durations: ReadyDurations{
			Ping:      report.Ping,
			Schema:    report.Schema,
			Migration: report.Migration,
			Total:     report.Total,
		},
		Measured: measured,
		Err:      report.Err,
	}
}

func (b *sqliteBackend) close() error {
	b.closeOnce.Do(func() {
		b.writer.close()
		b.controlWriter.close()
		b.tenants.close()
		errs := b.tenants.closeErrors()
		if err := b.control.CloseWithCheckpoint(); err != nil {
			errs = append(errs, err)
		}
		b.closeErr = errors.Join(errs...)
	})
	return b.closeErr
}

// openTenantFiles is the test/evidence seam for the LRU bound.
func (b *sqliteBackend) openTenantFiles() int { return b.tenants.openCount() }

func microsNow() int64 { return time.Now().UnixMicro() }

func microTime(micros int64) time.Time { return time.UnixMicro(micros).UTC() }

func tenantFileName(tenantID uuid.UUID) string { return tenantID.String() + ".db" }

// tenantDB resolves one tenant's file. Every tenant-scoped method goes through
// here; no method mixes a control read with a tenant write in one transaction.
func (b *sqliteBackend) tenantDB(ctx context.Context, tenantID uuid.UUID) (*sqliteadapter.DB, func(), error) {
	if tenantID == uuid.Nil {
		return nil, nil, fmt.Errorf("store: SQLite tenant scope requires a tenant id: %w", ErrNoTenant)
	}
	return b.tenants.acquire(ctx, tenantID)
}

// tenantScoped runs fn inside one BEGIN IMMEDIATE transaction on exactly one
// tenant file. BeginTenant verifies the file's immutable tenant_meta on that
// transaction; every tenant-owned table has triggers comparing the row tenant
// to main.tenant_meta, so callback SQL cannot write another tenant's row even
// though the callback is raw SQL. The runtime connection's authorizer denies
// main-schema DDL and tenant_meta writes, so the callback cannot replace the
// authority either. The file remains another boundary (ATTACH/DETACH are
// denied), and the caller still writes its own tenant_id predicate, exactly as
// on PostgreSQL.
//
// The caller first takes the tenant's FIFO write slot (sqlite_write_coordinator.go)
// so concurrent writers queue in Go with context cancellation instead of
// waiting inside SQLite's busy handler. The slot is released when this
// function returns.
//
// The deferred Rollback runs after Commit returns too, where it is a no-op, and
// during a panic unwind; it is never recovered here, so a panicking fn keeps
// panicking and still releases the file transaction, the pool reference and the
// write slot. Inside fn the caller must use the transaction handle: calling a
// store write method for the same tenant would queue behind this transaction's
// slot (and still would not see its uncommitted writes).
func (b *sqliteBackend) tenantScoped(ctx context.Context, tenantID uuid.UUID, fn func(TenantTx) error) error {
	db, release, err := b.tenantWrite(ctx, tenantID)
	if err != nil {
		return err
	}
	defer release()
	tx, err := db.BeginTenant(ctx, tenantID.String())
	if err != nil {
		return fmt.Errorf("store: begin tenant tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(TenantTx{Tx: tx, TenantID: tenantID}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("store: commit tenant tx: %w", err)
	}
	return nil
}

// beginTenantTransaction is the multi-call form of tenantScoped: the caller
// owns Commit/Rollback and must Close the handle when done. It takes the
// tenant's combined handle+slot release before resolving/opening the file and
// hands it to the handle; a failure before Begin releases it immediately. The
// file is resolved (and initialized on first use) before Begin, so an unknown
// tenant fails closed without a transaction.
func (b *sqliteBackend) beginTenantTransaction(ctx context.Context, tenantID uuid.UUID) (*TenantTransaction, error) {
	if tenantID == uuid.Nil {
		return nil, ErrNoTenantScope
	}
	db, release, err := b.tenantWrite(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	tx, err := db.BeginTenant(ctx, tenantID.String())
	if err != nil {
		release()
		return nil, fmt.Errorf("store: begin tenant transaction: %w", err)
	}
	return newTenantTransaction(tx, tenantID, release), nil
}

// tenantRead runs fn on the tenant file without a transaction or the SQLite
// writer lock. The callback only sees the read surface; the reference is
// released when fn returns.
func (b *sqliteBackend) tenantRead(ctx context.Context, tenantID uuid.UUID, fn func(TenantQuerier) error) error {
	if tenantID == uuid.Nil {
		return ErrNoTenantScope
	}
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return err
	}
	defer release()
	return fn(db)
}

// --- tenants (control database) -------------------------------------------

func (b *sqliteBackend) createTenantReport(ctx context.Context, tenantID uuid.UUID, name string) (bool, error) {
	now := microsNow()
	var created bool
	err := b.withControlWriteTx(ctx, func(tx storage.Tx) error {
		tag, err := tx.Exec(ctx,
			`INSERT INTO tenants (tenant_id, name, quota_streams, quota_bytes_per_sec, quota_storage_bytes, created_at)
			 VALUES (?1, ?2, 20, 0, 0, ?3)
			 ON CONFLICT (tenant_id) DO NOTHING`,
			tenantID.String(), name, now)
		if err != nil {
			return fmt.Errorf("store: create tenant: %w", err)
		}
		// Repair/initialize the routing catalog in the same control transaction.
		// A pre-existing tenant whose catalog row is missing becomes routable; a
		// catalog row that names another cell/file is preserved.
		if _, err := tx.Exec(ctx,
			`INSERT INTO tenant_databases (tenant_id, cell, database_file, created_at)
			 VALUES (?1, 'default', ?2, ?3)
			 ON CONFLICT (tenant_id) DO NOTHING`,
			tenantID.String(), tenantFileName(tenantID), now); err != nil {
			return fmt.Errorf("store: create tenant catalog: %w", err)
		}
		created = tag.RowsAffected() == 1
		return nil
	})
	if err != nil {
		return false, err
	}
	return created, nil
}

func (b *sqliteBackend) getTenant(ctx context.Context, tenantID uuid.UUID) (TenantRecord, bool, error) {
	var (
		rawID     string
		name      string
		streams   int64
		bytesPerS int64
		storageB  int64
		createdAt int64
	)
	err := b.control.QueryRow(ctx,
		`SELECT tenant_id, name, quota_streams, quota_bytes_per_sec, quota_storage_bytes, created_at
		 FROM tenants WHERE tenant_id = ?1`, tenantID.String()).
		Scan(&rawID, &name, &streams, &bytesPerS, &storageB, &createdAt)
	if errors.Is(err, ErrNotFound) {
		return TenantRecord{}, false, nil
	}
	if err != nil {
		return TenantRecord{}, false, fmt.Errorf("store: get tenant: %w", err)
	}
	parsed, err := uuid.Parse(rawID)
	if err != nil {
		return TenantRecord{}, false, fmt.Errorf("store: get tenant: %w", err)
	}
	return TenantRecord{
		TenantID: parsed,
		Name:     name,
		Quota: TenantQuota{
			TenantID:     parsed,
			Streams:      int(streams),
			BytesPerSec:  bytesPerS,
			StorageBytes: storageB,
		},
		CreatedAt: microTime(createdAt),
	}, true, nil
}

func (b *sqliteBackend) listTenants(ctx context.Context) ([]TenantRecord, error) {
	rows, err := b.control.Query(ctx,
		`SELECT tenant_id, name, quota_streams, quota_bytes_per_sec, quota_storage_bytes, created_at
		 FROM tenants ORDER BY created_at, tenant_id`)
	if err != nil {
		return nil, fmt.Errorf("store: list tenants: %w", err)
	}
	defer rows.Close()
	out := make([]TenantRecord, 0, 16)
	for rows.Next() {
		var (
			rawID     string
			name      string
			streams   int64
			bytesPerS int64
			storageB  int64
			createdAt int64
		)
		if err := rows.Scan(&rawID, &name, &streams, &bytesPerS, &storageB, &createdAt); err != nil {
			return nil, fmt.Errorf("store: scan tenant: %w", err)
		}
		parsed, err := uuid.Parse(rawID)
		if err != nil {
			return nil, fmt.Errorf("store: scan tenant: %w", err)
		}
		out = append(out, TenantRecord{
			TenantID: parsed,
			Name:     name,
			Quota: TenantQuota{
				TenantID:     parsed,
				Streams:      int(streams),
				BytesPerSec:  bytesPerS,
				StorageBytes: storageB,
			},
			CreatedAt: microTime(createdAt),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list tenants: %w", err)
	}
	return out, nil
}

func (b *sqliteBackend) tenantExists(ctx context.Context, tenantID uuid.UUID) (bool, error) {
	var exists int64
	if err := b.control.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM tenants WHERE tenant_id = ?1)`, tenantID.String()).Scan(&exists); err != nil {
		return false, fmt.Errorf("store: tenant exists: %w", err)
	}
	return exists != 0, nil
}

// --- sessions (tenant database) -------------------------------------------

func (b *sqliteBackend) createSession(ctx context.Context, tenantID, sessionID uuid.UUID) error {
	now := microsNow()
	return b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		if _, err := db.Exec(ctx,
			`INSERT INTO sessions (tenant_id, session_id, next_seq, state, created_at, updated_at)
			 VALUES (?1, ?2, 1, 'active', ?3, ?3)
			 ON CONFLICT (tenant_id, session_id) DO NOTHING`,
			tenantID.String(), sessionID.String(), now); err != nil {
			return fmt.Errorf("store: create session: %w", err)
		}
		return nil
	})
}

func (b *sqliteBackend) getSessionOwnership(ctx context.Context, tenantID, sessionID uuid.UUID) (SessionOwnership, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if errors.Is(err, ErrNoTenant) {
		return SessionOwnership{}, identityWriteError("get session ownership", ErrNotFound)
	}
	if err != nil {
		return SessionOwnership{}, identityWriteError("get session ownership", err)
	}
	defer release()
	var (
		rawTenant, rawSession           string
		botID, account, createdBy, team sql.NullString
	)
	err = db.QueryRow(ctx,
		`SELECT tenant_id, session_id, bot_id, account_id, created_by_account_id, team_bot_id
		 FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantID.String(), sessionID.String()).
		Scan(&rawTenant, &rawSession, &botID, &account, &createdBy, &team)
	if errors.Is(err, ErrNotFound) {
		return SessionOwnership{}, identityWriteError("get session ownership", err)
	}
	if err != nil {
		return SessionOwnership{}, identityWriteError("get session ownership", err)
	}
	ownership := SessionOwnership{}
	if ownership.TenantID, err = uuid.Parse(rawTenant); err != nil {
		return SessionOwnership{}, identityWriteError("get session ownership", err)
	}
	if ownership.SessionID, err = uuid.Parse(rawSession); err != nil {
		return SessionOwnership{}, identityWriteError("get session ownership", err)
	}
	if botID.Valid {
		ownership.BotID = botID.String
	}
	if account.Valid && account.String != "" {
		parsed, err := uuid.Parse(account.String)
		if err != nil {
			return SessionOwnership{}, identityWriteError("get session ownership", err)
		}
		ownership.AccountID = parsed
	}
	if createdBy.Valid && createdBy.String != "" {
		parsed, err := uuid.Parse(createdBy.String)
		if err != nil {
			return SessionOwnership{}, identityWriteError("get session ownership", err)
		}
		ownership.CreatedByAccountID = parsed
	}
	if team.Valid {
		ownership.TeamBotID = team.String
	}
	return ownership, nil
}

// --- events (tenant database) ---------------------------------------------

// appendEvent allocates the next sequence and inserts the event in one
// BEGIN IMMEDIATE transaction. The session row read is the serialization point
// inside the transaction; SQLite's writer lock is the cross-process one. The
// caller takes the tenant's FIFO write slot first, so concurrent appends queue
// in Go rather than in SQLite's busy handler. A dedupe hit returns the existing
// sequence without consuming a new one.
func (b *sqliteBackend) appendEvent(ctx context.Context, tenantID, sessionID uuid.UUID, kind string, payload []byte, dedupeKey string) (int64, bool, error) {
	var (
		seq      int64
		inserted bool
	)
	err := b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tx, err := db.Begin(ctx)
		if err != nil {
			return fmt.Errorf("store: begin: %w", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()

		var next int64
		err = tx.QueryRow(ctx,
			`SELECT next_seq FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String()).Scan(&next)
		if errors.Is(err, ErrNotFound) {
			return ErrNoSession
		}
		if err != nil {
			return fmt.Errorf("store: lock session: %w", err)
		}
		if dedupeKey != "" {
			var existing int64
			err := tx.QueryRow(ctx,
				`SELECT seq FROM events WHERE tenant_id = ?1 AND session_id = ?2 AND dedupe_key = ?3`,
				tenantID.String(), sessionID.String(), dedupeKey).Scan(&existing)
			if err == nil {
				if err := tx.Commit(ctx); err != nil {
					return fmt.Errorf("store: commit dedupe hit: %w", err)
				}
				seq, inserted = existing, false
				return nil
			}
			if !errors.Is(err, ErrNotFound) {
				return fmt.Errorf("store: dedupe lookup: %w", err)
			}
		}
		now := microsNow()
		if _, err := tx.Exec(ctx,
			`UPDATE sessions SET next_seq = next_seq + 1, updated_at = ?3
			 WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String(), now); err != nil {
			return fmt.Errorf("store: allocate seq: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO events (tenant_id, session_id, seq, kind, payload, dedupe_key, created_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, NULLIF(?6, ''), ?7)`,
			tenantID.String(), sessionID.String(), next, kind, string(payload), dedupeKey, now); err != nil {
			return fmt.Errorf("store: insert event: %w", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("store: commit event: %w", err)
		}
		seq, inserted = next, true
		return nil
	})
	if err != nil {
		return 0, false, err
	}
	return seq, inserted, nil
}

func (b *sqliteBackend) loadEvents(ctx context.Context, tenantID, sessionID uuid.UUID, afterSeq int64, limit int) ([]Event, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer release()
	rows, err := db.Query(ctx,
		`SELECT seq, kind, payload FROM events
		 WHERE tenant_id = ?1 AND session_id = ?2 AND seq > ?3
		 ORDER BY seq LIMIT ?4`,
		tenantID.String(), sessionID.String(), afterSeq, limit)
	if err != nil {
		return nil, fmt.Errorf("store: load events: %w", err)
	}
	defer rows.Close()
	out := make([]Event, 0, limit)
	for rows.Next() {
		var ev Event
		var payload []byte
		if err := rows.Scan(&ev.Seq, &ev.Kind, &payload); err != nil {
			return nil, fmt.Errorf("store: scan event: %w", err)
		}
		ev.Payload = payload
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (b *sqliteBackend) latestEventSeq(ctx context.Context, tenantID, sessionID uuid.UUID) (int64, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	defer release()
	var seq int64
	if err := db.QueryRow(ctx,
		`SELECT COALESCE(MAX(seq), 0) FROM events
		 WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantID.String(), sessionID.String()).Scan(&seq); err != nil {
		return 0, fmt.Errorf("store: latest event seq: %w", err)
	}
	return seq, nil
}

// --- checkpoints (tenant database) ----------------------------------------

func (b *sqliteBackend) saveCheckpoint(ctx context.Context, tenantID, sessionID uuid.UUID, rec CheckpointRecord) error {
	summaryHash := rec.SummaryHash
	if summaryHash == "" {
		summaryHash = checkpointSummaryHash(rec.Summary)
	}
	now := microsNow()
	return b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		if _, err := tx.Exec(ctx,
			`INSERT INTO checkpoints (tenant_id, session_id, upto_seq, kept_from_seq, summary,
			                          tokens_before, tokens_after, policy_version, summary_hash, request_id, created_at)
			 VALUES (?1, ?2, ?3, NULLIF(?4, 0), ?5, ?6, ?7, ?8, ?9, NULLIF(?10, ''), ?11)
			 ON CONFLICT (tenant_id, session_id, upto_seq) DO UPDATE SET
			     summary = excluded.summary,
			     summary_hash = excluded.summary_hash,
			     kept_from_seq = COALESCE(excluded.kept_from_seq, checkpoints.kept_from_seq),
			     tokens_before = CASE WHEN excluded.tokens_before <> 0 OR checkpoints.tokens_before = 0
			                          THEN excluded.tokens_before ELSE checkpoints.tokens_before END,
			     tokens_after = CASE WHEN excluded.tokens_after <> 0 OR checkpoints.tokens_after = 0
			                         THEN excluded.tokens_after ELSE checkpoints.tokens_after END,
			     policy_version = CASE WHEN excluded.policy_version <> '' THEN excluded.policy_version
			                           ELSE checkpoints.policy_version END,
			     request_id = COALESCE(excluded.request_id, checkpoints.request_id)`,
			tenantID.String(), sessionID.String(), rec.UptoSeq, rec.KeptFromSeq, rec.Summary,
			rec.TokensBefore, rec.TokensAfter, rec.PolicyVersion, summaryHash, rec.RequestID, now); err != nil {
			return fmt.Errorf("store: save checkpoint: %w", err)
		}
		if rec.RequestID != "" {
			tag, err := tx.Exec(ctx,
				`INSERT INTO checkpoint_requests
				     (tenant_id, session_id, request_id, upto_seq, kept_from_seq, summary, summary_hash,
				      tokens_before, tokens_after, policy_version, created_at)
				 SELECT tenant_id, session_id, ?3,
				        upto_seq, COALESCE(kept_from_seq, 0), summary, summary_hash,
				        tokens_before, tokens_after, policy_version, created_at
				   FROM checkpoints
				  WHERE tenant_id = ?1 AND session_id = ?2 AND upto_seq = ?4
				 ON CONFLICT (tenant_id, session_id, request_id) DO UPDATE
				 SET upto_seq = excluded.upto_seq,
				     kept_from_seq = excluded.kept_from_seq,
				     summary = excluded.summary,
				     summary_hash = excluded.summary_hash,
				     tokens_before = excluded.tokens_before,
				     tokens_after = excluded.tokens_after,
				     policy_version = excluded.policy_version
				 WHERE checkpoint_requests.upto_seq = excluded.upto_seq`,
				tenantID.String(), sessionID.String(), rec.RequestID, rec.UptoSeq)
			if err != nil {
				return fmt.Errorf("store: save checkpoint request: %w", err)
			}
			if tag.RowsAffected() == 0 {
				return fmt.Errorf("store: checkpoint requestId already produced a different checkpoint")
			}
		}
		return nil
	})
}

func (b *sqliteBackend) loadCheckpoint(ctx context.Context, tenantID, sessionID uuid.UUID) (Checkpoint, bool, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return Checkpoint{}, false, err
	}
	defer release()
	var (
		cp                        Checkpoint
		tokensBefore, tokensAfter int64
		createdAt                 int64
	)
	err = db.QueryRow(ctx,
		`SELECT upto_seq, COALESCE(kept_from_seq, 0), summary,
		        tokens_before, tokens_after, policy_version, summary_hash, COALESCE(request_id, ''), created_at
		 FROM checkpoints
		 WHERE tenant_id = ?1 AND session_id = ?2 AND kept_from_seq IS NOT NULL
		 ORDER BY upto_seq DESC LIMIT 1`,
		tenantID.String(), sessionID.String()).
		Scan(&cp.UptoSeq, &cp.KeptFromSeq, &cp.Summary, &tokensBefore, &tokensAfter,
			&cp.PolicyVersion, &cp.SummaryHash, &cp.RequestID, &createdAt)
	if errors.Is(err, ErrNotFound) {
		return Checkpoint{}, false, nil
	}
	if err != nil {
		return Checkpoint{}, false, fmt.Errorf("store: load checkpoint: %w", err)
	}
	cp.TokensBefore = int(tokensBefore)
	cp.TokensAfter = int(tokensAfter)
	cp.CreatedAt = microTime(createdAt)
	return cp, true, nil
}

func (b *sqliteBackend) checkpointByRequest(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string) (Checkpoint, bool, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return Checkpoint{}, false, err
	}
	defer release()
	var (
		cp                        Checkpoint
		tokensBefore, tokensAfter int64
		createdAt                 int64
	)
	err = db.QueryRow(ctx,
		`SELECT upto_seq, kept_from_seq, summary,
		        tokens_before, tokens_after, policy_version, summary_hash, request_id, created_at
		 FROM checkpoint_requests
		 WHERE tenant_id = ?1 AND session_id = ?2 AND request_id = ?3`,
		tenantID.String(), sessionID.String(), requestID).
		Scan(&cp.UptoSeq, &cp.KeptFromSeq, &cp.Summary, &tokensBefore, &tokensAfter,
			&cp.PolicyVersion, &cp.SummaryHash, &cp.RequestID, &createdAt)
	if errors.Is(err, ErrNotFound) {
		return Checkpoint{}, false, nil
	}
	if err != nil {
		return Checkpoint{}, false, fmt.Errorf("store: checkpoint by request: %w", err)
	}
	cp.TokensBefore = int(tokensBefore)
	cp.TokensAfter = int(tokensAfter)
	cp.CreatedAt = microTime(createdAt)
	return cp, true, nil
}

// --- task cards (tenant database) -----------------------------------------

func (b *sqliteBackend) upsertTaskCardRow(ctx context.Context, row TaskCardRow) error {
	var parent any
	if row.ParentTaskID != nil {
		parent = row.ParentTaskID.String()
	}
	now := microsNow()
	return b.withTenantWrite(ctx, row.TenantID, func(db *sqliteadapter.Tx) error {
		if _, err := db.Exec(ctx, sqliteUpsertTaskCardSQL,
			row.TenantID.String(), row.SessionID.String(), row.TaskID.String(), parent, row.Title, row.Status,
			row.Origin, row.OriginSeq, row.CreatedSeq, row.UpdatedSeq, row.ClosedSeq, now, row.IdempotencyKey); err != nil {
			return fmt.Errorf("store: upsert task card: %w", err)
		}
		return nil
	})
}

func (b *sqliteBackend) getTaskCardRow(ctx context.Context, tenantID, sessionID, taskID uuid.UUID) (TaskCardRow, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return TaskCardRow{}, err
	}
	defer release()
	row, err := scanTaskCardRowSQLite(db.QueryRow(ctx,
		`SELECT `+taskCardColumns+` FROM task_cards
		 WHERE tenant_id=?1 AND session_id=?2 AND task_id=?3`,
		tenantID.String(), sessionID.String(), taskID.String()))
	if errors.Is(err, ErrNotFound) {
		return TaskCardRow{}, ErrTaskCardNotFound
	}
	if err != nil {
		return TaskCardRow{}, fmt.Errorf("store: get task card: %w", err)
	}
	return row, nil
}

func (b *sqliteBackend) getTaskCardRowByID(ctx context.Context, tenantID, taskID uuid.UUID) (TaskCardRow, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return TaskCardRow{}, err
	}
	defer release()
	row, err := scanTaskCardRowSQLite(db.QueryRow(ctx,
		`SELECT `+taskCardColumns+` FROM task_cards WHERE tenant_id=?1 AND task_id=?2`,
		tenantID.String(), taskID.String()))
	if errors.Is(err, ErrNotFound) {
		return TaskCardRow{}, ErrTaskCardNotFound
	}
	if err != nil {
		return TaskCardRow{}, fmt.Errorf("store: get task card by id: %w", err)
	}
	return row, nil
}

func (b *sqliteBackend) listTaskCardRows(ctx context.Context, tenantID uuid.UUID, sessionID, parentTaskID *uuid.UUID, status string) ([]TaskCardRow, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer release()
	q := `SELECT ` + taskCardColumns + ` FROM task_cards WHERE tenant_id=?1`
	args := []any{tenantID.String()}
	if sessionID != nil {
		args = append(args, sessionID.String())
		q += fmt.Sprintf(" AND session_id= ?%d", len(args))
	}
	if parentTaskID != nil {
		args = append(args, parentTaskID.String())
		q += fmt.Sprintf(" AND parent_task_id= ?%d", len(args))
	}
	if status != "" {
		args = append(args, status)
		q += fmt.Sprintf(" AND status= ?%d", len(args))
	}
	q += ` ORDER BY updated_at DESC, task_id`
	rows, err := db.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list task cards: %w", err)
	}
	defer rows.Close()
	var out []TaskCardRow
	for rows.Next() {
		row, err := scanTaskCardRowSQLite(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan task card: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (b *sqliteBackend) listTaskCardRowsInCreationOrder(ctx context.Context, tenantID, sessionID uuid.UUID, limit int) ([]TaskCardRow, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer release()
	q := `SELECT ` + taskCardColumns + ` FROM task_cards
	       WHERE tenant_id=?1 AND session_id=?2
	       ORDER BY created_seq, created_at, task_id`
	args := []any{tenantID.String(), sessionID.String()}
	if limit > 0 {
		args = append(args, limit)
		q += fmt.Sprintf(" LIMIT ?%d", len(args))
	}
	rows, err := db.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list task cards in creation order: %w", err)
	}
	defer rows.Close()
	var out []TaskCardRow
	for rows.Next() {
		row, err := scanTaskCardRowSQLite(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan task card: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func scanTaskCardRowSQLite(row storage.Row) (TaskCardRow, error) {
	var (
		out                  TaskCardRow
		rawTenant            string
		rawSession           string
		rawTask              string
		parent               sql.NullString
		createdAt, updatedAt int64
	)
	err := row.Scan(&rawTenant, &rawSession, &rawTask, &parent, &out.Title, &out.Status,
		&out.Origin, &out.OriginSeq, &out.CreatedSeq, &out.UpdatedSeq, &out.ClosedSeq,
		&createdAt, &updatedAt, &out.IdempotencyKey)
	if err != nil {
		return TaskCardRow{}, err
	}
	if out.TenantID, err = uuid.Parse(rawTenant); err != nil {
		return TaskCardRow{}, err
	}
	if out.SessionID, err = uuid.Parse(rawSession); err != nil {
		return TaskCardRow{}, err
	}
	if out.TaskID, err = uuid.Parse(rawTask); err != nil {
		return TaskCardRow{}, err
	}
	if parent.Valid && parent.String != "" {
		parsed, err := uuid.Parse(parent.String)
		if err != nil {
			return TaskCardRow{}, err
		}
		out.ParentTaskID = &parsed
	}
	out.CreatedAt = microTime(createdAt)
	out.UpdatedAt = microTime(updatedAt)
	return out, nil
}

// --- submissions (tenant database) ----------------------------------------

func (b *sqliteBackend) createSubmission(ctx context.Context, row SubmissionRow) (SubmissionRow, bool, error) {
	if row.Type == "" {
		row.Type = "input"
	}
	if row.Status == "" {
		row.Status = "queued"
	}
	requestID := row.RequestID
	if requestID == "" {
		requestID = row.SubmissionID.String()
	}
	var (
		stored  SubmissionRow
		created bool
	)
	err := b.withTenantWrite(ctx, row.TenantID, func(db *sqliteadapter.Tx) error {
		now := microsNow()
		tag, err := db.Exec(ctx,
			`INSERT INTO submissions (tenant_id, request_id, session_id, submission_id, status,
			                          type, entry_id, answer_id, reason, detail, seq, created_at, updated_at)
			 VALUES (?1,?2,?3,?4,?5,?6,?7,?8,NULLIF(?9,''),?10,?11,?12,?12)
			 ON CONFLICT (tenant_id, session_id, request_id) DO NOTHING`,
			row.TenantID.String(), requestID, row.SessionID.String(), row.SubmissionID.String(),
			row.Status, row.Type, int64OrNil(row.EntryID), int64OrNil(row.AnswerID),
			row.Reason, sqliteTextOrNil(row.Detail), int64OrNil(row.Seq), now)
		if err != nil {
			return fmt.Errorf("store: create submission: %w", err)
		}
		created = tag.RowsAffected() == 1
		stored, err = getSubmissionByRequestDB(ctx, db, row.TenantID, row.SessionID, requestID)
		return err
	})
	if err != nil {
		return SubmissionRow{}, created, err
	}
	return stored, created, nil
}

func (b *sqliteBackend) getSubmissionByRequest(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string) (SubmissionRow, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return SubmissionRow{}, err
	}
	defer release()
	return getSubmissionByRequestDB(ctx, db, tenantID, sessionID, requestID)
}

func (b *sqliteBackend) getSubmission(ctx context.Context, tenantID, submissionID uuid.UUID) (SubmissionRow, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return SubmissionRow{}, err
	}
	defer release()
	row, err := scanSubmissionSQLite(db.QueryRow(ctx,
		`SELECT `+submissionColumns+` FROM submissions
		 WHERE tenant_id=?1 AND submission_id=?2`,
		tenantID.String(), submissionID.String()))
	if errors.Is(err, ErrNotFound) {
		return SubmissionRow{}, ErrSubmissionNotFound
	}
	if err != nil {
		return SubmissionRow{}, fmt.Errorf("store: get submission: %w", err)
	}
	return row, nil
}

func (b *sqliteBackend) saveSubmission(ctx context.Context, row SubmissionRow) error {
	return b.withTenantWrite(ctx, row.TenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`UPDATE submissions SET status=?3, type=?4, entry_id=?5, answer_id=?6,
			                       reason=NULLIF(?7,''), detail=?8, seq=?9, updated_at=?10
			 WHERE tenant_id=?1 AND submission_id=?2`,
			row.TenantID.String(), row.SubmissionID.String(), row.Status, row.Type,
			int64OrNil(row.EntryID), int64OrNil(row.AnswerID), row.Reason,
			sqliteTextOrNil(row.Detail), int64OrNil(row.Seq), microsNow())
		if err != nil {
			return fmt.Errorf("store: save submission: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrSubmissionNotFound
		}
		return nil
	})
}

func getSubmissionByRequestDB(ctx context.Context, db storage.RowQueryer, tenantID, sessionID uuid.UUID, requestID string) (SubmissionRow, error) {
	row, err := scanSubmissionSQLite(db.QueryRow(ctx,
		`SELECT `+submissionColumns+` FROM submissions
		 WHERE tenant_id=?1 AND session_id=?2 AND request_id=?3`,
		tenantID.String(), sessionID.String(), requestID))
	if errors.Is(err, ErrNotFound) {
		return SubmissionRow{}, ErrSubmissionNotFound
	}
	if err != nil {
		return SubmissionRow{}, fmt.Errorf("store: get submission by request: %w", err)
	}
	return row, nil
}

func (b *sqliteBackend) listSubmissions(ctx context.Context, tenantID, sessionID uuid.UUID) ([]SubmissionRow, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer release()
	rows, err := db.Query(ctx,
		`SELECT `+submissionColumns+` FROM submissions
		 WHERE tenant_id=?1 AND session_id=?2 ORDER BY created_at, submission_id`,
		tenantID.String(), sessionID.String())
	if err != nil {
		return nil, fmt.Errorf("store: list submissions: %w", err)
	}
	defer rows.Close()
	var out []SubmissionRow
	for rows.Next() {
		row, err := scanSubmissionSQLite(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan submission: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func scanSubmissionSQLite(row storage.Row) (SubmissionRow, error) {
	var (
		out                          SubmissionRow
		rawTenant, rawSession, rawID string
		entry, answer, seq           sql.NullInt64
		detail                       []byte
		createdAt, updatedAt         int64
	)
	err := row.Scan(&rawTenant, &rawSession, &rawID, &out.RequestID, &out.Type, &out.Status,
		&entry, &answer, &out.Reason, &detail, &seq, &createdAt, &updatedAt)
	if err != nil {
		return SubmissionRow{}, err
	}
	if out.TenantID, err = uuid.Parse(rawTenant); err != nil {
		return SubmissionRow{}, err
	}
	if out.SessionID, err = uuid.Parse(rawSession); err != nil {
		return SubmissionRow{}, err
	}
	if out.SubmissionID, err = uuid.Parse(rawID); err != nil {
		return SubmissionRow{}, err
	}
	out.EntryID = int64Pointer(entry)
	out.AnswerID = int64Pointer(answer)
	out.Seq = int64Pointer(seq)
	out.Detail = detail
	out.CreatedAt = microTime(createdAt)
	out.UpdatedAt = microTime(updatedAt)
	return out, nil
}

func int64Pointer(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}

func int64OrNil(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func sqliteTextOrNil(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	return string(raw)
}
