// Package pluginaction is the durable envelope for mutating plugin actions:
// one task row per logical call, a leased single-owner dispatcher, explicit
// unknown outcomes and a bounded recovery path.
//
// The package has no storage implementation. The serving graph wires
// internal/pluginaction/storeadapter, which runs over the core store so the
// same contract is served by PostgreSQL and the SQLite tenant file. The task
// table is tenant data; every method takes the tenant explicitly and a foreign
// tenant's row is indistinguishable from a missing one.
//
// A task is never executed inline by an HTTP handler. Enqueue persists,
// Status reads, Resolve settles an unknown row from the plugin's durable
// idempotency record, and the Dispatcher owns execution.
package pluginaction

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/pluginhost"
)

// State is the closed task lifecycle.
type State string

const (
	// StatePending is a durable task no dispatcher has claimed.
	StatePending State = "pending"
	// StateRunning is leased by exactly one dispatcher.
	StateRunning State = "running"
	// StateSucceeded settled with a stored plugin result.
	StateSucceeded State = "succeeded"
	// StateFailed settled with a known failure.
	StateFailed State = "failed"
	// StateUnknown may or may not have executed; resolve before any retry.
	StateUnknown State = "unknown"
)

// Valid reports whether state is in the vocabulary.
func (s State) Valid() bool {
	switch s {
	case StatePending, StateRunning, StateSucceeded, StateFailed, StateUnknown:
		return true
	}
	return false
}

// Terminal reports whether no further execution is possible without a new
// enqueue.
func (s State) Terminal() bool { return s == StateSucceeded || s == StateFailed }

// Limits. They are constants of the contract, not deployment knobs: a task row
// is a control-plane envelope, not a file or attachment carrier.
const (
	// MaxPayloadBytes bounds one action payload (canonical JSON).
	MaxPayloadBytes = 256 << 10
	// MaxMethodBytes is pluginhost's method bound.
	MaxMethodBytes = pluginhost.MaxMethodBytes
	// MaxIdempotencyKeyBytes is pluginhost's key bound.
	MaxIdempotencyKeyBytes = pluginhost.MaxIdempotencyKeyBytes
	// MaxErrorMessageBytes bounds the stored error text.
	MaxErrorMessageBytes = 4096
	// DefaultMaxAttempts is the dispatcher's retry budget for a retry-safe
	// action. A non-retry-safe action is never retried after an unknown
	// outcome regardless of this value.
	DefaultMaxAttempts = 5
)

// Typed errors callers match with errors.Is.
var (
	// ErrUnknownPlugin means the plugin id is not in the static assembly.
	ErrUnknownPlugin = errors.New("pluginaction: unknown plugin")
	// ErrCapabilityNotDeclared means the request names a capability the
	// manifest does not declare.
	ErrCapabilityNotDeclared = errors.New("pluginaction: capability is not declared")
	// ErrIdempotencyConflict means the key already belongs to a different
	// payload. The existing row is unchanged.
	ErrIdempotencyConflict = errors.New("pluginaction: idempotency key belongs to a different action")
	// ErrNotOwned means a settle/renew/unknown transition named a stale or
	// foreign lease owner. The task is unchanged.
	ErrNotOwned = errors.New("pluginaction: task is not owned by this lease")
	// ErrOutcomeUnknown means the plugin cannot classify the outcome yet. The
	// task stays unknown; resolve again after the plugin recovers.
	ErrOutcomeUnknown = errors.New("pluginaction: outcome is unknown")
	// ErrPayloadTooLarge means the canonical payload exceeds MaxPayloadBytes.
	ErrPayloadTooLarge = errors.New("pluginaction: payload is too large")
	// ErrTaskNotFound means the tenant has no such task.
	ErrTaskNotFound = errors.New("pluginaction: task not found")
	// ErrNotResolvable means Resolve was called on a task that is not unknown.
	ErrNotResolvable = errors.New("pluginaction: only an unknown task can be resolved")
	// ErrInvalidTask means an enqueue request violates shape/bounds.
	ErrInvalidTask = errors.New("pluginaction: invalid task")
)

