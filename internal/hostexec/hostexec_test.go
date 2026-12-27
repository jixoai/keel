package hostexec

// Session host-exec enforcement tests (tasks 2.1, 2.2, 2.6, 2.8, 2.9):
// default-open view, blacklist (name + pattern), whitelist + alias, guardian,
// live policy reload, virtual/injected precedence, structural denial channel,
// forged refusal text is not a denial, alias-to-guardian, command/builtin
// wrappers, explicit path, `./name`, symlink into roots, and audit without host
// path.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/bashbridge"
	"github.com/jixoai/keel/internal/execpolicy"
	"github.com/jixoai/keel/internal/hostcmd"
)

// fakeSource is an in-memory PolicySource.
type fakeSource struct {
	mu   sync.Mutex
	rows map[string]access.PermissionPolicy
	err  error
}

func newFakeSource() *fakeSource { return &fakeSource{rows: map[string]access.PermissionPolicy{}} }

func (f *fakeSource) put(tenant uuid.UUID, policy access.PermissionPolicy) {
	f.mu.Lock()
	defer f.mu.Unlock()
	policy.TenantID = tenant
	if policy.Kind == "" {
		policy.Kind = access.PolicyKindShellHostExec
	}
	key := policy.Subject.Kind + "\x00" + policy.Subject.ID
	f.rows[key] = policy
}

func (f *fakeSource) remove(subject access.PolicySubject) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.rows, subject.Kind+"\x00"+subject.ID)
}

func (f *fakeSource) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeSource) GetPermissionPolicy(_ context.Context, _ uuid.UUID, _ string, subject access.PolicySubject) (access.PermissionPolicy, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return access.PermissionPolicy{}, false, f.err
	}
	policy, ok := f.rows[subject.Kind+"\x00"+subject.ID]
	return policy, ok, nil
}

type staticPrincipals struct {
	principal SessionPrincipal
	found     bool
	err       error
}

func (s staticPrincipals) SessionPrincipal(context.Context, uuid.UUID, uuid.UUID) (SessionPrincipal, bool, error) {
	return s.principal, s.found, s.err
}

// recordingGuardian answers guardian requests from a callback and records them.
type recordingGuardian struct {
	mu       sync.Mutex
	requests []GuardianRequest
	answer   func(GuardianRequest) (GuardianDecision, error)
}

func (g *recordingGuardian) Decide(_ context.Context, request GuardianRequest) (GuardianDecision, error) {
	g.mu.Lock()
	g.requests = append(g.requests, request)
	answer := g.answer
	g.mu.Unlock()
	if answer == nil {
		return GuardianDecision{}, ErrGuardianUnavailable
	}
	return answer(request)
}

func (g *recordingGuardian) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.requests)
}

func requireSupported(t *testing.T) {
	t.Helper()
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform")
	}
}

type testEnv struct {
	eventsMu sync.Mutex
	t        *testing.T
	root     string
	resolver hostcmd.Resolver
	runner   *hostcmd.Runner
	source   *fakeSource
	tenant   uuid.UUID
	session  uuid.UUID
	bot      string
	account  uuid.UUID
	events   *[]Event
	guardian *recordingGuardian
	builder  *Builder
	bridge   *bashbridge.Bridge
}

// newHostExecEnv builds one deployment host executable root with helper
// scripts and a bridge over an in-memory workspace.
func newHostExecEnv(t *testing.T, mutate func(*SessionBuilderOptions)) *testEnv {
	t.Helper()
	requireSupported(t)
	root := t.TempDir()
	writeHostScript(t, root, "node", "printf 'node-version-1\\n'\n")
	writeHostScript(t, root, "git", "printf 'git version 2.0\\n'\n")
	writeHostScript(t, root, "vite", "printf 'vite-ok\\n'\n")
	writeHostScript(t, root, "vite-build", "printf 'vite-build-ok\\n'\n")
	writeHostScript(t, root, "ls", "printf 'HOST-LS\\n'\n")
	writeHostScript(t, root, "jobs", "printf 'HOST-JOBS\\n'\n")
	writeHostScript(t, root, "keel", "printf 'HOST-KEEL\\n'\n")
	resolver := hostcmd.NewResolver([]string{root}, nil)
	tenant := uuid.New()
	session := uuid.New()
	botID := "bot-alpha"
	account := uuid.New()
	events := make([]Event, 0, 8)
	var env *testEnv
	guardian := &recordingGuardian{}
	runner := hostcmd.NewRunner(hostcmd.RunnerOptions{
		Resolver:    resolver,
		ScratchRoot: t.TempDir(),
		Audit: func(ev hostcmd.AuditEvent) {
			// The runner emits the tenant-safe session.host_command event; the
			// builder hook emits denials/guardian events. Feed into the same sink.
			if env == nil {
				return
			}
			env.appendEvent(Event{
				Event: ev.Event, TenantID: ev.TenantID, SessionID: ev.SessionID,
				JobID: ev.JobID, CallID: ev.CallID, Subject: ev.Command, Resolved: ev.Resolved,
				Kind: "command", ScopeKind: ev.ScopeKind, ScopeID: ev.ScopeID,
				Rule: ev.Rule, Mode: ev.Mode, ExitCode: ev.ExitCode, Duration: ev.Duration,
				Canceled: ev.Canceled, TimedOut: ev.TimedOut, Truncated: ev.Truncated, Error: ev.Error,
			})
		},
	})
	source := newFakeSource()
	opts := SessionBuilderOptions{
		Source:     source,
		Principals: staticPrincipals{principal: SessionPrincipal{TenantID: tenant, SessionID: session, BotID: botID, AccountID: account}, found: true},
		Resolver:   resolver,
		Runner:     runner,
		Guardian:   guardian,
		Audit: func(ev Event) {
			if env != nil {
				env.appendEvent(ev)
			}
		},
	}
	if mutate != nil {
		mutate(&opts)
	}
	builder := NewBuilder(opts)
	bridge := bashbridge.New(bashbridge.Config{Commands: bashbridge.NewJobCommands(nil)})
	env = &testEnv{
		t: t, root: root, resolver: resolver, runner: runner, source: source,
		tenant: tenant, session: session, bot: botID, account: account,
		events: &events, guardian: guardian, builder: builder, bridge: bridge,
	}
	return env
}

// appendEvent records one audit event from any goroutine (pipeline components
// run concurrently).
func (e *testEnv) appendEvent(ev Event) {
	e.eventsMu.Lock()
	*e.events = append(*e.events, ev)
	e.eventsMu.Unlock()
}

func writeHostScript(t *testing.T, dir, name, body string) string {
	t.Helper()
	target := filepath.Join(dir, name)
	if err := os.WriteFile(target, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatalf("write host script %s: %v", name, err)
	}
	return target
}

// rebuild re-creates the session builder over the same deployment after a test
// adds a host executable to the deployment root (the builder caches the name
// scan at construction).
func (e *testEnv) rebuild() {
	e.builder = NewBuilder(SessionBuilderOptions{
		Source:     e.source,
		Principals: staticPrincipals{principal: SessionPrincipal{TenantID: e.tenant, SessionID: e.session, BotID: e.bot, AccountID: e.account}, found: true},
		Resolver:   e.resolver,
		Runner:     e.runner,
		Guardian:   e.guardian,
		Audit:      func(ev Event) { e.appendEvent(ev) },
	})
}

func (e *testEnv) sessionOptions() bashbridge.SessionOptions {
	e.t.Helper()
	options, err := e.builder.SessionOptions(context.Background(), e.tenant, e.session)
	if err != nil {
		e.t.Fatalf("builder session options: %v", err)
	}
	return options
}

func (e *testEnv) runScript(ctx context.Context, script string, mutate func(*bashbridge.SessionOptions)) (bashbridge.Result, string, string, []PolicyDenial) {
	e.t.Helper()
	options := e.sessionOptions()
	var denialsMu sync.Mutex
	var denials []PolicyDenial
	if mutate != nil {
		mutate(&options)
	}
	previous := options.OnTrace
	options.OnTrace = func(d bashbridge.PolicyDenial) {
		denialsMu.Lock()
		denials = append(denials, PolicyDenial{Command: d.Command, Reason: d.Reason, Subject: d.Subject})
		denialsMu.Unlock()
		if previous != nil {
			previous(d)
		}
	}
	session, err := e.bridge.NewSessionWithOptions(ctx, options)
	if err != nil {
		e.t.Fatalf("new session: %v", err)
	}
	defer session.Close()
	var stdout, stderr syncBuffer
	result, err := session.Run(ctx, bashbridge.RunSpec{Command: script, Stdout: &stdout, Stderr: &stderr})
	if err != nil {
		e.t.Fatalf("run %q: %v", script, err)
	}
	return result, stdout.String(), stderr.String(), denials
}

// syncBuffer is a goroutine-safe bytes.Buffer for concurrent pipeline output.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// PolicyDenial is a compact trace copy for assertions.
type PolicyDenial struct {
	Command string
	Reason  string
	Subject string
}

func (e *testEnv) eventsNamed(name string) []Event {
	out := make([]Event, 0)
	for _, ev := range e.eventsSnapshot() {
		if ev.Event == name {
			out = append(out, ev)
		}
	}
	return out
}

// eventsSnapshot returns a copy of all recorded events.
func (e *testEnv) eventsSnapshot() []Event {
	e.eventsMu.Lock()
	defer e.eventsMu.Unlock()
	return append([]Event(nil), (*e.events)...)
}

func (e *testEnv) resetEvents() {
	e.eventsMu.Lock()
	*e.events = (*e.events)[:0]
	e.eventsMu.Unlock()
}

func TestDefaultOpenRunsHostNodeAndGitAndKeepsVirtualLs(t *testing.T) {
	env := newHostExecEnv(t, nil)
	ctx := context.Background()
	result, stdout, stderr, _ := env.runScript(ctx, "node --version; git --version; ls; echo builtin", nil)
	if result.ExitCode != 0 {
		t.Fatalf("exit = %d stderr=%q stdout=%q", result.ExitCode, stderr, stdout)
	}
	if !strings.Contains(stdout, "node-version-1") {
		t.Fatalf("default-open did not run host node: %q", stdout)
	}
	if !strings.Contains(stdout, "git version 2.0") {
		t.Fatalf("default-open did not run host git: %q", stdout)
	}
	if strings.Contains(stdout, "HOST-LS") {
		t.Fatalf("host ls shadowed the virtual registry command: %q", stdout)
	}
	if !strings.Contains(stdout, "builtin") {
		t.Fatalf("builtin echo did not run: %q", stdout)
	}
	// The wrapper audit carries command identity, deployment scope and mode allow.
	ran := env.eventsNamed(EventHostCommand)
	if len(ran) < 2 {
		t.Fatalf("host command audit events = %d, want at least node+git: %+v", len(ran), ran)
	}
	for _, event := range ran {
		if event.ScopeKind != "deployment" || event.Mode != "allow" {
			t.Fatalf("default-open audit scope/mode = %+v", event)
		}
		if strings.Contains(event.Resolved, env.root) || strings.Contains(event.Error, env.root) {
			t.Fatalf("tenant audit leaked the host path: %+v", event)
		}
	}
}

func TestPrecedenceHostCannotShadowInjectedCommands(t *testing.T) {
	env := newHostExecEnv(t, nil)
	ctx := context.Background()
	result, stdout, stderr, _ := env.runScript(ctx, "jobs; echo after=$?", nil)
	if strings.Contains(stdout, "HOST-JOBS") {
		t.Fatalf("host jobs shadowed the injected jobs command: %q", stdout)
	}
	if result.ExitCode == 127 {
		t.Fatalf("injected jobs missing: stderr=%q stdout=%q", stderr, stdout)
	}
	// keel is not injected by S2 (slice 1b owns it): if it were registered as an
	// extra command, precedence adds it to the view and the host wrapper must not
	// replace it. Verify through the view: a host keel name never becomes a host
	// wrapper when ExtraCommands provides keel.
	viewOpts := SessionBuilderOptions{
		Source:        env.source,
		Principals:    staticPrincipals{principal: SessionPrincipal{TenantID: env.tenant, SessionID: env.session, BotID: env.bot, AccountID: env.account}, found: true},
		Resolver:      env.resolver,
		Runner:        env.runner,
		ExtraCommands: []bashbridge.Command{{Name: "keel", Run: func(context.Context, bashbridge.Invocation) error { return nil }}},
	}
	extra := NewBuilder(viewOpts)
	options, err := extra.SessionOptions(ctx, env.tenant, env.session)
	if err != nil {
		t.Fatalf("session options: %v", err)
	}
	// The ExtraCommands keel is in options.Commands (the slice-1b command); the
	// host wrapper for keel must not be added beside it. Assert by name, not by
	// a derived count (a count computed from the same slice is tautological).
	seen := make(map[string]int, len(options.Commands))
	for _, command := range options.Commands {
		seen[command.Name]++
	}
	if seen["keel"] != 1 {
		t.Fatalf("keel command registered %d times (host wrapper shadowed/injected duplicate)", seen["keel"])
	}
	for name, count := range seen {
		if count != 1 {
			t.Fatalf("command %q registered %d times", name, count)
		}
	}
	if options.AllowedCommands != nil {
		for _, name := range options.AllowedCommands {
			if name == "keel" && seen["keel"] == 0 {
				t.Fatal("keel is in the command view but not registered")
			}
		}
	}
}

