package harnessapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
)

type fakeStopService struct{}

func (fakeStopService) BeginStop(context.Context, store.BeginStopRequest) (store.StopResult, error) {
	return store.StopResult{}, nil
}
func (fakeStopService) GetRunRecord(context.Context, uuid.UUID, uuid.UUID) (store.RunRecord, error) {
	return store.RunRecord{}, store.ErrRunNotFound
}

type stopLocalFake struct {
	mu          sync.Mutex
	cancelCalls int
	waitCalls   int
	cancelFn    func(tenantID, sessionID, runID, attemptID uuid.UUID) bool
	waitFn      func(ctx context.Context, tenantID, sessionID, runID, attemptID uuid.UUID) bool
}

func (f *stopLocalFake) CancelAttempt(tenantID, sessionID, runID, attemptID uuid.UUID) bool {
	f.mu.Lock()
	f.cancelCalls++
	cancelFn := f.cancelFn
	f.mu.Unlock()
	if cancelFn != nil {
		return cancelFn(tenantID, sessionID, runID, attemptID)
	}
	return true
}

func (f *stopLocalFake) WaitAttempt(ctx context.Context, tenantID, sessionID, runID, attemptID uuid.UUID) bool {
	f.mu.Lock()
	f.waitCalls++
	waitFn := f.waitFn
	f.mu.Unlock()
	if waitFn != nil {
		return waitFn(ctx, tenantID, sessionID, runID, attemptID)
	}
	return false
}

func (f *stopLocalFake) calls() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cancelCalls, f.waitCalls
}

type stopEnv struct {
	ctx       context.Context
	st        *store.Store
	kern      *kernel.Kernel
	server    *httptest.Server
	tenant    uuid.UUID
	decisions *harnessext.DecisionBroker
}

func newStopEnv(t *testing.T, mutate ...func(*Config)) *stopEnv {
	t.Helper()
	ctx := context.Background()
	st := openGuardTestStore(t)
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "stop-"+tenant.String()[:8]); err != nil {
		t.Fatal(err)
	}
	logStore, err := kernel.NewSQLite(st)
	if err != nil {
		t.Fatalf("sqlite kernel: %v", err)
	}
	kern := kernel.New(logStore, kernel.Options{})
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewMemoryDecisionStore(), Logger: testLogger(),
	})
	t.Cleanup(broker.Close)
	cfg := Config{
		SessionStore: st,
		Stops:        st,
		Access:       permitAllAccess(),
		Decisions:    broker,
		Logger:       testLogger(),
	}
	for _, fn := range mutate {
		fn(&cfg)
	}
	server := httptest.NewServer(New(cfg))
	t.Cleanup(server.Close)
	return &stopEnv{ctx: ctx, st: st, kern: kern, server: server, tenant: tenant, decisions: broker}
}

func (e *stopEnv) newSession(t *testing.T) (uuid.UUID, store.TaskCardRow) {
	t.Helper()
	session := uuid.New()
	if err := e.st.CreateSession(e.ctx, e.tenant, session); err != nil {
		t.Fatal(err)
	}
	card, err := e.st.EnsureTaskCard(e.ctx, e.tenant, session, "")
	if err != nil {
		t.Fatal(err)
	}
	return session, card
}

func (e *stopEnv) newRun(t *testing.T, session uuid.UUID, card store.TaskCardRow) store.RunRecord {
	t.Helper()
	created, err := e.st.CreateRun(e.ctx, store.CreateRunRequest{
		TenantID: e.tenant, SessionID: session, TaskID: card.TaskID,
	})
	if err != nil {
		t.Fatal(err)
	}
	return created.Run
}

