package httpapi

// Pending-input card API (change keel-message-cards, task 1.3):
//
//	GET    /v1/sessions/{id}                        includes pendingInputs[]
//	PATCH  /v1/sessions/{id}/inputs/{requestId}       edit an unconsumed input
//	DELETE /v1/sessions/{id}/inputs/{requestId}       withdraw an unconsumed input
//
// The projection is the store's ledger-only fold (store.PendingInputs): one
// submission order, one frozen derivation, no new table. The mutations are
// idempotent and refuse a consumed input with 409 input_consumed; both write an
// audit row through the existing auth_events seam so "who edited a queued
// message" is answerable without a second ledger.
//
// The session read is deliberately narrow: it carries the pending cards (the
// only state that has no other committed representation) and the session's run
// status. Everything else a client needs already comes from the event stream.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/attachment"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/logsafe"
	"github.com/jixoai/keel/internal/store"
)

// Wire codes of the pending-input API. They are stable: a client branches on
// `code`, never on prose.
const (
	codeInputConsumed  = "input_consumed"
	codeInputNotFound  = "input_not_found"
	codeInputWithdrawn = "input_withdrawn"
	codeInputFrozen    = "input_frozen"
	codeInputInvalid   = "input_invalid"
)

// auditInputMutation is the auth_events kind of an edit/withdraw. It lives in
// the permission/relation stream (auth_events) like every other audited
// mutation; the detail carries ids and the mutation, never message text.
const auditInputMutation = "input.mutated"

func (s *Server) registerPendingInputRoutes() {
	s.mux.HandleFunc("GET /v1/sessions/{id}", s.sessionView)
	s.mux.HandleFunc("PATCH /v1/sessions/{id}/inputs/{requestId}", s.editPendingInput)
	s.mux.HandleFunc("DELETE /v1/sessions/{id}/inputs/{requestId}", s.withdrawPendingInput)
	s.registerAccessModeRoutes()
}

// pendingInputJSON is one card on the wire. Field names follow the chat
// surface's QueueItemView/PendingInputView contract (packages/chat-surface).
type pendingInputJSON struct {
	RequestID   string          `json:"requestId"`
	Seq         int64           `json:"seq"`
	Text        string          `json:"text"`
	Delivery    string          `json:"delivery"`
	Attachments json.RawMessage `json:"attachments,omitempty"`
	Immediate   bool            `json:"immediate,omitempty"`
	Editing     bool            `json:"editing"`
	Frozen      bool            `json:"frozen"`
	CreatedAt   int64           `json:"createdAt,omitempty"`
}

func pendingInputJSONOf(in store.PendingInput) pendingInputJSON {
	out := pendingInputJSON{
		RequestID: in.RequestID,
		Seq:       in.Seq,
		Text:      in.Text,
		Delivery:  in.Delivery,
		Immediate: in.Immediate,
		Editing:   in.Editing,
		Frozen:    in.Frozen,
		CreatedAt: in.CreatedAt,
	}
	if len(in.Attachments) > 0 {
		out.Attachments = in.Attachments
	}
	return out
}

// sessionView implements GET /v1/sessions/{id}. It answers the pending card
// stack (the server truth the UI reads), the frozen set and the run status.
func (s *Server) sessionView(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(r)
	if !ok {
		writeErr(w, 401, errors.New("X-Tenant-ID is required"))
		return
	}
	rawID := r.PathValue("id")
	sessionID, err := uuid.Parse(rawID)
	if err != nil {
		// `GET /v1/sessions/{id}` sits on the outer mux, which matches a
		// placeholder against a literal segment too. The product layer owns
		// `GET /v1/sessions/search` (and any other non-UUID session sub-path), so
		// a non-UUID id here is that route, not a malformed session id: hand
		// the request to the product handler instead of answering 400.
		if s.cfg.Product != nil {
			s.cfg.Product.ServeHTTP(w, r)
			return
		}
		writeErr(w, 400, fmt.Errorf("bad session id: %w", err))
		return
	}
	if s.cfg.Store == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("store is not wired"))
		return
	}
	// A read is allowed on an archived session (its ledger stays readable); only
	// a missing session is a 404. The mutations below are the ones that require
	// an active session.
	if owner, exists, err := s.cfg.Store.SessionOwner(r.Context(), tenantID, sessionID); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	} else if !exists {
		writeErr(w, http.StatusNotFound, store.ErrNoSession)
		return
	} else if owner == store.StateOwnerExternal {
		// An external session has no native card stack; its input is the backend's.
		writeErr(w, http.StatusConflict, ErrInputExternalSession)
		return
	}
	view, err := s.cfg.Store.PendingInputs(r.Context(), tenantID, sessionID)
	if err != nil {
		writeInputStoreError(w, err)
		return
	}
	cards := make([]pendingInputJSON, 0, len(view.PendingInputs))
	for _, in := range view.PendingInputs {
		cards = append(cards, pendingInputJSONOf(in))
	}
	frozen := view.FrozenRequestIDs
	if frozen == nil {
		frozen = []string{}
	}
	body := map[string]any{
		"sessionId":        sessionID.String(),
		"pendingInputs":    cards,
		"frozenRequestIds": frozen,
	}
	// The session's access mode rides the same open-session read (change
	// keel-composer-model-context-access, #745): the composer dock's control
	// shows the server's stored value, never an invented default.
	if mode, ok := s.sessionAccessModeOf(r, tenantID, sessionID); ok {
		body["accessMode"] = mode
	}
	// The run status is a read of the same session row: a client needs it to
	// tell "queueing" from "running" without a second request.
	if run, err := s.cfg.Store.GetRun(r.Context(), tenantID, sessionID); err == nil {
		body["runStatus"] = run.Status
	}
	// Freeze metadata is a read projection: a frozen session stays fully
	// readable. The UI uses it to flip the open surface to read-only.
	freeze, err := s.cfg.Store.ReadSessionFreezeProjection(r.Context(), tenantID, sessionID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	body["frozen"] = freeze.Frozen()
	if freeze.FrozenAt != nil {
		body["frozenAt"] = freeze.FrozenAt.UTC()
	}
	if freeze.FrozenByAccountID != nil {
		body["frozenByAccountId"] = freeze.FrozenByAccountID.String()
	}
	if freeze.FrozenByDisplayName != "" {
		body["frozenByDisplayName"] = freeze.FrozenByDisplayName
	}
	if freeze.FrozenByScope != "" {
		body["frozenByScope"] = freeze.FrozenByScope
	}
	if freeze.FreezeReason != "" {
		body["freezeReason"] = freeze.FreezeReason
	}
	writeJSON(w, http.StatusOK, body)
}

