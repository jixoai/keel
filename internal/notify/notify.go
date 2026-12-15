// Package notify owns notifications as durable facts (change keel-harness-v2,
// requirement "通知与审批是持久事实").
//
// A notification is a row plus two event kinds: `notification.ack` when any
// consumer consumes it and `notification.push_sent` when the harness falls back
// to one native/in-page push. The three-state truth table lives here:
//
//  1. a live, ack-capable consumer acks inside the window -> no push;
//  2. a live, ack-capable consumer does not ack inside the window -> one push;
//  3. no ack-capable live consumer -> one push.
//
// Every consumer has its own state and any ack consumes the notification. The
// push decision is claimed durably before the pusher runs, so a restart never
// pushes the same notification twice. URL consumption is a bearer capability:
// a 256-bit random token, stored only as a SHA-256 hash, single use, bounded by
// its own expiry. A pixel (`img`) consumer is delivery tracking, not
// consumption, and stays idempotent; once any ack consumes the notification,
// every capability URL (the pixel included) is refused.
package notify

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/kernel"
)

// Notification lifecycle statuses.
const (
	StatusCreated   = "created"
	StatusDelivered = "delivered"
	StatusConsumed  = "consumed"
)

// Consumer kinds. `client` is a live client that can ack; `native` is a system
// notification target; `url` is a single-use consumption link; `img` is a
// delivery pixel.
const (
	ConsumerClient = "client"
	ConsumerNative = "native"
	ConsumerURL    = "url"
	ConsumerImage  = "img"
)

// Answer/ack channels recorded with the durable fact.
const (
	ChannelAPI  = "api"
	ChannelTool = "tool"
	ChannelURL  = "url"
	ChannelNone = "none"
	// ChannelWeb is the plan channel of a client consumer that declared a
	// service worker: one encrypted Web Push per offline device (stage 3).
	ChannelWeb = "web"
	// ChannelWebPush is what the webpush sender reports back, so the record
	// names the sender that handled the attempt (design §4.3).
	ChannelWebPush = "webpush"
)

// Push result classification. A degraded push is still recorded (once) so a
// restart cannot retry it; the gap names what could not be done instead of
// pretending the notification reached the operating system.
const (
	PushSent     = "sent"
	PushDegraded = "degraded"
	// PushSkipped is the status of an attempt whose every active device was
	// already online for this session: the live channel delivered it and no
	// HTTP push ran (design §4.1).
	PushSkipped = "skipped"
)

// Delivery summary statuses (design §4.3, stage 4). They restate the push
// record plus the two states a record cannot express: an attempt that has not
// happened yet (`pending`, the window has not passed) and one an ack made
// unnecessary (`consumed`).
const (
	DeliveryPending  = "pending"
	DeliveryConsumed = "consumed"
)

// Per-device target statuses (design §3.4). Each device gets exactly one of
// these per notification; `not_attempted` is never silently dropped.
const (
	TargetSent          = "sent"
	TargetSkippedOnline = "skipped_online"
	TargetGone          = "gone"
	TargetUnauthorized  = "unauthorized"
	TargetRateLimited   = "rate_limited"
	TargetTooLarge      = "too_large"
	TargetFailed        = "failed"
	TargetNotAttempted  = "not_attempted"
	// TargetVAPIDSignFailed is a local VAPID signing failure (malformed key
	// material, an unusable clock), never the push service's answer. It is
	// distinct from `unauthorized`, which stays reserved for a real 401/403.
	TargetVAPIDSignFailed = "vapid_sign_failed"
)

// Named delivery gaps of the webpush sender (change keel-notify-devices, #349
// stage 3). They are the deployment/target facts a `degraded` record names, as
// opposed to `push_failed`, which means the sender itself errored.
const (
	// GapInvalidTarget marks a notification whose tenant/session id is malformed,
	// so no device list can be derived.
	GapInvalidTarget = "webpush_invalid_target"
)

// Error values. The HTTP layer maps them onto 400/404/410/409.
var (
	ErrNotFound     = errors.New("notify: notification not found")
	ErrInvalid      = errors.New("notify: invalid notification request")
	ErrTokenInvalid = errors.New("notify: the consumption token is invalid")
	ErrTokenExpired = errors.New("notify: the consumption token has expired")
	ErrTokenUsed    = errors.New("notify: the consumption token was already used")
	ErrConsumed     = errors.New("notify: the notification is already consumed")
	ErrNotWired     = errors.New("notify: no durable committer is wired")
)

const (
	notificationNamespace = "keel.notification.v1"
	// Bounds. A notification is a short human-facing notice, not a document.
	maxTitleLength = 200
	maxTextLength  = 4000
	maxConsumers   = 16
	maxConsumerID  = 64
	maxRequestID   = 128
	tokenBytes     = 32
)

// DefaultDeliveryTimeout bounds one notification's fan-out after its claim. It
// is independent of the caller's request context: a LIST request that returns or
// disconnects must never truncate a delivery that has already been claimed.
const DefaultDeliveryTimeout = 45 * time.Second

// ConsumerSpec is one consumer declared by a push. Ack defaults to true for
// client/native consumers and false for url/img consumers.
type ConsumerSpec struct {
	ID            string `json:"id"`
	Kind          string `json:"kind"`
	Label         string `json:"label,omitempty"`
	Online        bool   `json:"online,omitempty"`
	Ack           *bool  `json:"ack,omitempty"`
	ServiceWorker bool   `json:"serviceWorker,omitempty"`
}

// Consumer is the durable state of one declared consumer.
type Consumer struct {
	ID             string     `json:"id"`
	Kind           string     `json:"kind"`
	Label          string     `json:"label,omitempty"`
	Online         bool       `json:"online"`
	AckCapable     bool       `json:"ackCapable"`
	ServiceWorker  bool       `json:"serviceWorker,omitempty"`
	DeliveredAt    *time.Time `json:"deliveredAt,omitempty"`
	AckedAt        *time.Time `json:"ackedAt,omitempty"`
	AckedBy        string     `json:"ackedBy,omitempty"`
	AckChannel     string     `json:"ackChannel,omitempty"`
	TokenHash      string     `json:"tokenHash,omitempty"`
	TokenExpiresAt *time.Time `json:"tokenExpiresAt,omitempty"`
	TokenUsed      bool       `json:"tokenUsed,omitempty"`

	// token is the raw capability token. It lives only in the process that
	// minted it (the push response carries it) and is never persisted.
	token string
}

// PushTarget is one delivery target of the one fallback push: a device the
// webpush sender attempted (or deliberately did not attempt). Status is one of
// the Target* constants; StatusCode is the push service's HTTP answer when there
// was one. It is additive inside the existing notifications.push JSON.
type PushTarget struct {
	Kind       string    `json:"kind"` // "device"
	ID         string    `json:"id"`
	Status     string    `json:"status"`
	StatusCode int       `json:"statusCode,omitempty"`
	At         time.Time `json:"at"`
}

