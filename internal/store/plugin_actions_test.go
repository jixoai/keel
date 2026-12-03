package store

// PostgreSQL parity for durable plugin action tasks (change keel-plugin-runtime).
// Runs only when KEEL_TEST_DSN names a database; the SQLite build's equivalent
// tests always run (plugin_actions_sqlite_test.go).

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func pgPluginActionRow(tenantID uuid.UUID, key string) PluginActionTaskRow {
	now := time.Now().UTC()
	return PluginActionTaskRow{
		ID: uuid.New(), TenantID: tenantID, PluginID: "test.echo", Method: "echo",
		IdempotencyKey: key, Payload: json.RawMessage(`{"n":1}`), PayloadSHA256: "hash-" + key,
		RetrySafe: true, State: PluginActionPending, CreatedAt: now, UpdatedAt: now,
	}
}

func TestPGPluginActionTasks(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "plugin-action-"+tenant.String()[:8]); err != nil {
		t.Fatal(err)
	}
	row := pgPluginActionRow(tenant, "key-"+uuid.NewString())
	stored, created, err := st.EnqueuePluginAction(ctx, row)
	if err != nil || !created || stored.ID != row.ID {
		t.Fatalf("enqueue: created=%v stored=%+v err=%v", created, stored, err)
	}
	replay, created, err := st.EnqueuePluginAction(ctx, row)
	if err != nil || created || replay.ID != row.ID {
		t.Fatalf("replay: created=%v id=%s err=%v", created, replay.ID, err)
	}
	conflict := row
	conflict.ID = uuid.New()
	conflict.PayloadSHA256 = "different"
	if _, _, err := st.EnqueuePluginAction(ctx, conflict); !errors.Is(err, ErrPluginActionConflict) {
		t.Fatalf("conflict error = %v, want ErrPluginActionConflict", err)
	}

	// Concurrent claim: exactly one winner.
	var wg sync.WaitGroup
	results := make(chan PluginActionTaskRow, 2)
	for index := 0; index < 2; index++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			task, ok, err := st.ClaimPluginAction(ctx, tenant, "worker-"+string(rune('a'+index)), time.Minute)
			if err != nil {
				t.Errorf("claim: %v", err)
				return
			}
			if ok {
				results <- task
			}
		}(index)
	}
	wg.Wait()
	close(results)
	claims := make([]PluginActionTaskRow, 0, 2)
	for task := range results {
		claims = append(claims, task)
	}
	if len(claims) != 1 {
		t.Fatalf("claims = %d, want exactly one", len(claims))
	}
	owner := claims[0].LeaseOwner
	if ok, err := st.RenewPluginAction(ctx, tenant, stored.ID, owner, time.Minute); err != nil || !ok {
		t.Fatalf("renew: ok=%v err=%v", ok, err)
	}
	if ok, err := st.SettlePluginAction(ctx, tenant, stored.ID, "stale-owner", PluginActionSucceeded, nil, "", ""); err != nil || ok {
		t.Fatalf("stale settle: ok=%v err=%v, want refused", ok, err)
	}
	if ok, err := st.SettlePluginAction(ctx, tenant, stored.ID, owner, PluginActionSucceeded, json.RawMessage(`{"ok":true}`), "", ""); err != nil || !ok {
		t.Fatalf("settle: ok=%v err=%v", ok, err)
	}

	// Lease expiry -> unknown with the previous owner retained.
	row2 := pgPluginActionRow(tenant, "key-"+uuid.NewString())
	if _, _, err := st.EnqueuePluginAction(ctx, row2); err != nil {
		t.Fatal(err)
	}
	task2, ok, err := st.ClaimPluginAction(ctx, tenant, "crashed-owner", 40*time.Millisecond)
	if err != nil || !ok {
		t.Fatalf("claim2: ok=%v err=%v", ok, err)
	}
	time.Sleep(80 * time.Millisecond)
	expired, err := st.ExpirePluginActionLeases(ctx, tenant, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if len(expired) != 1 || expired[0].ID != task2.ID || expired[0].PreviousOwner != "crashed-owner" {
		t.Fatalf("expired = %+v", expired)
	}
	settled, err := st.ResolvePluginAction(ctx, tenant, task2.ID, PluginActionFailed, nil, "outcome_unknown", "no record")
	if err != nil || settled.State != PluginActionFailed {
		t.Fatalf("resolve = %+v err=%v", settled, err)
	}

	// Kernel restart inside a live lease: startup recovery marks running
	// unknown even though the 1h lease has not expired.
	row3 := pgPluginActionRow(tenant, "key-"+uuid.NewString())
	if _, _, err := st.EnqueuePluginAction(ctx, row3); err != nil {
		t.Fatal(err)
	}
	task3, ok, err := st.ClaimPluginAction(ctx, tenant, "crashed-kernel", time.Hour)
	if err != nil || !ok {
		t.Fatalf("claim3: ok=%v err=%v", ok, err)
	}
	recovered, err := st.RecoverRunningPluginActions(ctx, tenant, "kernel restarted")
	if err != nil {
		t.Fatal(err)
	}
	if len(recovered) != 1 || recovered[0].ID != task3.ID ||
		recovered[0].State != PluginActionUnknown || recovered[0].PreviousOwner != "crashed-kernel" {
		t.Fatalf("recovered = %+v", recovered)
	}

	// Tenant isolation.
	other := uuid.New()
	if err := st.CreateTenant(ctx, other, "plugin-action-other-"+other.String()[:8]); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetPluginAction(ctx, other, stored.ID); !errors.Is(err, ErrPluginActionNotFound) {
		t.Fatalf("foreign get error = %v, want ErrPluginActionNotFound", err)
	}
	if rows, err := st.ListPluginActions(ctx, other, 10); err != nil || len(rows) != 0 {
		t.Fatalf("foreign list = %d err=%v, want none", len(rows), err)
	}
	if _, ok, err := st.ClaimPluginAction(ctx, other, "foreign", time.Minute); err != nil || ok {
		t.Fatalf("foreign claim: ok=%v err=%v", ok, err)
	}

	// PostgreSQL parity with SQLite: an empty caller state is born pending.
	emptyState := pgPluginActionRow(tenant, "empty-"+uuid.NewString())
	emptyState.State = ""
	emptyStored, created, err := st.EnqueuePluginAction(ctx, emptyState)
	if err != nil || !created || emptyStored.State != PluginActionPending {
		t.Fatalf("empty-state enqueue = %+v created=%v err=%v", emptyStored, created, err)
	}
}
