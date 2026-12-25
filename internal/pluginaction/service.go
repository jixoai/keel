package pluginaction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/pluginhost"
	"github.com/jixoai/keel/internal/pluginregistry"
)

// ErrPluginUnavailable means the plugin is declared but not ready to serve.
var ErrPluginUnavailable = errors.New("pluginaction: plugin is not ready")

// PluginRuntime is the action seam the assembly implements. Call and Resolve
// use the dial-only kernel session; the runtime never stops a plugin.
type PluginRuntime interface {
	Call(ctx context.Context, pluginID, method string, params any, key string) (pluginhost.Result, error)
	Resolve(ctx context.Context, pluginID, method, key string) (pluginhost.Result, bool, error)
}

// Registry is the static plugin declaration read behind enqueue validation.
type Registry interface {
	Lookup(id string) (pluginregistry.Manifest, bool)
}

// ServiceOptions wires the product path.
type ServiceOptions struct {
	TenantID uuid.UUID
	Store    Store
	Plugins  PluginRuntime
	Registry Registry
	// Ready, when set, gates enqueue on the live handshake rather than the
	// declaration. A configured-but-unhealthy plugin is not routable.
	Ready func(pluginID string) bool
	// MaxAttempts bounds retries. Zero uses DefaultMaxAttempts.
	MaxAttempts int
	Now         func() time.Time
	Logger      *slog.Logger
}

// Service validates, enqueues, reads and resolves durable plugin actions. It
// never performs plugin I/O on the enqueue or status path; only Resolve calls
// the plugin, and only to read its stored outcome.
type Service struct {
	tenantID    uuid.UUID
	store       Store
	plugins     PluginRuntime
	registry    Registry
	ready       func(string) bool
	maxAttempts int
	now         func() time.Time
	log         *slog.Logger
}

