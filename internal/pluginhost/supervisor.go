package pluginhost

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	StateDetached   State = "detached"
)

// Status is a point-in-time supervisor snapshot.
type Status struct {
	PluginID  string   `json:"plugin_id"`
	State     State    `json:"state"`
	PID       int      `json:"pid,omitempty"`
	RunID     string   `json:"run_id,omitempty"`
	Restarts  int      `json:"restarts"`
	Endpoint  Endpoint `json:"endpoint"`
	LastError string   `json:"last_error,omitempty"`
	Attached  bool     `json:"attached,omitempty"`
	Detached  bool     `json:"detached,omitempty"`
}

// Options configures a process-plugin supervisor.
type Options struct {
	// Manifest is the static declaration. Runtime must be "process".
	Manifest pluginregistry.Manifest
	// StateDir is the stable per-kernel runtime directory (for example a
	// daemon's runtime dir). The plugin's socket/rendezvous/token/lock live
	// under StateDir/<plugin id>. A hot-restarting owner must pass the same
	// value.
	StateDir string
	// Env is appended to the child environment after the minimal allowlist.
	// It cannot override the KEEL_PLUGIN_* variables the supervisor sets.
	Env []string
	// Dir is the plugin process working directory. Default: the plugin state
	// directory. It must be an existing directory.
	Dir string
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
	// Output receives plugin stdout/stderr. Nil discards it. A non-nil value
	// must be a durable regular file owned by the daemon; an anonymous pipe is
	// refused because a parent exit would deliver EPIPE to a surviving plugin.
	Output *os.File
	// Logger receives lifecycle events. Nil discards them.
	Logger *slog.Logger
}

// Supervisor owns one process-plugin lifecycle in the daemon. It is single-use:
// after Stop, Detach (or a failed Start), create a new Supervisor.
//
// A kernel must not construct a Supervisor and must not call Stop: kernel
// traffic uses a dial-only Session. A kernel-only restart closes its sessions;
// the daemon-owned Supervisor keeps the plugin process and lock, and the new
// kernel dials again.
type Supervisor struct {
	opts       Options
	dir        string
	rendezvous string
	tokenPath  string
	lockPath   string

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
	detached   bool
	readyOnce  bool
	generation uint64
	token      string
	runID      string
	lock       *fileLock
	cmd        *exec.Cmd
	exited     chan struct{}
	client     *Client
	handshake  Handshake
	endpoint   Endpoint
	pid        int
	restarts   int
	lastErr    string
}

// New validates the manifest, secures the state directory and prepares the
// supervisor. It does not start a process or take the ownership lock.
func New(opts Options) (*Supervisor, error) {
	normalized, err := normalizeOptions(opts)
	if err != nil {
		return nil, err
	}
	stateDir, err := filepath.Abs(normalized.StateDir)
	if err != nil {
		return nil, fmt.Errorf("pluginhost: resolve state dir: %w", err)
	}
	if err := ensureSecureDir(stateDir); err != nil {
		return nil, err
	}
	normalized.StateDir = stateDir
	dir := pluginDir(stateDir, normalized.Manifest.ID)
	if err := ensureSecureDir(dir); err != nil {
		return nil, err
	}
	workDir := normalized.Dir
	if workDir == "" {
		workDir = dir
	} else {
		workDir, err = filepath.Abs(workDir)
		if err != nil {
			return nil, fmt.Errorf("pluginhost: resolve plugin working directory: %w", err)
		}
		info, statErr := os.Stat(workDir)
		if statErr != nil {
			return nil, fmt.Errorf("pluginhost: plugin working directory: %w", statErr)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("pluginhost: plugin working directory %s is not a directory", workDir)
		}
	}
	normalized.Dir = workDir
	lifeCtx, cancel := context.WithCancel(context.Background())
	return &Supervisor{
		opts:       normalized,
		dir:        dir,
		rendezvous: filepath.Join(dir, rendezvousFileName),
		tokenPath:  filepath.Join(dir, tokenFileName),
		lockPath:   filepath.Join(dir, lockFileName),
		lifeCtx:    lifeCtx,
		cancel:     cancel,
		stopDone:   make(chan struct{}),
		state:      StateStopped,
	}, nil
}

