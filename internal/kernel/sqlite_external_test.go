package kernel

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestSQLiteExternalSessionLifecycle pins the ExternalStore seam on the SQLite
// kernel: open/read/status/list/backend-unavailable, unclaimable sessions, and
// the conflict rules for closed/backend/ref/history.
func TestSQLiteExternalSessionLifecycle(t *testing.T) {
	ctx := context.Background()
	st, log := openSQLiteKernelStore(t, filepath.Join(t.TempDir(), "ext.db"))
	t.Cleanup(st.Close)
	k := New(log, Options{})

	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "ext-sqlite"); err != nil {
		t.Fatal(err)
	}
	session := uuid.New()
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	scope := Scope{TenantID: tenant, SessionID: session}

	ext, err := k.OpenExternalSession(ctx, scope, externalMarks("dsh", "sess-1"))
	if err != nil {
		t.Fatalf("open external session: %v", err)
	}
	if ext.StateOwner != StateOwnerExternal || ext.Backend != "dsh" || ext.Ref != "sess-1" ||
		ext.Status != ExternalStatusActive || ext.Metering != MeteringNone {
		t.Fatalf("marks = %+v", ext.ExternalMarks)
	}
	if !ext.CompatMode() {
		t.Fatal("external session does not report compatibility mode")
	}
	// An external session is never claimable and has no run pin.
	if _, err := k.ClaimScope(ctx, scope, "runtime-x", time.Minute); !iso(err, ErrNoRunnable) {
		t.Fatalf("claim of external session = %v, want no-runnable", err)
	}
	if _, err := k.RunPin(ctx, scope); !iso(err, ErrNoRunnable) {
		t.Fatalf("run pin of external session = %v, want no-runnable", err)
	}
	// Closed is terminal; conflicting backend/ref is refused.
	if err := k.SetExternalStatus(ctx, scope, ExternalStatusClosed); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := k.OpenExternalSession(ctx, scope, externalMarks("dsh", "sess-1")); !iso(err, ErrExternalConflict) {
		t.Fatalf("reopen closed = %v, want conflict", err)
	}
	// A pristine native session can be promoted; a native session with history
	// cannot.
	pristine := uuid.New()
	if err := st.CreateSession(ctx, tenant, pristine); err != nil {
		t.Fatal(err)
	}
	if _, err := k.OpenExternalSession(ctx, Scope{TenantID: tenant, SessionID: pristine}, externalMarks("dsh", "p1")); err != nil {
		t.Fatalf("promote pristine: %v", err)
	}
	withEvents := uuid.New()
	if err := st.CreateSession(ctx, tenant, withEvents); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, tenant, withEvents, "test.history", map[string]string{"n": "1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := k.OpenExternalSession(ctx, Scope{TenantID: tenant, SessionID: withEvents}, externalMarks("dsh", "p2")); !iso(err, ErrExternalConflict) {
		t.Fatalf("promote with-history = %v, want conflict", err)
	}
	// List and MarkBackendUnavailable.
	one := uuid.New()
	if err := st.CreateSession(ctx, tenant, one); err != nil {
		t.Fatal(err)
	}
	if _, err := k.OpenExternalSession(ctx, Scope{TenantID: tenant, SessionID: one}, externalMarks("other-backend", "o-1")); err != nil {
		t.Fatal(err)
	}
	// Record an open dsh session to be marked unavailable.
	open := uuid.New()
	if err := st.CreateSession(ctx, tenant, open); err != nil {
		t.Fatal(err)
	}
	if _, err := k.OpenExternalSession(ctx, Scope{TenantID: tenant, SessionID: open}, externalMarks("dsh", "open-1")); err != nil {
		t.Fatal(err)
	}
	listed, err := k.ListExternalSessions(ctx, tenant)
	if err != nil {
		t.Fatalf("list external: %v", err)
	}
	if len(listed) != 4 {
		t.Fatalf("listed = %d, want 4 (including the closed session): %+v", len(listed), listed)
	}
	n, err := k.MarkBackendUnavailable(ctx, tenant, "dsh")
	if err != nil || n != 2 {
		t.Fatalf("mark backend unavailable = %d/%v, want 2 (open + pristine, not closed)", n, err)
	}
	read, err := k.ExternalSession(ctx, Scope{TenantID: tenant, SessionID: open})
	if err != nil || read.Status != ExternalStatusUnavailable {
		t.Fatalf("open session after unavailable = %+v/%v", read, err)
	}
	// Missing session answers ErrNotFound.
	if _, err := k.ExternalSession(ctx, Scope{TenantID: tenant, SessionID: uuid.New()}); !iso(err, ErrNotFound) {
		t.Fatalf("missing external session = %v, want not-found", err)
	}
	// Another store handle stays in parity with kernel's seam: the store layer
	// reads the same marks.
	stored, found, err := st.GetExternalSession(ctx, tenant, open)
	if err != nil || !found || stored.Status != ExternalStatusUnavailable {
		t.Fatalf("store external read = %+v found=%v err=%v", stored, found, err)
	}
}
