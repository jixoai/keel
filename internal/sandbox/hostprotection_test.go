package sandbox

// Regression suite for issue #179: host protection is bound to the definition
// that declared it, not to the definition name. A sibling definition over the
// same (or an overlapping) host root inherits the declaring definition's deny
// and guardian file rules at run time. The relation is evaluated from the
// tenant's live definitions, so create/update/delete/recreate cannot drift
// from the declared protections.
//
// The scope is deliberately the tenant: host roots are deployment
// configuration, and a tenant's protection set never names another tenant's
// definitions. The relation also follows the same boundary as the rest of the
// rule language: it gates the gbash file view and translated mapped-command
// argv/cwd, not the syscalls of a mapped host binary (design §3.1).

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/bashbridge"
)

func writeHostFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestSiblingDefinitionCannotBypassGuardianHostProtection is the issue #179
// probe. `guarded` declares a guardian rule on one host file; `sibling` maps
// the same host root with no rules. The sibling's read must be intercepted by
// the declaring definition, not only by the definition name it happens to own.
func TestSiblingDefinitionCannotBypassGuardianHostProtection(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	writeHostFile(t, root, "secret.txt", "SECRET")
	caller := testCaller(uuid.New())
	service, rec := newRecordingService(t, []string{root}, nil, nil)

	guarded := hostSandbox(caller.TenantID, root, "cat")
	guarded.Name = "guarded"
	guarded.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeGuardian, Path: "/host/secret.txt"},
	}}
	if _, err := service.Create(context.Background(), caller, guarded); err != nil {
		t.Fatalf("create guarded: %v", err)
	}

	// With no guardian transport wired the guarded definition fails closed.
	result, err := service.Run(context.Background(), caller, "guarded", RunRequest{Command: "cat /host/secret.txt"})
	if err == nil {
		t.Fatalf("the guarded definition allowed the file: %q", result.Stdout)
	}
	if strings.Contains(result.Stdout, "SECRET") {
		t.Fatalf("the guarded definition exposed the file: %q", result.Stdout)
	}

	// The inherit branch: the sibling create is accepted and its run is
	// evaluated against the declaring definition's protection.
	sibling := hostSandbox(caller.TenantID, root, "cat")
	sibling.Name = "sibling"
	if _, err := service.Create(context.Background(), caller, sibling); err != nil {
		t.Fatalf("sibling create: %v", err)
	}
	result, err = service.Run(context.Background(), caller, "sibling", RunRequest{Command: "cat /host/secret.txt"})
	if err == nil {
		t.Fatalf("sibling bypassed the guardian: stdout=%q", result.Stdout)
	}
	if strings.Contains(result.Stdout, "SECRET") {
		t.Fatalf("sibling exposed the guarded file: %q", result.Stdout)
	}
	if !containsDenial(result.Denials, DenialGuardianUnavailable) {
		t.Fatalf("sibling denials = %+v, want %s", result.Denials, DenialGuardianUnavailable)
	}

	// The audit row names the declaring sandbox, so an operator can see why a
	// sibling run was intercepted.
	found := false
	for _, record := range rec.records {
		if record.Event == "sandbox.guardian" && record.Extra["source_sandbox"] == "guarded" {
			found = true
		}
	}
	if !found {
		t.Fatal("the inherited guardian audit row does not name the declaring sandbox")
	}
}

