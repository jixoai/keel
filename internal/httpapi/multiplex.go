package httpapi

// Tenant-wide multiplexed event stream (jixoai/keel#523).
//
// GET /v1/events/stream?sessions=<id1>,<id2>,…&after=<cursor>
//
// One SSE connection carries committed events from many sessions of the same
// tenant. Each frame names its session and per-session seq, so a client can
// derive edges for a whole grid without one reconnect loop per cell.
//
// The per-session stream remains the authority for replay and for token-level
// partials. This endpoint adds:
//
//   - an opaque base64url JSON cursor {"<sessionId>": <seq>, …}; omitting it
//     means "live only" (each session starts at its current tip);
//   - flow frames `event: flow` whose data is the committed event plus
//     sessionId/seq/ts;
//   - id-less lag frames when a slow client cannot keep up: the client replays
//     the named gap through GET /v1/sessions/{id}/events?after=;
//   - optional `?partials=1` forwarding of the session partial channel, still
//     id-less, with the sessionId added.
//
// Committed events are never dropped silently: a dropped frame is always
// followed by a lag frame naming the exact seq range to replay. Transient
// partials remain droppable by contract.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accessgate"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
)

const (
	// muxMaxSessions bounds one connection's fan-out. It is far above the 50
	// cells the Void grid needs while keeping the per-connection goroutine and
	// query budget bounded.
	muxMaxSessions = 64
	// muxEmitBuffer is the connection-level queue. A full queue turns into a
	// lag frame for that session, never into a silent drop.
	muxEmitBuffer = 64
	// muxPageSize mirrors the per-session SSE backlog page.
	muxPageSize = 200
	// muxHeartbeat is the comment frame interval and also the maximum time the
	// client may see no bytes on an idle multiplexed stream.
	muxHeartbeat = 15 * time.Second
	// muxCursorMaxBytes bounds the opaque cursor document.
	muxCursorMaxBytes = 16 << 10
)

// muxFrame is one already-rendered SSE frame. id is empty for id-less frames
// (lag, partial, heartbeat), which therefore never move a client cursor.
type muxFrame struct {
	id    string
	event string
	data  string
}

type muxSub struct {
	sessionID uuid.UUID
	after     int64
	wake      <-chan struct{}
	cancel    func()
}

