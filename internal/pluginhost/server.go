package pluginhost

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jixoai/keel/internal/pluginregistry"
)

// Stored outcome statuses an IdempotencyStore persists. StatusError is a
// completed known failure; StatusUnknown means the plugin cannot classify the
// outcome, so a replay must stay unknown.
const (
	StoredOK      = statusOK
	StoredError   = statusError
	StoredUnknown = statusUnknown
)

// StoredResult is the durable record for one idempotency key. Method and
// Fingerprint bind the key to one call: a replay with a different method or
// params is a conflict, never a success.
type StoredResult struct {
	Method      string          `json:"method"`
	Fingerprint string          `json:"fingerprint"`
	Status      string          `json:"status"`
	Result      json.RawMessage `json:"result,omitempty"`
	Error       string          `json:"error,omitempty"`
}

func (s StoredResult) clone() StoredResult {
	s.Result = cloneRaw(s.Result)
	return s
}

func validStoredStatus(status string) bool {
	switch status {
	case StoredOK, StoredError, StoredUnknown:
		return true
	default:
		return false
	}
}

// validateStoredResult refuses a record that cannot be replayed truthfully.
func validateStoredResult(stored StoredResult) string {
	if !validStoredStatus(stored.Status) {
		return "stored outcome has an invalid status"
	}
	if stored.Result != nil && !json.Valid(stored.Result) {
		return "stored outcome has invalid JSON"
	}
	if len(stored.Result) > MaxFrameBytes {
		return "stored outcome is too large"
	}
	if len(stored.Error) > MaxErrorMessageBytes {
		return "stored outcome error is too long"
	}
	return ""
}

// IdempotencyStore is the plugin-owned durable record of completed calls. The
// host never provides this storage: a real plugin backs it with its own
// namespace, so a retry after a plugin restart replays the stored outcome
// instead of executing twice. Implementations must be safe for concurrent use
// and should make Save atomic for a key. The store is keyed by idempotency key;
// the record carries method and params fingerprint so the server can reject a
// key reused for a different call.
//
// Durable reports whether records survive a plugin process restart. A process
// plugin must use a durable store unless ServerOptions.AllowEphemeralStore is
// explicitly set (tests only).
type IdempotencyStore interface {
	Lookup(ctx context.Context, key string) (StoredResult, bool, error)
	Save(ctx context.Context, key string, result StoredResult) error
	Durable() bool
}

// MemoryIdempotencyStore is a process-local store for tests and simple plugins.
// It is deliberately not durable; a real plugin uses its storage namespace.
// The first saved result for a key wins.
type MemoryIdempotencyStore struct {
	mu    sync.Mutex
	items map[string]StoredResult
}

// Durable implements IdempotencyStore.
func (s *MemoryIdempotencyStore) Durable() bool { return false }

// NewMemoryIdempotencyStore builds an empty in-memory store.
func NewMemoryIdempotencyStore() *MemoryIdempotencyStore {
	return &MemoryIdempotencyStore{items: make(map[string]StoredResult)}
}

// Lookup implements IdempotencyStore.
func (s *MemoryIdempotencyStore) Lookup(_ context.Context, key string) (StoredResult, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, ok := s.items[key]
	return stored.clone(), ok, nil
}

// Save implements IdempotencyStore.
func (s *MemoryIdempotencyStore) Save(_ context.Context, key string, result StoredResult) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.items[key]; exists {
		return nil
	}
	s.items[key] = result.clone()
	return nil
}

// Len reports the number of stored keys.
func (s *MemoryIdempotencyStore) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.items)
}

// Handler executes one plugin method. A nil error means the call completed and
// result is its JSON payload (nil is encoded as null). A returned error is a
// completed known failure unless it is ErrAbort or the server context was
// canceled. A panic is not recovered: the process exits and the host records an
// unknown outcome, which is the truthful classification.
//
// Concurrent keys may be handled concurrently across connections; calls with
// the same idempotency key are serialized inside this process. A Handler must
// therefore be safe for concurrent use and must not assume one call at a time.
type Handler interface {
	Handle(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error)
}

// HandlerFunc adapts a function to Handler.
type HandlerFunc func(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error)

// Handle implements Handler.
func (f HandlerFunc) Handle(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	return f(ctx, method, params)
}

