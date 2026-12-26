package jobqueue

// Session-construction seam tests (change keel-bash-host-exec, #621; Slice S2,
// task 2.1) and foreground/background policy equivalence (task 2.9).
//
// The seam: Options.SessionOptions is the one per-session build used by both
// runSync and runJob. The zero value reproduces the bridge default. The tests
// prove both paths build through the seam, a deny decision refuses in both
// paths, and audit attribution carries the job id for background jobs.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/bashbridge"
	"github.com/jixoai/keel/internal/execpolicy"
	"github.com/jixoai/keel/internal/hostcmd"
	"github.com/jixoai/keel/internal/hostexec"
	"github.com/jixoai/keel/internal/store"
)

// seamPolicySource is an in-memory policy source for the seam test.
type seamPolicySource struct {
	policy access.PermissionPolicy
	set    bool
}

func (s *seamPolicySource) GetPermissionPolicy(_ context.Context, _ uuid.UUID, _ string, subject access.PolicySubject) (access.PermissionPolicy, bool, error) {
	if !s.set || subject.Kind != s.policy.Subject.Kind || subject.ID != s.policy.Subject.ID {
		return access.PermissionPolicy{}, false, nil
	}
	return s.policy, true, nil
}

type seamPrincipals struct {
	principal hostexec.SessionPrincipal
}

func (p seamPrincipals) SessionPrincipal(context.Context, uuid.UUID, uuid.UUID) (hostexec.SessionPrincipal, bool, error) {
	return p.principal, true, nil
}

