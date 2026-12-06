package deploymentconfig

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pelletier/go-toml/v2"

	"github.com/jixoai/keel/internal/storageengine"
)

// Option configures LoadGlobal/LoadProject.
type Option func(*loadOptions)

type loadOptions struct {
	globalPath string
	global     *Global
	lookupEnv  func(string) (string, bool)
}

// WithGlobalPath selects the global config file for LoadProject. An empty
// path is ignored.
func WithGlobalPath(path string) Option {
	return func(options *loadOptions) {
		if strings.TrimSpace(path) != "" {
			options.globalPath = path
		}
	}
}

// WithGlobal reuses an already loaded global layer.
func WithGlobal(global *Global) Option {
	return func(options *loadOptions) {
		if global != nil {
			options.global = global
		}
	}
}

// WithEnv injects the environment secret lookup. It defaults to
// os.LookupEnv.
func WithEnv(lookup func(string) (string, bool)) Option {
	return func(options *loadOptions) {
		if lookup != nil {
			options.lookupEnv = lookup
		}
	}
}

func resolvedOptions(opts []Option) loadOptions {
	options := loadOptions{lookupEnv: os.LookupEnv}
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}
	return options
}

// DefaultGlobalPath resolves the global config path the way the CLI does:
// KEEL_HOME wins, then ~/.keel/config.toml. It returns "" when no home
// directory can be resolved.
func DefaultGlobalPath() string {
	if home := strings.TrimSpace(os.Getenv("KEEL_HOME")); home != "" {
		return filepath.Join(home, "config.toml")
	}
	dir, err := os.UserHomeDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, ".keel", "config.toml")
}

// LoadGlobal reads and validates the global layer. A missing file is an
// empty optional layer (Exists=false); an unreadable or invalid file fails.
func LoadGlobal(path string, opts ...Option) (*Global, error) {
	options := resolvedOptions(opts)
	if strings.TrimSpace(path) == "" {
		path = options.globalPath
	}
	if strings.TrimSpace(path) == "" {
		path = DefaultGlobalPath()
	}
	if strings.TrimSpace(path) == "" {
		return nil, &Error{Msg: "cannot resolve the global config path; pass --config"}
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, &Error{File: path, Msg: "resolve global config path: " + err.Error(), Err: err}
	}
	layer, exists, err := readLayer(LayerGlobal, abs)
	if err != nil {
		return nil, err
	}
	layers := []layerFile{layer}
	evidence := evidenceFor(layers)
	merged := cloneFileConfig(layer.cfg)
	config, err := effectiveConfig(merged, evidence)
	if err != nil {
		return nil, err
	}
	if err := resolveConfigPaths(&config, evidence); err != nil {
		return nil, err
	}
	// Cross-field validation runs on the merged project document in
	// LoadProject: the global layer alone may legitimately provide only one
	// half of an inherited pair (for example storage.dsn_env), so it is
	// checked per-file here and as part of the project merge there.
	return &Global{
		Path:     abs,
		Exists:   exists,
		Config:   config,
		Evidence: evidence,
		layer:    layer,
	}, nil
}

// LoadProject loads the effective project document: global < keel.toml <
// keel.local.toml. A project without keel.toml inherits the global layer; no
// file is created. Secrets referenced by *_env keys are resolved through the
// injected environment and fail closed when missing.
func LoadProject(root string, opts ...Option) (*Project, error) {
	options := resolvedOptions(opts)
	root = strings.TrimSpace(root)
	if root == "" {
		return nil, &Error{Msg: "project root is required"}
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, &Error{File: root, Msg: "resolve project root: " + err.Error(), Err: err}
	}
	info, err := os.Stat(absRoot)
	if err != nil {
		return nil, &Error{File: absRoot, Msg: "project root: " + err.Error(), Err: err}
	}
	if !info.IsDir() {
		return nil, &Error{File: absRoot, Msg: "project root is not a directory"}
	}

	global := options.global
	if global == nil {
		globalPath := options.globalPath
		if strings.TrimSpace(globalPath) == "" {
			globalPath = DefaultGlobalPath()
		}
		global, err = LoadGlobal(globalPath, WithEnv(options.lookupEnv))
		if err != nil {
			return nil, err
		}
	}
	globalLayer := global.layer
	if globalLayer.path == "" {
		return nil, &Error{Msg: "WithGlobal requires a Global loaded by LoadGlobal"}
	}

	projectLayer, _, err := readLayer(LayerProject, filepath.Join(absRoot, ProjectFileName))
	if err != nil {
		return nil, err
	}
	localLayer, _, err := readLayer(LayerLocal, filepath.Join(absRoot, LocalFileName))
	if err != nil {
		return nil, err
	}

	layers := []layerFile{globalLayer, projectLayer, localLayer}
	evidence := evidenceFor(layers)
	merged := cloneFileConfig(globalLayer.cfg)
	mergeFileConfig(&merged, projectLayer.cfg)
	mergeFileConfig(&merged, localLayer.cfg)

	config, err := effectiveConfig(merged, evidence)
	if err != nil {
		return nil, err
	}
	if err := resolveConfigPaths(&config, evidence); err != nil {
		return nil, err
	}
	if err := validateConfig(config, evidence); err != nil {
		return nil, err
	}
	secrets, err := resolveSecrets(config, evidence, options.lookupEnv)
	if err != nil {
		return nil, err
	}
	home := absRoot
	if len(config.Project.Roots) > 0 {
		home = config.Project.Roots[0]
	}
	return &Project{
		Root:     absRoot,
		Home:     home,
		Config:   config,
		Evidence: evidence,
		Secrets:  secrets,
	}, nil
}

// --- layer files ----------------------------------------------------------

type layerFile struct {
	layer Layer
	path  string
	dir   string
	raw   map[string]any
	cfg   fileConfig
}

type fileConfig struct {
	Version  *int                 `toml:"version"`
	Daemon   *daemonLayer         `toml:"daemon"`
	Projects *[]projectEntryLayer `toml:"projects"`
	Project  *projectLayer        `toml:"project"`
	Server   *serverLayer         `toml:"server"`
	Assembly *assemblyLayer       `toml:"assembly"`
	Storage  *storageLayer        `toml:"storage"`
	Modules  *modulesLayer        `toml:"modules"`
	MCP      *mcpLayer            `toml:"mcp"`
	Plugins  *[]pluginLayer       `toml:"plugins"`
}

type daemonLayer struct {
	LogDir  *string `toml:"log_dir"`
	Restart *string `toml:"restart"`
}

type projectEntryLayer struct {
	Root    *string `toml:"root"`
	Isolate *bool   `toml:"isolate"`
}

type projectLayer struct {
	Name               *string   `toml:"name"`
	Roots              *[]string `toml:"roots"`
	Product            *string   `toml:"product"`
	ProductRoot        *string   `toml:"product_root"`
	DataBackend        *string   `toml:"data_backend"`
	DataRoot           *string   `toml:"data_root"`
	DataRemoteURL      *string   `toml:"data_remote_url"`
	DataRemoteTokenEnv *string   `toml:"data_remote_token_env"`
}

type serverLayer struct {
	Addr     *string `toml:"addr"`
	Auth     *string `toml:"auth"`
	Insecure *bool   `toml:"insecure"`
	Tenant   *string `toml:"tenant"`
}

type assemblyLayer struct {
	File *string `toml:"file"`
}

type storageLayer struct {
	CoreMount *string `toml:"core_mount"`
	// Mounts is the [[storage.mounts]] table array. It replaces wholesale, so a
	// local overlay that declares it replaces every inherited mount.
	Mounts *[]mountLayer `toml:"mounts"`

	// Deprecated single-backend keys. They are decoded so the loader can name
	// them in a typed error with a new example instead of a generic unknown
	// field; they are never translated. Slice 5 removes the fields entirely.
	Backend                     *string `toml:"backend"`
	Profile                     *string `toml:"profile"`
	DSNEnv                      *string `toml:"dsn_env"`
	SQLiteControl               *string `toml:"sqlite_control"`
	SQLiteTenants               *string `toml:"sqlite_tenants"`
	SQLiteBusyTimeout           *string `toml:"sqlite_busy_timeout"`
	SQLiteWALLimit              *string `toml:"wal_limit"`
	SQLiteFailClosedOnSyncError *bool   `toml:"sqlite_fail_closed_on_sync_error"`
	DisableRLS                  *bool   `toml:"disable_rls"`
}

// mountLayer is one [[storage.mounts]] entry. Every engine setting lives here
// as a pointer so an explicitly empty value is distinguishable from "not
// declared"; the engine validator then decides which keys a mount may carry.
type mountLayer struct {
	Name                  *string            `toml:"name"`
	Engine                *string            `toml:"engine"`
	Path                  *string            `toml:"path"`
	Tenants               *string            `toml:"tenants"`
	DSNEnv                *string            `toml:"dsn_env"`
	Schema                *string            `toml:"schema"`
	Profile               *string            `toml:"profile"`
	BusyTimeout           *string            `toml:"busy_timeout"`
	WALLimit              *string            `toml:"wal_limit"`
	Synchronous           *string            `toml:"synchronous"`
	FailClosedOnSyncError *bool              `toml:"fail_closed_on_sync_error"`
	MaxConns              *int               `toml:"max_conns"`
	DisableRLS            *bool              `toml:"disable_rls"`
	Namespaces            *map[string]string `toml:"namespaces"`
}

