// In-place upgrade of the local product: the path a downloaded binary takes
// when the same KEEL_HOME already serves its address.
//
// The rule is the in-app update's rule: never replace the runtime under a
// running instance. A new binary first finds the running server through
// /v1/health (the one fact source the process already publishes), asks the
// reader, stops the instance through the runtime control surface (or, for an
// older peer that has no such route, through the pid health reports), waits
// for the process and port to be released, and only then installs. `--yes`
// skips the question; a non-interactive run without it refuses and prints the
// manual sequence instead of destroying a live instance.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// upgradeState is the five-state vocabulary this path reports. Command output
// and the native dialog (a host without a terminal) use the same words.
type upgradeState string

const (
	stateRunning     upgradeState = "running"
	stateWaitingExit upgradeState = "waiting-for-exit"
	stateInstalling  upgradeState = "installing"
	stateSuccess     upgradeState = "success"
	stateFailedRetry upgradeState = "failed-retryable"

	upgradeStopTimeout = 30 * time.Second
	upgradeExitPoll    = 200 * time.Millisecond
)

// instanceInfo is what /v1/health says about the process behind an address.
type instanceInfo struct {
	PID      int
	HomeID   string
	Version  string
	Draining bool
}

// Test seams. Production uses the real probes and effects; tests drive the
// whole flow (detect → confirm → stop → wait → install) in one process.
var (
	probeInstanceFunc    = probeInstance
	stopInstanceFunc     = stopInstance
	waitInstanceExitFunc = waitInstanceExit
	terminalActiveFunc   = terminalActive
	// processAliveFunc is the pid liveness probe. A test that hosts the
	// instance inside its own process (httptest) overrides it, because there
	// the reported pid is the test binary's.
	processAliveFunc = processAlive
	// endProcessFunc is the terminate seam: a test asserts a refused credential
	// and a changed pid never reach it.
	endProcessFunc = endProcess
	// requestStopFunc is the stop-route seam: a test drives the status mapping
	// and the pid-fallback guards without a listener.
	requestStopFunc    = requestStop
	confirmUpgradeFunc = confirmUpgrade
	notifyFailureFunc  = notifyFailure
	installRuntimeFunc = ensureRuntime
	// desktopLaunchFunc resolves the native window for the reuse path. A test
	// substitutes a client so the launch-failure fallback is deterministic on
	// hosts without a packaged native payload.
	desktopLaunchFunc = desktopLaunchFor
)

// upgradeReporter writes each state once, in the same words a terminal reader
// or a native dialog would see.
type upgradeReporter struct {
	stderr io.Writer
}

func (r upgradeReporter) emit(state upgradeState, format string, args ...any) string {
	detail := fmt.Sprintf(format, args...)
	line := fmt.Sprintf("keel start: %s: %s", state, detail)
	fmt.Fprintf(r.stderr, "%s\n", line)
	return line
}

// running reports an instance already serving the address.
func (r upgradeReporter) running(info instanceInfo, addr string) string {
	return r.emit(stateRunning, "Keel %s (pid %d) is already running at %s", displayVersion(info.Version), info.PID, addr)
}

// waiting reports that the old instance was asked to stop and is draining.
func (r upgradeReporter) waiting(pid int) string {
	return r.emit(stateWaitingExit, "asked the running Keel (pid %d) to stop; waiting for the process and the port to be released", pid)
}

// installing reports the runtime replacement.
func (r upgradeReporter) installing(ver string) string {
	return r.emit(stateInstalling, "installing the runtime for Keel %s", ver)
}

// success reports the replacement completed and this build takes over.
func (r upgradeReporter) success(root string) string {
	return r.emit(stateSuccess, "runtime installed at %s; starting Keel %s", root, version)
}

// failed reports an actionable failure: the old instance/runtime is untouched
// or preserved, and the named command retries the same path.
func (r upgradeReporter) failed(err error) string {
	return r.emit(stateFailedRetry, "%v", err)
}

// displayVersion maps an empty version (an older peer that predates these
// fields) to a readable marker instead of an empty string.
func displayVersion(v string) string {
	if strings.TrimSpace(v) == "" {
		return "(version not reported)"
	}
	return v
}

// homeID is the stable identity of one install: the absolute, cleaned
// KEEL_HOME. Windows compares case-insensitively because its filesystem does.
func homeID() string {
	home := strings.TrimSpace(keelHome())
	if home == "" {
		return ""
	}
	abs, err := filepath.Abs(home)
	if err != nil {
		abs = home
	}
	abs = filepath.Clean(abs)
	if runtime.GOOS == "windows" {
		return strings.ToLower(abs)
	}
	return abs
}

