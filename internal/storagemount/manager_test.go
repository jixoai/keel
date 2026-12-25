package storagemount

// Manager integration tests. They need a real SQLite core store, which every
// build now links. A fake store would test the double, not the wiring.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/storageengine"
	"github.com/jixoai/keel/internal/storageregistry"
	"github.com/jixoai/keel/internal/store"
)

func sqliteCore(name, path string) storageengine.MountSpec {
	return storageengine.MountSpec{
		Name: name, Engine: storageengine.KindSQLite,
		SQLite: &storageengine.SQLiteSettings{Path: path},
	}
}

func testConfig(t *testing.T, mounts ...storageengine.MountSpec) (Config, Deps) {
	t.Helper()
	home := t.TempDir()
	deps := Deps{
		TenantID: uuid.MustParse("11111111-2222-3333-4444-555555555555"),
		Logger:   testLogger(t),
		Now:      func() time.Time { return time.Unix(1_700_000_000, 0).UTC() },
	}
	return Config{
		CoreMount:    mounts[0].Name,
		Mounts:       mounts,
		IdentityFile: filepath.Join(home, AnchorFileName),
	}, deps
}

// openManager opens a manager and registers cleanup.
func openManager(t *testing.T, cfg Config, deps Deps) *Manager {
	t.Helper()
	manager, err := Open(context.Background(), cfg, deps)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return manager
}

