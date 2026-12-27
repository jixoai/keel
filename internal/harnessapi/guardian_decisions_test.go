package harnessapi

// The guardian question on the HTTP/SSE decision surface (change keel-sandbox,
// slice 2). The guardian transport opens the decision through the same broker
// the approve tool uses; these tests pin that the product edge exposes it
// (list/stream) and that answering it over HTTP records approval provenance
// with the confirm mode, exactly like a human confirm.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/approval"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/sandbox"
	"github.com/jixoai/keel/internal/sandboxguardian"
)

// guardianAnswerGateFunc adapts a function into the GuardianAnswers seam.
type guardianAnswerGateFunc func(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, sandbox.Caller) (time.Time, error)

func (f guardianAnswerGateFunc) AuthorizeGuardianAnswer(ctx context.Context, tenantID, sessionID, decisionID uuid.UUID, caller sandbox.Caller) (time.Time, error) {
	return f(ctx, tenantID, sessionID, decisionID, caller)
}

// guardianHTTPResolver names the session the decision is bound to; the HTTP
// authorization test does not use a parent chain.
type guardianHTTPResolver struct{ sessionID uuid.UUID }

func (r guardianHTTPResolver) GuardianSession(context.Context, uuid.UUID, uuid.UUID, sandbox.Owner) (uuid.UUID, error) {
	return r.sessionID, nil
}

