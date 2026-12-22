package main

// Host runtime tests for change keel-model-browser-tool S1.2/S1.4: the host
// BrowserPort runtime is built from the core audit/journal seams independently
// of the sidecar wire audience/secret, stays fail-closed in production, runs
// the lease audit sweep, and leaves the wire route on the normal auth edge
// when no sidecar declares the BrowserPort env pair.

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/browserport"
	"github.com/jixoai/keel/internal/harnessext"
)

func buildBrowserPortRuntimeSurface(t *testing.T, opts serveOptions) *pluginSurface {
	t.Helper()
	rt := pluginPromptTestRuntime(t)
	hooks := harnessext.NewHookBus(harnessext.HookBusOptions{Logger: discardLogger()})
	decisions := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{Logger: discardLogger()})
	triggers := harnessext.NewTriggerEngine(harnessext.TriggerEngineOptions{Hooks: hooks, Logger: discardLogger()})
	partials := harnessext.NewPartialHub()
	subagents := harnessext.NewSubagentRunner(harnessext.SubagentOptions{Hooks: hooks, Logger: discardLogger()})
	t.Cleanup(func() {
		triggers.Close()
		decisions.Close()
		hooks.Close()
	})
	logs := &syncBuffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	if opts.PluginsRoot == "" {
		opts.PluginsRoot = t.TempDir()
	}
	if opts.TenantID == uuid.Nil {
		opts.TenantID = uuid.MustParse(callbackTestTenant)
	}
	if opts.Addr == "" {
		opts.Addr = browserPortTestListenAddr
	}
	if len(opts.SecretKey) == 0 {
		opts.SecretKey = []byte("0123456789abcdef0123456789abcdef")
	}
	surface, err := newPluginSurface(context.Background(), rt, nil, opts, callbackAccessBridge{}, hooks, triggers, decisions, nil, nil, subagents, partials, nil, nil, logger)
	if err != nil {
		t.Fatalf("newPluginSurface: %v", err)
	}
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		surface.runtime.Close(closeCtx)
		if surface.callback != nil {
			surface.callback.Close(closeCtx)
		}
		if surface.stopBrowserPortSweep != nil {
			surface.stopBrowserPortSweep()
		}
		if surface.browserPortHost != nil {
			surface.browserPortHost.Close()
		}
	})
	return surface
}

func modelRequestForRuntime() browserport.Request {
	return browserport.Request{
		Invocation: browserport.Invocation{
			TenantID: "tenant-a", BotID: "bot-1", AccountID: "account-1",
			SessionID: "session-1", ToolCallID: "tool-call-1",
		},
		AccountRef: "acct-alpha",
		ProfileRef: "profile-alpha",
		Command:    browserport.CommandOpen,
		Args:       browserport.Args{URL: "https://mock.example/dashboard"},
	}
}