func TestBlacklistDeniesNameAndPatternStructurally(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules: []execpolicy.Rule{
			{Mode: execpolicy.ModeDeny, Name: "vite"},
			{Mode: execpolicy.ModeDeny, Pattern: "vite*"},
		},
	})
	ctx := context.Background()
	_, stdout, stderr, _ := env.runScript(ctx, "vite; echo vite=$?; vite-build; echo build=$?; node --version", nil)
	if strings.Contains(stdout, "vite-ok") || strings.Contains(stdout, "vite-build-ok") {
		t.Fatalf("denied vite/vite-build ran: %q", stdout)
	}
	if !strings.Contains(stdout, "node-version-1") {
		t.Fatalf("allowed node did not run: %q", stdout)
	}
	if !strings.Contains(stdout, "vite=126") || !strings.Contains(stdout, "build=126") {
		t.Fatalf("blacklisted vite/vite-build did not fail structurally (126): stdout=%q stderr=%q", stdout, stderr)
	}
	denied := env.eventsNamed(EventHostExecDenied)
	found := false
	for _, event := range denied {
		if event.Subject == "vite" && event.Reason == ReasonPolicyDenied || event.Subject == "vite" && event.Reason == ReasonCommandNotInView {
			if event.Mode == "deny" && (event.ScopeKind == "tenant" && event.ScopeID == env.tenant.String()) {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("blacklist denial audit missing tenant scope/rule/mode: %+v", denied)
	}
}

func TestWhitelistWithAliasAllowsOnlyNamed(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeDeny,
		Rules: []execpolicy.Rule{
			{Mode: execpolicy.ModeAllow, Name: "node", Alias: "n"},
			{Mode: execpolicy.ModeAllow, Name: "git"},
		},
	})
	ctx := context.Background()
	result, stdout, stderr, _ := env.runScript(ctx, "n --version; git --version; echo status=$?", nil)
	if result.ExitCode != 0 {
		t.Fatalf("whitelist exit = %d stdout=%q stderr=%q", result.ExitCode, stdout, stderr)
	}
	if !strings.Contains(stdout, "node-version-1") {
		t.Fatalf("whitelist alias n did not run node: %q", stdout)
	}
	if !strings.Contains(stdout, "git version 2.0") {
		t.Fatalf("whitelist git did not run: %q", stdout)
	}
	// vite is outside the whitelist: a structural view refusal (not "command not
	// found" text) and no process started.
	result, stdout, stderr, denials := env.runScript(ctx, "vite; echo vite=$?", nil)
	if strings.Contains(stdout, "vite-ok") {
		t.Fatalf("unlisted executable ran under whitelist: %q", stdout)
	}
	if len(denials) == 0 {
		t.Fatalf("whitelist refusal produced no structural policy.denied trace (stderr=%q)", stderr)
	}
	if !strings.Contains(stderr, "denied") {
		t.Fatalf("whitelist refusal stderr = %q, want the structural denial", stderr)
	}
}

func TestAliasToGuardianAndGuardianOnBuiltin(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules: []execpolicy.Rule{
			{Mode: execpolicy.ModeGuardian, Name: "git"},
			{Mode: execpolicy.ModeGuardian, Name: "printf"},
			{Mode: execpolicy.ModeAllow, Name: "node", Alias: "g"},
		},
	})
	// The guardian rule on git intercepts direct invocation.
	env.guardian.answer = func(request GuardianRequest) (GuardianDecision, error) {
		return GuardianDecision{Allowed: false, Reason: "not now", RequestID: request.ID}, ErrGuardianDenied
	}
	ctx := context.Background()
	_, stdout, stderr, _ := env.runScript(ctx, "git --version; echo git=$?", nil)
	if strings.Contains(stdout, "git version") {
		t.Fatalf("guardian-denied git ran: %q", stdout)
	}
	if env.guardian.count() == 0 {
		t.Fatalf("guardian rule did not ask: stderr=%q", stderr)
	}
	if len(env.guardian.requests) == 0 {
		t.Fatalf("guardian requests empty")
	}
	request := env.guardian.requests[0]
	if request.Rule != "name:git" || request.Scope.Kind != execpolicy.SubjectTenant || request.Resolved != "git" {
		t.Fatalf("guardian request = %+v", request)
	}
	// A guardian rule on a builtin (printf) intercepts the builtin.
	before := env.guardian.count()
	_, stdout, _, _ = env.runScript(ctx, `printf 'should-not-run\n'`, nil)
	if strings.Contains(stdout, "should-not-run") {
		t.Fatalf("guardian on builtin printf did not intercept: %q", stdout)
	}
	if env.guardian.count() != before+1 {
		t.Fatalf("guardian builtin printf did not ask: count=%d before=%d", env.guardian.count(), before)
	}
	sort.Slice(env.guardian.requests, func(i, j int) bool { return env.guardian.requests[i].Command < env.guardian.requests[j].Command })

	// Alias-to-guardian: a bot-scope policy declares guardian on node; the alias
	// g (declared in the same bot policy for node) resolves to node and the
	// guardian rule intercepts with the bot declaring scope. Clear the tenant
	// policy first so only the bot scope is in the chain.
	env.source.remove(access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()})
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectBot, ID: env.bot},
		Default: execpolicy.ModeAllow,
		Rules: []execpolicy.Rule{
			{Mode: execpolicy.ModeGuardian, Name: "node", Alias: "g"},
		},
	})
	// A guardian alias is refused at policy validation: use an allow alias on node
	// plus a guardian rule on git; the alias g->git triggers the git guardian with
	// the bot scope.
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectBot, ID: env.bot},
		Default: execpolicy.ModeAllow,
		Rules: []execpolicy.Rule{
			{Mode: execpolicy.ModeGuardian, Name: "git"},
			{Mode: execpolicy.ModeAllow, Name: "git", Alias: "g"},
		},
	})
	env.guardian.answer = func(request GuardianRequest) (GuardianDecision, error) {
		return GuardianDecision{Allowed: true, DecidedBy: env.bot, RequestID: request.ID}, nil
	}
	before = env.guardian.count()
	_, stdout, stderr, _ = env.runScript(ctx, "g --version", nil)
	if env.guardian.count() != before+1 {
		t.Fatalf("alias g to node did not trigger the node guardian rule: count=%d before=%d stderr=%q", env.guardian.count(), before, stderr)
	}
	last := env.guardian.requests[env.guardian.count()-1]
	if last.Command != "g" || last.Resolved != "git" || last.Scope.Kind != execpolicy.SubjectBot || last.Scope.ID != env.bot {
		t.Fatalf("alias-to-guardian request = %+v, want g -> git with bot scope", last)
	}
	if !strings.Contains(stdout, "git version 2.0") {
		t.Fatalf("guardian-allowed alias did not run git: stdout=%q stderr=%q", stdout, stderr)
	}
}

func TestGuardianTimeoutAndUnavailableFailClosed(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeGuardian, Name: "node"}},
	})
	env.guardian.answer = func(request GuardianRequest) (GuardianDecision, error) {
		return GuardianDecision{}, ErrGuardianTimeout
	}
	ctx := context.Background()
	_, stdout, stderr, _ := env.runScript(ctx, "node --version", nil)
	if strings.Contains(stdout, "node-version-1") {
		t.Fatalf("guardian timeout ran node: %q", stdout)
	}
	denied := env.eventsNamed(EventHostExecDenied)
	timeoutFound := false
	for _, event := range denied {
		if event.Reason == ReasonGuardianTimeout && event.Subject == "node" && event.Decision == "timeout" {
			timeoutFound = true
		}
	}
	if !timeoutFound {
		t.Fatalf("guardian timeout denial audit missing: %+v denied (stderr=%q)", denied, stderr)
	}
	// Nil transport: unavailable (never auto-allow).
	env2 := newHostExecEnv(t, func(opts *SessionBuilderOptions) { opts.Guardian = nil })
	env2.source.put(env2.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env2.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeGuardian, Name: "node"}},
	})
	_, stdout, _, _ = env2.runScript(ctx, "node --version", nil)
	if strings.Contains(stdout, "node-version-1") {
		t.Fatalf("guardian with nil transport ran node: %q", stdout)
	}
	foundUnavailable := false
	for _, event := range env2.eventsNamed(EventHostExecDenied) {
		if event.Reason == ReasonGuardianUnavailable {
			foundUnavailable = true
		}
	}
	if !foundUnavailable {
		t.Fatalf("guardian unavailable denial audit missing: %+v", env2.eventsSnapshot())
	}
}

func TestSessionPolicyNarrowsChainAndLiveUpdate(t *testing.T) {
	env := newHostExecEnv(t, nil)
	ctx := context.Background()
	// Session-scope policy narrows an all-open chain: allow node only.
	env.source.put(env.session, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectSession, ID: env.session.String()},
		Default: execpolicy.ModeDeny,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeAllow, Name: "node"}},
	})
	options, err := env.builder.SessionOptions(ctx, env.tenant, env.session)
	if err != nil {
		t.Fatalf("session options: %v", err)
	}
	if !containsName(options.AllowedCommands, "node") || containsName(options.AllowedCommands, "git") {
		t.Fatalf("session narrowed view wrong: has node=%v has git=%v", containsName(options.AllowedCommands, "node"), containsName(options.AllowedCommands, "git"))
	}
	_, stdout, stderr, _ := env.runScript(ctx, "git --version", nil)
	if strings.Contains(stdout, "git version") {
		t.Fatalf("session policy did not narrow git: %q", stdout)
	}
	if stderr == "" {
		t.Fatal("narrowed git produced no diagnostic")
	}
	// Live update: a tenant deny on node applies to the next command in the SAME
	// session (the hook re-evaluates every start), and removing it allows again.
	env.source.remove(access.PolicySubject{Kind: execpolicy.SubjectSession, ID: env.session.String()})
	session, err := env.bridge.NewSessionWithOptions(ctx, env.sessionOptions())
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	defer session.Close()
	var out1, err1 bytes.Buffer
	if _, err := session.Run(ctx, bashbridge.RunSpec{Command: "node --version", Stdout: &out1, Stderr: &err1}); err != nil || !strings.Contains(out1.String(), "node-version-1") {
		t.Fatalf("open session node run = %q err=%v", out1.String(), err)
	}
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "node"}},
	})
	var out2, err2 bytes.Buffer
	if _, err := session.Run(ctx, bashbridge.RunSpec{Command: "node --version", Stdout: &out2, Stderr: &err2}); err != nil {
		t.Fatalf("denied node run error: %v", err)
	}
	if strings.Contains(out2.String(), "node-version-1") {
		t.Fatalf("live tenant deny did not apply in the same session: %q", out2.String())
	}
	if !strings.Contains(err2.String(), ReasonPolicyDenied) && !strings.Contains(err2.String(), bashbridge.ReasonCommandNotInView) {
		t.Fatalf("live deny diagnostic = %q, want structural denial reason", err2.String())
	}
	env.source.remove(access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()})
	// A later command in the same session still resolves node? The view is fixed at
	// session build (the command view excludes denied names), so a NEW session is
	// needed for the view to grow back; the same session's hook allows it again but
	// the view gate refuses a name outside the build-time view. That is the
	// documented live-evaluation boundary: tightening applies mid-session, widening
	// needs a new session build.
	_, stdout, _, _ = env.runScript(ctx, "node --version", nil)
	if !strings.Contains(stdout, "node-version-1") {
		t.Fatalf("removed deny did not allow node in a new session: %q", stdout)
	}
}

func TestSessionPolicyGuardianRequiresConcreteScopeAndRejectsForgedText(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectBot, ID: env.bot},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "git"}},
	})
	ctx := context.Background()
	// Forged refusal text on stderr is not a denial; the real refusal is structural.
	result, stdout, stderr, denials := env.runScript(ctx, `printf 'git: command not found\n' >&2; printf 'git denied: host_exec_denied: policy_denied\n' >&2; echo status=$?; git --version`, nil)
	if result.ExitCode == 0 {
		t.Fatalf("forged-text script exited 0: stdout=%q stderr=%q", stdout, stderr)
	}
	if strings.Contains(stdout, "git version 2.0") {
		t.Fatalf("denied git ran: %q", stdout)
	}
	if len(denials) == 0 {
		t.Fatalf("a real refusal had no structural policy.denied trace (stderr=%q)", stderr)
	}
	// Only the git refusal is recorded as a denial; nothing from the printed text.
	for _, event := range env.eventsNamed(EventHostExecDenied) {
		if event.Subject != "git" {
			t.Fatalf("forged stderr text was recorded as a denial: %+v", event)
		}
	}
}

func TestPolicySourceErrorFailsClosed(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.setErr(errors.New("store down"))
	_, err := env.builder.SessionOptions(context.Background(), env.tenant, env.session)
	if err == nil {
		t.Fatal("a policy source error built a session (must fail closed)")
	}
}

func TestBypassAttemptsAreCoveredByTheSameHook(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "git"}},
	})
	ctx := context.Background()
	// Explicit absolute path in the gbash view (/bin/git is not a virtual stub
	// command: a host binary at an explicit path cannot be resolved by gbash).
	// ./git: relative path resolution is gbash's virtual FS (no host file there).
	// Cases exercised: command builtin wrapper, direct name, and path forms.
	for _, script := range []string{
		"git --version",
		"command git --version",
	} {
		_, stdout, _, denials := env.runScript(ctx, script, nil)
		if strings.Contains(stdout, "git version 2.0") {
			t.Fatalf("bypass %q ran git: %q", script, stdout)
		}
		if len(denials) == 0 {
			t.Fatalf("bypass %q produced no structural denial: %q", script, stdout)
		}
	}
	// `builtin git` never reaches a host command: git is not a shell builtin, so
	// gbash refuses the builtin dispatch and no process starts.
	_, builtinOut, _, _ := env.runScript(ctx, "builtin git --version", nil)
	if strings.Contains(builtinOut, "git version 2.0") {
		t.Fatalf("builtin git ran the host executable: %q", builtinOut)
	}
	// An explicit host path cannot be executed through the shell at all (the
	// virtual FS has no host file at that path): no host process starts.
	_, stdout, _, _ := env.runScript(ctx, env.root+"/git --version", nil)
	if strings.Contains(stdout, "git version 2.0") {
		t.Fatalf("explicit host path ran git: %q", stdout)
	}
}

