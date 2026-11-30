package pluginhost

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jixoai/keel/internal/pluginregistry"
)

// RestartPolicy controls what a Supervisor does when its process exits
// unexpectedly after a successful start.
type RestartPolicy string

const (
	// RestartNever leaves the plugin failed; the caller must start it again.
	RestartNever RestartPolicy = "never"
	// RestartOnFailure restarts after a nonzero exit or signal. This is the
	// daemon default from the runtime architecture design.
	RestartOnFailure RestartPolicy = "on-failure"
	// RestartAlways restarts after any unexpected exit, including exit code 0.
	RestartAlways RestartPolicy = "always"
)

// State is a Supervisor's observable lifecycle.
type State string

const (
	StateStopped    State = "stopped"
	StateStarting   State = "starting"
	StateReady      State = "ready"
	StateRestarting State = "restarting"
	StateFailed     State = "failed"
)

// Status is a point-in-time supervisor snapshot.
type Status struct {
	PluginID  string   `json:"plugin_id"`
	State     State    `json:"state"`
	PID       int      `json:"pid,omitempty"`
	Restarts  int      `json:"restarts"`
	Endpoint  Endpoint `json:"endpoint"`
	LastError string   `json:"last_error,omitempty"`
	Attached  bool     `json:"attached,omitempty"`
}

// Options configures a process-plugin supervisor.
type Options struct {
	// Manifest is the static declaration. Runtime must be "process".
	Manifest pluginregistry.Manifest
	// StateDir is the stable per-kernel runtime directory (for example a
	// daemon's runtime dir). The plugin's socket/rendezvous/token live under
	// StateDir/<plugin id>. A hot-restarting kernel must pass the same value.
	StateDir string
	// Env is appended to the child environment. It cannot override the
	// KEEL_PLUGIN_* variables the supervisor sets.
	Env []string
	// Restart defaults to RestartOnFailure.
	Restart RestartPolicy
	// RestartBackoff is the delay before one restart attempt. Default 250ms.
	RestartBackoff time.Duration
	// MaxRestarts bounds restarts over this supervisor's lifetime. Zero uses
	// the default (5); a negative value means unlimited.
	MaxRestarts int
	// HandshakeTimeout bounds startup handshakes. Default 5s.
	HandshakeTimeout time.Duration
	// StopTimeout bounds graceful shutdown before the process is killed.
	// Default 5s.
	StopTimeout time.Duration
	// CallTimeout is the default plugin call deadline. Default 30s.
	CallTimeout time.Duration
	// Output receives plugin stdout/stderr. Nil discards it.
	Output io.Writer
	// Logger receives lifecycle events. Nil discards them.
	Logger *slog.Logger
}

// Supervisor owns one process-plugin lifecycle. It is single-use: after Stop
// (or a failed Start), create a new Supervisor. That keeps restart accounting
// and state transitions unambiguous.
type Supervisor struct {
	opts       Options
	rendezvous string
	tokenPath  string

	lifeCtx  context.Context
	cancel   context.CancelFunc
	stopOnce sync.Once
	stopDone chan struct{}
	stopErr  error

	mu         sync.Mutex
	state      State
	started    bool
	attached   bool
	closed     bool
	stopping   bool
	readyOnce  bool
	generation uint64
	token      string
	cmd        *exec.Cmd
	exited     chan struct{}
	client     *Client
	handshake  Handshake
	endpoint   Endpoint
	pid        int
	restarts   int
	lastErr    string
}

// New validates the manifest and prepares the state directory. It does not
// start a process; Start does.
func New(opts Options) (*Supervisor, error) {
	normalized, err := normalizeOptions(opts)
	if err != nil {
		return nil, err
	}
	stateDir, err := filepath.Abs(normalized.StateDir)
	if err != nil {
		return nil, fmt.Errorf("pluginhost: resolve state dir: %w", err)
	}
	normalized.StateDir = stateDir
	dir := pluginDir(stateDir, normalized.Manifest.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("pluginhost: create plugin state dir: %w", err)
	}
	lifeCtx, cancel := context.WithCancel(context.Background())
	return &Supervisor{
		opts:       normalized,
		rendezvous: filepath.Join(dir, rendezvousFileName),
		tokenPath:  filepath.Join(dir, tokenFileName),
		lifeCtx:    lifeCtx,
		cancel:     cancel,
		stopDone:   make(chan struct{}),
		state:      StateStopped,
	}, nil
}