func TestGuardianDecisionIsExposedAndAuditedOverHTTP(t *testing.T) {
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store:  harnessext.NewMemoryDecisionStore(),
		Logger: testLogger(),
	})
	t.Cleanup(broker.Close)
	service := approval.NewService(approval.Options{Logger: testLogger()})
	st := openGuardTestStore(t)
	tenant, session, owner := uuid.New(), uuid.New(), uuid.New()
	accessFake := &fakeAccess{principal: access.Principal{TenantID: tenant, AccountID: owner}}
	server := httptest.NewServer(New(Config{
		Decisions:    broker,
		Approvals:    service,
		SessionStore: st,
		// The decision stream is a session read; the real authorizer seam.
		Access: accessFake,
		// The exposure test uses an explicit allow gate; the owner-scoping test
		// below uses the real sandbox transport.
		GuardianAnswers: guardianAnswerGateFunc(func(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, sandbox.Caller) (time.Time, error) {
			return time.Time{}, nil
		}),
		Logger: testLogger(),
	}))
	t.Cleanup(server.Close)
	ensureGuardSession(t, st, tenant, session)

	stream := startDecisionStream(t, server, tenant, session, "")
	defer stream.close()
	if snapshot := readDecisionSSEFrame(t, stream.reader); snapshot.event != "decisions.snapshot" {
		t.Fatalf("first frame = %+v", snapshot)
	}

	// The guardian kind is server-owned: the generic open route must refuse a
	// client-minted guardian question (it would have no pending request and would
	// forge an approval row).
	code := doJSON(t, server.Client(), http.MethodPost,
		server.URL+"/v1/sessions/"+session.String()+"/decisions", tenant, map[string]any{
			"kind":   approval.KindGuardian,
			"prompt": "client-minted guardian",
			"options": []map[string]string{
				{"id": "allow", "label": "Allow"}, {"id": "deny", "label": "Deny"},
			},
		}, nil)
	if code != http.StatusBadRequest {
		t.Fatalf("client-minted guardian decision = %d, want 400", code)
	}

	// The transport opens the question through the broker, not the HTTP route.
	opened, _, err := broker.Open(context.Background(), harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "guardian-http-1",
		Kind: approval.KindGuardian, Prompt: "Allow this sandbox guardian request?",
		Options: []harnessext.DecisionOption{
			{ID: "allow", Label: "Allow"}, {ID: "deny", Label: "Deny"},
		},
		AllowFreeText: true,
	})
	if err != nil {
		t.Fatalf("open guardian decision: %v", err)
	}
	if opened.Kind != approval.KindGuardian {
		t.Fatalf("opened kind = %q, want %q", opened.Kind, approval.KindGuardian)
	}
	if event := readDecisionSSEFrame(t, stream.reader); event.event != "decision.opened" {
		t.Fatalf("opened frame = %+v", event)
	}
	// The open provenance row is what the guardian transport writes; the HTTP
	// answer must merge it rather than replace it.
	if _, _, err := service.Open(context.Background(), approval.Record{
		TenantID: tenant.String(), SessionID: session.String(), DecisionID: opened.DecisionID,
		Kind: opened.Kind, Mode: approval.Mode(opened.Kind), Actor: "sandbox",
		Channel: approval.ChannelTool,
		Context: map[string]string{
			"sandbox": "guarded", "kind": "command", "subject": "cat",
			"resolved": "cat", "rule": "cat", "callerSession": uuid.NewString(),
			"requestId": opened.RequestID,
		},
	}); err != nil {
		t.Fatalf("open provenance: %v", err)
	}

	var answered struct {
		Decision   harnessext.Decision `json:"decision"`
		Provenance approval.Record     `json:"provenance"`
	}
	req, _ := http.NewRequest(http.MethodPost,
		server.URL+"/v1/sessions/"+session.String()+"/decisions/"+opened.DecisionID,
		jsonBody(t, map[string]any{"optionId": "allow", "text": "approved"}))
	req.Header.Set("X-Tenant-ID", tenant.String())
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Keel-Actor", "owner@example.test")
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("answer = %d", res.StatusCode)
	}
	if err := json.NewDecoder(res.Body).Decode(&answered); err != nil {
		t.Fatal(err)
	}
	if answered.Decision.Status != harnessext.DecisionAnswered || answered.Decision.Answer == nil ||
		answered.Decision.Answer.OptionID != "allow" {
		t.Fatalf("answered decision = %+v", answered.Decision)
	}
	if answered.Decision.Answer.AnsweredBy != owner.String() || answered.Decision.Answer.AnsweredByKind != "account" {
		t.Fatalf("HTTP answer did not record the owner decider: %+v", answered.Decision.Answer)
	}
	if answered.Provenance.Kind != approval.KindGuardian || answered.Provenance.Mode != approval.ModeConfirm {
		t.Fatalf("provenance kind/mode = %q/%q, want %q/%q",
			answered.Provenance.Kind, answered.Provenance.Mode, approval.KindGuardian, approval.ModeConfirm)
	}
	if answered.Provenance.Status != approval.StatusAnswered ||
		answered.Provenance.Actor != "owner@example.test" || answered.Provenance.OptionID != "allow" {
		t.Fatalf("provenance answer = %+v", answered.Provenance)
	}
	if answered.Provenance.Context["resolved"] != "cat" || answered.Provenance.Context["rule"] != "cat" {
		t.Fatalf("provenance lost the guardian context: %+v", answered.Provenance.Context)
	}
	if event := readDecisionSSEFrame(t, stream.reader); event.event != "decision.answered" {
		t.Fatalf("answered frame = %+v", event)
	}
	if settled, found := broker.Get(context.Background(), tenant, session, uuid.MustParse(opened.DecisionID)); !found ||
		settled.Status != harnessext.DecisionAnswered {
		t.Fatalf("broker decision after HTTP answer = %+v found=%v", settled, found)
	}

	// The approval read surface lists the guardian provenance next to its
	// decision, so an operator can answer "who approved this sandbox request".
	var listed struct {
		Approvals []struct {
			Decision   harnessext.Decision `json:"decision"`
			Provenance approval.Record     `json:"provenance"`
		} `json:"approvals"`
	}
	code = doJSON(t, server.Client(), http.MethodGet,
		server.URL+"/v1/sessions/"+session.String()+"/approvals", tenant, nil, &listed)
	if code != http.StatusOK {
		t.Fatalf("list approvals = %d", code)
	}
	found := false
	for _, row := range listed.Approvals {
		if row.Decision.DecisionID == opened.DecisionID && row.Provenance.Kind == approval.KindGuardian {
			found = true
		}
	}
	if !found {
		t.Fatalf("guardian decision/provenance missing from /approvals: %+v", listed.Approvals)
	}
}

