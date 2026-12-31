package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/harnessapi"
	"github.com/jixoai/keel/internal/hotrestart"
	"github.com/jixoai/keel/internal/logsafe"
	"github.com/jixoai/keel/internal/storageengine"
	"github.com/jixoai/keel/internal/storagemount"
)

// version is the keel product version. It is deliberately separate from the
// HarnessAPI contract version (harnessapi.APIVersion): a UI pins /v1 and asks
// /v1/capabilities, never a binary version.
var version = "0.40.0"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	// LaunchServices may append a process serial number to a bundle
	// executable; a double-click must behave like a bare `keel`.
	for len(args) > 0 && strings.HasPrefix(args[0], "-psn_") {
		args = args[1:]
	}
	if len(args) == 0 {
		return runDefaultCmd(stdout, stderr)
	}
	// The client commands accept --username/--password-file before any
	// subcommand flag parsing; the values live for this invocation only (a
	// second run in the same process, as tests do, starts clean).
	switch args[0] {
	case "bot", "team-bot", "model", "skills", "project", "session", "device", "sandbox", "board", "permission":
		cliAuthUsername, cliAuthPasswordFile = "", ""
		rest, err := extractAuthFlags(args[1:])
		if err != nil {
			fmt.Fprintf(stderr, "keel %s: %v\n", args[0], err)
			return 2
		}
		args = append([]string{args[0]}, rest...)
	}
	switch args[0] {
	case "serve":
		return runServeCmd(args[1:], stdout, stderr)
	case "daemon":
		return runDaemonCmd(args[1:], stdout, stderr)
	case "start":
		return runStartCmd(args[1:], stdout, stderr)
	case "stop":
		return runStopCmd(args[1:], stdout, stderr)
	case "install":
		return runInstallCmd(args[1:], stdout, stderr)
	case "uninstall":
		return runInstallCmd(append([]string{"--uninstall"}, args[1:]...), stdout, stderr)
	case "tui":
		return runTUICmd(args[1:], stdout, stderr)
	case "bot":
		return runBotCmd(args[1:], stdout, stderr)
	case "project":
		return runProjectCmd(args[1:], stdout, stderr)
	case "device":
		return runDeviceCmd(args[1:], stdout, stderr)
	case "sandbox":
		return runSandboxCmd(args[1:], stdout, stderr)
	case "board":
		return runBoardCmd(args[1:], stdout, stderr)
	case "permission":
		return runPermissionCmd(args[1:], stdout, stderr)
	case "session":
		return runSessionCmd(args[1:], stdout, stderr)
	case "team-bot":
		return runTeamBotCmd(args[1:], stdout, stderr)
	case "model":
		return runModelCmd(args[1:], stdout, stderr)
	case "skills":
		return runSkillsCmd(args[1:], stdout, stderr)
	case "admin":
		return runAdminCmd(args[1:], stdout, stderr)
	case "update":
		return runUpdateCmd(args[1:], stdout, stderr)
	case "doctor":
		return runDoctorCmd(args[1:], stdout, stderr)
	case "storage":
		return runStorageCmd(args[1:], stdout, stderr)
	case "desk":
		return runDeskCmd(args[1:], stdout, stderr)
	case "version", "--version", "-v":
		printVersion(stdout)
		return 0
	case "help", "--help", "-h":
		usage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "keel: unknown command %q\n\n", args[0])
		usage(stderr)
		return 2
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `keel — the Bot product shell over the Keel runtime

Usage:
  keel start [flags]     One-command local product: local SQLite mount + embedded web, opens the browser
  keel stop [flags]      Stop a running local Keel (graceful; waits for the port to be released)
  keel install [flags]   Register this binary as the platform app (macOS .app; no notarization)
  keel uninstall         Remove the installed app (keeps data unless --purge)
  keel serve [flags]     Host one project (Harness API /v1, web UI and SSE on one origin)
  keel daemon [flags]    Host every project declared by the global config
  keel tui [flags]       Run the NSH TUI client against a running keel serve
  keel bot <cmd>         Manage Bots (list|show|create|update|archive|start|keys|key-create|key-revoke)
  keel project <cmd>     Manage Projects (list|show|create|update|archive|member|session)
  keel device <cmd>      Manage SSH devices (list|add|remove|probe; add probes reachability by default)
  keel sandbox <cmd>     Manage device-bound sandboxes (list|show|create|delete|grant|revoke)
  keel board <cmd>       Read the task board (status|channels|tasks|task|messages)
  keel permission <cmd>  Manage executable host policies (policy list|show|set|delete)
  keel session <cmd>     Pin sessions (pin|unpin|pins|reorder) and read their sandbox selection
  keel team-bot <cmd>    Manage TeamBots (list|show|create|update|archive|roster|start)
  keel model <cmd>       Read/manage the model registry (providers|list|show|catalog|provider ...)
  keel skills <cmd>      Manage the tenant skill library (list|show|install|update|pin|unpin|remove|sources)
  keel admin <cmd>       Provision tenants, API keys and quotas (operator)
  keel update [flags]    Self-update from GitHub releases (--check|--force|--manifest|--mirror)
  keel doctor [flags]    Diagnose configuration and build artifacts
  keel storage <cmd>     Inspect/change storage engines, mounts and bindings
  keel desk <cmd>        Pair/rotate/revoke the local Desk CU token (pair|status|rotate|revoke)
  keel version           Print version and build information

Deployment config (serve, daemon, admin):
  --project <root>         project directory containing keel.toml (serve: default .;
                           admin: optional; without it the global config is used)
  --config <path>          global config (default $KEEL_HOME/config.toml or ~/.keel/config.toml)
  The effective document is global < <root>/keel.toml < <root>/keel.local.toml.
  Listener, auth, tenant, storage, assembly, MCP and module topology come only
  from that config; legacy flags/env (--dsn, --tenant, --auth, KEEL_DSN, ...)
  are not accepted by serve or daemon. Board/superagent come from [modules.*];
  project roots feed read-only skill discovery; an enabled [[plugins]] entry is
  still rejected as "not implemented in this build" until static process-plugin
  assembly lands.

Environment (serve, daemon; operational only):
  KEEL_SECRET_KEY          32-byte base64/hex key for session token signing (required)
  KEEL_BOOTSTRAP_TOKEN     one-time setup token for a container (auth=required, no super admin)
  KEEL_OAR_JOURNAL_DIR     OAR record journal directory (session-<ref>.ndjson);
                           empty answers 501 on the external projection route
  KEEL_MODEL / KEEL_PROVIDER / KEEL_BASE_URL / KEEL_PROTOCOL / KEEL_API_KEY
                           model selection (fake provider when unset)
  KEEL_MODELS_CONFIG       tenant models document (providers/rules/selection)
  KEEL_SKILLS_ROOTS        OS path list of skill roots (PI-compatible)
  KEEL_SKILLS_ROOT         managed skill library root (default $KEEL_HOME/skills)
  KEEL_SKILLS_SOURCE_ROOT  managed subscription root (default $KEEL_SKILLS_ROOT/sources)

Environment (update):
  KEEL_UPDATE_MANIFEST     release page / custom manifest (persisted update.json wins)
  KEEL_UPDATE_MIRROR       gh-proxy prefix or {url} template for GitHub URLs
  KEEL_DOWNLOAD_MIRROR     alias for the updater download mirror
  KEEL_GH_PROXY            alias for KEEL_DOWNLOAD_MIRROR
  KEEL_HOME                install state dir (update.json, runtime, data)

Environment (tui, bot, team-bot, model, skills, project, session, device, sandbox, board, permission):
  KEEL_TUI_BIN             path to the NSH TUI binary
  KEEL_AGENT_URL           Harness API base URL (default http://127.0.0.1:13750)
  KEEL_ACCOUNT_USERNAME    human account login name (keel bot/team-bot/model/skills)
  KEEL_ACCOUNT_PASSWORD    human account password (or pass --password-file)
  KEEL_AGENT_TOKEN         bot API key (keel_bot_...) for machine clients
  KEEL_SERVE_ADDR          server address for keel bot / keel team-bot

Run "keel bot --help" or "keel team-bot --help" for the full command surface.
`)
}

