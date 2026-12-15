package sandbox

// Security regression suite. Every test here corresponds to a confirmed bypass
// found in review of the slice-1 draft; a security PR's value is the rule
// language, so the safety suite must fail on each of these if the fix is
// removed. Tests that need a real host device skip on platforms where gbash's
// HostFS is a stub (Windows/js) — the definition and rule-level tests, which do
// not mount anything, still run everywhere.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/bashbridge"
)

// requireHostDevices skips a test that mounts a real host directory on a
// platform without a working HostFS (Windows, js). Before skipping it asserts
// the typed unsupported answer once per test binary, so a Windows run proves
// the platform contract rather than merely skipping everything.
var unsupportedChecked sync.Once
var unsupportedErr error

func requireHostDevices(t *testing.T) {
	t.Helper()
	if bashbridge.HostDevicesSupported() {
		return
	}
	unsupportedChecked.Do(func() {
		root := t.TempDir()
		service, _ := newRecordingService(t, []string{root}, nil, nil)
		caller := testCaller(uuid.New())
		created, err := service.Create(context.Background(), caller, hostSandbox(caller.TenantID, root, "cat"))
		if err != nil {
			unsupportedErr = fmt.Errorf("create on an unsupported platform: %w", err)
			return
		}
		_, unsupportedErr = service.Run(context.Background(), caller, created.Name, RunRequest{Command: "cat /host/x"})
		if code := CodeOf(unsupportedErr); code != CodeUnsupported {
			unsupportedErr = fmt.Errorf("run on an unsupported platform = %v, want %v", unsupportedErr, CodeUnsupported)
		} else {
			unsupportedErr = nil
		}
	})
	if unsupportedErr != nil {
		t.Fatalf("typed unsupported assertion failed: %v", unsupportedErr)
	}
	t.Skip("host-backed devices are unsupported on this platform (typed unsupported asserted)")
}

// recordingService is a test service whose audit records are captured so the
// tests can pin what the trail says.
type auditRecord struct {
	Event string
	Extra map[string]any
}

type recordingLogger struct {
	records []auditRecord
}

type recordingHandler struct {
	rec *recordingLogger
}

func (h recordingHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h recordingHandler) WithAttrs([]slog.Attr) slog.Handler       { return h }
func (h recordingHandler) WithGroup(string) slog.Handler            { return h }

func (h recordingHandler) Handle(_ context.Context, record slog.Record) error {
	out := auditRecord{Extra: map[string]any{}}
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key == "event" {
			out.Event = attr.Value.String()
			return true
		}
		out.Extra[attr.Key] = attr.Value.Any()
		return true
	})
	h.rec.records = append(h.rec.records, out)
	return nil
}

// approvingVerifier is the test operator surface: it accepts exactly one token
// and binds it to the sandbox and the loosening it was issued for.
type approvingVerifier struct {
	token string
}

func (v approvingVerifier) ApproveLoosening(_ context.Context, _ Caller, current, _ Definition, token string) error {
	if token != v.token {
		return fmt.Errorf("unknown approval token")
	}
	if current.Name == "" {
		return fmt.Errorf("no sandbox")
	}
	return nil
}

func newRecordingService(t *testing.T, hostRoots []string, forbidden []string, guardian Guardian) (*Service, *recordingLogger) {
	t.Helper()
	return newRecordingServiceWithApprover(t, hostRoots, forbidden, guardian, nil)
}

func newRecordingServiceWithApprover(t *testing.T, hostRoots []string, forbidden []string, guardian Guardian, approver Approver) (*Service, *recordingLogger) {
	t.Helper()
	catalog, err := NewCatalog(hostRoots, forbidden, bashbridge.DefaultCommandNames())
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	rec := &recordingLogger{}
	service, err := NewService(ServiceOptions{
		Catalog:  catalog,
		Guardian: guardian,
		Approver: approver,
		Logger:   slog.New(recordingHandler{rec: rec}),
	})
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	return service, rec
}

func hasAuditEvent(rec *recordingLogger, event string) bool {
	for _, record := range rec.records {
		if record.Event == event {
			return true
		}
	}
	return false
}

// TestAliasRootCannotPromoteAForbiddenRoot is the reviewer's first bypass: a
// file alias whose host subtree lands in a forbidden root. Create-time
// validation must refuse it because the alias root is checked against
// HostRoots/ForbiddenRoots exactly like a declared mount.
func TestAliasRootCannotPromoteAForbiddenRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "pub"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A forbidden directory outside the host root, reachable only by aliasing.
	forbidden := t.TempDir()
	if err := os.WriteFile(filepath.Join(forbidden, "keel.db"), []byte("OTHER-TENANT-DATA"), 0o644); err != nil {
		t.Fatal(err)
	}
	service, _ := newRecordingService(t, []string{root}, []string{forbidden}, nil)
	caller := testCaller(uuid.New())

	def := hostSandbox(caller.TenantID, forbidden)
	// The mount itself is already refused; this case pins the refusal code.
	if _, err := service.Create(context.Background(), caller, def); CodeOf(err) != CodeHostRootDenied {
		t.Fatalf("mount into a forbidden root = %v, want %v", err, CodeHostRootDenied)
	}

	// Now the bypass shape: a legitimate mount plus an alias that would expose the
	// forbidden subtree. The alias root must be re-validated the same way.
	link := filepath.Join(root, "docs")
	if err := os.Symlink(forbidden, link); err != nil {
		t.Skipf("symlink: %v", err)
	}
	def = hostSandbox(caller.TenantID, root, "cat", "ls")
	def.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeAllow, Path: "/host/docs", Alias: "/pub"},
	}}
	if _, err := service.Create(context.Background(), caller, def); err == nil {
		t.Fatal("an alias whose host subtree is a symlink into a forbidden root was accepted")
	}
}