// mountSettings returns the raw mount documents of a layer. A nil pointer means
// the layer declares no mounts at all.
func (s *storageLayer) mountSettings() []mountLayer {
	if s == nil || s.Mounts == nil {
		return nil
	}
	return *s.Mounts
}

type modulesLayer struct {
	Identity   *bool            `toml:"identity"`
	Placement  *bool            `toml:"placement"`
	Board      *boardLayer      `toml:"board"`
	Superagent *superagentLayer `toml:"superagent"`
}

type boardLayer struct {
	Enabled           *bool     `toml:"enabled"`
	Backend           *string   `toml:"backend"`
	Profile           *string   `toml:"profile"`
	DSNEnv            *string   `toml:"dsn_env"`
	SQLitePath        *string   `toml:"sqlite_path"`
	SQLiteBusyTimeout *string   `toml:"sqlite_busy_timeout"`
	Schema            *string   `toml:"schema"`
	FileHosts         *[]string `toml:"file_hosts"`
	ProviderHosts     *[]string `toml:"provider_hosts"`
	MaxFileBytes      *int64    `toml:"max_file_bytes"`
	MaxFiles          *int      `toml:"max_files"`
	MaxLinks          *int      `toml:"max_links"`
	MaxWebhookBytes   *int64    `toml:"max_webhook_bytes"`
	FileTimeout       *string   `toml:"file_timeout"`
	ChannelScan       *string   `toml:"channel_scan"`
}

type superagentLayer struct {
	Enabled             *bool     `toml:"enabled"`
	Source              *string   `toml:"source"`
	Repo                *string   `toml:"repo"`
	TokenEnv            *string   `toml:"token_env"`
	InitialCursor       *string   `toml:"initial_cursor"`
	OrchestratorBot     *string   `toml:"orchestrator_bot"`
	WorkerBot           *string   `toml:"worker_bot"`
	AllowedActors       *[]string `toml:"allowed_actors"`
	Interval            *string   `toml:"interval"`
	Slots               *int      `toml:"slots"`
	HumanSlots          *int      `toml:"human_slots"`
	OrchestratorSession *string   `toml:"orchestrator_session"`
	SQLitePath          *string   `toml:"sqlite_path"`
	Schema              *string   `toml:"schema"`
}

type mcpLayer struct {
	Config  *string `toml:"config"`
	Project *string `toml:"project"`
}

type pluginLayer struct {
	ID            *string            `toml:"id"`
	Runtime       *string            `toml:"runtime"`
	Enabled       *bool              `toml:"enabled"`
	Version       *string            `toml:"version"`
	Executable    *string            `toml:"executable"`
	Capabilities  *[]string          `toml:"capabilities"`
	Args          *[]string          `toml:"args"`
	Env           *map[string]string `toml:"env"`
	DataNamespace *string            `toml:"data_namespace"`
}

func readLayer(layer Layer, path string) (layerFile, bool, error) {
	file := layerFile{layer: layer, path: path, dir: filepath.Dir(path)}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return file, false, nil
	}
	if err != nil {
		return file, false, &Error{File: path, Msg: "read: " + err.Error(), Err: err}
	}
	cfg, raw, err := decodeLayer(layer, path, data)
	if err != nil {
		return file, false, err
	}
	file.cfg = cfg
	file.raw = raw
	return file, true, nil
}

func decodeLayer(layer Layer, path string, data []byte) (fileConfig, map[string]any, error) {
	var raw map[string]any
	if err := toml.Unmarshal(data, &raw); err != nil {
		return fileConfig{}, nil, wrapTOMLError(path, err)
	}
	var cfg fileConfig
	decoder := toml.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil {
		return fileConfig{}, nil, wrapTOMLError(path, err)
	}
	// The global and project files declare the schema version. A local
	// overlay may omit it and inherit the project/global version; if present
	// it must still match.
	if cfg.Version == nil {
		if layer != LayerLocal {
			return fileConfig{}, nil, &Error{
				File: path,
				Key:  "version",
				Msg:  fmt.Sprintf("version = %d is required", FormatVersion),
			}
		}
	} else if *cfg.Version != FormatVersion {
		return fileConfig{}, nil, &Error{
			File: path,
			Key:  "version",
			Msg:  fmt.Sprintf("unsupported version %d (want %d)", *cfg.Version, FormatVersion),
		}
	}
	if err := validateLayer(layer, path, &cfg); err != nil {
		return fileConfig{}, nil, err
	}
	return cfg, raw, nil
}

func wrapTOMLError(path string, err error) error {
	var decodeErr *toml.DecodeError
	if errors.As(err, &decodeErr) {
		row, column := decodeErr.Position()
		return &Error{
			File: path,
			Key:  strings.Join([]string(decodeErr.Key()), "."),
			Msg:  fmt.Sprintf("%s (line %d, column %d)", decodeErr.Error(), row, column),
			Err:  err,
		}
	}
	var missing *toml.StrictMissingError
	if errors.As(err, &missing) {
		parts := make([]string, 0, len(missing.Errors))
		key := ""
		for index := range missing.Errors {
			item := &missing.Errors[index]
			if key == "" {
				key = strings.Join([]string(item.Key()), ".")
			}
			row, column := item.Position()
			parts = append(parts, fmt.Sprintf("%s (line %d, column %d)", item.Error(), row, column))
		}
		if len(parts) == 0 {
			parts = append(parts, missing.Error())
		}
		return &Error{File: path, Key: key, Msg: strings.Join(parts, "; "), Err: err}
	}
	// Never echo source context: it can contain secret literals. The decoder's
	// plain Error() carries the message only.
	return &Error{File: path, Msg: err.Error(), Err: err}
}

// validateLayer enforces per-file rules: closed enums, duration syntax and
// structurally complete array entries. Cross-field rules run on the merged
// document.
func validateLayer(layer Layer, path string, cfg *fileConfig) error {
	fail := func(key, format string, args ...any) error {
		return &Error{File: path, Key: key, Msg: fmt.Sprintf(format, args...)}
	}
	if layer != LayerGlobal && cfg.Daemon != nil {
		return fail("daemon", "daemon settings belong in the global config, not %s", path)
	}
	if cfg.Daemon != nil && cfg.Daemon.Restart != nil {
		policy := RestartPolicy(*cfg.Daemon.Restart)
		if !validRestartPolicy(policy) {
			return fail("daemon.restart", "restart %q is not one of %s", *cfg.Daemon.Restart,
				quotedSet(RestartNever, RestartOnFailure, RestartAlways))
		}
	}
	if cfg.Server != nil && cfg.Server.Auth != nil {
		mode := AuthMode(*cfg.Server.Auth)
		if !validAuthMode(mode) {
			return fail("server.auth", "auth %q is not one of %s", *cfg.Server.Auth,
				quotedSet(AuthRequired, AuthLocalOnly, AuthOff))
		}
	}
	if cfg.Storage != nil {
		if err := rejectLegacyStorageKeys(fail, cfg.Storage); err != nil {
			return err
		}
		for index, mount := range cfg.Storage.mountSettings() {
			key := fmt.Sprintf("storage.mounts[%d]", index)
			if err := validateMountLayer(fail, key, mount); err != nil {
				return err
			}
		}
	}
	if cfg.Modules != nil && cfg.Modules.Board != nil {
		board := cfg.Modules.Board
		if err := validateBackendAndProfile(fail, "modules.board", board.Backend, board.Profile); err != nil {
			return err
		}
		if err := validateDurationString(fail, "modules.board.sqlite_busy_timeout", board.SQLiteBusyTimeout); err != nil {
			return err
		}
		if err := validateDurationString(fail, "modules.board.file_timeout", board.FileTimeout); err != nil {
			return err
		}
		if err := validateDurationString(fail, "modules.board.channel_scan", board.ChannelScan); err != nil {
			return err
		}
		for key, value := range map[string]*int64{
			"modules.board.max_file_bytes":    board.MaxFileBytes,
			"modules.board.max_webhook_bytes": board.MaxWebhookBytes,
		} {
			if value != nil && *value < 0 {
				return fail(key, "%s must not be negative", key)
			}
		}
		for key, value := range map[string]*int{
			"modules.board.max_files": board.MaxFiles,
			"modules.board.max_links": board.MaxLinks,
		} {
			if value != nil && *value < 0 {
				return fail(key, "%s must not be negative", key)
			}
		}
	}
	if cfg.Modules != nil && cfg.Modules.Superagent != nil {
		agent := cfg.Modules.Superagent
		if agent.Source != nil && !validSuperagentSource(strings.ToLower(strings.TrimSpace(*agent.Source))) {
			return fail("modules.superagent.source", "source %q is not one of %q, %q", *agent.Source, "github", "fixture")
		}
		if err := validateDurationString(fail, "modules.superagent.interval", agent.Interval); err != nil {
			return err
		}
		if agent.Slots != nil && *agent.Slots < 0 {
			return fail("modules.superagent.slots", "slots must not be negative")
		}
		if agent.HumanSlots != nil && *agent.HumanSlots < 0 {
			return fail("modules.superagent.human_slots", "human_slots must not be negative")
		}
	}
	if cfg.Plugins != nil {
		for index, plugin := range *cfg.Plugins {
			key := fmt.Sprintf("plugins[%d]", index)
			if plugin.ID == nil || strings.TrimSpace(*plugin.ID) == "" {
				return fail(key+".id", "a plugin entry must name an id")
			}
			if plugin.Runtime != nil {
				runtime := PluginRuntime(*plugin.Runtime)
				if !validPluginRuntime(runtime) {
					return fail(key+".runtime", "runtime %q is not one of %s", *plugin.Runtime,
						quotedSet(PluginInProc, PluginProcess))
				}
			}
		}
	}
	if cfg.Projects != nil {
		for index, project := range *cfg.Projects {
			key := fmt.Sprintf("projects[%d]", index)
			if project.Root == nil || strings.TrimSpace(*project.Root) == "" {
				return fail(key+".root", "a project entry must name a root")
			}
		}
	}
	return nil
}

