// Package deploymentconfig loads Keel's layered deployment configuration:
//
//	~/.keel/config.toml        global daemon defaults + project discovery
//	<project>/keel.toml        committed project definition
//	<project>/keel.local.toml  uncommitted local overlay
//
// Precedence is global < project < local. Tables deep-merge, scalars
// override and arrays replace wholesale. Every file is decoded strictly
// (unknown fields, wrong types and closed-set enums fail); cross-field
// validation runs on the merged document before any store or listener is
// opened. Paths keep the origin of the file that declared them and resolve
// against that file's directory; relative paths may contain ".." and point at
// sibling directories.
package deploymentconfig

import (
	"fmt"
	"strings"
	"time"
)

// FormatVersion is the only supported keel.toml/config.toml schema version.
const FormatVersion = 1

// File names of the project layers. The global layer is selected by the
// caller (see DefaultGlobalPath).
const (
	ProjectFileName = "keel.toml"
	LocalFileName   = "keel.local.toml"
)

// Layer names the file a value came from.
type Layer string

const (
	LayerGlobal  Layer = "global"
	LayerProject Layer = "project"
	LayerLocal   Layer = "local"
)

// String implements fmt.Stringer.
func (l Layer) String() string { return string(l) }

// StorageBackend is the closed set of storage dialects a project may select.
type StorageBackend string

const (
	StoragePostgres StorageBackend = "postgres"
	StorageSQLite   StorageBackend = "sqlite"
)

// StorageProfile is the closed set of storage deployment profiles.
type StorageProfile string

const (
	ProfileSingle  StorageProfile = "single"
	ProfileCluster StorageProfile = "cluster"
)

// AuthMode is the closed set of serving authentication policies.
type AuthMode string

const (
	AuthRequired  AuthMode = "required"
	AuthLocalOnly AuthMode = "local-only"
	AuthOff       AuthMode = "off"
)

// RestartPolicy is the daemon's closed set of project restart policies.
type RestartPolicy string

const (
	RestartNever     RestartPolicy = "never"
	RestartOnFailure RestartPolicy = "on-failure"
	RestartAlways    RestartPolicy = "always"
)

// PluginRuntime is the closed set of plugin runtime modes.
type PluginRuntime string

const (
	PluginInProc  PluginRuntime = "inproc"
	PluginProcess PluginRuntime = "process"
)

// Config is the effective, validated deployment document. Path fields are
// absolute and resolved against the file that declared them.
type Config struct {
	Version  int
	Daemon   DaemonConfig
	Projects []ProjectEntry
	Project  ProjectConfig
	Server   ServerConfig
	Assembly AssemblyConfig
	Storage  StorageConfig
	Modules  ModulesConfig
	MCP      MCPConfig
	Plugins  []PluginConfig
}

// DaemonConfig is the [daemon] table.
type DaemonConfig struct {
	// LogDir is the directory the daemon writes per-project logs to. Empty
	// means the daemon inherits the process stdio.
	LogDir string
	// Restart is the project restart policy. The default is "on-failure".
	Restart RestartPolicy
}

// ProjectEntry is one [[projects]] entry in the global config.
type ProjectEntry struct {
	// Root is the absolute project directory. It may contain keel.toml.
	Root string
	// Isolate runs the project as a supervised child process instead of an
	// in-process runtime.
	Isolate bool
}

// ProjectConfig is the [project] table.
type ProjectConfig struct {
	// Name is an optional human name used in logs and readiness output.
	Name string
	// Roots is the project root array. The first entry is the project home.
	// The array is resolved against the file that declared it.
	Roots []string
	// Product is the product namespace that owns this project's plugin file
	// roots. It is a lowercase path component (for example "lens"); empty means
	// the project exposes no product data roots.
	Product string
	// ProductRoot overrides the default product base directory
	// (<project>/.keel/products/<product>). It is resolved against the file that
	// declared it and may point outside the project directory.
	ProductRoot string
	// DataBackend selects the project data-root backend: local (default),
	// layerfs or remote.
	DataBackend string
	// DataRoot is the preferred spelling of the product base directory. It has
	// the same path-origin semantics as ProductRoot; when both are set they must
	// resolve to the same directory.
	DataRoot string
	// DataRemoteURL is the remote project-root server (remote backend only).
	// It must be an absolute http(s) URL.
	DataRemoteURL string
	// DataRemoteTokenEnv names the environment variable holding the remote
	// bearer token. The value is resolved into Secrets and never stored in the
	// document.
	DataRemoteTokenEnv string
}