func printVersion(w io.Writer) {
	commit, modified := "", false
	if _, revision, dirty := buildInfo(); revision != "" {
		commit, modified = revision, dirty
	}
	fmt.Fprintf(w, "keel %s\n", version)
	if commit == "" {
		fmt.Fprintf(w, "  commit:   unknown (built outside a VCS checkout)\n")
	} else {
		suffix := ""
		if modified {
			suffix = " (dirty)"
		}
		fmt.Fprintf(w, "  commit:   %s%s\n", commit, suffix)
	}
	fmt.Fprintf(w, "  go:       %s %s/%s\n", runtime.Version(), runtime.GOOS, runtime.GOARCH)
	fmt.Fprintf(w, "  harness-api: %s (%s)\n", harnessapi.APIVersion, harnessapi.Version)
}

// defaultServeOptions is the operational baseline shared by keel serve, the
// daemon's in-process project runtime and keel start. Deployment topology
// (listener address, auth, tenant, storage, assembly, MCP, modules) is NOT
// part of it: that comes only from the layered project config.
func defaultServeOptions() serveOptions {
	return serveOptions{
		Addr:             defaultServeAddr,
		WebDir:           defaultWebDir(),
		CASDir:           os.Getenv("KEEL_CAS_DIR"),
		OARJournalDir:    os.Getenv("KEEL_OAR_JOURNAL_DIR"),
		Runs:             envInt("KEEL_RUNS", 64),
		Model:            os.Getenv("KEEL_MODEL"),
		Provider:         os.Getenv("KEEL_PROVIDER"),
		BaseURL:          os.Getenv("KEEL_BASE_URL"),
		Protocol:         os.Getenv("KEEL_PROTOCOL"),
		APIKey:           os.Getenv("KEEL_API_KEY"),
		SystemPrompt:     envOr("KEEL_SYSTEM_PROMPT", ""),
		SkillsRoots:      splitPaths(os.Getenv("KEEL_SKILLS_ROOTS")),
		SkillsRoot:       defaultSkillsRoot(),
		SkillsSourceRoot: os.Getenv("KEEL_SKILLS_SOURCE_ROOT"),
		LoadoutID:        envOr("KEEL_LOADOUT_ID", ""),
		LoadoutRevision:  envInt64("KEEL_LOADOUT_REVISION", 1),
		ModelsConfig:     os.Getenv("KEEL_MODELS_CONFIG"),
		PluginsRoot:      defaultPluginsRoot(),
		ExampleBotID:     strings.TrimSpace(os.Getenv("KEEL_EXAMPLE_BOT_ID")),
		ExampleInterval:  envDuration("KEEL_EXAMPLE_INTERVAL", 0),
		BrowserPortMock:  envBool("KEEL_BROWSER_PORT_MOCK"),
	}
}