// legacyStorageExample is the copy-paste snippet a deprecated-key error shows.
// It is deliberately minimal: one local SQLite mount and the core_mount
// pointer, which is everything a single-database deployment needs.
const legacyStorageExample = `[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/keel.db"

[storage]
core_mount = "local"`

// legacyStorageKey describes one removed single-backend key.
type legacyStorageKey struct {
	key  string
	set  func(*storageLayer) bool
	note string
}

// legacyStorageKeys lists every removed [storage] key with the reason it is
// gone. A key is rejected by name so the message names the exact file and key
// instead of reporting an unknown-field decode error or silently translating it.
func legacyStorageKeys() []legacyStorageKey {
	return []legacyStorageKey{
		{"storage.backend", func(s *storageLayer) bool { return s.Backend != nil },
			"storage is selected per mount now; backend no longer exists"},
		{"storage.profile", func(s *storageLayer) bool { return s.Profile != nil },
			"profile is a per-mount setting (storage.mounts[].profile)"},
		{"storage.dsn_env", func(s *storageLayer) bool { return s.DSNEnv != nil },
			"dsn_env is a per-mount setting (storage.mounts[].dsn_env)"},
		{"storage.sqlite_control", func(s *storageLayer) bool { return s.SQLiteControl != nil },
			"the SQLite control database is a per-mount path (storage.mounts[].path)"},
		{"storage.sqlite_tenants", func(s *storageLayer) bool { return s.SQLiteTenants != nil },
			"the tenant directory is a per-mount setting (storage.mounts[].tenants)"},
		{"storage.sqlite_busy_timeout", func(s *storageLayer) bool { return s.SQLiteBusyTimeout != nil },
			"the writer wait is a per-mount setting (storage.mounts[].busy_timeout)"},
		{"storage.wal_limit", func(s *storageLayer) bool { return s.SQLiteWALLimit != nil },
			"the WAL limit is a per-mount setting (storage.mounts[].wal_limit)"},
		{"storage.sqlite_fail_closed_on_sync_error", func(s *storageLayer) bool { return s.SQLiteFailClosedOnSyncError != nil },
			"fail-closed is a per-mount setting (storage.mounts[].fail_closed_on_sync_error)"},
		{"storage.disable_rls", func(s *storageLayer) bool { return s.DisableRLS != nil },
			"disable_rls is a per-mount setting (storage.mounts[].disable_rls)"},
	}
}

// rejectLegacyStorageKeys fails on any removed top-level storage key. There is
// no translation and no fallback: the operator rewrites the document.
func rejectLegacyStorageKeys(fail func(string, string, ...any) error, storage *storageLayer) error {
	for _, legacy := range legacyStorageKeys() {
		if !legacy.set(storage) {
			continue
		}
		return fail(legacy.key,
			"%s was removed; %s. Replace the [storage] table with a mount list:\n%s",
			legacy.key, legacy.note, legacyStorageExample)
	}
	return nil
}

// validateMountLayer checks the shape of one mount entry before any effective
// document is built: the name and engine are required strings, durations and
// byte sizes parse, and numeric settings are non-negative. Engine-specific
// cross-key rules are left to storageengine.ValidateMounts so there is exactly
// one authority for them.
func validateMountLayer(fail func(string, string, ...any) error, key string, mount mountLayer) error {
	if mount.Name == nil || strings.TrimSpace(*mount.Name) == "" {
		return fail(key+".name", "a mount entry must name a mount")
	}
	if mount.Engine == nil || strings.TrimSpace(*mount.Engine) == "" {
		return fail(key+".engine", "a mount entry must name an engine (%s); the engine is never inferred from a path or DSN",
			quotedSet(storageengine.KindSQLite, storageengine.KindPostgres))
	}
	if err := validateDurationString(fail, key+".busy_timeout", mount.BusyTimeout); err != nil {
		return err
	}
	if err := validateByteSizeString(fail, key+".wal_limit", mount.WALLimit); err != nil {
		return err
	}
	if mount.MaxConns != nil && *mount.MaxConns < 0 {
		return fail(key+".max_conns", "max_conns must not be negative")
	}
	return nil
}

// validateBackendAndProfile validates the legacy board backend/profile fields.
// The board still owns its own single-backend storage in this slice; only the
// core [storage] table moved to mounts.
func validateBackendAndProfile(fail func(string, string, ...any) error, prefix string, backend, profile *string) error {
	if backend != nil {
		if !validStorageBackend(StorageBackend(*backend)) {
			return fail(prefix+".backend", "backend %q is not one of %s", *backend,
				quotedSet(StoragePostgres, StorageSQLite))
		}
	}
	if profile != nil {
		if !validStorageProfile(StorageProfile(*profile)) {
			return fail(prefix+".profile", "profile %q is not one of %s", *profile,
				quotedSet(ProfileSingle, ProfileCluster))
		}
	}
	return nil
}

func validateDurationString(fail func(string, string, ...any) error, key string, raw *string) error {
	if raw == nil {
		return nil
	}
	value := strings.TrimSpace(*raw)
	if value == "" {
		// An explicit empty value clears an inherited duration.
		return nil
	}
	duration, err := time.ParseDuration(value)
	if err != nil {
		return fail(key, "duration %q is invalid", *raw)
	}
	if duration < 0 {
		return fail(key, "duration must not be negative")
	}
	return nil
}

// validateByteSizeString validates a byte-size setting such as "64MiB", "0" or
// "67108864". An empty value clears an inherited setting.
func validateByteSizeString(fail func(string, string, ...any) error, key string, raw *string) error {
	if raw == nil {
		return nil
	}
	if strings.TrimSpace(*raw) == "" {
		return nil
	}
	if _, err := parseByteSize(*raw); err != nil {
		return fail(key, "%v", err)
	}
	return nil
}

// parseByteSize parses a plain byte count or a binary/decimal size suffix:
// B, KB/KiB, MB/MiB, GB/GiB. KB/MB/GB are decimal (1000); KiB/MiB/GiB are
// binary (1024). Negative values are rejected.
func parseByteSize(raw string) (int64, error) {
	value := strings.ToUpper(strings.TrimSpace(raw))
	if value == "" {
		return 0, fmt.Errorf("byte size is empty")
	}
	suffixes := []struct {
		suffix     string
		multiplier int64
	}{
		{"GIB", 1 << 30},
		{"MIB", 1 << 20},
		{"KIB", 1 << 10},
		{"GB", 1000 * 1000 * 1000},
		{"MB", 1000 * 1000},
		{"KB", 1000},
		{"B", 1},
	}
	multiplier := int64(1)
	for _, entry := range suffixes {
		if strings.HasSuffix(value, entry.suffix) {
			multiplier = entry.multiplier
			value = strings.TrimSpace(strings.TrimSuffix(value, entry.suffix))
			break
		}
	}
	if value == "" {
		return 0, fmt.Errorf("byte size %q has no number", raw)
	}
	number, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("byte size %q is invalid", raw)
	}
	if number < 0 {
		return 0, fmt.Errorf("byte size %q must not be negative", raw)
	}
	if number > (1<<63-1)/multiplier {
		return 0, fmt.Errorf("byte size %q overflows int64", raw)
	}
	return number * multiplier, nil
}

// --- merge ----------------------------------------------------------------