// TestHostPathSymlinkSwapRefusedAtRunTime is the TOCTOU case: the device
// directory is replaced by a symlink to a sensitive directory between create
// and run. Create-time validation cannot see that; the run must re-canonicalize
// and refuse.
func TestHostPathSymlinkSwapRefusedAtRunTime(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	inside := filepath.Join(root, "device")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inside, "ok.txt"), []byte("OK"), 0o644); err != nil {
		t.Fatal(err)
	}
	secret := t.TempDir()
	if err := os.WriteFile(filepath.Join(secret, "secret.txt"), []byte("SWAPPED-SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	service, rec := newRecordingService(t, []string{root}, []string{secret}, nil)
	caller := testCaller(uuid.New())
	created, err := service.Create(context.Background(), caller, hostSandbox(caller.TenantID, inside, "cat", "ls"))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "cat /host/ok.txt"}); err != nil {
		t.Fatalf("first run: %v (%+v)", err, result)
	}
	if err := os.RemoveAll(inside); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, inside); err != nil {
		t.Skipf("symlink: %v", err)
	}
	result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "cat /host/secret.txt"})
	if err == nil {
		t.Fatalf("a swapped device root was mounted (stdout=%q)", result.Stdout)
	}
	if code := CodeOf(err); code != CodeHostRootDenied {
		t.Fatalf("code = %q, want %v (err=%v)", code, CodeHostRootDenied, err)
	}
	if strings.Contains(result.Stdout, "SWAPPED-SECRET") {
		t.Fatalf("swapped host content leaked: %q", result.Stdout)
	}
	if !hasAuditEvent(rec, "sandbox.denied") {
		t.Fatal("the run-time device refusal was not audited")
	}
	// The tenant-visible audit row must not publish the absolute host path.
	for _, record := range rec.records {
		if record.Event != "sandbox.denied" {
			continue
		}
		for key, value := range record.Extra {
			if text, ok := value.(string); ok && strings.Contains(text, root) {
				t.Fatalf("audit row %q published the host path: %s=%q", record.Event, key, text)
			}
		}
	}
}

// TestAliasCannotNestWithADeclaredMount is the P3 regression: an alias point
// that is an ANCESTOR of a declared mount used to be accepted. The evaluator
// then translated the declared path through the alias (skipping a guardian rule
// on it) and the bridge refused the nested mount only at run time. Create must
// refuse both nesting directions.
func TestAliasCannotNestWithADeclaredMount(t *testing.T) {
	for _, testCase := range []struct {
		name       string
		mountPoint string
		rulePath   string
		alias      string
	}{
		{"alias-ancestor", "/data/work", "/data/work/docs", "/data"},
		{"alias-descendant", "/data/work", "/data/work/docs", "/data/work/read"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			root := t.TempDir()
			service, _ := newRecordingService(t, []string{root}, nil, nil)
			caller := testCaller(uuid.New())
			def := hostSandbox(caller.TenantID, root, "cat")
			def.Name = "nested-" + testCase.name
			def.Mounts = []Mount{{Point: testCase.mountPoint, HostPath: root, ReadOnly: true}}
			def.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
				{Mode: ModeAllow, Path: testCase.rulePath, Alias: testCase.alias},
				// The rule the ancestor alias used to skip.
				{Mode: ModeGuardian, Path: testCase.mountPoint + "/secret.txt"},
			}}
			if _, err := service.Create(context.Background(), caller, def); err == nil {
				t.Fatalf("a nested alias/mount (%s) was accepted", testCase.name)
			}
		})
	}
}

// TestAliasCannotNestWithAnotherAlias is the P2 regression: two allow rules
// used to be able to expose nested alias points (/docs and /docs/sub). The
// bridge then refused the overlapping mounts on every run, so the definition
// was accepted but could never execute. Create must refuse both nesting
// directions and an exact duplicate.
func TestAliasCannotNestWithAnotherAlias(t *testing.T) {
	for _, testCase := range []struct {
		name        string
		firstAlias  string
		secondAlias string
	}{
		{"equal", "/docs", "/docs"},
		{"second-descendant", "/docs", "/docs/sub"},
		{"second-ancestor", "/docs/sub", "/docs"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			root := t.TempDir()
			service, _ := newRecordingService(t, []string{root}, nil, nil)
			caller := testCaller(uuid.New())
			def := hostSandbox(caller.TenantID, root, "cat")
			def.Name = "alias-nest-" + testCase.name
			def.Files = FilePolicy{Default: ModeDeny, Rules: []FileRule{
				{Mode: ModeAllow, Path: "/host/docs", Alias: testCase.firstAlias},
				{Mode: ModeAllow, Path: "/host/docs/sub", Alias: testCase.secondAlias},
			}}
			if _, err := service.Create(context.Background(), caller, def); err == nil {
				t.Fatalf("nested aliases %q and %q were accepted", testCase.firstAlias, testCase.secondAlias)
			}
		})
	}
}