// TestBrowserPortHostRuntimeIsIndependentOfTheWire pins that an unarmed host
// (no sidecar declaring the BrowserPort env pair, so the wire route is nil)
// still has the host runtime when the audit ledger is wired, and that the
// runtime executes the model path with the dev-only mock switch. The auth edge
// stays on the normal path: a POST to the wire address without a keel
// principal is refused before any handler runs.
func TestBrowserPortHostRuntimeIsIndependentOfTheWire(t *testing.T) {
	auditStore := browserport.NewMemoryAudit()
	auditor, err := browserport.NewAuditor(auditStore)
	if err != nil {
		t.Fatalf("auditor: %v", err)
	}
	journal := newMemoryJournalForTest(t, auditor)
	surface := buildBrowserPortRuntimeSurface(t, serveOptions{
		BrowserPortMock:    true,
		BrowserPortAudit:   auditor,
		BrowserPortJournal: journal,
	})
	if surface.browserPort != nil {
		t.Fatal("no sidecar declared the BrowserPort env pair, but the wire route is armed")
	}
	if surface.browserPortHost == nil {
		t.Fatal("the host BrowserPort runtime is nil on an unarmed wire host")
	}
	execution := surface.browserPortHost.ExecuteModel(context.Background(), modelRequestForRuntime(), "req-runtime")
	if execution.Err != nil {
		t.Fatalf("model-path open err = %+v", execution.Err)
	}
	if execution.Result.Outcome != browserport.OutcomeOK || execution.Result.LeaseID == "" {
		t.Fatalf("model-path open = %+v", execution.Result)
	}
	events := auditStore.Events()
	command := findCommandAuditRow(events, browserport.CommandOpen)
	if command == nil || command.RequestID != "req-runtime" || command.Adapter != "mock" ||
		command.TenantID != "tenant-a" || command.BotID != "bot-1" {
		t.Fatalf("model-path command audit = %+v", command)
	}
	if err := surface.browserPortHost.SweepLeaseAudits(context.Background()); err != nil {
		t.Fatalf("model-path sweep: %v", err)
	}

	// The unarmed host keeps the normal edge: no bypass, no keel principal,
	// refused before the wire handler would ever see it.
	controller := &authController{
		cfg: authConfig{
			Mode:               authModeRequired,
			TenantID:           uuid.MustParse(callbackTestTenant),
			BrowserPortEnabled: surface.browserPort != nil,
		},
		logger:  discardLogger(),
		service: auth.NewService(nil, uuid.MustParse(callbackTestTenant)),
	}
	reached := false
	next := http.NewServeMux()
	next.HandleFunc("/v1/", func(w http.ResponseWriter, r *http.Request) {
		reached = true
		w.WriteHeader(http.StatusTeapot)
	})
	if surface.browserPort != nil {
		next.Handle(browserPortPath, surface.browserPort.handler)
	}
	handler := controller.wrap(next)
	raw, err := json.Marshal(browserPortWireCall{
		V: 1, RequestID: "req-unarmed", Command: "open",
		AccountRef: "acct-alpha", ProfileRef: "profile-alpha", DeadlineMs: 30000,
		Args: map[string]any{"url": "https://mock.example/dashboard"},
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, browserPortPath, bytes.NewReader(raw))
	req.Host = "127.0.0.1:13750"
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("Authorization", "Bearer not-a-keel-principal")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("unarmed wire route status = %d: %s", recorder.Code, recorder.Body.String())
	}
	if reached {
		t.Fatal("the unarmed wire path reached the mux without a keel principal")
	}
}

// TestBrowserPortHostRuntimeFailsClosedWithoutMock pins the production adapter
// selection: with the mock switch off, every model-path command returns typed
// adapter_unavailable and writes the failed command audit row.
func TestBrowserPortHostRuntimeFailsClosedWithoutMock(t *testing.T) {
	auditStore := browserport.NewMemoryAudit()
	auditor, err := browserport.NewAuditor(auditStore)
	if err != nil {
		t.Fatalf("auditor: %v", err)
	}
	journal := newMemoryJournalForTest(t, auditor)
	surface := buildBrowserPortRuntimeSurface(t, serveOptions{
		BrowserPortMock:    false,
		BrowserPortAudit:   auditor,
		BrowserPortJournal: journal,
	})
	if surface.browserPortHost == nil {
		t.Fatal("the host BrowserPort runtime is nil")
	}
	request := modelRequestForRuntime()
	for _, command := range browserport.CommandNames() {
		request.Command = command
		request.LeaseID = ""
		if command != browserport.CommandOpen {
			request.LeaseID = "lease-1"
		}
		execution := surface.browserPortHost.ExecuteModel(context.Background(), request, "req-"+string(command))
		if execution.Err != nil {
			t.Fatalf("%s: withheld err = %+v", command, execution.Err)
		}
		if execution.Result.Outcome != browserport.OutcomeFailed || execution.Result.Error == nil ||
			execution.Result.Error.Code != browserport.CodeAdapterUnavailable || execution.Result.Error.Retryable {
			t.Fatalf("%s: result = %+v", command, execution.Result)
		}
		if execution.Result.LeaseID != "" || execution.Result.Evidence != (browserport.Evidence{}) {
			t.Fatalf("%s: failed-closed result carried a lease or evidence: %+v", command, execution.Result)
		}
		row := findCommandAuditRow(auditStore.Events(), command)
		if row == nil || row.Outcome != browserport.OutcomeFailed ||
			row.ErrorCode != browserport.CodeAdapterUnavailable || row.Adapter != "unavailable" ||
			row.RequestID != "req-"+string(command) {
			t.Fatalf("%s: audit row = %+v", command, row)
		}
	}
}

