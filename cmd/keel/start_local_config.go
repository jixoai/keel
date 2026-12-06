package main

// The local product's durable config: `keel start` writes the same layered
// document `keel serve`/`keel admin` read, so a desktop install has one storage
// topology instead of an in-memory mount plus a missing config file. The file is
// write-once: an existing user-edited config is never overwritten.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/storagemount"
)

// ensureLocalConfigFile writes $KEEL_HOME/config.toml when it does not exist.
// It returns the path and whether this call created it.
func ensureLocalConfigFile(tenant uuid.UUID, addr string) (string, bool, error) {
	home := strings.TrimSpace(keelHome())
	if home == "" {
		return "", false, errors.New("cannot resolve KEEL_HOME for the local config")
	}
	path := filepath.Join(home, "config.toml")
	if _, err := os.Stat(path); err == nil {
		return path, false, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", false, fmt.Errorf("stat local config %s: %w", path, err)
	}
	mount, err := localSQLiteMount()
	if err != nil {
		return "", false, err
	}
	addr = strings.TrimSpace(addr)
	if addr == "" {
		addr = defaultServeAddr
	}
	document := localConfigDocument(tenant, addr, mount)
	if err := os.MkdirAll(home, 0o700); err != nil {
		return "", false, fmt.Errorf("create KEEL_HOME: %w", err)
	}
	temp, err := os.CreateTemp(home, ".config-*.toml")
	if err != nil {
		return "", false, fmt.Errorf("create local config temp: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if _, err := temp.WriteString(document); err != nil {
		temp.Close()
		return "", false, fmt.Errorf("write local config: %w", err)
	}
	if err := temp.Close(); err != nil {
		return "", false, fmt.Errorf("close local config temp: %w", err)
	}
	if err := os.Chmod(tempName, 0o600); err != nil {
		return "", false, fmt.Errorf("chmod local config: %w", err)
	}
	if err := os.Rename(tempName, path); err != nil {
		return "", false, fmt.Errorf("install local config: %w", err)
	}
	return path, true, nil
}

// localConfigDocument renders the minimal local deployment document. All
// strings go through strconv.Quote so a Windows path containing backslashes is
// a valid TOML basic string. The tenant is a UUID and the addr is a listener
// string; both are not secrets, and no DSN/secret value is ever written.
func localConfigDocument(tenant uuid.UUID, addr string, mount localMount) string {
	var b strings.Builder
	b.WriteString("version = 1\n\n")
	b.WriteString("[server]\n")
	b.WriteString("addr = " + strconv.Quote(addr) + "\n")
	b.WriteString("auth = \"local-only\"\n")
	b.WriteString("tenant = " + strconv.Quote(tenant.String()) + "\n\n")
	b.WriteString("[storage]\n")
	b.WriteString("core_mount = " + strconv.Quote(localMountName) + "\n\n")
	b.WriteString("[[storage.mounts]]\n")
	b.WriteString("name = " + strconv.Quote(mount.spec.Name) + "\n")
	b.WriteString("engine = \"sqlite\"\n")
	b.WriteString("path = " + strconv.Quote(mount.layout.Core()) + "\n")
	if tenants := mount.layout.Tenants(); tenants != "" {
		b.WriteString("tenants = " + strconv.Quote(tenants) + "\n")
	}
	b.WriteString("\n")
	return b.String()
}

// localConfigPath is the default global config path used by serve/admin. It is
// also the path `keel start` writes; tests assert the two agree.
func localConfigPath() string {
	home := strings.TrimSpace(keelHome())
	if home == "" {
		return ""
	}
	return filepath.Join(home, "config.toml")
}

// localConfigAnchorPath is the identity anchor that belongs beside the local
// install's keel.db. It exists so a diagnostic can name both files.
func localConfigAnchorPath() string {
	home := strings.TrimSpace(keelHome())
	if home == "" {
		return ""
	}
	return filepath.Join(home, storagemount.AnchorFileName)
}