// seamBuilder builds a host-exec builder over one temp host executable root
// with `node` and `git` helper scripts.
func seamBuilder(t *testing.T, tenantID uuid.UUID, source hostexec.PolicySource, audit func(hostexec.Event)) (*hostexec.Builder, hostcmd.Resolver) {
	t.Helper()
	root := t.TempDir()
	for name, body := range map[string]string{
		"node": "printf 'node-version-1\\n'\n",
		"git":  "printf 'git version 2.0\\n'\n",
		"vite": "printf 'vite-ok\\n'\n",
	} {
		if err := writeHostTestScript(t, root, name, body); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	resolver := hostcmd.NewResolver([]string{root}, nil)
	runner := hostcmd.NewRunner(hostcmd.RunnerOptions{
		Resolver:    resolver,
		ScratchRoot: t.TempDir(),
		Audit: func(ev hostcmd.AuditEvent) {
			if audit == nil {
				return
			}
			audit(hostexec.Event{
				Event: ev.Event, TenantID: ev.TenantID, SessionID: ev.SessionID,
				JobID: ev.JobID, CallID: ev.CallID, Subject: ev.Command, Resolved: ev.Resolved,
				Kind: "command", ScopeKind: ev.ScopeKind, ScopeID: ev.ScopeID,
				Rule: ev.Rule, Mode: ev.Mode, ExitCode: ev.ExitCode, Duration: ev.Duration,
				Canceled: ev.Canceled, TimedOut: ev.TimedOut, Truncated: ev.Truncated, Error: ev.Error,
			})
		},
	})
	builder := hostexec.NewBuilder(hostexec.SessionBuilderOptions{
		Source: source,
		Principals: seamPrincipals{principal: hostexec.SessionPrincipal{
			TenantID: tenantID, BotID: "bot-seam", AccountID: uuid.New(),
		}},
		Resolver: resolver,
		Runner:   runner,
		Audit:    audit,
	})
	return builder, resolver
}

// TestSessionOptionsSeamCallsBothPaths is platform-independent (no host
// executable involved): the seam is invoked for both the synchronous run and a
// background job, the sync call carries the ambient session identity and the
// background call carries the job-attributed identity. The zero-option
// SessionOptions returned here is the plain virtual shell, exactly what a
// Windows/js deployment gets (host commands answer typed unsupported there).
func TestSessionOptionsSeamCallsBothPaths(t *testing.T) {
	st := newSQLiteJobStore(t)
	tenant := uuid.New()
	ctx := context.Background()
	if created, err := st.CreateTenantReport(ctx, tenant, "seam-calls"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	session := uuid.New()
	var calls []string
	var muLock = make(chan struct{}, 1)
	recordCall := func(ctx context.Context, _ uuid.UUID, sessionID uuid.UUID) (bashbridge.SessionOptions, error) {
		muLock <- struct{}{}
		defer func() { <-muLock }()
		identity, found := bashbridge.SessionIdentityFromContext(ctx)
		label := "no-identity"
		if found {
			label = identity.SessionID.String()
			if identity.JobID != "" {
				label += " job=" + identity.JobID
			}
		}
		calls = append(calls, sessionID.String()+" "+label)
		return bashbridge.SessionOptions{}, nil
	}
	manager, err := New(Options{
		Store:          st,
		TenantID:       tenant,
		SweepInterval:  time.Hour,
		SessionOptions: recordCall,
	})
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}
	if err := manager.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(manager.Close)

	syncCtx := bashbridge.WithSessionIdentity(ctx, bashbridge.SessionIdentity{TenantID: tenant, SessionID: session, CallID: "call-calls"})
	syncResult, err := manager.Run(syncCtx, tenant, session, RunRequest{Command: "echo sync-ok"})
	if err != nil {
		t.Fatalf("sync run: %v", err)
	}
	if syncResult.Status != store.BashJobExited || syncResult.ExitCode == nil || *syncResult.ExitCode != 0 {
		t.Fatalf("sync result = %+v", syncResult)
	}
	if !strings.Contains(syncResult.Stdout.Head, "sync-ok") {
		t.Fatalf("virtual shell sync output = %q", syncResult.Stdout.Head)
	}
	jobResult, err := manager.Run(syncCtx, tenant, session, RunRequest{Command: "echo job-ok", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("background run: %v", err)
	}
	if jobResult.JobID == nil {
		t.Fatalf("background result has no job id: %+v", jobResult)
	}
	view := waitTerminal(t, manager, tenant, *jobResult.JobID, 10*time.Second)
	if view.Status != store.BashJobExited {
		t.Fatalf("job status = %s reason=%s", view.Status, view.Reason)
	}
	if !strings.Contains(view.Stdout.Head, "job-ok") {
		t.Fatalf("virtual shell job output = %q", view.Stdout.Head)
	}
	if len(calls) != 2 {
		t.Fatalf("SessionOptions seam calls = %d, want 2 (sync + job): %v", len(calls), calls)
	}
	if !strings.Contains(calls[0], session.String()) || strings.Contains(calls[0], "job=") {
		t.Fatalf("sync seam call = %q, want tenant session without job id", calls[0])
	}
	if !strings.Contains(calls[1], "job="+jobResult.JobID.String()) {
		t.Fatalf("background seam call = %q, want job identity", calls[1])
	}
}

func TestSessionOptionsSeamBuildsBothPaths(t *testing.T) {
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform (POSIX host scripts cannot execute here)")
	}
	st := newSQLiteJobStore(t)
	tenant := uuid.New()
	ctx := context.Background()
	if created, err := st.CreateTenantReport(ctx, tenant, "seam"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	session := uuid.New()
	source := &seamPolicySource{}
	var events []hostexec.Event
	builder, _ := seamBuilder(t, tenant, source, func(ev hostexec.Event) { events = append(events, ev) })
	var calls []string
	var muLock = make(chan struct{}, 1)
	recordCall := func(ctx context.Context, sessionID uuid.UUID) {
		muLock <- struct{}{}
		defer func() { <-muLock }()
		identity, found := bashbridge.SessionIdentityFromContext(ctx)
		label := "no-identity"
		if found {
			label = identity.SessionID.String()
			if identity.JobID != "" {
				label += " job=" + identity.JobID
			}
		}
		calls = append(calls, sessionID.String()+" "+label)
	}
	runner := builder
	optionsFor := func(ctx context.Context, tenantID, sessionID uuid.UUID) (bashbridge.SessionOptions, error) {
		recordCall(ctx, sessionID)
		return runner.SessionOptions(ctx, tenantID, sessionID)
	}
	manager, err := New(Options{
		Store:          st,
		Bridge:         bashbridge.New(bashbridge.Config{Commands: bashbridge.NewJobCommands(nil)}),
		TenantID:       tenant,
		SweepInterval:  time.Hour,
		SessionOptions: optionsFor,
	})
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}
	if err := manager.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(manager.Close)

	// Foreground (sync) path: identity on the context (the bash backend stamps it),
	// host node runs, virtual ls works.
	syncCtx := bashbridge.WithSessionIdentity(ctx, bashbridge.SessionIdentity{
		TenantID: tenant, SessionID: session, TaskID: "task-1", CallID: "call-1",
	})
	syncResult, err := manager.Run(syncCtx, tenant, session, RunRequest{Command: "node --version; ls"})
	if err != nil {
		t.Fatalf("sync run: %v", err)
	}
	if syncResult.Status != store.BashJobExited || syncResult.ExitCode == nil || *syncResult.ExitCode != 0 {
		t.Fatalf("sync result = %+v stdout=%+v stderr=%+v", syncResult, syncResult.Stdout, syncResult.Stderr)
	}
	if !strings.Contains(syncResult.Stdout.Head, "node-version-1") {
		t.Fatalf("sync path did not run host node: %q", syncResult.Stdout.Head)
	}

	// Background path: timeout > 0 builds its own session through the same seam;
	// the job identity is stamped.
	jobResult, err := manager.Run(syncCtx, tenant, session, RunRequest{Command: "git --version", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("background run: %v", err)
	}
	if jobResult.JobID == nil {
		t.Fatalf("background result has no job id: %+v", jobResult)
	}
	view := waitTerminal(t, manager, tenant, *jobResult.JobID, 10*time.Second)
	if view.Status != store.BashJobExited {
		t.Fatalf("job status = %s reason=%s", view.Status, view.Reason)
	}
	if !strings.Contains(view.Stdout.Head, "git version 2.0") {
		t.Fatalf("background path did not run host git: %q", view.Stdout.Head)
	}
	if len(calls) != 2 {
		t.Fatalf("SessionOptions seam calls = %d, want 2 (sync + job): %v", len(calls), calls)
	}
	if !strings.Contains(calls[0], session.String()) {
		t.Fatalf("sync seam call = %q, want tenant session", calls[0])
	}
	if !strings.Contains(calls[1], "job="+jobResult.JobID.String()) {
		t.Fatalf("background seam call = %q, want job identity", calls[1])
	}
	// Audit attributed both commands; the background job audit carries its job id.
	foundJobAudit := false
	for _, event := range events {
		if event.Event == hostexec.EventHostCommand && event.JobID == jobResult.JobID.String() && event.Subject == "git" {
			foundJobAudit = true
		}
	}
	if !foundJobAudit {
		t.Fatalf("background job audit lacks job id attribution: %+v", events)
	}
}

func TestSessionOptionsSeamDenyAppliesToBothPaths(t *testing.T) {
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform (POSIX host scripts cannot execute here)")
	}
	st := newSQLiteJobStore(t)
	tenant := uuid.New()
	ctx := context.Background()
	if created, err := st.CreateTenantReport(ctx, tenant, "seam-deny"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	session := uuid.New()
	source := &seamPolicySource{set: true, policy: access.PermissionPolicy{
		TenantID: tenant, Kind: access.PolicyKindShellHostExec,
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}},
	}}
	var events []hostexec.Event
	builder, _ := seamBuilder(t, tenant, source, func(ev hostexec.Event) { events = append(events, ev) })
	manager, err := New(Options{
		Store:          st,
		Bridge:         bashbridge.New(bashbridge.Config{Commands: bashbridge.NewJobCommands(nil)}),
		TenantID:       tenant,
		SweepInterval:  time.Hour,
		SessionOptions: builder.SessionOptions,
	})
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}
	if err := manager.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(manager.Close)

	syncCtx := bashbridge.WithSessionIdentity(ctx, bashbridge.SessionIdentity{TenantID: tenant, SessionID: session, CallID: "call-deny"})
	syncResult, err := manager.Run(syncCtx, tenant, session, RunRequest{Command: "vite"})
	if err != nil {
		t.Fatalf("sync run: %v", err)
	}
	if strings.Contains(syncResult.Stdout.Head, "vite-ok") || strings.Contains(syncResult.Stdout.Tail, "vite-ok") {
		t.Fatalf("foreground denied vite ran: %+v", syncResult)
	}
	if syncResult.ExitCode == nil || *syncResult.ExitCode != 126 {
		t.Fatalf("foreground denied vite exit = %v, want 126", syncResult.ExitCode)
	}

	jobResult, err := manager.Run(syncCtx, tenant, session, RunRequest{Command: "vite", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("background run: %v", err)
	}
	if jobResult.JobID == nil {
		t.Fatalf("no job id: %+v", jobResult)
	}
	view := waitTerminal(t, manager, tenant, *jobResult.JobID, 10*time.Second)
	if strings.Contains(view.Stdout.Head, "vite-ok") || strings.Contains(view.Stdout.Tail, "vite-ok") {
		t.Fatalf("background denied vite ran: %+v", view)
	}
	// The denial audit names the job for the background path.
	deniedJob := false
	deniedSync := false
	for _, event := range events {
		if event.Event == hostexec.EventHostExecDenied && event.Subject == "vite" {
			if event.JobID == jobResult.JobID.String() {
				deniedJob = true
			}
			if event.JobID == "" {
				deniedSync = true
			}
		}
	}
	if !deniedJob || !deniedSync {
		t.Fatalf("denial audit attribution = sync:%v job:%v events=%+v", deniedSync, deniedJob, events)
	}
}

