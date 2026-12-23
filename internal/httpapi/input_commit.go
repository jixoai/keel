package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/attachment"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/logsafe"
	"github.com/jixoai/keel/internal/quota"
	"github.com/jixoai/keel/internal/sessionbinding"
	"github.com/jixoai/keel/internal/sessionstate"
	"github.com/jixoai/keel/internal/store"
)

// ErrInputExternalSession is the native input path's refusal of an external
// session: the session exists for this tenant, but its state is owned by an
// external backend, so a native user.message would be committed and then never
// picked up by a native run. The kernel enforces the same rule inside the
// session transaction; this is the pre-check that keeps the refusal before any
// write.
//
// Exported because the product API's MCP app bridge commits through the same
// path (CommitClientInput) and must map the refusal onto its own wire.
var ErrInputExternalSession = errors.New("session is owned by an external backend; native input is not supported")

// ErrInputArchivedSession is the shared guard's archive refusal. The alias
// keeps the existing input-path name while making sessionstate the one
// authority (change keel-session-freeze).
var ErrInputArchivedSession = sessionstate.ErrSessionArchived

// ErrInputFrozenSession is the shared guard's freeze refusal.
var ErrInputFrozenSession = sessionstate.ErrSessionFrozen

// DefaultMaxUpload is the deployment default for one stored object. The input
// commit path re-checks an attachment against it so a blob stored through a
// different route (or before a lowered setting) cannot bypass the bound.
const DefaultMaxUpload int64 = 64 << 20

// replayMaxUpload keeps the canonicalization of a replay independent of a later
// lowered upload bound: the first commit accepted the object under the bound in
// force then, and the replay must reproduce that payload for the kernel dedupe.
const replayMaxUpload int64 = 1 << 62

// ClientInputOptions are the deployment facts the shared commit path needs
// beyond the request itself. The zero value keeps the defaults (64 MiB, no
// quota enforcer), which is what a test harness without a product edge wants.
type ClientInputOptions struct {
	// MaxUpload bounds one attachment's stored size.
	MaxUpload int64
	// Quota measures the tenant's stored bytes before a reference is accepted.
	// Nil skips the check; the upload middleware is still the primary gate.
	Quota *quota.Edge
	// Prepare is the placement preflight (EnsurePlacement only, separate
	// transaction). It must never create/reserve a Run, queue row, attempt or
	// slot; claim admission owns the reservation. Nil skips the preflight.
	Prepare func(ctx context.Context, tenantID, sessionID uuid.UUID) error
}

// ClientInput is one client input, validated by its caller and ready for the
// shared commit path. POST /v1/sessions/{id}/input fills it from the request
// body; POST /v1/sessions/{id}/retry fills it from a committed user.message;
// the MCP app bridge fills it from a confirmed ui/message.
type ClientInput struct {
	TenantID  uuid.UUID
	SessionID uuid.UUID
	RequestID string
	Text      string
	// Delivery is "" (absent), kernel.DeliveryQueue or kernel.DeliveryGuide.
	// The value is the effective mode: the guide lease probe and the downgrade
	// rule belong to the input endpoint, which decides it before committing.
	Delivery string
	// Selection travels verbatim (RawMessage) into the payload: the value the
	// caller sent is the value in the log. Attachments are parsed and
	// canonicalized by the shared commit path, so only the blob's authoritative
	// facts are persisted. A non-object selection never reaches here (the input
	// endpoint vets it first).
	Selection   json.RawMessage
	Attachments json.RawMessage
	// RetryOf, when set, is the user.message seq this input re-asks. It is the
	// retry endpoint's ledger mark; the kernel shape-checks it.
	RetryOf *int64
}

// ClientInputCommit is the outcome of the shared commit path.
type ClientInputCommit struct {
	Submission store.Submission
	Created    bool
}

// userInput and inputCommit are the internal names of the exported shapes, kept
// so the existing callers read unchanged.
type userInput = ClientInput
type inputCommit = ClientInputCommit