// Task is one durable action task.
type Task struct {
	ID             uuid.UUID       `json:"id"`
	TenantID       uuid.UUID       `json:"-"`
	PluginID       string          `json:"pluginId"`
	Method         string          `json:"method"`
	Capability     string          `json:"capability,omitempty"`
	IdempotencyKey string          `json:"idempotencyKey"`
	Payload        json.RawMessage `json:"payload,omitempty"`
	PayloadSHA256  string          `json:"payloadSha256"`
	RetrySafe      bool            `json:"retrySafe"`
	State          State           `json:"state"`
	Attempts       int             `json:"attempts"`
	LeaseOwner     string          `json:"-"`
	LeaseExpiresAt *time.Time      `json:"leaseExpiresAt,omitempty"`
	Result         json.RawMessage `json:"result,omitempty"`
	ErrorCode      string          `json:"errorCode,omitempty"`
	ErrorMessage   string          `json:"errorMessage,omitempty"`
	PreviousOwner  string          `json:"-"`
	CreatedAt      time.Time       `json:"createdAt"`
	UpdatedAt      time.Time       `json:"updatedAt"`
	SettledAt      *time.Time      `json:"settledAt,omitempty"`
}

// Outcome is a dispatcher's settled result.
type Outcome struct {
	State        State
	Result       json.RawMessage
	ErrorCode    string
	ErrorMessage string
}

// Store is the durable task port. Implementations must make each transition
// atomic and single-winner; a lost claim returns no task, never a second owner.
type Store interface {
	// Enqueue persists a task idempotently by (tenant, plugin, method, key).
	// created=false returns the existing task; a different payload for the same
	// key is ErrIdempotencyConflict.
	Enqueue(ctx context.Context, task Task) (Task, bool, error)
	// Get reads one tenant-scoped task.
	Get(ctx context.Context, tenantID, taskID uuid.UUID) (Task, error)
	// Claim leases one pending task. found=false means nothing is claimable.
	Claim(ctx context.Context, tenantID uuid.UUID, owner string, lease time.Duration) (Task, bool, error)
	// Renew extends a live lease. false means the lease is no longer owned.
	Renew(ctx context.Context, tenantID, taskID uuid.UUID, owner string, lease time.Duration) (bool, error)
	// Settle moves running→succeeded/failed for the current owner.
	Settle(ctx context.Context, tenantID, taskID uuid.UUID, owner string, outcome Outcome) (bool, error)
	// MarkUnknown moves running→unknown for the current owner.
	MarkUnknown(ctx context.Context, tenantID, taskID uuid.UUID, owner, reason string) (bool, error)
	// Retry moves running→pending while the retry budget allows, otherwise
	// running→failed/attempts_exhausted. It always consumes the lease.
	Retry(ctx context.Context, tenantID, taskID uuid.UUID, owner string, maxAttempts int) (Task, error)
	// RequeueUnknown settles an unknown task that the plugin has no record of:
	// a retry-safe task with budget returns to pending; otherwise it fails with
	// attempts_exhausted (retry-safe) or outcome_unknown.
	RequeueUnknown(ctx context.Context, tenantID, taskID uuid.UUID, maxAttempts int) (Task, error)
	// ResolveSettle moves unknown→succeeded/failed from the plugin's stored
	// outcome.
	ResolveSettle(ctx context.Context, tenantID, taskID uuid.UUID, outcome Outcome) (Task, error)
	// Fail moves any non-terminal task to failed with a typed code. It is the
	// recovery path for a pending task over the attempt budget.
	Fail(ctx context.Context, tenantID, taskID uuid.UUID, code, message string) (Task, error)
	// ExpireLeases moves every expired running task to unknown and returns the
	// transitioned rows (with PreviousOwner populated).
	ExpireLeases(ctx context.Context, tenantID uuid.UUID, now time.Time) ([]Task, error)
	// RecoverRunning marks every running task unknown at kernel startup. A
	// previous dispatcher no longer exists, so its lease is not live even
	// inside the expiry window. PreviousOwner is retained for audit.
	RecoverRunning(ctx context.Context, tenantID uuid.UUID, reason string) ([]Task, error)
	// ListByState returns tasks of one state, oldest first.
	ListByState(ctx context.Context, tenantID uuid.UUID, state State, limit int) ([]Task, error)
	// List returns the tenant's newest tasks.
	List(ctx context.Context, tenantID uuid.UUID, limit int) ([]Task, error)
}