// Start launches the declared process, waits for its rendezvous endpoint and
// verifies the handshake. A live endpoint for the same plugin id is refused
// rather than duplicated; use Attach to adopt an already-running plugin.
func (s *Supervisor) Start(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrClosed
	}
	if s.started {
		s.mu.Unlock()
		return ErrAlreadyStarted
	}
	s.started = true
	s.mu.Unlock()

	resetStarted := func() {
		s.mu.Lock()
		s.started = false
		s.mu.Unlock()
	}
	if err := s.refuseLivePlugin(ctx); err != nil {
		resetStarted()
		return err
	}
	if s.stoppedOrClosed() {
		resetStarted()
		return ErrClosed
	}
	if err := ctx.Err(); err != nil {
		resetStarted()
		return err
	}
	token, err := newToken()
	if err != nil {
		resetStarted()
		return err
	}
	if err := writeToken(s.tokenPath, token); err != nil {
		resetStarted()
		return err
	}
	if s.stoppedOrClosed() {
		_ = os.Remove(s.tokenPath)
		resetStarted()
		return ErrClosed
	}
	if err := ctx.Err(); err != nil {
		_ = os.Remove(s.tokenPath)
		resetStarted()
		return err
	}
	s.mu.Lock()
	s.token = token
	s.generation++
	generation := s.generation
	exited := make(chan struct{})
	s.exited = exited
	s.state = StateStarting
	s.mu.Unlock()

	cmd, err := s.launch(token)
	if err != nil {
		close(exited)
		_ = os.Remove(s.tokenPath)
		s.mu.Lock()
		s.state = StateFailed
		s.lastErr = err.Error()
		s.mu.Unlock()
		return fmt.Errorf("pluginhost: start %q: %w", s.opts.Manifest.ID, err)
	}
	s.mu.Lock()
	s.cmd = cmd
	s.pid = cmd.Process.Pid
	s.mu.Unlock()
	go s.monitor(generation, cmd, exited)

	if err := s.waitReady(ctx, generation, exited, token); err != nil {
		s.killAndWait(cmd, exited)
		s.cleanupFailedStart()
		s.mu.Lock()
		if !s.stopping && !s.closed {
			s.state = StateFailed
			s.lastErr = err.Error()
		}
		s.mu.Unlock()
		return fmt.Errorf("pluginhost: start %q: %w", s.opts.Manifest.ID, err)
	}
	return nil
}

// Attach adopts an already-running plugin process using the same StateDir and
// manifest. It reads the token and rendezvous the previous kernel's supervisor
// left behind, dials and verifies the handshake. The process is not restarted.
//
// A kernel-only restart abandons the old Supervisor (it must not call Stop) and
// calls Attach; the plugin process, which was never a child of the new kernel,
// keeps serving.
//
// An attached Supervisor cannot restart or kill the process; Stop asks it to
// shut down and waits for the endpoint to disappear.
func Attach(ctx context.Context, opts Options) (*Supervisor, error) {
	supervisor, err := New(opts)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*Supervisor, error) {
		supervisor.cancel()
		return nil, err
	}
	token, err := readToken(supervisor.tokenPath)
	if err != nil {
		return fail(err)
	}
	endpoint, err := ReadRendezvous(supervisor.rendezvous)
	if err != nil {
		return fail(err)
	}
	client, err := Dial(ctx, supervisor.opts.Manifest, endpoint, DialOptions{
		Token:            token,
		HandshakeTimeout: supervisor.opts.HandshakeTimeout,
		CallTimeout:      supervisor.opts.CallTimeout,
	})
	if err != nil {
		return fail(err)
	}
	supervisor.mu.Lock()
	supervisor.started = true
	supervisor.attached = true
	supervisor.readyOnce = true
	supervisor.state = StateReady
	supervisor.client = client
	supervisor.handshake = client.Handshake()
	supervisor.endpoint = endpoint
	supervisor.pid = client.PID()
	supervisor.token = token
	supervisor.mu.Unlock()
	return supervisor, nil
}

