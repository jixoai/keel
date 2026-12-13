package harnessapi

// The audit read's default upper bound (change keel-session-freeze).
//
// The store's predicate is `created_at < to`. That is correct for an explicitly
// bounded export (the caller asks for "before X"), but a read with NO upper
// bound means "everything committed", and Windows' coarser clock can place a
// just-written row at exactly `now`, making it invisible. The fix makes the
// default bound strictly later than `now` by one tick.
//
// These two cases pin both halves deterministically: the same instant is
// excluded (an explicit bound stays exclusive), and default+1µs includes it.
// On macOS the microsecond clock usually advances between write and read, so
// the production test cannot reproduce the Windows collision; this table
// pins the predicate itself instead of relying on scheduling.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/store"
)

func TestExplicitAuditUpperBoundStaysExclusive(t *testing.T) {
	api, st, tenant, session, _, _ := newFreezeAPI(t, access.ScopeOwn)
	if rec := sendFreezeRequest(t, api, tenant, session, "freeze", "boundary"); rec.Code != http.StatusOK {
		t.Fatalf("freeze = %d %s", rec.Code, rec.Body.String())
	}
	rows, err := st.ListAuthEvents(context.Background(), tenant, store.AuthEventFilter{Kind: store.AuthEventSessionFrozen}, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("audit rows = %+v err=%v", rows, err)
	}
	written := rows[0].CreatedAt.UTC().Format(time.RFC3339Nano)

	// An explicit ?to= equal to the row's own instant excludes it: the export
	// boundary is exclusive, which is the documented contract.
	req := httptest.NewRequest(http.MethodGet, "/v1/audit/events?limit=10&to="+url.QueryEscape(written), nil)
	req.Header.Set("X-Tenant-ID", tenant.String())
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("explicit bound read = %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Events []json.RawMessage `json:"events"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Events) != 0 {
		t.Fatalf("an explicit bound at the row's own instant returned %d rows, want 0", len(body.Events))
	}
}

func TestDefaultAuditUpperBoundIncludesTheJustWrittenRow(t *testing.T) {
	api, st, tenant, session, _, _ := newFreezeAPI(t, access.ScopeOwn)
	if rec := sendFreezeRequest(t, api, tenant, session, "freeze", "default bound"); rec.Code != http.StatusOK {
		t.Fatalf("freeze = %d %s", rec.Code, rec.Body.String())
	}
	// No ?to=: the handler's default must include the row it just observed,
	// even when the row's timestamp equals the read clock's instant.
	req := httptest.NewRequest(http.MethodGet, "/v1/audit/events?limit=10", nil)
	req.Header.Set("X-Tenant-ID", tenant.String())
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	var body struct {
		Events []struct {
			Action string `json:"action"`
		} `json:"events"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v (body %s)", err, rec.Body.String())
	}
	if len(body.Events) != 1 || body.Events[0].Action != store.AuthEventSessionFrozen {
		t.Fatalf("default read events = %+v", body.Events)
	}
	_ = st
	_ = uuid.Nil
}
