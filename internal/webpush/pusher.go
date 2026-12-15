// Delivery: one HTTP attempt per device, the push-service answer classified
// into a notify target status, and the account/session resolution the fan-out
// needs.
//
// Order of operations for one notification (design §4.1/§4.2):
//
//  1. resolve the recipient account (CreatedByAccountID, else AccountID);
//  2. list the account's active devices;
//  3. for each device, ask the session-scoped presence reading: online devices
//     are recorded `skipped_online` and receive no request;
//  4. re-validate the endpoint, then send one encrypted request with a
//     per-request timeout inside a total fan-out deadline;
//  5. classify: 2xx sent, 404/410 gone (and the device is disabled), 401/403
//     unauthorized, 413 too_large, 429 rate_limited, 5xx/timeout/network failed;
//     a device the deadline never reached is `not_attempted`.
//
// The fan-out runs inside the notification's single ClaimPush. The sender never
// retries and never calls the pusher after a claim another process recorded
// (that path is notify's `push_result_unknown`).

package webpush

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/notify"
	"github.com/jixoai/keel/internal/store"
)

// Bounds (design §3.4). The fan-out is deliberately small: a device list is
// per account, and a slow push service must not hold the sweep open.
const (
	// defaultConcurrency is the bounded number of simultaneous requests.
	defaultConcurrency = 8
	// defaultRequestTimeout bounds one HTTP request.
	defaultRequestTimeout = 10 * time.Second
	// defaultFanoutDeadline bounds the whole fan-out. A device not reached in
	// time is recorded not_attempted, never silently dropped.
	defaultFanoutDeadline = 30 * time.Second
	// defaultTTL is the push service TTL (RFC 8030): twelve hours.
	defaultTTL = 43200
	// urgencyDefault is RFC 8030's Urgency value.
	urgencyDefault = "normal"
	maxBodyDrain   = 1024
	// dialLookupTimeout bounds the address lookup inside one dial.
	dialLookupTimeout = 5 * time.Second
	// goneWriteTimeout bounds the detached 410/404 disable write.
	goneWriteTimeout = 10 * time.Second
)

// validUrgencies is the RFC 8030 §5.3 closed set.
var validUrgencies = map[string]bool{
	"very-low": true, "low": true, "normal": true, "high": true,
}

// Sender is the HTTP seam. The production value is the package's own client
// (NewHTTPClient); a test substitutes a recorder so every status code is
// exercised without a network.
type Sender interface {
	Do(ctx context.Context, request Request) Response
}

// Request is one delivery attempt. Body is the complete aes128gcm record.
type Request struct {
	Endpoint string
	Origin   string
	Headers  map[string]string
	Body     []byte
}

// Response is the push service's answer. Error is a transport failure (the
// status code is then 0).
type Response struct {
	StatusCode int
	// RetryAfter is the service's Retry-After hint, kept for logging only: v1
	// does not retry.
	RetryAfter string
	Error      error
}

// Options configures the Pusher (design §6's webpush.NewPusher).
type Options struct {
	// Devices is the notification device seam (active list + gone write).
	Devices DeviceStore
	// Presence is the session-scoped hub reading. Nil treats every device as
	// offline, the conservative direction.
	Presence SessionPresence
	// AccountOfSession resolves the recipient account of a notification's
	// session. It returns (uuid.Nil, nil) when the ownership row names no
	// account; the sender then records the webpush_account_unresolved gap.
	AccountOfSession func(ctx context.Context, tenantID, sessionID uuid.UUID) (uuid.UUID, error)
	// VAPID is the validated application-server identity. Nil means the sender
	// is not constructed at all (serve fails the boot when it is partial).
	VAPID *VAPID
	// Sender is the HTTP seam; nil uses NewHTTPClient(Resolver, nil).
	Sender Sender
	// Resolver is the delivery-time DNS seam; nil uses notify's default
	// resolver. A test injects a fake so public unicast is provable offline.
	Resolver notify.EndpointResolver
	// Concurrency, RequestTimeout and FanoutDeadline are the bounds; zero takes
	// the defaults above.
	Concurrency    int
	RequestTimeout time.Duration
	FanoutDeadline time.Duration
	// TTL is the push-service TTL in seconds; zero uses 43200.
	TTL int
	// Urgency is the RFC 8030 urgency; empty uses "normal".
	Urgency string
	Logger  *slog.Logger
	Now     func() time.Time
}

