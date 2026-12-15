package fetchurl

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/jixoai/keel/internal/notify"
)

// validateURL applies the scheme/port/authority gate and resolves the host to
// check every returned address against the public-address table.
func (s *Service) validateURL(ctx context.Context, raw string) (string, error) {
	if raw == "" || len(raw) > MaxURLLength {
		return "", fmt.Errorf("%w: url must be 1-%d bytes", ErrInvalidURL, MaxURLLength)
	}
	if strings.IndexFunc(raw, unicode.IsControl) >= 0 {
		return "", fmt.Errorf("%w: url contains control characters", ErrInvalidURL)
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Opaque != "" || parsed.Scheme != "https" || parsed.Host == "" {
		return "", fmt.Errorf("%w: url must be an absolute https url", ErrInvalidURL)
	}
	if port := parsed.Port(); port != "" && port != "443" {
		return "", fmt.Errorf("%w: url must use the default https port", ErrInvalidURL)
	}
	if parsed.User != nil {
		return "", fmt.Errorf("%w: url must not carry userinfo", ErrInvalidURL)
	}
	if parsed.Fragment != "" {
		return "", fmt.Errorf("%w: url must not carry a fragment", ErrInvalidURL)
	}
	host := parsed.Hostname()
	if host == "" || strings.Contains(host, "%") {
		return "", fmt.Errorf("%w: url must name a host without a zone", ErrInvalidURL)
	}
	if err := checkPublicHost(ctx, host, s.resolver); err != nil {
		return "", err
	}
	return parsed.String(), nil
}

func checkPublicHost(ctx context.Context, host string, resolve notify.EndpointResolver) error {
	if literal := net.ParseIP(host); literal != nil {
		if err := notify.ValidatePublicEndpointIP(literal); err != nil {
			return fmt.Errorf("%w: address is not public", ErrBlockedAddress)
		}
		return nil
	}
	lookupCtx, cancel := context.WithTimeout(ctx, dialLookupTimeout)
	defer cancel()
	addrs, err := resolve(lookupCtx, host)
	if err != nil || len(addrs) == 0 {
		return fmt.Errorf("%w: host does not resolve", ErrBlockedAddress)
	}
	for _, addr := range addrs {
		if err := notify.ValidatePublicEndpointIP(addr.IP); err != nil {
			return fmt.Errorf("%w: address is not public", ErrBlockedAddress)
		}
	}
	return nil
}

type dialPolicy struct {
	resolver      notify.EndpointResolver
	dial          func(ctx context.Context, network, address string) (net.Conn, error)
	lookupTimeout time.Duration
}

// DialContext resolves and validates the address before dialing it. It is the
// second (connection-time) check: a rebind between validateURL and dial cannot
// reach an internal host because only validated candidate IPs are dialed.
func (p *dialPolicy) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("%w: malformed dial address", ErrBlockedAddress)
	}
	if literal := net.ParseIP(host); literal != nil {
		if err := notify.ValidatePublicEndpointIP(literal); err != nil {
			return nil, fmt.Errorf("%w: address is not public", ErrBlockedAddress)
		}
		return p.dial(ctx, network, address)
	}
	lookupCtx, cancel := context.WithTimeout(ctx, p.lookupTimeout)
	defer cancel()
	addrs, err := p.resolver(lookupCtx, host)
	if err != nil || len(addrs) == 0 {
		return nil, fmt.Errorf("%w: host does not resolve", ErrBlockedAddress)
	}
	var lastErr error
	for _, candidate := range addrs {
		if err := notify.ValidatePublicEndpointIP(candidate.IP); err != nil {
			lastErr = fmt.Errorf("%w: address is not public", ErrBlockedAddress)
			continue
		}
		conn, err := p.dial(ctx, network, net.JoinHostPort(candidate.IP.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = fmt.Errorf("%w: dial failed", ErrUpstream)
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("%w: host does not resolve", ErrBlockedAddress)
	}
	return nil, lastErr
}
