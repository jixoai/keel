package browserport

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jixoai/keel/internal/plugincontext"
)

// WireVersion is the only v1 request version the handler accepts.
const WireVersion = 1

// WirePath is the only route the v1 handler serves. The host mounts its
// edge-bypass route on the same constant so the bypass and the handler cannot
// drift.
const WirePath = "/v1/browser-port/v1/commands"

// Wire defaults. The body cap is deliberately small: the browser port moves
// bounded commands and evidence, not page archives.
const (
	DefaultWireMaxBody  = 1 << 20
	DefaultWireDeadline = 30 * time.Second
	MinWireDeadline     = 1 * time.Second
	MaxWireDeadline     = 300 * time.Second
)

// wireHeartbeat is the wire-only control operation that maps to Port.Heartbeat.
// It is not a page Command, so it stays outside CommandNames.
const wireHeartbeat Command = "heartbeat"

// WireOptions wires the loopback BrowserPort surface. The secret and the
// envelope verifier are both mandatory: either factor alone is an anonymous
// caller and never reaches the adapter.
type WireOptions struct {
	Port     Port
	Secret   []byte
	Verifier *plugincontext.Verifier
	// Audience is the plugin/tool the envelope must be signed for. It is
	// required: an envelope for another tool is a foreign token, not a browser
	// command.
	Audience plugincontext.Audience
	// MaxBody bounds the JSON body; <= 0 uses DefaultWireMaxBody.
	MaxBody int64
}

// Wire is the v1 loopback HTTP surface. It authenticates the per-process
// service secret plus the host-signed keel.invocation envelope, validates the
// closed wire request, and dispatches to a Port. It never reads identity from
// command arguments.
type Wire struct {
	port     Port
	secret   []byte
	verifier *plugincontext.Verifier
	audience plugincontext.Audience
	maxBody  int64
}

// NewWire validates the wiring and returns the handler. A missing port, secret
// or verifier fails at construction instead of degrading to an anonymous port.
func NewWire(opts WireOptions) (*Wire, error) {
	if opts.Port == nil {
		return nil, errors.New("browserport: wire port is required")
	}
	if len(opts.Secret) < 16 {
		return nil, errors.New("browserport: wire secret must be at least 16 bytes")
	}
	if opts.Verifier == nil {
		return nil, errors.New("browserport: wire envelope verifier is required")
	}
	if err := opts.Audience.Validate(); err != nil {
		return nil, fmt.Errorf("browserport: wire audience: %w", err)
	}
	maxBody := opts.MaxBody
	if maxBody <= 0 {
		maxBody = DefaultWireMaxBody
	}
	return &Wire{
		port:     opts.Port,
		secret:   append([]byte(nil), opts.Secret...),
		verifier: opts.Verifier,
		audience: opts.Audience,
		maxBody:  maxBody,
	}, nil
}

// wireRequest is the v1 JSON body. Invocation is the MCP wrapper the sidecar
// received: `{"keel.invocation": {…}}`.
type wireRequest struct {
	V          int             `json:"v"`
	RequestID  string          `json:"requestId"`
	Command    Command         `json:"command"`
	LeaseID    string          `json:"leaseId"`
	AccountRef AccountRef      `json:"accountRef"`
	ProfileRef ProfileRef      `json:"profileRef"`
	DeadlineMs int             `json:"deadlineMs"`
	Invocation json.RawMessage `json:"invocation"`
	Args       Args            `json:"args"`
}

type invocationWrapper struct {
	Envelope json.RawMessage `json:"keel.invocation"`
}

type wireResponse struct {
	V         int    `json:"v"`
	RequestID string `json:"requestId,omitempty"`
	Command   string `json:"command,omitempty"`
	Result
}

type wireFailure struct {
	V         int    `json:"v"`
	RequestID string `json:"requestId,omitempty"`
	Error     *Error `json:"error"`
}

