package store

// Durable plugin action tasks on SQLite (tenant schema v15): idempotent
// enqueue, single-winner claim, lease expiry/unknown, retry/requeue semantics,
// tenant isolation and restart recovery. There is no PostgreSQL parity test:
// issue #749 removed the engine and the KEEL_TEST_DSN gate, so
// plugin_actions_test.go runs on the same SQLite schema.

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func pluginActionRow(tenantID uuid.UUID, key, hash string) PluginActionTaskRow {
	now := time.Now().UTC().Truncate(time.Microsecond)
	return PluginActionTaskRow{
		ID: uuid.New(), TenantID: tenantID, PluginID: "test.echo", Method: "echo",
		IdempotencyKey: key, Payload: json.RawMessage(`{"n":1}`), PayloadSHA256: hash,
		RetrySafe: true, State: PluginActionPending, CreatedAt: now, UpdatedAt: now,
	}
}

func TestSQLitePluginActionEnqueueIsIdempotent(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "control.db"))
	tenant, _ := mustCreateSQLiteScope(t, st)
	ctx := context.Background()
	row := pluginActionRow(tenant, "key-1", "hash-1")
	stored, created, err := st.EnqueuePluginAction(ctx, row)
	if err != nil || !created {
		t.Fatalf("enqueue: created=%v err=%v", created, err)
	}
	if stored.ID != row.ID || stored.State != PluginActionPending {
		t.Fatalf("stored = %+v", stored)
	}
	replay, created, err := st.EnqueuePluginAction(ctx, row)
	if err != nil || created {
		t.Fatalf("replay: created=%v err=%v", created, err)
	}
	if replay.ID != row.ID {
		t.Fatalf("replay id = %s, want %s", replay.ID, row.ID)
	}
	conflict := pluginActionRow(tenant, "key-1", "different-hash")
	if _, _, err := st.EnqueuePluginAction(ctx, conflict); !errors.Is(err, ErrPluginActionConflict) {
		t.Fatalf("conflict error = %v, want ErrPluginActionConflict", err)
	}
	rows, err := st.ListPluginActions(ctx, tenant, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %d err=%v, want 1", len(rows), err)
	}
}

func TestSQLitePluginActionClaimHasOneWinner(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "control.db"))
	tenant, _ := mustCreateSQLiteScope(t, st)
	ctx := context.Background()
	if _, _, err := st.EnqueuePluginAction(ctx, pluginActionRow(tenant, "claim-1", "h1")); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan PluginActionTaskRow, 2)
	errs := make(chan error, 2)
	for index := 0; index < 2; index++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			task, ok, err := st.ClaimPluginAction(ctx, tenant, "worker-"+string(rune('a'+index)), time.Minute)
			if err != nil {
				errs <- err
				return
			}
			if ok {
				results <- task
			}
		}(index)
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Fatalf("claim error: %v", err)
	}
	claims := make([]PluginActionTaskRow, 0, 2)
	for task := range results {
		claims = append(claims, task)
	}
	if len(claims) != 1 {
		t.Fatalf("claims = %d, want exactly one", len(claims))
	}
	if claims[0].State != PluginActionRunning || claims[0].Attempts != 1 || claims[0].LeaseOwner == "" {
		t.Fatalf("claimed task = %+v", claims[0])
	}
}

func TestSQLitePluginActionSettleAndStaleOwner(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "control.db"))
	tenant, _ := mustCreateSQLiteScope(t, st)
	ctx := context.Background()
	if _, _, err := st.EnqueuePluginAction(ctx, pluginActionRow(tenant, "settle-1", "h1")); err != nil {
		t.Fatal(err)
	}
	task, ok, err := st.ClaimPluginAction(ctx, tenant, "owner-a", time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	if ok, err := st.RenewPluginAction(ctx, tenant, task.ID, "owner-a", time.Minute); err != nil || !ok {
		t.Fatalf("renew: ok=%v err=%v", ok, err)
	}
	if ok, err := st.SettlePluginAction(ctx, tenant, task.ID, "owner-b", PluginActionSucceeded, json.RawMessage(`{"ok":true}`), "", ""); err != nil || ok {
		t.Fatalf("stale settle: ok=%v err=%v, want refused", ok, err)
	}
	if ok, err := st.SettlePluginAction(ctx, tenant, task.ID, "owner-a", PluginActionSucceeded, json.RawMessage(`{"ok":true}`), "", ""); err != nil || !ok {
		t.Fatalf("settle: ok=%v err=%v", ok, err)
	}
	settled, err := st.GetPluginAction(ctx, tenant, task.ID)
	if err != nil || settled.State != PluginActionSucceeded || string(settled.Result) != `{"ok":true}` {
		t.Fatalf("settled = %+v err=%v", settled, err)
	}
	if _, ok, err := st.ClaimPluginAction(ctx, tenant, "owner-c", time.Minute); err != nil || ok {
		t.Fatalf("a settled task was claimable: ok=%v err=%v", ok, err)
	}
}

