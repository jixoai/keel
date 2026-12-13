package harnessapi

// The audit read's default upper bound, tested through the clock seam
// (change keel-session-freeze).
//
// The store's predicate is `created_at < to`, and SQLite timestamps are
// microseconds. A read with no `?to=` means "everything committed"; if the
// default bound were exactly `now`, a row written in the same microsecond would
// vanish (observed on Windows, whose clock resolves coarsely). The fix is a
// default bound one microsecond later.
//
// These tests pin `Config.AuditNow` to the row's own timestamp, so the case
// they cover is deterministic on every platform instead of depending on how
// finely the OS resolves the clock: with the +1µs the row is visible, without
// it the same read returns nothing.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/store"
)

// frozenAtInstant builds an API whose audit clock returns exactly the
// timestamp of the freeze audit row, so the default read's bound is the row's
// own instant.
func frozenAtInstant(t *testing.T) (*Server, *store.Store, uuid.UUID, uuid.UUID) {
	t.Helper()
	st := openGuardTestStore(t)
	ctx := context.Background()
	tenant, owner, session := uuid.New(), uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "audit-instant"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: owner, Username: "owner", DisplayName: "owner", Kind: "human",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PutResourceRelation(ctx, store.ResourceRelation{
		TenantID: tenant, ResourceType: "session", ResourceID: session.String(),
		Relation: store.RelationOwner, SubjectType: store.RelationSubjectAccount,
		SubjectID: owner.String(), CreatedBy: owner,
	}); err != nil {
		t.Fatal(err)
	}
	api := New(Config{
		Identity:     st,
		SessionStore: st,
		Access: &fakeAccess{
			principal: access.Principal{TenantID: tenant, AccountID: owner},
			decisions: map[string]access.Decision{
				access.KeySessionFreeze: {Allow: true, Key: access.KeySessionFreeze, Scope: access.ScopeOwn},
			},
		},
		Logger: testLogger(),
	})
	return api, st, tenant, session
}

func auditEventCount(t *testing.T, api *Server, tenant uuid.UUID, query string) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/v1/audit/events?limit=10"+query, nil)
	req.Header.Set("X-Tenant-ID", tenant.String())
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("audit read = %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Events []json.RawMessage `json:"events"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v (body %s)", err, rec.Body.String())
	}
	return len(body.Events)
}

func TestDefaultAuditBoundIsInclusiveAtTheWriteInstant(t *testing.T) {
	api, st, tenant, session := frozenAtInstant(t)
	if rec := sendFreezeRequest(t, api, tenant, session, "freeze", "instant"); rec.Code != http.StatusOK {
		t.Fatalf("freeze = %d %s", rec.Code, rec.Body.String())
	}
	rows, err := st.ListAuthEvents(context.Background(), tenant, store.AuthEventFilter{Kind: store.AuthEventSessionFrozen}, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("audit rows = %+v err=%v", rows, err)
	}
	written := rows[0].CreatedAt.UTC()
	// Pin the read's clock to the row's own instant: the default bound becomes
	// exactly `written`, which the exclusive predicate would exclude.
	api.cfg.AuditNow = func() time.Time { return written }

	if got := auditEventCount(t, api, tenant, ""); got != 1 {
		t.Fatalf("default read returned %d rows at the write instant, want 1", got)
	}
	// An explicit ?to= stays exclusive and excludes that same row.
	explicit := "&to=" + written.Format(time.RFC3339Nano)
	if got := auditEventCount(t, api, tenant, explicit); got != 0 {
		t.Fatalf("explicit bound at the write instant returned %d rows, want 0", got)
	}
}
