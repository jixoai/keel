// Package superagentstore is the superagent plugin's independent domain store
// (changes keel-plugin-split, keel-runtime-architecture).
//
// It implements superagent.Store (which embeds collab.WorkStore) and
// collab.SessionIndex over the superagent_* tables. The board owns its own
// tables; this adapter never reads or writes one. The sole cross-plugin path is
// the board plugin's Service interface, used by the superagent plugin's board
// writer — not by this package.
//
// The store is constructed from the superagent storage namespace
// (pluginstorage.Namespace), never from the host's ControlDB (): its schema,
// migration ledger and file/schema identity are owned by the plugin. The SQL,
// JSONB/array handling and error answers remain PostgreSQL-shaped; a SQLite
// namespace is served by the same statements through a dialect rewrite
// (jsonb casts dropped, now() mapped to a strftime expression).
//
// The writer lease is a PostgreSQL advisory lock on a PostgreSQL namespace. A
// SQLite namespace has no cross-process primitive, so its lease is
// process-local and the namespace truthfully reports
// CrossProcessLeases=false; the adapter never claims otherwise.
package superagentstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/collab"
	"github.com/jixoai/keel/internal/pluginstorage"
	"github.com/jixoai/keel/internal/store/pgadapter"
	"github.com/jixoai/keel/internal/store/storage"
	"github.com/jixoai/keel/internal/superagent"
)

// Store is the superagent plugin's domain adapter. It owns the plugin's
// tenant-scoped rows; the host core (sessions, bots, auth) remains the keel
// store.
type Store struct {
	// db rewrites PostgreSQL SQL for a SQLite namespace; rawDB is the namespace
	// handle itself (the writer lease needs its session connection).
	db    storage.DB
	rawDB storage.DB
	kind  pluginstorage.Kind
	scope string

	leaseMu sync.Mutex
	held    map[uuid.UUID]struct{}
}

// New builds the adapter over the superagent namespace handle. The handle is
// the plugin's only storage access: the host's ControlDB and tenant-file
// handles are deliberately not part of the interface.
//
// Every namespace must be durable and own its migrations. PostgreSQL must also
// declare CrossProcessLeases because the writer lease is a session advisory
// lock; SQLite uses a process-local lease and is accepted without that
// capability. Any other kind fails closed with storage.ErrUnsupported.
func New(ns pluginstorage.Namespace) (*Store, error) {
	if ns == nil {
		return nil, errors.New("superagentstore: a storage namespace is required")
	}
	if ns.Name() != pluginstorage.NamespaceSuperagent {
		return nil, fmt.Errorf("superagentstore: namespace %q is not the superagent namespace", ns.Name())
	}
	caps := ns.Capabilities()
	if err := caps.Require(storage.Capabilities{Durable: true, Migrations: true}); err != nil {
		return nil, fmt.Errorf("superagentstore: %w", err)
	}
	raw := ns.DB()
	if raw == nil {
		return nil, errors.New("superagentstore: the storage namespace has no database handle")
	}
	switch ns.Kind() {
	case pluginstorage.KindPostgres:
		if err := caps.Require(storage.Capabilities{CrossProcessLeases: true}); err != nil {
			return nil, fmt.Errorf("superagentstore: %w", err)
		}
	case pluginstorage.KindSQLite:
		if caps.CrossProcessLeases {
			// A namespace that claims a cross-process capability the SQLite
			// adapter cannot provide is lying; refuse to build a lease on it.
			return nil, fmt.Errorf("superagentstore: SQLite namespace %q claims cross-process leases", ns.Name())
		}
	default:
		return nil, fmt.Errorf("%w: superagentstore: storage kind %q", storage.ErrUnsupported, ns.Kind())
	}
	store := &Store{
		db:    newDialectDB(raw, ns.Kind()),
		rawDB: raw,
		kind:  ns.Kind(),
		scope: ns.Identity(),
		held:  make(map[uuid.UUID]struct{}),
	}
	// A provider-owned namespace can close without this Store's Release being
	// called (process shutdown, failed assembly). Drop the process-local leases
	// with the handle so a reopen of the same file is not blocked by a stale
	// holder.
	if hook, ok := ns.(pluginstorage.CloseHook); ok {
		scope := store.scope
		hook.OnClose(func() { processLeases.clearScope(scope) })
	}
	return store, nil
}

// Ping proves the adapter can reach its database.
func (s *Store) Ping(ctx context.Context) error {
	if s == nil || s.db == nil {
		return errors.New("superagentstore: no database pool")
	}
	_, err := s.db.Exec(ctx, "SELECT 1")
	return err
}

// ErrNotFound is the one not-found answer shared by the link map and the
// domain reads. A foreign tenant's row and a missing row are indistinguishable.
var ErrNotFound = errors.New("superagentstore: not found")

var _ superagent.Store = (*Store)(nil)
var _ collab.SessionIndex = (*Store)(nil)

// --- WorkItem -------------------------------------------------------------

// CreateWorkItem inserts one work item. A repeated non-empty idempotency key
// returns the original row, which is what makes a replayed Source event a
// no-op before the seen-event log is even consulted.
func (s *Store) CreateWorkItem(ctx context.Context, item collab.WorkItem) (collab.WorkItem, error) {
	if item.TenantID == uuid.Nil || item.ID == uuid.Nil {
		return collab.WorkItem{}, collabError(collab.ErrTenantRequired, collab.CodeTenantRequired, "create_work_item", "tenant and work item ids are required")
	}
	source, scope, limits, err := workItemJSON(item)
	if err != nil {
		return collab.WorkItem{}, err
	}
	now := time.Now().UTC()
	if item.CreatedAt.IsZero() {
		item.CreatedAt = now
	}
	item.UpdatedAt = now
	row, err := scanWorkItem(s.db.QueryRow(ctx, `
		INSERT INTO superagent_work_items
		    (tenant_id, work_item_id, mode_id, title, input, source, scope, limits,
		     status, owner_session_id, idempotency_key, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5::jsonb,$6::jsonb,$7::jsonb,$8::jsonb,$9,$10,$11,$12,$13)
		ON CONFLICT (tenant_id, mode_id, idempotency_key)
		    WHERE idempotency_key <> '' DO NOTHING
		RETURNING tenant_id, work_item_id, mode_id, title, input, source, scope, limits,
		          status, owner_session_id, idempotency_key, created_at, updated_at`,
		item.TenantID, item.ID, item.ModeID, item.Title, rawInput(item.Input), source, scope, limits,
		string(item.Status), nullableUUID(item.OwnerSessionID), item.IdempotencyKey, item.CreatedAt, item.UpdatedAt))
	if errors.Is(err, storage.ErrNotFound) && item.IdempotencyKey != "" {
		return s.workItemByIdempotency(ctx, item.TenantID, item.ModeID, item.IdempotencyKey)
	}
	if err != nil {
		return collab.WorkItem{}, fmt.Errorf("store: create work item: %w", err)
	}
	return row, nil
}

func (s *Store) workItemByIdempotency(ctx context.Context, tenantID uuid.UUID, modeID, key string) (collab.WorkItem, error) {
	row, err := scanWorkItem(s.db.QueryRow(ctx, `
		SELECT tenant_id, work_item_id, mode_id, title, input, source, scope, limits,
		       status, owner_session_id, idempotency_key, created_at, updated_at
		  FROM superagent_work_items
		 WHERE tenant_id = $1 AND mode_id = $2 AND idempotency_key = $3`, tenantID, modeID, key))
	if err != nil {
		return collab.WorkItem{}, fmt.Errorf("store: read idempotent work item: %w", err)
	}
	return row, nil
}

// GetWorkItem reads one work item. A foreign tenant's row is not found.
func (s *Store) GetWorkItem(ctx context.Context, tenantID, workItemID uuid.UUID) (collab.WorkItem, error) {
	row, err := scanWorkItem(s.db.QueryRow(ctx, `
		SELECT tenant_id, work_item_id, mode_id, title, input, source, scope, limits,
		       status, owner_session_id, idempotency_key, created_at, updated_at
		  FROM superagent_work_items WHERE tenant_id = $1 AND work_item_id = $2`, tenantID, workItemID))
	if errors.Is(err, storage.ErrNotFound) {
		return collab.WorkItem{}, collabError(collab.ErrWorkItemNotFound, collab.CodeWorkItemNotFound, "get_work_item", "work item not found")
	}
	if err != nil {
		return collab.WorkItem{}, fmt.Errorf("store: get work item: %w", err)
	}
	return row, nil
}

