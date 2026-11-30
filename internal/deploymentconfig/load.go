package deploymentconfig

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/google/uuid"
	"github.com/pelletier/go-toml/v2"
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
	config := effectiveConfig(merged)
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
		// A Global constructed by a future caller without the internal layer
		// still contributes its effective values; the evidence then names the
		// global path it was loaded from.
		globalLayer = layerFile{
			layer: LayerGlobal,
			path:  global.Path,
			dir:   filepath.Dir(global.Path),
		}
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

	config := effectiveConfig(merged)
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
	Name  *string   `toml:"name"`
	Roots *[]string `toml:"roots"`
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
	Backend         *string `toml:"backend"`
	DSNEnv          *string `toml:"dsn_env"`
	SQLiteControl   *string `toml:"sqlite_control"`
	SQLiteTenantDir *string `toml:"sqlite_tenant_dir"`
	DisableRLS      *bool   `toml:"disable_rls"`
}

type modulesLayer struct {
	Board      *boardLayer      `toml:"board"`
	Superagent *superagentLayer `toml:"superagent"`
}

type boardLayer struct {
	Enabled    *bool   `toml:"enabled"`
	SQLitePath *string `toml:"sqlite_path"`
}

type superagentLayer struct {
	Enabled *bool `toml:"enabled"`
}

type mcpLayer struct {
	Config   *string `toml:"config"`
	Project  *string `toml:"project"`
	TokenEnv *string `toml:"token_env"`
}

type pluginLayer struct {
	ID      *string `toml:"id"`
	Runtime *string `toml:"runtime"`
	Enabled *bool   `toml:"enabled"`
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
	cfg, raw, err := decodeLayer(path, data)
	if err != nil {
		return file, false, err
	}
	file.cfg = cfg
	file.raw = raw
	return file, true, nil
}

func decodeLayer(path string, data []byte) (fileConfig, map[string]any, error) {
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
	if cfg.Version == nil {
		return fileConfig{}, nil, &Error{
			File: path,
			Key:  "version",
			Msg:  fmt.Sprintf("version = %d is required", FormatVersion),
		}
	}
	if *cfg.Version != FormatVersion {
		return fileConfig{}, nil, &Error{
			File: path,
			Key:  "version",
			Msg:  fmt.Sprintf("unsupported version %d (want %d)", *cfg.Version, FormatVersion),
		}
	}
	if err := validateLayer(path, &cfg); err != nil {
		return fileConfig{}, nil, err
	}
	return cfg, raw, nil
}

func wrapTOMLError(path string, err error) error {
	key := ""
	message := err.Error()
	var decodeErr *toml.DecodeError
	if errors.As(err, &decodeErr) {
		key = strings.Join([]string(decodeErr.Key()), ".")
		message = decodeErr.String()
	}
	var missing *toml.StrictMissingError
	if errors.As(err, &missing) {
		if len(missing.Errors) > 0 {
			key = strings.Join([]string(missing.Errors[0].Key()), ".")
		}
		message = missing.String()
	}
	return &Error{File: path, Key: key, Msg: message, Err: err}
}

