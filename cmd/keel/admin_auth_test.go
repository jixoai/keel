package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/store"
)

// TestAdminBootstrapAndResetCLI drives the local operator commands against the
// real database: a one-time setup token (stderr + 0600 file), refusal after a
// super admin exists, and the recovery reset that revokes sessions and forces a
// password change.
func TestAdminBootstrapAndResetCLI(t *testing.T) {
	tenantID := uuid.New()
	t.Setenv("KEEL_SERVE_TENANT", "")
	root := filepath.Join(t.TempDir(), "project")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	document := fmt.Sprintf(`version = 1

[project]
name = "admin-cli"

[server]
tenant = %q

[storage]
core_mount = "main"

[[storage.mounts]]
name = "main"
engine = "sqlite"
path = "./data/keel.db"
tenants = "./data/tenants"
`, tenantID.String())
	if err := os.WriteFile(filepath.Join(root, "keel.toml"), []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}
	globalPath := filepath.Join(t.TempDir(), "no-global.toml")
	projectArgs := []string{"--project", root, "--config", globalPath}

	tokenFile := filepath.Join(t.TempDir(), "setup-token")
	var stdout, stderr bytes.Buffer
	if code := runAdminCmd(append([]string{"bootstrap", "--token-file", tokenFile}, projectArgs...), &stdout, &stderr); code != 0 {
		t.Fatalf("bootstrap exit %d\nstdout=%s\nstderr=%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "expires:") || !strings.Contains(stderr.String(), auth.SetupTokenScheme) {
		t.Fatalf("bootstrap output missing token/expiry:\n%s\n%s", stdout.String(), stderr.String())
	}
	raw, err := os.ReadFile(tokenFile)
	if err != nil {
		t.Fatal(err)
	}
	token := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(token, auth.SetupTokenScheme) {
		t.Fatalf("token file = %q", token)
	}
	info, err := os.Stat(tokenFile)
	if err != nil {
		t.Fatal(err)
	}
	// Windows does not carry POSIX permission bits (os.Stat reports synthesized
	// modes), so the 0600 mode contract is asserted on POSIX hosts only; the
	// token content, refusal and reset assertions stay active everywhere.
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("token file mode = %v, want 0600", info.Mode().Perm())
	}

	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend:         store.BackendSQLite,
		DSN:             "sqlite:" + filepath.Join(root, "data", "keel.db"),
		SQLiteTenantDir: filepath.Join(root, "data", "tenants"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	if live, err := st.LiveBootstrapToken(ctx, tenantID, time.Now().UTC()); err != nil || !live {
		t.Fatalf("token not live: %v err=%v", live, err)
	}
	hash, err := auth.HashPassword("admin-password-123")
	if err != nil {
		t.Fatal(err)
	}
	super, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenantID, ID: uuid.New(), Username: "root-" + tenantID.String()[:8],
		DisplayName: "Root", Kind: "human", PasswordHash: hash, IsSuperAdmin: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	// A second bootstrap must refuse once a super admin exists.
	stdout.Reset()
	stderr.Reset()
	if code := runAdminCmd(append([]string{"bootstrap"}, projectArgs...), &stdout, &stderr); code != 1 ||
		!strings.Contains(stderr.String(), "already exists") {
		t.Fatalf("bootstrap after super admin: exit=%d stderr=%s", code, stderr.String())
	}

	// The recovery reset revokes a live session and sets a temporary password.
	session, err := st.CreateAuthSession(ctx, store.AuthSession{
		TenantID: tenantID, SessionID: uuid.New(), AccountID: super.ID,
		IssuedAt: time.Now().UTC(), ExpiresAt: time.Now().UTC().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := runAdminCmd(append([]string{"reset", "--username", super.Username}, projectArgs...), &stdout, &stderr); code != 0 {
		t.Fatalf("reset exit %d\nstdout=%s\nstderr=%s", code, stdout.String(), stderr.String())
	}
	temp := lineAfter(stdout.String(), "TEMPORARY PASSWORD")
	if temp == "" {
		t.Fatalf("reset output has no temporary password:\n%s", stdout.String())
	}
	updated, err := st.GetAccount(ctx, tenantID, super.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.VerifyPassword(updated.PasswordHash, temp); err != nil {
		t.Fatalf("temporary password does not verify: %v", err)
	}
	revoked, err := st.GetAuthSessionByID(ctx, session.SessionID)
	if err != nil || revoked.RevokedAt == nil {
		t.Fatalf("reset did not revoke the session: %+v err=%v", revoked, err)
	}
	if must, err := st.AccountMustChangePassword(ctx, tenantID, super.ID); err != nil || !must {
		t.Fatalf("reset must-change = %v err=%v", must, err)
	}
	// Unknown users are an error, not a silent success.
	if code := runAdminCmd(append([]string{"reset", "--username", "nobody"}, projectArgs...), &stdout, &stderr); code != 1 {
		t.Fatalf("reset unknown user exit = %d", code)
	}
}

// TestAdminProjectResetSQLite proves the project storage path works on the
// SQLite-only core: --project resolves the mount, and reset keeps the temporary
// password, session revocation and forced-change semantics.
func TestAdminProjectResetSQLite(t *testing.T) {
	t.Setenv("KEEL_DSN", "")
	t.Setenv("KEEL_SERVE_TENANT", "")

	tenantID := uuid.New()
	root := filepath.Join(t.TempDir(), "project")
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
path = "./data/keel.db"
tenants = "./data/tenants"
`, tenantID.String())
	if err := os.WriteFile(filepath.Join(root, "keel.toml"), []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}
	globalPath := filepath.Join(t.TempDir(), "no-global.toml")

	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend:         store.BackendSQLite,
		DSN:             "sqlite:" + filepath.Join(root, "data", "keel.db"),
		SQLiteTenantDir: filepath.Join(root, "data", "tenants"),
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	if _, err := st.CreateTenantReport(ctx, tenantID, "admin-project-sqlite"); err != nil {
		t.Fatal(err)
	}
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

	var stdout, stderr bytes.Buffer
	code := runAdminCmd([]string{
		"reset", "--project", root, "--config", globalPath, "--username", account.Username,
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("reset exit %d\nstdout=%s\nstderr=%s", code, stdout.String(), stderr.String())
	}
	temp := lineAfter(stdout.String(), "TEMPORARY PASSWORD")
	if temp == "" {
		t.Fatalf("reset output has no temporary password:\n%s", stdout.String())
	}
	updated, err := st.GetAccount(ctx, tenantID, account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.VerifyPassword(updated.PasswordHash, "old-password-123"); err == nil {
		t.Fatal("old password still verifies after reset")
	}
	if err := auth.VerifyPassword(updated.PasswordHash, temp); err != nil {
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
}

// TestAdminProjectRejectsPostgresCore proves a PostgreSQL core project fails at
// config load before admin opens anything: issue #749 removed the engine and
// its keys, so the loader refuses them by name (engine=postgres is not in the
// storageengine registry; dsn_env was removed). No KEEL_TEST_DSN gate exists.
func TestAdminProjectRejectsPostgresCore(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	document := fmt.Sprintf(`version = 1

[project]
name = "admin-postgres"

[server]
tenant = %q

[storage]
core_mount = "core-pg"

[[storage.mounts]]
name = "core-pg"
engine = "postgres"
dsn_env = "KEEL_TEST_DSN"
`, uuid.New().String())
	if err := os.WriteFile(filepath.Join(root, "keel.toml"), []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}
	globalPath := filepath.Join(t.TempDir(), "no-global.toml")
	var stdout, stderr bytes.Buffer
	code := runAdminCmd([]string{"tenant", "list", "--project", root, "--config", globalPath}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("postgres core admin exit=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "dsn_env was removed") ||
		!strings.Contains(stderr.String(), "sqlite") {
		t.Fatalf("postgres core admin stderr does not name the removed key and sqlite: %s", stderr.String())
	}
}

func lineAfter(output, marker string) string {
	lines := strings.Split(output, "\n")
	for i, line := range lines {
		if strings.Contains(line, marker) {
			for _, candidate := range lines[i+1:] {
				if candidate = strings.TrimSpace(candidate); candidate != "" {
					return candidate
				}
			}
		}
	}
	return ""
}