// ListWorkItems lists one tenant's work items in the requested order. The
// default is oldest created first (the dispatch queue); the board asks for
// updated-desc with an id tie-break so a refresh is stable.
func (s *Store) ListWorkItems(ctx context.Context, tenantID uuid.UUID, filter collab.WorkFilter) ([]collab.WorkItem, error) {
	if !filter.Order.Valid() {
		return nil, collabError(collab.ErrInvalidRequest, collab.CodeInvalidRequest, "list_work_items",
			"work item order "+string(filter.Order)+" is not in the closed vocabulary")
	}
	order := "created_at ASC, work_item_id ASC"
	if filter.Order == collab.WorkOrderUpdatedDesc {
		order = "updated_at DESC, work_item_id ASC"
	}
	rows, err := s.db.Query(ctx, `
		SELECT tenant_id, work_item_id, mode_id, title, input, source, scope, limits,
		       status, owner_session_id, idempotency_key, created_at, updated_at
		  FROM superagent_work_items
		 WHERE tenant_id = $1
		   AND ($2 = '' OR mode_id = $2)
		   AND ($3 = '' OR status = $3)
		 ORDER BY `+order,
		tenantID, string(filter.ModeID), string(filter.Status))
	if err != nil {
		return nil, fmt.Errorf("store: list work items: %w", err)
	}
	defer rows.Close()
	out := make([]collab.WorkItem, 0)
	for rows.Next() {
		item, err := scanWorkItem(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan work item: %w", err)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// UpdateWorkItem replaces the mutable fields of a work item.
func (s *Store) UpdateWorkItem(ctx context.Context, item collab.WorkItem) (collab.WorkItem, error) {
	source, scope, limits, err := workItemJSON(item)
	if err != nil {
		return collab.WorkItem{}, err
	}
	row, err := scanWorkItem(s.db.QueryRow(ctx, `
		UPDATE superagent_work_items
		   SET title = $3, input = $4::jsonb, source = $5::jsonb, scope = $6::jsonb,
		       limits = $7::jsonb, status = $8, owner_session_id = $9, updated_at = now()
		 WHERE tenant_id = $1 AND work_item_id = $2
		RETURNING tenant_id, work_item_id, mode_id, title, input, source, scope, limits,
		          status, owner_session_id, idempotency_key, created_at, updated_at`,
		item.TenantID, item.ID, item.Title, rawInput(item.Input), source, scope, limits, string(item.Status),
		nullableUUID(item.OwnerSessionID)))
	if errors.Is(err, storage.ErrNotFound) {
		return collab.WorkItem{}, collabError(collab.ErrWorkItemNotFound, collab.CodeWorkItemNotFound, "update_work_item", "work item not found")
	}
	if err != nil {
		return collab.WorkItem{}, fmt.Errorf("store: update work item: %w", err)
	}
	return row, nil
}

type workItemScanner interface {
	Scan(dest ...any) error
}

func scanWorkItem(row workItemScanner) (collab.WorkItem, error) {
	var item collab.WorkItem
	var input, source, scope, limits []byte
	var status string
	var ownerSessionID uuid.NullUUID
	if err := row.Scan(&item.TenantID, &item.ID, &item.ModeID, &item.Title, &input, &source, &scope, &limits,
		&status, &ownerSessionID, &item.IdempotencyKey, &item.CreatedAt, &item.UpdatedAt); err != nil {
		return collab.WorkItem{}, err
	}
	item.Status = collab.WorkItemStatus(status)
	if ownerSessionID.Valid {
		item.OwnerSessionID = ownerSessionID.UUID
	}
	item.Input = append(json.RawMessage(nil), input...)
	_ = json.Unmarshal(source, &item.Source)
	_ = json.Unmarshal(scope, &item.Scope)
	_ = json.Unmarshal(limits, &item.Limits)
	return item, nil
}

func workItemJSON(item collab.WorkItem) ([]byte, []byte, []byte, error) {
	source, err := json.Marshal(item.Source)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("store: encode work item source: %w", err)
	}
	scope, err := json.Marshal(item.Scope)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("store: encode work item scope: %w", err)
	}
	limits, err := json.Marshal(item.Limits)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("store: encode work item limits: %w", err)
	}
	return source, scope, limits, nil
}

func rawInput(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	return string(raw)
}

func nullableTime(at *time.Time) any {
	if at == nil || at.IsZero() {
		return nil
	}
	return *at
}

// --- Assignment -----------------------------------------------------------

// CreateAssignment inserts one assignment. A repeated idempotency key returns
// the original row.
func (s *Store) CreateAssignment(ctx context.Context, assignment collab.Assignment) (collab.Assignment, error) {
	if assignment.TenantID == uuid.Nil || assignment.ID == uuid.Nil {
		return collab.Assignment{}, collabError(collab.ErrTenantRequired, collab.CodeTenantRequired, "create_assignment", "tenant and assignment ids are required")
	}
	now := time.Now().UTC()
	if assignment.CreatedAt.IsZero() {
		assignment.CreatedAt = now
	}
	assignment.UpdatedAt = now
	row, err := scanAssignment(s.db.QueryRow(ctx, `
		INSERT INTO superagent_assignments
		    (tenant_id, assignment_id, work_item_id, mode_id, bot_id, session_id, caller_session_id,
		     status, title, input, result, error, idempotency_key, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,$11::jsonb,$12,$13,$14,$15)
		ON CONFLICT (tenant_id, work_item_id, idempotency_key)
		    WHERE idempotency_key <> '' DO NOTHING
		RETURNING tenant_id, assignment_id, work_item_id, mode_id, bot_id, session_id, caller_session_id,
		          status, title, input, result, error, idempotency_key, created_at, updated_at`,
		assignment.TenantID, assignment.ID, assignment.WorkItemID, assignment.ModeID, assignment.BotID,
		nullableUUID(assignment.SessionID), nullableUUID(assignment.CallerSessionID), string(assignment.Status),
		assignment.Title, rawInput(assignment.Input), rawInput(assignment.Result), assignment.Error,
		assignment.IdempotencyKey, assignment.CreatedAt, assignment.UpdatedAt))
	if errors.Is(err, storage.ErrNotFound) && assignment.IdempotencyKey != "" {
		return s.assignmentByIdempotency(ctx, assignment.TenantID, assignment.WorkItemID, assignment.IdempotencyKey)
	}
	if err != nil {
		return collab.Assignment{}, fmt.Errorf("store: create assignment: %w", err)
	}
	return row, nil
}

func (s *Store) assignmentByIdempotency(ctx context.Context, tenantID, workItemID uuid.UUID, key string) (collab.Assignment, error) {
	row, err := scanAssignment(s.db.QueryRow(ctx, `
		SELECT tenant_id, assignment_id, work_item_id, mode_id, bot_id, session_id, caller_session_id,
		       status, title, input, result, error, idempotency_key, created_at, updated_at
		  FROM superagent_assignments
		 WHERE tenant_id = $1 AND work_item_id = $2 AND idempotency_key = $3`, tenantID, workItemID, key))
	if err != nil {
		return collab.Assignment{}, fmt.Errorf("store: read idempotent assignment: %w", err)
	}
	return row, nil
}

// GetAssignment reads one assignment.
func (s *Store) GetAssignment(ctx context.Context, tenantID, assignmentID uuid.UUID) (collab.Assignment, error) {
	row, err := scanAssignment(s.db.QueryRow(ctx, `
		SELECT tenant_id, assignment_id, work_item_id, mode_id, bot_id, session_id, caller_session_id,
		       status, title, input, result, error, idempotency_key, created_at, updated_at
		  FROM superagent_assignments WHERE tenant_id = $1 AND assignment_id = $2`, tenantID, assignmentID))
	if errors.Is(err, storage.ErrNotFound) {
		return collab.Assignment{}, collabError(collab.ErrAssignmentNotFound, collab.CodeAssignmentNotFound, "get_assignment", "assignment not found")
	}
	if err != nil {
		return collab.Assignment{}, fmt.Errorf("store: get assignment: %w", err)
	}
	return row, nil
}

// ListAssignments lists one work item's assignments, oldest first.
func (s *Store) ListAssignments(ctx context.Context, tenantID, workItemID uuid.UUID) ([]collab.Assignment, error) {
	rows, err := s.db.Query(ctx, `
		SELECT tenant_id, assignment_id, work_item_id, mode_id, bot_id, session_id, caller_session_id,
		       status, title, input, result, error, idempotency_key, created_at, updated_at
		  FROM superagent_assignments
		 WHERE tenant_id = $1 AND work_item_id = $2
		 ORDER BY created_at ASC, assignment_id ASC`, tenantID, workItemID)
	if err != nil {
		return nil, fmt.Errorf("store: list assignments: %w", err)
	}
	defer rows.Close()
	out := make([]collab.Assignment, 0)
	for rows.Next() {
		assignment, err := scanAssignment(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan assignment: %w", err)
		}
		out = append(out, assignment)
	}
	return out, rows.Err()
}

// ListAssignmentsBySession lists one session's assignments across the tenant's
// WorkItems. The binding guard reads it so an index that never recorded a
// WorkItem cannot hide an existing binding.
func (s *Store) ListAssignmentsBySession(ctx context.Context, tenantID, sessionID uuid.UUID) ([]collab.Assignment, error) {
	if sessionID == uuid.Nil {
		return []collab.Assignment{}, nil
	}
	rows, err := s.db.Query(ctx, `
		SELECT tenant_id, assignment_id, work_item_id, mode_id, bot_id, session_id, caller_session_id,
		       status, title, input, result, error, idempotency_key, created_at, updated_at
		  FROM superagent_assignments
		 WHERE tenant_id = $1 AND session_id = $2
		 ORDER BY created_at ASC, assignment_id ASC`, tenantID, sessionID)
	if err != nil {
		return nil, fmt.Errorf("store: list assignments by session: %w", err)
	}
	defer rows.Close()
	out := make([]collab.Assignment, 0)
	for rows.Next() {
		assignment, err := scanAssignment(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan assignment: %w", err)
		}
		out = append(out, assignment)
	}
	return out, rows.Err()
}

