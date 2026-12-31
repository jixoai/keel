package sandboxguardian

// Guardian decision-chain tests. The fixtures use the real durable stores: the
// decision rows go through harnessext.TasksDecisionStore and the parent chain
// through the store's sub-agent/ownership columns. The host-device half skips
// where gbash's HostFS is a stub, like the sandbox package's suite.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/approval"
	"github.com/jixoai/keel/internal/bashbridge"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/sandbox"
	"github.com/jixoai/keel/internal/store"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func openSQLiteStore(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "guardian.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	return st
}

// guardianFixture is one tenant, one account-owned parent session, one child
// sub-agent session and a host sandbox with a guardian `cat` command.
type guardianFixture struct {
	store      *store.Store
	tenant     uuid.UUID
	account    uuid.UUID
	parent     uuid.UUID
	child      uuid.UUID
	caller     sandbox.Caller
	parentUser sandbox.Caller
	service    *sandbox.Service
	broker     *harnessext.DecisionBroker
	approvals  *approval.Service
	transport  *Transport
	name       string
	audit      *auditCapture
	root       string
}

type auditCapture struct {
	mu      sync.Mutex
	records []map[string]any
}

type auditHandler struct{ capture *auditCapture }

func (h auditHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h auditHandler) WithAttrs([]slog.Attr) slog.Handler       { return h }
func (h auditHandler) WithGroup(string) slog.Handler            { return h }
func (h auditHandler) Handle(_ context.Context, record slog.Record) error {
	row := map[string]any{}
	record.Attrs(func(attr slog.Attr) bool {
		row[attr.Key] = attr.Value.Any()
		return true
	})
	h.capture.mu.Lock()
	h.capture.records = append(h.capture.records, row)
	h.capture.mu.Unlock()
	return nil
}

func (c *auditCapture) find(event string, match func(map[string]any) bool) map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, row := range c.records {
		if row["event"] == event && match(row) {
			return row
		}
	}
	return nil
}

func newGuardianFixture(t *testing.T, st *store.Store, timeoutMS int64) *guardianFixture {
	t.Helper()
	if !bashbridge.HostDevicesSupported() {
		t.Skip("host-backed sandbox devices are unsupported on this platform")
	}
	ctx := context.Background()
	tenant := uuid.New()
	if st.Backend() == store.BackendSQLite {
		if err := st.CreateTenant(ctx, tenant, "guardian-"+tenant.String()[:8]); err != nil {
			t.Fatalf("create tenant: %v", err)
		}
	}
	account := uuid.New()
	parent, child := uuid.New(), uuid.New()
	if err := st.CreateAccountOwnedSession(ctx, tenant, parent, account); err != nil {
		t.Fatalf("create parent session: %v", err)
	}
	if err := st.CreateAccountOwnedSession(ctx, tenant, child, account); err != nil {
		t.Fatalf("create child session: %v", err)
	}
	if err := st.RecordSubagentLink(ctx, store.SubagentLinkRow{
		TenantID: tenant, SessionID: child, ParentSessionID: parent,
		ModeID: "general", Depth: 1, MaxDepth: -1, MaxChildren: 8,
	}); err != nil {
		t.Fatalf("record subagent link: %v", err)
	}

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "x.txt"), []byte("GUARDED-CONTENT"), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog, err := sandbox.NewCatalog([]string{root}, nil, bashbridge.DefaultCommandNames())
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	capture := &auditCapture{}
	logger := slog.New(auditHandler{capture: capture})
	if timeoutMS <= 0 {
		timeoutMS = 5000
	}
	transport := New(Options{Sessions: StoreSessions{Store: st}, AccessModes: st, Logger: logger})
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store:  harnessext.NewTasksDecisionStore(st),
		Logger: testLogger(),
	})
	t.Cleanup(broker.Close)
	provenance := approval.NewService(approval.Options{Store: approval.NewMemoryStore(), Logger: testLogger()})
	transport.Bind(broker, provenance, logger)
	service, err := sandbox.NewService(sandbox.ServiceOptions{
		Catalog:  catalog,
		Guardian: transport,
		Logger:   logger,
	})
	if err != nil {
		t.Fatalf("sandbox service: %v", err)
	}
	caller := sandbox.Caller{TenantID: tenant, AccountID: account, SessionID: child}
	def := sandbox.Definition{
		Name: "guarded",
		Kind: sandbox.KindHost,
		Owner: sandbox.Owner{
			TenantID:  tenant,
			AccountID: account,
		},
		Mounts: []sandbox.Mount{{Point: "/host", HostPath: root, ReadOnly: true}},
		Commands: sandbox.CommandPolicy{
			Default: sandbox.ModeDeny,
			Rules:   []sandbox.CommandRule{{Mode: sandbox.ModeGuardian, Name: "cat"}},
		},
		GuardianTimeoutMS: timeoutMS,
	}
	created, err := service.Create(ctx, caller, def)
	if err != nil {
		t.Fatalf("create sandbox: %v", err)
	}
	return &guardianFixture{
		store: st, tenant: tenant, account: account, parent: parent, child: child,
		caller: caller,
		parentUser: sandbox.Caller{
			TenantID: tenant, AccountID: account, SessionID: parent,
		},
		service: service, broker: broker, approvals: provenance, transport: transport,
		name: created.Name, audit: capture, root: root,
	}
}

type runOutcome struct {
	result sandbox.RunResult
	err    error
}

func (f *guardianFixture) run(t *testing.T, ctx context.Context, command string) <-chan runOutcome {
	t.Helper()
	out := make(chan runOutcome, 1)
	go func() {
		result, err := f.service.Run(ctx, f.caller, f.name, sandbox.RunRequest{Command: command})
		out <- runOutcome{result: result, err: err}
	}()
	return out
}