// commitUserInput is the single write path of client input: the input endpoint
// and the retry endpoint both commit through it, so the payload shape, the
// external-session pre-check, the kernel commit (which queues the run in its
// own transaction) and the submissions bookkeeping cannot drift between them.
//
// It returns the store/kernel error verbatim; writeInputError owns the wire
// mapping.
func (s *Server) commitUserInput(ctx context.Context, in userInput) (inputCommit, error) {
	var prepare func(context.Context, uuid.UUID, uuid.UUID) error
	if s.cfg.Placement != nil {
		prepare = s.cfg.Placement.Prepare
	}
	return CommitClientInput(ctx, s.cfg.Store, s.cfg.Edge, in, ClientInputOptions{
		MaxUpload: s.cfg.MaxUpload,
		Quota:     s.cfg.Quota,
		Prepare:   prepare,
	})
}

// CommitClientInput is the package-level form of the shared commit path. The
// product API's MCP app bridge uses it so a confirmed ui/message becomes a
// normal user.message through exactly the same validation, commit and
// bookkeeping as POST /v1/sessions/{id}/input.
func CommitClientInput(ctx context.Context, st *store.Store, edge kernel.Committer, in ClientInput, opts ClientInputOptions) (ClientInputCommit, error) {
	if edge == nil {
		return ClientInputCommit{}, errKernelUnwired
	}
	if st == nil {
		return ClientInputCommit{}, sessionstate.ErrStoreUnavailable
	}
	// Shared guard first: missing/archived/frozen is one decision for every
	// write path. The owner read remains only to distinguish external sessions.
	if err := sessionstate.RequireWritable(ctx, st, in.TenantID, in.SessionID); err != nil {
		return ClientInputCommit{}, err
	}
	owner, _, err := st.SessionOwner(ctx, in.TenantID, in.SessionID)
	if err != nil {
		return ClientInputCommit{}, err
	}
	if owner == store.StateOwnerExternal {
		return ClientInputCommit{}, ErrInputExternalSession
	}
	// An idempotent replay is answered from the submission row before any
	// attachment/quota re-validation: the original commit already accepted the
	// bytes and measured the tenant, and a quota lowered afterwards must not
	// turn the same requestId into a new refusal. The kernel dedupe compares the
	// payload, so a replay must resend the committed one; when the ledger is not
	// readable here (an in-memory conformance edge), the canonicalized request is
	// the fallback and the quota check stays skipped.
	var replay store.Submission
	if existing, found, err := st.SubmissionOf(ctx, in.TenantID, in.SessionID, in.RequestID); err != nil {
		return ClientInputCommit{}, err
	} else if found {
		replay = existing
	}
	// Placement preflight is a separate transaction that may only ensure the
	// placement row (never a Run/queue/attempt/slot). A replay needs none: no
	// new Run will be created by the deduped commit.
	if replay.ID == uuid.Nil && opts.Prepare != nil {
		if err := opts.Prepare(ctx, in.TenantID, in.SessionID); err != nil {
			return ClientInputCommit{}, err
		}
	}
	payload, err := buildClientInputPayload(ctx, st, in, replay, opts)
	if err != nil {
		return ClientInputCommit{}, err
	}
	// Edge-scoped commit: user.message carries the requestId as its idempotency
	// key and never a fencing token (client input keeps landing during a drain;
	// the next runtime picks it up).
	receipt, err := edge.Commit(ctx, kernel.CommitRequest{
		Scope:      kernel.Scope{TenantID: in.TenantID, SessionID: in.SessionID},
		Kind:       kernel.KindUserMessage,
		RequestID:  in.RequestID,
		Payload:    payload,
		NativeEdge: true,
	})
	if err != nil {
		return ClientInputCommit{}, err
	}
	// The event is the truth; this projection is what the registry's delete/
	// archive guard reads. Writing it after the commit means a crash in between
	// loses only the projection (a retry repairs it; an operator can rebuild it
	// from the ledger), never the selection fact. A failure here fails the
	// request too — the client's idempotent retry re-runs the same write — so a
	// committed binding never silently goes unindexed.
	if err := sessionbinding.New(st).Record(ctx, in.TenantID, in.SessionID, payload, receipt.Seq, receipt.Deduped); err != nil {
		return ClientInputCommit{}, err
	}
	// The committed event is the truth; the submissions row is client-facing
	// bookkeeping kept for the response contract. A row that predates a crash
	// between commit and bookkeeping is repaired here. The commit itself already
	// queued the run in its own transaction (kernel edge commit), so a failure
	// in this bookkeeping can no longer strand the input.
	sub, created, err := st.Submit(ctx, in.TenantID, in.RequestID, in.SessionID, uuid.New())
	if err != nil {
		return ClientInputCommit{}, err
	}
	if sub.Seq == nil {
		if err := st.SetSubmissionStatus(ctx, in.TenantID, in.SessionID, in.RequestID, "committed", receipt.Seq); err != nil {
			return ClientInputCommit{}, err
		}
		sub.Seq = &receipt.Seq
		// The response reports the state the bookkeeping now holds, not the
		// transient "pending" the row was inserted with.
		sub.Status = "committed"
	}
	// The kernel commit created the Run (or a queued successor) in the same
	// transaction as the user.message. No second legacy EnqueueRun path runs
	// here; a replay reuses the existing Run via requestId dedupe.
	return ClientInputCommit{Submission: sub, Created: created}, nil
}