func (e *stopEnv) claim(t *testing.T, session uuid.UUID) kernel.Lease {
	t.Helper()
	lease, err := e.kern.ClaimScope(e.ctx, kernel.Scope{TenantID: e.tenant, SessionID: session},
		"stop-test-owner", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	return lease
}

func (e *stopEnv) post(t *testing.T, path string, body any) (int, stopResponse) {
	t.Helper()
	var response stopResponse
	code := doJSON(t, e.server.Client(), http.MethodPost, e.server.URL+path, e.tenant, body, &response)
	return code, response
}

func (e *stopEnv) postRaw(t *testing.T, path string, body any) (int, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, e.server.URL+path, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Tenant-ID", e.tenant.String())
	req.Header.Set("Content-Type", "application/json")
	res, err := e.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	var decoded map[string]any
	_ = json.Unmarshal(data, &decoded)
	return res.StatusCode, decoded
}

func TestStopRouteScopeMatrixAndRequestID(t *testing.T) {
	env := newStopEnv(t)

	// Session route: default is session_subtree and a pending target terminalizes.
	session, card := env.newSession(t)
	pending := env.newRun(t, session, card)
	code, body := env.post(t, "/v1/sessions/"+session.String()+"/stop",
		map[string]any{"requestId": "session-default"})
	if code != http.StatusOK || !body.AllTerminal || body.Status != store.RunStatusCanceled {
		t.Fatalf("session default stop = %d %+v", code, body)
	}
	if len(body.Targets) != 1 || body.Targets[0].RunID != pending.RunID.String() ||
		body.Targets[0].StatusBefore != store.RunStatusPending ||
		body.Targets[0].StatusAfter != store.RunStatusCanceled ||
		!body.Targets[0].Terminal {
		t.Fatalf("session stop targets = %+v", body.Targets)
	}

	// The explicit session scope is accepted and stays inside the session.
	session2, card2 := env.newSession(t)
	env.newRun(t, session2, card2)
	if code, body := env.post(t, "/v1/sessions/"+session2.String()+"/stop",
		map[string]any{"requestId": "session-explicit", "scope": "session"}); code != http.StatusOK || !body.AllTerminal {
		t.Fatalf("session explicit stop = %d %+v", code, body)
	}

	// A route-incompatible scope is 400 scope_route_mismatch and creates no batch.
	epochBefore, err := env.st.GetTenantStopEpoch(env.ctx, env.tenant)
	if err != nil {
		t.Fatal(err)
	}
	session3, card3 := env.newSession(t)
	env.newRun(t, session3, card3)
	code, errBody := env.postRaw(t, "/v1/sessions/"+session3.String()+"/stop",
		map[string]any{"requestId": "mismatch", "scope": "tenant"})
	if code != http.StatusBadRequest || errBody["code"] != "scope_route_mismatch" {
		t.Fatalf("scope mismatch = %d %v", code, errBody)
	}
	if epochAfter, err := env.st.GetTenantStopEpoch(env.ctx, env.tenant); err != nil || epochAfter != epochBefore {
		t.Fatalf("epoch after mismatch = %d err=%v, want %d", epochAfter, err, epochBefore)
	}

	// Missing requestId is a 400 with the stable code.
	code, errBody = env.postRaw(t, "/v1/sessions/"+session3.String()+"/stop", map[string]any{"scope": "session"})
	if code != http.StatusBadRequest || errBody["code"] != "request_id_required" {
		t.Fatalf("missing request id = %d %v", code, errBody)
	}

	// Unknown session/run are 404.
	if code, _ := env.postRaw(t, "/v1/sessions/"+uuid.NewString()+"/stop",
		map[string]any{"requestId": "missing-session"}); code != http.StatusNotFound {
		t.Fatalf("unknown session stop = %d", code)
	}
	if code, _ := env.postRaw(t, "/v1/runs/"+uuid.NewString()+"/stop",
		map[string]any{"requestId": "missing-run"}); code != http.StatusNotFound {
		t.Fatalf("unknown run stop = %d", code)
	}

	// Run route: run and root_run are accepted; a session scope is not.
	runSession, runCard := env.newSession(t)
	run := env.newRun(t, runSession, runCard)
	if code, body := env.post(t, "/v1/runs/"+run.RunID.String()+"/stop",
		map[string]any{"requestId": "run-explicit"}); code != http.StatusOK ||
		len(body.Targets) != 1 || body.Targets[0].RunID != run.RunID.String() {
		t.Fatalf("run stop = %d %+v", code, body)
	}
	rootSession, rootCard := env.newSession(t)
	root := env.newRun(t, rootSession, rootCard)
	if code, body := env.post(t, "/v1/runs/"+root.RunID.String()+"/stop",
		map[string]any{"requestId": "root-run", "scope": "root_run"}); code != http.StatusOK ||
		len(body.Targets) != 1 || body.Targets[0].RunID != root.RunID.String() {
		t.Fatalf("root run stop = %d %+v", code, body)
	}
	session4, card4 := env.newSession(t)
	run4 := env.newRun(t, session4, card4)
	if code, errBody := env.postRaw(t, "/v1/runs/"+run4.RunID.String()+"/stop",
		map[string]any{"requestId": "run-session-scope", "scope": "session"}); code != http.StatusBadRequest ||
		errBody["code"] != "scope_route_mismatch" {
		t.Fatalf("run route session scope = %d %v", code, errBody)
	}

	// Tenant route: only tenant scope, and the path tenant must match.
	tenantSession, tenantCard := env.newSession(t)
	env.newRun(t, tenantSession, tenantCard)
	if code, body := env.post(t, "/v1/tenants/"+env.tenant.String()+"/stop",
		map[string]any{"requestId": "tenant-stop"}); code != http.StatusOK || !body.AllTerminal {
		t.Fatalf("tenant stop = %d %+v", code, body)
	}
	if code, errBody := env.postRaw(t, "/v1/tenants/"+env.tenant.String()+"/stop",
		map[string]any{"requestId": "tenant-scope", "scope": "session"}); code != http.StatusBadRequest ||
		errBody["code"] != "scope_route_mismatch" {
		t.Fatalf("tenant route session scope = %d %v", code, errBody)
	}
	otherTenant := uuid.NewString()
	req, err := http.NewRequest(http.MethodPost,
		env.server.URL+"/v1/tenants/"+otherTenant+"/stop", bytes.NewReader(stopTestJSON(t, map[string]any{"requestId": "wrong-tenant"})))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Tenant-ID", env.tenant.String())
	req.Header.Set("Content-Type", "application/json")
	res, err := env.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("tenant path mismatch = %d, want 403", res.StatusCode)
	}

	// Same requestId on another route/scope is a 409 conflict.
	if code, errBody := env.postRaw(t, "/v1/sessions/"+session4.String()+"/stop",
		map[string]any{"requestId": "tenant-stop"}); code != http.StatusConflict ||
		errBody["code"] != "stop_request_conflict" {
		t.Fatalf("cross-route request id = %d %v", code, errBody)
	}
}