func cloneFileConfig(in fileConfig) fileConfig {
	out := in
	if in.Projects != nil {
		projects := make([]projectEntryLayer, len(*in.Projects))
		for i, entry := range *in.Projects {
			projects[i] = entry
		}
		out.Projects = &projects
	}
	if in.Plugins != nil {
		plugins := make([]pluginLayer, len(*in.Plugins))
		for i, entry := range *in.Plugins {
			plugins[i] = entry
		}
		out.Plugins = &plugins
	}
	if in.Daemon != nil {
		daemon := *in.Daemon
		out.Daemon = &daemon
	}
	if in.Project != nil {
		project := *in.Project
		if in.Project.Roots != nil {
			roots := append([]string(nil), (*in.Project.Roots)...)
			project.Roots = &roots
		}
		out.Project = &project
	}
	if in.Server != nil {
		server := *in.Server
		out.Server = &server
	}
	if in.Assembly != nil {
		assembly := *in.Assembly
		out.Assembly = &assembly
	}
	if in.Storage != nil {
		storage := *in.Storage
		if in.Storage.Mounts != nil {
			// The mount array is shared by pointer between layers and the
			// merged document; a copy keeps an overlay from mutating an
			// inherited layer's entries.
			mounts := make([]mountLayer, len(*in.Storage.Mounts))
			for i, mount := range *in.Storage.Mounts {
				if mount.Namespaces != nil {
					namespaces := make(map[string]string, len(*mount.Namespaces))
					for key, value := range *mount.Namespaces {
						namespaces[key] = value
					}
					mount.Namespaces = &namespaces
				}
				mounts[i] = mount
			}
			storage.Mounts = &mounts
		}
		out.Storage = &storage
	}
	if in.Modules != nil {
		modules := *in.Modules
		if in.Modules.Board != nil {
			board := *in.Modules.Board
			if in.Modules.Board.FileHosts != nil {
				hosts := append([]string(nil), (*in.Modules.Board.FileHosts)...)
				board.FileHosts = &hosts
			}
			if in.Modules.Board.ProviderHosts != nil {
				hosts := append([]string(nil), (*in.Modules.Board.ProviderHosts)...)
				board.ProviderHosts = &hosts
			}
			modules.Board = &board
		}
		if in.Modules.Superagent != nil {
			superagent := *in.Modules.Superagent
			if in.Modules.Superagent.AllowedActors != nil {
				actors := append([]string(nil), (*in.Modules.Superagent.AllowedActors)...)
				superagent.AllowedActors = &actors
			}
			modules.Superagent = &superagent
		}
		out.Modules = &modules
	}
	if in.MCP != nil {
		mcp := *in.MCP
		out.MCP = &mcp
	}
	return out
}

// mergeFileConfig merges src over dst. Tables deep-merge, scalars override
// and arrays replace wholesale.
func mergeFileConfig(dst *fileConfig, src fileConfig) {
	if src.Version != nil {
		dst.Version = src.Version
	}
	if src.Daemon != nil {
		if dst.Daemon == nil {
			dst.Daemon = &daemonLayer{}
		}
		if src.Daemon.LogDir != nil {
			dst.Daemon.LogDir = src.Daemon.LogDir
		}
		if src.Daemon.Restart != nil {
			dst.Daemon.Restart = src.Daemon.Restart
		}
	}
	if src.Projects != nil {
		dst.Projects = src.Projects
	}
	if src.Project != nil {
		if dst.Project == nil {
			dst.Project = &projectLayer{}
		}
		if src.Project.Name != nil {
			dst.Project.Name = src.Project.Name
		}
		if src.Project.Roots != nil {
			dst.Project.Roots = src.Project.Roots
		}
		if src.Project.Product != nil {
			dst.Project.Product = src.Project.Product
		}
		if src.Project.ProductRoot != nil {
			dst.Project.ProductRoot = src.Project.ProductRoot
		}
		if src.Project.DataBackend != nil {
			dst.Project.DataBackend = src.Project.DataBackend
		}
		if src.Project.DataRoot != nil {
			dst.Project.DataRoot = src.Project.DataRoot
		}
		if src.Project.DataRemoteURL != nil {
			dst.Project.DataRemoteURL = src.Project.DataRemoteURL
		}
		if src.Project.DataRemoteTokenEnv != nil {
			dst.Project.DataRemoteTokenEnv = src.Project.DataRemoteTokenEnv
		}
	}
	if src.Server != nil {
		if dst.Server == nil {
			dst.Server = &serverLayer{}
		}
		if src.Server.Addr != nil {
			dst.Server.Addr = src.Server.Addr
		}
		if src.Server.Auth != nil {
			dst.Server.Auth = src.Server.Auth
		}
		if src.Server.Insecure != nil {
			dst.Server.Insecure = src.Server.Insecure
		}
		if src.Server.Tenant != nil {
			dst.Server.Tenant = src.Server.Tenant
		}
	}
	if src.Assembly != nil {
		if dst.Assembly == nil {
			dst.Assembly = &assemblyLayer{}
		}
		if src.Assembly.File != nil {
			dst.Assembly.File = src.Assembly.File
		}
	}
	if src.Storage != nil {
		if dst.Storage == nil {
			dst.Storage = &storageLayer{}
		}
		if src.Storage.CoreMount != nil {
			dst.Storage.CoreMount = src.Storage.CoreMount
		}
		// Arrays replace wholesale: no append, no keyed merge by mount name.
		if src.Storage.Mounts != nil {
			dst.Storage.Mounts = src.Storage.Mounts
		}
		if src.Storage.Backend != nil {
			dst.Storage.Backend = src.Storage.Backend
		}
		if src.Storage.Profile != nil {
			dst.Storage.Profile = src.Storage.Profile
		}
		if src.Storage.DSNEnv != nil {
			dst.Storage.DSNEnv = src.Storage.DSNEnv
		}
		if src.Storage.SQLiteControl != nil {
			dst.Storage.SQLiteControl = src.Storage.SQLiteControl
		}
		if src.Storage.SQLiteTenants != nil {
			dst.Storage.SQLiteTenants = src.Storage.SQLiteTenants
		}
		if src.Storage.SQLiteBusyTimeout != nil {
			dst.Storage.SQLiteBusyTimeout = src.Storage.SQLiteBusyTimeout
		}
		if src.Storage.SQLiteWALLimit != nil {
			dst.Storage.SQLiteWALLimit = src.Storage.SQLiteWALLimit
		}
		if src.Storage.SQLiteFailClosedOnSyncError != nil {
			dst.Storage.SQLiteFailClosedOnSyncError = src.Storage.SQLiteFailClosedOnSyncError
		}
		if src.Storage.DisableRLS != nil {
			dst.Storage.DisableRLS = src.Storage.DisableRLS
		}
	}
	if src.Modules != nil {
		if dst.Modules == nil {
			dst.Modules = &modulesLayer{}
		}
		if src.Modules.Identity != nil {
			dst.Modules.Identity = src.Modules.Identity
		}
		if src.Modules.Placement != nil {
			dst.Modules.Placement = src.Modules.Placement
		}
		if src.Modules.Board != nil {
			if dst.Modules.Board == nil {
				dst.Modules.Board = &boardLayer{}
			}
			mergeBoardLayer(dst.Modules.Board, src.Modules.Board)
		}
		if src.Modules.Superagent != nil {
			if dst.Modules.Superagent == nil {
				dst.Modules.Superagent = &superagentLayer{}
			}
			mergeSuperagentLayer(dst.Modules.Superagent, src.Modules.Superagent)
		}
	}
	if src.MCP != nil {
		if dst.MCP == nil {
			dst.MCP = &mcpLayer{}
		}
		if src.MCP.Config != nil {
			dst.MCP.Config = src.MCP.Config
		}
		if src.MCP.Project != nil {
			dst.MCP.Project = src.MCP.Project
		}
	}
	if src.Plugins != nil {
		dst.Plugins = src.Plugins
	}
}

func mergeBoardLayer(dst, src *boardLayer) {
	if src.Enabled != nil {
		dst.Enabled = src.Enabled
	}
	if src.Backend != nil {
		dst.Backend = src.Backend
	}
	if src.Profile != nil {
		dst.Profile = src.Profile
	}
	if src.DSNEnv != nil {
		dst.DSNEnv = src.DSNEnv
	}
	if src.SQLitePath != nil {
		dst.SQLitePath = src.SQLitePath
	}
	if src.SQLiteBusyTimeout != nil {
		dst.SQLiteBusyTimeout = src.SQLiteBusyTimeout
	}
	if src.Schema != nil {
		dst.Schema = src.Schema
	}
	if src.FileHosts != nil {
		dst.FileHosts = src.FileHosts
	}
	if src.ProviderHosts != nil {
		dst.ProviderHosts = src.ProviderHosts
	}
	if src.MaxFileBytes != nil {
		dst.MaxFileBytes = src.MaxFileBytes
	}
	if src.MaxFiles != nil {
		dst.MaxFiles = src.MaxFiles
	}
	if src.MaxLinks != nil {
		dst.MaxLinks = src.MaxLinks
	}
	if src.MaxWebhookBytes != nil {
		dst.MaxWebhookBytes = src.MaxWebhookBytes
	}
	if src.FileTimeout != nil {
		dst.FileTimeout = src.FileTimeout
	}
	if src.ChannelScan != nil {
		dst.ChannelScan = src.ChannelScan
	}
}