func TestSessionOptionsSeamErrorFailsClosed(t *testing.T) {
	st := newSQLiteJobStore(t)
	tenant := uuid.New()
	ctx := context.Background()
	if created, err := st.CreateTenantReport(ctx, tenant, "seam-error"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	manager, err := New(Options{
		Store:         st,
		TenantID:      tenant,
		SweepInterval: time.Hour,
		SessionOptions: func(context.Context, uuid.UUID, uuid.UUID) (bashbridge.SessionOptions, error) {
			return bashbridge.SessionOptions{}, errors.New("seam refused (test)")
		},
	})
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}
	if err := manager.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(manager.Close)

	session := uuid.New()
	syncCtx := bashbridge.WithSessionIdentity(ctx, bashbridge.SessionIdentity{TenantID: tenant, SessionID: session, CallID: "call-error"})
	_, err = manager.Run(syncCtx, tenant, session, RunRequest{Command: "true"})
	if err == nil || !strings.Contains(err.Error(), "seam refused") {
		t.Fatalf("sync seam error = %v, want the refused session error (fail closed)", err)
	}
	// Background path: the seam error fails the job (no session, no execution).
	jobResult, err := manager.Run(syncCtx, tenant, session, RunRequest{Command: "true", Timeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("background run: %v", err)
	}
	if jobResult.JobID == nil {
		t.Fatalf("no job id: %+v", jobResult)
	}
	view := waitTerminal(t, manager, tenant, *jobResult.JobID, 10*time.Second)
	if view.Status != store.BashJobFailed || view.Reason == "" {
		t.Fatalf("background seam error status = %+v, want failed with reason", view)
	}
}

func writeHostTestScript(t *testing.T, dir, name, body string) error {
	t.Helper()
	return os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0o755)
}