// TestSiblingDefinitionCannotBypassDenyHostProtection pins the deny half: an
// explicit deny is not a guardian that can be approved, so a sibling read must
// be refused outright.
func TestSiblingDefinitionCannotBypassDenyHostProtection(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	writeHostFile(t, root, "secret.txt", "SECRET")
	caller := testCaller(uuid.New())
	service, _ := newRecordingService(t, []string{root}, nil, nil)

	guarded := hostSandbox(caller.TenantID, root, "cat")
	guarded.Name = "guarded"
	guarded.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeDeny, Path: "/host/secret.txt"},
	}}
	if _, err := service.Create(context.Background(), caller, guarded); err != nil {
		t.Fatalf("create guarded: %v", err)
	}

	sibling := hostSandbox(caller.TenantID, root, "cat")
	sibling.Name = "sibling"
	if _, err := service.Create(context.Background(), caller, sibling); err != nil {
		t.Fatalf("sibling create: %v", err)
	}
	result, err := service.Run(context.Background(), caller, "sibling", RunRequest{Command: "cat /host/secret.txt"})
	if err == nil {
		t.Fatalf("sibling bypassed the deny rule: stdout=%q", result.Stdout)
	}
	if strings.Contains(result.Stdout, "SECRET") {
		t.Fatalf("sibling exposed the denied file: %q", result.Stdout)
	}
	if !containsDenial(result.Denials, DenialFileRule) {
		t.Fatalf("sibling denials = %+v, want %s", result.Denials, DenialFileRule)
	}
}

// TestHostProtectionIsOrderIndependent pins that the relation is derived from
// the live definitions: a sibling created before the guarding definition is
// constrained as soon as the guardian exists.
func TestHostProtectionIsOrderIndependent(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	writeHostFile(t, root, "secret.txt", "SECRET")
	caller := testCaller(uuid.New())
	service, _ := newRecordingService(t, []string{root}, nil, nil)

	sibling := hostSandbox(caller.TenantID, root, "cat")
	sibling.Name = "sibling"
	if _, err := service.Create(context.Background(), caller, sibling); err != nil {
		t.Fatalf("sibling create: %v", err)
	}
	// Before the declaration exists the sibling may read the file.
	result, err := service.Run(context.Background(), caller, "sibling", RunRequest{Command: "cat /host/secret.txt"})
	if err != nil || !strings.Contains(result.Stdout, "SECRET") {
		t.Fatalf("baseline sibling read: err=%v stdout=%q", err, result.Stdout)
	}

	guarded := hostSandbox(caller.TenantID, root, "cat")
	guarded.Name = "guarded"
	guarded.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeGuardian, Path: "/host/secret.txt"},
	}}
	if _, err := service.Create(context.Background(), caller, guarded); err != nil {
		t.Fatalf("create guarded: %v", err)
	}
	result, err = service.Run(context.Background(), caller, "sibling", RunRequest{Command: "cat /host/secret.txt"})
	if err == nil {
		t.Fatalf("a later guardian did not constrain the existing sibling: stdout=%q", result.Stdout)
	}
	if strings.Contains(result.Stdout, "SECRET") {
		t.Fatalf("sibling exposed the guarded file: %q", result.Stdout)
	}

	// Deleting and recreating the sibling does not shed the declaring
	// definition's restriction.
	if err := service.Delete(context.Background(), caller, "sibling"); err != nil {
		t.Fatalf("delete sibling: %v", err)
	}
	if _, err := service.Create(context.Background(), caller, sibling); err != nil {
		t.Fatalf("recreate sibling: %v", err)
	}
	result, err = service.Run(context.Background(), caller, "sibling", RunRequest{Command: "cat /host/secret.txt"})
	if err == nil || strings.Contains(result.Stdout, "SECRET") {
		t.Fatalf("recreated sibling read: err=%v stdout=%q", err, result.Stdout)
	}
}

// TestHostProtectionBindsCanonicalHostPathsNotNames pins the device-level
// binding: the guarding definition mounts a parent root and protects a nested
// subtree; a sibling that mounts only the nested subtree inherits the rule.
func TestHostProtectionBindsCanonicalHostPathsNotNames(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	writeHostFile(t, sub, "secret.txt", "SECRET")
	caller := testCaller(uuid.New())
	service, _ := newRecordingService(t, []string{root, sub}, nil, nil)

	guarded := hostSandbox(caller.TenantID, root, "cat")
	guarded.Name = "guarded"
	guarded.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeGuardian, Path: "/host/sub/secret.txt"},
	}}
	if _, err := service.Create(context.Background(), caller, guarded); err != nil {
		t.Fatalf("create guarded: %v", err)
	}

	sibling := hostSandbox(caller.TenantID, sub, "cat")
	sibling.Name = "sibling"
	if _, err := service.Create(context.Background(), caller, sibling); err != nil {
		t.Fatalf("sibling create: %v", err)
	}
	result, err := service.Run(context.Background(), caller, "sibling", RunRequest{Command: "cat /host/secret.txt"})
	if err == nil {
		t.Fatalf("a sibling over the protected subtree was allowed: stdout=%q", result.Stdout)
	}
	if strings.Contains(result.Stdout, "SECRET") {
		t.Fatalf("sibling exposed the guarded file: %q", result.Stdout)
	}
}

