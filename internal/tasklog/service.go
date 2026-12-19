package tasklog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/kernel"
)

// Projection is the read-model store the service drives. *PgProjection is the
// production implementation; tests may substitute another one.
type Projection interface {
	GetCard(ctx context.Context, tenantID, sessionID, taskID uuid.UUID) (Card, error)
	GetCardByID(ctx context.Context, tenantID, taskID uuid.UUID) (Card, error)
	ListCards(ctx context.Context, tenantID uuid.UUID, sessionID, parentTaskID *uuid.UUID, status string) ([]Card, error)
	// ListPanelCards reads at most limit cards of the session in ledger
	// creation order (the order the panel draws top-down). limit <= 0 reads
	// every card. The panel's own-card read is a page, not an export.
	ListPanelCards(ctx context.Context, tenantID, sessionID uuid.UUID, limit int) ([]Card, error)
	// ListChildCards reads the cards whose parent card belongs to the named
	// session, newest activity first. The relation lives in task_cards, so a
	// member card is found even though its row lives in the child session.
	ListChildCards(ctx context.Context, tenantID, parentSessionID uuid.UUID, limit int, afterUpdatedAt *time.Time, afterTaskID *uuid.UUID) ([]Card, error)
	ListEvents(ctx context.Context, tenantID, sessionID, taskID uuid.UUID) ([]Event, error)
	// ListSessionEvents reads the newest limit task events of the session's
	// stream, in ledger order. limit <= 0 reads the whole stream.
	ListSessionEvents(ctx context.Context, tenantID, sessionID uuid.UUID, limit int) ([]Event, error)
	// ListSessionAttachmentEvents reads the newest limit attach/detach events
	// of the session, in ledger order. The panel folds its live resource set
	// from this page independently of the displayed event stream.
	ListSessionAttachmentEvents(ctx context.Context, tenantID, sessionID uuid.UUID, limit int) ([]Event, error)
	CountEvents(ctx context.Context, tenantID, sessionID uuid.UUID) (int, error)
	// ProjectedSeq reports the newest task.* ledger sequence this projection
	// has materialized for the session, or 0 when it holds no row. Every event
	// row carries the seq it materialized, so the projection's own MAX is its
	// head; comparing it with the ledger's head is the staleness test the
	// repair runs (jixoai/keel#137).
	ProjectedSeq(ctx context.Context, tenantID, sessionID uuid.UUID) (int64, error)
	// ApplyEvent materializes one committed event: the event row, plus the card
	// row it produced when card is non-nil. Both land in one store transaction,
	// because they are one fact — a crash must not leave a card behind its own
	// event.
	ApplyEvent(ctx context.Context, tenantID, sessionID uuid.UUID, event Event, card *Card) error
	// InsertEvent records an event row only. The service uses ApplyEvent; this
	// stays for fixtures that need a projection row outside the ledger (the
	// panel's corruption tests).
	InsertEvent(ctx context.Context, tenantID, sessionID uuid.UUID, event Event) error
	ReplaceSession(ctx context.Context, tenantID, sessionID uuid.UUID, cards []Card, events []Event) error
}

// API is the task-log surface the tools surface and the keel.tasks plugin
// depend on. Keeping it an interface lets the aggregate-tool gate and the
// plugin be tested without a database.
type API interface {
	EnsureCard(ctx context.Context, scope kernel.Scope) (Card, error)
	Resolve(ctx context.Context, scope kernel.Scope, taskID string) (Card, error)
	Create(ctx context.Context, scope kernel.Scope, in CreateInput, callID string) (Card, error)
	Update(ctx context.Context, scope kernel.Scope, taskID uuid.UUID, in UpdateInput, callID string) (Card, error)
	Attach(ctx context.Context, scope kernel.Scope, taskID uuid.UUID, path, hash, callID string) (Event, error)
	Detach(ctx context.Context, scope kernel.Scope, taskID uuid.UUID, path, hash, callID string) (Event, error)
	Close(ctx context.Context, scope kernel.Scope, taskID uuid.UUID, reason, callID string) (Card, error)
	Note(ctx context.Context, scope kernel.Scope, taskID uuid.UUID, text, callID string) (Event, error)
	List(ctx context.Context, scope kernel.Scope, filter ListFilter) ([]Card, error)
	Show(ctx context.Context, scope kernel.Scope, taskID uuid.UUID) (View, error)
	RebuildSession(ctx context.Context, scope kernel.Scope) (Stats, error)
	ForkCard(ctx context.Context, origin kernel.Scope, originTaskID uuid.UUID, originSeq int64, target kernel.Scope, title, callID string) (Card, error)
	LinkSubagent(ctx context.Context, parent kernel.Scope, childSessionID uuid.UUID) (Card, error)
}

var _ API = (*Service)(nil)

// TaskPointers is the optional durable active-task pointer seam
// (sessions.active_task_id); *store.Store implements it. When wired,
// EnsureActiveTask rotates the pointer after a close and repairs a dangling
// pointer after a projection rebuild.
type TaskPointers interface {
	GetSessionActiveTaskID(ctx context.Context, tenantID, sessionID uuid.UUID) (uuid.UUID, bool, error)
	SetSessionActiveTask(ctx context.Context, tenantID, sessionID, taskID uuid.UUID) error
}

// Options wires the service. Committer and Reader are the kernel seams; the
// service never sees a table handle.
type Options struct {
	Committer  kernel.Committer
	Reader     kernel.Reader
	Projection Projection
	// Pointers optionally persists sessions.active_task_id.
	Pointers TaskPointers
	// Now overrides the clock (tests).
	Now func() time.Time
	// NewID mints card ids (tests use it to make ids predictable).
	NewID func() uuid.UUID
}

// Service is the task-log facade. It is safe for concurrent use: every write
// goes through the kernel's per-session serialization, and projection upserts
// are guarded by ledger sequence.
type Service struct {
	committer  kernel.Committer
	reader     kernel.Reader
	projection Projection
	pointers   TaskPointers
	now        func() time.Time
	newID      func() uuid.UUID
}

// New builds the service.
func New(opts Options) *Service {
	service := &Service{
		committer:  opts.Committer,
		reader:     opts.Reader,
		projection: opts.Projection,
		pointers:   opts.Pointers,
		now:        opts.Now,
		newID:      opts.NewID,
	}
	if service.now == nil {
		service.now = func() time.Time { return time.Now().UTC() }
	}
	if service.newID == nil {
		service.newID = uuid.New
	}
	return service
}

func (s *Service) ready() error {
	if s.committer == nil || s.reader == nil || s.projection == nil {
		return ErrNoBackend
	}
	return nil
}

