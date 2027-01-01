// `keel start`: the one command a downloaded binary needs. It extracts the
// embedded web client (and native client where the platform has one), creates
// the local SQLite mount under KEEL_HOME, starts the product server on loopback,
// and opens the native window (or the browser when this build has no native
// client). No KEEL_DSN, no Docker, no manual database setup.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/logsafe"
	"github.com/jixoai/keel/internal/store"
)

// runDefaultCmd is what a double-click (or a bare `keel`) does: on Windows and
// macOS it first registers the app for the current user if needed, then starts
// the product. No arguments, no environment.
//
// A bare run is also the download-over-a-running-instance path: the preflight
// in upgrade.go still runs, and because there are no flags an interactive
// terminal is asked the same y/N question while a double-click (no terminal)
// refuses with the manual sequence instead of replacing a live runtime.
func runDefaultCmd(stdout, stderr io.Writer) int {
	if runtime.GOOS == "windows" && hasInstallableAssets() {
		if dir, err := windowsInstallDir(); err == nil {
			target := filepath.Join(dir, "keel.exe")
			exe, _ := os.Executable()
			if !strings.EqualFold(filepath.Clean(exe), filepath.Clean(target)) {
				if _, err := os.Stat(target); err != nil {
					// A first run only registers the app when it will actually
					// start; the running-instance preflight decides that first,
					// so a refused upgrade does not register a second copy. The
					// preflight keeps its normal window behavior: a bare run
					// means "open Keel".
					if code, handled := handleRunningInstance(envOr("KEEL_SERVE_ADDR", "127.0.0.1:13750"), false, false, stdout, stderr); handled {
						return code
					}
					if code := installWindows(true, false, stdout, stderr); code != 0 {
						return code
					}
				}
			}
		}
	}
	if runtime.GOOS == "darwin" && hasInstallableAssets() {
		// A downloaded binary registers the app and the CLI shim on its first
		// bare run, matching Windows. An existing app is never replaced here:
		// `keel install --force` stays the explicit upgrade path.
		if dir, err := defaultApplicationsDir(); err == nil {
			app := filepath.Join(dir, "Keel.app")
			if exe, err := os.Executable(); err == nil && needsMacInstall(exe, app) {
				if _, err := os.Stat(app); err != nil {
					// Same order as Windows: a refused/unneeded running-instance
					// check must not install into a live instance's tree.
					if code, handled := handleRunningInstance(envOr("KEEL_SERVE_ADDR", "127.0.0.1:13750"), false, false, stdout, stderr); handled {
						return code
					}
					if code := installMacApp("", true, false, stdout, stderr); code != 0 {
						// A concurrent first run may have installed the app while
						// this one was copying; that is success, not a failure.
						if _, statErr := os.Stat(app); statErr != nil {
							return code
						}
					}
				}
			}
		}
	}
	return runStartCmd(nil, stdout, stderr)
}