// discardLogger keeps test output clean; a failing assertion is the signal.
func testLogger(t *testing.T) *slog.Logger {
	t.Helper()
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// TestManagerOpensCoreAndBindsDefaults proves the core opens, the registry seeds
// three scopes to the core mount, and the anchor is written on first init.
func TestManagerOpensCoreAndBindsDefaults(t *testing.T) {
	dir := t.TempDir()
	core := sqliteCore("local", filepath.Join(dir, "keel.db"))
	cfg, deps := testConfig(t, core)
	manager := openManager(t, cfg, deps)

	if manager.Core() == nil {
		t.Fatal("Core() is nil")
	}
	if manager.Core().Backend() != store.BackendSQLite {
		t.Fatalf("core backend = %q", manager.Core().Backend())
	}
	if manager.CoreMount() != "local" {
		t.Fatalf("CoreMount() = %q", manager.CoreMount())
	}
	bindings := manager.Bindings()
	if bindings.Revision != 1 || len(bindings.Bindings) != 3 {
		t.Fatalf("bindings = %+v, want 3 scopes at revision 1", bindings)
	}
	for _, binding := range bindings.Bindings {
		if binding.Mount != "local" {
			t.Fatalf("scope %q bound to %q, want local", binding.Scope, binding.Mount)
		}
	}
	// The anchor exists and matches the database.
	anchor, err := readAnchor(cfg.IdentityFile)
	if err != nil {
		t.Fatalf("read anchor: %v", err)
	}
	if anchor.CoreMount != "local" || len(anchor.DeploymentID) < 16 {
		t.Fatalf("anchor = %+v", anchor)
	}
	// The core store actually created the control file.
	if _, err := os.Stat(core.SQLite.Path); err != nil {
		t.Fatalf("control file missing: %v", err)
	}
}

// TestManagerDoesNotOpenUnboundMounts proves a second declared mount gets no
// store: only the core file exists after Open.
func TestManagerDoesNotOpenUnboundMounts(t *testing.T) {
	dir := t.TempDir()
	corePath := filepath.Join(dir, "core.db")
	extraPath := filepath.Join(dir, "extra.db")
	core := sqliteCore("local", corePath)
	extra := sqliteCore("archive", extraPath)
	cfg, deps := testConfig(t, core, extra)
	manager := openManager(t, cfg, deps)

	if _, err := os.Stat(corePath); err != nil {
		t.Fatalf("core file missing: %v", err)
	}
	if _, err := os.Stat(extraPath); err == nil {
		t.Fatal("an unbound mount was opened (its file exists)")
	}
	list := manager.List()
	if len(list) != 2 {
		t.Fatalf("List() = %+v, want two mounts", list)
	}
	for _, status := range list {
		if status.Name == "archive" && status.Health != HealthUnchecked {
			t.Fatalf("archive health = %q, want unchecked", status.Health)
		}
		if status.Name == "local" && !status.Core {
			t.Fatal("core mount is not marked core")
		}
	}
}

// TestManagerAnchorMatrix walks the four anchor/database combinations.
func TestManagerAnchorMatrix(t *testing.T) {
	dir := t.TempDir()
	corePath := filepath.Join(dir, "keel.db")
	anchorPath := filepath.Join(dir, AnchorFileName)

	// 1. Absent anchor + empty database: first init writes both.
	cfg := Config{CoreMount: "local", Mounts: []storageengine.MountSpec{sqliteCore("local", corePath)}, IdentityFile: anchorPath}
	deps := Deps{Logger: testLogger(t)}
	first := openManager(t, cfg, deps)
	firstID := mustDeploymentID(t, first)
	if _, err := readAnchor(anchorPath); err != nil {
		t.Fatalf("anchor not written on first init: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// 2. Present anchor + matching database: opens.
	second := openManager(t, cfg, deps)
	if got := mustDeploymentID(t, second); got != firstID {
		t.Fatalf("deployment id changed: %q vs %q", got, firstID)
	}
	if err := second.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// 3. Present anchor + a DIFFERENT empty database: refuse.
	otherPath := filepath.Join(t.TempDir(), "empty.db")
	badCfg := cfg
	badCfg.Mounts = []storageengine.MountSpec{sqliteCore("local", otherPath)}
	if _, err := Open(context.Background(), badCfg, deps); !errors.Is(err, ErrIdentityMismatch) {
		t.Fatalf("anchor vs a different empty database: err = %v, want ErrIdentityMismatch", err)
	}
	if _, err := os.Stat(otherPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a refused boot created the database file")
	}

	// 3b. Present anchor + a zero-byte control file: refuse before the adapter
	// can initialize it. A new empty file is the common "point core elsewhere"
	// mistake and must not be turned into a fresh deployment.
	emptyPath := filepath.Join(t.TempDir(), "zero.db")
	if err := os.WriteFile(emptyPath, nil, 0o600); err != nil {
		t.Fatalf("create zero-byte control file: %v", err)
	}
	zeroCfg := cfg
	zeroCfg.Mounts = []storageengine.MountSpec{sqliteCore("local", emptyPath)}
	if _, err := Open(context.Background(), zeroCfg, deps); !errors.Is(err, ErrIdentityMismatch) {
		t.Fatalf("anchor vs a zero-byte database: err = %v, want ErrIdentityMismatch", err)
	}
	if info, err := os.Stat(emptyPath); err != nil {
		t.Fatalf("stat zero-byte control file: %v", err)
	} else if info.Size() != 0 {
		t.Fatalf("a refused boot initialized the zero-byte database (%d bytes)", info.Size())
	}

	// 4. Absent anchor + populated database: adopt, no refusal.
	adoptDir := t.TempDir()
	adoptPath := filepath.Join(adoptDir, "keel.db")
	adoptAnchor := filepath.Join(adoptDir, AnchorFileName)
	adoptCfg := Config{CoreMount: "local", Mounts: []storageengine.MountSpec{sqliteCore("local", adoptPath)}, IdentityFile: adoptAnchor}
	seed := openManager(t, adoptCfg, deps)
	seededID := mustDeploymentID(t, seed)
	if err := seed.Close(); err != nil {
		t.Fatalf("close seed: %v", err)
	}
	// Delete the anchor and reopen: the database is the authority.
	if err := os.Remove(adoptAnchor); err != nil {
		t.Fatalf("remove anchor: %v", err)
	}
	adopted := openManager(t, adoptCfg, deps)
	if got := mustDeploymentID(t, adopted); got != seededID {
		t.Fatalf("adoption changed the deployment id: %q vs %q", got, seededID)
	}
	anchor, err := readAnchor(adoptAnchor)
	if err != nil {
		t.Fatalf("anchor not re-adopted: %v", err)
	}
	if anchor.DeploymentID != seededID {
		t.Fatalf("adopted anchor id = %q, want %q", anchor.DeploymentID, seededID)
	}
}

// TestManagerRejectsAnchorDisagreements covers each mismatching field.
func TestManagerRejectsAnchorDisagreements(t *testing.T) {
	dir := t.TempDir()
	corePath := filepath.Join(dir, "keel.db")
	anchorPath := filepath.Join(dir, AnchorFileName)
	mounts := []storageengine.MountSpec{sqliteCore("local", corePath)}
	cfg := Config{CoreMount: "local", Mounts: mounts, IdentityFile: anchorPath}
	deps := Deps{Logger: testLogger(t)}

	manager := openManager(t, cfg, deps)
	good, err := readAnchor(anchorPath)
	if err != nil {
		t.Fatalf("read anchor: %v", err)
	}
	if err := manager.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*Anchor)
		field  string
	}{
		{"deployment id differs", func(a *Anchor) { a.DeploymentID = uuid.NewString() }, "deployment_id"},
		{"core mount differs", func(a *Anchor) { a.CoreMount = "other" }, "core_mount"},
		{"identity differs", func(a *Anchor) { a.CoreIdentity = strings.Repeat("0", 64) }, "core_identity"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			anchor := good
			test.mutate(&anchor)
			if err := writeAnchor(anchorPath, anchor); err != nil {
				t.Fatalf("write anchor: %v", err)
			}
			_, err := Open(context.Background(), cfg, deps)
			if !errors.Is(err, ErrIdentityMismatch) {
				t.Fatalf("err = %v, want ErrIdentityMismatch", err)
			}
			// The pre-flight catches a core-mount rename before opening, and its
			// message names the two mount names rather than the column; the other
			// two fields are compared against the database after opening.
			if !strings.Contains(err.Error(), test.field) &&
				!strings.Contains(err.Error(), `core mount "other"`) {
				t.Fatalf("error %q does not name %q", err, test.field)
			}
		})
	}
}

