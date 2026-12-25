package store

// Dialect wrappers for the shared Device → Sandbox dependency exercises
// (issue #252). SQLite always runs; PostgreSQL runs when KEEL_TEST_DSN names a
// database, like the rest of the store's PG suite.

import (
	"path/filepath"
	"testing"
)

func TestSQLiteDeviceDependencyPlanAndForceCascade(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "device-dependency-plan.db"))
	account, _, _, bot := sqliteIdentityFixture(t, st)
	exerciseDeviceDependencyPlan(t, st, account, bot)
}

func TestPGDeviceDependencyPlanAndForceCascade(t *testing.T) {
	st := readyTestStore(t)
	account, _, _, bot := identityFixture(t, st)
	exerciseDeviceDependencyPlan(t, st, account, bot)
}

func TestSQLiteDeviceDependencyRootOnlyNeedsNoForce(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "device-dependency-root.db"))
	account, _, _, bot := sqliteIdentityFixture(t, st)
	exerciseDeviceDependencyRootOnly(t, st, account, bot)
}

func TestPGDeviceDependencyRootOnlyNeedsNoForce(t *testing.T) {
	st := readyTestStore(t)
	account, _, _, bot := identityFixture(t, st)
	exerciseDeviceDependencyRootOnly(t, st, account, bot)
}

func TestSQLiteDeviceDependencyRollbackOnInjectedFailure(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "device-dependency-rollback.db"))
	account, _, _, bot := sqliteIdentityFixture(t, st)
	exerciseDeviceDependencyRollback(t, st, account, bot)
}

func TestPGDeviceDependencyRollbackOnInjectedFailure(t *testing.T) {
	st := readyTestStore(t)
	account, _, _, bot := identityFixture(t, st)
	exerciseDeviceDependencyRollback(t, st, account, bot)
}

func TestSQLiteDeviceDependencyChangedRefusesStalePlan(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "device-dependency-changed.db"))
	account, _, _, bot := sqliteIdentityFixture(t, st)
	exerciseDeviceDependencyChanged(t, st, account, bot)
}

func TestPGDeviceDependencyChangedRefusesStalePlan(t *testing.T) {
	st := readyTestStore(t)
	account, _, _, bot := identityFixture(t, st)
	exerciseDeviceDependencyChanged(t, st, account, bot)
}
