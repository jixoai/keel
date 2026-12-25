package main

// `keel doctor --project` storage reporting. It reads the layered project
// document, maps the core mount through the same bridge serve/admin use, and
// reports the topology, the identity anchor and the persisted bindings. It
// never creates a mount, never migrates and never prints a DSN value.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/storageengine"
	"github.com/jixoai/keel/internal/storagemount"
	"github.com/jixoai/keel/internal/storageregistry"
	"github.com/jixoai/keel/internal/store"
)

// appendProjectStorageChecks appends the storage rows for a project. A load
// failure is returned as the fatal error; a runtime/connectivity problem is a
// failed check, so the rest of the doctor output still prints.
func appendProjectStorageChecks(checks []doctorCheck, root string, checkDB bool) ([]doctorCheck, error) {
	project, err := deploymentconfig.LoadProject(root)
	if err != nil {
		return checks, err
	}
	config := project.Config
	if len(config.Storage.Mounts) == 0 {
		return append(checks, doctorCheck{"storage", "fail",
			"no [[storage.mounts]] entry; declare a mount and set storage.core_mount"}), nil
	}
	selection, err := resolveCoreMount(config, project.Secrets)
	if err != nil {
		return checks, err
	}
	checks = append(checks, doctorCheck{"storage", "ok",
		fmt.Sprintf("core_mount=%s engine=%s mounts=%d",
			config.Storage.CoreMount, selection.Mount.Engine, len(config.Storage.Mounts))})

	// Every declared mount with its derived namespaces. PostgreSQL shows its
	// schema and the VARIABLE NAME holding the DSN, never the value.
	for _, mount := range config.Storage.Mounts {
		layout, err := storagemount.NewLayout(mount)
		if err != nil {
			checks = append(checks, doctorCheck{"mount " + mount.Name, "fail", err.Error()})
			continue
		}
		checks = append(checks, doctorCheck{"mount " + mount.Name, "info", mountDetail(mount, layout)})
	}

	anchorPath := storageIdentityFile(project)
	checks = append(checks, anchorCheck(anchorPath))

	if !checkDB {
		checks = append(checks, doctorCheck{"bindings", "info",
			"pass --db with --project to read the persisted binding matrix"})
		return checks, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return appendDBStorageChecks(ctx, checks, config, selection)
}

// mountDetail renders one mount's namespaces without a secret.
func mountDetail(mount storageengine.MountSpec, layout storagemount.Layout) string {
	switch mount.Engine {
	case storageengine.KindSQLite:
		return fmt.Sprintf("sqlite core=%s tenants=%s board=%s superagent=%s",
			layout.Core(), layout.Tenants(), layout.Board(), layout.Superagent())
	case storageengine.KindPostgres:
		return fmt.Sprintf("postgres schema=%s board=%s superagent=%s (dsn_env %s)",
			layout.Core(), layout.Board(), layout.Superagent(), mount.Postgres.DSNEnv)
	default:
		return "engine " + string(mount.Engine)
	}
}

// anchorCheck reports whether the identity anchor exists. A malformed file is
// reported by the manager at open time; the doctor only needs presence.
func anchorCheck(path string) doctorCheck {
	if strings.TrimSpace(path) == "" {
		return doctorCheck{"identity anchor", "warn", "no project home; cannot locate storage-identity.json"}
	}
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return doctorCheck{"identity anchor", "warn",
				"absent at " + path + " (the first serve writes it; an existing database would be adopted)"}
		}
		return doctorCheck{"identity anchor", "fail", "stat " + path + ": " + err.Error()}
	}
	return doctorCheck{"identity anchor", "ok", path}
}

// appendDBStorageChecks opens the core store and reports the registry schema
// version and the binding matrix. store.Open runs its idempotent core migration
// (as every CLI command does); the registry itself is only read.
func appendDBStorageChecks(ctx context.Context, checks []doctorCheck,
	config deploymentconfig.Config, selection coreMountSelection) ([]doctorCheck, error) {
	st, err := store.Open(ctx, selection.storeConfig(uuid.Nil, nil))
	if err != nil {
		return append(checks, doctorCheck{"storage database", "fail", err.Error()}), nil
	}
	defer st.Close()
	control := st.ControlDB()
	dialect := storageregistry.Dialect(st.Backend())
	if err := storageregistry.CheckSchema(ctx, control, dialect); err != nil {
		return append(checks, doctorCheck{"registry schema", "fail", err.Error()}), nil
	}
	version, found, err := storageregistry.GetMeta(ctx, control, dialect, storageregistry.KeyRegistrySchema)
	if err != nil {
		return append(checks, doctorCheck{"registry schema", "fail", err.Error()}), nil
	}
	if found {
		checks = append(checks, doctorCheck{"registry schema", "ok", "version " + version})
	} else {
		checks = append(checks, doctorCheck{"registry schema", "warn",
			"no registry_schema row: serve has not initialized this database"})
	}
	set, err := storageregistry.GetBindings(ctx, control, dialect)
	if err != nil {
		return append(checks, doctorCheck{"bindings", "fail", err.Error()}), nil
	}
	if len(set.Bindings) == 0 {
		return append(checks, doctorCheck{"bindings", "warn",
			"no binding rows: the first serve seeds core/board/superagent to the core mount"}), nil
	}
	declared := make(map[string]bool, len(config.Storage.Mounts))
	for _, mount := range config.Storage.Mounts {
		declared[mount.Name] = true
	}
	for _, binding := range set.Bindings {
		status := "info"
		detail := fmt.Sprintf("%s (global revision %d)", binding.Mount, set.Revision)
		if !declared[binding.Mount] {
			// A binding to a removed mount is the drift an operator fixes by
			// rebinding or restoring the mount.
			status = "fail"
			detail = "references mount " + binding.Mount + ", which the config does not declare"
		}
		checks = append(checks, doctorCheck{"binding " + binding.Scope, status, detail})
	}
	return checks, nil
}
