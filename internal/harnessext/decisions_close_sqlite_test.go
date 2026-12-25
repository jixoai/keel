package harnessext

// SQLite parity for the DecisionBroker close gate (issue #108 item 8): a timer
// callback that fires while Close runs must not write the decision store after
// Close returns. The callback derives from the broker context, re-checks the
// closed gate after its store read, and Close bounded-joins the callback or
// records it as abandoned.

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/store"
)

// gatedDecisionStore wraps the durable store to pin the callback interleaving.
// blockOnGet is the 1-based Get call that blocks until release; blockOnSave
// blocks the expiry write until release. The durable calls run on a background
// context: the point of the test is that a store which ignores cancellation is
// still protected by the broker's closed gate, not by ctx alone.
type gatedDecisionStore struct {
	inner      DecisionStore
	blockOnGet int64
	gets       atomic.Int64
	getStarted chan struct{}
	getOnce    sync.Once
	getRelease chan struct{}

	blockSaves  atomic.Bool
	saveStarted chan struct{}
	saveOnce    sync.Once
	saveRelease chan struct{}
	saves       atomic.Int64
}

func newGatedDecisionStore(inner DecisionStore) *gatedDecisionStore {
	return &gatedDecisionStore{
		inner:       inner,
		getStarted:  make(chan struct{}),
		getRelease:  make(chan struct{}),
		saveStarted: make(chan struct{}),
		saveRelease: make(chan struct{}),
	}
}

func (s *gatedDecisionStore) Create(ctx context.Context, row DecisionRow) error {
	return s.inner.Create(ctx, row)
}

func (s *gatedDecisionStore) Get(_ context.Context, tenantID, sessionID, decisionID uuid.UUID) (DecisionRow, error) {
	if s.blockOnGet > 0 && s.gets.Add(1) == s.blockOnGet {
		s.getOnce.Do(func() { close(s.getStarted) })
		<-s.getRelease
	}
	return s.inner.Get(context.Background(), tenantID, sessionID, decisionID)
}

func (s *gatedDecisionStore) Save(_ context.Context, row DecisionRow) error {
	s.saves.Add(1)
	if s.blockSaves.Load() {
		s.saveOnce.Do(func() { close(s.saveStarted) })
		<-s.saveRelease
	}
	return s.inner.Save(context.Background(), row)
}

func (s *gatedDecisionStore) List(ctx context.Context, tenantID, sessionID uuid.UUID) ([]DecisionRow, error) {
	return s.inner.List(ctx, tenantID, sessionID)
}

func openDecisionGateStore(t *testing.T) (*store.Store, uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "decisions-close.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "close-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	return st, tenant, session
}