// EnsureCard returns the session's initial card, creating it (through the
// ledger, system lane) when the session has no card yet. New ids are minted
// (never derived from session/run/request ids); concurrent callers converge
// through the durable initial-card partial unique and the ledger key
// <session>:init, and a legacy session's existing card (including a child card)
// is reused instead of minting a second initial card.
func (s *Service) EnsureCard(ctx context.Context, scope kernel.Scope) (Card, error) {
	if err := s.ready(); err != nil {
		return Card{}, err
	}
	if scope.IsZero() {
		return Card{}, fmt.Errorf("%w: tenant and session are required", ErrTaskRequired)
	}
	if _, err := s.ensureProjectionFresh(ctx, scope, 0); err != nil {
		return Card{}, err
	}
	if card, ok, err := s.findSessionInitialCard(ctx, scope); err != nil {
		return Card{}, err
	} else if ok {
		if err := s.ensureInitialCardPointer(ctx, scope, card); err != nil {
			return Card{}, err
		}
		return card, nil
	}
	taskID := s.newID()
	title := s.firstInputTitle(ctx, scope)
	payload := taskEventPayload{Title: title, Status: StatusOpen, Origin: OriginSession}
	event, _, err := s.commit(ctx, scope, kernel.KindTaskCreated, taskID, payload,
		scope.SessionID.String()+":init")
	if err != nil {
		if errors.Is(err, kernel.ErrKeyConflict) {
			// Another writer won the session's initial card. Certify the
			// projection (rebuilding from the ledger if the commit beat its
			// projection) and return the winner.
			existing, ok, readErr := s.findSessionCardAfterConflict(ctx, scope, "", uuid.Nil)
			if readErr == nil && ok {
				if err := s.ensureInitialCardPointer(ctx, scope, existing); err != nil {
					return Card{}, err
				}
				return existing, nil
			}
			return Card{}, fmt.Errorf("tasklog: create initial card: %w (conflict lookup ok=%v err=%v)", err, ok, readErr)
		}
		return Card{}, fmt.Errorf("tasklog: create initial card: %w", err)
	}
	card, err := s.project(ctx, scope, event, payload)
	if err != nil {
		return Card{}, err
	}
	if err := s.ensureInitialCardPointer(ctx, scope, card); err != nil {
		return Card{}, err
	}
	return card, nil
}

// ensureInitialCardPointer records sessions.active_task_id when no active
// pointer exists yet. An existing pointer is never overwritten here: it may
// already name a successor created after the initial card closed.
func (s *Service) ensureInitialCardPointer(ctx context.Context, scope kernel.Scope, card Card) error {
	if s.pointers == nil || card.TaskID == uuid.Nil {
		return nil
	}
	_, found, err := s.pointers.GetSessionActiveTaskID(ctx, scope.TenantID, scope.SessionID)
	if err != nil {
		return err
	}
	if found {
		return nil
	}
	if err := s.pointers.SetSessionActiveTask(ctx, scope.TenantID, scope.SessionID, card.TaskID); err != nil {
		return fmt.Errorf("tasklog: record initial active task: %w", err)
	}
	return nil
}

// findSessionCardAfterConflict repairs/reads the projection after a concurrent
// creator won the ledger key. It first certifies the projection from the ledger
// and then optionally looks up a keyed or initial card.
func (s *Service) findSessionCardAfterConflict(ctx context.Context, scope kernel.Scope, key string, taskID uuid.UUID) (Card, bool, error) {
	if _, err := s.ensureProjectionFresh(ctx, scope, 0); err != nil {
		return Card{}, false, err
	}
	if key != "" {
		if card, ok, err := s.findSessionCardByKey(ctx, scope, key); err != nil || ok {
			return card, ok, err
		}
	}
	if taskID != uuid.Nil {
		if card, ok, err := s.findSessionCardByID(ctx, scope, taskID); err != nil || ok {
			return card, ok, err
		}
	}
	if card, ok, err := s.findSessionInitialCard(ctx, scope); err == nil && ok {
		return card, ok, nil
	}
	if _, rebuildErr := s.rebuildFromLedger(ctx, scope); rebuildErr == nil {
		if key != "" {
			if card, ok, err := s.findSessionCardByKey(ctx, scope, key); err != nil || ok {
				return card, ok, err
			}
		}
		if taskID != uuid.Nil {
			if card, ok, err := s.findSessionCardByID(ctx, scope, taskID); err != nil || ok {
				return card, ok, err
			}
		}
		return s.findSessionInitialCard(ctx, scope)
	}
	return Card{}, false, nil
}

// EnsureActiveTask resolves the session's active Task card for a new input:
// an open active pointer is returned as-is; a closed active card yields (or
// converges on) one successor card with idempotency_key
// successor:<closed_task_id>, parent_task_id=closed and origin=session, then
// rotates sessions.active_task_id. A dangling/missing pointer is repaired from
// the session's initial/successor card, and no Run can bind an empty Task.
func (s *Service) EnsureActiveTask(ctx context.Context, scope kernel.Scope) (Card, error) {
	if err := s.ready(); err != nil {
		return Card{}, err
	}
	if scope.IsZero() {
		return Card{}, fmt.Errorf("%w: tenant and session are required", ErrTaskRequired)
	}
	if _, err := s.ensureProjectionFresh(ctx, scope, 0); err != nil {
		return Card{}, err
	}
	var active Card
	haveActive := false
	if s.pointers != nil {
		id, found, err := s.pointers.GetSessionActiveTaskID(ctx, scope.TenantID, scope.SessionID)
		if err != nil {
			return Card{}, err
		}
		if found {
			card, ok, err := s.cardInSession(ctx, scope, id)
			if err != nil {
				return Card{}, err
			}
			if ok {
				active, haveActive = card, true
			}
		}
	}
	if !haveActive {
		card, ok, err := s.findSessionInitialCard(ctx, scope)
		if err != nil {
			return Card{}, err
		}
		if !ok {
			card, err = s.EnsureCard(ctx, scope)
			if err != nil {
				return Card{}, err
			}
		}
		active, haveActive = card, true
	}
	// Rotate through closed cards (bounded): a successor is terminal too only
	// when a later input closed it, so create the next successor in that chain.
	for depth := 0; depth < 64; depth++ {
		if active.Status != StatusClosed {
			if s.pointers != nil {
				if err := s.pointers.SetSessionActiveTask(ctx, scope.TenantID, scope.SessionID, active.TaskID); err != nil {
					return Card{}, err
				}
			}
			return active, nil
		}
		successorKey := "successor:" + active.TaskID.String()
		if existing, ok, err := s.findSessionCardByKey(ctx, scope, successorKey); err != nil {
			return Card{}, err
		} else if ok {
			active = existing
			continue
		}
		closed := active
		taskID := s.newID()
		title := strings.TrimSpace(closed.Title)
		if title == "" {
			title = s.firstInputTitle(ctx, scope)
		}
		parentID := closed.TaskID
		payload := taskEventPayload{
			Title:          title,
			Status:         StatusOpen,
			Origin:         OriginSession,
			ParentTaskID:   parentID.String(),
			IdempotencyKey: successorKey,
		}
		event, receipt, err := s.commit(ctx, scope, kernel.KindTaskCreated, taskID, payload,
			scope.SessionID.String()+":successor:"+closed.TaskID.String())
		if err != nil {
			if errors.Is(err, kernel.ErrKeyConflict) {
				existing, ok, readErr := s.findSessionCardAfterConflict(ctx, scope, successorKey, taskID)
				if readErr != nil {
					return Card{}, readErr
				}
				if ok {
					active = existing
					continue
				}
			}
			return Card{}, fmt.Errorf("tasklog: create successor card: %w", err)
		}
		if receipt.Deduped {
			existing, ok, readErr := s.findSessionCardAfterConflict(ctx, scope, successorKey, taskID)
			if readErr != nil {
				return Card{}, readErr
			}
			if ok {
				active = existing
				continue
			}
		}
		card, err := s.project(ctx, scope, event, payload)
		if err != nil {
			return Card{}, err
		}
		if s.pointers != nil {
			if err := s.pointers.SetSessionActiveTask(ctx, scope.TenantID, scope.SessionID, card.TaskID); err != nil {
				return Card{}, err
			}
		}
		return card, nil
	}
	return Card{}, fmt.Errorf("tasklog: successor task chain exceeds 64 cards for session %s", scope.SessionID)
}

