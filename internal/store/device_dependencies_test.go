package store

// Shared Device → Sandbox dependency tests (change keel-work-ia C.2/C.3b;
// issue #252). The SQLite and PostgreSQL suites call the same exercise
// functions, so the conservative refusal, the force set, the silent read and
// the rollback are proven on both dialects with one statement set.
//
// The pair under test is the first real source → derived pair:
//
//	1. reading the plan changes nothing (no derived writes, no events);
//	2. a source change that would change derived objects refuses by default,
//	   and the typed error carries every object and why;
//	3. force removes the source and exactly the listed derived objects in one
//	   transaction, and an injected failure rolls all of it back;
//	4. the plan is the same list the force path acts on.

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// createDependencyDevice creates one device (and its root Sandbox) with its own
// SSH address, so a test can hold several devices in one tenant.
func createDependencyDevice(t *testing.T, st *Store, tenant uuid.UUID, deviceID, sshAddress, ownerBotID string) {
	t.Helper()
	if _, err := st.CreateDevice(context.Background(), DeviceRecord{
		TenantID: tenant, DeviceID: deviceID, Name: "设备 " + deviceID,
		SSHAddress: sshAddress, RootAddress: sandboxRootAddress(deviceID),
		OwnerBotID: ownerBotID, Probed: true, Status: "online",
	}); err != nil {
		t.Fatalf("create device %s: %v", deviceID, err)
	}
}

// dependencySnapshot is the before/after fingerprint for "the read wrote
// nothing": every row of the four device tables plus the tenant's event count,
// with the projected updated_at so an invisible touch is caught too.
func dependencySnapshot(t *testing.T, st *Store, tenant uuid.UUID) []string {
	t.Helper()
	ctx := context.Background()
	read := func(query string, columns int, args ...any) []string {
		var lines []string
		err := st.projectRead(ctx, tenant, func(db projectDB) error {
			rows, err := db.Query(ctx, st.projectQuery(query), args...)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				raw := make([]sql.NullString, columns)
				targets := make([]any, columns)
				for index := range raw {
					targets[index] = &raw[index]
				}
				if err := rows.Scan(targets...); err != nil {
					return err
				}
				cells := make([]string, columns)
				for index, cell := range raw {
					cells[index] = cell.String
				}
				lines = append(lines, strings.Join(cells, "|"))
			}
			return rows.Err()
		})
		if err != nil {
			t.Fatalf("snapshot query %q: %v", query, err)
		}
		return lines
	}
	out := []string{}
	out = append(out, read(`SELECT device_id, name, ssh_address, status, probed,
	       `+st.projectTime("updated_at")+`
	  FROM devices WHERE tenant_id = ? ORDER BY device_id`, 6, st.projectIDArg(tenant))...)
	out = append(out, read(`SELECT sandbox_id, device_id, parent_address, owner_bot_id, access,
	       `+st.projectTime("updated_at")+`
	  FROM sandboxes WHERE tenant_id = ? ORDER BY sandbox_id`, 6, st.projectIDArg(tenant))...)
	out = append(out, read(`SELECT `+st.projectTextID("project_id")+`, sandbox_id,
	       `+st.projectTime("created_at")+`
	  FROM project_sandboxes WHERE tenant_id = ? ORDER BY project_id, sandbox_id`, 3, st.projectIDArg(tenant))...)
	out = append(out, read(`SELECT bot_id, sandbox_id, `+st.projectTime("created_at")+`
	  FROM bot_sandboxes WHERE tenant_id = ? ORDER BY bot_id, sandbox_id`, 3, st.projectIDArg(tenant))...)
	out = append(out, read(`SELECT `+st.projectTextID("session_id")+`, sandbox_id, `+st.projectTime("created_at")+`
	  FROM session_sandboxes WHERE tenant_id = ? ORDER BY session_id, sandbox_id`, 3, st.projectIDArg(tenant))...)
	out = append(out, read(`SELECT COUNT(*) FROM events WHERE tenant_id = ?`, 1, st.projectIDArg(tenant))...)
	return out
}