// Start takes the exclusive per-plugin lock, launches the declared process,
// waits for its rendezvous and verifies the handshake. A live endpoint or a
// held lock is refused rather than duplicated; use Attach to adopt an
// already-running plugin.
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
	lock, err := acquireFileLock(s.lockPath)
	if err != nil {
		resetStarted()
		if errors.Is(err, ErrLocked) {
			return fmt.Errorf("%w: %w", ErrAlreadyRunning, err)
		}
		return err
	}
	s.mu.Lock()
	s.lock = lock
	s.mu.Unlock()
	failStart := func(startErr error, cleanup bool, runID, token string) error {
		s.mu.Lock()
		cmd := s.cmd
		exited := s.exited
		s.mu.Unlock()
		if cmd != nil {
			s.killAndWait(cmd, exited)
		}
		if cleanup {
			s.cleanupFailedStart(runID, token)
		}
		s.releaseLock()
		s.mu.Lock()
		if !s.stopping && !s.closed {
			s.state = StateFailed
			s.lastErr = startErr.Error()
		}
		s.mu.Unlock()
		return startErr
	}

	if err := s.refuseLivePlugin(ctx); err != nil {
		return failStart(err, false, "", "")
	}
	if s.stoppedOrClosed() {
		return failStart(ErrClosed, false, "", "")
	}
	if err := ctx.Err(); err != nil {
		return failStart(err, false, "", "")
	}
	token, err := newToken()
	if err != nil {
		return failStart(err, false, "", "")
	}
	runID, err := newRunID()
	if err != nil {
		return failStart(err, false, "", "")
	}
	if err := writeToken(s.tokenPath, token); err != nil {
		return failStart(err, false, "", "")
	}
	if s.stoppedOrClosed() {
		return failStart(ErrClosed, true, runID, token)
	}
	if err := ctx.Err(); err != nil {
		return failStart(err, true, runID, token)
	}
	s.mu.Lock()
	s.token = token
	s.runID = runID
	s.generation++
	generation := s.generation
	exited := make(chan struct{})
	s.exited = exited
	s.state = StateStarting
	if s.stopping || s.closed {
		s.mu.Unlock()
		close(exited)
		return failStart(ErrClosed, true, runID, token)
	}
	cmd, err := s.launch(token, runID)
	if err != nil {
		s.mu.Unlock()
		close(exited)
		return failStart(fmt.Errorf("pluginhost: start %q: %w", s.opts.Manifest.ID, err), true, runID, token)
	}
	s.cmd = cmd
	s.pid = cmd.Process.Pid
	s.mu.Unlock()
	go s.monitor(generation, cmd, exited)

	if err := s.waitReady(ctx, generation, exited, token, runID, cmd.Process.Pid); err != nil {
		return failStart(fmt.Errorf("pluginhost: start %q: %w", s.opts.Manifest.ID, err), true, runID, token)
	}
	return nil
}

// Attach takes the exclusive per-plugin lock and adopts an already-running
// plugin process using the same StateDir and manifest. It reads the token and
// rendezvous left by the previous owner, dials and verifies the handshake. The
// process is not restarted.
//
// The previous owner must have exited or called Detach; Stop is not a kernel
// detach because it stops the plugin.
func Attach(ctx context.Context, opts Options) (*Supervisor, error) {
	supervisor, err := New(opts)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*Supervisor, error) {
		supervisor.cancel()
		return nil, err
	}
	lock, err := acquireFileLock(supervisor.lockPath)
	if err != nil {
		if errors.Is(err, ErrLocked) {
			return fail(fmt.Errorf("%w: %w", ErrAlreadyRunning, err))
		}
		return fail(err)
	}
	supervisor.mu.Lock()
	supervisor.lock = lock
	supervisor.mu.Unlock()
	token, err := readToken(supervisor.tokenPath)
	if err != nil {
		supervisor.releaseLock()
		return fail(err)
	}
	record, err := readRendezvousRecord(supervisor.rendezvous)
	if err != nil {
		supervisor.releaseLock()
		return fail(err)
	}
	client, err := Dial(ctx, supervisor.opts.Manifest, record.Endpoint, DialOptions{
		Token:            token,
		ExpectedRunID:    record.RunID,
		HandshakeTimeout: supervisor.opts.HandshakeTimeout,
		CallTimeout:      supervisor.opts.CallTimeout,
	})
	if err != nil {
		supervisor.releaseLock()
		return fail(err)
	}
	supervisor.mu.Lock()
	supervisor.started = true
	supervisor.attached = true
	supervisor.readyOnce = true
	supervisor.state = StateReady
	supervisor.client = client
	supervisor.handshake = client.Handshake()
	supervisor.endpoint = record.Endpoint
	supervisor.pid = client.PID()
	supervisor.token = token
	supervisor.runID = record.RunID
	supervisor.mu.Unlock()
	return supervisor, nil
}