// DeviceStore is the subscription seam the sender reads and writes. notify's
// DeviceStore satisfies it through the service's adapter; the methods are named
// here so this package does not import the service's interface ordering.
type DeviceStore interface {
	ListActiveNotificationDevices(ctx context.Context, tenantID, accountID uuid.UUID) ([]store.NotificationDeviceRecord, error)
	MarkNotificationDeviceGone(ctx context.Context, tenantID uuid.UUID, deviceID string, at time.Time) error
}

// SessionPresence is the session-scoped online reading (stage 2's
// DeviceOnlineForSession).
type SessionPresence interface {
	DeviceOnlineForSession(tenantID, accountID, sessionID uuid.UUID, deviceID string) bool
}

// Pusher implements notify.Pusher for channel `web` and reports channel
// `webpush`. It is safe for concurrent use: the per-origin token cache and the
// HTTP client are shared.
type Pusher struct {
	devices          DeviceStore
	presence         SessionPresence
	accountOfSession func(ctx context.Context, tenantID, sessionID uuid.UUID) (uuid.UUID, error)
	vapid            *VAPID
	sender           Sender
	resolver         notify.EndpointResolver
	concurrency      int
	requestTimeout   time.Duration
	fanoutDeadline   time.Duration
	ttl              int
	urgency          string
	log              *slog.Logger
	now              func() time.Time
	// defaultClient is the production transport (address policy included); a
	// test-injected Sender replaces only the request layer, never the policy
	// the dialer applies.
	defaultClient Sender
}

// NewPusher builds the sender. VAPID is required: an unconfigured channel is a
// boot decision (serve only constructs the pusher when the triple validates),
// and a nil pusher here would otherwise look configured while failing every
// delivery.
func NewPusher(opts Options) (*Pusher, error) {
	if opts.VAPID == nil {
		return nil, ErrVAPIDUnconfigured
	}
	if opts.Devices == nil {
		return nil, errors.New("webpush: a device store is required")
	}
	if opts.AccountOfSession == nil {
		return nil, errors.New("webpush: an account-of-session resolver is required")
	}
	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = defaultConcurrency
	}
	requestTimeout := opts.RequestTimeout
	if requestTimeout <= 0 {
		requestTimeout = defaultRequestTimeout
	}
	fanoutDeadline := opts.FanoutDeadline
	if fanoutDeadline <= 0 {
		fanoutDeadline = defaultFanoutDeadline
	}
	ttl := opts.TTL
	if ttl <= 0 {
		ttl = defaultTTL
	}
	urgency := strings.TrimSpace(opts.Urgency)
	if urgency == "" {
		urgency = urgencyDefault
	}
	if !validUrgencies[urgency] {
		return nil, fmt.Errorf("webpush: urgency %q is not very-low|low|normal|high", urgency)
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	now := opts.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &Pusher{
		devices:          opts.Devices,
		presence:         opts.Presence,
		accountOfSession: opts.AccountOfSession,
		vapid:            opts.VAPID,
		sender:           opts.Sender,
		resolver:         opts.Resolver,
		concurrency:      concurrency,
		requestTimeout:   requestTimeout,
		fanoutDeadline:   fanoutDeadline,
		ttl:              ttl,
		urgency:          urgency,
		log:              logger,
		now:              now,
		defaultClient:    NewHTTPClient(opts.Resolver, nil),
	}, nil
}