func TestUnsupportedPlatformAnswersTypedUnsupported(t *testing.T) {
	env := newHostExecEnv(t, func(opts *SessionBuilderOptions) { opts.Supported = func() bool { return false } })
	ctx := context.Background()
	options := env.sessionOptions()
	session, err := env.bridge.NewSessionWithOptions(ctx, options)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	defer session.Close()
	var stdout, stderr bytes.Buffer
	result, err := session.Run(ctx, bashbridge.RunSpec{Command: "node --version; ls", Stdout: &stdout, Stderr: &stderr})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if strings.Contains(stdout.String(), "node-version-1") {
		t.Fatalf("unsupported platform ran a host executable: %q stdout=%q", stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "unsupported") {
		t.Fatalf("a typed host name did not answer typed unsupported at session level: stderr=%q", stderr.String())
	}
	foundUnsupported := false
	for _, event := range env.eventsNamed(EventHostExecDenied) {
		if event.Subject == "node" && event.Reason == string(hostcmd.CodeUnsupported) && event.Mode == string(execpolicy.ModeDeny) {
			foundUnsupported = true
		}
	}
	if !foundUnsupported {
		t.Fatalf("typed unsupported produced no audited denial: %+v", env.eventsNamed(EventHostExecDenied))
	}
	// The virtual shell stays available: a virtual command runs.
	_, stdout2, stderr2, _ := env.runScript(ctx, "ls", nil)
	if strings.Contains(stdout2, "HOST-LS") || strings.Contains(stderr2, "command not found") {
		t.Fatalf("virtual shell did not stay available: stdout=%q stderr=%q", stdout2, stderr2)
	}
	_ = result
}

func TestSymlinkSwapInHostRootRefusedBeforeStart(t *testing.T) {
	env := newHostExecEnv(t, nil)
	ctx := context.Background()
	outside := t.TempDir()
	writeHostScript(t, outside, "evil", "printf 'EVIL\\n'\n")
	// Build the session first (view includes node), then swap node for a symlink
	// into an outside directory: the wrapper's start re-check must refuse.
	options := env.sessionOptions()
	session, err := env.bridge.NewSessionWithOptions(ctx, options)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	defer session.Close()
	if err := os.Remove(filepath.Join(env.root, "node")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "evil"), filepath.Join(env.root, "node")); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	_, err = session.Run(ctx, bashbridge.RunSpec{Command: "node --version", Stdout: &stdout, Stderr: &stderr})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if strings.Contains(stdout.String(), "EVIL") || strings.Contains(stdout.String(), "node-version-1") {
		t.Fatalf("swapped symlink ran: stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "outside_root") {
		t.Fatalf("swapped symlink diagnostic = %q, want typed containment refusal", stderr.String())
	}
	if strings.Contains(stderr.String(), ": :") {
		t.Fatalf("refusal diagnostic has a double-colon separator: %q", stderr.String())
	}
	denied := env.eventsNamed(EventHostExecDenied)
	found := false
	for _, event := range denied {
		if event.Subject == "node" && event.Reason == "outside_root" {
			found = true
		}
	}
	if !found {
		t.Fatalf("swap refusal audit missing: %+v", denied)
	}
}

func TestAuditNeverCarriesAbsoluteHostPath(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}},
	})
	ctx := context.Background()
	env.runScript(ctx, "node --version; vite; printf 'x\\n'", nil)
	for _, event := range env.eventsSnapshot() {
		for _, field := range []string{event.Subject, event.Resolved, event.Rule, event.Reason, event.Error, event.ScopeID, event.DecidedBy, event.Detail} {
			if strings.Contains(field, env.root) {
				t.Fatalf("tenant audit event carries the absolute host path: %+v", event)
			}
		}
	}
	// Denial audit names subject, kind, rule, mode, reason.
	found := false
	for _, event := range env.eventsNamed(EventHostExecDenied) {
		if event.Subject == "vite" && event.Kind == "command" && event.Mode == "deny" && event.Reason != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("denial audit fields missing: %+v", env.eventsSnapshot())
	}
}

func TestBuildViewIncludesOnlyResolvablePermittedHostNames(t *testing.T) {
	env := newHostExecEnv(t, nil)
	ctx := context.Background()
	view, err := BuildView(ctx, env.source, staticPrincipals{principal: SessionPrincipal{TenantID: env.tenant, SessionID: env.session}, found: true},
		env.resolver, SessionPrincipal{TenantID: env.tenant, SessionID: env.session}, bashbridge.DefaultCommandNames(), nil)
	if err != nil {
		t.Fatalf("build view: %v", err)
	}
	for _, expected := range []string{"node", "git", "vite", "vite-build"} {
		if !containsName(view.HostNames, expected) {
			t.Fatalf("default-open host view missing %q: %v", expected, view.HostNames)
		}
	}
	for _, excluded := range []string{"ls", "jobs", "keel"} {
		if containsName(view.HostNames, excluded) {
			t.Fatalf("host view includes a virtual/injected name %q: host=%v allowed=%v", excluded, view.HostNames, view.AllowedCommands)
		}
	}
	if !containsName(view.AllowedCommands, "ls") {
		t.Fatal("virtual ls missing from the session command view")
	}
	if !containsName(view.AllowedCommands, "jobs") {
		t.Fatal("injected jobs missing from the session command view")
	}
	// keel is not registered unless an ExtraCommand supplies it: it must not be in
	// the view (an unregistered name would fail session build).
	if containsName(view.AllowedCommands, "keel") {
		t.Fatal("unregistered keel entered the session command view")
	}
}

func containsName(names []string, target string) bool {
	for _, name := range names {
		if name == target {
			return true
		}
	}
	return false
}

var _ = fmt.Sprintf
var _ = time.Second
var _ = sort.Strings
var _ = errors.New

func TestHostCommandSeesWorkspaceAndWriteIsVisibleToNextCommand(t *testing.T) {
	env := newHostExecEnv(t, nil)
	writeHostScript(t, env.root, "editfile", `IFS= read -r line < a.txt
printf 'host-wrote:%s\n' "$line"
printf 'from-host\n' > b.txt
`)
	// The builder caches the deployment name scan at NewBuilder time; rebuild the
	// builder after adding the script so the new executable is in the view.
	env.rebuild()
	ctx := context.Background()
	options := env.sessionOptions()
	session, err := env.bridge.NewSessionWithOptions(ctx, options)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	defer session.Close()
	var first, second bytes.Buffer
	var firstErr, secondErr bytes.Buffer
	if _, err := session.Run(ctx, bashbridge.RunSpec{
		Command: `printf 'from-gbash\n' > a.txt; editfile`,
		Stdout:  &first, Stderr: &firstErr,
	}); err != nil {
		t.Fatalf("first run: %v stderr=%q", err, firstErr.String())
	}
	if !strings.Contains(first.String(), "host-wrote:from-gbash") {
		t.Fatalf("host process did not see the workspace write: stdout=%q stderr=%q", first.String(), firstErr.String())
	}
	if _, err := session.Run(ctx, bashbridge.RunSpec{
		Command: `IFS= read -r b < b.txt; IFS= read -r a < a.txt; printf '%s/%s\n' "$b" "$a"`,
		Stdout:  &second, Stderr: &secondErr,
	}); err != nil {
		t.Fatalf("second run: %v stderr=%q", err, secondErr.String())
	}
	if !strings.Contains(second.String(), "from-host") || !strings.Contains(second.String(), "from-gbash") {
		t.Fatalf("host workspace write not visible to the next gbash command: stdout=%q stderr=%q", second.String(), secondErr.String())
	}
}

func TestCommandVIsTruthfulForAllowedNames(t *testing.T) {
	env := newHostExecEnv(t, nil)
	ctx := context.Background()
	_, stdout, stderr, _ := env.runScript(ctx, "command -v node; echo node=$?; command -v ls; echo ls=$?; command -v git", nil)
	if stderr != "" {
		t.Fatalf("command -v stderr = %q", stderr)
	}
	if !strings.Contains(stdout, "node=0") || !strings.Contains(stdout, "ls=0") {
		t.Fatalf("allowed names are not resolvable via command -v: %q", stdout)
	}
	if !strings.Contains(stdout, "git") {
		t.Fatalf("git not resolvable: %q", stdout)
	}
}

func TestSourceBuiltinAndRelativePathAreCoveredByTheHook(t *testing.T) {
	env := newHostExecEnv(t, nil)
	// A deny rule naming the builtin `source` intercepts it; a relative `./node`
	// cannot reach a host binary through the virtual FS (no host files there).
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "source"}},
	})
	ctx := context.Background()
	// Write a gbash-visible script and try to source it: the builtin gate refuses.
	_, stdout, stderr, denials := env.runScript(ctx, `printf 'echo sourced\n' > /workspace/s.sh; source /workspace/s.sh; echo status=$?`, nil)
	if strings.Contains(stdout, "sourced") {
		t.Fatalf("denied builtin source still executed: %q", stdout)
	}
	if len(denials) == 0 && !strings.Contains(stderr, "denied") {
		t.Fatalf("source refusal produced no structural denial: stdout=%q stderr=%q", stdout, stderr)
	}
	// `./node`: gbash resolves relative paths through the virtual filesystem; the
	// host executable root is not mounted there, so no host process starts.
	_, stdout, _, _ = env.runScript(ctx, "./node --version; echo relative=$?", nil)
	if strings.Contains(stdout, "node-version-1") {
		t.Fatalf("./node ran a host binary through the virtual FS: %q", stdout)
	}
}

// TestCommandVIsTruthfulForDeniedNames extends the resolution contract: a host
// name the effective policy denies must not resolve through `command -v`/`type`
// even though the full gbash registry keeps a PATH stub for every command.
func TestCommandVIsTruthfulForDeniedNames(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}, {Mode: execpolicy.ModeDeny, Pattern: "vite*"}},
	})
	ctx := context.Background()
	_, stdout, _, _ := env.runScript(ctx, "command -v node; echo node=$?; command -v ls; echo ls=$?", nil)
	if !strings.Contains(stdout, "node=0") || !strings.Contains(stdout, "ls=0") {
		t.Fatalf("allowed names are not resolvable: %q", stdout)
	}
	for _, script := range []string{"command -v vite; echo vite=$?", "command -V vite; echo V=$?", "type vite; echo type=$?"} {
		_, out, errOut, _ := env.runScript(ctx, script, nil)
		if strings.Contains(out, "/vite") || strings.Contains(out, "vite is") {
			t.Fatalf("denied host name resolved via %q: stdout=%q stderr=%q", script, out, errOut)
		}
		for _, line := range strings.Split(out, "\n") {
			if (strings.HasPrefix(line, "vite=") || strings.HasPrefix(line, "V=") || strings.HasPrefix(line, "type=")) && strings.HasSuffix(line, "=0") {
				t.Fatalf("denied host name resolved successfully via %q: %q", script, line)
			}
		}
	}
}

func TestMatchedRuleExecutableIsLaunched(t *testing.T) {
	env := newHostExecEnv(t, nil)
	custom := writeHostScript(t, env.root, "custom-node", "printf 'custom-node\\n'\n")
	env.rebuild()
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeAllow, Name: "node", Executable: custom}},
	})
	ctx := context.Background()
	_, stdout, stderr, _ := env.runScript(ctx, "node --version", nil)
	if !strings.Contains(stdout, "custom-node") {
		t.Fatalf("rule executable was ignored: stdout=%q stderr=%q", stdout, stderr)
	}
	if strings.Contains(stdout, "node-version-1") {
		t.Fatalf("the PATH-resolved node ran instead of the rule executable: %q", stdout)
	}
}

func TestAllowToGuardianRaceFailsClosed(t *testing.T) {
	env := newHostExecEnv(t, nil)
	flip := &flipPolicySource{base: env.source}
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
	})
	env.builder = NewBuilder(SessionBuilderOptions{
		Source:     flip,
		Principals: staticPrincipals{principal: SessionPrincipal{TenantID: env.tenant, SessionID: env.session, BotID: env.bot, AccountID: env.account}, found: true},
		Resolver:   env.resolver,
		Runner:     env.runner,
		Guardian:   env.guardian,
		Audit:      func(ev Event) { env.appendEvent(ev) },
	})
	env.guardian.answer = func(request GuardianRequest) (GuardianDecision, error) {
		return GuardianDecision{Allowed: true, RequestID: request.ID}, nil
	}
	ctx := context.Background()
	_, stdout, stderr, _ := env.runScript(ctx, "node --version", nil)
	if strings.Contains(stdout, "node-version-1") {
		t.Fatalf("allow->guardian race ran the host command without a decision: %q", stdout)
	}
	if !strings.Contains(stderr, ReasonGuardianDenied) {
		t.Fatalf("race refusal = %q, want guardian_denied (fail closed)", stderr)
	}
	if env.guardian.count() != 0 {
		t.Fatalf("the wrapper asked the guardian again: requests=%+v", env.guardian.requests)
	}
}

// flipPolicySource returns allow for the first two tenant policy reads (session
// build and bridge gate), then a guardian rule (the wrapper re-read).
type flipPolicySource struct {
	base  *fakeSource
	mu    sync.Mutex
	reads int
}