// PushRecord is the one fallback push of a notification.
type PushRecord struct {
	Status    string       `json:"status"` // sent | degraded | skipped
	Channel   string       `json:"channel"`
	Degraded  bool         `json:"degraded,omitempty"`
	Gap       string       `json:"gap,omitempty"`
	Consumers []string     `json:"consumers,omitempty"`
	Targets   []PushTarget `json:"targets,omitempty"`
	At        time.Time    `json:"at"`
}

// DeliveryTarget is one target line of the delivery summary. It is the
// projection of a PushTarget that a client needs: the device id, its outcome
// and the push service's status code. It never carries the endpoint, the p256dh
// key or the auth secret (design §5.5, stage 1 redaction).
type DeliveryTarget struct {
	DeviceID   string `json:"deviceId"`
	Status     string `json:"status"`
	StatusCode int    `json:"statusCode,omitempty"`
}

// DeliveryCounts is the target-set aggregate the list view carries. Every
// active device of the fan-out lands in exactly one bucket; `failed` is the
// residual, so the four buckets sum to len(targets).
type DeliveryCounts struct {
	Sent          int `json:"sent"`
	SkippedOnline int `json:"skippedOnline"`
	Gone          int `json:"gone"`
	Failed        int `json:"failed"`
}

// Delivery is the derived one-line summary of a notification's fallback push
// (design §4.3/§5.5, change keel-notify-devices #349 stage 4). It exists so a
// list client does not have to re-derive "was it delivered?" from the raw push
// record, and it is total: every notification has a status, including the two
// the raw record cannot express.
//
//   - `pending`   no attempt yet (the ack window has not passed);
//   - `consumed`  an ack consumed the notification before any push ran;
//   - `sent`      at least one target was sent;
//   - `skipped`   every active target was already online, so no HTTP push ran;
//   - `degraded`  anything else, with `gap` naming what could not be done.
//
// The raw `push` record stays on the view unchanged: Delivery is a summary, not
// a replacement, and a crash mid-push still reads `push_result_unknown` there.
type Delivery struct {
	Status      string           `json:"status"`
	Channel     string           `json:"channel"`
	Gap         string           `json:"gap"`
	AttemptedAt *time.Time       `json:"attemptedAt,omitempty"`
	Counts      DeliveryCounts   `json:"counts"`
	Targets     []DeliveryTarget `json:"targets"`
}

// Notification is the durable row. TokenHash is never serialized to a client:
// Service methods return View, which carries no hashes.
type Notification struct {
	NotificationID  string      `json:"notificationId"`
	TenantID        string      `json:"tenantId"`
	SessionID       string      `json:"sessionId"`
	Title           string      `json:"title,omitempty"`
	Text            string      `json:"text"`
	Status          string      `json:"status"`
	CreatedAt       time.Time   `json:"createdAt"`
	Deadline        time.Time   `json:"deadline"`
	Consumers       []Consumer  `json:"consumers"`
	PushAttemptedAt *time.Time  `json:"pushAttemptedAt,omitempty"`
	Push            *PushRecord `json:"push,omitempty"`
	UpdatedAt       time.Time   `json:"updatedAt"`
}

// ConsumerView is the client-facing consumer state (no token hash).
type ConsumerView struct {
	ID             string     `json:"id"`
	Kind           string     `json:"kind"`
	Label          string     `json:"label,omitempty"`
	Online         bool       `json:"online"`
	AckCapable     bool       `json:"ackCapable"`
	ServiceWorker  bool       `json:"serviceWorker,omitempty"`
	DeliveredAt    *time.Time `json:"deliveredAt,omitempty"`
	AckedAt        *time.Time `json:"ackedAt,omitempty"`
	AckedBy        string     `json:"ackedBy,omitempty"`
	AckChannel     string     `json:"ackChannel,omitempty"`
	TokenExpiresAt *time.Time `json:"tokenExpiresAt,omitempty"`
	TokenUsed      bool       `json:"tokenUsed,omitempty"`
}

// View is the client-facing notification document.
type View struct {
	NotificationID string         `json:"notificationId"`
	SessionID      string         `json:"sessionId"`
	Title          string         `json:"title,omitempty"`
	Text           string         `json:"text"`
	Status         string         `json:"status"`
	CreatedAt      time.Time      `json:"createdAt"`
	Deadline       time.Time      `json:"deadline"`
	Consumers      []ConsumerView `json:"consumers"`
	Push           *PushRecord    `json:"push,omitempty"`
	// Delivery is the derived summary (design §4.3, stage 4). It is always
	// present: a notification always has a delivery status, even before an
	// attempt exists.
	Delivery Delivery `json:"delivery"`
	// URLs is present only on the push that minted the tokens. The raw tokens
	// are not stored, so a retried push cannot reissue them.
	URLs         map[string]string `json:"urls,omitempty"`
	URLExpiresAt *time.Time        `json:"urlExpiresAt,omitempty"`
	Created      bool              `json:"created,omitempty"`
}

// PushRequest is one agent-initiated notification.
type PushRequest struct {
	TenantID  uuid.UUID
	SessionID uuid.UUID
	RequestID string
	Title     string
	Text      string
	Consumers []ConsumerSpec
	Window    time.Duration
}

// Committer is the kernel's system-lane writer (satisfied by *kernel.Kernel).
type Committer interface {
	Commit(ctx context.Context, req kernel.CommitRequest) (kernel.Receipt, error)
}

// PushRequestInfo is what a Pusher receives.
type PushRequestInfo struct {
	NotificationID string
	TenantID       string
	SessionID      string
	Title          string
	Text           string
	Channel        string
	URL            string
	Consumers      []ConsumerView
}

// PushResult is what a Pusher reports. A nil Pusher (or a Pusher that could not
// deliver) becomes a degraded record with a named gap, never a fake success.
// Targets is the per-device outcome set (stage 3): a sender that fans out to
// devices reports one entry per device, and the record derives its status from
// it (sent when at least one target was sent, skipped when every target was
// already online, degraded otherwise).
type PushResult struct {
	Channel  string
	Degraded bool
	Gap      string
	Targets  []PushTarget
}

// Pusher is the native/web push seam. The server has no operating-system
// notification channel of its own; deployments that have one inject it here.
type Pusher interface {
	Push(ctx context.Context, req PushRequestInfo) (PushResult, error)
}