func TestSQLitePluginActionLeaseExpiryAndResolve(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "control.db"))
	tenant, _ := mustCreateSQLiteScope(t, st)
	ctx := context.Background()
	row := pluginActionRow(tenant, "expire-1", "h1")
	row.RetrySafe = false
	if _, _, err := st.EnqueuePluginAction(ctx, row); err != nil {
		t.Fatal(err)
	}
	task, ok, err := st.ClaimPluginAction(ctx, tenant, "crashed-owner", 30*time.Millisecond)
	if err != nil || !ok {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	time.Sleep(60 * time.Millisecond)
	expired, err := st.ExpirePluginActionLeases(ctx, tenant, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if len(expired) != 1 || expired[0].ID != task.ID ||
		expired[0].State != PluginActionUnknown || expired[0].PreviousOwner != "crashed-owner" {
		t.Fatalf("expired = %+v", expired)
	}
	// A non-retry-safe unknown task with no plugin record fails explicitly.
	resolved, err := st.RequeueUnknownPluginAction(ctx, tenant, task.ID, 5)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.State != PluginActionFailed || resolved.ErrorCode != "outcome_unknown" {
		t.Fatalf("resolved = %+v, want failed/outcome_unknown", resolved)
	}
	// A retry-safe task with budget returns to pending.
	row2 := pluginActionRow(tenant, "expire-2", "h2")
	row2.RetrySafe = true
	if _, _, err := st.EnqueuePluginAction(ctx, row2); err != nil {
		t.Fatal(err)
	}
	task2, ok, err := st.ClaimPluginAction(ctx, tenant, "crashed-owner", 30*time.Millisecond)
	if err != nil || !ok {
		t.Fatalf("claim2: ok=%v err=%v", ok, err)
	}
	time.Sleep(60 * time.Millisecond)
	if _, err := st.ExpirePluginActionLeases(ctx, tenant, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	requeued, err := st.RequeueUnknownPluginAction(ctx, tenant, task2.ID, 5)
	if err != nil {
		t.Fatal(err)
	}
	if requeued.State != PluginActionPending || requeued.ErrorCode != "" {
		t.Fatalf("requeued = %+v, want pending", requeued)
	}
}

func TestSQLitePluginActionRetryBudget(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "control.db"))
	tenant, _ := mustCreateSQLiteScope(t, st)
	ctx := context.Background()
	if _, _, err := st.EnqueuePluginAction(ctx, pluginActionRow(tenant, "retry-1", "h1")); err != nil {
		t.Fatal(err)
	}
	task, ok, err := st.ClaimPluginAction(ctx, tenant, "owner-a", time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	retried, err := st.RetryPluginAction(ctx, tenant, task.ID, "owner-a", 5)
	if err != nil {
		t.Fatal(err)
	}
	if retried.State != PluginActionPending || retried.Attempts != 1 {
		t.Fatalf("retried = %+v", retried)
	}
	task, ok, err = st.ClaimPluginAction(ctx, tenant, "owner-b", time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim2: ok=%v err=%v", ok, err)
	}
	exhausted, err := st.RetryPluginAction(ctx, tenant, task.ID, "owner-b", 2)
	if err != nil {
		t.Fatal(err)
	}
	if exhausted.State != PluginActionFailed || exhausted.ErrorCode != "attempts_exhausted" {
		t.Fatalf("exhausted = %+v, want failed/attempts_exhausted", exhausted)
	}
}

func TestSQLitePluginActionTenantIsolation(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "control.db"))
	tenantA, _ := mustCreateSQLiteScope(t, st)
	tenantB, _ := mustCreateSQLiteScope(t, st)
	ctx := context.Background()
	stored, _, err := st.EnqueuePluginAction(ctx, pluginActionRow(tenantA, "isolation-1", "h1"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetPluginAction(ctx, tenantB, stored.ID); !errors.Is(err, ErrPluginActionNotFound) {
		t.Fatalf("foreign get error = %v, want ErrPluginActionNotFound", err)
	}
	rows, err := st.ListPluginActions(ctx, tenantB, 10)
	if err != nil || len(rows) != 0 {
		t.Fatalf("foreign list = %d err=%v, want none", len(rows), err)
	}
	if _, ok, err := st.ClaimPluginAction(ctx, tenantB, "owner-b", time.Minute); err != nil || ok {
		t.Fatalf("foreign claim: ok=%v err=%v", ok, err)
	}
}

func TestSQLitePluginActionRestartRecovery(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/control.db"
	ctx := context.Background()
	first, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + path})
	if err != nil {
		t.Fatal(err)
	}
	tenant := uuid.New()
	if created, err := first.CreateTenantReport(ctx, tenant, "restart"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := first.CreateSession(ctx, tenant, uuid.New()); err != nil {
		t.Fatal(err)
	}
	stored, _, err := first.EnqueuePluginAction(ctx, pluginActionRow(tenant, "restart-1", "h1"))
	if err != nil {
		t.Fatal(err)
	}
	task, ok, err := first.ClaimPluginAction(ctx, tenant, "crashed-owner", 30*time.Millisecond)
	if err != nil || !ok {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	first.Close()

	second, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + path})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer second.Close()
	time.Sleep(60 * time.Millisecond)
	expired, err := second.ExpirePluginActionLeases(ctx, tenant, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if len(expired) != 1 || expired[0].ID != task.ID || expired[0].PreviousOwner != "crashed-owner" {
		t.Fatalf("expired after restart = %+v (stored %s)", expired, stored.ID)
	}
	loaded, err := second.GetPluginAction(ctx, tenant, stored.ID)
	if err != nil || loaded.State != PluginActionUnknown {
		t.Fatalf("loaded after restart = %+v err=%v", loaded, err)
	}
}