// cardInSession reads one card and certifies it belongs to scope.
func (s *Service) cardInSession(ctx context.Context, scope kernel.Scope, taskID uuid.UUID) (Card, bool, error) {
	card, err := s.projection.GetCard(ctx, scope.TenantID, scope.SessionID, taskID)
	if errors.Is(err, ErrTaskNotFound) {
		if _, rebuildErr := s.rebuildFromLedger(ctx, scope); rebuildErr != nil {
			return Card{}, false, nil
		}
		card, err = s.projection.GetCard(ctx, scope.TenantID, scope.SessionID, taskID)
		if errors.Is(err, ErrTaskNotFound) {
			return Card{}, false, nil
		}
	}
	if err != nil {
		return Card{}, false, err
	}
	return card, true, nil
}

// Resolve maps a caller-supplied task id onto a card of this session. An empty
// id means "the session's active card" and is auto-attributed; an id that does
// not resolve is a typed not-found (after one projection repair attempt).
func (s *Service) Resolve(ctx context.Context, scope kernel.Scope, taskID string) (Card, error) {
	if strings.TrimSpace(taskID) == "" {
		return s.EnsureActiveTask(ctx, scope)
	}
	id, err := uuid.Parse(strings.TrimSpace(taskID))
	if err != nil {
		return Card{}, fmt.Errorf("%w: %q", ErrInvalidTaskID, taskID)
	}
	return s.requireCard(ctx, scope, id)
}

// Create appends task.created for a new card in the caller's session. The
// card id is always minted by the task layer; caller idempotency uses
// task_cards.idempotency_key + the task.created payload field with a stable
// ledger key, so a retry (even from another process that minted a different
// id) converges on the same card and never appends a second task.created.
func (s *Service) Create(ctx context.Context, scope kernel.Scope, in CreateInput, callID string) (Card, error) {
	if err := s.ready(); err != nil {
		return Card{}, err
	}
	if scope.IsZero() {
		return Card{}, fmt.Errorf("%w: tenant and session are required", ErrTaskRequired)
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return Card{}, fmt.Errorf("%w: create needs a title", ErrInvalidEvent)
	}
	status := in.Status
	if status == "" {
		status = StatusOpen
	}
	if !ValidStatus(status) {
		return Card{}, fmt.Errorf("%w: %q", ErrInvalidStatus, status)
	}
	if err := ValidateIdempotencyKey(in.IdempotencyKey); err != nil {
		return Card{}, err
	}
	origin := in.Origin
	if origin == "" {
		origin = OriginTool
	}
	if in.IdempotencyKey != "" {
		if _, err := s.ensureProjectionFresh(ctx, scope, 0); err != nil {
			return Card{}, err
		}
		if existing, ok, err := s.findSessionCardByKey(ctx, scope, in.IdempotencyKey); err != nil {
			return Card{}, err
		} else if ok {
			matched, err := s.keyedCreateMatches(ctx, scope, in, title, status, origin, existing)
			if err != nil {
				return Card{}, err
			}
			if !matched {
				return Card{}, fmt.Errorf("%w: idempotency key %q names a card with a different payload",
					ErrIdempotencyConflict, in.IdempotencyKey)
			}
			return existing, nil
		}
	}
	taskID := s.newID()
	if in.ParentTaskID != nil {
		if err := s.validateParent(ctx, scope.TenantID, taskID, *in.ParentTaskID, in.ParentSessionID); err != nil {
			return Card{}, err
		}
	}
	payload := taskEventPayload{
		Title: title, Status: status, Origin: origin, IdempotencyKey: in.IdempotencyKey,
	}
	if in.ParentTaskID != nil {
		payload.ParentTaskID = in.ParentTaskID.String()
	}
	eventKey := fmt.Sprintf("%s:created:%s", taskID, callSuffix(callID))
	if in.IdempotencyKey != "" {
		eventKey = scope.SessionID.String() + ":created-key:" + in.IdempotencyKey
	}
	event, receipt, err := s.commit(ctx, scope, kernel.KindTaskCreated, taskID, payload, eventKey)
	if err != nil {
		if errors.Is(err, kernel.ErrKeyConflict) && in.IdempotencyKey != "" {
			// A concurrent creator won the keyed ledger fact (possibly with a
			// different minted id); converge on its card.
			if existing, ok, readErr := s.findSessionCardAfterConflict(ctx, scope, in.IdempotencyKey, uuid.Nil); readErr == nil && ok {
				return existing, nil
			}
			return Card{}, fmt.Errorf("%w: idempotency key %q", ErrIdempotencyConflict, in.IdempotencyKey)
		}
		return Card{}, err
	}
	if receipt.Deduped {
		if in.IdempotencyKey != "" {
			existing, ok, readErr := s.findSessionCardAfterConflict(ctx, scope, in.IdempotencyKey, uuid.Nil)
			if readErr != nil {
				return Card{}, readErr
			}
			if ok {
				return existing, nil
			}
			return Card{}, fmt.Errorf("%w: keyed task card missing after dedupe", ErrTaskKeyInvalid)
		}
		// A retry whose event is already committed: the first attempt projected
		// it. Re-applying the old payload would roll the card back (a later
		// update/close/reparent must win) and move UpdatedAt. Return the
		// projection's current truth instead.
		if card, found, err := s.replayCard(ctx, scope, taskID, event.Seq); err != nil {
			return Card{}, err
		} else if found {
			return card, nil
		}
	}
	return s.project(ctx, scope, event, payload)
}