// TestAliasAncestorDoesNotSkipGuardianOnDeclaredMount is the evaluator half of
// the P3 fix: even a hand-built definition with an alias point that is an
// ancestor of a declared mount (create now refuses it) must not translate a
// declared-mount path through the alias. The guardian rule on the declared path
// must still match.
func TestAliasAncestorDoesNotSkipGuardianOnDeclaredMount(t *testing.T) {
	root := t.TempDir()
	caller := testCaller(uuid.New())
	def := hostSandbox(caller.TenantID, root, "cat")
	def.Mounts = []Mount{{Point: "/data/work", HostPath: root, ReadOnly: true}}
	def.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeAllow, Path: "/data/work/docs", Alias: "/data"},
		{Mode: ModeGuardian, Path: "/data/work/secret.txt"},
	}}
	if decision := def.decideFile(bashbridge.PathRead, "/data/work/secret.txt"); !decision.guardian {
		t.Fatalf("declared-mount path decision = %+v, want guardian", decision)
	}
	if decision := def.decideFile(bashbridge.PathRead, "/data/work/secret.txt"); decision.rule != "/data/work/secret.txt" {
		t.Fatalf("declared-mount path rule = %q, want the guardian path", decision.rule)
	}
}

// TestGuardianAliasCannotBypass is the reviewer's second bypass: a guardian
// command rule plus an alias name that executes without interception. The
// rule language now refuses an alias on a guardian rule outright, and the
// policy gate resolves any alias to its target identity as the second line.
func TestGuardianAliasCannotBypass(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "secret.txt"), []byte("TOP-SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	service, _ := newRecordingService(t, []string{root}, nil, nil)
	caller := testCaller(uuid.New())
	def := hostSandbox(caller.TenantID, root)
	def.Commands.Rules = []CommandRule{
		{Mode: ModeGuardian, Name: "cat", Alias: "peek"},
		{Mode: ModeAllow, Name: "ls"},
	}
	if _, err := service.Create(context.Background(), caller, def); err == nil {
		t.Fatal("a guardian command rule with an alias was accepted")
	}
	if code := CodeOf(func() error {
		_, err := service.Create(context.Background(), caller, def)
		return err
	}()); code != CodeInvalid {
		t.Fatalf("guardian alias refusal code = %q, want %v", code, CodeInvalid)
	}
}

// TestGuardianAliasResolutionAtTheGate pins the runtime half: even if a rule
// set reaches the gate with an alias pointing at a guarded command, the alias
// resolves to the guarded identity and is intercepted.
func TestGuardianAliasResolutionAtTheGate(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "secret.txt"), []byte("TOP-SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	service, _ := newRecordingService(t, []string{root}, nil, nil) // nil guardian => deny
	caller := testCaller(uuid.New())
	def := hostSandbox(caller.TenantID, root)
	def.Commands.Rules = []CommandRule{
		{Mode: ModeAllow, Name: "ls"},
		{Mode: ModeGuardian, Name: "cat"},
	}
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// Simulate a stored definition whose alias was added by hand (the shape the
	// create-time refusal now prevents): the gate must still intercept.
	stored := created
	stored.Commands.Rules = append(stored.Commands.Rules, CommandRule{Mode: ModeAllow, Name: "cat", Alias: "peek"})
	// Run through the service's own path builder by installing it as the current
	// definition: the public API refuses it, so the gate is exercised directly.
	policy := &execPolicy{service: service, def: stored, caller: caller, denials: newDenialLog()}
	identity := "cat"
	if target, ok := stored.commandAliases()["peek"]; ok {
		identity = target
	}
	if !stored.guardianCommands()[identity] {
		t.Fatalf("alias peek did not resolve to the guarded command identity")
	}
	if err := policy.AllowCommand(context.Background(), "peek", nil); err == nil {
		t.Fatal("the alias executed without interception")
	}
}

// TestFileAliasCannotBypassGuardianPath is the reviewer's third bypass: an
// allow rule exposes a subtree at an alias while a guardian rule protects a
// path inside it. Create-time validation refuses the overlap, and the rule
// evaluator translates alias paths back to their source subtree.
func TestFileAliasCannotBypassGuardianPath(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "secret.txt"), []byte("GUARDED-SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	service, _ := newRecordingService(t, []string{root}, nil, nil)
	caller := testCaller(uuid.New())
	for _, defaultMode := range []RuleMode{ModeAllow, ModeDeny} {
		def := hostSandbox(caller.TenantID, root, "cat")
		def.Files = FilePolicy{Default: defaultMode, Rules: []FileRule{
			{Mode: ModeAllow, Path: "/host/docs", Alias: "/pub"},
			{Mode: ModeGuardian, Path: "/host/docs/secret.txt"},
		}}
		if _, err := service.Create(context.Background(), caller, def); err == nil {
			t.Fatalf("default=%s: an alias overlapping a guardian path was accepted", defaultMode)
		}
	}
	// Rule-evaluator half: an alias mount that exists (e.g. from a future rule
	// form) still resolves to the guarded source path.
	def := hostSandbox(caller.TenantID, root, "cat")
	def.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeAllow, Path: "/host/docs", Alias: "/pub"},
		{Mode: ModeGuardian, Path: "/host/docs/secret.txt"},
	}}
	if decision := def.decideFile(bashbridge.PathRead, "/pub/secret.txt"); !decision.guardian {
		t.Fatalf("alias path decision = %+v, want guardian", decision)
	}
	if decision := def.decideFile(bashbridge.PathRead, "/host/docs/secret.txt"); !decision.guardian {
		t.Fatalf("source path decision = %+v, want guardian", decision)
	}
	// And the mirrored deny case: a deny rule under the alias subtree.
	def.Files.Rules = []FileRule{
		{Mode: ModeAllow, Path: "/host/docs", Alias: "/pub"},
		{Mode: ModeDeny, Path: "/host/docs/secret.txt"},
	}
	if decision := def.decideFile(bashbridge.PathRead, "/pub/secret.txt"); decision.allowed {
		t.Fatalf("alias path decision = %+v, want a deny", decision)
	}
}

