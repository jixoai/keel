// Local desktop secret provisioning.
//
// `keel start` is the zero-config path: it must not require an operator to
// export KEEL_SECRET_KEY before the credential field works. A 32-byte key is
// generated once and stored at $KEEL_HOME/secret.key (0600); the same key then
// signs human session tokens, the plugin asset cookie and seals tenant secrets, so both survive a
// restart. `keel serve` keeps its explicit-key contract — this helper is only
// called from runStartCmd.
//
// The key is returned to the caller and placed in serveOptions; it is never
// exported process-wide, so browser helpers, PostgreSQL, MCP servers, hooks and
// update helpers do not inherit the deployment secret.
package main

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jixoai/keel/internal/store"
)

const localSecretKeyFile = "secret.key"

// ensureLocalSecretKey resolves the local desktop key. An explicit value wins.
// An existing key file is validated and reused; a damaged file fails closed
// instead of being replaced (replacing it would orphan every secret sealed
// with the old key).
func ensureLocalSecretKey() ([]byte, error) {
	if strings.TrimSpace(os.Getenv("KEEL_SECRET_KEY")) != "" {
		key, err := store.SecretKeyFromEnv(os.Getenv)
		if err != nil {
			return nil, fmt.Errorf("KEEL_SECRET_KEY: %w", err)
		}
		return key, nil
	}
	home := keelHome()
	if home == "" {
		return nil, errors.New("cannot resolve KEEL_HOME for the local secret key")
	}
	path := filepath.Join(home, localSecretKeyFile)
	if key, err := readLocalSecretKey(path); err == nil {
		return key, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, fmt.Errorf("create KEEL_HOME: %w", err)
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generate local secret key: %w", err)
	}
	value := base64.RawStdEncoding.EncodeToString(key)
	tmp, err := os.CreateTemp(home, ".secret.key.tmp-*")
	if err != nil {
		return nil, fmt.Errorf("create local secret key temporary file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return nil, fmt.Errorf("secure local secret key temporary file: %w", err)
	}
	if _, err := tmp.WriteString(value + "\n"); err != nil {
		cleanup()
		return nil, fmt.Errorf("write local secret key: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return nil, fmt.Errorf("sync local secret key: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return nil, fmt.Errorf("close local secret key: %w", err)
	}
	// Link publishes the fully written inode atomically; a concurrent first
	// start either wins the link or reads the winner's complete file. Rename
	// would silently overwrite a winner with another key.
	if err := os.Link(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		if !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("publish local secret key %s: %w", path, err)
		}
		existing, readErr := readLocalSecretKey(path)
		if readErr != nil {
			return nil, readErr
		}
		return existing, nil
	}
	_ = os.Remove(tmpName)
	return key, nil
}

// readLocalSecretKey reads, validates and re-secures one key file without ever
// printing its contents.
func readLocalSecretKey(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("local secret key %s must be a regular file, not a symlink or special file", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	value := strings.TrimSpace(string(data))
	key, err := store.ParseSecretKey(value)
	if err != nil {
		return nil, fmt.Errorf("local secret key %s is invalid: %w (restore the file or set KEEL_SECRET_KEY)", path, err)
	}
	// Re-secure a pre-existing file; creating with 0600 is not enough if an
	// older release or a backup restored looser permissions.
	if info.Mode().Perm() != 0o600 {
		if err := os.Chmod(path, 0o600); err != nil {
			return nil, fmt.Errorf("secure local secret key %s: %w", path, err)
		}
	}
	return key, nil
}
