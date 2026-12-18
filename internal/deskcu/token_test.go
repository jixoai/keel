package deskcu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func pinTokenHome(t *testing.T) string {
	t.Helper()
	configHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configHome)
	t.Setenv(EnvToken, "")
	return configHome
}

func TestTokenStoreRoundTripIsRawBearerSecret(t *testing.T) {
	pinTokenHome(t)
	dir := filepath.Join(t.TempDir(), "nested", "cu")
	path := filepath.Join(dir, "keel-token")
	t.Setenv(EnvTokenFile, path)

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
	// Contract §11.1: the adapter reads this file as the Bearer secret. It must
	// be the raw secret, not JSON, and it must not be polluted with metadata.
	// (The Desk adapter's raw-token-file test in PR #12 reads the same file and
	// trims the newline, so both sides pin the same format.)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != secret {
		t.Fatalf("secret file = %q, want the raw secret %q", raw, secret)
	}
	if strings.Contains(string(raw), "{") || strings.Contains(string(raw), "token_id") {
		t.Fatalf("secret file carries JSON metadata: %q", raw)
	}
	stored, err := LoadStoredToken()
	if err != nil {
		t.Fatal(err)
	}
	if stored.Secret != secret || stored.ID != "tok_1" || len(stored.Scopes) != 2 {
		t.Fatalf("stored = %+v", stored)
	}
	metadataPath, err := MetadataPath()
	if err != nil {
		t.Fatal(err)
	}
	if metadataPath == path {
		t.Fatal("metadata must not share the raw secret file")
	}
	metadataRaw, err := os.ReadFile(metadataPath)
	if err != nil {
		t.Fatalf("metadata file: %v", err)
	}
	if !strings.Contains(string(metadataRaw), "tok_1") || strings.Contains(string(metadataRaw), secret) {
		t.Fatalf("metadata document = %q", metadataRaw)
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
			t.Fatalf("new token dir mode = %04o, want 0700", permission)
		}
	}
	if err := ClearStoredToken(); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadStoredToken(); !errors.Is(err, ErrAuthMissing) {
		t.Fatalf("after clear err = %v, want ErrAuthMissing", err)
	}
	if _, err := os.Stat(metadataPath); !os.IsNotExist(err) {
		t.Fatalf("metadata survived clear: %v", err)
	}
}