// UpdateAssignment replaces the mutable fields of an assignment.
func (s *Store) UpdateAssignment(ctx context.Context, assignment collab.Assignment) (collab.Assignment, error) {
	row, err := scanAssignment(s.db.QueryRow(ctx, `
		UPDATE superagent_assignments
		   SET bot_id = $3, session_id = $4, caller_session_id = $5, status = $6, title = $7,
		       input = $8::jsonb, result = $9::jsonb, error = $10, updated_at = now()
		 WHERE tenant_id = $1 AND assignment_id = $2
		RETURNING tenant_id, assignment_id, work_item_id, mode_id, bot_id, session_id, caller_session_id,
		          status, title, input, result, error, idempotency_key, created_at, updated_at`,
		assignment.TenantID, assignment.ID, assignment.BotID, nullableUUID(assignment.SessionID),
		nullableUUID(assignment.CallerSessionID), string(assignment.Status), assignment.Title,
		rawInput(assignment.Input), rawInput(assignment.Result), assignment.Error))
	if errors.Is(err, storage.ErrNotFound) {
		return collab.Assignment{}, collabError(collab.ErrAssignmentNotFound, collab.CodeAssignmentNotFound, "update_assignment", "assignment not found")
	}
	if err != nil {
		return collab.Assignment{}, fmt.Errorf("store: update assignment: %w", err)
	}
	return row, nil
}

func scanAssignment(row workItemScanner) (collab.Assignment, error) {
	var assignment collab.Assignment
	var sessionID, callerSessionID uuid.NullUUID
	var input, result []byte
	var status string
	if err := row.Scan(&assignment.TenantID, &assignment.ID, &assignment.WorkItemID, &assignment.ModeID,
		&assignment.BotID, &sessionID, &callerSessionID, &status, &assignment.Title,
		&input, &result, &assignment.Error, &assignment.IdempotencyKey,
		&assignment.CreatedAt, &assignment.UpdatedAt); err != nil {
		return collab.Assignment{}, err
	}
	assignment.Status = collab.AssignmentStatus(status)
	if sessionID.Valid {
		assignment.SessionID = sessionID.UUID
	}
	if callerSessionID.Valid {
		assignment.CallerSessionID = callerSessionID.UUID
	}
	assignment.Input = append(json.RawMessage(nil), input...)
	assignment.Result = append(json.RawMessage(nil), result...)
	return assignment, nil
}

// --- Worker reports -------------------------------------------------------

// ClaimWorkerReport inserts one worker report claim at most once per
// (tenant, work item, assignment, session, request id). The unique index is the
// durable idempotency key; a duplicate returns the original row with
// created=false. The claim is inserted before its audit row so a retry can
// complete an interrupted audit without writing a second state change.
func (s *Store) ClaimWorkerReport(ctx context.Context, report superagent.WorkerReport) (superagent.WorkerReport, bool, error) {
	if report.TenantID == uuid.Nil || report.WorkItemID == uuid.Nil || report.AssignmentID == uuid.Nil || report.SessionID == uuid.Nil {
		return superagent.WorkerReport{}, false, collabError(collab.ErrTenantRequired, collab.CodeTenantRequired,
			"claim_worker_report", "tenant, work item, assignment and session ids are required")
	}
	if report.RequestID == "" {
		return superagent.WorkerReport{}, false, collabError(collab.ErrInvalidRequest, collab.CodeInvalidRequest,
			"claim_worker_report", "a worker report claim needs a request id")
	}
	if report.ID == uuid.Nil {
		report.ID = uuid.New()
	}
	if report.CreatedAt.IsZero() {
		report.CreatedAt = time.Now().UTC()
	}
	row, err := scanWorkerReport(s.db.QueryRow(ctx, `
		INSERT INTO superagent_worker_reports
		    (tenant_id, report_id, work_item_id, assignment_id, session_id, request_id,
		     state, summary, attention_id, result, audited_at, applied_at, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,$11,$12,$13)
		ON CONFLICT (tenant_id, work_item_id, assignment_id, session_id, request_id)
		    WHERE request_id <> '' DO NOTHING
		RETURNING tenant_id, report_id, work_item_id, assignment_id, session_id, request_id,
		          state, summary, attention_id, result, audited_at, applied_at, created_at`,
		report.TenantID, report.ID, report.WorkItemID, report.AssignmentID,
		report.SessionID, report.RequestID, string(report.State),
		report.Summary, nullableUUID(report.AttentionID), rawInput(report.Result),
		nullableTime(report.AuditedAt), nullableTime(report.AppliedAt), report.CreatedAt))
	if errors.Is(err, storage.ErrNotFound) {
		existing, lookupErr := s.GetWorkerReport(ctx, report.TenantID, report.WorkItemID,
			report.AssignmentID, report.SessionID, report.RequestID)
		return existing, false, lookupErr
	}
	if err != nil {
		return superagent.WorkerReport{}, false, fmt.Errorf("store: claim worker report: %w", err)
	}
	return row, true, nil
}

// GetWorkerReport reads one report by its assignment/session/request-id key. A
// foreign tenant's row and a missing row are the same not-found answer.
func (s *Store) GetWorkerReport(ctx context.Context, tenantID, workItemID, assignmentID, sessionID uuid.UUID, requestID string) (superagent.WorkerReport, error) {
	if tenantID == uuid.Nil || workItemID == uuid.Nil || assignmentID == uuid.Nil || sessionID == uuid.Nil || requestID == "" {
		return superagent.WorkerReport{}, superagent.ErrReportNotFound
	}
	row, err := scanWorkerReport(s.db.QueryRow(ctx, `
		SELECT tenant_id, report_id, work_item_id, assignment_id, session_id, request_id,
		       state, summary, attention_id, result, audited_at, applied_at, created_at
		  FROM superagent_worker_reports
		 WHERE tenant_id = $1 AND work_item_id = $2 AND assignment_id = $3
		   AND session_id = $4 AND request_id = $5`,
		tenantID, workItemID, assignmentID, sessionID, requestID))
	if errors.Is(err, storage.ErrNotFound) {
		return superagent.WorkerReport{}, superagent.ErrReportNotFound
	}
	if err != nil {
		return superagent.WorkerReport{}, fmt.Errorf("store: get worker report: %w", err)
	}
	return row, nil
}

// ListWorkerReports returns every report of one work item, oldest first. It is
// the board mirror's read after a restart: report rows are the idempotency
// ledger, so replaying them must not skip a report that predates the process.
func (s *Store) ListWorkerReports(ctx context.Context, tenantID, workItemID uuid.UUID) ([]superagent.WorkerReport, error) {
	if tenantID == uuid.Nil || workItemID == uuid.Nil {
		return nil, collabError(collab.ErrTenantRequired, collab.CodeTenantRequired,
			"list_worker_reports", "tenant and work item ids are required")
	}
	rows, err := s.db.Query(ctx, `
		SELECT tenant_id, report_id, work_item_id, assignment_id, session_id, request_id,
		       state, summary, attention_id, result, audited_at, applied_at, created_at
		  FROM superagent_worker_reports
		 WHERE tenant_id = $1 AND work_item_id = $2
		 ORDER BY created_at ASC, report_id ASC`,
		tenantID, workItemID)
	if err != nil {
		return nil, fmt.Errorf("store: list worker reports: %w", err)
	}
	defer rows.Close()
	out := make([]superagent.WorkerReport, 0)
	for rows.Next() {
		report, err := scanWorkerReport(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan worker report: %w", err)
		}
		out = append(out, report)
	}
	return out, rows.Err()
}

// MarkWorkerReportAudited transitions an unaudited claim. It returns true when
// this call performed the transition and false when the claim was already
// audited; a missing claim is ErrReportNotFound.
func (s *Store) MarkWorkerReportAudited(ctx context.Context, tenantID, reportID uuid.UUID, at time.Time) (bool, error) {
	if tenantID == uuid.Nil || reportID == uuid.Nil {
		return false, superagent.ErrReportNotFound
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE superagent_worker_reports
		   SET audited_at = $3
		 WHERE tenant_id = $1 AND report_id = $2 AND audited_at IS NULL`,
		tenantID, reportID, at)
	if err != nil {
		return false, fmt.Errorf("store: mark worker report audited: %w", err)
	}
	if tag.RowsAffected() > 0 {
		return true, nil
	}
	var exists bool
	if err := s.db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM superagent_worker_reports WHERE tenant_id = $1 AND report_id = $2)`,
		tenantID, reportID).Scan(&exists); err != nil {
		return false, fmt.Errorf("store: read worker report: %w", err)
	}
	if !exists {
		return false, superagent.ErrReportNotFound
	}
	return false, nil
}

// MarkWorkerReportApplied transitions a claim whose state transition landed.
func (s *Store) MarkWorkerReportApplied(ctx context.Context, tenantID, reportID uuid.UUID, at time.Time) (bool, error) {
	if tenantID == uuid.Nil || reportID == uuid.Nil {
		return false, superagent.ErrReportNotFound
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE superagent_worker_reports
		   SET applied_at = $3
		 WHERE tenant_id = $1 AND report_id = $2 AND applied_at IS NULL`,
		tenantID, reportID, at)
	if err != nil {
		return false, fmt.Errorf("store: mark worker report applied: %w", err)
	}
	if tag.RowsAffected() > 0 {
		return true, nil
	}
	var exists bool
	if err := s.db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM superagent_worker_reports WHERE tenant_id = $1 AND report_id = $2)`,
		tenantID, reportID).Scan(&exists); err != nil {
		return false, fmt.Errorf("store: read worker report: %w", err)
	}
	if !exists {
		return false, superagent.ErrReportNotFound
	}
	return false, nil
}