// keyedCreateMatches compares a retried keyed create with the original
// task.created ledger payload (not the current mutable card state: later
// updates may legitimately have changed title/status/parent).
func (s *Service) keyedCreateMatches(ctx context.Context, scope kernel.Scope, in CreateInput,
	title, status, origin string, existing Card) (bool, error) {
	eventKey := scope.SessionID.String() + ":created-key:" + in.IdempotencyKey
	receipt, found, err := s.committer.Lookup(ctx, scope, kernel.KeyRef{Kind: kernel.KeyTask, Value: eventKey})
	if err != nil {
		return false, err
	}
	if !found || receipt.Seq <= 0 {
		return existing.Title == title && existing.Status == status && existing.Origin == origin &&
			sameTaskParent(existing.ParentTaskID, in.ParentTaskID), nil
	}
	events, err := s.reader.LoadEvents(ctx, scope, receipt.Seq-1, 1)
	if err != nil {
		return false, err
	}
	if len(events) == 0 {
		return false, fmt.Errorf("%w: keyed task.created event %d is missing", ErrInvalidEvent, receipt.Seq)
	}
	var original taskEventPayload
	if err := json.Unmarshal(events[0].Payload, &original); err != nil {
		return false, fmt.Errorf("%w: decode keyed task.created: %v", ErrInvalidEvent, err)
	}
	var originalParent *uuid.UUID
	if original.ParentTaskID != "" {
		id, err := uuid.Parse(original.ParentTaskID)
		if err != nil {
			return false, fmt.Errorf("%w: decode keyed task parent: %v", ErrInvalidEvent, err)
		}
		originalParent = &id
	}
	if original.Status == "" {
		original.Status = StatusOpen
	}
	return original.Title == title && original.Status == status &&
		original.Origin == origin && sameTaskParent(originalParent, in.ParentTaskID), nil
}

func sameTaskParent(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// Update appends task.updated with the changed fields.
func (s *Service) Update(ctx context.Context, scope kernel.Scope, taskID uuid.UUID, in UpdateInput, callID string) (Card, error) {
	if err := s.ready(); err != nil {
		return Card{}, err
	}
	card, err := s.requireCard(ctx, scope, taskID)
	if err != nil {
		return Card{}, err
	}
	if err := requireOpen(card); err != nil {
		return Card{}, err
	}
	payload := taskEventPayload{}
	if in.Title != nil {
		title := strings.TrimSpace(*in.Title)
		if title == "" {
			return Card{}, fmt.Errorf("%w: a title cannot be empty", ErrInvalidEvent)
		}
		payload.Title = title
	}
	if in.Status != nil {
		status := strings.TrimSpace(*in.Status)
		if !ValidStatus(status) {
			return Card{}, fmt.Errorf("%w: %q", ErrInvalidStatus, status)
		}
		payload.Status = status
	}
	if in.ParentTaskID != nil {
		if err := s.validateParent(ctx, scope.TenantID, card.TaskID, *in.ParentTaskID, in.ParentSessionID); err != nil {
			return Card{}, err
		}
		payload.ParentTaskID = in.ParentTaskID.String()
	}
	if payload.Title == "" && payload.Status == "" && payload.ParentTaskID == "" {
		return Card{}, fmt.Errorf("%w: update carries no change", ErrInvalidEvent)
	}
	event, receipt, err := s.commit(ctx, scope, kernel.KindTaskUpdated, taskID, payload,
		fmt.Sprintf("%s:updated:%s", taskID, callSuffix(callID)))
	if err != nil {
		return Card{}, err
	}
	if receipt.Deduped {
		// The update was already committed and projected; a replay must not
		// re-apply it over a newer card state. See Create's replay branch.
		if card, found, err := s.replayCard(ctx, scope, taskID, event.Seq); err != nil {
			return Card{}, err
		} else if found {
			return card, nil
		}
	}
	return s.project(ctx, scope, event, payload)
}

// Attach records a (path, hash) reference on the card.
func (s *Service) Attach(ctx context.Context, scope kernel.Scope, taskID uuid.UUID, path, hash, callID string) (Event, error) {
	if err := s.ready(); err != nil {
		return Event{}, err
	}
	path = strings.TrimSpace(path)
	hash = strings.TrimSpace(hash)
	if path == "" || hash == "" {
		return Event{}, fmt.Errorf("%w: attach needs path and hash", ErrInvalidEvent)
	}
	card, err := s.requireCard(ctx, scope, taskID)
	if err != nil {
		return Event{}, err
	}
	if err := requireOpen(card); err != nil {
		return Event{}, err
	}
	payload := taskEventPayload{Path: path, Hash: hash}
	event, _, err := s.commit(ctx, scope, kernel.KindTaskAttached, taskID, payload,
		fmt.Sprintf("%s:attached:%s", taskID, callSuffix(callID)))
	if err != nil {
		return Event{}, err
	}
	_, err = s.project(ctx, scope, event, payload)
	return event, err
}

// Detach unbinds a path (or one hash of it) with task.detached.
func (s *Service) Detach(ctx context.Context, scope kernel.Scope, taskID uuid.UUID, path, hash, callID string) (Event, error) {
	if err := s.ready(); err != nil {
		return Event{}, err
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return Event{}, fmt.Errorf("%w: detach needs a path", ErrInvalidEvent)
	}
	card, err := s.requireCard(ctx, scope, taskID)
	if err != nil {
		return Event{}, err
	}
	if err := requireOpen(card); err != nil {
		return Event{}, err
	}
	payload := taskEventPayload{Path: path, Hash: strings.TrimSpace(hash)}
	event, _, err := s.commit(ctx, scope, kernel.KindTaskDetached, taskID, payload,
		fmt.Sprintf("%s:detached:%s", taskID, callSuffix(callID)))
	if err != nil {
		return Event{}, err
	}
	_, err = s.project(ctx, scope, event, payload)
	return event, err
}

// Close appends task.closed. Closing an already closed card is a no-op: the
// history already carries the fact.
func (s *Service) Close(ctx context.Context, scope kernel.Scope, taskID uuid.UUID, reason, callID string) (Card, error) {
	if err := s.ready(); err != nil {
		return Card{}, err
	}
	card, err := s.requireCard(ctx, scope, taskID)
	if err != nil {
		return Card{}, err
	}
	if card.Status == StatusClosed {
		return card, nil
	}
	payload := taskEventPayload{Reason: strings.TrimSpace(reason)}
	event, receipt, err := s.commit(ctx, scope, kernel.KindTaskClosed, taskID, payload,
		fmt.Sprintf("%s:closed:%s", taskID, callSuffix(callID)))
	if err != nil {
		return Card{}, err
	}
	if receipt.Deduped {
		// Two concurrent closes: the first projected the fact; the replay reads
		// the projection instead of re-applying the old event.
		if card, found, err := s.replayCard(ctx, scope, taskID, event.Seq); err != nil {
			return Card{}, err
		} else if found {
			return card, nil
		}
	}
	return s.project(ctx, scope, event, payload)
}

// Note appends a free-form note to the card's history.
func (s *Service) Note(ctx context.Context, scope kernel.Scope, taskID uuid.UUID, text, callID string) (Event, error) {
	if err := s.ready(); err != nil {
		return Event{}, err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return Event{}, fmt.Errorf("%w: note needs text", ErrInvalidEvent)
	}
	card, err := s.requireCard(ctx, scope, taskID)
	if err != nil {
		return Event{}, err
	}
	if err := requireOpen(card); err != nil {
		return Event{}, err
	}
	payload := taskEventPayload{Text: text}
	event, _, err := s.commit(ctx, scope, kernel.KindTaskNote, taskID, payload,
		fmt.Sprintf("%s:note:%s", taskID, callSuffix(callID)))
	if err != nil {
		return Event{}, err
	}
	_, err = s.project(ctx, scope, event, payload)
	return event, err
}

// List reads cards from the projection. The default session is the caller's;
// another session of the same tenant may be named to walk the tree.
func (s *Service) List(ctx context.Context, scope kernel.Scope, filter ListFilter) ([]Card, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if filter.Status != "" && !ValidStatus(filter.Status) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidStatus, filter.Status)
	}
	sessionID := scope.SessionID
	if filter.SessionID != nil {
		sessionID = *filter.SessionID
	}
	return s.projection.ListCards(ctx, scope.TenantID, &sessionID, filter.ParentTaskID, filter.Status)
}