// ServeHTTP implements the `POST /v1/browser-port/v1/commands` contract.
func (w *Wire) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		rw.Header().Set("Allow", http.MethodPost)
		writeWireFailure(rw, http.StatusMethodNotAllowed, "", &Error{Code: CodeInvalidRequest, Message: "POST is required"})
		return
	}
	if r.URL.Path != WirePath {
		writeWireFailure(rw, http.StatusNotFound, "", &Error{Code: CodeInvalidRequest, Message: "unknown browser port route"})
		return
	}
	if !loopbackRequest(r) {
		writeWireFailure(rw, http.StatusForbidden, "", &Error{Code: CodePolicyDenied, Message: "the browser port is loopback-only"})
		return
	}
	// Secret first: a wrong caller must not consume an envelope nonce or learn
	// whether the body parses.
	if !w.secretMatches(r) {
		writeWireFailure(rw, http.StatusUnauthorized, "", &Error{Code: CodePolicyDenied, Message: "the browser port secret does not verify"})
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(rw, r.Body, w.maxBody))
	if err != nil {
		writeWireFailure(rw, http.StatusRequestEntityTooLarge, "", &Error{Code: CodeInvalidRequest, Message: "the request body is too large"})
		return
	}
	var request wireRequest
	if err := strictJSON(body, &request); err != nil {
		writeWireFailure(rw, http.StatusBadRequest, "", &Error{Code: CodeInvalidRequest, Message: "the request body is not the v1 shape"})
		return
	}
	// Validate the closed shape before consuming the one-time envelope: a
	// malformed retry must not burn the nonce. No adapter runs in this phase.
	if failure, status := validateWireRequest(request); failure != nil {
		writeWireFailure(rw, status, request.RequestID, failure)
		return
	}
	invocation, failure, status := w.authenticate(request)
	if failure != nil {
		writeWireFailure(rw, status, request.RequestID, failure)
		return
	}
	deadline := wireDeadline(request.DeadlineMs)
	ctx, cancel := context.WithTimeout(r.Context(), deadline)
	defer cancel()

	if request.Command == wireHeartbeat {
		lease, failure := w.port.Heartbeat(ctx, invocation, request.AccountRef, request.ProfileRef, request.LeaseID)
		if failure != nil {
			writeWireFailure(rw, wireStatus(failure.Code), request.RequestID, failure)
			return
		}
		result := Result{Outcome: OutcomeOK, LeaseID: lease.LeaseID, Lease: &lease}
		writeWireResult(rw, request, result)
		return
	}

	args := request.Args
	deadlineMs := int(deadline / time.Millisecond)
	if args.TimeoutMs > 0 && args.TimeoutMs > deadlineMs {
		args.TimeoutMs = deadlineMs
	}
	result := w.port.Execute(ctx, Request{
		Invocation: invocation,
		AccountRef: request.AccountRef,
		ProfileRef: request.ProfileRef,
		Command:    request.Command,
		LeaseID:    request.LeaseID,
		Args:       args,
	})
	if result.Error != nil && !result.Outcome.Valid() {
		writeWireFailure(rw, wireStatus(result.Error.Code), request.RequestID, result.Error)
		return
	}
	if !result.Outcome.Valid() {
		writeWireFailure(rw, http.StatusBadGateway, request.RequestID, &Error{Code: CodeAdapterUnavailable, Message: "the adapter returned no typed outcome"})
		return
	}
	writeWireResult(rw, request, result)
}

// authenticate verifies the envelope signature, expiry, permissions and nonce,
// then binds the five mandatory identity fields. The nonce is consumed so a
// replay cannot reach the adapter twice.
func (w *Wire) authenticate(request wireRequest) (Invocation, *Error, int) {
	var wrapper invocationWrapper
	if err := strictJSON(request.Invocation, &wrapper); err != nil || len(wrapper.Envelope) == 0 {
		return Invocation{}, &Error{Code: CodePolicyDenied, Message: "the invocation envelope is missing"}, http.StatusUnauthorized
	}
	var envelope plugincontext.Envelope
	if err := strictJSON(wrapper.Envelope, &envelope); err != nil {
		return Invocation{}, &Error{Code: CodePolicyDenied, Message: "the invocation envelope is malformed"}, http.StatusUnauthorized
	}
	principal, err := w.verifier.VerifyAndConsume(envelope, w.audience)
	if err != nil {
		return Invocation{}, &Error{Code: CodePolicyDenied, Message: "the invocation envelope does not verify"}, http.StatusUnauthorized
	}
	if strings.TrimSpace(principal.BotID) == "" {
		return Invocation{}, &Error{Code: CodePolicyDenied, Message: "the browser port requires a Bot-owned invocation"}, http.StatusForbidden
	}
	invocation := Invocation{
		TenantID:   principal.TenantID,
		BotID:      principal.BotID,
		AccountID:  principal.AccountID,
		SessionID:  principal.SessionID,
		ToolCallID: principal.ToolCallID,
		PluginID:   envelope.PluginID,
	}
	if failure := invocation.Validate(); failure != nil {
		return Invocation{}, &Error{Code: CodePolicyDenied, Message: failure.Message}, http.StatusForbidden
	}
	return invocation, nil, 0
}

