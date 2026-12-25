package main

// CLI end-to-end for the C.3b slice (change keel-work-ia): device removal and
// the device-bound sandbox tree.
//
// The setup is the same shape as device_cli_test.go: a real temp SQLite tenant,
// the production harnessapi handler and the actual `keel device` / `keel
// sandbox` commands. Only the auth edge is a double. Every constraint under test
// (children, sessions, cycles, foreign device) is the store's own guard, reached
// through the same HTTP routes production registers.
//
// session_sandboxes has no write endpoint yet (deferred with its data layer), so
// the in-use case seeds that one row directly in the tenant database — the same
// thing the store package's own tests do through an unexported helper.

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

type sandboxCLIFixture struct {
	st        *store.Store
	dbPath    string
	tenant    uuid.UUID
	accountID uuid.UUID
	botID     string
	projectID uuid.UUID
	serverURL string
}

func newSandboxCLIFixture(t *testing.T) *sandboxCLIFixture {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "sandbox-cli.db")
	st, err := store.Open(ctx, store.Config{Backend: store.BackendSQLite, DSN: "sqlite:" + dbPath})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "cli-sandbox-"+tenant.String()[:8]); err != nil || !created {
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
	// The OwnerBot handle the CLI's --owner default names.
	bot, err := st.CreateBot(ctx, store.BotRecord{
		TenantID: tenant, ID: "owner", Name: "OwnerBot", ProfileID: profile.ID,
		ModelKind:    "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("create bot: %v", err)
	}
	project, err := st.CreateProject(ctx, store.ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "release",
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	server := deviceCLITestServer(t, st, tenant, account.ID)
	setAccountEnv(t, "owner", "correct horse")
	fixture := &sandboxCLIFixture{
		st: st, dbPath: dbPath, tenant: tenant, accountID: account.ID,
		botID: bot.ID, projectID: project.ProjectID, serverURL: server.URL,
	}
	fixture.addDevice(t, "local")
	return fixture
}

func (f *sandboxCLIFixture) addDevice(t *testing.T, deviceID string) {
	t.Helper()
	// Admit the device through the production handler, as `serve` does: a human
	// caller's root Sandbox is owned by the tenant Owner Bot the fixture
	// provisions. --no-probe keeps the test off the network; admission writes
	// the root in the same transaction.
	code, _, stderr := f.run(t, "device", "add",
		"--name", deviceID, "--address", "ssh://deploy@"+deviceID+":22",
		"--no-probe", "--json")
	if code != 0 {
		t.Fatalf("device add %s exit=%d stderr=%s", deviceID, code, stderr)
	}
}

func (f *sandboxCLIFixture) run(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	full := append(append([]string{}, args...), "--server", f.serverURL)
	return runCLI(t, full...)
}

// rootSandbox reads the root admission created. The root is no longer a
// separate `sandbox create` call; the CLI must show the one the device wrote.
func (f *sandboxCLIFixture) rootSandbox(t *testing.T, deviceID string) sandboxCLIView {
	t.Helper()
	sandboxID := "device://" + deviceID
	for _, sandbox := range f.listSandboxes(t) {
		if sandbox.SandboxID == sandboxID {
			return sandbox
		}
	}
	t.Fatalf("device %s did not expose its root sandbox %s", deviceID, sandboxID)
	return sandboxCLIView{}
}

func (f *sandboxCLIFixture) createSandbox(t *testing.T, deviceID, address, parent, access string) sandboxCLIView {
	t.Helper()
	args := []string{"sandbox", "create", "--device", deviceID, "--address", address, "--json"}
	if parent != "" {
		args = append(args, "--parent", parent)
	}
	if access != "" {
		args = append(args, "--access", access)
	}
	code, stdout, stderr := f.run(t, args...)
	if code != 0 {
		t.Fatalf("sandbox create %s exit=%d stderr=%s", address, code, stderr)
	}
	var answer sandboxCLIAnswer
	if err := json.Unmarshal([]byte(stdout), &answer); err != nil {
		t.Fatalf("sandbox create json: %v\n%s", err, stdout)
	}
	return answer.Sandbox
}

func (f *sandboxCLIFixture) listSandboxes(t *testing.T) []sandboxCLIView {
	t.Helper()
	code, stdout, stderr := f.run(t, "sandbox", "list", "--json")
	if code != 0 {
		t.Fatalf("sandbox list exit=%d stderr=%s", code, stderr)
	}
	var answer sandboxCLIListAnswer
	if err := json.Unmarshal([]byte(stdout), &answer); err != nil {
		t.Fatalf("sandbox list json: %v\n%s", err, stdout)
	}
	return answer.Sandboxes
}

// bindSessionSandbox writes the session_sandboxes row the deferred Session
// grant slice will own. It goes straight into the tenant file because no API
// exists yet; the FK target (the session) is created through the store.
func (f *sandboxCLIFixture) bindSessionSandbox(t *testing.T, sessionID uuid.UUID, sandboxID string) {
	t.Helper()
	matches, err := filepath.Glob(f.dbPath + ".tenants/*.db")
	if err != nil || len(matches) != 1 {
		t.Fatalf("tenant database files = %v (err=%v), want exactly one", matches, err)
	}
	db, err := sql.Open("sqlite", matches[0])
	if err != nil {
		t.Fatalf("open tenant database: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(
		`INSERT INTO session_sandboxes (tenant_id, session_id, sandbox_id) VALUES (?, ?, ?)`,
		f.tenant.String(), sessionID.String(), sandboxID); err != nil {
		t.Fatalf("seed session_sandboxes: %v", err)
	}
}

func sandboxByID(sandboxes []sandboxCLIView, sandboxID string) (sandboxCLIView, bool) {
	for _, sandbox := range sandboxes {
		if sandbox.SandboxID == sandboxID {
			return sandbox, true
		}
	}
	return sandboxCLIView{}, false
}

// TestSandboxCLICreateListDelete is the happy path: a root and a child, the
// list shape (human and JSON), filtering by device, and a delete that leaves the
// root alone.
func TestSandboxCLICreateListDelete(t *testing.T) {
	f := newSandboxCLIFixture(t)

	root := f.rootSandbox(t, "local")
	if root.SandboxID != "device://local" || root.DeviceID != "local" {
		t.Fatalf("root = %+v", root)
	}
	if root.ParentAddress != "" || root.OwnerBotID != f.botID {
		t.Fatalf("root parent/owner = %q/%q, want empty/%q", root.ParentAddress, root.OwnerBotID, f.botID)
	}
	if root.Access != "read,write" {
		t.Fatalf("root access = %q, want default read,write", root.Access)
	}
	if root.CreatedAt == "" || root.UpdatedAt == "" {
		t.Fatalf("root timestamps missing: %+v", root)
	}

	child := f.createSandbox(t, "local", "sandbox://local/support", "device://local", "read")
	if child.ParentAddress != "device://local" || child.Access != "read" {
		t.Fatalf("child = %+v", child)
	}

	// JSON list: both rows, tree order (root before child), exact shape.
	sandboxes := f.listSandboxes(t)
	if len(sandboxes) != 2 {
		t.Fatalf("sandboxes = %d, want 2", len(sandboxes))
	}
	if sandboxes[0].SandboxID != "device://local" || sandboxes[1].SandboxID != "sandbox://local/support" {
		t.Fatalf("list order = %q, %q", sandboxes[0].SandboxID, sandboxes[1].SandboxID)
	}
	childRow, ok := sandboxByID(sandboxes, "sandbox://local/support")
	if !ok || childRow.Access != "read" || childRow.OwnerBotID != f.botID ||
		childRow.ParentAddress != "device://local" || childRow.DeviceID != "local" {
		t.Fatalf("list child = %+v", childRow)
	}

	// Human table and the --device filter.
	code, stdout, stderr := f.run(t, "sandbox", "list", "--device", "local")
	if code != 0 {
		t.Fatalf("sandbox list human exit=%d stderr=%s", code, stderr)
	}
	for _, want := range []string{"ADDRESS", "DEVICE", "PARENT", "OWNER", "ACCESS", "device://local", "sandbox://local/support", "read,write"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("human list missing %q:\n%s", want, stdout)
		}
	}
	code, stdout, stderr = f.run(t, "sandbox", "list", "--device", "ghost", "--json")
	if code != 0 {
		t.Fatalf("sandbox list ghost exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, `"sandboxes": []`) {
		t.Fatalf("unknown device listed rows:\n%s", stdout)
	}

	// Delete the child; the root and the rest of the tree remain.
	code, stdout, stderr = f.run(t, "sandbox", "delete", "sandbox://local/support", "--json")
	if code != 0 {
		t.Fatalf("sandbox delete exit=%d stderr=%s", code, stderr)
	}
	var deleted sandboxDeleteCLIAnswer
	if err := json.Unmarshal([]byte(stdout), &deleted); err != nil {
		t.Fatalf("delete json: %v\n%s", err, stdout)
	}
	if deleted.SandboxID != "sandbox://local/support" || !deleted.Removed {
		t.Fatalf("delete answer = %+v", deleted)
	}
	if sandboxes = f.listSandboxes(t); len(sandboxes) != 1 || sandboxes[0].SandboxID != "device://local" {
		t.Fatalf("after delete = %+v", sandboxes)
	}
}

// TestSandboxCLIGrantRevoke covers the only association the data layer exposes:
// the project grant group. Grant is an upsert; revoke removes only the grant.
func TestSandboxCLIGrantRevoke(t *testing.T) {
	f := newSandboxCLIFixture(t)
	f.rootSandbox(t, "local")
	f.createSandbox(t, "local", "sandbox://local/support", "device://local", "")

	code, stdout, stderr := f.run(t, "sandbox", "grant",
		"--project", f.projectID.String(), "--sandbox", "sandbox://local/support",
		"--access", "write", "--json")
	if code != 0 {
		t.Fatalf("grant exit=%d stderr=%s", code, stderr)
	}
	var granted sandboxGrantCLIAnswer
	if err := json.Unmarshal([]byte(stdout), &granted); err != nil {
		t.Fatalf("grant json: %v\n%s", err, stdout)
	}
	if !granted.Created || granted.Access != "write" ||
		granted.SandboxID != "sandbox://local/support" || granted.ProjectID != f.projectID.String() {
		t.Fatalf("grant answer = %+v", granted)
	}

	// A second grant with a narrower access updates the group; it is not a new row.
	code, stdout, stderr = f.run(t, "sandbox", "grant",
		"--project", f.projectID.String(), "--sandbox", "sandbox://local/support", "--json")
	if code != 0 {
		t.Fatalf("grant upsert exit=%d stderr=%s", code, stderr)
	}
	var updated sandboxGrantCLIAnswer
	if err := json.Unmarshal([]byte(stdout), &updated); err != nil {
		t.Fatalf("grant upsert json: %v\n%s", err, stdout)
	}
	if updated.Created || updated.Access != "read,write" {
		t.Fatalf("upsert answer = %+v, want created=false access=read,write", updated)
	}
	grants, err := f.st.ListProjectSandboxes(context.Background(), f.tenant, f.projectID, 10)
	if err != nil || len(grants) != 1 {
		t.Fatalf("stored grants = %+v (err=%v), want 1", grants, err)
	}

	// Revoke removes the grant; the sandbox itself stays.
	code, stdout, stderr = f.run(t, "sandbox", "revoke",
		"--project", f.projectID.String(), "--sandbox", "sandbox://local/support", "--json")
	if code != 0 {
		t.Fatalf("revoke exit=%d stderr=%s", code, stderr)
	}
	var revoked sandboxRevokeCLIAnswer
	if err := json.Unmarshal([]byte(stdout), &revoked); err != nil {
		t.Fatalf("revoke json: %v\n%s", err, stdout)
	}
	if !revoked.Removed || revoked.SandboxID != "sandbox://local/support" {
		t.Fatalf("revoke answer = %+v", revoked)
	}
	if sandboxes := f.listSandboxes(t); len(sandboxes) != 2 {
		t.Fatalf("revoke touched sandboxes: %+v", sandboxes)
	}

	// A second revoke is refused with the store's own code.
	code, _, stderr = f.run(t, "sandbox", "revoke",
		"--project", f.projectID.String(), "--sandbox", "sandbox://local/support")
	if code == 0 {
		t.Fatal("revoke of a missing grant exited 0")
	}
	if !strings.Contains(stderr, "project_sandbox_not_found") {
		t.Fatalf("stderr did not name project_sandbox_not_found:\n%s", stderr)
	}
}

// TestDeviceCLIRemove is the positive removal: the device and its root sandbox
// disappear, and the root alone does not block it.
func TestDeviceCLIRemove(t *testing.T) {
	f := newSandboxCLIFixture(t)
	f.rootSandbox(t, "local")

	code, stdout, stderr := f.run(t, "device", "remove", "local", "--json")
	if code != 0 {
		t.Fatalf("device remove exit=%d stderr=%s", code, stderr)
	}
	var removed deviceRemoveCLIAnswer
	if err := json.Unmarshal([]byte(stdout), &removed); err != nil {
		t.Fatalf("device remove json: %v\n%s", err, stdout)
	}
	if removed.DeviceID != "local" || !removed.Removed {
		t.Fatalf("remove answer = %+v", removed)
	}

	// The device and its root sandbox are both gone.
	code, stdout, stderr = f.run(t, "device", "list", "--json")
	if code != 0 {
		t.Fatalf("device list exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, `"devices": []`) {
		t.Fatalf("device still listed:\n%s", stdout)
	}
	if sandboxes := f.listSandboxes(t); len(sandboxes) != 0 {
		t.Fatalf("root sandbox survived device removal: %+v", sandboxes)
	}
}

// TestDeviceCLIRemoveRefusesChildSandboxes is the conservative removal: the
// structured refusal names every derived object and why, nothing is deleted,
// and the operator is told how to proceed.
func TestDeviceCLIRemoveRefusesChildSandboxes(t *testing.T) {
	f := newSandboxCLIFixture(t)
	f.rootSandbox(t, "local")
	f.createSandbox(t, "local", "sandbox://local/support", "device://local", "")

	code, _, stderr := f.run(t, "device", "remove", "local")
	if code == 0 {
		t.Fatal("device remove accepted a device with a child sandbox")
	}
	for _, want := range []string{
		"device_has_dependencies",
		"(1 root, 1 child)",
		"sandbox://local/support",
		"child sandbox lives on the device",
		"--force",
	} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("refusal did not contain %q:\n%s", want, stderr)
		}
	}
	// The refusal changed nothing.
	if sandboxes := f.listSandboxes(t); len(sandboxes) != 2 {
		t.Fatalf("refused removal changed the tree: %+v", sandboxes)
	}
	code, stdout, stderr := f.run(t, "device", "list", "--json")
	if code != 0 || !strings.Contains(stdout, `"deviceId": "local"`) {
		t.Fatalf("device list after refusal exit=%d stdout=\n%s stderr=%s", code, stdout, stderr)
	}
}

// TestDeviceCLIRemoveJSONRefusalCarriesThePlan is the scriptable half: a
// refused removal prints the code and the full plan on stdout and still exits
// nonzero. No prose parsing is required to learn what depends on the device.
func TestDeviceCLIRemoveJSONRefusalCarriesThePlan(t *testing.T) {
	f := newSandboxCLIFixture(t)
	f.rootSandbox(t, "local")
	f.createSandbox(t, "local", "sandbox://local/support", "device://local", "")
	sessionID := uuid.New()
	if err := f.st.CreateOwnedSession(context.Background(), store.SessionOwnership{
		TenantID: f.tenant, SessionID: sessionID, BotID: f.botID,
		AccountID: f.accountID, CreatedByAccountID: f.accountID,
	}); err != nil {
		t.Fatalf("create session: %v", err)
	}
	f.bindSessionSandbox(t, sessionID, "sandbox://local/support")

	code, stdout, _ := f.run(t, "device", "remove", "local", "--json")
	if code == 0 {
		t.Fatal("device remove --json accepted a device with dependencies")
	}
	var refusal struct {
		Code         string                `json:"code"`
		Dependencies deviceDependenciesCLI `json:"dependencies"`
	}
	if err := json.Unmarshal([]byte(stdout), &refusal); err != nil {
		t.Fatalf("refusal json: %v\n%s", err, stdout)
	}
	if refusal.Code != "device_has_dependencies" || !refusal.Dependencies.Blocking {
		t.Fatalf("refusal = %+v", refusal)
	}
	if len(refusal.Dependencies.Sandboxes) != 2 || len(refusal.Dependencies.Sessions) != 1 {
		t.Fatalf("refusal plan = %+v", refusal.Dependencies)
	}
	if refusal.Dependencies.Sessions[0].SessionID != sessionID.String() {
		t.Fatalf("refusal session = %+v, want %s", refusal.Dependencies.Sessions[0], sessionID)
	}
}

// TestDeviceCLIDepsProjectsThePlan pins the read-only CLI projection of the
// same endpoint the GUI dialog calls.
func TestDeviceCLIDepsProjectsThePlan(t *testing.T) {
	f := newSandboxCLIFixture(t)
	f.rootSandbox(t, "local")
	f.createSandbox(t, "local", "sandbox://local/support", "device://local", "")

	code, stdout, stderr := f.run(t, "device", "deps", "local", "--json")
	if code != 0 {
		t.Fatalf("device deps exit=%d stderr=%s", code, stderr)
	}
	var answer deviceDepsCLIAnswer
	if err := json.Unmarshal([]byte(stdout), &answer); err != nil {
		t.Fatalf("deps json: %v\n%s", err, stdout)
	}
	if !answer.Dependencies.Blocking || answer.Dependencies.DeviceID != "local" || len(answer.Dependencies.Sandboxes) != 2 {
		t.Fatalf("deps = %+v", answer.Dependencies)
	}
	if answer.Dependencies.PlanHash == "" {
		t.Fatal("deps did not return a plan hash; force cannot prove the list it acts on")
	}

	code, stdout, stderr = f.run(t, "device", "deps", "local")
	if code != 0 {
		t.Fatalf("human deps exit=%d stderr=%s", code, stderr)
	}
	for _, want := range []string{"device local:", "sandbox://local/support", "refused by default", "plan hash:"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("human deps did not contain %q:\n%s", want, stdout)
		}
	}
}

// TestDeviceCLIRemoveForceCascades pins sentence 3 end-to-end: one --force
// removes the device, the root, the child and the session selection, and the
// command says what it cascaded.
func TestDeviceCLIRemoveForceCascades(t *testing.T) {
	f := newSandboxCLIFixture(t)
	f.rootSandbox(t, "local")
	f.createSandbox(t, "local", "sandbox://local/support", "device://local", "")
	sessionID := uuid.New()
	if err := f.st.CreateOwnedSession(context.Background(), store.SessionOwnership{
		TenantID: f.tenant, SessionID: sessionID, BotID: f.botID,
		AccountID: f.accountID, CreatedByAccountID: f.accountID,
	}); err != nil {
		t.Fatalf("create session: %v", err)
	}
	f.bindSessionSandbox(t, sessionID, "sandbox://local/support")

	code, stdout, stderr := f.run(t, "device", "remove", "local", "--force", "--json")
	if code != 0 {
		t.Fatalf("device remove --force exit=%d stderr=%s", code, stderr)
	}
	var answer deviceRemoveCLIAnswer
	if err := json.Unmarshal([]byte(stdout), &answer); err != nil {
		t.Fatalf("force json: %v\n%s", err, stdout)
	}
	if !answer.Removed || len(answer.Dependencies.Sandboxes) != 2 || len(answer.Dependencies.Sessions) != 1 {
		t.Fatalf("force answer = %+v", answer)
	}

	code, stdout, stderr = f.run(t, "device", "list", "--json")
	if code != 0 || !strings.Contains(stdout, `"devices": []`) {
		t.Fatalf("device list after force exit=%d stdout=\n%s stderr=%s", code, stdout, stderr)
	}
	if sandboxes := f.listSandboxes(t); len(sandboxes) != 0 {
		t.Fatalf("sandboxes after force: %+v", sandboxes)
	}
}

// TestDeviceCLIRemoveForceStalePlanRefuses pins the no-silent-replan CLI
// contract: a hash read before a dependency appeared must answer
// device_dependencies_changed, name the new selection, delete nothing, and
// succeed only when re-run with the fresh hash.
func TestDeviceCLIRemoveForceStalePlanRefuses(t *testing.T) {
	f := newSandboxCLIFixture(t)
	f.rootSandbox(t, "local")
	f.createSandbox(t, "local", "sandbox://local/support", "device://local", "")

	code, stdout, stderr := f.run(t, "device", "deps", "local", "--json")
	if code != 0 {
		t.Fatalf("deps exit=%d stderr=%s", code, stderr)
	}
	var read deviceDepsCLIAnswer
	if err := json.Unmarshal([]byte(stdout), &read); err != nil {
		t.Fatalf("deps json: %v", err)
	}
	staleHash := read.Dependencies.PlanHash

	// A dependency appears after the CLI read the plan.
	sessionID := uuid.New()
	if err := f.st.CreateOwnedSession(context.Background(), store.SessionOwnership{
		TenantID: f.tenant, SessionID: sessionID, BotID: f.botID,
		AccountID: f.accountID, CreatedByAccountID: f.accountID,
	}); err != nil {
		t.Fatalf("create session: %v", err)
	}
	f.bindSessionSandbox(t, sessionID, "sandbox://local/support")

	code, _, stderr = f.run(t, "device", "remove", "local", "--force", "--plan", staleHash)
	if code == 0 {
		t.Fatal("stale force removal succeeded; it acted on an unconfirmed list")
	}
	for _, want := range []string{"device_dependencies_changed", sessionID.String(), "Re-run with --plan"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("stale refusal did not contain %q:\n%s", want, stderr)
		}
	}
	if n := len(f.listSandboxes(t)); n != 2 {
		t.Fatalf("sandboxes after a stale refusal = %d, want 2", n)
	}
	code, stdout, stderr = f.run(t, "device", "list", "--json")
	if code != 0 || !strings.Contains(stdout, `"deviceId": "local"`) {
		t.Fatalf("device after stale refusal exit=%d stdout=\n%s stderr=%s", code, stdout, stderr)
	}

	// The fresh hash is the plan that now lists the session; it succeeds.
	code, stdout, stderr = f.run(t, "device", "deps", "local", "--json")
	if code != 0 {
		t.Fatalf("re-read deps exit=%d stderr=%s", code, stderr)
	}
	var fresh deviceDepsCLIAnswer
	if err := json.Unmarshal([]byte(stdout), &fresh); err != nil {
		t.Fatalf("re-read deps json: %v", err)
	}
	if fresh.Dependencies.PlanHash == staleHash || len(fresh.Dependencies.Sessions) != 1 {
		t.Fatalf("fresh plan = %+v, want the new hash and session", fresh.Dependencies)
	}
	code, stdout, stderr = f.run(t, "device", "remove", "local", "--force", "--plan", fresh.Dependencies.PlanHash, "--json")
	if code != 0 {
		t.Fatalf("fresh force exit=%d stderr=%s", code, stderr)
	}
	var answer deviceRemoveCLIAnswer
	if err := json.Unmarshal([]byte(stdout), &answer); err != nil {
		t.Fatalf("fresh force json: %v", err)
	}
	if !answer.Removed || len(answer.Dependencies.Sessions) != 1 {
		t.Fatalf("fresh force answer = %+v", answer)
	}

	// --plan without --force is a usage error, not a silent no-op.
	if code, _, _ := f.run(t, "device", "remove", "local", "--plan", "whatever"); code != 2 {
		t.Fatalf("--plan without --force exit = %d, want 2", code)
	}
}