// pendingInputPatchBody is the PATCH body. Every field is a pointer so "omitted"
// and "set to the zero value" stay distinguishable: an edit that only changes
// text must not clear attachments or reset delivery.
type pendingInputPatchBody struct {
	Text        *string         `json:"text"`
	Delivery    *string         `json:"delivery"`
	Attachments json.RawMessage `json:"attachments"`
	Editing     *bool           `json:"editing"`
}

func (s *Server) editPendingInput(w http.ResponseWriter, r *http.Request) {
	tenantID, sessionID, requestID, ok := s.pendingInputTarget(w, r)
	if !ok {
		return
	}
	var body pendingInputPatchBody
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeInputCode(w, http.StatusBadRequest, codeInputInvalid, err.Error())
		return
	}
	if body.Text == nil && body.Delivery == nil && !rawJSONPresent(body.Attachments) && body.Editing == nil {
		writeInputCode(w, http.StatusBadRequest, codeInputInvalid, "the patch carries no field (text, delivery, attachments or editing is required)")
		return
	}
	if body.Text != nil && strings.TrimSpace(*body.Text) == "" {
		writeInputCode(w, http.StatusBadRequest, codeInputInvalid, "text must not be blank")
		return
	}
	if body.Delivery != nil {
		switch *body.Delivery {
		case kernel.DeliveryQueue, kernel.DeliveryGuide:
		default:
			writeInputCode(w, http.StatusBadRequest, codeInputInvalid,
				fmt.Sprintf("delivery must be %q or %q", kernel.DeliveryQueue, kernel.DeliveryGuide))
			return
		}
	}
	if rawJSONPresent(body.Attachments) {
		// One attachment gate for every door into the ledger: an edit cannot
		// introduce a reference the input path would have refused (foreign/incomplete
		// blob, wrong MIME, over the upload bound). A `[]` is an explicit clear.
		canonical, err := validateInputAttachments(r.Context(), s.cfg.Store, tenantID, body.Attachments,
			ClientInputOptions{MaxUpload: s.cfg.MaxUpload, Quota: s.cfg.Quota})
		if err != nil {
			var fieldErr *attachment.FieldError
			if errors.As(err, &fieldErr) {
				writeJSON(w, fieldErr.HTTPStatus(), map[string]any{
					"error": logsafe.Redact(err.Error()),
					"field": fieldErr.InputField(),
					"code":  codeInputInvalid,
				})
				return
			}
			writeInputStoreError(w, err)
			return
		}
		if canonical == nil {
			canonical = json.RawMessage(`[]`)
		}
		body.Attachments = canonical
	}
	result, err := s.cfg.Store.EditPendingInput(r.Context(), tenantID, sessionID, requestID, store.PendingInputPatch{
		Text:        body.Text,
		Delivery:    body.Delivery,
		Attachments: body.Attachments,
		Editing:     body.Editing,
	})
	if err != nil {
		writeInputStoreError(w, err)
		return
	}
	s.auditInputMutation(r, tenantID, sessionID, requestID, "edit", map[string]any{
		"editing":        result.Editing,
		"delivery":       result.Delivery,
		"hasAttachments": len(result.Attachments) > 0,
		"textLen":        len([]rune(result.Text)),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"pendingInput": pendingInputJSONOf(result),
	})
}