// TestHostProtectionCoversAliasReach pins the alias path: the sibling's alias
// mount resolves to the protected host subtree, so the inherited rule applies
// there too.
func TestHostProtectionCoversAliasReach(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	writeHostFile(t, root, "secret.txt", "SECRET")
	caller := testCaller(uuid.New())
	service, _ := newRecordingService(t, []string{root}, nil, nil)

	guarded := hostSandbox(caller.TenantID, root, "cat")
	guarded.Name = "guarded"
	guarded.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeGuardian, Path: "/host/secret.txt"},
	}}
	if _, err := service.Create(context.Background(), caller, guarded); err != nil {
		t.Fatalf("create guarded: %v", err)
	}

	sibling := hostSandbox(caller.TenantID, root, "cat")
	sibling.Name = "sibling"
	sibling.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeAllow, Path: "/host", Alias: "/pub"},
	}}
	if _, err := service.Create(context.Background(), caller, sibling); err != nil {
		t.Fatalf("sibling create: %v", err)
	}
	result, err := service.Run(context.Background(), caller, "sibling", RunRequest{Command: "cat /pub/secret.txt"})
	if err == nil {
		t.Fatalf("the alias bypassed the guardian: stdout=%q", result.Stdout)
	}
	if strings.Contains(result.Stdout, "SECRET") {
		t.Fatalf("the alias exposed the guarded file: %q", result.Stdout)
	}
}

// TestHostProtectionFollowsADeclaringUpdate pins update: adding a guardian is
// a narrowing update and immediately constrains existing siblings; deleting
// the guarded definition without approval is still refused, so the sibling
// cannot shed the protection through the guarded definition's lifecycle.
func TestHostProtectionFollowsADeclaringUpdate(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	writeHostFile(t, root, "secret.txt", "SECRET")
	caller := testCaller(uuid.New())
	service, _ := newRecordingService(t, []string{root}, nil, nil)

	sibling := hostSandbox(caller.TenantID, root, "cat")
	sibling.Name = "sibling"
	if _, err := service.Create(context.Background(), caller, sibling); err != nil {
		t.Fatalf("sibling create: %v", err)
	}
	guarded := hostSandbox(caller.TenantID, root, "cat")
	guarded.Name = "guarded"
	if _, err := service.Create(context.Background(), caller, guarded); err != nil {
		t.Fatalf("create guarded: %v", err)
	}

	// The baseline: with no rule declared the sibling reads the file.
	result, err := service.Run(context.Background(), caller, "sibling", RunRequest{Command: "cat /host/secret.txt"})
	if err != nil || !strings.Contains(result.Stdout, "SECRET") {
		t.Fatalf("baseline sibling read: err=%v stdout=%q", err, result.Stdout)
	}

	// A tightening update (add a guardian rule) needs no approval.
	current, found, err := service.Get(context.Background(), caller.TenantID, "guarded")
	if err != nil || !found {
		t.Fatalf("get guarded: found=%v err=%v", found, err)
	}
	tightened := current
	tightened.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeGuardian, Path: "/host/secret.txt"},
	}}
	if _, err := service.Update(context.Background(), caller, "guarded", UpdateRequest{Definition: tightened}); err != nil {
		t.Fatalf("tightening update: %v", err)
	}
	result, err = service.Run(context.Background(), caller, "sibling", RunRequest{Command: "cat /host/secret.txt"})
	if err == nil {
		t.Fatalf("the tightened guardian did not constrain the sibling: stdout=%q", result.Stdout)
	}
	if strings.Contains(result.Stdout, "SECRET") {
		t.Fatalf("sibling exposed the guarded file after update: %q", result.Stdout)
	}

	// The guarded definition cannot be deleted without approval, so the
	// sibling cannot wait for the declaration to disappear.
	if err := service.Delete(context.Background(), caller, "guarded"); CodeOf(err) != CodeNotApproved {
		t.Fatalf("delete guarded = %v, want %v", err, CodeNotApproved)
	}
	result, err = service.Run(context.Background(), caller, "sibling", RunRequest{Command: "cat /host/secret.txt"})
	if err == nil || strings.Contains(result.Stdout, "SECRET") {
		t.Fatalf("sibling read after refused delete: err=%v stdout=%q", err, result.Stdout)
	}
}