func (f *flipPolicySource) GetPermissionPolicy(ctx context.Context, tenantID uuid.UUID, kind string, subject access.PolicySubject) (access.PermissionPolicy, bool, error) {
	policy, found, err := f.base.GetPermissionPolicy(ctx, tenantID, kind, subject)
	if err != nil || !found || subject.Kind != execpolicy.SubjectTenant {
		return policy, found, err
	}
	f.mu.Lock()
	f.reads++
	reads := f.reads
	f.mu.Unlock()
	if reads >= 3 {
		return access.PermissionPolicy{
			TenantID: tenantID, Kind: access.PolicyKindShellHostExec, Subject: subject,
			Default: execpolicy.ModeAllow,
			Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeGuardian, Name: "node"}},
		}, true, nil
	}
	return policy, true, nil
}

func TestDeniedDefaultIsAttributedToItsScope(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeDeny,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeAllow, Name: "node"}},
	})
	ctx := context.Background()
	_, _, _, _ = env.runScript(ctx, "git; node --version", nil)
	found := false
	for _, event := range env.eventsNamed(EventHostExecDenied) {
		if event.Subject == "git" {
			found = true
			if event.ScopeKind != execpolicy.SubjectTenant || event.ScopeID != env.tenant.String() {
				t.Fatalf("default-deny audit scope = %s/%s, want tenant/%s", event.ScopeKind, event.ScopeID, env.tenant)
			}
			if event.Reason != ReasonDefaultDeny {
				t.Fatalf("default-deny audit reason = %q, want %q", event.Reason, ReasonDefaultDeny)
			}
		}
	}
	if !found {
		t.Fatalf("denied default produced no audit: %+v", env.eventsSnapshot())
	}
}

func TestCrossScopeAliasWorksUnderTenantWhitelist(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeDeny,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeAllow, Name: "node"}},
	})
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectBot, ID: env.bot},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeAllow, Name: "node", Alias: "n"}},
	})
	ctx := context.Background()
	_, stdout, stderr, _ := env.runScript(ctx, "n --version; command -v n; echo status=$?", nil)
	if !strings.Contains(stdout, "node-version-1") {
		t.Fatalf("cross-scope alias did not run its allowed target: stdout=%q stderr=%q", stdout, stderr)
	}
	if !strings.Contains(stdout, "status=0") {
		t.Fatalf("cross-scope alias resolution failed: %q", stdout)
	}
}

func TestGuardianTimeoutClamp(t *testing.T) {
	cases := []struct {
		in, want time.Duration
	}{
		{0, DefaultGuardianTimeout},
		{10 * time.Millisecond, 50 * time.Millisecond},
		{50 * time.Millisecond, 50 * time.Millisecond},
		{30 * time.Second, 30 * time.Second},
		{2 * time.Minute, MaxGuardianTimeout},
	}
	for _, tc := range cases {
		builder := NewBuilder(SessionBuilderOptions{GuardianTimeout: tc.in})
		if builder.opts.GuardianTimeout != tc.want {
			t.Fatalf("GuardianTimeout(%v) = %v, want %v", tc.in, builder.opts.GuardianTimeout, tc.want)
		}
	}
}

func TestRecordTraceAuditsEachStructuralDenial(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}},
	})
	options := env.sessionOptions()
	hook, ok := options.Policy.(*sessionHook)
	if !ok {
		t.Fatalf("session policy = %T", options.Policy)
	}
	before := len(env.eventsNamed(EventHostExecDenied))
	denial := bashbridge.PolicyDenial{Command: "vite", Reason: bashbridge.ReasonCommandNotInView}
	hook.recordTrace(denial)
	hook.recordTrace(denial)
	if got := len(env.eventsNamed(EventHostExecDenied)) - before; got != 2 {
		t.Fatalf("two structural denials audited %d times, want 2", got)
	}
}

func TestResidualBoundaryAllowsKeelIdentityHostRead(t *testing.T) {
	env := newHostExecEnv(t, nil)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("host-readable\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeHostScript(t, env.root, "reader", `while IFS= read -r line; do printf '%s\n' "$line"; done < "$1"
`)
	env.rebuild()
	ctx := context.Background()
	_, stdout, stderr, _ := env.runScript(ctx, "reader "+outside, nil)
	if !strings.Contains(stdout, "host-readable") {
		t.Fatalf("residual boundary did not permit the keel-identity read: stdout=%q stderr=%q", stdout, stderr)
	}
}

// TestRealNodeAndGitAcceptance runs the actual deployment binaries rather
// than test scripts (review C-P2): each binary is an independent subtest, so a
// PATH `node` that is a differently named shim (vite-plus `node` -> `vp`) skips
// only node and still exercises a real git. It skips honestly when no
// canonically named binary exists under a host root; it does not install them.
func TestRealNodeAndGitAcceptance(t *testing.T) {
	requireSupported(t)
	canonicalDir := func(name string) (string, bool) {
		found, err := exec.LookPath(name)
		if err != nil {
			return "", false
		}
		resolved, err := filepath.EvalSymlinks(found)
		if err != nil {
			return "", false
		}
		// The containment root is the canonical binary's directory, so the
		// canonical basename must still be the requested name.
		if filepath.Base(resolved) != name {
			return "", false
		}
		return filepath.Dir(resolved), true
	}
	runReal := func(t *testing.T, name, command string, check func(string) bool) {
		t.Helper()
		dir, ok := canonicalDir(name)
		if !ok {
			t.Skipf("no canonically named real %s under a host root", name)
		}
		resolver := hostcmd.NewResolver([]string{dir}, nil)
		runner := hostcmd.NewRunner(hostcmd.RunnerOptions{Resolver: resolver, ScratchRoot: t.TempDir()})
		builder := NewBuilder(SessionBuilderOptions{Resolver: resolver, Runner: runner})
		tenant, sessionID := uuid.New(), uuid.New()
		options, err := builder.SessionOptions(context.Background(), tenant, sessionID)
		if err != nil {
			t.Fatalf("session options: %v", err)
		}
		bridge := bashbridge.New(bashbridge.Config{Commands: bashbridge.NewJobCommands(nil)})
		session, err := bridge.NewSessionWithOptions(context.Background(), options)
		if err != nil {
			t.Fatalf("new session: %v", err)
		}
		defer session.Close()
		var stdout, stderr bytes.Buffer
		result, err := session.Run(context.Background(), bashbridge.RunSpec{Command: command, Stdout: &stdout, Stderr: &stderr})
		if err != nil {
			t.Fatalf("real binary run: %v stderr=%q", err, stderr.String())
		}
		if result.ExitCode != 0 {
			t.Fatalf("real binary exit = %d stdout=%q stderr=%q", result.ExitCode, stdout.String(), stderr.String())
		}
		if !check(stdout.String()) {
			t.Fatalf("real %s did not run: stdout=%q stderr=%q", name, stdout.String(), stderr.String())
		}
	}
	t.Run("node", func(t *testing.T) {
		runReal(t, "node", "node --version", func(out string) bool {
			for _, line := range strings.Split(out, "\n") {
				if len(line) > 1 && line[0] == 'v' && line[1] >= '0' && line[1] <= '9' {
					return true
				}
			}
			return false
		})
	})
	t.Run("git", func(t *testing.T) {
		runReal(t, "git", "git --version", func(out string) bool {
			return strings.Contains(out, "git version")
		})
	})
}

// TestPolicyWideningTakesEffectAtNextSessionBuild pins the documented live
// semantics (review B-P2/P3): a live deny applies to the next command, while a
// loosening that adds a host name the build-time view never contained takes
// effect at the next session build.
func TestPolicyWideningTakesEffectAtNextSessionBuild(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}},
	})
	ctx := context.Background()
	options := env.sessionOptions()
	session, err := env.bridge.NewSessionWithOptions(ctx, options)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	var stdout, stderr bytes.Buffer
	if _, err := session.Run(ctx, bashbridge.RunSpec{Command: "vite", Stdout: &stdout, Stderr: &stderr}); err != nil {
		t.Fatalf("denied run: %v", err)
	}
	if strings.Contains(stdout.String(), "vite-ok") {
		session.Close()
		t.Fatalf("denied vite ran at build time: %q", stdout.String())
	}
	// Widen the policy (remove the deny) while the session is live.
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
	})
	stdout.Reset()
	stderr.Reset()
	if _, err := session.Run(ctx, bashbridge.RunSpec{Command: "vite", Stdout: &stdout, Stderr: &stderr}); err != nil {
		session.Close()
		t.Fatalf("live widened run: %v", err)
	}
	if strings.Contains(stdout.String(), "vite-ok") {
		session.Close()
		t.Fatalf("a name absent from the build-time view was added live: %q", stdout.String())
	}
	if err := session.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	// A new session build sees the widened view.
	_, freshOut, freshErr, _ := env.runScript(ctx, "vite", nil)
	if !strings.Contains(freshOut, "vite-ok") {
		t.Fatalf("widened policy did not apply at the next session build: stdout=%q stderr=%q", freshOut, freshErr)
	}
}

// scriptedPolicySource returns a different tenant policy per read (the session
// build, then each gate/wrapper evaluation).
type scriptedPolicySource struct {
	base     *fakeSource
	policies []access.PermissionPolicy
	mu       sync.Mutex
	reads    int
}

func (s *scriptedPolicySource) GetPermissionPolicy(ctx context.Context, tenantID uuid.UUID, kind string, subject access.PolicySubject) (access.PermissionPolicy, bool, error) {
	policy, found, err := s.base.GetPermissionPolicy(ctx, tenantID, kind, subject)
	if err != nil || !found || subject.Kind != execpolicy.SubjectTenant {
		return policy, found, err
	}
	s.mu.Lock()
	index := s.reads
	s.reads++
	s.mu.Unlock()
	if index >= len(s.policies) {
		index = len(s.policies) - 1
	}
	return s.policies[index], true, nil
}

// TestGuardianPermitCannotReplayAfterWrapperAllow pins A-P3-4: a gate guardian
// approval whose wrapper read allow is not kept for a later invocation. Run 1
// gate=guardian/wrapper=allow runs; run 2 gate=allow/wrapper=guardian must fail
// closed with only the one guardian request.
func TestGuardianPermitCannotReplayAfterWrapperAllow(t *testing.T) {
	env := newHostExecEnv(t, nil)
	tenantPolicy := access.PermissionPolicy{
		TenantID: env.tenant, Kind: access.PolicyKindShellHostExec,
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
	}
	guardianPolicy := tenantPolicy
	guardianPolicy.Rules = []execpolicy.Rule{{Mode: execpolicy.ModeGuardian, Name: "node"}}
	env.source.put(env.tenant, tenantPolicy)
	scripted := &scriptedPolicySource{
		base:     env.source,
		policies: []access.PermissionPolicy{tenantPolicy, guardianPolicy, tenantPolicy, tenantPolicy, guardianPolicy},
	}
	env.builder = NewBuilder(SessionBuilderOptions{
		Source:     scripted,
		Principals: staticPrincipals{principal: SessionPrincipal{TenantID: env.tenant, SessionID: env.session, BotID: env.bot, AccountID: env.account}, found: true},
		Resolver:   env.resolver,
		Runner:     env.runner,
		Guardian:   env.guardian,
		Audit:      func(ev Event) { env.appendEvent(ev) },
	})
	env.guardian.answer = func(request GuardianRequest) (GuardianDecision, error) {
		return GuardianDecision{Allowed: true, RequestID: request.ID}, nil
	}
	ctx := context.Background()
	options := env.sessionOptions()
	session, err := env.bridge.NewSessionWithOptions(ctx, options)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	defer session.Close()
	var first, firstErr bytes.Buffer
	if _, err := session.Run(ctx, bashbridge.RunSpec{Command: "node --version", Stdout: &first, Stderr: &firstErr}); err != nil {
		t.Fatalf("first run: %v", err)
	}
	if !strings.Contains(first.String(), "node-version-1") {
		t.Fatalf("first run did not execute after the guardian allow: stdout=%q stderr=%q", first.String(), firstErr.String())
	}
	if env.guardian.count() != 1 {
		t.Fatalf("guardian requests after first run = %d, want 1", env.guardian.count())
	}
	var second, secondErr bytes.Buffer
	if _, err := session.Run(ctx, bashbridge.RunSpec{Command: "node --version", Stdout: &second, Stderr: &secondErr}); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if strings.Contains(second.String(), "node-version-1") {
		t.Fatalf("stale guardian permit allowed a second execution: stdout=%q stderr=%q", second.String(), secondErr.String())
	}
	if !strings.Contains(secondErr.String(), ReasonGuardianDenied) {
		t.Fatalf("second run refusal = %q, want guardian_denied", secondErr.String())
	}
	if env.guardian.count() != 1 {
		t.Fatalf("guardian requests after second run = %d, want still 1 (no stale replay)", env.guardian.count())
	}
}

// TestResolutionCoversWhichSlashAndDeniedVirtual pins A-P2-3: `which` is a
// virtual command whose arguments must be gated, a slash path is checked by its
// basename, and a denied virtual command is not reported as a host path.
func TestResolutionCoversWhichSlashAndDeniedVirtual(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}},
	})
	ctx := context.Background()
	for _, script := range []string{
		"which vite; echo wv=$?",
		"which -a vite; echo wa=$?",
		"command -v -- vite; echo cv=$?",
		"command -v /usr/bin/vite; echo cv=$?",
		"type /usr/bin/vite; echo tv=$?",
	} {
		env.resetEvents()
		_, out, errOut, _ := env.runScript(ctx, script, nil)
		if strings.Contains(out, "/vite") {
			t.Fatalf("%q resolved a denied host path: stdout=%q stderr=%q", script, out, errOut)
		}
		for _, line := range strings.Split(out, "\n") {
			if (strings.HasPrefix(line, "wv=") || strings.HasPrefix(line, "wa=") || strings.HasPrefix(line, "cv=") || strings.HasPrefix(line, "tv=")) && strings.HasSuffix(line, "=0") {
				t.Fatalf("%q reported a denied host name as resolvable: %q", script, line)
			}
		}
		if audits := env.eventsNamed(EventHostExecDenied); len(audits) != 1 {
			t.Fatalf("%q audits = %d, want exactly 1: %+v", script, len(audits), audits)
		}
	}
	// A denied virtual command must not resolve to its PATH stub.
	virtualEnv := newHostExecEnv(t, nil)
	virtualEnv.source.put(virtualEnv.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: virtualEnv.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "ls"}, {Mode: execpolicy.ModeDeny, Name: "jobs"}},
	})
	for _, script := range []string{
		"command -v ls; echo cl=$?",
		"type ls; echo tl=$?",
		"which ls; echo wl=$?",
	} {
		_, out, errOut, _ := virtualEnv.runScript(ctx, script, nil)
		if strings.Contains(out, "/usr/bin/ls") || strings.Contains(out, "/bin/ls") {
			t.Fatalf("%q reported a denied virtual command as a host path: stdout=%q stderr=%q", script, out, errOut)
		}
		for _, line := range strings.Split(out, "\n") {
			if (strings.HasPrefix(line, "cl=") || strings.HasPrefix(line, "tl=") || strings.HasPrefix(line, "wl=")) && strings.HasSuffix(line, "=0") {
				t.Fatalf("%q reported a denied virtual command as resolvable: %q", script, line)
			}
		}
	}
	// jobs is a shell builtin name (not a PATH stub). The chosen rule (recorded
	// in the spec/design): builtin-name truth is intentional — `command -v jobs`
	// / `type jobs` report the shell builtin with status 0 while `which jobs`
	// and executing `jobs` are refused (126). Each query still audits exactly
	// one session.host_exec_denied and never prints a host path.
	for _, script := range []string{
		"command -v jobs; echo cj=$?",
		"type jobs; echo tj=$?",
		"which jobs; echo wj=$?",
	} {
		virtualEnv.resetEvents()
		_, out, errOut, _ := virtualEnv.runScript(ctx, script, nil)
		if strings.Contains(out, "/usr/bin/jobs") || strings.Contains(out, "/bin/jobs") {
			t.Fatalf("%q reported a denied builtin as a host path: stdout=%q stderr=%q", script, out, errOut)
		}
		if audits := virtualEnv.eventsNamed(EventHostExecDenied); len(audits) != 1 {
			t.Fatalf("%q audits = %d, want exactly 1 (stdout=%q stderr=%q)", script, len(audits), out, errOut)
		}
		if strings.HasPrefix(script, "which jobs") && !strings.Contains(out, "wj=126") {
			t.Fatalf("which jobs = %q, want 126 (which resolves PATH, not shell builtins)", out)
		}
		if strings.HasPrefix(script, "command -v jobs") && !strings.Contains(out, "cj=0") {
			t.Fatalf("command -v jobs = %q, want builtin-name truth cj=0", out)
		}
		if strings.HasPrefix(script, "type jobs") && !strings.Contains(out, "tj=0") {
			t.Fatalf("type jobs = %q, want builtin-name truth tj=0", out)
		}
	}
}

// TestWindowsExtensionlessNameAnswersTypedUnsupported runs on the actual
// unsupported platform (GOOS=windows/js) rather than a forced seam: a root
// containing node.exe must make the typed name `node` reach the wrapper's
// typed unsupported denial. It skips where host execution is supported.
func TestWindowsExtensionlessNameAnswersTypedUnsupported(t *testing.T) {
	if hostcmd.Supported() {
		t.Skip("host execution is supported on this platform; Windows/js contract only")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "node.exe"), []byte("not-a-real-binary"), 0o644); err != nil {
		t.Fatal(err)
	}
	resolver := hostcmd.NewResolver([]string{root}, nil)
	var events []Event
	runner := hostcmd.NewRunner(hostcmd.RunnerOptions{
		Resolver: resolver, ScratchRoot: t.TempDir(),
		Audit: func(ev hostcmd.AuditEvent) {
			events = append(events, Event{Event: ev.Event, Subject: ev.Command, Reason: ev.Error})
		},
	})
	builder := NewBuilder(SessionBuilderOptions{
		Resolver: resolver, Runner: runner,
		Supported: func() bool { return false },
		Audit:     func(ev Event) { events = append(events, ev) },
	})
	tenant, sessionID := uuid.New(), uuid.New()
	options, err := builder.SessionOptions(context.Background(), tenant, sessionID)
	if err != nil {
		t.Fatalf("session options: %v", err)
	}
	bridge := bashbridge.New(bashbridge.Config{Commands: bashbridge.NewJobCommands(nil)})
	session, err := bridge.NewSessionWithOptions(context.Background(), options)
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	defer session.Close()
	var stdout, stderr bytes.Buffer
	if _, err := session.Run(context.Background(), bashbridge.RunSpec{Command: "node --version", Stdout: &stdout, Stderr: &stderr}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !strings.Contains(stderr.String(), "unsupported") {
		t.Fatalf("extensionless node did not answer typed unsupported: stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
	found := false
	for _, event := range events {
		if event.Event == EventHostExecDenied && event.Subject == "node" && event.Reason == string(hostcmd.CodeUnsupported) {
			found = true
		}
	}
	if !found {
		t.Fatalf("typed unsupported produced no audited denial: %+v", events)
	}
}

// TestCommandNonResolutionArgumentsAreNotTargets pins C-P2-1: `command CMD
// ARG...` is not a resolution form. An argument whose basename is a denied host
// name must not refuse the command. Only `command -v`/`-V`, `type` and `which`
// treat argv as resolution targets.
func TestCommandNonResolutionArgumentsAreNotTargets(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}, {Mode: execpolicy.ModeDeny, Name: "ls"}},
	})
	ctx := context.Background()
	for _, tc := range []struct {
		script, want string
	}{
		{"command node /tmp/vite; echo rc=$?", "node-version-1"},
		{"command echo /tmp/vite; echo rc=$?", "/tmp/vite"},
		{"command echo vite; echo rc=$?", "vite"},
		{"command -p echo ls; echo rc=$?", "ls"},
		{"command echo ls; echo rc=$?", "ls"},
	} {
		_, out, errOut, denials := env.runScript(ctx, tc.script, nil)
		if !strings.Contains(out, tc.want) || !strings.Contains(out, "rc=0") {
			t.Fatalf("%q = stdout%q stderr=%q denials=%d, want %q and rc=0", tc.script, out, errOut, len(denials), tc.want)
		}
		if len(denials) != 0 {
			t.Fatalf("%q produced %d structural denials", tc.script, len(denials))
		}
	}
	// Resolution forms still refuse.
	_, stdout, stderr, _ := env.runScript(ctx, "command -v vite; echo after=$?", nil)
	if strings.Contains(stdout, "/vite") || !strings.Contains(stdout, "after=1") {
		t.Fatalf("command -v vite = stdout%q stderr=%q, want no path and after=1", stdout, stderr)
	}
	_, stdout, stderr, _ = env.runScript(ctx, "type vite; echo after=$?", nil)
	if strings.Contains(stdout, "/vite") || !strings.Contains(stdout, "after=1") {
		t.Fatalf("type vite = stdout%q stderr=%q, want no path and after=1", stdout, stderr)
	}
	_, stdout, stderr, _ = env.runScript(ctx, "which vite; echo after=$?", nil)
	if strings.Contains(stdout, "/vite") || !strings.Contains(stdout, "after=126") {
		t.Fatalf("which vite = stdout%q stderr=%q, want no path and after=126", stdout, stderr)
	}
}

