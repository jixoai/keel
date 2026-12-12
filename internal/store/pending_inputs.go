// Pending (unconsumed) user inputs: the durable read projection and the
// idempotent edit/withdraw writes (change keel-message-cards, tasks 1.2).
//
// The ledger is the only storage. A submitted input is "pending" until a
// committed assistant.message lists its seq in inputSeqs (consumption) or an
// input.withdraw fact names its requestId. Both facts live in the same events
// table the transcript reads, so a replay or a restart reproduces exactly the
// same pending set and no new tenant table is introduced.
//
// Same-table atomicity: every mutation below runs one transaction that takes
// the session row lock (the store's own append lock: `FOR UPDATE` on
// PostgreSQL, `BEGIN IMMEDIATE` on SQLite), reads the ledger, decides, and
// appends. A run that consumes the input concurrently therefore either wins
// (this call answers 409 input_consumed) or loses (the edit is visible to the
// run's next attempt) — never both.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/pendinginputs"
	"github.com/jixoai/keel/internal/store/storage"
)

// (The two event kind constants live in events.go beside every other kind; the
// projection that folds them lives in internal/pendinginputs.)

// Input mutation refusals. They are sentinels so the HTTP layer maps them onto
// stable wire codes (input_not_found / input_consumed / input_withdrawn)
// without parsing prose.
var (
	// ErrInputNotFound: no submitted input carries this requestId.
	ErrInputNotFound = errors.New("store: input not found")
	// ErrInputConsumed: a run already consumed the input; the ledger is
	// unchanged.
	ErrInputConsumed = errors.New("store: input already consumed")
	// ErrInputWithdrawn: the input was withdrawn earlier; a later edit is not
	// addressable state any more (withdraw itself stays idempotent).
	ErrInputWithdrawn = errors.New("store: input already withdrawn")
)

// PendingInputPatch is one PATCH /v1/sessions/{id}/inputs/{requestId} body. An
// omitted field is "leave the stored value alone": a nil Text keeps the
// committed text, nil Delivery keeps the committed delivery, and nil Attachments
// keeps the committed attachment array. Editing is a state, not a toggle
// (omitted keeps the current marker).
type PendingInputPatch struct {
	Text        *string
	Delivery    *string
	Attachments json.RawMessage
	Editing     *bool
}

// PendingInput is one unconsumed input as the wire publishes it.
type PendingInput struct {
	// Seq is the user.message sequence (the input's position in the ledger; the
	// freeze derivation orders by it).
	Seq       int64
	RequestID string
	Text      string
	Delivery  string
	// Attachments is the committed JSON array (nil when the input has none).
	Attachments json.RawMessage
	Immediate   bool
	Editing     bool
	// Frozen is the server-derived freeze fact: this input (or an earlier
	// pending one) is being edited, so it must not be sent.
	Frozen    bool
	CreatedAt int64
}

// PendingInputsView is the whole projection of one session.
type PendingInputsView struct {
	PendingInputs []PendingInput
	// FrozenRequestIDs is the frozen set in submission order (the same
	// derivation PendingInput.Frozen reports).
	FrozenRequestIDs []string
}

// PendingInputs reads the session's unconsumed inputs. It is a pure projection
// of the committed ledger: no lock, no write, and a missing session answers
// ErrNoSession.
func (s *Store) PendingInputs(ctx context.Context, tenantID, sessionID uuid.UUID) (PendingInputsView, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return PendingInputsView{}, fmt.Errorf("store: pending inputs: tenant and session are required")
	}
	facts, err := s.loadInputFacts(ctx, tenantID, sessionID)
	if err != nil {
		return PendingInputsView{}, err
	}
	return pendingInputsView(facts), nil
}

// EditPendingInput applies one patch to an unconsumed input and returns the
// resulting projection. It is idempotent: a repeated patch that leaves the
// stored input identical appends nothing and answers the same view.
func (s *Store) EditPendingInput(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string, patch PendingInputPatch) (PendingInput, error) {
	if strings.TrimSpace(requestID) == "" {
		return PendingInput{}, ErrInputNotFound
	}
	if patch.Text == nil && patch.Delivery == nil && !pendingInputRawPresent(patch.Attachments) && patch.Editing == nil {
		// An empty patch is a read: answer the current state without a write.
		view, err := s.PendingInputs(ctx, tenantID, sessionID)
		if err != nil {
			return PendingInput{}, err
		}
		for _, in := range view.PendingInputs {
			if in.RequestID == requestID {
				return in, nil
			}
		}
		return PendingInput{}, ErrInputNotFound
	}
	return s.mutatePendingInput(ctx, tenantID, sessionID, requestID, pendingInputEdit{requestID: requestID, patch: patch})
}