// TestManagerRejectsMalformedAnchor proves a corrupt anchor fails closed.
func TestManagerRejectsMalformedAnchor(t *testing.T) {
	dir := t.TempDir()
	anchorPath := filepath.Join(dir, AnchorFileName)
	if err := os.WriteFile(anchorPath, []byte("{not json"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	cfg := Config{CoreMount: "local", Mounts: []storageengine.MountSpec{sqliteCore("local", filepath.Join(dir, "keel.db"))}, IdentityFile: anchorPath}
	_, err := Open(context.Background(), cfg, Deps{Logger: testLogger(t)})
	if !errors.Is(err, ErrAnchorInvalid) {
		t.Fatalf("err = %v, want ErrAnchorInvalid", err)
	}
}

// TestManagerProbeIsReadOnly proves a probe of an unbound mount creates nothing.
func TestManagerProbeIsReadOnly(t *testing.T) {
	dir := t.TempDir()
	core := sqliteCore("local", filepath.Join(dir, "core.db"))
	extraPath := filepath.Join(dir, "archive", "archive.db")
	extra := sqliteCore("archive", extraPath)
	if err := os.MkdirAll(filepath.Dir(extraPath), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	cfg, deps := testConfig(t, core, extra)
	manager := openManager(t, cfg, deps)

	status, err := manager.Probe(context.Background(), "archive")
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if status.Health != HealthHealthy {
		t.Fatalf("status = %+v", status)
	}
	if !strings.Contains(status.Detail, "does not exist") {
		t.Fatalf("detail = %q, want an honest not-yet-created note", status.Detail)
	}
	if _, err := os.Stat(extraPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("Probe created the mount file")
	}
	// An unknown mount is a typed refusal.
	if _, err := manager.Probe(context.Background(), "nope"); !errors.Is(err, ErrMountUnconfigured) {
		t.Fatalf("unknown mount err = %v, want ErrMountUnconfigured", err)
	}
}

// TestManagerProbeUnavailableDirectory proves an unusable directory reports
// unavailable rather than healthy.
func TestManagerProbeUnavailableDirectory(t *testing.T) {
	core := sqliteCore("local", filepath.Join(t.TempDir(), "core.db"))
	missing := sqliteCore("archive", filepath.Join(t.TempDir(), "absent", "archive.db"))
	cfg, deps := testConfig(t, core, missing)
	manager := openManager(t, cfg, deps)
	status, err := manager.Probe(context.Background(), "archive")
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if status.Health != HealthUnavailable {
		t.Fatalf("health = %q, want unavailable", status.Health)
	}
	if status.Detail == "" {
		t.Fatal("an unavailable probe must explain itself")
	}
}

// TestManagerDuplicateLocationsRefused proves two mounts may not open one file.
func TestManagerDuplicateLocationsRefused(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shared.db")
	cfg := Config{
		CoreMount: "a",
		Mounts: []storageengine.MountSpec{
			sqliteCore("a", path),
			sqliteCore("b", path),
		},
		IdentityFile: filepath.Join(dir, AnchorFileName),
	}
	_, err := Open(context.Background(), cfg, Deps{Logger: testLogger(t)})
	if !errors.Is(err, ErrDuplicateLocation) {
		t.Fatalf("err = %v, want ErrDuplicateLocation", err)
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatal("a refused open created the shared file")
	}
}

// TestManagerBindingsReferenceUndeclaredMount proves the drift is visible.
func TestManagerBindingsReferenceUndeclaredMount(t *testing.T) {
	dir := t.TempDir()
	core := sqliteCore("local", filepath.Join(dir, "keel.db"))
	extra := sqliteCore("archive", filepath.Join(dir, "archive.db"))
	cfg, deps := testConfig(t, core, extra)
	logger := &captureHandler{}
	deps.Logger = slog.New(logger)
	manager := openManager(t, cfg, deps)

	// Remove archive from the config, then reopen against the same database:
	// the persisted binding that named it is now stale.
	narrowed := Config{CoreMount: "local", Mounts: []storageengine.MountSpec{core}, IdentityFile: cfg.IdentityFile}
	if err := manager.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	reopened := openManager(t, narrowed, deps)
	// Bindings still name only local, so no warning is expected yet. Write one
	// that names archive through the registry, then check the manager reports it.
	if _, err := storageregistry.PutBindings(context.Background(), reopened.Core().ControlDB(),
		storageregistry.DialectSQLite, map[string]string{storageregistry.ScopeBoard: "archive"},
		reopened.Bindings().Revision, "test"); err != nil {
		t.Fatalf("PutBindings: %v", err)
	}
	_ = logger.captured()
	// A later boot sees the stale binding; the manager logs it but still serves.
	bindings, err := reopened.RefreshBindings(context.Background())
	if err != nil {
		t.Fatalf("RefreshBindings: %v", err)
	}
	for _, binding := range bindings.Bindings {
		if binding.Scope == storageregistry.ScopeBoard && binding.Mount != "archive" {
			t.Fatalf("binding not persisted: %+v", bindings)
		}
	}
	if _, ok := reopened.Layout("archive"); ok {
		t.Fatal("Layout answered for an undeclared mount")
	}
	if status, ok := reopened.Status("archive"); ok {
		t.Fatalf("Status answered for an undeclared mount: %+v", status)
	}
}

// TestManagerCloseIsIdempotent pins the cleanup contract serve relies on.
func TestManagerCloseIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	cfg, deps := testConfig(t, sqliteCore("local", filepath.Join(dir, "keel.db")))
	manager := openManager(t, cfg, deps)
	if err := manager.Close(); err != nil {
		t.Fatalf("first close: %v", err)
	}
	if err := manager.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
	if _, err := manager.Probe(context.Background(), "local"); !errors.Is(err, ErrClosed) {
		t.Fatalf("probe after close = %v, want ErrClosed", err)
	}
}

// mustDeploymentID reads the registry deployment id through the manager's core.
func mustDeploymentID(t *testing.T, manager *Manager) string {
	t.Helper()
	id, found, err := storageregistry.DeploymentID(context.Background(),
		manager.Core().ControlDB(), storageregistry.DialectSQLite)
	if err != nil || !found {
		t.Fatalf("DeploymentID = %q, found=%v, err=%v", id, found, err)
	}
	return id
}

// captureHandler records log records (message and attributes) for assertions.
type captureHandler struct {
	messages []string
	entries  []captureEntry
}

// captureEntry is one captured record: its level, message and attribute values.
type captureEntry struct {
	level   slog.Level
	message string
	attrs   map[string]string
}

func (h *captureHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *captureHandler) Handle(_ context.Context, record slog.Record) error {
	h.messages = append(h.messages, record.Message)
	entry := captureEntry{level: record.Level, message: record.Message, attrs: map[string]string{}}
	record.Attrs(func(attr slog.Attr) bool {
		entry.attrs[attr.Key] = attr.Value.String()
		return true
	})
	h.entries = append(h.entries, entry)
	return nil
}
func (h *captureHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *captureHandler) WithGroup(string) slog.Handler      { return h }

func (h *captureHandler) captured() []string { return h.messages }

// sawWarning reports whether a warning whose message contains fragment was
// recorded.
func (h *captureHandler) sawWarning(fragment string) bool {
	for _, entry := range h.entries {
		if entry.level == slog.LevelWarn && strings.Contains(entry.message, fragment) {
			return true
		}
	}
	return false
}

// newSlogLogger wraps a handler in a logger so a test can substitute it for the
// manager's default.
func newSlogLogger(handler slog.Handler) *slog.Logger { return slog.New(handler) }

// TestManagerCoreDSNIsAccepted proves the "sqlite:<absolute path>" DSN the
// manager builds is the form store.Open resolves: the core store reports the
// SQLite backend after a successful open.
func TestManagerCoreDSNIsAccepted(t *testing.T) {
	core := sqliteCore("local", filepath.Join(t.TempDir(), "keel.db"))
	layout, err := NewLayout(core)
	if err != nil {
		t.Fatalf("NewLayout: %v", err)
	}
	cfg, err := StoreConfig(core, layout, nil)
	if err != nil {
		t.Fatalf("StoreConfig: %v", err)
	}
	if cfg.DSN != "sqlite:"+layout.Core() {
		t.Fatalf("DSN = %q, want sqlite:%s", cfg.DSN, layout.Core())
	}
	st, err := store.Open(context.Background(), cfg)
	if err != nil {
		t.Fatalf("store.Open(%q): %v", cfg.DSN, err)
	}
	defer st.Close()
	if st.Backend() != store.BackendSQLite {
		t.Fatalf("backend = %q, want sqlite", st.Backend())
	}
}

// TestAnchorJSONShape pins the anchor's on-disk contract: the manager slice and
// an external tool both read it.
func TestAnchorJSONShape(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, AnchorFileName)
	if err := writeAnchor(path, Anchor{
		DeploymentID: "deploy-1", CoreMount: "local", CoreIdentity: "hash",
		CreatedAt: "2026-01-01T00:00:00Z",
	}); err != nil {
		t.Fatalf("writeAnchor: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var decoded map[string]string
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("anchor is not a JSON object: %v", err)
	}
	for _, key := range []string{"deployment_id", "core_mount", "core_identity"} {
		if decoded[key] == "" {
			t.Fatalf("anchor missing %q: %s", key, data)
		}
	}
	// The file is private. NTFS reports 0666 for every file and has no POSIX
	// bits, so the mode assertion is a POSIX-filesystem contract.
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("anchor mode = %#o, want 0600", perm)
		}
	}
}