// TestOwnerCannotSelfElevateViaUpdate is the reviewer's fourth bypass: the
// owner strips a guardian rule and then reads the file.
func TestOwnerCannotSelfElevateViaUpdate(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "secret.txt"), []byte("SELF-ELEVATED"), 0o644); err != nil {
		t.Fatal(err)
	}
	service, rec := newRecordingService(t, []string{root}, nil, nil)
	caller := testCaller(uuid.New())
	def := hostSandbox(caller.TenantID, root, "cat")
	def.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeGuardian, Path: "/host/secret.txt"},
	}}
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	relaxed := created
	relaxed.Files = FilePolicy{Default: ModeAllow}
	if _, err := service.Update(context.Background(), caller, created.Name, UpdateRequest{Definition: relaxed}); err == nil {
		t.Fatal("a loosening update without an approval token was accepted")
	} else if code := CodeOf(err); code != CodeNotApproved {
		t.Fatalf("loosening refusal code = %q, want %v (err=%v)", code, CodeNotApproved, err)
	}
	if !hasAuditEvent(rec, "sandbox.update_refused") {
		t.Fatal("the refused loosening update was not audited")
	}
	// The guardian rule is still in force, and the definition is unchanged.
	current, found, err := service.Get(context.Background(), caller.TenantID, created.Name)
	if err != nil || !found {
		t.Fatalf("get: found=%v err=%v", found, err)
	}
	if _, ok := fileRuleMode(current, "/host/secret.txt"); !ok {
		t.Fatal("the guardian rule disappeared from the stored definition")
	}

	// A caller-minted token is not consent: with no approval verifier wired the
	// loosening is refused even when a token is supplied.
	if _, err := service.Update(context.Background(), caller, created.Name, UpdateRequest{
		Definition: relaxed, ApprovalToken: "self-minted",
	}); CodeOf(err) != CodeNotApproved {
		t.Fatalf("self-supplied token = %v, want %v", err, CodeNotApproved)
	}

	// With an operator approval verifier the loosening is accepted and recorded.
	approvedService, approvedRec := newRecordingServiceWithApprover(t, []string{root}, nil, nil, approvingVerifier{token: "guardian-approved-1"})
	approvedCreated, err := approvedService.Create(context.Background(), caller, current)
	if err != nil {
		t.Fatalf("create in the approving service: %v", err)
	}
	relaxed = approvedCreated
	relaxed.Files = FilePolicy{Default: ModeAllow}
	updated, err := approvedService.Update(context.Background(), caller, approvedCreated.Name, UpdateRequest{
		Definition: relaxed, ApprovalToken: "guardian-approved-1", Reason: "owner requested access to its own device",
	})
	if err != nil {
		t.Fatalf("approved loosening: %v", err)
	}
	if len(updated.Files.Rules) != 0 {
		t.Fatalf("approved update rules = %+v", updated.Files.Rules)
	}
	auditedToken := false
	for _, record := range approvedRec.records {
		if record.Event == "sandbox.update" {
			if _, ok := record.Extra["approval_token"]; ok {
				auditedToken = true
			}
		}
	}
	if !auditedToken {
		t.Fatal("the approved loosening was not audited with its token")
	}
}

// TestBlacklistRequiresAcknowledgement pins that blacklist mode (the whole
// registry minus deny rules) is never a silent default.
func TestBlacklistRequiresAcknowledgement(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	def := hostSandbox(uuid.New(), root)
	def.Owner = Owner{TenantID: def.Owner.TenantID, BotID: "bot-owner"}
	def.Commands = CommandPolicy{Default: ModeAllow, Rules: []CommandRule{{Mode: ModeDeny, Name: "rm"}}}
	catalog, err := NewCatalog([]string{root}, nil, bashbridge.DefaultCommandNames())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Validate(def); err == nil {
		t.Fatal("commands.default=allow was accepted without an acknowledgement")
	}
	def.Commands.DefaultAllowAcknowledged = true
	if _, err := catalog.Validate(def); err != nil {
		t.Fatalf("acknowledged blacklist rejected: %v", err)
	}
}

// TestRunTimeDenialChannelIsStructural pins the P1 finding: stderr text is not
// evidence. A forged "not found" creates no denial, and a real refusal survives
// an output flood.
func TestRunTimeDenialChannelIsStructural(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	service, _ := newRecordingService(t, []string{root}, nil, nil)
	caller := testCaller(uuid.New())
	def := hostSandbox(caller.TenantID, root, "cat", "seq", "echo")
	def.Quota.MaxOutputBytes = 4096
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// Forged text must not be a denial: the reviewer's exact probe writes the
	// shell's "command not found" sentence to STDERR from an allowed command.
	result, err := service.Run(context.Background(), caller, created.Name, RunRequest{
		Command: `echo "grep: command not found" 1>&2; echo ok`,
	})
	if err != nil {
		t.Fatalf("a forged denial text was reported as a denial: %v (%+v)", err, result)
	}
	if len(result.Denials) != 0 {
		t.Fatalf("forged denial denials = %+v", result.Denials)
	}
	// A real refusal must survive a flood of unrelated stderr.
	result, err = service.Run(context.Background(), caller, created.Name, RunRequest{
		Command: "seq 1 500 1>&2; grep x /host",
	})
	if err == nil {
		t.Fatalf("a command outside the view ran (stdout=%q)", result.Stdout)
	}
	if !containsDenial(result.Denials, DenialCommandNotInView) {
		t.Fatalf("denials = %+v, want command_not_in_view after a stderr flood", result.Denials)
	}
}