// WithdrawPendingInput removes an unconsumed input from every client's card
// stack. It is idempotent: withdrawing twice succeeds and the second call
// appends nothing.
func (s *Store) WithdrawPendingInput(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string) (PendingInput, error) {
	if strings.TrimSpace(requestID) == "" {
		return PendingInput{}, ErrInputNotFound
	}
	return s.mutatePendingInput(ctx, tenantID, sessionID, requestID, pendingInputWithdraw{requestID: requestID})
}

// pendingInputEdit / pendingInputWithdraw are the two mutation kinds the
// shared transaction applies.
type pendingInputEdit struct {
	requestID string
	patch     PendingInputPatch
}

type pendingInputWithdraw struct{ requestID string }

// mutatePendingInput runs one mutation transaction against the selected
// backend.
func (s *Store) mutatePendingInput(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string, op any) (PendingInput, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return PendingInput{}, fmt.Errorf("store: pending input: tenant and session are required")
	}
	if s.sqlite != nil {
		return s.mutatePendingInputSQLite(ctx, tenantID, sessionID, requestID, op)
	}
	var out PendingInput
	err := retryTx(ctx, func() error {
		var err error
		out, err = s.mutatePendingInputPG(ctx, tenantID, sessionID, requestID, op)
		return err
	})
	if err != nil {
		return PendingInput{}, err
	}
	return out, nil
}

// applyPendingInputMutation is the backend-independent decision: given the
// freshly read ledger rows and the requested mutation, it either refuses, or
// answers the event to append and the resulting input.
type pendingInputAppend struct {
	kind    string
	payload map[string]any
}

func applyPendingInputMutation(facts []pendinginputs.Fact, requestID string, op any) (PendingInput, *pendingInputAppend, error) {
	inputs := pendinginputs.Project(facts)
	byRequest := pendinginputs.ByRequest(inputs)
	in, ok := byRequest[requestID]
	if !ok {
		return PendingInput{}, nil, ErrInputNotFound
	}
	edit, isEdit := op.(pendingInputEdit)
	if !isEdit {
		// Withdraw: a consumed input cannot be withdrawn (the run already used
		// it), an already-withdrawn one is idempotent success.
		if in.Consumed {
			return PendingInput{}, nil, ErrInputConsumed
		}
		if in.Withdrawn {
			return projectedPendingInput(in, pendinginputs.FrozenSet(pendinginputs.Pending(inputs))), nil, nil
		}
		payload := map[string]any{
			"requestId": requestID,
			"timestamp": time.Now().UnixMilli(),
		}
		// The answer names the card that left the stack. It is not frozen: the
		// frozen derivation describes cards a client could still send, and this
		// one is gone after the append.
		view := projectedPendingInput(in, pendinginputs.FrozenSet(pendinginputs.Pending(inputs)))
		return view, &pendingInputAppend{kind: EventInputWithdraw, payload: payload}, nil
	}
	if in.Consumed {
		return PendingInput{}, nil, ErrInputConsumed
	}
	if in.Withdrawn {
		return PendingInput{}, nil, ErrInputWithdrawn
	}
	merged := in
	if edit.patch.Text != nil {
		merged.Text = *edit.patch.Text
	}
	if edit.patch.Delivery != nil {
		merged.Delivery = normaliseInputDelivery(*edit.patch.Delivery)
	}
	if pendingInputRawPresent(edit.patch.Attachments) {
		merged.Attachments = json.RawMessage(strings.TrimSpace(string(edit.patch.Attachments)))
	}
	if edit.patch.Editing != nil {
		merged.Editing = *edit.patch.Editing
	}
	// A patch that changes nothing is the idempotent replay: no event, same
	// answer. This is what makes "the same PATCH twice" store the input
	// identically instead of growing the ledger.
	if merged.Text == in.Text && merged.Delivery == in.Delivery &&
		string(merged.Attachments) == string(in.Attachments) && merged.Editing == in.Editing {
		return projectedPendingInput(in, pendinginputs.FrozenSet(pendinginputs.Pending(inputs))), nil, nil
	}
	payload := map[string]any{
		"requestId": requestID,
		"text":      merged.Text,
		"delivery":  merged.Delivery,
		"editing":   merged.Editing,
		"timestamp": time.Now().UnixMilli(),
	}
	if len(merged.Attachments) > 0 {
		payload["attachments"] = merged.Attachments
	}
	// The resulting input is rendered from the projection the append will
	// produce, so the response and the next read cannot disagree.
	nextSeq := int64(1)
	for _, fact := range facts {
		if fact.Seq >= nextSeq {
			nextSeq = fact.Seq + 1
		}
	}
	synthetic := append(append([]pendinginputs.Fact{}, facts...), pendinginputs.Fact{
		Seq:     nextSeq, // > every existing fact: the newest edit marker
		Kind:    pendinginputs.KindInputEdit,
		Payload: mustMarshalInputEdit(payload),
	})
	next := projectedPendingInput(pendinginputs.ByRequest(pendinginputs.Project(synthetic))[requestID], pendinginputs.FrozenSet(pendinginputs.Pending(pendinginputs.Project(synthetic))))
	return next, &pendingInputAppend{kind: EventInputEdit, payload: payload}, nil
}