// ServerOptions configures Serve. Identity fields fall back to the
// KEEL_PLUGIN_* environment variables, which is how a supervisor supplies them.
type ServerOptions struct {
	ID           string
	Version      string
	Capabilities []string
	// RunID is the per-launch nonce echoed in the handshake and written next to
	// the endpoint. Defaults to KEEL_PLUGIN_RUN_ID; Serve requires one.
	RunID string
	// Handler is required and may be called concurrently for different keys.
	Handler Handler
	// Idempotency is the plugin's durable outcome store. It is required for a
	// process plugin and must report Durable() true unless AllowEphemeralStore
	// is set for tests.
	Idempotency IdempotencyStore
	// AllowEphemeralStore permits a non-durable store (tests/development only).
	AllowEphemeralStore bool
	// Token is the expected handshake secret. Defaults to KEEL_PLUGIN_TOKEN.
	Token string
	// RendezvousPath is where the resolved endpoint is published. Defaults to
	// KEEL_PLUGIN_RENDEZVOUS.
	RendezvousPath string
	// HandshakeTimeout bounds the pre-auth first frame; it is the pre-auth idle
	// deadline. Default 5s.
	HandshakeTimeout time.Duration
	// IdleTimeout closes an authenticated connection that goes quiet for this
	// long. Default 5m.
	IdleTimeout time.Duration
	// WriteTimeout bounds one response write. Default 30s.
	WriteTimeout time.Duration
	// StoreTimeout bounds one idempotency Save on a background context.
	// Default 5s.
	StoreTimeout time.Duration
	// MaxConnections caps concurrent connections before authentication.
	// Default 8.
	MaxConnections int
	// AllowNoAuth disables the token check. It exists for standalone plugin
	// development; a supervisor always supplies a token.
	AllowNoAuth bool
	Logger      *slog.Logger
}

// Serve listens for the kernel, publishes the endpoint, and serves until the
// context is canceled or a shutdown request arrives. It returns nil for both
// normal shutdown paths.
func Serve(ctx context.Context, opts ServerOptions) error {
	server, err := newServer(ctx, opts)
	if err != nil {
		return err
	}
	if record, err := readRendezvousRecord(server.rendezvous); err == nil {
		if endpointAccepting(record.Endpoint) {
			return fmt.Errorf("%w: %s", ErrEndpointLive, record.Endpoint)
		}
		if processAlive(record.PID) {
			return fmt.Errorf("%w: pid %d from existing rendezvous", ErrProcessAlive, record.PID)
		}
	}
	listener, endpoint, socketPath, err := listenLocal(server.rendezvous)
	if err != nil {
		return err
	}
	server.listener = listener
	if err := writeRendezvous(server.rendezvous, endpoint, server.runID, os.Getpid()); err != nil {
		_ = listener.Close()
		if socketPath != "" {
			_ = os.Remove(socketPath)
		}
		return err
	}
	defer func() {
		_ = listener.Close()
		if socketPath != "" {
			_ = removeSocketIfStale(socketPath)
		}
		removeRendezvousIfCurrent(server.rendezvous, endpoint, server.runID, os.Getpid())
	}()

	go func() {
		select {
		case <-ctx.Done():
			server.shutdown()
		case <-server.stop:
		}
	}()

	for {
		conn, err := listener.Accept()
		if err != nil {
			select {
			case <-server.stop:
				server.wg.Wait()
				return nil
			default:
			}
			if ctx.Err() != nil {
				server.shutdown()
				server.wg.Wait()
				return nil
			}
			server.shutdown()
			server.wg.Wait()
			return fmt.Errorf("pluginhost: accept: %w", err)
		}
		server.wg.Add(1)
		if !server.track(conn) {
			server.wg.Done()
			_ = conn.Close()
			continue
		}
		go func() {
			defer server.wg.Done()
			defer server.untrack(conn)
			server.handleConn(conn)
		}()
	}
}

type server struct {
	ctx              context.Context
	cancel           context.CancelFunc
	id               string
	version          string
	capabilities     []string
	runID            string
	token            string
	rendezvous       string
	handler          Handler
	store            IdempotencyStore
	handshakeTimeout time.Duration
	idleTimeout      time.Duration
	writeTimeout     time.Duration
	storeTimeout     time.Duration
	maxConnections   int
	logger           *slog.Logger

	mu       sync.Mutex
	listener net.Listener
	conns    map[net.Conn]struct{}
	closed   bool

	stop     chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup
	keys     keyedMutex
}

