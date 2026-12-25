package browserport

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// ctxCheckingJournalStore proves the terminal unknown-outcome write is detached:
// it refuses a canceled context.
type ctxCheckingJournalStore struct {
	*fakeJournalStore
}

func (s ctxCheckingJournalStore) Record(ctx context.Context, entry JournalEntry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.fakeJournalStore.Record(ctx, entry)
}

// ctxCheckingAuditStore proves the terminal audit write is detached: it refuses
// a canceled context.
type ctxCheckingAuditStore struct {
	inner *MemoryAudit
}

func (s ctxCheckingAuditStore) RecordAudit(ctx context.Context, event AuditEvent) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.inner.RecordAudit(ctx, event)
}

type unknownOutcomePort struct{}

func (unknownOutcomePort) Execute(context.Context, Request) Result {
	return Result{
		Outcome:   OutcomeUnknownOutcome,
		LeaseID:   "lease-1",
		Attempted: true,
		Error:     &Error{Code: CodeUnknownOutcome, Message: "the side effect was dispatched"},
		Evidence:  Evidence{HTMLSha256: strings.Repeat("a", 64)},
	}
}

func (unknownOutcomePort) Heartbeat(context.Context, Invocation, AccountRef, ProfileRef, string) (LeaseInfo, *Error) {
	return LeaseInfo{}, &Error{Code: CodeAdapterUnavailable}
}

func TestWireUnknownOutcomeSurvivesCanceledRequest(t *testing.T) {
	memory := NewMemoryAudit()
	journalStore := ctxCheckingJournalStore{newFakeJournalStore()}
	fixture := newWireFixtureWithStores(t, 0, unknownOutcomePort{}, journalStore, ctxCheckingAuditStore{inner: memory})

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	call := fixture.baseCall(t, CommandClick)
	call.LeaseID = "lease-1"
	call.Args["selector"] = "#pay"
	recorder := fixture.callWithContext(t, call, fixture.secret, canceled)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body.String())
	}
	result := decodeWireResult(t, recorder)
	if result.Outcome != OutcomeUnknownOutcome || result.JournalID == "" {
		t.Fatalf("unknown outcome = %+v", result.Result)
	}

	events := memory.Events()
	command := findAuditEvent(events, func(event AuditEvent) bool {
		return event.Kind == AuditKindCommand && event.Command == CommandClick
	})
	if command == nil || command.JournalID != result.JournalID ||
		command.Outcome != OutcomeUnknownOutcome {
		t.Fatalf("command audit = %+v", command)
	}
	record := findAuditEvent(events, func(event AuditEvent) bool {
		return event.Kind == AuditKindJournal && event.Operation == AuditOperationRecord
	})
	if record == nil || record.JournalID != result.JournalID {
		t.Fatalf("journal record audit = %+v", record)
	}
}

func TestWireAuditsCancelledCommandWithCanceledRequest(t *testing.T) {
	fixture := newWireFixture(t, 0)
	leaseID := openLease(t, fixture, "https://mock.example/dashboard")

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	state := fixture.baseCall(t, CommandGetState)
	state.LeaseID = leaseID
	recorder := fixture.callWithContext(t, state, fixture.secret, canceled)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body.String())
	}
	result := decodeWireResult(t, recorder)
	if result.Outcome != OutcomeCancelled || result.Error == nil ||
		result.Error.Code != CodeCancelled {
		t.Fatalf("cancelled result = %+v", result.Result)
	}
	event := commandAudit(t, fixture, CommandGetState)
	if event.Outcome != OutcomeCancelled || event.ErrorCode != CodeCancelled {
		t.Fatalf("cancelled command audit = %+v", event)
	}
}

func TestAuditorWritesWithCanceledContext(t *testing.T) {
	memory := NewMemoryAudit()
	auditor, err := NewAuditor(ctxCheckingAuditStore{inner: memory})
	if err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := auditor.Record(canceled, validCommandAuditEvent()); err != nil {
		t.Fatalf("record with canceled context: %v", err)
	}
	if len(memory.Events()) != 1 {
		t.Fatalf("events = %+v", memory.Events())
	}
}

func TestJournalRecordUnknownWritesWithCanceledContext(t *testing.T) {
	memory := NewMemoryAudit()
	auditor, _ := NewAuditor(ctxCheckingAuditStore{inner: memory})
	journal, err := NewJournal(ctxCheckingJournalStore{newFakeJournalStore()}, 0)
	if err != nil {
		t.Fatal(err)
	}
	journal.SetAuditor(auditor)

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	invocation := testInvocation()
	entry, err := journal.RecordUnknown(canceled, invocation, "req-1", Request{
		Invocation: invocation, AccountRef: "acct-alpha", ProfileRef: "profile-alpha",
		Command: CommandClick, LeaseID: "lease-1",
	}, Result{Outcome: OutcomeUnknownOutcome, Attempted: true})
	if err != nil {
		t.Fatalf("record unknown with canceled context: %v", err)
	}
	if entry.JournalID == "" {
		t.Fatal("no journal id")
	}
	if len(memory.Events()) != 1 || memory.Events()[0].JournalID != entry.JournalID {
		t.Fatalf("audit events = %+v", memory.Events())
	}
}

type leaseEventPort struct {
	mu     sync.Mutex
	events []LeaseEvent
}