func (w *Wire) secretMatches(r *http.Request) bool {
	fields := strings.Fields(r.Header.Get("Authorization"))
	if len(fields) != 2 || !strings.EqualFold(fields[0], "bearer") {
		return false
	}
	// Compare fixed-size digests so the comparison does not reveal the
	// configured secret's length.
	got := sha256.Sum256([]byte(fields[1]))
	want := sha256.Sum256(w.secret)
	return subtle.ConstantTimeCompare(got[:], want[:]) == 1
}

// loopbackRequest defends the loopback-only contract even if a future listener
// is bound more widely or the handler is mounted directly: both the Host header
// and the transport peer must be loopback. An empty value is not accepted. The
// Host check is the DNS-rebinding defense the edge also applies.
func loopbackRequest(r *http.Request) bool {
	return loopbackHost(r.Host) && loopbackRemote(r.RemoteAddr)
}

func loopbackHost(hostport string) bool {
	host := strings.TrimSpace(hostport)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// loopbackRemote checks the transport peer only. An empty address is not
// accepted.
func loopbackRemote(address string) bool {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func validateWireRequest(request wireRequest) (*Error, int) {
	if request.V != WireVersion {
		return &Error{Code: CodeInvalidRequest, Message: fmt.Sprintf("unsupported wire version %d", request.V)}, http.StatusBadRequest
	}
	if !validWireToken(request.RequestID, 128) {
		return &Error{Code: CodeInvalidRequest, Message: "requestId is required"}, http.StatusBadRequest
	}
	if request.DeadlineMs != 0 && (request.DeadlineMs < int(MinWireDeadline/time.Millisecond) || request.DeadlineMs > int(MaxWireDeadline/time.Millisecond)) {
		return &Error{Code: CodeInvalidRequest, Message: "deadlineMs is outside 1000..300000"}, http.StatusBadRequest
	}
	if request.Command != wireHeartbeat && !request.Command.Valid() {
		return &Error{Code: CodeUnsupported, Message: "unsupported command"}, http.StatusBadRequest
	}
	if len(request.AccountRef) > 256 || len(request.ProfileRef) > 256 {
		return &Error{Code: CodeInvalidRequest, Message: "accountRef/profileRef must be at most 256 bytes"}, http.StatusBadRequest
	}
	if failure := request.AccountRef.Validate(); failure != nil {
		return failure, http.StatusForbidden
	}
	if failure := request.ProfileRef.Validate(); failure != nil {
		return failure, http.StatusForbidden
	}
	if request.Command == wireHeartbeat {
		if !validWireToken(request.LeaseID, 256) {
			return &Error{Code: CodeInvalidRequest, Message: "leaseId is required for heartbeat"}, http.StatusBadRequest
		}
		return nil, 0
	}
	if request.Command != CommandOpen && !validWireToken(request.LeaseID, 256) {
		return &Error{Code: CodeInvalidRequest, Message: "leaseId is required for this command"}, http.StatusBadRequest
	}
	if request.Command == CommandOpen && request.LeaseID != "" {
		return &Error{Code: CodeInvalidRequest, Message: "open must not carry a leaseId"}, http.StatusBadRequest
	}
	if failure := validateWireArgs(request.Command, request.Args); failure != nil {
		return failure, http.StatusBadRequest
	}
	return nil, 0
}

func validateWireArgs(command Command, args Args) *Error {
	if args.TimeoutMs < 0 {
		return &Error{Code: CodeInvalidRequest, Message: "timeoutMs must be non-negative"}
	}
	if !args.AuthMethod.Valid() {
		return &Error{Code: CodeInvalidRequest, Message: "unknown authMethod"}
	}
	if !args.Format.Valid() {
		return &Error{Code: CodeInvalidRequest, Message: "unknown read format"}
	}
	allowed := argsAllowedFields(command)
	for name, set := range argsSetFields(args) {
		if set && !allowed[name] {
			return &Error{Code: CodeInvalidRequest, Message: "args." + name + " is not valid for " + string(command)}
		}
	}
	address := func() bool { return args.Selector != "" || args.Ref != "" }
	switch command {
	case CommandOpen:
		parsed, err := url.Parse(args.URL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return &Error{Code: CodeInvalidRequest, Message: "open requires an absolute http(s) url"}
		}
	case CommandClick, CommandFill, CommandDownload:
		if !address() {
			return &Error{Code: CodeInvalidRequest, Message: "a selector or snapshot ref is required"}
		}
	case CommandPress:
		if strings.TrimSpace(args.Key) == "" {
			return &Error{Code: CodeInvalidRequest, Message: "key is required"}
		}
	case CommandWaitFor:
		if (WaitCondition{Selector: args.Selector, Text: args.Text, URL: args.URL}).Empty() {
			return &Error{Code: CodeInvalidRequest, Message: "waitFor requires selector, text or url"}
		}
	case CommandUpload:
		if !address() || strings.TrimSpace(args.FileRef) == "" {
			return &Error{Code: CodeInvalidRequest, Message: "upload requires a selector/ref and fileRef"}
		}
	}
	return nil
}

// argsAllowedFields is the closed per-command argument matrix. A field outside
// the command's row is an invalid request, not an ignored extra: the wire shape
// stays language-neutral and reviewable.
func argsAllowedFields(command Command) map[string]bool {
	allow := func(names ...string) map[string]bool {
		set := make(map[string]bool, len(names))
		for _, name := range names {
			set[name] = true
		}
		return set
	}
	switch command {
	case CommandOpen:
		return allow("url", "authMethod", "timeoutMs")
	case CommandRead:
		return allow("selector", "format", "timeoutMs")
	case CommandSnapshot:
		return allow("timeoutMs")
	case CommandClick:
		return allow("selector", "ref", "timeoutMs")
	case CommandFill:
		return allow("selector", "value", "timeoutMs")
	case CommandPress:
		return allow("selector", "key", "timeoutMs")
	case CommandScroll:
		return allow("dx", "dy", "timeoutMs")
	case CommandWaitFor:
		return allow("selector", "text", "url", "timeoutMs")
	case CommandUpload:
		return allow("selector", "fileRef", "timeoutMs")
	case CommandDownload:
		return allow("selector", "ref", "timeoutMs")
	case CommandScreenshot:
		return allow("fullPage", "timeoutMs")
	case CommandGetState, CommandResume, CommandRelease, CommandClose:
		return allow("timeoutMs")
	default:
		return map[string]bool{}
	}
}

func argsSetFields(args Args) map[string]bool {
	return map[string]bool{
		"url":        args.URL != "",
		"authMethod": args.AuthMethod != "",
		"selector":   args.Selector != "",
		"ref":        args.Ref != "",
		"value":      args.Value != "",
		"format":     args.Format != "",
		"key":        args.Key != "",
		"dx":         args.DX != 0,
		"dy":         args.DY != 0,
		"text":       args.Text != "",
		"timeoutMs":  args.TimeoutMs != 0,
		"fileRef":    args.FileRef != "",
		"fullPage":   args.FullPage,
	}
}

func wireDeadline(ms int) time.Duration {
	if ms == 0 {
		return DefaultWireDeadline
	}
	return time.Duration(ms) * time.Millisecond
}

func validWireToken(value string, max int) bool {
	return value != "" && len(value) <= max && !strings.ContainsAny(value, " \t\r\n")
}

func strictJSON(data []byte, target any) error {
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("browserport: trailing JSON")
	}
	return nil
}

func writeWireResult(rw http.ResponseWriter, request wireRequest, result Result) {
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	rw.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(rw).Encode(wireResponse{V: WireVersion, RequestID: request.RequestID, Command: string(request.Command), Result: result})
}

func writeWireFailure(rw http.ResponseWriter, status int, requestID string, failure *Error) {
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	rw.WriteHeader(status)
	_ = json.NewEncoder(rw).Encode(wireFailure{V: WireVersion, RequestID: requestID, Error: failure})
}

// wireStatus maps adapter errors raised before a Result exists. Adapter results
// themselves stay HTTP 200: their Outcome carries the semantic status.
func wireStatus(code ErrorCode) int {
	switch code {
	case CodeInvalidRequest:
		return http.StatusBadRequest
	case CodePolicyDenied:
		return http.StatusForbidden
	case CodeNotFound:
		return http.StatusNotFound
	case CodeProfileBusy, CodeLeaseLost:
		return http.StatusConflict
	case CodeUnsupported:
		return http.StatusNotImplemented
	case CodeAdapterUnavailable:
		return http.StatusServiceUnavailable
	default:
		return http.StatusBadGateway
	}
}