func scanWorkerReport(row workItemScanner) (superagent.WorkerReport, error) {
	var report superagent.WorkerReport
	var sessionID, attentionID uuid.NullUUID
	var auditedAt, appliedAt *time.Time
	var state string
	var result []byte
	if err := row.Scan(&report.TenantID, &report.ID, &report.WorkItemID, &report.AssignmentID,
		&sessionID, &report.RequestID, &state, &report.Summary, &attentionID, &result,
		&auditedAt, &appliedAt, &report.CreatedAt); err != nil {
		return superagent.WorkerReport{}, err
	}
	report.State = superagent.ReportState(state)
	if sessionID.Valid {
		report.SessionID = sessionID.UUID
	}
	if attentionID.Valid {
		report.AttentionID = attentionID.UUID
	}
	if auditedAt != nil {
		report.AuditedAt = auditedAt
	}
	if appliedAt != nil {
		report.AppliedAt = appliedAt
	}
	report.Result = append(json.RawMessage(nil), result...)
	return report, nil
}

// --- Attention ------------------------------------------------------------

// CreateAttention inserts one attention row. A repeated request id returns the
// original row.
func (s *Store) CreateAttention(ctx context.Context, attention collab.Attention) (collab.Attention, error) {
	if attention.TenantID == uuid.Nil || attention.ID == uuid.Nil {
		return collab.Attention{}, collabError(collab.ErrTenantRequired, collab.CodeTenantRequired, "create_attention", "tenant and attention ids are required")
	}
	options, err := json.Marshal(attention.Options)
	if err != nil {
		return collab.Attention{}, fmt.Errorf("store: encode attention options: %w", err)
	}
	answer, err := answerJSON(attention.Answer)
	if err != nil {
		return collab.Attention{}, err
	}
	row, err := scanAttention(s.db.QueryRow(ctx, `
		INSERT INTO superagent_attentions
		    (tenant_id, attention_id, work_item_id, assignment_id, mode_id, session_id, request_id,
		     kind, prompt, options, allow_free_text, route, channel, status, answer, created_at, deadline)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,$11,$12,$13,$14,$15::jsonb,$16,$17)
		ON CONFLICT (tenant_id, work_item_id, request_id)
		    WHERE request_id <> '' DO NOTHING
		RETURNING tenant_id, attention_id, work_item_id, assignment_id, mode_id, session_id, request_id,
		          kind, prompt, options, allow_free_text, route, channel, status, answer, created_at, deadline`,
		attention.TenantID, attention.ID, attention.WorkItemID, nullableUUID(attention.AssignmentID),
		attention.ModeID, nullableUUID(attention.SessionID), attention.RequestID, attention.Kind,
		attention.Prompt, string(options), attention.AllowFreeText, string(attention.Route),
		attention.Channel, string(attention.Status), rawInput(answer), attention.CreatedAt, attention.Deadline))
	if errors.Is(err, storage.ErrNotFound) && attention.RequestID != "" {
		return s.attentionByRequest(ctx, attention.TenantID, attention.WorkItemID, attention.RequestID)
	}
	if err != nil {
		return collab.Attention{}, fmt.Errorf("store: create attention: %w", err)
	}
	return row, nil
}

func (s *Store) attentionByRequest(ctx context.Context, tenantID, workItemID uuid.UUID, requestID string) (collab.Attention, error) {
	row, err := scanAttention(s.db.QueryRow(ctx, `
		SELECT tenant_id, attention_id, work_item_id, assignment_id, mode_id, session_id, request_id,
		       kind, prompt, options, allow_free_text, route, channel, status, answer, created_at, deadline
		  FROM superagent_attentions
		 WHERE tenant_id = $1 AND work_item_id = $2 AND request_id = $3`, tenantID, workItemID, requestID))
	if err != nil {
		return collab.Attention{}, fmt.Errorf("store: read idempotent attention: %w", err)
	}
	return row, nil
}

// UpdateAttention replaces the mutable fields of an attention.
func (s *Store) UpdateAttention(ctx context.Context, attention collab.Attention) (collab.Attention, error) {
	options, err := json.Marshal(attention.Options)
	if err != nil {
		return collab.Attention{}, fmt.Errorf("store: encode attention options: %w", err)
	}
	answer, err := answerJSON(attention.Answer)
	if err != nil {
		return collab.Attention{}, err
	}
	row, err := scanAttention(s.db.QueryRow(ctx, `
		UPDATE superagent_attentions
		   SET options = $3::jsonb, status = $4, answer = $5::jsonb
		 WHERE tenant_id = $1 AND attention_id = $2
		RETURNING tenant_id, attention_id, work_item_id, assignment_id, mode_id, session_id, request_id,
		          kind, prompt, options, allow_free_text, route, channel, status, answer, created_at, deadline`,
		attention.TenantID, attention.ID, string(options), string(attention.Status), rawInput(answer)))
	if errors.Is(err, storage.ErrNotFound) {
		return collab.Attention{}, collabError(collab.ErrAttentionNotFound, collab.CodeAttentionNotFound, "update_attention", "attention not found")
	}
	if err != nil {
		return collab.Attention{}, fmt.Errorf("store: update attention: %w", err)
	}
	return row, nil
}

// GetAttention reads one attention.
func (s *Store) GetAttention(ctx context.Context, tenantID, attentionID uuid.UUID) (collab.Attention, error) {
	row, err := scanAttention(s.db.QueryRow(ctx, `
		SELECT tenant_id, attention_id, work_item_id, assignment_id, mode_id, session_id, request_id,
		       kind, prompt, options, allow_free_text, route, channel, status, answer, created_at, deadline
		  FROM superagent_attentions WHERE tenant_id = $1 AND attention_id = $2`, tenantID, attentionID))
	if errors.Is(err, storage.ErrNotFound) {
		return collab.Attention{}, collabError(collab.ErrAttentionNotFound, collab.CodeAttentionNotFound, "get_attention", "attention not found")
	}
	if err != nil {
		return collab.Attention{}, fmt.Errorf("store: get attention: %w", err)
	}
	return row, nil
}

// ListAttentions lists one work item's attention requests.
func (s *Store) ListAttentions(ctx context.Context, tenantID, workItemID uuid.UUID) ([]collab.Attention, error) {
	return s.listAttentions(ctx, `
		SELECT tenant_id, attention_id, work_item_id, assignment_id, mode_id, session_id, request_id,
		       kind, prompt, options, allow_free_text, route, channel, status, answer, created_at, deadline
		  FROM superagent_attentions
		 WHERE tenant_id = $1 AND work_item_id = $2
		 ORDER BY created_at ASC, attention_id ASC`, tenantID, workItemID)
}

// ListOpenAttentions lists every open attention of one tenant (the inbox).
func (s *Store) ListOpenAttentions(ctx context.Context, tenantID uuid.UUID) ([]collab.Attention, error) {
	return s.listAttentions(ctx, `
		SELECT tenant_id, attention_id, work_item_id, assignment_id, mode_id, session_id, request_id,
		       kind, prompt, options, allow_free_text, route, channel, status, answer, created_at, deadline
		  FROM superagent_attentions
		 WHERE tenant_id = $1 AND status = 'open'
		 ORDER BY created_at ASC, attention_id ASC`, tenantID)
}

func (s *Store) listAttentions(ctx context.Context, query string, args ...any) ([]collab.Attention, error) {
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list attentions: %w", err)
	}
	defer rows.Close()
	out := make([]collab.Attention, 0)
	for rows.Next() {
		attention, err := scanAttention(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan attention: %w", err)
		}
		out = append(out, attention)
	}
	return out, rows.Err()
}

func scanAttention(row workItemScanner) (collab.Attention, error) {
	var attention collab.Attention
	var assignmentID, sessionID uuid.NullUUID
	var options, answer []byte
	var route, status string
	if err := row.Scan(&attention.TenantID, &attention.ID, &attention.WorkItemID, &assignmentID,
		&attention.ModeID, &sessionID, &attention.RequestID, &attention.Kind, &attention.Prompt,
		&options, &attention.AllowFreeText, &route, &attention.Channel,
		&status, &answer, &attention.CreatedAt, &attention.Deadline); err != nil {
		return collab.Attention{}, err
	}
	attention.Route = collab.AttentionRoute(route)
	attention.Status = collab.AttentionStatus(status)
	if assignmentID.Valid {
		attention.AssignmentID = assignmentID.UUID
	}
	if sessionID.Valid {
		attention.SessionID = sessionID.UUID
	}
	if len(options) > 0 {
		_ = json.Unmarshal(options, &attention.Options)
	}
	if len(answer) > 0 {
		var decoded collab.AttentionAnswer
		if err := json.Unmarshal(answer, &decoded); err == nil {
			attention.Answer = &decoded
		}
	}
	return attention, nil
}

func answerJSON(answer *collab.AttentionAnswer) ([]byte, error) {
	if answer == nil {
		return nil, nil
	}
	raw, err := json.Marshal(answer)
	if err != nil {
		return nil, fmt.Errorf("store: encode attention answer: %w", err)
	}
	return raw, nil
}

