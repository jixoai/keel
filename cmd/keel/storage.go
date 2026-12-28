package main

// `keel storage`: inspect and change the deployment's storage topology.
//
// The command is a thin client over storagemount.Manager: it loads the same
// layered document serve/admin read, opens the core mount through the same
// bridge, and prints or writes the registry the running process uses. It never
// invents a mount and never opens a non-core namespace, so `keel storage`
// against a stopped process is safe.
//
// Engines are static data (compiled-in descriptors), so `engines` works with no
// config and no database at all.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/storageengine"
	"github.com/jixoai/keel/internal/storagemount"
	"github.com/jixoai/keel/internal/storageregistry"
)

// storageUsage is the command's own help text.
const storageUsage = `keel storage — inspect and change storage mounts and bindings

Usage:
  keel storage engines [--json]
        List compiled-in storage engines (no database needed).

  keel storage mounts [--json] [--project <dir>|--config <file>]
        List declared mounts with engine, core flag, bound scopes, location and
        health. Opens the core mount to read the persisted bindings.

  keel storage status [<mount>] [--json] [--project ...|--config ...]
        Show one mount's status (or every mount when no name is given).

  keel storage test <mount> [--project ...|--config ...]
        Probe one mount read-only. Never creates a file, schema or database.

  keel storage bindings [--json] [--project ...|--config ...]
        Print the scope -> mount matrix and the global revision.

  keel storage bind <core|board|superagent> <mount> [--expected-revision N] [--actor <name>]
        Rebind a scope. core is refused: it is fixed by storage.core_mount.
        A successful write is restart-required.

  keel storage reset-core [--project ...|--config ...] [--backup <dir>] --yes
        The only explicit identity reset: backs up control/tenants/board/
        superagent and the anchor, then mints a new deployment_id and reconciles
        core_mount/core_identity to the CURRENT config. Bindings and their
        revision are preserved; no data is deleted. SQLite core only (a
        PostgreSQL core needs an external pg_dump and a fresh DSN). Without
        --yes it only prints the plan. The deployment must be stopped.

Flags:
  --project <root>    project directory containing keel.toml
  --config <path>     global config (default $KEEL_HOME/config.toml or ~/.keel/config.toml)
  --json              machine-readable output
  --expected-revision N  compare-and-swap revision for "bind" (default: current)
  --backup <dir>      backup root for "reset-core" (default:
                      <project>/.keel/storage-backups or $KEEL_HOME/storage-backups)
  --yes               confirm "reset-core" (required; without it nothing is written)

Exit codes: 0 ok, 1 error, 2 usage (also: reset-core without --yes), 3 probe/
health failure, 4 reset-core refused (PostgreSQL core / needs an external pg_dump).
`

// runStorageCmd dispatches `keel storage <sub> ...`.
func runStorageCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, storageUsage)
		return 2
	}
	switch args[0] {
	case "engines":
		return runStorageEngines(args[1:], stdout, stderr)
	case "mounts":
		return runStorageMounts(args[1:], stdout, stderr, "")
	case "status":
		var mount string
		rest := args[1:]
		if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			mount = rest[0]
			rest = rest[1:]
		}
		return runStorageMounts(rest, stdout, stderr, mount)
	case "test":
		if len(args) < 2 || strings.HasPrefix(args[1], "-") {
			fmt.Fprintln(stderr, "keel storage test: a mount name is required")
			return 2
		}
		return runStorageTest(args[1], args[2:], stdout, stderr)
	case "bindings":
		return runStorageBindings(args[1:], stdout, stderr)
	case "bind":
		return runStorageBind(args[1:], stdout, stderr)
	case "reset-core":
		return runStorageResetCore(args[1:], stdout, stderr)
	case "help", "--help", "-h":
		fmt.Fprint(stdout, storageUsage)
		return 0
	default:
		fmt.Fprintf(stderr, "keel storage: unknown subcommand %q\n\n", args[0])
		fmt.Fprint(stderr, storageUsage)
		return 2
	}
}

// storageFlags is the shared flag set of the config-reading subcommands.
type storageFlags struct {
	project string
	config  string
	json    bool
}