// TestResolutionRefusalIsScriptStatusAndAudited pins C-P2-2 and the delta-2
// continuation requirement: a refused resolution query returns a non-zero
// script status (the script continues; an `if` takes the else branch) and
// emits session.host_exec_denied.
func TestResolutionRefusalIsScriptStatusAndAudited(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}},
	})
	ctx := context.Background()
	for _, tc := range []struct {
		script, wantOut string
	}{
		{"command -v vite; echo after=$?", "after=1"},
		{"type vite; echo after=$?", "after=1"},
		{"which vite; echo after=$?", "after=126"},
		{"if command -v vite >/dev/null 2>&1; then echo yes; else echo no; fi; echo after=$?", "no\nafter=0"},
		{"if which vite >/dev/null 2>&1; then echo yes; else echo no; fi; echo after=$?", "no\nafter=0"},
	} {
		env.resetEvents()
		result, out, errOut, _ := env.runScript(ctx, tc.script, nil)
		if result.ExitCode != 0 || !strings.Contains(out, tc.wantOut) {
			t.Fatalf("%q = exit %d stdout=%q stderr=%q, want script to continue with %q", tc.script, result.ExitCode, out, errOut, tc.wantOut)
		}
		denied := env.eventsNamed(EventHostExecDenied)
		if len(denied) != 1 {
			t.Fatalf("%q emitted %d session.host_exec_denied audits, want exactly 1 (stderr=%q)", tc.script, len(denied), errOut)
		}
		found := false
		for _, event := range denied {
			if event.Subject == "vite" && (event.Reason == ReasonPolicyDenied || event.Reason == ReasonCommandNotInView) {
				found = true
			}
		}
		if !found {
			t.Fatalf("%q audit = %+v, want a vite denial event", tc.script, denied)
		}
	}
}

// TestResolutionRefusalDoesNotBreakListing pins the scoping of the resolution
// refusal: only a resolution query's PATH stub stat is refused; an ordinary
// `ls /usr/bin` is not broken by a denied stub in the directory.
func TestResolutionRefusalDoesNotBreakListing(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}},
	})
	ctx := context.Background()
	for _, script := range []string{"ls /usr/bin >/dev/null; echo lsbin=$?", "ls /bin >/dev/null; echo lsbin=$?"} {
		_, out, errOut, _ := env.runScript(ctx, script, nil)
		if !strings.Contains(out, "lsbin=0") {
			t.Fatalf("%q = stdout%q stderr=%q, want ls listing to work", script, out, errOut)
		}
	}
}

// TestCommandNonResolutionArgsUnderWhitelistAndDenyAll covers the B delta-2
// probes for the same false-refusal shape: a whitelist allowing only node (so
// /usr/bin/git is a denied argument) and a deny-all pattern (so /tmp/node is a
// denied argument) must not refuse `command echo ...`.
func TestCommandNonResolutionArgsUnderWhitelistAndDenyAll(t *testing.T) {
	ctx := context.Background()
	whitelist := newHostExecEnv(t, nil)
	whitelist.source.put(whitelist.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: whitelist.tenant.String()},
		Default: execpolicy.ModeDeny,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeAllow, Name: "node"}},
	})
	_, out, errOut, denials := whitelist.runScript(ctx, "command echo /usr/bin/git; echo rc=$?", nil)
	if !strings.Contains(out, "/usr/bin/git") || !strings.Contains(out, "rc=0") || len(denials) != 0 {
		t.Fatalf("whitelist command echo = stdout%q stderr=%q denials=%d", out, errOut, len(denials))
	}
	denyAll := newHostExecEnv(t, nil)
	denyAll.source.put(denyAll.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: denyAll.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Pattern: "*"}},
	})
	_, out, errOut, denials = denyAll.runScript(ctx, "command echo /tmp/node; echo rc=$?", nil)
	if !strings.Contains(out, "/tmp/node") || !strings.Contains(out, "rc=0") || len(denials) != 0 {
		t.Fatalf("deny-all command echo = stdout%q stderr=%q denials=%d", out, errOut, len(denials))
	}
}

// TestResolutionTruthIsFixedAtSessionBuild pins the documented boundary: a live
// deny refuses execution on the next command, while resolution truth for a
// newly denied host name is fixed at session build until the next build. A
// deny present at build time keeps resolution truthful and does not affect
// later tests or listings in the same session.
func TestResolutionTruthIsFixedAtSessionBuild(t *testing.T) {
	env := newHostExecEnv(t, nil)
	ctx := context.Background()
	options := env.sessionOptions()
	session, err := env.bridge.NewSessionWithOptions(ctx, options)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	defer session.Close()
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}},
	})
	var out, errOut bytes.Buffer
	if _, err := session.Run(ctx, bashbridge.RunSpec{Command: "command -v vite; echo cv=$?; vite; echo run=$?", Stdout: &out, Stderr: &errOut}); err != nil {
		t.Fatalf("live deny run: %v", err)
	}
	// Resolution reflects the build-time view (vite was allowed at build).
	if !strings.Contains(out.String(), "/usr/bin/vite") || !strings.Contains(out.String(), "cv=0") {
		t.Fatalf("live-narrowed resolution = stdout%q stderr=%q, want build-time path", out.String(), errOut.String())
	}
	// Execution of the same name is refused by the live chain.
	if !strings.Contains(out.String(), "run=126") || strings.Contains(out.String(), "vite-ok") {
		t.Fatalf("live-narrowed execution = stdout%q stderr=%q, want 126", out.String(), errOut.String())
	}
	// A fresh build sees the deny in resolution too, for command -v, type and which.
	fresh := newHostExecEnv(t, nil)
	fresh.source.put(fresh.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: fresh.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}},
	})
	for _, tc := range []struct {
		script, want string
		audits       int
	}{
		{"command -v vite; echo cv=$?; [[ -e /usr/bin/vite ]]; echo e=$?", "cv=1", 1},
		{"type vite; echo tv=$?; [[ -e /usr/bin/vite ]]; echo e=$?", "tv=1", 1},
		{"which vite; echo wv=$?", "wv=126", 1},
	} {
		fresh.resetEvents()
		_, freshOut, freshErr, _ := fresh.runScript(ctx, tc.script, nil)
		if strings.Contains(freshOut, "/vite") || !strings.Contains(freshOut, tc.want) {
			t.Fatalf("%q = stdout%q stderr=%q, want %q and no path", tc.script, freshOut, freshErr, tc.want)
		}
		if strings.HasPrefix(tc.script, "command") || strings.HasPrefix(tc.script, "type") {
			if !strings.Contains(freshOut, "e=0") {
				t.Fatalf("%q = %q, want e=0 after the query", tc.script, freshOut)
			}
		}
		if audits := fresh.eventsNamed(EventHostExecDenied); len(audits) != tc.audits {
			t.Fatalf("%q audits = %d, want %d", tc.script, len(audits), tc.audits)
		}
	}
}