// waitOpenDecision polls the parent session for the one open guardian decision.
func (f *guardianFixture) waitOpenDecision(t *testing.T, ctx context.Context) harnessext.Decision {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		decisions, err := f.broker.List(ctx, f.tenant, f.parent)
		if err != nil {
			t.Fatalf("list decisions: %v", err)
		}
		for _, decision := range decisions {
			if decision.Status == harnessext.DecisionOpen {
				return decision
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("no open guardian decision appeared on the parent session")
	return harnessext.Decision{}
}

func awaitRun(t *testing.T, out <-chan runOutcome) runOutcome {
	t.Helper()
	select {
	case outcome := <-out:
		return outcome
	case <-time.After(10 * time.Second):
		t.Fatal("sandbox run did not finish")
		return runOutcome{}
	}
}

func hasDenial(result sandbox.RunResult, code string) bool {
	for _, denial := range result.Denials {
		if denial.Code == code {
			return true
		}
	}
	return false
}

// TestGuardianDecisionAllowExecutesAndAudits is the allow acceptance path: the
// decision is a real pending question on the parent session, the parent's
// answer is the only thing that lets `cat` execute, and both the decision row
// and the structured audit name the answerer.
func TestGuardianDecisionAllowExecutesAndAudits(t *testing.T) {
	f := newGuardianFixture(t, openSQLiteStore(t), 5000)
	runID, attemptID := uuid.NewString(), uuid.NewString()
	runCtx := harnessext.WithRunScope(context.Background(), harnessext.RunScope{
		TenantID: f.tenant, SessionID: f.child, RunID: runID, AttemptID: attemptID,
	})
	out := f.run(t, runCtx, "cat /host/x.txt")
	decision := f.waitOpenDecision(t, context.Background())

	if decision.Kind != GuardianKind {
		t.Fatalf("decision kind = %q, want %q", decision.Kind, GuardianKind)
	}
	if decision.SessionID != f.parent.String() {
		t.Fatalf("decision session = %s, want the parent %s", decision.SessionID, f.parent)
	}
	if decision.RunID != runID || decision.AttemptID != attemptID {
		t.Fatalf("decision attribution = run %q attempt %q, want %q/%q",
			decision.RunID, decision.AttemptID, runID, attemptID)
	}
	if !decision.AllowFreeText || decision.Sensitive {
		t.Fatalf("decision allowFreeText=%v sensitive=%v, want true/false", decision.AllowFreeText, decision.Sensitive)
	}
	if len(decision.Options) != 2 || decision.Options[0].ID != AllowOption || decision.Options[1].ID != DenyOption {
		t.Fatalf("decision options = %+v, want allow/deny", decision.Options)
	}
	for _, want := range []string{"Sandbox: guarded", "Rule: guardian command \"cat\"", "Requested by:", "Request id:"} {
		if !strings.Contains(decision.Prompt, want) {
			t.Fatalf("prompt %q does not contain %q", decision.Prompt, want)
		}
	}

	answer, err := f.transport.Answer(context.Background(), f.parentUser, decision.RequestID, AllowOption, "approved by the parent")
	if err != nil {
		t.Fatalf("answer guardian: %v", err)
	}
	if !answer.Allowed || answer.DecidedBy != f.account.String() {
		t.Fatalf("answer = %+v, want allowed by the owning account", answer)
	}
	outcome := awaitRun(t, out)
	if outcome.err != nil {
		t.Fatalf("allowed run failed: %v (result=%+v)", outcome.err, outcome.result)
	}
	if !strings.Contains(outcome.result.Stdout, "GUARDED-CONTENT") {
		t.Fatalf("stdout = %q, want the guarded file content", outcome.result.Stdout)
	}

	settled, found := f.broker.Get(context.Background(), f.tenant, f.parent, uuid.MustParse(decision.DecisionID))
	if !found || settled.Status != harnessext.DecisionAnswered || settled.Answer == nil {
		t.Fatalf("decision after answer = %+v found=%v", settled, found)
	}
	if settled.Answer.OptionID != AllowOption || settled.Answer.AnsweredBy != f.account.String() ||
		settled.Answer.Text != "approved by the parent" {
		t.Fatalf("recorded answer = %+v", settled.Answer)
	}
	provenance, found, err := f.approvals.Get(context.Background(), f.tenant, f.parent, uuid.MustParse(decision.DecisionID))
	if err != nil || !found || provenance.Status != approval.StatusAnswered ||
		provenance.OptionID != AllowOption || provenance.Actor != f.account.String() {
		t.Fatalf("provenance = %+v found=%v err=%v", provenance, found, err)
	}
	if provenance.RunID != runID || provenance.AttemptID != attemptID {
		t.Fatalf("provenance attribution = run %q attempt %q, want %q/%q",
			provenance.RunID, provenance.AttemptID, runID, attemptID)
	}

	row := f.audit.find("sandbox.guardian", func(row map[string]any) bool {
		return row["decision"] == "allow" && row["request_id"] == decision.RequestID
	})
	if row == nil {
		t.Fatal("no sandbox.guardian allow audit row")
	}
	if row["rule"] != "cat" || row["resolved"] != "cat" || row["subject"] != "cat" {
		t.Fatalf("guardian allow row did not name rule/resolved/subject: %+v", row)
	}
	if row["caller_session"] != f.child.String() || row["decided_by"] != f.account.String() {
		t.Fatalf("guardian allow row did not name the requester/decider: %+v", row)
	}
}

// TestGuardianDecisionDenyPreventsExecution pins the deny half: the command
// does not run, the denial is typed and the answer is attributed.
func TestGuardianDecisionDenyPreventsExecution(t *testing.T) {
	f := newGuardianFixture(t, openSQLiteStore(t), 5000)
	out := f.run(t, context.Background(), "cat /host/x.txt")
	decision := f.waitOpenDecision(t, context.Background())

	if _, err := f.transport.Answer(context.Background(), f.parentUser, decision.RequestID, DenyOption, "no"); err != nil {
		t.Fatalf("answer guardian: %v", err)
	}
	outcome := awaitRun(t, out)
	if outcome.err == nil {
		t.Fatalf("denied run succeeded: %+v", outcome.result)
	}
	if code := sandbox.CodeOf(outcome.err); code != sandbox.CodeDenied {
		t.Fatalf("error code = %q, want %q (err=%v)", code, sandbox.CodeDenied, outcome.err)
	}
	if !hasDenial(outcome.result, sandbox.DenialGuardianDenied) {
		t.Fatalf("denials = %+v, want guardian_denied", outcome.result.Denials)
	}
	if strings.Contains(outcome.result.Stdout, "GUARDED-CONTENT") {
		t.Fatalf("denied command leaked content: %q", outcome.result.Stdout)
	}
	row := f.audit.find("sandbox.guardian", func(row map[string]any) bool {
		return row["decision"] == "deny" && row["request_id"] == decision.RequestID
	})
	if row == nil || row["decided_by"] != f.account.String() || row["reason"] != "no" {
		t.Fatalf("deny audit row = %+v", row)
	}
}

// TestGuardianFreeTextAnswerIsDenied pins the ambiguous-answer rule: a free
// text note without an explicit Allow option (an HTTP client that typed "allow")
// is a denial. The decision allows free text for a reason, never as a substitute
// for the option.
func TestGuardianFreeTextAnswerIsDenied(t *testing.T) {
	f := newGuardianFixture(t, openSQLiteStore(t), 5000)
	out := f.run(t, context.Background(), "cat /host/x.txt")
	decision := f.waitOpenDecision(t, context.Background())

	if _, _, err := f.broker.Answer(context.Background(), harnessext.AnswerDecisionRequest{
		TenantID: f.tenant, SessionID: f.parent, DecisionID: uuid.MustParse(decision.DecisionID),
		Text: "allow", Actor: "parent-account", ActorKind: "account",
	}); err != nil {
		t.Fatalf("answer free text: %v", err)
	}
	outcome := awaitRun(t, out)
	if outcome.err == nil || !hasDenial(outcome.result, sandbox.DenialGuardianDenied) {
		t.Fatalf("free-text answer run = %+v err=%v, want guardian_denied", outcome.result, outcome.err)
	}
	if strings.Contains(outcome.result.Stdout, "GUARDED-CONTENT") {
		t.Fatalf("free-text answer leaked content: %q", outcome.result.Stdout)
	}
}

// TestGuardianTimeoutDeniesAndLateAnswerIsStale is the fail-closed proof: no
// answer means guardian_timeout and no execution; an answer after the deadline
// is refused as stale.
func TestGuardianTimeoutDeniesAndLateAnswerIsStale(t *testing.T) {
	f := newGuardianFixture(t, openSQLiteStore(t), 300)
	out := f.run(t, context.Background(), "cat /host/x.txt")
	decision := f.waitOpenDecision(t, context.Background())
	outcome := awaitRun(t, out)

	if outcome.err == nil {
		t.Fatalf("a timed-out guardian was allowed: %+v", outcome.result)
	}
	if !hasDenial(outcome.result, sandbox.DenialGuardianTimeout) {
		t.Fatalf("denials = %+v, want guardian_timeout", outcome.result.Denials)
	}
	if strings.Contains(outcome.result.Stdout, "GUARDED-CONTENT") {
		t.Fatalf("timed-out command leaked content: %q", outcome.result.Stdout)
	}
	settled, found := f.broker.Get(context.Background(), f.tenant, f.parent, uuid.MustParse(decision.DecisionID))
	if !found || settled.Status != harnessext.DecisionTimedOut {
		t.Fatalf("decision after timeout = %+v found=%v", settled, found)
	}
	if len(settled.Events) < 2 || settled.Events[len(settled.Events)-1].Type != harnessext.DecisionEventTimedOut {
		t.Fatalf("decision events after timeout = %+v, want a timed_out event before Decide returned", settled.Events)
	}
	if settled.Answer != nil {
		t.Fatalf("timed-out decision carries an answer: %+v", settled.Answer)
	}
	if _, err := f.transport.Answer(context.Background(), f.parentUser, decision.RequestID, AllowOption, "too late"); !errors.Is(err, ErrStale) {
		t.Fatalf("late answer error = %v, want ErrStale", err)
	}
	row := f.audit.find("sandbox.guardian", func(row map[string]any) bool {
		return row["decision"] == "deny" && row["request_id"] == decision.RequestID
	})
	if row == nil || row["code"] != sandbox.DenialGuardianTimeout {
		t.Fatalf("timeout audit row = %+v", row)
	}
}

// TestGuardianOnlyTheParentSessionCanDecide is the parent-scoping proof: a
// foreign tenant cannot see the request, a non-owner account cannot answer, and
// even the same owner cannot answer from another session (including the child
// that issued the request). Only the bound parent session can.
func TestGuardianOnlyTheParentSessionCanDecide(t *testing.T) {
	f := newGuardianFixture(t, openSQLiteStore(t), 5000)
	out := f.run(t, context.Background(), "cat /host/x.txt")
	decision := f.waitOpenDecision(t, context.Background())

	cases := []struct {
		name   string
		caller sandbox.Caller
		want   error
	}{
		{"foreign tenant", sandbox.Caller{TenantID: uuid.New(), AccountID: f.account, SessionID: f.parent}, ErrRequestNotFound},
		{"non-owner account", sandbox.Caller{TenantID: f.tenant, AccountID: uuid.New(), SessionID: f.parent}, ErrNotOwner},
		{"owner other session", sandbox.Caller{TenantID: f.tenant, AccountID: f.account, SessionID: uuid.New()}, ErrNotParent},
		{"requesting child", sandbox.Caller{TenantID: f.tenant, AccountID: f.account, SessionID: f.child}, ErrNotParent},
	}
	for _, testCase := range cases {
		if _, err := f.transport.Answer(context.Background(), testCase.caller, decision.RequestID, AllowOption, ""); !errors.Is(err, testCase.want) {
			t.Fatalf("%s answer error = %v, want %v", testCase.name, err, testCase.want)
		}
	}
	// The refused attempts did not settle the question.
	if current, found := f.broker.Get(context.Background(), f.tenant, f.parent, uuid.MustParse(decision.DecisionID)); !found || current.Status != harnessext.DecisionOpen {
		t.Fatalf("refused answers changed the decision: %+v found=%v", current, found)
	}
	if _, err := f.transport.Answer(context.Background(), f.parentUser, decision.RequestID, AllowOption, "parent approved"); err != nil {
		t.Fatalf("parent answer: %v", err)
	}
	outcome := awaitRun(t, out)
	if outcome.err != nil {
		t.Fatalf("parent-approved run failed: %v", outcome.err)
	}
}

// TestGuardianNoParentOrUnboundDenies pins the two unavailable shapes: no
// owning session above the caller and no transport bound at all. Both deny.
func TestGuardianNoParentOrUnboundDenies(t *testing.T) {
	t.Run("no parent session", func(t *testing.T) {
		f := newGuardianFixture(t, openSQLiteStore(t), 5000)
		// The caller claims the owning account but a session that has no
		// ownership row or parent link: the resolver cannot name a parent.
		f.caller.SessionID = uuid.New()
		outcome := awaitRun(t, f.run(t, context.Background(), "cat /host/x.txt"))
		if outcome.err == nil || !hasDenial(outcome.result, sandbox.DenialGuardianUnavailable) {
			t.Fatalf("no-parent run = %+v err=%v, want guardian_unavailable", outcome.result, outcome.err)
		}
	})
	t.Run("unbound transport", func(t *testing.T) {
		f := newGuardianFixture(t, openSQLiteStore(t), 5000)
		f.transport.Bind(nil, nil, nil)
		outcome := awaitRun(t, f.run(t, context.Background(), "cat /host/x.txt"))
		if outcome.err == nil || !hasDenial(outcome.result, sandbox.DenialGuardianUnavailable) {
			t.Fatalf("unbound run = %+v err=%v, want guardian_unavailable", outcome.result, outcome.err)
		}
	})
	t.Run("session-less caller", func(t *testing.T) {
		f := newGuardianFixture(t, openSQLiteStore(t), 5000)
		// The decision primitive is session-scoped: a session-less run cannot
		// reach a decision surface. It must be guardian_unavailable, never an
		// implicit allow (keel-bash-modules proposal §8).
		f.caller.SessionID = uuid.Nil
		outcome := awaitRun(t, f.run(t, context.Background(), "cat /host/x.txt"))
		if outcome.err == nil || !hasDenial(outcome.result, sandbox.DenialGuardianUnavailable) {
			t.Fatalf("session-less run = %+v err=%v, want guardian_unavailable", outcome.result, outcome.err)
		}
	})
}

// TestGuardianDecisionSurvivesBrokerRestart is the persistence proof on both
// backends: the pending question is a durable row, so a new broker over the
// same store reads the same question and accepts the answer. The old broker's
// blocked wait is cancelled after the restart answer; a run that died with the
// process never resumes.
func TestGuardianDecisionSurvivesBrokerRestart(t *testing.T) {
	for _, backend := range []struct {
		name string
		open func(*testing.T) *store.Store
	}{
		{"sqlite", openSQLiteStore},
	} {
		t.Run(backend.name, func(t *testing.T) {
			f := newGuardianFixture(t, backend.open(t), 5000)
			runCtx, cancelRun := context.WithCancel(context.Background())
			defer cancelRun()
			out := f.run(t, runCtx, "cat /host/x.txt")
			decision := f.waitOpenDecision(t, context.Background())
			decisionID := uuid.MustParse(decision.DecisionID)

			// The process "restarts": the first broker dies, a new one reads the
			// durable tasks row. The question, its options and its deadline survive.
			f.broker.Close()
			restarted := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
				Store:  harnessext.NewTasksDecisionStore(f.store),
				Logger: testLogger(),
			})
			defer restarted.Close()
			reloaded, found := restarted.Get(context.Background(), f.tenant, f.parent, decisionID)
			if !found || reloaded.Status != harnessext.DecisionOpen {
				t.Fatalf("restart lost the open decision: %+v found=%v", reloaded, found)
			}
			if reloaded.RequestID != decision.RequestID || reloaded.Prompt != decision.Prompt ||
				!reloaded.AllowFreeText || len(reloaded.Options) != 2 {
				t.Fatalf("restart changed the question: %+v", reloaded)
			}
			answered, _, err := restarted.Answer(context.Background(), harnessext.AnswerDecisionRequest{
				TenantID: f.tenant, SessionID: f.parent, DecisionID: decisionID,
				OptionID: AllowOption, Text: "answered after restart", Actor: "parent-account", ActorKind: "account",
			})
			if err != nil {
				t.Fatalf("answer after restart: %v", err)
			}
			if answered.Status != harnessext.DecisionAnswered || answered.Answer == nil ||
				answered.Answer.AnsweredBy != "parent-account" {
				t.Fatalf("restart answer = %+v", answered)
			}
			// End the abandoned run; its wait was bound to the dead broker.
			cancelRun()
			select {
			case <-out:
			case <-time.After(5 * time.Second):
				t.Fatal("abandoned run did not stop after cancellation")
			}
		})
	}
}

