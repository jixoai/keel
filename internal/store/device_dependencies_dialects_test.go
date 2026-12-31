package store

// SQLite wrappers for the shared Device → Sandbox dependency exercises
// (issue #252). SQLite is the only backend (issue #749).

import (
	"path/filepath"
	"testing"
)

func TestSQLiteDeviceDependencyPlanAndForceCascade(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "device-dependency-plan.db"))
	account, _, _, bot := sqliteIdentityFixture(t, st)
	exerciseDeviceDependencyPlan(t, st, account, bot)
}

func TestSQLiteDeviceDependencyRootOnlyNeedsNoForce(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "device-dependency-root.db"))
	account, _, _, bot := sqliteIdentityFixture(t, st)
	exerciseDeviceDependencyRootOnly(t, st, account, bot)
}

func TestSQLiteDeviceDependencyRollbackOnInjectedFailure(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "device-dependency-rollback.db"))
	account, _, _, bot := sqliteIdentityFixture(t, st)
	exerciseDeviceDependencyRollback(t, st, account, bot)
}

func TestSQLiteDeviceDependencyChangedRefusesStalePlan(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "device-dependency-changed.db"))
	account, _, _, bot := sqliteIdentityFixture(t, st)
	exerciseDeviceDependencyChanged(t, st, account, bot)
}