// EnqueueRequest is one logical action.
type EnqueueRequest struct {
	PluginID string
	Method   string
	// Capability is optional; when present it must be declared by the manifest.
	Capability string
	Payload    json.RawMessage
	// IdempotencyKey is stable across retries. Empty derives one from the
	// tenant, plugin, method and payload fingerprint.
	IdempotencyKey string
	// RetrySafe declares that re-execution with the same key is safe. Only a
	// retry-safe task may return to pending after an unknown outcome.
	RetrySafe bool
}

// DeriveKey is the deterministic key used when the caller supplies none. Two
// identical actions therefore dedupe; an action that must run twice supplies
// an explicit key.
func DeriveKey(tenantID uuid.UUID, pluginID, method string, payloadSHA256 string) string {
	sum := sha256.Sum256([]byte(tenantID.String() + "\x00" + pluginID + "\x00" + method + "\x00" + payloadSHA256))
	return hex.EncodeToString(sum[:])
}

// CanonicalPayload validates and canonicalizes a JSON payload and returns its
// SHA-256 fingerprint. Nil/empty becomes {}. JSON object keys are re-encoded
// deterministically, so a semantic replay has the same fingerprint.
func CanonicalPayload(raw json.RawMessage) (json.RawMessage, string, error) {
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	// UseNumber keeps a numeric token exact. Decoding into float64 would round
	// integers above 2^53 and could collapse two distinct actions onto one
	// derived idempotency key.
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, "", fmt.Errorf("%w: payload is not valid JSON: %v", ErrInvalidTask, err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, "", fmt.Errorf("%w: payload has trailing data", ErrInvalidTask)
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return nil, "", fmt.Errorf("%w: payload cannot be encoded: %v", ErrInvalidTask, err)
	}
	if len(canonical) > MaxPayloadBytes {
		return nil, "", fmt.Errorf("%w: payload is %d bytes, limit %d", ErrPayloadTooLarge, len(canonical), MaxPayloadBytes)
	}
	sum := sha256.Sum256(canonical)
	return canonical, hex.EncodeToString(sum[:]), nil
}

// Validate checks a task as it comes back from storage.
func (t Task) Validate() error {
	if t.TenantID == uuid.Nil || t.ID == uuid.Nil {
		return fmt.Errorf("%w: task and tenant ids are required", ErrInvalidTask)
	}
	if strings.TrimSpace(t.PluginID) == "" || strings.TrimSpace(t.Method) == "" {
		return fmt.Errorf("%w: plugin and method are required", ErrInvalidTask)
	}
	if t.State != "" && !t.State.Valid() {
		return fmt.Errorf("%w: state %q is not in the task vocabulary", ErrInvalidTask, t.State)
	}
	if len(t.Payload) > MaxPayloadBytes {
		return fmt.Errorf("%w: payload is %d bytes, limit %d", ErrPayloadTooLarge, len(t.Payload), MaxPayloadBytes)
	}
	return nil
}

func truncateMessage(value string) string {
	if len(value) <= MaxErrorMessageBytes {
		return value
	}
	return value[:MaxErrorMessageBytes]
}