// Project data-root backends.
const (
	DataBackendLocal   = "local"
	DataBackendLayerFS = "layerfs"
	DataBackendRemote  = "remote"
)

// ValidDataBackend reports whether backend is one of the closed set.
func ValidDataBackend(backend string) bool {
	switch backend {
	case "", DataBackendLocal, DataBackendLayerFS, DataBackendRemote:
		return true
	}
	return false
}

// ServerConfig is the [server] table.
type ServerConfig struct {
	// Addr is the listener address. Empty means the caller's default.
	Addr string
	// Auth is required|local-only|off. The default is required.
	Auth AuthMode
	// Insecure acknowledges auth=off.
	Insecure bool
	// Tenant is the tenant UUID the project acts as for auth=required.
	Tenant string
}

// AssemblyConfig is the [assembly] table.
type AssemblyConfig struct {
	// File is the tenant assembly document (the config.toml vocabulary).
	File string
}

// StorageConfig is the [storage] table.
type StorageConfig struct {
	// Backend is postgres|sqlite. It must be set whenever any storage field
	// is set; an empty backend never defaults to postgres.
	Backend StorageBackend
	// Profile is single|cluster. SQLite requires the single profile (the
	// default when omitted); a SQLite cluster is rejected.
	Profile StorageProfile
	// DSNEnv names the environment variable holding the PostgreSQL DSN.
	// Secret values never appear in a config file.
	DSNEnv string
	// SQLiteControl is the SQLite control database path.
	SQLiteControl string
	// SQLiteTenants is the directory holding one SQLite file per tenant.
	SQLiteTenants string
	// SQLiteBusyTimeout bounds a SQLite writer's wait for the writer lock.
	SQLiteBusyTimeout time.Duration
	// SQLiteWALLimit bounds the WAL size that triggers a RESTART checkpoint.
	// Nil uses the adapter default (64 MiB); 0 disables the size-triggered
	// path. Only meaningful for the sqlite backend.
	SQLiteWALLimit *int64
	// SQLiteFailClosedOnSyncError latches a SQLite file after a sync/I-O
	// failure. Nil uses true. Only meaningful for the sqlite backend.
	SQLiteFailClosedOnSyncError *bool
	// DisableRLS skips the PostgreSQL row-level-security migration for
	// deployments whose cluster forbids CREATE ROLE.
	DisableRLS bool
}

// ModulesConfig is the [modules] table. Identity and placement are booleans
// directly on the table; board and superagent are sub-tables.
type ModulesConfig struct {
	Identity   bool
	Placement  bool
	Board      BoardModuleConfig
	Superagent SuperagentModuleConfig
}

// BoardModuleConfig is the [modules.board] table. Board owns its storage
// namespace: it never inherits the core storage source.
type BoardModuleConfig struct {
	Enabled           bool
	Backend           StorageBackend
	Profile           StorageProfile
	DSNEnv            string
	SQLitePath        string
	SQLiteBusyTimeout time.Duration
	Schema            string
	FileHosts         []string
	ProviderHosts     []string
	MaxFileBytes      int64
	MaxFiles          int
	MaxLinks          int
	MaxWebhookBytes   int64
	FileTimeout       time.Duration
	// ChannelScan bounds how often the channel-owner reconciler repairs a
	// missing relation. Zero uses the board default (5m); negative disables the
	// periodic scan (the startup scan still runs).
	ChannelScan time.Duration
}

// SuperagentModuleConfig is the [modules.superagent] table.
type SuperagentModuleConfig struct {
	Enabled             bool
	Source              string
	Repo                string
	TokenEnv            string
	InitialCursor       string
	OrchestratorBot     string
	WorkerBot           string
	AllowedActors       []string
	Interval            time.Duration
	Slots               int
	HumanSlots          int
	OrchestratorSession string
	// SQLitePath is the plugin namespace file for a SQLite core. Empty derives
	// the namespace beside the core SQLite control database
	// (<control dir>/superagent.db). The path is resolved against the file that
	// declared it.
	SQLitePath string
	// Schema overrides the plugin namespace's PostgreSQL schema for a
	// PostgreSQL core. Empty uses the plugin definition default
	// (keel_superagent). It is refused for a SQLite core.
	Schema string
}

// MCPConfig is the [mcp] table.
type MCPConfig struct {
	// Config is the global mcp.json path.
	Config string
	// Project is the project mcp.json path.
	Project string
}