func mergeSuperagentLayer(dst, src *superagentLayer) {
	if src.Enabled != nil {
		dst.Enabled = src.Enabled
	}
	if src.Source != nil {
		dst.Source = src.Source
	}
	if src.Repo != nil {
		dst.Repo = src.Repo
	}
	if src.TokenEnv != nil {
		dst.TokenEnv = src.TokenEnv
	}
	if src.InitialCursor != nil {
		dst.InitialCursor = src.InitialCursor
	}
	if src.OrchestratorBot != nil {
		dst.OrchestratorBot = src.OrchestratorBot
	}
	if src.WorkerBot != nil {
		dst.WorkerBot = src.WorkerBot
	}
	if src.AllowedActors != nil {
		dst.AllowedActors = src.AllowedActors
	}
	if src.Interval != nil {
		dst.Interval = src.Interval
	}
	if src.Slots != nil {
		dst.Slots = src.Slots
	}
	if src.HumanSlots != nil {
		dst.HumanSlots = src.HumanSlots
	}
	if src.OrchestratorSession != nil {
		dst.OrchestratorSession = src.OrchestratorSession
	}
	if src.SQLitePath != nil {
		dst.SQLitePath = src.SQLitePath
	}
	if src.Schema != nil {
		dst.Schema = src.Schema
	}
}

// --- evidence -------------------------------------------------------------

func evidenceFor(layers []layerFile) Evidence {
	evidence := Evidence{}
	for _, layer := range layers {
		keys := map[string]bool{}
		flattenKeys("", layer.raw, keys)
		for key := range keys {
			evidence[key] = Source{Layer: layer.layer, File: layer.path, Dir: layer.dir}
		}
	}
	return evidence
}

func flattenKeys(prefix string, value any, out map[string]bool) {
	if value == nil {
		return
	}
	if table, ok := value.(map[string]any); ok {
		for key, child := range table {
			next := key
			if prefix != "" {
				next = prefix + "." + key
			}
			flattenKeys(next, child, out)
		}
		return
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Slice, reflect.Array:
		if prefix != "" {
			out[prefix] = true
		}
	case reflect.Map:
		// Another map representation (defensive): recurse over string keys.
		iter := rv.MapRange()
		for iter.Next() {
			key, ok := iter.Key().Interface().(string)
			if !ok {
				continue
			}
			next := key
			if prefix != "" {
				next = prefix + "." + key
			}
			flattenKeys(next, iter.Value().Interface(), out)
		}
	default:
		if prefix != "" {
			out[prefix] = true
		}
	}
}

// --- effective document ---------------------------------------------------

func effectiveConfig(file fileConfig, evidence Evidence) (Config, error) {
	config := defaultConfig()
	if file.Version != nil {
		config.Version = *file.Version
	}
	if file.Daemon != nil {
		if file.Daemon.LogDir != nil {
			config.Daemon.LogDir = *file.Daemon.LogDir
		}
		if file.Daemon.Restart != nil {
			config.Daemon.Restart = RestartPolicy(*file.Daemon.Restart)
		}
	}
	if file.Projects != nil {
		config.Projects = make([]ProjectEntry, 0, len(*file.Projects))
		for _, entry := range *file.Projects {
			project := ProjectEntry{}
			if entry.Root != nil {
				project.Root = *entry.Root
			}
			if entry.Isolate != nil {
				project.Isolate = *entry.Isolate
			}
			config.Projects = append(config.Projects, project)
		}
	}
	if file.Project != nil {
		if file.Project.Name != nil {
			config.Project.Name = *file.Project.Name
		}
		if file.Project.Roots != nil {
			config.Project.Roots = append([]string(nil), (*file.Project.Roots)...)
		}
		if file.Project.Product != nil {
			config.Project.Product = *file.Project.Product
		}
		if file.Project.ProductRoot != nil {
			config.Project.ProductRoot = *file.Project.ProductRoot
		}
		if file.Project.DataBackend != nil {
			config.Project.DataBackend = *file.Project.DataBackend
		}
		if file.Project.DataRoot != nil {
			config.Project.DataRoot = *file.Project.DataRoot
		}
		if file.Project.DataRemoteURL != nil {
			config.Project.DataRemoteURL = *file.Project.DataRemoteURL
		}
		if file.Project.DataRemoteTokenEnv != nil {
			config.Project.DataRemoteTokenEnv = *file.Project.DataRemoteTokenEnv
		}
	}
	if file.Server != nil {
		if file.Server.Addr != nil {
			config.Server.Addr = *file.Server.Addr
		}
		if file.Server.Auth != nil {
			config.Server.Auth = AuthMode(*file.Server.Auth)
		}
		if file.Server.Insecure != nil {
			config.Server.Insecure = *file.Server.Insecure
		}
		if file.Server.Tenant != nil {
			config.Server.Tenant = *file.Server.Tenant
		}
	}
	if file.Assembly != nil && file.Assembly.File != nil {
		config.Assembly.File = *file.Assembly.File
	}
	if file.Storage != nil {
		config.Storage.CoreMount = strings.TrimSpace(stringValue(file.Storage.CoreMount))
		mounts, err := mountsFromLayer(evidence, file.Storage.mountSettings())
		if err != nil {
			return Config{}, err
		}
		config.Storage.Mounts = mounts
	}
	if file.Modules != nil {
		if file.Modules.Identity != nil {
			config.Modules.Identity = *file.Modules.Identity
		}
		if file.Modules.Placement != nil {
			config.Modules.Placement = *file.Modules.Placement
		}
		if file.Modules.Board != nil {
			board := file.Modules.Board
			if board.Enabled != nil {
				config.Modules.Board.Enabled = *board.Enabled
			}
			if board.Backend != nil {
				config.Modules.Board.Backend = StorageBackend(*board.Backend)
			}
			if board.Profile != nil {
				config.Modules.Board.Profile = StorageProfile(*board.Profile)
			}
			if board.DSNEnv != nil {
				config.Modules.Board.DSNEnv = *board.DSNEnv
			}
			if board.SQLitePath != nil {
				config.Modules.Board.SQLitePath = *board.SQLitePath
			}
			if board.Schema != nil {
				config.Modules.Board.Schema = *board.Schema
			}
			if board.FileHosts != nil {
				config.Modules.Board.FileHosts = append([]string(nil), (*board.FileHosts)...)
			}
			if board.ProviderHosts != nil {
				config.Modules.Board.ProviderHosts = append([]string(nil), (*board.ProviderHosts)...)
			}
			if board.MaxFileBytes != nil {
				config.Modules.Board.MaxFileBytes = *board.MaxFileBytes
			}
			if board.MaxFiles != nil {
				config.Modules.Board.MaxFiles = *board.MaxFiles
			}
			if board.MaxLinks != nil {
				config.Modules.Board.MaxLinks = *board.MaxLinks
			}
			if board.MaxWebhookBytes != nil {
				config.Modules.Board.MaxWebhookBytes = *board.MaxWebhookBytes
			}
			var err error
			config.Modules.Board.SQLiteBusyTimeout, err = durationFromEvidence(evidence,
				"modules.board.sqlite_busy_timeout", board.SQLiteBusyTimeout)
			if err != nil {
				return Config{}, err
			}
			config.Modules.Board.FileTimeout, err = durationFromEvidence(evidence,
				"modules.board.file_timeout", board.FileTimeout)
			if err != nil {
				return Config{}, err
			}
		}
		if file.Modules.Superagent != nil {
			agent := file.Modules.Superagent
			if agent.Enabled != nil {
				config.Modules.Superagent.Enabled = *agent.Enabled
			}
			if agent.Source != nil {
				config.Modules.Superagent.Source = strings.ToLower(strings.TrimSpace(*agent.Source))
			}
			if agent.Repo != nil {
				config.Modules.Superagent.Repo = *agent.Repo
			}
			if agent.TokenEnv != nil {
				config.Modules.Superagent.TokenEnv = *agent.TokenEnv
			}
			if agent.InitialCursor != nil {
				config.Modules.Superagent.InitialCursor = *agent.InitialCursor
			}
			if agent.OrchestratorBot != nil {
				config.Modules.Superagent.OrchestratorBot = *agent.OrchestratorBot
			}
			if agent.WorkerBot != nil {
				config.Modules.Superagent.WorkerBot = *agent.WorkerBot
			}
			if agent.AllowedActors != nil {
				config.Modules.Superagent.AllowedActors = append([]string(nil), (*agent.AllowedActors)...)
			}
			if agent.Slots != nil {
				config.Modules.Superagent.Slots = *agent.Slots
			}
			if agent.HumanSlots != nil {
				config.Modules.Superagent.HumanSlots = *agent.HumanSlots
			}
			if agent.OrchestratorSession != nil {
				config.Modules.Superagent.OrchestratorSession = *agent.OrchestratorSession
			}
			if agent.SQLitePath != nil {
				config.Modules.Superagent.SQLitePath = *agent.SQLitePath
			}
			if agent.Schema != nil {
				config.Modules.Superagent.Schema = *agent.Schema
			}
			var err error
			config.Modules.Superagent.Interval, err = durationFromEvidence(evidence,
				"modules.superagent.interval", agent.Interval)
			if err != nil {
				return Config{}, err
			}
			if config.Modules.Superagent.Enabled {
				if agent.Interval == nil {
					config.Modules.Superagent.Interval = 30 * time.Second
				}
				if agent.Slots == nil {
					config.Modules.Superagent.Slots = 2
				}
				if agent.HumanSlots == nil {
					config.Modules.Superagent.HumanSlots = 1
				}
			}
		}
	}
	if file.MCP != nil {
		if file.MCP.Config != nil {
			config.MCP.Config = *file.MCP.Config
		}
		if file.MCP.Project != nil {
			config.MCP.Project = *file.MCP.Project
		}
	}
	if file.Plugins != nil {
		config.Plugins = make([]PluginConfig, 0, len(*file.Plugins))
		for _, entry := range *file.Plugins {
			plugin := PluginConfig{Enabled: true}
			if entry.ID != nil {
				plugin.ID = *entry.ID
			}
			if entry.Runtime != nil {
				plugin.Runtime = PluginRuntime(*entry.Runtime)
			}
			if entry.Enabled != nil {
				plugin.Enabled = *entry.Enabled
			}
			if entry.Version != nil {
				plugin.Version = *entry.Version
			}
			if entry.Executable != nil {
				plugin.Executable = *entry.Executable
			}
			if entry.Capabilities != nil {
				plugin.Capabilities = append([]string(nil), (*entry.Capabilities)...)
			}
			if entry.Args != nil {
				plugin.Args = append([]string(nil), (*entry.Args)...)
			}
			if entry.Env != nil {
				plugin.Env = make(map[string]string, len(*entry.Env))
				for key, value := range *entry.Env {
					plugin.Env[key] = value
				}
			}
			if entry.DataNamespace != nil {
				plugin.DataNamespace = *entry.DataNamespace
			}
			config.Plugins = append(config.Plugins, plugin)
		}
	}
	// Normalize free-form strings once, after merge.
	config.Project.Name = strings.TrimSpace(config.Project.Name)
	config.Server.Addr = strings.TrimSpace(config.Server.Addr)
	config.Server.Tenant = strings.TrimSpace(config.Server.Tenant)
	for index := range config.Modules.Board.FileHosts {
		config.Modules.Board.FileHosts[index] = strings.TrimSpace(config.Modules.Board.FileHosts[index])
	}
	for index := range config.Modules.Board.ProviderHosts {
		config.Modules.Board.ProviderHosts[index] = strings.TrimSpace(config.Modules.Board.ProviderHosts[index])
	}
	config.Modules.Superagent.Repo = strings.TrimSpace(config.Modules.Superagent.Repo)
	config.Modules.Superagent.OrchestratorBot = strings.TrimSpace(config.Modules.Superagent.OrchestratorBot)
	config.Modules.Superagent.WorkerBot = strings.TrimSpace(config.Modules.Superagent.WorkerBot)
	config.Modules.Superagent.OrchestratorSession = strings.TrimSpace(config.Modules.Superagent.OrchestratorSession)
	for index := range config.Modules.Superagent.AllowedActors {
		config.Modules.Superagent.AllowedActors[index] = strings.TrimSpace(config.Modules.Superagent.AllowedActors[index])
	}
	for index := range config.Plugins {
		config.Plugins[index].ID = strings.TrimSpace(config.Plugins[index].ID)
	}
	if config.Modules.Board.Backend == StorageSQLite && config.Modules.Board.Profile == "" {
		config.Modules.Board.Profile = ProfileSingle
	}
	return config, nil
}