// Show renders one card with its history, children and attachments.
func (s *Service) Show(ctx context.Context, scope kernel.Scope, taskID uuid.UUID) (View, error) {
	if err := s.ready(); err != nil {
		return View{}, err
	}
	card, err := s.projection.GetCardByID(ctx, scope.TenantID, taskID)
	if err != nil {
		return View{}, err
	}
	events, err := s.projection.ListEvents(ctx, scope.TenantID, card.SessionID, taskID)
	if err != nil {
		return View{}, err
	}
	children, err := s.projection.ListCards(ctx, scope.TenantID, nil, &taskID, "")
	if err != nil {
		return View{}, err
	}
	attachments, foldErr := attachmentsFromEvents(events)
	if foldErr != nil {
		return View{}, foldErr
	}
	return View{Card: card, Events: events, Children: children, Attachments: attachments}, nil
}

// ForkCard creates (or converges on) the card of a forked child session. The
// card id is the child's initial card id, derived from the session, and the
// event key is derived from the caller's stable callID. A retried fork
// therefore lands on the same card instead of appending a second task.created.
//
// A card left closed by a rolled-back fork attempt is reopened (task.updated)
// so the retry that finally starts the child uses the one card the task tree
// already knows. The file-view prefix of a fork belongs to layerfs; this method
// records only the memory relation.
func (s *Service) ForkCard(ctx context.Context, origin kernel.Scope, originTaskID uuid.UUID, originSeq int64, target kernel.Scope, title, callID string) (Card, error) {
	if err := s.ready(); err != nil {
		return Card{}, err
	}
	if origin.TenantID != target.TenantID {
		// A fork never crosses tenants; answer exactly like a missing card so
		// the refusal leaks nothing about the other tenant.
		return Card{}, fmt.Errorf("%w: %s", ErrTaskNotFound, originTaskID)
	}
	if originSeq < 0 {
		return Card{}, fmt.Errorf("%w: fork originSeq must be non-negative", ErrInvalidEvent)
	}
	originCard, err := s.requireCard(ctx, origin, originTaskID)
	if err != nil {
		return Card{}, err
	}
	if strings.TrimSpace(title) == "" {
		title = originCard.Title
	}
	// A fork target session already has its own card when the fork retried;
	// find it by fork origin/seq instead of deriving an id from the session.
	if card, ok, err := s.findForkCard(ctx, target, originCard.TaskID, originSeq); err != nil {
		return Card{}, err
	} else if ok {
		return s.reopenForkCard(ctx, target, card, originCard, originSeq, callID)
	}
	taskID := s.newID()
	payload := taskEventPayload{
		Title:        title,
		Status:       StatusOpen,
		ParentTaskID: originCard.TaskID.String(),
		Origin:       OriginFork,
		OriginSeq:    originSeq,
	}
	keySuffix := strings.TrimSpace(callID)
	if keySuffix == "" {
		keySuffix = "auto:" + taskID.String()
	}
	event, _, err := s.commit(ctx, target, kernel.KindTaskCreated, taskID, payload,
		fmt.Sprintf("%s:created:fork:%s", target.SessionID, keySuffix))
	if err != nil {
		if errors.Is(err, kernel.ErrKeyConflict) {
			// A concurrent attempt won the create; converge on its card.
			if _, readErr := s.ensureProjectionFresh(ctx, target, 0); readErr == nil {
				if existing, ok, findErr := s.findForkCard(ctx, target, originCard.TaskID, originSeq); findErr == nil && ok {
					return s.reopenForkCard(ctx, target, existing, originCard, originSeq, callID)
				}
			}
			if _, rebuildErr := s.RebuildSession(ctx, target); rebuildErr == nil {
				if existing, ok, findErr := s.findForkCard(ctx, target, originCard.TaskID, originSeq); findErr == nil && ok {
					return s.reopenForkCard(ctx, target, existing, originCard, originSeq, callID)
				}
			}
		}
		return Card{}, err
	}
	return s.project(ctx, target, event, payload)
}

// CloseForkCardOfSession closes the fork card a rolled-back fork created in
// childSessionID. A session with no fork card is a no-op.
func (s *Service) CloseForkCardOfSession(ctx context.Context, scope kernel.Scope, childSessionID uuid.UUID, reason, callID string) error {
	if err := s.ready(); err != nil {
		return err
	}
	child := kernel.Scope{TenantID: scope.TenantID, SessionID: childSessionID}
	if _, err := s.ensureProjectionFresh(ctx, child, 0); err != nil {
		return err
	}
	cards, err := s.projection.ListCards(ctx, child.TenantID, &child.SessionID, nil, "")
	if err != nil {
		return err
	}
	for _, card := range cards {
		if card.Origin != OriginFork {
			continue
		}
		_, err := s.Close(ctx, child, card.TaskID, reason, callID)
		if errors.Is(err, ErrTaskNotFound) {
			return nil
		}
		return err
	}
	return nil
}

// findForkCard scans one target session for the fork card of (originTaskID,
// originSeq).
func (s *Service) findForkCard(ctx context.Context, scope kernel.Scope, originTaskID uuid.UUID, originSeq int64) (Card, bool, error) {
	cards, err := s.projection.ListCards(ctx, scope.TenantID, &scope.SessionID, nil, "")
	if err != nil {
		return Card{}, false, err
	}
	for _, card := range cards {
		if card.Origin == OriginFork && card.OriginSeq == originSeq &&
			card.ParentTaskID != nil && *card.ParentTaskID == originTaskID {
			return card, true, nil
		}
	}
	return Card{}, false, nil
}

// reopenForkCard validates that an existing initial card is the same fork and
// reopens it when a previous attempt rolled it back.
func (s *Service) reopenForkCard(ctx context.Context, scope kernel.Scope, card Card, originCard Card, originSeq int64, callID string) (Card, error) {
	if card.Origin != OriginFork || card.OriginSeq != originSeq ||
		card.ParentTaskID == nil || *card.ParentTaskID != originCard.TaskID {
		return Card{}, fmt.Errorf("%w: existing card %s is not the fork of %s at %d",
			ErrInvalidEvent, card.TaskID, originCard.TaskID, originSeq)
	}
	if card.Status != StatusClosed {
		return card, nil
	}
	if !s.closedByForkRollback(ctx, scope, card.TaskID) {
		// A card closed for a real reason (the child finished, an operator
		// closed it) is not reopened by a fork retry.
		return card, nil
	}
	payload := taskEventPayload{Status: StatusOpen}
	reopenSeq := card.ClosedSeq
	if reopenSeq <= 0 {
		reopenSeq = card.UpdatedSeq
	}
	event, _, err := s.commit(ctx, scope, kernel.KindTaskUpdated, card.TaskID, payload,
		fmt.Sprintf("%s:updated:fork-reopen:%d", card.TaskID, reopenSeq))
	if err != nil {
		return Card{}, err
	}
	return s.project(ctx, scope, event, payload)
}

