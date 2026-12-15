package store

// PostgreSQL TOCTOU regression for device removal (issue #252 review).
//
// The plan hash is only useful if the rows cannot change between the read and
// the delete. A removal locks the device row and all sandbox rows FOR UPDATE;
// PostgreSQL foreign-key checks take KEY SHARE on the referenced sandbox, so a
// concurrent session selection either
//   - commits before the locks and appears in the plan (hash mismatch → 409), or
//   - waits on the sandbox lock and fails once the sandbox rows are gone.
// It must never be possible for force to succeed and cascade a selection that
// was absent from the plan it acted on.
//
// The test holds the force transaction at `deviceRemoveLocked` (after the locks
// and plan read), starts a concurrent session_sandboxes insert, waits for it to
// either finish or block, then releases the removal. SQLite serializes writers
// at the tenant transaction, so this race is PostgreSQL-only.

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPGDeviceDependencyConcurrentSelectionNeverCascades(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, bot := identityFixture(t, st)
	tenant := account.TenantID
	createDependencyDevice(t, st, tenant, "locked", "ssh://deploy@10.0.4.71:22", bot.ID)

	plan, err := st.GetDeviceDependencies(ctx, tenant, "locked")
	if err != nil {
		t.Fatalf("read plan: %v", err)
	}
	if plan.Blocking || plan.PlanHash == "" {
		t.Fatalf("initial plan = %+v, want a root-only hashed plan", plan)
	}

	locked := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseForce := func() { releaseOnce.Do(func() { close(release) }) }
	st.deviceRemoveLocked = func() {
		close(locked)
		<-release
	}
	t.Cleanup(func() {
		releaseForce()
		st.deviceRemoveLocked = nil
	})

	type forceOutcome struct {
		plan DeviceDependencies
		err  error
	}
	forceCh := make(chan forceOutcome, 1)
	go func() {
		acted, forceErr := st.DeleteDevice(ctx, tenant, "locked", true, plan.PlanHash)
		forceCh <- forceOutcome{plan: acted, err: forceErr}
	}()

	select {
	case <-locked:
	case <-time.After(10 * time.Second):
		t.Fatal("force transaction did not reach its lock seam")
	}

	// The selection the dialog never saw. It starts after the force transaction
	// holds its locks; with the locks it must block on the sandbox KEY SHARE.
	sessionID := uuid.New()
	insertDone := make(chan error, 1)
	go func() {
		insertDone <- st.projectWrite(ctx, tenant, func(db projectDB) error {
			if _, err := db.Exec(ctx, st.projectQuery(
				`INSERT INTO sessions (tenant_id, session_id) VALUES (?, ?)`),
				st.projectIDArg(tenant), st.projectIDArg(sessionID)); err != nil {
				return err
			}
			_, err := db.Exec(ctx, st.projectQuery(
				`INSERT INTO session_sandboxes (tenant_id, session_id, sandbox_id) VALUES (?, ?, ?)`),
				st.projectIDArg(tenant), st.projectIDArg(sessionID), "device://locked")
			return err
		})
	}()

	var insertErr error
	insertFinished := false
	select {
	case insertErr = <-insertDone:
		insertFinished = true
	case <-time.After(1 * time.Second):
		// The insert is blocked on the sandbox lock: the expected outcome.
	}
	releaseForce()

	outcome := <-forceCh
	if !insertFinished {
		select {
		case insertErr = <-insertDone:
		case <-time.After(10 * time.Second):
			t.Fatal("concurrent insert did not finish after the removal committed")
		}
	}

	if outcome.err != nil {
		// Allowed alternative: the selection committed before the locks were
		// taken, so the plan changed and force refused. Nothing may be deleted.
		var changed *DeviceDependenciesChangedError
		if !errors.As(outcome.err, &changed) {
			t.Fatalf("force err = %v, want success or *DeviceDependenciesChangedError", outcome.err)
		}
		if _, err := st.GetDevice(ctx, tenant, "locked"); err != nil {
			t.Fatalf("a changed-plan refusal deleted the device: %v", err)
		}
		return
	}

	// Force succeeded. The concurrent insert must have failed; otherwise its
	// selection was cascaded without ever appearing in the plan. The insert has
	// either finished within the grace window or been waited for above, so the
	// assertion is unconditional: a late/slow insert must not slip past it.
	if insertErr == nil {
		t.Fatalf("force succeeded while an unlisted session selection committed; it was silently cascaded")
	}
	if n := countSandboxRows(t, st, tenant, "session_sandboxes", "session_id = ?", sessionID.String()); n != 0 {
		t.Fatalf("unlisted selection rows after a successful force = %d, want 0", n)
	}
	if _, err := st.GetDevice(ctx, tenant, "locked"); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("device after force: %v", err)
	}
}
