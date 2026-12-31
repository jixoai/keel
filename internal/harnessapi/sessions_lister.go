package harnessapi

import (
	"context"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/store"
)

// SQLiteSessionLister answers GET /v1/sessions with keyset pagination: the cursor
// is (updated_at, session_id), so pages are stable even while sessions are
// being written (no OFFSET drift, no duplicates). The name is kept for callers;
// SQLite is the only backend (issue #749) and the tenant-file projection in
// sessions_sqlite.go supplies every read.
type SQLiteSessionLister struct {
	store  *store.Store
	sqlite bool
}

// NewSessionLister builds the production session lister over a store.
func NewSessionLister(st *store.Store) *SQLiteSessionLister {
	if st == nil {
		return nil
	}
	return &SQLiteSessionLister{store: st, sqlite: true}
}

// ListSessionSummaries reads the default Sessions projection (updated_at).
func (l *SQLiteSessionLister) ListSessionSummaries(ctx context.Context, tenantID uuid.UUID, limit int, after string) (SessionPage, error) {
	return l.listSessionSummariesSQLite(ctx, tenantID, limit, after)
}

// ListSessionSummariesMode reads one of the server-ordered work projections.
// Bots: the Bot's latest Owner message, then session updated_at. Projects:
// session created_at (the L2 "latest" key). Both exclude shared sessions, as
// the work-navigation spec requires.
func (l *SQLiteSessionLister) ListSessionSummariesMode(ctx context.Context, tenantID uuid.UUID, mode string, limit int, after string) (SessionPage, error) {
	if mode != "bots" && mode != "projects" {
		return SessionPage{}, fmt.Errorf("harnessapi: unknown session mode %q", mode)
	}
	return l.listSessionSummariesSQLiteMode(ctx, tenantID, mode, limit, after)
}

// attachProjectChips resolves the page's Project chips in one store query so a
// direct lister caller sees the same projection the HTTP handler returns.
func (l *SQLiteSessionLister) attachProjectChips(ctx context.Context, tenantID uuid.UUID, sessions []SessionSummary) ([]SessionSummary, error) {
	ids := make([]uuid.UUID, 0, len(sessions))
	for _, summary := range sessions {
		if id, err := uuid.Parse(summary.SessionID); err == nil {
			ids = append(ids, id)
		}
	}
	chips, err := l.store.ListProjectChipsForSessions(ctx, tenantID, ids)
	if err != nil {
		return nil, err
	}
	for i := range sessions {
		id, err := uuid.Parse(sessions[i].SessionID)
		if err != nil {
			continue
		}
		sessions[i].ProjectChips = chips[id]
		if sessions[i].ProjectChips == nil {
			sessions[i].ProjectChips = []store.ProjectChip{}
		}
	}
	return sessions, nil
}

type sessionCursor struct {
	updatedAt time.Time
	sessionID uuid.UUID
}

func encodeSessionCursor(updatedAt time.Time, sessionID uuid.UUID) string {
	raw := strconv.FormatInt(updatedAt.UnixMicro(), 10) + ":" + sessionID.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeSessionCursor(cursor string) (sessionCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(cursor))
	if err != nil {
		return sessionCursor{}, fmt.Errorf("%w: not base64url", ErrBadCursor)
	}
	parts := strings.SplitN(string(raw), ":", 2)
	if len(parts) != 2 {
		return sessionCursor{}, fmt.Errorf("%w: expected <unixMicro>:<uuid>", ErrBadCursor)
	}
	micros, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return sessionCursor{}, fmt.Errorf("%w: bad timestamp", ErrBadCursor)
	}
	sessionID, err := uuid.Parse(parts[1])
	if err != nil {
		return sessionCursor{}, fmt.Errorf("%w: bad session id", ErrBadCursor)
	}
	return sessionCursor{updatedAt: time.UnixMicro(micros).UTC(), sessionID: sessionID}, nil
}

// workCursor is the keyset of a server-ordered work mode. Bots order by
// (bot activity, session updated_at, id); Projects by (created_at, id). The
// mode is part of the cursor so a cursor cannot be replayed into another
// projection and silently skip rows.
type workCursor struct {
	sort    time.Time
	updated time.Time
	id      uuid.UUID
}

func encodeWorkCursor(mode string, sort, updated time.Time, id uuid.UUID) string {
	raw := "v1:" + mode + ":" +
		strconv.FormatInt(sort.UnixMicro(), 10) + ":" +
		strconv.FormatInt(updated.UnixMicro(), 10) + ":" + id.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeWorkCursor(cursor, mode string) (workCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(cursor))
	if err != nil {
		return workCursor{}, fmt.Errorf("%w: not base64url", ErrBadCursor)
	}
	parts := strings.Split(string(raw), ":")
	if len(parts) != 5 || parts[0] != "v1" || parts[1] != mode {
		return workCursor{}, fmt.Errorf("%w: expected %s work cursor", ErrBadCursor, mode)
	}
	sortMicros, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		return workCursor{}, fmt.Errorf("%w: bad sort timestamp", ErrBadCursor)
	}
	updatedMicros, err := strconv.ParseInt(parts[3], 10, 64)
	if err != nil {
		return workCursor{}, fmt.Errorf("%w: bad updated timestamp", ErrBadCursor)
	}
	id, err := uuid.Parse(parts[4])
	if err != nil {
		return workCursor{}, fmt.Errorf("%w: bad session id", ErrBadCursor)
	}
	return workCursor{
		sort:    time.UnixMicro(sortMicros).UTC(),
		updated: time.UnixMicro(updatedMicros).UTC(),
		id:      id,
	}, nil
}