// ForkRollbackReason is the close reason a rolled-back fork writes. Only a card
// closed for this reason is reopened by a retry; a completed/operator-closed
// child card stays closed.
const ForkRollbackReason = "fork did not start"

// closedByForkRollback reports whether the card's newest close is the fork
// rollback transition.
func (s *Service) closedByForkRollback(ctx context.Context, scope kernel.Scope, taskID uuid.UUID) bool {
	events, err := s.projection.ListEvents(ctx, scope.TenantID, scope.SessionID, taskID)
	if err != nil {
		return false
	}
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Kind != string(kernel.KindTaskClosed) {
			continue
		}
		var payload taskEventPayload
		if err := json.Unmarshal(events[i].Payload, &payload); err != nil {
			return false
		}
		return payload.Reason == ForkRollbackReason
	}
	return false
}

// forkCallSuffix keeps a fork's event key deterministic even when the caller
// omitted a call id: the child card id is the stable identity of the fork.
func forkCallSuffix(callID string, taskID uuid.UUID) string {
	if strings.TrimSpace(callID) == "" {
		return "auto:" + taskID.String()
	}
	return callSuffix(callID)
}

// OriginCard resolves the card that owns a ledger position: the card of the
// newest task.* event at or before seq. A session with no task event yet falls
// back to its initial card. It is the "原点所在卡" half of fork (the caller
// still passes the resolved id to ForkCard).
func (s *Service) OriginCard(ctx context.Context, scope kernel.Scope, seq int64) (Card, error) {
	if err := s.ready(); err != nil {
		return Card{}, err
	}
	if scope.IsZero() {
		return Card{}, fmt.Errorf("%w: tenant and session are required", ErrTaskRequired)
	}
	var (
		cardID    uuid.UUID
		lastAfter int64
	)
	for {
		page, err := s.reader.LoadEvents(ctx, scope, lastAfter, 500)
		if err != nil {
			return Card{}, fmt.Errorf("tasklog: read origin ledger: %w", err)
		}
		if len(page) == 0 {
			break
		}
		for _, event := range page {
			if event.Seq > seq {
				break
			}
			if !IsTaskKind(event.Kind) {
				continue
			}
			var payload taskEventPayload
			if err := json.Unmarshal(event.Payload, &payload); err != nil {
				continue
			}
			if parsed, err := uuid.Parse(payload.TaskID); err == nil {
				cardID = parsed
			}
		}
		lastAfter = page[len(page)-1].Seq
		if lastAfter >= seq || len(page) < 500 {
			break
		}
	}
	if cardID == uuid.Nil {
		return s.EnsureCard(ctx, scope)
	}
	card, err := s.requireCard(ctx, scope, cardID)
	if err == nil {
		return card, nil
	}
	// The projection lagged behind the ledger: the initial card is the safe
	// attribution (it always exists) and the fork still records the origin seq.
	return s.EnsureCard(ctx, scope)
}

// NoteSubagentFinished appends the parent-card task.note that closes a
// sub-agent return. The note lands on the card the child card points at
// (parentTaskId), not on a guessed "active" card, and it is idempotent through
// the deterministic task-event key: a repeated Wait after a restart cannot
// duplicate it.
func (s *Service) NoteSubagentFinished(ctx context.Context, parent kernel.Scope, childSessionID uuid.UUID, status, summary string) error {
	if err := s.ready(); err != nil {
		return err
	}
	if parent.IsZero() || childSessionID == uuid.Nil {
		return fmt.Errorf("%w: parent session and child session are required", ErrTaskRequired)
	}
	childScope := kernel.Scope{TenantID: parent.TenantID, SessionID: childSessionID}
	childCard, ok, err := s.findSessionInitialCard(ctx, childScope)
	if err != nil {
		return err
	}
	if !ok {
		// The child card was never linked (a spawn whose started hook failed):
		// there is no parent card to note on.
		return nil
	}
	if childCard.ParentTaskID == nil || *childCard.ParentTaskID == uuid.Nil {
		return nil
	}
	text := strings.TrimSpace("subagent " + childSessionID.String() + " finished: " + status)
	if trimmed := strings.TrimSpace(summary); trimmed != "" {
		text += "; " + trimNote(trimmed, 2000)
	}
	_, err = s.Note(ctx, parent, *childCard.ParentTaskID, text,
		fmt.Sprintf("%s:subagent-finished:%s", childSessionID, status))
	return err
}

// trimNote bounds a note's summary so a long child answer cannot turn the
// parent's task event into an unbounded transcript copy.
func trimNote(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return text[:limit] + "…"
}

// LinkSubagent gives a sub-agent session its own card and points it at the
// parent's active card. It is idempotent: the child's initial card id is
// derived from its session, and the parent link is appended at most once.
func (s *Service) LinkSubagent(ctx context.Context, parent kernel.Scope, childSessionID uuid.UUID) (Card, error) {
	if err := s.ready(); err != nil {
		return Card{}, err
	}
	if parent.TenantID == uuid.Nil || parent.SessionID == uuid.Nil || childSessionID == uuid.Nil {
		return Card{}, fmt.Errorf("%w: parent session and child session are required", ErrTaskRequired)
	}
	parentCard, err := s.activeCard(ctx, parent)
	if err != nil {
		return Card{}, err
	}
	child := kernel.Scope{TenantID: parent.TenantID, SessionID: childSessionID}
	if _, err := s.ensureProjectionFresh(ctx, child, 0); err != nil {
		return Card{}, err
	}
	if card, ok, err := s.findSessionInitialCard(ctx, child); err != nil {
		return Card{}, err
	} else if ok {
		if card.ParentTaskID != nil && *card.ParentTaskID == parentCard.TaskID {
			return card, nil
		}
		return s.setParent(ctx, child, card, parentCard.TaskID, fmt.Sprintf("%s:updated:subagent:%s", card.TaskID, parent.SessionID))
	}
	title := s.firstInputTitle(ctx, child)
	if title == "Session" {
		title = "Subagent"
	}
	childTaskID := s.newID()
	payload := taskEventPayload{
		Title:        title,
		Status:       StatusOpen,
		ParentTaskID: parentCard.TaskID.String(),
		Origin:       OriginSubagent,
	}
	event, _, err := s.commit(ctx, child, kernel.KindTaskCreated, childTaskID, payload,
		child.SessionID.String()+":init")
	if err != nil {
		if errors.Is(err, kernel.ErrKeyConflict) {
			// The child's first tool call created its initial card first. Link
			// it instead of failing the spawn.
			if existing, ok, readErr := s.findSessionCardAfterConflict(ctx, child, "", childTaskID); readErr == nil && ok {
				return s.setParent(ctx, child, existing, parentCard.TaskID, fmt.Sprintf("%s:updated:subagent:%s", existing.TaskID, parent.SessionID))
			}
		}
		return Card{}, fmt.Errorf("tasklog: create sub-agent card: %w", err)
	}
	return s.project(ctx, child, event, payload)
}