func durationFromEvidence(evidence Evidence, key string, raw *string) (time.Duration, error) {
	if raw == nil {
		return 0, nil
	}
	value := strings.TrimSpace(*raw)
	if value == "" {
		return 0, nil
	}
	duration, err := time.ParseDuration(value)
	if err != nil {
		return 0, &Error{
			File: evidenceSource(evidence, key).File,
			Key:  key,
			Msg:  fmt.Sprintf("duration %q is invalid", *raw),
		}
	}
	if duration < 0 {
		return 0, &Error{
			File: evidenceSource(evidence, key).File,
			Key:  key,
			Msg:  "duration must not be negative",
		}
	}
	return duration, nil
}

// byteSizeFromEvidence parses an optional byte-size string. Nil and an empty
// string both mean "not set" (the adapter default applies).
func byteSizeFromEvidence(evidence Evidence, key string, raw *string) (*int64, error) {
	if raw == nil {
		return nil, nil
	}
	value := strings.TrimSpace(*raw)
	if value == "" {
		return nil, nil
	}
	bytes, err := parseByteSize(value)
	if err != nil {
		return nil, &Error{
			File: evidenceSource(evidence, key).File,
			Key:  key,
			Msg:  err.Error(),
		}
	}
	return &bytes, nil
}

func resolveConfigPaths(config *Config, evidence Evidence) error {
	var err error
	if config.Daemon.LogDir, err = resolveEvidencePath(evidence, "daemon.log_dir", config.Daemon.LogDir); err != nil {
		return err
	}
	for index := range config.Projects {
		if config.Projects[index].Root, err = resolveEvidencePath(evidence, "projects", config.Projects[index].Root); err != nil {
			return err
		}
	}
	for index := range config.Project.Roots {
		value := config.Project.Roots[index]
		source, declared := evidence.Source("project.roots")
		if !declared {
			return &Error{Key: "project.roots", Msg: "roots have no declaring layer"}
		}
		if strings.TrimSpace(value) == "" {
			return &PathError{
				File: source.File, Key: "project.roots", Value: value, Base: source.Dir,
				Reason: fmt.Sprintf("roots[%d] must not be empty", index), Err: ErrInvalidPath,
			}
		}
		resolved, err := resolveDeclaredPath(source, "project.roots", value)
		if err != nil {
			return err
		}
		config.Project.Roots[index] = resolved
	}
	if config.Project.ProductRoot, err = resolveEvidencePath(evidence, "project.product_root", config.Project.ProductRoot); err != nil {
		return err
	}
	if config.Project.DataRoot, err = resolveEvidencePath(evidence, "project.data_root", config.Project.DataRoot); err != nil {
		return err
	}
	if config.Assembly.File, err = resolveEvidencePath(evidence, "assembly.file", config.Assembly.File); err != nil {
		return err
	}
	if err := resolveMountPaths(config, evidence); err != nil {
		return err
	}
	if config.Modules.Board.SQLitePath, err = resolveEvidencePath(evidence, "modules.board.sqlite_path", config.Modules.Board.SQLitePath); err != nil {
		return err
	}
	if config.Modules.Superagent.SQLitePath, err = resolveEvidencePath(evidence, "modules.superagent.sqlite_path", config.Modules.Superagent.SQLitePath); err != nil {
		return err
	}
	if config.MCP.Config, err = resolveEvidencePath(evidence, "mcp.config", config.MCP.Config); err != nil {
		return err
	}
	if config.MCP.Project, err = resolveEvidencePath(evidence, "mcp.project", config.MCP.Project); err != nil {
		return err
	}
	for index := range config.Plugins {
		executable := config.Plugins[index].Executable
		if executable == "" || filepath.IsAbs(executable) {
			continue
		}
		key := fmt.Sprintf("plugins[%d].executable", index)
		source := evidenceSource(evidence, key)
		if strings.TrimSpace(source.File) == "" {
			return &Error{Key: key, Msg: fmt.Sprintf("path %q has no declaring layer", executable)}
		}
		resolved, err := resolveDeclaredPath(source, key, executable)
		if err != nil {
			return err
		}
		config.Plugins[index].Executable = resolved
	}
	return nil
}

func resolveEvidencePath(evidence Evidence, key, value string) (string, error) {
	source, declared := evidence.Source(key)
	if !declared {
		if strings.TrimSpace(value) == "" {
			return "", nil
		}
		return "", &Error{Key: key, Msg: fmt.Sprintf("path %q has no declaring layer", value)}
	}
	return resolveDeclaredPath(source, key, value)
}

// resolveDeclaredPath resolves a declared path against the directory of the
// file that declared it. Relative paths may contain ".." and point at sibling
// directories; there is no sandbox restriction. An explicit empty value clears
// an inherited optional path. Whitespace-padded or NUL-containing values are
// rejected as ambiguous.
func resolveDeclaredPath(source Source, key, value string) (string, error) {
	if value == "" {
		return "", nil
	}
	if strings.TrimSpace(value) == "" {
		return "", &PathError{
			File: source.File, Key: key, Value: value, Base: source.Dir,
			Reason: "path must not be only whitespace", Err: ErrInvalidPath,
		}
	}
	if value != strings.TrimSpace(value) {
		return "", &PathError{
			File: source.File, Key: key, Value: value, Base: source.Dir,
			Reason: "path has leading or trailing whitespace", Err: ErrInvalidPath,
		}
	}
	if strings.ContainsRune(value, 0) {
		return "", &PathError{
			File: source.File, Key: key, Value: value, Base: source.Dir,
			Reason: "path must not contain NUL", Err: ErrInvalidPath,
		}
	}
	if filepath.IsAbs(value) {
		return filepath.Clean(value), nil
	}
	if source.Dir == "" {
		return "", &PathError{
			File: source.File, Key: key, Value: value, Base: source.Dir,
			Reason: "declaring directory is unknown", Err: ErrInvalidPath,
		}
	}
	return filepath.Join(source.Dir, value), nil
}