func TestStopReplayHistoricalAndCurrentFields(t *testing.T) {
	env := newStopEnv(t)
	session, card := env.newSession(t)
	run := env.newRun(t, session, card)
	lease := env.claim(t, session)

	code, first := env.post(t, "/v1/sessions/"+session.String()+"/stop",
		map[string]any{"requestId": "replay-stop", "scope": "session", "cancelWaitMs": 10})
	if code != http.StatusAccepted || first.AllTerminal || first.Status != store.RunStatusCanceling {
		t.Fatalf("running stop = %d %+v", code, first)
	}
	if len(first.Targets) != 1 || first.Targets[0].StatusBefore != store.RunStatusRunning ||
		first.Targets[0].StatusAfter != store.RunStatusCanceling ||
		first.Targets[0].Status != store.RunStatusCanceling ||
		first.Targets[0].AttemptID == nil || *first.Targets[0].AttemptID != lease.AttemptID.String() {
		t.Fatalf("first target = %+v", first.Targets)
	}
	if first.CancelWaitMs != 10 {
		t.Fatalf("cancelWaitMs = %d, want 10", first.CancelWaitMs)
	}
	if err := env.kern.Finish(env.ctx, kernel.FinishRequest{Lease: lease}); err != nil {
		t.Fatalf("finish canceled run: %v", err)
	}

	code, replay := env.post(t, "/v1/sessions/"+session.String()+"/stop",
		map[string]any{"requestId": "replay-stop", "scope": "session"})
	if code != http.StatusOK || !replay.AllTerminal || replay.Status != store.RunStatusCanceled {
		t.Fatalf("replay = %d %+v", code, replay)
	}
	if replay.StopID != first.StopID || replay.Epoch != first.Epoch {
		t.Fatalf("replay identity = %+v, first = %+v", replay, first)
	}
	if len(replay.Targets) != 1 || replay.Targets[0].StatusBefore != store.RunStatusRunning ||
		replay.Targets[0].StatusAfter != store.RunStatusCanceling ||
		replay.Targets[0].Status != store.RunStatusCanceled || !replay.Targets[0].Terminal {
		t.Fatalf("replay target = %+v", replay.Targets)
	}
	if row, err := env.st.GetRunRecord(env.ctx, env.tenant, run.RunID); err != nil || row.Status != store.RunStatusCanceled {
		t.Fatalf("run after replay = %+v err=%v", row, err)
	}
}