// exerciseDeviceDependencyPlan pins the four acceptance sentences for the
// plan/refusal/force triple on one backend.
func exerciseDeviceDependencyPlan(t *testing.T, st *Store, account AccountRecord, bot BotRecord) {
	t.Helper()
	ctx := context.Background()
	tenant := account.TenantID
	createDependencyDevice(t, st, tenant, "local", "ssh://deploy@10.0.4.21:22", bot.ID)
	createDependencyDevice(t, st, tenant, "prod", "ssh://deploy@10.0.4.31:22", bot.ID)

	// local: root + two children (one nested); prod: one child.
	createSandboxRow(t, st, tenant, bot.ID, "local", "sandbox://local/support", "device://local")
	createSandboxRow(t, st, tenant, bot.ID, "local", "sandbox://local/support/refunds", "sandbox://local/support")
	createSandboxRow(t, st, tenant, bot.ID, "prod", "sandbox://prod/ops", "device://prod")

	// Two sessions on local (one uses the root, one a nested child) and one on
	// prod. Sessions are entities: force removes their selections, not them.
	sessionOne := uuid.New()
	sessionTwo := uuid.New()
	sessionProd := uuid.New()
	for _, sessionID := range []uuid.UUID{sessionOne, sessionTwo, sessionProd} {
		if err := st.CreateOwnedSession(ctx, SessionOwnership{
			TenantID: tenant, SessionID: sessionID, BotID: bot.ID,
			AccountID: account.ID, CreatedByAccountID: account.ID,
		}); err != nil {
			t.Fatalf("create session %s: %v", sessionID, err)
		}
	}
	bindSandboxAssociation(t, st, tenant, "session_sandboxes", "session_id", sessionOne.String(), "device://local")
	bindSandboxAssociation(t, st, tenant, "session_sandboxes", "session_id", sessionTwo.String(), "sandbox://local/support/refunds")
	bindSandboxAssociation(t, st, tenant, "session_sandboxes", "session_id", sessionProd.String(), "sandbox://prod/ops")

	project, err := st.CreateProject(ctx, ProjectRecord{TenantID: tenant, ProjectID: uuid.New(), Name: "依赖验收"})
	if err != nil {
		t.Fatal(err)
	}
	for _, sandboxID := range []string{"device://local", "sandbox://local/support/refunds", "sandbox://prod/ops"} {
		if _, err := st.AddProjectSandbox(ctx, tenant, project.ProjectID, sandboxID, "read"); err != nil {
			t.Fatal(err)
		}
	}
	bindSandboxAssociation(t, st, tenant, "bot_sandboxes", "bot_id", bot.ID, "sandbox://local/support")
	bindSandboxAssociation(t, st, tenant, "bot_sandboxes", "bot_id", bot.ID, "sandbox://prod/ops")

	before := dependencySnapshot(t, st, tenant)
	plan, err := st.GetDeviceDependencies(ctx, tenant, "local")
	if err != nil {
		t.Fatalf("get dependencies: %v", err)
	}
	after := dependencySnapshot(t, st, tenant)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("reading the dependency plan wrote state:\nbefore=%v\nafter=%v", before, after)
	}

	if !plan.Blocking {
		t.Fatal("plan.Blocking = false; a child sandbox and session selections exist")
	}
	if plan.DeviceID != "local" {
		t.Fatalf("plan.DeviceID = %q", plan.DeviceID)
	}
	sandboxIDs := make([]string, 0, len(plan.Sandboxes))
	for _, sandbox := range plan.Sandboxes {
		sandboxIDs = append(sandboxIDs, sandbox.SandboxID)
		if sandbox.Role == DeviceDependencyRoleRoot {
			if sandbox.Reason != DeviceDependencyReasonDeviceRoot {
				t.Fatalf("root reason = %q", sandbox.Reason)
			}
		} else if sandbox.Reason != DeviceDependencyReasonChildSandbox {
			t.Fatalf("child reason = %q", sandbox.Reason)
		}
	}
	wantSandboxes := []string{"device://local", "sandbox://local/support", "sandbox://local/support/refunds"}
	if !reflect.DeepEqual(sandboxIDs, wantSandboxes) {
		t.Fatalf("sandboxes = %v, want %v", sandboxIDs, wantSandboxes)
	}
	if len(plan.Sessions) != 2 {
		t.Fatalf("sessions = %+v, want the two local selections", plan.Sessions)
	}
	for _, session := range plan.Sessions {
		if session.Reason != DeviceDependencyReasonSessionUsesSandbox {
			t.Fatalf("session reason = %q", session.Reason)
		}
	}
	if len(plan.ProjectGrants) != 2 {
		t.Fatalf("project grants = %+v, want the two local sandboxes", plan.ProjectGrants)
	}
	if len(plan.BotGrants) != 1 || plan.BotGrants[0].SandboxID != "sandbox://local/support" {
		t.Fatalf("bot grants = %+v, want the support grant", plan.BotGrants)
	}

	// 2. Conservative default: refuse with the same plan, and change nothing.
	refusedPlan, err := st.DeleteDevice(ctx, tenant, "local", false, "")
	if !errors.Is(err, ErrDeviceHasSandboxes) {
		t.Fatalf("default remove err = %v, want ErrDeviceHasSandboxes", err)
	}
	var typed *DeviceDependencyError
	if !errors.As(err, &typed) {
		t.Fatalf("default remove err = %T, want *DeviceDependencyError", err)
	}
	if !reflect.DeepEqual(typed.Dependencies, plan) || !reflect.DeepEqual(refusedPlan, plan) {
		t.Fatalf("refusal plan drifted from the read plan:\nread=%+v\nrefusal=%+v\nreturned=%+v", plan, typed.Dependencies, refusedPlan)
	}
	if afterRefusal := dependencySnapshot(t, st, tenant); !reflect.DeepEqual(after, afterRefusal) {
		t.Fatalf("the refused removal changed state:\nbefore=%v\nafter=%v", after, afterRefusal)
	}

	// 3. Force: the returned plan is the plan that was acted on, and the hash
	// read above is what authorizes it.
	acted, err := st.DeleteDevice(ctx, tenant, "local", true, plan.PlanHash)
	if err != nil {
		t.Fatalf("force remove: %v", err)
	}
	if !reflect.DeepEqual(acted, plan) {
		t.Fatalf("force acted on a different plan:\nread=%+v\nacted=%+v", plan, acted)
	}

	// Every planned Sandbox is gone; every prod Sandbox survives.
	for _, sandboxID := range wantSandboxes {
		if _, err := st.GetSandbox(ctx, tenant, sandboxID); !errors.Is(err, ErrSandboxNotFound) {
			t.Fatalf("planned sandbox %s still exists: %v", sandboxID, err)
		}
	}
	if _, err := st.GetSandbox(ctx, tenant, "sandbox://prod/ops"); err != nil {
		t.Fatalf("another device's sandbox disappeared: %v", err)
	}

	// Every planned Session selection is gone, while the Session itself remains.
	for _, session := range plan.Sessions {
		if n := countSandboxRows(t, st, tenant, "session_sandboxes", "session_id = ? AND sandbox_id = ?", session.SessionID, session.SandboxID); n != 0 {
			t.Fatalf("planned session selection %+v survived", session)
		}
	}
	for _, sessionID := range []uuid.UUID{sessionOne, sessionTwo} {
		if n := countSandboxRows(t, st, tenant, "sessions", "session_id = ?", sessionID.String()); n != 1 {
			t.Fatalf("session %s was deleted with its selection (rows=%d); only the selection is derived", sessionID, n)
		}
	}
	if n := countSandboxRows(t, st, tenant, "session_sandboxes", "sandbox_id = ?", "sandbox://prod/ops"); n != 1 {
		t.Fatalf("prod session selection = %d, want untouched", n)
	}

	// Every planned grant is gone; prod grants survive.
	for _, grant := range plan.ProjectGrants {
		if n := countSandboxRows(t, st, tenant, "project_sandboxes", "project_id = ? AND sandbox_id = ?", grant.ProjectID, grant.SandboxID); n != 0 {
			t.Fatalf("planned project grant %+v survived", grant)
		}
	}
	for _, grant := range plan.BotGrants {
		if n := countSandboxRows(t, st, tenant, "bot_sandboxes", "bot_id = ? AND sandbox_id = ?", grant.BotID, grant.SandboxID); n != 0 {
			t.Fatalf("planned bot grant %+v survived", grant)
		}
	}
	if n := countSandboxRows(t, st, tenant, "project_sandboxes", "sandbox_id = ?", "sandbox://prod/ops"); n != 1 {
		t.Fatalf("prod project grant = %d, want untouched", n)
	}
	if n := countSandboxRows(t, st, tenant, "bot_sandboxes", "sandbox_id = ?", "sandbox://prod/ops"); n != 1 {
		t.Fatalf("prod bot grant = %d, want untouched", n)
	}
	if _, err := st.GetDevice(ctx, tenant, "local"); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("device after force: %v", err)
	}
	if _, err := st.GetDevice(ctx, tenant, "prod"); err != nil {
		t.Fatalf("another device disappeared: %v", err)
	}
	if len(plan.Sandboxes) != len(wantSandboxes) {
		t.Fatalf("plan named %d sandboxes, want %d", len(plan.Sandboxes), len(wantSandboxes))
	}
}

