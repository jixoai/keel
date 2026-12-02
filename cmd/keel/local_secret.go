// Local desktop secret provisioning.
//
// `keel start` is the zero-config path: it must not require an operator to
// export KEEL_SECRET_KEY before the credential field works. A 32-byte key is
// generated once and stored at $KEEL_HOME/secret.key (0600); the same key then
// signs auth cookies/CSRF tokens and seals tenant secrets, so both survive a
// restart. `keel serve` keeps its explicit-key contract — this helper is only
// called from runStartCmd.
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

// ensureLocalSecretKey resolves KEEL_SECRET_KEY for the local desktop. An
// explicit value wins. An existing key file is validated and reused; a
// damaged file fails closed instead of being replaced (replacing it would
// orphan every secret sealed with the old key).
func ensureLocalSecretKey() error {
	if strings.TrimSpace(os.Getenv("KEEL_SECRET_KEY")) != "" {
		return nil
	}
	home := keelHome()
	if home == "" {
		return errors.New("cannot resolve KEEL_HOME for the local secret key")
	}
	path := filepath.Join(home, localSecretKeyFile)
	if value, err := readLocalSecretKey(path); err == nil {
		return os.Setenv("KEEL_SECRET_KEY", value)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return fmt.Errorf("create KEEL_HOME: %w", err)
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return fmt.Errorf("generate local secret key: %w", err)
	}
	value := base64.RawStdEncoding.EncodeToString(key)
	// O_EXCL makes concurrent first starts deterministic: the loser reads the
	// winner's key instead of silently overwriting it.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		existing, readErr := readLocalSecretKey(path)
		if readErr != nil {
			return readErr
		}
		return os.Setenv("KEEL_SECRET_KEY", existing)
	}
	if err != nil {
		return fmt.Errorf("create local secret key %s: %w", path, err)
	}
	if _, err := f.WriteString(value + "\n"); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return fmt.Errorf("write local secret key %s: %w", path, err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return fmt.Errorf("sync local secret key %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("close local secret key %s: %w", path, err)
	}
	return os.Setenv("KEEL_SECRET_KEY", value)
}

// readLocalSecretKey reads and validates one key file without ever printing
// its contents.
func readLocalSecretKey(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	value := strings.TrimSpace(string(data))
	if _, err := store.ParseSecretKey(value); err != nil {
		return "", fmt.Errorf("local secret key %s is invalid: %w (restore the file or set KEEL_SECRET_KEY)", path, err)
	}
	return value, nil
}
