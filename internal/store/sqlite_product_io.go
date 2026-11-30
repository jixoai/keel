package store

// SQLite implementations of the product input/delete seams: submissions
// (idempotent /input and /retry), session binding (selection projection) and
// archive (soft delete). All rows live in the tenant file, so every statement
// runs through the tenant boundary and carries tenant_id. The PostgreSQL
// queries stay in store.go for a PostgreSQL store.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

func (s *Store) archiveSessionSQLite(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, error) {
	var exists bool
	err := s.TenantTransaction(ctx, tenantID, func(tx storage.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE sessions SET archived_at = $3
			  WHERE tenant_id = $1 AND session_id = $2 AND archived_at IS NULL`,
			tenantID.String(), sessionID.String(), sqliteNowMicros())
		if err != nil {
			return err
		}
		if tag.RowsAffected() > 0 {
			exists = true
			return nil
		}
		var found int64
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM sessions WHERE tenant_id = $1 AND session_id = $2)`,
			tenantID.String(), sessionID.String()).Scan(&found); err != nil {
			return err
		}
		exists = found != 0
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("store: archive session: %w", err)
	}
	return exists, nil
}

func (s *Store) setSessionBindingSQLite(ctx context.Context, tenantID, sessionID uuid.UUID, botID, teamBotID string) (bool, error) {
	var (
		currentBot, currentTeam sql.NullString
		applied                 bool
	)
	err := s.TenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rowErr := q.QueryRow(ctx,
			`SELECT bot_id, team_bot_id FROM sessions WHERE tenant_id = $1 AND session_id = $2`,
			tenantID.String(), sessionID.String()).Scan(&currentBot, &currentTeam)
		if errors.Is(rowErr, storage.ErrNotFound) {
			return ErrNoSession
		}
		if rowErr != nil {
			return rowErr
		}
		if !currentBot.Valid || currentBot.String == "" {
			return nil
		}
		applied = (botID == "" || botID == currentBot.String) &&
			(teamBotID == "" || currentTeam.Valid && teamBotID == currentTeam.String)
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrNoSession) {
			return false, ErrNoSession
		}
		return false, fmt.Errorf("store: set session binding: %w", err)
	}
	return applied, nil
}

func (s *Store) getSessionBindingSQLite(ctx context.Context, tenantID, sessionID uuid.UUID) (SessionBinding, bool, error) {
	var (
		binding SessionBinding
		found   bool
	)
	err := s.TenantRead(ctx, tenantID, func(q TenantQuerier) error {
		var botID, teamID sql.NullString
		rowErr := q.QueryRow(ctx,
			`SELECT bot_id, team_bot_id FROM sessions WHERE tenant_id = $1 AND session_id = $2`,
			tenantID.String(), sessionID.String()).Scan(&botID, &teamID)
		if errors.Is(rowErr, storage.ErrNotFound) {
			return nil
		}
		if rowErr != nil {
			return rowErr
		}
		found = true
		if botID.Valid {
			binding.BotID = botID.String
		}
		if teamID.Valid {
			binding.TeamBotID = teamID.String
		}
		return nil
	})
	if err != nil {
		return SessionBinding{}, false, fmt.Errorf("store: get session binding: %w", err)
	}
	return binding, found, nil
}

func (s *Store) submissionOfSQLite(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string) (Submission, bool, error) {
	var (
		out   Submission
		id    string
		seq   sql.NullInt64
		found bool
	)
	err := s.TenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rowErr := q.QueryRow(ctx,
			`SELECT submission_id, seq, status FROM submissions
			  WHERE tenant_id = $1 AND session_id = $2 AND request_id = $3`,
			tenantID.String(), sessionID.String(), requestID).Scan(&id, &seq, &out.Status)
		if errors.Is(rowErr, storage.ErrNotFound) {
			return nil
		}
		if rowErr != nil {
			return rowErr
		}
		found = true
		return nil
	})
	if err != nil {
		return Submission{}, false, fmt.Errorf("store: read submission: %w", err)
	}
	if !found {
		return Submission{}, false, nil
	}
	parsed, parseErr := uuid.Parse(id)
	if parseErr != nil {
		return Submission{}, false, fmt.Errorf("store: read submission: parse id: %w", parseErr)
	}
	out.ID = parsed
	if seq.Valid {
		out.Seq = &seq.Int64
	}
	return out, true, nil
}

func (s *Store) submitSQLite(ctx context.Context, tenantID uuid.UUID, requestID string, sessionID, submissionID uuid.UUID) (Submission, bool, error) {
	var (
		out     Submission
		created bool
	)
	err := s.TenantTransaction(ctx, tenantID, func(tx storage.Tx) error {
		tag, err := tx.Exec(ctx,
			`INSERT INTO submissions (tenant_id, request_id, session_id, submission_id, status)
			 VALUES ($1, $2, $3, $4, 'pending')
			 ON CONFLICT (tenant_id, session_id, request_id) DO NOTHING`,
			tenantID.String(), requestID, sessionID.String(), submissionID.String())
		if err != nil {
			return err
		}
		created = tag.RowsAffected() == 1
		var (
			id  string
			seq sql.NullInt64
		)
		if err := tx.QueryRow(ctx,
			`SELECT submission_id, seq, status FROM submissions
			  WHERE tenant_id = $1 AND session_id = $2 AND request_id = $3`,
			tenantID.String(), sessionID.String(), requestID).Scan(&id, &seq, &out.Status); err != nil {
			return err
		}
		parsed, parseErr := uuid.Parse(id)
		if parseErr != nil {
			return parseErr
		}
		out.ID = parsed
		if seq.Valid {
			out.Seq = &seq.Int64
		}
		return nil
	})
	if err != nil {
		return Submission{}, false, fmt.Errorf("store: submit: %w", err)
	}
	return out, created, nil
}

func (s *Store) setSubmissionStatusSQLite(ctx context.Context, tenantID, sessionID uuid.UUID, requestID, status string, seq int64) error {
	err := s.TenantTransaction(ctx, tenantID, func(tx storage.Tx) error {
		_, err := tx.Exec(ctx,
			`UPDATE submissions SET status = $4, seq = $5, updated_at = $6
			  WHERE tenant_id = $1 AND session_id = $2 AND request_id = $3`,
			tenantID.String(), sessionID.String(), requestID, status, seq, sqliteNowMicros())
		return err
	})
	if err != nil {
		return fmt.Errorf("store: set submission status: %w", err)
	}
	return nil
}

func sqliteNowMicros() int64 { return time.Now().UnixMicro() }
