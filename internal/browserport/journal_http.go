package browserport

// Caller journal HTTP read surface (change keel-browser-port, design §1/§5).
//
// GET /v1/browser-port/v1/journal/{journalId} is mounted on the same loopback
// edge-bypass surface as POST /v1/browser-port/v1/commands. A GET has no JSON
// body, so the host-signed keel.invocation envelope travels in the
// X-Keel-Invocation header as the envelope object itself (the same JSON the
// sidecar received in `_meta["keel.invocation"]`). The per-process bearer
// secret stays in Authorization, and the loopback Host/peer check is the same.
//
// The handler owns no journal logic: it authenticates the caller and calls
// Journal.ForCaller, which enforces the five-field identity binding, writes
// the browser_port.journal read audit row and fails closed when that audit
// row cannot be written. Errors map to the wire vocabulary: a foreign or
// missing row is not_found, malformed input is invalid_request, and a store
// or audit failure is adapter_unavailable with no entry data released.

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jixoai/keel/internal/plugincontext"
)

// WireJournalPrefix is the caller journal read route prefix. The suffix is
// exactly one journalId path segment.
const WireJournalPrefix = "/v1/browser-port/v1/journal/"

// WireInvocationHeader carries the raw keel.invocation envelope object on the
// GET journal route (a GET has no request body).
const WireInvocationHeader = "X-Keel-Invocation"

// JournalIDFromPath extracts a single journalId segment from the caller
// journal route. Empty, multi-segment and foreign paths are not the route.
func JournalIDFromPath(path string) (string, bool) {
	rest, ok := strings.CutPrefix(path, WireJournalPrefix)
	if !ok || rest == "" || strings.Contains(rest, "/") {
		return "", false
	}
	return rest, true
}

// IsJournalPath reports whether path is the caller journal read route shape
// (the prefix plus exactly one non-empty segment). The edge multiplexer uses it
// so the bypass covers GET journal reads and nothing else.
func IsJournalPath(path string) bool {
	_, ok := JournalIDFromPath(path)
	return ok
}

type journalHTTPResponse struct {
	V       int          `json:"v"`
	Journal JournalEntry `json:"journal"`
}

// ServeJournalHTTP implements GET /v1/browser-port/v1/journal/{journalId}.
func (w *Wire) ServeJournalHTTP(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		rw.Header().Set("Allow", http.MethodGet)
		writeWireFailure(rw, http.StatusMethodNotAllowed, "", &Error{Code: CodeInvalidRequest, Message: "GET is required"})
		return
	}
	journalID, ok := JournalIDFromPath(r.URL.Path)
	if !ok {
		writeWireFailure(rw, http.StatusNotFound, "", &Error{Code: CodeInvalidRequest, Message: "unknown browser port route"})
		return
	}
	if !loopbackRequest(r) {
		writeWireFailure(rw, http.StatusForbidden, "", &Error{Code: CodePolicyDenied, Message: "the browser port is loopback-only"})
		return
	}
	// Secret first, exactly as the command route: a wrong caller must not
	// consume an envelope nonce or learn whether the journal id is well formed.
	if !w.secretMatches(r) {
		writeWireFailure(rw, http.StatusUnauthorized, "", &Error{Code: CodePolicyDenied, Message: "the browser port secret does not verify"})
		return
	}
	if !validJournalToken(journalID, 256) {
		writeWireFailure(rw, http.StatusBadRequest, "", &Error{Code: CodeInvalidRequest, Message: "journalId is required"})
		return
	}
	invocation, failure, status := w.authenticateJournalHeader(r)
	if failure != nil {
		writeWireFailure(rw, status, "", failure)
		return
	}
	journal := w.executorJournal()
	if journal == nil {
		writeWireFailure(rw, wireStatus(CodeAdapterUnavailable), "", &Error{
			Code:      CodeAdapterUnavailable,
			Message:   "the browser port journal is not configured",
			Retryable: false,
		})
		return
	}
	entry, err := journal.ForCaller(r.Context(), invocation, journalID)
	if err != nil {
		writeJournalHTTPFailure(rw, err)
		return
	}
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	rw.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(rw).Encode(journalHTTPResponse{V: WireVersion, Journal: entry})
}

// authenticateJournalHeader verifies the header-carried envelope through the
// read-only wire authentication path: structure, signature, expiry, audience,
// permissions and the Bot-owned five-field binding, without consuming the
// nonce. The sidecar's command POST consumed the nonce for this invocation, so
// requiring liveness here would make the row it just journalled unreadable; the
// command route itself stays single-use.
func (w *Wire) authenticateJournalHeader(r *http.Request) (Invocation, *Error, int) {
	values := r.Header.Values(WireInvocationHeader)
	if len(values) != 1 {
		return Invocation{}, &Error{Code: CodePolicyDenied, Message: "the invocation envelope is missing"}, http.StatusUnauthorized
	}
	raw := strings.TrimSpace(values[0])
	if raw == "" || len(raw) > plugincontext.MaxTokenBytes {
		return Invocation{}, &Error{Code: CodePolicyDenied, Message: "the invocation envelope is malformed"}, http.StatusUnauthorized
	}
	wrapper, err := json.Marshal(map[string]json.RawMessage{plugincontext.EnvelopeKey: json.RawMessage(raw)})
	if err != nil {
		return Invocation{}, &Error{Code: CodePolicyDenied, Message: "the invocation envelope is malformed"}, http.StatusUnauthorized
	}
	return w.authenticateReadOnly(wireRequest{Invocation: wrapper})
}

func (w *Wire) executorJournal() *Journal {
	if w == nil || w.executor == nil {
		return nil
	}
	return w.executor.journal
}

func writeJournalHTTPFailure(rw http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrJournalNotFound):
		writeWireFailure(rw, http.StatusNotFound, "", &Error{Code: CodeNotFound, Message: "the journal entry was not found"})
	case errors.Is(err, ErrJournalRequest):
		writeWireFailure(rw, http.StatusBadRequest, "", &Error{Code: CodeInvalidRequest, Message: "the journal request is invalid"})
	default:
		writeWireFailure(rw, wireStatus(CodeAdapterUnavailable), "", &Error{
			Code:      CodeAdapterUnavailable,
			Message:   "the browser port journal is unavailable",
			Retryable: false,
		})
	}
}