// exerciseDeviceDependencyRootOnly pins the silent removal that needs no force:
// the root Sandbox is part of the device admission, so it never blocks, and its
// grants cascade with it.
func exerciseDeviceDependencyRootOnly(t *testing.T, st *Store, account AccountRecord, bot BotRecord) {
	t.Helper()
	ctx := context.Background()
	tenant := account.TenantID
	createDependencyDevice(t, st, tenant, "solo", "ssh://deploy@10.0.4.41:22", bot.ID)
	project, err := st.CreateProject(ctx, ProjectRecord{TenantID: tenant, ProjectID: uuid.New(), Name: "单根"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddProjectSandbox(ctx, tenant, project.ProjectID, "device://solo", "read"); err != nil {
		t.Fatal(err)
	}
	bindSandboxAssociation(t, st, tenant, "bot_sandboxes", "bot_id", bot.ID, "device://solo")

	plan, err := st.GetDeviceDependencies(ctx, tenant, "solo")
	if err != nil {
		t.Fatal(err)
	}
	if plan.Blocking {
		t.Fatalf("root-only plan blocks: %+v", plan)
	}
	if len(plan.Sandboxes) != 1 || plan.Sandboxes[0].Role != DeviceDependencyRoleRoot {
		t.Fatalf("root-only sandboxes = %+v", plan.Sandboxes)
	}
	acted, err := st.DeleteDevice(ctx, tenant, "solo", false, "")
	if err != nil {
		t.Fatalf("root-only removal needs no force: %v", err)
	}
	if !reflect.DeepEqual(acted, plan) {
		t.Fatalf("root-only acted plan = %+v, read plan = %+v", acted, plan)
	}
	if _, err := st.GetSandbox(ctx, tenant, "device://solo"); !errors.Is(err, ErrSandboxNotFound) {
		t.Fatalf("root sandbox after removal: %v", err)
	}
	if n := countSandboxRows(t, st, tenant, "project_sandboxes", "sandbox_id = ?", "device://solo"); n != 0 {
		t.Fatalf("project grant after removal = %d", n)
	}
}

// installDeviceDeleteFailure injects a failure after the derived deletes and
// before the devices delete (the store's deviceRemoveFail seam). Everything the
// transaction already deleted must be rolled back, which is what the caller
// asserts.
func installDeviceDeleteFailure(t *testing.T, st *Store) func() {
	t.Helper()
	previous := st.deviceRemoveFail
	st.deviceRemoveFail = func() error {
		return errors.New("injected device delete failure")
	}
	return func() {
		t.Helper()
		st.deviceRemoveFail = previous
	}
}

// exerciseDeviceDependencyChanged is the no-silent-replan regression: a force
// removal must present the plan it read, and a plan that changed in either
// direction (an object appeared or disappeared) refuses with the fresh plan and
// deletes nothing.
func exerciseDeviceDependencyChanged(t *testing.T, st *Store, account AccountRecord, bot BotRecord) {
	t.Helper()
	ctx := context.Background()
	tenant := account.TenantID
	createDependencyDevice(t, st, tenant, "changed", "ssh://deploy@10.0.4.61:22", bot.ID)

	initial, err := st.GetDeviceDependencies(ctx, tenant, "changed")
	if err != nil {
		t.Fatalf("initial plan: %v", err)
	}
	if initial.Blocking || len(initial.Sessions) != 0 || initial.PlanHash == "" {
		t.Fatalf("initial plan = %+v, want a root-only hashed plan", initial)
	}

	// A dependency appears after the dialog/CLI read its plan.
	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatalf("create session: %v", err)
	}
	bindSandboxAssociation(t, st, tenant, "session_sandboxes", "session_id", sessionID.String(), "device://changed")

	refusedPlan, err := st.DeleteDevice(ctx, tenant, "changed", true, initial.PlanHash)
	if !errors.Is(err, ErrDeviceDependenciesChanged) {
		t.Fatalf("stale force err = %v, want ErrDeviceDependenciesChanged", err)
	}
	var changedErr *DeviceDependenciesChangedError
	if !errors.As(err, &changedErr) {
		t.Fatalf("stale force err = %T, want *DeviceDependenciesChangedError", err)
	}
	if changedErr.Dependencies.PlanHash == initial.PlanHash || len(changedErr.Dependencies.Sessions) != 1 ||
		!changedErr.Dependencies.Blocking {
		t.Fatalf("changed plan = %+v, want the new session and a new hash", changedErr.Dependencies)
	}
	if !reflect.DeepEqual(refusedPlan, changedErr.Dependencies) {
		t.Fatalf("changed refusal returned %+v, want the fresh plan %+v", refusedPlan, changedErr.Dependencies)
	}
	if _, err := st.GetDevice(ctx, tenant, "changed"); err != nil {
		t.Fatalf("device vanished on a changed plan: %v", err)
	}
	if _, err := st.GetSandbox(ctx, tenant, "device://changed"); err != nil {
		t.Fatalf("root sandbox vanished on a changed plan: %v", err)
	}
	if n := countSandboxRows(t, st, tenant, "session_sandboxes", "session_id = ?", sessionID.String()); n != 1 {
		t.Fatalf("session selection after a changed plan = %d, want 1", n)
	}

	// The opposite direction: the confirmed plan named a selection that is gone
	// by the time force runs. It must refuse too, not silently remove less.
	withSession, err := st.GetDeviceDependencies(ctx, tenant, "changed")
	if err != nil {
		t.Fatalf("plan with session: %v", err)
	}
	unbindSandboxAssociation(t, st, tenant, "session_sandboxes", "session_id", sessionID.String(), "device://changed")
	if _, err := st.DeleteDevice(ctx, tenant, "changed", true, withSession.PlanHash); !errors.Is(err, ErrDeviceDependenciesChanged) {
		t.Fatalf("stale force after the selection disappeared err = %v, want ErrDeviceDependenciesChanged", err)
	}
	if _, err := st.GetDevice(ctx, tenant, "changed"); err != nil {
		t.Fatalf("device vanished when the selection disappeared: %v", err)
	}

	// The current plan is the root-only hash again; force with it succeeds. The
	// session itself survives (only the selection was derived).
	current, err := st.GetDeviceDependencies(ctx, tenant, "changed")
	if err != nil {
		t.Fatalf("current plan: %v", err)
	}
	if current.PlanHash != initial.PlanHash {
		t.Fatalf("root-only plan hash changed across reads: %q != %q", current.PlanHash, initial.PlanHash)
	}
	if _, err := st.DeleteDevice(ctx, tenant, "changed", true, current.PlanHash); err != nil {
		t.Fatalf("force with the current plan: %v", err)
	}
	if _, err := st.GetDevice(ctx, tenant, "changed"); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("device after the clean force: %v", err)
	}
	if n := countSandboxRows(t, st, tenant, "sessions", "session_id = ?", sessionID.String()); n != 1 {
		t.Fatalf("session row after force = %d, want 1", n)
	}
}

