package hotrestart

import (
	"context"
	"fmt"
	"net"
	"os"
	"time"
)

// Environment variables a successor process reads to acquire the listener.
//
// EnvControlAddress is a Unix socket path (Linux/macOS) or a loopback
// host:port (other platforms). EnvBindAddress is the expected listener address;
// it also drives the bounded rebind fallback.
const (
	EnvControlAddress = "KEEL_HOTRESTART_CONTROL"
	EnvToken          = "KEEL_HOTRESTART_TOKEN"
	EnvListenerID     = "KEEL_HOTRESTART_LISTENER_ID"
	EnvBindAddress    = "KEEL_HOTRESTART_BIND"
)

// MinTokenBytes is the minimum handshake token length. A token shorter than
// this is rejected instead of being silently accepted.
const MinTokenBytes = 16

// AcquireConfig configures one listener acquisition.
type AcquireConfig struct {
	// ControlAddress is the daemon's control channel address.
	ControlAddress string
	// Token authenticates the successor (at least MinTokenBytes).
	Token string
	// ListenerID identifies the listener on the daemon.
	ListenerID string
	// BindAddress is the expected listener address. On the descriptor path it
	// is validated against the received socket's local address; on fallback
	// platforms it is the address to rebind. Required.
	BindAddress string
	// Timeout bounds the whole handshake and, on fallback platforms, the
	// bounded rebind window (default DefaultHandshakeTimeout).
	Timeout time.Duration
	// RebindInterval is the retry interval for the bounded rebind fallback
	// (default DefaultRebindInterval).
	RebindInterval time.Duration
}

// Environ builds the environment entries a successor process needs. It
// includes the token, so treat the result as secret.
func Environ(controlAddress, token, listenerID, bindAddress string) []string {
	return []string{
		EnvControlAddress + "=" + controlAddress,
		EnvToken + "=" + token,
		EnvListenerID + "=" + listenerID,
		EnvBindAddress + "=" + bindAddress,
	}
}

// AcquireFromEnv reads the standard environment, removes the handshake
// variables so descendants cannot reuse them, and performs one acquisition.
// The returned listener is not yet an Owner; use AdoptFromEnv when the
// successor needs the stable listener id and Owner API.
func AcquireFromEnv(ctx context.Context) (net.Listener, error) {
	cfg, _ := acquireConfigFromEnv()
	if cfg.ControlAddress == "" {
		return nil, fmt.Errorf("%w: %s is unset", ErrControlAddress, EnvControlAddress)
	}
	return Acquire(ctx, cfg)
}

// AdoptFromEnv acquires the listener from the standard environment and adopts
// it as an Owner carrying the stable listener id. The environment token is
// consumed (unset) by AcquireFromEnv.
func AdoptFromEnv(ctx context.Context) (*Owner, error) {
	id := os.Getenv(EnvListenerID)
	ln, err := AcquireFromEnv(ctx)
	if err != nil {
		return nil, err
	}
	owner, err := Adopt(ln, id)
	if err != nil {
		_ = ln.Close()
		return nil, err
	}
	return owner, nil
}

func acquireConfigFromEnv() (AcquireConfig, string) {
	cfg := AcquireConfig{
		ControlAddress: os.Getenv(EnvControlAddress),
		Token:          os.Getenv(EnvToken),
		ListenerID:     os.Getenv(EnvListenerID),
		BindAddress:    os.Getenv(EnvBindAddress),
	}
	id := cfg.ListenerID
	_ = os.Unsetenv(EnvControlAddress)
	_ = os.Unsetenv(EnvToken)
	_ = os.Unsetenv(EnvListenerID)
	_ = os.Unsetenv(EnvBindAddress)
	return cfg, id
}

// Acquire asks the daemon for its listening socket and returns a net.Listener
// backed by the received descriptor. It never binds on platforms that support
// descriptor passing. On fallback platforms it waits for the bounded rebind
// window instead.
func Acquire(ctx context.Context, cfg AcquireConfig) (net.Listener, error) {
	if cfg.ControlAddress == "" {
		return nil, ErrControlAddress
	}
	if len(cfg.Token) < MinTokenBytes {
		if cfg.Token == "" {
			return nil, ErrTokenRequired
		}
		return nil, ErrTokenTooShort
	}
	if err := validateListenerID(cfg.ListenerID); err != nil {
		return nil, err
	}
	if cfg.BindAddress == "" {
		return nil, ErrBindAddressRequired
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultHandshakeTimeout
	}
	hctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	conn, err := dialControl(hctx, cfg.ControlAddress)
	if err != nil {
		return nil, fmt.Errorf("hotrestart: dial control channel: %w", err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(deadlineFromContext(hctx, timeout)); err != nil {
		return nil, fmt.Errorf("hotrestart: set handshake deadline: %w", err)
	}
	frame, err := encodeRequest(tokenDigest(cfg.Token), cfg.ListenerID)
	if err != nil {
		return nil, err
	}
	if err := writeAll(conn, frame); err != nil {
		return nil, fmt.Errorf("hotrestart: write handshake: %w", err)
	}
	status, fds, message, err := readReply(conn)
	if err != nil {
		closeFDs(fds)
		return nil, fmt.Errorf("hotrestart: read handshake reply: %w", err)
	}
	switch status {
	case statusOK:
		if len(fds) != 1 {
			closeFDs(fds)
			return nil, fmt.Errorf("%w: received %d", ErrFDCount, len(fds))
		}
		// listenerFromFD takes ownership of fds[0]; it closes it exactly once.
		return listenerFromFD(fds[0], cfg.BindAddress)
	case statusFallback:
		closeFDs(fds)
		return AcquireByRebind(hctx, cfg.BindAddress, cfg.RebindInterval)
	default:
		closeFDs(fds)
		return nil, statusError(status, message)
	}
}

// AcquireByRebind implements the bounded handoff used where descriptor passing
// is unavailable: retry net.Listen on addr until it succeeds or ctx expires.
// The daemon must have closed its listener first.
func AcquireByRebind(ctx context.Context, addr string, interval time.Duration) (net.Listener, error) {
	if addr == "" {
		return nil, ErrRebindAddress
	}
	if interval <= 0 {
		interval = DefaultRebindInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var lastErr error
	for {
		ln, err := net.Listen("tcp", addr)
		if err == nil {
			return ln, nil
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("%w: %s: %v (last bind error: %v)", ErrRebindTimeout, addr, ctx.Err(), lastErr)
		case <-ticker.C:
		}
	}
}

// deadlineFromContext returns the earlier of the context deadline and
// now+timeout.
func deadlineFromContext(ctx context.Context, timeout time.Duration) time.Time {
	deadline := time.Now().Add(timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		return d
	}
	return deadline
}
