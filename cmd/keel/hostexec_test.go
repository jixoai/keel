package main

// Session bash host-exec assembly acceptance tests (change keel-bash-host-exec,
// #621; Slice S2 tasks 2.5, 2.7, 2.8, 2.9).
//
// The tests drive the real assembly path built by cmd/keel: the sandbox catalog
// (deployment host executable roots + forbidden roots), the store-backed policy
// source, the ownership-backed principal chain, the hostcmd runner, the
// jobqueue session-options seam, the shell plugin's decide action and the
// guardian answer gate.

import (
	"context"
	"encoding/json"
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
	"github.com/jixoai/keel/internal/hostexecguardian"
	"github.com/jixoai/keel/internal/jobqueue"
	"github.com/jixoai/keel/internal/sandbox"
	"github.com/jixoai/keel/internal/store"
)

func sandboxCaller(tenant, account uuid.UUID, botID string, session uuid.UUID) sandbox.Caller {
	return sandbox.Caller{TenantID: tenant, AccountID: account, BotID: botID, SessionID: session}
}

// hostExecAssemblyFixture is one serving deployment: sqlite store, a tenant,
// an account, a bot and an owned session, plus a sandbox catalog whose host
// executable root holds helper scripts.
type hostExecAssemblyFixture struct {
	store     *store.Store
	tenant    uuid.UUID
	account   uuid.UUID
	botID     string
	session   uuid.UUID
	execRoot  string
	sandbox   *sandbox.Service
	guardian  *hostexecguardian.Transport
	builder   *hostexec.Builder
	manager   *jobqueue.Manager
	broker    *harnessext.DecisionBroker
	approvals *approval.Service
	logs      *syncLogBuffer
}

// syncLogBuffer is a concurrency-safe slog sink.
type syncLogBuffer struct {
	mu    chan struct{}
	lines []string
}

func newSyncLogBuffer() *syncLogBuffer {
	ch := make(chan struct{}, 1)
	ch <- struct{}{}
	return &syncLogBuffer{mu: ch}
}

func (b *syncLogBuffer) Write(p []byte) (int, error) {
	<-b.mu
	b.lines = append(b.lines, string(p))
	b.mu <- struct{}{}
	return len(p), nil
}

func (b *syncLogBuffer) String() string {
	<-b.mu
	out := strings.Join(b.lines, "")
	b.mu <- struct{}{}
	return out
}

func writeHostExecScript(t *testing.T, dir, name, body string) string {
	t.Helper()
	target := filepath.Join(dir, name)
	if err := os.WriteFile(target, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatalf("write host script %s: %v", name, err)
	}
	return target
}

func newHostExecAssembly(t *testing.T, sandboxPathOverride string) *hostExecAssemblyFixture {
	t.Helper()
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "hostexec-assembly.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "hostexec-"+tenant.String()[:8]); err != nil || !created {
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
	session := uuid.New()
	if err := st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: tenant, SessionID: session, BotID: botID, AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatalf("create session: %v", err)
	}
	execRoot := t.TempDir()
	writeHostExecScript(t, execRoot, "node", "printf 'node-version-1\\n'\n")
	writeHostExecScript(t, execRoot, "git", "printf 'git version 2.0\\n'\n")
	writeHostExecScript(t, execRoot, "vite", "printf 'vite-ok\\n'\n")
	writeHostExecScript(t, execRoot, "ls", "printf 'HOST-LS\\n'\n")
	searchPath := execRoot
	if sandboxPathOverride != "" {
		searchPath = sandboxPathOverride
	}
	catalog, err := sandbox.NewCatalogWithHost(nil, sandboxForbiddenRoots(""), strings.Split(searchPath, ":"), nil, bashbridge.DefaultCommandNames())
	if err != nil {
		t.Fatalf("sandbox catalog: %v", err)
	}
	sandboxService, err := sandbox.NewService(sandbox.ServiceOptions{Catalog: catalog, Logger: discardLogger()})
	if err != nil {
		t.Fatalf("sandbox service: %v", err)
	}
	logs := newSyncLogBuffer()
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelInfo}))
	guardian := hostexecguardian.New(hostexecguardian.Options{
		Sessions: hostexecguardian.StoreSessions{Store: st},
		Logger:   logger,
	})
	builder, err := newHostExecStack(st, sandboxService, guardian, logger)
	if err != nil {
		t.Fatalf("host-exec stack: %v", err)
	}
	holder := &hostExecStack{}
	holder.set(builder)
	var managerRef *jobqueue.Manager
	jobCommands := bashbridge.NewJobCommands(hostExecJobBackend{manager: func() *jobqueue.Manager { return managerRef }})
	manager, err := jobqueue.New(jobqueue.Options{
		Store:          st,
		Bridge:         bashbridge.New(bashbridge.Config{Commands: jobCommands}),
		TenantID:       tenant,
		SweepInterval:  time.Hour,
		SessionOptions: holder.sessionOptions,
		Logger:         logger,
	})
	if err != nil {
		t.Fatalf("job manager: %v", err)
	}
	managerRef = manager
	if err := manager.Start(ctx); err != nil {
		t.Fatalf("manager start: %v", err)
	}
	t.Cleanup(manager.Close)
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store:  harnessext.NewTasksDecisionStore(st),
		Logger: discardLogger(),
	})
	t.Cleanup(broker.Close)
	provenance := approval.NewService(approval.Options{Store: approval.NewMemoryStore(), Logger: discardLogger()})
	guardian.Bind(broker, provenance, logger)
	return &hostExecAssemblyFixture{
		store: st, tenant: tenant, account: account.ID, botID: botID, session: session,
		execRoot: execRoot, sandbox: sandboxService, guardian: guardian, builder: builder,
		manager: manager, broker: broker, approvals: provenance, logs: logs,
	}
}

