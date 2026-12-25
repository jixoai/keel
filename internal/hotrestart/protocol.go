package hotrestart

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net"
	"strings"
)

// Wire protocol for listener handoff.
//
// The successor sends one fixed-size request frame:
//
//	magic[8] version[1] kind[1] reserved[2] token[32] listener_id[64] crc32[4]
//
// The daemon answers with one status byte. On Unix a successful status carries
// exactly one SCM_RIGHTS descriptor in the same sendmsg; a rejection is
// followed by a length-prefixed diagnostic message. The token is transmitted
// as its SHA-256 digest and compared in constant time.
const (
	protocolMagic   = "KEELHS01"
	protocolVersion = 1
	kindRequest     = 1

	requestFrameSize = 112
	maxListenerID    = 63 // one spare byte guarantees NUL termination
	maxMessageSize   = 1024
)

// Reply status codes.
const (
	statusOK byte = iota
	statusBadMagic
	statusBadVersion
	statusBadFrame
	statusBadToken
	statusTokenConsumed
	statusUnknownListener
	statusUnavailable
	statusFallback
	statusInternal
)

// Handshake errors. Handlers wrap these with the daemon's diagnostic message.
var (
	ErrBadFrame        = errors.New("hotrestart: malformed handshake frame")
	ErrBadVersion      = errors.New("hotrestart: unsupported handshake version")
	ErrTokenRejected   = errors.New("hotrestart: handshake token rejected")
	ErrTokenTooShort   = errors.New("hotrestart: handshake token must be at least 16 bytes")
	ErrTokenConsumed   = errors.New("hotrestart: handshake token was already consumed")
	ErrUnknownListener = errors.New("hotrestart: unknown listener id")
	// ErrListenerUnavailable reports that the owner has already closed the
	// listener or is not accepting handoffs.
	ErrListenerUnavailable = errors.New("hotrestart: listener unavailable")
	// ErrProtocol reports a status code the peer should never send or an
	// unreadable control message.
	ErrProtocol = errors.New("hotrestart: protocol violation")
	// ErrFDCount reports that a successful reply did not carry exactly one
	// descriptor.
	ErrFDCount = errors.New("hotrestart: expected exactly one listener descriptor")
	// ErrNotListener reports that a received descriptor is not a listening
	// IPv4/IPv6 TCP socket.
	ErrNotListener = errors.New("hotrestart: descriptor is not a listening TCP socket")
	// ErrWrongListenerAddress reports a listener bound to a different address
	// than the expected bind address.
	ErrWrongListenerAddress = errors.New("hotrestart: listener bound to an unexpected address")
	// ErrFDUnsupported reports a descriptor handoff attempt on a platform
	// without descriptor passing.
	ErrFDUnsupported = errors.New("hotrestart: listener descriptor passing is unsupported on this platform")
	// ErrRebindRequired is the internal signal that the peer asked the
	// successor to bind the address itself (bounded fallback).
	ErrRebindRequired = errors.New("hotrestart: successor must rebind the listener address")
	// ErrRebindTimeout reports that the bounded rebind window elapsed.
	ErrRebindTimeout = errors.New("hotrestart: bounded listener rebind timed out")
	// ErrRebindAddress reports a fallback handoff without a bind address.
	ErrRebindAddress = errors.New("hotrestart: bounded rebind requires a bind address")
	// ErrBindAddressRequired reports an acquisition without the expected
	// listener address.
	ErrBindAddressRequired = errors.New("hotrestart: expected bind address is required")
	// ErrControlAddress reports a missing control channel address.
	ErrControlAddress = errors.New("hotrestart: control address is required")
	// ErrControlInUse reports that the control socket path is already served
	// by a live process.
	ErrControlInUse = errors.New("hotrestart: control socket is already in use")
	// ErrControlDirInsecure reports a control socket directory accessible by
	// group or others.
	ErrControlDirInsecure = errors.New("hotrestart: control socket directory must be private (0700)")
	// ErrTokenRequired reports a control server or acquisition without a
	// handshake token.
	ErrTokenRequired = errors.New("hotrestart: handshake token is required")
	// ErrListenerIDRequired reports an empty listener id.
	ErrListenerIDRequired = errors.New("hotrestart: listener id is required")
	// ErrReusePortUnsupported reports WithReusePort on a platform that does not
	// provide it.
	ErrReusePortUnsupported = errors.New("hotrestart: SO_REUSEPORT is unsupported on this platform")
	// ErrDetachUnsupported reports a gate detach on a listener that cannot be
	// woken without closing it.
	ErrDetachUnsupported = errors.New("hotrestart: listener cannot be detached without closing")
	// ErrGateDetached reports a second detach or an accept operation after
	// detach.
	ErrGateDetached = errors.New("hotrestart: gate is detached")
)

var (
	errBadMagic   = errors.New("hotrestart: bad handshake magic")
	errBadVersion = errors.New("hotrestart: bad handshake version")
)

// requestFrame is the decoded successor request.
type requestFrame struct {
	token      [32]byte
	listenerID string
}

// tokenDigest hashes a token for the wire. The token itself never crosses the
// control socket.
func tokenDigest(token string) [32]byte {
	return sha256.Sum256([]byte(token))
}

func tokenMatches(a, b [32]byte) bool {
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}

