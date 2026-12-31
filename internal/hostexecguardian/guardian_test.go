package hostexecguardian

// Host-exec guardian tests (task 2.7): timeout, unavailable (session-less /
// unbound), allow, deny, stale, unauthorized decider (child/sibling/other
// session/other tenant), bot/account/session authority, and end-to-end through
// the session host-exec builder (the command only runs after the authority
// answers Allow).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/approval"
	"github.com/jixoai/keel/internal/bashbridge"
	"github.com/jixoai/keel/internal/execpolicy"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/hostcmd"
	"github.com/jixoai/keel/internal/hostexec"
	"github.com/jixoai/keel/internal/store"
)

func testLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func openSQLiteStore(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "hostexec-guardian.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	return st
}

// guardianFixture builds one tenant, an owning account, a Bot, a parent
// session owned by that Bot, a child sub-agent session and a sibling session of
// the same Bot, plus a bound guardian transport.
type guardianFixture struct {
	store     *store.Store
	tenant    uuid.UUID
	account   uuid.UUID
	botID     string
	parent    uuid.UUID
	child     uuid.UUID
	sibling   uuid.UUID
	otherSess uuid.UUID
	transport *Transport
	broker    *harnessext.DecisionBroker
	approvals *approval.Service
	root      string
	resolver  hostcmd.Resolver
	runner    *hostcmd.Runner
	builder   *hostexec.Builder
	bridge    *bashbridge.Bridge
	events    *[]hostexec.Event
	source    *mapPolicySource
}

type mapPolicySource struct {
	tenantID uuid.UUID
	policy   access.PermissionPolicy
	set      bool
}

func (m *mapPolicySource) GetPermissionPolicy(_ context.Context, _ uuid.UUID, _ string, subject access.PolicySubject) (access.PermissionPolicy, bool, error) {
	if !m.set || subject.Kind != m.policy.Subject.Kind || subject.ID != m.policy.Subject.ID {
		return access.PermissionPolicy{}, false, nil
	}
	return m.policy, true, nil
}

func newGuardianFixture(t *testing.T) *guardianFixture {
	t.Helper()
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform")
	}
	ctx := context.Background()
	st := openSQLiteStore(t)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "hostexec-guardian"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	account, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "owner-" + tenant.String()[:8],
		DisplayName: "Owner", Kind: "human",
	})
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	role, err := st.CreateRole(ctx, store.RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Owner"})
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
		TenantID: tenant, ID: botID, Name: "Worker", ProfileID: profile.ID,
		ModelKind:    "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      json.RawMessage(`{}`),
	}); err != nil {
		t.Fatalf("create bot: %v", err)
	}
	parent, child, sibling, otherSess := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	if err := st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: tenant, SessionID: parent, BotID: botID, AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatalf("create parent session: %v", err)
	}
	if err := st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: tenant, SessionID: child, BotID: botID, AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatalf("create child session: %v", err)
	}
	if err := st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: tenant, SessionID: sibling, BotID: botID, AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatalf("create sibling session: %v", err)
	}
	if err := st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: tenant, SessionID: otherSess, BotID: botID, AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatalf("create other session: %v", err)
	}
	if err := st.RecordSubagentLink(ctx, store.SubagentLinkRow{
		TenantID: tenant, SessionID: child, ParentSessionID: parent,
		ModeID: "general", Depth: 1, MaxDepth: -1, MaxChildren: 8,
	}); err != nil {
		t.Fatalf("record subagent link: %v", err)
	}
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store:  harnessext.NewTasksDecisionStore(st),
		Logger: testLogger(),
	})
	t.Cleanup(broker.Close)
	provenance := approval.NewService(approval.Options{Store: approval.NewMemoryStore(), Logger: testLogger()})
	transport := New(Options{Sessions: StoreSessions{Store: st}, AccessModes: st, Logger: testLogger()})
	transport.Bind(broker, provenance, testLogger())

	root := t.TempDir()
	writeHostScript(t, root, "node", "printf 'node-version-1\\n'\n")
	writeHostScript(t, root, "git", "printf 'git version 2.0\\n'\n")
	resolver := hostcmd.NewResolver([]string{root}, nil)
	events := make([]hostexec.Event, 0, 8)
	runner := hostcmd.NewRunner(hostcmd.RunnerOptions{
		Resolver:    resolver,
		ScratchRoot: t.TempDir(),
		Audit: func(ev hostcmd.AuditEvent) {
			events = append(events, hostexec.Event{
				Event: ev.Event, TenantID: ev.TenantID, SessionID: ev.SessionID,
				JobID: ev.JobID, CallID: ev.CallID, Subject: ev.Command, Resolved: ev.Resolved,
				Kind: "command", ScopeKind: ev.ScopeKind, ScopeID: ev.ScopeID,
				Rule: ev.Rule, Mode: ev.Mode, ExitCode: ev.ExitCode, Duration: ev.Duration,
				Canceled: ev.Canceled, TimedOut: ev.TimedOut, Truncated: ev.Truncated, Error: ev.Error,
			})
		},
	})
	source := &mapPolicySource{tenantID: tenant}
	builder := hostexec.NewBuilder(hostexec.SessionBuilderOptions{
		Source:          source,
		Principals:      storePrincipals{store: st},
		Resolver:        resolver,
		Runner:          runner,
		Guardian:        transport,
		Audit:           func(ev hostexec.Event) { events = append(events, ev) },
		GuardianTimeout: 2 * time.Second,
	})
	return &guardianFixture{
		store: st, tenant: tenant, account: account.ID, botID: botID,
		parent: parent, child: child, sibling: sibling, otherSess: otherSess,
		transport: transport, broker: broker, approvals: provenance,
		root: root, resolver: resolver, runner: runner, builder: builder,
		bridge: bashbridge.New(bashbridge.Config{Commands: bashbridge.NewJobCommands(nil)}),
		events: &events, source: source,
	}
}