func (p *leaseEventPort) Execute(context.Context, Request) Result {
	return Result{Outcome: OutcomeFailed, Error: &Error{Code: CodeAdapterUnavailable}}
}

func (p *leaseEventPort) Heartbeat(context.Context, Invocation, AccountRef, ProfileRef, string) (LeaseInfo, *Error) {
	return LeaseInfo{}, &Error{Code: CodeAdapterUnavailable}
}

func (p *leaseEventPort) PeekLeaseEvents() []LeaseEvent {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]LeaseEvent, len(p.events))
	copy(out, p.events)
	return out
}

func (p *leaseEventPort) AckLeaseEvents(count int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if count <= 0 {
		return
	}
	if count >= len(p.events) {
		p.events = nil
		return
	}
	p.events = append([]LeaseEvent(nil), p.events[count:]...)
}

type scriptedAuditStore struct {
	mu     sync.Mutex
	failAt int
	calls  int
	events []AuditEvent
}

func (s *scriptedAuditStore) RecordAudit(_ context.Context, event AuditEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.failAt > 0 && s.calls == s.failAt {
		return errors.New("injected audit failure")
	}
	s.events = append(s.events, event)
	return nil
}

func (s *scriptedAuditStore) Events() []AuditEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]AuditEvent, len(s.events))
	copy(out, s.events)
	return out
}

func (s *scriptedAuditStore) SetFailAt(call int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failAt = call
}

func testLeaseEvent(leaseID string) LeaseEvent {
	return LeaseEvent{
		At:         time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC),
		Reason:     LeaseExpired,
		LeaseID:    leaseID,
		TenantID:   "tenant-a",
		BotID:      "bot-a",
		AccountID:  "account-a",
		SessionID:  "session-a",
		ToolCallID: "call-a",
		PluginID:   "lens",
		AccountRef: "acct-alpha",
		ProfileRef: "profile-alpha",
	}
}

func TestExecutorLeaseDrainKeepsEventsAfterFailure(t *testing.T) {
	port := &leaseEventPort{events: []LeaseEvent{
		testLeaseEvent("lease-1"), testLeaseEvent("lease-2"), testLeaseEvent("lease-3"),
	}}
	store := &scriptedAuditStore{failAt: 2}
	auditor, err := NewAuditor(store)
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	executor, err := NewExecutor(ExecutorOptions{
		Port: port, Audit: auditor, Adapter: "test",
		Logger: slog.New(slog.NewTextHandler(&logs, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := executor.SweepLeaseAudits(context.Background()); err == nil {
		t.Fatal("drain succeeded despite the injected audit failure")
	}
	if got := store.Events(); len(got) != 1 || got[0].LeaseID != "lease-1" {
		t.Fatalf("written events = %+v", got)
	}
	remaining := port.PeekLeaseEvents()
	if len(remaining) != 2 || remaining[0].LeaseID != "lease-2" || remaining[1].LeaseID != "lease-3" {
		t.Fatalf("remaining events = %+v", remaining)
	}
	logged := logs.String()
	if !strings.Contains(logged, "event retained") || !strings.Contains(logged, "lease-2") {
		t.Fatalf("failure log = %q", logged)
	}

	store.SetFailAt(0)
	if err := executor.SweepLeaseAudits(context.Background()); err != nil {
		t.Fatalf("drain after recovery: %v", err)
	}
	if got := store.Events(); len(got) != 3 ||
		got[1].LeaseID != "lease-2" || got[2].LeaseID != "lease-3" {
		t.Fatalf("recovered events = %+v", got)
	}
	if remaining := port.PeekLeaseEvents(); len(remaining) != 0 {
		t.Fatalf("events left after recovery: %+v", remaining)
	}
}

func TestWireSweepsNaturalLeaseExpiry(t *testing.T) {
	fixture := newWireFixture(t, 0)
	beta := fixture.baseCall(t, CommandOpen)
	beta.AccountRef = "acct-beta"
	beta.ProfileRef = "profile-beta"
	beta.Invocation = fixture.envelopeForPrincipal(t, "tenant-a", "bot-1", "account-2", "session-2", "call-beta")
	beta.Args["url"] = "https://mock.example/dashboard"
	openedBeta := decodeWireResult(t, fixture.call(t, beta, fixture.secret))
	if openedBeta.LeaseID == "" || openedBeta.Outcome != OutcomeOK {
		t.Fatalf("beta open = %+v", openedBeta.Result)
	}
	alphaLease := openLease(t, fixture, "https://mock.example/dashboard")

	fixture.mock.clock.Advance(DefaultLeaseTTL + time.Second)
	if err := fixture.wire.SweepLeaseAudits(context.Background()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	leases := map[string]AuditEvent{}
	for _, event := range fixture.audit.Events() {
		if event.Kind == AuditKindLease && event.Operation == AuditOperationExpiry {
			leases[event.LeaseID] = event
		}
	}
	if len(leases) != 2 {
		t.Fatalf("expiry rows = %+v", leases)
	}
	for _, leaseID := range []string{alphaLease, openedBeta.LeaseID} {
		event, ok := leases[leaseID]
		if !ok || event.LeaseReason != LeaseExpired || event.ErrorCode != CodeLeaseLost {
			t.Fatalf("expiry row for %s = %+v", leaseID, event)
		}
	}
}
