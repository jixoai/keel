package httpapi

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/store"
)

// Hub fans out "this session has new events" wakeups to SSE subscribers. It is
// a cache, not durable state: if the process dies, subscribers reconnect with
// Last-Event-ID and re-read from the events table.
//
// One dedicated pgx connection listens on a single NOTIFY channel; the trigger
// payload names the session. Subscribers then run a keyset query for the events
// they are missing, so a dropped notification only delays delivery until the
// next heartbeat. On embedded SQLite there is no LISTEN connection: the store's
// commit-time in-process bus is the primary wakeup for local appends, and the
// store's per-tenant PRAGMA data_version probes publish the same signal for
// another process's commits. The subscriber channel is the same coalescing
// signal in every mode.
type Hub struct {
	store *store.Store
	log   *slog.Logger
	local bool

	mu   sync.Mutex
	subs map[string]map[*subscriber]struct{}

	// presence is the live SSE device registry (change keel-notify-devices,
	// #349 stage 2). It is a process-local cache, never durable state: one
	// entry per (tenant, account, device, session) with the number of open
	// streams. The delivery path reads the session-scoped view to decide
	// whether a device is already connected for this notification; the
	// management read face uses the session-agnostic view. A separate mutex
	// keeps presence lookups off the subscriber wakeup path.
	presenceMu sync.Mutex
	presence   map[presenceKey]int
}

type subscriber struct {
	ch chan struct{}
}

// presenceKey identifies one live device stream. sessionID is part of the key
// because "online" has two meanings (design §2.1):
//
//   - DeviceOnline (management) cares about any live session;
//   - DeviceOnlineForSession (delivery) cares only about this notification's
//     session, so a device connected elsewhere does not suppress the push.
type presenceKey struct {
	tenantID  uuid.UUID
	accountID uuid.UUID
	deviceID  string
	sessionID uuid.UUID
}

// NewHub builds a hub over the store.
func NewHub(s *store.Store, log *slog.Logger) *Hub {
	local := s != nil && s.Backend() == store.BackendSQLite
	return &Hub{
		store: s, log: log, local: local,
		subs:     make(map[string]map[*subscriber]struct{}),
		presence: make(map[presenceKey]int),
	}
}

// RegisterDevice records one live SSE stream for a device and returns its
// release closure. The registration is reference-counted: a device with two
// open streams stays online until the last release. The returned closure is
// idempotent, so a deferred release and an explicit one cannot decrement the
// count twice.
//
// An empty device id is not registered and yields a no-op release: a
// connection that cannot name its subscription must not make any device look
// online (design §2.2, the conservative direction).
func (h *Hub) RegisterDevice(tenantID, accountID, sessionID uuid.UUID, deviceID string) func() {
	noop := func() {}
	if h == nil || deviceID == "" || tenantID == uuid.Nil || accountID == uuid.Nil || sessionID == uuid.Nil {
		return noop
	}
	k := presenceKey{tenantID: tenantID, accountID: accountID, deviceID: deviceID, sessionID: sessionID}
	h.presenceMu.Lock()
	if h.presence == nil {
		h.presence = make(map[presenceKey]int)
	}
	h.presence[k]++
	h.presenceMu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			h.presenceMu.Lock()
			defer h.presenceMu.Unlock()
			if refs := h.presence[k]; refs <= 1 {
				delete(h.presence, k)
			} else {
				h.presence[k] = refs - 1
			}
		})
	}
}

// DeviceOnline reports whether the account's device has at least one live SSE
// stream in any session. It answers the management list; it must not be used
// for delivery, where a stream for another session does not make the device
// online for this notification (use DeviceOnlineForSession).
func (h *Hub) DeviceOnline(tenantID, accountID uuid.UUID, deviceID string) bool {
	if h == nil || deviceID == "" {
		return false
	}
	h.presenceMu.Lock()
	defer h.presenceMu.Unlock()
	for k, refs := range h.presence {
		if refs > 0 && k.tenantID == tenantID && k.accountID == accountID && k.deviceID == deviceID {
			return true
		}
	}
	return false
}