func runStartCmd(args []string, stdout, stderr io.Writer) int {
	// --dsn and --no-auto-db are gone with the single-backend model: the local
	// product always starts on an embedded SQLite mount under KEEL_HOME. The
	// removal is detected from the raw args before flag.Parse, because flag
	// would otherwise report a generic "flag provided but not defined" that
	// does not tell an operator what replaced them.
	if legacy := removedStartFlag(args); legacy != "" {
		fmt.Fprintf(stderr, "keel start: %s was removed; keel start always uses the local SQLite mount at $KEEL_HOME/data/keel.db and takes no DSN\n", legacy)
		return 2
	}
	fs := flag.NewFlagSet("keel start", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		addr   = fs.String("addr", envOr("KEEL_SERVE_ADDR", "127.0.0.1:13750"), "listen address")
		noOpen = fs.Bool("no-open", false, "do not open the browser or the native window")
		// --yes stops a running instance of the same KEEL_HOME and installs
		// this build's runtime without asking. It never logs this process in to
		// any remote service; it answers the one local upgrade question.
		assumeYes = fs.Bool("yes", false, "stop a running Keel of the same KEEL_HOME and install without asking (non-interactive upgrade)")
	)
	if err := fs.Parse(args); err != nil {
		return 2
	}

	// Never extract over a running instance's runtime. The probe is the
	// instance's own /v1/health; reuse, refusal and the confirmed
	// stop→wait→install→continue sequence all live in upgrade.go. A bare
	// double-click (`keel`, no args) is non-interactive when its stdin is not a
	// terminal and refuses with the manual sequence instead of destroying a
	// live instance.
	if code, handled := handleRunningInstance(*addr, *assumeYes, *noOpen, stdout, stderr); handled {
		return code
	}

	runtimeDir, err := ensureRuntime(stderr)
	if err != nil {
		fmt.Fprintf(stderr, "keel start: %v\n", err)
		return 1
	}
	// The local desktop must have a durable secret box without manual setup:
	// persist one key under KEEL_HOME and pass it to serveOptions. Never
	// export it process-wide: child processes (browser, MCP servers, hooks,
	// updater) must not inherit the deployment secret.
	localSecret, err := ensureLocalSecretKey()
	if err != nil {
		fmt.Fprintf(stderr, "keel start: %v\n", err)
		return 1
	}

	// The local product's storage is one embedded SQLite mount under KEEL_HOME.
	// No PostgreSQL, no DSN, no auto-initialized cluster.
	localMount, err := localSQLiteMount()
	if err != nil {
		fmt.Fprintf(stderr, "keel start: %v\n", err)
		return 1
	}

	tenant, err := localTenant()
	if err != nil {
		fmt.Fprintf(stderr, "keel start: %v\n", err)
		return 1
	}
	tenantID, err := uuid.Parse(tenant)
	if err != nil {
		fmt.Fprintf(stderr, "keel start: local tenant %q is not a UUID\n", tenant)
		return 1
	}
	if path, created, err := ensureLocalConfigFile(tenantID, *addr); err != nil {
		fmt.Fprintf(stderr, "keel start: %v\n", err)
		return 1
	} else if created {
		fmt.Fprintf(stderr, "keel start: wrote local config %s\n", path)
	}
	// The bundled product's module graph is the local default overlaid with any
	// [modules] table the installer's ~/.keel/config.toml declares, so an
	// operator's explicit `[modules.board] enabled = false` is honored by the
	// downloaded binary too (issue #146).
	localModules, err := localProductModules(localConfigPath())
	if err != nil {
		fmt.Fprintf(stderr, "keel start: %v\n", err)
		return 1
	}
	opts := defaultServeOptions()
	opts.SecretKey = localSecret
	opts.SecretKeyPersistent = true
	opts.UpdatesEnabled = true
	depth, children, err := envSubagentOptions()
	if err != nil {
		fmt.Fprintf(stderr, "keel start: %v\n", err)
		return 2
	}
	opts.SubagentMaxDepth = depth
	opts.SubagentMaxChildren = children
	opts.Addr = *addr
	opts.Storage = localMount.storageConfig()
	// The legacy single-store fields mirror the local mount for the parts of the
	// serve graph that still read them in this slice.
	opts.Backend = store.BackendSQLite
	opts.DSN = "sqlite:" + localMount.layout.Core()
	opts.SQLiteTenantDir = localMount.layout.Tenants()
	opts.TenantID = tenantID
	opts.AuthMode = authModeLocalOnly
	opts.Modules = localModules
	// keel start is the local bundled-product path, not a layered project.
	// The assembly document is opt-in: ~/.keel/config.toml is the global
	// deployment config in the layered model, so it is no longer an implicit
	// assembly default.
	opts.ConfigFile = strings.TrimSpace(os.Getenv("KEEL_CONFIG_FILE"))
	opts.MCPConfig = strings.TrimSpace(os.Getenv("KEEL_MCP_CONFIG"))
	opts.MCPProject = strings.TrimSpace(os.Getenv("KEEL_MCP_PROJECT"))
	if web := bundledWebDir(); web != "" {
		opts.WebDir = web
	}
	opts.Log = slog.New(logsafe.New(slog.NewJSONHandler(stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	// The desktop product is a single-user install: it publishes its KEEL_HOME
	// identity on /v1/health and accepts a loopback stop, so a newly downloaded
	// binary can find it, stop it and replace its runtime (upgrade.go).
	opts.LocalDesktop = true
	// A desktop host owns the product's lifetime. Two routes end it and they are
	// one teardown, not two implementations:
	//
	//   - POST /v1/runtime/shutdown (the tray client's token request, issue #75);
	//   - POST /v1/runtime/stop (the operator/LocallyOwned loopback request that
	//     `keel stop` and the in-place upgrade use, issue #74).
	//
	// Both converge on exit.Request (desktop_shutdown.go): cancel serve -> drain
	// -> stop the worker -> HTTP shutdown -> release the native tree. The routes
	// differ only in authentication; the teardown, its budget and its logs are
	// shared.
	serveCtx, cancelServe := context.WithCancel(context.Background())
	exitOpts := desktopExitOptions{
		Stop: cancelServe,
		// The timeout path only: a runServe teardown that ignores its own budget
		// must not leave the host alive.
		Exit: func(code int) { os.Exit(code) },
		Log:  opts.Log,
	}
	// client is the native window this launch opens, or nil for the browser
	// fallback. The exit token and the platform tree exist only when there is
	// a client: the browser fallback has no window to quit and no subtree to
	// bound.
	var client *nativeClientLaunch
	if !*noOpen {
		if c := desktopLaunchFor(runtimeDir, *addr); c != nil {
			token, preparedTree, prepErr := prepareDesktopExit(stderr)
			if prepErr != nil {
				fmt.Fprintf(stderr, "keel start: %v\n", prepErr)
				return 1
			}
			// The exit token reaches the native client through its own
			// environment: never the URL, never disk. The client presents it on
			// POST /v1/runtime/shutdown when the tray quit is chosen.
			c.token = token
			client = c
			exitOpts.Token = token
			exitOpts.Tree = preparedTree
		}
	}
	exit := newDesktopExit(exitOpts)
	// The token route exists only when this launch has a native client: a
	// browser-fallback start has no window to quit, so the route keeps its 503
	// (desktop.go) while the stop route below still works.
	if client != nil {
		opts.DesktopExit = exit.HTTPExit()
	}
	// The stop route is the upgrade/CLI half of the same teardown. It is wired on
	// every local desktop, native client or browser fallback, because `keel stop`
	// and a downloaded newer binary must be able to end this instance; a serve or
	// daemon process never sets it and keeps the route at 501.
	opts.Stop = localStopFunc(true, func() { exit.Request(desktopStopSourceOperator) })
	if client != nil {
		go func() {
			var finishOnce sync.Once
			finish := func() { finishOnce.Do(exit.LaunchFinished) }
			attach := func(native *desktopNative) {
				exit.AttachNative(native)
				finish()
			}
			if !launchNativeWithBrowserFallback(serveCtx, *addr, *client, stderr, attach, finish) {
				finish()
			}
		}()
	} else {
		// No client means no launch goroutine to join. Recording the launch as
		// finished here is what keeps WaitLaunch from waiting out its grace on
		// every browser-fallback start.
		exit.LaunchFinished()
		if !*noOpen {
			go openWhenReady(serveCtx, *addr, stderr)
		}
	}
	err = runServe(serveCtx, opts)
	exit.ServeReturned(err)
	// Serve can also return without a quit request (SIGTERM/Ctrl-C, an update
	// relaunch, a failed start). Either way the host is going away, so the tray
	// client must not outlive it: a window with no server behind it is the same
	// orphan in the other direction.
	if _, started := exit.Started(); !started {
		exit.Request("serve-returned")
	}
	// Join the pending launch first: a client that finished starting after the
	// exit began must be terminated, not returned past.
	exit.WaitLaunch()
	// Wait for the ordered teardown and the native tree to finish before
	// returning: dropping the host process must never race a still-running
	// child.
	exit.Wait()
	if err != nil {
		opts.Log.Error("keel start failed", "err", err)
		return 1
	}
	return 0
}

// removedStartFlag names the deleted flag present in args, if any. It matches
// "--dsn", "-dsn", "--dsn=value" and the same forms for --no-auto-db.
func removedStartFlag(args []string) string {
	for _, arg := range args {
		name := arg
		if !strings.HasPrefix(name, "-") {
			continue
		}
		name = strings.TrimLeft(name, "-")
		if index := strings.IndexByte(name, '='); index >= 0 {
			name = name[:index]
		}
		switch name {
		case "dsn", "no-auto-db":
			return "--" + name
		}
	}
	return ""
}

// localProductModules is the bundled product's module graph: identity,
// placement and the task board are core modules and must be assembled even
// though keel start does not read a layered project document. The board is on
// by default (issue #146) so a downloaded binary shows and serves the task
// board with no configuration step. Superagent stays opt-in: it needs
// operator facts (a source, bots) that a default cannot invent.
//
// configPath is the installer's global document (~/.keel/config.toml). A
// declared [modules] table overlays the local default key by key, so the
// desktop disable path is the same explicit `[modules.board] enabled = false`
// `keel serve` honors. A missing file (or one without a [modules] table) keeps
// the defaults; an unreadable or invalid document fails start rather than
// silently serving a graph the operator did not declare.
func localProductModules(configPath string) (deploymentconfig.ModulesConfig, error) {
	modules := deploymentconfig.ModulesConfig{
		Identity:  true,
		Placement: true,
		Board:     deploymentconfig.BoardModuleConfig{Enabled: true},
	}
	if strings.TrimSpace(configPath) == "" {
		return modules, nil
	}
	global, err := deploymentconfig.LoadGlobal(configPath)
	if err != nil {
		return modules, err
	}
	if !global.Exists {
		return modules, nil
	}
	// The effective global document is the loader's own resolution of the
	// [modules] table (defaults + declared keys), so this does not invent a
	// second overlay rule. Evidence keys are dotted (`modules.board.enabled`),
	// so a [modules] table is any key with that prefix.
	config := global.Config
	declared := false
	for key := range global.Evidence {
		if key == "modules" || strings.HasPrefix(key, "modules.") {
			declared = true
			break
		}
	}
	if !declared {
		return modules, nil
	}
	modules.Identity = config.Modules.Identity
	modules.Placement = config.Modules.Placement
	modules.Board = config.Modules.Board
	modules.Superagent = config.Modules.Superagent
	return modules, nil
}

// localTenant keeps one UUID per installation so the local-only product has a
// stable tenant across restarts. An explicit KEEL_SERVE_TENANT always wins.
func localTenant() (string, error) {
	if explicit := strings.TrimSpace(os.Getenv("KEEL_SERVE_TENANT")); explicit != "" {
		return explicit, nil
	}
	home := keelHome()
	if home == "" {
		return "", errors.New("cannot resolve KEEL_HOME for the local tenant")
	}
	path := filepath.Join(home, "tenant")
	if data, err := os.ReadFile(path); err == nil {
		tenant := strings.TrimSpace(string(data))
		if _, err := uuid.Parse(tenant); err == nil {
			return tenant, nil
		}
	}
	tenant := uuid.NewString()
	if err := os.MkdirAll(home, 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(tenant+"\n"), 0o600); err != nil {
		return "", err
	}
	return tenant, nil
}

// nativeClientLaunch is the concrete command line for the NSH native client.
type nativeClientLaunch struct {
	Path string
	Args []string
	Env  []string
	// token is the per-launch exit capability. It is appended to Env when the
	// command is built (never exposed through Args, so it cannot reach logs or
	// crash reports as part of the command line).
	token string
}

// nativeClientLaunchFor resolves the embedded native client below root (a
// runtime dir or an installed Resources dir). It is false for source builds
// with no native payload and for OS targets without one, which keeps the
// browser fallback.
func nativeClientLaunchFor(root, origin string) (nativeClientLaunch, bool) {
	return nativeClientLaunchForOS(runtime.GOOS, root, origin)
}

func nativeClientLaunchForOS(goos, root, origin string) (nativeClientLaunch, bool) {
	if _, ok := nativeClientTargetFor(goos); !ok || strings.TrimSpace(origin) == "" {
		return nativeClientLaunch{}, false
	}
	exe := nativeClientExecutableFor(goos, nativeClientPayloadDir(root))
	if exe == "" {
		return nativeClientLaunch{}, false
	}
	return nativeClientLaunch{
		Path: exe,
		Args: []string{"--api-base=" + origin},
		Env:  []string{"KEEL_AGENT_URL=" + origin},
	}, true
}

// desktopLaunchFor selects the native window when this build has one. A nil
// result is the browser fallback (source build or an OS without a native
// client); a native client never opens a browser.
func desktopLaunchFor(runtimeDir, addr string) *nativeClientLaunch {
	return desktopLaunchForOS(runtime.GOOS, runtimeDir, addr)
}

func desktopLaunchForOS(goos, runtimeDir, addr string) *nativeClientLaunch {
	client, ok := nativeClientLaunchForOS(goos, runtimeDir, browserURL(addr))
	if !ok {
		return nil
	}
	return &client
}

func nativeClientCommand(client nativeClientLaunch) *exec.Cmd {
	cmd := exec.Command(client.Path, client.Args...)
	// The Windows runner resolves its bundle and sibling DLLs relative to its
	// own directory; macOS is insensitive to cwd but one rule keeps one launch
	// path.
	cmd.Dir = filepath.Dir(client.Path)
	// The UI process needs the kernel origin, not the deployment secret or a
	// stale exit capability from whatever launched this host. Both are stripped
	// from the inherited environment: KEEL_SECRET_KEY stays in the host, and
	// the exit token is only ever the fresh per-launch one appended below.
	env := make([]string, 0, len(os.Environ())+len(client.Env))
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "KEEL_SECRET_KEY=") ||
			strings.HasPrefix(entry, desktopExitTokenEnv+"=") {
			continue
		}
		env = append(env, entry)
	}
	// os/exec uses the last duplicate key, so an explicit origin here overrides
	// whatever the parent environment carried.
	cmd.Env = append(env, client.Env...)
	if client.token != "" {
		cmd.Env = append(cmd.Env, desktopExitTokenEnv+"="+client.token)
	}
	return cmd
}

// launchNativeClientObserved starts the tray client and returns its exit
// observation. The desktop host must see the child leave (a tray quit ends
// only the window, and a host with no window is not a product), so the launch
// and the wait live together here. The pid the observation carries is also the
// upgrade path's stop target (upgrade.go's processAlive/endProcess agree with
// this child: one observer, one pid).
func launchNativeClientObserved(client nativeClientLaunch) (*desktopNative, error) {
	return startDesktopNative(client)
}

// nativeStartupSettle bounds how long a freshly launched tray client is watched
// for an exit before the launch counts as a window that opened. The tray client
// reports no "window shown" fact; its only early observable fact is leaving
// before a window exists (a spawn that failed after exec, a broken payload or
// a WebView initialisation that failed). A crash after this window is the
// host's exit supervision: a window was already up. Tests scale it through the
// var.
var nativeStartupSettle = 2 * time.Second

// nativeExitedEarly reports whether launched left within settle and the exit
// error (nil for a clean exit). The launcher writes launched.err before closing
// exited, so the read after <-exited is ordered.
func nativeExitedEarly(launched *desktopNative, settle time.Duration) (bool, error) {
	if launched == nil || launched.exited == nil {
		return false, nil
	}
	timer := time.NewTimer(settle)
	defer timer.Stop()
	select {
	case <-launched.exited:
		return true, launched.err
	case <-timer.C:
		return false, nil
	}
}

// openBrowserNow opens the embedded web client at addr in the system browser.
// Callers that already confirmed readiness use it; openWhenReady waits first.
func openBrowserNow(addr string, stderr io.Writer) {
	url := browserURL(addr)
	if err := openBrowserFunc(url); err != nil {
		fmt.Fprintf(stderr, "keel start: open %s: %v\n", url, err)
	}
}

const (
	// readyTimeout bounds how long a bare `keel start` waits for /v1/ready
	// before the first client launch. On a cold first run runServe binds the
	// listener before store.Open applies the schema but only serves after
	// migrations and assembly, so the endpoint stays unreachable (connection
	// refused before the bind, request timeout after it) well past the old 20s
	// bound; it then became healthy with no window open (issue #24). 90s covers
	// an observed cold start with margin while still being bounded.
	readyTimeout = 90 * time.Second
	// readyRetryTimeout is one more bounded window after readyTimeout. A server
	// that is still starting keeps its pending client instead of being dropped
	// at the primary bound; after both windows the failure is actionable.
	readyRetryTimeout = 30 * time.Second

	// readyPollInterval spaces readiness probes, and readyProbeTimeout bounds
	// one probe: a server that already listens but has not started serving must
	// not block the next poll.
	readyPollInterval = 200 * time.Millisecond
	readyProbeTimeout = 500 * time.Millisecond
)

// readyWindows is the bounded first-run budget: a primary window plus one
// retry window after it.
type readyWindows struct {
	primary time.Duration
	retry   time.Duration
}

// defaultReadyWindows is the production first-run budget.
func defaultReadyWindows() readyWindows {
	return readyWindows{primary: readyTimeout, retry: readyRetryTimeout}
}

// Test seams. Production uses the real budget and effects; tests scale the
// windows and record the launched surface instead of spawning it.
var (
	readyWindowsForLaunch = defaultReadyWindows
	// launchNativeClientFunc is the launch seam. Tests record the launch
	// instead of spawning a process and return a nil observation.
	launchNativeClientFunc = launchNativeClientObserved
	openBrowserFunc        = openBrowser
)

// startNativeClient is the one launch call: start the tray client and report a
// spawn error with the command line the reader can run manually.
func startNativeClient(client nativeClientLaunch, stderr io.Writer) (*desktopNative, error) {
	launched, err := launchNativeClientFunc(client)
	if err != nil {
		fmt.Fprintf(stderr, "keel start: launch native client %s: %v\n", client.Path, err)
	}
	return launched, err
}

// launchNativeWithBrowserFallback waits for readiness, launches the tray
// client and reports a window once it survives the startup settle window. It
// returns immediately after the spawn: the settle observation runs in a
// goroutine so the first-run readiness budget is not extended by the settle
// (review P2). `attach` receives the child only after it survived settle, so
// an early exit is handled here instead of being attached and ending the host
// with no window.
//
// First-start fallback shapes (issue #774): a readiness timeout (reported
// once; the fallback does not run the readiness wait a second time), a spawn
// error, or a child that exits inside the settle window — with an error or
// cleanly, because this host opened the only window it had and a tray client
// leaving before a window is no window. The fallback opens the embedded web
// client in the system browser, the payload the server already serves; it adds
// no wasm runtime to the native client.
//
// The reuse path (openExistingInstance) differs: there a clean exit 0 is the
// successful single-instance forward to an existing window and MUST NOT open a
// browser; only a spawn error or an error exit does.
func launchNativeWithBrowserFallback(ctx context.Context, addr string, client nativeClientLaunch, stderr io.Writer, attach func(*desktopNative), finish func()) bool {
	if !waitForReadyForLaunch(ctx, addr, stderr, "launch "+client.Path+" manually") {
		return false
	}
	launched, err := startNativeClient(client, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "keel start: the native window did not open; opening the web client in the browser\n")
		if ctx.Err() == nil {
			openBrowserNow(addr, stderr)
		}
		return false
	}
	if launched == nil {
		// A launcher seam returned no observation: the launch was recorded but
		// there is nothing to attach or observe. Report the launch finished so
		// the caller's launch wait does not wait out its grace.
		if finish != nil {
			finish()
		}
		return true
	}
	go watchNativeStartup(ctx, addr, launched, stderr, attach, finish)
	return true
}

