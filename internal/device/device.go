// Package device owns the SSH reachability probe behind `keel device add`
// (change keel-work-ia, slice C; issue #195 Q1).
//
// The probe is a separate package on purpose: it is the only place in Keel that
// opens an outbound SSH connection, so a test substitutes the Prober seam
// instead of standing up an SSH server. A probe answers exactly one question —
// "does an SSH handshake with that address complete right now" — and never
// writes a row. Admission, storage and the `device://<id>` root address belong
// to the store and the HTTP layer.
package device

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// DefaultTimeout bounds one probe. A reachability check must not hang a CLI
// invocation: an unreachable host should answer "no" well inside a user's
// patience window, and `keel device probe` can be re-run.
const DefaultTimeout = 5 * time.Second

// Code is the stable product error code a probe failure maps to. The CLI prints
// it and the HTTP layer returns it; the strings are the contract.
type Code string

// CodeProbeFailed is the one code a failed admission produces, whether the
// address is unusable or the host did not answer. DESIGN §5.6 pins it that way
// ("格式/连通失败返回 device_probe_failed"): the caller's next move is the same
// in both cases — fix the address or make the host reachable — so two codes
// would only invite a client to treat one of them as ignorable.
const (
	CodeProbeFailed Code = "device_probe_failed"
)

// Error is the typed probe failure. It carries the stable Code so a caller can
// map it without matching on message text.
type Error struct {
	Code    Code
	Message string
	// Err is the underlying transport error, kept for logs and never printed
	// verbatim to a client (it can name a host and an internal port).
	Err error
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Message }

// Unwrap exposes the transport error to errors.Is/As.
func (e *Error) Unwrap() error { return e.Err }

// Address is the parsed form of an SSH device address.
type Address struct {
	// User is the SSH login name.
	User string
	// HostPort is the dial target (`host:port`).
	HostPort string
	// Raw is the address exactly as the caller supplied it, trimmed only at the
	// edges. The device row keeps this string.
	Raw string
}

// ParseAddress validates `ssh://user@host:port`.
//
// A bare `host:port` or an `http://` address is refused: DESIGN §5.5 makes the
// SSH address the transport target, and accepting a schemeless string would let
// a typo become a stored device that can never be reached. The port is required
// for the same reason — an implied 22 would hide a wrong host behind a
// successful-looking default.
func ParseAddress(raw string) (Address, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Address{}, &Error{Code: CodeProbeFailed, Message: "the SSH address is empty; use ssh://user@host:port"}
	}
	if !strings.HasPrefix(trimmed, "ssh://") {
		return Address{}, &Error{Code: CodeProbeFailed, Message: "the address must start with ssh:// (use ssh://user@host:port)"}
	}
	rest := strings.TrimPrefix(trimmed, "ssh://")
	at := strings.LastIndex(rest, "@")
	if at <= 0 || at == len(rest)-1 {
		return Address{}, &Error{Code: CodeProbeFailed, Message: "the address must name a user and a host (ssh://user@host:port)"}
	}
	user, hostPort := rest[:at], rest[at+1:]
	if strings.ContainsAny(user, " \t/") {
		return Address{}, &Error{Code: CodeProbeFailed, Message: "the SSH user contains an invalid character"}
	}
	host, port, err := net.SplitHostPort(hostPort)
	if err != nil {
		return Address{}, &Error{Code: CodeProbeFailed, Message: "the address must include host and port (ssh://user@host:port): " + err.Error()}
	}
	if strings.TrimSpace(host) == "" || strings.TrimSpace(port) == "" {
		return Address{}, &Error{Code: CodeProbeFailed, Message: "the address must include host and port (ssh://user@host:port)"}
	}
	return Address{User: user, HostPort: net.JoinHostPort(host, port), Raw: trimmed}, nil
}

// Prober is the probe seam. Production dials SSH; a test substitutes a
// recording fake so a suite can prove the probe ran without a server.
type Prober interface {
	// Probe reports whether an SSH handshake with addr completes. A nil error
	// means reachable; a *Error carries the stable code when it does not.
	Probe(ctx context.Context, addr Address) error
}

// SSHProber is the production Prober: a real SSH client handshake.
//
// It completes a handshake only — no command, no pty — so a probe cannot mutate
// the target. Credentials deliberately do not travel through this seam: DESIGN
// §5.5 keeps keys and known_hosts in device management's credential store, and
// this slice has none, so the probe answers "is the host up and speaking SSH".
// The host key is therefore not verified here; reaching the host is the whole
// claim, and a later credential slice owns trust-on-first-use.
type SSHProber struct {
	// Timeout bounds one probe. Zero uses DefaultTimeout.
	Timeout time.Duration
	// Dial, when set, replaces the TCP dial. A test points it at a loopback
	// listener; production leaves it nil.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

// Probe implements Prober.
func (p SSHProber) Probe(ctx context.Context, addr Address) error {
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	dial := p.Dial
	if dial == nil {
		var dialer net.Dialer
		dial = dialer.DialContext
	}
	conn, err := dial(dialCtx, "tcp", addr.HostPort)
	if err != nil {
		return &Error{Code: CodeProbeFailed, Message: "cannot reach " + addr.HostPort + ": " + err.Error(), Err: err}
	}
	defer conn.Close()
	// A handshake failure is the protocol saying "not an SSH device"; a dial
	// failure is the network saying the same thing. Both are device_probe_failed
	// because the product only needs one answer: not reachable right now.
	config := &ssh.ClientConfig{
		User:            addr.User,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         timeout,
	}
	sshConn, chans, reqs, err := ssh.NewClientConn(conn, addr.HostPort, config)
	if err != nil {
		return &Error{Code: CodeProbeFailed, Message: "the SSH handshake with " + addr.HostPort + " failed: " + err.Error(), Err: err}
	}
	client := ssh.NewClient(sshConn, chans, reqs)
	_ = client.Close()
	return nil
}

// DefaultProber is the seam the server falls back to. It is a variable so a
// test can prove the default path probes: production leaves it at SSHProber.
var DefaultProber Prober = SSHProber{}

// IsCode reports whether err is a *Error with the given code.
func IsCode(err error, code Code) bool {
	var typed *Error
	return errors.As(err, &typed) && typed.Code == code
}

// RootAddress is the device root Sandbox address for a device id.
func RootAddress(deviceID string) string { return "device://" + deviceID }

// Device statuses. `unverified` is reachable only through an explicit skip:
// the row records that the probe never ran, so a later reader cannot mistake it
// for a device that was checked and passed.
const (
	StatusOnline     = "online"
	StatusOffline    = "offline"
	StatusUnverified = "unverified"
)

// Slug derives a device id from a display name: lowercased ASCII letters,
// digits and single dashes. It is the `<id>` in `device://<id>`.
//
// The id is a product-visible address segment, so the derivation must be
// deterministic and refuse input that would produce an empty or ambiguous
// address rather than inventing a fallback.
func Slug(name string) (string, error) {
	var b strings.Builder
	b.Grow(len(name))
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case r == '-' || r == '_' || r == ' ' || r == '\t' || r == '.':
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return "", &Error{Code: CodeProbeFailed, Message: fmt.Sprintf("the name %q produces an empty device id; use letters or digits", name)}
	}
	return slug, nil
}