// presentRawJSON reports whether a raw JSON fragment carries a value: an absent
// field and the literal null are both "not present", so a caller copying a
// field never invents a null the source did not have.
func presentRawJSON(raw json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(raw))
	return trimmed != "" && trimmed != "null"
}

// buildClientInputPayload produces the exact payload the kernel dedupe sees. A
// replay reuses the committed event when readable; otherwise it canonicalizes
// the request without the quota check (the quota was measured at the first
// commit). A fresh input runs the full attachment validation.
func buildClientInputPayload(ctx context.Context, st *store.Store, in ClientInput, replay store.Submission, opts ClientInputOptions) (json.RawMessage, error) {
	if replay.ID == uuid.Nil {
		attachments, err := validateInputAttachments(ctx, st, in.TenantID, in.Attachments, opts)
		if err != nil {
			return nil, err
		}
		return marshalClientInputPayload(in, attachments)
	}
	// Replay: canonicalize the request without the quota check (the quota was
	// measured at the first commit) and compare it with the committed payload.
	// Equal means the kernel will dedupe; different means the kernel will (and
	// must) answer key-conflict, which keeps a changed body from being treated as
	// an idempotent retry.
	attachments, err := validateInputAttachments(ctx, st, in.TenantID, in.Attachments, ClientInputOptions{MaxUpload: replayMaxUpload})
	if err != nil {
		return nil, err
	}
	requestPayload, err := marshalClientInputPayload(in, attachments)
	if err != nil {
		return nil, err
	}
	if replay.Seq == nil {
		return requestPayload, nil
	}
	events, err := st.LoadEvents(ctx, in.TenantID, in.SessionID, *replay.Seq-1, 1)
	if err != nil {
		return nil, err
	}
	if len(events) == 1 && events[0].Seq == *replay.Seq {
		if bytes.Equal(events[0].Payload, requestPayload) {
			return events[0].Payload, nil
		}
		return requestPayload, nil
	}
	return requestPayload, nil
}

// stampUserMessagePayload writes the server commit clock (epoch ms) into a
// user.message payload, replacing any timestamp the caller supplied. It is the
// one stamping rule shared by every submission door: POST /input builds its
// payload through marshalClientInputPayload, and POST /events passes its raw
// object payload here before commit.
func stampUserMessagePayload(raw json.RawMessage) (json.RawMessage, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil || doc == nil {
		return nil, errors.New("user.message payload must be a JSON object")
	}
	doc["timestamp"] = json.RawMessage(strconv.FormatInt(time.Now().UnixMilli(), 10))
	return json.Marshal(doc)
}