// DeviceOnlineForSession reports whether the device has a live SSE stream for
// exactly this session. This is the delivery-time reading: a device connected
// to a different session is offline for this notification, because skipping
// its push would lose the notification.
func (h *Hub) DeviceOnlineForSession(tenantID, accountID, sessionID uuid.UUID, deviceID string) bool {
	if h == nil || deviceID == "" {
		return false
	}
	h.presenceMu.Lock()
	defer h.presenceMu.Unlock()
	for k, refs := range h.presence {
		if refs > 0 && k.tenantID == tenantID && k.accountID == accountID &&
			k.deviceID == deviceID && k.sessionID == sessionID {
			return true
		}
	}
	return false
}

// LocalWakeups reports whether wakeups come from the in-process SQLite event
// bus rather than a database LISTEN connection.
func (h *Hub) LocalWakeups() bool { return h != nil && h.local }

func key(tenantID, sessionID uuid.UUID) string {
	return tenantID.String() + ":" + sessionID.String()
}

// Subscribe returns a wakeup channel and a cancel function. The channel has
// capacity 1: a session's subscribers only need to know "there may be more".
// On embedded SQLite the store's commit-time bus publishes directly, so no
// polling or LISTEN connection is involved.
func (h *Hub) Subscribe(tenantID, sessionID uuid.UUID) (<-chan struct{}, func()) {
	if h.local {
		return h.store.SubscribeSessionEvents(tenantID, sessionID)
	}
	sub := &subscriber{ch: make(chan struct{}, 1)}
	k := key(tenantID, sessionID)
	h.mu.Lock()
	if h.subs[k] == nil {
		h.subs[k] = make(map[*subscriber]struct{})
	}
	h.subs[k][sub] = struct{}{}
	h.mu.Unlock()
	return sub.ch, func() {
		h.mu.Lock()
		delete(h.subs[k], sub)
		if len(h.subs[k]) == 0 {
			delete(h.subs, k)
		}
		h.mu.Unlock()
	}
}

func (h *Hub) wake(k string) {
	h.mu.Lock()
	for sub := range h.subs[k] {
		select {
		case sub.ch <- struct{}{}:
		default:
		}
	}
	h.mu.Unlock()
}

// Notify listener backoff bounds. A database that is down must not turn the
// reconnect loop into a busy loop: each failed attempt logs once and waits
// (exponentially, with a cap) instead of hammering connect+log thousands of
// times per second.
const (
	notifyInitialBackoff = time.Second
	notifyMaxBackoff     = 30 * time.Second
)

// nextNotifyBackoff doubles a failed reconnect delay up to the cap.
func nextNotifyBackoff(current time.Duration) time.Duration {
	if current <= 0 {
		current = notifyInitialBackoff
	}
	next := current * 2
	if next > notifyMaxBackoff {
		return notifyMaxBackoff
	}
	return next
}

// Run listens for notifications until ctx is cancelled. It reconnects on error
// with a bounded, exponential backoff; callers should run it in its own
// goroutine. A listener that stayed up for a while starts over at the initial
// delay, so one early blip does not slow every later reconnect.
func (h *Hub) Run(ctx context.Context) {
	if h.store == nil || h.store.Backend() != store.BackendPostgres {
		// SQLite reports ListenNotify=false. Wakeups come from the store's
		// in-process commit bus (SubscribeSessionEvents); this listener would
		// only panic on a nil pgx pool.
		h.log.Info("event notify listener not used; SQLite uses the in-process commit bus")
		return
	}
	backoff := notifyInitialBackoff
	for ctx.Err() == nil {
		started := time.Now()
		err := h.store.ListenNotifications(ctx, "keel_events", func(payload string) {
			h.wake(trimSeq(payload))
		})
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			continue
		}
		if time.Since(started) >= notifyMaxBackoff {
			backoff = notifyInitialBackoff
		}
		h.log.Warn("notify listener stopped, retrying", "err", err, "retryIn", backoff)
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		backoff = nextNotifyBackoff(backoff)
	}
}

// trimSeq drops the trailing ":seq" from "tenant:session:seq".
func trimSeq(payload string) string {
	if i := strings.LastIndexByte(payload, ':'); i > 0 {
		return payload[:i]
	}
	return payload
}

// parseAfter reads a cursor from Last-Event-ID or a query parameter.
func parseAfter(lastEventID, query string) int64 {
	raw := lastEventID
	if raw == "" {
		raw = query
	}
	if raw == "" {
		return 0
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}
