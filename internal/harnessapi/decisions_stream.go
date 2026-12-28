package harnessapi

// Decision event stream (change keel-decision-events).
//
// Decisions are product-layer state, not kernel event kinds, so the kernel SSE
// stream never carries them. This endpoint gives a session one server push for
// the decision journal:
//
//   - a fresh connection receives one decisions.snapshot frame (the durable
//     list, same shape as GET /v1/sessions/{id}/decisions), with no id: line;
//   - every later transition is a decision.* frame whose id is
//     "<epoch>:<seq>". Last-Event-ID resumes the same epoch from the broker's
//     ring; an unknown epoch or an evicted cursor gets a fresh snapshot
//     (replacement state, never a duplicate event);
//   - timeout and cancel are emitted where they persist, so no client has to
//     poll the journal to observe them.
//
// The frame format is the kernel's: id/event/data lines and a heartbeat comment.
// The kernel stream itself is untouched, so its cursor semantics do not change.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/policyconsent"
)

const (
	decisionStreamHeartbeat   = 15 * time.Second
	decisionStreamWriteWindow = 10 * time.Second
	// decisionStreamRetryMS is the reconnect hint. A reconnect with the last
	// event id resumes exactly; a fresh one re-snapshots.
	decisionStreamRetryMS = 2000
)

// parseDecisionStreamCursor reads "id: <epoch>:<seq>" from Last-Event-ID. A
// malformed value is not fatal: it falls back to a fresh snapshot, the same
// honest answer as an unknown epoch (state, not a fabricated replay point).
func parseDecisionStreamCursor(raw string) *harnessext.DecisionStreamCursor {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	cut := strings.LastIndexByte(raw, ':')
	if cut <= 0 || cut == len(raw)-1 {
		return nil
	}
	seq, err := strconv.ParseInt(raw[cut+1:], 10, 64)
	if err != nil || seq < 0 {
		return nil
	}
	epoch := strings.TrimSpace(raw[:cut])
	if epoch == "" {
		return nil
	}
	return &harnessext.DecisionStreamCursor{Epoch: epoch, Seq: seq}
}

// streamDecisions implements GET /v1/sessions/{id}/decisions/stream.
func (s *Server) streamDecisions(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	sessionID, ok := sessionFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.Decisions == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("decisions are not wired"))
		return
	}
	// Policy approval decisions live in a tenant-derived namespace outside the
	// session stream: the generic SSE route must never snapshot or subscribe to
	// it (they are read only through /v1/policy-approvals/{decisionId}).
	if s.refusePolicyApprovalSession(w, tenantID, sessionID, "policy approval decisions are managed through /v1/policy-approvals/{decisionId}") {
		return
	}
	// The same tenant/session boundary as the kernel stream: a foreign or
	// missing session is 404 before any SSE headers are written.
	if !s.requireSession(w, r, tenantID, sessionID) {
		return
	}
	// Observation is a session read. A read-only embed can follow approvals; the
	// write routes stay closed to it.
	if !s.authorizeSessionResource(w, r, tenantID, sessionID, access.KeySessionRead) {
		return
	}
	if _, ok := w.(http.Flusher); !ok {
		writeErr(w, http.StatusInternalServerError, errors.New("streaming unsupported"))
		return
	}

	cursor := parseDecisionStreamCursor(r.Header.Get("Last-Event-ID"))
	subscribe := s.decisionStreamSubscribe
	if subscribe == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("decisions are not wired"))
		return
	}
	sub, err := subscribe(r.Context(), tenantID, sessionID, cursor)
	if err != nil {
		switch {
		case errors.Is(err, harnessext.ErrDecisionStreamSaturated):
			w.Header().Set("Retry-After", "5")
			writeErr(w, http.StatusServiceUnavailable, err)
		case errors.Is(err, harnessext.ErrDecisionBrokerClosed):
			writeErr(w, http.StatusServiceUnavailable, err)
		default:
			writeErr(w, http.StatusInternalServerError, err)
		}
		return
	}
	defer func() {
		// The resubscribe path must not assign nil to sub; this guard is
		// belt-and-braces for a future early return.
		if sub != nil {
			sub.Close()
		}
	}()

	rc := http.NewResponseController(w)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if err := rc.Flush(); err != nil {
		return
	}
	if _, err := fmt.Fprintf(w, "retry: %d\n\n", decisionStreamRetryMS); err != nil {
		return
	}
	if err := rc.Flush(); err != nil {
		return
	}

	heartbeat := time.NewTicker(decisionStreamHeartbeat)
	defer heartbeat.Stop()

	for {
		// The subscription is registered before its snapshot is read, so every
		// transition is either in the snapshot or queued on the live channel.
		// A transition reflected in both is skipped: the snapshot row and the
		// event carry the same per-decision journal seq.
		snapshotSeqs := make(map[string]int64)
		if sub.HasSnapshot() {
			snapshot := sub.Snapshot()
			visible := make([]harnessext.Decision, 0, len(snapshot))
			for _, decision := range snapshot {
				if policyconsent.IsDecisionKind(decision.Kind) {
					continue
				}
				snapshotSeqs[decision.DecisionID] = decision.Seq
				visible = append(visible, decision)
			}
			if err := s.writeDecisionSnapshot(w, rc, sub, visible); err != nil {
				return
			}
		} else {
			for _, event := range sub.Replay() {
				if policyconsent.IsDecisionKind(event.Decision.Kind) {
					continue
				}
				if err := s.writeDecisionEvent(w, rc, sub.Epoch(), event); err != nil {
					return
				}
			}
		}

		overflowed := false
		for !overflowed {
			select {
			case <-r.Context().Done():
				return
			case <-heartbeat.C:
				if err := writeDecisionStreamFrame(w, rc, ": heartbeat\n\n"); err != nil {
					return
				}
			case event, ok := <-sub.Events():
				if !ok {
					// The broker dropped a subscriber that could not keep up.
					// Resynchronize from replacement state on the same
					// connection; no transition is lost, only coalesced.
					overflowed = true
					break
				}
				if policyconsent.IsDecisionKind(event.Decision.Kind) {
					continue
				}
				if seq, seen := snapshotSeqs[event.Decision.DecisionID]; seen && event.Decision.Seq <= seq {
					continue
				}
				if err := s.writeDecisionEvent(w, rc, sub.Epoch(), event); err != nil {
					return
				}
			}
		}
		if !overflowed {
			return
		}
		sub.Close()
		next, err := subscribe(r.Context(), tenantID, sessionID, nil)
		if err != nil {
			// Headers are already sent; returning closes the connection and the
			// client reconnects with its last id. Keep sub non-nil for the
			// deferred Close.
			return
		}
		sub = next
	}
}

