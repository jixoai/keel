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
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/logsafe"
	"github.com/jixoai/keel/internal/store"
)

// runDefaultCmd is what a double-click (or a bare `keel`) does: on Windows and
// macOS it first registers the app for the current user if needed, then starts
// the product. No arguments, no environment, no terminal input.
func runDefaultCmd(stdout, stderr io.Writer) int {
	if runtime.GOOS == "windows" && hasInstallableAssets() {
		if dir, err := windowsInstallDir(); err == nil {
			target := filepath.Join(dir, "keel.exe")
			exe, _ := os.Executable()
			if !strings.EqualFold(filepath.Clean(exe), filepath.Clean(target)) {
				if _, err := os.Stat(target); err != nil {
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
		noOpen = fs.Bool("no-open", false, "do not open the browser")
	)
	if err := fs.Parse(args); err != nil {
		return 2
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
	opts.Modules = localProductModules()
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
	// A desktop host owns the product's lifetime: the tray "Quit Keel" must end
	// the server, the worker and the native client together. The exit state
	// machine (desktop_shutdown.go) is wired only when this launch has a
	// native client; the browser fallback keeps the legacy "run until
	// signalled" behavior.
	if !*noOpen {
		if client := desktopLaunchFor(runtimeDir, *addr); client != nil {
			token, tree, err := prepareDesktopExit(stderr)
			if err != nil {
				fmt.Fprintf(stderr, "keel start: %v\n", err)
				return 1
			}
			// The exit token reaches the native client through its own
			// environment: never the URL, never disk. The client presents it on
			// POST /v1/runtime/shutdown when the tray quit is chosen.
			client.token = token
			serveCtx, cancelServe := context.WithCancel(context.Background())
			exit := newDesktopExit(desktopExitOptions{
				Token: token,
				Stop:  cancelServe,
				Tree:  tree,
				// The timeout path only: a runServe teardown that ignores its own
				// 15s budget must not leave the host alive.
				Exit: func(code int) { os.Exit(code) },
				Log:  opts.Log,
			})
			opts.DesktopExit = exit.HTTPExit()
			go func() {
				defer exit.LaunchFinished()
				native := launchNativeWhenReady(serveCtx, *addr, *client, stderr)
				if native == nil {
					return
				}
				exit.AttachNative(native)
			}()
			err = runServe(serveCtx, opts)
			exit.ServeReturned(err)
			// Serve can also return without a quit request (SIGTERM/Ctrl-C, an
			// update relaunch, a failed start). Either way the host is going
			// away, so the tray client must not outlive it: a window with no
			// server behind it is the same orphan in the other direction.
			if _, started := exit.Started(); !started {
				exit.Request("serve-returned")
			}
			// Join the pending launch first: a client that finished starting
			// after the exit began must be terminated, not returned past.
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
	}
	// The client waiter is off the startup path but must not outlive the server:
	// cancel it as soon as runServe returns (e.g. an embedding caller or a test).
	waitCtx, stopWaiting := context.WithCancel(context.Background())
	defer stopWaiting()
	if !*noOpen {
		go openWhenReady(waitCtx, *addr, stderr)
	}
	if err := runServe(context.Background(), opts); err != nil {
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

// localProductModules is the bundled product's module graph: identity and
// placement are core modules and must be assembled even though keel start does
// not read a layered project document. Board and superagent stay opt-in.
func localProductModules() deploymentconfig.ModulesConfig {
	return deploymentconfig.ModulesConfig{Identity: true, Placement: true}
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
	// The UI process needs the kernel origin, not the deployment secret. Keep
	// KEEL_SECRET_KEY out even if the parent environment carries it.
	env := make([]string, 0, len(os.Environ())+len(client.Env))
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "KEEL_SECRET_KEY=") {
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
// and the wait live together here.
func launchNativeClientObserved(client nativeClientLaunch) (*desktopNative, error) {
	return startDesktopNative(client)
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

// readyHTTPClient bounds one readiness probe.
var readyHTTPClient = &http.Client{Timeout: readyProbeTimeout}

// launchNativeWhenReady waits for readiness, then launches the tray client and
// returns its exit observation (nil when the launch did not happen). The host
// attaches the observation to its exit supervision.
func launchNativeWhenReady(ctx context.Context, addr string, client nativeClientLaunch, stderr io.Writer) *desktopNative {
	if !waitForReadyForLaunch(ctx, addr, stderr, "launch "+client.Path+" manually") {
		return nil
	}
	launched, err := launchNativeClientFunc(client)
	if err != nil {
		fmt.Fprintf(stderr, "keel start: launch native client %s: %v\n", client.Path, err)
		return nil
	}
	return launched
}

func openWhenReady(ctx context.Context, addr string, stderr io.Writer) {
	url := browserURL(addr)
	if !waitForReadyForLaunch(ctx, addr, stderr, "open "+url+" manually") {
		return
	}
	if err := openBrowserFunc(url); err != nil {
		fmt.Fprintf(stderr, "keel start: open %s: %v\n", url, err)
	}
}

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