func mustMarshalInputEdit(payload map[string]any) json.RawMessage {
	raw, err := json.Marshal(payload)
	if err != nil {
		// The payload is composed of strings/bools/an opaque RawMessage; the
		// only way marshal fails is a corrupt attachment fragment, and that was
		// already accepted at commit time.
		return json.RawMessage(`{}`)
	}
	return raw
}

func projectedPendingInput(in pendinginputs.Input, frozen map[string]bool) PendingInput {
	out := PendingInput{
		Seq:         in.Seq,
		RequestID:   in.RequestID,
		Text:        in.Text,
		Delivery:    in.Delivery,
		Attachments: in.Attachments,
		Immediate:   in.Immediate,
		Editing:     in.Editing,
		Frozen:      frozen[in.RequestID],
		CreatedAt:   in.CreatedAt,
	}
	return out
}

func pendingInputsView(facts []pendinginputs.Fact) PendingInputsView {
	inputs := pendinginputs.Project(facts)
	pending := pendinginputs.Pending(inputs)
	frozen := pendinginputs.Frozen(pending)
	set := pendinginputs.FrozenSet(pending)
	view := PendingInputsView{
		PendingInputs:    make([]PendingInput, 0, len(pending)),
		FrozenRequestIDs: frozen,
	}
	for _, in := range pending {
		view.PendingInputs = append(view.PendingInputs, projectedPendingInput(in, set))
	}
	return view
}

func pendingInputRawPresent(raw json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(raw))
	return len(trimmed) > 0 && trimmed != "null"
}

func normaliseInputDelivery(raw string) string {
	if raw == pendinginputs.DeliveryGuide {
		return pendinginputs.DeliveryGuide
	}
	return pendinginputs.DeliveryQueue
}

// loadInputFacts pages the whole ledger and converts it into the projection's
// narrow fact shape. Only the kinds the projection reads are kept, so the
// projection never sees (and cannot be confused by) unrelated bookkeeping rows.
func (s *Store) loadInputFacts(ctx context.Context, tenantID, sessionID uuid.UUID) ([]pendinginputs.Fact, error) {
	var (
		out   []pendinginputs.Fact
		after int64
	)
	for {
		page, err := s.LoadEvents(ctx, tenantID, sessionID, after, 1000)
		if err != nil {
			return nil, err
		}
		for _, ev := range page {
			switch ev.Kind {
			case pendinginputs.KindUserMessage, pendinginputs.KindAssistantMsg,
				EventInputEdit, EventInputWithdraw:
				out = append(out, pendinginputs.Fact{Seq: ev.Seq, Kind: ev.Kind, Payload: ev.Payload})
			}
		}
		if len(page) == 0 {
			break
		}
		after = page[len(page)-1].Seq
		if len(page) < 1000 {
			break
		}
	}
	return out, nil
}

// --- PostgreSQL transaction ------------------------------------------------