// TestStoreSessionsPicksTheHighestOwnerSession pins the resolver's choice: the
// root parent conversation, not the blocked child, and a bot-owned sandbox
// prefers the Bot's own session over an account session.
func TestStoreSessionsPicksTheHighestOwnerSession(t *testing.T) {
	st := openSQLiteStore(t)
	ctx := context.Background()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "chain-"+tenant.String()[:8]); err != nil {
		t.Fatal(err)
	}
	account := uuid.New()
	parent, child, grandchild := uuid.New(), uuid.New(), uuid.New()
	for _, sessionID := range []uuid.UUID{parent, child, grandchild} {
		if err := st.CreateAccountOwnedSession(ctx, tenant, sessionID, account); err != nil {
			t.Fatalf("create session %s: %v", sessionID, err)
		}
	}
	if err := st.RecordSubagentLink(ctx, store.SubagentLinkRow{
		TenantID: tenant, SessionID: child, ParentSessionID: parent,
		ModeID: "general", Depth: 1, MaxDepth: -1, MaxChildren: 8,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordSubagentLink(ctx, store.SubagentLinkRow{
		TenantID: tenant, SessionID: grandchild, ParentSessionID: child,
		ModeID: "general", Depth: 2, MaxDepth: -1, MaxChildren: 8,
	}); err != nil {
		t.Fatal(err)
	}
	resolver := StoreSessions{Store: st}
	got, err := resolver.GuardianSession(ctx, tenant, grandchild, sandbox.Owner{TenantID: tenant, AccountID: account})
	if err != nil || got != parent {
		t.Fatalf("guardian session = %s err=%v, want the root parent %s", got, err, parent)
	}
	if _, err := resolver.GuardianSession(ctx, tenant, grandchild, sandbox.Owner{TenantID: tenant, AccountID: uuid.New()}); !errors.Is(err, ErrNoParentSession) {
		t.Fatalf("foreign owner error = %v, want ErrNoParentSession", err)
	}
	if _, err := resolver.GuardianSession(ctx, tenant, uuid.New(), sandbox.Owner{TenantID: tenant, AccountID: account}); !errors.Is(err, ErrNoParentSession) {
		t.Fatalf("missing caller error = %v, want ErrNoParentSession", err)
	}
}

// TestStoreSessionsPrefersTheBotOwnedParent pins the bot-vs-account rule: a
// sandbox owned by a Bot is decided by the highest session owned by that Bot,
// not by a legacy account-only root session of the same account. An
// account-owned sandbox falls back to the account root.
func TestStoreSessionsPrefersTheBotOwnedParent(t *testing.T) {
	st := openSQLiteStore(t)
	ctx := context.Background()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "bot-chain-"+tenant.String()[:8]); err != nil {
		t.Fatal(err)
	}
	account, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "owner-" + tenant.String()[:8],
		DisplayName: "Owner", Kind: "human", PasswordHash: "argon2id-demo",
	})
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	role, err := st.CreateRole(ctx, store.RoleRecord{
		TenantID: tenant, ID: uuid.New(), Name: "Support", Instruction: "Be kind.",
	})
	if err != nil {
		t.Fatalf("create role: %v", err)
	}
	profile, err := st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: account.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	botID := "bot-" + tenant.String()[:8]
	if _, err := st.CreateBot(ctx, store.BotRecord{
		TenantID: tenant, ID: botID, Name: "Parent Bot", ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"magpie","modelId":"qwen"}`),
		Harness:      json.RawMessage(`{"tools":["bash"],"context":{"permissions":["session.read"]}}`),
	}); err != nil {
		t.Fatalf("create bot: %v", err)
	}
	root, parent, child := uuid.New(), uuid.New(), uuid.New()
	// root is a legacy account-owned session (the human conversation).
	if err := st.CreateAccountOwnedSession(ctx, tenant, root, account.ID); err != nil {
		t.Fatalf("create root: %v", err)
	}
	for _, sessionID := range []uuid.UUID{parent, child} {
		if err := st.CreateOwnedSession(ctx, store.SessionOwnership{
			TenantID: tenant, SessionID: sessionID, BotID: botID,
			AccountID: account.ID, CreatedByAccountID: account.ID,
		}); err != nil {
			t.Fatalf("create bot session %s: %v", sessionID, err)
		}
	}
	for _, link := range []struct {
		child, parent uuid.UUID
		depth         int
	}{
		{parent, root, 1},
		{child, parent, 2},
	} {
		if err := st.RecordSubagentLink(ctx, store.SubagentLinkRow{
			TenantID: tenant, SessionID: link.child, ParentSessionID: link.parent,
			ModeID: "general", Depth: link.depth, MaxDepth: -1, MaxChildren: 8,
		}); err != nil {
			t.Fatalf("link %s -> %s: %v", link.child, link.parent, err)
		}
	}
	resolver := StoreSessions{Store: st}
	// Bot-owned: the Bot's own parent session wins over the account root.
	got, err := resolver.GuardianSession(ctx, tenant, child, sandbox.Owner{
		TenantID: tenant, BotID: botID, AccountID: account.ID,
	})
	if err != nil || got != parent {
		t.Fatalf("bot guardian session = %s err=%v, want the bot parent %s", got, err, parent)
	}
	// Account-owned: the same chain resolves to the account root.
	got, err = resolver.GuardianSession(ctx, tenant, child, sandbox.Owner{
		TenantID: tenant, AccountID: account.ID,
	})
	if err != nil || got != root {
		t.Fatalf("account guardian session = %s err=%v, want the account root %s", got, err, root)
	}
}

// fixedSessionResolver returns one session regardless of the caller session. It
// exists to make the session-identity guard at the top of Decide load-bearing:
// with a normal resolver a Nil caller session already fails resolution, which
// would mask a removed guard.
type fixedSessionResolver struct {
	sessionID uuid.UUID
	err       error
}

func (r fixedSessionResolver) GuardianSession(context.Context, uuid.UUID, uuid.UUID, sandbox.Owner) (uuid.UUID, error) {
	if r.err != nil {
		return uuid.Nil, r.err
	}
	return r.sessionID, nil
}

// TestGuardianSessionIdentityGuardIsLoadBearing is the P2 mutation test: the
// resolver happily names a parent session for a Nil caller session, so deleting
// the `request.CallerSessionID == uuid.Nil` guard would open a decision on that
// session and let the owner answer it (an allow for a run with no identity).
// The test auto-answers that decision as the owner; with the guard present no
// decision is ever opened and Decide returns ErrGuardianUnavailable.
func TestGuardianSessionIdentityGuardIsLoadBearing(t *testing.T) {
	tenant := uuid.New()
	target := uuid.New()
	owner := uuid.New()
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store:  harnessext.NewMemoryDecisionStore(),
		Logger: testLogger(),
	})
	defer broker.Close()
	transport := New(Options{Sessions: fixedSessionResolver{sessionID: target}, Logger: testLogger()})
	transport.Bind(broker, nil, testLogger())

	request := sandbox.GuardianRequest{
		ID: uuid.NewString(), TenantID: tenant, SandboxID: uuid.New(), SandboxName: "guarded",
		Owner:         sandbox.Owner{TenantID: tenant, AccountID: owner},
		Kind:          "command",
		Subject:       "cat",
		Resolved:      "cat",
		Rule:          "cat",
		CallerAccount: owner,
		// The identity the run failed to provide.
		CallerSessionID: uuid.Nil,
		Deadline:        time.Now().Add(3 * time.Second),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		// If the guard is removed, a decision appears on the resolver's session;
		// answer it as the owner to turn the missing identity into an allow.
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
			}
			decisions, err := broker.List(context.Background(), tenant, target)
			if err != nil {
				continue
			}
			for _, decision := range decisions {
				if decision.Status != harnessext.DecisionOpen {
					continue
				}
				if _, err := transport.Answer(ctx,
					sandbox.Caller{TenantID: tenant, AccountID: owner, SessionID: target},
					request.ID, AllowOption, "mutated allow"); err == nil {
					return
				}
			}
		}
	}()

	decision, err := transport.Decide(ctx, request)
	if !errors.Is(err, sandbox.ErrGuardianUnavailable) {
		t.Fatalf("session-less Decide = %+v err=%v, want ErrGuardianUnavailable; removing the identity guard would let the resolver pick a session and allow", decision, err)
	}
	if decision.Allowed {
		t.Fatalf("session-less Decide was allowed: %+v", decision)
	}
	decisions, err := broker.List(context.Background(), tenant, target)
	if err != nil {
		t.Fatalf("list decisions: %v", err)
	}
	if len(decisions) != 0 {
		t.Fatalf("a session-less request opened %d decision(s) on the resolver's session: %+v", len(decisions), decisions)
	}
}

// TestGuardianDeadlineSettleIsLinearizable reproduces both sides of the
// answer/expiry race deterministically. The beforeExpire seam runs after Wait
// reported the caller deadline and before the durable Expire, so the test can
// make the answer win the broker key first (row answered -> Decide returns the
// answer) or let Expire win (row timed_out -> Decide denies and a late answer is
// stale). A production interleaving cannot be forced by wall-clock sleeps.
func TestGuardianDeadlineSettleIsLinearizable(t *testing.T) {
	tenant, session, owner, child := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	request := sandbox.GuardianRequest{
		ID: uuid.NewString(), TenantID: tenant, SandboxID: uuid.New(), SandboxName: "guarded",
		Owner:           sandbox.Owner{TenantID: tenant, AccountID: owner},
		Kind:            "command",
		Subject:         "cat",
		Resolved:        "cat",
		Rule:            "cat",
		CallerAccount:   owner,
		CallerSessionID: child,
		Deadline:        time.Now().Add(5 * time.Second),
	}
	ownerCaller := sandbox.Caller{TenantID: tenant, AccountID: owner, SessionID: session}

	newBroker := func(t *testing.T) (*Transport, *harnessext.DecisionBroker) {
		t.Helper()
		broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
			Store:  harnessext.NewMemoryDecisionStore(),
			Logger: testLogger(),
		})
		t.Cleanup(broker.Close)
		transport := New(Options{Sessions: fixedSessionResolver{sessionID: session}, Logger: testLogger()})
		transport.Bind(broker, nil, testLogger())
		return transport, broker
	}

	t.Run("answer wins before expire", func(t *testing.T) {
		transport, broker := newBroker(t)
		var answerErr error
		transport.beforeExpire = func() {
			decisions, err := broker.List(context.Background(), tenant, session)
			if err != nil {
				answerErr = err
				return
			}
			for _, decision := range decisions {
				if decision.RequestID != request.ID {
					continue
				}
				_, _, answerErr = broker.Answer(context.Background(), harnessext.AnswerDecisionRequest{
					TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(decision.DecisionID),
					OptionID: AllowOption, Text: "just in time",
					// The caller deadline is still in the future at this point.
					Deadline: request.Deadline,
					Actor:    owner.String(), ActorKind: "account",
				})
				return
			}
			answerErr = errors.New("decision was not open for the interleaving test")
		}
		// A caller context shorter than the guardian deadline forces Wait to report
		// a deadline while the decision row is still open; the hook then answers.
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
		defer cancel()
		decision, err := transport.Decide(ctx, request)
		if answerErr != nil {
			t.Fatalf("answer before expire: %v", answerErr)
		}
		if err != nil || !decision.Allowed || decision.DecidedBy != owner.String() {
			t.Fatalf("Decide after winning answer = %+v err=%v, want the answer", decision, err)
		}
		decisions, err := broker.List(context.Background(), tenant, session)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range decisions {
			if row.RequestID != request.ID {
				continue
			}
			if row.Status != harnessext.DecisionAnswered || row.Answer == nil || row.Answer.OptionID != AllowOption {
				t.Fatalf("durable row after winning answer = %+v", row)
			}
			return
		}
		t.Fatal("winning answer row not found")
	})

	t.Run("expire wins", func(t *testing.T) {
		transport, broker := newBroker(t)
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
		defer cancel()
		decision, err := transport.Decide(ctx, request)
		if !errors.Is(err, sandbox.ErrGuardianTimeout) || decision.Allowed {
			t.Fatalf("Decide when Expire wins = %+v err=%v, want a timeout deny", decision, err)
		}
		decisions, err := broker.List(context.Background(), tenant, session)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range decisions {
			if row.RequestID != request.ID {
				continue
			}
			if row.Status != harnessext.DecisionTimedOut || row.Answer != nil {
				t.Fatalf("durable row when Expire wins = %+v", row)
			}
			if len(row.Events) < 2 || row.Events[len(row.Events)-1].Type != harnessext.DecisionEventTimedOut {
				t.Fatalf("events when Expire wins = %+v", row.Events)
			}
			if _, err := transport.Answer(context.Background(), ownerCaller, request.ID, AllowOption, "late"); !errors.Is(err, ErrStale) {
				t.Fatalf("late answer when Expire wins = %v, want ErrStale", err)
			}
			return
		}
		t.Fatal("timed-out row not found")
	})
}

func guardianInterleavingRequest(tenant, owner, child uuid.UUID) sandbox.GuardianRequest {
	return sandbox.GuardianRequest{
		ID: uuid.NewString(), TenantID: tenant, SandboxID: uuid.New(), SandboxName: "guarded",
		Owner:           sandbox.Owner{TenantID: tenant, AccountID: owner},
		Kind:            "command",
		Subject:         "cat",
		Resolved:        "cat",
		Rule:            "cat",
		CallerAccount:   owner,
		CallerSessionID: child,
		Deadline:        time.Now().Add(5 * time.Second),
	}
}

func newGuardianInterleavingTransport(t *testing.T, sessionID uuid.UUID, decisionStore harnessext.DecisionStore) (*Transport, *harnessext.DecisionBroker) {
	t.Helper()
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store:  decisionStore,
		Logger: testLogger(),
	})
	t.Cleanup(broker.Close)
	transport := New(Options{Sessions: fixedSessionResolver{sessionID: sessionID}, Logger: testLogger()})
	transport.Bind(broker, nil, testLogger())
	return transport, broker
}

// TestGuardianCancelSettleIsLinearizable reproduces the cancellation side of the
// answer/expiry race. afterOpen cancels the wait deterministically; the
// beforeExpire seam then lets an answer win the broker key before Expire, so
// the row and the returned decision must agree in both interleavings.
func TestGuardianCancelSettleIsLinearizable(t *testing.T) {
	tenant, session, owner, child := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	request := guardianInterleavingRequest(tenant, owner, child)
	ownerCaller := sandbox.Caller{TenantID: tenant, AccountID: owner, SessionID: session}

	t.Run("answer wins before cancel expiry", func(t *testing.T) {
		transport, broker := newGuardianInterleavingTransport(t, session, harnessext.NewMemoryDecisionStore())
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		transport.afterOpen = cancel
		var answerErr error
		transport.beforeExpire = func() {
			decisions, err := broker.List(context.Background(), tenant, session)
			if err != nil {
				answerErr = err
				return
			}
			for _, decision := range decisions {
				if decision.RequestID != request.ID {
					continue
				}
				_, _, answerErr = broker.Answer(context.Background(), harnessext.AnswerDecisionRequest{
					TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(decision.DecisionID),
					OptionID: AllowOption, Text: "answered before the cancel expiry",
					Deadline: request.Deadline, Actor: owner.String(), ActorKind: "account",
				})
				return
			}
			answerErr = errors.New("decision was not open for the cancel interleaving")
		}
		decision, err := transport.Decide(ctx, request)
		if answerErr != nil {
			t.Fatalf("answer before cancel expiry: %v", answerErr)
		}
		if err != nil || !decision.Allowed || decision.DecidedBy != owner.String() {
			t.Fatalf("Decide after winning cancel answer = %+v err=%v, want the answer", decision, err)
		}
		decisions, err := broker.List(context.Background(), tenant, session)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range decisions {
			if row.RequestID != request.ID {
				continue
			}
			if row.Status != harnessext.DecisionAnswered || row.Answer == nil || row.Answer.OptionID != AllowOption {
				t.Fatalf("durable row after winning cancel answer = %+v", row)
			}
			return
		}
		t.Fatal("winning cancel answer row not found")
	})

	t.Run("expire wins", func(t *testing.T) {
		transport, broker := newGuardianInterleavingTransport(t, session, harnessext.NewMemoryDecisionStore())
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		transport.afterOpen = cancel
		decision, err := transport.Decide(ctx, request)
		if err == nil || decision.Allowed || !errors.Is(err, context.Canceled) {
			t.Fatalf("Decide when cancel expiry wins = %+v err=%v, want a cancel denial", decision, err)
		}
		decisions, err := broker.List(context.Background(), tenant, session)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range decisions {
			if row.RequestID != request.ID {
				continue
			}
			if row.Status != harnessext.DecisionTimedOut || row.Answer != nil {
				t.Fatalf("durable row when cancel expiry wins = %+v", row)
			}
			if len(row.Events) < 2 || row.Events[len(row.Events)-1].Type != harnessext.DecisionEventTimedOut {
				t.Fatalf("events when cancel expiry wins = %+v", row.Events)
			}
			if _, err := transport.Answer(context.Background(), ownerCaller, request.ID, AllowOption, "late"); !errors.Is(err, ErrStale) {
				t.Fatalf("late answer after cancel expiry = %v, want ErrStale", err)
			}
			return
		}
		t.Fatal("cancelled row not found")
	})
}

// faultyDecisionStore injects the P2 failure modes: Expire cannot save a
// timed_out row, Expire cannot read an answered row, or an answered row loses
// its answer. It wraps the real memory store so the rest of the broker is real.
type faultyDecisionStore struct {
	*harnessext.MemoryDecisionStore
	failTimedOutSave bool
	failAnsweredGet  bool
	stripAnswered    bool
}

func (s *faultyDecisionStore) Save(ctx context.Context, row harnessext.DecisionRow) error {
	if s.failTimedOutSave && row.Status == harnessext.DecisionTimedOut {
		return errors.New("injected timed_out save failure")
	}
	return s.MemoryDecisionStore.Save(ctx, row)
}

func (s *faultyDecisionStore) Get(ctx context.Context, tenantID, sessionID, decisionID uuid.UUID) (harnessext.DecisionRow, error) {
	row, err := s.MemoryDecisionStore.Get(ctx, tenantID, sessionID, decisionID)
	if err != nil {
		return row, err
	}
	if s.failAnsweredGet && row.Status == harnessext.DecisionAnswered {
		return harnessext.DecisionRow{}, errors.New("injected answered read failure")
	}
	if s.stripAnswered && row.Status == harnessext.DecisionAnswered {
		row.Answer = nil
		row.AnsweredAt = nil
	}
	return row, nil
}

func (s *faultyDecisionStore) List(ctx context.Context, tenantID, sessionID uuid.UUID) ([]harnessext.DecisionRow, error) {
	rows, err := s.MemoryDecisionStore.List(ctx, tenantID, sessionID)
	if err != nil {
		return nil, err
	}
	if s.stripAnswered {
		for i := range rows {
			if rows[i].Status == harnessext.DecisionAnswered {
				rows[i].Answer = nil
				rows[i].AnsweredAt = nil
			}
		}
	}
	return rows, nil
}

// TestGuardianExpireFailureIsHandled covers the P2 paths: when Expire cannot
// settle the row the transport reads it back (an answered row still wins); an
// open/unreadable or answered-without-answer row fails closed as unavailable
// instead of returning a denial that contradicts the durable row.
func TestGuardianExpireFailureIsHandled(t *testing.T) {
	tenant, session, owner, child := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	request := guardianInterleavingRequest(tenant, owner, child)

	answerInHook := func(t *testing.T, broker *harnessext.DecisionBroker, after func()) func() {
		return func() {
			decisions, err := broker.List(context.Background(), tenant, session)
			if err != nil {
				t.Fatalf("list for hook: %v", err)
			}
			for _, decision := range decisions {
				if decision.RequestID != request.ID {
					continue
				}
				if _, _, err := broker.Answer(context.Background(), harnessext.AnswerDecisionRequest{
					TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(decision.DecisionID),
					OptionID: AllowOption, Text: "answer won the key",
					Deadline: request.Deadline, Actor: owner.String(), ActorKind: "account",
				}); err != nil {
					t.Fatalf("hook answer: %v", err)
				}
				if after != nil {
					after()
				}
				return
			}
			t.Fatal("decision was not open for the expire-failure test")
		}
	}

	t.Run("open row fails closed", func(t *testing.T) {
		faulty := &faultyDecisionStore{MemoryDecisionStore: harnessext.NewMemoryDecisionStore(), failTimedOutSave: true}
		transport, broker := newGuardianInterleavingTransport(t, session, faulty)
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
		defer cancel()
		decision, err := transport.Decide(ctx, request)
		if !errors.Is(err, sandbox.ErrGuardianUnavailable) || decision.Allowed {
			t.Fatalf("Decide with a failed expire = %+v err=%v, want guardian_unavailable", decision, err)
		}
		if errors.Is(err, sandbox.ErrGuardianTimeout) {
			t.Fatalf("failed expire was reported as a timeout: %v", err)
		}
		decisions, err := broker.List(context.Background(), tenant, session)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range decisions {
			if row.RequestID != request.ID {
				continue
			}
			if row.Status != harnessext.DecisionOpen {
				t.Fatalf("row after failed expire = %+v, want open (the injected failure)", row)
			}
			if _, err := transport.Answer(context.Background(), sandbox.Caller{TenantID: tenant, AccountID: owner, SessionID: session}, request.ID, AllowOption, "late"); !errors.Is(err, ErrStale) {
				t.Fatalf("late answer after failed expire = %v, want ErrStale", err)
			}
			return
		}
		t.Fatal("failed-expire row not found")
	})

	t.Run("answered row is read back", func(t *testing.T) {
		faulty := &faultyDecisionStore{MemoryDecisionStore: harnessext.NewMemoryDecisionStore(), failAnsweredGet: true}
		transport, broker := newGuardianInterleavingTransport(t, session, faulty)
		transport.beforeExpire = answerInHook(t, broker, func() { faulty.failAnsweredGet = true })
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
		defer cancel()
		decision, err := transport.Decide(ctx, request)
		if err != nil || !decision.Allowed || decision.DecidedBy != owner.String() {
			t.Fatalf("Decide after answered read-back = %+v err=%v, want the answer", decision, err)
		}
		decisions, err := broker.List(context.Background(), tenant, session)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range decisions {
			if row.RequestID != request.ID {
				continue
			}
			if row.Status != harnessext.DecisionAnswered || row.Answer == nil || row.Answer.OptionID != AllowOption {
				t.Fatalf("row after answered read-back = %+v", row)
			}
			return
		}
		t.Fatal("answered read-back row not found")
	})

	t.Run("answered without an answer fails closed", func(t *testing.T) {
		faulty := &faultyDecisionStore{MemoryDecisionStore: harnessext.NewMemoryDecisionStore(), stripAnswered: true}
		transport, broker := newGuardianInterleavingTransport(t, session, faulty)
		transport.beforeExpire = answerInHook(t, broker, nil)
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
		defer cancel()
		decision, err := transport.Decide(ctx, request)
		if !errors.Is(err, sandbox.ErrGuardianUnavailable) || decision.Allowed {
			t.Fatalf("Decide with an answered row without an answer = %+v err=%v, want guardian_unavailable", decision, err)
		}
		if errors.Is(err, sandbox.ErrGuardianTimeout) {
			t.Fatalf("an answered row without an answer was reported as a timeout: %v", err)
		}
		decisions, err := broker.List(context.Background(), tenant, session)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range decisions {
			if row.RequestID != request.ID {
				continue
			}
			if row.Status != harnessext.DecisionAnswered {
				t.Fatalf("row after answered-without-answer = %+v", row)
			}
			return
		}
		t.Fatal("answered-without-answer row not found")
	})
}

// TestGuardianAnswerInTheOpenWindowIsAccepted pins the sandboxguardian half of
// the pre-registration fix: the durable decision row is visible to any answerer
// as soon as decisions.Open returns, so the pending entry must already be
// findable at that point. afterOpenReturned runs exactly in the window between
// Open returning and the rest of Decide; before the fix remember had not run
// yet and both AuthorizeGuardianAnswer and Answer were refused with
// ErrRequestNotFound. The Authorize check runs before Answer so it observes the
// pre-settle pending entry.
func TestGuardianAnswerInTheOpenWindowIsAccepted(t *testing.T) {
	tenant, session, owner, child := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	request := guardianInterleavingRequest(tenant, owner, child)
	request.ID = "sandbox-req-open-window"
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store:  harnessext.NewMemoryDecisionStore(),
		Logger: testLogger(),
	})
	t.Cleanup(broker.Close)
	transport := New(Options{Sessions: fixedSessionResolver{sessionID: session}, Logger: testLogger()})
	transport.Bind(broker, nil, testLogger())
	parentCaller := sandbox.Caller{TenantID: tenant, AccountID: owner, SessionID: session}
	var answerErr, authErr error
	var answered sandbox.GuardianDecision
	var authorizedDeadline time.Time
	transport.afterOpenReturned = func() {
		decisionID := harnessext.DecisionIDFor(tenant, session, request.ID)
		authorizedDeadline, authErr = transport.AuthorizeGuardianAnswer(
			context.Background(), tenant, session, decisionID, parentCaller)
		answered, answerErr = transport.Answer(context.Background(), parentCaller, request.ID, AllowOption, "window")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	outcome, err := transport.Decide(ctx, request)
	if authErr != nil {
		t.Fatalf("authorize in the open window: %v", authErr)
	}
	if authorizedDeadline.IsZero() {
		t.Fatal("authorize in the open window returned no deadline")
	}
	if answerErr != nil {
		t.Fatalf("answer in the open window: %v", answerErr)
	}
	if err != nil || !outcome.Allowed || !answered.Allowed {
		t.Fatalf("decide = %+v err=%v answered = %+v, want allow", outcome, err, answered)
	}
}

// TestGuardianAnswerBeforeDurableRowIsRequestNotFound pins the ErrDecisionNotFound
// mapping in Answer: the pending entry is registered before decisions.Open, so
// an answer that races ahead of the durable write finds the entry, reaches the
// broker, and must receive ErrRequestNotFound (not an "answer guardian
// decision" internal error). beforeOpen runs inside that window.
func TestGuardianAnswerBeforeDurableRowIsRequestNotFound(t *testing.T) {
	tenant, session, owner, child := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	request := guardianInterleavingRequest(tenant, owner, child)
	request.ID = "sandbox-req-before-open"
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store:  harnessext.NewMemoryDecisionStore(),
		Logger: testLogger(),
	})
	t.Cleanup(broker.Close)
	transport := New(Options{Sessions: fixedSessionResolver{sessionID: session}, Logger: testLogger()})
	transport.Bind(broker, nil, testLogger())
	parentCaller := sandbox.Caller{TenantID: tenant, AccountID: owner, SessionID: session}
	var answerErr error
	var answered sandbox.GuardianDecision
	transport.beforeOpen = func() {
		answered, answerErr = transport.Answer(context.Background(), parentCaller, request.ID, AllowOption, "too early")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	_, _ = transport.Decide(ctx, request)
	if !errors.Is(answerErr, ErrRequestNotFound) {
		t.Fatalf("answer before the durable row = %v, want ErrRequestNotFound", answerErr)
	}
	if answered.Allowed {
		t.Fatalf("an answer before the durable row was allowed: %+v", answered)
	}
}

// TestGuardianOpenFailureDropsPreregisteredPending pins that a failed durable
// open does not leave the pre-registered pending entry behind. A request id
// already opened with a different prompt fails Open with a conflict; the
// pending entry must not be answerable afterwards.
func TestGuardianOpenFailureDropsPreregisteredPending(t *testing.T) {
	tenant, session, owner, child := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	request := guardianInterleavingRequest(tenant, owner, child)
	request.ID = "sandbox-req-open-conflict"
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store:  harnessext.NewMemoryDecisionStore(),
		Logger: testLogger(),
	})
	t.Cleanup(broker.Close)
	transport := New(Options{Sessions: fixedSessionResolver{sessionID: session}, Logger: testLogger()})
	transport.Bind(broker, nil, testLogger())
	ctx := context.Background()
	// Open the same request id with a different prompt so Decide's Open conflicts.
	if _, _, err := broker.Open(ctx, harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: request.ID,
		Kind: GuardianKind, Prompt: "a different question",
		Options:       []harnessext.DecisionOption{{ID: AllowOption, Label: "Allow"}, {ID: DenyOption, Label: "Deny"}},
		AllowFreeText: true,
	}); err != nil {
		t.Fatalf("open conflicting decision: %v", err)
	}
	if _, err := transport.Decide(ctx, request); err == nil {
		t.Fatal("conflicting open succeeded")
	}
	if pending := transport.lookup(request.ID); pending != nil {
		t.Fatalf("failed open left a pending entry: %+v", pending)
	}
	if _, err := transport.Answer(ctx, sandbox.Caller{TenantID: tenant, AccountID: owner, SessionID: session},
		request.ID, DenyOption, ""); !errors.Is(err, ErrRequestNotFound) {
		t.Fatalf("answer after failed open = %v, want ErrRequestNotFound", err)
	}
}

// TestGuardianAccessModeAutoAllowsNonDestructiveFileRead pins the session
// access mode contract (change keel-composer-model-context-access, #745): an
// `auto` parent session auto-allows a sandbox guardian file read without a
// human decision, and writes the auto-allow to the approval provenance.
func TestGuardianAccessModeAutoAllowsNonDestructiveFileRead(t *testing.T) {
	f := newGuardianFixture(t, openSQLiteStore(t), 5000)
	ctx := context.Background()
	if _, _, err := f.store.SetSessionAccessMode(ctx, f.tenant, f.parent, store.AccessModeAuto); err != nil {
		t.Fatalf("set parent auto: %v", err)
	}
	outcome, err := f.transport.Decide(ctx, sandbox.GuardianRequest{
		ID: "auto-read-1", TenantID: f.tenant, SandboxID: uuid.New(), SandboxName: "guarded",
		Owner: sandbox.Owner{TenantID: f.tenant, AccountID: f.account},
		Kind:  "file", Subject: "/host/x.txt", Resolved: "/host/x.txt", Rule: "/host/x.txt", Action: "read",
		CallerSessionID: f.child, Deadline: time.Now().Add(5 * time.Second),
	})
	if err != nil || !outcome.Allowed {
		t.Fatalf("auto-mode file read = %+v err=%v, want allow", outcome, err)
	}
	if outcome.DecidedBy != "session:access_mode:auto" {
		t.Fatalf("decidedBy = %q, want session:access_mode:auto", outcome.DecidedBy)
	}
	decisions, err := f.broker.List(ctx, f.tenant, f.parent)
	if err != nil {
		t.Fatalf("list decisions: %v", err)
	}
	if len(decisions) != 0 {
		t.Fatalf("auto-mode file read opened %d decision row(s), want 0", len(decisions))
	}
	records, err := f.approvals.List(ctx, f.tenant, f.parent)
	if err != nil {
		t.Fatalf("list provenance: %v", err)
	}
	found := false
	for _, record := range records {
		if record.Actor == "access_mode" && record.Channel == approval.ChannelMode && record.Context["accessMode"] == store.AccessModeAuto {
			found = true
		}
	}
	if !found {
		t.Fatalf("access-mode auto-allow provenance missing: %+v", records)
	}
}

// TestGuardianAccessModeAutoStillAsksForWrite pins that `auto` does not
// auto-allow a destructive file write/remove/rename: a human decision opens.
func TestGuardianAccessModeAutoStillAsksForWrite(t *testing.T) {
	f := newGuardianFixture(t, openSQLiteStore(t), 5000)
	ctx := context.Background()
	if _, _, err := f.store.SetSessionAccessMode(ctx, f.tenant, f.parent, store.AccessModeAuto); err != nil {
		t.Fatalf("set parent auto: %v", err)
	}
	request := sandbox.GuardianRequest{
		ID: "auto-write-1", TenantID: f.tenant, SandboxID: uuid.New(), SandboxName: "guarded",
		Owner: sandbox.Owner{TenantID: f.tenant, AccountID: f.account},
		Kind:  "file", Subject: "/host/x.txt", Resolved: "/host/x.txt", Rule: "/host/x.txt", Action: "write",
		CallerSessionID: f.child, Deadline: time.Now().Add(5 * time.Second),
	}
	done := make(chan sandbox.GuardianDecision, 1)
	go func() {
		outcome, _ := f.transport.Decide(ctx, request)
		done <- outcome
	}()
	decision := f.waitOpenDecision(t, ctx)
	if decision.Kind != GuardianKind {
		t.Fatalf("decision kind = %q, want %q", decision.Kind, GuardianKind)
	}
	if _, err := f.transport.Answer(ctx, f.parentUser, decision.RequestID, DenyOption, "no"); err != nil {
		t.Fatalf("deny answer: %v", err)
	}
	if outcome := <-done; outcome.Allowed {
		t.Fatal("auto-mode write was allowed without a human decision")
	}
}

// TestGuardianAccessModeFullDenyRuleWins pins deny-before-guardian in `full`
// mode (change keel-composer-model-context-access, #745): a deny command rule
// still refuses the command at evaluation, so the transport is never consulted
// and no auto-allow provenance row is written.
func TestGuardianAccessModeFullDenyRuleWins(t *testing.T) {
	f := newGuardianFixture(t, openSQLiteStore(t), 5000)
	ctx := context.Background()
	if _, _, err := f.store.SetSessionAccessMode(ctx, f.tenant, f.parent, store.AccessModeFull); err != nil {
		t.Fatalf("set parent full: %v", err)
	}
	// The transport's own Decide would allow a `full` mode command; a deny rule
	// evaluated by the sandbox policy must refuse before the transport is asked.
	outcome, err := f.transport.Decide(ctx, sandbox.GuardianRequest{
		ID: "full-deny-probe", TenantID: f.tenant, SandboxID: uuid.New(), SandboxName: "guarded",
		Owner: sandbox.Owner{TenantID: f.tenant, AccountID: f.account},
		Kind:  "command", Subject: "rm", Resolved: "rm", Rule: "rm",
		CallerSessionID: f.child, Deadline: time.Now().Add(5 * time.Second),
	})
	if err != nil || !outcome.Allowed || outcome.DecidedBy != "session:access_mode:full" {
		t.Fatalf("full-mode transport probe = %+v err=%v, want allow by mode (premise)", outcome, err)
	}
	// A second sandbox whose command policy explicitly denies `cat`: the deny
	// rule must refuse the command before the guardian transport is consulted,
	// even though the session's mode is `full`.
	denyDef := sandbox.Definition{
		Name: "deny-full",
		Kind: sandbox.KindHost,
		Owner: sandbox.Owner{
			TenantID: f.tenant, AccountID: f.account,
		},
		Mounts: []sandbox.Mount{{Point: "/host", HostPath: f.root, ReadOnly: true}},
		Commands: sandbox.CommandPolicy{
			Default: sandbox.ModeDeny,
			Rules:   []sandbox.CommandRule{{Mode: sandbox.ModeAllow, Name: "ls"}, {Mode: sandbox.ModeDeny, Name: "cat"}},
		},
		GuardianTimeoutMS: 5000,
	}
	denySandbox, err := f.service.Create(ctx, f.caller, denyDef)
	if err != nil {
		t.Fatalf("create deny sandbox: %v", err)
	}
	runOut := make(chan runOutcome, 1)
	go func() {
		result, runErr := f.service.Run(ctx, f.caller, denySandbox.Name, sandbox.RunRequest{Command: "cat /host/x.txt"})
		runOut <- runOutcome{result: result, err: runErr}
	}()
	denied := awaitRun(t, runOut)
	if denied.err == nil {
		t.Fatalf("full-mode deny-rule run succeeded: %+v", denied.result)
	}
	if !hasDenial(denied.result, sandbox.DenialCommandRule) && !hasDenial(denied.result, sandbox.DenialCommandNotInView) {
		t.Fatalf("full-mode deny-rule denials = %+v, want command_rule_denied/command_not_in_view", denied.result.Denials)
	}
	if strings.Contains(denied.result.Stdout, "GUARDED-CONTENT") {
		t.Fatalf("full-mode deny-rule leaked content: %q", denied.result.Stdout)
	}
	// Only the probe's row exists; the refused run added no auto-allow row.
	records, err := f.approvals.List(ctx, f.tenant, f.parent)
	if err != nil {
		t.Fatalf("list provenance: %v", err)
	}
	for _, record := range records {
		if record.Context["requestId"] == "full-deny-probe" {
			continue
		}
		if record.Actor == "access_mode" {
			t.Fatalf("full-mode deny-rule run wrote an auto-allow row: %+v", record)
		}
	}
}

// TestGuardianAccessModeFullAllowsCommand pins that a `full` parent session
// auto-allows a guardian command without opening a decision row.
func TestGuardianAccessModeFullAllowsCommand(t *testing.T) {
	f := newGuardianFixture(t, openSQLiteStore(t), 5000)
	ctx := context.Background()
	if _, _, err := f.store.SetSessionAccessMode(ctx, f.tenant, f.parent, store.AccessModeFull); err != nil {
		t.Fatalf("set parent full: %v", err)
	}
	outcome, err := f.transport.Decide(ctx, sandbox.GuardianRequest{
		ID: "full-cmd-1", TenantID: f.tenant, SandboxID: uuid.New(), SandboxName: "guarded",
		Owner: sandbox.Owner{TenantID: f.tenant, AccountID: f.account},
		Kind:  "command", Subject: "cat", Resolved: "cat", Rule: "cat",
		CallerSessionID: f.child, Deadline: time.Now().Add(5 * time.Second),
	})
	if err != nil || !outcome.Allowed || outcome.DecidedBy != "session:access_mode:full" {
		t.Fatalf("full-mode command = %+v err=%v, want allow by access mode", outcome, err)
	}
	decisions, err := f.broker.List(ctx, f.tenant, f.parent)
	if err != nil || len(decisions) != 0 {
		t.Fatalf("full-mode command decisions = %d/%v, want 0", len(decisions), err)
	}
	records, err := f.approvals.List(ctx, f.tenant, f.parent)
	if err != nil || len(records) != 1 {
		t.Fatalf("full-mode command provenance = %d/%v, want 1", len(records), err)
	}
	if records[0].Status != approval.StatusAnswered || records[0].OptionID != AllowOption || records[0].Channel != approval.ChannelMode {
		t.Fatalf("full-mode provenance is not a completed allow: %+v", records[0])
	}
}

// TestGuardianAccessModeFullFailsClosedWithoutProvenance pins P1-2: with the
// approval provenance service unwired, a full-mode auto-allow is refused
// (guardian_unavailable) rather than allowed without its durable audit row.
func TestGuardianAccessModeFullFailsClosedWithoutProvenance(t *testing.T) {
	f := newGuardianFixture(t, openSQLiteStore(t), 5000)
	ctx := context.Background()
	if _, _, err := f.store.SetSessionAccessMode(ctx, f.tenant, f.parent, store.AccessModeFull); err != nil {
		t.Fatalf("set parent full: %v", err)
	}
	f.transport.Bind(f.broker, nil, testLogger())
	run := f.run(t, ctx, "cat /host/x.txt")
	outcome := awaitRun(t, run)
	if outcome.err == nil || !hasDenial(outcome.result, sandbox.DenialGuardianUnavailable) {
		t.Fatalf("full-mode without provenance run = %+v err=%v, want guardian_unavailable", outcome.result, outcome.err)
	}
	if strings.Contains(outcome.result.Stdout, "GUARDED-CONTENT") {
		t.Fatalf("full-mode without provenance leaked content: %q", outcome.result.Stdout)
	}
	if records, err := f.approvals.List(ctx, f.tenant, f.parent); err != nil || len(records) != 0 {
		t.Fatalf("full-mode without provenance rows = %d/%v, want 0", len(records), err)
	}
}