// validateListenerID rejects ids the fixed-width frame cannot carry.
func validateListenerID(id string) error {
	if id == "" {
		return ErrListenerIDRequired
	}
	if len(id) > maxListenerID {
		return fmt.Errorf("hotrestart: listener id %q is longer than %d bytes", id, maxListenerID)
	}
	if strings.IndexByte(id, 0) >= 0 {
		return fmt.Errorf("hotrestart: listener id %q contains a NUL byte", id)
	}
	return nil
}

// encodeRequest builds the fixed successor request frame.
func encodeRequest(token [32]byte, listenerID string) ([]byte, error) {
	if err := validateListenerID(listenerID); err != nil {
		return nil, err
	}
	b := make([]byte, requestFrameSize)
	copy(b[0:8], protocolMagic)
	b[8] = protocolVersion
	b[9] = kindRequest
	copy(b[12:44], token[:])
	copy(b[44:108], listenerID)
	binary.BigEndian.PutUint32(b[108:112], crc32.ChecksumIEEE(b[:108]))
	return b, nil
}

// decodeRequest parses and validates a successor request frame.
func decodeRequest(b []byte) (requestFrame, error) {
	var req requestFrame
	if len(b) != requestFrameSize {
		return req, fmt.Errorf("%w: short frame (%d bytes)", ErrBadFrame, len(b))
	}
	if string(b[0:8]) != protocolMagic {
		return req, errBadMagic
	}
	if b[8] != protocolVersion {
		return req, errBadVersion
	}
	if b[9] != kindRequest {
		return req, fmt.Errorf("%w: unexpected frame kind %d", ErrBadFrame, b[9])
	}
	if got, want := binary.BigEndian.Uint32(b[108:112]), crc32.ChecksumIEEE(b[:108]); got != want {
		return req, fmt.Errorf("%w: checksum mismatch", ErrBadFrame)
	}
	copy(req.token[:], b[12:44])
	id := b[44:108]
	n := 0
	for n < len(id) && id[n] != 0 {
		n++
	}
	if n == len(id) {
		return req, fmt.Errorf("%w: listener id is not NUL terminated", ErrBadFrame)
	}
	for _, c := range id[n:] {
		if c != 0 {
			return req, fmt.Errorf("%w: trailing bytes after listener id", ErrBadFrame)
		}
	}
	req.listenerID = string(id[:n])
	return req, nil
}

// statusFor maps a request parse error to the reply status.
func statusFor(err error) byte {
	switch {
	case errors.Is(err, errBadMagic):
		return statusBadMagic
	case errors.Is(err, errBadVersion):
		return statusBadVersion
	default:
		return statusBadFrame
	}
}

// statusError maps a rejection reply to a caller-facing error.
func statusError(status byte, message string) error {
	var base error
	switch status {
	case statusBadMagic, statusBadVersion, statusBadFrame:
		base = ErrBadFrame
	case statusBadToken:
		base = ErrTokenRejected
	case statusTokenConsumed:
		base = ErrTokenConsumed
	case statusUnknownListener:
		base = ErrUnknownListener
	case statusUnavailable:
		base = ErrListenerUnavailable
	case statusFallback:
		base = ErrRebindRequired
	default:
		base = ErrProtocol
	}
	if message == "" {
		return base
	}
	return fmt.Errorf("%w: %s", base, message)
}

func writeAll(w io.Writer, p []byte) error {
	for len(p) > 0 {
		n, err := w.Write(p)
		if err != nil {
			return err
		}
		p = p[n:]
	}
	return nil
}

// writeStatus sends a rejection reply (or an unexpected success on platforms
// without descriptor passing) and its diagnostic message.
func writeStatus(conn net.Conn, status byte, message string) error {
	if err := writeAll(conn, []byte{status}); err != nil {
		return err
	}
	if status == statusOK && message == "" {
		return nil
	}
	return writeMessage(conn, message)
}

func writeMessage(conn net.Conn, message string) error {
	if len(message) > maxMessageSize {
		message = message[:maxMessageSize]
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(message)))
	if err := writeAll(conn, hdr[:]); err != nil {
		return err
	}
	return writeAll(conn, []byte(message))
}

func readMessage(conn net.Conn) (string, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		return "", err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n > maxMessageSize {
		return "", fmt.Errorf("%w: diagnostic message too long", ErrProtocol)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(conn, buf); err != nil {
		return "", err
	}
	return string(buf), nil
}

// readReply reads the daemon's status byte and any descriptor rights. It must
// be the only reader on the connection during the handshake. On every error it
// closes any descriptors already parsed.
func readReply(conn net.Conn) (status byte, fds []int, message string, err error) {
	var statusBuf [1]byte
	oob := make([]byte, oobBufferSize)
	n, oobn, flags, err := recvStatusAndRights(conn, statusBuf[:], oob)
	if err != nil {
		return 0, nil, "", err
	}
	if n != 1 {
		if fds, perr := parseFDs(oob[:oobn]); perr == nil {
			closeFDs(fds)
		}
		return 0, nil, "", fmt.Errorf("%w: short status reply", ErrProtocol)
	}
	if truncatedFlags(flags) {
		if fds, perr := parseFDs(oob[:oobn]); perr == nil {
			closeFDs(fds)
		}
		return 0, nil, "", fmt.Errorf("%w: truncated control message", ErrProtocol)
	}
	fds, err = parseFDs(oob[:oobn])
	if err != nil {
		return 0, nil, "", err
	}
	status = statusBuf[0]
	if status == statusOK {
		return status, fds, "", nil
	}
	message, _ = readMessage(conn)
	return status, fds, message, nil
}