// envSubagentOptions parses the sub-agent mode's environment settings once.
func envSubagentOptions() (*int, *int, error) {
	depth, err := parseSubagentMaxDepth(os.Getenv("KEEL_SUBAGENT_MAX_DEPTH"))
	if err != nil {
		return nil, nil, fmt.Errorf("KEEL_SUBAGENT_MAX_DEPTH: %w", err)
	}
	children, err := parseSubagentMaxChildren(os.Getenv("KEEL_SUBAGENT_MAX_CHILDREN"))
	if err != nil {
		return nil, nil, fmt.Errorf("KEEL_SUBAGENT_MAX_CHILDREN: %w", err)
	}
	return depth, children, nil
}

// legacyModuleEnvNames are the actual pre-layered topology variables. A
// prefix match is deliberately not used: KEEL_BOARD_TEST_DSN and empty
// assignments in a .env file are not topology.
var legacyModuleEnvNames = map[string]bool{
	"KEEL_BOARD_ENABLED":                   true,
	"KEEL_BOARD_DSN":                       true,
	"KEEL_BOARD_BACKEND":                   true,
	"KEEL_BOARD_PROFILE":                   true,
	"KEEL_BOARD_SQLITE_PATH":               true,
	"KEEL_BOARD_SQLITE_BUSY_TIMEOUT":       true,
	"KEEL_BOARD_SCHEMA":                    true,
	"KEEL_BOARD_FILE_HOSTS":                true,
	"KEEL_BOARD_PROVIDER_HOSTS":            true,
	"KEEL_BOARD_MAX_FILE_BYTES":            true,
	"KEEL_BOARD_MAX_FILES":                 true,
	"KEEL_BOARD_MAX_LINKS":                 true,
	"KEEL_BOARD_MAX_WEBHOOK_BYTES":         true,
	"KEEL_BOARD_FILE_TIMEOUT":              true,
	"KEEL_BOARD_CHANNEL_SCAN":              true,
	"KEEL_SUPERAGENT_SOURCE":               true,
	"KEEL_SUPERAGENT_ORCHESTRATOR_BOT":     true,
	"KEEL_SUPERAGENT_WORKER_BOT":           true,
	"KEEL_SUPERAGENT_ALLOWED_ACTORS":       true,
	"KEEL_SUPERAGENT_GITHUB_REPO":          true,
	"KEEL_SUPERAGENT_GITHUB_TOKEN":         true,
	"KEEL_SUPERAGENT_GITHUB_SINCE":         true,
	"KEEL_SUPERAGENT_INTERVAL":             true,
	"KEEL_SUPERAGENT_SLOTS":                true,
	"KEEL_SUPERAGENT_HUMAN_SLOTS":          true,
	"KEEL_SUPERAGENT_ORCHESTRATOR_SESSION": true,
	"KEEL_SUPERAGENT_SCHEMA":               true,
}