// TestSequentialResolutionDoesNotLeakIntoTestBuiltin pins C delta-3: after a
// refused `command -v vite` / `type vite`, a later `[[ -e /usr/bin/vite ]]`
// returns 0 with no denial, because the refusal is scoped to the resolution
// builtin's own call stack instead of shared hook state.
func TestSequentialResolutionDoesNotLeakIntoTestBuiltin(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}},
	})
	ctx := context.Background()
	for _, script := range []string{
		"command -v vite; [[ -e /usr/bin/vite ]]; echo e=$?",
		"command -v vite; [[ -f /usr/bin/vite ]]; echo f=$?",
		"type vite; [[ -e /usr/bin/vite ]]; echo e=$?",
		"command -v vite; for x in /usr/bin/vite; do [[ -e $x ]]; echo loop=$?; done",
	} {
		env.resetEvents()
		_, out, errOut, _ := env.runScript(ctx, script, nil)
		last := ""
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(line, "e=") || strings.HasPrefix(line, "f=") || strings.HasPrefix(line, "loop=") {
				last = line
			}
		}
		if !strings.HasSuffix(last, "=0") {
			t.Fatalf("%q = stdout%q stderr=%q, want the test builtin to return 0", script, out, errOut)
		}
		if audits := env.eventsNamed(EventHostExecDenied); len(audits) != 1 {
			t.Fatalf("%q audits = %d, want exactly one (the resolution query only): %+v", script, len(audits), audits)
		}
	}
}

// TestConcurrentResolutionDoesNotCrossTalk pins B delta-3 P1: concurrent
// pipeline/background components must not clear or borrow another invocation's
// resolution scope. `command -v vite | cat` never prints the denied path and
// audits once; a concurrent allowed `ls /usr/bin` (and `ls -l`) is never
// refused by the denied query. The refusal is stack-scoped per goroutine.
func TestConcurrentResolutionDoesNotCrossTalk(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}},
	})
	ctx := context.Background()
	for i := 0; i < 40; i++ {
		env.resetEvents()
		_, out, errOut, _ := env.runScript(ctx, "command -v vite | cat; echo after=$?", nil)
		if strings.Contains(out, "/vite") {
			t.Fatalf("iter %d: pipeline printed a denied path: stdout=%q stderr=%q", i, out, errOut)
		}
		if audits := env.eventsNamed(EventHostExecDenied); len(audits) != 1 {
			t.Fatalf("iter %d: audits = %d, want 1 (stdout=%q stderr=%q)", i, len(audits), out, errOut)
		}
	}
	for _, script := range []string{
		"command -v vite | ls /usr/bin >/dev/null 2>&1; echo ls=$?",
		"command -v vite & ls /usr/bin >/dev/null 2>&1; wait; echo ls=$?",
		"command -v vite & ls -l /usr/bin >/dev/null 2>&1; wait; echo ls=$?",
		"command -v vite & type node >/dev/null 2>&1; wait; echo done",
	} {
		for i := 0; i < 40; i++ {
			env.resetEvents()
			_, out, errOut, _ := env.runScript(ctx, script, nil)
			if strings.Contains(out, "/vite") {
				t.Fatalf("iter %d %q printed a denied path: stdout=%q stderr=%q", i, script, out, errOut)
			}
			if strings.Contains(out, "ls=126") || strings.Contains(out, "ls=1") {
				t.Fatalf("iter %d %q refused the concurrent allowed listing: stdout=%q stderr=%q", i, script, out, errOut)
			}
			if audits := env.eventsNamed(EventHostExecDenied); len(audits) != 1 {
				t.Fatalf("iter %d %q audits = %d, want 1: %+v", i, script, len(audits), env.eventsNamed(EventHostExecDenied))
			}
		}
	}
}

// TestPlainCommandWrapperIsNotResolution pins delta-4: the stack check must
// match only resolution-only frames (typeMatches/typeBuiltin), never the plain
// `command CMD ARG...` execution wrapper. `command vite` (and -p/--/builtin
// variants) must give the view refusal with exactly one audit, and
// `command test -e /usr/bin/vite` must return 0 with no denial.
func TestPlainCommandWrapperIsNotResolution(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules: []execpolicy.Rule{
			{Mode: execpolicy.ModeDeny, Name: "vite"},
			{Mode: execpolicy.ModeDeny, Name: "git"},
			{Mode: execpolicy.ModeDeny, Name: "ls"},
			{Mode: execpolicy.ModeDeny, Name: "bash"},
		},
	})
	ctx := context.Background()
	for _, script := range []string{
		"command vite; echo after=$?",
		"command -p vite; echo after=$?",
		"command -- vite; echo after=$?",
		"command vite --version; echo after=$?",
		"builtin command vite; echo after=$?",
		"command /usr/bin/vite; echo after=$?",
		"command eval 'vite'; echo after=$?",
		"command git; echo after=$?",
		"command ls; echo after=$?",
		"$(command vite); echo after=$?",
	} {
		env.resetEvents()
		_, out, errOut, _ := env.runScript(ctx, script, nil)
		if !strings.Contains(out, "after=126") {
			t.Fatalf("%q = stdout%q stderr=%q, want after=126", script, out, errOut)
		}
		// Host stub names are refused at the view gate; virtual/injected names by
		// the hook policy gate. Either way there is no stat denial.
		if strings.Contains(errOut, "stat \"/usr/bin/") || strings.Contains(errOut, "stat \"/bin/") {
			t.Fatalf("%q = stdout%q stderr=%q, want no stat denial on the plain command wrapper", script, out, errOut)
		}
		if !strings.Contains(errOut, "denied:") {
			t.Fatalf("%q stderr = %q, want a refusal message", script, errOut)
		}
		if audits := env.eventsNamed(EventHostExecDenied); len(audits) != 1 {
			t.Fatalf("%q audits = %d, want exactly 1: %+v", script, len(audits), audits)
		}
	}
	for _, script := range []string{
		"command test -e /usr/bin/vite; echo rc=$?",
		"command test -f /usr/bin/vite; echo rc=$?",
		"command test -d /usr/bin; echo rc=$?",
		"command -p test -e /usr/bin/vite; echo rc=$?",
		"command eval 'test -e /usr/bin/vite'; echo rc=$?",
		"command realpath /usr/bin/vite >/dev/null; echo rc=$?",
		"command eval '[[ -e /usr/bin/vite ]]'; echo rc=$?",
		"printf '[[ -e /usr/bin/vite ]]\\n' > /workspace/s.sh; command source /workspace/s.sh; echo rc=$?",
	} {
		env.resetEvents()
		_, out, errOut, _ := env.runScript(ctx, script, nil)
		if !strings.Contains(out, "rc=0") || errOut != "" {
			t.Fatalf("%q = stdout%q stderr=%q, want rc=0 and no denial", script, out, errOut)
		}
		if audits := env.eventsNamed(EventHostExecDenied); len(audits) != 0 {
			t.Fatalf("%q audits = %d, want 0", script, len(audits))
		}
	}
	// `command [ -f ]` and `command ls -L` (only vite denied so ls is allowed).
	allowEnv := newHostExecEnv(t, nil)
	allowEnv.source.put(allowEnv.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: allowEnv.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}},
	})
	for _, script := range []string{
		"command [ -f /usr/bin/vite ]; echo rc=$?",
		"command ls -L /usr/bin >/dev/null; echo rc=$?",
		"command test -e /usr/bin/vite; echo rc=$?",
	} {
		allowEnv.resetEvents()
		_, out, errOut, _ := allowEnv.runScript(ctx, script, nil)
		if !strings.Contains(out, "rc=0") || errOut != "" {
			t.Fatalf("%q = stdout%q stderr=%q, want rc=0 and no denial", script, out, errOut)
		}
		if audits := allowEnv.eventsNamed(EventHostExecDenied); len(audits) != 0 {
			t.Fatalf("%q audits = %d, want 0", script, len(audits))
		}
	}
	// Repeated plain command wrappers each audit once.
	env.resetEvents()
	if _, out, _, _ := env.runScript(ctx, "command vite; command vite; echo after=$?", nil); !strings.Contains(out, "after=126") {
		t.Fatalf("repeated command vite = %q, want after=126", out)
	}
	if audits := env.eventsNamed(EventHostExecDenied); len(audits) != 2 {
		t.Fatalf("two plain command vite audits = %d, want 2", len(audits))
	}
	// Resolution forms in nested contexts still refuse with one audit each.
	for _, script := range []string{
		"command -v vite; echo rc=$?",
		"builtin command -v vite; echo rc=$?",
		"(command -v vite); echo rc=$?",
		"x=$(command -v vite); echo rc=$? x=$x",
		"! command -v vite; echo rc=$?",
		"time command -v vite; echo rc=$?",
		"eval 'command -v vite'; echo rc=$?",
		"f() { command -v vite; }; f; echo rc=$?",
	} {
		env.resetEvents()
		_, out, errOut, _ := env.runScript(ctx, script, nil)
		if strings.Contains(out, "/vite") || strings.Contains(errOut, "not in this sandbox's command view") {
			t.Fatalf("%q resolved a denied path or used the view refusal: stdout=%q stderr=%q", script, out, errOut)
		}
		if audits := env.eventsNamed(EventHostExecDenied); len(audits) != 1 {
			t.Fatalf("%q audits = %d, want exactly 1 (stdout=%q stderr=%q)", script, len(audits), out, errOut)
		}
	}
}

// TestResolutionAuditOnlyOnRefusal pins C delta-4 P3-1: the audit is emitted
// where the stub stat is actually refused, not from argv parsing. Nothing is
// refused → no audit.
func TestResolutionAuditOnlyOnRefusal(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}},
	})
	ctx := context.Background()
	for _, script := range []string{
		"command -xv vite; echo rc=$?",
		"command -v ./vite; echo rc=$?",
		"command -v /tmp/vite; echo rc=$?",
		"command -v /workspace/vite; echo rc=$?",
		"type ./vite; echo rc=$?",
		"command() { echo fn-command; }; command -v vite; echo rc=$?",
		"type() { echo fn-type; }; type vite; echo rc=$?",
	} {
		env.resetEvents()
		_, out, errOut, _ := env.runScript(ctx, script, nil)
		if audits := env.eventsNamed(EventHostExecDenied); len(audits) != 0 {
			t.Fatalf("%q audited %d denials although nothing was refused (stdout=%q stderr=%q): %+v", script, len(audits), out, errOut, audits)
		}
	}
	// A real refusal still audits once per denied target.
	for _, tc := range []struct {
		script string
		audits int
	}{
		{"command -v vite; echo rc=$?", 1},
		{"type vite; echo rc=$?", 1},
		{"command -v /usr/bin/vite; echo rc=$?", 1},
		{"command -v vite vite; echo rc=$?", 2},
	} {
		env.resetEvents()
		env.runScript(ctx, tc.script, nil)
		if audits := env.eventsNamed(EventHostExecDenied); len(audits) != tc.audits {
			t.Fatalf("%q audits = %d, want %d", tc.script, len(audits), tc.audits)
		}
	}
}

// TestMultiTargetResolutionAuditsPerDeniedTarget pins the chosen rule for
// multi-target queries: each denied target is one decision and gets one audit.
func TestMultiTargetResolutionAuditsPerDeniedTarget(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules: []execpolicy.Rule{
			{Mode: execpolicy.ModeDeny, Name: "vite"},
			{Mode: execpolicy.ModeDeny, Name: "git"},
		},
	})
	ctx := context.Background()
	for _, script := range []string{
		"command -v vite git; echo rc=$?",
		"type vite git; echo rc=$?",
		"which vite git; echo rc=$?",
	} {
		env.resetEvents()
		_, out, errOut, _ := env.runScript(ctx, script, nil)
		if strings.Contains(out, "/vite") || strings.Contains(out, "/git") {
			t.Fatalf("%q printed a denied path: stdout=%q stderr=%q", script, out, errOut)
		}
		denied := env.eventsNamed(EventHostExecDenied)
		if len(denied) != 2 {
			t.Fatalf("%q audits = %d, want one per denied target (2): %+v", script, len(denied), denied)
		}
		subjects := map[string]bool{}
		for _, event := range denied {
			subjects[event.Subject] = true
		}
		if !subjects["vite"] || !subjects["git"] {
			t.Fatalf("%q audit subjects = %v, want vite and git", script, subjects)
		}
	}
}