func newStorageFlagSet(name string, stderr io.Writer) (*flag.FlagSet, *storageFlags) {
	fs := flag.NewFlagSet("keel storage "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	flags := &storageFlags{}
	fs.StringVar(&flags.project, "project", "", "project directory containing keel.toml")
	fs.StringVar(&flags.config, "config", "", "global config (default $KEEL_HOME/config.toml)")
	fs.BoolVar(&flags.json, "json", false, "machine-readable output")
	return fs, flags
}

// openStorageManager loads the document and opens the core mount. The caller
// owns the returned manager and must Close it.
func openStorageManager(flags storageFlags) (*storagemount.Manager, error) {
	project, err := loadStorageProject(flags.project, flags.config)
	if err != nil {
		return nil, err
	}
	config := project.Config
	if len(config.Storage.Mounts) == 0 {
		return nil, errors.New("storage is not configured: declare [[storage.mounts]] and set storage.core_mount")
	}
	tenant := uuid.Nil
	if raw := strings.TrimSpace(config.Server.Tenant); raw != "" {
		parsed, parseErr := uuid.Parse(raw)
		if parseErr != nil {
			return nil, fmt.Errorf("server.tenant %q is not a UUID", raw)
		}
		tenant = parsed
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return storagemount.Open(ctx, storagemount.Config{
		CoreMount:    config.Storage.CoreMount,
		Mounts:       config.Storage.Mounts,
		DSNs:         project.Secrets.MountDSNs,
		IdentityFile: storageIdentityFile(project),
	}, storagemount.Deps{TenantID: tenant})
}

// loadStorageProject mirrors keel admin: --project names a directory with
// keel.toml; otherwise --config (or the default global path) is both the root
// and the global layer.
func loadStorageProject(projectRoot, globalPath string) (*deploymentconfig.Project, error) {
	root := strings.TrimSpace(projectRoot)
	global := strings.TrimSpace(globalPath)
	if root == "" {
		if global == "" {
			global = deploymentconfig.DefaultGlobalPath()
		}
		if global == "" {
			return nil, errors.New("storage config is required: pass --project or --config (KEEL_HOME is unset)")
		}
		abs, err := filepath.Abs(global)
		if err != nil {
			return nil, fmt.Errorf("--config %s: %w", global, err)
		}
		if info, err := os.Stat(abs); err != nil {
			return nil, fmt.Errorf("no --project and global config %s: %w; pass --project or --config", abs, err)
		} else if info.IsDir() {
			return nil, fmt.Errorf("--config %s is a directory; pass the config file", abs)
		}
		root, global = filepath.Dir(abs), abs
	}
	project, err := deploymentconfig.LoadProject(root,
		deploymentconfig.WithGlobalPath(global),
		deploymentconfig.WithEnv(os.LookupEnv),
	)
	if err != nil {
		if strings.TrimSpace(projectRoot) != "" {
			return nil, fmt.Errorf("--project %s: %w", root, err)
		}
		return nil, fmt.Errorf("--config %s: %w", global, err)
	}
	return project, nil
}

// --- engines ---------------------------------------------------------------

// storageEngineView is the stable JSON shape of one descriptor. It mirrors
// storageengine.Descriptor but is declared here so the CLI's wire format does
// not change when the engine package adds a field.
type storageEngineView struct {
	Kind         string                    `json:"kind"`
	DisplayName  string                    `json:"displayName"`
	Version      string                    `json:"version,omitempty"`
	BuiltIn      bool                      `json:"builtIn"`
	Capabilities storageEngineCapabilities `json:"capabilities"`
	Settings     []storageEngineSetting    `json:"settings"`
}

type storageEngineCapabilities struct {
	Durable            bool `json:"durable"`
	Migrations         bool `json:"migrations"`
	RowLevelSecurity   bool `json:"rowLevelSecurity"`
	CrossProcessLeases bool `json:"crossProcessLeases"`
	ListenNotify       bool `json:"listenNotify"`
	Embedded           bool `json:"embedded"`
	MultiProcess       bool `json:"multiProcess"`
	RequiresDSN        bool `json:"requiresDSN"`
}

type storageEngineSetting struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Kind     string   `json:"kind"`
	Required bool     `json:"required"`
	Secret   bool     `json:"secret"`
	Enum     []string `json:"enum,omitempty"`
	Default  any      `json:"default,omitempty"`
}

func engineViewOf(descriptor storageengine.Descriptor) storageEngineView {
	view := storageEngineView{
		Kind:        string(descriptor.Kind),
		DisplayName: descriptor.DisplayName,
		Version:     descriptor.Version,
		BuiltIn:     descriptor.BuiltIn,
		Capabilities: storageEngineCapabilities{
			Durable:            descriptor.Capabilities.Durable,
			Migrations:         descriptor.Capabilities.Migrations,
			RowLevelSecurity:   descriptor.Capabilities.RowLevelSecurity,
			CrossProcessLeases: descriptor.Capabilities.CrossProcessLeases,
			ListenNotify:       descriptor.Capabilities.ListenNotify,
			Embedded:           descriptor.Capabilities.Embedded,
			MultiProcess:       descriptor.Capabilities.MultiProcess,
			RequiresDSN:        descriptor.Capabilities.RequiresDSN,
		},
	}
	for _, field := range descriptor.Settings {
		view.Settings = append(view.Settings, storageEngineSetting{
			Key: field.Key, Label: field.Label, Kind: field.Kind,
			Required: field.Required, Secret: field.Secret,
			Enum: field.Enum, Default: field.Default,
		})
	}
	return view
}

func runStorageEngines(args []string, stdout, stderr io.Writer) int {
	fs, flags := newStorageFlagSet("engines", stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	descriptors := storageengine.Builtins().List()
	views := make([]storageEngineView, 0, len(descriptors))
	for _, descriptor := range descriptors {
		views = append(views, engineViewOf(descriptor))
	}
	if flags.json {
		if err := writeStorageJSON(stdout, map[string]any{"engines": views}); err != nil {
			fmt.Fprintf(stderr, "keel storage engines: %v\n", err)
			return 1
		}
		return 0
	}
	// A fixed-column table: kind, display name, built-in, and the capabilities
	// an operator chooses on. Version is printed when the engine reports one.
	tw := newTableWriter(stdout, []string{"KIND", "DISPLAY NAME", "BUILT-IN", "CAPABILITIES"})
	for _, view := range views {
		caps := storageCapabilitySummary(view.Capabilities)
		tw.Row(view.Kind, view.DisplayName, storageBool(view.BuiltIn), caps)
	}
	tw.Flush()
	return 0
}

// storageCapabilitySummary renders the traits a reader compares engines on.
func storageCapabilitySummary(caps storageEngineCapabilities) string {
	var parts []string
	for _, entry := range []struct {
		on    bool
		label string
	}{
		{caps.Embedded, "embedded"},
		{caps.RequiresDSN, "external-dsn"},
		{caps.RowLevelSecurity, "rls"},
		{caps.CrossProcessLeases, "cross-process-leases"},
		{caps.ListenNotify, "listen-notify"},
		{caps.MultiProcess, "multi-process"},
	} {
		if entry.on {
			parts = append(parts, entry.label)
		}
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, ", ")
}

// --- mounts / status -------------------------------------------------------

// storageMountView is one mount's redacted projection. It never carries a DSN
// value: a PostgreSQL mount shows its schema and the variable NAME holding the
// DSN.
type storageMountView struct {
	Name        string   `json:"name"`
	Engine      string   `json:"engine"`
	Core        bool     `json:"core"`
	BoundScopes []string `json:"boundScopes,omitempty"`
	Location    string   `json:"location"`
	Health      string   `json:"health"`
	Detail      string   `json:"detail,omitempty"`
	CheckedAt   string   `json:"checkedAt,omitempty"`
}

func mountViewOf(status storagemount.MountStatus) storageMountView {
	view := storageMountView{
		Name:        status.Name,
		Engine:      string(status.Engine),
		Core:        status.Core,
		BoundScopes: status.Bound,
		Location:    status.Location,
		Health:      status.Health,
		Detail:      status.Detail,
	}
	if !status.CheckedAt.IsZero() {
		view.CheckedAt = status.CheckedAt.UTC().Format(time.RFC3339)
	}
	return view
}

// mountLocationOf renders a mount's location from its spec alone, without
// opening it and without a resolved DSN. It is the weaker of the two
// projections: a PostgreSQL mount can only show its schema and the dsn_env NAME
// here, while the authoritative host/database projection comes from
// storagemount.Manager (List/Probe/Status), which is what the CLI actually
// prints.
func mountLocationOf(mount storageengine.MountSpec) string {
	layout, err := storagemount.NewLayout(mount)
	if err != nil {
		return "(invalid mount: " + err.Error() + ")"
	}
	switch mount.Engine {
	case storageengine.KindSQLite:
		return "sqlite " + layout.Core()
	case storageengine.KindPostgres:
		schema := layout.Core()
		if mount.Postgres != nil && strings.TrimSpace(mount.Postgres.DSNEnv) != "" {
			return "postgres schema " + schema + " (dsn_env " + mount.Postgres.DSNEnv + ")"
		}
		return "postgres schema " + schema
	default:
		return string(mount.Engine)
	}
}

func runStorageMounts(args []string, stdout, stderr io.Writer, only string) int {
	fs, flags := newStorageFlagSet("mounts", stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	manager, err := openStorageManager(*flags)
	if err != nil {
		fmt.Fprintf(stderr, "keel storage: %v\n", err)
		return 1
	}
	defer func() {
		if closeErr := manager.Close(); closeErr != nil {
			fmt.Fprintf(stderr, "keel storage: close: %v\n", closeErr)
		}
	}()

	statuses := manager.List()
	if only != "" {
		status, ok := manager.Status(only)
		if !ok {
			fmt.Fprintf(stderr, "keel storage: mount %q is not declared\n", only)
			return 1
		}
		statuses = []storagemount.MountStatus{status}
	}
	views := make([]storageMountView, 0, len(statuses))
	for _, status := range statuses {
		views = append(views, mountViewOf(status))
	}
	if flags.json {
		set := manager.Bindings()
		payload := map[string]any{
			"coreMount":        manager.CoreMount(),
			"bindingsRevision": set.Revision,
			"mounts":           views,
		}
		if only != "" {
			payload["mount"] = views[0]
		}
		if err := writeStorageJSON(stdout, payload); err != nil {
			fmt.Fprintf(stderr, "keel storage mounts: %v\n", err)
			return 1
		}
		return 0
	}
	tw := newTableWriter(stdout, []string{"NAME", "ENGINE", "CORE", "BOUND", "HEALTH", "LOCATION"})
	for _, view := range views {
		scopes := strings.Join(view.BoundScopes, ",")
		if scopes == "" {
			scopes = "-"
		}
		tw.Row(view.Name, view.Engine, storageBool(view.Core), scopes, view.Health, view.Location)
	}
	tw.Flush()
	if only == "" && manager.CoreMount() != "" {
		fmt.Fprintf(stdout, "core mount: %s (bindings revision %d)\n", manager.CoreMount(), manager.Bindings().Revision)
	}
	if err := reportHealth(views); err != nil {
		return 3
	}
	return 0
}

// reportHealth turns an unavailable mount into a non-zero exit. The table
// already explained which mount and why; this only sets the code.
func reportHealth(views []storageMountView) error {
	var unavailable []string
	for _, view := range views {
		if view.Health == storagemount.HealthUnavailable {
			unavailable = append(unavailable, view.Name)
		}
	}
	if len(unavailable) == 0 {
		return nil
	}
	return fmt.Errorf("mounts unavailable: %s", strings.Join(unavailable, ", "))
}

func runStorageTest(mountName string, args []string, stdout, stderr io.Writer) int {
	fs, flags := newStorageFlagSet("test", stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	manager, err := openStorageManager(*flags)
	if err != nil {
		fmt.Fprintf(stderr, "keel storage: %v\n", err)
		return 1
	}
	defer manager.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	status, probeErr := manager.Probe(ctx, mountName)
	view := mountViewOf(status)
	if flags.json {
		payload := map[string]any{"mount": view}
		if probeErr != nil {
			payload["error"] = probeErr.Error()
		}
		if err := writeStorageJSON(stdout, payload); err != nil {
			fmt.Fprintf(stderr, "keel storage test: %v\n", err)
			return 1
		}
	} else if probeErr != nil {
		fmt.Fprintf(stdout, "%s: FAILED: %v\n", mountName, probeErr)
	} else {
		fmt.Fprintf(stdout, "%s: %s", mountName, view.Health)
		if view.Detail != "" {
			fmt.Fprintf(stdout, " (%s)", view.Detail)
		}
		fmt.Fprintln(stdout)
	}
	if probeErr != nil {
		// The error text already names the mount; stderr gets it for scripting.
		fmt.Fprintf(stderr, "keel storage test: %v\n", probeErr)
		return 3
	}
	return 0
}

// --- bindings --------------------------------------------------------------

// storageBindingsView is the wire shape of the binding matrix: one row per
// scope and the global revision a CAS write compares.
type storageBindingsView struct {
	Revision int64                `json:"revision"`
	Bindings []storageBindingView `json:"bindings"`
}

type storageBindingView struct {
	Scope     string `json:"scope"`
	Mount     string `json:"mount"`
	Revision  int64  `json:"revision"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

func bindingsViewOf(set storageregistry.BindingSet) storageBindingsView {
	view := storageBindingsView{Revision: set.Revision, Bindings: make([]storageBindingView, 0, len(set.Bindings))}
	for _, binding := range set.Bindings {
		row := storageBindingView{Scope: binding.Scope, Mount: binding.Mount, Revision: binding.Revision}
		if !binding.UpdatedAt.IsZero() {
			row.UpdatedAt = binding.UpdatedAt.UTC().Format(time.RFC3339)
		}
		view.Bindings = append(view.Bindings, row)
	}
	sort.Slice(view.Bindings, func(i, j int) bool { return view.Bindings[i].Scope < view.Bindings[j].Scope })
	return view
}

func runStorageBindings(args []string, stdout, stderr io.Writer) int {
	fs, flags := newStorageFlagSet("bindings", stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	manager, err := openStorageManager(*flags)
	if err != nil {
		fmt.Fprintf(stderr, "keel storage: %v\n", err)
		return 1
	}
	defer manager.Close()

	view := bindingsViewOf(manager.Bindings())
	if flags.json {
		if err := writeStorageJSON(stdout, view); err != nil {
			fmt.Fprintf(stderr, "keel storage bindings: %v\n", err)
			return 1
		}
		return 0
	}
	tw := newTableWriter(stdout, []string{"SCOPE", "MOUNT", "REVISION"})
	for _, binding := range view.Bindings {
		tw.Row(binding.Scope, binding.Mount, fmt.Sprintf("%d", binding.Revision))
	}
	tw.Flush()
	fmt.Fprintf(stdout, "global revision: %d\n", view.Revision)
	return 0
}

func runStorageBind(args []string, stdout, stderr io.Writer) int {
	fs, flags := newStorageFlagSet("bind", stderr)
	expected := fs.Int64("expected-revision", 0, "compare-and-swap revision (default: the current revision)")
	actor := fs.String("actor", os.Getenv("USER"), "audit actor recorded in storage_audit")
	// Go's flag package stops at the first non-flag argument, so
	// "bind board team --project X" would drop --project. Split the positionals
	// out first and parse only the flags: the two scope/mount words are required
	// and their order is fixed.
	positional, flagArgs := splitStoragePositional(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	if len(positional) != 2 {
		fmt.Fprintln(stderr, "keel storage bind: <core|board|superagent> <mount>")
		return 2
	}
	scope, target := positional[0], positional[1]
	// Refuse core before opening anything: it is not a writable scope at all.
	if scope == storageregistry.ScopeCore {
		fmt.Fprintln(stderr, "keel storage bind: core is fixed by storage.core_mount and cannot be rebound")
		return 2
	}

	manager, err := openStorageManager(*flags)
	if err != nil {
		fmt.Fprintf(stderr, "keel storage: %v\n", err)
		return 1
	}
	defer manager.Close()

	revision := *expected
	if revision == 0 {
		// No explicit revision: read the current one, which makes the write a
		// "replace what I just saw" operation for a single operator.
		revision = manager.Bindings().Revision
	}
	actorName := strings.TrimSpace(*actor)
	if actorName == "" {
		actorName = "unknown"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	newRevision, err := manager.PutBindings(ctx, map[string]string{scope: target}, revision, actorName)
	if err != nil {
		// A conflict is distinguishable so a script can retry; both are non-zero.
		fmt.Fprintf(stderr, "keel storage bind: %v\n", err)
		if errors.Is(err, storageregistry.ErrRevisionConflict) {
			return 4
		}
		return 1
	}
	if flags.json {
		view := bindingsViewOf(manager.Bindings())
		payload := map[string]any{
			"revision":        newRevision,
			"restartRequired": true,
			"bindings":        view.Bindings,
		}
		if err := writeStorageJSON(stdout, payload); err != nil {
			fmt.Fprintf(stderr, "keel storage bind: %v\n", err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "bound %s -> %s at revision %d\n", scope, target, newRevision)
	fmt.Fprintln(stdout, "restart_required=true: the running process keeps its opened namespaces")
	return 0
}

// --- reset-core ------------------------------------------------------------

// runStorageResetCore performs the one explicit identity reset. Without --yes it
// prints the plan and exits 2; with it, it backs everything up first and only
// then rewrites the identity.
func runStorageResetCore(args []string, stdout, stderr io.Writer) int {
	fs, flags := newStorageFlagSet("reset-core", stderr)
	confirmed := fs.Bool("yes", false, "confirm the reset (required)")
	backupDir := fs.String("backup", "", "backup root (default: <project>/.keel/storage-backups or $KEEL_HOME/storage-backups)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	project, err := loadStorageProject(flags.project, flags.config)
	if err != nil {
		fmt.Fprintf(stderr, "keel storage reset-core: %v\n", err)
		if errors.Is(err, storageengine.ErrPostgresCoreMount) {
			fmt.Fprintln(stderr, "a PostgreSQL core needs an external pg_dump and a fresh SQLite core; the kernel binds only SQLite")
			return 4
		}
		return 1
	}
	config := project.Config
	if len(config.Storage.Mounts) == 0 {
		fmt.Fprintf(stderr, "keel storage reset-core: storage is not configured: declare [[storage.mounts]] and set storage.core_mount\n")
		return 1
	}
	target, err := resolveStorageResetTarget(project, config.Storage, flags.project, *backupDir)
	if err != nil {
		fmt.Fprintf(stderr, "keel storage reset-core: %v\n", err)
		return 1
	}
	plan, err := storagemount.PlanResetCore(target.cfg)
	if err != nil {
		fmt.Fprintf(stderr, "keel storage reset-core: %v\n", err)
		if errors.Is(err, storagemount.ErrResetPostgresCore) {
			return 4
		}
		return 1
	}
	if flags.json && !*confirmed {
		payload := map[string]any{
			"coreMount":  plan.CoreMount,
			"engine":     string(plan.Engine),
			"anchor":     plan.AnchorPath,
			"backupRoot": target.backupDir,
			"sources":    storageResetSources(plan),
			"confirmed":  false,
		}
		if err := writeStorageJSON(stdout, payload); err != nil {
			fmt.Fprintf(stderr, "keel storage reset-core: %v\n", err)
			return 1
		}
		return 2
	}
	if !*confirmed {
		printStorageResetPlan(stdout, plan, target.backupDir)
		fmt.Fprintln(stdout)
		fmt.Fprintln(stdout, "nothing was written. Re-run with --yes to perform the reset.")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	tenant := uuid.Nil
	if raw := strings.TrimSpace(config.Server.Tenant); raw != "" {
		parsed, parseErr := uuid.Parse(raw)
		if parseErr != nil {
			fmt.Fprintf(stderr, "keel storage reset-core: server.tenant %q is not a UUID\n", raw)
			return 1
		}
		tenant = parsed
	}
	outcome, err := storagemount.ResetCoreResult(ctx, target.cfg, storagemount.Deps{TenantID: tenant}, target.backupDir)
	if err != nil {
		fmt.Fprintf(stderr, "keel storage reset-core: %v\n", err)
		if outcome.BackupPath != "" {
			fmt.Fprintf(stderr, "backup: %s (inspect before retrying)\n", outcome.BackupPath)
		}
		if errors.Is(err, storagemount.ErrResetPostgresCore) {
			return 4
		}
		return 1
	}
	if flags.json {
		payload := map[string]any{
			"coreMount":        outcome.CoreMount,
			"deploymentId":     outcome.DeploymentID,
			"bindingsRevision": outcome.BindingsRevision,
			"backup":           outcome.BackupPath,
			"restartRequired":  true,
		}
		if err := writeStorageJSON(stdout, payload); err != nil {
			fmt.Fprintf(stderr, "keel storage reset-core: %v\n", err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "core identity reset on mount %s\n", outcome.CoreMount)
	fmt.Fprintf(stdout, "new deployment_id: %s\n", outcome.DeploymentID)
	fmt.Fprintf(stdout, "bindings revision preserved: %d\n", outcome.BindingsRevision)
	fmt.Fprintf(stdout, "backup: %s\n", outcome.BackupPath)
	fmt.Fprintln(stdout, "restart_required=true: restart keel serve to open the core with the new identity")
	return 0
}

// storageResetTarget is the resolved reset input: the Manager config the same
// document produces plus the backup root to write.
type storageResetTarget struct {
	cfg       storagemount.Config
	backupDir string
}

// storageResetTarget resolves the Manager config and the backup root. The
// default backup root sits outside the core database directory on purpose:
// <project>/.keel/storage-backups, or $KEEL_HOME/storage-backups for a global
// config.
func resolveStorageResetTarget(project *deploymentconfig.Project, storage deploymentconfig.StorageConfig, projectRoot, explicitBackup string) (storageResetTarget, error) {
	cfg := storagemount.Config{
		CoreMount:    storage.CoreMount,
		Mounts:       append([]storageengine.MountSpec(nil), storage.Mounts...),
		DSNs:         project.Secrets.MountDSNs,
		IdentityFile: storageIdentityFile(project),
	}
	root := strings.TrimSpace(explicitBackup)
	if root == "" {
		// A --project reset backs up beside the project's .keel/ anchor; a
		// global-config reset backs up under $KEEL_HOME (the same home the
		// default anchor uses). The two paths are distinct on purpose: a global
		// config lives IN $KEEL_HOME, so <config dir>/.keel/ would nest one
		// .keel inside another.
		if strings.TrimSpace(projectRoot) != "" {
			home := strings.TrimSpace(project.Home)
			if home == "" {
				home = strings.TrimSpace(project.Root)
			}
			if home != "" {
				root = filepath.Join(home, ".keel", "storage-backups")
			}
		}
		if root == "" {
			if env := strings.TrimSpace(os.Getenv("KEEL_HOME")); env != "" {
				root = filepath.Join(env, "storage-backups")
			}
		}
	}
	if root == "" {
		return storageResetTarget{}, errors.New("a backup directory is required: pass --backup <dir> (KEEL_HOME is unset)")
	}
	return storageResetTarget{cfg: cfg, backupDir: root}, nil
}

// printStorageResetPlan explains what a confirmed run would do.
func printStorageResetPlan(stdout io.Writer, plan storagemount.ResetCorePlan, backupRoot string) {
	fmt.Fprintf(stdout, "core mount: %s (%s)\n", plan.CoreMount, plan.Engine)
	fmt.Fprintf(stdout, "anchor: %s\n", plan.AnchorPath)
	fmt.Fprintf(stdout, "backup root: %s (a <timestamp> directory is created inside)\n", backupRoot)
	fmt.Fprintln(stdout, "sources to back up (consistent SQLite snapshot per database):")
	for _, source := range plan.Sources {
		state := "present"
		if !source.Exists {
			state = "absent (nothing to back up)"
		}
		kind := "file"
		if source.Dir {
			kind = "directory"
		}
		fmt.Fprintf(stdout, "  - %s (%s, %s)\n", source.Path, kind, state)
	}
	fmt.Fprintln(stdout, "then: mint a new deployment_id, reconcile core_mount/core_identity to the current config,")
	fmt.Fprintln(stdout, "      rewrite the anchor. Bindings and their revision are preserved; no data is deleted.")
}

// storageResetSources renders the plan's sources for --json.
func storageResetSources(plan storagemount.ResetCorePlan) []map[string]any {
	out := make([]map[string]any, 0, len(plan.Sources))
	for _, source := range plan.Sources {
		kind := "file"
		if source.Dir {
			kind = "directory"
		}
		out = append(out, map[string]any{"path": source.Path, "kind": kind, "exists": source.Exists})
	}
	return out
}

// storageBooleanFlags are the flags of the storage command tree whose value is
// implicit. A boolean flag never consumes the next token, so
// `keel storage bind --json board team` keeps both positional words instead of
// swallowing `board` as the flag's value.
//
// Only these flags are special-cased. Anything else is treated as a value flag
// (`--project <dir>`, `--expected-revision 5`, ...) because a missing value must
// reach the flag package's own "needs an argument" error rather than silently
// become a positional.
var storageBooleanFlags = map[string]bool{
	"--json": true, "-json": true,
	"--help": true, "-h": true,
}

// splitStoragePositional separates positional words from flags so a flag may
// follow the positional arguments. It understands "--name", "--name=value" and
// "-name" forms, treats everything after "--" as positional, and consumes the
// next token only for a flag that is not a known boolean.
func splitStoragePositional(args []string) (positional, flags []string) {
	terminated := false
	for index := 0; index < len(args); index++ {
		arg := args[index]
		if terminated {
			positional = append(positional, arg)
			continue
		}
		if arg == "--" {
			terminated = true
			continue
		}
		if strings.HasPrefix(arg, "-") && len(arg) > 1 {
			flags = append(flags, arg)
			// A "--name value" pair keeps its value: the flag package must see
			// them adjacent, and a bare numeric value would otherwise be
			// mistaken for a positional scope. An inline value ("--name=value")
			// and a known boolean consume nothing.
			hasInlineValue := strings.Contains(arg, "=")
			consumesValue := !hasInlineValue && !storageBooleanFlags[arg]
			if consumesValue && index+1 < len(args) && !strings.HasPrefix(args[index+1], "-") {
				index++
				flags = append(flags, args[index])
			}
			continue
		}
		positional = append(positional, arg)
	}
	return positional, flags
}

// --- output helpers --------------------------------------------------------

// writeStorageJSON writes one indented JSON document with a trailing newline.
func writeStorageJSON(stdout io.Writer, payload any) error {
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(payload)
}

// storageBool renders a boolean for a table cell. It is distinct from model.go's
// yesNo so the two commands' formatting can diverge.
func storageBool(value bool) string {
	if value {
		return "yes"
	}
	return "no"
}

// tableWriter is a minimal aligned-column renderer. It is deliberately tiny:
// the CLI prints a handful of rows and must not grow a table dependency.
type tableWriter struct {
	out     io.Writer
	headers []string
	rows    [][]string
}

func newTableWriter(out io.Writer, headers []string) *tableWriter {
	return &tableWriter{out: out, headers: headers}
}

// Row queues one row. Values are trimmed; a long value is wrapped by the
// caller's own formatting decision, not here.
func (t *tableWriter) Row(values ...string) {
	row := make([]string, len(values))
	for index, value := range values {
		row[index] = strings.TrimSpace(value)
	}
	t.rows = append(t.rows, row)
}

// Flush prints the header and rows with two spaces between columns.
func (t *tableWriter) Flush() {
	widths := make([]int, len(t.headers))
	for index, header := range t.headers {
		widths[index] = len(header)
	}
	for _, row := range t.rows {
		for index := 0; index < len(row) && index < len(widths); index++ {
			if len(row[index]) > widths[index] {
				widths[index] = len(row[index])
			}
		}
	}
	writeRow := func(cells []string) {
		var b strings.Builder
		for index := range widths {
			cell := ""
			if index < len(cells) {
				cell = cells[index]
			}
			b.WriteString(cell)
			if index < len(widths)-1 {
				b.WriteString(strings.Repeat(" ", widths[index]-len(cell)+2))
			}
		}
		fmt.Fprintln(t.out, strings.TrimRight(b.String(), " "))
	}
	writeRow(t.headers)
	for _, row := range t.rows {
		writeRow(row)
	}
}
