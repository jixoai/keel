// Approval provenance: the durable audit row behind the `approve` aggregate
// tool (change keel-harness-v2, requirement "通知与审批是持久事实").
//
// internal/approval owns the record vocabulary and the lifecycle; this file
// owns the SQL for both backends. The package's SQLiteStore is a thin
// adapter over these methods, so approval never holds a PostgreSQL pool and the
// same code runs on PostgreSQL and on a SQLite tenant file.
//
// PostgreSQL keeps the exact previous statements: jsonb context normalized to
// '{}' for an empty map, ON CONFLICT DO NOTHING on the decision key,
// updated_at DESC / decision_id DESC listing and the same error sentinels.
// SQLite stores the same values in the tenant file (TEXT UUID/JSON, INTEGER
// Unix microseconds, tenant v6; sqlite_approval_provenance.go) and every query
// carries tenant_id.

package store

import (
	"context"
	"encoding/json"

	"fmt"
	"time"

	"github.com/google/uuid"
)

// ApprovalProvenanceRow is one approval question's durable provenance.
type ApprovalProvenanceRow struct {
	TenantID   uuid.UUID
	SessionID  uuid.UUID
	DecisionID uuid.UUID
	Kind       string
	Mode       string
	// Status is one of open, answered, timed_out, cancelled.
	Status   string
	OptionID string
	// Text is the free-text answer (the answer_text column).
	Text string
	// Validated is true when the answer stayed inside the declared answer space.
	Validated bool
	// Escape records the "other" free-text escape.
	Escape  bool
	Actor   string
	Channel string
	// Context is the bounded request context as a JSON object. An empty value
	// is stored as '{}', exactly like the previous approval package did.
	Context json.RawMessage
	// RunID/AttemptID are historical execution references (no FK): retention
	// may remove the Run while provenance keeps its own audit window. They let a
	// target-scoped stop cancel only that Run's open approvals.
	RunID     *uuid.UUID
	AttemptID *uuid.UUID
	// ClosedReason explains a timed_out/cancelled terminal transition.
	ClosedReason string
	OpenedAt     *time.Time
	DeliveredAt  *time.Time
	AnsweredAt   *time.Time
	UpdatedAt    time.Time
}

const approvalProvenanceColumns = `tenant_id, session_id, decision_id, kind, mode, status,
	option_id, answer_text, validated, escape, actor, channel, context,
	run_id, attempt_id, closed_reason,
	opened_at, delivered_at, answered_at, updated_at`

// CreateApprovalProvenance inserts a row unless the decision already has one.
// It returns the stored row (the existing one on conflict) and whether this
// call inserted it.
func (s *Store) CreateApprovalProvenance(ctx context.Context, row ApprovalProvenanceRow) (ApprovalProvenanceRow, bool, error) {

	return s.sqlite.createApprovalProvenance(ctx, row)

}

// GetApprovalProvenance reads one row. A foreign tenant's row and a missing
// row are indistinguishable and return ErrNotFound.
func (s *Store) GetApprovalProvenance(ctx context.Context, tenantID, sessionID, decisionID uuid.UUID) (ApprovalProvenanceRow, error) {

	return s.sqlite.getApprovalProvenance(ctx, tenantID, sessionID, decisionID)

}

// ListApprovalProvenance returns the session's rows, newest first. The tie
// breaker is decision_id DESC, matching the previous SQL.
func (s *Store) ListApprovalProvenance(ctx context.Context, tenantID, sessionID uuid.UUID) ([]ApprovalProvenanceRow, error) {

	return s.sqlite.listApprovalProvenance(ctx, tenantID, sessionID)

}

// SaveApprovalProvenance rewrites the mutable columns of an existing row.
func (s *Store) SaveApprovalProvenance(ctx context.Context, row ApprovalProvenanceRow) error {

	return s.sqlite.saveApprovalProvenance(ctx, row)

}

// scanApprovalProvenance reads the approval provenance column set from a
func scanApprovalProvenance(row interface{ Scan(dest ...any) error }) (ApprovalProvenanceRow, error) {
	var (
		out          ApprovalProvenanceRow
		rawContext   []byte
		rawRun       any
		rawAttempt   any
		closedReason string
	)
	if err := row.Scan(&out.TenantID, &out.SessionID, &out.DecisionID, &out.Kind, &out.Mode,
		&out.Status, &out.OptionID, &out.Text, &out.Validated, &out.Escape, &out.Actor,
		&out.Channel, &rawContext, &rawRun, &rawAttempt, &closedReason,
		&out.OpenedAt, &out.DeliveredAt, &out.AnsweredAt, &out.UpdatedAt); err != nil {
		return ApprovalProvenanceRow{}, err
	}
	if rawRun != nil {
		id, err := uuidFromAny(rawRun)
		if err != nil {
			return ApprovalProvenanceRow{}, fmt.Errorf("store: approval provenance has an invalid run id: %w", err)
		}
		if id != uuid.Nil {
			out.RunID = &id
		}
	}
	if rawAttempt != nil {
		id, err := uuidFromAny(rawAttempt)
		if err != nil {
			return ApprovalProvenanceRow{}, fmt.Errorf("store: approval provenance has an invalid attempt id: %w", err)
		}
		if id != uuid.Nil {
			out.AttemptID = &id
		}
	}
	out.ClosedReason = closedReason
	out.Context = append(json.RawMessage(nil), rawContext...)
	return out, nil
}

// approvalContextJSON normalizes an empty context to the jsonb object the
// previous approval package always wrote.
func approvalContextJSON(raw json.RawMessage) []byte {
	if len(raw) == 0 {
		return []byte("{}")
	}
	return raw
}
