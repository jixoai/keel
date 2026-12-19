// Desk local CU event stream client (shared contract docs/cu-contract.md
// section 7).
//
// The client subscribes to GET /cu/v1/events over loopback with Bearer auth,
// parses SSE frames, resumes with Last-Event-ID, reconnects with bounded
// exponential backoff, and treats a 45-second byte gap as a dead connection.
// It never reads a token into a log/error, never follows a redirect, and never
// speaks to a non-loopback host.
//
// This file deliberately contains no product policy: it surfaces hello/gap and
// typed events. The supervisor (internal/harnessext) decides that
// user_takeover/stop cancel a Captain/Team run.

package deskcu

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Event type names (contract §7.2).
const (
	EventHello          = "hello"
	EventWindow         = "window"
	EventFocus          = "focus"
	EventClipboard      = "clipboard"
	EventUserTakeover   = "user_takeover"
	EventStop           = "stop"
	EventProfileChanged = "profile_changed"
	EventError          = "error"
)

// Event stream defaults. The contract fixes the 45s idle bound; the size
// limits are deliberately far above one event but still bounded so a broken
// server cannot grow Keel's heap.
const (
	DefaultEventIdleTimeout   = 45 * time.Second
	DefaultEventHealthTimeout = 5 * time.Second
	DefaultEventMaxLineBytes  = 1 << 20
	DefaultEventMaxDataBytes  = 64 << 10
	DefaultEventMaxEventSize  = 128 << 10
	DefaultEventMinBackoff    = time.Second
	DefaultEventMaxBackoff    = 30 * time.Second
)

var (
	// ErrEventStreamRedirect is a fail-closed redirect refusal. The Desk CU
	// contract requires the client to reject redirects.
	ErrEventStreamRedirect = errors.New("deskcu: event stream redirect is not allowed")
	// ErrEventStreamIdleTimeout means no byte arrived within the idle bound.
	ErrEventStreamIdleTimeout = errors.New("deskcu: event stream idle timeout")
	// ErrEventStreamContract means the server speaks another contract version.
	ErrEventStreamContract = errors.New("deskcu: unsupported Desk CU contract")
	// ErrEventStreamContentType means the response is not an SSE stream.
	ErrEventStreamContentType = errors.New("deskcu: event stream response is not text/event-stream")
	// ErrEventStreamIdentity means the discovered loopback endpoint did not
	// answer the Desk CU health probe. A stale endpoint.json can otherwise
	// leak a Bearer to a non-Desk listener on the same machine.
	ErrEventStreamIdentity = errors.New("deskcu: event stream endpoint failed the Desk CU health probe")
	// ErrEventStreamMalformed means one event's data was not a JSON object with
	// a type. The client reconnects instead of acting on a partial event.
	ErrEventStreamMalformed = errors.New("deskcu: event payload is malformed")
	// ErrEventStreamTooLarge means a line/data/event exceeded the configured
	// bound.
	ErrEventStreamTooLarge = errors.New("deskcu: event exceeds the configured size limit")
)

// Bounds is one rectangle in the contract's window event.
type Bounds struct {
	Space string  `json:"space,omitempty"`
	X     float64 `json:"x,omitempty"`
	Y     float64 `json:"y,omitempty"`
	W     float64 `json:"w,omitempty"`
	H     float64 `json:"h,omitempty"`
}

// WindowInfo is the foreground/target window snapshot carried by a window
// event.
type WindowInfo struct {
	WindowID    int64   `json:"window_id,omitempty"`
	PID         int64   `json:"pid,omitempty"`
	Exe         string  `json:"exe,omitempty"`
	WindowClass string  `json:"window_class,omitempty"`
	WindowTitle string  `json:"window_title,omitempty"`
	Bounds      *Bounds `json:"bounds,omitempty"`
}