// TestHashAcceptedLimitation pins the documented choice for C4-P3-1/A-P3-1:
// `hash` is not a resolution-form stub check. `hash vite` records the name
// (h=0) and a bare `hash` lists the sandbox stub path (/usr/bin/vite) — the
// design states this explicitly — while execution and command -v remain
// refused; nothing is refused by hash so it emits no denial audit.
func TestHashAcceptedLimitation(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}},
	})
	ctx := context.Background()
	env.resetEvents()
	_, out, errOut, _ := env.runScript(ctx, "hash vite; echo h=$?; hash; echo l=$?; hash nope; echo n=$?", nil)
	if !strings.Contains(out, "h=0") || !strings.Contains(out, "n=1") {
		t.Fatalf("hash = stdout%q stderr=%q, want h=0 and n=1", out, errOut)
	}
	if !strings.Contains(out, "/usr/bin/vite") {
		t.Fatalf("bare hash listing = %q, want the sandbox stub path (documented limitation)", out)
	}
	if audits := env.eventsNamed(EventHostExecDenied); len(audits) != 0 {
		t.Fatalf("hash produced %d denial audits, want 0 (nothing refused)", len(audits))
	}
	// Execution and command -v still refuse the denied name.
	env.resetEvents()
	_, out, errOut, _ = env.runScript(ctx, "command -v vite; echo cv=$?; vite; echo run=$?", nil)
	if !strings.Contains(out, "cv=1") || !strings.Contains(out, "run=126") || strings.Contains(out, "/vite\n") {
		t.Fatalf("hash limitation did not preserve refusal: stdout=%q stderr=%q", out, errOut)
	}
	if audits := env.eventsNamed(EventHostExecDenied); len(audits) != 2 {
		t.Fatalf("refusals after hash audits = %d, want 2 (command -v + execution): %+v", len(audits), audits)
	}
}

// runScriptWithEnv runs script on an open session with a per-run Env.
func (e *testEnv) runScriptWithEnv(ctx context.Context, session *bashbridge.Session, script string, runEnv map[string]string) (bashbridge.Result, string, string, []PolicyDenial) {
	e.t.Helper()
	var stdout, stderr bytes.Buffer
	result, err := session.Run(ctx, bashbridge.RunSpec{Command: script, Env: runEnv, Stdout: &stdout, Stderr: &stderr})
	if err != nil {
		e.t.Fatalf("run %q: %v", script, err)
	}
	return result, stdout.String(), stderr.String(), nil
}

// TestResolutionCustomEnvPATH pins delta-5/6 resolution truthfulness for
// every gbash command-stub layout: session-init default dirs (/usr/bin:/bin),
// per-run env.PATH dirs (absolute, relative and root-normalized spellings),
// in-script PATH assignments, nested `bash -c`/`env CMD` subexec layouts and
// cross-run stub accumulation within one session. Truthfulness is decided by
// the actual gbash virtual command stub file, so every layout is covered
// without a static directory list; a workspace file named like a denied
// command stays visible and a non-stub path is not refused.
func TestResolutionCustomEnvPATH(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}, {Mode: execpolicy.ModeDeny, Name: "ls"}},
	})
	ctx := context.Background()
	options := env.sessionOptions()
	session, err := env.bridge.NewSessionWithOptions(ctx, options)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	defer session.Close()
	for _, tc := range []struct {
		path   string
		script string
		audits int
	}{
		// Absolute/root-normalized PATH spellings search the gbash stub dirs
		// (session-init /usr/bin:/bin, the run's PATH, or /) for bare names, and
		// explicit slash paths resolve directly.
		{"/tmp/xyz:/usr/bin:/bin", "command -v vite; echo rc=$?", 1},
		{"/tmp/xyz:/usr/bin:/bin", "type vite; echo rc=$?", 1},
		{"/tmp/xyz:/usr/bin:/bin", "command -v ls; echo rc=$?", 1},
		{"/tmp/xyz:/usr/bin:/bin", "type ls; echo rc=$?", 1},
		{"/tmp/xyz:/usr/bin:/bin", "command -v /usr/bin/vite; echo rc=$?", 1},
		{"/tmp/xyz:/usr/bin:/bin", "type /usr/bin/vite; echo rc=$?", 1},
		{"/tmp/xyz:/usr/bin:/bin", "command -p -v vite; echo rc=$?", 1},
		{"/tmp/xyz:/usr/bin:/bin", "command -pV vite; echo rc=$?", 1},
		{"/tmp/xyz:/usr/bin:/bin", "type -P /usr/bin/vite; echo rc=$?", 1},
		{"/tmp/xyz", "command -v vite; echo rc=$?", 1},
		{"/tmp/xyz", "type vite; echo rc=$?", 1},
		{"/tmp/xyz", "command -v ls; echo rc=$?", 1},
		{"/tmp/xyz", "type ls; echo rc=$?", 1},
		{"/tmp/xyz", "command -v /usr/bin/vite; echo rc=$?", 1},
		{"/tmp/xyz", "type /usr/bin/vite; echo rc=$?", 1},
		{"/tmp/xyz", "command -p -v vite; echo rc=$?", 1},
		{"/tmp/xyz", "command -pV vite; echo rc=$?", 1},
		{"/tmp/xyz", "type -P /usr/bin/vite; echo rc=$?", 1},
		{"/usr/bin", "command -v vite; echo rc=$?", 1},
		{"/usr/bin", "type vite; echo rc=$?", 1},
		{"/usr/bin", "command -v /bin/vite; echo rc=$?", 1},
		{"/usr/bin", "command -pv vite; echo rc=$?", 1},
		{"/usr/bin", "command -p -v vite; echo rc=$?", 1},
		{"/", "command -v vite; echo rc=$?", 1},
		{"/", "type vite; echo rc=$?", 1},
		{"///", "command -v vite; echo rc=$?", 1},
		{"///", "type vite; echo rc=$?", 1},
		{"/./", "command -v vite; echo rc=$?", 1},
		{"/./", "type vite; echo rc=$?", 1},
		{"/a/..", "command -v vite; echo rc=$?", 1},
		{"/a/..", "type vite; echo rc=$?", 1},
		{"..", "command -v vite; echo rc=$?", 1},
		{"..", "type vite; echo rc=$?", 1},
		// A relative or empty PATH entry is searched relative to the shell cwd
		// by gbash's resolver (not the stub dir gbash creates at /), so bare
		// names print nothing and refuse nothing; explicit slash paths and -p
		// still reach the stub dirs and are refused with one audit.
		{".", "command -v vite; echo rc=$?", 0},
		{".", "type vite; echo rc=$?", 0},
		{".", "type /usr/bin/vite; echo rc=$?", 1},
		{".", "command -p -v vite; echo rc=$?", 1},
		{"tmp", "command -v vite; echo rc=$?", 0},
		{"tmp", "type vite; echo rc=$?", 0},
		{"tmp", "type /usr/bin/vite; echo rc=$?", 1},
		{"tmp", "command -p -v vite; echo rc=$?", 1},
		{":", "command -v vite; echo rc=$?", 0},
		{":", "type vite; echo rc=$?", 0},
		{":", "type /usr/bin/vite; echo rc=$?", 1},
		{":", "command -p -v vite; echo rc=$?", 1},
		// cwd-relative resolution shapes: the shell cwd decides where the
		// relative slash target resolves.
		{"/tmp/xyz:/usr/bin:/bin", "cd /usr/bin; command -v ./vite; echo rc=$?", 1},
		{"/tmp/xyz:/usr/bin:/bin", "cd /usr/bin; command -v ./vite vite; echo rc=$?", 2},
		{"/tmp/xyz:/usr/bin:/bin", "cd /usr; command -v bin/vite vite; echo rc=$?", 2},
		{"/tmp/xyz:/usr/bin:/bin", "command -v usr/bin/vite vite; echo rc=$?", 1},
	} {
		env.resetEvents()
		_, out, errOut, _ := env.runScriptWithEnv(ctx, session, tc.script, map[string]string{"PATH": tc.path})
		if strings.Contains(out, "vite") || strings.Contains(out, "ls") || !strings.Contains(out, "rc=1") {
			t.Fatalf("PATH=%s %q = stdout%q stderr=%q, want rc=1 with no path printed", tc.path, tc.script, out, errOut)
		}
		if audits := env.eventsNamed(EventHostExecDenied); len(audits) != tc.audits {
			t.Fatalf("PATH=%s %q audits = %d, want %d", tc.path, tc.script, len(audits), tc.audits)
		}
	}
	for _, pathValue := range []string{"/tmp/xyz:/usr/bin:/bin", "/tmp/xyz", "/usr/bin", "/", "///", "/./", "/a/..", "..", ".", "tmp", ":"} {
		// A non-stub path and an ordinary file test are unaffected.
		env.resetEvents()
		_, out, errOut, _ := env.runScriptWithEnv(ctx, session, "command test -e /usr/bin/vite; echo rc=$?", map[string]string{"PATH": pathValue})
		if !strings.Contains(out, "rc=0") || strings.Contains(errOut, "denied") {
			t.Fatalf("PATH=%s file test = stdout%q stderr=%q", pathValue, out, errOut)
		}
		if audits := env.eventsNamed(EventHostExecDenied); len(audits) != 0 {
			t.Fatalf("PATH=%s file test audits = %d, want 0", pathValue, len(audits))
		}
	}
	// In-script PATH assignments and nested subexec (bash -c / env CMD) install
	// stubs outside the outer execution env; resolution stays truthful and each
	// query audits once.
	for _, script := range []string{
		"PATH=/usr/bin:/bin command -v vite; echo rc=$?",
		"PATH=/tmp/xyz:/usr/bin:/bin command -v ls; echo rc=$?",
		"env PATH=/tmp/xyz:/usr/bin:/bin bash -c 'command -v vite; echo rc=$?'",
		"PATH=/tmp/xyz:/usr/bin:/bin bash -c 'command -v vite; echo rc=$?'",
		"env PATH=/tmp/xyz:/usr/bin:/bin bash -c 'command -v ls; echo rc=$?'",
		"env PATH=/usr/bin:/bin:/tmp/xyz2 bash -c 'command -v vite; echo rc=$?'",
		"env PATH=/tmp/xyz:/usr/bin:/bin true; command -v /tmp/xyz/vite; echo rc=$?",
		"cd /; PATH=tmp/xyz command -v vite; echo rc=$?",
		"cd /; PATH=. command -v vite; echo rc=$?",
	} {
		env.resetEvents()
		_, out, errOut, _ := env.runScriptWithEnv(ctx, session, script, map[string]string{"PATH": "/tmp/xyz:/usr/bin:/bin"})
		if strings.Contains(out, "/vite") || strings.Contains(out, "/ls") || !strings.Contains(out, "rc=1") {
			t.Fatalf("%q = stdout%q stderr=%q, want rc=1 and no denied path", script, out, errOut)
		}
		if audits := env.eventsNamed(EventHostExecDenied); len(audits) != 1 {
			t.Fatalf("%q audits = %d, want 1 (%+v)", script, len(audits), env.eventsNamed(EventHostExecDenied))
		}
	}
	// Cross-run accumulation: stubs installed by an earlier run's env.PATH stay
	// in the session filesystem; a later run under the default PATH still
	// refuses them.
	env.resetEvents()
	_, out, errOut, _ := env.runScriptWithEnv(ctx, session, "command -v /tmp/xyz/vite; echo rc=$?", map[string]string{"PATH": "/tmp/xyz"})
	if strings.Contains(out, "/vite") || !strings.Contains(out, "rc=1") {
		t.Fatalf("run 1 explicit = stdout%q stderr=%q", out, errOut)
	}
	env.resetEvents()
	_, out, errOut, _ = env.runScriptWithEnv(ctx, session, "PATH=/tmp/xyz command -v vite; echo rc=$?", map[string]string{"PATH": "/usr/bin:/bin"})
	if strings.Contains(out, "/vite") || !strings.Contains(out, "rc=1") {
		t.Fatalf("run 2 reuse = stdout%q stderr=%q", out, errOut)
	}
	if audits := env.eventsNamed(EventHostExecDenied); len(audits) != 1 {
		t.Fatalf("run 2 reuse audits = %d, want 1", len(audits))
	}
	// A real workspace executable named vite is not a gbash stub: resolution
	// reports it and nothing is refused.
	env.resetEvents()
	_, out, errOut, _ = env.runScriptWithEnv(ctx, session, "printf '#!/bin/sh\n' > /workspace/vite; chmod +x /workspace/vite; PATH=/workspace command -v vite; echo rc=$?", nil)
	if !strings.Contains(out, "/workspace/vite") || !strings.Contains(out, "rc=0") || errOut != "" {
		t.Fatalf("workspace vite = stdout%q stderr=%q, want the real path and rc=0", out, errOut)
	}
	if audits := env.eventsNamed(EventHostExecDenied); len(audits) != 0 {
		t.Fatalf("workspace vite audits = %d, want 0", len(audits))
	}
}