// ListAssignmentsByStatus lists the tenant's assignments in the named states.
// An empty status list returns every assignment.
func (s *Store) ListAssignmentsByStatus(ctx context.Context, tenantID uuid.UUID, statuses ...collab.AssignmentStatus) ([]collab.Assignment, error) {
	values := make([]string, 0, len(statuses))
	for _, status := range statuses {
		values = append(values, string(status))
	}
	query := `
		SELECT tenant_id, assignment_id, work_item_id, mode_id, bot_id, session_id, caller_session_id,
		       status, title, input, result, error, idempotency_key, created_at, updated_at
		  FROM superagent_assignments
		 WHERE tenant_id = $1 AND (cardinality($2::text[]) = 0 OR status = ANY($2::text[]))
		 ORDER BY created_at ASC, assignment_id ASC`
	args := []any{tenantID, values}
	if s.kind == pluginstorage.KindSQLite {
		// SQLite cannot bind a Go slice. Expand the status list into placeholders
		// ($2, $3, ...); an empty list means "every status".
		args = []any{tenantID}
		clause := ""
		if len(values) > 0 {
			placeholders := make([]string, len(values))
			for index, value := range values {
				placeholders[index] = fmt.Sprintf("$%d", index+2)
				args = append(args, value)
			}
			clause = " AND status IN (" + strings.Join(placeholders, ",") + ")"
		}
		query = `
		SELECT tenant_id, assignment_id, work_item_id, mode_id, bot_id, session_id, caller_session_id,
		       status, title, input, result, error, idempotency_key, created_at, updated_at
		  FROM superagent_assignments
		 WHERE tenant_id = $1` + clause + `
		 ORDER BY created_at ASC, assignment_id ASC`
	}
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list assignments by status: %w", err)
	}
	defer rows.Close()
	out := make([]collab.Assignment, 0)
	for rows.Next() {
		assignment, err := scanAssignment(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan assignment: %w", err)
		}
		out = append(out, assignment)
	}
	return out, rows.Err()
}

// --- Links ----------------------------------------------------------------

const linkColumns = `tenant_id, link_id, work_item_id, kind, from_type, from_id, to_type, to_id, created_at`

