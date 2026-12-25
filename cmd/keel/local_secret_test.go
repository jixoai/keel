package main

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestEnsureLocalSecretKeyCreatesAndReuses(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	t.Setenv("KEEL_SECRET_KEY", "")

	first, err := ensureLocalSecretKey()
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 32 {
		t.Fatalf("generated key length = %d; want 32", len(first))
	}
	if got := os.Getenv("KEEL_SECRET_KEY"); got != "" {
		t.Fatalf("local key was exported process-wide: %q", got)
	}
	path := filepath.Join(home, localSecretKeyFile)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("key mode = %v; want 0600", info.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(data)); got != base64.RawStdEncoding.EncodeToString(first) {
		t.Fatalf("key file = %q", got)
	}

	// A second start reads the same file instead of generating a new key.
	second, err := ensureLocalSecretKey()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(second, first) {
		t.Fatal("second start generated a different key")
	}
}

func TestEnsureLocalSecretKeyResecuresExistingFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not expose Unix permission bits")
	}
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	t.Setenv("KEEL_SECRET_KEY", "")
	key := bytes.Repeat([]byte{0x5a}, 32)
	path := filepath.Join(home, localSecretKeyFile)
	if err := os.WriteFile(path, []byte(base64.RawStdEncoding.EncodeToString(key)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := ensureLocalSecretKey()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, key) {
		t.Fatalf("existing key changed: %x", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("existing key mode = %v; want 0600", info.Mode().Perm())
	}
}

func TestEnsureLocalSecretKeyExplicitWins(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	raw := bytes.Repeat([]byte("k"), 32)
	explicit := base64.RawStdEncoding.EncodeToString(raw)
	t.Setenv("KEEL_SECRET_KEY", explicit)

	got, err := ensureLocalSecretKey()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, raw) {
		t.Fatalf("explicit key = %x; want %x", got, raw)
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

	_, err := ensureLocalSecretKey()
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
