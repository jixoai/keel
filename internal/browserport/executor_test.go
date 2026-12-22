package browserport

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

// --- executor test helpers ---

type countingPort struct {
	mu    sync.Mutex
	calls int
}

func (p *countingPort) Execute(context.Context, Request) Result {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	return Result{Outcome: OutcomeOK}
}

func (p *countingPort) Heartbeat(context.Context, Invocation, AccountRef, ProfileRef, string) (LeaseInfo, *Error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	return LeaseInfo{LeaseID: "lease-1"}, nil
}

func (p *countingPort) Calls() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

func testModelRequest(profileRef ProfileRef) Request {
	return Request{
		Invocation: Invocation{
			TenantID: "tenant-a", BotID: "bot-1", AccountID: "account-1",
			SessionID: "session-1", ToolCallID: "call-1",
		},
		AccountRef: "keel-account:account-1",
		ProfileRef: profileRef,
		Command:    CommandOpen,
		Args:       Args{URL: "https://mock.example/dashboard"},
	}
}

func canonicalMock(clock *Clock, ttl, maxLifetime time.Duration) *Mock {
	return NewMock(MockConfig{
		Clock:       clock,
		TTL:         ttl,
		MaxLifetime: maxLifetime,
		Bindings: []Binding{{
			TenantID: "tenant-a", AccountID: "account-1",
			AccountRef: "keel-account:account-1",
			ProfileRef: "keel-profile:account-1:default",
		}},
	})
}

type executorFixture struct {
	executor *Executor
	mock     *Mock
	clock    *Clock
	audit    *MemoryAudit
	journal  *Journal
	jstore   *fakeJournalStore
}

func newExecutorFixture(t *testing.T, interval time.Duration, ttl, maxLifetime time.Duration) executorFixture {
	t.Helper()
	clock := NewClock(DefaultMockTime)
	mock := canonicalMock(clock, ttl, maxLifetime)
	auditStore := NewMemoryAudit()
	auditor, err := NewAuditor(auditStore)
	if err != nil {
		t.Fatalf("auditor: %v", err)
	}
	jstore := newFakeJournalStore()
	journal, err := NewJournal(jstore, 0)
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	journal.SetAuditor(auditor)
	executor, err := NewExecutor(ExecutorOptions{
		Port:                 mock,
		Audit:                auditor,
		Journal:              journal,
		Adapter:              "mock",
		HumanRenewalInterval: interval,
	})
	if err != nil {
		t.Fatalf("executor: %v", err)
	}
	t.Cleanup(executor.Close)
	return executorFixture{executor: executor, mock: mock, clock: clock, audit: auditStore, journal: journal, jstore: jstore}
}

func (f executorFixture) heartbeats() int {
	count := 0
	for _, event := range f.audit.Events() {
		if event.Kind == AuditKindLease && event.Operation == AuditOperationHeartbeat {
			count++
		}
	}
	return count
}

func (f executorFixture) pendingRenewals() int {
	f.executor.renewalMu.Lock()
	defer f.executor.renewalMu.Unlock()
	return len(f.executor.renewals)
}

