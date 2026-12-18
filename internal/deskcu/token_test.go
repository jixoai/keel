package deskcu

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestTokenStoreRoundTripIsPrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "cu")
	path := filepath.Join(dir, "keel-token.json")
	t.Setenv(EnvTokenFile, path)
	t.Setenv("DESK_CU_TOKEN", "")

	if _, err := LoadStoredToken(); !errors.Is(err, ErrAuthMissing) {
		t.Fatalf("missing token err = %v, want ErrAuthMissing", err)
	}
	secret := "dcu1_test_secret_value"
	if err := SaveToken(Token{
		ID: "tok_1", Secret: secret, Scopes: []string{"cu.observe", "cu.act"},
		CreatedAt: "2026-12-19T00:00:00Z", BaseURL: "http://127.0.0.1:51342",
	}); err != nil {
		t.Fatal(err)
	}
	stored, err := LoadStoredToken()
	if err != nil {
		t.Fatal(err)
	}
	if stored.Secret != secret || stored.ID != "tok_1" || len(stored.Scopes) != 2 {
		t.Fatalf("stored = %+v", stored)
	}
	if runtime.GOOS != "windows" {
		fileInfo, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if permission := fileInfo.Mode().Perm(); permission != 0o600 {
			t.Fatalf("token file mode = %04o, want 0600", permission)
		}
		dirInfo, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		if permission := dirInfo.Mode().Perm(); permission != 0o700 {
			t.Fatalf("token dir mode = %04o, want 0700", permission)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), secret) {
		t.Fatalf("stored document does not carry the token under the `token` key")
	}
	if err := ClearStoredToken(); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadStoredToken(); !errors.Is(err, ErrAuthMissing) {
		t.Fatalf("after clear err = %v, want ErrAuthMissing", err)
	}
}

func TestTokenStoreRejectsEmptyAndSymlinked(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "keel-token.json")
	t.Setenv(EnvTokenFile, path)
	if err := SaveToken(Token{Secret: "  "}); err == nil {
		t.Fatal("an empty token was stored")
	}
	if runtime.GOOS != "windows" {
		target := filepath.Join(dir, "target.json")
		if err := os.WriteFile(target, []byte(`{"token":"x"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, path); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		if err := SaveToken(Token{Secret: "secret"}); err == nil {
			t.Fatal("a symlinked token path was written")
		}
	}
}

func TestEnvironmentTokenReadsKeelStorageOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keel-token.json")
	t.Setenv(EnvTokenFile, path)
	t.Setenv(EnvToken, "")
	if _, err := (EnvironmentToken{}).Token(context.Background()); !errors.Is(err, ErrAuthMissing) {
		t.Fatalf("err = %v, want ErrAuthMissing", err)
	}
	if err := SaveToken(Token{Secret: "paired-secret"}); err != nil {
		t.Fatal(err)
	}
	value, err := (EnvironmentToken{}).Token(context.Background())
	if err != nil || value != "paired-secret" {
		t.Fatalf("token = %q, err = %v", value, err)
	}
	// The explicit test-only environment form still works and wins.
	t.Setenv(EnvToken, "env-secret")
	value, err = (EnvironmentToken{}).Token(context.Background())
	if err != nil || value != "env-secret" {
		t.Fatalf("env token = %q, err = %v", value, err)
	}
}

func TestTokenStringRedactsSecret(t *testing.T) {
	for _, rendered := range []string{
		(Token{ID: "tok_1", Secret: "super-secret"}).String(),
		(StoredToken{ID: "tok_1", Secret: "super-secret"}).String(),
	} {
		if strings.Contains(rendered, "super-secret") || !strings.Contains(rendered, "redacted") {
			t.Fatalf("token rendering leaked the secret: %q", rendered)
		}
	}
}

func TestAdapterEnvironmentNeverCarriesTheSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keel-token.json")
	t.Setenv(EnvTokenFile, path)
	t.Setenv(EnvEndpoint, "http://127.0.0.1:51342")
	t.Setenv(EnvTaskID, "task-env/app")
	t.Setenv(EnvRequestTimeout, "65000")
	t.Setenv(EnvToken, "test-only-direct-secret")
	if err := SaveToken(Token{Secret: "stored-secret"}); err != nil {
		t.Fatal(err)
	}
	env := AdapterEnvironment()
	if env[EnvTokenFile] != path || env[EnvEndpoint] != "http://127.0.0.1:51342" ||
		env[EnvTaskID] != "task-env/app" || env[EnvRequestTimeout] != "65000" {
		t.Fatalf("adapter env = %v", env)
	}
	for name, value := range env {
		if strings.Contains(value, "stored-secret") || strings.Contains(value, "test-only-direct-secret") {
			t.Fatalf("adapter env %s carried a token secret", name)
		}
	}
	if _, present := env[EnvToken]; present {
		t.Fatal("AdapterEnvironment must not forward DESK_CU_TOKEN")
	}
}