// TestDecisionBrokerCloseSkipsBlockedTimerWrite pins the close-while-timer-fires
// interleaving: the callback is blocked in the store read when Close starts, the
// close budget expires with the callback recorded as abandoned, and releasing
// the read makes the callback observe the closed gate instead of writing.
func TestDecisionBrokerCloseSkipsBlockedTimerWrite(t *testing.T) {
	st, tenant, session := openDecisionGateStore(t)
	inner := NewTasksDecisionStore(st)
	gated := newGatedDecisionStore(inner)
	// Open's existence read is Get #1; the timeout callback's read is #2.
	gated.blockOnGet = 2
	broker := NewDecisionBroker(DecisionBrokerOptions{Store: gated, Logger: testLogger()})

	decision, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "close-race", Prompt: "Approve?",
		Options: []DecisionOption{{ID: "yes"}, {ID: "no"}}, Timeout: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	decisionID := uuid.MustParse(decision.DecisionID)
	select {
	case <-gated.getStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout callback never reached the store")
	}

	closeCtx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	broker.CloseContext(closeCtx)
	elapsed := time.Since(start)
	if elapsed < 80*time.Millisecond {
		t.Fatalf("close returned after %s, want it to spend the callback budget", elapsed)
	}
	if elapsed > time.Second {
		t.Fatalf("close took %s, want a bounded wait", elapsed)
	}
	if got := broker.AbandonedCallbacks(); got != 1 {
		t.Fatalf("abandoned callbacks = %d, want 1", got)
	}
	if writes := gated.saves.Load(); writes != 0 {
		t.Fatalf("store writes while the callback was blocked = %d, want 0", writes)
	}

	// Release the blocked read after Close returned: the callback must re-check
	// the closed gate and skip the expiry write.
	close(gated.getRelease)
	waitFor(t, 3*time.Second, func() bool { return broker.activeCallbacks.Load() == 0 }, "callback exit")
	if writes := gated.saves.Load(); writes != 0 {
		t.Fatalf("store writes after close = %d, want 0", writes)
	}
	row, err := inner.Get(context.Background(), tenant, session, decisionID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != DecisionOpen {
		t.Fatalf("row status after abandoned callback = %s, want open", row.Status)
	}
	if second := broker.AbandonedCallbacks(); second != 1 {
		t.Fatalf("abandoned callbacks = %d after a second read, want 1", second)
	}
}

// TestDecisionBrokerCloseWaitsForRunningCallback pins the other side of the
// contract: a callback that is already writing finishes before Close returns,
// so the write is not abandoned when it lands inside the budget.
func TestDecisionBrokerCloseWaitsForRunningCallback(t *testing.T) {
	st, tenant, session := openDecisionGateStore(t)
	inner := NewTasksDecisionStore(st)
	gated := newGatedDecisionStore(inner)
	gated.blockSaves.Store(true)
	broker := NewDecisionBroker(DecisionBrokerOptions{Store: gated, Logger: testLogger()})

	if _, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "close-drain", Prompt: "Approve?",
		Options: []DecisionOption{{ID: "yes"}, {ID: "no"}}, Timeout: 50 * time.Millisecond,
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-gated.saveStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout callback never reached the expiry write")
	}

	closed := make(chan struct{})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		broker.CloseContext(ctx)
		close(closed)
	}()
	time.Sleep(50 * time.Millisecond)
	select {
	case <-closed:
		t.Fatal("close returned while the callback still held the store write")
	default:
	}
	close(gated.saveRelease)
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("close did not join the callback")
	}
	if got := broker.AbandonedCallbacks(); got != 0 {
		t.Fatalf("abandoned callbacks = %d, want 0 when the write finished in budget", got)
	}
	if writes := gated.saves.Load(); writes == 0 {
		t.Fatal("the callback's expiry write never ran")
	}
}

// TestDecisionBrokerCloseSkipsExpiryWriteAfterSecondRead pins the P1 window:
// the callback's first read succeeded and expireRow's second read was in flight
// when Close ran. Only the closed gate between that read and Save keeps the
// expiry write from starting after Close returned.
func TestDecisionBrokerCloseSkipsExpiryWriteAfterSecondRead(t *testing.T) {
	st, tenant, session := openDecisionGateStore(t)
	inner := NewTasksDecisionStore(st)
	gated := newGatedDecisionStore(inner)
	// Open's existence read is #1, the callback's first read is #2 and
	// expireRow's re-read is #3.
	gated.blockOnGet = 3
	broker := NewDecisionBroker(DecisionBrokerOptions{Store: gated, Logger: testLogger()})

	decision, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "close-race-2", Prompt: "Approve?",
		Options: []DecisionOption{{ID: "yes"}, {ID: "no"}}, Timeout: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	decisionID := uuid.MustParse(decision.DecisionID)
	select {
	case <-gated.getStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout callback never reached expireRow's read")
	}

	closeCtx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	broker.CloseContext(closeCtx)
	if got := broker.AbandonedCallbacks(); got != 1 {
		t.Fatalf("abandoned callbacks = %d, want 1", got)
	}

	// Release the in-flight read after Close returned. The expiry transition
	// must observe the closed broker and skip the Save.
	close(gated.getRelease)
	waitFor(t, 3*time.Second, func() bool { return broker.activeCallbacks.Load() == 0 }, "callback exit")
	if writes := gated.saves.Load(); writes != 0 {
		t.Fatalf("store writes after close = %d, want 0", writes)
	}
	row, err := inner.Get(context.Background(), tenant, session, decisionID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != DecisionOpen {
		t.Fatalf("row status after closed expiry = %s, want open", row.Status)
	}
}