// rejectLegacyModuleEnv fails closed when a non-empty pre-layered board or
// super-agent topology variable is present. Empty assignments (a normal .env
// file shape) and *_TEST_* fixtures are ignored. Values are never echoed.
func rejectLegacyModuleEnv(environ []string) error {
	var names []string
	for _, entry := range environ {
		name, value, _ := strings.Cut(entry, "=")
		if value == "" || strings.Contains(name, "_TEST_") {
			continue
		}
		if legacyModuleEnvNames[name] || strings.HasPrefix(name, "KEEL_PLACEMENT_") {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	sort.Strings(names)
	return fmt.Errorf("%w: legacy module topology environment %s; board/super-agent topology comes from [modules.*] in the layered config",
		ErrNotImplementedInBuild, strings.Join(names, ", "))
}

// flagWasSet reports whether the caller named a flag, distinguishing an
// explicit default value from the computed default.
func flagWasSet(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			set = true
		}
	})
	return set
}

// runServeCmd runs the single-project server. Only the project/global config
// path is selectable from the CLI; storage, auth, tenant, MCP and module
// topology come from the layered config.
func runServeCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("keel serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		projectRoot = fs.String("project", ".", "project root containing keel.toml (default: current directory)")
		globalPath  = fs.String("config", "", "global deployment config (default $KEEL_HOME/config.toml or ~/.keel/config.toml)")
		webDir      = fs.String("web-dir", defaultWebDir(), "static web build directory")
		casDir      = fs.String("cas", os.Getenv("KEEL_CAS_DIR"), "content-addressed store directory (large originals)")
		oarJournal  = fs.String("oar-journal-dir", os.Getenv("KEEL_OAR_JOURNAL_DIR"), "OAR record journal directory (session-<ref>.ndjson); empty answers 501 on the external projection route")
		runs        = fs.Int("runs", envInt("KEEL_RUNS", 64), "max concurrent agent runs")
		noWorker    = fs.Bool("no-worker", false, "do not start the agent worker (API-only process)")
		model       = fs.String("model", os.Getenv("KEEL_MODEL"), "model id")
		provider    = fs.String("provider", os.Getenv("KEEL_PROVIDER"), "provider name")
		baseURL     = fs.String("base-url", os.Getenv("KEEL_BASE_URL"), "provider base URL")
		protocol    = fs.String("protocol", os.Getenv("KEEL_PROTOCOL"), "provider protocol")
		apiKey      = fs.String("api-key", os.Getenv("KEEL_API_KEY"), "provider API key")
		prompt      = fs.String("system-prompt", envOr("KEEL_SYSTEM_PROMPT", ""), "system prompt override")
		skills      = fs.String("skills-roots", os.Getenv("KEEL_SKILLS_ROOTS"), "OS path list of skill roots")
		skillsRoot  = fs.String("skills-root", defaultSkillsRoot(), "managed skill library root ($KEEL_HOME/skills)")
		skillsSrc   = fs.String("skills-source-root", os.Getenv("KEEL_SKILLS_SOURCE_ROOT"), "managed subscription root (default <skills-root>/sources)")
		loadoutID   = fs.String("loadout-id", envOr("KEEL_LOADOUT_ID", ""), "loadout id")
		loadoutRev  = fs.Int64("loadout-revision", envInt64("KEEL_LOADOUT_REVISION", 1), "loadout revision")
		// modelsConfig carries the tenant models document (providers/rules/selection).
		modelsConfig = fs.String("models-config", os.Getenv("KEEL_MODELS_CONFIG"), "tenant models document (providers/rules/selection; empty disables provider configuration)")
		exampleBot   = fs.String("example-bot-id", os.Getenv("KEEL_EXAMPLE_BOT_ID"), "Bot handle the example plugin's triggers fire as (empty: the example plugin declares no trigger)")
		exampleInt   = fs.Duration("example-interval", envDuration("KEEL_EXAMPLE_INTERVAL", 0), "also register the example plugin's interval trigger (e.g. 5m)")
		pluginsRoot  = fs.String("plugins-root", defaultPluginsRoot(), "managed plugins directory ($KEEL_HOME/plugins)")
		// subagentMaxDepth is the sub-agent mode's depth setting: -1 unlimited,
		// 0 forbidden, positive a concrete cap. Empty keeps the 3-level default.
		subagentDepthRaw = fs.String("subagent-max-depth", os.Getenv("KEEL_SUBAGENT_MAX_DEPTH"), "sub-agent max depth: -1 unlimited, 0 forbidden, positive cap (default 3)")
		// subagentChildrenRaw is the active direct-children cap per parent.
		subagentChildrenRaw = fs.String("subagent-max-children", os.Getenv("KEEL_SUBAGENT_MAX_CHILDREN"), "sub-agent max active direct children per parent (default 8)")
	)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	// A release binary embeds the web client. Extract it for `serve` too, but
	// only when the caller did not select a web build explicitly: a thin binary
	// serving an external-DSN deployment must not trigger the PostgreSQL
	// download just to read this flag.
	if !flagWasSet(fs, "web-dir") && strings.TrimSpace(os.Getenv("KEEL_SERVE_WEB_DIR")) == "" {
		if _, err := ensureWebRuntime(stderr); err != nil {
			fmt.Fprintf(stderr, "keel serve: web runtime: %v\n", err)
		} else if dir := bundledWebDir(); dir != "" {
			*webDir = dir
		}
	}
	if err := rejectLegacyModuleEnv(os.Environ()); err != nil {
		fmt.Fprintf(stderr, "keel serve: %v\n", err)
		return serveExitCode(err)
	}
	subagentMaxDepth, err := parseSubagentMaxDepth(*subagentDepthRaw)
	if err != nil {
		fmt.Fprintf(stderr, "keel serve: %v\n", err)
		return 2
	}
	subagentMaxChildren, err := parseSubagentMaxChildren(*subagentChildrenRaw)
	if err != nil {
		fmt.Fprintf(stderr, "keel serve: %v\n", err)
		return 2
	}
	project, err := deploymentconfig.LoadProject(*projectRoot,
		deploymentconfig.WithGlobalPath(*globalPath),
		deploymentconfig.WithEnv(os.LookupEnv),
	)
	if err != nil {
		fmt.Fprintf(stderr, "keel serve: %v\n", err)
		return serveExitCode(err)
	}
	opts := defaultServeOptions()
	opts.UpdatesEnabled = true
	opts, err = applyProjectConfig(opts, project)
	if err != nil {
		fmt.Fprintf(stderr, "keel serve: %v\n", err)
		return serveExitCode(err)
	}
	opts.WebDir = *webDir
	opts.CASDir = *casDir
	opts.OARJournalDir = *oarJournal
	opts.Runs = *runs
	opts.NoWorker = *noWorker
	opts.Model = *model
	opts.Provider = *provider
	opts.BaseURL = *baseURL
	opts.Protocol = *protocol
	opts.APIKey = *apiKey
	opts.SystemPrompt = *prompt
	opts.SkillsRoots = splitPaths(*skills)
	opts.SkillsRoot = *skillsRoot
	opts.SkillsSourceRoot = *skillsSrc
	opts.LoadoutID = *loadoutID
	opts.LoadoutRevision = *loadoutRev
	opts.ModelsConfig = *modelsConfig
	opts.PluginsRoot = *pluginsRoot
	opts.ExampleBotID = strings.TrimSpace(*exampleBot)
	opts.ExampleInterval = *exampleInt
	opts.SubagentMaxDepth = subagentMaxDepth
	opts.SubagentMaxChildren = subagentMaxChildren
	log := slog.New(logsafe.New(slog.NewJSONHandler(stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	opts.Log = log
	if err := preflightProjectOptions(opts); err != nil {
		log.Error("keel serve preflight failed", "err", err)
		return serveExitCode(err)
	}
	// A daemon-supervised child receives the already-bound project listener.
	// It must never bind a second time; on platforms without descriptor
	// passing this environment is absent and the child binds itself.
	if os.Getenv(hotrestart.EnvControlAddress) != "" {
		listener, err := hotrestart.AcquireFromEnv(context.Background())
		if err != nil {
			log.Error("keel serve listener handoff failed", "err", err)
			return serveExitCode(err)
		}
		opts.Listener = listener
		opts.Addr = listener.Addr().String()
	}
	if readyFile := strings.TrimSpace(os.Getenv(serveReadyFileEnv)); readyFile != "" {
		opts.OnReady = func() {
			if err := os.WriteFile(readyFile, []byte("ready\n"), 0o600); err != nil {
				log.Warn("keel serve could not write its readiness marker", "err", err)
			}
		}
	}
	if err := runServe(context.Background(), opts); err != nil {
		log.Error("keel serve failed", "err", err)
		return serveExitCode(err)
	}
	return 0
}

// applyProjectConfig maps the effective layered config onto serve options.
// Storage/auth/tenant/listener/assembly/MCP are config-only sources; a zero
// DSN is left for runServe's typed storage error.
func applyProjectConfig(opts serveOptions, project *deploymentconfig.Project) (serveOptions, error) {
	if project == nil {
		return opts, errors.New("project config is required")
	}
	config := project.Config
	if config.Server.Addr != "" {
		opts.Addr = config.Server.Addr
	}
	opts.AuthMode = authMode(config.Server.Auth)
	opts.Insecure = config.Server.Insecure
	if tenant := strings.TrimSpace(config.Server.Tenant); tenant != "" {
		parsed, err := uuid.Parse(tenant)
		if err != nil {
			return opts, fmt.Errorf("server.tenant %q is not a UUID", tenant)
		}
		opts.TenantID = parsed
	}
	// The storage section is a named mount list now. This slice bridges the
	// core mount back to the single-store fields the serve graph, admin and
	// daemon still consume; slice 3.3 replaces those with Manager.Core().
	if len(config.Storage.Mounts) > 0 || strings.TrimSpace(config.Storage.CoreMount) != "" {
		selection, err := resolveCoreMount(config, project.Secrets)
		if err != nil {
			return opts, err
		}
		// The mount model is the runtime source of truth for serve.
		opts.Storage = storagemount.Config{
			CoreMount:    config.Storage.CoreMount,
			Mounts:       append([]storageengine.MountSpec(nil), config.Storage.Mounts...),
			DSNs:         project.Secrets.MountDSNs,
			IdentityFile: storageIdentityFile(project),
		}
		// The legacy single-store fields stay populated so admin, daemon and the
		// not-yet-migrated board/superagent wiring keep working in this slice.
		opts.Backend = selection.Backend
		opts.DSN = selection.DSN
		opts.SQLiteTenantDir = selection.SQLiteTenantDir
		opts.DisableRLS = selection.DisableRLS
		opts.SQLiteBusyTimeout = selection.BusyTimeout
		opts.SQLiteWALLimit = selection.WALLimit
		opts.SQLiteFailClosedOnSyncError = selection.FailClosed
	}
	// storage.profile is carried as metadata in this build; the serve graph
	// does not branch on it yet (single/cluster storage wiring lands with the
	// merged config/storage branch).
	opts.ConfigFile = config.Assembly.File
	opts.MCPConfig = config.MCP.Config
	opts.MCPProject = config.MCP.Project
	opts.Modules = config.Modules
	opts.Secrets = project.Secrets
	opts.ProjectHome = project.Home
	opts.ProjectRoots = append([]string(nil), config.Project.Roots...)
	opts.ProjectProduct = config.Project.Product
	opts.ProjectProductRoot = config.Project.ProductRoot
	opts.ProjectDataBackend = config.Project.DataBackend
	opts.ProjectDataRoot = config.Project.DataRoot
	if strings.TrimSpace(opts.ProjectDataRoot) == "" {
		opts.ProjectDataRoot = config.Project.ProductRoot
	}
	opts.ProjectDataRemoteURL = config.Project.DataRemoteURL
	opts.ProjectDataRemoteToken = project.Secrets.DataRemoteToken
	opts.Plugins = append([]deploymentconfig.PluginConfig(nil), config.Plugins...)
	return opts, nil
}

// defaultPluginsRoot resolves the managed plugins root: KEEL_PLUGINS_ROOT wins,
// then $KEEL_HOME/plugins, then ~/.keel/plugins. The root is where installed
// packages live (one directory per plugin id); it is created on first install.
func defaultPluginsRoot() string {
	if root := os.Getenv("KEEL_PLUGINS_ROOT"); root != "" {
		return root
	}
	home := os.Getenv("KEEL_HOME")
	if home == "" {
		if dir, err := os.UserHomeDir(); err == nil {
			home = filepath.Join(dir, ".keel")
		}
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, "plugins")
}

// defaultSkillsRoot resolves the managed skill library root: KEEL_SKILLS_ROOT
// wins, then $KEEL_HOME/skills, then ~/.keel/skills. Each tenant's installed
// skills live below <root>/<tenant>/active, which is a skill discovery root.
func defaultSkillsRoot() string {
	if root := os.Getenv("KEEL_SKILLS_ROOT"); root != "" {
		return root
	}
	home := os.Getenv("KEEL_HOME")
	if home == "" {
		if dir, err := os.UserHomeDir(); err == nil {
			home = filepath.Join(dir, ".keel")
		}
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, "skills")
}

func envOr(name, def string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return def
}

func envInt(name string, def int) int {
	if value := os.Getenv(name); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil {
			return parsed
		}
	}
	return def
}

func envInt64(name string, def int64) int64 {
	if value := os.Getenv(name); value != "" {
		if parsed, err := strconv.ParseInt(value, 10, 64); err == nil {
			return parsed
		}
	}
	return def
}

func envDuration(name string, def time.Duration) time.Duration {
	if value := os.Getenv(name); value != "" {
		if parsed, err := time.ParseDuration(value); err == nil {
			return parsed
		}
	}
	return def
}

func splitPaths(raw string) []string {
	if raw == "" {
		return nil
	}
	return filepath.SplitList(raw)
}

// parseSubagentMaxDepth parses the mode's depth setting. Empty keeps the
// 3-level default (nil); -1 is unlimited, 0 forbids spawning, and a positive
// value is the concrete cap. Anything below -1 is rejected at boot instead of
// being silently clamped.
func parseSubagentMaxDepth(raw string) (*int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return nil, fmt.Errorf("subagent-max-depth must be an integer >= -1")
	}
	if value < -1 {
		return nil, fmt.Errorf("subagent-max-depth must be an integer >= -1")
	}
	return &value, nil
}

// parseSubagentMaxChildren parses the direct-children setting. Empty keeps the
// mode default (nil); a value below 1 is rejected at boot.
func parseSubagentMaxChildren(raw string) (*int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 {
		return nil, fmt.Errorf("subagent-max-children must be a positive integer")
	}
	return &value, nil
}