// setParent appends the parent link as task.updated (the card may already exist
// because the child's first tool call auto-created it).
func (s *Service) setParent(ctx context.Context, scope kernel.Scope, card Card, parentID uuid.UUID, key string) (Card, error) {
	if card.ParentTaskID != nil && *card.ParentTaskID == parentID {
		return card, nil
	}
	if err := s.validateParent(ctx, scope.TenantID, card.TaskID, parentID, nil); err != nil {
		return Card{}, err
	}
	payload := taskEventPayload{ParentTaskID: parentID.String()}
	event, _, err := s.commit(ctx, scope, kernel.KindTaskUpdated, card.TaskID, payload, key)
	if err != nil {
		return Card{}, err
	}
	return s.project(ctx, scope, event, payload)
}

// activeCard returns the parent session's most recently touched non-closed card,
// falling back to the initial card.
func (s *Service) activeCard(ctx context.Context, scope kernel.Scope) (Card, error) {
	cards, err := s.projection.ListCards(ctx, scope.TenantID, &scope.SessionID, nil, "")
	if err != nil {
		return Card{}, err
	}
	for _, card := range cards {
		if card.Status != StatusClosed {
			return card, nil
		}
	}
	if len(cards) > 0 {
		return cards[0], nil
	}
	return s.EnsureCard(ctx, scope)
}

// requireCard resolves a card inside the session. It certifies the session's
// projection against the ledger first (freshness.go): a card read is only as
// good as the projection behind it, so a projection behind the ledger — the
// crash window between a task commit and its projection — is rebuilt from the
// ledger before the card answers. The same probe subsumes the old
// rebuild-on-not-found trigger: when the certified projection still has no such
// card, one rebuild is attempted for the one state a head comparison cannot see
// (an event row that never reached its card row), and the miss is then
// definitive.
func (s *Service) requireCard(ctx context.Context, scope kernel.Scope, taskID uuid.UUID) (Card, error) {
	if _, err := s.ensureProjectionFresh(ctx, scope, 0); err != nil {
		return Card{}, err
	}
	card, err := s.projection.GetCard(ctx, scope.TenantID, scope.SessionID, taskID)
	if err == nil {
		return card, nil
	}
	if !errors.Is(err, ErrTaskNotFound) {
		return Card{}, err
	}
	if _, rebuildErr := s.rebuildFromLedger(ctx, scope); rebuildErr == nil {
		card, err = s.projection.GetCard(ctx, scope.TenantID, scope.SessionID, taskID)
		if err == nil {
			return card, nil
		}
	}
	return Card{}, fmt.Errorf("%w: %s", ErrTaskNotFound, taskID)
}

// requireOpen rejects a mutation of a terminal card. The state-machine
// contract (C1) makes done/closed read-only: continuing the work needs a new
// card or an explicit reopen event, not an update that rewrites history.
// Close stays idempotent (the history already carries the fact).
func requireOpen(card Card) error {
	if card.Status == StatusClosed {
		return fmt.Errorf("%w: %s", ErrCardClosed, card.Status)
	}
	return nil
}

// validateParent refuses a missing parent and any link that would close a
// cycle. The walk is bounded at 64 ancestor links: a corrupt chain that keeps
// dangling is accepted as safe after the bound (the proposed link cannot close
// a cycle in the observed prefix), and a repeated card answers ErrTaskCycle.
// A non-nil requiredSession additionally requires the parent card to live in
// that session; a parent outside it answers ErrTaskNotFound exactly like a
// missing card, so a human write cannot probe another session's cards.
func (s *Service) validateParent(ctx context.Context, tenantID, childID, parentID uuid.UUID, requiredSession *uuid.UUID) error {
	if childID == parentID {
		return fmt.Errorf("%w: a card cannot be its own parent", ErrTaskCycle)
	}
	card, err := s.projection.GetCardByID(ctx, tenantID, parentID)
	if errors.Is(err, ErrTaskNotFound) {
		return fmt.Errorf("%w: parent %s", ErrTaskNotFound, parentID)
	}
	if err != nil {
		return err
	}
	if requiredSession != nil && card.SessionID != *requiredSession {
		return fmt.Errorf("%w: parent %s", ErrTaskNotFound, parentID)
	}
	seen := map[uuid.UUID]bool{parentID: true}
	for depth := 0; depth < 64 && card.ParentTaskID != nil; depth++ {
		if *card.ParentTaskID == childID {
			return fmt.Errorf("%w: %s is an ancestor of the proposed parent", ErrTaskCycle, childID)
		}
		if seen[*card.ParentTaskID] {
			return fmt.Errorf("%w: the existing parent chain is cyclic", ErrTaskCycle)
		}
		seen[*card.ParentTaskID] = true
		next, err := s.projection.GetCardByID(ctx, tenantID, *card.ParentTaskID)
		if err != nil {
			// A dangling ancestor cannot be walked; the link itself is still
			// safe to make.
			return nil
		}
		card = next
	}
	return nil
}

// replayCard reads the projection after a deduped commit. The first attempt
// already projected the event, so re-applying it would roll the card back
// (parent/title/status) or move UpdatedAt. The caller only takes the card when
// the projection has reached the event's sequence; when the card is missing or
// its UpdatedSeq is older than the event, the projection lagged behind the
// ledger (a crash between commit and projection) and the caller falls through
// to project the event as a repair.
//
// The session is certified against the ledger before the read (freshness.go).
// A deduped commit proves the event was committed earlier — possibly by the
// attempt that crashed before projecting it — and Create's retry path reaches
// this read without passing requireCard. Without the gate a retry would answer
// the stale card while the projection stayed behind the ledger.
func (s *Service) replayCard(ctx context.Context, scope kernel.Scope, taskID uuid.UUID, eventSeq int64) (Card, bool, error) {
	if _, err := s.ensureProjectionFresh(ctx, scope, 0); err != nil {
		return Card{}, false, err
	}
	card, err := s.projection.GetCard(ctx, scope.TenantID, scope.SessionID, taskID)
	if err == nil {
		if card.UpdatedSeq < eventSeq {
			return Card{}, false, nil
		}
		return card, true, nil
	}
	if errors.Is(err, ErrTaskNotFound) {
		return Card{}, false, nil
	}
	return Card{}, false, err
}

