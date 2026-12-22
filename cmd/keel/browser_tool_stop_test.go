package main

// Round-2 integration tests for the model-facing browser tool: durable stop
// routes stop a pending needs_human lease renewal, and the real runServe
// assembly fills the shared browser runtime holder.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/browserport"
	"github.com/jixoai/keel/internal/harnessapi"
	"github.com/jixoai/keel/internal/store"
)

// TestBrowserPortDurableStopStopsPendingRenewal drives the production
// harnessapi durable stop route over a real SQLite store with a pending
// model-path needs_human lease renewal. The stop must settle the run, stop the
// renewal ticker (no further heartbeats), and the lease must then expire at
// the idle TTL instead of being kept alive forever.
func TestBrowserPortDurableStopStopsPendingRenewal(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "browser-durable-stop.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	defer st.Close()
	tenantID := uuid.New()
	if err := st.CreateTenant(ctx, tenantID, "browser-durable-stop"); err != nil {
		t.Fatal(err)
	}
	sessionID := uuid.New()
	if err := st.CreateSession(ctx, tenantID, sessionID); err != nil {
		t.Fatalf("create session: %v", err)
	}
	card, err := st.EnsureTaskCard(ctx, tenantID, sessionID, "")
	if err != nil {
		t.Fatalf("ensure task card: %v", err)
	}
	if _, err := st.CreateRun(ctx, store.CreateRunRequest{
		TenantID: tenantID, SessionID: sessionID, TaskID: card.TaskID,
	}); err != nil {
		t.Fatalf("create pending run: %v", err)
	}

	const ttl = 5 * time.Second
	clock := browserport.NewClock(browserport.DefaultMockTime)
	mock := browserport.NewMock(browserport.MockConfig{
		Clock:       clock,
		TTL:         ttl,
		MaxLifetime: 60 * time.Second,
		Bindings: []browserport.Binding{{
			TenantID: tenantID.String(), AccountID: "account-1",
			AccountRef: "keel-account:account-1", ProfileRef: "keel-profile:account-1:default",
		}},
	})
	auditStore := browserport.NewMemoryAudit()
	auditor, err := browserport.NewAuditor(auditStore)
	if err != nil {
		t.Fatal(err)
	}
	journal := newMemoryJournalForTest(t, auditor)
	host, err := newBrowserPortRuntime(browserPortRuntimeOptions{
		Port: mock, Audit: auditor, Journal: journal, Adapter: "mock",
		HumanRenewalInterval: 5 * time.Millisecond,
		Now:                  clock.Now,
	})
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer host.Close()
	holder := &browserRuntimeHolder{}
	holder.set(host)

	invocation := browserport.Invocation{
		TenantID: tenantID.String(), BotID: "bot-1", AccountID: "account-1",
		SessionID: sessionID.String(), ToolCallID: "call-open",
	}
	opened := host.ExecuteModel(ctx, browserport.Request{
		Invocation: invocation,
		AccountRef: "keel-account:account-1", ProfileRef: "keel-profile:account-1:default",
		Command: browserport.CommandOpen,
		Args:    browserport.Args{URL: "https://mock.example/login"},
	}, "req-open")
	if opened.Err != nil || opened.Result.Outcome != browserport.OutcomeNeedsHuman {
		t.Fatalf("open = %+v err=%+v", opened.Result, opened.Err)
	}
	leaseID := opened.Result.LeaseID
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && countHeartbeatRows(auditStore.Events()) == 0 {
		time.Sleep(2 * time.Millisecond)
	}
	if countHeartbeatRows(auditStore.Events()) == 0 {
		t.Fatal("pending needs_human did not trigger a host heartbeat")
	}

	server := httptest.NewServer(harnessapi.New(harnessapi.Config{
		SessionStore: st,
		Stops:        st,
		Access:       testAccess{allow: true},
		StopRenewals: browserPortStopRenewals(holder),
		Logger:       discardLogger(),
	}))
	defer server.Close()
	request, err := http.NewRequest(http.MethodPost,
		server.URL+"/v1/sessions/"+sessionID.String()+"/stop",
		strings.NewReader(`{"requestId":"durable-stop-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Tenant-ID", tenantID.String())
	request.Header.Set("Content-Type", "application/json")
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("durable stop status = %d, want 200", response.StatusCode)
	}

	// The hosting-process StopRenewals seam stopped the pending renewal.
	if host.executor.RenewalCount() != 0 {
		t.Fatalf("pending renewals after durable stop = %d", host.executor.RenewalCount())
	}
	before := countHeartbeatRows(auditStore.Events())
	time.Sleep(30 * time.Millisecond)
	if got := countHeartbeatRows(auditStore.Events()); got != before {
		t.Fatalf("heartbeats continued after durable stop: %d -> %d", before, got)
	}

	// The renewal is gone: advancing the virtual clock past the TTL expires
	// the lease instead of leaving it active through heartbeats.
	clock.Advance(ttl + time.Second)
	after := host.ExecuteModel(ctx, browserport.Request{
		Invocation: browserport.Invocation{
			TenantID: tenantID.String(), BotID: "bot-1", AccountID: "account-1",
			SessionID: sessionID.String(), ToolCallID: "call-after-stop",
		},
		AccountRef: "keel-account:account-1", ProfileRef: "keel-profile:account-1:default",
		Command: browserport.CommandGetState, LeaseID: leaseID,
	}, "req-after-stop")
	if after.Err != nil {
		t.Fatalf("getState after stop err = %+v", after.Err)
	}
	if after.Result.Outcome != browserport.OutcomeFailed || after.Result.Error == nil ||
		after.Result.Error.Code != browserport.CodeLeaseLost {
		t.Fatalf("getState after TTL = %+v, want lease_lost", after.Result)
	}
}

// TestBrowserServeAssemblesBrowserRuntimeHolder pins S2.6 runServe assembly:
// a holder supplied through serveOptions is the same one the model tool backend
// resolves lazily, and the product layer fills it with the host runtime after
// newPluginSurface succeeds. Before that hand-off the backend fails closed with
// not_wired (covered by TestBrowserToolNotWiredWhenRuntimeAbsent).
func TestBrowserServeAssemblesBrowserRuntimeHolder(t *testing.T) {
	project := newLiteProject(t, t.TempDir())
	holder := &browserRuntimeHolder{}
	project.opts.browserRuntime = holder
	run := startLiteServe(t, project.opts)
	waitLiteReady(t, run)
	if holder.browserPortRuntime() == nil {
		t.Fatal("runServe did not fill the browser runtime holder after plugin surface assembly")
	}
}
