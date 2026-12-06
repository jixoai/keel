package main

// The bridge between the mount-based deployment document and the legacy
// single-store consumers (admin, daemon, and — in this slice — serve's initial
// store.Open path). Slice 5/6 deletes it once the PIN runtime and the old
// config keys are gone.
//
// It never re-derives storage semantics: the core mount's layout comes from
// internal/storagemount, and the store.Config comes from
// storagemount.StoreConfig, so a change to that mapping lands in one place.

import (
	"fmt"
	"os"
	"strings"

	"time"

	"github.com/google/uuid"

	"path/filepath"

	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/storageengine"
	"github.com/jixoai/keel/internal/storagemount"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/storage"
)

// coreMountSelection is the legacy view of the configured core mount: everything
// the old store.Config needed, expressed for the consumers that still take
// single-store fields.
type coreMountSelection struct {
	Mount   storageengine.MountSpec
	Layout  storagemount.Layout
	Backend store.Backend
	// DSN is a SQLite file URI ("sqlite:/abs/path") or the PostgreSQL DSN with
	// the mount schema pinned. It is empty for a postgres mount whose DSN was
	// not resolved, which is a caller-visible misconfiguration, not a silent
	// default.
	DSN             string
	SQLiteTenantDir string
	DisableRLS      bool
	BusyTimeout     time.Duration
	WALLimit        *int64
	FailClosed      *bool
	Synchronous     string
}

// storageIdentityFile resolves the library-external anchor path for a project.
//
// There is exactly one anchor per deployment, because a second one beside the
// same database would be adopted independently and the two would drift:
//
//   - a global config that IS the deployment document ($KEEL_HOME/config.toml,
//     no project/local overlay) is the local install `keel start` writes, so it
//     uses $KEEL_HOME/storage-identity.json — localConfigAnchorPath();
//   - a real project document keeps its anchor under <project home>/.keel/;
//   - an existing anchor at the project home root (a home that was previously a
//     local install) wins over a not-yet-written .keel one, so pointing a
//     project config at the same home never mint a second identity.
//
// The anchor lives outside the database on purpose, so pointing core at a fresh
// empty file is detectable.
func storageIdentityFile(project *deploymentconfig.Project) string {
	root := strings.TrimSpace(project.Root)
	home := strings.TrimSpace(project.Home)
	if home == "" {
		home = root
	}
	if home == "" {
		return ""
	}
	// The deployment document is the local install: the anchor sits directly in
	// the loader root ($KEEL_HOME), which is what localConfigAnchorPath names.
	// Project.roots cannot move it, because the deployment's own file is its
	// only declaring layer.
	if project.GlobalOnly && root != "" {
		return filepath.Join(root, storagemount.AnchorFileName)
	}
	rootAnchor := filepath.Join(home, storagemount.AnchorFileName)
	projectAnchor := filepath.Join(home, ".keel", storagemount.AnchorFileName)
	// An established root anchor is the local install's identity. Prefer it so
	// the same database never gains a second anchor; a project that already has
	// its .keel anchor keeps using it.
	if _, err := os.Stat(rootAnchor); err == nil {
		if _, projectErr := os.Stat(projectAnchor); projectErr != nil {
			return rootAnchor
		}
	}
	return projectAnchor
}

// resolveCoreMount maps the document's storage section to the core mount. It
// returns a typed error when the project declares no mounts or the core mount
// is not among them; it never invents a mount.
func resolveCoreMount(config deploymentconfig.Config, secrets deploymentconfig.Secrets) (coreMountSelection, error) {
	mounts := config.Storage.Mounts
	if len(mounts) == 0 {
		return coreMountSelection{}, fmt.Errorf("project has no [[storage.mounts]] entry: declare a mount and set storage.core_mount")
	}
	var core *storageengine.MountSpec
	for index := range mounts {
		if mounts[index].Name == config.Storage.CoreMount {
			core = &mounts[index]
			break
		}
	}
	if core == nil {
		return coreMountSelection{}, fmt.Errorf("storage.core_mount %q does not name a declared mount", config.Storage.CoreMount)
	}
	layout, err := storagemount.NewLayout(*core)
	if err != nil {
		return coreMountSelection{}, err
	}
	dsns := secrets.MountDSNs
	if dsns == nil {
		dsns = map[string]string{}
	}
	// The legacy mirror makes a resolved core DSN visible even if the caller
	// never populated MountDSNs (a hand-built Config in a test).
	if dsn, ok := secrets.DSNFor(core.Name); ok {
		dsns[core.Name] = dsn
	} else if strings.TrimSpace(secrets.DSN) != "" {
		dsns[core.Name] = secrets.DSN
	}
	storeCfg, err := storagemount.StoreConfig(*core, layout, dsns)
	if err != nil {
		return coreMountSelection{}, err
	}
	selection := coreMountSelection{
		Mount:           *core,
		Layout:          layout,
		Backend:         storeCfg.Backend,
		DSN:             storeCfg.DSN,
		SQLiteTenantDir: storeCfg.SQLiteTenantDir,
		DisableRLS:      storeCfg.DisableRLS,
		BusyTimeout:     storeCfg.SQLiteBusyTimeout,
		WALLimit:        storeCfg.SQLiteWALLimit,
		FailClosed:      storeCfg.SQLiteFailClosedOnSyncError,
		Synchronous:     storeCfg.SQLiteSynchronous,
	}
	return selection, nil
}

// storeConfig renders the legacy store.Config. Tenant and engine metrics are
// not storage topology, so the caller supplies them.
func (s coreMountSelection) storeConfig(tenant uuid.UUID, observer storage.SQLiteObserver) store.Config {
	return store.Config{
		DSN:                         s.DSN,
		Backend:                     s.Backend,
		MountName:                   s.Mount.Name,
		SQLiteTenantDir:             s.SQLiteTenantDir,
		SQLiteBusyTimeout:           s.BusyTimeout,
		SQLiteWALLimit:              s.WALLimit,
		SQLiteFailClosedOnSyncError: s.FailClosed,
		SQLiteSynchronous:           s.Synchronous,
		DisableRLS:                  s.DisableRLS,
		PluginTenant:                tenant,
		SQLiteObserver:              observer,
	}
}