func newServer(ctx context.Context, opts ServerOptions) (*server, error) {
	id := opts.ID
	if id == "" {
		id = os.Getenv(EnvPluginID)
	}
	version := opts.Version
	if version == "" {
		version = os.Getenv(EnvPluginVersion)
	}
	capabilities := append([]string(nil), opts.Capabilities...)
	if len(capabilities) == 0 {
		capabilities = capabilitiesFromEnvironment(os.Getenv(EnvPluginCapabilities))
	}
	identity := pluginregistry.Manifest{
		ID:           id,
		Version:      version,
		Runtime:      pluginregistry.RuntimeInProc,
		Capabilities: capabilities,
	}
	if err := identity.Validate(); err != nil {
		return nil, err
	}
	runID := opts.RunID
	if runID == "" {
		runID = os.Getenv(EnvRunID)
	}
	if runID == "" {
		return nil, errors.New("pluginhost: a plugin run id is required")
	}
	token := opts.Token
	if token == "" {
		token = os.Getenv(EnvToken)
	}
	if token == "" && !opts.AllowNoAuth {
		return nil, errors.New("pluginhost: a plugin token is required (or AllowNoAuth)")
	}
	rendezvous := opts.RendezvousPath
	if rendezvous == "" {
		rendezvous = os.Getenv(EnvRendezvous)
	}
	if strings.TrimSpace(rendezvous) == "" {
		return nil, errors.New("pluginhost: a rendezvous path is required")
	}
	if opts.Handler == nil {
		return nil, errors.New("pluginhost: a plugin handler is required")
	}
	if opts.Idempotency == nil {
		return nil, errors.New("pluginhost: a process plugin requires an idempotency store")
	}
	if !opts.Idempotency.Durable() && !opts.AllowEphemeralStore {
		return nil, errors.New("pluginhost: a process plugin requires a durable idempotency store (or AllowEphemeralStore)")
	}
	handshakeTimeout := opts.HandshakeTimeout
	if handshakeTimeout <= 0 {
		handshakeTimeout = defaultHandshakeTimeout
	}
	idleTimeout := opts.IdleTimeout
	if idleTimeout <= 0 {
		idleTimeout = 5 * time.Minute
	}
	writeTimeout := opts.WriteTimeout
	if writeTimeout <= 0 {
		writeTimeout = 30 * time.Second
	}
	storeTimeout := opts.StoreTimeout
	if storeTimeout <= 0 {
		storeTimeout = 5 * time.Second
	}
	maxConnections := opts.MaxConnections
	if maxConnections <= 0 {
		maxConnections = 8
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	serverCtx, cancel := context.WithCancel(ctx)
	return &server{
		ctx:              serverCtx,
		cancel:           cancel,
		id:               id,
		version:          version,
		capabilities:     capabilities,
		runID:            runID,
		token:            token,
		rendezvous:       rendezvous,
		handler:          opts.Handler,
		store:            opts.Idempotency,
		handshakeTimeout: handshakeTimeout,
		idleTimeout:      idleTimeout,
		writeTimeout:     writeTimeout,
		storeTimeout:     storeTimeout,
		maxConnections:   maxConnections,
		logger:           logger,
		conns:            make(map[net.Conn]struct{}),
		stop:             make(chan struct{}),
	}, nil
}

func (s *server) handleConn(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	reader := bufio.NewReader(conn)
	writer := bufio.NewWriter(&deadlineWriter{conn: conn, timeout: s.writeTimeout})
	_ = conn.SetReadDeadline(time.Now().Add(s.handshakeTimeout))

	frame, err := readFrame(reader)
	if err != nil {
		s.logger.Debug("plugin handshake read failed", "plugin", s.id, "err", err)
		return
	}
	var hello wireRequest
	if err := json.Unmarshal(frame, &hello); err != nil {
		_ = s.writeError(writer, "", kindHello, "invalid handshake frame")
		return
	}
	if hello.Protocol != ProtocolVersion {
		_ = s.writeError(writer, hello.ID, kindHello, "unsupported protocol version")
		return
	}
	if hello.Kind != kindHello || hello.ID == "" || len(hello.ID) > MaxRequestIDBytes {
		_ = s.writeError(writer, hello.ID, kindHello, "the first frame must be a hello")
		return
	}
	if !s.authorized(hello.Token) {
		_ = s.writeError(writer, hello.ID, kindHello, "authentication failed")
		s.logger.Debug("plugin handshake rejected", "plugin", s.id, "reason", "authentication")
		return
	}
	reply := wireResponse{
		Protocol:  ProtocolVersion,
		Kind:      kindHello,
		RequestID: hello.ID,
		Status:    statusOK,
		Plugin: &Handshake{
			ID:           s.id,
			Version:      s.version,
			Capabilities: append([]string(nil), s.capabilities...),
			PID:          os.Getpid(),
			RunID:        s.runID,
		},
	}
	if err := writeFrame(writer, reply); err != nil {
		return
	}
	_ = conn.SetReadDeadline(time.Time{})

	for {
		_ = conn.SetReadDeadline(time.Now().Add(s.idleTimeout))
		frame, err := readFrame(reader)
		if err != nil {
			return
		}
		var request wireRequest
		if err := json.Unmarshal(frame, &request); err != nil {
			_ = s.writeError(writer, "", kindResult, "invalid request frame")
			return
		}
		if request.Protocol != ProtocolVersion {
			_ = s.writeError(writer, request.ID, kindResult, "unsupported protocol version")
			return
		}
		if request.ID == "" || len(request.ID) > MaxRequestIDBytes {
			_ = s.writeError(writer, request.ID, kindResult, "request id is required and bounded")
			return
		}
		switch request.Kind {
		case kindCall:
			if strings.TrimSpace(request.Method) == "" {
				if err := s.writeError(writer, request.ID, kindResult, "call method is required"); err != nil {
					return
				}
				continue
			}
			if len(request.Method) > MaxMethodBytes {
				if err := s.writeError(writer, request.ID, kindResult, "call method is too long"); err != nil {
					return
				}
				continue
			}
			if err := s.handleCall(writer, request); err != nil {
				if errors.Is(err, ErrAbort) {
					return
				}
				return
			}
		case kindHealth:
			if err := writeFrame(writer, wireResponse{
				Protocol: ProtocolVersion, Kind: kindResult, RequestID: request.ID, Status: statusOK,
			}); err != nil {
				return
			}
		case kindResolve:
			if err := s.handleResolve(writer, request); err != nil {
				return
			}
		case kindShutdown:
			_ = writeFrame(writer, wireResponse{
				Protocol: ProtocolVersion, Kind: kindResult, RequestID: request.ID, Status: statusOK,
			})
			s.shutdown()
			return
		default:
			_ = s.writeError(writer, request.ID, kindResult, "unknown request kind")
			return
		}
	}
}

type callOutcome struct {
	status    string
	result    json.RawMessage
	message   string
	duplicate bool
	abort     bool
}

func (s *server) handleCall(writer *bufio.Writer, request wireRequest) error {
	if len(request.Key) > MaxIdempotencyKeyBytes {
		return s.writeCallResult(writer, request, statusError, nil, "idempotency key is too long", true, false)
	}
	if request.Key == "" {
		return s.writeCallResult(writer, request, statusError, nil, "idempotency key is required", true, false)
	}
	if s.store == nil {
		return s.writeCallResult(writer, request, statusUnknown, nil, "idempotency store is unavailable", true, false)
	}

	unlock, err := s.keys.lock(s.ctx, request.Key)
	if err != nil {
		return s.writeCallResult(writer, request, statusUnknown, nil, "idempotency key lock unavailable: "+err.Error(), true, false)
	}
	outcome := s.callWithStore(request)
	unlock()
	if outcome.abort {
		return ErrAbort
	}
	return s.writeCallResult(writer, request, outcome.status, outcome.result, outcome.message, true, outcome.duplicate)
}

func (s *server) callWithStore(request wireRequest) callOutcome {
	fingerprint := paramsFingerprint(request.Params)
	stored, found, err := s.store.Lookup(s.ctx, request.Key)
	if err != nil {
		return callOutcome{status: statusUnknown, message: "idempotency lookup failed: " + truncateMessage(err.Error())}
	}
	if found {
		if problem := validateStoredResult(stored); problem != "" {
			return callOutcome{status: statusUnknown, message: problem}
		}
		if stored.Method == "" || stored.Method != request.Method {
			return callOutcome{status: statusConflict, message: conflictMessage(request.Key, request.Method, stored.Method)}
		}
		if stored.Fingerprint == "" || stored.Fingerprint != fingerprint {
			return callOutcome{status: statusConflict, message: conflictMessage(request.Key, request.Method, stored.Method)}
		}
		return s.fitOutcome(request, callOutcome{
			status: stored.Status, result: cloneRaw(stored.Result), message: stored.Error, duplicate: true,
		})
	}

	outcome := s.fitOutcome(request, s.executeCall(request))
	if outcome.abort {
		return outcome
	}
	record := StoredResult{
		Method:      request.Method,
		Fingerprint: fingerprint,
		Status:      outcome.status,
		Result:      cloneRaw(outcome.result),
		Error:       truncateMessage(outcome.message),
	}
	saveCtx, cancel := context.WithTimeout(context.Background(), s.storeTimeout)
	defer cancel()
	if err := s.store.Save(saveCtx, request.Key, record); err != nil {
		return callOutcome{status: statusUnknown, message: "idempotency save failed: " + truncateMessage(err.Error())}
	}
	return outcome
}

// fitOutcome refuses a reply that would exceed the frame limit before it is
// saved or written. The handler may have completed, so the truthful status is
// unknown, not success.
func (s *server) fitOutcome(request wireRequest, outcome callOutcome) callOutcome {
	if outcome.abort {
		return outcome
	}
	if len(outcome.result) > MaxFrameBytes {
		return callOutcome{status: statusUnknown, message: "response exceeds protocol frame limit"}
	}
	response := wireResponse{
		Protocol:  ProtocolVersion,
		Kind:      kindResult,
		RequestID: request.ID,
		Key:       request.Key,
		Status:    outcome.status,
		Result:    cloneRaw(outcome.result),
		Error:     truncateMessage(outcome.message),
		Duplicate: outcome.duplicate,
	}
	encoded, err := json.Marshal(response)
	if err != nil || len(encoded)+1 > MaxFrameBytes {
		return callOutcome{status: statusUnknown, message: "response exceeds protocol frame limit"}
	}
	return outcome
}

func (s *server) executeCall(request wireRequest) callOutcome {
	result, handlerErr := s.handler.Handle(s.ctx, request.Method, request.Params)
	switch {
	case errors.Is(handlerErr, ErrAbort):
		return callOutcome{abort: true}
	case handlerErr != nil:
		if s.ctx.Err() != nil {
			return callOutcome{status: statusUnknown, message: truncateMessage("handler interrupted: " + handlerErr.Error())}
		}
		return callOutcome{status: statusError, message: truncateMessage(handlerErr.Error())}
	case result == nil:
		return callOutcome{status: statusOK, result: json.RawMessage("null")}
	case !json.Valid(result):
		return callOutcome{status: statusUnknown, message: "handler returned invalid JSON"}
	default:
		return callOutcome{status: statusOK, result: cloneRaw(result)}
	}
}

func (s *server) handleResolve(writer *bufio.Writer, request wireRequest) error {
	if request.Key == "" {
		return s.writeCallResult(writer, request, statusError, nil, "resolve needs a key", false, false)
	}
	if len(request.Key) > MaxIdempotencyKeyBytes {
		return s.writeCallResult(writer, request, statusError, nil, "idempotency key is too long", false, false)
	}
	if strings.TrimSpace(request.Method) == "" {
		return s.writeCallResult(writer, request, statusError, nil, "resolve needs a method", false, false)
	}
	if len(request.Method) > MaxMethodBytes {
		return s.writeCallResult(writer, request, statusError, nil, "resolve method is too long", false, false)
	}
	if s.store == nil {
		// An unknown outcome cannot be resolved without plugin-owned durable
		// idempotency. Report unknown rather than inventing not_found.
		return s.writeCallResult(writer, request, statusUnknown, nil, "resolve is unavailable: no idempotency store", false, false)
	}

	unlock, err := s.keys.lock(s.ctx, request.Key)
	if err != nil {
		return s.writeCallResult(writer, request, statusUnknown, nil, "idempotency key lock unavailable: "+truncateMessage(err.Error()), false, false)
	}
	stored, found, lookupErr := s.store.Lookup(s.ctx, request.Key)
	unlock()
	if lookupErr != nil {
		return s.writeCallResult(writer, request, statusUnknown, nil, "idempotency lookup failed: "+truncateMessage(lookupErr.Error()), false, false)
	}
	if !found {
		return s.writeCallResult(writer, request, statusNotFound, nil, "", true, false)
	}
	if problem := validateStoredResult(stored); problem != "" {
		return s.writeCallResult(writer, request, statusUnknown, nil, problem, false, false)
	}
	if stored.Method == "" || stored.Method != request.Method {
		return s.writeCallResult(writer, request, statusConflict, nil, conflictMessage(request.Key, request.Method, stored.Method), true, false)
	}
	outcome := s.fitOutcome(request, callOutcome{
		status: stored.Status, result: cloneRaw(stored.Result), message: stored.Error, duplicate: true,
	})
	return s.writeCallResult(writer, request, outcome.status, outcome.result, outcome.message, true, outcome.duplicate)
}

func conflictMessage(key, method, storedMethod string) string {
	if storedMethod == "" {
		return fmt.Sprintf("idempotency key %q has no method attribution", key)
	}
	return fmt.Sprintf("idempotency key %q belongs to method %q, not %q", key, storedMethod, method)
}

func (s *server) writeCallResult(writer *bufio.Writer, request wireRequest, status string, result json.RawMessage, message string, includeKey, duplicate bool) error {
	response := wireResponse{
		Protocol:  ProtocolVersion,
		Kind:      kindResult,
		RequestID: request.ID,
		Status:    status,
		Result:    cloneRaw(result),
		Error:     truncateMessage(message),
		Duplicate: duplicate,
	}
	if includeKey {
		response.Key = request.Key
	}
	return writeFrame(writer, response)
}

func (s *server) writeError(writer *bufio.Writer, requestID, kind, message string) error {
	return writeFrame(writer, wireResponse{
		Protocol:  ProtocolVersion,
		Kind:      kind,
		RequestID: requestID,
		Status:    statusError,
		Error:     truncateMessage(message),
	})
}

func (s *server) authorized(token string) bool {
	if s.token == "" {
		return true
	}
	return tokenMatches(s.token, token)
}

func (s *server) track(conn net.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	if len(s.conns) >= s.maxConnections {
		return false
	}
	s.conns[conn] = struct{}{}
	return true
}

func (s *server) untrack(conn net.Conn) {
	s.mu.Lock()
	delete(s.conns, conn)
	s.mu.Unlock()
}

func (s *server) shutdown() {
	s.stopOnce.Do(func() {
		close(s.stop)
		s.cancel()
		s.mu.Lock()
		s.closed = true
		if s.listener != nil {
			_ = s.listener.Close()
		}
		for conn := range s.conns {
			_ = conn.Close()
		}
		s.mu.Unlock()
	})
}

// deadlineWriter applies a write deadline before every underlying write so a
// peer that stops reading cannot pin the plugin forever.
type deadlineWriter struct {
	conn    net.Conn
	timeout time.Duration
}

func (w *deadlineWriter) Write(data []byte) (int, error) {
	_ = w.conn.SetWriteDeadline(time.Now().Add(w.timeout))
	return w.conn.Write(data)
}

func capabilitiesFromEnvironment(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	capabilities := make([]string, 0, len(parts))
	for _, part := range parts {
		capabilities = append(capabilities, strings.TrimSpace(part))
	}
	return capabilities
}

// keyedMutex serializes calls with the same idempotency key inside one plugin
// process. Cross-process or cross-restart idempotency remains the store's job.
// Acquisition is context-aware so shutdown cannot block behind a key.
type keyedMutex struct {
	mu    sync.Mutex
	locks map[string]*keyLock
}

type keyLock struct {
	gate chan struct{}
	refs int
}

func (k *keyedMutex) lock(ctx context.Context, key string) (func(), error) {
	k.mu.Lock()
	if k.locks == nil {
		k.locks = make(map[string]*keyLock)
	}
	lock := k.locks[key]
	if lock == nil {
		lock = &keyLock{gate: make(chan struct{}, 1)}
		k.locks[key] = lock
	}
	lock.refs++
	k.mu.Unlock()

	releaseRef := func() {
		k.mu.Lock()
		lock.refs--
		if lock.refs == 0 {
			delete(k.locks, key)
		}
		k.mu.Unlock()
	}
	select {
	case lock.gate <- struct{}{}:
		return func() {
			<-lock.gate
			releaseRef()
		}, nil
	case <-ctx.Done():
		releaseRef()
		return nil, ctx.Err()
	}
}