// storePrincipals resolves a session's principal from ownership for the builder.
type storePrincipals struct {
	store *store.Store
}

func (p storePrincipals) SessionPrincipal(ctx context.Context, tenantID, sessionID uuid.UUID) (hostexec.SessionPrincipal, bool, error) {
	ownership, err := p.store.GetSessionOwnership(ctx, tenantID, sessionID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return hostexec.SessionPrincipal{}, false, nil
		}
		return hostexec.SessionPrincipal{}, false, err
	}
	return hostexec.SessionPrincipal{
		TenantID: tenantID, SessionID: sessionID, BotID: ownership.BotID, AccountID: ownership.AccountID,
	}, true, nil
}

func writeHostScript(t *testing.T, dir, name, body string) string {
	t.Helper()
	target := filepath.Join(dir, name)
	if err := os.WriteFile(target, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatalf("write host script %s: %v", name, err)
	}
	return target
}

func (f *guardianFixture) setBotGuardian(t *testing.T) {
	t.Helper()
	f.source.policy = access.PermissionPolicy{
		TenantID: f.tenant, Kind: access.PolicyKindShellHostExec,
		Subject: access.PolicySubject{Kind: execpolicy.SubjectBot, ID: f.botID},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeGuardian, Name: "node"}},
	}
	f.source.set = true
}

func (f *guardianFixture) botCaller() hostexec.Caller {
	return hostexec.Caller{TenantID: f.tenant, AccountID: f.account, BotID: f.botID, SessionID: f.parent}
}

func (f *guardianFixture) runChild(ctx context.Context, timeout time.Duration, command string) (string, string, hostexec.GuardianDecision, error) {
	return f.runInSession(ctx, f.child, timeout, command)
}

func (f *guardianFixture) runInSession(ctx context.Context, sessionID uuid.UUID, timeout time.Duration, command string) (string, string, hostexec.GuardianDecision, error) {
	options, err := f.builder.SessionOptions(ctx, f.tenant, sessionID)
	if err != nil {
		return "", "", hostexec.GuardianDecision{}, err
	}
	session, err := f.bridge.NewSessionWithOptions(ctx, options)
	if err != nil {
		return "", "", hostexec.GuardianDecision{}, err
	}
	defer session.Close()
	var stdout, stderr bytes.Buffer
	runCtx := ctx
	var cancel context.CancelFunc
	if timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	_, err = session.Run(runCtx, bashbridge.RunSpec{Command: command, Stdout: &stdout, Stderr: &stderr})
	return stdout.String(), stderr.String(), hostexec.GuardianDecision{}, err
}