// streamMultiplexedEvents serves GET /v1/events/stream.
func (s *Server) streamMultiplexedEvents(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, errors.New("X-Tenant-ID is required"))
		return
	}
	sessionIDs, err := parseMuxSessions(r.URL.Query()["sessions"])
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if len(sessionIDs) == 0 {
		writeErr(w, http.StatusBadRequest, errors.New("sessions is required"))
		return
	}
	if len(sessionIDs) > muxMaxSessions {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("too many sessions: %d (max %d)", len(sessionIDs), muxMaxSessions))
		return
	}
	after, hasAfter, err := parseMuxCursor(r.URL.Query().Get("after"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if s.cfg.Events == nil || s.cfg.Store == nil || s.cfg.Hub == nil {
		writeErr(w, http.StatusServiceUnavailable, errKernelUnwired)
		return
	}

	// Authorization and existence are resolved before any SSE header is
	// written, exactly like the per-session stream: a foreign or missing
	// session is a 404, never an endless 200 with an empty body.
	if s.cfg.Access != nil {
		principal, err := s.cfg.Access.Principal(r.Context(), tenantID)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, errors.New("authentication required"))
			return
		}
		for _, sessionID := range sessionIDs {
			decision, err := s.cfg.Access.Authorize(r.Context(), principal, access.KeySessionRead, access.Resource{
				TenantID: tenantID, Type: "session", ID: sessionID.String(),
			})
			if err != nil {
				writeErr(w, http.StatusInternalServerError, errors.New("authorization is unavailable"))
				return
			}
			if decision.Denied() {
				accessgate.WriteDenied(w, decision)
				return
			}
		}
	}
	for _, sessionID := range sessionIDs {
		if _, err := s.cfg.Events.LoadEvents(r.Context(),
			kernel.Scope{TenantID: tenantID, SessionID: sessionID}, 0, 1); err != nil {
			writeEdgeError(w, err)
			return
		}
	}

	if !s.cfg.Admitter.Allow() {
		delay := s.cfg.Admitter.Delay() / 1000
		if delay < 1 {
			delay = 1
		}
		w.Header().Set("Retry-After", fmt.Sprintf("%d", delay))
		writeErr(w, http.StatusTooManyRequests, errors.New("too many new streams"))
		return
	}
	release, ok := s.cfg.Scheduler.AcquireControl()
	if !ok {
		s.cfg.Metrics.AdmissionReject.Add(1)
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusTooManyRequests, errors.New("control stream capacity exhausted"))
		return
	}
	defer release()
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, errors.New("streaming unsupported"))
		return
	}

	// Subscribe first, then resolve each session's start point. A commit in
	// between is either included by the load or signalled by the coalescing
	// wake, so no committed frame can be missed.
	subs := make([]muxSub, 0, len(sessionIDs))
	cleanup := func() {
		for i := range subs {
			if subs[i].cancel != nil {
				subs[i].cancel()
			}
		}
	}
	defer cleanup()
	for _, sessionID := range sessionIDs {
		wake, cancel := s.cfg.Hub.Subscribe(tenantID, sessionID)
		subs = append(subs, muxSub{sessionID: sessionID, wake: wake, cancel: cancel})
	}
	for i := range subs {
		if hasAfter {
			if seq, present := after[subs[i].sessionID]; present {
				subs[i].after = seq
				continue
			}
		}
		latest, err := s.cfg.Store.LatestEventSeq(r.Context(), tenantID, subs[i].sessionID)
		if err != nil {
			writeEdgeError(w, err)
			return
		}
		subs[i].after = latest
	}

	s.cfg.Metrics.StreamsActive.Add(1)
	defer s.cfg.Metrics.StreamsActive.Add(-1)
	s.cfg.Metrics.StreamsTotal.Add(1)

	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	rc := http.NewResponseController(w)
	ctx, cancelAll := context.WithCancel(r.Context())
	defer cancelAll()

	// Device presence is optional and per named session: the management view
	// should see the device online for each grid cell this stream covers.
	releases := make([]func(), 0, len(subs))
	for _, sub := range subs {
		if releaseDevice := s.registerStreamDevice(r, tenantID, sub.sessionID); releaseDevice != nil {
			releases = append(releases, releaseDevice)
		}
	}
	defer func() {
		for _, releaseDevice := range releases {
			releaseDevice()
		}
	}()

	frames := make(chan muxFrame, muxEmitBuffer)

	var wg sync.WaitGroup
	now := func() time.Time { return time.Now().UTC() }
	for _, sub := range subs {
		sub := sub
		wg.Add(1)
		go func() {
			defer wg.Done()
			pumpSessionEvents(ctx, muxPump{
				tenantID:  tenantID,
				sessionID: sub.sessionID,
				after:     sub.after,
				wake:      sub.wake,
				fallback:  muxFallback(s),
				emit:      frames,
				now:       now,
				load: func(ctx context.Context, tenantID, sessionID uuid.UUID, after int64, limit int) ([]store.Event, error) {
					return s.cfg.Store.LoadEvents(ctx, tenantID, sessionID, after, limit)
				},
			})
		}()
	}

	wantPartials := r.URL.Query().Get("partials") == "1" && s.cfg.Partials != nil
	if wantPartials {
		for _, sub := range subs {
			sub := sub
			wg.Add(1)
			go func() {
				defer wg.Done()
				s.pumpSessionPartials(ctx, tenantID, sub.sessionID, frames)
			}()
		}
	}

	var drainDone <-chan struct{}
	if s.cfg.Drain != nil {
		drainDone = s.cfg.Drain.Done()
	}
	heartbeat := time.NewTicker(muxHeartbeat)
	defer heartbeat.Stop()

	writeFrame := func(frame muxFrame) bool {
		var b strings.Builder
		if frame.id != "" {
			b.WriteString("id: ")
			b.WriteString(frame.id)
			b.WriteByte('\n')
		}
		b.WriteString("event: ")
		b.WriteString(frame.event)
		b.WriteString("\ndata: ")
		b.WriteString(frame.data)
		b.WriteString("\n\n")
		if err := setWriteDeadline(rc, 10*time.Second); err != nil {
			s.cfg.Logger.Warn("multiplexed sse deadline", "err", err)
			return false
		}
		if _, err := io.WriteString(w, b.String()); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	for {
		select {
		case <-ctx.Done():
			cancelAll()
			wg.Wait()
			return
		case <-drainDone:
			writeFrame(muxFrame{event: "drain", data: `{"reason":"server draining"}`})
			cancelAll()
			wg.Wait()
			return
		case frame := <-frames:
			if !writeFrame(frame) {
				cancelAll()
				wg.Wait()
				return
			}
		case <-heartbeat.C:
			if err := setWriteDeadline(rc, 10*time.Second); err != nil {
				cancelAll()
				wg.Wait()
				return
			}
			if _, err := io.WriteString(w, ": heartbeat\n\n"); err != nil {
				cancelAll()
				wg.Wait()
				return
			}
			flusher.Flush()
		}
	}
}