func TestTokenStoreDoesNotChangeExistingParentPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows parent ACLs are not readable without extra privileges")
	}
	pinTokenHome(t)
	parent := filepath.Join(t.TempDir(), "shared")
	if err := os.Mkdir(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(parent, "token")
	t.Setenv(EnvTokenFile, path)
	if err := SaveToken(Token{Secret: "secret-value"}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(parent)
	if err != nil {
		t.Fatal(err)
	}
	if permission := info.Mode().Perm(); permission != 0o755 {
		t.Fatalf("existing parent mode changed to %04o, want 0755", permission)
	}
	fileInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if permission := fileInfo.Mode().Perm(); permission != 0o600 {
		t.Fatalf("token file mode = %04o, want 0600", permission)
	}
}

func TestTokenPathRejectsRelativeAndSymlinkedComponents(t *testing.T) {
	pinTokenHome(t)
	t.Setenv(EnvTokenFile, "relative/keel-token")
	if _, err := TokenPath(); !errors.Is(err, ErrRelativeTokenPath) {
		t.Fatalf("TokenPath err = %v, want ErrRelativeTokenPath", err)
	}
	if _, err := LoadStoredToken(); !errors.Is(err, ErrAuthMissing) {
		t.Fatalf("LoadStoredToken err = %v, want ErrAuthMissing", err)
	}
	if err := SaveToken(Token{Secret: "secret-value"}); !errors.Is(err, ErrRelativeTokenPath) {
		t.Fatalf("SaveToken err = %v, want ErrRelativeTokenPath", err)
	}
	if env := AdapterEnvironment(); env[EnvTokenFile] != "" {
		t.Fatalf("a relative token path reached the adapter environment: %v", env)
	}

	if runtime.GOOS == "windows" {
		return
	}
	base := t.TempDir()
	realDir := filepath.Join(base, "real")
	if err := os.Mkdir(realDir, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(realDir, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	t.Setenv(EnvTokenFile, filepath.Join(link, "keel-token"))
	if err := SaveToken(Token{Secret: "secret-value"}); err == nil {
		t.Fatal("a token was written through an intermediate symlink")
	}
}

func TestTokenReadErrorsAreDistinct(t *testing.T) {
	pinTokenHome(t)
	path := filepath.Join(t.TempDir(), "keel-token")
	t.Setenv(EnvTokenFile, path)

	if _, err := LoadStoredToken(); !errors.Is(err, ErrAuthMissing) ||
		errors.Is(err, ErrTokenUnreadable) || errors.Is(err, ErrTokenMalformed) {
		t.Fatalf("missing err = %v", err)
	}
	// A directory at the token path opens but cannot be read as a secret.
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadStoredToken(); !errors.Is(err, ErrTokenUnreadable) || !errors.Is(err, ErrAuthMissing) {
		t.Fatalf("unreadable err = %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	// A JSON document is the old Keel shape; the adapter would treat it as a
	// nonsense bearer secret, so Keel refuses it.
	if err := os.WriteFile(path, []byte(`{"token":"dcu1_old"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := securePrivatePath(path, false); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadStoredToken(); !errors.Is(err, ErrTokenMalformed) || !errors.Is(err, ErrAuthMissing) {
		t.Fatalf("malformed err = %v", err)
	}
	// A raw external file with no metadata is valid.
	if err := os.WriteFile(path, []byte("dcu1_external\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := securePrivatePath(path, false); err != nil {
		t.Fatal(err)
	}
	stored, err := LoadStoredToken()
	if err != nil || stored.Secret != "dcu1_external" {
		t.Fatalf("external raw token = %+v, err = %v", stored, err)
	}
}

func TestLoadRejectsNonPrivateTokenFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows DACL broadness is covered by the dedicated Windows test")
	}
	pinTokenHome(t)
	path := filepath.Join(t.TempDir(), "keel-token")
	t.Setenv(EnvTokenFile, path)
	if err := os.WriteFile(path, []byte("dcu1_not_private"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadStoredToken(); !errors.Is(err, ErrTokenNotPrivate) || !errors.Is(err, ErrAuthMissing) {
		t.Fatalf("non-private err = %v", err)
	}
}

func TestTokenShapeMirrorsDeskAdapter(t *testing.T) {
	pinTokenHome(t)
	path := filepath.Join(t.TempDir(), "keel-token")
	t.Setenv(EnvTokenFile, path)
	for _, bad := range []string{
		"short", "{json}", "[json]", "bad!char", strings.Repeat("a", maxRawTokenLength+1),
	} {
		if err := SaveToken(Token{Secret: bad}); err == nil {
			t.Fatalf("%q was stored", bad)
		}
	}
	for _, good := range []string{"abcdefgh", strings.Repeat("a", maxRawTokenLength)} {
		if err := SaveToken(Token{Secret: good}); err != nil {
			label := good
			if len(label) > 12 {
				label = label[:12]
			}
			t.Fatalf("%q rejected: %v", label, err)
		}
	}
	// A malformed file on disk is reported as malformed, not paired.
	if err := os.WriteFile(path, []byte("[json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := securePrivatePath(path, false); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadStoredToken(); !errors.Is(err, ErrTokenMalformed) {
		t.Fatalf("malformed shape err = %v", err)
	}
}

func TestWriteCleansStaleTempArtifacts(t *testing.T) {
	pinTokenHome(t)
	parent := t.TempDir()
	path := filepath.Join(parent, "keel-token")
	t.Setenv(EnvTokenFile, path)

	staleFile := filepath.Join(parent, tempFilePrefix+"stale")
	if err := os.WriteFile(staleFile, []byte("old-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	staleDir := filepath.Join(parent, tempDirPrefix+"stale")
	if err := os.Mkdir(staleDir, 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * staleTempMaxAge)
	for _, target := range []string{staleFile, staleDir} {
		if err := os.Chtimes(target, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := SaveToken(Token{Secret: "dcu1_stale_cleanup"}); err != nil {
		t.Fatal(err)
	}
	for _, stale := range []string{staleFile, staleDir} {
		if _, err := os.Stat(stale); !os.IsNotExist(err) {
			t.Fatalf("stale artifact %s survived: %v", stale, err)
		}
	}
}

func TestSaveTokenSurfacesMetadataFailureAndKeepsSecretConsistent(t *testing.T) {
	configHome := t.TempDir()
	blocked := filepath.Join(configHome, "blocked")
	if err := os.WriteFile(blocked, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", blocked)
	t.Setenv(EnvToken, "")
	path := filepath.Join(t.TempDir(), "keel-token")
	t.Setenv(EnvTokenFile, path)

	if err := SaveToken(Token{ID: "tok_1", Secret: "dcu1_metadata_failure", Scopes: []string{"cu.act"}, BaseURL: "http://127.0.0.1:1"}); !errors.Is(err, ErrTokenMetadata) {
		t.Fatalf("SaveToken err = %v, want ErrTokenMetadata", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "dcu1_metadata_failure" {
		t.Fatalf("secret file = %q, err = %v", raw, err)
	}
	stored, err := LoadStoredToken()
	if err != nil || stored.Secret != "dcu1_metadata_failure" || stored.MetadataAvailable || stored.ID != "" {
		t.Fatalf("stored = %+v, err = %v", stored, err)
	}
}

func TestMismatchedMetadataIsIgnored(t *testing.T) {
	pinTokenHome(t)
	path := filepath.Join(t.TempDir(), "keel-token")
	t.Setenv(EnvTokenFile, path)
	if err := SaveToken(Token{ID: "tok_old", Secret: "dcu1_secret_one", Scopes: []string{"cu.old"}, BaseURL: "http://127.0.0.1:1"}); err != nil {
		t.Fatal(err)
	}
	metadataPath, err := MetadataPath()
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a stale metadata write that belongs to another secret.
	raw, err := os.ReadFile(metadataPath)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	document["secret_sha256"] = "not-the-current-secret"
	corrupt, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	if err := writePrivateFile(metadataPath, corrupt); err != nil {
		t.Fatal(err)
	}
	stored, err := LoadStoredToken()
	if err != nil {
		t.Fatal(err)
	}
	if stored.MetadataAvailable || stored.ID != "" || stored.BaseURL != "" {
		t.Fatalf("stale metadata was used: %+v", stored)
	}
}

func TestRelativeXDGConfigHomeIsRejected(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "relative-config")
	t.Setenv(EnvTokenFile, "")
	if _, err := TokenPath(); !errors.Is(err, ErrRelativeTokenPath) {
		t.Fatalf("TokenPath err = %v, want ErrRelativeTokenPath", err)
	}
}

func TestTokenStoreRejectsEmptyToken(t *testing.T) {
	pinTokenHome(t)
	t.Setenv(EnvTokenFile, filepath.Join(t.TempDir(), "keel-token"))
	if err := SaveToken(Token{Secret: "  "}); err == nil {
		t.Fatal("an empty token was stored")
	}
}

func TestTokenStringAndGoStringRedactSecret(t *testing.T) {
	token := Token{ID: "tok_1", Secret: "super-secret"}
	stored := StoredToken{ID: "tok_1", Secret: "super-secret"}
	for _, rendered := range []string{
		token.String(), stored.String(),
		fmt.Sprintf("%#v", token), fmt.Sprintf("%#v", stored),
	} {
		if strings.Contains(rendered, "super-secret") || !strings.Contains(rendered, "redacted") {
			t.Fatalf("token rendering leaked the secret: %q", rendered)
		}
	}
}

func TestEnvironmentTokenReadsRawKeelStorageOnly(t *testing.T) {
	pinTokenHome(t)
	path := filepath.Join(t.TempDir(), "keel-token")
	t.Setenv(EnvTokenFile, path)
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

func TestAdapterEnvironmentPointsAtRawSecretAndNeverCarriesIt(t *testing.T) {
	pinTokenHome(t)
	path := filepath.Join(t.TempDir(), "desk-cu-token")
	t.Setenv(EnvTokenFile, path)
	t.Setenv(EnvEndpoint, "http://127.0.0.1:51342")
	t.Setenv(EnvTaskID, "task-env/app")
	t.Setenv(EnvRequestTimeout, "65000")
	t.Setenv(EnvToken, "test-only-direct-secret")
	secret := "dcu1_adapter_raw_secret"
	if err := SaveToken(Token{Secret: secret}); err != nil {
		t.Fatal(err)
	}
	env := AdapterEnvironment()
	if env[EnvTokenFile] != path || env[EnvEndpoint] != "http://127.0.0.1:51342" ||
		env[EnvTaskID] != "task-env/app" || env[EnvRequestTimeout] != "65000" {
		t.Fatalf("adapter env = %v", env)
	}
	// The same assertion a Desk adapter test makes: read the file, trim the
	// newline, and use the result as the Bearer secret.
	raw, err := os.ReadFile(env[EnvTokenFile])
	if err != nil {
		t.Fatal(err)
	}
	if bearer := strings.TrimSpace(string(raw)); bearer != secret {
		t.Fatalf("adapter would send %q, want %q", bearer, secret)
	}
	for name, value := range env {
		if strings.Contains(value, secret) || strings.Contains(value, "test-only-direct-secret") {
			t.Fatalf("adapter env %s carried a token secret", name)
		}
	}
	if _, present := env[EnvToken]; present {
		t.Fatal("AdapterEnvironment must not forward DESK_CU_TOKEN")
	}
}