// PluginConfig is one [[plugins]] entry. Plugins are static: adding or
// removing one requires a kernel rebuild/restart.
//
// A process plugin is declared by Version, an absolute (or config-relative,
// resolved at load) Executable and its Capabilities. Runtime may be omitted:
// an entry with an executable is a process plugin, one without is the
// compiled-in inproc plugin the historical config named. There is no PATH
// lookup and no runtime code loading; the executable must be a real file and a
// shared library is refused by the assembly.
type PluginConfig struct {
	ID      string
	Runtime PluginRuntime
	Enabled bool
	// Version is the exact plugin version the process handshake must report.
	Version string
	// Executable is the process-plugin binary. A relative value is resolved
	// against the file that declared it and frozen as an absolute path.
	Executable string
	// Capabilities are the service names the plugin exposes. The handshake
	// must report exactly this set.
	Capabilities []string
	// Args are passed to Executable verbatim.
	Args []string
	// Env is appended to the child's minimal environment. It cannot override
	// the KEEL_PLUGIN_* variables the supervisor sets.
	Env map[string]string
	// DataNamespace is the plugin's data namespace, passed to the child as
	// KEEL_PLUGIN_DATA_NAMESPACE. Empty uses the plugin ID.
	DataNamespace string
}

// Source records which layer declared a key.
type Source struct {
	Layer Layer
	File  string
	// Dir is the directory relative paths in that file resolve against.
	Dir string
}

// Evidence maps a dotted config key to the layer that declared it. It is the
// source-layer evidence for the effective document: a value inherited from
// the global file, overridden by keel.toml and again by keel.local.toml is
// reported with the local file as its source.
type Evidence map[string]Source

// Source returns the declaring layer for a dotted key.
func (e Evidence) Source(key string) (Source, bool) {
	src, ok := e[key]
	return src, ok
}

// Secrets holds values resolved from environment references. The effective
// Config never contains them.
type Secrets struct {
	// DSN is the PostgreSQL DSN referenced by storage.dsn_env.
	DSN string
	// BoardDSN is the PostgreSQL DSN referenced by modules.board.dsn_env.
	BoardDSN string
	// SuperagentToken is the token referenced by modules.superagent.token_env.
	SuperagentToken string
	// DataRemoteToken is the bearer token referenced by
	// project.data_remote_token_env. It is never written to the config document
	// or logs.
	DataRemoteToken string
}

// Global is the loaded global layer plus its evidence.
type Global struct {
	// Path is the absolute global file path.
	Path string
	// Exists reports whether the file was present. A missing global file is
	// an empty optional layer.
	Exists bool
	// Config is the validated global document. Paths are absolute.
	Config Config
	// Evidence records the declaring layer for each key.
	Evidence Evidence

	layer layerFile
}

// Project is the effective, merged project configuration.
type Project struct {
	// Root is the absolute project directory that was loaded.
	Root string
	// Home is the first project root (Config.Project.Roots[0]) or Root when
	// the project declares no roots.
	Home string
	// Config is the effective validated document.
	Config Config
	// Evidence records the declaring layer for each key.
	Evidence Evidence
	// Secrets holds environment-resolved secret values.
	Secrets Secrets
}

func defaultConfig() Config {
	return Config{
		Version: FormatVersion,
		Daemon:  DaemonConfig{Restart: RestartOnFailure},
		Server:  ServerConfig{Auth: AuthRequired},
		// Identity and placement are core modules: they are assembled unless a
		// project explicitly disables them. A project without a [modules] table
		// therefore keeps the historical serve graph unchanged.
		Modules: ModulesConfig{Identity: true, Placement: true},
	}
}

func validAuthMode(mode AuthMode) bool {
	switch mode {
	case AuthRequired, AuthLocalOnly, AuthOff:
		return true
	}
	return false
}

func validRestartPolicy(policy RestartPolicy) bool {
	switch policy {
	case RestartNever, RestartOnFailure, RestartAlways:
		return true
	}
	return false
}

func validStorageBackend(backend StorageBackend) bool {
	switch backend {
	case StoragePostgres, StorageSQLite:
		return true
	}
	return false
}

func validStorageProfile(profile StorageProfile) bool {
	switch profile {
	case ProfileSingle, ProfileCluster:
		return true
	}
	return false
}

func validSuperagentSource(source string) bool {
	switch source {
	case "github", "fixture":
		return true
	}
	return false
}

func validPluginRuntime(runtime PluginRuntime) bool {
	switch runtime {
	case PluginInProc, PluginProcess:
		return true
	}
	return false
}

func quotedSet[T ~string](values ...T) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		parts = append(parts, fmt.Sprintf("%q", string(value)))
	}
	return strings.Join(parts, ", ")
}