// TestHostCommandTimeoutMovesToBackgroundAndExplicitKillStopsIt proves the
// timeout-to-background contract for a host executable: the tool-level timeout
// returns the job id while the host process keeps running in the job goroutine,
// and only an explicit Kill cancels it (process group killed, no orphan).
func TestHostCommandTimeoutMovesToBackgroundAndExplicitKillStopsIt(t *testing.T) {
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform")
	}
	st := newSQLiteJobStore(t)
	tenant := uuid.New()
	ctx := context.Background()
	if created, err := st.CreateTenantReport(ctx, tenant, "seam-timeout"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	session := uuid.New()
	root := t.TempDir()
	pidFile := filepath.Join(t.TempDir(), "host.pid")
	marker := filepath.Join(t.TempDir(), "finished")
	// The host command writes its pid, waits ~0.4s then writes the marker. With a
	// 100ms tool timeout it must continue as a background job to completion.
	writeHostTestScript(t, root, "slowhost", `echo $$ > "`+pidFile+`"
i=0
while [ $i -lt 200000 ]; do i=$((i+1)); done
echo done > "`+marker+`"
`)
	pidFile2 := filepath.Join(t.TempDir(), "long.pid")
	writeHostTestScript(t, root, "longhost", `echo $$ > "`+pidFile2+`"
while :; do :; done
`)
	resolver := hostcmd.NewResolver([]string{root}, nil)
	runner := hostcmd.NewRunner(hostcmd.RunnerOptions{Resolver: resolver, ScratchRoot: t.TempDir()})
	source := &seamPolicySource{}
	builder := hostexec.NewBuilder(hostexec.SessionBuilderOptions{
		Source:     source,
		Principals: seamPrincipals{principal: hostexec.SessionPrincipal{TenantID: tenant}},
		Resolver:   resolver,
		Runner:     runner,
	})
	manager, err := New(Options{
		Store:          st,
		Bridge:         bashbridge.New(bashbridge.Config{Commands: bashbridge.NewJobCommands(nil)}),
		TenantID:       tenant,
		SweepInterval:  time.Hour,
		SessionOptions: builder.SessionOptions,
	})
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}
	if err := manager.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(manager.Close)
	syncCtx := bashbridge.WithSessionIdentity(ctx, bashbridge.SessionIdentity{TenantID: tenant, SessionID: session, CallID: "call-timeout"})
	result, err := manager.Run(syncCtx, tenant, session, RunRequest{Command: "slowhost", Timeout: 100 * time.Millisecond})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !result.TimedOut || result.JobID == nil {
		t.Fatalf("timeout result = %+v, want timedOut with job id", result)
	}
	// The job keeps running: the marker appears without any further trigger.
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(marker); err == nil && strings.TrimSpace(string(data)) == "done" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if data, err := os.ReadFile(marker); err != nil || strings.TrimSpace(string(data)) != "done" {
		t.Fatalf("timed-out host command did not continue to completion: data=%q err=%v", data, err)
	}
	view := waitTerminal(t, manager, tenant, *result.JobID, 10*time.Second)
	if view.Status != store.BashJobExited || (view.ExitCode == nil || *view.ExitCode != 0) {
		t.Fatalf("timed-out host job terminal = %+v", view)
	}

	// Explicit kill of a long-running host job terminates the process group.
	result2, err := manager.Run(syncCtx, tenant, session, RunRequest{Command: "longhost", Timeout: 100 * time.Millisecond})
	if err != nil {
		t.Fatalf("run long: %v", err)
	}
	if result2.JobID == nil {
		t.Fatalf("no job id: %+v", result2)
	}
	var hostPID int
	pidDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(pidDeadline) && hostPID == 0 {
		if data, err := os.ReadFile(pidFile2); err == nil {
			var parsed int
			if _, scanErr := fmtSscan(strings.TrimSpace(string(data)), &parsed); scanErr == nil {
				hostPID = parsed
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if hostPID == 0 {
		t.Fatal("host process did not write its pid")
	}
	killed, err := manager.Kill(ctx, tenant, *result2.JobID)
	if err != nil {
		t.Fatalf("kill: %v", err)
	}
	if killed.Status != store.BashJobCanceled {
		t.Fatalf("killed job status = %s, want canceled", killed.Status)
	}
	// No surviving host process.
	aliveDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(aliveDeadline) {
		if !hostProcAlive(hostPID) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("host process %d survived explicit kill", hostPID)
}

// TestSessionOptionsSeamUsesExplicitSessionWithoutContextIdentity covers the
// explicit-session seam contract (change keel-bash-host-exec, #621; review
// B-P1): a caller that passes a non-nil session id but no ambient context
// identity still builds through the seam with that session, instead of a zero
// session. The ambient identity is only a fallback for a nil session id.
func TestSessionOptionsSeamUsesExplicitSessionWithoutContextIdentity(t *testing.T) {
	st := newSQLiteJobStore(t)
	tenant := uuid.New()
	ctx := context.Background()
	if created, err := st.CreateTenantReport(ctx, tenant, "seam-explicit"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	session := uuid.New()
	var calls []uuid.UUID
	manager, err := New(Options{
		Store:         st,
		TenantID:      tenant,
		SweepInterval: time.Hour,
		SessionOptions: func(_ context.Context, _, sessionID uuid.UUID) (bashbridge.SessionOptions, error) {
			calls = append(calls, sessionID)
			return bashbridge.SessionOptions{}, nil
		},
	})
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}
	if err := manager.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(manager.Close)

	// No WithSessionIdentity on the context: the explicit argument is the only
	// session source.
	if _, err := manager.Run(ctx, tenant, session, RunRequest{Command: "echo explicit-ok"}); err != nil {
		t.Fatalf("sync run: %v", err)
	}
	jobResult, err := manager.Run(ctx, tenant, session, RunRequest{Command: "echo explicit-job", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("background run: %v", err)
	}
	if jobResult.JobID == nil {
		t.Fatalf("background result has no job id: %+v", jobResult)
	}
	waitTerminal(t, manager, tenant, *jobResult.JobID, 10*time.Second)
	if len(calls) != 2 {
		t.Fatalf("seam calls = %d, want 2: %v", len(calls), calls)
	}
	for i, got := range calls {
		if got != session {
			t.Fatalf("seam call %d session = %s, want explicit %s", i, got, session)
		}
	}
}

// TestCancelSessionKillsBackgroundHostJobPromptly covers review A-P3-6 at the
// manager seam the archive hook now calls: CancelSession cancels a background
// host job's process group and returns promptly instead of waiting for the
// command to end.
func TestCancelSessionKillsBackgroundHostJobPromptly(t *testing.T) {
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform")
	}
	st := newSQLiteJobStore(t)
	tenant := uuid.New()
	ctx := context.Background()
	if created, err := st.CreateTenantReport(ctx, tenant, "seam-cancel-session"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	session := uuid.New()
	root := t.TempDir()
	pidFile := filepath.Join(t.TempDir(), "host.pid")
	writeHostTestScript(t, root, "longhost", `echo $$ > "`+pidFile+`"
while :; do :; done
`)
	resolver := hostcmd.NewResolver([]string{root}, nil)
	runner := hostcmd.NewRunner(hostcmd.RunnerOptions{Resolver: resolver, ScratchRoot: t.TempDir()})
	builder := hostexec.NewBuilder(hostexec.SessionBuilderOptions{
		Source:     &seamPolicySource{},
		Principals: seamPrincipals{principal: hostexec.SessionPrincipal{TenantID: tenant}},
		Resolver:   resolver,
		Runner:     runner,
	})
	manager, err := New(Options{
		Store:          st,
		Bridge:         bashbridge.New(bashbridge.Config{Commands: bashbridge.NewJobCommands(nil)}),
		TenantID:       tenant,
		SweepInterval:  time.Hour,
		SessionOptions: builder.SessionOptions,
	})
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}
	if err := manager.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(manager.Close)
	syncCtx := bashbridge.WithSessionIdentity(ctx, bashbridge.SessionIdentity{TenantID: tenant, SessionID: session, CallID: "call-cancel-session"})
	result, err := manager.Run(syncCtx, tenant, session, RunRequest{Command: "longhost", Timeout: 100 * time.Millisecond})
	if err != nil || result.JobID == nil {
		t.Fatalf("run: %v %#v", err, result)
	}
	var hostPID int
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && hostPID == 0 {
		if data, err := os.ReadFile(pidFile); err == nil {
			var parsed int
			if _, scanErr := fmtSscan(strings.TrimSpace(string(data)), &parsed); scanErr == nil {
				hostPID = parsed
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if hostPID == 0 {
		t.Fatal("host process did not write its pid")
	}
	started := time.Now()
	canceled, err := manager.CancelSession(ctx, tenant, session)
	if err != nil {
		t.Fatalf("cancel session: %v", err)
	}
	if canceled != 1 {
		t.Fatalf("CancelSession canceled %d jobs, want 1", canceled)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("CancelSession took %s; the host process was not killed promptly", elapsed)
	}
	view, err := manager.Status(ctx, tenant, *result.JobID)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if view.Status != store.BashJobCanceled || view.Reason != ReasonSessionDeleted {
		t.Fatalf("job after CancelSession = %+v", view)
	}
	aliveDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(aliveDeadline) {
		if !hostProcAlive(hostPID) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("host process %d survived CancelSession", hostPID)
}
