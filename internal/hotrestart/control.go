package hotrestart

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// ControlConfig wires a ControlServer, the daemon-side endpoint a successor
// process connects to when it needs the listening socket.
type ControlConfig struct {
	// SocketPath is the Unix domain socket path on Linux/macOS. It is required
	// there. On platforms without descriptor passing the server listens on an
	// ephemeral loopback TCP address and this field is ignored.
	SocketPath string
	// Token authenticates the successor. It is required and should be a random
	// value of at least 16 bytes. It is never written to the socket.
	Token string
	// SocketMode is the Unix socket file mode (default 0600).
	SocketMode os.FileMode
	// HandshakeTimeout bounds one handshake (default DefaultHandshakeTimeout).
	HandshakeTimeout time.Duration
	// Logger receives handshake diagnostics.
	Logger *slog.Logger
}

// ControlServer accepts successor handshakes and transfers the owner's
// listening descriptor. It is safe for concurrent use.
type ControlServer struct {
	owner *Owner
	cfg   ControlConfig
	ln    net.Listener
	addr  string
	log   *slog.Logger
	token [32]byte

	closed   atomic.Bool
	stopCh   chan struct{}
	closeOne sync.Once
	mu       sync.Mutex // orders wg.Add against Close's wg.Wait
	wg       sync.WaitGroup
	handoffs atomic.Int64
}

// NewControlServer starts listening on the control channel. Close (or Serve
// returning) releases it and removes the Unix socket file.
func NewControlServer(owner *Owner, cfg ControlConfig) (*ControlServer, error) {
	if owner == nil {
		return nil, errors.New("hotrestart: owner is required")
	}
	if cfg.Token == "" {
		return nil, ErrTokenRequired
	}
	if cfg.HandshakeTimeout <= 0 {
		cfg.HandshakeTimeout = DefaultHandshakeTimeout
	}
	if cfg.SocketMode == 0 {
		cfg.SocketMode = 0o600
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	ln, addr, err := listenControl(cfg.SocketPath, cfg.SocketMode)
	if err != nil {
		return nil, err
	}
	return &ControlServer{
		owner:  owner,
		cfg:    cfg,
		ln:     ln,
		addr:   addr,
		log:    logger,
		token:  tokenDigest(cfg.Token),
		stopCh: make(chan struct{}),
	}, nil
}

// Address returns the address the successor passes in EnvControlAddress. On
// Unix it is the socket path; elsewhere it is a loopback host:port.
func (s *ControlServer) Address() string { return s.addr }

// ChildEnv returns the environment entries a successor process needs to call
// AcquireFromEnv. It includes the token; do not log or persist it.
func (s *ControlServer) ChildEnv() []string {
	return Environ(s.addr, s.cfg.Token, s.owner.ID(), s.owner.AddrString())
}

// Handoffs reports how many handshakes successfully transferred the listener.
func (s *ControlServer) Handoffs() int64 { return s.handoffs.Load() }

// Serve accepts handshakes until ctx is canceled or Close is called. It always
// closes the control listener on return and waits for in-flight handshakes.
func (s *ControlServer) Serve(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		select {
		case <-ctx.Done():
			_ = s.Close()
		case <-s.stopCh:
		}
	}()
	defer func() {
		_ = s.Close()
		<-watchDone
	}()

	for {
		conn, err := s.ln.Accept()
		if err != nil {
			if s.closed.Load() || ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("hotrestart: control accept: %w", err)
		}
		s.mu.Lock()
		if s.closed.Load() {
			s.mu.Unlock()
			_ = conn.Close()
			continue
		}
		s.wg.Add(1)
		s.mu.Unlock()
		go s.handle(conn)
	}
}

// Close stops the control listener and waits for handshakes already in flight.
func (s *ControlServer) Close() error {
	s.closeOne.Do(func() {
		s.mu.Lock()
		s.closed.Store(true)
		close(s.stopCh)
		s.mu.Unlock()
		_ = s.ln.Close()
	})
	s.wg.Wait()
	return nil
}

func (s *ControlServer) handle(conn net.Conn) {
	defer s.wg.Done()
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(s.cfg.HandshakeTimeout)); err != nil {
		s.log.Debug("hotrestart: control handshake deadline", "err", err)
		return
	}
	frame := make([]byte, requestFrameSize)
	if _, err := io.ReadFull(conn, frame); err != nil {
		s.log.Debug("hotrestart: control read request", "err", err)
		_ = writeStatus(conn, statusBadFrame, "read request: "+err.Error())
		return
	}
	req, err := decodeRequest(frame)
	if err != nil {
		_ = writeStatus(conn, statusFor(err), err.Error())
		return
	}
	if !tokenMatches(req.token, s.token) {
		_ = writeStatus(conn, statusBadToken, "token does not match")
		return
	}
	if req.listenerID != s.owner.ID() {
		_ = writeStatus(conn, statusUnknownListener,
			fmt.Sprintf("listener %q is not owned here", req.listenerID))
		return
	}
	if s.closed.Load() || s.owner.isClosed() {
		_ = writeStatus(conn, statusUnavailable, "listener is closed")
		return
	}
	if err := sendListener(conn, s.owner); err != nil {
		s.log.Warn("hotrestart: listener handoff failed", "err", err)
		return
	}
	s.handoffs.Add(1)
}