// TestBrowserPortHostRuntimeResolvesCanonicalBinding pins the S1.3 seam at the
// host runtime: the default resolver derives the canonical refs from the
// trusted principal only.
func TestBrowserPortHostRuntimeResolvesCanonicalBinding(t *testing.T) {
	auditor, err := browserport.NewAuditor(browserport.NewMemoryAudit())
	if err != nil {
		t.Fatal(err)
	}
	journal := newMemoryJournalForTest(t, auditor)
	runtime, err := newBrowserPortRuntime(browserPortRuntimeOptions{
		Port:    browserPortAdapter(true),
		Audit:   auditor,
		Journal: journal,
		Adapter: browserPortAdapterName(true),
	})
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer runtime.Close()
	binding, err := runtime.ResolveBinding(context.Background(), browserport.BindingPrincipal{
		TenantID: "tenant-a", BotID: "bot-1", AccountID: "account-1", SessionID: "session-1",
	})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if binding.ProfileKey != "default" ||
		binding.AccountRef != "keel-account:account-1" ||
		binding.ProfileRef != "keel-profile:account-1:default" {
		t.Fatalf("binding = %+v", binding)
	}
	if _, err := runtime.ResolveBinding(context.Background(), browserport.BindingPrincipal{TenantID: "tenant-a"}); err == nil {
		t.Fatal("incomplete principal resolved a binding")
	}
}