func TestSQLitePluginActionEnqueueDefaultsPending(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "control.db"))
	tenant, _ := mustCreateSQLiteScope(t, st)
	ctx := context.Background()
	row := pluginActionRow(tenant, "default-state", "h")
	row.State = ""
	row.RetrySafe = false
	stored, created, err := st.EnqueuePluginAction(ctx, row)
	if err != nil || !created {
		t.Fatalf("enqueue: created=%v err=%v", created, err)
	}
	// SQLite parity with PostgreSQL: an empty caller state is born pending, not
	// a CHECK violation.
	if stored.State != PluginActionPending {
		t.Fatalf("stored state = %q, want pending", stored.State)
	}
}

func TestSQLitePluginActionStartupRecoveryLiveLease(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "control.db"))
	tenant, _ := mustCreateSQLiteScope(t, st)
	ctx := context.Background()
	if _, _, err := st.EnqueuePluginAction(ctx, pluginActionRow(tenant, "live-lease", "h")); err != nil {
		t.Fatal(err)
	}
	task, ok, err := st.ClaimPluginAction(ctx, tenant, "crashed-kernel", time.Hour)
	if err != nil || !ok {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	recovered, err := st.RecoverRunningPluginActions(ctx, tenant, "kernel restarted")
	if err != nil {
		t.Fatal(err)
	}
	if len(recovered) != 1 || recovered[0].ID != task.ID ||
		recovered[0].State != PluginActionUnknown || recovered[0].PreviousOwner != "crashed-kernel" {
		t.Fatalf("recovered = %+v", recovered)
	}
	settled, err := st.GetPluginAction(ctx, tenant, task.ID)
	if err != nil || settled.State != PluginActionUnknown {
		t.Fatalf("stored after recovery = %+v err=%v", settled, err)
	}
}