// Push is notify.Pusher. It fans the notification out to the recipient
// account's devices and returns one target per device.
func (p *Pusher) Push(ctx context.Context, req notify.PushRequestInfo) (notify.PushResult, error) {
	tenantID, err := uuid.Parse(req.TenantID)
	if err != nil {
		// A malformed id is not an unresolved account and not a delivery failure:
		// it names the target as invalid. Returning an error here would let
		// deliverPush record the generic `push_failed`, which hides the cause.
		return notify.PushResult{Channel: notify.ChannelWebPush, Degraded: true, Gap: notify.GapInvalidTarget}, nil
	}
	sessionID, err := uuid.Parse(req.SessionID)
	if err != nil {
		return notify.PushResult{Channel: notify.ChannelWebPush, Degraded: true, Gap: notify.GapInvalidTarget}, nil
	}
	accountID, err := p.accountOfSession(ctx, tenantID, sessionID)
	if err != nil {
		return notify.PushResult{Channel: notify.ChannelWebPush, Degraded: true, Gap: "webpush_account_unresolved"}, nil
	}
	if accountID == uuid.Nil {
		// A sessionless notification or an ownership row with no account: no
		// target list can be derived, and guessing would push to the wrong
		// account's devices (design §4.1).
		return notify.PushResult{Channel: notify.ChannelWebPush, Degraded: true, Gap: "webpush_account_unresolved"}, nil
	}
	devices, err := p.devices.ListActiveNotificationDevices(ctx, tenantID, accountID)
	if err != nil {
		p.log.Warn("webpush device list failed", "err", err)
		return notify.PushResult{Channel: notify.ChannelWebPush, Degraded: true, Gap: "webpush_devices_unwired"}, nil
	}
	if len(devices) == 0 {
		return notify.PushResult{Channel: notify.ChannelWebPush, Degraded: true, Gap: "webpush_no_devices"}, nil
	}
	raw, payload, err := marshalPayload(Payload{
		NotificationID: req.NotificationID,
		SessionID:      req.SessionID,
		Title:          req.Title,
		Text:           req.Text,
		URL:            req.URL,
	})
	if err != nil {
		p.log.Warn("webpush payload rejected", "notificationId", req.NotificationID, "err", err)
		return notify.PushResult{Channel: notify.ChannelWebPush, Degraded: true, Gap: "webpush_payload_invalid"}, nil
	}
	if payload.Truncated {
		p.log.Info("webpush payload truncated", "notificationId", req.NotificationID, "bytes", len(raw))
	}
	targets := p.fanout(ctx, tenantID, accountID, sessionID, devices, raw)
	return notify.PushResult{Channel: notify.ChannelWebPush, Targets: targets}, nil
}

// fanout sends to every offline device with a bounded worker pool. It returns
// exactly one target per device in the device order, so the record is stable.
func (p *Pusher) fanout(ctx context.Context, tenantID, accountID, sessionID uuid.UUID,
	devices []store.NotificationDeviceRecord, plaintext []byte) []notify.PushTarget {
	fanoutCtx, cancel := context.WithTimeout(ctx, p.fanoutDeadline)
	defer cancel()
	targets := make([]notify.PushTarget, len(devices))
	jobs := make(chan int)
	var wg sync.WaitGroup

	workers := p.concurrency
	if workers > len(devices) {
		workers = len(devices)
	}
	if workers < 1 {
		workers = 1
	}
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for index := range jobs {
				targets[index] = p.deliver(fanoutCtx, tenantID, accountID, sessionID, devices[index], plaintext)
			}
		}()
	}
	for index := range devices {
		select {
		case jobs <- index:
		case <-fanoutCtx.Done():
			// The deadline passed while queueing: the remaining devices were
			// never reached and are recorded as such, not dropped.
			for remaining := index; remaining < len(devices); remaining++ {
				targets[remaining] = p.targetOf(devices[remaining], notify.TargetNotAttempted, 0)
			}
			close(jobs)
			wg.Wait()
			return targets
		}
	}
	close(jobs)
	wg.Wait()
	return targets
}