// Options configures the service.
type Options struct {
	Store     Store
	Committer Committer
	Pusher    Pusher
	// Devices is the Web Push subscription seam (change keel-notify-devices,
	// #349). It is separate from Store so the notification row conformance
	// suite does not depend on the device table. Nil answers 503 on the device
	// routes and records a named delivery gap later (stage 3).
	Devices DeviceStore
	// Presence is the live-connection reading used by the management list
	// (change keel-notify-devices, #349 stage 2). Nil reports every device
	// offline, which is the honest answer when no SSE hub is wired. The
	// delivery path will use the session-scoped reading in stage 3.
	Presence Presence
	// ResolveEndpointHost is the registration-time DNS seam for device
	// endpoints. Nil uses net.DefaultResolver.LookupIPAddr; tests inject a fake
	// so the address policy runs without real DNS.
	ResolveEndpointHost EndpointResolver
	Logger              *slog.Logger
	Now                 func() time.Time
	// DefaultWindow is the ack window before the one fallback push (30s).
	DefaultWindow time.Duration
	MaxWindow     time.Duration
	// URLTTL bounds how long a consumption URL stays valid (24h).
	URLTTL time.Duration
	// BaseURL prefixes generated links (KEEL_PUBLIC_BASE_URL). Empty keeps
	// them relative; a relative link is still a valid same-origin capability.
	BaseURL string
	// Random is the token entropy source (crypto/rand by default; tests may
	// inject a deterministic reader).
	Random io.Reader
	// DeliveryTimeout bounds one fan-out after the claim. The delivery runs
	// detached from the caller's context (a cancelled LIST request must not
	// consume the claim and drop the push), so this is the whole deadline. Zero
	// uses DefaultDeliveryTimeout.
	DeliveryTimeout time.Duration
}

// Store is the durable notification persistence seam.
type Store interface {
	// Create inserts a row unless the notification id exists. It returns the
	// stored row and whether this call inserted it.
	Create(ctx context.Context, row Notification) (Notification, bool, error)
	Get(ctx context.Context, tenantID, notificationID uuid.UUID) (Notification, error)
	// GetAny resolves a notification by id alone. It is the capability-URL
	// path: possession of the unguessable token, not a tenant header, is the
	// authority, and the row supplies the tenant it belongs to.
	GetAny(ctx context.Context, notificationID uuid.UUID) (Notification, error)
	// List returns a tenant's notifications, optionally filtered by session,
	// newest first.
	List(ctx context.Context, tenantID uuid.UUID, sessionID *uuid.UUID, limit int) ([]Notification, error)
	// ListDue returns notifications whose window passed without a push, plus
	// notifications claimed by a process that died before recording the result.
	ListDue(ctx context.Context, now time.Time, limit int) ([]Notification, error)
	Save(ctx context.Context, row Notification) error
	// ClaimPush marks the notification's single push attempt. The compare-and-
	// set is what makes "push once" survive concurrent sweepers and restarts.
	ClaimPush(ctx context.Context, tenantID, notificationID uuid.UUID, at time.Time) (bool, error)
}

// Service implements the notification primitive.
type Service struct {
	store               Store
	committer           Committer
	pusher              Pusher
	devices             DeviceStore
	presence            Presence
	resolveEndpointHost EndpointResolver
	log                 *slog.Logger
	now                 func() time.Time
	window              time.Duration
	maxWindow           time.Duration
	urlTTL              time.Duration
	baseURL             string
	random              io.Reader
	deliveryTimeout     time.Duration
	locks               keyedMutex

	// delivering is the per-process single-flight guard of a notification's
	// fan-out. It is not the row lock: a push service call holds this slot, never
	// the per-notification mutex, so Ack keeps running while it is outstanding.
	deliverMu  sync.Mutex
	delivering map[string]struct{}

	// sweeping is the per-process single-flight guard of the background sweep the
	// read path triggers, so a LIST storm starts one sweep at most.
	sweepMu  sync.Mutex
	sweeping bool
	// draining is set once a shutdown drain begins (WaitForSweepsContext): a pass
	// started after that would race the store close the drain exists to precede,
	// so SweepAsync and the plugin ticker loop refuse to start one.
	draining bool
	// activeSweeps counts the sweep passes currently running (read-triggered async
	// and ticker-driven alike); sweepsIdle is closed when the count reaches zero.
	// A pass increments it under sweepMu before it starts, so the wait never
	// races an Add (the WaitGroup Add-after-Wait hazard).
	activeSweeps int
	sweepsIdle   chan struct{}

	// tokens keeps the raw capability tokens of this process's notifications
	// so a fallback push can carry a click-through URL. The database stores
	// only the hash; a restarted process simply has no raw token to attach.
	tokensMu sync.Mutex
	tokens   map[string]map[string]string
}