// AddLink inserts one semantic relation at most once. The natural key is the
// relation itself (tenant, host WorkItem scope, kind, both directed endpoints);
// a repeated relation returns the original row. An explicit id that names a
// different relation is a conflict rather than a silent overwrite.
func (s *Store) AddLink(ctx context.Context, link collab.Link) (collab.Link, error) {
	if link.TenantID == uuid.Nil || link.ID == uuid.Nil {
		return collab.Link{}, collabError(collab.ErrTenantRequired, collab.CodeTenantRequired, "add_link", "tenant and link ids are required")
	}
	tag, err := s.db.Exec(ctx, `
		INSERT INTO superagent_links
		    (tenant_id, link_id, work_item_id, kind, from_type, from_id, to_type, to_id, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT DO NOTHING`,
		link.TenantID, link.ID, nullableUUID(link.WorkItemID), string(link.Kind),
		string(link.From.Type), link.From.ID, string(link.To.Type), link.To.ID, link.CreatedAt)
	if err != nil {
		return collab.Link{}, fmt.Errorf("store: add link: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return link, nil
	}
	existing, found, err := s.linkByNaturalKey(ctx, link)
	if err != nil {
		return collab.Link{}, err
	}
	if found {
		return existing, nil
	}
	// The only remaining conflict is an explicit id that already names a
	// different relation.
	return collab.Link{}, collabError(collab.ErrLinkConflict, collab.CodeLinkConflict, "add_link",
		"link id names a different relation")
}

// linkByNaturalKey resolves the relation's natural identity.
func (s *Store) linkByNaturalKey(ctx context.Context, link collab.Link) (collab.Link, bool, error) {
	row, err := scanLink(s.db.QueryRow(ctx, `
		SELECT `+linkColumns+`
		  FROM superagent_links
		 WHERE tenant_id = $1
		   AND COALESCE(work_item_id, '00000000-0000-0000-0000-000000000000'::uuid)
		       = COALESCE($2, '00000000-0000-0000-0000-000000000000'::uuid)
		   AND kind = $3 AND from_type = $4 AND from_id = $5 AND to_type = $6 AND to_id = $7`,
		link.TenantID, nullableUUID(link.WorkItemID), string(link.Kind),
		string(link.From.Type), link.From.ID, string(link.To.Type), link.To.ID))
	if errors.Is(err, storage.ErrNotFound) {
		return collab.Link{}, false, nil
	}
	if err != nil {
		return collab.Link{}, false, fmt.Errorf("store: read link by relation: %w", err)
	}
	return row, true, nil
}

// GetLink reads one link under the tenant boundary.
func (s *Store) GetLink(ctx context.Context, tenantID, linkID uuid.UUID) (collab.Link, error) {
	row, err := scanLink(s.db.QueryRow(ctx,
		`SELECT `+linkColumns+` FROM superagent_links WHERE tenant_id = $1 AND link_id = $2`,
		tenantID, linkID))
	if errors.Is(err, storage.ErrNotFound) {
		return collab.Link{}, collabError(collab.ErrLinkNotFound, collab.CodeLinkNotFound, "get_link", "link not found")
	}
	if err != nil {
		return collab.Link{}, fmt.Errorf("store: get link: %w", err)
	}
	return row, nil
}

// ListLinks returns the relations hosted by one WorkItem plus the relations
// whose either endpoint is that WorkItem. A cross-WorkItem relation is
// therefore readable from both sides without duplicating the row.
func (s *Store) ListLinks(ctx context.Context, tenantID, workItemID uuid.UUID) ([]collab.Link, error) {
	rows, err := s.db.Query(ctx, `
		SELECT `+linkColumns+`
		  FROM superagent_links
		 WHERE tenant_id = $1
		   AND (work_item_id = $2
		        OR (from_type = 'work_item' AND from_id = $3)
		        OR (to_type = 'work_item' AND to_id = $3))
		 ORDER BY created_at ASC, link_id ASC`, tenantID, workItemID, workItemID.String())
	if err != nil {
		return nil, fmt.Errorf("store: list links: %w", err)
	}
	defer rows.Close()
	out := make([]collab.Link, 0)
	for rows.Next() {
		link, err := scanLink(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan link: %w", err)
		}
		out = append(out, link)
	}
	return out, rows.Err()
}

func scanLink(row workItemScanner) (collab.Link, error) {
	var link collab.Link
	var itemID uuid.NullUUID
	if err := row.Scan(&link.TenantID, &link.ID, &itemID, &link.Kind,
		&link.From.Type, &link.From.ID, &link.To.Type, &link.To.ID, &link.CreatedAt); err != nil {
		return collab.Link{}, err
	}
	if itemID.Valid {
		link.WorkItemID = itemID.UUID
	}
	return link, nil
}

// --- Source inbox and cursor ---------------------------------------------

// SourceEventSeen reports whether the event was consumed.
func (s *Store) SourceEventSeen(ctx context.Context, tenantID uuid.UUID, sourceID, eventID string) (bool, error) {
	var exists bool
	if err := s.db.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM superagent_source_events
			 WHERE tenant_id = $1 AND source_id = $2 AND event_id = $3
		)`, tenantID, sourceID, eventID).Scan(&exists); err != nil {
		return false, fmt.Errorf("store: source event seen: %w", err)
	}
	return exists, nil
}

// RecordSourceEvent inserts the seen fact once. A duplicate is a no-op.
func (s *Store) RecordSourceEvent(ctx context.Context, event superagent.SeenEvent) error {
	if event.TenantID == uuid.Nil || event.SourceID == "" || event.EventID == "" {
		return collabError(collab.ErrTenantRequired, collab.CodeTenantRequired, "record_source_event", "tenant, source and event ids are required")
	}
	if event.CreatedAt.IsZero() {
		event.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.Exec(ctx, `
		INSERT INTO superagent_source_events
		    (tenant_id, source_id, event_id, kind, actor_id, thread_id, payload, decision, work_item_id, received_at, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8,$9,$10,$11)
		ON CONFLICT (tenant_id, source_id, event_id) DO NOTHING`,
		event.TenantID, event.SourceID, event.EventID, event.Kind, event.ActorID, event.ThreadID,
		rawInput(event.Payload), event.Decision, nullableUUID(event.WorkItemID), event.ReceivedAt, event.CreatedAt)
	if err != nil {
		return fmt.Errorf("store: record source event: %w", err)
	}
	return nil
}

// GetSourceCursor returns the durable read position ("" when none exists).
func (s *Store) GetSourceCursor(ctx context.Context, tenantID uuid.UUID, sourceID string) (string, error) {
	var cursor string
	err := s.db.QueryRow(ctx, `
		SELECT cursor FROM superagent_source_cursors WHERE tenant_id = $1 AND source_id = $2`,
		tenantID, sourceID).Scan(&cursor)
	if errors.Is(err, storage.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: get source cursor: %w", err)
	}
	return cursor, nil
}

// SetSourceCursor upserts the read position.
func (s *Store) SetSourceCursor(ctx context.Context, tenantID uuid.UUID, sourceID, cursor string) error {
	if tenantID == uuid.Nil || sourceID == "" {
		return collabError(collab.ErrTenantRequired, collab.CodeTenantRequired, "set_source_cursor", "tenant and source ids are required")
	}
	_, err := s.db.Exec(ctx, `
		INSERT INTO superagent_source_cursors (tenant_id, source_id, cursor, updated_at)
		VALUES ($1,$2,$3,now())
		ON CONFLICT (tenant_id, source_id) DO UPDATE SET cursor = EXCLUDED.cursor, updated_at = now()`,
		tenantID, sourceID, cursor)
	if err != nil {
		return fmt.Errorf("store: set source cursor: %w", err)
	}
	return nil
}

// --- Subscriptions --------------------------------------------------------

// CreateSubscription adds a Ticket ↔ Thread subscription. The unique thread key
// makes a repeated call return the original row.
func (s *Store) CreateSubscription(ctx context.Context, subscription superagent.Subscription) (superagent.Subscription, error) {
	if subscription.TenantID == uuid.Nil || subscription.WorkItemID == uuid.Nil || !subscription.Thread.Valid() {
		return superagent.Subscription{}, collabError(collab.ErrTenantRequired, collab.CodeTenantRequired, "create_subscription", "tenant, work item and thread are required")
	}
	if subscription.ID == uuid.Nil {
		subscription.ID = uuid.New()
	}
	now := time.Now().UTC()
	if subscription.CreatedAt.IsZero() {
		subscription.CreatedAt = now
	}
	subscription.UpdatedAt = now
	row := s.db.QueryRow(ctx, `
		INSERT INTO superagent_subscriptions
		    (tenant_id, subscription_id, work_item_id, source_id, thread_kind, thread_id, active, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (tenant_id, work_item_id, source_id, thread_id) DO NOTHING
		RETURNING tenant_id, subscription_id, work_item_id, source_id, thread_kind, thread_id, active, created_at, updated_at`,
		subscription.TenantID, subscription.ID, subscription.WorkItemID, subscription.Thread.Source,
		subscription.Thread.Kind, subscription.Thread.ID, subscription.Active, subscription.CreatedAt, subscription.UpdatedAt)
	stored, err := scanSubscription(row)
	if errors.Is(err, storage.ErrNotFound) {
		return s.subscriptionByThread(ctx, subscription.TenantID, subscription.WorkItemID, subscription.Thread)
	}
	if err != nil {
		return superagent.Subscription{}, fmt.Errorf("store: create subscription: %w", err)
	}
	return stored, nil
}

func (s *Store) subscriptionByThread(ctx context.Context, tenantID, workItemID uuid.UUID, thread superagent.ThreadRef) (superagent.Subscription, error) {
	row := s.db.QueryRow(ctx, `
		SELECT tenant_id, subscription_id, work_item_id, source_id, thread_kind, thread_id, active, created_at, updated_at
		  FROM superagent_subscriptions
		 WHERE tenant_id = $1 AND work_item_id = $2 AND source_id = $3 AND thread_id = $4`,
		tenantID, workItemID, thread.Source, thread.ID)
	stored, err := scanSubscription(row)
	if err != nil {
		return superagent.Subscription{}, fmt.Errorf("store: read idempotent subscription: %w", err)
	}
	return stored, nil
}

// UpdateSubscription replaces the active state of a subscription.
func (s *Store) UpdateSubscription(ctx context.Context, subscription superagent.Subscription) (superagent.Subscription, error) {
	row := s.db.QueryRow(ctx, `
		UPDATE superagent_subscriptions
		   SET active = $3, thread_kind = $4, updated_at = now()
		 WHERE tenant_id = $1 AND subscription_id = $2
		RETURNING tenant_id, subscription_id, work_item_id, source_id, thread_kind, thread_id, active, created_at, updated_at`,
		subscription.TenantID, subscription.ID, subscription.Active, subscription.Thread.Kind)
	stored, err := scanSubscription(row)
	if errors.Is(err, storage.ErrNotFound) {
		return superagent.Subscription{}, fmt.Errorf("store: subscription not found")
	}
	if err != nil {
		return superagent.Subscription{}, fmt.Errorf("store: update subscription: %w", err)
	}
	return stored, nil
}

// ListSubscriptions lists one ticket's subscriptions.
func (s *Store) ListSubscriptions(ctx context.Context, tenantID, workItemID uuid.UUID) ([]superagent.Subscription, error) {
	return s.listSubscriptions(ctx, `
		SELECT tenant_id, subscription_id, work_item_id, source_id, thread_kind, thread_id, active, created_at, updated_at
		  FROM superagent_subscriptions
		 WHERE tenant_id = $1 AND work_item_id = $2
		 ORDER BY created_at ASC, subscription_id ASC`, tenantID, workItemID)
}

// ListThreadSubscriptions lists active subscriptions to one thread.
func (s *Store) ListThreadSubscriptions(ctx context.Context, tenantID uuid.UUID, thread superagent.ThreadRef) ([]superagent.Subscription, error) {
	return s.listSubscriptions(ctx, `
		SELECT tenant_id, subscription_id, work_item_id, source_id, thread_kind, thread_id, active, created_at, updated_at
		  FROM superagent_subscriptions
		 WHERE tenant_id = $1 AND source_id = $2 AND thread_id = $3 AND active
		 ORDER BY created_at ASC, subscription_id ASC`, tenantID, thread.Source, thread.ID)
}

func (s *Store) listSubscriptions(ctx context.Context, query string, args ...any) ([]superagent.Subscription, error) {
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list subscriptions: %w", err)
	}
	defer rows.Close()
	out := make([]superagent.Subscription, 0)
	for rows.Next() {
		subscription, err := scanSubscription(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, subscription)
	}
	return out, rows.Err()
}

func scanSubscription(row workItemScanner) (superagent.Subscription, error) {
	var subscription superagent.Subscription
	if err := row.Scan(&subscription.TenantID, &subscription.ID, &subscription.WorkItemID,
		&subscription.Thread.Source, &subscription.Thread.Kind, &subscription.Thread.ID,
		&subscription.Active, &subscription.CreatedAt, &subscription.UpdatedAt); err != nil {
		return superagent.Subscription{}, fmt.Errorf("store: scan subscription: %w", err)
	}
	return subscription, nil
}

// --- Outbox ---------------------------------------------------------------

// EnqueueOutbox inserts one durable message. A repeated idempotency key returns
// the original row, including a terminal one.
func (s *Store) EnqueueOutbox(ctx context.Context, message superagent.OutboxMessage) (superagent.OutboxMessage, error) {
	if message.TenantID == uuid.Nil || message.ChannelID == "" {
		return superagent.OutboxMessage{}, collabError(collab.ErrTenantRequired, collab.CodeTenantRequired, "enqueue_outbox", "tenant and channel are required")
	}
	if message.ID == uuid.Nil {
		message.ID = uuid.New()
	}
	now := time.Now().UTC()
	if message.CreatedAt.IsZero() {
		message.CreatedAt = now
	}
	if message.NextAttemptAt.IsZero() {
		message.NextAttemptAt = now
	}
	if message.Status == "" {
		message.Status = superagent.OutboxPending
	}
	message.UpdatedAt = now
	row := s.db.QueryRow(ctx, `
		INSERT INTO superagent_outbox
		    (tenant_id, message_id, work_item_id, attention_id, channel_id, thread_kind, thread_id,
		     body, data, idempotency_key, status, attempts, next_attempt_at, last_error, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb,$10,$11,$12,$13,$14,$15,$16)
		ON CONFLICT (tenant_id, idempotency_key)
		    WHERE idempotency_key <> '' DO NOTHING
		RETURNING tenant_id, message_id, work_item_id, attention_id, channel_id, thread_kind, thread_id,
		          body, data, idempotency_key, status, attempts, next_attempt_at, last_error, created_at, updated_at`,
		message.TenantID, message.ID, nullableUUID(message.WorkItemID), nullableUUID(message.AttentionID),
		message.ChannelID, message.Thread.Kind, message.Thread.ID, message.Text, rawInput(message.Data),
		message.IdempotencyKey, string(message.Status), message.Attempts, message.NextAttemptAt,
		message.LastError, message.CreatedAt, message.UpdatedAt)
	stored, err := scanOutbox(row)
	if errors.Is(err, storage.ErrNotFound) && message.IdempotencyKey != "" {
		return s.outboxByIdempotency(ctx, message.TenantID, message.IdempotencyKey)
	}
	if err != nil {
		return superagent.OutboxMessage{}, fmt.Errorf("store: enqueue outbox: %w", err)
	}
	return stored, nil
}

func (s *Store) outboxByIdempotency(ctx context.Context, tenantID uuid.UUID, key string) (superagent.OutboxMessage, error) {
	row := s.db.QueryRow(ctx, `
		SELECT tenant_id, message_id, work_item_id, attention_id, channel_id, thread_kind, thread_id,
		       body, data, idempotency_key, status, attempts, next_attempt_at, last_error, created_at, updated_at
		  FROM superagent_outbox WHERE tenant_id = $1 AND idempotency_key = $2`, tenantID, key)
	stored, err := scanOutbox(row)
	if err != nil {
		return superagent.OutboxMessage{}, fmt.Errorf("store: read idempotent outbox: %w", err)
	}
	return stored, nil
}

// ListOutbox lists one tenant's messages in one state, oldest first.
func (s *Store) ListOutbox(ctx context.Context, tenantID uuid.UUID, status superagent.OutboxStatus, limit int) ([]superagent.OutboxMessage, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(ctx, `
		SELECT tenant_id, message_id, work_item_id, attention_id, channel_id, thread_kind, thread_id,
		       body, data, idempotency_key, status, attempts, next_attempt_at, last_error, created_at, updated_at
		  FROM superagent_outbox
		 WHERE tenant_id = $1 AND ($2 = '' OR status = $2)
		 ORDER BY created_at ASC, message_id ASC
		 LIMIT $3`, tenantID, string(status), limit)
	if err != nil {
		return nil, fmt.Errorf("store: list outbox: %w", err)
	}
	defer rows.Close()
	out := make([]superagent.OutboxMessage, 0)
	for rows.Next() {
		message, err := scanOutbox(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, message)
	}
	return out, rows.Err()
}

// UpdateOutbox replaces the delivery state of one message.
func (s *Store) UpdateOutbox(ctx context.Context, message superagent.OutboxMessage) (superagent.OutboxMessage, error) {
	row := s.db.QueryRow(ctx, `
		UPDATE superagent_outbox
		   SET status = $3, attempts = $4, next_attempt_at = $5, last_error = $6, data = $7::jsonb, updated_at = now()
		 WHERE tenant_id = $1 AND message_id = $2
		RETURNING tenant_id, message_id, work_item_id, attention_id, channel_id, thread_kind, thread_id,
		          body, data, idempotency_key, status, attempts, next_attempt_at, last_error, created_at, updated_at`,
		message.TenantID, message.ID, string(message.Status), message.Attempts, message.NextAttemptAt,
		message.LastError, rawInput(message.Data))
	stored, err := scanOutbox(row)
	if errors.Is(err, storage.ErrNotFound) {
		return superagent.OutboxMessage{}, fmt.Errorf("store: outbox message not found")
	}
	if err != nil {
		return superagent.OutboxMessage{}, fmt.Errorf("store: update outbox: %w", err)
	}
	return stored, nil
}

func scanOutbox(row workItemScanner) (superagent.OutboxMessage, error) {
	var message superagent.OutboxMessage
	var workItemID, attentionID uuid.NullUUID
	var data []byte
	var status string
	if err := row.Scan(&message.TenantID, &message.ID, &workItemID, &attentionID, &message.ChannelID,
		&message.Thread.Kind, &message.Thread.ID, &message.Text, &data, &message.IdempotencyKey,
		&status, &message.Attempts, &message.NextAttemptAt, &message.LastError,
		&message.CreatedAt, &message.UpdatedAt); err != nil {
		return superagent.OutboxMessage{}, fmt.Errorf("store: scan outbox: %w", err)
	}
	message.Status = superagent.OutboxStatus(status)
	if workItemID.Valid {
		message.WorkItemID = workItemID.UUID
	}
	if attentionID.Valid {
		message.AttentionID = attentionID.UUID
	}
	message.Data = append(json.RawMessage(nil), data...)
	return message, nil
}

// --- Session index --------------------------------------------------------

// Session reads one Host-created session from the collab projection.
func (s *Store) Session(ctx context.Context, tenantID, sessionID uuid.UUID) (collab.SessionRef, error) {
	var ref collab.SessionRef
	var parentID, workItemID uuid.NullUUID
	var state string
	err := s.db.QueryRow(ctx, `
		SELECT tenant_id, session_id, parent_session_id, bot_id, mode_id, work_item_id, depth, state, created_at
		  FROM superagent_session_index WHERE tenant_id = $1 AND session_id = $2`,
		tenantID, sessionID).Scan(&ref.TenantID, &ref.SessionID, &parentID, &ref.BotID, &ref.ModeID,
		&workItemID, &ref.Depth, &state, &ref.CreatedAt)
	if errors.Is(err, storage.ErrNotFound) {
		return collab.SessionRef{}, collabError(collab.ErrSessionNotFound, collab.CodeSessionNotFound, "session", "session not found")
	}
	if err != nil {
		return collab.SessionRef{}, fmt.Errorf("store: get collab session: %w", err)
	}
	if parentID.Valid {
		ref.ParentSessionID = parentID.UUID
	}
	if workItemID.Valid {
		ref.WorkItemID = workItemID.UUID
	}
	ref.State = collab.SessionState(state)
	return ref, nil
}

// Put records one Host-created session. A duplicate is a contract violation,
// not an upsert: two launchers must not claim the same child.
func (s *Store) Put(ctx context.Context, ref collab.SessionRef) error {
	if ref.TenantID == uuid.Nil || ref.SessionID == uuid.Nil {
		return collabError(collab.ErrInvalidRequest, collab.CodeInvalidRequest, "put_session", "tenant and session are required")
	}
	if ref.CreatedAt.IsZero() {
		ref.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.Exec(ctx, `
		INSERT INTO superagent_session_index
		    (tenant_id, session_id, parent_session_id, bot_id, mode_id, work_item_id, depth, state, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,now())`,
		ref.TenantID, ref.SessionID, nullableUUID(ref.ParentSessionID), ref.BotID, ref.ModeID,
		nullableUUID(ref.WorkItemID), ref.Depth, string(ref.State), ref.CreatedAt)
	if err != nil {
		// The adapter classifies PostgreSQL unique violations as ErrConflict.
		if errors.Is(err, storage.ErrConflict) {
			return collabError(collab.ErrSessionExists, collab.CodeSessionExists, "put_session", "session is already tracked")
		}
		return fmt.Errorf("store: put collab session: %w", err)
	}
	return nil
}

// SetState updates one tracked session's state.
func (s *Store) SetState(ctx context.Context, tenantID, sessionID uuid.UUID, state collab.SessionState) error {
	tag, err := s.db.Exec(ctx, `
		UPDATE superagent_session_index SET state = $3, updated_at = now()
		 WHERE tenant_id = $1 AND session_id = $2`, tenantID, sessionID, string(state))
	if err != nil {
		return fmt.Errorf("store: set collab session state: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return collabError(collab.ErrSessionNotFound, collab.CodeSessionNotFound, "set_session_state", "session not found")
	}
	return nil
}

// SetWorkItem binds an existing tracked session to a work item (manual
// takeover of a pre-existing worker session).
func (s *Store) SetWorkItem(ctx context.Context, tenantID, sessionID, workItemID uuid.UUID) error {
	tag, err := s.db.Exec(ctx, `
		UPDATE superagent_session_index SET work_item_id = $3, updated_at = now()
		 WHERE tenant_id = $1 AND session_id = $2`,
		tenantID, sessionID, nullableUUID(workItemID))
	if err != nil {
		return fmt.Errorf("store: set collab session work item: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return collabError(collab.ErrSessionNotFound, collab.CodeSessionNotFound, "set_session_work_item", "session not found")
	}
	return nil
}

// Children lists a tracked session's direct children, oldest first. The cancel
// path resolves each child's live state with Session before acting.
func (s *Store) Children(ctx context.Context, tenantID, parentSessionID uuid.UUID) ([]collab.SessionRef, error) {
	rows, err := s.db.Query(ctx, `
		SELECT tenant_id, session_id, parent_session_id, bot_id, mode_id, work_item_id, depth, state, created_at
		  FROM superagent_session_index
		 WHERE tenant_id = $1 AND parent_session_id = $2
		 ORDER BY created_at, session_id`,
		tenantID, parentSessionID)
	if err != nil {
		return nil, fmt.Errorf("store: list collab session children: %w", err)
	}
	defer rows.Close()
	out := make([]collab.SessionRef, 0)
	for rows.Next() {
		var (
			ref                  collab.SessionRef
			parentID, workItemID uuid.NullUUID
			state                string
		)
		if err := rows.Scan(&ref.TenantID, &ref.SessionID, &parentID, &ref.BotID, &ref.ModeID,
			&workItemID, &ref.Depth, &state, &ref.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan collab session child: %w", err)
		}
		if parentID.Valid {
			ref.ParentSessionID = parentID.UUID
		}
		if workItemID.Valid {
			ref.WorkItemID = workItemID.UUID
		}
		ref.State = collab.SessionState(state)
		out = append(out, ref)
	}
	return out, rows.Err()
}

// InterruptActiveCollabSessions marks every active worker session of one mode
// as cancelled at boot. A restart kills the previous process's worker runners
// and watchers, so their durable index rows are stale; the orchestrator's
// Recover then fails those assignments and redispatches them. The orchestrator
// root session is excluded (its ModeID is empty, and keep is belt-and-braces).
func (s *Store) InterruptActiveCollabSessions(ctx context.Context, tenantID uuid.UUID, modeID string, keepSessionID uuid.UUID) (int, error) {
	if tenantID == uuid.Nil || modeID == "" {
		return 0, collabError(collab.ErrTenantRequired, collab.CodeTenantRequired, "interrupt_collab_sessions", "tenant and mode are required")
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE superagent_session_index
		   SET state = 'cancelled', updated_at = now()
		 WHERE tenant_id = $1 AND mode_id = $2 AND state = 'active'
		   AND session_id <> $3`,
		tenantID, modeID, nullableUUID(keepSessionID))
	if err != nil {
		return 0, fmt.Errorf("store: interrupt active collab sessions: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

// ActiveChildren counts one parent's active children.
func (s *Store) ActiveChildren(ctx context.Context, tenantID, parentSessionID uuid.UUID) (int, error) {
	var count int
	if err := s.db.QueryRow(ctx, `
		SELECT count(*) FROM superagent_session_index
		 WHERE tenant_id = $1 AND parent_session_id = $2 AND state = 'active'`,
		tenantID, parentSessionID).Scan(&count); err != nil {
		return 0, fmt.Errorf("store: count active children: %w", err)
	}
	return count, nil
}

// ActiveInMode counts one tenant's active sessions in a mode.
func (s *Store) ActiveInMode(ctx context.Context, tenantID uuid.UUID, modeID string) (int, error) {
	var count int
	if err := s.db.QueryRow(ctx, `
		SELECT count(*) FROM superagent_session_index
		 WHERE tenant_id = $1 AND mode_id = $2 AND state = 'active'`,
		tenantID, modeID).Scan(&count); err != nil {
		return 0, fmt.Errorf("store: count active mode sessions: %w", err)
	}
	return count, nil
}

// ListAttentionsByStatus lists the newest attention rows in the named states
// (all states for an empty list), newest first, bounded by limit. modeID limits
// the scan to this collaboration mode (empty means every mode). The answer
// recovery scan uses one indexed query instead of walking every ticket.
func (s *Store) ListAttentionsByStatus(ctx context.Context, tenantID uuid.UUID, modeID string, limit int, statuses ...collab.AttentionStatus) ([]collab.Attention, error) {
	values := make([]string, 0, len(statuses))
	for _, status := range statuses {
		values = append(values, string(status))
	}
	if limit <= 0 {
		limit = 200
	}
	query := `
		SELECT tenant_id, attention_id, work_item_id, assignment_id, mode_id, session_id, request_id,
		       kind, prompt, options, allow_free_text, route, channel, status, answer, created_at, deadline
		  FROM superagent_attentions
		 WHERE tenant_id = $1
		   AND (cardinality($2::text[]) = 0 OR status = ANY($2::text[]))
		   AND ($3 = '' OR mode_id = $3)
		 ORDER BY created_at DESC, attention_id DESC
		 LIMIT $4`
	args := []any{tenantID, values, modeID, limit}
	if s.kind == pluginstorage.KindSQLite {
		args = []any{tenantID}
		clause := ""
		if len(values) > 0 {
			placeholders := make([]string, len(values))
			for index, value := range values {
				placeholders[index] = fmt.Sprintf("$%d", index+2)
				args = append(args, value)
			}
			clause = " AND status IN (" + strings.Join(placeholders, ",") + ")"
		}
		modeParam := len(args) + 1
		args = append(args, modeID)
		limitParam := len(args) + 1
		args = append(args, limit)
		query = fmt.Sprintf(`
		SELECT tenant_id, attention_id, work_item_id, assignment_id, mode_id, session_id, request_id,
		       kind, prompt, options, allow_free_text, route, channel, status, answer, created_at, deadline
		  FROM superagent_attentions
		 WHERE tenant_id = $1%s
		   AND ($%d = '' OR mode_id = $%d)
		 ORDER BY created_at DESC, attention_id DESC
		 LIMIT $%d`, clause, modeParam, modeParam, limitParam)
	}
	return s.listAttentions(ctx, query, args...)
}

// AcquireWriterLease takes this tenant's super-agent queue writer lease.
//
// On PostgreSQL the lease is a session-scoped advisory lock on a dedicated
// pooled connection for the process lifetime: a second process gets
// ErrWriterLeaseHeld and fails closed (it never polls or delivers), and a
// crashed process's lock is released with its connection. No row is written.
//
// On SQLite the namespace has no cross-process primitive, so the lease is
// process-local: a second store handle in this process is refused, while
// another process is not excluded (the SQLite profile is one process per file
// set). The namespace reports CrossProcessLeases=false; the lease never claims
// otherwise.
func (s *Store) AcquireWriterLease(ctx context.Context, tenantID uuid.UUID) (superagent.WriterLease, error) {
	if tenantID == uuid.Nil {
		return nil, collabError(collab.ErrTenantRequired, collab.CodeTenantRequired, "acquire_writer_lease", "tenant is required")
	}
	if s.kind == pluginstorage.KindSQLite {
		return s.acquireLocalWriterLease(tenantID)
	}
	if s.rawDB == nil {
		return nil, fmt.Errorf("store: acquire writer lease: no database pool")
	}
	key := superagentWriterLockKey(s.scope, tenantID)
	conn, err := s.rawDB.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: acquire writer lease connection: %w", err)
	}
	var locked bool
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", key).Scan(&locked); err != nil {
		conn.Release()
		return nil, fmt.Errorf("store: acquire writer lease: %w", err)
	}
	if !locked {
		conn.Release()
		return nil, superagent.ErrWriterLeaseHeld
	}
	return &superagentWriterLease{conn: conn, key: key}, nil
}

// Close releases process-local leases this handle still holds. It never closes
// the namespace (the provider owns that). It is safe on a nil receiver.
func (s *Store) Close() {
	if s == nil {
		return
	}
	s.leaseMu.Lock()
	defer s.leaseMu.Unlock()
	for tenantID := range s.held {
		processLeases.release(s.scope, tenantID)
	}
	s.held = make(map[uuid.UUID]struct{})
}

// processLeases is the process-wide SQLite writer lease registry. The scope is
// the namespace identity (SQLite file path), so two Store handles over the same
// file in one process exclude each other even though the namespace cannot
// exclude another process.
var processLeases = &localLeaseRegistry{scopes: make(map[string]map[uuid.UUID]struct{})}

type localLeaseRegistry struct {
	mu     sync.Mutex
	scopes map[string]map[uuid.UUID]struct{}
}

func (r *localLeaseRegistry) acquire(scope string, tenantID uuid.UUID) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	held := r.scopes[scope]
	if held == nil {
		held = make(map[uuid.UUID]struct{})
		r.scopes[scope] = held
	}
	if _, exists := held[tenantID]; exists {
		return false
	}
	held[tenantID] = struct{}{}
	return true
}