func TestStopLocalWaitOnlyForLocalAttempt(t *testing.T) {
	var local *stopLocalFake
	env := newStopEnv(t, func(cfg *Config) {
		local = &stopLocalFake{}
		cfg.StopLocal = local
	})
	session, card := env.newSession(t)
	env.newRun(t, session, card)
	lease := env.claim(t, session)
	// The fake settles the real claimed lease when the API waits, modeling a
	// local worker that drained its attempt after the stop fence.
	local.mu.Lock()
	local.waitFn = func(ctx context.Context, _, _, _, _ uuid.UUID) bool {
		return env.kern.Finish(context.WithoutCancel(ctx), kernel.FinishRequest{Lease: lease}) == nil
	}
	local.mu.Unlock()
	code, body := env.post(t, "/v1/sessions/"+session.String()+"/stop",
		map[string]any{"requestId": "local-wait", "scope": "session", "cancelWaitMs": 1000})
	if code != http.StatusOK || !body.AllTerminal {
		t.Fatalf("local stop = %d %+v", code, body)
	}
	cancelled, waited := local.calls()
	if cancelled != 1 || waited != 1 {
		t.Fatalf("local calls = cancel %d wait %d, want 1/1", cancelled, waited)
	}

	// A remote target does not wait: no StopLocal means 202 immediately even
	// with a large advertised window.
	remote := newStopEnv(t)
	remoteSession, remoteCard := remote.newSession(t)
	remote.newRun(t, remoteSession, remoteCard)
	remote.claim(t, remoteSession)
	started := time.Now()
	code, body = remote.post(t, "/v1/sessions/"+remoteSession.String()+"/stop",
		map[string]any{"requestId": "remote-wait", "scope": "session", "cancelWaitMs": 5000})
	if code != http.StatusAccepted || body.AllTerminal {
		t.Fatalf("remote stop = %d %+v", code, body)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("remote stop waited %v; it must not wait for a remote attempt", elapsed)
	}
}

func TestSubagentCancelStopsChildSubtreeOnly(t *testing.T) {
	env := newStopEnv(t)
	parent, parentCard := env.newSession(t)
	parentRun := env.newRun(t, parent, parentCard)
	child, childCard := env.newSession(t)
	childRun := env.newRun(t, child, childCard)
	sibling, siblingCard := env.newSession(t)
	siblingRun := env.newRun(t, sibling, siblingCard)
	for _, link := range []struct {
		child uuid.UUID
		run   store.RunRecord
	}{
		{child, childRun}, {sibling, siblingRun},
	} {
		if err := env.st.RecordSubagentLink(env.ctx, store.SubagentLinkRow{
			TenantID: env.tenant, SessionID: link.child, ParentSessionID: parent,
			ModeID: "subagent", Depth: 1, MaxDepth: 4, MaxChildren: 8,
		}); err != nil {
			t.Fatalf("record child link: %v", err)
		}
	}
	code, first := env.post(t, "/v1/subagents/"+child.String()+"/cancel",
		map[string]any{"requestId": "child-stop"})
	if code != http.StatusOK || !first.AllTerminal || len(first.Targets) != 1 ||
		first.Targets[0].RunID != childRun.RunID.String() {
		t.Fatalf("child stop = %d %+v", code, first)
	}
	if row, err := env.st.GetRunRecord(env.ctx, env.tenant, childRun.RunID); err != nil || row.Status != store.RunStatusCanceled {
		t.Fatalf("child run after stop = %+v err=%v", row, err)
	}
	if row, err := env.st.GetRunRecord(env.ctx, env.tenant, siblingRun.RunID); err != nil || row.Status != store.RunStatusPending {
		t.Fatalf("sibling run changed: %+v err=%v", row, err)
	}
	if row, err := env.st.GetRunRecord(env.ctx, env.tenant, parentRun.RunID); err != nil || row.Status != store.RunStatusPending {
		t.Fatalf("parent run changed: %+v err=%v", row, err)
	}
	if state, err := env.st.GetSessionRunState(env.ctx, env.tenant, parent); err != nil || state.HeadRunID == nil {
		t.Fatalf("parent state changed: %+v err=%v", state, err)
	}
	code, replay := env.post(t, "/v1/subagents/"+child.String()+"/cancel",
		map[string]any{"requestId": "child-stop"})
	if code != http.StatusOK || replay.StopID != first.StopID || replay.Epoch != first.Epoch {
		t.Fatalf("child replay = %d %+v", code, replay)
	}
	// The same request id through the session route on the same child is a
	// different route and must conflict, not replay.
	if code, errBody := env.postRaw(t, "/v1/sessions/"+child.String()+"/stop",
		map[string]any{"requestId": "child-stop", "scope": "session_subtree"}); code != http.StatusConflict ||
		errBody["code"] != "stop_request_conflict" {
		t.Fatalf("subagent/session route collision = %d %v", code, errBody)
	}
	// Reusing the id for another child is the route/scope conflict.
	if code, errBody := env.postRaw(t, "/v1/subagents/"+sibling.String()+"/cancel",
		map[string]any{"requestId": "child-stop"}); code != http.StatusConflict ||
		errBody["code"] != "stop_request_conflict" {
		t.Fatalf("child swap = %d %v", code, errBody)
	}
	if code, _ := env.postRaw(t, "/v1/subagents/"+child.String()+"/cancel",
		map[string]any{"reason": "missing"}); code != http.StatusBadRequest {
		t.Fatalf("missing child request id = %d", code)
	}
	if code, _ := env.postRaw(t, "/v1/subagents/"+uuid.NewString()+"/cancel",
		map[string]any{"requestId": "unknown-child"}); code != http.StatusNotFound {
		t.Fatalf("unknown child = %d", code)
	}
}