// exerciseDeviceDependencyRollback proves "any failure rolls back everything":
// the injected devices DELETE fails after the Sandbox/association deletes ran,
// and every row is still there afterwards.
func exerciseDeviceDependencyRollback(t *testing.T, st *Store, account AccountRecord, bot BotRecord) {
	t.Helper()
	ctx := context.Background()
	tenant := account.TenantID
	createDependencyDevice(t, st, tenant, "rollback", "ssh://deploy@10.0.4.51:22", bot.ID)
	createSandboxRow(t, st, tenant, bot.ID, "rollback", "sandbox://rollback/child", "device://rollback")
	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatal(err)
	}
	bindSandboxAssociation(t, st, tenant, "session_sandboxes", "session_id", sessionID.String(), "sandbox://rollback/child")
	project, err := st.CreateProject(ctx, ProjectRecord{TenantID: tenant, ProjectID: uuid.New(), Name: "回滚"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddProjectSandbox(ctx, tenant, project.ProjectID, "sandbox://rollback/child", "read"); err != nil {
		t.Fatal(err)
	}

	before := dependencySnapshot(t, st, tenant)
	plan, err := st.GetDeviceDependencies(ctx, tenant, "rollback")
	if err != nil {
		t.Fatalf("read rollback plan: %v", err)
	}
	drop := installDeviceDeleteFailure(t, st)
	_, err = st.DeleteDevice(ctx, tenant, "rollback", true, plan.PlanHash)
	if err == nil {
		drop()
		t.Fatal("force removal succeeded despite the injected devices DELETE failure")
	}
	drop()
	after := dependencySnapshot(t, st, tenant)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("a failed force removal half-committed:\nbefore=%v\nafter=%v", before, after)
	}
	if _, err := st.GetDevice(ctx, tenant, "rollback"); err != nil {
		t.Fatalf("device vanished after rollback: %v", err)
	}
	if _, err := st.GetSandbox(ctx, tenant, "sandbox://rollback/child"); err != nil {
		t.Fatalf("child sandbox vanished after rollback: %v", err)
	}
	if n := countSandboxRows(t, st, tenant, "session_sandboxes", "sandbox_id = ?", "sandbox://rollback/child"); n != 1 {
		t.Fatalf("session selection after rollback = %d, want 1", n)
	}

	// With the injection removed, the same force path now succeeds: the failure
	// was the injection, not a latent refusal. The hash is re-read because the
	// failed transaction changed nothing but the caller must still present the
	// list it is acting on.
	plan, err = st.GetDeviceDependencies(ctx, tenant, "rollback")
	if err != nil {
		t.Fatalf("re-read rollback plan: %v", err)
	}
	if _, err := st.DeleteDevice(ctx, tenant, "rollback", true, plan.PlanHash); err != nil {
		t.Fatalf("force removal after the injection was removed: %v", err)
	}
	if _, err := st.GetDevice(ctx, tenant, "rollback"); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("device after the clean force removal: %v", err)
	}
}
