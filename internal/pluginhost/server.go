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

// StoredResult is the durable record for one idempotency key.
type StoredResult struct {
	Status string          `json:"status"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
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

// IdempotencyStore is the plugin-owned durable record of completed calls. The
// host never provides this storage: a real plugin backs it with its own
// namespace, so a retry after a plugin restart replays the stored outcome
// instead of executing twice. Implementations must be safe for concurrent use
// and should make Save atomic for a key.
type IdempotencyStore interface {
	Lookup(ctx context.Context, key string) (StoredResult, bool, error)
	Save(ctx context.Context, key string, result StoredResult) error
}

// MemoryIdempotencyStore is a process-local store for tests and simple plugins.
// It is deliberately not durable; a real plugin uses its storage namespace.
// The first saved result for a key wins.
type MemoryIdempotencyStore struct {
	mu    sync.Mutex
	items map[string]StoredResult
}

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
	Handler      Handler
	// Idempotency is the plugin's durable outcome store. Nil means calls are
	// executed on every retry and Resolve is unavailable.
	Idempotency IdempotencyStore
	// Token is the expected handshake secret. Defaults to KEEL_PLUGIN_TOKEN.
	Token string
	// RendezvousPath is where the resolved endpoint is published. Defaults to
	// KEEL_PLUGIN_RENDEZVOUS.
	RendezvousPath string
	// HandshakeTimeout bounds the first frame. Default 5s.
	HandshakeTimeout time.Duration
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
	listener, endpoint, socketPath, err := listenLocal(server.rendezvous)
	if err != nil {
		return err
	}
	server.listener = listener
	if err := writeRendezvous(server.rendezvous, endpoint); err != nil {
		_ = listener.Close()
		if socketPath != "" {
			_ = os.Remove(socketPath)
		}
		return err
	}
	defer func() {
		_ = listener.Close()
		if socketPath != "" {
			_ = os.Remove(socketPath)
		}
		removeRendezvousIfCurrent(server.rendezvous, endpoint)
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
	token            string
	rendezvous       string
	handler          Handler
	store            IdempotencyStore
	handshakeTimeout time.Duration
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
	handshakeTimeout := opts.HandshakeTimeout
	if handshakeTimeout <= 0 {
		handshakeTimeout = defaultHandshakeTimeout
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
		token:            token,
		rendezvous:       rendezvous,
		handler:          opts.Handler,
		store:            opts.Idempotency,
		handshakeTimeout: handshakeTimeout,
		logger:           logger,
		conns:            make(map[net.Conn]struct{}),
		stop:             make(chan struct{}),
	}, nil
}

func (s *server) handleConn(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	reader := bufio.NewReader(conn)
	writer := bufio.NewWriter(conn)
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
	if hello.Kind != kindHello || hello.ID == "" {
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
		},
	}
	if err := writeFrame(writer, reply); err != nil {
		return
	}
	_ = conn.SetReadDeadline(time.Time{})

	for {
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
		if request.ID == "" {
			_ = s.writeError(writer, "", kindResult, "request id is required")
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

func (s *server) handleCall(writer *bufio.Writer, request wireRequest) error {
	if len(request.Key) > MaxIdempotencyKeyBytes {
		return s.writeCallResult(writer, request, statusError, nil, "idempotency key is too long", true, false)
	}
	var unlock func()
	if request.Key != "" && s.store != nil {
		unlock = s.keys.lock(request.Key)
		defer unlock()
		stored, found, err := s.store.Lookup(s.ctx, request.Key)
		if err != nil {
			return s.writeCallResult(writer, request, statusUnknown, nil, "idempotency lookup failed: "+err.Error(), true, false)
		}
		if found {
			if !validStoredStatus(stored.Status) {
				return s.writeCallResult(writer, request, statusUnknown, nil, "stored outcome has an invalid status", true, false)
			}
			return s.writeCallResult(writer, request, stored.Status, stored.Result, stored.Error, true, true)
		}
	}

	result, handlerErr := s.handler.Handle(s.ctx, request.Method, request.Params)
	status := statusOK
	message := ""
	switch {
	case errors.Is(handlerErr, ErrAbort):
		return ErrAbort
	case handlerErr != nil:
		if s.ctx.Err() != nil {
			status = statusUnknown
			message = "handler interrupted: " + handlerErr.Error()
		} else {
			status = statusError
			message = handlerErr.Error()
		}
	case result == nil:
		result = json.RawMessage("null")
	case !json.Valid(result):
		status = statusUnknown
		message = "handler returned invalid JSON"
	}

	if status != statusOK {
		result = nil
	}
	if request.Key != "" && s.store != nil {
		stored := StoredResult{Status: status, Result: cloneRaw(result), Error: message}
		if err := s.store.Save(s.ctx, request.Key, stored); err != nil {
			return s.writeCallResult(writer, request, statusUnknown, nil, "idempotency save failed: "+err.Error(), true, false)
		}
	}
	return s.writeCallResult(writer, request, status, result, message, true, false)
}

func (s *server) handleResolve(writer *bufio.Writer, request wireRequest) error {
	if request.Key == "" {
		return s.writeCallResult(writer, request, statusError, nil, "resolve needs a key", false, false)
	}
	if len(request.Key) > MaxIdempotencyKeyBytes {
		return s.writeCallResult(writer, request, statusError, nil, "idempotency key is too long", false, false)
	}
	if s.store == nil {
		// An unknown outcome cannot be resolved without plugin-owned durable
		// idempotency. Report unknown rather than inventing not_found.
		return s.writeCallResult(writer, request, statusUnknown, nil, "resolve is unavailable: no idempotency store", false, false)
	}
	stored, found, err := s.store.Lookup(s.ctx, request.Key)
	if err != nil {
		return s.writeCallResult(writer, request, statusUnknown, nil, "idempotency lookup failed: "+err.Error(), false, false)
	}
	if !found {
		return s.writeCallResult(writer, request, statusNotFound, nil, "", true, false)
	}
	if !validStoredStatus(stored.Status) {
		return s.writeCallResult(writer, request, statusUnknown, nil, "stored outcome has an invalid status", false, false)
	}
	return s.writeCallResult(writer, request, stored.Status, stored.Result, stored.Error, true, true)
}

func (s *server) writeCallResult(writer *bufio.Writer, request wireRequest, status string, result json.RawMessage, message string, includeKey, duplicate bool) error {
	response := wireResponse{
		Protocol:  ProtocolVersion,
		Kind:      kindResult,
		RequestID: request.ID,
		Status:    status,
		Result:    cloneRaw(result),
		Error:     message,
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
		Error:     message,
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
type keyedMutex struct {
	mu    sync.Mutex
	locks map[string]*keyLock
}

type keyLock struct {
	mu   sync.Mutex
	refs int
}

func (k *keyedMutex) lock(key string) func() {
	k.mu.Lock()
	if k.locks == nil {
		k.locks = make(map[string]*keyLock)
	}
	lock := k.locks[key]
	if lock == nil {
		lock = &keyLock{}
		k.locks[key] = lock
	}
	lock.refs++
	k.mu.Unlock()

	lock.mu.Lock()
	return func() {
		lock.mu.Unlock()
		k.mu.Lock()
		lock.refs--
		if lock.refs == 0 {
			delete(k.locks, key)
		}
		k.mu.Unlock()
	}
}
