//go:build sqlite

package store

// Supervisor event-JSON counters on the tenant file.
//
// The supervisor's recovery decisions read committed `resume.attempt` and
// `supervision.escalated` facts, never a second table: the event log stays the
// recovery truth. PostgreSQL evaluates the predicates with jsonb operators
// (payload->>'actor', payload->>'counted'); the tenant file stores payload as
// TEXT JSON, so the same predicates run through json_extract (SQLite's JSON1,
// built into modernc's SQLite). A malformed payload reads as no field, which is
// exactly PostgreSQL's COALESCE default.
//
// Reads only: these are WAL reads on the tenant's file. A tenant that has no
// file yet answers zero, the same empty answer an untouched PostgreSQL session
// produces.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

func (b *sqliteBackend) countTenantEvents(ctx context.Context, tenantID, sessionID uuid.UUID, predicate string, args ...any) (int, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return 0, nil
	}
	var count int64
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT count(*) FROM events
			  WHERE tenant_id = $1 AND session_id = $2 AND `+predicate,
			append([]any{tenantID.String(), sessionID.String()}, args...)...).Scan(&count)
	})
	if err != nil {
		if errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNoTenantScope) {
			return 0, nil
		}
		return 0, fmt.Errorf("store: count session events: %w", err)
	}
	return int(count), nil
}

// ResumeAttemptCount counts every committed resume.attempt fact of a session.
func (b *sqliteBackend) resumeAttemptCount(ctx context.Context, tenantID, sessionID uuid.UUID) (int, error) {
	return b.countTenantEvents(ctx, tenantID, sessionID, `kind = 'resume.attempt'`)
}

// autoResumeCount counts supervisor automatic resumes charged to the retry
// budget. Operator resumes are excluded.
func (b *sqliteBackend) autoResumeCount(ctx context.Context, tenantID, sessionID uuid.UUID) (int, error) {
	return b.countTenantEvents(ctx, tenantID, sessionID, `
		kind = 'resume.attempt'
		AND COALESCE(json_extract(payload, '$.actor'), '') = 'supervisor'
		AND COALESCE(CASE json_type(payload, '$.counted')
		                 WHEN 'true' THEN 'true'
		                 WHEN 'false' THEN 'false'
		                 ELSE CAST(json_extract(payload, '$.counted') AS TEXT)
		             END, 'false') = 'true'`)
}

// lastAutoResume returns the newest counted automatic resume time.
func (b *sqliteBackend) lastAutoResume(ctx context.Context, tenantID, sessionID uuid.UUID) (time.Time, bool, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return time.Time{}, false, nil
	}
	var at sql.NullInt64
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT max(created_at)
			   FROM events
			  WHERE tenant_id = $1 AND session_id = $2
			    AND kind = 'resume.attempt'
			    AND COALESCE(json_extract(payload, '$.actor'), '') = 'supervisor'
			    AND COALESCE(CASE json_type(payload, '$.counted')
		                 WHEN 'true' THEN 'true'
		                 WHEN 'false' THEN 'false'
		                 ELSE CAST(json_extract(payload, '$.counted') AS TEXT)
		             END, 'false') = 'true'`,
			tenantID.String(), sessionID.String()).Scan(&at)
	})
	if err != nil {
		if errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNoTenantScope) {
			return time.Time{}, false, nil
		}
		return time.Time{}, false, fmt.Errorf("store: last supervisor resume: %w", err)
	}
	if !at.Valid {
		return time.Time{}, false, nil
	}
	return microTime(at.Int64), true, nil
}

// escalationCount counts committed supervision.escalated facts.
func (b *sqliteBackend) escalationCount(ctx context.Context, tenantID, sessionID uuid.UUID) (int, error) {
	return b.countTenantEvents(ctx, tenantID, sessionID, `kind = 'supervision.escalated'`)
}

// escalationsSince counts escalations at or after one failure epoch's start.
func (b *sqliteBackend) escalationsSince(ctx context.Context, tenantID, sessionID uuid.UUID, since time.Time) (int, error) {
	return b.countTenantEvents(ctx, tenantID, sessionID, `
		kind = 'supervision.escalated'
		AND created_at >= $3`, since.UTC().UnixMicro())
}

// latestSelection returns the newest selection fact (the model identity a run
// resolves) or nil. json_extract on a missing path returns SQL NULL, and a
// literal JSON null reads as SQL NULL too, so both cases answer nil exactly
// like PostgreSQL's IS NOT NULL / <> 'null'::jsonb pair.
func (b *sqliteBackend) latestSelection(ctx context.Context, tenantID, sessionID uuid.UUID) (json.RawMessage, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return nil, nil
	}
	var raw sql.NullString
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT payload -> '$.selection'
			   FROM events
			  WHERE tenant_id = $1 AND session_id = $2
			    AND kind IN ('user.message', 'resume.attempt')
			    AND json_type(payload, '$.selection') IS NOT NULL
			    AND json_type(payload, '$.selection') <> 'null'
			  ORDER BY seq DESC
			  LIMIT 1`,
			tenantID.String(), sessionID.String()).Scan(&raw)
	})
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		if errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNoTenantScope) {
			return nil, nil
		}
		return nil, fmt.Errorf("store: latest selection: %w", err)
	}
	if !raw.Valid || raw.String == "" || !json.Valid([]byte(raw.String)) {
		return nil, nil
	}
	return json.RawMessage(raw.String), nil
}