// NewService builds the notification service.
func NewService(opts Options) *Service {
	if opts.Store == nil {
		opts.Store = NewMemoryStore()
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	if opts.DefaultWindow <= 0 {
		opts.DefaultWindow = 30 * time.Second
	}
	if opts.MaxWindow <= 0 {
		opts.MaxWindow = 24 * time.Hour
	}
	if opts.URLTTL <= 0 {
		opts.URLTTL = 24 * time.Hour
	}
	if opts.Random == nil {
		opts.Random = rand.Reader
	}
	if opts.ResolveEndpointHost == nil {
		opts.ResolveEndpointHost = defaultEndpointResolver
	}
	if opts.DeliveryTimeout <= 0 {
		opts.DeliveryTimeout = DefaultDeliveryTimeout
	}
	return &Service{
		store:               opts.Store,
		committer:           opts.Committer,
		pusher:              opts.Pusher,
		devices:             opts.Devices,
		presence:            opts.Presence,
		resolveEndpointHost: opts.ResolveEndpointHost,
		log:                 opts.Logger,
		now:                 opts.Now,
		window:              opts.DefaultWindow,
		maxWindow:           opts.MaxWindow,
		urlTTL:              opts.URLTTL,
		baseURL:             strings.TrimRight(opts.BaseURL, "/"),
		random:              opts.Random,
		deliveryTimeout:     opts.DeliveryTimeout,
		locks:               keyedMutex{locks: make(map[string]*lockEntry)},
		delivering:          make(map[string]struct{}),
		tokens:              make(map[string]map[string]string),
	}
}

// Push creates (idempotently) one notification and mints its consumption URLs.
func (s *Service) Push(ctx context.Context, req PushRequest) (View, error) {
	if req.TenantID == uuid.Nil || req.SessionID == uuid.Nil {
		return View{}, fmt.Errorf("%w: tenant and session are required", ErrInvalid)
	}
	req.Text = strings.TrimSpace(req.Text)
	if req.Text == "" {
		return View{}, fmt.Errorf("%w: text is required", ErrInvalid)
	}
	if len(req.Text) > maxTextLength {
		return View{}, fmt.Errorf("%w: text is too long (max %d)", ErrInvalid, maxTextLength)
	}
	req.Title = strings.TrimSpace(req.Title)
	if len(req.Title) > maxTitleLength {
		return View{}, fmt.Errorf("%w: title is too long (max %d)", ErrInvalid, maxTitleLength)
	}
	if len(req.RequestID) > maxRequestID {
		return View{}, fmt.Errorf("%w: requestId is too long", ErrInvalid)
	}
	if len(req.Consumers) == 0 {
		return View{}, fmt.Errorf("%w: at least one consumer is required", ErrInvalid)
	}
	if len(req.Consumers) > maxConsumers {
		return View{}, fmt.Errorf("%w: at most %d consumers are allowed", ErrInvalid, maxConsumers)
	}
	window := req.Window
	if window <= 0 {
		window = s.window
	}
	if window > s.maxWindow {
		window = s.maxWindow
	}
	if window < time.Second {
		return View{}, fmt.Errorf("%w: the ack window must be at least one second", ErrInvalid)
	}
	consumers, err := s.buildConsumers(req.Consumers)
	if err != nil {
		return View{}, err
	}
	requestID := strings.TrimSpace(req.RequestID)
	if requestID == "" {
		requestID = deriveRequestID(req.Text, req.Title, req.Consumers)
	}
	notificationID := uuid.NewSHA1(uuid.NameSpaceOID, []byte(notificationNamespace+"|"+
		req.TenantID.String()+"|"+req.SessionID.String()+"|"+requestID))
	existing, err := s.store.Get(ctx, req.TenantID, notificationID)
	if err == nil {
		return existing.View(nil, false), nil
	}
	if !errors.Is(err, ErrNotFound) {
		return View{}, err
	}
	now := s.now()
	row := Notification{
		NotificationID: notificationID.String(),
		TenantID:       req.TenantID.String(),
		SessionID:      req.SessionID.String(),
		Title:          req.Title,
		Text:           req.Text,
		Status:         StatusCreated,
		CreatedAt:      now,
		Deadline:       now.Add(window),
		Consumers:      consumers,
		UpdatedAt:      now,
	}
	for i := range row.Consumers {
		if row.Consumers[i].Online && row.Consumers[i].Kind != ConsumerURL && row.Consumers[i].Kind != ConsumerImage {
			at := now
			row.Consumers[i].DeliveredAt = &at
			row.Status = StatusDelivered
		}
	}
	stored, created, err := s.store.Create(ctx, row)
	if err != nil {
		return View{}, err
	}
	if !created {
		// A concurrent push with the same request key won the insert. The raw
		// tokens live only in that writer's memory, so this retry cannot reissue
		// them; it returns the durable fact.
		return stored.View(nil, false), nil
	}
	urls := make(map[string]string)
	rawTokens := make(map[string]string)
	var urlExpiresAt *time.Time
	for i := range consumers {
		if consumers[i].Kind != ConsumerURL && consumers[i].Kind != ConsumerImage {
			continue
		}
		raw := consumers[i].token
		if raw == "" {
			continue
		}
		path := "/open"
		if consumers[i].Kind == ConsumerImage {
			path = "/pixel"
		}
		urls[consumers[i].ID] = s.baseURL + "/v1/notifications/" + notificationID.String() + path + "?token=" + raw
		rawTokens[consumers[i].ID] = raw
		if consumers[i].TokenExpiresAt != nil {
			at := *consumers[i].TokenExpiresAt
			urlExpiresAt = &at
		}
	}
	s.tokensMu.Lock()
	if len(rawTokens) > 0 {
		s.tokens[notificationID.String()] = rawTokens
	}
	s.tokensMu.Unlock()
	return stored.View(urls, true).withURLExpiry(urlExpiresAt), nil
}

// tokenFor returns this process's raw token for a consumer, if it still has
// one. A restarted process does not, so a deferred push carries no click URL.
func (s *Service) tokenFor(notificationID, consumerID string) string {
	s.tokensMu.Lock()
	defer s.tokensMu.Unlock()
	return s.tokens[notificationID][consumerID]
}

func (s *Service) forgetTokens(notificationID string) {
	s.tokensMu.Lock()
	delete(s.tokens, notificationID)
	s.tokensMu.Unlock()
}

// List returns the tenant's notifications, evaluating due pushes first.
func (s *Service) List(ctx context.Context, tenantID uuid.UUID, sessionID *uuid.UUID, limit int) ([]View, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	s.sweepBestEffort(ctx)
	rows, err := s.store.List(ctx, tenantID, sessionID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]View, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.View(nil, false))
	}
	return out, nil
}

// Get returns one notification of the tenant.
func (s *Service) Get(ctx context.Context, tenantID, notificationID uuid.UUID) (View, error) {
	s.sweepBestEffort(ctx)
	row, err := s.store.Get(ctx, tenantID, notificationID)
	if err != nil {
		return View{}, err
	}
	return row.View(nil, false), nil
}

// Ack records one consumer's consumption idempotently. Any ack consumes the
// notification; the ack event is written before the row changes, so a durable
// fact cannot exist without its row update being retryable.
func (s *Service) Ack(ctx context.Context, tenantID, notificationID uuid.UUID, consumerID, actor, channel string) (View, bool, error) {
	if strings.TrimSpace(consumerID) == "" {
		return View{}, false, fmt.Errorf("%w: consumerId is required", ErrInvalid)
	}
	unlock := s.locks.Lock(notificationID.String())
	defer unlock()
	row, err := s.store.Get(ctx, tenantID, notificationID)
	if err != nil {
		return View{}, false, err
	}
	consumer, found := findConsumer(row.Consumers, consumerID)
	if !found {
		return View{}, false, fmt.Errorf("%w: consumer %q is not declared on this notification", ErrInvalid, consumerID)
	}
	if !consumer.AckCapable {
		return View{}, false, fmt.Errorf("%w: consumer %q did not declare ack capability", ErrInvalid, consumerID)
	}
	if actor == "" {
		actor = "unknown"
	}
	if channel == "" {
		channel = ChannelAPI
	}
	now := s.now()
	if consumer.AckedAt != nil {
		// The durable fact already exists; do not re-commit it with a new
		// timestamp (the kernel's key dedupe is content-sensitive). The
		// notification is consumed, so no raw token may stay in this process.
		s.forgetTokens(row.NotificationID)
		return row.View(nil, false), true, nil
	}
	if err := s.commitAck(ctx, row, consumer, actor, channel, now); err != nil {
		return View{}, false, err
	}
	at := now
	for i := range row.Consumers {
		if row.Consumers[i].ID != consumerID || row.Consumers[i].AckedAt != nil {
			continue
		}
		row.Consumers[i].AckedAt = &at
		row.Consumers[i].AckedBy = actor
		row.Consumers[i].AckChannel = channel
	}
	row.Status = StatusConsumed
	row.UpdatedAt = now
	if err := s.store.Save(ctx, row); err != nil {
		return View{}, false, err
	}
	// Any ack consumes the notification, so every consumer's capability URL is
	// dead from here on: OpenURL/TrackDelivery refuse a consumed row, and the
	// raw tokens (which only this process holds) are dropped now rather than
	// lingering until a push finishes.
	s.forgetTokens(row.NotificationID)
	return row.View(nil, false), false, nil
}