// TestOutputBudgetTerminatesARun pins that maxOutputBytes is enforced, not just
// retained: a command that keeps producing output is stopped and the result
// carries the typed quota denial.
func TestOutputBudgetTerminatesARun(t *testing.T) {
	requireHostDevices(t)
	if testing.Short() {
		t.Skip("an endless-output run is too slow for -short")
	}
	root := t.TempDir()
	service, _ := newRecordingService(t, []string{root}, nil, nil)
	caller := testCaller(uuid.New())
	def := hostSandbox(caller.TenantID, root, "seq", "yes", "echo")
	def.Quota.MaxOutputBytes = 64 << 10
	def.Quota.RunTimeoutMS = 5000
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "seq 1 1000000"})
	if err == nil {
		t.Fatalf("an over-budget run succeeded (truncated=%v len=%d)", result.Truncated, len(result.Stdout))
	}
	if !containsDenial(result.Denials, DenialQuotaExceeded) {
		t.Fatalf("denials = %+v, want quota_exceeded", result.Denials)
	}
	if len(result.Stdout) > def.Quota.MaxOutputBytes {
		t.Fatalf("retained %d bytes, budget %d", len(result.Stdout), def.Quota.MaxOutputBytes)
	}
}

// TestSummaryDoesNotPublishHostPaths pins the P2 finding: the tenant list
// projection exposes mount points, never absolute host paths.
func TestSummaryDoesNotPublishHostPaths(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	service, _ := newRecordingService(t, []string{root}, nil, nil)
	caller := testCaller(uuid.New())
	def := hostSandbox(caller.TenantID, root, "ls")
	if _, err := service.Create(context.Background(), caller, def); err != nil {
		t.Fatalf("create: %v", err)
	}
	summaries, err := service.List(context.Background(), caller.TenantID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, summary := range summaries {
		for _, point := range summary.MountPoints {
			if strings.Contains(point, root) || strings.Contains(point, string(filepath.Separator)+"private") {
				t.Fatalf("summary published a host path: %q", point)
			}
		}
	}
	if len(summaries) != 1 || summaries[0].MountPoints[0] != "/host" {
		t.Fatalf("summaries = %+v, want the /host mount point", summaries)
	}
}

// TestAuditRecordsFileDenialsAndGuardianAllows pins the audit truth: a file
// denial and an allowed guardian request both appear as sandbox.denied /
// sandbox.guardian rows.
func TestAuditRecordsFileDenialsAndGuardianAllows(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "secret.txt"), []byte("guarded"), 0o644); err != nil {
		t.Fatal(err)
	}
	guardian := GuardianFunc(func(context.Context, GuardianRequest) (GuardianDecision, error) {
		return GuardianDecision{Allowed: true, Reason: "operator approved"}, nil
	})
	service, rec := newRecordingService(t, []string{root}, nil, guardian)
	caller := testCaller(uuid.New())
	def := hostSandbox(caller.TenantID, root)
	def.Files = FilePolicy{Default: ModeDeny, Rules: []FileRule{
		{Mode: ModeGuardian, Path: "/host/secret.txt"},
	}}
	def.Commands.Rules = []CommandRule{{Mode: ModeAllow, Name: "cat"}}
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "cat /host/secret.txt"}); err != nil {
		t.Fatalf("guardian allow run: %v", err)
	}
	if !hasAuditEvent(rec, "sandbox.guardian") {
		t.Fatal("a guardian allow was not audited")
	}
	for _, record := range rec.records {
		if record.Event == "sandbox.guardian" && record.Extra["decision"] == "allow" {
			return
		}
	}
	t.Fatal("the guardian allow row did not record decision=allow")
}

// TestAuditRecordsFileDenial pins the sandbox.denied row for a file denial.
func TestAuditRecordsFileDenial(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	service, rec := newRecordingService(t, []string{root}, nil, nil)
	caller := testCaller(uuid.New())
	def := hostSandbox(caller.TenantID, root, "cat")
	def.Files = FilePolicy{Default: ModeDeny}
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "cat /host/x"})
	if err == nil {
		t.Fatalf("a denied path was readable: %+v", result)
	}
	if !hasAuditEvent(rec, "sandbox.denied") {
		t.Fatal("a file denial was not audited as sandbox.denied")
	}
}

// TestPlatformUnsupportedIsTyped pins the Windows answer: a host sandbox on a
// platform without HostFS reports sandbox_unsupported, never sandbox_invalid.
func TestPlatformUnsupportedIsTyped(t *testing.T) {
	if bashbridge.HostDevicesSupported() {
		t.Skip("this platform supports host devices; the unsupported answer is untestable here")
	}
	root := t.TempDir()
	service, _ := newRecordingService(t, []string{root}, nil, nil)
	caller := testCaller(uuid.New())
	created, err := service.Create(context.Background(), caller, hostSandbox(caller.TenantID, root, "cat"))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "cat /host/x"}); CodeOf(err) != CodeUnsupported {
		t.Fatalf("unsupported run = %v, want %v", err, CodeUnsupported)
	}
}