// TestSandboxCLIDeleteRefusals pins each store guard behind delete, with the
// store's sentence naming the dependency.
func TestSandboxCLIDeleteRefusals(t *testing.T) {
	t.Run("has children", func(t *testing.T) {
		f := newSandboxCLIFixture(t)
		f.rootSandbox(t, "local")
		f.createSandbox(t, "local", "sandbox://local/a", "device://local", "")
		f.createSandbox(t, "local", "sandbox://local/a/b", "sandbox://local/a", "")

		code, _, stderr := f.run(t, "sandbox", "delete", "sandbox://local/a")
		if code == 0 {
			t.Fatal("delete accepted a sandbox with children")
		}
		if !strings.Contains(stderr, "sandbox_has_children") ||
			!strings.Contains(stderr, "1 child sandbox(es) still point at sandbox://local/a") {
			t.Fatalf("stderr did not name the child dependency:\n%s", stderr)
		}
		if sandboxes := f.listSandboxes(t); len(sandboxes) != 3 {
			t.Fatalf("refused delete changed the tree: %+v", sandboxes)
		}
	})

	t.Run("in use by session", func(t *testing.T) {
		f := newSandboxCLIFixture(t)
		f.rootSandbox(t, "local")
		f.createSandbox(t, "local", "sandbox://local/c", "device://local", "")
		sessionID := uuid.New()
		if err := f.st.CreateSession(context.Background(), f.tenant, sessionID); err != nil {
			t.Fatalf("create session: %v", err)
		}
		f.bindSessionSandbox(t, sessionID, "sandbox://local/c")

		code, _, stderr := f.run(t, "sandbox", "delete", "sandbox://local/c")
		if code == 0 {
			t.Fatal("delete accepted a sandbox a session references")
		}
		if !strings.Contains(stderr, "sandbox_in_use") ||
			!strings.Contains(stderr, "1 session(s) reference sandbox://local/c") {
			t.Fatalf("stderr did not name the session dependency:\n%s", stderr)
		}
	})

	t.Run("device root", func(t *testing.T) {
		f := newSandboxCLIFixture(t)
		f.rootSandbox(t, "local")

		code, _, stderr := f.run(t, "sandbox", "delete", "device://local")
		if code == 0 {
			t.Fatal("delete accepted the device root sandbox")
		}
		if !strings.Contains(stderr, "sandbox_device_root") {
			t.Fatalf("stderr did not name sandbox_device_root:\n%s", stderr)
		}
	})

	t.Run("missing sandbox", func(t *testing.T) {
		f := newSandboxCLIFixture(t)
		code, _, stderr := f.run(t, "sandbox", "delete", "sandbox://local/ghost")
		if code == 0 {
			t.Fatal("delete of a missing sandbox exited 0")
		}
		if !strings.Contains(stderr, "sandbox_not_found") {
			t.Fatalf("stderr did not name sandbox_not_found:\n%s", stderr)
		}
	})
}