func waitFor(t *testing.T, what string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// --- requestId validation ---

func TestExecutorValidatesRequestIDBeforeDispatch(t *testing.T) {
	port := &countingPort{}
	auditor, err := NewAuditor(NewMemoryAudit())
	if err != nil {
		t.Fatal(err)
	}
	executor, err := NewExecutor(ExecutorOptions{Port: port, Audit: auditor, Adapter: "test"})
	if err != nil {
		t.Fatal(err)
	}
	request := testModelRequest("keel-profile:account-1:default")
	for _, invalid := range []string{"", "  ", "two words", strings.Repeat("x", 129), "line\nbreak"} {
		execution := executor.Execute(context.Background(), request, invalid)
		if execution.Err == nil || execution.Err.Code != CodeAdapterUnavailable || execution.Err.Retryable {
			t.Fatalf("requestId %q: execution = %+v", invalid, execution)
		}
		if _, _, heartbeatErr := executor.Heartbeat(context.Background(), request.Invocation, request.AccountRef, request.ProfileRef, "lease-1", invalid); heartbeatErr == nil {
			t.Fatalf("heartbeat accepted requestId %q", invalid)
		}
	}
	if port.Calls() != 0 {
		t.Fatalf("port called %d times for invalid requestIds", port.Calls())
	}
	if execution := executor.Execute(context.Background(), request, "call_abc"); execution.Err != nil {
		t.Fatalf("valid requestId refused: %+v", execution)
	}
	if port.Calls() != 1 {
		t.Fatalf("port calls = %d, want 1", port.Calls())
	}
}

func TestExecutorUnknownOutcomeUsesSameRequestIDInAuditAndJournal(t *testing.T) {
	memory := NewMemoryAudit()
	auditor, err := NewAuditor(memory)
	if err != nil {
		t.Fatal(err)
	}
	jstore := newFakeJournalStore()
	journal, err := NewJournal(jstore, 0)
	if err != nil {
		t.Fatal(err)
	}
	journal.SetAuditor(auditor)
	executor, err := NewExecutor(ExecutorOptions{Port: unknownOutcomePort{}, Audit: auditor, Journal: journal, Adapter: "test"})
	if err != nil {
		t.Fatal(err)
	}
	request := Request{
		Invocation: Invocation{
			TenantID: "tenant-a", BotID: "bot-1", AccountID: "account-1",
			SessionID: "session-1", ToolCallID: "call-1",
		},
		AccountRef: "keel-account:account-1", ProfileRef: "keel-profile:account-1:default",
		Command: CommandClick, LeaseID: "lease-1", Args: Args{Selector: "#pay"},
	}
	execution := executor.Execute(context.Background(), request, "call_1")
	if execution.Err != nil {
		t.Fatalf("execute: %+v", execution.Err)
	}
	if execution.Result.Outcome != OutcomeUnknownOutcome || execution.Result.JournalID == "" {
		t.Fatalf("result = %+v", execution.Result)
	}
	var commandRow, journalRow *AuditEvent
	for index := range memory.Events() {
		event := memory.Events()[index]
		switch {
		case event.Kind == AuditKindCommand && event.Command == CommandClick:
			copyEvent := event
			commandRow = &copyEvent
		case event.Kind == AuditKindJournal && event.Operation == AuditOperationRecord:
			copyEvent := event
			journalRow = &copyEvent
		}
	}
	if commandRow == nil || commandRow.RequestID != "call_1" || commandRow.JournalID != execution.Result.JournalID {
		t.Fatalf("command row = %+v", commandRow)
	}
	if journalRow == nil || journalRow.RequestID != "call_1" || journalRow.JournalID != execution.Result.JournalID {
		t.Fatalf("journal row = %+v", journalRow)
	}
	if len(jstore.entries) != 1 {
		t.Fatalf("journal store entries = %d", len(jstore.entries))
	}
	for _, entry := range jstore.entries {
		if entry.RequestID != "call_1" {
			t.Fatalf("journal entry requestId = %q", entry.RequestID)
		}
	}
}

// --- needs_human renewal lifecycle ---

func TestExecutorRenewsPendingNeedsHumanLeaseThroughHeartbeat(t *testing.T) {
	// The mock lease registry clamps TTLs to at least 5s; advance 2s steps four
	// times (8s total, past the 5s idle TTL) while the host ticker renews.
	const (
		ttl     = 5 * time.Second
		maxLife = 10 * time.Second
		step    = 2 * time.Second
	)
	fixture := newExecutorFixture(t, 5*time.Millisecond, ttl, maxLife)
	open := testModelRequest("keel-profile:account-1:default")
	open.Args = Args{URL: "https://mock.example/login"}
	execution := fixture.executor.ExecuteModel(context.Background(), open, "call-open")
	if execution.Err != nil {
		t.Fatalf("open: %+v", execution.Err)
	}
	if execution.Result.Outcome != OutcomeNeedsHuman || execution.Result.LeaseID == "" {
		t.Fatalf("open result = %+v", execution.Result)
	}
	leaseID := execution.Result.LeaseID
	waitFor(t, "first human heartbeat", func() bool { return fixture.heartbeats() >= 1 })

	// Advance well past the idle TTL in steps smaller than the TTL, ascending
	// the mock clock only after a heartbeat has renewed the lease.
	for i := 0; i < 4; i++ {
		before := fixture.heartbeats()
		fixture.clock.Advance(step)
		waitFor(t, "human heartbeat after clock step", func() bool { return fixture.heartbeats() > before })
	}
	if total := time.Duration(4) * step; total <= ttl {
		t.Fatalf("test did not advance past TTL: %v <= %v", total, ttl)
	}

	if err := fixture.mock.AdvanceHuman("keel-profile:account-1:default"); err != nil {
		t.Fatalf("advance human: %v", err)
	}
	resume := testModelRequest("keel-profile:account-1:default")
	resume.Command = CommandResume
	resume.LeaseID = leaseID
	resumed := fixture.executor.ExecuteModel(context.Background(), resume, "call-resume")
	if resumed.Err != nil || resumed.Result.Outcome != OutcomeOK {
		t.Fatalf("resume after long human step = %+v err=%+v", resumed.Result, resumed.Err)
	}
	if pending := fixture.pendingRenewals(); pending != 0 {
		t.Fatalf("pending renewals after resolved resume = %d", pending)
	}
	// Renewal stopped: no more heartbeats after resume.
	afterResume := fixture.heartbeats()
	time.Sleep(30 * time.Millisecond)
	if got := fixture.heartbeats(); got != afterResume {
		t.Fatalf("heartbeats continued after resume: %d -> %d", afterResume, got)
	}
}

func TestExecutorDoesNotRenewOrdinaryOrIdleLease(t *testing.T) {
	fixture := newExecutorFixture(t, 5*time.Millisecond, DefaultLeaseTTL, 10*time.Second)
	open := testModelRequest("keel-profile:account-1:default")
	execution := fixture.executor.ExecuteModel(context.Background(), open, "call-open")
	if execution.Err != nil || execution.Result.Outcome != OutcomeOK {
		t.Fatalf("open = %+v err=%+v", execution.Result, execution.Err)
	}
	if pending := fixture.pendingRenewals(); pending != 0 {
		t.Fatalf("ordinary open scheduled renewal: %d", pending)
	}
	time.Sleep(30 * time.Millisecond)
	if got := fixture.heartbeats(); got != 0 {
		t.Fatalf("ordinary open produced %d heartbeats", got)
	}
	fixture.clock.Advance(DefaultLeaseTTL + time.Second)
	state := testModelRequest("keel-profile:account-1:default")
	state.Command = CommandGetState
	state.LeaseID = execution.Result.LeaseID
	lost := fixture.executor.ExecuteModel(context.Background(), state, "call-state")
	if lost.Err != nil {
		t.Fatalf("getState err = %+v", lost.Err)
	}
	if lost.Result.Outcome != OutcomeFailed || lost.Result.Error == nil || lost.Result.Error.Code != CodeLeaseLost {
		t.Fatalf("abandoned lease getState = %+v", lost.Result)
	}
}

func TestExecutorRenewalStopsOnReleaseAndClose(t *testing.T) {
	for _, command := range []Command{CommandRelease, CommandClose} {
		t.Run(string(command), func(t *testing.T) {
			fixture := newExecutorFixture(t, 5*time.Millisecond, 200*time.Millisecond, 10*time.Second)
			open := testModelRequest("keel-profile:account-1:default")
			open.Args = Args{URL: "https://mock.example/login"}
			execution := fixture.executor.ExecuteModel(context.Background(), open, "call-open")
			if execution.Err != nil || execution.Result.Outcome != OutcomeNeedsHuman {
				t.Fatalf("open = %+v err=%+v", execution.Result, execution.Err)
			}
			waitFor(t, "first human heartbeat", func() bool { return fixture.heartbeats() >= 1 })
			stop := testModelRequest("keel-profile:account-1:default")
			stop.Command = command
			stop.LeaseID = execution.Result.LeaseID
			stopped := fixture.executor.ExecuteModel(context.Background(), stop, "call-stop")
			if stopped.Err != nil || stopped.Result.Outcome != OutcomeOK {
				t.Fatalf("%s = %+v err=%+v", command, stopped.Result, stopped.Err)
			}
			if pending := fixture.pendingRenewals(); pending != 0 {
				t.Fatalf("pending renewals after %s = %d", command, pending)
			}
			before := fixture.heartbeats()
			time.Sleep(30 * time.Millisecond)
			if got := fixture.heartbeats(); got != before {
				t.Fatalf("heartbeats continued after %s: %d -> %d", command, before, got)
			}
		})
	}
}

func TestExecutorRenewalStopsOnLeaseLostAndRunTermination(t *testing.T) {
	t.Run("lease lost before renewal", func(t *testing.T) {
		// A long interval proves renewal did not fire; the resume observes the
		// expired lease and stops the pending ticker.
		fixture := newExecutorFixture(t, time.Hour, DefaultLeaseTTL, 10*time.Second)
		open := testModelRequest("keel-profile:account-1:default")
		open.Args = Args{URL: "https://mock.example/login"}
		execution := fixture.executor.ExecuteModel(context.Background(), open, "call-open")
		if execution.Err != nil || execution.Result.Outcome != OutcomeNeedsHuman {
			t.Fatalf("open = %+v err=%+v", execution.Result, execution.Err)
		}
		if pending := fixture.pendingRenewals(); pending != 1 {
			t.Fatalf("pending renewals = %d", pending)
		}
		fixture.clock.Advance(DefaultLeaseTTL + time.Second)
		resume := testModelRequest("keel-profile:account-1:default")
		resume.Command = CommandResume
		resume.LeaseID = execution.Result.LeaseID
		resumed := fixture.executor.ExecuteModel(context.Background(), resume, "call-resume")
		if resumed.Err != nil {
			t.Fatalf("resume err = %+v", resumed.Err)
		}
		if resumed.Result.Outcome != OutcomeFailed || resumed.Result.Error == nil || resumed.Result.Error.Code != CodeLeaseLost {
			t.Fatalf("resume after expiry = %+v", resumed.Result)
		}
		if pending := fixture.pendingRenewals(); pending != 0 {
			t.Fatalf("pending renewals after lease_lost = %d", pending)
		}
	})

	t.Run("run termination", func(t *testing.T) {
		fixture := newExecutorFixture(t, 5*time.Millisecond, DefaultLeaseTTL, 10*time.Second)
		open := testModelRequest("keel-profile:account-1:default")
		open.Args = Args{URL: "https://mock.example/login"}
		execution := fixture.executor.ExecuteModel(context.Background(), open, "call-open")
		if execution.Err != nil || execution.Result.Outcome != OutcomeNeedsHuman {
			t.Fatalf("open = %+v err=%+v", execution.Result, execution.Err)
		}
		waitFor(t, "first human heartbeat", func() bool { return fixture.heartbeats() >= 1 })
		fixture.executor.StopSessionRenewals("tenant-a", "session-1")
		if pending := fixture.pendingRenewals(); pending != 0 {
			t.Fatalf("pending renewals after run termination = %d", pending)
		}
		before := fixture.heartbeats()
		fixture.clock.Advance(DefaultLeaseTTL + time.Second)
		time.Sleep(30 * time.Millisecond)
		if got := fixture.heartbeats(); got != before {
			t.Fatalf("heartbeats continued after run termination: %d -> %d", before, got)
		}
	})

	t.Run("max lifetime stops renewal", func(t *testing.T) {
		fixture := newExecutorFixture(t, 5*time.Millisecond, DefaultLeaseTTL, DefaultLeaseTTL)
		open := testModelRequest("keel-profile:account-1:default")
		open.Args = Args{URL: "https://mock.example/login"}
		execution := fixture.executor.ExecuteModel(context.Background(), open, "call-open")
		if execution.Err != nil || execution.Result.Outcome != OutcomeNeedsHuman {
			t.Fatalf("open = %+v err=%+v", execution.Result, execution.Err)
		}
		waitFor(t, "first human heartbeat", func() bool { return fixture.heartbeats() >= 1 })
		fixture.clock.Advance(DefaultLeaseTTL + time.Second)
		waitFor(t, "renewal stop at max lifetime", func() bool { return fixture.pendingRenewals() == 0 })
		before := fixture.heartbeats()
		time.Sleep(30 * time.Millisecond)
		if got := fixture.heartbeats(); got != before {
			t.Fatalf("heartbeats continued after max lifetime: %d -> %d", before, got)
		}
	})
}

// --- wire/model equivalence ---

func TestWireAndModelPathProduceEquivalentAuditAndJournalRows(t *testing.T) {
	fixedNow := func() time.Time { return DefaultMockTime }

	wireAuditStore := NewMemoryAudit()
	wireAuditor, err := NewAuditor(wireAuditStore)
	if err != nil {
		t.Fatal(err)
	}
	wireJournalStore := newFakeJournalStore()
	wireJournal, err := NewJournal(wireJournalStore, 0)
	if err != nil {
		t.Fatal(err)
	}
	wireJournal.SetAuditor(wireAuditor)
	wireFixture := newWireFixtureWithStores(t, 0, canonicalMock(NewClock(DefaultMockTime), 0, 0), wireJournalStore, wireAuditStore)
	_ = wireAuditor
	// Rebuild the fixture with the fixed clock and shared stores. The helper
	// wires its own journal over wireJournalStore; that is the same store.
	wireFixture.journal = wireJournal

	modelAuditStore := NewMemoryAudit()
	modelAuditor, err := NewAuditor(modelAuditStore)
	if err != nil {
		t.Fatal(err)
	}
	modelJournalStore := newFakeJournalStore()
	modelJournal, err := NewJournal(modelJournalStore, 0)
	if err != nil {
		t.Fatal(err)
	}
	modelJournal.SetAuditor(modelAuditor)
	modelExecutor, err := NewExecutor(ExecutorOptions{
		Port:    canonicalMock(NewClock(DefaultMockTime), 0, 0),
		Audit:   modelAuditor,
		Journal: modelJournal,
		Adapter: "test",
		Now:     fixedNow,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(modelExecutor.Close)
	// The wire fixture already has its own executor built with the default
	// clock; replace it with a fixed-clock executor over the same stores/port
	// so the audit rows are directly comparable.
	wireFixture.wire.executor, err = NewExecutor(ExecutorOptions{
		Port:    wireFixture.mock,
		Audit:   wireAuditor,
		Journal: wireJournal,
		Adapter: "test",
		Now:     fixedNow,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(wireFixture.wire.executor.Close)

	const (
		tenant   = "tenant-a"
		bot      = "bot-1"
		account  = "account-1"
		session  = "session-1"
		call     = "tool-call-1"
		acctRef  = "keel-account:account-1"
		profRef  = "keel-profile:account-1:default"
		request1 = "req-open"
		request2 = "req-click"
	)

	// 1. open dashboard: both should produce ok + acquire.
	wireOpen := wireFixture.baseCall(t, CommandOpen)
	wireOpen.RequestID = request1
	wireOpen.AccountRef = acctRef
	wireOpen.ProfileRef = profRef
	wireOpen.Args = map[string]any{"url": "https://mock.example/pay"}
	openedWire := decodeWireResult(t, wireFixture.call(t, wireOpen, wireFixture.secret))

	modelOpen := testModelRequest(ProfileRef(profRef))
	modelOpen.Invocation.ToolCallID = call
	modelOpen.Args = Args{URL: "https://mock.example/pay"}
	modelOpened := modelExecutor.Execute(context.Background(), modelOpen, request1)
	if modelOpened.Err != nil {
		t.Fatalf("model open err = %+v", modelOpened.Err)
	}
	if openedWire.LeaseID != modelOpened.Result.LeaseID {
		t.Fatalf("lease ids differ: wire=%q model=%q", openedWire.LeaseID, modelOpened.Result.LeaseID)
	}

	// 2. click paid button: both should produce unknown_outcome + journal.
	wireClick := wireFixture.baseCall(t, CommandClick)
	wireClick.RequestID = request2
	wireClick.AccountRef = acctRef
	wireClick.ProfileRef = profRef
	wireClick.LeaseID = openedWire.LeaseID
	wireClick.Args = map[string]any{"selector": "#pay"}
	clickedWire := decodeWireResult(t, wireFixture.call(t, wireClick, wireFixture.secret))
	if clickedWire.Outcome != OutcomeUnknownOutcome || clickedWire.JournalID == "" {
		t.Fatalf("wire click = %+v", clickedWire.Result)
	}

	modelClick := testModelRequest(ProfileRef(profRef))
	modelClick.Invocation.ToolCallID = call
	modelClick.Command = CommandClick
	modelClick.LeaseID = modelOpened.Result.LeaseID
	modelClick.Args = Args{Selector: "#pay"}
	modelClicked := modelExecutor.Execute(context.Background(), modelClick, request2)
	if modelClicked.Err != nil {
		t.Fatalf("model click err = %+v", modelClicked.Err)
	}
	if modelClicked.Result.Outcome != OutcomeUnknownOutcome || modelClicked.Result.JournalID == "" {
		t.Fatalf("model click = %+v", modelClicked.Result)
	}

	requestIDForCommand := func(command Command) string {
		if command == CommandOpen {
			return request1
		}
		return request2
	}
	compareCommandRows := func(what string, wireEvents, modelEvents []AuditEvent, command Command) {
		t.Helper()
		wireRow := findAuditEvent(wireEvents, func(e AuditEvent) bool {
			return e.Kind == AuditKindCommand && e.Command == command && e.RequestID == requestIDForCommand(command)
		})
		modelRow := findAuditEvent(modelEvents, func(e AuditEvent) bool {
			return e.Kind == AuditKindCommand && e.Command == command && e.RequestID == requestIDForCommand(command)
		})
		if wireRow == nil || modelRow == nil {
			t.Fatalf("%s: missing command row wire=%+v model=%+v", what, wireRow, modelRow)
		}
		// PluginID is the one intentional difference: the sidecar path binds
		// the verified envelope plugin id, the model path has no plugin.
		if wireRow.PluginID != "lens" || modelRow.PluginID != "" {
			t.Fatalf("%s: plugin ids wire=%q model=%q", what, wireRow.PluginID, modelRow.PluginID)
		}
		wireCopy, modelCopy := *wireRow, *modelRow
		wireCopy.PluginID, modelCopy.PluginID = "", ""
		// Journal ids are freshly minted per unknown_outcome; both rows must
		// carry one, but the exact random suffix cannot match across calls.
		if command == CommandClick {
			if wireCopy.JournalID == "" || modelCopy.JournalID == "" {
				t.Fatalf("%s: unknown_outcome row missing journalId wire=%q model=%q", what, wireCopy.JournalID, modelCopy.JournalID)
			}
			wireCopy.JournalID, modelCopy.JournalID = "", ""
		}
		if !auditEventEqual(wireCopy, modelCopy) {
			t.Fatalf("%s: rows differ\nwire=%+v\nmodel=%+v", what, wireCopy, modelCopy)
		}
	}

	compareLeaseRows := func(what string, wireEvents, modelEvents []AuditEvent) {
		t.Helper()
		wireRow := findAuditEvent(wireEvents, func(e AuditEvent) bool {
			return e.Kind == AuditKindLease && e.Operation == AuditOperationAcquire && e.LeaseID == openedWire.LeaseID
		})
		modelRow := findAuditEvent(modelEvents, func(e AuditEvent) bool {
			return e.Kind == AuditKindLease && e.Operation == AuditOperationAcquire && e.LeaseID == modelOpened.Result.LeaseID
		})
		if wireRow == nil || modelRow == nil {
			t.Fatalf("%s: missing acquire row wire=%+v model=%+v", what, wireRow, modelRow)
		}
		wireCopy, modelCopy := *wireRow, *modelRow
		wireCopy.PluginID, modelCopy.PluginID = "", ""
		if !auditEventEqual(wireCopy, modelCopy) {
			t.Fatalf("%s: lease rows differ\nwire=%+v\nmodel=%+v", what, wireCopy, modelCopy)
		}
	}

	compareJournalRecordRows := func(what string, wireEvents, modelEvents []AuditEvent) {
		t.Helper()
		wireRow := findAuditEvent(wireEvents, func(e AuditEvent) bool {
			return e.Kind == AuditKindJournal && e.Operation == AuditOperationRecord && e.RequestID == request2
		})
		modelRow := findAuditEvent(modelEvents, func(e AuditEvent) bool {
			return e.Kind == AuditKindJournal && e.Operation == AuditOperationRecord && e.RequestID == request2
		})
		if wireRow == nil || modelRow == nil {
			t.Fatalf("%s: missing journal record row wire=%+v model=%+v", what, wireRow, modelRow)
		}
		wireCopy, modelCopy := *wireRow, *modelRow
		// Journal rows use the Journal's own wall clock and minted id; the
		// correlation fields are what must match. The only intentional
		// difference is the caller plugin identity (sidecar envelope plugin id
		// vs the model path's empty plugin).
		if strings.TrimSpace(wireRow.PluginID) == "" {
			t.Fatalf("wire journal record row lost its plugin id: %+v", *wireRow)
		}
		if strings.TrimSpace(modelRow.PluginID) != "" {
			t.Fatalf("model journal record row carried a plugin id: %+v", *modelRow)
		}
		wireCopy.PluginID, modelCopy.PluginID = "", ""
		wireCopy.JournalID, modelCopy.JournalID = "", ""
		wireCopy.At, modelCopy.At = time.Time{}, time.Time{}
		if !auditEventEqual(wireCopy, modelCopy) {
			t.Fatalf("%s: journal rows differ\nwire=%+v\nmodel=%+v", what, wireCopy, modelCopy)
		}
	}

	wireEvents := wireAuditStore.Events()
	modelEvents := modelAuditStore.Events()
	compareCommandRows("open", wireEvents, modelEvents, CommandOpen)
	compareCommandRows("click", wireEvents, modelEvents, CommandClick)
	compareLeaseRows("acquire", wireEvents, modelEvents)
	compareJournalRecordRows("journal record", wireEvents, modelEvents)

	// The durable journal entries match on every non-timestamp/non-id field.
	wireEntry := onlyJournalEntry(t, wireJournalStore)
	modelEntry := onlyJournalEntry(t, modelJournalStore)
	if wireEntry.RequestID != request2 || modelEntry.RequestID != request2 {
		t.Fatalf("journal requestIds wire=%q model=%q", wireEntry.RequestID, modelEntry.RequestID)
	}
	if wireEntry.TenantID != modelEntry.TenantID || wireEntry.BotID != modelEntry.BotID ||
		wireEntry.AccountID != modelEntry.AccountID || wireEntry.SessionID != modelEntry.SessionID ||
		wireEntry.ToolCallID != modelEntry.ToolCallID || wireEntry.AccountRef != modelEntry.AccountRef ||
		wireEntry.ProfileRef != modelEntry.ProfileRef || wireEntry.Command != modelEntry.Command ||
		wireEntry.Outcome != modelEntry.Outcome || wireEntry.Phase != modelEntry.Phase ||
		wireEntry.Attempted != modelEntry.Attempted || wireEntry.HTMLSHA256 != modelEntry.HTMLSHA256 ||
		wireEntry.TextSHA256 != modelEntry.TextSHA256 || wireEntry.SnapshotSHA256 != modelEntry.SnapshotSHA256 ||
		wireEntry.ScreenshotSHA256 != modelEntry.ScreenshotSHA256 || wireEntry.DownloadSHA256 != modelEntry.DownloadSHA256 {
		t.Fatalf("journal entries differ\nwire=%+v\nmodel=%+v", wireEntry, modelEntry)
	}
	if wireEntry.CallerID != "lens" || modelEntry.CallerID != "" {
		t.Fatalf("journal caller ids wire=%q model=%q", wireEntry.CallerID, modelEntry.CallerID)
	}
	if wireEntry.CallerKind != "plugin" || modelEntry.CallerKind != "" {
		t.Fatalf("journal caller kinds wire=%q model=%q", wireEntry.CallerKind, modelEntry.CallerKind)
	}
}

func onlyJournalEntry(t *testing.T, store *fakeJournalStore) JournalEntry {
	t.Helper()
	if len(store.entries) != 1 {
		t.Fatalf("journal entries = %d", len(store.entries))
	}
	for _, entry := range store.entries {
		return entry
	}
	return JournalEntry{}
}

func auditEventEqual(a, b AuditEvent) bool {
	rawA, _ := json.Marshal(a)
	rawB, _ := json.Marshal(b)
	return string(rawA) == string(rawB)
}

// --- binding resolver ---

func TestDefaultBrowserBindingResolver(t *testing.T) {
	resolver := DefaultBrowserBindingResolver{}
	first, err := resolver.Resolve(context.Background(), BindingPrincipal{
		TenantID: "tenant-a", BotID: "bot-1", AccountID: "account-1", SessionID: "session-1",
	})
	if err != nil {
		t.Fatalf("resolve first: %v", err)
	}
	if first.ProfileKey != "default" ||
		first.AccountRef != "keel-account:account-1" ||
		first.ProfileRef != "keel-profile:account-1:default" {
		t.Fatalf("binding = %+v", first)
	}
	second, err := resolver.Resolve(context.Background(), BindingPrincipal{
		TenantID: "tenant-a", BotID: "bot-2", AccountID: "account-2", SessionID: "session-2",
	})
	if err != nil {
		t.Fatalf("resolve second: %v", err)
	}
	if second.AccountRef == first.AccountRef || second.ProfileRef == first.ProfileRef {
		t.Fatalf("accounts share a binding: first=%+v second=%+v", first, second)
	}
	for _, incomplete := range []BindingPrincipal{
		{},
		{TenantID: "tenant-a"},
		{TenantID: "tenant-a", BotID: "bot-1"},
		{TenantID: "tenant-a", BotID: "bot-1", AccountID: "two words"},
	} {
		if _, err := resolver.Resolve(context.Background(), incomplete); err == nil {
			t.Fatalf("incomplete principal %+v resolved", incomplete)
		}
	}
}

// --- normalization regression ---

func TestNormalizeResultKeepsClosedVocabulary(t *testing.T) {
	result, invalid := normalizeWireResult(Result{Outcome: "success"})
	if !invalid || result.Outcome != OutcomeFailed || result.Error == nil || result.Error.Code != CodeAdapterUnavailable {
		t.Fatalf("invalid outcome normalized to %+v invalid=%v", result, invalid)
	}
	result, invalid = normalizeWireResult(Result{Outcome: OutcomeTimeout})
	if invalid || result.Error == nil || result.Error.Code != CodeTimeout {
		t.Fatalf("timeout normalized to %+v invalid=%v", result, invalid)
	}
	result, invalid = normalizeWireResult(Result{Outcome: OutcomeOK, Error: &Error{Code: CodeNotFound}})
	if invalid || result.Outcome != OutcomeFailed {
		t.Fatalf("ok-with-error normalized to %+v invalid=%v", result, invalid)
	}
}