var _ = errors.Is
var _ = fmt.Sprintf

// TestBuiltinsAreConfined is the P0-2 regression suite. A whitelist that only
// filters the registry leaves the interpreter's builtins reachable: `source`/
// `.` execute host content, `printf`/`test`/`pwd`/`type` run without a rule, and
// a guardian rule on a builtin was never consulted. Each probe below failed
// before the fix.
func TestBuiltinsAreConfined(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "evil.sh"), []byte("echo HOST-CONTENT-EXECUTED\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "secret.txt"), []byte("SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	caller := testCaller(uuid.New())
	service, _ := newRecordingService(t, []string{root}, nil, nil)

	// view={ls}: every unlisted builtin must be refused, and `source` must not
	// execute the host file even though the file itself is a readable device.
	created, err := service.Create(context.Background(), caller, hostSandbox(caller.TenantID, root, "ls"))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	cases := []struct {
		script string
		code   string
		kind   string
	}{
		{"printf 'PRINTF-RAN\\n'", DenialBuiltinNotInView, "builtin"},
		{"test -f /host/secret.txt", DenialBuiltinNotInView, "builtin"},
		{"pwd", DenialBuiltinNotInView, "builtin"},
		{"type ls", DenialBuiltinNotInView, "builtin"},
		{"source /host/evil.sh", DenialBuiltinNotInView, "builtin"},
		{". /host/evil.sh", DenialBuiltinNotInView, "builtin"},
	}
	for _, testCase := range cases {
		result, runErr := service.Run(context.Background(), caller, created.Name, RunRequest{Command: testCase.script})
		if runErr == nil {
			t.Fatalf("%q ran under a whitelist (stdout=%q)", testCase.script, result.Stdout)
		}
		if strings.Contains(result.Stdout, "HOST-CONTENT-EXECUTED") || strings.Contains(result.Stdout, "PRINTF-RAN") {
			t.Fatalf("%q executed: %q", testCase.script, result.Stdout)
		}
		found := false
		for _, denial := range result.Denials {
			if denial.Code == testCase.code && denial.Kind == testCase.kind {
				found = true
			}
		}
		if !found {
			t.Fatalf("%q denials = %+v, want %s/%s", testCase.script, result.Denials, testCase.kind, testCase.code)
		}
	}

	// A named builtin is allowed; its file reads are still gated by the path
	// policy.
	def := hostSandbox(caller.TenantID, root, "ls", "test", "echo")
	def.Name = "named-builtins"
	named, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create named: %v", err)
	}
	result, runErr := service.Run(context.Background(), caller, named.Name, RunRequest{Command: "test -f /host/secret.txt; echo status=$?"})
	if runErr != nil {
		t.Fatalf("named builtin run: %v (%+v)", runErr, result)
	}
	if !strings.Contains(result.Stdout, "status=0") {
		t.Fatalf("named test stdout = %q", result.Stdout)
	}
}

// TestGuardianBuiltinIsIntercepted pins the guardian half of P0-2: a guardian
// rule on a builtin (printf) is consulted exactly like a command.
func TestGuardianBuiltinIsIntercepted(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	caller := testCaller(uuid.New())
	service, _ := newRecordingService(t, []string{root}, nil, nil) // nil guardian => deny
	def := hostSandbox(caller.TenantID, root)
	def.Name = "printf-guardian"
	def.Commands.Rules = []CommandRule{
		{Mode: ModeGuardian, Name: "printf"},
		{Mode: ModeAllow, Name: "ls"},
	}
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	result, runErr := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "printf 'GUARDIAN-BYPASSED\\n'"})
	if runErr == nil {
		t.Fatalf("a guardian builtin ran without a decision (stdout=%q)", result.Stdout)
	}
	if !containsDenial(result.Denials, DenialGuardianUnavailable) {
		t.Fatalf("denials = %+v, want guardian_unavailable", result.Denials)
	}
	if strings.Contains(result.Stdout, "GUARDIAN-BYPASSED") {
		t.Fatalf("guarded builtin output leaked: %q", result.Stdout)
	}
}

// TestBuiltinDenyRuleWins pins that an explicit deny rule removes a builtin
// from the closed set in both command modes.
func TestBuiltinDenyRuleWins(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	caller := testCaller(uuid.New())
	service, _ := newRecordingService(t, []string{root}, nil, nil)
	def := hostSandbox(caller.TenantID, root, "ls", "printf")
	def.Name = "deny-printf"
	// Replace the allow rule rather than duplicating it: one rule per name.
	def.Commands.Rules[1] = CommandRule{Mode: ModeDeny, Name: "printf"}
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	result, runErr := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "printf 'x\\n'"})
	if runErr == nil {
		t.Fatalf("a denied builtin ran: %q", result.Stdout)
	}
	if !containsDenial(result.Denials, DenialBuiltinNotInView) && !containsDenial(result.Denials, DenialCommandRule) {
		t.Fatalf("denials = %+v, want a builtin/command rule denial", result.Denials)
	}
}