func (s *Server) withdrawPendingInput(w http.ResponseWriter, r *http.Request) {
	tenantID, sessionID, requestID, ok := s.pendingInputTarget(w, r)
	if !ok {
		return
	}
	result, err := s.cfg.Store.WithdrawPendingInput(r.Context(), tenantID, sessionID, requestID)
	if err != nil {
		writeInputStoreError(w, err)
		return
	}
	s.auditInputMutation(r, tenantID, sessionID, requestID, "withdraw", map[string]any{})
	view, err := s.cfg.Store.PendingInputs(r.Context(), tenantID, sessionID)
	if err != nil {
		writeInputStoreError(w, err)
		return
	}
	cards := make([]pendingInputJSON, 0, len(view.PendingInputs))
	for _, in := range view.PendingInputs {
		cards = append(cards, pendingInputJSONOf(in))
	}
	frozen := view.FrozenRequestIDs
	if frozen == nil {
		frozen = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"withdrawn":        pendingInputJSONOf(result),
		"pendingInputs":    cards,
		"frozenRequestIds": frozen,
	})
}

// pendingInputTarget validates the common path/tenant/writability surface.
func (s *Server) pendingInputTarget(w http.ResponseWriter, r *http.Request) (tenantID, sessionID uuid.UUID, requestID string, ok bool) {
	tenantID, hasTenant := tenantFrom(r)
	if !hasTenant {
		writeErr(w, 401, errors.New("X-Tenant-ID is required"))
		return uuid.Nil, uuid.Nil, "", false
	}
	parsed, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, 400, fmt.Errorf("bad session id: %w", err))
		return uuid.Nil, uuid.Nil, "", false
	}
	requestID = strings.TrimSpace(r.PathValue("requestId"))
	if requestID == "" {
		writeInputCode(w, http.StatusBadRequest, codeInputInvalid, "requestId is required")
		return uuid.Nil, uuid.Nil, "", false
	}
	if s.cfg.Store == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("store is not wired"))
		return uuid.Nil, uuid.Nil, "", false
	}
	// A mutation needs the same class pre-check as an input: an archived session
	// is read-only and an external session has no native card stack.
	if !s.requireWritableSession(w, r, tenantID, parsed) {
		return uuid.Nil, uuid.Nil, "", false
	}
	if owner, exists, err := s.cfg.Store.SessionOwner(r.Context(), tenantID, parsed); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return uuid.Nil, uuid.Nil, "", false
	} else if exists && owner == store.StateOwnerExternal {
		writeErr(w, http.StatusConflict, ErrInputExternalSession)
		return uuid.Nil, uuid.Nil, "", false
	}
	return tenantID, parsed, requestID, true
}

// writeInputStoreError maps the store's pending-input sentinels onto stable
// wire codes. The body carries both `error` (human) and `code` (machine).
func writeInputStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrInputConsumed):
		writeInputCode(w, http.StatusConflict, codeInputConsumed, err.Error())
	case errors.Is(err, store.ErrInputNotFound):
		writeInputCode(w, http.StatusNotFound, codeInputNotFound, err.Error())
	case errors.Is(err, store.ErrInputWithdrawn):
		writeInputCode(w, http.StatusConflict, codeInputWithdrawn, err.Error())
	case errors.Is(err, kernel.ErrInputFrozen):
		writeInputCode(w, http.StatusConflict, codeInputFrozen, err.Error())
	case errors.Is(err, store.ErrNoSession):
		writeErr(w, http.StatusNotFound, store.ErrNoSession)
	case errors.Is(err, store.ErrUnsupported):
		writeErr(w, http.StatusNotImplemented, err)
	default:
		writeErr(w, http.StatusInternalServerError, err)
	}
}

func writeInputCode(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": logsafe.Redact(message),
		"code":  code,
	})
}

func rawJSONPresent(raw json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(raw))
	return len(trimmed) > 0 && trimmed != "null"
}

// auditInputMutation records one edit/withdraw in the audit ledger (auth_events)
// through the store's existing append. A failure is logged, not promoted: the
// mutation already committed, and the client's idempotent replay repairs the
// audit row on the next attempt.
func (s *Server) auditInputMutation(r *http.Request, tenantID, sessionID uuid.UUID, requestID, action string, detail map[string]any) {
	if s.cfg.Store == nil || s.cfg.Logger == nil {
		return
	}
	if detail == nil {
		detail = map[string]any{}
	}
	detail["sessionId"] = sessionID.String()
	detail["requestId"] = requestID
	detail["action"] = action
	event := store.AuthEvent{
		TenantID: tenantID,
		Kind:     auditInputMutation,
		Result:   store.AuthResultOK,
		Detail:   detail,
	}
	if principal, ok := auth.PrincipalFromContext(r.Context()); ok && principal.AccountID != uuid.Nil {
		actor := principal.AccountID
		event.ActorAccountID = &actor
	}
	if _, err := s.cfg.Store.RecordAuthEvent(context.WithoutCancel(r.Context()), event); err != nil {
		s.cfg.Logger.Warn("audit pending-input mutation",
			"tenant_id", tenantID, "session_id", sessionID,
			"request_id", requestID, "action", action, "err", err)
	}
}