// --- validation -----------------------------------------------------------

func hasEvidencePrefix(evidence Evidence, prefix string) bool {
	for key := range evidence {
		if key == prefix || strings.HasPrefix(key, prefix+".") {
			return true
		}
	}
	return false
}

func firstDeclared(evidence Evidence, keys ...string) string {
	for _, key := range keys {
		if _, ok := evidence[key]; ok {
			return key
		}
	}
	if len(keys) > 0 {
		return keys[0]
	}
	return ""
}

func validateConfig(config Config, evidence Evidence) error {
	fail := func(key, format string, args ...any) error {
		return &Error{File: evidenceSource(evidence, key).File, Key: key, Msg: fmt.Sprintf(format, args...)}
	}

	if !validRestartPolicy(config.Daemon.Restart) {
		return fail("daemon.restart", "restart %q is not one of %s", config.Daemon.Restart,
			quotedSet(RestartNever, RestartOnFailure, RestartAlways))
	}
	if !validAuthMode(config.Server.Auth) {
		return fail("server.auth", "auth %q is not one of %s", config.Server.Auth,
			quotedSet(AuthRequired, AuthLocalOnly, AuthOff))
	}
	if tenant := strings.TrimSpace(config.Server.Tenant); tenant != "" {
		if _, err := uuid.Parse(tenant); err != nil {
			return fail("server.tenant", "tenant %q is not a UUID", config.Server.Tenant)
		}
	}
	if addr := strings.TrimSpace(config.Server.Addr); addr != "" {
		if _, _, err := net.SplitHostPort(addr); err != nil {
			return fail("server.addr", "addr %q must be host:port", config.Server.Addr)
		}
	}
	// Once a project declares server settings, the auth policy must be
	// complete: a missing tenant or the off/insecure acknowledgement would
	// otherwise fail only after the store opened.
	if hasEvidencePrefix(evidence, "server") {
		switch config.Server.Auth {
		case AuthRequired:
			if strings.TrimSpace(config.Server.Tenant) == "" {
				return fail("server.tenant", "tenant is required for auth=required")
			}
		case AuthOff:
			if !config.Server.Insecure {
				return fail("server.insecure", "insecure = true is required for auth=off")
			}
		}
	}

	for index, project := range config.Projects {
		if strings.TrimSpace(project.Root) == "" {
			return fail(fmt.Sprintf("projects[%d].root", index), "a project entry must name a root")
		}
	}
	for index, root := range config.Project.Roots {
		if strings.TrimSpace(root) == "" {
			return fail("project.roots", "roots[%d] is empty", index)
		}
	}
	if product := strings.TrimSpace(config.Project.Product); product != "" {
		if !productPathPattern.MatchString(product) || product == "." || product == ".." {
			return fail("project.product", "product %q must be a lowercase path component", product)
		}
	} else if strings.TrimSpace(config.Project.ProductRoot) != "" {
		return fail("project.product", "product is required when product_root is set")
	}
	// Project data roots: the backend is a closed set; the remote backend needs
	// a URL and an env-only token reference, and every data-root setting needs
	// the product namespace that names it.
	backend := strings.TrimSpace(config.Project.DataBackend)
	if !ValidDataBackend(backend) {
		return fail("project.data_backend", "data_backend %q is not one of local, layerfs, remote", config.Project.DataBackend)
	}
	if backend == "" {
		backend = DataBackendLocal
	}
	dataConfigured := backend != DataBackendLocal ||
		strings.TrimSpace(config.Project.DataRoot) != "" ||
		strings.TrimSpace(config.Project.DataRemoteURL) != "" ||
		strings.TrimSpace(config.Project.DataRemoteTokenEnv) != ""
	if dataConfigured && strings.TrimSpace(config.Project.Product) == "" {
		return fail("project.product", "product is required when project data roots are configured")
	}
	if root, preferred := strings.TrimSpace(config.Project.ProductRoot), strings.TrimSpace(config.Project.DataRoot); root != "" && preferred != "" {
		if filepath.Clean(root) != filepath.Clean(preferred) {
			return fail("project.data_root", "data_root and product_root name different directories; set only one")
		}
	}
	switch backend {
	case DataBackendLocal, DataBackendLayerFS:
		if strings.TrimSpace(config.Project.DataRemoteURL) != "" {
			return fail("project.data_remote_url", "data_remote_url is only valid with data_backend = \"remote\"")
		}
		if strings.TrimSpace(config.Project.DataRemoteTokenEnv) != "" {
			return fail("project.data_remote_token_env", "data_remote_token_env is only valid with data_backend = \"remote\"")
		}
	case DataBackendRemote:
		rawURL := strings.TrimSpace(config.Project.DataRemoteURL)
		if rawURL == "" {
			return fail("project.data_remote_url", "data_remote_url is required for data_backend = \"remote\"")
		}
		parsed, err := url.Parse(rawURL)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" ||
			(parsed.Scheme != "http" && parsed.Scheme != "https") {
			return fail("project.data_remote_url", "data_remote_url %q must be an absolute http(s) URL", rawURL)
		}
		tokenEnv := strings.TrimSpace(config.Project.DataRemoteTokenEnv)
		if tokenEnv == "" {
			return fail("project.data_remote_token_env", "data_remote_token_env is required for data_backend = \"remote\"")
		}
		if !envNamePattern.MatchString(tokenEnv) {
			return fail("project.data_remote_token_env", "environment variable name is invalid (want [A-Za-z_][A-Za-z0-9_]*)")
		}
	}

	if err := validateMountConfig(config); err != nil {
		return err
	}

	if err := validateBoardConfig(config.Modules.Board, fail); err != nil {
		return err
	}
	if err := validateSuperagentConfig(config.Modules.Board, config.Modules.Superagent, fail); err != nil {
		return err
	}
	// The superagent schema override is a PostgreSQL namespace setting. It is
	// allowed only when the core mount is postgres: a SQLite core has no
	// schemas, so the key would name nothing.
	if strings.TrimSpace(config.Modules.Superagent.Schema) != "" && !coreMountIsPostgres(config) {
		return fail("modules.superagent.schema", "schema is postgres-only and requires a postgres core mount")
	}

	seenPlugins := map[string]bool{}
	for index, plugin := range config.Plugins {
		key := fmt.Sprintf("plugins[%d]", index)
		if strings.TrimSpace(plugin.ID) == "" {
			return fail(key+".id", "a plugin entry must name an id")
		}
		if plugin.Runtime != "" && !validPluginRuntime(plugin.Runtime) {
			return fail(key+".runtime", "runtime %q is not one of %s", plugin.Runtime,
				quotedSet(PluginInProc, PluginProcess))
		}
		if seenPlugins[plugin.ID] {
			return fail(key+".id", "plugin id %q appears twice", plugin.ID)
		}
		seenPlugins[plugin.ID] = true
		// An executable makes this a process plugin; runtime may be omitted.
		// An explicit inproc runtime with an executable is contradictory.
		isProcess := plugin.Executable != "" || plugin.Runtime == PluginProcess
		if isProcess {
			if plugin.Runtime == PluginInProc {
				return fail(key+".runtime",
					"runtime %q cannot carry an executable; a process plugin declares runtime %q or omits it",
					PluginInProc, PluginProcess)
			}
			if strings.TrimSpace(plugin.Executable) == "" {
				return fail(key+".executable", "a process plugin needs an executable")
			}
			if strings.TrimSpace(plugin.Version) == "" {
				return fail(key+".version", "a process plugin needs a version")
			}
			if len(plugin.Capabilities) == 0 {
				return fail(key+".capabilities", "a process plugin must declare at least one capability")
			}
		}
		if plugin.Runtime == PluginInProc && plugin.Executable != "" {
			return fail(key+".executable", "an inproc plugin must not declare an executable")
		}
		if len(plugin.Args) > 0 && plugin.Executable == "" {
			return fail(key+".args", "args are only valid for a process plugin")
		}
		for argIndex, arg := range plugin.Args {
			if strings.IndexByte(arg, 0) >= 0 {
				return fail(fmt.Sprintf("%s.args[%d]", key, argIndex), "an argument must not contain a NUL byte")
			}
		}
		for name, value := range plugin.Env {
			if strings.HasPrefix(name, "KEEL_PLUGIN_") {
				return fail(key+".env."+name,
					"the KEEL_PLUGIN_* namespace is reserved for the supervisor handshake")
			}
			if !envNamePattern.MatchString(name) {
				return fail(key+".env", "environment name %q is invalid (want [A-Za-z_][A-Za-z0-9_]*)", name)
			}
			if strings.IndexByte(value, 0) >= 0 {
				return fail(key+".env."+name, "an environment value must not contain a NUL byte")
			}
		}
		if plugin.DataNamespace != strings.TrimSpace(plugin.DataNamespace) {
			return fail(key+".data_namespace", "data_namespace has surrounding whitespace")
		}
		if strings.IndexByte(plugin.DataNamespace, 0) >= 0 {
			return fail(key+".data_namespace", "data_namespace must not contain a NUL byte")
		}
	}
	return nil
}

