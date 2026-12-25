package placement

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestExpireWorkerPlacementsMem(t *testing.T) {
	ctx := context.Background()
	svc, _ := memService(t, Options{Strategy: Pack})
	tenant, session := uuid.New(), uuid.New()
	old, err := svc.Claim(ctx, ClaimRequest{
		TenantID: tenant, SessionID: session, WorkerID: "w-old", Strategy: Pack,
	})
	if err != nil {
		t.Fatalf("claim old worker: %v", err)
	}
	if _, err := svc.Claim(ctx, ClaimRequest{
		TenantID: tenant, SessionID: session, WorkerID: "w-new", Strategy: Pack,
	}); err == nil {
		t.Fatal("live old-worker placement allowed a new worker claim")
	}
	expired, err := svc.ExpireWorkerPlacements(ctx, "w-old")
	if err != nil || expired != 1 {
		t.Fatalf("expire old worker placements = %d err=%v, want 1", expired, err)
	}
	placed, err := svc.Store().GetPlacement(ctx, tenant, session)
	if err != nil {
		t.Fatalf("read expired placement: %v", err)
	}
	if !placed.LeaseUntil.Before(time.Now()) {
		t.Fatalf("placement lease = %s, want expired", placed.LeaseUntil)
	}
	adopted, err := svc.Join(ctx, JoinRequest{
		TenantID: tenant, SessionID: session, WorkerID: "w-new", Strategy: Pack,
	})
	if err != nil {
		t.Fatalf("join after expiry: %v", err)
	}
	if adopted.WorkerID != "w-new" || adopted.Epoch != old.Epoch+1 {
		t.Fatalf("adopted placement = %+v, want w-new epoch %d", adopted, old.Epoch+1)
	}
	if n, err := svc.ExpireWorkerPlacements(ctx, "w-old"); err != nil || n != 0 {
		t.Fatalf("re-expire old worker = %d err=%v, want 0", n, err)
	}
}

func TestExpireWorkerPlacementsSQLite(t *testing.T) {
	ctx := context.Background()
	st := openSQLitePlacementStore(t, sqlitePlacementPath(t))
	tenant := sqliteTenant(t, st)
	session := sqliteSession(t, st, tenant)
	svc := sqliteService(t, st, 0)
	old, err := svc.Claim(ctx, ClaimRequest{
		TenantID: tenant, SessionID: session, WorkerID: "w-old", Strategy: Pack,
	})
	if err != nil {
		t.Fatalf("claim old worker: %v", err)
	}
	expired, err := svc.ExpireWorkerPlacements(ctx, "w-old")
	if err != nil || expired != 1 {
		t.Fatalf("expire old worker placements = %d err=%v, want 1", expired, err)
	}
	adopted, err := svc.Join(ctx, JoinRequest{
		TenantID: tenant, SessionID: session, WorkerID: "w-new", Strategy: Pack,
	})
	if err != nil {
		t.Fatalf("join after expiry: %v", err)
	}
	if adopted.WorkerID != "w-new" || adopted.Epoch != old.Epoch+1 {
		t.Fatalf("adopted placement = %+v, want w-new epoch %d", adopted, old.Epoch+1)
	}
}

func TestExpireWorkerPlacementsPG(t *testing.T) {
	ctx := context.Background()
	st := pgPlacementStore(t)
	tenant := pgTenant(t, st)
	session := uuid.New()
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	svc := pgService(t, st, 0)
	old, err := svc.Claim(ctx, ClaimRequest{
		TenantID: tenant, SessionID: session, WorkerID: "w-old", Strategy: Pack,
	})
	if err != nil {
		t.Fatalf("claim old worker: %v", err)
	}
	expired, err := svc.ExpireWorkerPlacements(ctx, "w-old")
	if err != nil || expired != 1 {
		t.Fatalf("expire old worker placements = %d err=%v, want 1", expired, err)
	}
	adopted, err := svc.Join(ctx, JoinRequest{
		TenantID: tenant, SessionID: session, WorkerID: "w-new", Strategy: Pack,
	})
	if err != nil {
		t.Fatalf("join after expiry: %v", err)
	}
	if adopted.WorkerID != "w-new" || adopted.Epoch != old.Epoch+1 {
		t.Fatalf("adopted placement = %+v, want w-new epoch %d", adopted, old.Epoch+1)
	}
}