// muxPump is one session's reader. It is a value (not a pointer) so tests can
// drive it without an HTTP surface.
type muxPump struct {
	tenantID  uuid.UUID
	sessionID uuid.UUID
	after     int64
	wake      <-chan struct{}
	fallback  time.Duration
	emit      chan<- muxFrame
	now       func() time.Time
	load      func(ctx context.Context, tenantID, sessionID uuid.UUID, after int64, limit int) ([]store.Event, error)
}

// pumpSessionEvents loads committed events after the cursor and writes flow
// frames. If the connection queue is full, it stops queueing this page's
// remaining frames and emits one lag frame naming the gap; the client replays
// through the per-session endpoint.
func pumpSessionEvents(ctx context.Context, p muxPump) {
	fallback := time.NewTimer(p.fallback)
	defer fallback.Stop()
	for {
		events, err := p.load(ctx, p.tenantID, p.sessionID, p.after, muxPageSize)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(250 * time.Millisecond):
			}
			continue
		}
		var lagFrom, lagTo int64
		inLag := false
		for _, event := range events {
			// The cursor always advances, queued or lagged: replay resumes
			// exactly after the last fact the client was told about.
			p.after = event.Seq
			if inLag {
				lagTo = event.Seq
				continue
			}
			select {
			case p.emit <- newFlowFrameForSession(p.sessionID, event, p.now()):
			default:
				inLag = true
				lagFrom = event.Seq
				lagTo = event.Seq
			}
		}
		if inLag {
			select {
			case p.emit <- newLagFrame(p.sessionID, lagFrom, lagTo):
			case <-ctx.Done():
				return
			}
		}
		// A full page means there may be more backlog; keep reading without
		// waiting for a wake. A lagged page also continues immediately.
		if len(events) == muxPageSize {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-p.wake:
		case <-fallback.C:
		}
		if !fallback.Stop() {
			select {
			case <-fallback.C:
			default:
			}
		}
		fallback.Reset(p.fallback)
	}
}

func muxFallback(s *Server) time.Duration {
	if s.cfg.Hub != nil && s.cfg.Hub.LocalWakeups() {
		return 30 * time.Second
	}
	return 5 * time.Second
}

// pumpSessionPartials forwards token-level frames for one session. Frames are
// advisory and droppable; each carries the sessionId so a multiplexed client
// can route it.
func (s *Server) pumpSessionPartials(ctx context.Context, tenantID, sessionID uuid.UUID, emit chan<- muxFrame) {
	ch, cancel := s.cfg.Partials.SubscribePartials(tenantID, sessionID)
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return
		case frame, ok := <-ch:
			if !ok {
				return
			}
			data, err := muxPartialData(sessionID, frame.Data)
			if err != nil {
				continue
			}
			select {
			case emit <- muxFrame{event: frame.Event, data: data}:
			default:
				// Slow client: a partial is advisory by contract.
			}
		}
	}
}