// TestHostProtectionDoesNotCrossTenantBoundary documents the relation's scope: a
// tenant's protection set is derived only from that tenant's definitions. A host
// root shared by two tenants is a deployment configuration choice, not a sibling
// definition in either tenant.
func TestHostProtectionDoesNotCrossTenantBoundary(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	writeHostFile(t, root, "secret.txt", "SECRET")
	tenantA, tenantB := uuid.New(), uuid.New()
	ownerA := testCaller(tenantA)
	ownerB := testCaller(tenantB)
	service, _ := newRecordingService(t, []string{root}, nil, nil)

	guarded := hostSandbox(tenantA, root, "cat")
	guarded.Name = "guarded"
	guarded.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeDeny, Path: "/host/secret.txt"},
	}}
	if _, err := service.Create(context.Background(), ownerA, guarded); err != nil {
		t.Fatalf("create guarded: %v", err)
	}

	sibling := hostSandbox(tenantB, root, "cat")
	sibling.Name = "sibling"
	if _, err := service.Create(context.Background(), ownerB, sibling); err != nil {
		t.Fatalf("create tenant B sibling: %v", err)
	}
	result, err := service.Run(context.Background(), ownerB, "sibling", RunRequest{Command: "cat /host/secret.txt"})
	if err != nil || !strings.Contains(result.Stdout, "SECRET") {
		t.Fatalf("tenant B read: err=%v stdout=%q (the relation is tenant-scoped by design)", err, result.Stdout)
	}
}

// TestCreateStoresCanonicalMountHostPath pins the invariant the protection
// index depends on: a stored definition names the canonical host device, not
// the symlink path the caller supplied, so two definitions that reach the same
// content agree on the host prefix even when one used a symlink.
func TestCreateStoresCanonicalMountHostPath(t *testing.T) {
	root := t.TempDir()
	link := filepath.Join(t.TempDir(), "host-link")
	if err := os.Symlink(root, link); err != nil {
		t.Skipf("symlink: %v", err)
	}
	service, _ := newRecordingService(t, []string{root}, nil, nil)
	caller := testCaller(uuid.New())
	created, err := service.Create(context.Background(), caller, hostSandbox(caller.TenantID, link, "cat"))
	if err != nil {
		t.Fatalf("create through a symlink: %v", err)
	}
	want, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := created.Mounts[0].HostPath; got != filepath.Clean(want) {
		t.Fatalf("stored host path = %q, want the canonical %q", got, filepath.Clean(want))
	}
}

// recordingGuardian captures the requests a run makes and answers with one
// fixed decision. It is the seam that proves which owner an inherited guardian
// asks.
type recordingGuardian struct {
	mu       sync.Mutex
	requests []GuardianRequest
	decision GuardianDecision
	err      error
	// respond, when non-nil, answers each request individually. The request is
	// still recorded, so a test can assert which declarations were consulted.
	respond func(GuardianRequest) (GuardianDecision, error)
}

func (g *recordingGuardian) Decide(_ context.Context, request GuardianRequest) (GuardianDecision, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.requests = append(g.requests, request)
	if g.respond != nil {
		return g.respond(request)
	}
	return g.decision, g.err
}

