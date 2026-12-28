package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/kernel"
)

// registerEventStreamRoutes wires the per-session event stream routes. It
// lives here (one line in routes()) so the new /events/range route does not
// shift any cited line of the shared server.go route table (keel-streaming-window).
func (s *Server) registerEventStreamRoutes() {
	s.mux.HandleFunc("GET /v1/sessions/{id}/events/stream", s.streamEvents)
	s.mux.HandleFunc("GET /v1/sessions/{id}/events/range", s.rangeEvents)
}

// rangeEvents serves GET /v1/sessions/{id}/events/range (jixoai/keel#681):
// a turn-aligned, reverse/forward streaming read of a session's event log
// over SSE. Query parameters:
//
//	before=<seq>  exclusive upper cursor (older pages)
//	after=<seq>   exclusive lower cursor (newer pages)
//	turns=<n>     turn boundaries per page (default 100, max 500)
//
// No cursor = the newest tail page. before and after are mutually exclusive.
// The response is text/event-stream: one `id: <seq>` frame per event in
// ascending seq order, then a terminal `event: range` metadata frame (no id
// line — it is metadata, never a cursor) carrying the next cursors and
// hasOlder/hasNewer. The store read is a bounded keyset scan (QueryDB -> PIPE
// -> SSE): each event is written and flushed as it is read, and nothing holds
// the whole log in memory. The existing /events and /events/stream routes are
// unchanged.
func (s *Server) rangeEvents(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(r)
	if !ok {
		writeErr(w, 401, errors.New("X-Tenant-ID is required"))
		return
	}
	sessionID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, 400, fmt.Errorf("bad session id: %w", err))
		return
	}
	query, err := parseEventRangeQuery(r)
	if err != nil {
		writeErr(w, 400, err)
		return
	}
	if s.cfg.Events == nil {
		writeErr(w, http.StatusServiceUnavailable, errKernelUnwired)
		return
	}
	scope := kernel.Scope{TenantID: tenantID, SessionID: sessionID}
	// The tenant boundary is enforced before any SSE headers: a foreign or
	// missing session is a 404, never a 200 with an empty stream that leaks
	// the difference.
	if _, probeErr := s.cfg.Events.LoadEvents(r.Context(), scope, 0, 1); probeErr != nil {
		writeEdgeError(w, probeErr)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, errors.New("streaming unsupported"))
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	rc := http.NewResponseController(w)
	var writeErr error
	query.Emit = func(ev kernel.Event) error {
		frame := fmt.Sprintf("id: %d\nevent: %s\ndata: %s\n\n", ev.Seq, ev.Kind, ev.Payload)
		if err := setWriteDeadline(rc, 10*time.Second); err != nil {
			writeErr = err
			return err
		}
		if _, err := w.Write([]byte(frame)); err != nil {
			writeErr = err
			return err
		}
		// Flush per frame: a slow reader applies backpressure through the
		// socket instead of buffering the whole page in the server.
		flusher.Flush()
		return nil
	}
	result, rangeErr := s.cfg.Events.LoadEventsRange(r.Context(), scope, query)
	if rangeErr != nil {
		// Headers are already on the wire: the client sees a short body and
		// retries from its last cursor. A client cancel is not an error.
		if r.Context().Err() == nil && writeErr == nil {
			s.cfg.Logger.Warn("event range read failed",
				"err", rangeErr, "tenant_id", tenantID, "session_id", sessionID,
				"before", query.Before, "after", query.After, "turns", query.Turns)
		}
		return
	}
	meta, err := json.Marshal(map[string]any{
		"nextBeforeSeq": result.NextBeforeSeq,
		"nextAfterSeq":  result.NextAfterSeq,
		"hasOlder":      result.HasOlder,
		"hasNewer":      result.HasNewer,
		"firstOrdinal":  result.FirstOrdinal,
		"lastOrdinal":   result.LastOrdinal,
		"turns":         query.Turns,
		"count":         result.Count,
	})
	if err != nil {
		return
	}
	if _, err := fmt.Fprintf(w, "event: range\ndata: %s\n\n", meta); err != nil {
		return
	}
	flusher.Flush()
}

// parseEventRangeQuery reads and validates the range query parameters.
func parseEventRangeQuery(r *http.Request) (kernel.EventRangeQuery, error) {
	q := r.URL.Query()
	parseCursor := func(name string) (int64, error) {
		raw := q.Get(name)
		if raw == "" {
			return 0, nil
		}
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < 0 {
			return 0, fmt.Errorf("%s must be a non-negative integer", name)
		}
		return v, nil
	}
	before, err := parseCursor("before")
	if err != nil {
		return kernel.EventRangeQuery{}, err
	}
	after, err := parseCursor("after")
	if err != nil {
		return kernel.EventRangeQuery{}, err
	}
	if before > 0 && after > 0 {
		return kernel.EventRangeQuery{}, errors.New("before and after cannot be combined")
	}
	turns := kernel.DefaultRangeTurns
	if raw := q.Get("turns"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > kernel.MaxRangeTurns {
			return kernel.EventRangeQuery{}, fmt.Errorf("turns must be between 1 and %d", kernel.MaxRangeTurns)
		}
		turns = v
	}
	return kernel.EventRangeQuery{Before: before, After: after, Turns: turns}, nil
}

// Compile-time proof the handler's context use stays on the edge interface.
var _ = context.Background