// validateLayer enforces per-file rules: closed enums and structurally
// complete array entries. Cross-field rules run on the merged document.
func validateLayer(path string, cfg *fileConfig) error {
	fail := func(key, format string, args ...any) error {
		return &Error{File: path, Key: key, Msg: fmt.Sprintf(format, args...)}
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
	if cfg.Storage != nil && cfg.Storage.Backend != nil {
		backend := StorageBackend(*cfg.Storage.Backend)
		if !validStorageBackend(backend) {
			return fail("storage.backend", "backend %q is not one of %s", *cfg.Storage.Backend,
				quotedSet(StoragePostgres, StorageSQLite))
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
		out.Storage = &storage
	}
	if in.Modules != nil {
		modules := *in.Modules
		if in.Modules.Board != nil {
			board := *in.Modules.Board
			modules.Board = &board
		}
		if in.Modules.Superagent != nil {
			superagent := *in.Modules.Superagent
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
		if src.Storage.Backend != nil {
			dst.Storage.Backend = src.Storage.Backend
		}
		if src.Storage.DSNEnv != nil {
			dst.Storage.DSNEnv = src.Storage.DSNEnv
		}
		if src.Storage.SQLiteControl != nil {
			dst.Storage.SQLiteControl = src.Storage.SQLiteControl
		}
		if src.Storage.SQLiteTenantDir != nil {
			dst.Storage.SQLiteTenantDir = src.Storage.SQLiteTenantDir
		}
		if src.Storage.DisableRLS != nil {
			dst.Storage.DisableRLS = src.Storage.DisableRLS
		}
	}
	if src.Modules != nil {
		if dst.Modules == nil {
			dst.Modules = &modulesLayer{}
		}
		if src.Modules.Board != nil {
			if dst.Modules.Board == nil {
				dst.Modules.Board = &boardLayer{}
			}
			if src.Modules.Board.Enabled != nil {
				dst.Modules.Board.Enabled = src.Modules.Board.Enabled
			}
			if src.Modules.Board.SQLitePath != nil {
				dst.Modules.Board.SQLitePath = src.Modules.Board.SQLitePath
			}
		}
		if src.Modules.Superagent != nil {
			if dst.Modules.Superagent == nil {
				dst.Modules.Superagent = &superagentLayer{}
			}
			if src.Modules.Superagent.Enabled != nil {
				dst.Modules.Superagent.Enabled = src.Modules.Superagent.Enabled
			}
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
		if src.MCP.TokenEnv != nil {
			dst.MCP.TokenEnv = src.MCP.TokenEnv
		}
	}
	if src.Plugins != nil {
		dst.Plugins = src.Plugins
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

func effectiveConfig(file fileConfig) Config {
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
		if file.Storage.Backend != nil {
			config.Storage.Backend = StorageBackend(*file.Storage.Backend)
		}
		if file.Storage.DSNEnv != nil {
			config.Storage.DSNEnv = *file.Storage.DSNEnv
		}
		if file.Storage.SQLiteControl != nil {
			config.Storage.SQLiteControl = *file.Storage.SQLiteControl
		}
		if file.Storage.SQLiteTenantDir != nil {
			config.Storage.SQLiteTenantDir = *file.Storage.SQLiteTenantDir
		}
		if file.Storage.DisableRLS != nil {
			config.Storage.DisableRLS = *file.Storage.DisableRLS
		}
	}
	if file.Modules != nil {
		if file.Modules.Board != nil {
			if file.Modules.Board.Enabled != nil {
				config.Modules.Board.Enabled = *file.Modules.Board.Enabled
			}
			if file.Modules.Board.SQLitePath != nil {
				config.Modules.Board.SQLitePath = *file.Modules.Board.SQLitePath
			}
		}
		if file.Modules.Superagent != nil && file.Modules.Superagent.Enabled != nil {
			config.Modules.Superagent.Enabled = *file.Modules.Superagent.Enabled
		}
	}
	if file.MCP != nil {
		if file.MCP.Config != nil {
			config.MCP.Config = *file.MCP.Config
		}
		if file.MCP.Project != nil {
			config.MCP.Project = *file.MCP.Project
		}
		if file.MCP.TokenEnv != nil {
			config.MCP.TokenEnv = *file.MCP.TokenEnv
		}
	}
	if file.Plugins != nil {
		config.Plugins = make([]PluginConfig, 0, len(*file.Plugins))
		for _, entry := range *file.Plugins {
			plugin := PluginConfig{Runtime: PluginInProc, Enabled: true}
			if entry.ID != nil {
				plugin.ID = *entry.ID
			}
			if entry.Runtime != nil {
				plugin.Runtime = PluginRuntime(*entry.Runtime)
			}
			if entry.Enabled != nil {
				plugin.Enabled = *entry.Enabled
			}
			config.Plugins = append(config.Plugins, plugin)
		}
	}
	return config
}

// --- paths ----------------------------------------------------------------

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
		if config.Project.Roots[index], err = resolveEvidencePath(evidence, "project.roots", config.Project.Roots[index]); err != nil {
			return err
		}
	}
	if config.Assembly.File, err = resolveEvidencePath(evidence, "assembly.file", config.Assembly.File); err != nil {
		return err
	}
	if config.Storage.SQLiteControl, err = resolveEvidencePath(evidence, "storage.sqlite_control", config.Storage.SQLiteControl); err != nil {
		return err
	}
	if config.Storage.SQLiteTenantDir, err = resolveEvidencePath(evidence, "storage.sqlite_tenant_dir", config.Storage.SQLiteTenantDir); err != nil {
		return err
	}
	if config.Modules.Board.SQLitePath, err = resolveEvidencePath(evidence, "modules.board.sqlite_path", config.Modules.Board.SQLitePath); err != nil {
		return err
	}
	if config.MCP.Config, err = resolveEvidencePath(evidence, "mcp.config", config.MCP.Config); err != nil {
		return err
	}
	if config.MCP.Project, err = resolveEvidencePath(evidence, "mcp.project", config.MCP.Project); err != nil {
		return err
	}
	return nil
}

func resolveEvidencePath(evidence Evidence, key, value string) (string, error) {
	if value == "" {
		return "", nil
	}
	source, ok := evidence.Source(key)
	if !ok {
		return "", &Error{
			Key: key,
			Msg: fmt.Sprintf("path %q has no declaring layer", value),
		}
	}
	return resolveAgainst(source, key, value)
}

func resolveAgainst(source Source, key, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if filepath.IsAbs(value) {
		return filepath.Clean(value), nil
	}
	if source.Dir == "" {
		return "", &PathError{File: source.File, Key: key, Value: value, Base: source.Dir, Err: ErrPathEscape}
	}
	resolved := filepath.Clean(filepath.Join(source.Dir, value))
	rel, err := filepath.Rel(source.Dir, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", &PathError{File: source.File, Key: key, Value: value, Base: source.Dir, Err: ErrPathEscape}
	}
	return resolved, nil
}

// --- validation -----------------------------------------------------------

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

	storageConfigured := config.Storage.Backend != "" || config.Storage.DSNEnv != "" ||
		config.Storage.SQLiteControl != "" || config.Storage.SQLiteTenantDir != "" ||
		config.Storage.DisableRLS
	if storageConfigured {
		switch config.Storage.Backend {
		case "":
			return fail("storage.backend", "backend is required when [storage] is configured (want %s)",
				quotedSet(StoragePostgres, StorageSQLite))
		case StoragePostgres:
			if strings.TrimSpace(config.Storage.DSNEnv) == "" {
				return fail("storage.dsn_env", "dsn_env is required for the postgres backend")
			}
		case StorageSQLite:
			if strings.TrimSpace(config.Storage.SQLiteControl) == "" {
				return fail("storage.sqlite_control", "sqlite_control is required for the sqlite backend")
			}
		default:
			return fail("storage.backend", "backend %q is not one of %s", config.Storage.Backend,
				quotedSet(StoragePostgres, StorageSQLite))
		}
	}

	seenPlugins := map[string]bool{}
	for index, plugin := range config.Plugins {
		key := fmt.Sprintf("plugins[%d]", index)
		if strings.TrimSpace(plugin.ID) == "" {
			return fail(key+".id", "a plugin entry must name an id")
		}
		if !validPluginRuntime(plugin.Runtime) {
			return fail(key+".runtime", "runtime %q is not one of %s", plugin.Runtime,
				quotedSet(PluginInProc, PluginProcess))
		}
		if seenPlugins[plugin.ID] {
			return fail(key+".id", "plugin id %q appears twice", plugin.ID)
		}
		seenPlugins[plugin.ID] = true
	}
	return nil
}

func resolveSecrets(config Config, evidence Evidence, lookup func(string) (string, bool)) (Secrets, error) {
	if lookup == nil {
		lookup = os.LookupEnv
	}
	secrets := Secrets{}
	references := []struct {
		key   string
		env   string
		value *string
	}{
		{key: "storage.dsn_env", env: config.Storage.DSNEnv, value: &secrets.DSN},
		{key: "mcp.token_env", env: config.MCP.TokenEnv, value: &secrets.MCPToken},
	}
	for _, reference := range references {
		if reference.env == "" {
			continue
		}
		source := evidenceSource(evidence, reference.key)
		if strings.ContainsAny(reference.env, "= \t\r\n") {
			return Secrets{}, &Error{
				File: source.File,
				Key:  reference.key,
				Msg:  fmt.Sprintf("environment variable name %q is invalid", reference.env),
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