// hostExecJobBackend adapts the job manager to the sandbox jobs/ps/nohup
// commands (the test's production-shaped adapter; serve.go has bashJobCommands).
type hostExecJobBackend struct {
	manager func() *jobqueue.Manager
}

func (b hostExecJobBackend) ListJobs(ctx context.Context, tenantID uuid.UUID, limit int) ([]bashbridge.JobInfo, error) {
	manager := b.manager()
	if manager == nil {
		return nil, nil
	}
	views, err := manager.List(ctx, tenantID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]bashbridge.JobInfo, 0, len(views))
	for _, view := range views {
		info := bashbridge.JobInfo{
			ID: view.JobID.String(), Command: view.Command, Cwd: view.Cwd, Status: view.Status,
			Reason: view.Reason, ExitCode: view.ExitCode, CreatedAt: view.CreatedAt, Live: view.Live,
		}
		if view.SessionID != nil {
			info.SessionID = view.SessionID.String()
		}
		out = append(out, info)
	}
	return out, nil
}

func (b hostExecJobBackend) StartJob(ctx context.Context, tenantID, sessionID uuid.UUID, command string) (bashbridge.JobInfo, error) {
	manager := b.manager()
	if manager == nil {
		return bashbridge.JobInfo{}, nil
	}
	result, err := manager.Run(ctx, tenantID, sessionID, jobqueue.RunRequest{Command: command, Timeout: time.Second})
	if err != nil {
		return bashbridge.JobInfo{}, err
	}
	info := bashbridge.JobInfo{Command: command, Cwd: result.Cwd, Status: result.Status}
	if result.JobID != nil {
		info.ID = result.JobID.String()
	}
	return info, nil
}

// sessionCtx attaches the run identity the bash backend stamps.
func (f *hostExecAssemblyFixture) sessionCtx(callID string) context.Context {
	return bashbridge.WithSessionIdentity(context.Background(), bashbridge.SessionIdentity{
		TenantID: f.tenant, SessionID: f.session, TaskID: "task-accept", CallID: callID,
	})
}

