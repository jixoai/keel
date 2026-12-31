package deploymentconfig

// Mount document conversion, path resolution and cross-mount uniqueness.
// Everything here feeds storageengine.MountSpec: the engine package owns the
// per-mount rules, while this file owns what only the layered loader knows —
// which file declared an entry and what a relative path resolves against.
// SQLite (github.com/liustack/sqlite) is the only compiled engine; the removed
// postgres engine and its dsn_env/schema/profile/max_conns/disable_rls keys are
// rejected by the mount layer validation.

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/jixoai/keel/internal/storageengine"
	"github.com/jixoai/keel/internal/storagemount"
)

// ErrDuplicateMountLocation reports two mounts claiming one canonical location.
var ErrDuplicateMountLocation = errors.New("deploymentconfig: duplicate mount location")

// mountsFromLayer converts the declared [[storage.mounts]] entries into engine
// specs. Duration and byte-size strings are parsed here; the array position is
// preserved so a parse error can name storage.mounts[i].
//
// Engine-specific keys: only the SQLite settings struct exists. A removed
// postgres key (dsn_env, schema, profile, max_conns, disable_rls) is rejected
// by validateMountLayer before conversion, so no legacy field can survive.
func mountsFromLayer(evidence Evidence, layer []mountLayer) ([]storageengine.MountSpec, error) {
	if len(layer) == 0 {
		return nil, nil
	}
	mounts := make([]storageengine.MountSpec, 0, len(layer))
	for index, entry := range layer {
		key := fmt.Sprintf("storage.mounts[%d]", index)
		mount := storageengine.MountSpec{
			Name:   strings.TrimSpace(stringValue(entry.Name)),
			Engine: storageengine.Kind(strings.TrimSpace(stringValue(entry.Engine))),
		}

		// SQLite settings are populated whenever a sqlite key is declared or the
		// entry selects sqlite, so the engine validator sees the full shape and
		// can reject a non-sqlite engine with its own message.
		if hasSQLiteKeys(entry) || mount.Engine == storageengine.KindSQLite {
			busy, err := durationFromEvidence(evidence, key+".busy_timeout", entry.BusyTimeout)
			if err != nil {
				return nil, err
			}
			walLimit, err := byteSizeFromEvidence(evidence, key+".wal_limit", entry.WALLimit)
			if err != nil {
				return nil, err
			}
			mount.SQLite = &storageengine.SQLiteSettings{
				Path:                  strings.TrimSpace(stringValue(entry.Path)),
				Tenants:               optionalText(entry.Tenants),
				BusyTimeout:           busy,
				WALLimit:              walLimit,
				Synchronous:           optionalText(entry.Synchronous),
				FailClosedOnSyncError: entry.FailClosedOnSyncError,
			}
		}
		if entry.Namespaces != nil {
			mount.Namespaces = make(map[string]string, len(*entry.Namespaces))
			for name, value := range *entry.Namespaces {
				mount.Namespaces[name] = value
			}
		}
		mounts = append(mounts, mount)
	}
	return mounts, nil
}

// hasSQLiteKeys reports whether the entry declares any sqlite-only key.
func hasSQLiteKeys(entry mountLayer) bool {
	return entry.Path != nil || entry.Tenants != nil || entry.BusyTimeout != nil ||
		entry.WALLimit != nil || entry.Synchronous != nil || entry.FailClosedOnSyncError != nil
}

// resolveMountPaths resolves every observable mount path against the file that
// declared the [[storage.mounts]] array. A namespaces override is a file, so it
// is resolved like path and tenants.
func resolveMountPaths(config *Config, evidence Evidence) error {
	if len(config.Storage.Mounts) == 0 {
		return nil
	}
	source := evidenceSource(evidence, "storage.mounts")
	if strings.TrimSpace(source.File) == "" {
		return &Error{Key: "storage.mounts", Msg: "the mount list has no declaring layer"}
	}
	for index := range config.Storage.Mounts {
		mount := &config.Storage.Mounts[index]
		if mount.SQLite != nil {
			resolved, err := resolveOptionalDeclaredPath(source,
				fmt.Sprintf("storage.mounts[%d].path", index), mount.SQLite.Path)
			if err != nil {
				return err
			}
			mount.SQLite.Path = resolved
			resolved, err = resolveOptionalDeclaredPath(source,
				fmt.Sprintf("storage.mounts[%d].tenants", index), mount.SQLite.Tenants)
			if err != nil {
				return err
			}
			mount.SQLite.Tenants = resolved
		}
		if len(mount.Namespaces) == 0 {
			continue
		}
		namespaces := make(map[string]string, len(mount.Namespaces))
		keys := make([]string, 0, len(mount.Namespaces))
		for key := range mount.Namespaces {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			resolved, err := resolveOptionalDeclaredPath(source,
				fmt.Sprintf("storage.mounts[%d].namespaces.%s", index, key), mount.Namespaces[key])
			if err != nil {
				return err
			}
			namespaces[key] = resolved
		}
		mount.Namespaces = namespaces
	}
	return nil
}

