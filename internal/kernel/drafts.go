package kernel

// Durable incremental streaming write (issue #680).
//
// A long model stream (text, thinking, or tool output) used to be held only in
// process memory until MessageEndEvent committed the whole assistant.message.
// The draft seam persists the streaming output as bounded, sequenced chunks
// keyed by the attempt that produced it, so a process can be killed mid-stream
// without losing the fact that the stream happened (recovery evidence). The
// committed-visible rule is unchanged: drafts are never read into the model
// context, the transcript, checkpoints or SSE event replay; only the final
// committed assistant.message is visible. Drafts are cleaned up when the
// message commits, when a later attempt starts (stale attempts), and by a
// per-session byte cap.
//
// Every method is best-effort for the caller: a draft failure must never block
// or fail a run.

import (
	"context"
	"time"
)

// DraftChunk is one bounded chunk of a streaming draft. Seq is the chunk's
// monotonic position within (session, attempt); Kind is "text", "thinking" or
// "tool". Payload is the delta text (bounded by the writer; the store does not
// split it).
type DraftChunk struct {
	AttemptID string
	Seq       int64
	Kind      string
	Payload   string
	CreatedAt time.Time
}

// DraftStore is the durable draft seam implemented by *Kernel (and its log
// stores). Reported counts are rows affected.
type DraftStore interface {
	AppendDraft(ctx context.Context, scope Scope, chunk DraftChunk) error
	// DeleteDraftAttempt removes every chunk of one attempt.
	DeleteDraftAttempt(ctx context.Context, scope Scope, attemptID string) (int64, error)
	// DeleteDraftAttemptsExcept removes chunks of every attempt other than keep
	// (used when a new attempt starts: stale attempts from a crashed process
	// are discarded, never resumed as visible text).
	DeleteDraftAttemptsExcept(ctx context.Context, scope Scope, keep string) (int64, error)
	// ListDraft returns the chunks of one attempt in order, bounded by limit.
	ListDraft(ctx context.Context, scope Scope, attemptID string, limit int) ([]DraftChunk, error)
	// PruneDrafts enforces a per-session byte cap, deleting the oldest chunks
	// first. It never touches events, checkpoints or committed messages.
	PruneDrafts(ctx context.Context, scope Scope, maxBytes int64) (int64, error)
}

// DefaultDraftMaxBytes bounds the total draft bytes retained per session.
const DefaultDraftMaxBytes int64 = 4 << 20

var _ DraftStore = (*Kernel)(nil)

// scopeCheckDraft validates the scope boundary for draft operations.
func (k *Kernel) scopeCheckDraft(scope Scope) error {
	if scope.IsZero() {
		return k.reject(ReasonInvalidRequest, OpRead, scope, "", OwnerToken{}, "tenant and session are required", ErrInvalidRequest)
	}
	return nil
}

// AppendDraft stores one draft chunk.
func (k *Kernel) AppendDraft(ctx context.Context, scope Scope, chunk DraftChunk) error {
	if err := k.scopeCheckDraft(scope); err != nil {
		return err
	}
	if chunk.AttemptID == "" || chunk.Seq <= 0 || chunk.Kind == "" {
		return k.reject(ReasonInvalidRequest, OpCommit, scope, "", OwnerToken{}, "draft chunk requires attemptId, positive seq and kind", ErrInvalidRequest)
	}
	if err := k.log.AppendDraft(ctx, scope.TenantID, scope.SessionID, chunk); err != nil {
		return k.classifyStoreError(OpCommit, CommitRequest{Scope: scope}, err)
	}
	return nil
}

// DeleteDraftAttempt removes the chunks of one attempt.
func (k *Kernel) DeleteDraftAttempt(ctx context.Context, scope Scope, attemptID string) (int64, error) {
	if err := k.scopeCheckDraft(scope); err != nil {
		return 0, err
	}
	if attemptID == "" {
		return 0, nil
	}
	n, err := k.log.DeleteDraftAttempt(ctx, scope.TenantID, scope.SessionID, attemptID)
	if err != nil {
		return 0, k.classifyStoreError(OpCommit, CommitRequest{Scope: scope}, err)
	}
	return n, nil
}

// DeleteDraftAttemptsExcept removes every attempt's chunks except keep.
func (k *Kernel) DeleteDraftAttemptsExcept(ctx context.Context, scope Scope, keep string) (int64, error) {
	if err := k.scopeCheckDraft(scope); err != nil {
		return 0, err
	}
	n, err := k.log.DeleteDraftAttemptsExcept(ctx, scope.TenantID, scope.SessionID, keep)
	if err != nil {
		return 0, k.classifyStoreError(OpCommit, CommitRequest{Scope: scope}, err)
	}
	return n, nil
}

// ListDraft returns the chunks of one attempt in sequence order.
func (k *Kernel) ListDraft(ctx context.Context, scope Scope, attemptID string, limit int) ([]DraftChunk, error) {
	if err := k.scopeCheckDraft(scope); err != nil {
		return nil, err
	}
	if attemptID == "" || limit <= 0 {
		return nil, nil
	}
	chunks, err := k.log.ListDraft(ctx, scope.TenantID, scope.SessionID, attemptID, limit)
	if err != nil {
		return nil, k.classifyStoreError(OpRead, CommitRequest{Scope: scope}, err)
	}
	return chunks, nil
}

// PruneDrafts enforces the per-session byte cap (oldest chunks first).
func (k *Kernel) PruneDrafts(ctx context.Context, scope Scope, maxBytes int64) (int64, error) {
	if err := k.scopeCheckDraft(scope); err != nil {
		return 0, err
	}
	if maxBytes <= 0 {
		return 0, nil
	}
	n, err := k.log.PruneDrafts(ctx, scope.TenantID, scope.SessionID, maxBytes)
	if err != nil {
		return 0, k.classifyStoreError(OpCommit, CommitRequest{Scope: scope}, err)
	}
	return n, nil
}
