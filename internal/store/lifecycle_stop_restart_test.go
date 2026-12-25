package store

// Restart durability for the stop protocol: the subtree edges and pending
// placeholder are rows, not process memory, so a fresh store handle must find
// the same target set and replay the committed stop event from the log.

import (
	"context"
	"path/filepath"
	"testing"
)

func TestLifecycleStopSubtreeSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "stop-restart.db")
	st := openSQLiteTestStore(t, path)
	tenant := lcTenant(t, st)
	parentSession, parentCard := lcSessionWithCard(t, st, tenant)
	parentRun, err := st.CreateRun(ctx, CreateRunRequest{TenantID: tenant, SessionID: parentSession, TaskID: parentCard.TaskID})
	if err != nil {
		t.Fatal(err)
	}
	childSession := lcSession(t, st, tenant)
	childCard, err := st.EnsureTaskCard(ctx, tenant, childSession, "")
	if err != nil {
		t.Fatal(err)
	}
	placeholder, err := st.CreateSpawnPlaceholder(ctx, SpawnPlaceholderRequest{
		TenantID: tenant, SessionID: childSession, TaskID: childCard.TaskID,
		Kind: RunKindSubagent, SpawnParentSessionID: parentSession,
		SpawnParentRunID: parentRun.Run.RunID, SpawnRootRunID: parentRun.Run.RunID,
	})
	if err != nil {
		t.Fatalf("spawn placeholder: %v", err)
	}
	st.Close()
	reopened := openSQLiteTestStore(t, path)
	res, err := reopened.BeginStop(ctx, BeginStopRequest{
		TenantID: tenant, RequestID: "restart-subtree",
		Scope: StopScope{Kind: StopScopeSessionSubtree, SessionID: &parentSession},
	})
	if err != nil {
		t.Fatalf("stop after restart: %v", err)
	}
	targets := lcTargetsByRun(res)
	if len(targets) != 2 {
		t.Fatalf("restart targets = %+v, want parent and child placeholder", targets)
	}
	if target, ok := targets[placeholder.RunID]; !ok || target.StatusBefore != RunStatusQueued ||
		target.StatusAfter != RunStatusCanceled || !target.Terminal {
		t.Fatalf("restart child target = %+v ok=%v", target, ok)
	}
	events, err := reopened.LoadEvents(ctx, tenant, childSession, 0, 100)
	if err != nil {
		t.Fatalf("load child events after restart: %v", err)
	}
	found := false
	for _, event := range events {
		if event.Kind == EventRunCanceled {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("restart child events = %+v, want run.canceled", events)
	}
	// Replaying the same request after restart returns the same batch and
	// appends no second event.
	replay, err := reopened.BeginStop(ctx, BeginStopRequest{
		TenantID: tenant, RequestID: "restart-subtree",
		Scope: StopScope{Kind: StopScopeSessionSubtree, SessionID: &parentSession},
	})
	if err != nil || !replay.Replayed || replay.StopID != res.StopID || replay.Epoch != res.Epoch {
		t.Fatalf("restart replay = %+v err=%v", replay, err)
	}
	again, err := reopened.LoadEvents(ctx, tenant, childSession, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	canceled := 0
	for _, event := range again {
		if event.Kind == EventRunCanceled {
			canceled++
		}
	}
	if canceled != 1 {
		t.Fatalf("run.canceled after replay = %d, want 1", canceled)
	}
}