// OpenURL consumes a single-use capability URL. A replayed, expired or wrong
// token is an error distinct from "not found"; the tenant hint (when supplied)
// is defence in depth on top of the unguessable token.
func (s *Service) OpenURL(ctx context.Context, notificationID uuid.UUID, token string, tenantHint uuid.UUID) (View, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return View{}, ErrTokenInvalid
	}
	unlock := s.locks.Lock(notificationID.String())
	defer unlock()
	row, err := s.store.GetAny(ctx, notificationID)
	if err != nil {
		return View{}, err
	}
	if tenantHint != uuid.Nil && row.TenantID != tenantHint.String() {
		return View{}, ErrNotFound
	}
	consumer, found := findTokenConsumer(row.Consumers, token, ConsumerURL)
	if !found {
		return View{}, ErrTokenInvalid
	}
	if consumer.TokenUsed || consumer.AckedAt != nil {
		return View{}, ErrTokenUsed
	}
	// The token is real but another consumer already consumed the notification:
	// any ack consumes it, so this capability is dead too (410, not 404 only
	// after the token proved valid).
	if row.Status == StatusConsumed {
		return View{}, ErrConsumed
	}
	now := s.now()
	if consumer.TokenExpiresAt == nil || !now.Before(*consumer.TokenExpiresAt) {
		return View{}, ErrTokenExpired
	}
	actor := "url-token:" + consumer.ID
	if err := s.commitAck(ctx, row, consumer, actor, ChannelURL, now); err != nil {
		return View{}, err
	}
	at := now
	for i := range row.Consumers {
		if row.Consumers[i].ID != consumer.ID {
			continue
		}
		row.Consumers[i].TokenUsed = true
		row.Consumers[i].AckedAt = &at
		row.Consumers[i].AckedBy = actor
		row.Consumers[i].AckChannel = ChannelURL
	}
	row.Status = StatusConsumed
	row.UpdatedAt = now
	if err := s.store.Save(ctx, row); err != nil {
		return View{}, err
	}
	// This consumption also invalidates every other consumer's URL; the raw
	// tokens live only in this process, so drop them with the row consumed.
	s.forgetTokens(row.NotificationID)
	return row.View(nil, false), nil
}

// TrackDelivery records an `img` pixel fetch. It is idempotent and never
// consumes the notification.
func (s *Service) TrackDelivery(ctx context.Context, notificationID uuid.UUID, token string, tenantHint uuid.UUID) (View, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return View{}, ErrTokenInvalid
	}
	unlock := s.locks.Lock(notificationID.String())
	defer unlock()
	row, err := s.store.GetAny(ctx, notificationID)
	if err != nil {
		return View{}, err
	}
	if tenantHint != uuid.Nil && row.TenantID != tenantHint.String() {
		return View{}, ErrNotFound
	}
	consumer, found := findTokenConsumer(row.Consumers, token, ConsumerImage)
	if !found {
		return View{}, ErrTokenInvalid
	}
	now := s.now()
	if consumer.TokenExpiresAt == nil || !now.Before(*consumer.TokenExpiresAt) {
		return View{}, ErrTokenExpired
	}
	// A pixel on a consumed notification is dead: any ack (including another
	// consumer's) consumes the notification and invalidates every capability.
	if row.Status == StatusConsumed {
		return View{}, ErrConsumed
	}
	if consumer.DeliveredAt != nil {
		return row.View(nil, false), nil
	}
	at := now
	for i := range row.Consumers {
		if row.Consumers[i].ID != consumer.ID {
			continue
		}
		row.Consumers[i].DeliveredAt = &at
	}
	if row.Status == StatusCreated {
		row.Status = StatusDelivered
	}
	row.UpdatedAt = now
	if err := s.store.Save(ctx, row); err != nil {
		return View{}, err
	}
	return row.View(nil, false), nil
}

// WaitForSweeps blocks until every sweep pass started so far has finished. A
// test uses it instead of sleeping.
//
// It is unbounded and does not start a drain, so the shutdown path must not call
// it: an in-flight fan-out is bounded by DeliveryTimeout, but a test double (or
// a store that ignores cancellation) can hold a pass longer than a teardown
// budget allows. WaitForSweepsContext is the bounded drain the serve teardown
// uses.
func (s *Service) WaitForSweeps() {
	s.sweepMu.Lock()
	idle := s.sweepsIdle
	s.sweepMu.Unlock()
	if idle != nil {
		<-idle
	}
}

// WaitForSweepsContext starts a drain and waits for every sweep pass started so
// far, bounded by ctx; it reports whether the drain finished inside the bound.
//
// It marks the service draining under sweepMu before it looks at the active
// count. From that instant SweepAsync and the plugin ticker loop refuse to
// start a new pass, so no Add can race the wait (the review P2-3 fix): a ticker
// or read firing during shutdown either was counted before the drain began or
// does not start at all.
//
// The serve teardown calls this before the store close so a sweep that is
// already recording a push result does not race the SQLite WAL checkpoint out
// of the process. A pass that outlives the bound is left to its own
// DeliveryTimeout: the claim is already durable, so the successor process
// records `push_result_unknown` instead of re-pushing (at-most-once survives a
// truncated drain).
func (s *Service) WaitForSweepsContext(ctx context.Context) bool {
	s.sweepMu.Lock()
	s.draining = true
	idle := s.sweepsIdle
	s.sweepMu.Unlock()
	if idle == nil {
		return true
	}
	select {
	case <-idle:
		return true
	case <-ctx.Done():
		return false
	}
}

// startPassLocked records one active sweep pass. The caller holds sweepMu and
// must pair this with finishPass when the pass ends.
func (s *Service) startPassLocked() {
	if s.activeSweeps == 0 {
		s.sweepsIdle = make(chan struct{})
	}
	s.activeSweeps++
}

// finishPass records the end of one sweep pass; the last one wakes every
// waiter (WaitForSweeps / WaitForSweepsContext).
func (s *Service) finishPass() {
	s.sweepMu.Lock()
	s.activeSweeps--
	if s.activeSweeps == 0 && s.sweepsIdle != nil {
		close(s.sweepsIdle)
		s.sweepsIdle = nil
	}
	s.sweepMu.Unlock()
}