func (r *localLeaseRegistry) holds(scope string, tenantID uuid.UUID) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, held := r.scopes[scope][tenantID]
	return held
}

func (r *localLeaseRegistry) clearScope(scope string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.scopes, scope)
}

func (r *localLeaseRegistry) release(scope string, tenantID uuid.UUID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if held := r.scopes[scope]; held != nil {
		delete(held, tenantID)
		if len(held) == 0 {
			delete(r.scopes, scope)
		}
	}
}

func (s *Store) acquireLocalWriterLease(tenantID uuid.UUID) (superagent.WriterLease, error) {
	if !processLeases.acquire(s.scope, tenantID) {
		return nil, superagent.ErrWriterLeaseHeld
	}
	s.leaseMu.Lock()
	if s.held == nil {
		s.held = make(map[uuid.UUID]struct{})
	}
	s.held[tenantID] = struct{}{}
	s.leaseMu.Unlock()
	return &localWriterLease{scope: s.scope, tenantID: tenantID, store: s}, nil
}

type localWriterLease struct {
	mu       sync.Mutex
	scope    string
	tenantID uuid.UUID
	store    *Store
	released bool
}

func (l *localWriterLease) Healthy(context.Context) error {
	if l == nil {
		return superagent.ErrWriterLeaseHeld
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.released || !processLeases.holds(l.scope, l.tenantID) {
		return superagent.ErrWriterLeaseHeld
	}
	return nil
}

func (l *localWriterLease) Release(context.Context) error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.released {
		return nil
	}
	l.released = true
	processLeases.release(l.scope, l.tenantID)
	if l.store != nil {
		l.store.leaseMu.Lock()
		delete(l.store.held, l.tenantID)
		l.store.leaseMu.Unlock()
	}
	return nil
}