func marshalClientInputPayload(in ClientInput, attachments json.RawMessage) (json.RawMessage, error) {
	fields := map[string]any{
		"text":      in.Text,
		"requestId": in.RequestID,
	}
	if in.Delivery != "" {
		fields["delivery"] = in.Delivery
	}
	if presentRawJSON(in.Selection) {
		// Verbatim: a RawMessage passes the object through the payload marshal
		// without re-encoding its fields, so the value the client sent is the
		// value in the log.
		fields["selection"] = json.RawMessage(in.Selection)
	}
	if len(attachments) > 0 {
		fields["attachments"] = attachments
	}
	if in.RetryOf != nil {
		fields["retryOf"] = *in.RetryOf
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	return stampUserMessagePayload(raw)
}

// writeInputError maps the shared input commit path's refusals onto the wire: a
// missing session is 404, an external session is 409, and everything else keeps
// the edge/enqueue mappings (unwired kernel 503, kernel rejections, 500).
func writeInputError(w http.ResponseWriter, err error) {
	// Attachment refusals carry their own status and field path: 400 for a
	// malformed/foreign/incomplete reference, 413 for size or storage quota.
	var attachmentErr *attachment.FieldError
	if errors.As(err, &attachmentErr) {
		writeJSON(w, attachmentErr.HTTPStatus(), map[string]any{
			"error": logsafe.Redact(err.Error()),
			"field": attachmentErr.InputField(),
		})
		return
	}
	if quota.WriteError(w, err) {
		// Storage is a 413 that names used/limit; an unresolvable quota is 503.
		// The same helper answers the MCP ui/message path.
		return
	}
	switch {
	case errors.Is(err, sessionstate.ErrStoreUnavailable):
		writeInputCode(w, http.StatusServiceUnavailable, "session_state_unavailable", err.Error())
	case errors.Is(err, sessionstate.ErrSessionFrozen):
		writeInputCode(w, http.StatusConflict, "session_frozen", err.Error())
	case errors.Is(err, sessionstate.ErrSessionArchived):
		writeInputCode(w, http.StatusConflict, "session_archived", err.Error())
	case errors.Is(err, ErrInputExternalSession):
		writeErr(w, http.StatusConflict, err)
	case errors.Is(err, store.ErrNoSession), errors.Is(err, store.ErrExternalSession):
		writeEnqueueError(w, err)
	default:
		writeEdgeError(w, err)
	}
}

// requireWritableSession delegates the archive/freeze decision to the shared
// sessionstate guard. Missing is 404; archived and frozen are distinct 409
// codes with archived taking precedence. The input commit path has its own
// equivalent call; run, event, pending-input, retry and external edges use this
// one so no side door can resume a read-only session.
func (s *Server) requireWritableSession(w http.ResponseWriter, r *http.Request, tenantID, sessionID uuid.UUID) bool {
	if s.cfg.Store == nil {
		writeInputCode(w, http.StatusServiceUnavailable, "session_state_unavailable", sessionstate.ErrStoreUnavailable.Error())
		return false
	}
	err := sessionstate.RequireWritable(r.Context(), s.cfg.Store, tenantID, sessionID)
	switch {
	case err == nil:
		return true
	case errors.Is(err, sessionstate.ErrSessionNotFound):
		writeErr(w, http.StatusNotFound, store.ErrNoSession)
	case errors.Is(err, sessionstate.ErrSessionArchived):
		writeInputCode(w, http.StatusConflict, "session_archived", err.Error())
	case errors.Is(err, sessionstate.ErrSessionFrozen):
		writeInputCode(w, http.StatusConflict, "session_frozen", err.Error())
	default:
		writeErr(w, http.StatusInternalServerError, err)
	}
	return false
}
