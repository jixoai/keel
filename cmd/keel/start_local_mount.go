package main

// The local product's storage: one embedded SQLite mount under KEEL_HOME. There
// is no PostgreSQL, no DSN and no auto-initialized cluster; `keel start` is the
// desktop/offline path and the mount model's default deployment.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jixoai/keel/internal/storageengine"
	"github.com/jixoai/keel/internal/storagemount"
)

// localMountName is the mount name the local product always declares.
const localMountName = "local"

// localSQLiteMount resolves the local SQLite mount and its layout. The control
// file is <KEEL_HOME>/data/keel.db; tenants, board and superagent are derived
// beside it by the layout.
func localSQLiteMount() (localMount, error) {
	home := strings.TrimSpace(keelHome())
	if home == "" {
		return localMount{}, errors.New("cannot resolve KEEL_HOME for the local storage mount")
	}
	control := filepath.Join(home, "data", "keel.db")
	tenants := filepath.Join(home, "data", "tenants")
	// Ensure the data directory exists: the SQLite adapter creates the file but
	// not its parent, and a desktop first run must not fail on a missing
	// directory.
	if err := os.MkdirAll(filepath.Dir(control), 0o700); err != nil {
		return localMount{}, fmt.Errorf("local storage directory: %w", err)
	}
	if err := os.MkdirAll(tenants, 0o700); err != nil {
		return localMount{}, fmt.Errorf("local tenant directory: %w", err)
	}
	spec := storageengine.MountSpec{
		Name:   localMountName,
		Engine: storageengine.KindSQLite,
		SQLite: &storageengine.SQLiteSettings{
			Path:    control,
			Tenants: tenants,
		},
	}
	if err := (storageengine.SQLiteEngine{}).Validate(spec); err != nil {
		return localMount{}, err
	}
	layout, err := storagemount.NewLayout(spec)
	if err != nil {
		return localMount{}, err
	}
	return localMount{spec: spec, layout: layout, anchor: filepath.Join(home, storagemount.AnchorFileName)}, nil
}

// localMount is the resolved local storage declaration.
type localMount struct {
	spec   storageengine.MountSpec
	layout storagemount.Layout
	// anchor is the identity file. KEEL_HOME is the local product's project
	// root, so it holds the anchor directly rather than under .keel/.
	anchor string
}

// storageConfig renders the manager config for the local product.
func (m localMount) storageConfig() storagemount.Config {
	return storagemount.Config{
		CoreMount:    m.spec.Name,
		Mounts:       []storageengine.MountSpec{m.spec},
		IdentityFile: m.anchor,
	}
}