// watchNativeStartup observes the freshly launched child for nativeStartupSettle
// and either attaches it to the host's exit supervision or, on an early exit,
// opens the browser fallback. It runs off the launch path so the first-run
// readiness wait and launch goroutine are not held for the settle duration;
// finish always runs after the attach/fallback decision so the host's launch
// wait still covers the settle observation.
func watchNativeStartup(ctx context.Context, addr string, launched *desktopNative, stderr io.Writer, attach func(*desktopNative), finish func()) {
	if finish != nil {
		defer finish()
	}
	if exited, exitErr := nativeExitedEarly(launched, nativeStartupSettle); exited {
		if exitErr != nil {
			fmt.Fprintf(stderr, "keel start: native client exited early: %v\n", exitErr)
		} else {
			fmt.Fprintf(stderr, "keel start: native client exited before its window opened\n")
		}
		fmt.Fprintf(stderr, "keel start: the native window did not open; opening the web client in the browser\n")
		if ctx.Err() == nil {
			openBrowserNow(addr, stderr)
		}
		return
	}
	if attach != nil {
		attach(launched)
	}
}

func openWhenReady(ctx context.Context, addr string, stderr io.Writer) {
	url := browserURL(addr)
	if !waitForReadyForLaunch(ctx, addr, stderr, "open "+url+" manually") {
		return
	}
	openBrowserNow(addr, stderr)
}

