package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/jixoai/keel/internal/hotrestart"
)

// serveReadyFileEnv is set on a supervised child. The child writes the file
// only after runServe reports readiness, so the daemon never treats a queued
// connection on its own listener as child readiness.
const serveReadyFileEnv = "KEEL_SERVE_READY_FILE"

// projectHandoff owns one project listener for the lifetime of the daemon.
// Unix kernels pass the descriptor to each child; the daemon keeps the
// original bound socket so a child crash/restart never rebinds (and never
// loses the port). On platforms without descriptor passing the daemon does
// not bind: the child binds itself, the documented bounded handoff.
type projectHandoff struct {
	mu      sync.Mutex
	owner   *hotrestart.Owner
	control *hotrestart.ControlServer
	dir     string
	closed  bool
}

func listenerIDFor(root string) string {
	sum := sha256.Sum256([]byte(root))
	return "project-" + hex.EncodeToString(sum[:12])
}

func randomHandoffToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

// ensure binds the project listener once and starts the control channel a
// child uses to acquire its descriptor. It is a no-op (nil, nil) on platforms
// without descriptor passing.
func (h *projectHandoff) ensure(addr, id string, logger *slog.Logger) (*hotrestart.ControlServer, error) {
	if !hotrestart.ListenerFDSupported() {
		return nil, nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, errors.New("project listener handoff is closed")
	}
	if h.control != nil {
		return h.control, nil
	}
	dir, err := os.MkdirTemp("", "keel-hotrestart-")
	if err != nil {
		return nil, fmt.Errorf("create handoff directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		_ = os.RemoveAll(dir)
		return nil, fmt.Errorf("secure handoff directory: %w", err)
	}
	owner, err := hotrestart.Bind(addr, hotrestart.WithListenerID(id))
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	token, err := randomHandoffToken()
	if err != nil {
		_ = owner.Close()
		_ = os.RemoveAll(dir)
		return nil, err
	}
	control, err := hotrestart.NewControlServer(owner, hotrestart.ControlConfig{
		SocketPath: filepath.Join(dir, "listener.sock"),
		Token:      token,
		Logger:     logger,
	})
	if err != nil {
		_ = owner.Close()
		_ = os.RemoveAll(dir)
		return nil, err
	}
	h.owner = owner
	h.control = control
	h.dir = dir
	go func() {
		if err := control.Serve(context.Background()); err != nil {
			logger.Warn("project listener control channel stopped", "err", err)
		}
	}()
	return control, nil
}

// close releases the daemon's socket and control channel. Children have their
// own duplicated descriptors and exit on the normal project drain.
func (h *projectHandoff) close() {
	if h == nil {
		return
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	control := h.control
	owner := h.owner
	dir := h.dir
	h.control = nil
	h.owner = nil
	h.dir = ""
	h.mu.Unlock()
	if control != nil {
		_ = control.Close()
	}
	if owner != nil {
		_ = owner.Close()
	}
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
}

func projectListenAddress(project daemonProject) string {
	addr := defaultServeAddr
	if project.Config != nil {
		if configured := strings.TrimSpace(project.Config.Config.Server.Addr); configured != "" {
			addr = configured
		}
	}
	return addr
}