// deliver performs one device's attempt and classification.
func (p *Pusher) deliver(ctx context.Context, tenantID, accountID, sessionID uuid.UUID,
	device store.NotificationDeviceRecord, plaintext []byte) notify.PushTarget {
	if p.online(tenantID, accountID, sessionID, device) {
		return p.targetOf(device, notify.TargetSkippedOnline, 0)
	}
	origin, err := p.prepareEndpoint(ctx, device)
	if err != nil {
		p.log.Warn("webpush endpoint rejected at delivery", "deviceId", device.DeviceID, "err", err)
		return p.targetOf(device, notify.TargetFailed, 0)
	}
	keys, err := ParseKeys(device.P256DH, device.Auth)
	if err != nil {
		p.log.Warn("webpush subscription keys rejected", "deviceId", device.DeviceID, "err", err)
		return p.targetOf(device, notify.TargetFailed, 0)
	}
	body, err := Encrypt(plaintext, EncryptOptions{Keys: keys})
	if err != nil {
		p.log.Warn("webpush encryption failed", "deviceId", device.DeviceID, "err", err)
		return p.targetOf(device, notify.TargetFailed, 0)
	}
	authorization, err := p.vapid.Authorization(origin)
	if err != nil {
		// A local signing failure is a defect of this deployment's key material,
		// not the push service's answer: `unauthorized` is reserved for a real
		// 401/403. The attempt is still a failure, and the reason is recorded so an
		// operator can tell the two apart (design §3.4).
		p.log.Error("webpush VAPID token unavailable", "deviceId", device.DeviceID, "err", err)
		return p.targetOf(device, notify.TargetVAPIDSignFailed, 0)
	}
	headers := map[string]string{
		"Authorization":    authorization,
		"Content-Encoding": "aes128gcm",
		"Content-Type":     "application/octet-stream",
		"TTL":              fmt.Sprintf("%d", p.ttl),
		"Urgency":          p.urgency,
	}
	requestCtx, cancel := context.WithTimeout(ctx, p.requestTimeout)
	defer cancel()
	sender := p.sender
	if sender == nil {
		sender = p.defaultClient
	}
	response := sender.Do(requestCtx, Request{Endpoint: device.Endpoint, Origin: origin, Headers: headers, Body: body})
	status := classifyResponse(response)
	if status == notify.TargetGone {
		// The disable write is a separate durable fact from the push record
		// (design §4.2). It must not be lost just because the fan-out deadline
		// cancelled the request context, so it runs detached from that deadline
		// under its own short bound.
		goneCtx, goneCancel := context.WithTimeout(context.WithoutCancel(ctx), goneWriteTimeout)
		defer goneCancel()
		gone := p.now().UTC()
		if err := p.devices.MarkNotificationDeviceGone(goneCtx, tenantID, device.DeviceID, gone); err != nil {
			p.log.Warn("webpush disable of a gone device failed", "deviceId", device.DeviceID, "err", err)
		}
	}
	return p.targetOf(device, status, response.StatusCode)
}

// prepareEndpoint validates the stored endpoint and returns the origin the
// VAPID token is bound to. The validation repeats the subscribe-time policy
// before every request (design §3.2).
func (p *Pusher) prepareEndpoint(ctx context.Context, device store.NotificationDeviceRecord) (string, error) {
	if err := ValidateEndpointWithResolver(ctx, device.Endpoint, p.resolver); err != nil {
		return "", err
	}
	return EndpointOrigin(device.Endpoint)
}

// online asks the session-scoped presence seam. A nil seam reports offline, the
// conservative direction (a duplicate push beats a dropped one).
func (p *Pusher) online(tenantID, accountID, sessionID uuid.UUID, device store.NotificationDeviceRecord) bool {
	if p.presence == nil {
		return false
	}
	return p.presence.DeviceOnlineForSession(tenantID, accountID, sessionID, device.DeviceID)
}

func (p *Pusher) targetOf(device store.NotificationDeviceRecord, status string, statusCode int) notify.PushTarget {
	return notify.PushTarget{
		Kind:       "device",
		ID:         device.DeviceID,
		Status:     status,
		StatusCode: statusCode,
		At:         p.now().UTC(),
	}
}

// classifyResponse maps a push-service answer onto a target status (design
// §3.4). 404 and 410 both mean the subscription is gone; 401/403 means the
// deployment's key is refused (keep the device: a rotation, not a dead
// subscription); 413 and 429 are per-message conditions; everything else is a
// failure.
func classifyResponse(response Response) string {
	if response.Error != nil {
		return notify.TargetFailed
	}
	switch {
	case response.StatusCode >= 200 && response.StatusCode < 300:
		return notify.TargetSent
	case response.StatusCode == http.StatusNotFound, response.StatusCode == http.StatusGone:
		return notify.TargetGone
	case response.StatusCode == http.StatusUnauthorized, response.StatusCode == http.StatusForbidden:
		return notify.TargetUnauthorized
	case response.StatusCode == http.StatusRequestEntityTooLarge:
		return notify.TargetTooLarge
	case response.StatusCode == http.StatusTooManyRequests:
		return notify.TargetRateLimited
	default:
		return notify.TargetFailed
	}
}

