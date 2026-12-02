package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/store"
)

func TestEnsureLocalSecretKeyCreatesAndReuses(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	t.Setenv("KEEL_SECRET_KEY", "")

	if err := ensureLocalSecretKey(); err != nil {
		t.Fatal(err)
	}
	first := os.Getenv("KEEL_SECRET_KEY")
	key, err := store.ParseSecretKey(first)
	if err != nil || len(key) != 32 {
		t.Fatalf("generated key %q: len=%d err=%v", first, len(key), err)
	}
	path := filepath.Join(home, localSecretKeyFile)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("key mode = %v; want 0600", info.Mode().Perm())
	}

	// A second start reads the same file instead of generating a new key.
	t.Setenv("KEEL_SECRET_KEY", "")
	if err := ensureLocalSecretKey(); err != nil {
		t.Fatal(err)
	}
	if second := os.Getenv("KEEL_SECRET_KEY"); second != first {
		t.Fatalf("second start key differs: %q != %q", second, first)
	}
}

func TestEnsureLocalSecretKeyExplicitWins(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	explicit := base64.RawStdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))
	t.Setenv("KEEL_SECRET_KEY", explicit)

	if err := ensureLocalSecretKey(); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("KEEL_SECRET_KEY"); got != explicit {
		t.Fatalf("explicit key was replaced: %q", got)
	}
	if _, err := os.Stat(filepath.Join(home, localSecretKeyFile)); !os.IsNotExist(err) {
		t.Fatalf("explicit key created a file: %v", err)
	}
}

func TestEnsureLocalSecretKeyRejectsInvalidFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	t.Setenv("KEEL_SECRET_KEY", "")
	path := filepath.Join(home, localSecretKeyFile)
	if err := os.WriteFile(path, []byte("not-a-32-byte-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := ensureLocalSecretKey()
	if err == nil || !strings.Contains(err.Error(), "invalid") {
		t.Fatalf("invalid key error = %v", err)
	}
	if got := os.Getenv("KEEL_SECRET_KEY"); got != "" {
		t.Fatalf("invalid key was exported: %q", got)
	}
	if data, readErr := os.ReadFile(path); readErr != nil || string(data) != "not-a-32-byte-key\n" {
		t.Fatalf("invalid file was replaced: %q err=%v", data, readErr)
	}
}