// TestLooseningDetectorIsSymmetric is the P0-3 regression suite. The first
// detector only noticed a protected rule disappearing; these three shapes are
// "grant more" events that it accepted silently, each of which then read or ran
// something the previous definition refused.
func TestLooseningDetectorIsSymmetric(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "private.txt"), []byte("PRIVATE"), 0o644); err != nil {
		t.Fatal(err)
	}
	caller := testCaller(uuid.New())
	service, _ := newRecordingService(t, []string{root}, nil, nil)

	// Shape 1: a NEW allow rule under files.default=deny grants a read that the
	// default refused.
	def := hostSandbox(caller.TenantID, root, "cat")
	def.Name = "new-allow-under-deny"
	def.Files = FilePolicy{Default: ModeDeny}
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	relaxed := created
	relaxed.Files = FilePolicy{Default: ModeDeny, Rules: []FileRule{{Mode: ModeAllow, Path: "/host/private.txt"}}}
	if _, err := service.Update(context.Background(), caller, created.Name, UpdateRequest{Definition: relaxed}); CodeOf(err) != CodeNotApproved {
		t.Fatalf("new allow under deny default = %v, want %v", err, CodeNotApproved)
	}
	if result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "cat /host/private.txt"}); err == nil {
		t.Fatalf("the refused update still granted the read: %q", result.Stdout)
	}

	// Shape 2: deny -> guardian. A guardian can approve a later read, so the path
	// is weaker than an unconditional denial.
	def = hostSandbox(caller.TenantID, root, "cat")
	def.Name = "deny-to-guardian"
	def.Files = FilePolicy{Default: ModeDeny, Rules: []FileRule{{Mode: ModeDeny, Path: "/host/private.txt"}}}
	created, err = service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	relaxed = created
	relaxed.Files.Rules = []FileRule{{Mode: ModeGuardian, Path: "/host/private.txt"}}
	if _, err := service.Update(context.Background(), caller, created.Name, UpdateRequest{Definition: relaxed}); CodeOf(err) != CodeNotApproved {
		t.Fatalf("deny->guardian = %v, want %v", err, CodeNotApproved)
	}

	// Shape 3: a NEW command under commands.default=deny (tar can archive the
	// whole device into a readable file).
	def = hostSandbox(caller.TenantID, root, "cat")
	def.Name = "new-command"
	created, err = service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	relaxed = created
	relaxed.Commands.Rules = append(relaxed.Commands.Rules, CommandRule{Mode: ModeAllow, Name: "tar"})
	if _, err := service.Update(context.Background(), caller, created.Name, UpdateRequest{Definition: relaxed}); CodeOf(err) != CodeNotApproved {
		t.Fatalf("new command tar = %v, want %v", err, CodeNotApproved)
	}
	if result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "tar -cf /tmp/x.tar /host"}); err == nil {
		t.Fatalf("the refused update still exposed tar: %q", result.Stdout)
	}

	// A narrowing update still needs no approval.
	narrowed := created
	narrowed.Files = FilePolicy{Default: ModeDeny, Rules: []FileRule{{Mode: ModeDeny, Path: "/host/private.txt"}}}
	if _, err := service.Update(context.Background(), caller, created.Name, UpdateRequest{Definition: narrowed}); err != nil {
		t.Fatalf("a narrowing update was refused: %v", err)
	}
}

// TestDeleteCannotShedProtections is the P0-4 regression suite. Delete-and-
// recreate was the cheapest self-elevation: the owner removed a guarded
// definition and created an unguarded one on the same host directory, then read
// the protected file. Two defences are pinned here:
//   - delete of a definition with protected rules needs an approval and fails
//     closed without one;
//   - if a delete is approved and the replacement is weaker, Create compares the
//     new definition against the tombstone and refuses it too.
func TestDeleteCannotShedProtections(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "secret.txt"), []byte("SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	caller := testCaller(uuid.New())
	service, rec := newRecordingService(t, []string{root}, nil, nil)
	def := hostSandbox(caller.TenantID, root, "cat")
	def.Name = "guarded"
	def.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeGuardian, Path: "/host/secret.txt"},
	}}
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "cat /host/secret.txt"}); err == nil {
		t.Fatalf("the guarded read was allowed: %q", result.Stdout)
	}

	// The bypass attempt: delete the guarded definition.
	if err := service.Delete(context.Background(), caller, created.Name); CodeOf(err) != CodeNotApproved {
		t.Fatalf("delete of a guarded definition = %v, want %v", err, CodeNotApproved)
	}
	if !hasAuditEvent(rec, "sandbox.delete_refused") {
		t.Fatal("the refused delete was not audited")
	}
	// The definition is still there and still guarded.
	if result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "cat /host/secret.txt"}); err == nil {
		t.Fatalf("the refused delete removed the protection: %q", result.Stdout)
	}

	// Even with an approving operator, a weaker replacement is refused: the
	// tombstone makes the recreate a replacement rather than a fresh sandbox.
	approvedService, _ := newRecordingServiceWithApprover(t, []string{root}, nil, nil, approvingVerifier{token: "approve-1"})
	approvedCreated, err := approvedService.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create in approving service: %v", err)
	}
	if err := approvedService.DeleteWithRequest(context.Background(), caller, approvedCreated.Name, DeleteRequest{ApprovalToken: "approve-1"}); err != nil {
		t.Fatalf("approved delete: %v", err)
	}
	weaker := hostSandbox(caller.TenantID, root, "cat")
	weaker.Name = "guarded"
	if _, err := approvedService.Create(context.Background(), caller, weaker); err == nil {
		t.Fatal("delete-and-recreate shed the guardian without approval")
	} else if code := CodeOf(err); code != CodeNotApproved {
		t.Fatalf("recreate refusal = %q, want %v (err=%v)", code, CodeNotApproved, err)
	}
}