// readyHTTPClient bounds one readiness probe.
var readyHTTPClient = &http.Client{Timeout: readyProbeTimeout}

// waitForReadyForLaunch keeps a starting server's client pending across a
// first-run budget plus one bounded retry. The readiness endpoint is not
// reachable until runServe finishes migrating and starts serving, so dropping
// the client at the first deadline is what left a healthy first start without
// a window (issue #24).
func waitForReadyForLaunch(ctx context.Context, addr string, stderr io.Writer, manual string) bool {
	windows := readyWindowsForLaunch()
	if ctx.Err() != nil {
		return false
	}
	if probeReady(ctx, addr) {
		return true
	}
	// Only announce the wait when the server was not already ready.
	fmt.Fprintf(stderr, "keel start: waiting for the server to become ready (a first run applies the schema and assembles plugins)\n")
	return waitForReadyWithRetry(ctx, addr, windows, stderr, manual)
}

// waitForReadyWithRetry takes the windows as an argument so tests can exercise
// a slow start and the final failure in milliseconds instead of minutes.
func waitForReadyWithRetry(ctx context.Context, addr string, windows readyWindows, stderr io.Writer, manual string) bool {
	if waitForReady(ctx, addr, windows.primary) {
		return true
	}
	if ctx.Err() != nil {
		return false
	}
	fmt.Fprintf(stderr, "keel start: server is still starting after %s; continuing to wait up to %s\n", windows.primary, windows.retry)
	if waitForReady(ctx, addr, windows.retry) {
		return true
	}
	if ctx.Err() != nil {
		return false
	}
	fmt.Fprintf(stderr, "keel start: server is still not ready after %s; it keeps running - check %s/v1/ready and the log above, then %s\n",
		windows.primary+windows.retry, browserURL(addr), manual)
	return false
}

