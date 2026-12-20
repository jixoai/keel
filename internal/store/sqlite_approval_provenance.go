// Approval provenance on SQLite (tenant schema v6).
//
// Every row lives in the owning tenant's file and every statement carries
// tenant_id. UUIDs and the bounded request context are TEXT, validated/escape
// are INTEGER 0/1, and the four lifecycle instants are INTEGER Unix
// microseconds (nullable except updated_at). The columns, defaults and status
// set mirror PostgreSQL's approval_provenance, so the PostgreSQL SQL in
// approval_provenance.go and this file answer the same contract
// (internal/approval.Store).
//
// No operation spans files: Create/Get/List/Save resolve exactly one tenant
// file and issue one statement (Create's follow-up read is the same file).

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
)

// sqliteApprovalProvenanceColumns quotes "escape": ESCAPE is a reserved SQLite
// keyword, so the column (which keeps PostgreSQL's name) must be an identifier.
const sqliteApprovalProvenanceColumns = `tenant_id, session_id, decision_id, kind, mode, status,
	option_id, answer_text, validated, "escape", actor, channel, context,
	run_id, attempt_id, closed_reason,
	opened_at, delivered_at, answered_at, updated_at`

func (b *sqliteBackend) createApprovalProvenance(ctx context.Context, row ApprovalProvenanceRow) (ApprovalProvenanceRow, bool, error) {
	var created bool
	err := b.withTenantWrite(ctx, row.TenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`INSERT INTO approval_provenance
			   (tenant_id, session_id, decision_id, kind, mode, status, option_id, answer_text,
			    validated, "escape", actor, channel, context, run_id, attempt_id, closed_reason,
			    opened_at, delivered_at, answered_at, updated_at)
			 VALUES (?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?13,?14,?15,?16,?17,?18,?19,?20)
			 ON CONFLICT (tenant_id, session_id, decision_id) DO NOTHING`,
			row.TenantID.String(), row.SessionID.String(), row.DecisionID.String(), row.Kind,
			row.Mode, row.Status, row.OptionID, row.Text, boolToInt64(row.Validated),
			boolToInt64(row.Escape), row.Actor, row.Channel, string(approvalContextJSON(row.Context)),
			nullableUUIDString(row.RunID), nullableUUIDString(row.AttemptID), row.ClosedReason,
			nullableMicros(row.OpenedAt), nullableMicros(row.DeliveredAt), nullableMicros(row.AnsweredAt),
			row.UpdatedAt.UnixMicro())
		if err != nil {
			return fmt.Errorf("store: create approval provenance: %w", err)
		}
		created = tag.RowsAffected() == 1
		return nil
	})
	if err != nil {
		return ApprovalProvenanceRow{}, false, err
	}
	stored, err := b.getApprovalProvenance(ctx, row.TenantID, row.SessionID, row.DecisionID)
	if err != nil {
		return ApprovalProvenanceRow{}, false, err
	}
	return stored, created, nil
}

func (b *sqliteBackend) getApprovalProvenance(ctx context.Context, tenantID, sessionID, decisionID uuid.UUID) (ApprovalProvenanceRow, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return ApprovalProvenanceRow{}, fmt.Errorf("store: get approval provenance: %w", err)
	}
	defer release()
	row, err := scanSQLiteApprovalProvenance(db.QueryRow(ctx,
		`SELECT `+sqliteApprovalProvenanceColumns+`
		   FROM approval_provenance
		  WHERE tenant_id = ?1 AND session_id = ?2 AND decision_id = ?3`,
		tenantID.String(), sessionID.String(), decisionID.String()))
	if errors.Is(err, ErrNotFound) {
		return ApprovalProvenanceRow{}, ErrNotFound
	}
	if err != nil {
		return ApprovalProvenanceRow{}, fmt.Errorf("store: get approval provenance: %w", err)
	}
	return row, nil
}

func (b *sqliteBackend) listApprovalProvenance(ctx context.Context, tenantID, sessionID uuid.UUID) ([]ApprovalProvenanceRow, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("store: list approval provenance: %w", err)
	}
	defer release()
	rows, err := db.Query(ctx,
		`SELECT `+sqliteApprovalProvenanceColumns+`
		   FROM approval_provenance
		  WHERE tenant_id = ?1 AND session_id = ?2
		  ORDER BY updated_at DESC, decision_id DESC`,
		tenantID.String(), sessionID.String())
	if err != nil {
		return nil, fmt.Errorf("store: list approval provenance: %w", err)
	}
	defer rows.Close()
	out := make([]ApprovalProvenanceRow, 0)
	for rows.Next() {
		row, err := scanSQLiteApprovalProvenance(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan approval provenance: %w", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list approval provenance: %w", err)
	}
	return out, nil
}