// Reconnect drops the current client connection (if any) and dials the same
// plugin process again, re-running the handshake. The process is not restarted.
func (s *Supervisor) Reconnect(ctx context.Context) error {
	s.mu.Lock()
	if s.closed || s.stopping {
		s.mu.Unlock()
		return ErrClosed
	}
	endpoint := s.endpoint
	token := s.token
	s.mu.Unlock()
	if endpoint.IsZero() {
		var err error
		endpoint, err = ReadRendezvous(s.rendezvous)
		if err != nil {
			return err
		}
	}
	client, err := Dial(ctx, s.opts.Manifest, endpoint, DialOptions{
		Token:            token,
		HandshakeTimeout: s.opts.HandshakeTimeout,
		CallTimeout:      s.opts.CallTimeout,
	})
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.closed || s.stopping {
		s.mu.Unlock()
		_ = client.Close()
		return ErrClosed
	}
	previous := s.client
	s.client = client
	s.handshake = client.Handshake()
	s.endpoint = endpoint
	s.pid = client.PID()
	s.state = StateReady
	s.lastErr = ""
	s.mu.Unlock()
	if previous != nil {
		_ = previous.Close()
	}
	return nil
}

// Call sends one request through the current client, reconnecting first if the
// previous kernel-side connection was closed. It never retries a call that may
// have executed; see Client.Call and ErrOutcomeUnknown.
func (s *Supervisor) Call(ctx context.Context, method string, params any, opts CallOptions) (Result, error) {
	client, err := s.ensureClient(ctx)
	if err != nil {
		return Result{}, err
	}
	return client.Call(ctx, method, params, opts)
}

// Resolve asks the plugin whether an idempotency key has a stored outcome.
func (s *Supervisor) Resolve(ctx context.Context, key string) (Result, bool, error) {
	client, err := s.ensureClient(ctx)
	if err != nil {
		return Result{}, false, err
	}
	return client.Resolve(ctx, key)
}

// Health checks the protocol, reconnecting first if necessary.
func (s *Supervisor) Health(ctx context.Context) error {
	client, err := s.ensureClient(ctx)
	if err != nil {
		return err
	}
	return client.Health(ctx)
}

// Handshake returns the verified identity of the current process.
func (s *Supervisor) Handshake() Handshake {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.handshake.clone()
}

// PID returns the current plugin process id, or zero.
func (s *Supervisor) PID() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pid
}

// Endpoint returns the last known plugin endpoint.
func (s *Supervisor) Endpoint() Endpoint {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.endpoint
}

// Status returns a snapshot.
func (s *Supervisor) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Status{
		PluginID:  s.opts.Manifest.ID,
		State:     s.state,
		PID:       s.pid,
		Restarts:  s.restarts,
		Endpoint:  s.endpoint,
		LastError: s.lastErr,
		Attached:  s.attached,
	}
}