// superagentWriterLockKey is a stable 64-bit key per namespace and tenant. The
// advisory lock space is shared by the whole database, so the namespace
// identity separates two projects' superagent schemas (and this lock from the
// MCP OAuth session locks).
func superagentWriterLockKey(scope string, tenantID uuid.UUID) int64 {
	hash := fnv.New64a()
	_, _ = hash.Write([]byte("keel.superagent.writer|" + scope + "|" + tenantID.String()))
	return int64(hash.Sum64())
}

type superagentWriterLease struct {
	// mu serializes Healthy/Release: they share one checked-out connection, and
	// Run's per-round check can overlap an API write's check.
	mu   sync.Mutex
	conn storage.Conn
	key  int64
}

// Healthy proves the lease still owns its advisory lock. A held connection that
// the server killed (restart/failover) answers the round trip with an error; the
// caller must then stop writing. SELECT 1 is sufficient because a session-level
// advisory lock is only released by that session ending or an explicit unlock,
// and this lease never unlocks before Release.
func (l *superagentWriterLease) Healthy(ctx context.Context) error {
	if l == nil {
		return superagent.ErrWriterLeaseHeld
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.conn == nil {
		return superagent.ErrWriterLeaseHeld
	}
	var one int
	if err := l.conn.QueryRow(ctx, "SELECT 1").Scan(&one); err != nil {
		return fmt.Errorf("%w: lease connection is unhealthy: %v", superagent.ErrWriterLeaseHeld, err)
	}
	return nil
}

// Release unlocks the advisory lock and returns the connection. A failed unlock
// destroys the connection instead of pooling it, so a lock can never leak to a
// later holder. Destroying a connection is a PostgreSQL adapter operation (the
// contract has no Hijack); the constructor's CrossProcessLeases gate is what
// makes this lease unreachable on a backend without one.
func (l *superagentWriterLease) Release(context.Context) error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.conn == nil {
		return nil
	}
	conn := l.conn
	l.conn = nil
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var unlocked bool
	err := conn.QueryRow(ctx, "SELECT pg_advisory_unlock($1)", l.key).Scan(&unlocked)
	if err == nil && unlocked {
		conn.Release()
		return nil
	}
	if raw, ok := pgadapter.UnwrapConn(conn); ok {
		if hijacked := raw.Hijack(); hijacked != nil {
			_ = hijacked.Close(context.Background())
		}
	} else {
		// A non-PostgreSQL adapter that somehow declared the lease capability
		// cannot be destroyed through the contract; return it rather than leak it.
		conn.Release()
	}
	if err != nil {
		return fmt.Errorf("store: release writer lease: %w", err)
	}
	return fmt.Errorf("store: writer lease was not held at release")
}

func collabError(kind error, code collab.ErrorCode, operation, detail string) *collab.Error {
	return &collab.Error{Kind: kind, Code: code, Operation: operation, Detail: detail}
}

// nullableUUID stores the zero uuid as SQL NULL: the superagent tables use NULL
// for "no owner/session" so a partial index and a FK can tell the two apart.
func nullableUUID(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}