// Detach disarms the monitor/restart policy and releases the ownership lock
// without stopping the plugin process or deleting its state. The process keeps
// serving; a new owner can Attach with the same StateDir.
func (s *Supervisor) Detach() error {
	s.mu.Lock()
	if s.detached {
		s.mu.Unlock()
		return nil
	}
	if s.closed {
		s.mu.Unlock()
		return ErrClosed
	}
	lock := s.lock
	client := s.client
	s.detached = true
	s.closed = true
	s.stopping = true
	s.client = nil
	s.cmd = nil
	s.pid = 0
	s.state = StateDetached
	s.lastErr = ""
	s.cancel()
	s.mu.Unlock()

	if client != nil {
		_ = client.Close()
	}
	var detachErr error
	if lock != nil {
		if err := lock.verify(); err != nil {
			detachErr = err
		}
		if err := lock.release(); err != nil && detachErr == nil {
			detachErr = err
		}
	}
	s.mu.Lock()
	s.lock = nil
	s.mu.Unlock()
	return detachErr
}

// Reconnect drops the current client connection (if any) and dials the same
// plugin process again, re-running the handshake. The process is not restarted.
func (s *Supervisor) Reconnect(ctx context.Context) error {
	s.mu.Lock()
	if s.closed || s.stopping || s.detached {
		s.mu.Unlock()
		return ErrClosed
	}
	endpoint := s.endpoint
	token := s.token
	runID := s.runID
	s.mu.Unlock()
	if endpoint.IsZero() {
		record, err := readRendezvousRecord(s.rendezvous)
		if err != nil {
			return err
		}
		endpoint = record.Endpoint
		runID = record.RunID
	}
	client, err := Dial(ctx, s.opts.Manifest, endpoint, DialOptions{
		Token:            token,
		ExpectedRunID:    runID,
		HandshakeTimeout: s.opts.HandshakeTimeout,
		CallTimeout:      s.opts.CallTimeout,
	})
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.closed || s.stopping || s.detached {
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

// Resolve asks the plugin whether a method+key has a stored outcome.
func (s *Supervisor) Resolve(ctx context.Context, method, key string) (Result, bool, error) {
	client, err := s.ensureClient(ctx)
	if err != nil {
		return Result{}, false, err
	}
	return client.Resolve(ctx, method, key)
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
		RunID:     s.runID,
		Restarts:  s.restarts,
		Endpoint:  s.endpoint,
		LastError: s.lastErr,
		Attached:  s.attached,
		Detached:  s.detached,
	}
}

// Stop asks the plugin to shut down, waits for the process to exit within
// StopTimeout, then kills it. Cleanup continues in the background if the
// caller's context expires; the caller wait is bounded by ctx. It is
// idempotent. A kernel must not call Stop on kernel shutdown; use Detach or a
// dial-only Session.
func (s *Supervisor) Stop(ctx context.Context) error {
	s.stopOnce.Do(func() {
		go func() {
			s.stopErr = s.performStop()
			close(s.stopDone)
		}()
	})
	select {
	case <-s.stopDone:
		return s.stopErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Supervisor) performStop() error {
	stopCtx, cancel := context.WithTimeout(context.Background(), s.opts.StopTimeout)
	defer cancel()

	s.mu.Lock()
	detached := s.detached
	started := s.started
	client := s.client
	cmd := s.cmd
	exited := s.exited
	attached := s.attached
	endpoint := s.endpoint
	token := s.token
	runID := s.runID
	lock := s.lock
	s.stopping = true
	s.closed = true
	s.cancel()
	s.mu.Unlock()

	if detached {
		if lock != nil {
			_ = lock.release()
			s.mu.Lock()
			s.lock = nil
			s.mu.Unlock()
		}
		return nil
	}
	if lock == nil {
		s.mu.Lock()
		s.client = nil
		s.cmd = nil
		s.pid = 0
		s.state = StateStopped
		s.mu.Unlock()
		return nil
	}
	if err := lock.verify(); err != nil {
		s.mu.Lock()
		s.state = StateFailed
		s.lastErr = err.Error()
		s.mu.Unlock()
		return err
	}
	if !started && client == nil && cmd == nil {
		lock.release()
		s.mu.Lock()
		s.lock = nil
		s.state = StateStopped
		s.mu.Unlock()
		return nil
	}

	var stopErr error
	if client != nil {
		shutdownDone := make(chan struct{})
		go func() {
			defer close(shutdownDone)
			_ = client.shutdown(stopCtx)
		}()
		select {
		case <-shutdownDone:
		case <-stopCtx.Done():
		}
		_ = client.Close()
		select {
		case <-shutdownDone:
		case <-time.After(time.Second):
		}
	}
	if attached {
		if err := waitEndpointGone(stopCtx, endpoint); err != nil {
			stopErr = fmt.Errorf("pluginhost: attached plugin did not stop: %w", err)
		}
	} else if cmd != nil && exited != nil {
		select {
		case <-exited:
		case <-stopCtx.Done():
			_ = terminateProcess(cmd)
			select {
			case <-exited:
			case <-time.After(2 * time.Second):
				stopErr = errors.New("pluginhost: process did not exit after kill")
			}
		}
	}

	if stopErr == nil {
		s.cleanupFiles(endpoint, runID, token)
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
	if stopErr == nil {
		_ = lock.release()
		s.mu.Lock()
		s.lock = nil
		s.mu.Unlock()
	}
	return stopErr
}

func (s *Supervisor) waitReady(ctx context.Context, generation uint64, exited <-chan struct{}, token, runID string, expectedPID int) error {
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
			record, err := readRendezvousRecord(s.rendezvous)
			if err != nil {
				last = err
				continue
			}
			if record.RunID != runID {
				last = errors.New("rendezvous belongs to a different run")
				continue
			}
			client, err := Dial(waitCtx, s.opts.Manifest, record.Endpoint, DialOptions{
				Token:            token,
				ExpectedRunID:    runID,
				ExpectedPID:      expectedPID,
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
			s.endpoint = record.Endpoint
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
	case s.detached:
		s.state = StateDetached
		s.lastErr = ""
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
	token, err := newToken()
	if err != nil {
		s.failRestart(err)
		return
	}
	runID, err := newRunID()
	if err != nil {
		s.failRestart(err)
		return
	}

	s.mu.Lock()
	if s.stopping || s.closed || s.detached || s.generation != previousGeneration || s.cmd != nil || s.client != nil {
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
	s.token = token
	s.runID = runID
	// The lock is held across token rotation and Start so Stop cannot release
	// ownership between them and leave an untracked token/process behind.
	if err := writeToken(s.tokenPath, token); err != nil {
		s.mu.Unlock()
		close(exited)
		s.failRestart(err)
		return
	}
	cmd, err := s.launch(token, runID)
	if err != nil {
		s.mu.Unlock()
		close(exited)
		s.failRestart(err)
		return
	}
	s.cmd = cmd
	s.pid = cmd.Process.Pid
	s.mu.Unlock()
	go s.monitor(generation, cmd, exited)

	if err := s.waitReady(s.lifeCtx, generation, exited, token, runID, cmd.Process.Pid); err != nil {
		s.killAndWait(cmd, exited)
		s.mu.Lock()
		if !s.stopping && !s.closed && !s.detached {
			s.state = StateFailed
			s.lastErr = err.Error()
		}
		s.mu.Unlock()
		return
	}
	s.opts.Logger.Info("plugin process restarted", "plugin", s.opts.Manifest.ID, "pid", cmd.Process.Pid, "restarts", s.restarts)
}

func (s *Supervisor) failRestart(err error) {
	s.mu.Lock()
	if !s.stopping && !s.closed && !s.detached {
		s.state = StateFailed
		s.lastErr = err.Error()
	}
	s.mu.Unlock()
}

func (s *Supervisor) ensureClient(ctx context.Context) (*Client, error) {
	reconnectFailures := 0
	for {
		s.mu.Lock()
		client := s.client
		state := s.state
		closed := s.closed || s.stopping || s.detached
		attached := s.attached
		s.mu.Unlock()
		if closed {
			return nil, ErrClosed
		}
		if client != nil && !client.Closed() {
			return client, nil
		}
		switch state {
		case StateFailed, StateStopped, StateDetached:
			return nil, fmt.Errorf("%w: state %s", ErrUnavailable, state)
		case StateReady:
			reconnectErr := s.Reconnect(ctx)
			if reconnectErr == nil {
				reconnectFailures = 0
				continue
			}
			reconnectFailures++
			if attached && reconnectFailures >= 3 {
				s.mu.Lock()
				if s.state == StateReady && !s.closed && !s.stopping && !s.detached {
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
	record, err := readRendezvousRecord(s.rendezvous)
	if err != nil {
		return nil
	}
	checkCtx, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	conn, err := dialEndpoint(checkCtx, record.Endpoint, 250*time.Millisecond)
	if err != nil {
		return nil // stale endpoint from a dead process
	}
	_ = conn.Close()
	token, err := readToken(s.tokenPath)
	if err != nil {
		return fmt.Errorf("%w: endpoint %s is live but its token is unavailable: %v", ErrExistingProcess, record.Endpoint, err)
	}
	client, err := Dial(checkCtx, s.opts.Manifest, record.Endpoint, DialOptions{
		Token:            token,
		ExpectedRunID:    record.RunID,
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
	return fmt.Errorf("%w: %w", ErrExistingProcess, err)
}

func (s *Supervisor) launch(token, runID string) (*exec.Cmd, error) {
	cmd := exec.Command(s.opts.Manifest.Executable, s.opts.Manifest.Args...)
	env := minimalEnvironment()
	env = append(env, s.opts.Env...)
	env = append(env,
		EnvPluginID+"="+s.opts.Manifest.ID,
		EnvPluginVersion+"="+s.opts.Manifest.Version,
		EnvPluginCapabilities+"="+strings.Join(s.opts.Manifest.Capabilities, ","),
		EnvRendezvous+"="+s.rendezvous,
		EnvToken+"="+token,
		EnvRunID+"="+runID,
	)
	cmd.Env = env
	cmd.Dir = s.opts.Dir
	cmd.Stdout = s.opts.Output
	cmd.Stderr = s.opts.Output
	configureCommand(cmd)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("launch %q: %w", s.opts.Manifest.Executable, err)
	}
	return cmd, nil
}

func (s *Supervisor) killAndWait(cmd *exec.Cmd, exited <-chan struct{}) {
	_ = terminateProcess(cmd)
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

func (s *Supervisor) releaseLock() {
	s.mu.Lock()
	lock := s.lock
	s.lock = nil
	s.mu.Unlock()
	if lock != nil {
		_ = lock.release()
	}
}

// cleanupFiles deletes only files that still belong to this run: the lock must
// be ours, the rendezvous must carry our endpoint+run id, the token file must
// still hold our token, and a socket is never unlinked while it accepts.
func (s *Supervisor) cleanupFiles(endpoint Endpoint, runID, token string) {
	s.mu.Lock()
	lock := s.lock
	s.mu.Unlock()
	if lock == nil {
		return
	}
	if err := lock.verify(); err != nil {
		return
	}
	if record, err := readRendezvousRecord(s.rendezvous); err == nil {
		if record.Endpoint == endpoint && record.RunID == runID && safeSocketPath(s.dir, record.Endpoint) {
			_ = os.Remove(s.rendezvous)
			if record.Endpoint.Network == "unix" {
				_ = removeSocketIfStale(record.Endpoint.Address)
			}
		}
	}
	removeTokenIfCurrent(s.tokenPath, token)
}

// cleanupFailedStart removes the artifacts of a spawn that never became ready.
// Callers still hold the ownership lock. It removes only a rendezvous carrying
// this run id and a token file still holding this token.
func (s *Supervisor) cleanupFailedStart(runID, token string) {
	if runID == "" {
		removeTokenIfCurrent(s.tokenPath, token)
		return
	}
	record, err := readRendezvousRecord(s.rendezvous)
	if err != nil || record.RunID != runID {
		removeTokenIfCurrent(s.tokenPath, token)
		return
	}
	s.cleanupFiles(record.Endpoint, runID, token)
}

func normalizeOptions(opts Options) (Options, error) {
	opts.Manifest.Capabilities = append([]string(nil), opts.Manifest.Capabilities...)
	opts.Manifest.Args = append([]string(nil), opts.Manifest.Args...)
	opts.Env = append([]string(nil), opts.Env...)
	if err := opts.Manifest.Validate(); err != nil {
		return Options{}, err
	}
	if opts.Manifest.Runtime != pluginregistry.RuntimeProcess {
		return Options{}, fmt.Errorf("pluginhost: plugin %q runtime %q is not %q", opts.Manifest.ID, opts.Manifest.Runtime, pluginregistry.RuntimeProcess)
	}
	if strings.TrimSpace(opts.StateDir) == "" {
		return Options{}, errors.New("pluginhost: a stable StateDir is required for a process plugin")
	}
	if err := validateExecutable(opts.Manifest.Executable); err != nil {
		return Options{}, err
	}
	if opts.Output != nil {
		info, err := opts.Output.Stat()
		if err != nil {
			return Options{}, fmt.Errorf("%w: %v", ErrInvalidOutput, err)
		}
		if !info.Mode().IsRegular() {
			return Options{}, fmt.Errorf("%w: %s is %s", ErrInvalidOutput, opts.Output.Name(), info.Mode().Type())
		}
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

func validateExecutable(path string) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("%w: executable %q is not absolute", ErrInvalidExecutable, path)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("%w: %q: %v", ErrInvalidExecutable, path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%w: %q is not a regular file", ErrInvalidExecutable, path)
	}
	if runtime.GOOS != "windows" {
		if info.Mode().Perm()&0o111 == 0 {
			return fmt.Errorf("%w: %q is not executable", ErrInvalidExecutable, path)
		}
		if info.Mode().Perm()&0o022 != 0 {
			return fmt.Errorf("%w: %q is writable by group or others", ErrInvalidExecutable, path)
		}
	}
	return nil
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
		if err := ctx.Err(); err != nil {
			return err
		}
		conn, err := dialEndpoint(ctx, endpoint, 100*time.Millisecond)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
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

func safeSocketPath(dir string, endpoint Endpoint) bool {
	if endpoint.Network != "unix" {
		return true
	}
	if pathWithin(dir, endpoint.Address) {
		return true
	}
	return filepath.Dir(endpoint.Address) == os.TempDir() &&
		strings.HasPrefix(filepath.Base(endpoint.Address), "keel-") &&
		strings.HasSuffix(endpoint.Address, ".sock")
}

func minimalEnvironment() []string {
	allowed := map[string]bool{
		"PATH": true, "HOME": true, "TMPDIR": true, "TMP": true, "TEMP": true,
		"LANG": true, "LC_ALL": true, "TZ": true, "USER": true, "LOGNAME": true,
		"SYSTEMROOT": true, "SYSTEMDRIVE": true, "WINDIR": true,
		"USERPROFILE": true, "LOCALAPPDATA": true, "APPDATA": true,
		"PROGRAMDATA": true, "COMSPEC": true, "PATHEXT": true,
	}
	env := make([]string, 0, len(allowed)+len(os.Environ()))
	for _, entry := range os.Environ() {
		key := entry
		if index := strings.IndexByte(entry, '='); index >= 0 {
			key = entry[:index]
		}
		if allowed[strings.ToUpper(key)] {
			env = append(env, entry)
		}
	}
	return env
}