// Sweep evaluates every due notification once. It is exported so a test (and a
// host without the plugin-managed ticker) can drive the window deterministically.
func (s *Service) Sweep(ctx context.Context) error {
	rows, err := s.store.ListDue(ctx, s.now(), 64)
	if err != nil {
		return err
	}
	var firstErr error
	// The deliveries run detached (evaluate owns each fan-out's budget), so a
	// pass is bounded by its own context: a slow push service stops this pass
	// between rows instead of holding the ticker. A row this pass never reached
	// keeps its unclaimed deadline, so the next pass picks it up.
	for _, row := range rows {
		if ctx.Err() != nil {
			break
		}
		if err := s.evaluate(ctx, row); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// SweepAsync evaluates every due notification once without blocking the caller. It
// is the read-path trigger: a LIST/GET must not wait for a push service. Exactly
// one sweep runs at a time per process; a call that finds one in flight is a no-op
// (the running sweep will see any row that just became due on its next pass
// because the trigger also fires from the ticker).
//
// The pass inherits the caller's context values (trace/log fields) but not its
// cancellation: the read returned already, and a disconnected client must not
// abort work it started. It carries its own bound.
func (s *Service) SweepAsync(ctx context.Context) {
	s.sweepMu.Lock()
	if s.sweeping || s.draining {
		s.sweepMu.Unlock()
		return
	}
	s.sweeping = true
	s.startPassLocked()
	s.sweepMu.Unlock()
	go func() {
		defer s.finishPass()
		// A panic in the store or the sender must kill this pass only (the review
		// P3 fix): the process-wide sweep loop is not a place where an unfamiliar
		// decoder or a test double should take the server down. The claim is
		// already durable, so a recovered panic leaves the row claimed-but-
		// unrecorded and the successor records `push_result_unknown` — the same
		// at-most-once outcome as a crash, without losing the process.
		defer func() {
			if recovered := recover(); recovered != nil {
				s.log.Error("notify background sweep panicked", "panic", fmt.Sprint(recovered),
					"stack", string(debug.Stack()))
			}
		}()
		defer func() {
			s.sweepMu.Lock()
			s.sweeping = false
			s.sweepMu.Unlock()
		}()
		// Values propagate, cancellation does not; the bound is this pass's own so a
		// stalled store or sender cannot park it forever.
		passCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.deliveryTimeout)
		defer cancel()
		if err := s.Sweep(passCtx); err != nil && !errors.Is(err, context.Canceled) &&
			!errors.Is(err, context.DeadlineExceeded) {
			s.log.Warn("notify background sweep failed", "err", err)
		}
	}()
}

// Run is the plugin-managed sweep loop. It returns when ctx ends, or once the
// service begins draining (WaitForSweepsContext waits for the pass that may be
// in flight and this loop must not start another after it).
func (s *Service) Run(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.sweepMu.Lock()
			if s.draining {
				s.sweepMu.Unlock()
				return
			}
			s.startPassLocked()
			s.sweepMu.Unlock()
			// Each fan-out carries its own detached budget (evaluate), so this pass
			// is bounded by the ticker's interval plus that budget; unclaimed rows
			// simply stay due for the next pass. finishPass is deferred so a panic
			// or error never strands the drain waiter.
			err := func() error {
				defer s.finishPass()
				return s.Sweep(ctx)
			}()
			if err != nil && !errors.Is(err, context.Canceled) &&
				!errors.Is(err, context.DeadlineExceeded) {
				s.log.Warn("notify sweep failed", "err", err)
			}
		}
	}
}

func (s *Service) evaluate(ctx context.Context, row Notification) error {
	// Reserve this notification's delivery slot before anything durable happens.
	// The slot is per process and per notification: a concurrent sweep (the ticker
	// overlapping a read-path sweep) sees it as in flight and skips, so a slow
	// fan-out can never be mistaken for a crashed one and recorded as
	// `push_result_unknown`. It is deliberately NOT the per-notification lock:
	// Ack/OpenURL/TrackDelivery must keep running while a push service call is
	// outstanding.
	if !s.beginDelivery(row.NotificationID) {
		return nil
	}
	defer s.endDelivery(row.NotificationID)

	// Phase 1 (short, under the per-notification lock): read the row and take the
	// durable claim. No network IO happens here.
	unlock := s.locks.Lock(row.NotificationID)
	current, err := s.store.GetAny(ctx, uuid.MustParse(row.NotificationID))
	if err != nil {
		unlock()
		return err
	}
	if current.Status == StatusConsumed || current.Push != nil {
		unlock()
		return nil
	}
	now := s.now()
	claimed := false
	if current.PushAttemptedAt == nil {
		if now.Before(current.Deadline) {
			unlock()
			return nil
		}
		ok, err := s.store.ClaimPush(ctx, uuid.MustParse(current.TenantID), uuid.MustParse(current.NotificationID), now)
		if err != nil {
			unlock()
			return err
		}
		if !ok {
			unlock()
			return nil
		}
		current.PushAttemptedAt = &now
		claimed = true
	}
	unlock()

	// Phase 2 (network IO, outside the lock): the claim is already durable, so a
	// concurrent Ack proceeds while the sender runs. The delivery lifecycle is
	// detached from the caller's context: `GET /v1/notifications` (or its
	// client disconnecting) must not consume the claim and lose the push. The
	// detached context carries its own bound, so a stalled push service cannot
	// hold the sweep forever.
	deliverCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.deliveryTimeout)
	defer cancel()
	return s.deliverPush(deliverCtx, current, claimed)
}

// beginDelivery reserves the per-process delivery slot of one notification. It
// reports false when another goroutine in this process already owns it.
func (s *Service) beginDelivery(notificationID string) bool {
	s.deliverMu.Lock()
	defer s.deliverMu.Unlock()
	if _, busy := s.delivering[notificationID]; busy {
		return false
	}
	if s.delivering == nil {
		s.delivering = make(map[string]struct{})
	}
	s.delivering[notificationID] = struct{}{}
	return true
}

func (s *Service) endDelivery(notificationID string) {
	s.deliverMu.Lock()
	delete(s.delivering, notificationID)
	s.deliverMu.Unlock()
}

// deliverPush runs after the durable claim. A claimed row with no record is a
// process that died mid-push: it gets an explicit "unknown" gap instead of a
// second push.
func (s *Service) deliverPush(ctx context.Context, row Notification, claimed bool) error {
	now := s.now()
	record := PushRecord{At: now, Status: PushSent}
	if !claimed && row.Push == nil {
		record.Status = PushDegraded
		record.Degraded = true
		record.Channel = ChannelNone
		record.Gap = "push_result_unknown"
		return s.finishPush(ctx, row, record)
	}
	channel, gap, targets := s.pushPlan(row)
	record.Channel = channel
	record.Consumers = targets
	if gap != "" {
		record.Status = PushDegraded
		record.Degraded = true
		record.Gap = gap
	} else if s.pusher == nil {
		record.Status = PushDegraded
		record.Degraded = true
		record.Gap = "pusher_unavailable"
	} else {
		var url string
		for _, consumer := range row.Consumers {
			if consumer.Kind != ConsumerURL || consumer.TokenHash == "" {
				continue
			}
			url = s.baseURL + "/v1/notifications/" + row.NotificationID + "/open"
			if raw := s.tokenFor(row.NotificationID, consumer.ID); raw != "" {
				url += "?token=" + raw
			}
			break
		}
		result, err := s.pusher.Push(ctx, PushRequestInfo{
			NotificationID: row.NotificationID,
			TenantID:       row.TenantID,
			SessionID:      row.SessionID,
			Title:          row.Title,
			Text:           row.Text,
			Channel:        channel,
			URL:            url,
			Consumers:      consumerViews(row.Consumers),
		})
		if err != nil {
			record.Status = PushDegraded
			record.Degraded = true
			record.Gap = "push_failed"
		} else {
			mergePushResult(&record, result)
		}
	}
	return s.finishPush(ctx, row, record)
}

