//go:build sqlite

package kernel

// RunPinStore tests for the SQLite kernel store: the claim's loadout pin, the
// attempt's proven read point, restart durability and tenant isolation. The
// PostgreSQL suite stays the contract reference; these pin the same answers
// over tenant files.

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSQLiteRunPinStore(t *testing.T) {
	f := newSQLiteLeaseFixture(t)
	ctx := f.ctx
	scope := f.scope()
	k := New(f.log, Options{})
	lease := f.claim(t, scope, "runtime-a", time.Minute)

	pin, found, err := f.log.ReadRunPin(ctx, scope)
	if err != nil || !found {
		t.Fatalf("read run pin = %+v found=%v err=%v", pin, found, err)
	}
	if pin.Status != RunStatusRunning || pin.Owner != "runtime-a" || pin.Epoch != lease.Token.Epoch ||
		pin.Attempts != 1 || pin.Cursor != 0 || pin.LoadoutID != "" || pin.LoadoutRevision != 0 ||
		pin.PendingInput || pin.ReadWatermark != 0 {
		t.Fatalf("fresh run pin = %+v", pin)
	}

	// PinRunLoadout is a fenced run-scoped write.
	if err := k.PinRunLoadout(ctx, lease, "default", 2); err != nil {
		t.Fatalf("pin loadout: %v", err)
	}
	pin, err = k.RunPin(ctx, scope)
	if err != nil || pin.LoadoutID != "default" || pin.LoadoutRevision != 2 {
		t.Fatalf("run pin after PinRunLoadout = %+v err=%v", pin, err)
	}
	// A zero pin clears the id/revision (PG's NULLIF/zero write).
	if err := f.log.PinRunLoadout(ctx, lease, "", 0); err != nil {
		t.Fatalf("clear pin: %v", err)
	}
	pin, _, err = f.log.ReadRunPin(ctx, scope)
	if err != nil || pin.LoadoutID != "" || pin.LoadoutRevision != 0 {
		t.Fatalf("cleared pin = %+v err=%v", pin, err)
	}
	if err := f.log.PinRunLoadout(ctx, lease, "default", 2); err != nil {
		t.Fatalf("re-pin: %v", err)
	}

	// RecordRead is monotonic and fenced; a lower delayed write cannot rewind.
	if err := k.RecordRead(ctx, lease, 5); err != nil {
		t.Fatalf("record read: %v", err)
	}
	if err := k.RecordRead(ctx, lease, 3); err != nil {
		t.Fatalf("record read (lower): %v", err)
	}
	pin, found, err = f.log.ReadRunPin(ctx, scope)
	if err != nil || !found || pin.ReadWatermark != 5 {
		t.Fatalf("watermark after RecordRead = %+v found=%v err=%v, want 5", pin, found, err)
	}

	// A stale owner cannot re-pin or record a read.
	stale := lease
	stale.Token.Epoch++
	if err := f.log.PinRunLoadout(ctx, stale, "stolen", 9); !errors.Is(err, ErrStaleEpoch) {
		t.Fatalf("stale pin = %v, want ErrStaleEpoch", err)
	}
	if err := f.log.RecordRead(ctx, stale, 9); !errors.Is(err, ErrStaleEpoch) {
		t.Fatalf("stale record read = %v, want ErrStaleEpoch", err)
	}
	pin, _, err = f.log.ReadRunPin(ctx, scope)
	if err != nil || pin.LoadoutID != "default" || pin.LoadoutRevision != 2 || pin.ReadWatermark != 5 {
		t.Fatalf("stale writes changed the pin: %+v err=%v", pin, err)
	}

	// Kernel wrappers reject a missing token before touching the store.
	if err := k.PinRunLoadout(ctx, Lease{Scope: scope}, "x", 1); !errors.Is(err, ErrMissingToken) {
		t.Fatalf("pin without token = %v, want ErrMissingToken", err)
	}
	if err := k.RecordRead(ctx, Lease{Scope: scope}, 1); !errors.Is(err, ErrMissingToken) {
		t.Fatalf("record read without token = %v, want ErrMissingToken", err)
	}

	// Missing session and missing run row are distinct answers.
	if _, _, err := f.log.ReadRunPin(ctx, Scope{TenantID: scope.TenantID, SessionID: uuid.New()}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("read run pin missing session = %v, want ErrNotFound", err)
	}
	if _, err := k.RunPin(ctx, Scope{TenantID: scope.TenantID, SessionID: uuid.New()}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("kernel run pin missing session = %v, want ErrNotFound", err)
	}
	bare := Scope{TenantID: scope.TenantID, SessionID: uuid.New()}
	if err := f.st.CreateSession(ctx, bare.TenantID, bare.SessionID); err != nil {
		t.Fatalf("create bare session: %v", err)
	}
	if pin, found, err := f.log.ReadRunPin(ctx, bare); err != nil || found || pin.Status != "" {
		t.Fatalf("run pin without run row = %+v found=%v err=%v", pin, found, err)
	}
	if _, err := k.RunPin(ctx, bare); !errors.Is(err, ErrNoRunnable) {
		t.Fatalf("kernel run pin without run row = %v, want ErrNoRunnable", err)
	}
	if err := f.log.PinRunLoadout(ctx, Lease{
		Scope: Scope{TenantID: uuid.New(), SessionID: uuid.New()},
		Token: OwnerToken{Owner: "runtime-a", Epoch: 1},
	}, "default", 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("pin missing session = %v, want ErrNotFound", err)
	}
	if err := f.log.RecordRead(ctx, Lease{
		Scope: Scope{TenantID: uuid.New(), SessionID: uuid.New()},
		Token: OwnerToken{Owner: "runtime-a", Epoch: 1},
	}, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("record read missing session = %v, want ErrNotFound", err)
	}
}