// NewService validates the wiring.
func NewService(opts ServiceOptions) (*Service, error) {
	if opts.TenantID == uuid.Nil {
		return nil, errors.New("pluginaction: a serving tenant is required")
	}
	if opts.Store == nil {
		return nil, errors.New("pluginaction: a task store is required")
	}
	if opts.Registry == nil {
		return nil, errors.New("pluginaction: a static plugin registry is required")
	}
	if opts.MaxAttempts <= 0 {
		opts.MaxAttempts = DefaultMaxAttempts
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &Service{
		tenantID: opts.TenantID, store: opts.Store, plugins: opts.Plugins,
		registry: opts.Registry, ready: opts.Ready, maxAttempts: opts.MaxAttempts,
		now: opts.Now, log: opts.Logger,
	}, nil
}

// TenantID is the tenant every task belongs to.
func (s *Service) TenantID() uuid.UUID { return s.tenantID }

// MaxAttempts reports the retry budget.
func (s *Service) MaxAttempts() int { return s.maxAttempts }

// Enqueue validates and persists one action. created=false means the idempotent
// replay returned an existing task, including a settled one.
func (s *Service) Enqueue(ctx context.Context, req EnqueueRequest) (Task, bool, error) {
	if s == nil || s.store == nil {
		return Task{}, false, errors.New("pluginaction: service is not wired")
	}
	pluginID := strings.TrimSpace(req.PluginID)
	if pluginID == "" {
		return Task{}, false, fmt.Errorf("%w: plugin id is required", ErrInvalidTask)
	}
	if err := pluginregistry.ValidateID(pluginID); err != nil {
		return Task{}, false, fmt.Errorf("%w: %v", ErrInvalidTask, err)
	}
	manifest, ok := s.registry.Lookup(pluginID)
	if !ok {
		return Task{}, false, fmt.Errorf("%w: %q", ErrUnknownPlugin, pluginID)
	}
	capability := strings.TrimSpace(req.Capability)
	if capability != "" && !declaresCapability(manifest.Capabilities, capability) {
		return Task{}, false, fmt.Errorf("%w: %q does not declare %q", ErrCapabilityNotDeclared, pluginID, capability)
	}
	if s.ready != nil && !s.ready(pluginID) {
		return Task{}, false, fmt.Errorf("%w: %q", ErrPluginUnavailable, pluginID)
	}
	method := strings.TrimSpace(req.Method)
	if method == "" {
		return Task{}, false, fmt.Errorf("%w: method is required", ErrInvalidTask)
	}
	if len(method) > MaxMethodBytes {
		return Task{}, false, fmt.Errorf("%w: method exceeds %d bytes", ErrInvalidTask, MaxMethodBytes)
	}
	if strings.IndexByte(method, 0) >= 0 {
		return Task{}, false, fmt.Errorf("%w: method contains a NUL byte", ErrInvalidTask)
	}
	payload, fingerprint, err := CanonicalPayload(req.Payload)
	if err != nil {
		return Task{}, false, err
	}
	key := strings.TrimSpace(req.IdempotencyKey)
	if key == "" {
		key = DeriveKey(s.tenantID, pluginID, method, fingerprint)
	}
	if len(key) > MaxIdempotencyKeyBytes {
		return Task{}, false, fmt.Errorf("%w: idempotency key exceeds %d bytes", ErrInvalidTask, MaxIdempotencyKeyBytes)
	}
	if strings.IndexByte(key, 0) >= 0 {
		return Task{}, false, fmt.Errorf("%w: idempotency key contains a NUL byte", ErrInvalidTask)
	}
	taskID, err := uuid.NewV7()
	if err != nil {
		return Task{}, false, fmt.Errorf("pluginaction: allocate task id: %w", err)
	}
	now := s.now().UTC()
	task := Task{
		ID:             taskID,
		TenantID:       s.tenantID,
		PluginID:       pluginID,
		Method:         method,
		Capability:     capability,
		IdempotencyKey: key,
		Payload:        payload,
		PayloadSHA256:  fingerprint,
		RetrySafe:      req.RetrySafe,
		State:          StatePending,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := task.Validate(); err != nil {
		return Task{}, false, err
	}
	stored, created, err := s.store.Enqueue(ctx, task)
	if err != nil {
		return Task{}, false, err
	}
	if !created {
		s.log.Info("plugin action enqueue was an idempotent replay",
			"task", stored.ID, "plugin", stored.PluginID, "state", stored.State)
	}
	return stored, created, nil
}

// Status reads one task for the serving tenant.
func (s *Service) Status(ctx context.Context, taskID uuid.UUID) (Task, error) {
	if s == nil || s.store == nil {
		return Task{}, errors.New("pluginaction: service is not wired")
	}
	if taskID == uuid.Nil {
		return Task{}, fmt.Errorf("%w: task id is required", ErrInvalidTask)
	}
	return s.store.Get(ctx, s.tenantID, taskID)
}

// Resolve settles an unknown task from the plugin's durable record. The only
// plugin I/O on this path is the read-only Resolve call.
func (s *Service) Resolve(ctx context.Context, taskID uuid.UUID) (Task, error) {
	if s == nil || s.store == nil || s.plugins == nil {
		return Task{}, errors.New("pluginaction: service is not wired")
	}
	task, err := s.store.Get(ctx, s.tenantID, taskID)
	if err != nil {
		return Task{}, err
	}
	if task.State.Terminal() {
		return task, nil
	}
	if task.State != StateUnknown {
		return task, fmt.Errorf("%w: task is %s", ErrNotResolvable, task.State)
	}
	// The plugin-side key is the task id (the same value the dispatcher passes
	// to Call), never the host idempotency key.
	pluginKey := task.ID.String()
	result, found, err := s.plugins.Resolve(ctx, task.PluginID, task.Method, pluginKey)
	if err != nil {
		if errors.Is(err, pluginhost.ErrOutcomeUnknown) {
			return task, fmt.Errorf("%w: %q %s/%s", ErrOutcomeUnknown, task.PluginID, task.Method, pluginKey)
		}
		var pluginErr *pluginhost.PluginError
		if errors.As(err, &pluginErr) {
			return s.store.ResolveSettle(ctx, s.tenantID, task.ID, Outcome{
				State: StateFailed, ErrorCode: "plugin_error", ErrorMessage: truncateMessage(pluginErr.Message),
			})
		}
		// Any other failure is "the plugin could not answer", not a task
		// failure: the API maps it to 503 and the row stays unknown.
		return task, fmt.Errorf("%w: %v", ErrPluginUnavailable, err)
	}
	if found {
		return s.store.ResolveSettle(ctx, s.tenantID, task.ID, Outcome{
			State: StateSucceeded, Result: result.Data,
		})
	}
	// No stored outcome. A retry-safe task may return to pending while the
	// budget allows; anything else is an explicit outcome_unknown failure.
	return s.store.RequeueUnknown(ctx, s.tenantID, task.ID, s.maxAttempts)
}

func declaresCapability(capabilities []string, want string) bool {
	for _, capability := range capabilities {
		if capability == want {
			return true
		}
	}
	return false
}

// TaskJSON is the API projection: the payload is bounded and structured, and
// the tenant/lease owner stay off the wire.
func TaskJSON(task Task) map[string]any {
	body := map[string]any{
		"id":             task.ID,
		"pluginId":       task.PluginID,
		"method":         task.Method,
		"idempotencyKey": task.IdempotencyKey,
		"payloadSha256":  task.PayloadSHA256,
		"retrySafe":      task.RetrySafe,
		"state":          task.State,
		"attempts":       task.Attempts,
		"createdAt":      task.CreatedAt,
		"updatedAt":      task.UpdatedAt,
	}
	if task.Capability != "" {
		body["capability"] = task.Capability
	}
	if len(task.Payload) > 0 {
		body["payload"] = json.RawMessage(task.Payload)
	}
	if len(task.Result) > 0 {
		body["result"] = json.RawMessage(task.Result)
	}
	if task.ErrorCode != "" {
		body["errorCode"] = task.ErrorCode
	}
	if task.ErrorMessage != "" {
		body["errorMessage"] = task.ErrorMessage
	}
	if task.SettledAt != nil {
		body["settledAt"] = task.SettledAt
	}
	return body
}