// writeDecisionSnapshot writes the replacement state. It has no id: line on
// purpose: a snapshot is not an event and must never advance Last-Event-ID. It
// also carries no seq: the snapshot is state, and only event frames have a
// cursor.
func (s *Server) writeDecisionSnapshot(w http.ResponseWriter, rc *http.ResponseController, sub *harnessext.DecisionStreamSubscription, decisions []harnessext.Decision) error {
	raw, err := json.Marshal(map[string]any{
		"decisions": decisions,
		"epoch":     sub.Epoch(),
	})
	if err != nil {
		return err
	}
	return writeDecisionStreamFrame(w, rc, fmt.Sprintf("event: decisions.snapshot\ndata: %s\n\n", raw))
}

// writeDecisionEvent writes one named transition. The data repeats the fields a
// renderer needs (decisionId/status/deadline/answer/paused plus the question's
// prompt/options) and carries the complete decision (without its journal) for
// callers that want the same shape as the list endpoint.
func (s *Server) writeDecisionEvent(w http.ResponseWriter, rc *http.ResponseController, epoch string, event harnessext.DecisionStreamEvent) error {
	data := map[string]any{
		"type":          event.Type,
		"seq":           event.Seq,
		"at":            event.At,
		"decisionId":    event.Decision.DecisionID,
		"status":        event.Decision.Status,
		"paused":        event.Decision.Paused,
		"deadline":      event.Decision.Deadline,
		"kind":          event.Decision.Kind,
		"prompt":        event.Decision.Prompt,
		"options":       event.Decision.Options,
		"allowFreeText": event.Decision.AllowFreeText,
		"skipAllowed":   event.Decision.SkipAllowed,
		"remaining":     event.Decision.Remaining,
		// The masking marker is a render fact: repeat it top-level beside
		// allowFreeText, and the embedded decision carries it too.
		"sensitive": event.Decision.Sensitive,
		"decision":  event.Decision,
	}
	if len(event.Decision.Questions) > 0 {
		data["questions"] = event.Decision.Questions
	}
	if len(event.Decision.Answers) > 0 {
		data["answers"] = event.Decision.Answers
	}
	if event.Decision.RequestID != "" {
		data["requestId"] = event.Decision.RequestID
	}
	if event.Decision.PausedAt != nil {
		data["pausedAt"] = event.Decision.PausedAt
	}
	if event.Answer != nil {
		data["answer"] = event.Answer
	} else if event.Decision.Answer != nil {
		data["answer"] = event.Decision.Answer
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	frame := fmt.Sprintf("id: %s:%d\nevent: decision.%s\ndata: %s\n\n", epoch, event.Seq, event.Type, raw)
	return writeDecisionStreamFrame(w, rc, frame)
}

// writeDecisionStreamFrame bounds one write and flushes it so a proxy cannot
// buffer the stream into uselessness.
func writeDecisionStreamFrame(w http.ResponseWriter, rc *http.ResponseController, frame string) error {
	if err := rc.SetWriteDeadline(time.Now().Add(decisionStreamWriteWindow)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	if _, err := fmt.Fprint(w, frame); err != nil {
		return err
	}
	return rc.Flush()
}