func (g *recordingGuardian) snapshot() []GuardianRequest {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]GuardianRequest(nil), g.requests...)
}

// TestInheritedGuardianAsksTheDeclaringDefinitionsOwner pins the authority
// binding: a sibling run by another Bot in the same tenant asks the OWNER OF
// THE DECLARING DEFINITION, not the running definition's owner. Otherwise a
// sibling owner could answer its own inherited guardian and grant itself the
// reach the declaring definition withheld.
func TestInheritedGuardianAsksTheDeclaringDefinitionsOwner(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	writeHostFile(t, root, "secret.txt", "SECRET")
	tenant := uuid.New()
	ownerA := Caller{TenantID: tenant, BotID: "bot-a", AccountID: uuid.New()}
	ownerB := Caller{TenantID: tenant, BotID: "bot-b", AccountID: uuid.New()}
	guardian := &recordingGuardian{decision: GuardianDecision{Allowed: true, DecidedBy: "bot-a"}}
	service, _ := newRecordingService(t, []string{root}, nil, guardian)

	guarded := hostSandbox(tenant, root, "cat")
	guarded.Name = "guarded"
	guarded.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeGuardian, Path: "/host/secret.txt"},
	}}
	if _, err := service.Create(context.Background(), ownerA, guarded); err != nil {
		t.Fatalf("create guarded: %v", err)
	}
	sibling := hostSandbox(tenant, root, "cat")
	sibling.Name = "sibling"
	if _, err := service.Create(context.Background(), ownerB, sibling); err != nil {
		t.Fatalf("create sibling: %v", err)
	}

	result, err := service.Run(context.Background(), ownerB, "sibling", RunRequest{Command: "cat /host/secret.txt"})
	if err != nil {
		t.Fatalf("allowed inherited guardian run: %v (result=%+v)", err, result)
	}
	if !strings.Contains(result.Stdout, "SECRET") {
		t.Fatalf("stdout = %q, want the allowed file content", result.Stdout)
	}
	requests := guardian.snapshot()
	if len(requests) == 0 {
		t.Fatal("the inherited guardian was not asked")
	}
	// The shell may check a path for several actions (stat, then read), so the
	// run can ask more than once; every request must name the declaring owner.
	for _, request := range requests {
		if request.Owner.BotID != "bot-a" {
			t.Fatalf("guardian owner = %q, want the declaring definition's owner bot-a", request.Owner.BotID)
		}
		if request.SourceSandboxName != "guarded" {
			t.Fatalf("source sandbox = %q, want guarded", request.SourceSandboxName)
		}
		if request.Rule != "/host/secret.txt" || request.Subject != "/host/secret.txt" {
			t.Fatalf("guardian rule/subject = %q/%q, want the declaring rule and the requested path", request.Rule, request.Subject)
		}
		if request.SandboxName != "sibling" {
			t.Fatalf("request sandbox = %q, want the running sandbox", request.SandboxName)
		}
	}

	// A deny from the declaring owner is a denial for the sibling as well.
	guardian.mu.Lock()
	guardian.requests = nil
	guardian.decision = GuardianDecision{Allowed: false, Reason: "not for siblings"}
	guardian.mu.Unlock()
	result, err = service.Run(context.Background(), ownerB, "sibling", RunRequest{Command: "cat /host/secret.txt"})
	if err == nil {
		t.Fatalf("the declaring owner's deny was ignored: stdout=%q", result.Stdout)
	}
	if !containsDenial(result.Denials, DenialGuardianDenied) {
		t.Fatalf("denials = %+v, want %s", result.Denials, DenialGuardianDenied)
	}
	if strings.Contains(result.Stdout, "SECRET") {
		t.Fatalf("denied sibling read exposed the file: %q", result.Stdout)
	}
}