func TestSQLiteRunPinRestartDurability(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "kernel-pins.db")

	st, log := openSQLiteKernelStore(t, path)
	tenant, session := uuid.New(), uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "pin-restart"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	scope := Scope{TenantID: tenant, SessionID: session}
	lease, err := log.ClaimScope(ctx, scope, "runtime-a", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if err := log.PinRunLoadout(ctx, lease, "default", 4); err != nil {
		t.Fatalf("pin loadout: %v", err)
	}
	if err := log.RecordRead(ctx, lease, 9); err != nil {
		t.Fatalf("record read: %v", err)
	}
	// Keep the lease comfortably live across the reopen.
	lease, err = log.RenewLease(ctx, lease, 5*time.Minute)
	if err != nil {
		t.Fatalf("renew: %v", err)
	}
	st.Close()

	reopened, log2 := openSQLiteKernelStore(t, path)
	defer reopened.Close()
	pin, found, err := log2.ReadRunPin(ctx, scope)
	if err != nil || !found {
		t.Fatalf("run pin after restart = %+v found=%v err=%v", pin, found, err)
	}
	if pin.Status != RunStatusRunning || pin.Owner != "runtime-a" || pin.Epoch != lease.Token.Epoch ||
		pin.LoadoutID != "default" || pin.LoadoutRevision != 4 || pin.ReadWatermark != 9 {
		t.Fatalf("run pin after restart = %+v", pin)
	}
	// The persisted lease still fences the pin, and the read point is still
	// monotonic across the reopen.
	if err := log2.RecordRead(ctx, lease, 7); err != nil {
		t.Fatalf("record read after restart: %v", err)
	}
	if err := log2.PinRunLoadout(ctx, lease, "default", 5); err != nil {
		t.Fatalf("pin after restart: %v", err)
	}
	pin, _, err = log2.ReadRunPin(ctx, scope)
	if err != nil || pin.ReadWatermark != 9 || pin.LoadoutRevision != 5 {
		t.Fatalf("run pin after restart writes = %+v err=%v", pin, err)
	}
}

func TestSQLiteRunPinTenantIsolation(t *testing.T) {
	f := newSQLiteLeaseFixture(t)
	ctx := f.ctx
	scopeA := f.scope()

	tenantB := uuid.New()
	if created, err := f.st.CreateTenantReport(ctx, tenantB, "pin-isolation-b"); err != nil || !created {
		t.Fatalf("create tenant b: created=%v err=%v", created, err)
	}
	// The same session id in two tenants is two independent sessions.
	if err := f.st.CreateSession(ctx, tenantB, f.session); err != nil {
		t.Fatalf("create b session: %v", err)
	}
	if err := f.st.EnqueueRun(ctx, tenantB, f.session); err != nil {
		t.Fatalf("enqueue b: %v", err)
	}
	scopeB := Scope{TenantID: tenantB, SessionID: f.session}

	leaseA := f.claim(t, scopeA, "runtime-a", time.Minute)
	leaseB := f.claim(t, scopeB, "runtime-b", time.Minute)
	if err := f.log.PinRunLoadout(ctx, leaseA, "loadout-a", 1); err != nil {
		t.Fatalf("pin a: %v", err)
	}
	if err := f.log.RecordRead(ctx, leaseA, 4); err != nil {
		t.Fatalf("record read a: %v", err)
	}
	if err := f.log.PinRunLoadout(ctx, leaseB, "loadout-b", 2); err != nil {
		t.Fatalf("pin b: %v", err)
	}
	if err := f.log.RecordRead(ctx, leaseB, 7); err != nil {
		t.Fatalf("record read b: %v", err)
	}
	pinA, found, err := f.log.ReadRunPin(ctx, scopeA)
	if err != nil || !found || pinA.LoadoutID != "loadout-a" || pinA.LoadoutRevision != 1 || pinA.ReadWatermark != 4 {
		t.Fatalf("tenant a pin = %+v found=%v err=%v", pinA, found, err)
	}
	pinB, found, err := f.log.ReadRunPin(ctx, scopeB)
	if err != nil || !found || pinB.LoadoutID != "loadout-b" || pinB.LoadoutRevision != 2 || pinB.ReadWatermark != 7 {
		t.Fatalf("tenant b pin = %+v found=%v err=%v", pinB, found, err)
	}
	// A token from the other tenant cannot move this tenant's pin: the live
	// lease belongs to another owner, so the token is stale here.
	stale := leaseA
	stale.Scope = scopeB
	if err := f.log.PinRunLoadout(ctx, stale, "hijack", 9); !errors.Is(err, ErrStaleEpoch) {
		t.Fatalf("cross-tenant pin = %v, want ErrStaleEpoch", err)
	}
	if pinB, _, _ := f.log.ReadRunPin(ctx, scopeB); pinB.LoadoutID != "loadout-b" {
		t.Fatalf("cross-tenant pin changed b: %+v", pinB)
	}

	// A session that exists only in tenant A is missing in tenant B.
	onlyA := uuid.New()
	if err := f.st.CreateSession(ctx, scopeA.TenantID, onlyA); err != nil {
		t.Fatalf("create a-only session: %v", err)
	}
	if _, _, err := f.log.ReadRunPin(ctx, Scope{TenantID: tenantB, SessionID: onlyA}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant run pin = %v, want ErrNotFound", err)
	}
	if _, _, err := f.log.ReadRunPin(ctx, Scope{TenantID: uuid.New(), SessionID: onlyA}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown-tenant run pin = %v, want ErrNotFound", err)
	}
}