func (s *Store) mutatePendingInputPG(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string, op any) (PendingInput, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return PendingInput{}, fmt.Errorf("store: pending input begin: %w", err)
	}
	defer tx.Rollback(ctx)
	var next int64
	if err := tx.QueryRow(ctx,
		`SELECT next_seq FROM sessions
		 WHERE tenant_id = $1 AND session_id = $2 FOR UPDATE`,
		tenantID, sessionID).Scan(&next); err != nil {
		if errors.Is(err, ErrNotFound) {
			return PendingInput{}, ErrNoSession
		}
		return PendingInput{}, fmt.Errorf("store: pending input lock session: %w", err)
	}
	facts, err := loadInputFactsTx(ctx, tx, tenantID, sessionID, false)
	if err != nil {
		return PendingInput{}, err
	}
	result, appendOp, err := applyPendingInputMutation(facts, requestID, op)
	if err != nil {
		return PendingInput{}, err
	}
	if appendOp == nil {
		return result, nil
	}
	raw, err := json.Marshal(appendOp.payload)
	if err != nil {
		return PendingInput{}, fmt.Errorf("store: pending input marshal: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE sessions SET next_seq = next_seq + 1, updated_at = now()
		 WHERE tenant_id = $1 AND session_id = $2`, tenantID, sessionID); err != nil {
		return PendingInput{}, fmt.Errorf("store: pending input allocate seq: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO events (tenant_id, session_id, seq, kind, payload)
		 VALUES ($1, $2, $3, $4, $5)`,
		tenantID, sessionID, next, appendOp.kind, raw); err != nil {
		return PendingInput{}, fmt.Errorf("store: pending input insert event: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return PendingInput{}, fmt.Errorf("store: pending input commit: %w", err)
	}
	s.notifyEvent(appendOp.kind)
	return result, nil
}

func loadInputFactsTx(ctx context.Context, q storage.Queryer, tenantID, sessionID uuid.UUID, sqlite bool) ([]pendinginputs.Fact, error) {
	query := `SELECT seq, kind, payload FROM events
		 WHERE tenant_id = $1 AND session_id = $2
		   AND kind IN ('user.message', 'assistant.message', 'input.edit', 'input.withdraw')
		 ORDER BY seq`
	args := []any{tenantID, sessionID}
	if sqlite {
		query = `SELECT seq, kind, payload FROM events
		 WHERE tenant_id = ?1 AND session_id = ?2
		   AND kind IN ('user.message', 'assistant.message', 'input.edit', 'input.withdraw')
		 ORDER BY seq`
		args = []any{tenantID.String(), sessionID.String()}
	}
	rows, err := q.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: pending input read: %w", err)
	}
	defer rows.Close()
	var out []pendinginputs.Fact
	for rows.Next() {
		var fact pendinginputs.Fact
		var payload []byte
		if err := rows.Scan(&fact.Seq, &fact.Kind, &payload); err != nil {
			return nil, fmt.Errorf("store: pending input scan: %w", err)
		}
		fact.Payload = payload
		out = append(out, fact)
	}
	return out, rows.Err()
}

// --- SQLite transaction ----------------------------------------------------

func (s *Store) mutatePendingInputSQLite(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string, op any) (PendingInput, error) {
	txn, err := s.BeginTenantTransaction(ctx, tenantID)
	if err != nil {
		if errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNoTenantScope) {
			return PendingInput{}, ErrNoSession
		}
		return PendingInput{}, fmt.Errorf("store: pending input begin: %w", err)
	}
	defer func() { _ = txn.Close() }()
	var next int64
	if err := txn.QueryRow(ctx,
		`SELECT next_seq FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantID.String(), sessionID.String()).Scan(&next); err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return PendingInput{}, ErrNoSession
		}
		return PendingInput{}, fmt.Errorf("store: pending input lock session: %w", err)
	}
	facts, err := loadInputFactsTx(ctx, txn, tenantID, sessionID, true)
	if err != nil {
		return PendingInput{}, err
	}
	result, appendOp, err := applyPendingInputMutation(facts, requestID, op)
	if err != nil {
		return PendingInput{}, err
	}
	if appendOp == nil {
		return result, nil
	}
	raw, err := json.Marshal(appendOp.payload)
	if err != nil {
		return PendingInput{}, fmt.Errorf("store: pending input marshal: %w", err)
	}
	now := microsNow()
	if _, err := txn.Exec(ctx,
		`UPDATE sessions SET next_seq = next_seq + 1, updated_at = ?3
		 WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantID.String(), sessionID.String(), now); err != nil {
		return PendingInput{}, fmt.Errorf("store: pending input allocate seq: %w", err)
	}
	if _, err := txn.Exec(ctx,
		`INSERT INTO events (tenant_id, session_id, seq, kind, payload, created_at)
		 VALUES (?1, ?2, ?3, ?4, ?5, ?6)`,
		tenantID.String(), sessionID.String(), next, appendOp.kind, string(raw), now); err != nil {
		return PendingInput{}, fmt.Errorf("store: pending input insert event: %w", err)
	}
	if err := txn.Commit(ctx); err != nil {
		return PendingInput{}, fmt.Errorf("store: pending input commit: %w", err)
	}
	s.notifyEvent(appendOp.kind)
	if s.backend == BackendSQLite {
		s.PublishSessionEvent(tenantID, sessionID, next)
	}
	return result, nil
}