func TestRunStopCancelsOnlyTargetApprovals(t *testing.T) {
	env := newStopEnv(t)
	session, card := env.newSession(t)
	run1 := env.newRun(t, session, card)
	run2 := env.newRun(t, session, card)
	open := func(requestID, runID string) harnessext.Decision {
		decision, _, err := env.decisions.Open(env.ctx, harnessext.OpenDecisionRequest{
			TenantID: env.tenant, SessionID: session, RequestID: requestID,
			RunID: runID, Prompt: "Approve?", Options: []harnessext.DecisionOption{{ID: "yes"}, {ID: "no"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return decision
	}
	first := open("approval-r1", run1.RunID.String())
	second := open("approval-r2", run2.RunID.String())

	code, body := env.post(t, "/v1/runs/"+run1.RunID.String()+"/stop",
		map[string]any{"requestId": "run-stop-approval"})
	if code != http.StatusOK || body.DecisionsCancelled != 1 {
		t.Fatalf("run stop = %d %+v", code, body)
	}
	if decision, ok := env.decisions.Get(env.ctx, env.tenant, session, uuid.MustParse(first.DecisionID)); !ok || decision.Status != harnessext.DecisionCancelled {
		t.Fatalf("target approval = %+v ok=%v", decision, ok)
	}
	if decision, ok := env.decisions.Get(env.ctx, env.tenant, session, uuid.MustParse(second.DecisionID)); !ok || decision.Status != harnessext.DecisionOpen {
		t.Fatalf("newer run approval = %+v ok=%v", decision, ok)
	}
}

func TestStopRootRunMismatchIsRejectedWithoutBatch(t *testing.T) {
	env := newStopEnv(t)
	parent, parentCard := env.newSession(t)
	parentRun := env.newRun(t, parent, parentCard)
	child, childCard := env.newSession(t)
	placeholder, err := env.st.CreateSpawnPlaceholder(env.ctx, store.SpawnPlaceholderRequest{
		TenantID: env.tenant, SessionID: child, TaskID: childCard.TaskID,
		Kind: store.RunKindSubagent, SpawnParentSessionID: parent,
		SpawnParentRunID: parentRun.RunID, SpawnRootRunID: parentRun.RunID,
	})
	if err != nil {
		t.Fatalf("spawn placeholder: %v", err)
	}
	code, errBody := env.postRaw(t, "/v1/runs/"+placeholder.RunID.String()+"/stop",
		map[string]any{"requestId": "child-root-mismatch", "scope": "root_run"})
	if code != http.StatusBadRequest || errBody["code"] != "scope_route_mismatch" {
		t.Fatalf("root_run mismatch = %d %v", code, errBody)
	}
	if epoch, err := env.st.GetTenantStopEpoch(env.ctx, env.tenant); err != nil || epoch != 0 {
		t.Fatalf("epoch after root mismatch = %d err=%v, want 0", epoch, err)
	}
}

func TestStopExternalSessionRefused(t *testing.T) {
	env := newStopEnv(t)
	session := uuid.New()
	if _, err := env.st.CreateExternalSession(env.ctx, env.tenant, session, store.ExternalMarks{Backend: "dsh"}); err != nil {
		t.Fatalf("create external session: %v", err)
	}
	code, body := env.postRaw(t, "/v1/sessions/"+session.String()+"/stop",
		map[string]any{"requestId": "external-stop", "scope": "session"})
	if code != http.StatusConflict || body["code"] != "external_session" {
		t.Fatalf("external session stop = %d %v", code, body)
	}
	if epoch, err := env.st.GetTenantStopEpoch(env.ctx, env.tenant); err != nil || epoch != 0 {
		t.Fatalf("external stop epoch = %d err=%v, want 0", epoch, err)
	}
}

func TestStopLineageTooDeepIsTyped(t *testing.T) {
	env := newStopEnv(t)
	parent, _ := env.newSession(t)
	for i := 0; i < 64; i++ {
		child := uuid.New()
		if err := env.st.CreateSession(env.ctx, env.tenant, child); err != nil {
			t.Fatal(err)
		}
		if err := env.st.RecordSubagentLink(env.ctx, store.SubagentLinkRow{
			TenantID: env.tenant, SessionID: child, ParentSessionID: parent,
			ModeID: "subagent", Depth: 1, MaxDepth: 4, MaxChildren: 1000,
		}); err != nil {
			t.Fatalf("record child %d: %v", i, err)
		}
	}
	code, body := env.postRaw(t, "/v1/sessions/"+parent.String()+"/stop",
		map[string]any{"requestId": "lineage-overflow", "scope": "session_subtree"})
	if code != http.StatusBadRequest || body["code"] != "lineage_too_deep" {
		t.Fatalf("lineage overflow = %d %v", code, body)
	}
}

func stopTestJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestRunStopCancelsParentSessionDecisionAttributedToChildRun(t *testing.T) {
	env := newStopEnv(t)
	parent, _ := env.newSession(t)
	child, childCard := env.newSession(t)
	childRun := env.newRun(t, child, childCard)
	if err := env.st.RecordSubagentLink(env.ctx, store.SubagentLinkRow{
		TenantID: env.tenant, SessionID: child, ParentSessionID: parent,
		ModeID: "subagent", Depth: 1, MaxDepth: 4, MaxChildren: 8,
	}); err != nil {
		t.Fatalf("record child link: %v", err)
	}
	decision, _, err := env.decisions.Open(env.ctx, harnessext.OpenDecisionRequest{
		TenantID: env.tenant, SessionID: parent, RunID: childRun.RunID.String(),
		RequestID: "guardian-child-run", Prompt: "Allow child sandbox?",
		Options: []harnessext.DecisionOption{{ID: "allow"}, {ID: "deny"}},
	})
	if err != nil {
		t.Fatalf("open parent decision: %v", err)
	}
	code, body := env.post(t, "/v1/runs/"+childRun.RunID.String()+"/stop",
		map[string]any{"requestId": "child-run-stop"})
	if code != http.StatusOK || body.DecisionsCancelled != 1 {
		t.Fatalf("child run stop = %d %+v", code, body)
	}
	if got, ok := env.decisions.Get(env.ctx, env.tenant, parent, uuid.MustParse(decision.DecisionID)); !ok || got.Status != harnessext.DecisionCancelled {
		t.Fatalf("parent decision = %+v ok=%v, want cancelled", got, ok)
	}
}

// TestStopRenewalsSeamNotifiesUniqueTargetSessions pins the durable-stop
// completion seam: after a stop transaction settles a non-empty target set,
// the server calls StopRenewals once per unique target session id. Pre-stop
// failures (conflict, scope mismatch, missing request id, 404) and an
// empty-target no-op never call it; the subagent cancel route includes its
// child session.
func TestStopRenewalsSeamNotifiesUniqueTargetSessions(t *testing.T) {
	var (
		mu    sync.Mutex
		calls [][2]string
	)
	record := func(tenantID, sessionID string) {
		mu.Lock()
		calls = append(calls, [2]string{tenantID, sessionID})
		mu.Unlock()
	}
	take := func() [][2]string {
		mu.Lock()
		defer mu.Unlock()
		out := calls
		calls = nil
		return out
	}
	env := newStopEnv(t, func(cfg *Config) {
		cfg.StopRenewals = record
	})

	// Session route with one pending target: one notification for that session.
	session, card := env.newSession(t)
	env.newRun(t, session, card)
	if code, body := env.post(t, "/v1/sessions/"+session.String()+"/stop",
		map[string]any{"requestId": "renewal-session"}); code != http.StatusOK || len(body.Targets) != 1 {
		t.Fatalf("session stop = %d %+v", code, body)
	}
	got := take()
	if len(got) != 1 || got[0] != [2]string{env.tenant.String(), session.String()} {
		t.Fatalf("session stop renewals = %v, want one for %s", got, session)
	}

	// Replaying the same request is idempotent: the target set is refreshed and
	// the (idempotent) seam runs again for the same unique session.
	if code, body := env.post(t, "/v1/sessions/"+session.String()+"/stop",
		map[string]any{"requestId": "renewal-session"}); code != http.StatusOK || len(body.Targets) != 1 {
		t.Fatalf("session replay = %d %+v", code, body)
	}
	if got := take(); len(got) != 1 || got[0] != [2]string{env.tenant.String(), session.String()} {
		t.Fatalf("session replay renewals = %v", got)
	}

	// Tenant route with two runs in one session and one run in another, plus the
	// earlier already-stopped session: one notification per unique in-scope
	// session, never one per run (terminal-target scope sessions included).
	sessionA, cardA := env.newSession(t)
	env.newRun(t, sessionA, cardA)
	env.newRun(t, sessionA, cardA)
	sessionB, cardB := env.newSession(t)
	env.newRun(t, sessionB, cardB)
	if code, body := env.post(t, "/v1/tenants/"+env.tenant.String()+"/stop",
		map[string]any{"requestId": "renewal-tenant"}); code != http.StatusOK || len(body.Targets) != 3 {
		t.Fatalf("tenant stop = %d %+v", code, body)
	}
	got = take()
	if len(got) != 3 {
		t.Fatalf("tenant stop renewals = %v, want one per unique session", got)
	}
	seen := map[string]bool{}
	for _, call := range got {
		if call[0] != env.tenant.String() {
			t.Fatalf("tenant stop renewal tenant = %q", call[0])
		}
		seen[call[1]] = true
	}
	if !seen[session.String()] || !seen[sessionA.String()] || !seen[sessionB.String()] {
		t.Fatalf("tenant stop missed sessions: %v", got)
	}

	// Subagent cancel route: the child session is notified once.
	parent, _ := env.newSession(t)
	child, childCard := env.newSession(t)
	env.newRun(t, child, childCard)
	if err := env.st.RecordSubagentLink(env.ctx, store.SubagentLinkRow{
		TenantID: env.tenant, SessionID: child, ParentSessionID: parent,
		ModeID: "subagent", Depth: 1, MaxDepth: 4, MaxChildren: 8,
	}); err != nil {
		t.Fatalf("record child link: %v", err)
	}
	if code, body := env.post(t, "/v1/subagents/"+child.String()+"/cancel",
		map[string]any{"requestId": "renewal-child"}); code != http.StatusOK || len(body.Targets) != 1 {
		t.Fatalf("child cancel = %d %+v", code, body)
	}
	got = take()
	if len(got) != 1 || got[0] != [2]string{env.tenant.String(), child.String()} {
		t.Fatalf("child cancel renewals = %v, want one for %s", got, child)
	}

	// Pre-stop failures never notify: scope mismatch, missing request id,
	// cross-route request-id conflict and unknown resource.
	fresh, freshCard := env.newSession(t)
	env.newRun(t, fresh, freshCard)
	if code, errBody := env.postRaw(t, "/v1/sessions/"+fresh.String()+"/stop",
		map[string]any{"requestId": "renewal-mismatch", "scope": "tenant"}); code != http.StatusBadRequest ||
		errBody["code"] != "scope_route_mismatch" {
		t.Fatalf("scope mismatch = %d %v", code, errBody)
	}
	if code, _ := env.postRaw(t, "/v1/sessions/"+fresh.String()+"/stop",
		map[string]any{"scope": "session"}); code != http.StatusBadRequest {
		t.Fatalf("missing request id = %d", code)
	}
	if code, errBody := env.postRaw(t, "/v1/sessions/"+fresh.String()+"/stop",
		map[string]any{"requestId": "renewal-tenant"}); code != http.StatusConflict ||
		errBody["code"] != "stop_request_conflict" {
		t.Fatalf("request conflict = %d %v", code, errBody)
	}
	if code, _ := env.postRaw(t, "/v1/sessions/"+uuid.NewString()+"/stop",
		map[string]any{"requestId": "renewal-missing"}); code != http.StatusNotFound {
		t.Fatalf("unknown session = %d", code)
	}
	if got := take(); len(got) != 0 {
		t.Fatalf("pre-stop failures notified renewals: %v", got)
	}

	// Empty-target no-op (session has no runs) never notifies.
	empty, _ := env.newSession(t)
	if code, body := env.post(t, "/v1/sessions/"+empty.String()+"/stop",
		map[string]any{"requestId": "renewal-empty"}); code != http.StatusOK || len(body.Targets) != 0 {
		t.Fatalf("empty stop = %d %+v", code, body)
	}
	if got := take(); len(got) != 0 {
		t.Fatalf("empty-target stop notified renewals: %v", got)
	}
}

// TestStopRenewalsSeamNotifiesTerminalTargetSessions pins item #583-2: a
// durable stop whose scope contains only already-terminal Runs still returns
// an empty targets array (200/allTerminal), yet the hosting process must stop
// any pending BrowserPort needs_human renewal for the sessions in scope. A
// scope with no Run at all remains an explicit no-op and never notifies.
func TestStopRenewalsSeamNotifiesTerminalTargetSessions(t *testing.T) {
	var (
		mu    sync.Mutex
		calls [][2]string
	)
	record := func(tenantID, sessionID string) {
		mu.Lock()
		calls = append(calls, [2]string{tenantID, sessionID})
		mu.Unlock()
	}
	take := func() [][2]string {
		mu.Lock()
		defer mu.Unlock()
		out := calls
		calls = nil
		return out
	}
	env := newStopEnv(t, func(cfg *Config) {
		cfg.StopRenewals = record
	})
	terminalRun := func(env *stopEnv, session uuid.UUID, card store.TaskCardRow) store.RunRecord {
		t.Helper()
		run := env.newRun(t, session, card)
		if _, err := env.st.FailRunAdmission(env.ctx, env.tenant, run.RunID, "terminal-target-test"); err != nil {
			t.Fatalf("fail run admission: %v", err)
		}
		return run
	}

	// Session route over an already-terminal Run: empty targets, renewal stopped
	// for the session, and replay keeps the same behavior.
	session, card := env.newSession(t)
	terminalRun(env, session, card)
	if code, body := env.post(t, "/v1/sessions/"+session.String()+"/stop",
		map[string]any{"requestId": "renewal-terminal-session"}); code != http.StatusOK ||
		!body.AllTerminal || len(body.Targets) != 0 {
		t.Fatalf("terminal session stop = %d %+v", code, body)
	}
	if got := take(); len(got) != 1 || got[0] != [2]string{env.tenant.String(), session.String()} {
		t.Fatalf("terminal session stop renewals = %v, want one for %s", got, session)
	}
	if code, body := env.post(t, "/v1/sessions/"+session.String()+"/stop",
		map[string]any{"requestId": "renewal-terminal-session"}); code != http.StatusOK ||
		!body.AllTerminal || len(body.Targets) != 0 {
		t.Fatalf("terminal session replay = %d %+v", code, body)
	}
	if got := take(); len(got) != 1 || got[0] != [2]string{env.tenant.String(), session.String()} {
		t.Fatalf("terminal session replay renewals = %v, want one for %s", got, session)
	}

	// Run route over an already-terminal Run notifies that Run's session.
	runSession, runCard := env.newSession(t)
	run := terminalRun(env, runSession, runCard)
	if code, body := env.post(t, "/v1/runs/"+run.RunID.String()+"/stop",
		map[string]any{"requestId": "renewal-terminal-run"}); code != http.StatusOK ||
		!body.AllTerminal || len(body.Targets) != 0 {
		t.Fatalf("terminal run stop = %d %+v", code, body)
	}
	if got := take(); len(got) != 1 || got[0] != [2]string{env.tenant.String(), runSession.String()} {
		t.Fatalf("terminal run stop renewals = %v, want one for %s", got, runSession)
	}

	// Tenant route over a terminal-only session notifies that session once.
	tenantEnv := newStopEnv(t, func(cfg *Config) {
		cfg.StopRenewals = record
	})
	tenantSession, tenantCard := tenantEnv.newSession(t)
	terminalRun(tenantEnv, tenantSession, tenantCard)
	if code, body := tenantEnv.post(t, "/v1/tenants/"+tenantEnv.tenant.String()+"/stop",
		map[string]any{"requestId": "renewal-terminal-tenant"}); code != http.StatusOK ||
		!body.AllTerminal || len(body.Targets) != 0 {
		t.Fatalf("terminal tenant stop = %d %+v", code, body)
	}
	if got := take(); len(got) != 1 || got[0] != [2]string{tenantEnv.tenant.String(), tenantSession.String()} {
		t.Fatalf("terminal tenant stop renewals = %v, want one for %s", got, tenantSession)
	}

	// A session with no Run at all stays an explicit no-op: no notification.
	noRun, _ := env.newSession(t)
	if code, body := env.post(t, "/v1/sessions/"+noRun.String()+"/stop",
		map[string]any{"requestId": "renewal-terminal-empty"}); code != http.StatusOK ||
		!body.AllTerminal || len(body.Targets) != 0 {
		t.Fatalf("no-run session stop = %d %+v", code, body)
	}
	if got := take(); len(got) != 0 {
		t.Fatalf("no-run session stop notified renewals: %v", got)
	}
}