// waitForReady polls the readiness probe, not liveness: a process that is
// listening but still assembling storage must not receive the client yet.
func waitForReady(ctx context.Context, addr string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if probeReady(ctx, addr) {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		timer := time.NewTimer(readyPollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return false
		case <-timer.C:
		}
	}
}

// probeReady reports whether the readiness endpoint answers 200. Transport
// errors (refused before the listener binds, client timeout while the server
// is not yet serving) are not-ready, never a launch.
func probeReady(ctx context.Context, addr string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, browserURL(addr)+"/v1/ready", nil)
	if err != nil {
		return false
	}
	resp, err := readyHTTPClient.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func browserURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://" + addr
	}
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// localInstanceHome is the /v1/health install identity of the desktop
// product. Empty keeps a multi-tenant deployment from publishing it.
func localInstanceHome(desktop bool) string {
	if !desktop {
		return ""
	}
	return homeID()
}

// localInstanceVersion is the /v1/health version of the desktop product.
func localInstanceVersion(desktop bool) string {
	if !desktop {
		return ""
	}
	return version
}

// localStopFunc wires POST /v1/runtime/stop to the serve drain: the HTTP
// handler begins its shutdown drain, then this asks the owner to close the
// stop channel, which ends runServe through the same drain a SIGTERM uses. A
// non-desktop deployment leaves the route at 501 (a daemon's projects are not
// stopped through a project listener).
func localStopFunc(desktop bool, request func()) func(context.Context, string) error {
	if !desktop || request == nil {
		return nil
	}
	return func(_ context.Context, _ string) error {
		request()
		return nil
	}
}

func openBrowser(url string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", url).Run()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Run()
	default:
		return exec.Command("xdg-open", url).Run()
	}
}