// mergePushResult folds a pusher's answer into the durable record. A sender that
// fans out to devices reports one target per device, and the notification-level
// status is derived from those targets (design §4.1): any `sent` means sent and
// the other target statuses stay visible; every target skipped_online means the
// live channel already delivered it, so the record is `skipped` and not degraded;
// anything else is degraded with the gap the sender named. A sender that reports
// no targets at all (the native seam) keeps its existing status, so this
// extension cannot change a legacy pusher's semantics.
func mergePushResult(record *PushRecord, result PushResult) {
	if result.Channel != "" {
		record.Channel = result.Channel
	}
	if len(result.Targets) > 0 {
		record.Targets = append([]PushTarget(nil), result.Targets...)
	}
	if result.Degraded || result.Gap != "" {
		record.Status = PushDegraded
		record.Degraded = true
		record.Gap = result.Gap
		if record.Gap == "" {
			record.Gap = "degraded"
		}
		return
	}
	switch classifyPushTargets(record.Targets) {
	case targetOutcomeSent:
		record.Status = PushSent
		record.Degraded = false
		record.Gap = ""
	case targetOutcomeSkipped:
		record.Status = PushSkipped
		record.Degraded = false
		record.Gap = ""
	case targetOutcomeDegraded:
		record.Status = PushDegraded
		record.Degraded = true
		if record.Gap == "" {
			record.Gap = "webpush_failed"
		}
	}
}

// deriveDelivery projects a row onto the summary the list carries (design
// §4.3/§5.5). It reads the durable record only; there is no second query and no
// process-memory state, so a restarted process summarises the same row the same
// way.
//
// The two states the record cannot express come first: a row with no attempt
// and a window in the future is `pending`; a row an ack consumed with no
// recorded attempt is `consumed`. Once a record exists it is the truth, and its
// status is copied verbatim (`sent`/`skipped`/`degraded`), so a client never
// sees a summary that disagrees with the raw `push`.
func deriveDelivery(row Notification) Delivery {
	delivery := Delivery{Targets: []DeliveryTarget{}}
	if row.Push == nil {
		switch {
		case row.Status == StatusConsumed:
			delivery.Status = DeliveryConsumed
		case row.PushAttemptedAt == nil:
			delivery.Status = DeliveryPending
		default:
			// Claimed with no record: the process died mid-push. The successor
			// records `push_result_unknown` on its next pass; until then the
			// honest summary is degraded with that same gap name.
			delivery.Status = PushDegraded
			delivery.Gap = "push_result_unknown"
		}
		return delivery
	}
	record := row.Push
	status := record.Status
	if status == "" {
		// A stored record always carries a status; an empty one is a decode of
		// legacy data, and degrading is the only honest reading.
		status = PushDegraded
	}
	delivery.Status = status
	delivery.Channel = record.Channel
	delivery.Gap = record.Gap
	at := record.At
	if at.IsZero() && row.PushAttemptedAt != nil {
		at = *row.PushAttemptedAt
	}
	if !at.IsZero() {
		delivery.AttemptedAt = &at
	}
	for _, target := range record.Targets {
		delivery.Targets = append(delivery.Targets, DeliveryTarget{
			DeviceID: target.ID, Status: target.Status, StatusCode: target.StatusCode,
		})
		switch target.Status {
		case TargetSent:
			delivery.Counts.Sent++
		case TargetSkippedOnline:
			delivery.Counts.SkippedOnline++
		case TargetGone:
			delivery.Counts.Gone++
		default:
			delivery.Counts.Failed++
		}
	}
	return delivery
}

// Push-target aggregates. A target set with no `sent` entry cannot claim a
// successful push; the only honest exceptions are "every device was already
// online" (skipped) and an explicit degradation.
const (
	targetOutcomeNone = iota
	targetOutcomeSent
	targetOutcomeSkipped
	targetOutcomeDegraded
)

func classifyPushTargets(targets []PushTarget) int {
	if len(targets) == 0 {
		return targetOutcomeNone
	}
	sent, skippedOnline := 0, 0
	for _, target := range targets {
		switch target.Status {
		case TargetSent:
			sent++
		case TargetSkippedOnline:
			skippedOnline++
		}
	}
	switch {
	case sent > 0:
		return targetOutcomeSent
	case skippedOnline == len(targets):
		return targetOutcomeSkipped
	default:
		return targetOutcomeDegraded
	}
}

func (s *Service) finishPush(ctx context.Context, row Notification, record PushRecord) error {
	payload, err := json.Marshal(map[string]any{
		"notificationId": row.NotificationID,
		"channel":        record.Channel,
		"degraded":       record.Degraded,
		"gap":            record.Gap,
		"status":         record.Status,
		"consumers":      record.Consumers,
		"targets":        record.Targets,
		"at":             record.At,
	})
	if err != nil {
		return fmt.Errorf("notify: encode push fact: %w", err)
	}
	if err := s.commit(ctx, kernel.CommitRequest{
		Scope:               kernel.Scope{TenantID: uuid.MustParse(row.TenantID), SessionID: uuid.MustParse(row.SessionID)},
		Kind:                kernel.KindNotificationPushSent,
		System:              true,
		Payload:             payload,
		NotificationPushKey: row.NotificationID,
	}); err != nil {
		return err
	}
	// The push record is merged into the *current* row, under the same
	// per-notification lock Ack uses. The fan-out released that lock before the
	// network call, so an ack may have consumed the notification meanwhile; writing
	// the stale pre-fan-out copy would erase it (and resurrect every capability
	// token's notification state). A consumed row keeps its status and its
	// consumer state; only an untouched `created` row advances to `delivered`.
	unlock := s.locks.Lock(row.NotificationID)
	defer unlock()
	current, err := s.store.GetAny(ctx, uuid.MustParse(row.NotificationID))
	if err != nil {
		return err
	}
	current.Push = &record
	if current.Status == StatusCreated {
		current.Status = StatusDelivered
	}
	current.UpdatedAt = s.now()
	if err := s.store.Save(ctx, current); err != nil {
		return err
	}
	s.forgetTokens(row.NotificationID)
	return nil
}

// pushPlan names the fallback channel and, when the harness cannot honour it,
// the gap that must be registered instead of pretending a push happened.
func (s *Service) pushPlan(row Notification) (channel, gap string, targets []string) {
	hasNative := false
	hasClient := false
	hasServiceWorker := false
	for _, consumer := range row.Consumers {
		switch consumer.Kind {
		case ConsumerNative:
			hasNative = true
			targets = append(targets, consumer.ID)
		case ConsumerClient:
			hasClient = true
			if consumer.ServiceWorker {
				hasServiceWorker = true
			}
			targets = append(targets, consumer.ID)
		}
	}
	switch {
	case hasNative:
		return ConsumerNative, "", targets
	case hasClient && hasServiceWorker:
		return "web", "", targets
	case hasClient:
		// Explicit degradation the spec requires: no service worker means the
		// fallback is an in-page notice, and the gap is registered.
		return "in_page", "web_service_worker_unavailable", targets
	default:
		return ChannelNone, "no_push_target", targets
	}
}