// Stop asks the plugin to shut down, waits for the process to exit within
// StopTimeout, then kills it. It is idempotent.
func (s *Supervisor) Stop(ctx context.Context) error {
	s.stopOnce.Do(func() {
		s.stopErr = s.performStop(ctx)
		close(s.stopDone)
	})
	select {
	case <-s.stopDone:
		return s.stopErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Supervisor) performStop(ctx context.Context) error {
	s.mu.Lock()
	started := s.started
	ready := s.readyOnce
	s.stopping = true
	s.closed = true
	s.cancel()
	client := s.client
	cmd := s.cmd
	exited := s.exited
	attached := s.attached
	endpoint := s.endpoint
	s.mu.Unlock()

	if !started && client == nil && cmd == nil {
		s.mu.Lock()
		s.state = StateStopped
		s.mu.Unlock()
		return nil
	}

	stopCtx, cancel := context.WithTimeout(ctx, s.opts.StopTimeout)
	defer cancel()
	var stopErr error
	if client != nil {
		// A process that already died returns a transport error here; the
		// process-exit wait below is authoritative.
		_ = client.Shutdown(stopCtx)
		_ = client.Close()
	}
	if attached {
		if err := waitEndpointGone(stopCtx, endpoint); err != nil {
			stopErr = fmt.Errorf("pluginhost: attached plugin did not stop: %w", err)
		}
	} else if cmd != nil && exited != nil {
		if !ready {
			// Startup has no graceful protocol state to drain; kill now.
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		}
		select {
		case <-exited:
		case <-stopCtx.Done():
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			select {
			case <-exited:
			case <-time.After(2 * time.Second):
				stopErr = errors.New("pluginhost: process did not exit after kill")
			}
		}
	}

	s.mu.Lock()
	s.client = nil
	s.cmd = nil
	s.pid = 0
	s.endpoint = Endpoint{}
	s.handshake = Handshake{}
	s.readyOnce = false
	if stopErr != nil {
		s.state = StateFailed
		s.lastErr = stopErr.Error()
	} else {
		s.state = StateStopped
		s.lastErr = ""
	}
	s.mu.Unlock()
	if endpoint.IsZero() {
		if stored, err := ReadRendezvous(s.rendezvous); err == nil {
			endpoint = stored
		}
	}
	if stopErr == nil {
		s.cleanupFiles(endpoint)
	}
	return stopErr
}
func (s *Supervisor) waitReady(ctx context.Context, generation uint64, exited <-chan struct{}, token string) error {
	waitCtx, cancel := context.WithTimeout(ctx, s.opts.HandshakeTimeout)
	defer cancel()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	var last error
	for {
		select {
		case <-exited:
			return s.processExitError(generation)
		case <-waitCtx.Done():
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if last != nil {
				return fmt.Errorf("handshake did not complete within %s: %w", s.opts.HandshakeTimeout, last)
			}
			return fmt.Errorf("handshake did not complete within %s", s.opts.HandshakeTimeout)
		case <-ticker.C:
			endpoint, err := ReadRendezvous(s.rendezvous)
			if err != nil {
				last = err
				continue
			}
			client, err := Dial(waitCtx, s.opts.Manifest, endpoint, DialOptions{
				Token:            token,
				HandshakeTimeout: minDuration(s.opts.HandshakeTimeout, time.Second),
				CallTimeout:      s.opts.CallTimeout,
			})
			if err != nil {
				last = err
				if errors.Is(err, ErrHandshake) {
					return err
				}
				continue
			}
			s.mu.Lock()
			if s.generation != generation || s.cmd == nil || s.stopping || s.closed {
				s.mu.Unlock()
				_ = client.Close()
				return s.processExitError(generation)
			}
			s.client = client
			s.handshake = client.Handshake()
			s.endpoint = endpoint
			s.pid = client.PID()
			s.state = StateReady
			s.readyOnce = true
			s.lastErr = ""
			s.mu.Unlock()
			return nil
		}
	}
}

func (s *Supervisor) monitor(generation uint64, cmd *exec.Cmd, exited chan struct{}) {
	waitErr := cmd.Wait()

	s.mu.Lock()
	if s.generation != generation {
		s.mu.Unlock()
		close(exited)
		return
	}
	client := s.client
	s.client = nil
	s.cmd = nil
	s.pid = 0
	restart := false
	switch {
	case s.stopping || s.closed:
		s.state = StateStopped
		s.lastErr = ""
	case !s.readyOnce:
		s.state = StateFailed
		s.lastErr = describeExit(waitErr)
	default:
		s.lastErr = describeExit(waitErr)
		if s.restartAllowed(waitErr) && !s.restartsExhausted() {
			restart = true
			s.state = StateRestarting
		} else {
			s.state = StateFailed
		}
	}
	s.mu.Unlock()

	if client != nil {
		_ = client.Close()
	}
	close(exited)
	if restart {
		go s.restart(generation)
	}
}

func (s *Supervisor) restart(previousGeneration uint64) {
	select {
	case <-time.After(s.opts.RestartBackoff):
	case <-s.lifeCtx.Done():
		return
	}
	s.mu.Lock()
	if s.stopping || s.closed || s.generation != previousGeneration || s.cmd != nil || s.client != nil {
		s.mu.Unlock()
		return
	}
	s.restarts++
	generation := s.generation + 1
	s.generation = generation
	exited := make(chan struct{})
	s.exited = exited
	s.state = StateStarting
	s.lastErr = ""
	token := s.token
	s.mu.Unlock()

	cmd, err := s.launch(token)
	if err != nil {
		close(exited)
		s.mu.Lock()
		if !s.stopping && !s.closed {
			s.state = StateFailed
			s.lastErr = err.Error()
		}
		s.mu.Unlock()
		return
	}
	s.mu.Lock()
	s.cmd = cmd
	s.pid = cmd.Process.Pid
	s.mu.Unlock()
	go s.monitor(generation, cmd, exited)

	if err := s.waitReady(s.lifeCtx, generation, exited, token); err != nil {
		s.killAndWait(cmd, exited)
		s.mu.Lock()
		if !s.stopping && !s.closed {
			s.state = StateFailed
			s.lastErr = err.Error()
		}
		s.mu.Unlock()
		return
	}
	s.opts.Logger.Info("plugin process restarted", "plugin", s.opts.Manifest.ID, "pid", cmd.Process.Pid, "restarts", s.restarts)
}

func (s *Supervisor) ensureClient(ctx context.Context) (*Client, error) {
	reconnectFailures := 0
	for {
		s.mu.Lock()
		client := s.client
		state := s.state
		closed := s.closed || s.stopping
		attached := s.attached
		s.mu.Unlock()
		if closed {
			return nil, ErrClosed
		}
		if client != nil && !client.Closed() {
			return client, nil
		}
		switch state {
		case StateFailed, StateStopped:
			return nil, fmt.Errorf("%w: state %s", ErrUnavailable, state)
		case StateReady:
			reconnectErr := s.Reconnect(ctx)
			if reconnectErr == nil {
				reconnectFailures = 0
				continue
			}
			reconnectFailures++
			if attached && reconnectFailures >= 3 {
				// An attached supervisor has no process monitor to discover
				// that the plugin died; stop retrying once the endpoint has
				// refused a few handshakes.
				s.mu.Lock()
				if s.state == StateReady && !s.closed && !s.stopping {
					s.state = StateFailed
					s.lastErr = "attached plugin is unreachable: " + reconnectErr.Error()
				}
				s.mu.Unlock()
				return nil, fmt.Errorf("%w: attached plugin is unreachable", ErrUnavailable)
			}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func (s *Supervisor) stoppedOrClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed || s.stopping
}

func (s *Supervisor) refuseLivePlugin(ctx context.Context) error {
	endpoint, err := ReadRendezvous(s.rendezvous)
	if err != nil {
		return nil
	}
	checkCtx, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	conn, err := dialEndpoint(checkCtx, endpoint, 250*time.Millisecond)
	if err != nil {
		return nil // stale endpoint from a dead process
	}
	_ = conn.Close()
	token, err := readToken(s.tokenPath)
	if err != nil {
		return fmt.Errorf("%w: endpoint %s is live but its token is unavailable: %v", ErrExistingProcess, endpoint, err)
	}
	client, err := Dial(checkCtx, s.opts.Manifest, endpoint, DialOptions{
		Token:            token,
		HandshakeTimeout: 500 * time.Millisecond,
		CallTimeout:      500 * time.Millisecond,
	})
	if err == nil {
		_ = client.Close()
		return ErrAlreadyRunning
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fmt.Errorf("%w: %v", ErrExistingProcess, err)
}

func (s *Supervisor) launch(token string) (*exec.Cmd, error) {
	cmd := exec.Command(s.opts.Manifest.Executable, s.opts.Manifest.Args...)
	env := append([]string{}, os.Environ()...)
	env = append(env, s.opts.Env...)
	env = append(env,
		EnvPluginID+"="+s.opts.Manifest.ID,
		EnvPluginVersion+"="+s.opts.Manifest.Version,
		EnvPluginCapabilities+"="+strings.Join(s.opts.Manifest.Capabilities, ","),
		EnvRendezvous+"="+s.rendezvous,
		EnvToken+"="+token,
	)
	cmd.Env = env
	cmd.Stdout = s.opts.Output
	cmd.Stderr = s.opts.Output
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("launch %q: %w", s.opts.Manifest.Executable, err)
	}
	return cmd, nil
}

func (s *Supervisor) killAndWait(cmd *exec.Cmd, exited <-chan struct{}) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	if exited == nil {
		return
	}
	select {
	case <-exited:
	case <-time.After(2 * time.Second):
	}
}

func (s *Supervisor) restartAllowed(waitErr error) bool {
	switch s.opts.Restart {
	case RestartAlways:
		return true
	case RestartOnFailure:
		return waitErr != nil
	default:
		return false
	}
}

func (s *Supervisor) restartsExhausted() bool {
	if s.opts.MaxRestarts < 0 {
		return false
	}
	return s.restarts >= s.opts.MaxRestarts
}

func (s *Supervisor) processExitError(generation uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.generation == generation && s.lastErr != "" {
		return errors.New(s.lastErr)
	}
	return errors.New("plugin process exited during startup")
}

func (s *Supervisor) cleanupFiles(endpoint Endpoint) {
	removeRendezvousIfCurrent(s.rendezvous, endpoint)
	_ = os.Remove(s.tokenPath)
	if endpoint.Network == "unix" && endpoint.Address != "" {
		_ = os.Remove(endpoint.Address)
	}
}

// cleanupFailedStart removes the artifacts of a spawn that never became ready.
// Callers have already killed and reaped the process.
func (s *Supervisor) cleanupFailedStart() {
	endpoint, err := ReadRendezvous(s.rendezvous)
	if err == nil {
		s.cleanupFiles(endpoint)
		return
	}
	_ = os.Remove(s.tokenPath)
}

func normalizeOptions(opts Options) (Options, error) {
	if err := opts.Manifest.Validate(); err != nil {
		return Options{}, err
	}
	if opts.Manifest.Runtime != pluginregistry.RuntimeProcess {
		return Options{}, fmt.Errorf("pluginhost: plugin %q runtime %q is not %q", opts.Manifest.ID, opts.Manifest.Runtime, pluginregistry.RuntimeProcess)
	}
	if strings.TrimSpace(opts.StateDir) == "" {
		return Options{}, errors.New("pluginhost: a stable StateDir is required for a process plugin")
	}
	switch opts.Restart {
	case "":
		opts.Restart = RestartOnFailure
	case RestartNever, RestartOnFailure, RestartAlways:
	default:
		return Options{}, fmt.Errorf("pluginhost: restart policy %q is not %q, %q or %q", opts.Restart, RestartNever, RestartOnFailure, RestartAlways)
	}
	if opts.RestartBackoff <= 0 {
		opts.RestartBackoff = 250 * time.Millisecond
	}
	if opts.MaxRestarts == 0 {
		opts.MaxRestarts = 5
	}
	if opts.HandshakeTimeout <= 0 {
		opts.HandshakeTimeout = defaultHandshakeTimeout
	}
	if opts.StopTimeout <= 0 {
		opts.StopTimeout = 5 * time.Second
	}
	if opts.CallTimeout <= 0 {
		opts.CallTimeout = defaultCallTimeout
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return opts, nil
}

func describeExit(waitErr error) string {
	if waitErr == nil {
		return "plugin process exited"
	}
	return "plugin process exited: " + waitErr.Error()
}

func waitEndpointGone(ctx context.Context, endpoint Endpoint) error {
	if endpoint.IsZero() {
		return nil
	}
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		conn, err := net.DialTimeout(endpoint.Network, endpoint.Address, 100*time.Millisecond)
		if err != nil {
			return nil
		}
		_ = conn.Close()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func minDuration(left, right time.Duration) time.Duration {
	if left < right {
		return left
	}
	return right
}
