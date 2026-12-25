package harnessext

// Regression for issue #635: DecisionBroker.Wait must register its waiter and
// only then re-check the row. Registering after the check leaves a window where
// a settle saves and notifies while no waiter exists, and Wait blocks until its
// context ends.

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// waitReadKey marks the store reads made by the waiter's context. The wrapper
// serves the pre-settle snapshot for the waiter's first staleReads reads, and
// blocks the waiter on read gateRead until the test releases it. The gate sits
// on the read that follows addWaiter on the fixed code (the post-registration
// re-check) and precedes addWaiter on the recheck-before-register variant, so
// the settle runs while the waiter is paused there.
type waitReadKey struct{}

type staleReadDecisionStore struct {
	*MemoryDecisionStore
	mu          sync.Mutex
	armed       bool
	snapshot    DecisionRow
	staleReads  int
	gateRead    int
	reads       int
	gateStarted chan struct{}
	gateOnce    sync.Once
	gateRelease chan struct{}
}

func (s *staleReadDecisionStore) arm(snapshot DecisionRow, staleReads, gateRead int) {
	s.mu.Lock()
	s.armed = true
	s.snapshot = snapshot
	s.staleReads = staleReads
	s.gateRead = gateRead
	s.reads = 0
	s.gateStarted = make(chan struct{})
	s.gateRelease = make(chan struct{})
	s.mu.Unlock()
}

func (s *staleReadDecisionStore) Get(ctx context.Context, tenantID, sessionID, decisionID uuid.UUID) (DecisionRow, error) {
	if ctx.Value(waitReadKey{}) == nil {
		return s.MemoryDecisionStore.Get(ctx, tenantID, sessionID, decisionID)
	}
	s.mu.Lock()
	if !s.armed {
		s.mu.Unlock()
		return s.MemoryDecisionStore.Get(ctx, tenantID, sessionID, decisionID)
	}
	read := s.reads
	s.reads++
	snapshot, gateRead, started, release := s.snapshot, s.gateRead, s.gateStarted, s.gateRelease
	stale := read < s.staleReads
	gate := read == gateRead
	s.mu.Unlock()
	if gate {
		s.gateOnce.Do(func() { close(started) })
		select {
		case <-release:
		case <-ctx.Done():
			return DecisionRow{}, ctx.Err()
		}
	}
	if stale {
		return copyDecisionRow(snapshot), nil
	}
	return s.MemoryDecisionStore.Get(ctx, tenantID, sessionID, decisionID)
}

func TestDecisionBrokerWaitLostWakeup(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		settle func(t *testing.T, broker *DecisionBroker, tenant, session, decisionID uuid.UUID) DecisionStatus
	}{
		{"answer", func(t *testing.T, broker *DecisionBroker, tenant, session, decisionID uuid.UUID) DecisionStatus {
			t.Helper()
			settled, _, err := broker.Answer(ctx, AnswerDecisionRequest{
				TenantID: tenant, SessionID: session, DecisionID: decisionID, OptionID: "yes",
			})
			if err != nil {
				t.Fatalf("answer: %v", err)
			}
			return settled.Status
		}},
		{"expire", func(t *testing.T, broker *DecisionBroker, tenant, session, decisionID uuid.UUID) DecisionStatus {
			t.Helper()
			settled, changed, err := broker.Expire(ctx, tenant, session, decisionID, "deadline passed")
			if err != nil || !changed {
				t.Fatalf("expire: changed=%v err=%v", changed, err)
			}
			return settled.Status
		}},
		{"cancel", func(t *testing.T, broker *DecisionBroker, tenant, session, decisionID uuid.UUID) DecisionStatus {
			t.Helper()
			if !broker.CancelDecision(ctx, tenant, session, decisionID, "test cancel") {
				t.Fatal("cancel: decision was not cancelled")
			}
			return DecisionCancelled
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &staleReadDecisionStore{MemoryDecisionStore: NewMemoryDecisionStore()}
			broker := NewDecisionBroker(DecisionBrokerOptions{Store: store, Logger: testLogger()})
			defer broker.Close()
			tenant, session := uuid.New(), uuid.New()
			opened, _, err := broker.Open(ctx, OpenDecisionRequest{
				TenantID: tenant, SessionID: session, RequestID: "lost-wakeup-" + tc.name,
				Prompt: "Approve?", Options: []DecisionOption{{ID: "yes"}, {ID: "no"}}, Timeout: time.Minute,
			})
			if err != nil {
				t.Fatal(err)
			}
			decisionID := uuid.MustParse(opened.DecisionID)
			openRow, err := store.MemoryDecisionStore.Get(ctx, tenant, session, decisionID)
			if err != nil {
				t.Fatal(err)
			}
			// Read sequence on the fixed code:
			//   0 initial Get, 1 initial expireRow's expireIfDue Get,
			//   (addWaiter)
			//   2 re-check Get (gate), 3 re-check expireRow's expireIfDue Get,
			//   (select on ch -> wakes)
			//   4 post-wake Get, 5 post-wake expireRow Get.
			// All four pre-select reads return the stale open snapshot; the
			// post-wake reads return the real terminal row.
			store.arm(openRow, 4, 2)

			waitCtx, cancel := context.WithTimeout(context.WithValue(ctx, waitReadKey{}, true), 500*time.Millisecond)
			defer cancel()
			type waitResult struct {
				decision Decision
				err      error
			}
			waited := make(chan waitResult, 1)
			go func() {
				decision, err := broker.Wait(waitCtx, tenant, session, decisionID)
				waited <- waitResult{decision: decision, err: err}
			}()

			select {
			case <-store.gateStarted:
			case <-time.After(time.Second):
				cancel()
				select {
				case <-waited:
				case <-time.After(time.Second):
				}
				t.Fatal("Wait never issued the post-registration re-check read")
			}
			// The settle runs while Wait is paused at the re-check read: on the
			// fixed code the waiter is already registered and the notify lands in
			// its channel; on the re-check-before-register variant the notify has
			// no waiter yet.
			want := tc.settle(t, broker, tenant, session, decisionID)
			store.mu.Lock()
			release := store.gateRelease
			store.mu.Unlock()
			close(release)

			select {
			case got := <-waited:
				if got.err != nil {
					t.Fatalf("Wait returned %v, want the terminal decision", got.err)
				}
				if got.decision.Status != want {
					t.Fatalf("Wait returned status %q, want %q", got.decision.Status, want)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("Wait did not return")
			}
		})
	}
}