// probeInstance asks /v1/health who is behind addr. It returns false when
// nothing answers (refused, non-200, or a body that is not a Keel health
// report). The client has no proxy so an inherited HTTP_PROXY never routes a
// loopback probe somewhere else.
func probeInstance(addr string) (instanceInfo, bool) {
	client := &http.Client{Timeout: 1200 * time.Millisecond, Transport: &http.Transport{Proxy: nil}}
	resp, err := client.Get(browserURL(addr) + "/v1/health")
	if err != nil {
		return instanceInfo{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return instanceInfo{}, false
	}
	var body struct {
		OK       bool   `json:"ok"`
		PID      int    `json:"pid"`
		HomeID   string `json:"homeId"`
		Version  string `json:"version"`
		Draining bool   `json:"draining"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil || !body.OK {
		return instanceInfo{}, false
	}
	info := instanceInfo{PID: body.PID, HomeID: normalizeHomeID(body.HomeID), Version: strings.TrimSpace(body.Version), Draining: body.Draining}
	return info, true
}

// normalizeHomeID compares home identities the way this platform does.
func normalizeHomeID(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if runtime.GOOS == "windows" {
		return strings.ToLower(filepath.Clean(raw))
	}
	return raw
}

// stopInstance asks the running instance to exit. It prefers the runtime
// control route (a graceful shutdown drain), and falls back to the pid the
// health endpoint reports for an older peer that does not serve the route.
// The fallback is still local and same-user: on Unix it is SIGTERM, which the
// server already treats as its graceful path; Windows has no console signal
// for a detached process, so the pid is ended (the event ledger is crash-safe
// and the next start recovers).
//
// Two refusals must never escalate to a signal:
//
//   - a peer that answered 401/403 refused this caller's credential. Killing
//     its pid would bypass exactly the check that just said no. The reader is
//     told to stop it from the tray instead.
//   - a peer whose health no longer answers the SAME pid at the moment of the
//     kill has moved (or the pid was recycled). Killing the recorded number
//     would hit a stranger, so the fallback re-probes first and gives up when
//     the identity changed.
func stopInstance(addr string, info instanceInfo) error {
	err := requestStopFunc(addr)
	if err == nil {
		return nil
	}
	if errors.Is(err, errStopNotPermitted) {
		return fmt.Errorf("%v; it requires a credential this command does not carry, so it will not be killed. Close it from the tray (退出 Keel) or set KEEL_ADMIN_KEY to its operator key, then run `keel start` again", err)
	}
	if !errors.Is(err, errStopRouteUnavailable) {
		return err
	}
	if info.PID <= 0 {
		return fmt.Errorf("%v, and it reports no pid; close it from the tray (退出 Keel), then run `keel start` again", err)
	}
	// The pid fallback ends a process this command did not start, so it must
	// prove the pid is local AND is the process serving this address:
	//   - the address must be loopback. health's pid is the peer's pid, so an
	//     --addr pointing at another machine would otherwise SIGTERM a same-
	//     numbered local stranger.
	//   - when the peer reports a homeId, it must be THIS install's. A peer that
	//     reports another install is not ours to stop.
	//   - a peer that reports NO homeId predates the field (all releases up to
	//     0.11.0). That is the exact upgrade #74 exists for, so it is not a
	//     refusal by itself: it must instead be proven by the listener fact,
	//     "the process listening on this loopback address is the pid health
	//     reported". Without that proof nothing is killed.
	if !loopbackAddr(addr) {
		return fmt.Errorf("%v; %s is not a loopback address, so its reported pid is on another host and cannot be checked locally. Stop it from that host's tray (退出 Keel), or run `keel start` there", err, addr)
	}
	mine := homeID()
	hasHome := info.HomeID != "" && mine != ""
	if hasHome && normalizeHomeID(info.HomeID) != normalizeHomeID(mine) {
		return fmt.Errorf("%v; the instance at %s belongs to a different KEEL_HOME (%s), refusing to stop it. Close it from the tray (退出 Keel) there", err, addr, info.HomeID)
	}
	// The pid was reported by an earlier health answer; confirm the same pid
	// still answers before ending it, so a process that exited and had its pid
	// recycled between the probe and this kill is never hit. For a pre-homeId
	// peer there is no home to re-check, so the listener proof below carries it.
	current, ok := probeInstanceFunc(addr)
	if !ok || current.PID != info.PID {
		return fmt.Errorf("the instance at %s changed identity before it could be stopped (health now reports pid %d); nothing was killed, run `keel start` again", addr, current.PID)
	}
	if !hasHome {
		// Pre-homeId peer: the only remaining proof is that the reported pid is
		// the process actually listening on this address.
		owner, proved := listenerPIDFunc(addr)
		if !proved || owner != info.PID {
			return fmt.Errorf("%v; the running Keel reports no homeId (an older release) and its pid %d could not be proven to be the process listening on %s; nothing was killed. Close it from the tray (退出 Keel), then run `keel start` again", err, info.PID, addr)
		}
	}
	if err := endProcessFunc(info.PID); err != nil {
		return fmt.Errorf("stop pid %d: %w; close it from the tray (退出 Keel), then run `keel start` again", info.PID, err)
	}
	return nil
}

// listenerPIDFunc resolves the pid of the process listening on addr, and
// whether the platform can answer that question at all. It is the pre-homeId
// peer's proof: the pid health reported must be the process serving the
// address, so a recycled number or a stranger cannot be hit.
var listenerPIDFunc = listenerPID

// loopbackAddr reports whether addr reaches only the loopback interface, which
// is the precondition for trusting a pid a peer reported: the pid is then a
// process on this host.
//
// It accepts everything browserURL treats as local, because that is the address
// the caller actually probes: a literal loopback IP, "localhost", and a
// wildcard bind ("" / 0.0.0.0 / :: / [::]) which browserURL maps to 127.0.0.1.
// Anything else (another name, a LAN or public IP) is refused.
func loopbackAddr(addr string) bool {
	addr = strings.TrimSpace(addr)
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	host = strings.Trim(strings.TrimSpace(host), "[]")
	switch host {
	case "", "0.0.0.0", "::", "localhost":
		return true
	}
	ip := net.ParseIP(host)
	// A wildcard IPv6 literal splits as "[::]" and can arrive with brackets.
	if ip != nil && ip.IsUnspecified() {
		return true
	}
	return ip != nil && ip.IsLoopback()
}

var (
	errStopRouteUnavailable = errors.New("the running Keel has no runtime stop route")
	errStopNotPermitted     = errors.New("the running Keel refused the stop request")
)

// requestStop posts the graceful stop. Authentication reuses the operator
// contract: KEEL_ADMIN_KEY when set, otherwise a loopback local-only desktop
// instance accepts the request (the handler decides; this call forwards the
// key when it exists).
func requestStop(addr string) error {
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil}}
	req, err := http.NewRequest(http.MethodPost, browserURL(addr)+"/v1/runtime/stop", strings.NewReader(`{"reason":"upgrade"}`))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if key := strings.TrimSpace(os.Getenv("KEEL_ADMIN_KEY")); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("stop request: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		// No route, or a route this older peer cannot serve: the pid health
		// reported is the fallback (subject to stopInstance's loopback and
		// same-home proof). A gate that never heard of the route answers 404.
		return errStopRouteUnavailable
	case http.StatusServiceUnavailable:
		// 503 is NOT "no route": requireAdmin answers it when KEEL_ADMIN_KEY is
		// unset, i.e. a serve/daemon deployment the spec says must refuse. It
		// says nothing about whether a pid may be ended, so it must not reach
		// the pid fallback.
		return fmt.Errorf("stop request: the running Keel answered 503 (its operator API is disabled); set KEEL_ADMIN_KEY or close it from the tray (退出 Keel)")
	case http.StatusUnauthorized, http.StatusForbidden:
		return errStopNotPermitted
	default:
		return fmt.Errorf("stop request: %s", resp.Status)
	}
}

// waitInstanceExit blocks until the instance is gone: its health probe stops
// answering, its pid is dead and the address no longer accepts connections.
// A timeout returns a diagnosable error naming the pid.
//
// Death of the pid is latched: a pid that was observed dead cannot become the
// same process again, and re-reading it later could see a recycled pid
// (another process that took the number) and stall the whole 30s budget on a
// stranger. Health and the port stay live checks, because both can be taken
// by the next process.
func waitInstanceExit(addr string, info instanceInfo, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	pidDead := info.PID <= 0
	for {
		gone := true
		if _, ok := probeInstanceFunc(addr); ok {
			gone = false
		}
		if gone && !pidDead && processAliveFunc(info.PID) {
			gone = false
		}
		if gone && !pidDead {
			pidDead = true
		}
		if gone {
			if conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond); err == nil {
				_ = conn.Close()
				gone = false
			}
		}
		if gone {
			return nil
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("the running Keel (pid %d) did not exit within %s; close it from the tray (退出 Keel) or end pid %d, then run `keel start` again",
				info.PID, timeout, info.PID)
		}
		time.Sleep(upgradeExitPoll)
	}
}

// terminalActive reports whether this process has an interactive stdin. A
// double-click or a redirected command has none, which makes "ask before
// destroying a live instance" fail closed there.
func terminalActive() bool {
	info, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// confirmUpgrade asks whether to stop the running instance and install this
// build's runtime. A terminal gets a y/N prompt defaulting to no; a host
// without a terminal gets the native dialog with the same text. A host that
// can do neither refuses.
func confirmUpgrade(info instanceInfo, addr string) (bool, error) {
	question := fmt.Sprintf("Keel %s (pid %d) is already running at %s.\n\nThis download can only install after that instance stops. Its window closes, and the new version starts immediately after the install. The ledger is unaffected.\n\nStop the running Keel and install now?",
		displayVersion(info.Version), info.PID, addr)
	if terminalActiveFunc() {
		fmt.Fprintf(os.Stderr, "%s\n[y/N] ", question)
		var answer string
		if _, err := fmt.Fscan(os.Stdin, &answer); err != nil {
			return false, nil
		}
		switch strings.ToLower(strings.TrimSpace(answer)) {
		case "y", "yes":
			return true, nil
		}
		return false, nil
	}
	return nativeConfirm("Keel", question, false)
}

// notifyFailure shows a failure to a reader that may have no terminal. A
// terminal reader already got the printed state line.
func notifyFailure(text string) {
	if terminalActiveFunc() {
		return
	}
	nativeConfirm("Keel could not finish the upgrade", text, true)
}

// handleRunningInstance is the preflight `keel start` runs before it touches
// the runtime directory. exit is the process code; handled=true means the
// start must not continue (reuse, decline or a reported failure).
//
// Decision order:
//  1. no instance answers → not handled (normal first start).
//  2. an instance answers and this build's runtime is already installed →
//     reuse it: report running, open the existing UI, install nothing.
//  3. an instance answers for a different KEEL_HOME → refuse; it is not ours.
//  4. the runtime must be replaced → confirm, stop, wait for the release, then
//     let the caller install and start.
func handleRunningInstance(addr string, assumeYes, noOpen bool, stdout, stderr io.Writer) (exit int, handled bool) {
	reporter := upgradeReporter{stderr: stderr}
	info, running := probeInstanceFunc(addr)
	if !running {
		return 0, false
	}
	reporter.running(info, addr)
	if mine := homeID(); info.HomeID != "" && mine != "" && info.HomeID != mine {
		reporter.failed(fmt.Errorf("the Keel at %s serves a different KEEL_HOME (%s); stop it there (tray 退出 Keel) or choose another address with `--addr`", addr, info.HomeID))
		return 1, true
	}
	// A host in its teardown drain is not reusable: its client is quitting and
	// its window is gone. Reusing it launched a new client that forwarded into
	// the dying instance and exited, so a relaunch right after 退出 Keel showed
	// nothing (issue #774). Wait for the drain to finish, then continue the
	// normal first start on the freed port.
	if info.Draining {
		// The host's ordered teardown has its own budget (desktopStopGrace);
		// wait for its full bound so a drain with an in-flight run or a
		// background job is not reported as a timeout just because the
		// generic 30s upgrade wait is shorter.
		fmt.Fprintf(stderr, "keel start: the Keel at %s is shutting down; waiting for it to exit before starting\n", addr)
		if err := waitInstanceExitFunc(addr, info, desktopStopGrace); err != nil {
			notifyFailureFunc(reporter.failed(err))
			return 1, true
		}
		fmt.Fprintf(stderr, "keel start: the shutting-down Keel exited; starting a fresh instance\n")
		return 0, false
	}
	if runtimeReadyForPayload() {
		fmt.Fprintf(stderr, "keel start: the runtime for Keel %s is already installed and in use; nothing to install\n", version)
		if !noOpen {
			openExistingInstance(addr, stderr)
		}
		return 0, true
	}
	mustConfirm := !assumeYes
	if mustConfirm {
		if !terminalActiveFunc() {
			msg := fmt.Sprintf("Keel %s is running at %s.\n\nThis download can only install after that instance stops.\n\nClose it from the tray (退出 Keel) and run this download again, or start it with --yes to stop the running Keel and install automatically.", displayVersion(info.Version), addr)
			notifyFailureFunc(reporter.failed(fmt.Errorf("a Keel instance is running at %s and replacing its runtime needs confirmation; rerun with `keel start --yes`, or stop it yourself (tray 退出 Keel) and run `keel start` again", addr)) + "\n\n" + msg)
			return 1, true
		}
		ok, err := confirmUpgradeFunc(info, addr)
		if err != nil {
			reporter.failed(fmt.Errorf("confirmation: %w", err))
			return 1, true
		}
		if !ok {
			fmt.Fprintf(stderr, "keel start: declined; the running Keel and its runtime are unchanged\n")
			return 0, true
		}
	}
	reporter.waiting(info.PID)
	if err := stopInstanceFunc(addr, info); err != nil {
		notifyFailureFunc(reporter.failed(err))
		return 1, true
	}
	if err := waitInstanceExitFunc(addr, info, upgradeStopTimeout); err != nil {
		notifyFailureFunc(reporter.failed(err))
		return 1, true
	}
	// The client the old server launched shares the runtime directory; after a
	// hard stop it can outlive the server briefly. End the remaining holders so
	// the install does not fight a lock the wait above cannot see.
	releaseRuntimeDirHolders()
	reporter.installing(version)
	root, err := installRuntimeFunc(stderr)
	if err != nil {
		notifyFailureFunc(reporter.failed(installFailure(err)))
		return 1, true
	}
	reporter.success(root)
	return 0, false
}

// openExistingInstance opens the already-running product (native client first,
// browser fallback) without starting a second server.
func openExistingInstance(addr string, stderr io.Writer) {
	if client := desktopLaunchFunc(runtimeRoot(), addr); client != nil {
		// The reuse path opens a window on the instance that is already serving;
		// it starts no second server, so the launched child is not supervised
		// here (the instance it points at owns its own teardown).
		launched, err := launchNativeClientFunc(*client)
		if err != nil {
			// No window opened: fall back to the browser the embedded web
			// client serves, instead of leaving the reuse path silent.
			fmt.Fprintf(stderr, "keel start: launch native client %s: %v\n", client.Path, err)
			if err := openBrowserFunc(browserURL(addr)); err != nil {
				fmt.Fprintf(stderr, "keel start: open %s: %v\n", browserURL(addr), err)
			}
		} else if launched != nil {
			// Nothing supervises this child in this process: the running
			// instance keeps owning the product, so its exit is not a host
			// trigger here. The launcher already runs cmd.Wait in its own
			// goroutine (startDesktopNative), so this must NOT Wait again (a
			// second Wait is an error and races the first); join the observation
			// channel only, and only transiently, so the process is reaped by
			// that same goroutine.
			if launched.exited != nil {
				select {
				case <-launched.exited:
					// The child left at once with an error: it opened no window
					// (a broken client payload, a launch that failed before the
					// window). Fall back to the browser the embedded web client
					// serves rather than leaving the reuse path silent (#774).
					if launched.err != nil {
						fmt.Fprintf(stderr, "keel start: native client exited early: %v\n", launched.err)
						if err := openBrowserFunc(browserURL(addr)); err != nil {
							fmt.Fprintf(stderr, "keel start: open %s: %v\n", browserURL(addr), err)
						}
					}
				case <-time.After(50 * time.Millisecond):
					// Still running: that is the normal case (a window the reader
					// keeps open). The launcher's goroutine reaps it when it ends.
				}
			}
		}
		return
	}
	if err := openBrowserFunc(browserURL(addr)); err != nil {
		fmt.Fprintf(stderr, "keel start: open %s: %v\n", browserURL(addr), err)
	}
}

// installFailure turns a runtime-directory lock into the actionable text the
// issue asks for: which file is held and by which pid, that the old runtime is
// still in place, and that rerunning the command continues from this state.
func installFailure(err error) error {
	var locked *runtimeLockedError
	if !errors.As(err, &locked) {
		return err
	}
	if len(locked.Holders) == 0 {
		return fmt.Errorf("%v\n\n  The old runtime is still in place and usable. Close any Keel window/app that still uses it, then run `keel start` again to continue the install.", locked)
	}
	parts := make([]string, 0, len(locked.Holders))
	for _, holder := range locked.Holders {
		parts = append(parts, fmt.Sprintf("pid %d (%s)", holder.PID, holder.Path))
	}
	return fmt.Errorf("%v\n\n  Held by: %s\n  The old runtime is still in place and usable; the previous version stays available for rollback. Close that process (tray 退出 Keel) or end it, then run `keel start` again to continue the install.",
		locked, strings.Join(parts, "; "))
}

// runtimeReadyForPayload reports whether the extracted/installed runtime
// already matches THIS binary's embedded payload. It is read-only: a probe
// never extracts, so a running instance is never disturbed by the check.
func runtimeReadyForPayload() bool {
	if _, ok := installedResources(); ok {
		return true
	}
	if !hasEmbeddedWeb() && !hasEmbeddedNativeClient() {
		return true
	}
	root := runtimeRoot()
	if root == "" {
		return false
	}
	if want := webSignature(); want != "" {
		got, err := os.ReadFile(filepath.Join(root, runtimeMarker))
		if err != nil || strings.TrimSpace(string(got)) != want || !isDir(filepath.Join(root, "web")) {
			return false
		}
	}
	if want := nativeClientSignature(); want != "" {
		got, err := os.ReadFile(filepath.Join(root, clientMarker))
		if err != nil || strings.TrimSpace(string(got)) != want || !nativeClientAppPresent(nativeClientPayloadDir(root)) {
			return false
		}
	}
	return true
}

// releaseRuntimeDirHolders ends the processes that still hold files under the
// runtime directory (the native client after a server stop). Platforms that
// cannot map files to processes return no holders, and the bounded rename
// retry covers a transient release instead.
//
// This is the one place the upgrade ends a process it did not start, so the
// guard is explicit: only a holder whose image lives under this install's own
// runtime root, that is not this process, and that is confirmed alive by a
// second look immediately before the terminate, is ended. A holder that
// vanished or was replaced between the snapshot and the kill is skipped rather
// than hit.
func releaseRuntimeDirHolders() {
	if runtimeReadyForPayload() {
		return
	}
	root := runtimeRoot()
	if root == "" {
		return
	}
	for _, holder := range runtimeDirHolders(root) {
		if holder.PID <= 0 || holder.PID == os.Getpid() {
			continue
		}
		if !runtimeRootContains(root, holder.Path) {
			// A process whose image is not under OUR runtime root is not the
			// holder this release may end: it belongs to another install or is
			// unrelated evidence.
			continue
		}
		if !processAliveFunc(holder.PID) {
			continue
		}
		_ = endProcessFunc(holder.PID)
	}
}

// runtimeRootContains reports whether path is inside root. It mirrors the
// platform's path comparison (Windows compares case-insensitively) and never
// matches on a bare string prefix, so a sibling directory with the same name
// prefix is not treated as a holder.
//
// Both sides are made absolute first: KEEL_HOME may arrive relative, while the
// image paths a platform scan reports are always fully qualified. A non-empty
// root that cannot be resolved is a refusal, not a fallback: the guard decides
// whether a process may be ended, so an unknown root must not match anything.
func runtimeRootContains(root, path string) bool {
	root, path = strings.TrimSpace(root), strings.TrimSpace(path)
	if root == "" || path == "" {
		return false
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	root, path = filepath.Clean(absRoot), filepath.Clean(absPath)
	if runtime.GOOS == "windows" {
		root, path = strings.ToLower(root), strings.ToLower(path)
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// `keel stop`: the same stop contract the upgrade path uses, for an operator
// or script that wants the desktop instance gone without replacing the binary.
func runStopCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("keel stop", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", envOr("KEEL_SERVE_ADDR", defaultServeAddr), "address of the running Keel")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	reporter := upgradeReporter{stderr: stderr}
	info, running := probeInstanceFunc(*addr)
	if !running {
		fmt.Fprintf(stdout, "keel stop: no Keel answers at %s; nothing to stop\n", *addr)
		return 0
	}
	reporter.running(info, *addr)
	if mine := homeID(); info.HomeID != "" && mine != "" && info.HomeID != mine {
		reporter.failed(fmt.Errorf("the Keel at %s serves a different KEEL_HOME (%s); refusing to stop it", *addr, info.HomeID))
		return 1
	}
	reporter.waiting(info.PID)
	if err := stopInstanceFunc(*addr, info); err != nil {
		reporter.failed(err)
		return 1
	}
	if err := waitInstanceExitFunc(*addr, info, upgradeStopTimeout); err != nil {
		reporter.failed(err)
		return 1
	}
	releaseRuntimeDirHolders()
	fmt.Fprintf(stdout, "keel stop: stopped Keel at %s\n", *addr)
	return 0
}