func (s *Service) commitAck(ctx context.Context, row Notification, consumer Consumer, actor, channel string, at time.Time) error {
	// The payload is stable per (notification, consumer): a retry must dedupe
	// to the same fact. The actor/channel/instant live in the durable row.
	payload, err := json.Marshal(map[string]any{
		"notificationId": row.NotificationID,
		"consumerId":     consumer.ID,
		"consumerKind":   consumer.Kind,
	})
	if err != nil {
		return fmt.Errorf("notify: encode ack fact: %w", err)
	}
	return s.commit(ctx, kernel.CommitRequest{
		Scope:              kernel.Scope{TenantID: uuid.MustParse(row.TenantID), SessionID: uuid.MustParse(row.SessionID)},
		Kind:               kernel.KindNotificationAck,
		System:             true,
		Payload:            payload,
		NotificationAckKey: row.NotificationID + ":" + consumer.ID,
	})
}

func (s *Service) commit(ctx context.Context, req kernel.CommitRequest) error {
	if s.committer == nil {
		return ErrNotWired
	}
	if _, err := s.committer.Commit(ctx, req); err != nil {
		return fmt.Errorf("notify: commit %s: %w", req.Kind, err)
	}
	return nil
}

func (s *Service) sweepBestEffort(ctx context.Context) {
	// The read path only triggers the sweep; it never waits for a delivery. The
	// background sweep runs under its own context and budget (SweepAsync), so a
	// slow push service cannot stretch a LIST/GET response, and a cancelled
	// request cannot truncate a delivery that is already claimed.
	s.SweepAsync(ctx)
}

func (s *Service) buildConsumers(specs []ConsumerSpec) ([]Consumer, error) {
	out := make([]Consumer, 0, len(specs))
	seen := make(map[string]struct{}, len(specs))
	for _, spec := range specs {
		id := strings.TrimSpace(spec.ID)
		if id == "" {
			return nil, fmt.Errorf("%w: every consumer needs an id", ErrInvalid)
		}
		if len(id) > maxConsumerID {
			return nil, fmt.Errorf("%w: consumer id %q is too long", ErrInvalid, id)
		}
		if _, dup := seen[id]; dup {
			return nil, fmt.Errorf("%w: duplicate consumer id %q", ErrInvalid, id)
		}
		seen[id] = struct{}{}
		kind := strings.TrimSpace(spec.Kind)
		switch kind {
		case ConsumerClient, ConsumerNative, ConsumerURL, ConsumerImage:
		case "":
			kind = ConsumerClient
		default:
			return nil, fmt.Errorf("%w: unknown consumer kind %q", ErrInvalid, kind)
		}
		ack := kind == ConsumerClient || kind == ConsumerNative
		if spec.Ack != nil {
			ack = *spec.Ack
		}
		online := spec.Online && kind != ConsumerURL && kind != ConsumerImage
		consumer := Consumer{
			ID:            id,
			Kind:          kind,
			Label:         strings.TrimSpace(spec.Label),
			Online:        online,
			AckCapable:    ack,
			ServiceWorker: spec.ServiceWorker && kind == ConsumerClient,
		}
		if kind == ConsumerURL || kind == ConsumerImage {
			raw, hash, err := s.mintToken()
			if err != nil {
				return nil, err
			}
			consumer.token = raw
			consumer.TokenHash = hash
			expires := s.now().Add(s.urlTTL)
			consumer.TokenExpiresAt = &expires
			if kind == ConsumerURL {
				consumer.AckCapable = true
			}
		}
		out = append(out, consumer)
	}
	return out, nil
}

func (s *Service) mintToken() (string, string, error) {
	raw := make([]byte, tokenBytes)
	if _, err := io.ReadFull(s.random, raw); err != nil {
		return "", "", fmt.Errorf("notify: mint consumption token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	return token, hashToken(token), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func findConsumer(consumers []Consumer, id string) (Consumer, bool) {
	for _, consumer := range consumers {
		if consumer.ID == id {
			return consumer, true
		}
	}
	return Consumer{}, false
}

func findTokenConsumer(consumers []Consumer, token, kind string) (Consumer, bool) {
	hash := hashToken(token)
	for _, consumer := range consumers {
		if consumer.Kind != kind || consumer.TokenHash == "" {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(consumer.TokenHash), []byte(hash)) == 1 {
			return consumer, true
		}
	}
	return Consumer{}, false
}

func deriveRequestID(text, title string, consumers []ConsumerSpec) string {
	ids := make([]string, 0, len(consumers))
	for _, consumer := range consumers {
		ids = append(ids, consumer.ID+":"+consumer.Kind)
	}
	sum := sha256.Sum256([]byte(title + "\x00" + text + "\x00" + strings.Join(ids, "\x00")))
	return "auto-" + hex.EncodeToString(sum[:12])
}

func consumerViews(consumers []Consumer) []ConsumerView {
	out := make([]ConsumerView, 0, len(consumers))
	for _, consumer := range consumers {
		out = append(out, ConsumerView{
			ID:             consumer.ID,
			Kind:           consumer.Kind,
			Label:          consumer.Label,
			Online:         consumer.Online,
			AckCapable:     consumer.AckCapable,
			ServiceWorker:  consumer.ServiceWorker,
			DeliveredAt:    consumer.DeliveredAt,
			AckedAt:        consumer.AckedAt,
			AckedBy:        consumer.AckedBy,
			AckChannel:     consumer.AckChannel,
			TokenExpiresAt: consumer.TokenExpiresAt,
			TokenUsed:      consumer.TokenUsed,
		})
	}
	return out
}

// View renders the client-facing document.
func (n Notification) View(urls map[string]string, created bool) View {
	return View{
		NotificationID: n.NotificationID,
		SessionID:      n.SessionID,
		Title:          n.Title,
		Text:           n.Text,
		Status:         n.Status,
		CreatedAt:      n.CreatedAt,
		Deadline:       n.Deadline,
		Consumers:      consumerViews(n.Consumers),
		Push:           n.Push,
		Delivery:       deriveDelivery(n),
		URLs:           urls,
		Created:        created,
	}
}

func (v View) withURLExpiry(at *time.Time) View {
	v.URLExpiresAt = at
	return v
}

// Gateway-specific helpers ------------------------------------------------

// keyedMutex serializes work per notification without one global lock.
type keyedMutex struct {
	mu    sync.Mutex
	locks map[string]*lockEntry
}

type lockEntry struct {
	mu   sync.Mutex
	refs int
}

func (k *keyedMutex) Lock(key string) func() {
	k.mu.Lock()
	entry := k.locks[key]
	if entry == nil {
		entry = &lockEntry{}
		k.locks[key] = entry
	}
	entry.refs++
	k.mu.Unlock()
	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		k.mu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(k.locks, key)
		}
		k.mu.Unlock()
	}
}