// TestBrowserPortHostRuntimeNeedsHumanRenewalStopsOnClose pins the run
// termination path at the host runtime: a pending needs_human renewal keeps
// the lease alive and Close stops the ticker.
func TestBrowserPortHostRuntimeNeedsHumanRenewalStopsOnClose(t *testing.T) {
	clock := browserport.NewClock(browserport.DefaultMockTime)
	mock := browserport.NewMock(browserport.MockConfig{
		Clock: clock,
		Bindings: []browserport.Binding{{
			TenantID: "tenant-a", AccountID: "account-1",
			AccountRef: "acct-alpha", ProfileRef: "profile-alpha",
		}},
	})
	auditStore := browserport.NewMemoryAudit()
	auditor, err := browserport.NewAuditor(auditStore)
	if err != nil {
		t.Fatal(err)
	}
	journal := newMemoryJournalForTest(t, auditor)
	runtime, err := newBrowserPortRuntime(browserPortRuntimeOptions{
		Port: mock, Audit: auditor, Journal: journal, Adapter: "mock",
		HumanRenewalInterval: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	request := modelRequestForRuntime()
	request.Args = browserport.Args{URL: "https://mock.example/login"}
	execution := runtime.ExecuteModel(context.Background(), request, "req-open")
	if execution.Err != nil || execution.Result.Outcome != browserport.OutcomeNeedsHuman {
		t.Fatalf("open = %+v err=%+v", execution.Result, execution.Err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && countHeartbeatRows(auditStore.Events()) == 0 {
		time.Sleep(2 * time.Millisecond)
	}
	if countHeartbeatRows(auditStore.Events()) == 0 {
		t.Fatal("pending needs_human did not trigger a host heartbeat")
	}
	runtime.Close()
	before := countHeartbeatRows(auditStore.Events())
	time.Sleep(30 * time.Millisecond)
	if got := countHeartbeatRows(auditStore.Events()); got != before {
		t.Fatalf("heartbeats continued after runtime Close: %d -> %d", before, got)
	}
}

func findCommandAuditRow(events []browserport.AuditEvent, command browserport.Command) *browserport.AuditEvent {
	for index := range events {
		if events[index].Kind == browserport.AuditKindCommand && events[index].Command == command {
			event := events[index]
			return &event
		}
	}
	return nil
}

func countHeartbeatRows(events []browserport.AuditEvent) int {
	count := 0
	for _, event := range events {
		if event.Kind == browserport.AuditKindLease && event.Operation == browserport.AuditOperationHeartbeat {
			count++
		}
	}
	return count
}

// memoryJournalStore keeps the durable-journal shape in memory for cmd/keel
// host-runtime tests without SQLite.
type memoryJournalStore struct {
	entries map[string]browserport.JournalEntry
}

func (s *memoryJournalStore) Record(_ context.Context, entry browserport.JournalEntry) error {
	if entry.Outcome != browserport.OutcomeUnknownOutcome {
		return browserport.ErrJournalOutcome
	}
	key := entry.TenantID + "\x00" + entry.JournalID
	if _, exists := s.entries[key]; exists {
		return browserport.ErrJournalExists
	}
	s.entries[key] = entry
	return nil
}

func (s *memoryJournalStore) Get(_ context.Context, tenantID, journalID string) (browserport.JournalEntry, error) {
	entry, ok := s.entries[tenantID+"\x00"+journalID]
	if !ok {
		return browserport.JournalEntry{}, browserport.ErrJournalNotFound
	}
	return entry, nil
}

func (s *memoryJournalStore) GetForCaller(_ context.Context, tenantID, journalID, botID, accountID, sessionID, toolCallID string) (browserport.JournalEntry, error) {
	entry, ok := s.entries[tenantID+"\x00"+journalID]
	if !ok || entry.BotID != botID || entry.AccountID != accountID || entry.SessionID != sessionID || entry.ToolCallID != toolCallID {
		return browserport.JournalEntry{}, browserport.ErrJournalNotFound
	}
	return entry, nil
}

func (s *memoryJournalStore) List(_ context.Context, tenantID string, from, to time.Time, limit int) ([]browserport.JournalEntry, error) {
	var out []browserport.JournalEntry
	for _, entry := range s.entries {
		if entry.TenantID != tenantID {
			continue
		}
		if !from.IsZero() && entry.CreatedAt.Before(from) {
			continue
		}
		if !to.IsZero() && !entry.CreatedAt.Before(to) {
			continue
		}
		out = append(out, entry)
	}
	return out, nil
}

func (s *memoryJournalStore) Reconcile(_ context.Context, tenantID, journalID string, reconciliation browserport.Reconciliation, reconciledAt time.Time) (browserport.JournalEntry, error) {
	key := tenantID + "\x00" + journalID
	entry, ok := s.entries[key]
	if !ok {
		return browserport.JournalEntry{}, browserport.ErrJournalNotFound
	}
	if entry.ReconciledAt != nil {
		return browserport.JournalEntry{}, browserport.ErrJournalReconciled
	}
	entry.ReconciledAt = &reconciledAt
	entry.Reconciliation = reconciliation
	s.entries[key] = entry
	return entry, nil
}

func (s *memoryJournalStore) PurgeExpired(_ context.Context, tenantID string, now time.Time) (int64, error) {
	var purged int64
	for key, entry := range s.entries {
		if entry.TenantID == tenantID && !entry.PurgeAt.After(now) {
			delete(s.entries, key)
			purged++
		}
	}
	return purged, nil
}

func newMemoryJournalForTest(t *testing.T, auditor *browserport.Auditor) *browserport.Journal {
	t.Helper()
	journal, err := browserport.NewJournal(&memoryJournalStore{entries: map[string]browserport.JournalEntry{}}, 0)
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	journal.SetAuditor(auditor)
	return journal
}