// HTTPClient is the production Sender. It refuses redirects, validates the
// address the dialer actually connects to (closing the DNS-rebinding TOCTOU),
// and never keeps a connection pool larger than the fan-out needs.
type HTTPClient struct {
	client *http.Client
}

// NewHTTPClient builds the sender. resolver is the delivery-time DNS seam; nil
// uses notify's default resolver. transport is optional (tests may inject one
// whose dialer is already a loopback-safe fake, in which case the address
// policy still runs on the resolved IPs before the dial).
func NewHTTPClient(resolver notify.EndpointResolver, transport *http.Transport) *HTTPClient {
	if resolver == nil {
		resolver = notify.DefaultEndpointResolver
	}
	dialer := &net.Dialer{Timeout: defaultRequestTimeout}
	policy := &addressPolicy{
		resolver: resolver,
		dial:     dialer.DialContext,
	}
	if transport != nil {
		// The caller owns the base body; the address policy is still enforced by
		// wrapping the dial context below.
		transport.DialContext = policy.DialContext
	} else {
		transport = &http.Transport{
			DialContext:         policy.DialContext,
			ForceAttemptHTTP2:   true,
			MaxIdleConns:        defaultConcurrency * 2,
			MaxIdleConnsPerHost: defaultConcurrency,
			IdleConnTimeout:     90 * time.Second,
			TLSHandshakeTimeout: 10 * time.Second,
		}
	}
	return &HTTPClient{client: &http.Client{
		Transport: transport,
		// A push service never redirects a delivery: following one would send
		// the encrypted body and the VAPID token to an unvalidated origin.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Do performs one request.
func (c *HTTPClient) Do(ctx context.Context, request Request) Response {
	body := bytes.NewReader(request.Body)
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, request.Endpoint, body)
	if err != nil {
		// The error may name the URL, which is capability material; report the
		// failure without it.
		return Response{Error: errors.New("webpush: build the push request")}
	}
	for name, value := range request.Headers {
		httpRequest.Header.Set(name, value)
	}
	response, err := c.client.Do(httpRequest)
	if err != nil {
		if ctx.Err() != nil {
			// The per-request timeout is a transport-through-time condition, not a
			// subscription fact: it is a failure, never a `gone`.
			return Response{Error: ctx.Err()}
		}
		return Response{Error: errors.New("webpush: send the push request")}
	}
	defer response.Body.Close()
	// Drain a bounded amount so the connection can be reused; the body carries
	// no meaning for classification.
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxBodyDrain))
	return Response{StatusCode: response.StatusCode, RetryAfter: response.Header.Get("Retry-After")}
}

// addressPolicy re-checks the resolved IP inside the dial, so a rebind between
// the delivery-time resolution and the connection cannot reach an internal
// host. net.Dialer receives the resolved address, not the hostname, so the
// check applies to exactly the address that would be connected.
type addressPolicy struct {
	resolver notify.EndpointResolver
	// dial connects one already-validated IP. The production value is the
	// net.Dialer below; a test substitutes a recorder, so "no connection was
	// attempted" is provable rather than inferred.
	dial func(ctx context.Context, network, address string) (net.Conn, error)
}

// DialContext resolves and validates the address before dialing it.
func (a *addressPolicy) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("webpush: malformed dial address")
	}
	if literal := net.ParseIP(host); literal != nil {
		if err := notify.ValidatePublicEndpointIP(literal); err != nil {
			return nil, err
		}
		return a.dial(ctx, network, address)
	}
	lookupCtx, cancel := context.WithTimeout(ctx, dialLookupTimeout)
	defer cancel()
	addresses, err := a.resolver(lookupCtx, host)
	if err != nil {
		return nil, fmt.Errorf("webpush: endpoint host does not resolve")
	}
	var firstErr error
	for _, candidate := range addresses {
		if err := notify.ValidatePublicEndpointIP(candidate.IP); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		conn, err := a.dial(ctx, network, net.JoinHostPort(candidate.IP.String(), port))
		if err == nil {
			return conn, nil
		}
		firstErr = err
	}
	if firstErr == nil {
		firstErr = fmt.Errorf("webpush: endpoint host does not resolve")
	}
	return nil, firstErr
}