// TestSandboxCLICreateRefusals pins the create-time chain guards.
func TestSandboxCLICreateRefusals(t *testing.T) {
	t.Run("parent cycle", func(t *testing.T) {
		f := newSandboxCLIFixture(t)
		f.rootSandbox(t, "local")

		code, _, stderr := f.run(t, "sandbox", "create", "--device", "local",
			"--address", "sandbox://local/self", "--parent", "sandbox://local/self")
		if code == 0 {
			t.Fatal("create accepted a sandbox whose parent is itself")
		}
		if !strings.Contains(stderr, "sandbox_parent_cycle") {
			t.Fatalf("stderr did not name sandbox_parent_cycle:\n%s", stderr)
		}
	})

	t.Run("foreign device parent", func(t *testing.T) {
		f := newSandboxCLIFixture(t)
		f.rootSandbox(t, "local")
		f.addDevice(t, "prod")
		f.rootSandbox(t, "prod")

		code, _, stderr := f.run(t, "sandbox", "create", "--device", "local",
			"--address", "sandbox://local/x", "--parent", "device://prod")
		if code == 0 {
			t.Fatal("create accepted a parent on a different device")
		}
		if !strings.Contains(stderr, "sandbox_device_mismatch") {
			t.Fatalf("stderr did not name sandbox_device_mismatch:\n%s", stderr)
		}
	})

	t.Run("missing parent", func(t *testing.T) {
		f := newSandboxCLIFixture(t)
		f.rootSandbox(t, "local")

		code, _, stderr := f.run(t, "sandbox", "create", "--device", "local",
			"--address", "sandbox://local/x", "--parent", "sandbox://local/ghost")
		if code == 0 {
			t.Fatal("create accepted a missing parent")
		}
		if !strings.Contains(stderr, "sandbox_parent_not_found") {
			t.Fatalf("stderr did not name sandbox_parent_not_found:\n%s", stderr)
		}
	})

	t.Run("duplicate address", func(t *testing.T) {
		f := newSandboxCLIFixture(t)
		f.rootSandbox(t, "local")

		code, _, stderr := f.run(t, "sandbox", "create", "--device", "local",
			"--address", "device://local")
		if code == 0 {
			t.Fatal("create accepted a second root")
		}
		if !strings.Contains(stderr, "sandbox_exists") {
			t.Fatalf("stderr did not name sandbox_exists:\n%s", stderr)
		}
	})

	t.Run("unknown owner bot", func(t *testing.T) {
		f := newSandboxCLIFixture(t)
		f.rootSandbox(t, "local")

		code, _, stderr := f.run(t, "sandbox", "create", "--device", "local",
			"--address", "sandbox://local/x", "--parent", "device://local", "--owner", "ghost")
		if code == 0 {
			t.Fatal("create accepted an unknown owner bot")
		}
		if !strings.Contains(stderr, "owner bot ghost does not exist") {
			t.Fatalf("stderr did not name the missing owner bot:\n%s", stderr)
		}
	})
}