// TestHostExecDefaultInstallAcceptance is the default-install transcript: a
// session with shell.exec and no policy rows runs host node/git from the
// deployment host executable roots and the virtual ls, and the tenant audit log
// carries no host path while the operator record does.
func TestHostExecDefaultInstallAcceptance(t *testing.T) {
	f := newHostExecAssembly(t, "")
	result, err := f.manager.Run(f.sessionCtx("call-default-open"), f.tenant, f.session, jobqueue.RunRequest{
		Command: "node --version; git --version; ls; echo done",
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Status != store.BashJobExited {
		t.Fatalf("status = %s reason = %s stderr=%q", result.Status, result.Reason, result.Stderr.Head)
	}
	stdout := result.Stdout.Head + result.Stdout.Tail
	if result.ExitCode == nil || *result.ExitCode != 0 {
		t.Fatalf("exit = %v stdout=%q stderr=%q", result.ExitCode, stdout, result.Stderr.Head)
	}
	if !strings.Contains(stdout, "node-version-1") || !strings.Contains(stdout, "git version 2.0") {
		t.Fatalf("default install did not run host node/git: %q", stdout)
	}
	if strings.Contains(stdout, "HOST-LS") {
		t.Fatalf("host ls shadowed the virtual ls: %q", stdout)
	}
	if !strings.Contains(stdout, "done") {
		t.Fatalf("echo did not run: %q", stdout)
	}
	logs := f.logs.String()
	if !strings.Contains(logs, "event=session.host_command") || !strings.Contains(logs, "command=node") || !strings.Contains(logs, "command=git") {
		t.Fatalf("session.host_command audit missing: %s", logs)
	}
	// The tenant-safe "session audit" record never carries the absolute host path;
	// the operator companion record does (sandbox operator convention).
	canonicalRoot, err := filepath.EvalSymlinks(f.execRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(logs, "\n") {
		if strings.Contains(line, "session audit") && strings.Contains(line, "event=session.host_command") {
			if strings.Contains(line, canonicalRoot) || strings.Contains(line, f.execRoot) {
				t.Fatalf("tenant session audit record carries the absolute host path: %s", line)
			}
			if !strings.Contains(line, "scope_kind=deployment") || !strings.Contains(line, "mode=allow") {
				t.Fatalf("tenant session audit record lacks scope/mode: %s", line)
			}
		}
		if strings.Contains(line, "event=session.host_command") && strings.Contains(line, "host_path=") {
			if !strings.Contains(line, canonicalRoot) {
				t.Fatalf("operator audit record lacks the host path: %s", line)
			}
		}
	}
	// No host path in ANY tenant session audit line (denials included).
	for _, line := range strings.Split(logs, "\n") {
		if strings.Contains(line, "session audit") && strings.Contains(line, canonicalRoot) {
			t.Fatalf("a tenant session audit record carries the absolute host path: %s", line)
		}
	}
}

// TestHostExecStorePolicyEnforcedPerSessionOwnership writes a bot-scope policy
// row through the store and proves the session's ownership chain applies it
// (deny vite, allow node), and a live tightening row applies to the next run.
func TestHostExecStorePolicyEnforcedPerSessionOwnership(t *testing.T) {
	f := newHostExecAssembly(t, "")
	ctx := context.Background()
	record, _, err := f.store.UpsertPermissionPolicy(ctx, store.PermissionPolicyRecord{
		TenantID: f.tenant, SubjectKind: "bot", SubjectID: f.botID, Kind: store.PermissionPolicyKindShellHostExec,
		Policy:    execpolicy.Policy{Default: execpolicy.ModeAllow, Rules: []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}}},
		CreatedBy: f.account, UpdatedBy: f.account,
	})
	if err != nil {
		t.Fatalf("upsert policy: %v", err)
	}
	if record.Revision == 0 {
		t.Fatal("policy row has no revision")
	}
	result, err := f.manager.Run(f.sessionCtx("call-policy"), f.tenant, f.session, jobqueue.RunRequest{Command: "vite; echo status=$?; node --version"})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	stdout := result.Stdout.Head + result.Stdout.Tail
	if strings.Contains(stdout, "vite-ok") {
		t.Fatalf("bot-scope deny rule did not refuse vite: %q", stdout)
	}
	if !strings.Contains(stdout, "node-version-1") {
		t.Fatalf("bot-scope deny rule refused node too: %q", stdout)
	}
	logs := f.logs.String()
	if !strings.Contains(logs, "event=session.host_exec_denied") || !strings.Contains(logs, "scope_kind=bot") || !strings.Contains(logs, "scope_id="+f.botID) {
		t.Fatalf("denial audit missing bot scope: %s", logs)
	}
	for _, line := range strings.Split(logs, "\n") {
		if strings.Contains(line, "session audit") && strings.Contains(line, f.execRoot) {
			t.Fatalf("session audit carries the absolute host path for a denied command: %s", line)
		}
	}
}

// TestHostExecGuardianDecideActionEndToEnd drives the model-facing `bash
// {action:"decide"}` path: a bot-scope guardian rule opens a decision on the
// parent session, the child's command waits, the parent answers allow through
// the shell plugin's decide action, and the process runs; a foreign/sibling
// caller is refused.
func TestHostExecGuardianDecideActionEndToEnd(t *testing.T) {
	f := newHostExecAssembly(t, "")
	ctx := context.Background()
	// A child sub-agent session under the parent, owned by the same bot/account.
	child := uuid.New()
	if err := f.store.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: f.tenant, SessionID: child, BotID: f.botID, AccountID: f.account, CreatedByAccountID: f.account,
	}); err != nil {
		t.Fatalf("create child session: %v", err)
	}
	if err := f.store.RecordSubagentLink(ctx, store.SubagentLinkRow{
		TenantID: f.tenant, SessionID: child, ParentSessionID: f.session,
		ModeID: "general", Depth: 1, MaxDepth: -1, MaxChildren: 8,
	}); err != nil {
		t.Fatalf("record subagent link: %v", err)
	}
	if _, _, err := f.store.UpsertPermissionPolicy(ctx, store.PermissionPolicyRecord{
		TenantID: f.tenant, SubjectKind: "bot", SubjectID: f.botID, Kind: store.PermissionPolicyKindShellHostExec,
		Policy:    execpolicy.Policy{Default: execpolicy.ModeAllow, Rules: []execpolicy.Rule{{Mode: execpolicy.ModeGuardian, Name: "node"}}},
		CreatedBy: f.account, UpdatedBy: f.account,
	}); err != nil {
		t.Fatalf("upsert guardian policy: %v", err)
	}
	// The parent's shell plugin decides with the caller resolved from session
	// ownership (the production hostExecShellCaller path).
	callerFn := func(ctx context.Context, tenantID, sessionID uuid.UUID) (hostexec.Caller, error) {
		ownership, err := f.store.GetSessionOwnership(ctx, tenantID, sessionID)
		if err != nil {
			return hostexec.Caller{}, err
		}
		return hostexec.Caller{TenantID: tenantID, AccountID: ownership.AccountID, BotID: ownership.BotID, SessionID: sessionID}, nil
	}
	plugin := harnessext.NewShellPlugin(harnessext.ShellOptions{
		GuardianAnswers: f.guardian, Caller: callerFn,
	})
	var decideTool *harnessext.ToolSpec
	for i := range plugin.Tools {
		if plugin.Tools[i].Name == "keel.shell.decide" {
			decideTool = &plugin.Tools[i]
		}
	}
	if decideTool == nil {
		t.Fatal("keel.shell.decide tool not registered")
	}
	parentCtx := harnessext.WithRunScope(context.Background(), harnessext.RunScope{TenantID: f.tenant, SessionID: f.session})

	runOut := make(chan struct{})
	var stdout, stderr string
	childCtx := bashbridge.WithSessionIdentity(ctx, bashbridge.SessionIdentity{
		TenantID: f.tenant, SessionID: child, CallID: "call-guardian-child",
	})
	options, err := f.builder.SessionOptions(childCtx, f.tenant, child)
	if err != nil {
		t.Fatalf("child session options: %v", err)
	}
	bridge := bashbridge.New(bashbridge.Config{Commands: bashbridge.NewJobCommands(nil)})
	go func() {
		defer close(runOut)
		session, err := bridge.NewSessionWithOptions(childCtx, options)
		if err != nil {
			stderr = err.Error()
			return
		}
		defer session.Close()
		var out, errBuf strings.Builder
		_, _ = session.Run(childCtx, bashbridge.RunSpec{Command: "node --version", Stdout: &out, Stderr: &errBuf})
		stdout, stderr = out.String(), errBuf.String()
	}()
	// Wait for the open decision on the parent session.
	var requestID string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && requestID == "" {
		rows, err := f.broker.List(ctx, f.tenant, f.session)
		if err != nil {
			t.Fatalf("list decisions: %v", err)
		}
		for _, row := range rows {
			if row.Status == harnessext.DecisionOpen && row.Kind == approval.KindHostExecGuardian {
				requestID = row.RequestID
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	if requestID == "" {
		t.Fatal("no open host-exec guardian decision appeared on the parent session")
	}
	// A sibling/child caller cannot answer: the decide action runs under the
	// child's run scope and is refused with permission_denied.
	if err := f.store.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: f.tenant, SessionID: uuid.New(), BotID: f.botID, AccountID: f.account, CreatedByAccountID: f.account,
	}); err == nil {
		_ = err
	}
	childDecideCtx := harnessext.WithRunScope(ctx, harnessext.RunScope{TenantID: f.tenant, SessionID: child})
	illegal, err := decideTool.Execute(childDecideCtx, "call-illegal", []byte(`{"requestId":"`+requestID+`","decision":"allow"}`), nil)
	if err != nil {
		t.Fatalf("illegal decide execute: %v", err)
	}
	if illegal.IsError == nil || !*illegal.IsError {
		t.Fatalf("child decide was accepted: %#v", illegal.StructuredContent)
	}
	problem := illegal.StructuredContent.(map[string]any)["error"].(map[string]any)
	if problem["code"] != "permission_denied" {
		t.Fatalf("child decide code = %v, want permission_denied", problem["code"])
	}
	// The parent answers allow through the decide action.
	allowed, err := decideTool.Execute(parentCtx, "call-parent-allow", []byte(`{"requestId":"`+requestID+`","decision":"allow","reason":"ok"}`), nil)
	if err != nil {
		t.Fatalf("parent decide execute: %v", err)
	}
	if allowed.IsError != nil && *allowed.IsError {
		t.Fatalf("parent decide failed: %#v", allowed.StructuredContent)
	}
	select {
	case <-runOut:
	case <-time.After(10 * time.Second):
		t.Fatal("child command did not finish after parent allow")
	}
	if !strings.Contains(stdout, "node-version-1") {
		t.Fatalf("allowed guardian did not run node: stdout=%q stderr=%q", stdout, stderr)
	}
	// A second answer is a conflict (stale).
	stale, err := decideTool.Execute(parentCtx, "call-parent-stale", []byte(`{"requestId":"`+requestID+`","decision":"deny"}`), nil)
	if err != nil {
		t.Fatalf("stale decide execute: %v", err)
	}
	problem = stale.StructuredContent.(map[string]any)["error"].(map[string]any)
	if problem["code"] != "conflict" {
		t.Fatalf("stale decide code = %v, want conflict", problem["code"])
	}
}

