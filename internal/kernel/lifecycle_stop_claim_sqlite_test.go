package kernel

// Batch 2 claim-predicate tests (change: keel-durable-run-lifecycle, task 2.6).
// The claim is the only admission point: it may deliver only the session head
// while pending, or take over a running head whose active lease expired. It must
// never claim a queued/canceling/terminal head or a Run with a stop tombstone,
// and a stop that wins the race must leave no new attempt behind.

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

func TestSQLiteClaimPredicateExcludesStopAndQueuedHead(t *testing.T) {
	t.Run("pending claim then settled head is not re-claimable", func(t *testing.T) {
		f := newSQLiteLeaseFixture(t)
		lease, err := f.log.ClaimScope(f.ctx, f.scope(), "w1", time.Minute)
		if err != nil {
			t.Fatalf("claim pending: %v", err)
		}
		if lease.RunID == uuid.Nil || lease.AttemptID == uuid.Nil || lease.LeaseEpoch == 0 {
			t.Fatalf("claim identity = %+v", lease)
		}
		if err := f.log.FinishLease(f.ctx, FinishRequest{Lease: lease}); err != nil {
			t.Fatalf("finish: %v", err)
		}
		if _, err := f.log.ClaimScope(f.ctx, f.scope(), "w2", time.Minute); !errors.Is(err, ErrNoRunnable) {
			t.Fatalf("claim settled head = %v, want ErrNoRunnable", err)
		}
	})

	t.Run("stop before claim leaves no attempt", func(t *testing.T) {
		f := newSQLiteLeaseFixture(t)
		state, err := f.st.GetSessionRunState(f.ctx, f.tenant, f.session)
		if err != nil || state.HeadRunID == nil {
			t.Fatalf("session state = %+v err=%v", state, err)
		}
		runID := *state.HeadRunID
		if _, err := f.st.BeginStop(f.ctx, store.BeginStopRequest{
			TenantID: f.tenant, RequestID: "claim-after-stop",
			Scope: store.StopScope{Kind: store.StopScopeRun, RunID: &runID},
		}); err != nil {
			t.Fatalf("stop pending: %v", err)
		}
		if _, err := f.log.ClaimScope(f.ctx, f.scope(), "w1", time.Minute); !errors.Is(err, ErrNoRunnable) {
			t.Fatalf("claim after stop = %v, want ErrNoRunnable", err)
		}
		attempts, err := f.st.RunAttempts(f.ctx, f.tenant, runID)
		if err != nil || len(attempts) != 0 {
			t.Fatalf("attempts after stopped claim = %+v err=%v, want none", attempts, err)
		}
	})

	t.Run("queued spawn head has no claim", func(t *testing.T) {
		f := newSQLiteLeaseFixture(t)
		parentState, err := f.st.GetSessionRunState(f.ctx, f.tenant, f.session)
		if err != nil || parentState.HeadRunID == nil {
			t.Fatalf("parent state = %+v err=%v", parentState, err)
		}
		parentRun, err := f.st.GetRunRecord(f.ctx, f.tenant, *parentState.HeadRunID)
		if err != nil {
			t.Fatal(err)
		}
		child := uuid.New()
		if err := f.st.CreateSession(f.ctx, f.tenant, child); err != nil {
			t.Fatal(err)
		}
		card, err := f.st.EnsureTaskCard(f.ctx, f.tenant, child, "")
		if err != nil {
			t.Fatal(err)
		}
		placeholder, err := f.st.CreateSpawnPlaceholder(f.ctx, store.SpawnPlaceholderRequest{
			TenantID: f.tenant, SessionID: child, TaskID: card.TaskID,
			Kind: store.RunKindSubagent, SpawnParentSessionID: f.session,
			SpawnParentRunID: parentRun.RunID, SpawnRootRunID: parentRun.RunID,
		})
		if err != nil {
			t.Fatalf("spawn placeholder: %v", err)
		}
		childScope := Scope{TenantID: f.tenant, SessionID: child}
		if _, err := f.log.ClaimScope(f.ctx, childScope, "w1", time.Minute); !errors.Is(err, ErrNoRunnable) {
			t.Fatalf("claim queued spawn head = %v, want ErrNoRunnable", err)
		}
		attempts, err := f.st.RunAttempts(f.ctx, f.tenant, placeholder.RunID)
		if err != nil || len(attempts) != 0 {
			t.Fatalf("spawn placeholder attempts = %+v err=%v, want none", attempts, err)
		}
	})

	t.Run("expired running head is taken over", func(t *testing.T) {
		f := newSQLiteLeaseFixture(t)
		first, err := f.log.ClaimScope(f.ctx, f.scope(), "w1", 30*time.Millisecond)
		if err != nil {
			t.Fatalf("first claim: %v", err)
		}
		time.Sleep(80 * time.Millisecond)
		second, err := f.log.ClaimScope(f.ctx, f.scope(), "w2", time.Minute)
		if err != nil {
			t.Fatalf("takeover claim: %v", err)
		}
		if !second.Reclaimed || second.RunID != first.RunID || second.AttemptID == first.AttemptID {
			t.Fatalf("takeover = %+v first=%+v", second, first)
		}
		attempts, err := f.st.RunAttempts(f.ctx, f.tenant, first.RunID)
		if err != nil || len(attempts) != 2 {
			t.Fatalf("attempts after takeover = %+v err=%v, want 2", attempts, err)
		}
		var abandoned, running int
		for _, attempt := range attempts {
			switch attempt.Status {
			case store.AttemptStatusAbandoned:
				abandoned++
			case store.AttemptStatusRunning:
				running++
			}
		}
		if abandoned != 1 || running != 1 {
			t.Fatalf("attempt states after takeover = %+v", attempts)
		}
	})

	t.Run("canceling head with a live attempt is not claimable", func(t *testing.T) {
		f := newSQLiteLeaseFixture(t)
		lease, err := f.log.ClaimScope(f.ctx, f.scope(), "w1", time.Minute)
		if err != nil {
			t.Fatalf("claim: %v", err)
		}
		if _, err := f.st.BeginStop(f.ctx, store.BeginStopRequest{
			TenantID: f.tenant, RequestID: "claim-canceling",
			Scope: store.StopScope{Kind: store.StopScopeRun, RunID: &lease.RunID},
		}); err != nil {
			t.Fatalf("stop running: %v", err)
		}
		if _, err := f.log.ClaimScope(f.ctx, f.scope(), "w2", time.Minute); err == nil ||
			(!errors.Is(err, ErrNoRunnable) && !errors.Is(err, ErrLeaseHeld)) {
			t.Fatalf("claim canceling head = %v, want no claim (ErrNoRunnable/ErrLeaseHeld)", err)
		}
		attempts, err := f.st.RunAttempts(f.ctx, f.tenant, lease.RunID)
		if err != nil || len(attempts) != 1 || attempts[0].AttemptID != lease.AttemptID {
			t.Fatalf("attempts after refused claim = %+v err=%v, want only %s", attempts, err, lease.AttemptID)
		}
		if err := f.log.FinishLease(f.ctx, FinishRequest{Lease: lease}); err != nil {
			t.Fatalf("finish canceled: %v", err)
		}
		run, err := f.st.GetRunRecord(f.ctx, f.tenant, lease.RunID)
		if err != nil || run.Status != store.RunStatusCanceled {
			t.Fatalf("run after finish = %+v err=%v, want canceled", run, err)
		}
		if run.LastError != "" {
			t.Fatalf("canceled run last_error = %q, want empty (stop is not a failure)", run.LastError)
		}
		if _, err := f.log.ClaimScope(f.ctx, f.scope(), "w3", time.Minute); !errors.Is(err, ErrNoRunnable) {
			t.Fatalf("claim canceled head = %v, want ErrNoRunnable", err)
		}
	})

	t.Run("release of a canceling head leaves last_error empty", func(t *testing.T) {
		f := newSQLiteLeaseFixture(t)
		lease, err := f.log.ClaimScope(f.ctx, f.scope(), "w1", time.Minute)
		if err != nil {
			t.Fatalf("claim: %v", err)
		}
		if _, err := f.st.BeginStop(f.ctx, store.BeginStopRequest{
			TenantID: f.tenant, RequestID: "release-canceling",
			Scope: store.StopScope{Kind: store.StopScopeRun, RunID: &lease.RunID},
		}); err != nil {
			t.Fatalf("stop running: %v", err)
		}
		if err := f.log.ReleaseLease(f.ctx, f.scope(), lease.Token); err != nil {
			t.Fatalf("release canceling: %v", err)
		}
		run, err := f.st.GetRunRecord(f.ctx, f.tenant, lease.RunID)
		if err != nil || run.Status != store.RunStatusCanceled {
			t.Fatalf("run after release = %+v err=%v, want canceled", run, err)
		}
		if run.LastError != "" {
			t.Fatalf("released canceled run last_error = %q, want empty", run.LastError)
		}
	})
}
