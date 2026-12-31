package harnessapi

// Session query seams (transcript search and export). SQLite is the only
// backend (issue #749): each read is a bounded keyset page over the tenant
// file, with an explicit tenant predicate and LIMIT. Search and export read the
// event ledger; nothing here writes.

import (
	"context"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

// SessionQuery answers the bounded transcript search and export reads.
type SessionQuery struct {
	store *store.Store
}

// NewSessionQuery builds the production query implementation over a store.
func NewSessionQuery(st *store.Store) *SessionQuery {
	if st == nil {
		return nil
	}
	return &SessionQuery{store: st}
}

// SearchMessages answers one keyset page of transcript matches.
func (q *SessionQuery) SearchMessages(ctx context.Context, tenantID uuid.UUID, filter MessageSearchFilter) (MessageHitPage, error) {
	return q.searchMessagesSQLite(ctx, tenantID, filter)
}

// SearchSessions answers one keyset page of sessions whose derived title or
// last transcript message contains the query.
func (q *SessionQuery) SearchSessions(ctx context.Context, tenantID uuid.UUID, filter SessionSearchFilter) (SessionSearchPage, error) {
	return q.searchSessionsSQLite(ctx, tenantID, filter)
}

// ExportMessages answers one bounded page of a session's text transcript.
func (q *SessionQuery) ExportMessages(ctx context.Context, tenantID, sessionID uuid.UUID, filter ExportFilter) (ExportPage, error) {
	return q.exportMessagesSQLite(ctx, tenantID, sessionID, filter)
}

// exportMessageChars is how many characters one message carries into the page;
// the HTTP layer applies the byte bound on top.
const exportMessageChars = 32768

func containsFold(haystack, needle string) bool {
	if needle == "" {
		return true
	}
	return strings.Contains(strings.ToLower(haystack), strings.ToLower(needle))
}

// messageSnippet is a one-line window around the first match, at most 160
// runes. It never cuts UTF-8 and marks a clipped head/tail with an ellipsis.
func messageSnippet(text, needle string) string {
	const maxRunes = 160
	const contextRunes = 40
	flat := strings.Join(strings.Fields(text), " ")
	if flat == "" {
		return ""
	}
	runes := []rune(flat)
	index := strings.Index(strings.ToLower(flat), strings.ToLower(needle))
	start := 0
	if index >= 0 && needle != "" {
		start = utf8.RuneCountInString(flat[:index]) - contextRunes
		if start < 0 {
			start = 0
		}
	}
	end := start + maxRunes
	if end > len(runes) {
		end = len(runes)
	}
	out := string(runes[start:end])
	if start > 0 {
		out = "…" + out
	}
	if end < len(runes) {
		out += "…"
	}
	return out
}

type messageCursor struct {
	at        time.Time
	sessionID uuid.UUID
	seq       int64
}

func encodeMessageCursor(at time.Time, sessionID uuid.UUID, seq int64) string {
	raw := strconv.FormatInt(at.UnixMicro(), 10) + ":" + sessionID.String() + ":" + strconv.FormatInt(seq, 10)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeMessageCursor(cursor string) (messageCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(cursor))
	if err != nil {
		return messageCursor{}, fmt.Errorf("%w: not base64url", ErrBadQueryCursor)
	}
	parts := strings.SplitN(string(raw), ":", 3)
	if len(parts) != 3 {
		return messageCursor{}, fmt.Errorf("%w: expected <unixMicro>:<uuid>:<seq>", ErrBadQueryCursor)
	}
	micros, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return messageCursor{}, fmt.Errorf("%w: bad timestamp", ErrBadQueryCursor)
	}
	sessionID, err := uuid.Parse(parts[1])
	if err != nil {
		return messageCursor{}, fmt.Errorf("%w: bad session id", ErrBadQueryCursor)
	}
	seq, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		return messageCursor{}, fmt.Errorf("%w: bad sequence", ErrBadQueryCursor)
	}
	return messageCursor{at: time.UnixMicro(micros).UTC(), sessionID: sessionID, seq: seq}, nil
}