// muxPartialData adds sessionId to a partial document without disturbing its
// existing fields (type, delta, toolCallId, progress, ...).
func muxPartialData(sessionID uuid.UUID, raw []byte) (string, error) {
	var body map[string]json.RawMessage
	if err := json.Unmarshal(raw, &body); err != nil {
		return "", err
	}
	encodedID, err := json.Marshal(sessionID.String())
	if err != nil {
		return "", err
	}
	body["sessionId"] = encodedID
	out, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func newFlowFrameForSession(sessionID uuid.UUID, event store.Event, now time.Time) muxFrame {
	data, err := json.Marshal(struct {
		SessionID string          `json:"sessionId"`
		Seq       int64           `json:"seq"`
		Kind      string          `json:"kind"`
		TS        int64           `json:"ts"`
		Payload   json.RawMessage `json:"payload"`
	}{
		SessionID: sessionID.String(),
		Seq:       event.Seq,
		Kind:      event.Kind,
		TS:        now.UnixMilli(),
		Payload:   event.Payload,
	})
	if err != nil {
		return muxFrame{event: "lag", data: fmt.Sprintf(`{"sessionId":%q,"fromSeq":%d,"toSeq":%d}`, sessionID.String(), event.Seq, event.Seq)}
	}
	id, err := json.Marshal(struct {
		SessionID string `json:"sessionId"`
		Seq       int64  `json:"seq"`
	}{SessionID: sessionID.String(), Seq: event.Seq})
	if err != nil {
		return muxFrame{event: "flow", data: string(data)}
	}
	return muxFrame{id: base64.RawURLEncoding.EncodeToString(id), event: "flow", data: string(data)}
}

func newLagFrame(sessionID uuid.UUID, fromSeq, toSeq int64) muxFrame {
	data := fmt.Sprintf(`{"sessionId":%q,"fromSeq":%d,"toSeq":%d}`, sessionID.String(), fromSeq, toSeq)
	return muxFrame{event: "lag", data: data}
}

// parseMuxSessions accepts repeated sessions=a&sessions=b and comma-separated
// values. Order is preserved after de-duplication so tests and clients see a
// stable mapping.
func parseMuxSessions(values []string) ([]uuid.UUID, error) {
	seen := make(map[uuid.UUID]bool)
	out := make([]uuid.UUID, 0, len(values))
	for _, value := range values {
		for _, raw := range strings.Split(value, ",") {
			raw = strings.TrimSpace(raw)
			if raw == "" {
				continue
			}
			id, err := uuid.Parse(raw)
			if err != nil {
				return nil, fmt.Errorf("bad session id %q: %w", raw, err)
			}
			if seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, id)
		}
	}
	// Stable order is documented: a client can rely on cursor keys, not
	// position, but deterministic output keeps logs and tests readable.
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out, nil
}

// parseMuxCursor decodes the opaque base64url JSON map. Both raw-url and
// padded-url encodings are accepted (a client that used standard padding must
// not be rejected for a cosmetic difference).
func parseMuxCursor(raw string) (map[uuid.UUID]int64, bool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, false, nil
	}
	if len(raw) > muxCursorMaxBytes {
		return nil, false, errors.New("after cursor is too large")
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		decoded, err = base64.URLEncoding.DecodeString(raw)
	}
	if err != nil {
		return nil, false, fmt.Errorf("bad after cursor: %w", err)
	}
	var document map[string]int64
	if err := json.Unmarshal(decoded, &document); err != nil {
		return nil, false, fmt.Errorf("bad after cursor: %w", err)
	}
	out := make(map[uuid.UUID]int64, len(document))
	for key, seq := range document {
		id, err := uuid.Parse(key)
		if err != nil {
			return nil, false, fmt.Errorf("bad after cursor session %q: %w", key, err)
		}
		if seq < 0 {
			return nil, false, fmt.Errorf("bad after cursor seq for %s: %d", key, seq)
		}
		out[id] = seq
	}
	return out, true, nil
}
