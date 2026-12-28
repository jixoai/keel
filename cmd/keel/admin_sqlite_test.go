package main

// The SQLite half of issue #22: `keel admin` resolves storage from
// `--project`, matching `keel serve`, so a forgotten local password has the
// same recovery path as PostgreSQL (temporary password, all sessions revoked,
// forced change) without editing the tenant file.

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/store"
)

// writeAdminSQLiteProject writes a keel.toml with the project's serving tenant
// and the SQLite control/tenant paths. A missing global file keeps the
// developer's ~/.keel/config.toml out of the test.
func writeAdminSQLiteProject(t *testing.T, tenantID uuid.UUID) (root, globalPath, controlPath, tenantDir string) {
	t.Helper()
	base := t.TempDir()
	root = filepath.Join(base, "project")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	document := fmt.Sprintf(`version = 1

[project]
name = "admin-sqlite"

[server]
tenant = %q

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/control.db"
tenants = "./data/tenants"
`, tenantID.String())
	if err := os.WriteFile(filepath.Join(root, "keel.toml"), []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, filepath.Join(base, "no-global.toml"),
		filepath.Join(root, "data", "control.db"), filepath.Join(root, "data", "tenants")
}

func TestAdminProjectBootstrapAndResetSQLite(t *testing.T) {
	tenantID := uuid.New()
	root, globalPath, controlPath, tenantDir := writeAdminSQLiteProject(t, tenantID)
	t.Setenv("KEEL_DSN", "")
	t.Setenv("KEEL_SERVE_TENANT", "")

	// Bootstrap on a fresh SQLite project mints the one-time setup token and
	// creates the tenant row in the control database.
	tokenFile := filepath.Join(t.TempDir(), "setup-token")
	var stdout, stderr bytes.Buffer
	code := runAdminCmd([]string{
		"bootstrap", "--project", root, "--config", globalPath,
		"--name", "sqlite-project", "--token-file", tokenFile,
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("bootstrap exit %d\nstdout=%s\nstderr=%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "tenant:  "+tenantID.String()) {
		t.Fatalf("bootstrap did not use [server] tenant:\n%s", stdout.String())
	}
	rawToken, err := os.ReadFile(tokenFile)
	if err != nil {
		t.Fatal(err)
	}
	if token := strings.TrimSpace(string(rawToken)); !strings.HasPrefix(token, auth.SetupTokenScheme) {
		t.Fatalf("token file = %q", token)
	}

	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend:         store.BackendSQLite,
		DSN:             "sqlite:" + controlPath,
		SQLiteTenantDir: tenantDir,
	})
	if err != nil {
		t.Fatalf("open project SQLite store: %v", err)
	}
	t.Cleanup(st.Close)

	oldHash, err := auth.HashPassword("old-password-123")
	if err != nil {
		t.Fatal(err)
	}
	account, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenantID, ID: uuid.New(), Username: "root-" + tenantID.String()[:8],
		DisplayName: "Root", Kind: "human", PasswordHash: oldHash, IsSuperAdmin: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	sessions := make([]store.AuthSession, 0, 2)
	for i := 0; i < 2; i++ {
		session, err := st.CreateAuthSession(ctx, store.AuthSession{
			TenantID: tenantID, SessionID: uuid.New(), AccountID: account.ID,
			IssuedAt: time.Now().UTC(), ExpiresAt: time.Now().UTC().Add(time.Hour),
		})
		if err != nil {
			t.Fatal(err)
		}
		sessions = append(sessions, session)
	}

	// A second bootstrap refuses once a super admin exists.
	stdout.Reset()
	stderr.Reset()
	if code := runAdminCmd([]string{"bootstrap", "--project", root, "--config", globalPath},
		&stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "already exists") {
		t.Fatalf("bootstrap after super admin: exit=%d stderr=%s", code, stderr.String())
	}

	// Reset without --tenant: [server] tenant is the default.
	stdout.Reset()
	stderr.Reset()
	code = runAdminCmd([]string{
		"reset", "--project", root, "--config", globalPath, "--username", account.Username,
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("reset exit %d\nstdout=%s\nstderr=%s", code, stdout.String(), stderr.String())
	}
	tempPassword := lineAfter(stdout.String(), "TEMPORARY PASSWORD")
	if tempPassword == "" {
		t.Fatalf("reset output has no temporary password:\n%s", stdout.String())
	}

	updated, err := st.GetAccount(ctx, tenantID, account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.VerifyPassword(updated.PasswordHash, "old-password-123"); err == nil {
		t.Fatal("old password still verifies after reset")
	}
	if err := auth.VerifyPassword(updated.PasswordHash, tempPassword); err != nil {
		t.Fatalf("temporary password does not verify: %v", err)
	}
	for _, session := range sessions {
		revoked, err := st.GetAuthSessionByID(ctx, session.SessionID)
		if err != nil || revoked.RevokedAt == nil {
			t.Fatalf("reset did not revoke session %s: %+v err=%v", session.SessionID, revoked, err)
		}
	}
	if must, err := st.AccountMustChangePassword(ctx, tenantID, account.ID); err != nil || !must {
		t.Fatalf("reset must-change = %v err=%v", must, err)
	}
	events, err := st.ListAuthEvents(ctx, tenantID, store.AuthEventFilter{
		AccountID: account.ID, Kind: store.AuthEventPasswordReset,
	}, 10)
	if err != nil || len(events) == 0 {
		t.Fatalf("password.reset audit event: n=%d err=%v", len(events), err)
	}

	// Tenant create seeds the built-in permission groups on SQLite too.
	extraTenant := uuid.New()
	stdout.Reset()
	stderr.Reset()
	if code := runAdminCmd([]string{
		"tenant", "create", "--project", root, "--config", globalPath,
		"--tenant", extraTenant.String(), "--name", "extra",
	}, &stdout, &stderr); code != 0 {
		t.Fatalf("tenant create exit %d\nstdout=%s\nstderr=%s", code, stdout.String(), stderr.String())
	}

	// The same project document serves the tenant listing.
	stdout.Reset()
	stderr.Reset()
	if code := runAdminCmd([]string{"tenant", "list", "--project", root, "--config", globalPath},
		&stdout, &stderr); code != 0 {
		t.Fatalf("tenant list exit %d\nstdout=%s\nstderr=%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), tenantID.String()) || !strings.Contains(stdout.String(), "sqlite-project") ||
		!strings.Contains(stdout.String(), extraTenant.String()) || !strings.Contains(stdout.String(), "extra") {
		t.Fatalf("tenant list did not report the project tenants:\n%s", stdout.String())
	}

	// Quotas are part of the same local operator surface on SQLite.
	stdout.Reset()
	stderr.Reset()
	if code := runAdminCmd([]string{
		"quota", "set", "--project", root, "--config", globalPath,
		"--tenant", tenantID.String(), "--streams", "7",
	}, &stdout, &stderr); code != 0 {
		t.Fatalf("quota set exit %d\nstdout=%s\nstderr=%s", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runAdminCmd([]string{
		"quota", "show", "--project", root, "--config", globalPath,
		"--tenant", tenantID.String(),
	}, &stdout, &stderr); code != 0 {
		t.Fatalf("quota show exit %d\nstdout=%s\nstderr=%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "streams:    7") {
		t.Fatalf("quota show did not report the SQLite quota:\n%s", stdout.String())
	}

	// The usage ledger is also a SQLite tenant table (schema v34), so the
	// command succeeds and reports both token and byte dimensions.
	stdout.Reset()
	stderr.Reset()
	if code := runAdminCmd([]string{
		"usage", "show", "--project", root, "--config", globalPath,
		"--tenant", tenantID.String(),
	}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "tokens") || !strings.Contains(stdout.String(), "bytes") {
		t.Fatalf("usage show on SQLite: exit=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
}

// TestAdminProjectRequiresStorage pins the fail-closed rule: --project never
// falls back to a global config or an environment DSN when the document has no
// mounts.
func TestAdminProjectRequiresStorage(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "keel.toml"),
		[]byte("version = 1\n[project]\nname = \"no-storage\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runAdminCmd([]string{"tenant", "list", "--project", root,
		"--config", filepath.Join(t.TempDir(), "no-global.toml")}, &stdout, &stderr)
	// Without a mount list the command must refuse, naming the missing
	// [[storage.mounts]] entry instead of falling back to another database.
	if code != 1 || !strings.Contains(stderr.String(), "[[storage.mounts]]") {
		t.Fatalf("tenant list without storage: exit=%d stderr=%s", code, stderr.String())
	}
}

// TestAdminGlobalConfigStorage pins the no---project path: operator commands
// read the deployment-wide $KEEL_HOME/config.toml and its named mounts instead
// of the removed KEEL_DSN/dev-cluster fallback.
func TestAdminGlobalConfigStorage(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	t.Setenv("KEEL_SERVE_TENANT", "")
	t.Setenv("KEEL_DSN", "postgres://should-not-be-used")
	document := fmt.Sprintf(`version = 1

[project]
name = "global-admin"

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/control.db"
tenants = "./data/tenants"

[server]
tenant = %q
`, uuid.NewString())
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := runAdminCmd([]string{"tenant", "create", "--name", "global"}, &stdout, &stderr); code != 0 {
		t.Fatalf("tenant create from global config: exit=%d\nstdout=%s\nstderr=%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "created: yes") {
		t.Fatalf("tenant create did not use the global config storage:\n%s", stdout.String())
	}
	if _, err := os.Stat(filepath.Join(home, "data", "control.db")); err != nil {
		t.Fatalf("global config storage file was not created under KEEL_HOME: %v", err)
	}
}
