package webpush

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/jixoai/keel/internal/notify"
)

// ErrEndpoint reports a push endpoint that fails the delivery-time policy. The
// error never contains the URL: endpoint paths are capability material.
var ErrEndpoint = errors.New("webpush: invalid push endpoint")

// Resolver resolves an endpoint hostname to addresses. It is the same seam the
// subscription validator uses (notify.EndpointResolver), injected so a test
// exercises the address policy without real DNS.
type Resolver func(ctx context.Context, host string) ([]net.IPAddr, error)

// ValidateEndpoint applies the registration-time endpoint policy again before a
// delivery attempt (design §3.2): absolute https, default https port only, no
// userinfo, no fragment, and every resolved address public unicast. The check
// runs before every request and repeats the same tables the subscribe path
// uses, so a subscription stored before a policy change cannot be delivered to
// an address the current policy denies.
//
// A failure is reported as TargetFailed by the sender and does not disable the
// device: an operator should see it, not lose the subscription silently.
func ValidateEndpoint(ctx context.Context, endpoint string, resolve Resolver) error {
	if resolve == nil {
		return ValidateEndpointWithResolver(ctx, endpoint, nil)
	}
	return ValidateEndpointWithResolver(ctx, endpoint, notify.EndpointResolver(resolve))
}

// ValidateEndpointWithResolver is ValidateEndpoint taking notify's resolver
// type, so callers that already hold one (the delivery path and tests) do not
// convert between identical function shapes.
func ValidateEndpointWithResolver(ctx context.Context, endpoint string, resolve notify.EndpointResolver) error {
	if err := notify.ValidateDeliveryEndpoint(ctx, endpoint, resolve); err != nil {
		if errors.Is(err, notify.ErrDeviceInvalid) {
			return fmt.Errorf("%w: %s", ErrEndpoint, endpointReason(err))
		}
		return err
	}
	return nil
}

// endpointReason strips the notify prefix from a policy error so the webpush
// error names the failed rule without echoing the endpoint.
func endpointReason(err error) string {
	message := err.Error()
	message = strings.TrimPrefix(message, notify.ErrDeviceInvalid.Error()+": ")
	return message
}

// EndpointOrigin returns the origin a VAPID JWT must name as `aud` (RFC 8292
// §2): scheme plus host, no path. It only accepts a URL the policy already
// validated; a caller therefore always pairs it with ValidateEndpoint.
func EndpointOrigin(endpoint string) (string, error) {
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Host == "" {
		return "", fmt.Errorf("%w: endpoint is not a URL", ErrEndpoint)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "https" {
		return "", fmt.Errorf("%w: endpoint must be https", ErrEndpoint)
	}
	host := strings.ToLower(parsed.Host)
	if port := parsed.Port(); port != "" && port != "443" {
		return "", fmt.Errorf("%w: endpoint must use the default https port", ErrEndpoint)
	}
	// 443 is the only allowed explicit port; the origin form other push
	// services compare against is the host without it.
	if strings.HasSuffix(host, ":443") {
		host = strings.TrimSuffix(host, ":443")
	}
	return scheme + "://" + host, nil
}