// TestGuardianHTTPAnswerRequiresOwner is the HTTP-path authz proof: the answer
// route is gated by session.write, so a team/machine principal holding it
// could otherwise approve. The guardian gate must refuse a non-owner principal
// and leave the question open; the sandbox owner then answers successfully and
// the decision records the owner as the decider.
func TestGuardianHTTPAnswerRequiresOwner(t *testing.T) {
	tenant, session := uuid.New(), uuid.New()
	owner, other := uuid.New(), uuid.New()
	st := openGuardTestStore(t)
	ensureGuardSession(t, st, tenant, session)

	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store:  harnessext.NewMemoryDecisionStore(),
		Logger: testLogger(),
	})
	t.Cleanup(broker.Close)
	approvals := approval.NewService(approval.Options{Logger: testLogger()})
	transport := sandboxguardian.New(sandboxguardian.Options{
		Sessions: guardianHTTPResolver{sessionID: session},
		Logger:   testLogger(),
	})
	transport.Bind(broker, approvals, testLogger())
	accessFake := &fakeAccess{principal: access.Principal{TenantID: tenant, AccountID: owner}}
	server := httptest.NewServer(New(Config{
		Decisions:       broker,
		Approvals:       approvals,
		SessionStore:    st,
		Access:          accessFake,
		GuardianAnswers: transport,
		Logger:          testLogger(),
	}))
	t.Cleanup(server.Close)

	request := sandbox.GuardianRequest{
		ID: uuid.NewString(), TenantID: tenant, SandboxID: uuid.New(), SandboxName: "guarded",
		Owner:         sandbox.Owner{TenantID: tenant, AccountID: owner},
		Kind:          "command",
		Subject:       "cat",
		Resolved:      "cat",
		Rule:          "cat",
		CallerAccount: owner,
		// The run's own session; the resolver returns the parent session.
		CallerSessionID: uuid.New(),
		Deadline:        time.Now().Add(4 * time.Second),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	type outcome struct {
		decision sandbox.GuardianDecision
		err      error
	}
	done := make(chan outcome, 1)
	go func() {
		decision, err := transport.Decide(ctx, request)
		done <- outcome{decision: decision, err: err}
	}()

	var opened harnessext.Decision
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		decisions, err := broker.List(ctx, tenant, session)
		if err == nil {
			for _, decision := range decisions {
				if decision.Status == harnessext.DecisionOpen {
					opened = decision
					break
				}
			}
		}
		if opened.DecisionID != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if opened.DecisionID == "" {
		t.Fatal("the transport did not open a decision")
	}
	decisionID := uuid.MustParse(opened.DecisionID)
	// Wait until the transport has registered the pending request, otherwise the
	// HTTP gate would fail closed with "not found" rather than the owner check.
	ownerCaller := sandbox.Caller{TenantID: tenant, AccountID: owner, SessionID: session}
	for time.Now().Before(deadline) {
		if _, err := transport.AuthorizeGuardianAnswer(ctx, tenant, session, decisionID, ownerCaller); err == nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := transport.AuthorizeGuardianAnswer(ctx, tenant, session, decisionID, ownerCaller); err != nil {
		t.Fatalf("owner authorization did not settle: %v", err)
	}

	// A non-owner principal with session.write: the answer route must refuse.
	accessFake.principal = access.Principal{TenantID: tenant, AccountID: other, BotID: "team-bot"}
	answerURL := server.URL + "/v1/sessions/" + session.String() + "/decisions/" + opened.DecisionID
	if code := doJSON(t, server.Client(), http.MethodPost, answerURL, tenant,
		map[string]any{"optionId": "allow"}, nil); code != http.StatusForbidden {
		t.Fatalf("non-owner HTTP answer = %d, want 403", code)
	}
	if current, found := broker.Get(context.Background(), tenant, session, decisionID); !found ||
		current.Status != harnessext.DecisionOpen {
		t.Fatalf("non-owner answer changed the decision: %+v found=%v", current, found)
	}

	// The owner answers; the waiting transport must observe the allow and the
	// decision row must attribute it to the owner.
	accessFake.principal = access.Principal{TenantID: tenant, AccountID: owner}
	var answered struct {
		Decision   harnessext.Decision `json:"decision"`
		Provenance approval.Record     `json:"provenance"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost, answerURL, tenant,
		map[string]any{"optionId": "allow"}, &answered); code != http.StatusOK {
		t.Fatalf("owner HTTP answer = %d, want 200", code)
	}
	if answered.Decision.Answer == nil || answered.Decision.Answer.AnsweredBy != owner.String() ||
		answered.Decision.Answer.AnsweredByKind != "account" {
		t.Fatalf("owner answer attribution = %+v", answered.Decision.Answer)
	}
	if answered.Provenance.Actor != owner.String() {
		t.Fatalf("owner provenance actor = %q, want %s", answered.Provenance.Actor, owner)
	}
	select {
	case settled := <-done:
		if settled.err != nil || !settled.decision.Allowed {
			t.Fatalf("transport outcome = %+v err=%v, want allowed", settled.decision, settled.err)
		}
		if settled.decision.DecidedBy != owner.String() {
			t.Fatalf("transport decider = %q, want %s", settled.decision.DecidedBy, owner)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the transport did not observe the owner answer")
	}
}

// TestGuardianHTTPAnswerAfterTimeoutIsStale pins the product timeout settle:
// after Decide returns guardian_timeout the durable row must already be
// timed_out, and an HTTP answer from the owner must be refused as stale rather
// than flipping a decision for a run that already failed.
func TestGuardianHTTPAnswerAfterTimeoutIsStale(t *testing.T) {
	tenant, session, owner := uuid.New(), uuid.New(), uuid.New()
	st := openGuardTestStore(t)
	ensureGuardSession(t, st, tenant, session)
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store:  harnessext.NewMemoryDecisionStore(),
		Logger: testLogger(),
	})
	t.Cleanup(broker.Close)
	approvals := approval.NewService(approval.Options{Logger: testLogger()})
	transport := sandboxguardian.New(sandboxguardian.Options{
		Sessions: guardianHTTPResolver{sessionID: session},
		Logger:   testLogger(),
	})
	transport.Bind(broker, approvals, testLogger())
	accessFake := &fakeAccess{principal: access.Principal{TenantID: tenant, AccountID: owner}}
	server := httptest.NewServer(New(Config{
		Decisions:       broker,
		Approvals:       approvals,
		SessionStore:    st,
		Access:          accessFake,
		GuardianAnswers: transport,
		Logger:          testLogger(),
	}))
	t.Cleanup(server.Close)

	request := sandbox.GuardianRequest{
		ID: uuid.NewString(), TenantID: tenant, SandboxID: uuid.New(), SandboxName: "guarded",
		Owner:         sandbox.Owner{TenantID: tenant, AccountID: owner},
		Kind:          "command",
		Subject:       "cat",
		Resolved:      "cat",
		Rule:          "cat",
		CallerAccount: owner,
		// The run's own session; the resolver returns the parent session.
		CallerSessionID: uuid.New(),
		Deadline:        time.Now().Add(150 * time.Millisecond),
	}
	done := make(chan error, 1)
	go func() {
		_, err := transport.Decide(context.Background(), request)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, sandbox.ErrGuardianTimeout) {
			t.Fatalf("Decide error = %v, want ErrGuardianTimeout", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Decide did not return its timeout")
	}

	decisions, err := broker.List(context.Background(), tenant, session)
	if err != nil {
		t.Fatalf("list decisions: %v", err)
	}
	var timedOut *harnessext.Decision
	for index := range decisions {
		if decisions[index].RequestID == request.ID {
			timedOut = &decisions[index]
		}
	}
	if timedOut == nil || timedOut.Status != harnessext.DecisionTimedOut {
		t.Fatalf("decision after Decide timeout = %+v, want a timed_out row", timedOut)
	}
	if len(timedOut.Events) < 2 || timedOut.Events[len(timedOut.Events)-1].Type != harnessext.DecisionEventTimedOut {
		t.Fatalf("events after Decide timeout = %+v, want timed_out before return", timedOut.Events)
	}

	answerURL := server.URL + "/v1/sessions/" + session.String() + "/decisions/" + timedOut.DecisionID
	if code := doJSON(t, server.Client(), http.MethodPost, answerURL, tenant,
		map[string]any{"optionId": "allow"}, nil); code != http.StatusForbidden {
		t.Fatalf("late owner HTTP answer = %d, want 403", code)
	}
	if current, found := broker.Get(context.Background(), tenant, session, uuid.MustParse(timedOut.DecisionID)); !found ||
		current.Status != harnessext.DecisionTimedOut || current.Answer != nil {
		t.Fatalf("late HTTP answer changed the decision: %+v found=%v", current, found)
	}
}

// kindAwareGate is a test GuardianAnswerGateByKind: it dispatches kind-aware
// authorization for the host-exec guardian kind.
type kindAwareGate struct {
	hostExecIDs map[uuid.UUID]bool
	sandboxGate guardianAnswerGateFunc
	hostExec    guardianAnswerGateFunc
}

func (g kindAwareGate) AuthorizeGuardianAnswer(ctx context.Context, tenantID, sessionID, decisionID uuid.UUID, caller sandbox.Caller) (time.Time, error) {
	return g.sandboxGate(ctx, tenantID, sessionID, decisionID, caller)
}

func (g kindAwareGate) AuthorizeGuardianAnswerKind(ctx context.Context, kind string, tenantID, sessionID, decisionID uuid.UUID, caller sandbox.Caller) (time.Time, error) {
	if kind == approval.KindHostExecGuardian {
		return g.hostExec(ctx, tenantID, sessionID, decisionID, caller)
	}
	return g.sandboxGate(ctx, tenantID, sessionID, decisionID, caller)
}

// TestBashHostExecGuardianAnswerDispatchesByKind pins the answer route's
// kind+scope dispatch: a pending bash.host_exec.guardian decision goes to the
// host-exec authority gate (not the sandbox owner rule), a legacy non-kind-aware
// gate refuses it (403, fail closed), and the client cannot mint one through the
// generic open route.
func TestBashHostExecGuardianAnswerDispatchesByKind(t *testing.T) {
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store:  harnessext.NewMemoryDecisionStore(),
		Logger: testLogger(),
	})
	t.Cleanup(broker.Close)
	service := approval.NewService(approval.Options{Logger: testLogger()})
	st := openGuardTestStore(t)
	tenant, session := uuid.New(), uuid.New()
	ensureGuardSession(t, st, tenant, session)
	accessFake := &fakeAccess{principal: access.Principal{TenantID: tenant, AccountID: uuid.New()}}
	opened, _, err := broker.Open(context.Background(), harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "hostexec-guardian-http-1",
		Kind: approval.KindHostExecGuardian, Prompt: "Allow this session bash host command guardian request?",
		Options: []harnessext.DecisionOption{
			{ID: "allow", Label: "Allow"}, {ID: "deny", Label: "Deny"},
		},
		AllowFreeText: true,
	})
	if err != nil {
		t.Fatalf("open host-exec guardian decision: %v", err)
	}
	if opened.Kind != approval.KindHostExecGuardian || approval.Mode(opened.Kind) != approval.ModeConfirm {
		t.Fatalf("opened kind/mode = %q/%q", opened.Kind, approval.Mode(opened.Kind))
	}
	decisionID, err := uuid.Parse(opened.DecisionID)
	if err != nil {
		t.Fatal(err)
	}
	// The generic open route refuses the reserved host-exec guardian kind.
	openServer := httptest.NewServer(New(Config{
		Decisions: broker, Approvals: service, SessionStore: st, Access: accessFake, Logger: testLogger(),
	}))
	t.Cleanup(openServer.Close)
	code := doJSON(t, openServer.Client(), http.MethodPost,
		openServer.URL+"/v1/sessions/"+session.String()+"/decisions", tenant, map[string]any{
			"kind": approval.KindHostExecGuardian, "prompt": "client-minted host-exec guardian",
			"options": []map[string]string{{"id": "allow", "label": "Allow"}, {"id": "deny", "label": "Deny"}},
		}, nil)
	if code != http.StatusBadRequest {
		t.Fatalf("client-minted host-exec guardian decision = %d, want 400", code)
	}

	// The kind-aware gate routes the answer to the host-exec authorizer only.
	hostExecCalls := 0
	sandboxCalls := 0
	gate := kindAwareGate{
		hostExecIDs: map[uuid.UUID]bool{decisionID: true},
		sandboxGate: guardianAnswerGateFunc(func(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, sandbox.Caller) (time.Time, error) {
			sandboxCalls++
			return time.Time{}, nil
		}),
		hostExec: guardianAnswerGateFunc(func(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, sandbox.Caller) (time.Time, error) {
			hostExecCalls++
			return time.Time{}, nil
		}),
	}
	server := httptest.NewServer(New(Config{
		Decisions: broker, Approvals: service, SessionStore: st, Access: accessFake,
		GuardianAnswers: gate, Logger: testLogger(),
	}))
	t.Cleanup(server.Close)
	code = doJSON(t, server.Client(), http.MethodPost,
		server.URL+"/v1/sessions/"+session.String()+"/decisions/"+decisionID.String(),
		tenant, map[string]any{"optionId": "allow", "text": "ok"}, nil)
	if code != http.StatusOK {
		t.Fatalf("host-exec guardian answer = %d, want 200", code)
	}
	if hostExecCalls != 1 || sandboxCalls != 0 {
		t.Fatalf("dispatch calls: host-exec=%d sandbox=%d, want 1/0", hostExecCalls, sandboxCalls)
	}
	// A non-kind-aware gate refuses a host-exec guardian answer (fail closed).
	opened2, _, err := broker.Open(context.Background(), harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "hostexec-guardian-http-2",
		Kind: approval.KindHostExecGuardian, Prompt: "Allow this session bash host command guardian request?",
		Options:       []harnessext.DecisionOption{{ID: "allow", Label: "Allow"}, {ID: "deny", Label: "Deny"}},
		AllowFreeText: true,
	})
	if err != nil {
		t.Fatalf("open second: %v", err)
	}
	decisionID2, _ := uuid.Parse(opened2.DecisionID)
	legacyServer := httptest.NewServer(New(Config{
		Decisions: broker, Approvals: service, SessionStore: st, Access: accessFake,
		GuardianAnswers: guardianAnswerGateFunc(func(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, sandbox.Caller) (time.Time, error) {
			return time.Time{}, nil
		}),
		Logger: testLogger(),
	}))
	t.Cleanup(legacyServer.Close)
	code = doJSON(t, legacyServer.Client(), http.MethodPost,
		legacyServer.URL+"/v1/sessions/"+session.String()+"/decisions/"+decisionID2.String(),
		tenant, map[string]any{"optionId": "allow"}, nil)
	if code != http.StatusForbidden {
		t.Fatalf("legacy gate host-exec answer = %d, want 403 (fail closed)", code)
	}
}

// TestGuardianDeadlineControlRequiresGuardianAuthority pins review A-P3-3: the
// countdown pause/extend route was gated only by session.write. A team/machine
// principal sharing the session could freeze a fail-closed guardian prompt
// indefinitely. The route now also runs the same authority gate as answering.
func TestGuardianDeadlineControlRequiresGuardianAuthority(t *testing.T) {
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store:  harnessext.NewMemoryDecisionStore(),
		Logger: testLogger(),
	})
	t.Cleanup(broker.Close)
	st := openGuardTestStore(t)
	tenant, session := uuid.New(), uuid.New()
	owner, other := uuid.New(), uuid.New()
	ensureGuardSession(t, st, tenant, session)
	opened, _, err := broker.Open(context.Background(), harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "hostexec-deadline-authz",
		Kind: approval.KindHostExecGuardian, Prompt: "Allow this session bash host command guardian request?",
		Options: []harnessext.DecisionOption{{ID: "allow", Label: "Allow"}, {ID: "deny", Label: "Deny"}},
	})
	if err != nil {
		t.Fatalf("open host-exec guardian decision: %v", err)
	}
	gate := kindAwareGate{
		sandboxGate: guardianAnswerGateFunc(func(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, sandbox.Caller) (time.Time, error) {
			return time.Time{}, nil
		}),
		hostExec: guardianAnswerGateFunc(func(_ context.Context, _, _, _ uuid.UUID, caller sandbox.Caller) (time.Time, error) {
			if caller.AccountID != owner {
				return time.Time{}, errors.New("not the guardian authority")
			}
			return time.Time{}, nil
		}),
	}
	accessFake := &fakeAccess{principal: access.Principal{TenantID: tenant, AccountID: other}}
	server := httptest.NewServer(New(Config{
		Decisions: broker, SessionStore: st, Access: accessFake,
		GuardianAnswers: gate, Logger: testLogger(),
	}))
	t.Cleanup(server.Close)
	deadlineURL := server.URL + "/v1/sessions/" + session.String() + "/decisions/" + opened.DecisionID + "/deadline"

	if code := doJSON(t, server.Client(), http.MethodPost, deadlineURL, tenant, map[string]any{"mode": "pause"}, nil); code != http.StatusForbidden {
		t.Fatalf("non-authority guardian deadline control = %d, want 403", code)
	}
	if got, found := broker.Get(context.Background(), tenant, session, uuid.MustParse(opened.DecisionID)); !found || got.Paused {
		t.Fatalf("non-authority control changed the decision: %+v found=%v", got, found)
	}
	accessFake.principal.AccountID = owner
	if code := doJSON(t, server.Client(), http.MethodPost, deadlineURL, tenant, map[string]any{"mode": "pause"}, nil); code != http.StatusOK {
		t.Fatalf("authority guardian deadline control = %d, want 200", code)
	}
	if got, found := broker.Get(context.Background(), tenant, session, uuid.MustParse(opened.DecisionID)); !found || !got.Paused {
		t.Fatalf("authority control did not pause the decision: %+v found=%v", got, found)
	}
}