// commit appends one task event through the kernel's system lane and returns
// its materialized form. Task kinds are dual-lane by contract: the shard may be
// written before any run exists (initial card) and outside a run (panel edits).
func (s *Service) commit(ctx context.Context, scope kernel.Scope, kind kernel.EventKind, taskID uuid.UUID, payload taskEventPayload, eventKey string) (Event, kernel.Receipt, error) {
	payload.TaskID = taskID.String()
	raw, err := json.Marshal(payload)
	if err != nil {
		return Event{}, kernel.Receipt{}, fmt.Errorf("tasklog: encode %s: %w", kind, err)
	}
	receipt, err := s.committer.Commit(ctx, kernel.CommitRequest{
		Scope:        scope,
		Kind:         kind,
		System:       true,
		TaskEventKey: eventKey,
		Payload:      raw,
	})
	if err != nil {
		return Event{}, kernel.Receipt{}, err
	}
	event := Event{TaskID: taskID, Kind: string(kind), Seq: receipt.Seq, Payload: raw, CreatedAt: s.now()}
	return event, receipt, nil
}

// project materializes a just-committed event into the read models and returns
// the card as the projection now sees it.
//
// Before applying it, the projection is certified against the ledger *below*
// event.Seq. A crash between an earlier commit and its projection leaves a gap
// the new event would otherwise mask forever: the projection head would advance
// past the hole and a head comparison would never see it again. When the
// certificate fails, the session is rebuilt from the ledger — which already
// contains this event — and the event is not applied twice.
func (s *Service) project(ctx context.Context, scope kernel.Scope, event Event, payload taskEventPayload) (Card, error) {
	health, err := s.ensureProjectionFresh(ctx, scope, event.Seq)
	if err != nil {
		return Card{}, err
	}
	if health.Rebuilt {
		return s.cardAfterEvent(ctx, scope, event.TaskID)
	}
	var card *Card
	switch event.Kind {
	case string(kernel.KindTaskCreated):
		created := cardFromCreated(scope, event, payload, s.now())
		card = &created
	case string(kernel.KindTaskUpdated), string(kernel.KindTaskClosed):
		current, err := s.projection.GetCard(ctx, scope.TenantID, scope.SessionID, event.TaskID)
		if errors.Is(err, ErrTaskNotFound) {
			// The event references a card the projection has not seen yet; the
			// event row is still recorded and a rebuild recreates the card.
		} else if err != nil {
			return Card{}, err
		} else {
			applyCardChange(&current, event, payload, s.now())
			card = &current
		}
	default:
		// attached / detached / note do not change the card row.
	}
	// The event row and its card row are one fact and land together: a crash
	// between the two must not leave a card behind its own event.
	if err := s.projection.ApplyEvent(ctx, scope.TenantID, scope.SessionID, event, card); err != nil {
		return Card{}, err
	}
	return s.cardAfterEvent(ctx, scope, event.TaskID)
}

// cardAfterEvent is the write path's read-back: the card as the projection now
// sees it after one event was materialized. A card that the projection does not
// hold after its event was recorded (an update whose create is not in the
// ledger) answers the empty card the write paths always answered.
func (s *Service) cardAfterEvent(ctx context.Context, scope kernel.Scope, taskID uuid.UUID) (Card, error) {
	card, err := s.projection.GetCard(ctx, scope.TenantID, scope.SessionID, taskID)
	if errors.Is(err, ErrTaskNotFound) {
		return Card{}, nil
	}
	return card, err
}

// firstInputTitle is the initial card's title: the first user input, trimmed to
// a readable length. It reads only the session's ledger, so it stays stable
// when two processes create the card concurrently.
func (s *Service) firstInputTitle(ctx context.Context, scope kernel.Scope) string {
	events, err := s.reader.LoadEvents(ctx, scope, 0, 200)
	if err != nil {
		return "Session"
	}
	for _, event := range events {
		if event.Kind != kernel.KindUserMessage {
			continue
		}
		text := strings.TrimSpace(kernel.EventText(event))
		if text == "" {
			continue
		}
		text = strings.Join(strings.Fields(text), " ")
		if utf8.RuneCountInString(text) > 80 {
			runes := []rune(text)
			text = string(runes[:80]) + "…"
		}
		return text
	}
	return "Session"
}

// callSuffix turns a tool-call id into a stable idempotency suffix. An absent
// id gets a fresh UUID: a manual call is a new fact, a retried tool call is not.
func callSuffix(callID string) string {
	callID = strings.TrimSpace(callID)
	if callID == "" {
		return uuid.NewString()
	}
	return callID
}

func cardFromCreated(scope kernel.Scope, event Event, payload taskEventPayload, now time.Time) Card {
	card := Card{
		TenantID:       scope.TenantID,
		SessionID:      scope.SessionID,
		TaskID:         event.TaskID,
		Title:          payload.Title,
		Status:         payload.Status,
		Origin:         payload.Origin,
		OriginSeq:      payload.OriginSeq,
		CreatedSeq:     event.Seq,
		UpdatedSeq:     event.Seq,
		CreatedAt:      now,
		UpdatedAt:      now,
		IdempotencyKey: payload.IdempotencyKey,
	}
	if card.Status == "" {
		card.Status = StatusOpen
	}
	if payload.ParentTaskID != "" {
		if parent, err := uuid.Parse(payload.ParentTaskID); err == nil {
			card.ParentTaskID = &parent
		}
	}
	return card
}

func applyCardChange(card *Card, event Event, payload taskEventPayload, now time.Time) {
	// The ledger sequence is monotonic per session: an event older than the
	// card's UpdatedSeq was already applied. Re-applying it would move a newer
	// title/status/parent back and bump UpdatedAt; the projection must keep the
	// newest fact. A same-seq replay is idempotent (same payload).
	if event.Seq < card.UpdatedSeq {
		return
	}
	switch event.Kind {
	case string(kernel.KindTaskClosed):
		card.Status = StatusClosed
		card.ClosedSeq = event.Seq
	default:
		if payload.Title != "" {
			card.Title = payload.Title
		}
		if payload.Status != "" {
			card.Status = payload.Status
		}
	}
	if payload.ParentTaskID != "" {
		if parent, err := uuid.Parse(payload.ParentTaskID); err == nil {
			card.ParentTaskID = &parent
		}
	}
	card.UpdatedSeq = event.Seq
	card.UpdatedAt = now
}

// attachmentsFromEvents folds attach/detach events into the live reference set.
// A detached event with a hash unbinds that exact reference; without one it
// unbinds the path. A row that cannot be decoded is not silently skipped: the
// caller gets the valid part plus a typed error, because a panel that claimed a
// complete live set while dropping a visible attach/detach would lie.
func attachmentsFromEvents(events []Event) ([]Attachment, error) {
	live := map[string]string{}
	var firstErr error
	for _, event := range events {
		payload, err := decodeTaskPayload(event.Kind, event.Payload)
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("%w: attachment fold: %v", ErrInvalidEvent, err)
			}
			continue
		}
		switch event.Kind {
		case string(kernel.KindTaskAttached):
			live[payload.Path] = payload.Hash
		case string(kernel.KindTaskDetached):
			if payload.Hash == "" || live[payload.Path] == payload.Hash {
				delete(live, payload.Path)
			}
		}
	}
	out := make([]Attachment, 0, len(live))
	for path, hash := range live {
		out = append(out, Attachment{Path: path, Hash: hash})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, firstErr
}
