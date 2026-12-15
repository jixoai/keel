// Channel dispatch for the one fallback push (change keel-notify-devices, #349
// stage 3).
//
// pushPlan names the channel a notification's consumer set asks for: `native`
// for an operating-system consumer, `web` for a client consumer that declared a
// service worker, `in_page` (degraded) without one. The composite pusher routes
// `web` to the Web Push sender and everything else to the deployment's existing
// pusher; a channel with no implementation reports a named gap, never a fake
// success.
//
// An unconfigured Web Push deployment (no VAPID triple) passes
// ErrWebPushUnconfigured: the web channel then records `webpush_unconfigured`
// and the rest of the notification surface keeps working (design §3.1).

package notify

import (
	"context"
	"errors"
)

// ErrWebPushUnconfigured marks a deployment whose Web Push keys are absent. It
// is a configuration fact, not an implementation gap: the same code path works
// as soon as the deployment sets the VAPID triple.
var ErrWebPushUnconfigured = errors.New("notify: Web Push is not configured in this deployment")

// CompositePusher dispatches one push request by its plan channel.
type CompositePusher struct {
	// senders maps a plan channel to its implementation. A nil entry or a
	// missing key is a named degradation.
	senders map[string]Pusher
	// fallback is the sender a plan channel with no entry uses (the deployment's
	// single native/in-page implementation). Nil means no fallback exists.
	fallback Pusher
	// webPushUnconfigured, when non-nil, is what the `web` channel reports
	// instead of sending: the deployment has no VAPID keys.
	webPushUnconfigured error
}

// NewCompositePusher builds the dispatcher. senders may be empty; fallback is
// the sender every unrouted channel uses (it may be nil). An unconfigured
// argument marks the deployment as Web Push-less.
func NewCompositePusher(senders map[string]Pusher, webPushUnconfigured error) *CompositePusher {
	return &CompositePusher{
		senders:             senders,
		webPushUnconfigured: webPushUnconfigured,
	}
}

// WithFallback sets the sender unrouted channels use and returns the composite.
func (c *CompositePusher) WithFallback(fallback Pusher) *CompositePusher {
	c.fallback = fallback
	if c.senders == nil {
		c.senders = make(map[string]Pusher)
	}
	if fallback != nil {
		// The fallback also answers its own plan channel when the map has no
		// explicit entry, so a deployment with one generic sender keeps its
		// previous behaviour.
		if _, present := c.senders[ConsumerNative]; !present {
			c.senders[ConsumerNative] = fallback
		}
		if _, present := c.senders["in_page"]; !present {
			c.senders["in_page"] = fallback
		}
	}
	return c
}

// Push dispatches by req.Channel.
func (c *CompositePusher) Push(ctx context.Context, req PushRequestInfo) (PushResult, error) {
	if c == nil {
		return PushResult{Degraded: true, Gap: "pusher_unavailable"}, nil
	}
	if req.Channel == ChannelWeb {
		if c.webPushUnconfigured != nil {
			return PushResult{Channel: ChannelWebPush, Degraded: true, Gap: "webpush_unconfigured"}, nil
		}
		if web, present := c.senders[ChannelWeb]; present && web != nil {
			// A webpush sender that fails is a failed push, not a silent gap: the
			// error propagates so deliverPush records push_failed.
			return web.Push(ctx, req)
		}
		return PushResult{Channel: ChannelWebPush, Degraded: true, Gap: "webpush_unconfigured"}, nil
	}
	if sender, present := c.senders[req.Channel]; present && sender != nil {
		return sender.Push(ctx, req)
	}
	if c.fallback != nil {
		return c.fallback.Push(ctx, req)
	}
	return PushResult{Degraded: true, Gap: "pusher_unavailable"}, nil
}