func (b *sqliteBackend) saveApprovalProvenance(ctx context.Context, row ApprovalProvenanceRow) error {
	return b.withTenantWrite(ctx, row.TenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`UPDATE approval_provenance
			    SET kind = ?4, mode = ?5, status = ?6, option_id = ?7, answer_text = ?8,
			        validated = ?9, "escape" = ?10, actor = ?11, channel = ?12, context = ?13,
			        run_id = ?14, attempt_id = ?15, closed_reason = ?16,
			        opened_at = ?17, delivered_at = ?18, answered_at = ?19, updated_at = ?20
			  WHERE tenant_id = ?1 AND session_id = ?2 AND decision_id = ?3`,
			row.TenantID.String(), row.SessionID.String(), row.DecisionID.String(), row.Kind,
			row.Mode, row.Status, row.OptionID, row.Text, boolToInt64(row.Validated),
			boolToInt64(row.Escape), row.Actor, row.Channel, string(approvalContextJSON(row.Context)),
			nullableUUIDString(row.RunID), nullableUUIDString(row.AttemptID), row.ClosedReason,
			nullableMicros(row.OpenedAt), nullableMicros(row.DeliveredAt), nullableMicros(row.AnsweredAt),
			row.UpdatedAt.UnixMicro())
		if err != nil {
			return fmt.Errorf("store: save approval provenance: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
}

func scanSQLiteApprovalProvenance(row interface{ Scan(dest ...any) error }) (ApprovalProvenanceRow, error) {
	var (
		out                                ApprovalProvenanceRow
		rawTenant, rawSession, rawDecision string
		validated, escape                  int64
		rawContext                         string
		rawRun, rawAttempt                 sql.NullString
		closedReason                       string
		openedAt, deliveredAt, answeredAt  sql.NullInt64
		updatedAt                          int64
	)
	if err := row.Scan(&rawTenant, &rawSession, &rawDecision, &out.Kind, &out.Mode, &out.Status,
		&out.OptionID, &out.Text, &validated, &escape, &out.Actor, &out.Channel, &rawContext,
		&rawRun, &rawAttempt, &closedReason,
		&openedAt, &deliveredAt, &answeredAt, &updatedAt); err != nil {
		return ApprovalProvenanceRow{}, err
	}
	tenantID, err := uuid.Parse(rawTenant)
	if err != nil {
		return ApprovalProvenanceRow{}, fmt.Errorf("approval provenance has an invalid tenant id %q: %w", rawTenant, err)
	}
	sessionID, err := uuid.Parse(rawSession)
	if err != nil {
		return ApprovalProvenanceRow{}, fmt.Errorf("approval provenance has an invalid session id %q: %w", rawSession, err)
	}
	decisionID, err := uuid.Parse(rawDecision)
	if err != nil {
		return ApprovalProvenanceRow{}, fmt.Errorf("approval provenance has an invalid decision id %q: %w", rawDecision, err)
	}
	out.TenantID = tenantID
	out.SessionID = sessionID
	out.DecisionID = decisionID
	if rawRun.Valid && rawRun.String != "" {
		runID, err := uuid.Parse(rawRun.String)
		if err != nil || runID == uuid.Nil {
			return ApprovalProvenanceRow{}, fmt.Errorf("approval provenance has an invalid run id %q", rawRun.String)
		}
		out.RunID = &runID
	}
	if rawAttempt.Valid && rawAttempt.String != "" {
		attemptID, err := uuid.Parse(rawAttempt.String)
		if err != nil || attemptID == uuid.Nil {
			return ApprovalProvenanceRow{}, fmt.Errorf("approval provenance has an invalid attempt id %q", rawAttempt.String)
		}
		out.AttemptID = &attemptID
	}
	out.ClosedReason = closedReason
	out.Validated = validated != 0
	out.Escape = escape != 0
	out.Context = json.RawMessage(rawContext)
	out.OpenedAt = microPointer(openedAt)
	out.DeliveredAt = microPointer(deliveredAt)
	out.AnsweredAt = microPointer(answeredAt)
	out.UpdatedAt = microTime(updatedAt)
	return out, nil
}

// nullableUUIDString renders a nullable UUID reference as SQLite TEXT.
func nullableUUIDString(id *uuid.UUID) any {
	if id == nil || *id == uuid.Nil {
		return nil
	}
	return id.String()
}

// boolToInt64 is the SQLite representation of the PostgreSQL boolean columns.
func boolToInt64(value bool) int64 {
	if value {
		return 1
	}
	return 0
}

// microPointer converts a nullable INTEGER Unix-microsecond column to a time.
func microPointer(value sql.NullInt64) *time.Time {
	if !value.Valid {
		return nil
	}
	at := microTime(value.Int64)
	return &at
}