// validateMountConfig is the cross-mount authority. It runs the engine set
// validation (names, engines, per-mount shapes, core presence), derives each
// mount's namespace layout (which is what catches an in-mount collision) and
// then refuses two mounts claiming one canonical location.
//
// A document with no mounts is valid: it means "storage is not configured for
// this project", which runServe reports as a typed error when it tries to open
// one.
func validateMountConfig(config Config) error {
	mounts := config.Storage.Mounts
	if len(mounts) == 0 {
		if strings.TrimSpace(config.Storage.CoreMount) != "" {
			return &Error{Key: "storage.core_mount",
				Msg: "core_mount requires at least one [[storage.mounts]] entry"}
		}
		return nil
	}
	if err := storageengine.ValidateMounts(storageengine.Builtins(), config.Storage.CoreMount, mounts); err != nil {
		// Point at the offending mount entry when the engine message names a
		// mount this document declares, so an operator edits the right array
		// position rather than only reading the mount name.
		key := "storage.mounts"
		if named := namedMountEntry(err, mounts); named != "" {
			key = named
		}
		return &Error{Key: key, Err: err, Msg: err.Error()}
	}
	for _, mount := range mounts {
		if _, err := storagemount.NewLayout(mount); err != nil {
			return &Error{
				Key: fmt.Sprintf("storage.mounts[%d]", mountIndex(mounts, mount.Name)),
				Err: err, Msg: err.Error(),
			}
		}
	}
	if err := checkCrossMountUniqueness(mounts); err != nil {
		return &Error{Key: "storage.mounts", Err: err, Msg: err.Error()}
	}
	return nil
}

// namedMountEntry returns the storage.mounts[i] key of the first declared mount
// whose name appears in the engine error message, or "" when no mount is named.
// It is a best-effort pointer into the array: the message itself stays
// authoritative.
func namedMountEntry(err error, mounts []storageengine.MountSpec) string {
	if err == nil {
		return ""
	}
	message := err.Error()
	for index, mount := range mounts {
		if mount.Name == "" {
			continue
		}
		if strings.Contains(message, fmt.Sprintf("%q", mount.Name)) {
			return fmt.Sprintf("storage.mounts[%d]", index)
		}
	}
	return ""
}

// mountIndex returns the array position of a named mount.
func mountIndex(mounts []storageengine.MountSpec, name string) int {
	for index, mount := range mounts {
		if mount.Name == name {
			return index
		}
	}
	// A name that is not in the array is already reported by ValidateMounts;
	// -1 only keeps the fallback key readable.
	return -1
}

// checkCrossMountUniqueness refuses two mounts resolving to one canonical
// location: the cleaned SQLite control path.
func checkCrossMountUniqueness(mounts []storageengine.MountSpec) error {
	seen := make(map[string]string, len(mounts))
	for _, mount := range mounts {
		key := mountLocationKey(mount)
		if previous, ok := seen[key]; ok {
			return fmt.Errorf("%w: mounts %q and %q resolve to the same location %s",
				ErrDuplicateMountLocation, previous, mount.Name, key)
		}
		seen[key] = mount.Name
	}
	return nil
}

// mountLocationKey is the canonical uniqueness key of one mount.
func mountLocationKey(mount storageengine.MountSpec) string {
	if mount.Engine == storageengine.KindSQLite && mount.SQLite != nil {
		// The layout cleans the path; Identity resolves it absolutely. For
		// config-level uniqueness the cleaned declaration is enough: the loader
		// has already resolved relative paths against their declaring file.
		path := strings.TrimSpace(mount.SQLite.Path)
		if layout, err := storagemount.NewLayout(mount); err == nil {
			path = layout.Core()
		}
		return "sqlite|" + path
	}
	// An unknown engine is refused earlier; returning a per-mount key keeps
	// this function total and cannot mask a duplicate.
	return "invalid|" + mount.Name
}

// resolveOptionalDeclaredPath resolves a maybe-empty path against the declaring
// source. An empty value stays empty (it means "derive the default").
func resolveOptionalDeclaredPath(source Source, key, value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", nil
	}
	return resolveDeclaredPath(source, key, value)
}

// stringValue dereferences an optional layer string.
func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// optionalText trims an optional layer string.
func optionalText(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

// intValue dereferences an optional layer int.
func intValue(value *int) int {
	if value == nil {
		return 0
	}
	return *value
}

// boolValue dereferences an optional layer bool.
func boolValue(value *bool) bool {
	if value == nil {
		return false
	}
	return *value
}
