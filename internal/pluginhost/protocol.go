package pluginhost

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// ProtocolVersion is the wire protocol version. Both sides refuse anything
// else before exchanging plugin traffic.
const ProtocolVersion = 1

// MaxFrameBytes bounds one newline-delimited JSON frame in either direction.
// Larger payloads belong in the plugin's own storage namespace, not in a
// control-plane message.
const MaxFrameBytes = 8 << 20

// Protocol string limits keep method and idempotency keys bounded map/query
// inputs on both sides.
const (
	MaxMethodBytes         = 128
	MaxIdempotencyKeyBytes = 256
	MaxRequestIDBytes      = 128
	MaxErrorMessageBytes   = 4096
)

// Environment variables the supervisor sets on a process plugin and Serve
// reads. They are the only out-of-band input besides the plugin's own args.
const (
	EnvPluginID           = "KEEL_PLUGIN_ID"
	EnvPluginVersion      = "KEEL_PLUGIN_VERSION"
	EnvPluginCapabilities = "KEEL_PLUGIN_CAPABILITIES"
	EnvRendezvous         = "KEEL_PLUGIN_RENDEZVOUS"
	EnvToken              = "KEEL_PLUGIN_TOKEN"
	EnvRunID              = "KEEL_PLUGIN_RUN_ID"
)

// Request kinds.
const (
	kindHello    = "hello"
	kindCall     = "call"
	kindHealth   = "health"
	kindResolve  = "resolve"
	kindShutdown = "shutdown"
	kindResult   = "result"
)

// Response statuses. A "duplicate" reply is the stored outcome of an earlier
// request with the same idempotency key; the status is still ok or error.
const (
	statusOK       = "ok"
	statusError    = "error"
	statusUnknown  = "unknown"
	statusNotFound = "not_found"
	statusConflict = "conflict"
)

// Handshake is what a plugin advertises on the hello reply and what the host
// compares with the static manifest. RunID is the per-launch nonce written in
// the rendezvous file; it lets an owner prove it is talking to the process it
// started and lets cleanup avoid deleting a successor's files.
type Handshake struct {
	ID           string   `json:"id"`
	Version      string   `json:"version"`
	Capabilities []string `json:"capabilities,omitempty"`
	PID          int      `json:"pid"`
	RunID        string   `json:"run_id,omitempty"`
}

func (h Handshake) clone() Handshake {
	h.Capabilities = append([]string(nil), h.Capabilities...)
	return h
}

// wireRequest is one client frame.
type wireRequest struct {
	Protocol int             `json:"protocol"`
	Kind     string          `json:"kind"`
	ID       string          `json:"id"`
	Key      string          `json:"key,omitempty"`
	Method   string          `json:"method,omitempty"`
	Params   json.RawMessage `json:"params,omitempty"`
	Token    string          `json:"token,omitempty"`
}

// wireResponse is one plugin frame. Kind is "hello" for the handshake reply and
// "result" for every request reply.
type wireResponse struct {
	Protocol  int             `json:"protocol"`
	Kind      string          `json:"kind"`
	RequestID string          `json:"request_id"`
	Key       string          `json:"key,omitempty"`
	Status    string          `json:"status"`
	Duplicate bool            `json:"duplicate,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     string          `json:"error,omitempty"`
	Plugin    *Handshake      `json:"plugin,omitempty"`
}

// readFrame reads one bounded newline-terminated frame. The trailing newline is
// stripped. It never grows a buffer past MaxFrameBytes.
func readFrame(reader *bufio.Reader) ([]byte, error) {
	var frame []byte
	for {
		fragment, err := reader.ReadSlice('\n')
		if len(frame)+len(fragment) > MaxFrameBytes {
			return nil, ErrFrameTooLarge
		}
		frame = append(frame, fragment...)
		switch err {
		case nil:
			return frame[:len(frame)-1], nil
		case bufio.ErrBufferFull:
			continue
		default:
			return nil, err
		}
	}
}

// writeFrame marshals one value as a bounded JSON line and flushes it.
func writeFrame(writer *bufio.Writer, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("pluginhost: encode frame: %w", err)
	}
	if len(data)+1 > MaxFrameBytes {
		return ErrFrameTooLarge
	}
	if _, err := writer.Write(data); err != nil {
		return err
	}
	if err := writer.WriteByte('\n'); err != nil {
		return err
	}
	return writer.Flush()
}

// marshalParams normalizes nil params to JSON null.
func marshalParams(params any) (json.RawMessage, error) {
	if params == nil {
		return json.RawMessage("null"), nil
	}
	if raw, ok := params.(json.RawMessage); ok {
		if !json.Valid(raw) {
			return nil, fmt.Errorf("pluginhost: params are not valid JSON")
		}
		return append(json.RawMessage(nil), raw...), nil
	}
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, fmt.Errorf("pluginhost: encode params: %w", err)
	}
	return raw, nil
}

// sameCapabilities compares two sets, ignoring declaration order, and refuses
// duplicates on either side.
func sameCapabilities(left, right []string) bool {
	leftSet, ok := capabilitySet(left)
	if !ok {
		return false
	}
	rightSet, ok := capabilitySet(right)
	if !ok {
		return false
	}
	if len(leftSet) != len(rightSet) {
		return false
	}
	for capability := range leftSet {
		if _, present := rightSet[capability]; !present {
			return false
		}
	}
	return true
}

func capabilitySet(capabilities []string) (map[string]struct{}, bool) {
	set := make(map[string]struct{}, len(capabilities))
	for _, capability := range capabilities {
		if capability == "" {
			return nil, false
		}
		if _, duplicate := set[capability]; duplicate {
			return nil, false
		}
		set[capability] = struct{}{}
	}
	return set, true
}

func formatCapabilities(capabilities []string) string {
	sorted := append([]string(nil), capabilities...)
	sort.Strings(sorted)
	return strings.Join(sorted, ",")
}

// paramsFingerprint binds an idempotency key to the exact params bytes the
// caller sent. A retry must reproduce the same params; reusing a key for a
// different payload is a conflict, not a replay.
func paramsFingerprint(params json.RawMessage) string {
	if params == nil {
		params = json.RawMessage("null")
	}
	sum := sha256.Sum256(params)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func truncateMessage(message string) string {
	if len(message) <= MaxErrorMessageBytes {
		return message
	}
	return message[:MaxErrorMessageBytes]
}