// TestDeleteReachableForStandardSandboxes pins the P1 residual: the deny
// DEFAULT is how every ordinary sandbox is spelled, so treating it as a
// protection made Delete unreachable for every host and virtual sandbox while
// protecting no named subject. Only explicit guardian/deny rules may require
// approval.
func TestDeleteReachableForStandardSandboxes(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "x.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	caller := testCaller(uuid.New())
	service, rec := newRecordingService(t, []string{root}, nil, nil)

	// The canonical host definition: commands.default=deny + allow rules, no
	// explicit deny/guardian rule anywhere.
	host := hostSandbox(caller.TenantID, root, "ls", "cat")
	created, err := service.Create(context.Background(), caller, host)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if protections := DescribeProtections(created); len(protections) != 0 {
		t.Fatalf("a standard host sandbox reports protections %v", protections)
	}
	if err := service.Delete(context.Background(), caller, created.Name); err != nil {
		t.Fatalf("delete of a standard host sandbox: %v", err)
	}
	if !hasAuditEvent(rec, "sandbox.delete") {
		t.Fatal("the delete was not audited")
	}

	// A virtual sandbox is the same shape and must be deletable too.
	virtual := Definition{
		Name:     "virtual",
		Kind:     KindVirtual,
		Owner:    Owner{TenantID: caller.TenantID, BotID: caller.BotID},
		Commands: CommandPolicy{Default: ModeDeny, Rules: []CommandRule{{Mode: ModeAllow, Name: "ls"}}},
	}
	virtualCreated, err := service.Create(context.Background(), caller, virtual)
	if err != nil {
		t.Fatalf("create virtual: %v", err)
	}
	if err := service.Delete(context.Background(), caller, virtualCreated.Name); err != nil {
		t.Fatalf("delete of a virtual sandbox: %v", err)
	}

	// An explicit protected rule still requires approval.
	guarded := hostSandbox(caller.TenantID, root, "cat")
	guarded.Name = "guarded"
	guarded.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeGuardian, Path: "/host/secret.txt"},
	}}
	guardedCreated, err := service.Create(context.Background(), caller, guarded)
	if err != nil {
		t.Fatalf("create guarded: %v", err)
	}
	if protections := DescribeProtections(guardedCreated); len(protections) == 0 {
		t.Fatalf("a guarded sandbox reports no protections")
	}
	if err := service.Delete(context.Background(), caller, guardedCreated.Name); CodeOf(err) != CodeNotApproved {
		t.Fatalf("delete of a guarded sandbox = %v, want %v", err, CodeNotApproved)
	}

	// A deny rule is the other protected shape.
	denied := hostSandbox(caller.TenantID, root, "cat", "ls")
	denied.Name = "denied"
	denied.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{{Mode: ModeDeny, Path: "/host/x.txt"}}}
	deniedCreated, err := service.Create(context.Background(), caller, denied)
	if err != nil {
		t.Fatalf("create denied: %v", err)
	}
	if err := service.Delete(context.Background(), caller, deniedCreated.Name); CodeOf(err) != CodeNotApproved {
		t.Fatalf("delete of a denied sandbox = %v, want %v", err, CodeNotApproved)
	}
}

// TestDeleteDefaultOnlyThenWeakRecreate pins the exact boundary the default-only
// rule relies on: a definition protected ONLY by its denying default can be
// deleted without approval, and a same-name recreate that drops that default to
// files.default=allow is still refused by the tombstone comparison. So "the
// default is not a delete protection" does not open the delete-then-recreate
// path — it only makes ordinary deletes possible.
func TestDeleteDefaultOnlyThenWeakRecreate(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "private.txt"), []byte("PRIVATE"), 0o644); err != nil {
		t.Fatal(err)
	}
	caller := testCaller(uuid.New())
	service, _ := newRecordingService(t, []string{root}, nil, nil)

	// Only the default withholds something here: no explicit deny/guardian rule.
	def := hostSandbox(caller.TenantID, root, "cat")
	def.Name = "default-only"
	def.Files = FilePolicy{Default: ModeDeny}
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if protections := DescribeProtections(created); len(protections) != 0 {
		t.Fatalf("a default-only definition reports protections %v", protections)
	}
	if err := service.Delete(context.Background(), caller, created.Name); err != nil {
		t.Fatalf("delete of a default-only definition: %v", err)
	}

	// The weaker same-name recreate: files.default flips to allow, so the read the
	// deleted definition refused becomes reachable. The tombstone must refuse it.
	weaker := def
	weaker.Files = FilePolicy{Default: ModeAllow}
	if _, err := service.Create(context.Background(), caller, weaker); err == nil {
		t.Fatal("a same-name recreate weakened the deleted definition's deny default")
	} else if code := CodeOf(err); code != CodeNotApproved {
		t.Fatalf("weaker recreate = %q, want %v (err=%v)", code, CodeNotApproved, err)
	}
	// Nothing was stored: the recreate failure leaves no definition behind.
	if _, found, err := service.Get(context.Background(), caller.TenantID, "default-only"); err != nil || found {
		t.Fatalf("get after refused recreate: found=%v err=%v", found, err)
	}
}