// TestInheritedGuardiansAllMustAllow pins the multi-declaration loop: when two
// definitions guard the same host subtree, both owners are consulted and one
// deny refuses the run. A mutation that asks only the first guardian (an allow
// here) makes this test fail.
func TestInheritedGuardiansAllMustAllow(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	writeHostFile(t, root, "secret.txt", "SECRET")
	tenant := uuid.New()
	allowOwner := Caller{TenantID: tenant, BotID: "bot-allow", AccountID: uuid.New()}
	denyOwner := Caller{TenantID: tenant, BotID: "bot-deny", AccountID: uuid.New()}
	runOwner := Caller{TenantID: tenant, BotID: "bot-run", AccountID: uuid.New()}
	guardian := &recordingGuardian{respond: func(request GuardianRequest) (GuardianDecision, error) {
		switch request.SourceSandboxName {
		case "allow-guard":
			return GuardianDecision{Allowed: true, DecidedBy: "bot-allow"}, nil
		case "deny-guard":
			return GuardianDecision{Allowed: false, Reason: "deny-guard withheld the file"}, nil
		default:
			return GuardianDecision{Allowed: false, Reason: "unexpected guardian source " + request.SourceSandboxName}, nil
		}
	}}
	service, _ := newRecordingService(t, []string{root}, nil, guardian)

	newGuard := func(name string, owner Caller) {
		t.Helper()
		def := hostSandbox(tenant, root, "cat")
		def.Name = name
		def.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
			{Mode: ModeGuardian, Path: "/host/secret.txt"},
		}}
		if _, err := service.Create(context.Background(), owner, def); err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
	}
	newGuard("allow-guard", allowOwner)
	newGuard("deny-guard", denyOwner)
	sibling := hostSandbox(tenant, root, "cat")
	sibling.Name = "sibling"
	if _, err := service.Create(context.Background(), runOwner, sibling); err != nil {
		t.Fatalf("create sibling: %v", err)
	}

	result, err := service.Run(context.Background(), runOwner, "sibling", RunRequest{Command: "cat /host/secret.txt"})
	if err == nil {
		t.Fatalf("one denying declaration did not stop the run: stdout=%q", result.Stdout)
	}
	if CodeOf(err) != CodeDenied {
		t.Fatalf("run error = %v, want %s", err, CodeDenied)
	}
	if strings.Contains(result.Stdout, "SECRET") {
		t.Fatalf("the run exposed the guarded file: %q", result.Stdout)
	}
	if !containsDenial(result.Denials, DenialGuardianDenied) {
		t.Fatalf("denials = %+v, want %s", result.Denials, DenialGuardianDenied)
	}
	foundDenyReason := false
	for _, denial := range result.Denials {
		if denial.Code == DenialGuardianDenied && strings.Contains(denial.Reason, "deny-guard withheld") {
			foundDenyReason = true
		}
	}
	if !foundDenyReason {
		t.Fatalf("denials = %+v, want the deny-guard reason", result.Denials)
	}

	// Both declarations must have been consulted; a loop that stops after the
	// first (allow) declaration would leave the deny-guard unseen.
	consulted := map[string]Owner{}
	for _, request := range guardian.snapshot() {
		consulted[request.SourceSandboxName] = request.Owner
	}
	for name, wantOwner := range map[string]string{
		"allow-guard": "bot-allow",
		"deny-guard":  "bot-deny",
	} {
		owner, ok := consulted[name]
		if !ok {
			t.Fatalf("the %s declaration was not consulted; consulted=%v", name, consulted)
		}
		if owner.BotID != wantOwner {
			t.Fatalf("%s request owner = %q, want %q", name, owner.BotID, wantOwner)
		}
	}
}