// TestHostExecGuardianAnswerGateDispatch pins the composite gate dispatch: the
// sandbox guardian path keeps the sandbox owner rule and the host-exec guardian
// path uses the declaring authority rule.
func TestHostExecGuardianAnswerGateDispatch(t *testing.T) {
	f := newHostExecAssembly(t, "")
	gate := hostExecGuardianAnswerGate{sandbox: f.sandbox, hostExec: f.guardian}
	ctx := context.Background()
	request := hostexec.GuardianRequest{
		ID: "req-gate-dispatch", TenantID: f.tenant, CallerSessionID: f.session,
		Command: "node", Resolved: "node", Rule: "name:node",
		Scope:    access.PolicySubject{Kind: execpolicy.SubjectBot, ID: f.botID},
		Deadline: time.Now().Add(5 * time.Second),
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = f.guardian.Decide(ctx, request)
	}()
	var decision harnessext.Decision
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && decision.DecisionID == "" {
		rows, err := f.broker.List(ctx, f.tenant, f.session)
		if err != nil {
			t.Fatalf("list decisions: %v", err)
		}
		for _, row := range rows {
			if row.RequestID == request.ID && row.Kind == approval.KindHostExecGuardian {
				decision = row
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	if decision.DecisionID == "" {
		t.Fatal("host-exec guardian decision did not open")
	}
	decisionID, _ := uuid.Parse(decision.DecisionID)
	// A non-authority caller is refused by the kind-aware gate; the authority
	// principal passes and gets the deadline.
	if _, err := gate.AuthorizeGuardianAnswerKind(ctx, approval.KindHostExecGuardian, f.tenant, f.session, decisionID,
		sandboxCaller(f.tenant, f.account, "other-bot", f.session)); err == nil {
		t.Fatal("a non-authority bot was authorized for the host-exec guardian")
	}
	deadlineAt, err := gate.AuthorizeGuardianAnswerKind(ctx, approval.KindHostExecGuardian, f.tenant, f.session, decisionID,
		sandboxCaller(f.tenant, f.account, f.botID, f.session))
	if err != nil || deadlineAt.IsZero() {
		t.Fatalf("authority gate = %v err=%v", deadlineAt, err)
	}
	// Settle the request so the fixture goroutine ends.
	_, _ = f.guardian.Answer(ctx, hostexec.Caller{TenantID: f.tenant, AccountID: f.account, BotID: f.botID, SessionID: f.session},
		request.ID, hostexec.DenyOption, "")
	<-done
}

// TestHostExecBackgroundNohupUsesSamePolicy proves a nohup background job
// builds the same session/policy/hook: a denied command cannot run as a job.
func TestHostExecBackgroundNohupUsesSamePolicy(t *testing.T) {
	f := newHostExecAssembly(t, "")
	ctx := context.Background()
	if _, _, err := f.store.UpsertPermissionPolicy(ctx, store.PermissionPolicyRecord{
		TenantID: f.tenant, SubjectKind: "tenant", SubjectID: f.tenant.String(), Kind: store.PermissionPolicyKindShellHostExec,
		Policy:    execpolicy.Policy{Default: execpolicy.ModeAllow, Rules: []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}}},
		CreatedBy: f.account, UpdatedBy: f.account,
	}); err != nil {
		t.Fatalf("upsert policy: %v", err)
	}
	// Trigger the nohup command from inside a foreground script: it hands `vite`
	// to the job manager; the job builds its own session through the same seam
	// and the denied command does not run.
	result, err := f.manager.Run(f.sessionCtx("call-nohup"), f.tenant, f.session, jobqueue.RunRequest{
		Command: "nohup vite",
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	stdout := result.Stdout.Head + result.Stdout.Tail
	if !strings.Contains(stdout, "job ") || !strings.Contains(stdout, "vite") {
		t.Fatalf("nohup did not start a job: stdout=%q stderr=%q", stdout, result.Stderr.Head)
	}
	// Locate the created job and wait for it to settle.
	jobIDText := ""
	for _, field := range strings.Fields(stdout) {
		if _, parseErr := uuid.Parse(field); parseErr == nil {
			jobIDText = field
			break
		}
	}
	if jobIDText == "" {
		t.Fatalf("nohup output has no job id: %q", stdout)
	}
	jobID, _ := uuid.Parse(jobIDText)
	deadline := time.Now().Add(10 * time.Second)
	var view jobqueue.JobView
	for time.Now().Before(deadline) {
		view, err = f.manager.Status(ctx, f.tenant, jobID)
		if err != nil {
			t.Fatalf("job status: %v", err)
		}
		if view.Status != store.BashJobRunning {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if strings.Contains(view.Stdout.Head, "vite-ok") || strings.Contains(view.Stdout.Tail, "vite-ok") {
		t.Fatalf("nohup background job ran the denied vite: %+v", view)
	}
	logs := f.logs.String()
	if !strings.Contains(logs, "event=session.host_exec_denied") || !strings.Contains(logs, "job_id="+jobIDText) {
		t.Fatalf("nohup denial audit missing job attribution: %s", logs)
	}
}

// TestHostExecResolutionRootAndNestedPATH is the end-to-end delta-6 assembly
// check: a tenant-scope deny keeps resolution truthful for gbash's session-init
// stub dirs (/usr/bin:/bin), root-normalized env.PATH spellings (PATH=/), and
// nested subexec env.PATH layouts (`env PATH=... bash -c`), with typed denial
// audits and no denied path printed.
func TestHostExecResolutionRootAndNestedPATH(t *testing.T) {
	f := newHostExecAssembly(t, "")
	ctx := context.Background()
	if _, _, err := f.store.UpsertPermissionPolicy(ctx, store.PermissionPolicyRecord{
		TenantID: f.tenant, SubjectKind: "tenant", SubjectID: f.tenant.String(), Kind: store.PermissionPolicyKindShellHostExec,
		Policy:    execpolicy.Policy{Default: execpolicy.ModeAllow, Rules: []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}}},
		CreatedBy: f.account, UpdatedBy: f.account,
	}); err != nil {
		t.Fatalf("upsert policy: %v", err)
	}
	for _, tc := range []struct {
		name, envPath, script string
	}{
		{"root PATH", "/", "command -v vite; echo rc=$?"},
		{"default dirs under custom PATH", "/tmp/xyz", "command -v /usr/bin/vite; echo rc=$?"},
		{"default dirs command -p", "/tmp/xyz", "command -p -v vite; echo rc=$?"},
		{"nested env PATH bash -c", "/usr/bin:/bin", "env PATH=/tmp/xyz:/usr/bin:/bin bash -c 'command -v vite; echo rc=$?'"},
	} {
		f.logs.lines = nil
		result, err := f.manager.Run(f.sessionCtx("call-res-"+strings.ReplaceAll(tc.name, " ", "-")), f.tenant, f.session, jobqueue.RunRequest{
			Command: tc.script, Env: map[string]string{"PATH": tc.envPath},
		})
		if err != nil {
			t.Fatalf("%s: run: %v", tc.name, err)
		}
		stdout := result.Stdout.Head + result.Stdout.Tail
		if strings.Contains(stdout, "/vite") || !strings.Contains(stdout, "rc=1") {
			t.Fatalf("%s = stdout%q stderr=%q, want rc=1 and no denied path", tc.name, stdout, result.Stderr.Head)
		}
		if !strings.Contains(f.logs.String(), "event=session.host_exec_denied") {
			t.Fatalf("%s emitted no session.host_exec_denied audit: %s", tc.name, f.logs.String())
		}
	}
}
