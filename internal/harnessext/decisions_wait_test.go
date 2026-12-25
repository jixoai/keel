package harnessext

// Regression for issue #635: DecisionBroker.Wait registered its waiter only
// after reading the row, so a settle that saved and notified between the read
// and the registration woke nobody and Wait blocked until its context ended.

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// waitReadKey marks the store reads made by the waiter's context. The wrapper
// serves the pre-settle snapshot for the first staleReads of those reads and
// blocks the first one until the test releases it, so the settle (which reads
// and writes the real row on a plain context) wins while the waiter is still
// inside its read sequence.
type waitReadKey struct{}

type staleReadDecisionStore struct {
	*MemoryDecisionStore
	mu         sync.Mutex
	armed      bool
	snapshot   DecisionRow
	staleReads int
	reads      int
	started    chan struct{}
	release    chan struct{}
}

func (s *staleReadDecisionStore) arm(snapshot DecisionRow, staleReads int) {
	s.mu.Lock()
	s.armed = true
	s.snapshot = snapshot
	s.staleReads = staleReads
	s.reads = 0
	s.started = make(chan struct{})
	s.release = make(chan struct{})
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
	snapshot, started, release := s.snapshot, s.started, s.release
	stale := read < s.staleReads
	s.mu.Unlock()
	if read == 0 {
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
			return DecisionRow{}, ctx.Err()
		}
	}
	if stale {
		return snapshot, nil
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
			store.arm(openRow, 2)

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
			case <-store.started:
			case <-time.After(2 * time.Second):
				t.Fatal("Wait never reached its first store read")
			}
			// The settle runs while Wait is paused in its first read, before the
			// waiter could complete its read-and-register sequence on the old code.
			want := tc.settle(t, broker, tenant, session, decisionID)
			store.mu.Lock()
			release := store.release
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