func validateBoardConfig(board BoardModuleConfig, fail func(string, string, ...any) error) error {
	if !board.Enabled {
		return nil
	}
	if board.DSNEnv != "" && board.SQLitePath != "" {
		return fail("modules.board.dsn_env", "the board cannot combine dsn_env with sqlite_path")
	}
	switch board.Backend {
	case "":
		return fail("modules.board.backend",
			"backend is required when the board is enabled; the board owns its storage and never inherits the core source")
	case StoragePostgres:
		if strings.TrimSpace(board.DSNEnv) == "" {
			return fail("modules.board.dsn_env", "dsn_env is required for the postgres board backend")
		}
		if strings.TrimSpace(board.Schema) == "" {
			return fail("modules.board.schema",
				"schema is required for the postgres board backend: board_tenant_* rows must live in the board's own schema, not the host catalog")
		}
		if err := ValidateSchemaName(board.Schema); err != nil {
			return fail("modules.board.schema", "%v", err)
		}
		if board.SQLitePath != "" || board.SQLiteBusyTimeout != 0 {
			return fail("modules.board.sqlite_path", "postgres board cannot be combined with sqlite_path or sqlite_busy_timeout")
		}
	case StorageSQLite:
		if board.Profile != ProfileSingle {
			return fail("modules.board.profile", "sqlite board requires profile %q (got %q)", ProfileSingle, board.Profile)
		}
		if strings.TrimSpace(board.SQLitePath) == "" {
			return fail("modules.board.sqlite_path", "sqlite_path is required for the sqlite board backend")
		}
		if strings.TrimSpace(board.Schema) != "" {
			return fail("modules.board.schema", "schema is postgres-only and is refused for the sqlite backend")
		}
	default:
		return fail("modules.board.backend", "backend %q is not one of %s", board.Backend,
			quotedSet(StoragePostgres, StorageSQLite))
	}
	for index, host := range board.FileHosts {
		if !validModuleHost(host) {
			return fail("modules.board.file_hosts",
				"file_hosts[%d] = %q is not a host name (no scheme, path, whitespace or credentials)", index, host)
		}
	}
	for index, host := range board.ProviderHosts {
		if !validModuleHost(host) {
			return fail("modules.board.provider_hosts",
				"provider_hosts[%d] = %q is not a host name (no scheme, path, whitespace or credentials)", index, host)
		}
	}
	return nil
}

// validModuleHost accepts a bare host name (optionally host:port or an IPv6
// literal). The board mount builds URLs from these entries, so a scheme, path,
// whitespace or userinfo would turn an allowlist entry into an arbitrary URL.
func validModuleHost(host string) bool {
	host = strings.TrimSpace(host)
	if host == "" {
		return false
	}
	if strings.Contains(host, "://") || strings.ContainsAny(host, " \t\r\n/\\?#@") {
		return false
	}
	return true
}

func validateSuperagentConfig(board BoardModuleConfig, agent SuperagentModuleConfig, fail func(string, string, ...any) error) error {
	if !agent.Enabled {
		return nil
	}
	if !board.Enabled {
		return fail("modules.superagent.enabled", "the super-agent requires modules.board enabled")
	}
	if !validSuperagentSource(agent.Source) {
		return fail("modules.superagent.source", "source %q is required and must be one of %q, %q", agent.Source, "github", "fixture")
	}
	if agent.Source == "github" {
		if strings.TrimSpace(agent.Repo) == "" {
			return fail("modules.superagent.repo", "repo is required for the github source")
		}
		// GitHub polling needs credentials; an unauthenticated poll is rate
		// limited to the point of being unusable, so the secret reference is a
		// required field rather than a silent anonymous mode.
		if strings.TrimSpace(agent.TokenEnv) == "" {
			return fail("modules.superagent.token_env", "token_env is required for the github source")
		}
	}
	if strings.TrimSpace(agent.Schema) != "" {
		if err := ValidateSchemaName(agent.Schema); err != nil {
			return fail("modules.superagent.schema", "%v", err)
		}
	}
	if strings.TrimSpace(agent.OrchestratorBot) == "" || strings.TrimSpace(agent.WorkerBot) == "" {
		return fail("modules.superagent.orchestrator_bot",
			"orchestrator_bot and worker_bot are required when the super-agent is enabled")
	}
	// The layered loader defaults an omitted interval to 30s. An explicit zero
	// is ambiguous (the queue would run without a pause), so it fails here
	// instead of being silently rewritten to the default.
	if agent.Interval < time.Second {
		return fail("modules.superagent.interval", "interval must be at least 1s")
	}
	if agent.Slots < 0 {
		return fail("modules.superagent.slots", "slots must not be negative")
	}
	if agent.HumanSlots < 0 {
		return fail("modules.superagent.human_slots", "human_slots must not be negative")
	}
	if session := strings.TrimSpace(agent.OrchestratorSession); session != "" {
		if _, err := uuid.Parse(session); err != nil {
			return fail("modules.superagent.orchestrator_session", "orchestrator_session %q is not a UUID", agent.OrchestratorSession)
		}
	}
	for index, actor := range agent.AllowedActors {
		if strings.TrimSpace(actor) == "" {
			return fail("modules.superagent.allowed_actors", "allowed_actors[%d] is empty", index)
		}
	}
	return nil
}

// envNamePattern is the strict grammar for secret environment references.
var envNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// schemaIdentifierPattern is the strict grammar for a PostgreSQL schema the
// project names. The board namespace interpolates it into DDL; a quote or a
// dot would escape the identifier and reach another schema.
var schemaIdentifierPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// reservedSchemaNames are PostgreSQL's built-in schemas. A board namespace in
// one of them would put board_* tables in a shared catalog namespace and let
// the adapter's DDL run before pluginstorage refuses the name.
var productPathPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)

var reservedSchemaNames = map[string]struct{}{
	"public": {}, "pg_catalog": {}, "information_schema": {}, "pg_toast": {},
}

// ValidateSchemaName applies the identifier grammar, PostgreSQL's 63-byte
// identifier bound and the reserved-schema refusal. It is shared by the board
// and superagent module keys.
func ValidateSchemaName(name string) error {
	trimmed := strings.TrimSpace(name)
	if !schemaIdentifierPattern.MatchString(trimmed) {
		return fmt.Errorf("schema %q is not a safe SQL identifier ([A-Za-z_][A-Za-z0-9_]*)", name)
	}
	if len(trimmed) > 63 {
		return fmt.Errorf("schema %q is longer than PostgreSQL's 63-byte identifier limit", name)
	}
	if _, reserved := reservedSchemaNames[strings.ToLower(trimmed)]; reserved {
		return fmt.Errorf("schema %q is a reserved PostgreSQL schema", name)
	}
	return nil
}

func resolveSecrets(config Config, evidence Evidence, lookup func(string) (string, bool)) (Secrets, error) {
	if lookup == nil {
		lookup = os.LookupEnv
	}
	type secretRef struct {
		key   string
		env   string
		value *string
	}
	secrets := Secrets{}
	if err := resolveMountSecrets(config, evidence, lookup, &secrets); err != nil {
		return Secrets{}, err
	}
	var references []secretRef
	if strings.TrimSpace(config.Project.DataBackend) == DataBackendRemote {
		references = append(references, secretRef{
			key: "project.data_remote_token_env", env: config.Project.DataRemoteTokenEnv, value: &secrets.DataRemoteToken,
		})
	}
	if config.Modules.Board.Enabled {
		references = append(references, secretRef{key: "modules.board.dsn_env", env: config.Modules.Board.DSNEnv, value: &secrets.BoardDSN})
	}
	if config.Modules.Superagent.Enabled {
		references = append(references, secretRef{key: "modules.superagent.token_env", env: config.Modules.Superagent.TokenEnv, value: &secrets.SuperagentToken})
	}
	for _, reference := range references {
		if reference.env == "" {
			continue
		}
		source := evidenceSource(evidence, reference.key)
		if !envNamePattern.MatchString(reference.env) {
			return Secrets{}, &Error{
				File: source.File,
				Key:  reference.key,
				Msg:  "environment variable name is invalid (want [A-Za-z_][A-Za-z0-9_]*)",
			}
		}
		value, ok := lookup(reference.env)
		if !ok || strings.TrimSpace(value) == "" {
			return Secrets{}, &SecretError{File: source.File, Key: reference.key, Env: reference.env}
		}
		*reference.value = value
	}
	return secrets, nil
}

// evidenceSource resolves a merged key to its declaring file. Array-entry
// errors (plugins[0].id) belong to the array's declaring file.
func evidenceSource(evidence Evidence, key string) Source {
	if source, ok := evidence[key]; ok {
		return source
	}
	if index := strings.IndexByte(key, '['); index > 0 {
		if source, ok := evidence[key[:index]]; ok {
			return source
		}
	}
	return Source{}
}