// Event is one parsed Desk CU event. The flat fields mirror the contract's
// per-type payloads exactly; consumers must branch on Type. It never carries a
// token, clipboard content, or action input text.
type Event struct {
	// ID is the SSE id (the resume cursor). It is empty for events that do not
	// advance the cursor (notably hello).
	ID   string `json:"-"`
	Type string `json:"type"`
	Seq  int64  `json:"seq,omitempty"`
	At   string `json:"at,omitempty"`

	// hello
	ContractVersion int    `json:"contract_version,omitempty"`
	ServerVersion   string `json:"server_version,omitempty"`
	SessionID       string `json:"session_id,omitempty"`
	Resume          bool   `json:"resume,omitempty"`
	Gap             bool   `json:"gap,omitempty"`

	// window
	Window           *WindowInfo `json:"window,omitempty"`
	PreviousWindowID *int64      `json:"previous_window_id,omitempty"`

	// focus / user_takeover
	WindowID *int64 `json:"window_id,omitempty"`
	Focused  *bool  `json:"focused,omitempty"`
	Source   string `json:"source,omitempty"`

	// clipboard
	Format    string `json:"format,omitempty"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
	SHA256    string `json:"sha256,omitempty"`

	// user_takeover
	Scope string `json:"scope,omitempty"`

	// user_takeover / stop
	Reason string `json:"reason,omitempty"`

	// stop
	Epoch int64 `json:"epoch,omitempty"`

	// profile_changed
	ProfileID string `json:"profile_id,omitempty"`
	Version   int64  `json:"version,omitempty"`
	Revision  int64  `json:"revision,omitempty"`
	UpdatedBy string `json:"updated_by,omitempty"`

	// error
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

// EventStreamStatus is the redacted, operator-readable state of the stream. It
// never includes a token, request body or event payload.
type EventStreamStatus struct {
	Connected     bool      `json:"connected"`
	AuthFailed    bool      `json:"authFailed"`
	Gap           bool      `json:"gap"`
	Endpoint      string    `json:"endpoint,omitempty"`
	LastEventID   string    `json:"lastEventId,omitempty"`
	Reconnects    int       `json:"reconnects"`
	Events        int       `json:"events"`
	LastEventType string    `json:"lastEventType,omitempty"`
	LastEventAt   time.Time `json:"lastEventAt,omitempty"`
	LastError     string    `json:"lastError,omitempty"`
}

// SSEFrame is one raw SSE dispatch (the data buffer joined by newlines).
type SSEFrame struct {
	Event string
	ID    string
	Data  string
}

// SSELimits bounds one stream's parser. Zero fields use the defaults.
type SSELimits struct {
	MaxLineBytes  int
	MaxDataBytes  int
	MaxEventBytes int
}

func (l SSELimits) normalized() SSELimits {
	if l.MaxLineBytes <= 0 {
		l.MaxLineBytes = DefaultEventMaxLineBytes
	}
	if l.MaxDataBytes <= 0 {
		l.MaxDataBytes = DefaultEventMaxDataBytes
	}
	if l.MaxEventBytes <= 0 {
		l.MaxEventBytes = DefaultEventMaxEventSize
	}
	return l
}

// SSEParser reads the contract's SSE framing: `event`, `id`, multi-line
// `data`, comments (`: ping`), blank-line dispatch, and unknown fields ignored.
// Lines are bounded; an over-long line is an error rather than an allocation.
type SSEParser struct {
	scanner *bufio.Scanner
	limits  SSELimits
}

// NewSSEParser builds a parser over r. The scanner buffer is capped at the
// line limit.
func NewSSEParser(r io.Reader, limits SSELimits) *SSEParser {
	limits = limits.normalized()
	scanner := bufio.NewScanner(r)
	scanner.Split(splitSSELines)
	scanner.Buffer(make([]byte, 0, 4096), limits.MaxLineBytes)
	return &SSEParser{scanner: scanner, limits: limits}
}

// Next returns the next dispatched SSE frame. Comments and events without a
// data buffer are skipped. An incomplete event at EOF is discarded, matching
// the SSE spec (the contract never dispatches a half frame).
func (p *SSEParser) Next() (SSEFrame, error) {
	var frame SSEFrame
	var data []byte
	for p.scanner.Scan() {
		line := p.scanner.Text()
		if len(line) > p.limits.MaxLineBytes {
			return SSEFrame{}, ErrEventStreamTooLarge
		}
		if line == "" {
			if len(data) == 0 {
				// An id-only block is still a cursor update (SSE spec); surface it
				// so the client can advance Last-Event-ID without a JSON event.
				if frame.ID != "" {
					return frame, nil
				}
				frame = SSEFrame{}
				continue
			}
			// SSE removes exactly one trailing newline from the data buffer.
			frame.Data = strings.TrimSuffix(string(data), "\n")
			return frame, nil
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, found := strings.Cut(line, ":")
		if !found {
			value = ""
		}
		if strings.HasPrefix(value, " ") {
			value = value[1:]
		}
		switch field {
		case "event":
			frame.Event = value
		case "id":
			frame.ID = value
		case "data":
			// The SSE data buffer appends value + "\n" for every data line, so a
			// leading empty data line is preserved as a leading newline.
			if len(data)+len(value)+1 > p.limits.MaxDataBytes {
				return SSEFrame{}, ErrEventStreamTooLarge
			}
			data = append(data, value...)
			data = append(data, '\n')
		case "retry":
			// The contract does not require consuming the server's retry hint;
			// Keel's own bounded backoff is authoritative.
		default:
			// Unknown fields are ignored (forward compatibility).
		}
		if len(frame.Event)+len(frame.ID)+len(data) > p.limits.MaxEventBytes {
			return SSEFrame{}, ErrEventStreamTooLarge
		}
	}
	if err := p.scanner.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return SSEFrame{}, ErrEventStreamTooLarge
		}
		return SSEFrame{}, err
	}
	return SSEFrame{}, io.EOF
}

// splitSSELines accepts LF, CRLF and lone CR line endings while bounding each
// line through the scanner's buffer limit.
func splitSSELines(data []byte, atEOF bool) (int, []byte, error) {
	for index, char := range data {
		switch char {
		case '\n':
			return index + 1, data[:index], nil
		case '\r':
			if index+1 < len(data) {
				if data[index+1] == '\n' {
					return index + 2, data[:index], nil
				}
				return index + 1, data[:index], nil
			}
			if atEOF {
				return index + 1, data[:index], nil
			}
			// A CR at the buffer edge may be the first half of CRLF.
			return 0, nil, nil
		}
	}
	if atEOF {
		if len(data) == 0 {
			return 0, nil, nil
		}
		return len(data), data, nil
	}
	return 0, nil, nil
}

// parseEvent turns one dispatched frame into a typed event. Unknown event
// types are preserved (the supervisor ignores them); malformed JSON is a
// stream error so the client reconnects instead of acting on garbage.
func parseEvent(frame SSEFrame) (Event, error) {
	if strings.TrimSpace(frame.Data) == "" {
		return Event{}, fmt.Errorf("%w: empty data", ErrEventStreamMalformed)
	}
	var event Event
	if err := json.Unmarshal([]byte(frame.Data), &event); err != nil {
		return Event{}, fmt.Errorf("%w: %v", ErrEventStreamMalformed, err)
	}
	if event.Type == "" {
		event.Type = strings.TrimSpace(frame.Event)
	}
	if event.Type == "" {
		return Event{}, fmt.Errorf("%w: missing event type", ErrEventStreamMalformed)
	}
	// The SSE id is the resume cursor, not a JSON field.
	event.ID = frame.ID
	return event, nil
}

// EventStreamError is a stream-level `event: error` (for example
// event_overrun). The supervisor treats it as a transport reconnect signal,
// never as a takeover.
type EventStreamError struct {
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
	Event   Event  `json:"-"`
}

func (e *EventStreamError) Error() string {
	if e == nil {
		return "deskcu: event stream error"
	}
	if e.Message != "" {
		return fmt.Sprintf("deskcu: event stream %s: %s", e.Code, e.Message)
	}
	return fmt.Sprintf("deskcu: event stream %s", e.Code)
}

// EventStreamOptions configures the subscription. BaseURL is an explicit
// endpoint; Discover is the per-connection discovery hook used by
// NewEnvironmentEventStream so a Desk restart with a new random port is picked
// up on the next reconnect. Both are health-checked before any Bearer is sent.
type EventStreamOptions struct {
	BaseURL string
	// Discover re-resolves the endpoint before every connection. It must return
	// a loopback origin; the client re-validates it each time.
	Discover       func() (string, error)
	Token          TokenSource
	HTTPClient     *http.Client
	IdleTimeout    time.Duration
	HealthTimeout  time.Duration
	InitialBackoff time.Duration
	MaxBackoff     time.Duration
	// Jitter is the fractional backoff jitter (0.2 = ±20%). Zero uses the
	// default 0.2; a negative value disables jitter (deterministic tests).
	Jitter    float64
	Limits    SSELimits
	Logger    *slog.Logger
	Now       func() time.Time
	RandFloat func() float64
}

// EventStreamClient subscribes to one Desk CU event endpoint.
type EventStreamClient struct {
	explicitBaseURL string
	discover        func() (string, error)
	token           TokenSource
	http            *http.Client
	idleTimeout     time.Duration
	healthTimeout   time.Duration
	initialBackoff  time.Duration
	maxBackoff      time.Duration
	jitter          float64
	limits          SSELimits
	log             *slog.Logger
	now             func() time.Time
	randFloat       func() float64

	mu     sync.Mutex
	status EventStreamStatus
}

// NewEventStreamClient validates the loopback origin and builds the client.
// The URL is checked before any token is read or request sent.
func NewEventStreamClient(options EventStreamOptions) (*EventStreamClient, error) {
	if strings.TrimSpace(options.BaseURL) == "" && options.Discover == nil {
		return nil, &DiscoveryError{Stage: "endpoint", Err: ErrUnavailable}
	}
	baseURL := ""
	if strings.TrimSpace(options.BaseURL) != "" {
		validated, err := ValidateBaseURL(options.BaseURL)
		if err != nil {
			return nil, err
		}
		baseURL = validated
	}
	token := options.Token
	if token == nil {
		token = EnvironmentToken{}
	}
	client := options.HTTPClient
	if client == nil {
		dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.DialContext = dialer.DialContext
		transport.ResponseHeaderTimeout = 10 * time.Second
		client = &http.Client{Transport: transport}
	} else {
		// Never mutate a caller's client; install the redirect guard on a copy.
		cloned := *client
		client = &cloned
	}
	// A stream must not inherit a whole-request timeout: the 45s idle watchdog
	// and the caller's context are the stop conditions. Header/health reads have
	// their own bounds.
	client.Timeout = 0
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return ErrEventStreamRedirect
	}
	if options.IdleTimeout <= 0 {
		options.IdleTimeout = DefaultEventIdleTimeout
	}
	if options.HealthTimeout <= 0 {
		options.HealthTimeout = DefaultEventHealthTimeout
	}
	if options.InitialBackoff <= 0 {
		options.InitialBackoff = DefaultEventMinBackoff
	}
	if options.MaxBackoff <= 0 {
		options.MaxBackoff = DefaultEventMaxBackoff
	}
	if options.MaxBackoff < options.InitialBackoff {
		options.MaxBackoff = options.InitialBackoff
	}
	if options.Jitter < 0 {
		options.Jitter = 0
	} else if options.Jitter == 0 {
		// Jitter is on by default so synchronized reconnects do not stampede a
		// restarted Desk. A caller needing deterministic tests sets RandFloat.
		options.Jitter = 0.2
	}
	if options.Jitter > 1 {
		options.Jitter = 1
	}
	log := options.Logger
	if log == nil {
		log = slog.Default()
	}
	now := options.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	randFloat := options.RandFloat
	if randFloat == nil {
		randFloat = rand.Float64
	}
	return &EventStreamClient{
		explicitBaseURL: baseURL,
		discover:        options.Discover,
		token:           token,
		http:            client,
		idleTimeout:     options.IdleTimeout,
		healthTimeout:   options.HealthTimeout,
		initialBackoff:  options.InitialBackoff,
		maxBackoff:      options.MaxBackoff,
		jitter:          options.Jitter,
		limits:          options.Limits.normalized(),
		log:             log,
		now:             now,
		randFloat:       randFloat,
	}, nil
}

// NewEnvironmentEventStream validates the explicit endpoint first, then reads
// the token. The non-explicit path installs a per-connection Discover hook so a
// Desk restart with a new random port is picked up on reconnect. A deployment
// without a Desk CU endpoint or without a paired token is configured=false;
// an invalid explicit endpoint is a real error, never disguised as absent.
func NewEnvironmentEventStream(options EventStreamOptions) (*EventStreamClient, bool, error) {
	if explicit := strings.TrimSpace(options.BaseURL); explicit != "" {
		if _, err := ValidateBaseURL(explicit); err != nil {
			return nil, false, err
		}
	} else {
		if _, err := DiscoverEndpoint(); err != nil {
			if errors.Is(err, ErrUnavailable) {
				return nil, false, nil
			}
			return nil, false, err
		}
		if options.Discover == nil {
			options.Discover = DiscoverEndpoint
		}
	}
	if options.Token == nil {
		options.Token = EnvironmentToken{}
	}
	// Fail before construction when this deployment is unpaired. The token
	// value is used only for this liveness check; it is never logged. A plain
	// missing credential is "not configured"; a malformed/unreadable file is a
	// real configuration error the caller should surface (still fail-open for
	// serve).
	if _, err := options.Token.Token(context.Background()); err != nil {
		if err == ErrAuthMissing {
			return nil, false, nil
		}
		return nil, false, err
	}
	client, err := NewEventStreamClient(options)
	if err != nil {
		return nil, false, err
	}
	return client, true, nil
}

// Status returns a copy of the redacted stream state.
func (c *EventStreamClient) Status() EventStreamStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status
}

func (c *EventStreamClient) setStatus(update func(*EventStreamStatus)) {
	c.mu.Lock()
	update(&c.status)
	c.mu.Unlock()
}

// Run subscribes, reconnects with bounded backoff until the context ends, and
// returns only a context error or a permanent refusal (auth/contract/redirect).
// onEvent is called synchronously in stream order.
func (c *EventStreamClient) Run(ctx context.Context, lastEventID string, onEvent func(Event)) error {
	if onEvent == nil {
		onEvent = func(Event) {}
	}
	currentID := strings.TrimSpace(lastEventID)
	base := c.initialBackoff
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		wrapped := func(event Event) {
			switch event.Type {
			case EventHello:
				if event.Gap {
					// The server did not retain the missed window. Do not replay a
					// stale cursor; the next connection starts fresh and the
					// supervisor must re-observe before acting.
					currentID = ""
				}
				// Do not reset the backoff here: a server that connects and
				// immediately flaps would otherwise reset it forever.
			default:
				if validEventID(event.ID) {
					currentID = event.ID
					// A real event proves the stream is healthy; only then is the
					// backoff reset for the next disconnection.
					base = c.initialBackoff
				}
			}
			c.noteEvent(event)
			onEvent(event)
		}
		err := c.streamOnce(ctx, &currentID, wrapped)
		if ctx.Err() != nil {
			c.setStatus(func(status *EventStreamStatus) { status.Connected = false })
			return ctx.Err()
		}
		if err == nil {
			err = io.EOF
		}
		if isPermanentEventError(err) {
			c.setStatus(func(status *EventStreamStatus) {
				status.Connected = false
				status.LastError = err.Error()
				status.AuthFailed = IsAuthMissing(err)
			})
			if c.log != nil {
				c.log.Warn("desk CU event stream refused; not retrying", "err", err)
			}
			return err
		}
		c.setStatus(func(status *EventStreamStatus) {
			status.Connected = false
			status.LastError = err.Error()
			status.Reconnects++
		})
		if c.log != nil {
			c.log.Warn("desk CU event stream disconnected; reconnecting", "err", err, "reconnects", c.Status().Reconnects)
		}
		wait := jitteredBackoff(base, c.jitter, c.randFloat)
		base = growBackoff(base, c.maxBackoff)
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (c *EventStreamClient) noteEvent(event Event) {
	c.mu.Lock()
	c.status.Events++
	c.status.LastEventType = event.Type
	c.status.LastEventAt = c.now()
	if event.Type == EventHello {
		if event.Gap {
			// A gap is sticky: it remains observable until the supervisor/operator
			// has re-observed. A follow-up reconnect does not erase the fact that
			// events were missed.
			c.status.Gap = true
		}
	}
	if validEventID(event.ID) && event.Type != EventHello {
		c.status.LastEventID = event.ID
	}
	c.mu.Unlock()
}

func (c *EventStreamClient) streamOnce(ctx context.Context, lastEventID *string, onEvent func(Event)) error {
	baseURL, err := c.resolveBaseURL()
	if err != nil {
		return err
	}
	// Verify the Desk identity before reading or sending the Bearer. A stale
	// endpoint.json can point at any loopback listener after a restart; without
	// this probe the token would be sent to it.
	if err := c.verifyHealth(ctx, baseURL); err != nil {
		return err
	}
	c.setStatus(func(status *EventStreamStatus) { status.Endpoint = baseURL })
	// Resolve the token per connection so a rotation/re-pair is picked up, but
	// never retry a connection with a token the server already refused.
	token, err := c.token.Token(ctx)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/cu/v1/events", nil)
	if err != nil {
		return &APIError{Code: "desk_unavailable", Message: "build event stream request", Cause: err}
	}
	request.Header.Set("Accept", "text/event-stream")
	request.Header.Set("Cache-Control", "no-cache")
	request.Header.Set("Desk-CU-Contract", strconv.Itoa(ContractVersion))
	if *lastEventID != "" && validEventID(*lastEventID) {
		request.Header.Set("Last-Event-ID", *lastEventID)
	}
	// The token lives only in this header; no error path formats it.
	request.Header.Set("Authorization", "Bearer "+token)

	response, err := c.http.Do(request)
	if err != nil {
		if errors.Is(err, ErrEventStreamRedirect) {
			return ErrEventStreamRedirect
		}
		return &APIError{Code: "desk_unavailable", Message: "event stream request failed", Cause: err}
	}
	defer response.Body.Close()

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		raw := readBoundedBody(response.Body, 64<<10, c.healthTimeout)
		return applyRetryAfter(decodeError(response.StatusCode, raw), response.Header)
	}
	if contract := strings.TrimSpace(response.Header.Get("Desk-CU-Contract")); contract != "" && contract != strconv.Itoa(ContractVersion) {
		return fmt.Errorf("%w: Desk-CU-Contract %q", ErrEventStreamContract, contract)
	}
	contentType := strings.ToLower(strings.TrimSpace(strings.Split(response.Header.Get("Content-Type"), ";")[0]))
	if contentType != "text/event-stream" {
		return fmt.Errorf("%w: %q", ErrEventStreamContentType, contentType)
	}

	c.setStatus(func(status *EventStreamStatus) {
		status.Connected = true
		status.AuthFailed = false
	})
	body := newIdleBody(response.Body, c.idleTimeout)
	defer body.Close()

	parser := NewSSEParser(body, c.limits)
	for {
		frame, readErr := parser.Next()
		if readErr != nil {
			if body.TimedOut() {
				return ErrEventStreamIdleTimeout
			}
			if errors.Is(readErr, io.EOF) {
				return io.EOF
			}
			return readErr
		}
		if strings.TrimSpace(frame.Data) == "" {
			// id-only frame: advance the resume cursor without dispatching JSON.
			if validEventID(frame.ID) {
				*lastEventID = frame.ID
				c.setStatus(func(status *EventStreamStatus) { status.LastEventID = frame.ID })
			}
			continue
		}
		event, parseErr := parseEvent(frame)
		if parseErr != nil {
			return parseErr
		}
		if event.Type == EventHello && event.ContractVersion != 0 && event.ContractVersion != ContractVersion {
			return fmt.Errorf("%w: hello contract_version=%d", ErrEventStreamContract, event.ContractVersion)
		}
		onEvent(event)
		if event.Type == EventError {
			return &EventStreamError{Code: event.Code, Message: event.Message, Event: event}
		}
	}
}

// resolveBaseURL re-discovers the endpoint on every connection when the client
// was built from environment discovery. The explicit endpoint is validated once
// at construction (and health-checked every connection).
func (c *EventStreamClient) resolveBaseURL() (string, error) {
	if c.discover == nil {
		return c.explicitBaseURL, nil
	}
	raw, err := c.discover()
	if err != nil {
		return "", err
	}
	return ValidateBaseURL(raw)
}

// verifyHealth probes GET /cu/v1/health without a Bearer and requires the
// Desk contract's identity fields. The request is bounded by HealthTimeout.
func (c *EventStreamClient) verifyHealth(ctx context.Context, baseURL string) error {
	healthCtx, cancel := context.WithTimeout(ctx, c.healthTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(healthCtx, http.MethodGet, baseURL+"/cu/v1/health", nil)
	if err != nil {
		return &APIError{Code: "desk_unavailable", Message: "build health request", Cause: err}
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Desk-CU-Contract", strconv.Itoa(ContractVersion))
	response, err := c.http.Do(request)
	if err != nil {
		if errors.Is(err, ErrEventStreamRedirect) {
			return ErrEventStreamRedirect
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if healthCtx.Err() != nil {
			// The health probe's own deadline is a transient unavailable state,
			// never the permanent context cancellation Run uses to stop.
			return fmt.Errorf("%w: health probe timeout", ErrUnavailable)
		}
		return &APIError{Code: "desk_unavailable", Message: "health request failed", Cause: err}
	}
	defer response.Body.Close()
	raw := readBoundedBody(response.Body, 64<<10, c.healthTimeout)
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		// A health probe is unauthenticated and is exactly how a stale endpoint
		// is detected. Any health 4xx (401/403/404/...) means "this is not a
		// ready Desk at this address": retry and re-discover, never treat it as a
		// permanent auth/contract refusal.
		return fmt.Errorf("%w: health HTTP %d", ErrEventStreamIdentity, response.StatusCode)
	}
	if contract := strings.TrimSpace(response.Header.Get("Desk-CU-Contract")); contract != strconv.Itoa(ContractVersion) {
		return fmt.Errorf("%w: health Desk-CU-Contract %q", ErrEventStreamIdentity, contract)
	}
	contentType := strings.ToLower(strings.TrimSpace(strings.Split(response.Header.Get("Content-Type"), ";")[0]))
	if contentType != "application/json" {
		return fmt.Errorf("%w: health content type %q", ErrEventStreamIdentity, contentType)
	}
	var health struct {
		OK              bool   `json:"ok"`
		ContractVersion int    `json:"contract_version"`
		ServerVersion   string `json:"server_version"`
		Stopped         *bool  `json:"stopped"`
		Auth            string `json:"auth"`
	}
	if err := json.Unmarshal(raw, &health); err != nil {
		return fmt.Errorf("%w: %v", ErrEventStreamIdentity, err)
	}
	// Residual threat boundary: v1 has no challenge/response, so a same-user
	// loopback listener that perfectly mimics these fields can still be
	// mistaken for Desk. Keel guarantees only that no Bearer is sent before the
	// probe succeeds, and that a stale/wrong listener is rejected on the
	// observable contract shape.
	if !health.OK || health.ContractVersion != ContractVersion || health.Stopped == nil ||
		!strings.Contains(health.ServerVersion, ".") || health.Auth != "required" {
		return fmt.Errorf("%w: ok=%v contract_version=%d server_version=%q stopped=%v auth=%q",
			ErrEventStreamIdentity, health.OK, health.ContractVersion, health.ServerVersion,
			health.Stopped != nil, health.Auth)
	}
	return nil
}

// readBoundedBody reads at most limit bytes and gives up after timeout by
// closing the body. The reader owns the result through a channel, so a late
// Read cannot race the returned slice. On timeout it waits briefly for Close to
// unblock the reader; if the transport does not honor Close it returns nil.
// Residual: an ill-behaved body whose Close never unblocks Read leaves one
// bounded reader goroutine parked; the production health client closes the HTTP
// transport, which does unblock it, and the caller never waits unbounded.
func readBoundedBody(body io.ReadCloser, limit int64, timeout time.Duration) []byte {
	if timeout <= 0 {
		timeout = DefaultEventHealthTimeout
	}
	type result struct{ raw []byte }
	done := make(chan result, 1)
	go func() {
		raw, _ := io.ReadAll(io.LimitReader(body, limit))
		done <- result{raw: raw}
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case res := <-done:
		return res.raw
	case <-timer.C:
		_ = body.Close()
		grace := time.NewTimer(250 * time.Millisecond)
		defer grace.Stop()
		select {
		case res := <-done:
			return res.raw
		case <-grace.C:
			return nil
		}
	}
}

// IsPermanentEventStreamError reports whether a subscription failure should
// stop retrying (auth/contract/redirect). Transient discovery/health/timeout
// errors return false so the caller re-discovers and retries.
func IsPermanentEventStreamError(err error) bool {
	return isPermanentEventError(err)
}

// isPermanentEventError classifies a stream failure. Auth, contract,
// content-type, redirect and non-retryable 4xx answers stop the subscription;
// transport errors, 5xx, 429 and malformed frames reconnect.
func isPermanentEventError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	if errors.Is(err, ErrAuthMissing) || errors.Is(err, ErrEventStreamContract) ||
		errors.Is(err, ErrEventStreamContentType) || errors.Is(err, ErrEventStreamRedirect) {
		return true
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Status >= 400 && apiErr.Status < 500 &&
		apiErr.Status != http.StatusRequestTimeout && apiErr.Status != http.StatusTooManyRequests {
		return true
	}
	return false
}

// validEventID accepts the contract's service-level monotonically increasing
// integer id. Empty, non-numeric and negative values never move the cursor and
// are never sent as Last-Event-ID.
func validEventID(id string) bool {
	id = strings.TrimSpace(id)
	if id == "" {
		return false
	}
	value, err := strconv.ParseInt(id, 10, 64)
	return err == nil && value >= 0
}

func growBackoff(base, max time.Duration) time.Duration {
	if base <= 0 {
		base = DefaultEventMinBackoff
	}
	if max <= 0 {
		max = DefaultEventMaxBackoff
	}
	next := base * 2
	if next > max {
		next = max
	}
	return next
}

func jitteredBackoff(base time.Duration, jitter float64, randFloat func() float64) time.Duration {
	if base <= 0 {
		base = DefaultEventMinBackoff
	}
	if jitter <= 0 || randFloat == nil {
		return base
	}
	delta := float64(base) * jitter
	wait := time.Duration(float64(base) + (randFloat()*2-1)*delta)
	if wait < time.Millisecond {
		wait = time.Millisecond
	}
	return wait
}

// idleBody closes the response when no byte arrives for idle. Closing the body
// unblocks a pending Read with an error, which streamOnce maps to
// ErrEventStreamIdleTimeout.
type idleBody struct {
	body     io.ReadCloser
	idle     time.Duration
	last     atomic.Int64
	done     chan struct{}
	once     sync.Once
	timedOut atomic.Bool
}

func newIdleBody(body io.ReadCloser, idle time.Duration) *idleBody {
	wrapped := &idleBody{body: body, idle: idle, done: make(chan struct{})}
	wrapped.last.Store(time.Now().UnixNano())
	if idle > 0 {
		go wrapped.watch()
	}
	return wrapped
}

func (b *idleBody) Read(p []byte) (int, error) {
	count, err := b.body.Read(p)
	if count > 0 {
		b.last.Store(time.Now().UnixNano())
	}
	return count, err
}

func (b *idleBody) watch() {
	interval := b.idle / 4
	if interval < 10*time.Millisecond {
		interval = 10 * time.Millisecond
	}
	if interval > time.Second {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-b.done:
			return
		case <-ticker.C:
			last := time.Unix(0, b.last.Load())
			if time.Since(last) < b.idle {
				continue
			}
			b.timedOut.Store(true)
			_ = b.body.Close()
			return
		}
	}
}

// Close implements io.ReadCloser. It is idempotent and stops the watchdog.
func (b *idleBody) Close() error {
	if b == nil || b.body == nil {
		return nil
	}
	b.once.Do(func() { close(b.done) })
	return b.body.Close()
}

// TimedOut reports whether the watchdog closed the body.
func (b *idleBody) TimedOut() bool { return b != nil && b.timedOut.Load() }