// TestInheritedHostProtectionGatesMappedCommandArgv pins that the inherited
// relation is applied to the mapped host command's argv path check, not only to
// the gbash virtual commands.
func TestInheritedHostProtectionGatesMappedCommandArgv(t *testing.T) {
	requireHostCommands(t)
	hostRoot := t.TempDir()
	writeHostFile(t, hostRoot, "secret.txt", "SECRET")
	execRoot := t.TempDir()
	executable := writeMappedExecutable(t, execRoot, "show", "#!/bin/sh\nexec /bin/cat \"$1\"\n")
	caller := testCaller(uuid.New())
	service, _ := newHostCommandService(t, hostRoot, execRoot, nil, nil)

	guarded := hostCommandSandbox(caller.TenantID, hostRoot,
		CommandRule{Mode: ModeAllow, Name: "show", Executable: executable})
	guarded.Name = "guarded"
	guarded.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeGuardian, Path: "/host/secret.txt"},
	}}
	if _, err := service.Create(context.Background(), caller, guarded); err != nil {
		t.Fatalf("create guarded: %v", err)
	}
	sibling := hostCommandSandbox(caller.TenantID, hostRoot,
		CommandRule{Mode: ModeAllow, Name: "show", Executable: executable})
	sibling.Name = "sibling"
	if _, err := service.Create(context.Background(), caller, sibling); err != nil {
		t.Fatalf("create sibling: %v", err)
	}

	result, err := service.Run(context.Background(), caller, "sibling", RunRequest{Command: "show /host/secret.txt"})
	if err == nil {
		t.Fatalf("the mapped command bypassed the inherited guardian: stdout=%q", result.Stdout)
	}
	if strings.Contains(result.Stdout, "SECRET") {
		t.Fatalf("the mapped command exposed the guarded file: %q", result.Stdout)
	}
	if !containsDenial(result.Denials, DenialGuardianUnavailable) {
		t.Fatalf("denials = %+v, want %s", result.Denials, DenialGuardianUnavailable)
	}
}

// TestHostProtectionFailsClosedWhenTheIndexCannotBeDerived pins the fail-closed
// side: a stored definition with a protected rule outside any declared device
// makes the tenant's protection set unevaluable, and the run is refused rather
// than executed without its inherited rules.
func TestHostProtectionFailsClosedWhenTheIndexCannotBeDerived(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	writeHostFile(t, root, "secret.txt", "SECRET")
	caller := testCaller(uuid.New())
	catalog, err := NewCatalog([]string{root}, nil, bashbridge.DefaultCommandNames())
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	registry := NewMemoryDefinitions()
	service, err := NewService(ServiceOptions{
		Definitions: registry,
		Catalog:     catalog,
		Logger:      discardLogger(),
	})
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	sibling := hostSandbox(caller.TenantID, root, "cat")
	sibling.Name = "sibling"
	if _, err := service.Create(context.Background(), caller, sibling); err != nil {
		t.Fatalf("create sibling: %v", err)
	}
	// Bypass service validation: a registry implementation may hold a definition
	// from an older slice or another writer. Its protected rule names no device.
	malformed := hostSandbox(caller.TenantID, root, "cat")
	malformed.Name = "malformed"
	malformed.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeGuardian, Path: "/other/secret.txt"},
	}}
	if _, err := registry.Create(context.Background(), malformed); err != nil {
		t.Fatalf("inject malformed definition: %v", err)
	}

	result, err := service.Run(context.Background(), caller, "sibling", RunRequest{Command: "cat /host/secret.txt"})
	if CodeOf(err) != CodeProtectionUnavailable {
		t.Fatalf("run with an unevaluable protection set = %v, want %v", err, CodeProtectionUnavailable)
	}
	if strings.Contains(result.Stdout, "SECRET") {
		t.Fatalf("the run proceeded without its protection set: %q", result.Stdout)
	}

	// A definition with no host device cannot reach host content, so the same
	// malformed host declaration must not block it.
	virtual := Definition{
		Name: "virtual-box", Kind: KindVirtual,
		Owner: Owner{TenantID: caller.TenantID},
		Commands: CommandPolicy{Default: ModeDeny, Rules: []CommandRule{
			{Mode: ModeAllow, Name: "echo"},
		}},
	}
	if _, err := service.Create(context.Background(), caller, virtual); err != nil {
		t.Fatalf("create virtual sandbox: %v", err)
	}
	result, err = service.Run(context.Background(), caller, "virtual-box", RunRequest{Command: "echo ok"})
	if err != nil || result.Stdout != "ok\n" {
		t.Fatalf("virtual run with a malformed host declaration: err=%v stdout=%q", err, result.Stdout)
	}
}
