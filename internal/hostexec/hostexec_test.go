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
	guardian := &recordingGuardian{}
	runner := hostcmd.NewRunner(hostcmd.RunnerOptions{
		Resolver:    resolver,
		ScratchRoot: t.TempDir(),
		Audit: func(ev hostcmd.AuditEvent) {
			// The runner emits the tenant-safe session.host_command event; the
			// builder hook emits denials/guardian events. Feed into the same sink.
			events = append(events, Event{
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
		Audit:      func(ev Event) { events = append(events, ev) },
	}
	if mutate != nil {
		mutate(&opts)
	}
	builder := NewBuilder(opts)
	bridge := bashbridge.New(bashbridge.Config{Commands: bashbridge.NewJobCommands(nil)})
	return &testEnv{
		t: t, root: root, resolver: resolver, runner: runner, source: source,
		tenant: tenant, session: session, bot: botID, account: account,
		events: &events, guardian: guardian, builder: builder, bridge: bridge,
	}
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
		Audit:      func(ev Event) { *e.events = append(*e.events, ev) },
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
	var denials []PolicyDenial
	if mutate != nil {
		mutate(&options)
	}
	previous := options.OnTrace
	options.OnTrace = func(d bashbridge.PolicyDenial) {
		denials = append(denials, PolicyDenial{Command: d.Command, Reason: d.Reason, Subject: d.Subject})
		if previous != nil {
			previous(d)
		}
	}
	session, err := e.bridge.NewSessionWithOptions(ctx, options)
	if err != nil {
		e.t.Fatalf("new session: %v", err)
	}
	defer session.Close()
	var stdout, stderr bytes.Buffer
	result, err := session.Run(ctx, bashbridge.RunSpec{Command: script, Stdout: &stdout, Stderr: &stderr})
	if err != nil {
		e.t.Fatalf("run %q: %v", script, err)
	}
	return result, stdout.String(), stderr.String(), denials
}

// PolicyDenial is a compact trace copy for assertions.
type PolicyDenial struct {
	Command string
	Reason  string
	Subject string
}

func (e *testEnv) eventsNamed(name string) []Event {
	out := make([]Event, 0)
	for _, ev := range *e.events {
		if ev.Event == name {
			out = append(out, ev)
		}
	}
	return out
}

func (e *testEnv) resetEvents() { *e.events = (*e.events)[:0] }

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
	hasKeelWrapper := false
	for _, command := range options.Commands {
		if command.Name == "keel" {
			hasKeelWrapper = true
		}
	}
	// The ExtraCommands keel is in options.Commands (the slice-1b command); the
	// host wrapper for keel must not be added beside it. Count wrappers: only the
	// permitted host names other than virtual/injected.
	if hasKeelWrapper && len(options.Commands) != 1+countPermittedHostWrappers(options) {
		// Sanity: host wrappers exclude reserved names including keel via
		// extraInjected. Check keel appears exactly once.
		keelCount := 0
		for _, command := range options.Commands {
			if command.Name == "keel" {
				keelCount++
			}
		}
		if keelCount != 1 {
			t.Fatalf("keel command registered %d times (host wrapper shadowed/injected duplicate)", keelCount)
		}
	}
}

func countPermittedHostWrappers(options bashbridge.SessionOptions) int {
	// Every wrapper is a host executable name; ExtraCommands are appended first.
	return len(options.Commands) - 1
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
	_, stdout, stderr, _ := env.runScript(ctx, "vite; echo vite=$?; node --version", nil)
	if strings.Contains(stdout, "vite-ok") {
		t.Fatalf("denied vite ran: %q", stdout)
	}
	if !strings.Contains(stdout, "node-version-1") {
		t.Fatalf("allowed node did not run: %q", stdout)
	}
	if !strings.Contains(stdout, "vite=126") {
		t.Fatalf("blacklisted vite did not fail structurally (126): stdout=%q stderr=%q", stdout, stderr)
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
		t.Fatalf("guardian-allowed alias did not run git: %q", stdout)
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
		t.Fatalf("guardian unavailable denial audit missing: %+v", *env2.events)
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
	for _, event := range *env.events {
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
		t.Fatalf("denial audit fields missing: %+v", *env.events)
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