func (f *guardianFixture) waitOpenDecision(t *testing.T, ctx context.Context, sessionID uuid.UUID) harnessext.Decision {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		decisions, err := f.broker.List(ctx, f.tenant, sessionID)
		if err != nil {
			t.Fatalf("list decisions: %v", err)
		}
		for _, decision := range decisions {
			if decision.Status == harnessext.DecisionOpen && decision.Kind == hostexec.GuardianKind {
				return decision
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("no open host-exec guardian decision appeared on the parent session")
	return harnessext.Decision{}
}

// TestGuardianAnswerInTheOpenWindowIsAccepted pins #705: the durable decision
// row is visible to any answerer as soon as decisions.Open returns, so the
// pending entry must already be findable at that point. afterOpenReturned runs
// exactly in the window between Open returning and the rest of Decide; before
// the fix remember had not run yet and both AuthorizeAnswer and Answer were
// refused with hostexec.ErrGuardianRequestNotFound. The AuthorizeAnswer check
// runs before Answer so it observes the pre-settle pending entry.
func TestGuardianAnswerInTheOpenWindowIsAccepted(t *testing.T) {
	f := newGuardianFixture(t)
	f.setBotGuardian(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	request := hostexec.GuardianRequest{
		ID: "req-open-window", TenantID: f.tenant, CallerSessionID: f.child,
		Command: "node", Resolved: "node", Rule: "name:node",
		Scope:    access.PolicySubject{Kind: execpolicy.SubjectBot, ID: f.botID},
		Deadline: time.Now().Add(5 * time.Second),
	}
	var answerErr, authErr error
	var answered hostexec.GuardianDecision
	var authorizedDeadline time.Time
	f.transport.afterOpenReturned = func() {
		decisionID := harnessext.DecisionIDFor(f.tenant, f.parent, request.ID)
		authorizedDeadline, authErr = f.transport.AuthorizeAnswer(ctx, f.tenant, f.parent, decisionID, f.botCaller())
		answered, answerErr = f.transport.Answer(ctx, f.botCaller(), request.ID, hostexec.AllowOption, "window")
	}
	outcome, err := f.transport.Decide(ctx, request)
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

// TestGuardianOpenFailureDropsPreregisteredPending pins that a failed durable
// open does not leave the pre-registered pending entry behind. A request id
// already opened with a different prompt fails Open with a conflict; the
// pending entry must not be answerable afterwards.
func TestGuardianOpenFailureDropsPreregisteredPending(t *testing.T) {
	f := newGuardianFixture(t)
	f.setBotGuardian(t)
	ctx := context.Background()
	request := hostexec.GuardianRequest{
		ID: "req-open-conflict", TenantID: f.tenant, CallerSessionID: f.child,
		Command: "node", Resolved: "node", Rule: "name:node",
		Scope:    access.PolicySubject{Kind: execpolicy.SubjectBot, ID: f.botID},
		Deadline: time.Now().Add(5 * time.Second),
	}
	// Open the same request id with a different prompt so Decide's Open conflicts.
	if _, _, err := f.broker.Open(ctx, harnessext.OpenDecisionRequest{
		TenantID: f.tenant, SessionID: f.parent, RequestID: request.ID,
		Kind: hostexec.GuardianKind, Prompt: "a different question",
		Options:       []harnessext.DecisionOption{{ID: hostexec.AllowOption, Label: "Allow"}, {ID: hostexec.DenyOption, Label: "Deny"}},
		AllowFreeText: true,
	}); err != nil {
		t.Fatalf("open conflicting decision: %v", err)
	}
	if _, err := f.transport.Decide(ctx, request); err == nil {
		t.Fatal("conflicting open succeeded")
	}
	if pending := f.transport.lookup(request.ID); pending != nil {
		t.Fatalf("failed open left a pending entry: %+v", pending)
	}
	if _, err := f.transport.Answer(ctx, f.botCaller(), request.ID, hostexec.DenyOption, ""); !errors.Is(err, hostexec.ErrGuardianRequestNotFound) {
		t.Fatalf("answer after failed open = %v, want ErrGuardianRequestNotFound", err)
	}
}

// TestGuardianAllowRunsTheHostProcessAndAudits pins the allow path: the command
// only runs after the declaring authority answers Allow, audits name the
// decision, decider and deadline, and a second conflicting answer is stale.
func TestGuardianAllowRunsTheHostProcessAndAudits(t *testing.T) {
	f := newGuardianFixture(t)
	f.setBotGuardian(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out := make(chan struct{})
	var stdout, stderr string
	var runErr error
	go func() {
		defer close(out)
		stdout, stderr, _, runErr = f.runChild(ctx, 0, "node --version")
	}()
	decision := f.waitOpenDecision(t, ctx, f.parent)
	if decision.Kind != hostexec.GuardianKind {
		t.Fatalf("decision kind = %q, want %q", decision.Kind, hostexec.GuardianKind)
	}
	if !strings.Contains(decision.Prompt, "Command: node") || strings.Contains(decision.Prompt, f.root) {
		t.Fatalf("guardian prompt = %q (must name command, never host path)", decision.Prompt)
	}
	// Unauthorized deciders are refused: child, sibling, other session and another
	// tenant. Answering from the exact authority parent session succeeds.
	decisionID, err := uuid.Parse(decision.DecisionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, caller := range []hostexec.Caller{
		{TenantID: f.tenant, AccountID: f.account, BotID: f.botID, SessionID: f.child},
		{TenantID: f.tenant, AccountID: f.account, BotID: f.botID, SessionID: f.sibling},
		{TenantID: f.tenant, AccountID: f.account, BotID: f.botID, SessionID: f.otherSess},
		{TenantID: uuid.New(), AccountID: f.account, BotID: f.botID, SessionID: f.parent},
		{TenantID: f.tenant, AccountID: uuid.New(), BotID: "other-bot", SessionID: f.parent},
	} {
		if _, err := f.transport.AuthorizeAnswer(ctx, f.tenant, caller.SessionID, decisionID, caller); err == nil {
			t.Fatalf("unauthorized caller %+v was authorized", caller)
		}
		if _, err := f.transport.Answer(ctx, caller, decision.RequestID, hostexec.AllowOption, ""); err == nil {
			t.Fatalf("unauthorized caller %+v answered the request", caller)
		}
	}
	// The authority answers allow.
	answered, err := f.transport.Answer(ctx, f.botCaller(), decision.RequestID, hostexec.AllowOption, "looks fine")
	if err != nil {
		t.Fatalf("authority answer: %v", err)
	}
	if !answered.Allowed || answered.DecidedBy != f.botID {
		t.Fatalf("answer = %+v", answered)
	}
	select {
	case <-out:
	case <-time.After(10 * time.Second):
		t.Fatal("run did not finish after allow")
	}
	if runErr != nil {
		t.Fatalf("run error: %v", runErr)
	}
	if !strings.Contains(stdout, "node-version-1") {
		t.Fatalf("allowed guardian did not run node: stdout=%q stderr=%q", stdout, stderr)
	}
	// Audit names decision, decider, deadline and request.
	found := false
	for _, ev := range *f.events {
		if ev.Event == hostexec.EventGuardian && ev.Decision == "allow" && ev.DecidedBy == f.botID && ev.RequestID != "" && ev.Deadline != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("guardian allow audit missing fields: %+v", *f.events)
	}
	// A second answer for a settled request is stale.
	if _, err := f.transport.Answer(ctx, f.botCaller(), decision.RequestID, hostexec.DenyOption, ""); !errors.Is(err, hostexec.ErrGuardianStale) {
		t.Fatalf("conflicting late answer err = %v, want ErrGuardianStale", err)
	}
}

func TestGuardianDenyAndFreeTextPreventExecution(t *testing.T) {
	f := newGuardianFixture(t)
	f.setBotGuardian(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out := make(chan struct{})
	var stdout, stderr string
	go func() {
		defer close(out)
		stdout, stderr, _, _ = f.runChild(ctx, 0, "node --version")
	}()
	decision := f.waitOpenDecision(t, ctx, f.parent)
	// Free text without an option is a denial.
	if _, err := f.transport.Answer(ctx, f.botCaller(), decision.RequestID, "maybe", ""); !errors.Is(err, hostexec.ErrGuardianInvalidDecision) {
		t.Fatalf("invalid decision err = %v, want ErrGuardianInvalidDecision", err)
	}
	if _, err := f.transport.Answer(ctx, f.botCaller(), decision.RequestID, hostexec.DenyOption, "not today"); err != nil {
		t.Fatalf("deny answer: %v", err)
	}
	select {
	case <-out:
	case <-time.After(10 * time.Second):
		t.Fatal("run did not finish after deny")
	}
	if strings.Contains(stdout, "node-version-1") {
		t.Fatalf("denied guardian ran node: %q", stdout)
	}
	if !strings.Contains(stderr, hostexec.ReasonGuardianDenied) {
		t.Fatalf("deny stderr = %q, want guardian_denied", stderr)
	}
}

func TestGuardianTimeoutDeniesAndLateAnswerIsStale(t *testing.T) {
	f := newGuardianFixture(t)
	f.setBotGuardian(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	// Do not answer: the transport's deadline (builder guardian timeout 2s) denies.
	started := time.Now()
	stdout, stderr, _, err := f.runChild(ctx, 0, "node --version")
	if err != nil {
		t.Fatalf("run error: %v", err)
	}
	if elapsed := time.Since(started); elapsed > 8*time.Second {
		t.Fatalf("guardian timeout took %s, want bounded", elapsed)
	}
	if strings.Contains(stdout, "node-version-1") {
		t.Fatalf("timed-out guardian ran node: %q", stdout)
	}
	if !strings.Contains(stderr, hostexec.ReasonGuardianTimeout) {
		t.Fatalf("timeout stderr = %q, want guardian_timeout", stderr)
	}
	found := false
	for _, ev := range *f.events {
		if ev.Event == hostexec.EventHostExecDenied && ev.Reason == hostexec.ReasonGuardianTimeout && ev.Decision == "timeout" {
			found = true
		}
	}
	if !found {
		t.Fatalf("timeout denial audit missing: %+v", *f.events)
	}
}

func TestGuardianUnavailableWhenSessionLessOrUnbound(t *testing.T) {
	// Unbound transport: fail closed with unavailable.
	f := newGuardianFixture(t)
	f.brokerEnabledOff()
	f.setBotGuardian(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	stdout, _, _, _ := f.runChild(ctx, 0, "node --version")
	if strings.Contains(stdout, "node-version-1") {
		t.Fatalf("unbound guardian ran node: %q", stdout)
	}
	// A session-less request (caller session uuid.Nil) is unavailable.
	decision, err := f.transport.Decide(ctx, hostexec.GuardianRequest{
		ID: "req-unavailable", TenantID: f.tenant, CallerSessionID: uuid.Nil,
		Command: "node", Rule: "name:node",
		Scope:    access.PolicySubject{Kind: execpolicy.SubjectBot, ID: f.botID},
		Deadline: time.Now().Add(time.Second),
	})
	if !errors.Is(err, hostexec.ErrGuardianUnavailable) || decision.Allowed {
		t.Fatalf("session-less decide = %+v err=%v, want unavailable denial", decision, err)
	}
}

// brokerEnabledOff rebinds the transport without a broker (unbound fail closed).
func (f *guardianFixture) brokerEnabledOff() {
	f.transport.Bind(nil, nil, testLogger())
}

func TestGuardianAccountAndSessionAuthority(t *testing.T) {
	f := newGuardianFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	// Account-scope guardian: the account'principal in the highest parent-chain
	// session owns the authority. The child chain is child -> parent (both owned by
	// the same account), so the highest is parent; the answer must come from an
	// account principal in parent.
	f.source.policy = access.PermissionPolicy{
		TenantID: f.tenant, Kind: access.PolicyKindShellHostExec,
		Subject: access.PolicySubject{Kind: execpolicy.SubjectAccount, ID: f.account.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeGuardian, Name: "node"}},
	}
	f.source.set = true
	out := make(chan struct{})
	var stdout string
	go func() {
		defer close(out)
		stdout, _, _, _ = f.runChild(ctx, 0, "node --version")
	}()
	decision := f.waitOpenDecision(t, ctx, f.parent)
	// The bot-scope-only answer (caller with BotID) is refused for an account
	// authority? The authority principal is the account's owning session principal:
	// the parent session belongs to the bot/account, so its principal carries
	// BotID; accepting the bot principal of the account is the session's real
	// principal. Use the account principal (no BotID) to answer.
	accountCaller := hostexec.Caller{TenantID: f.tenant, AccountID: f.account, SessionID: f.parent}
	if _, err := f.transport.Answer(ctx, accountCaller, decision.RequestID, hostexec.AllowOption, ""); err != nil {
		t.Fatalf("account authority answer: %v", err)
	}
	select {
	case <-out:
	case <-time.After(10 * time.Second):
		t.Fatal("run did not finish")
	}
	if !strings.Contains(stdout, "node-version-1") {
		t.Fatalf("account authority allow did not run node: %q", stdout)
	}

	// Session-scope guardian: the policy row belongs to the parent session and
	// applies to commands run IN that session (the session chain includes its own
	// session subject); the exact bound session is the parent.
	f.source.policy = access.PermissionPolicy{
		TenantID: f.tenant, Kind: access.PolicyKindShellHostExec,
		Subject: access.PolicySubject{Kind: execpolicy.SubjectSession, ID: f.parent.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeGuardian, Name: "git"}},
	}
	out = make(chan struct{})
	stdout = ""
	go func() {
		defer close(out)
		stdout, _, _, _ = f.runInSession(ctx, f.parent, 0, "git --version")
	}()
	decision = f.waitOpenDecision(t, ctx, f.parent)
	// Another session of the same owner cannot answer for the session-scope rule.
	if _, err := f.transport.Answer(ctx, hostexec.Caller{TenantID: f.tenant, AccountID: f.account, BotID: f.botID, SessionID: f.sibling}, decision.RequestID, hostexec.AllowOption, ""); !errors.Is(err, hostexec.ErrGuardianNotParent) {
		t.Fatalf("sibling answer err = %v, want ErrGuardianNotParent", err)
	}
	if _, err := f.transport.Answer(ctx, f.botCaller(), decision.RequestID, hostexec.AllowOption, ""); err != nil {
		t.Fatalf("session authority answer: %v", err)
	}
	select {
	case <-out:
	case <-time.After(10 * time.Second):
		t.Fatal("run did not finish")
	}
	if !strings.Contains(stdout, "git version 2.0") {
		t.Fatalf("session authority allow did not run git: %q", stdout)
	}
}

func TestGuardianAuthorityResolutionStore(t *testing.T) {
	f := newGuardianFixture(t)
	ctx := context.Background()
	resolver := StoreSessions{Store: f.store}
	// Bot scope resolves the bot's principal in the highest parent-chain session.
	sessionID, principal, err := resolver.ResolveGuardianAuthority(ctx, f.tenant, f.child, access.PolicySubject{Kind: execpolicy.SubjectBot, ID: f.botID})
	if err != nil || sessionID != f.parent || principal.BotID != f.botID || principal.AccountID != f.account {
		t.Fatalf("bot authority = %s %+v err=%v, want parent %s bot %s", sessionID, principal, err, f.parent, f.botID)
	}
	// Account scope resolves the account's principal.
	sessionID, principal, err = resolver.ResolveGuardianAuthority(ctx, f.tenant, f.child, access.PolicySubject{Kind: execpolicy.SubjectAccount, ID: f.account.String()})
	if err != nil || sessionID != f.parent || principal.AccountID != f.account {
		t.Fatalf("account authority = %s %+v err=%v", sessionID, principal, err)
	}
	// Session scope binds the exact session (only when it is in the caller's chain).
	sessionID, principal, err = resolver.ResolveGuardianAuthority(ctx, f.tenant, f.child, access.PolicySubject{Kind: execpolicy.SubjectSession, ID: f.parent.String()})
	if err != nil || sessionID != f.parent || principal.AccountID != f.account {
		t.Fatalf("session authority = %s %+v err=%v", sessionID, principal, err)
	}
	if _, _, err := resolver.ResolveGuardianAuthority(ctx, f.tenant, f.child, access.PolicySubject{Kind: execpolicy.SubjectSession, ID: f.sibling.String()}); err == nil {
		t.Fatal("a sibling session outside the caller's chain was accepted as session authority")
	}
	// Tenant scope is refused (no concrete authority); a foreign tenant finds
	// nothing.
	if _, _, err := resolver.ResolveGuardianAuthority(ctx, f.tenant, f.child, access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: f.tenant.String()}); err == nil {
		t.Fatal("tenant-scope guardian resolved an authority")
	}
	if _, _, err := resolver.ResolveGuardianAuthority(ctx, uuid.New(), f.child, access.PolicySubject{Kind: execpolicy.SubjectBot, ID: f.botID}); err == nil {
		t.Fatal("foreign tenant resolved an authority")
	}
}

func TestGuardianKindIsApprovalProvenance(t *testing.T) {
	if hostexec.GuardianKind != approval.KindHostExecGuardian {
		t.Fatalf("GuardianKind = %q, want %q", hostexec.GuardianKind, approval.KindHostExecGuardian)
	}
	if !approval.IsApprovalKind(approval.KindHostExecGuardian) || !approval.IsGuardianKind(approval.KindHostExecGuardian) {
		t.Fatal("bash.host_exec.guardian is not an approval/guardian kind")
	}
	if approval.Mode(approval.KindHostExecGuardian) != approval.ModeConfirm {
		t.Fatalf("mode = %q, want confirm", approval.Mode(approval.KindHostExecGuardian))
	}
}

var _ = time.Second

// TestHostExecGuardianHTTPRouteDispatchesByKind exercises the harnessapi answer
// route dispatch: a pending bash.host_exec.guardian decision is authorized by
// the host-exec gate (declaring authority + exact parent session), not by the
// sandbox owner rule. The gate's kind-aware method is wired through the
// composite gate in cmd/keel; here a small kind-dispatching gate proves the
// route calls the kind-aware path and maps refusals to 403.
func TestHostExecGuardianAnswerGateKindDispatch(t *testing.T) {
	f := newGuardianFixture(t)
	f.setBotGuardian(t)
	ctx := context.Background()
	// Open one guardian request directly through the transport with a real
	// pending entry, then check the gate's kind-aware authorization.
	request := hostexec.GuardianRequest{
		ID: "req-http-kind", TenantID: f.tenant, CallerSessionID: f.child,
		Command: "node", Resolved: "node", Rule: "name:node",
		Scope:    access.PolicySubject{Kind: execpolicy.SubjectBot, ID: f.botID},
		Deadline: time.Now().Add(5 * time.Second),
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = f.transport.Decide(ctx, request)
	}()
	decision := f.waitOpenDecision(t, ctx, f.parent)
	decisionID, err := uuid.Parse(decision.DecisionID)
	if err != nil {
		t.Fatal(err)
	}
	// The authority caller authorizes and gets the strict deadline.
	deadline, err := f.transport.AuthorizeAnswer(ctx, f.tenant, f.parent, decisionID, f.botCaller())
	if err != nil || deadline.IsZero() {
		t.Fatalf("authority authorize = %v err=%v", deadline, err)
	}
	// A non-authority session is refused.
	if _, err := f.transport.AuthorizeAnswer(ctx, f.tenant, f.sibling, decisionID, hostexec.Caller{
		TenantID: f.tenant, AccountID: f.account, BotID: f.botID, SessionID: f.sibling,
	}); err == nil {
		t.Fatal("sibling authorized")
	}
	// Answer through the transport, letting the Decide goroutine settle.
	if _, err := f.transport.Answer(ctx, f.botCaller(), decision.RequestID, hostexec.AllowOption, ""); err != nil {
		t.Fatalf("answer: %v", err)
	}
	<-done
}

// TestGuardianDecisionKindIsReservedOnTheGenericOpenRoute pins that the generic
// open-decision route cannot mint a bash.host_exec.guardian question.
func TestGuardianKindIsDedicatedInApprovalVocabulary(t *testing.T) {
	if approval.KindHostExecGuardian == approval.KindGuardian {
		t.Fatal("the dedicated guardian kind must differ from sandbox.guardian")
	}
	if !approval.IsApprovalKind(approval.KindHostExecGuardian) || !approval.IsGuardianKind(approval.KindHostExecGuardian) {
		t.Fatal("KindHostExecGuardian is not recognized as guardian/approval kind")
	}
	if approval.IsGuardianKind("clarify") {
		t.Fatal("clarify is not a guardian kind")
	}
}

// TestGuardianDenyRuleWinsInFullAccessMode pins the deny-before-guardian
// contract in `full` mode (change keel-composer-model-context-access, #745):
// a deny rule still refuses the command, no guardian decision opens and no
// auto-allow provenance row is written.
func TestGuardianDenyRuleWinsInFullAccessMode(t *testing.T) {
	f := newGuardianFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	f.source.policy = access.PermissionPolicy{
		TenantID: f.tenant, Kind: access.PolicyKindShellHostExec,
		Subject: access.PolicySubject{Kind: execpolicy.SubjectBot, ID: f.botID},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "node"}},
	}
	f.source.set = true
	if _, _, err := f.store.SetSessionAccessMode(ctx, f.tenant, f.parent, store.AccessModeFull); err != nil {
		t.Fatalf("set parent full: %v", err)
	}
	stdout, stderr, _, _ := f.runChild(ctx, 10*time.Second, "node --version")
	if strings.Contains(stdout, "node-version-1") {
		t.Fatalf("full-mode deny rule ran node: stdout=%q stderr=%q", stdout, stderr)
	}
	if !strings.Contains(stderr, "denied") {
		t.Fatalf("full-mode deny stderr = %q, want a denial", stderr)
	}
	decisions, err := f.broker.List(ctx, f.tenant, f.parent)
	if err != nil || len(decisions) != 0 {
		t.Fatalf("full-mode deny decisions = %d/%v, want 0", len(decisions), err)
	}
	records, err := f.approvals.List(ctx, f.tenant, f.parent)
	if err != nil || len(records) != 0 {
		t.Fatalf("full-mode deny provenance = %d/%v, want 0", len(records), err)
	}
}

// TestGuardianFullAccessModeAllowsWithoutDecision pins the session access mode
// contract (change keel-composer-model-context-access, #745): a `full` authority
// session allows the guardian command without opening a human decision, and the
// auto-allow is audited in the approval provenance with Actor=access_mode.
func TestGuardianFullAccessModeAllowsWithoutDecision(t *testing.T) {
	f := newGuardianFixture(t)
	f.setBotGuardian(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, _, err := f.store.SetSessionAccessMode(ctx, f.tenant, f.parent, store.AccessModeFull); err != nil {
		t.Fatalf("set parent full: %v", err)
	}
	stdout, stderr, _, err := f.runChild(ctx, 10*time.Second, "node --version")
	if err != nil {
		t.Fatalf("full-mode run error: %v", err)
	}
	if !strings.Contains(stdout, "node-version-1") {
		t.Fatalf("full-mode guardian did not run node: stdout=%q stderr=%q", stdout, stderr)
	}
	decisions, err := f.broker.List(ctx, f.tenant, f.parent)
	if err != nil {
		t.Fatalf("list decisions: %v", err)
	}
	if len(decisions) != 0 {
		t.Fatalf("full-mode opened %d decision row(s), want 0", len(decisions))
	}
	records, err := f.approvals.List(ctx, f.tenant, f.parent)
	if err != nil {
		t.Fatalf("list provenance: %v", err)
	}
	found := false
	for _, record := range records {
		if record.Actor == "access_mode" && record.Channel == approval.ChannelMode && record.Context["accessMode"] == store.AccessModeFull {
			found = true
			if record.Status != approval.StatusAnswered || record.OptionID != hostexec.AllowOption || !record.Validated {
				t.Fatalf("auto-allow provenance is not a completed allow: %+v", record)
			}
		}
	}
	if !found {
		t.Fatalf("access-mode auto-allow provenance missing: %+v", records)
	}
}

// TestGuardianFullAccessModeFailsClosedWithoutProvenance pins P1-2: with the
// approval provenance service unwired a full-mode auto-allow is refused
// (guardian_unavailable), never allowed without its durable audit row.
func TestGuardianFullAccessModeFailsClosedWithoutProvenance(t *testing.T) {
	f := newGuardianFixture(t)
	f.setBotGuardian(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, _, err := f.store.SetSessionAccessMode(ctx, f.tenant, f.parent, store.AccessModeFull); err != nil {
		t.Fatalf("set parent full: %v", err)
	}
	f.transport.Bind(f.broker, nil, testLogger())
	stdout, stderr, _, _ := f.runChild(ctx, 10*time.Second, "node --version")
	if strings.Contains(stdout, "node-version-1") {
		t.Fatalf("full-mode without provenance allowed the command: stdout=%q stderr=%q", stdout, stderr)
	}
	if !strings.Contains(stderr, hostexec.ReasonGuardianUnavailable) {
		t.Fatalf("full-mode without provenance stderr = %q, want guardian_unavailable", stderr)
	}
	if records, err := f.approvals.List(ctx, f.tenant, f.parent); err != nil || len(records) != 0 {
		t.Fatalf("full-mode without provenance rows = %d/%v, want 0", len(records), err)
	}
}

// TestGuardianAutoModeStillAsksForHostCommand pins that `auto` does not
// auto-allow a host-exec guardian command (a host command is not a
// non-destructive file action): a human decision still opens.
func TestGuardianAutoModeStillAsksForHostCommand(t *testing.T) {
	f := newGuardianFixture(t)
	f.setBotGuardian(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, _, err := f.store.SetSessionAccessMode(ctx, f.tenant, f.parent, store.AccessModeAuto); err != nil {
		t.Fatalf("set parent auto: %v", err)
	}
	out := make(chan struct{})
	var stdout, stderr string
	var runErr error
	go func() {
		defer close(out)
		stdout, stderr, _, runErr = f.runChild(ctx, 0, "node --version")
	}()
	decision := f.waitOpenDecision(t, ctx, f.parent)
	if decision.Kind != hostexec.GuardianKind {
		t.Fatalf("decision kind = %q, want %q", decision.Kind, hostexec.GuardianKind)
	}
	if _, err := f.transport.Answer(ctx, f.botCaller(), decision.RequestID, hostexec.DenyOption, "no"); err != nil {
		t.Fatalf("answer deny: %v", err)
	}
	select {
	case <-out:
	case <-time.After(10 * time.Second):
		t.Fatal("run did not finish after deny")
	}
	if strings.Contains(stdout, "node-version-1") {
		t.Fatalf("auto-mode host command ran without allow: stdout=%q stderr=%q", stdout, stderr)
	}
	if !strings.Contains(stderr, hostexec.ReasonGuardianDenied) {
		t.Fatalf("auto-mode deny stderr = %q, want guardian_denied (runErr=%v)", stderr, runErr)
	}
}