// TestResolutionStubSignatureIsAuthoritative pins C delta-7 P2-1 / B delta-7
// P2-2: gbash recognizes a virtual command stub only when the file is
// executable and its first line is the stub signature for its basename
// (isExecutableCommandFile + resolveVirtualCommandStub). An executable forged
// signature file is refused and audited like any registry stub; a non-executable
// forged file, a shebang script, a signature on a later line or a mismatched
// basename stays visible.
func TestResolutionStubSignatureIsAuthoritative(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}},
	})
	ctx := context.Background()
	for _, tc := range []struct {
		name, script, wantOut string
		audits                int
	}{
		{"workspace executable forged stub", "mkdir -p /workspace/bin; printf '# gbash virtual command stub: vite\\n' > /workspace/bin/vite; chmod +x /workspace/bin/vite; command -v /workspace/bin/vite; echo rc=$?", "rc=1", 1},
		{"tmp executable forged stub", "mkdir -p /tmp/bin; printf '# gbash virtual command stub: vite\\n' > /tmp/bin/vite; chmod +x /tmp/bin/vite; command -v /tmp/bin/vite; echo rc=$?", "rc=1", 1},
		{"workspace nonexec forged stub", "mkdir -p /workspace/bin; printf '# gbash virtual command stub: vite\\n' > /workspace/bin/vite; command -v /workspace/bin/vite; echo rc=$?; [[ -f /workspace/bin/vite ]]; echo f=$?", "rc=1\nf=0", 0},
		{"workspace shebang script", "mkdir -p /workspace/bin; printf '#!/bin/sh\\necho hi\\n' > /workspace/bin/vite; chmod +x /workspace/bin/vite; command -v /workspace/bin/vite; echo rc=$?", "/workspace/bin/vite\nrc=0", 0},
		{"workspace signature not first line", "mkdir -p /workspace/bin; printf '#!/bin/sh\\n# gbash virtual command stub: vite\\n' > /workspace/bin/vite; chmod +x /workspace/bin/vite; command -v /workspace/bin/vite; echo rc=$?", "/workspace/bin/vite\nrc=0", 0},
		{"workspace forged stub bad basename", "mkdir -p /workspace/bin; printf '# gbash virtual command stub: git\\n' > /workspace/bin/vite; chmod +x /workspace/bin/vite; command -v /workspace/bin/vite; echo rc=$?", "/workspace/bin/vite\nrc=0", 0},
	} {
		env.resetEvents()
		_, out, errOut, _ := env.runScript(ctx, tc.script, nil)
		if !strings.Contains(out, tc.wantOut) {
			t.Fatalf("%s = stdout%q stderr=%q, want %q", tc.name, out, errOut, tc.wantOut)
		}
		if audits := env.eventsNamed(EventHostExecDenied); len(audits) != tc.audits {
			t.Fatalf("%s audits = %d, want %d", tc.name, len(audits), tc.audits)
		}
	}
}

// TestResolutionProbeSkipsNonRegularFiles pins A delta-7 P1: the stub-signature
// probe stats first and never opens a FIFO, device or directory for reading,
// so `mkfifo /tmp/fifo; command -v /tmp/fifo` returns promptly with rc=1 and
// no audit (previously it hung on Open until context cancellation). A stub
// overwritten with a script is an accepted limitation: gbash runs the model's
// script via its shell interpreter (not a host-exec bypass); the execution gate
// separately refuses a host binary.
func TestResolutionProbeSkipsNonRegularFiles(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}, {Mode: execpolicy.ModeDeny, Name: "node"}},
	})
	ctx := context.Background()
	for _, script := range []string{
		"mkfifo /tmp/fifo; command -v /tmp/fifo; echo rc=$?",
		"mkfifo /tmp/fifo; type /tmp/fifo; echo rc=$?",
		"mkfifo /tmp/node; PATH=/tmp:/usr/bin:/bin command -v node; echo rc=$?",
		"rm /usr/bin/vite; mkfifo /usr/bin/vite; command -v vite; echo rc=$?",
		"mkfifo /workspace/fifo; command -v /workspace/fifo; echo rc=$?",
	} {
		env.resetEvents()
		start := time.Now()
		_, out, errOut, _ := env.runScript(ctx, script, nil)
		if time.Since(start) > 3*time.Second {
			t.Fatalf("%q took %v; resolution probe must not open a FIFO", script, time.Since(start))
		}
		if !strings.Contains(out, "rc=1") {
			t.Fatalf("%q = stdout%q stderr=%q, want rc=1 promptly", script, out, errOut)
		}
		// The FIFO itself is not a stub: no audit for it. For the `node` case
		// the search still reaches /usr/bin/node and /bin/node stubs (one
		// denied token -> one audit); the `rm /usr/bin/vite` case reaches
		// /bin/vite (one audit); the /tmp/fifo and /workspace/fifo cases have
		// no stub search (0 audits).
		wantAudits := 0
		if strings.Contains(script, "node") || strings.Contains(script, "rm /usr/bin/vite") {
			wantAudits = 1
		}
		if audits := env.eventsNamed(EventHostExecDenied); len(audits) != wantAudits {
			t.Fatalf("%q audits = %d, want %d (%+v)", script, len(audits), wantAudits, env.eventsNamed(EventHostExecDenied))
		}
	}
	// A FIFO placed in a PATH directory is still never opened by the probe: the
	// query returns promptly; gbash itself may list the non-regular executable
	// entry, and the probe emits no denial audit for it.
	env.resetEvents()
	start := time.Now()
	_, out, errOut, _ := env.runScript(ctx, "mkfifo /workspace/vite; chmod 0755 /workspace/vite; PATH=/workspace command -v vite; echo rc=$?", nil)
	if time.Since(start) > 3*time.Second {
		t.Fatalf("FIFO in PATH took %v; resolution probe must not open a FIFO", time.Since(start))
	}
	if !strings.Contains(out, "rc=") {
		t.Fatalf("FIFO in PATH = stdout%q stderr=%q", out, errOut)
	}
	if audits := env.eventsNamed(EventHostExecDenied); len(audits) != 0 {
		t.Fatalf("FIFO in PATH audits = %d, want 0 (not a stub)", len(audits))
	}
	// Accepted limitation: overwriting a stub with a shebang script makes gbash
	// run the model's script via its shell interpreter; command -v resolves
	// the script path and no host binary starts.
	env.resetEvents()
	_, out, errOut, _ = env.runScript(ctx, "printf '#!/bin/sh\\necho fake\\n' > /usr/bin/vite; chmod +x /usr/bin/vite; command -v vite; echo rc=$?; vite", nil)
	if !strings.Contains(out, "/usr/bin/vite\nrc=0\nfake") || errOut != "" {
		t.Fatalf("overwritten stub = stdout%q stderr=%q, want script resolution + interpreter run", out, errOut)
	}
	if audits := env.eventsNamed(EventHostExecDenied); len(audits) != 0 {
		t.Fatalf("overwritten stub audits = %d, want 0", len(audits))
	}
}

// TestResolutionRelativeSlashAuditTokens pins C delta-7 P3-1 / B delta-7 P2-1
// / A delta-7 P2: relative slash targets are credited against the cwd-resolved
// refused stub path gbash actually stats, so under-audit and over-audit shapes
// emit exactly one audit per stub-relevant target token.
func TestResolutionRelativeSlashAuditTokens(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}, {Mode: execpolicy.ModeDeny, Name: "git"}, {Mode: execpolicy.ModeDeny, Name: "ls"}},
	})
	ctx := context.Background()
	for _, tc := range []struct {
		script string
		audits int
	}{
		{"cd /usr/bin; command -v ./vite; echo rc=$?", 1},
		{"cd /usr/bin; command -v ./ls; echo rc=$?", 1},
		{"cd /usr/bin; type ./vite; echo rc=$?", 1},
		{"cd /usr/bin; command -v .//vite; echo rc=$?", 1},
		{"cd /bin; command -v ./vite; echo rc=$?", 1},
		{"cd /usr/bin; command -v ./vite ./git; echo rc=$?", 2},
		{"cd /usr/bin; command -v ./vite /usr/bin/vite; echo rc=$?", 2},
		{"cd /usr/bin; command -v ./vite vite; echo rc=$?", 2},
		{"cd /usr/bin; command -v ./vite ./vite; echo rc=$?", 2},
		{"cd /usr/bin; command -v ./vite vite vite; echo rc=$?", 3},
		{"cd /usr/bin; bash -c 'command -v ./vite; echo rc=$?'", 1},
		{"cd /usr/bin; sh -c 'command -v ./vite; echo rc=$?'", 1},
		{"cd /usr/bin; env bash -c 'command -v ./vite; echo rc=$?'", 1},
		{"command -v usr/bin/vite vite; echo rc=$?", 1},
		{"command -v usr/bin/vite; echo rc=$?", 0},
		{"cd /usr; command -v bin/vite vite; echo rc=$?", 2},
		{"cd /tmp; command -v ../usr/bin/vite vite; echo rc=$?", 2},
		{"cd /; command -v usr/bin/vite vite; echo rc=$?", 2},
	} {
		env.resetEvents()
		_, out, errOut, _ := env.runScript(ctx, tc.script, nil)
		if !strings.Contains(out, "rc=1") && !strings.Contains(out, "rc=0") {
			t.Fatalf("%q = stdout%q stderr=%q", tc.script, out, errOut)
		}
		if audits := env.eventsNamed(EventHostExecDenied); len(audits) != tc.audits {
			t.Fatalf("%q audits = %d, want %d (stdout=%q stderr=%q)", tc.script, len(audits), tc.audits, out, errOut)
		}
	}
	// POSIX backslash is a filename character, not a separator; and a relative
	// target is joined with the cwd before ".." is collapsed.
	for _, tc := range []struct {
		script string
		audits int
	}{
		{"command -v 'usr\\bin\\vite'; echo rc=$?", 0},
		{"command -v 'usr\\bin\\vite' vite; echo rc=$?", 1},
		{"cd /tmp; command -v ../usr/bin/vite vite; echo rc=$?", 2},
	} {
		env.resetEvents()
		_, out, errOut, _ := env.runScript(ctx, tc.script, nil)
		if !strings.Contains(out, "rc=") {
			t.Fatalf("%q = stdout%q stderr=%q", tc.script, out, errOut)
		}
		if audits := env.eventsNamed(EventHostExecDenied); len(audits) != tc.audits {
			t.Fatalf("%q audits = %d, want %d (stdout=%q stderr=%q)", tc.script, len(audits), tc.audits, out, errOut)
		}
	}
	// WorkDir sets the shell cwd without a script cd.
	options := env.sessionOptions()
	sess, err := env.bridge.NewSessionWithOptions(ctx, options)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	defer sess.Close()
	env.resetEvents()
	var workOut, workErr strings.Builder
	if _, err := sess.Run(ctx, bashbridge.RunSpec{Command: "command -v ./vite; echo rc=$?", WorkDir: "/usr/bin", Stdout: &workOut, Stderr: &workErr}); err != nil {
		t.Fatalf("workdir run: %v", err)
	}
	if !strings.Contains(workOut.String(), "rc=1") || workErr.String() == "" {
		t.Fatalf("WorkDir run = stdout%q stderr=%q, want rc=1 refusal", workOut.String(), workErr.String())
	}
	if audits := env.eventsNamed(EventHostExecDenied); len(audits) != 1 {
		t.Fatalf("WorkDir run audits = %d, want 1", len(audits))
	}
	// Cross-run: a /vite stub created by an earlier run is refused by a later
	// cwd-relative query under /tmp; ./vite is /tmp/vite (not a stub) and the
	// bare token is the one stub token -> one audit.
	env.resetEvents()
	sess2, err := env.bridge.NewSessionWithOptions(ctx, options)
	if err != nil {
		t.Fatalf("session2: %v", err)
	}
	defer sess2.Close()
	env.resetEvents()
	if _, out, errOut, _ := env.runScriptWithEnv(ctx, sess2, "command -v vite; echo rc=$?", map[string]string{"PATH": "/"}); !strings.Contains(out, "rc=1") {
		t.Fatalf("run1 = stdout%q stderr=%q", out, errOut)
	}
	env.resetEvents()
	_, out, errOut, _ := env.runScriptWithEnv(ctx, sess2, "cd /tmp; command -v ./vite vite; echo rc=$?", nil)
	if !strings.Contains(out, "rc=1") || strings.Contains(out, "/vite") {
		t.Fatalf("cross-run = stdout%q stderr=%q, want rc=1 and no path", out, errOut)
	}
	if audits := env.eventsNamed(EventHostExecDenied); len(audits) != 1 {
		t.Fatalf("cross-run audits = %d, want 1 (%+v)", len(audits), env.eventsNamed(EventHostExecDenied))
	}
}

// TestResolutionAuditPerTargetToken pins the per-target audit rule: repeated
// PATH directories never double-audit one target; two target tokens with the
// same basename audit separately; a second query in the same session audits
// again (gate reset), and concurrent queries keep separate per-goroutine
// budgets.
func TestResolutionAuditPerTargetToken(t *testing.T) {
	env := newHostExecEnv(t, nil)
	env.source.put(env.tenant, access.PermissionPolicy{
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: env.tenant.String()},
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}, {Mode: execpolicy.ModeDeny, Name: "git"}},
	})
	ctx := context.Background()
	for _, tc := range []struct {
		script string
		audits int
	}{
		{"PATH=/usr/bin:/bin:/usr/bin command -v vite; echo rc=$?", 1},
		{"command -v /usr/bin/vite /bin/vite; echo rc=$?", 2},
		{"command -v vite vite; echo rc=$?", 2},
		{"command -v vite vite vite; echo rc=$?", 3},
		{"command -v vite /tmp/vite; echo rc=$?", 1},
		{"command -v /tmp/vite vite; echo rc=$?", 1},
		{"command -v ./vite vite; echo rc=$?", 1},
		{"command -v vite; command -v vite; echo rc=$?", 2},
		{"command -v vite; command -v git; echo rc=$?", 2},
	} {
		env.resetEvents()
		env.runScript(ctx, tc.script, nil)
		if audits := env.eventsNamed(EventHostExecDenied); len(audits) != tc.audits {
			t.Fatalf("%q audits = %d, want %d: %+v", tc.script, len(audits), tc.audits, audits)
		}
	}
	// Concurrent two-target queries on separate pipeline goroutines keep
	// separate budgets: `command -v vite | command -v git` audits exactly 2.
	for i := 0; i < 40; i++ {
		env.resetEvents()
		_, out, errOut, _ := env.runScript(ctx, "command -v vite | command -v git; echo rc=$?", nil)
		if strings.Contains(out, "/vite") || strings.Contains(out, "/git") {
			t.Fatalf("iter %d: pipeline printed a denied path: stdout=%q stderr=%q", i, out, errOut)
		}
		if audits := env.eventsNamed(EventHostExecDenied); len(audits) != 2 {
			t.Fatalf("iter %d: concurrent two-target audits = %d, want 2: %+v", i, len(audits), env.eventsNamed(EventHostExecDenied))
		}
	}
}
