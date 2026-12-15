package webpush

// The delivery-time endpoint policy (design §3.2, task 3.1): the same tables the
// subscribe path applies, re-run before every delivery request through an
// injected resolver. A subscription whose endpoint now fails is reported as a
// failed target and is never auto-disabled.

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/notify"
)

// errTestResolve is an injected DNS failure.
var errTestResolve = errors.New("test resolver: no answer")

// publicEndpointResolver returns one public address for any host.
func publicEndpointResolver(ctx context.Context, host string) ([]net.IPAddr, error) {
	return resolverAlways("93.184.216.34")(ctx, host)
}

func TestValidateEndpointTable(t *testing.T) {
	for name, tc := range map[string]struct {
		endpoint  string
		resolver  notify.EndpointResolver
		wantError bool
	}{
		"public https":            {"https://push.example.test/push/abc", publicEndpointResolver, false},
		"https with explicit 443": {"https://push.example.test:443/push/abc", publicEndpointResolver, false},
		"literal public ip":       {"https://93.184.216.34/push", nil, false},
		"http scheme":             {"http://push.example.test/push", publicEndpointResolver, true},
		"non-443 port":            {"https://push.example.test:8443/push", publicEndpointResolver, true},
		"userinfo":                {"https://user:pass@push.example.test/push", publicEndpointResolver, true},
		"fragment":                {"https://push.example.test/push#frag", publicEndpointResolver, true},
		"empty":                   {"", publicEndpointResolver, true},
		"no host":                 {"https:///push", publicEndpointResolver, true},
		"loopback literal":        {"https://127.0.0.1/push", nil, true},
		"private literal":         {"https://10.1.2.3/push", nil, true},
		"link-local literal":      {"https://169.254.169.254/push", nil, true},
		"ipv6 loopback literal":   {"https://[::1]/push", nil, true},
		"ipv6 ula literal":        {"https://[fd00::1]/push", nil, true},
		"mapped loopback":         {"https://[::ffff:127.0.0.1]/push", nil, true},
		"host resolving loopback": {"https://push.example.test/push", func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
		}, true},
		"host resolving private": {"https://push.example.test/push", func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: net.ParseIP("10.0.0.1")}}, nil
		}, true},
		"host resolving cgnat": {"https://push.example.test/push", func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: net.ParseIP("100.64.0.1")}}, nil
		}, true},
		"mixed answers": {"https://push.example.test/push", func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{
				{IP: net.ParseIP("93.184.216.34")},
				{IP: net.ParseIP("10.0.0.1")},
			}, nil
		}, true},
		"unresolvable": {"https://push.example.test/push", func(context.Context, string) ([]net.IPAddr, error) {
			return nil, errTestResolve
		}, true},
		"empty answer": {"https://push.example.test/push", func(context.Context, string) ([]net.IPAddr, error) {
			return nil, nil
		}, true},
	} {
		err := ValidateEndpointWithResolver(context.Background(), tc.endpoint, tc.resolver)
		if tc.wantError && err == nil {
			t.Fatalf("%s: accepted %q", name, tc.endpoint)
		}
		if !tc.wantError && err != nil {
			t.Fatalf("%s: rejected %q: %v", name, tc.endpoint, err)
		}
		// The error names the failed rule, never the endpoint.
		if err != nil && tc.endpoint != "" {
			if strings.Contains(err.Error(), tc.endpoint) {
				t.Fatalf("%s: the error echoes the endpoint: %v", name, err)
			}
		}
	}
}

func TestValidatePublicEndpointIPTable(t *testing.T) {
	for name, tc := range map[string]struct {
		ip   string
		want bool // true = public (accepted)
	}{
		// IPv4
		"public":          {"93.184.216.34", true},
		"loopback":        {"127.0.0.1", false},
		"loopback range":  {"127.1.2.3", false},
		"private 10/8":    {"10.1.2.3", false},
		"private 172.16":  {"172.16.5.4", false},
		"private 192.168": {"192.168.1.9", false},
		"link local":      {"169.254.169.254", false},
		"cgnat":           {"100.64.0.9", false},
		"test net 1":      {"192.0.2.5", false},
		"test net 2":      {"198.51.100.5", false},
		"test net 3":      {"203.0.113.5", false},
		"benchmarking":    {"198.18.0.5", false},
		"multicast":       {"224.0.0.1", false},
		"reserved":        {"240.0.0.1", false},
		"this network":    {"0.0.0.0", false},
		"broadcast":       {"255.255.255.255", false},
		// IPv6
		"ipv6 public":          {"2606:4700::1111", true},
		"ipv6 unspecified":     {"::", false},
		"ipv6 loopback":        {"::1", false},
		"ipv6 ula":             {"fd00::1", false},
		"ipv6 link local":      {"fe80::1", false},
		"ipv6 site local":      {"fec0::1", false},
		"ipv6 documentation":   {"2001:db8::1", false},
		"ipv6 multicast":       {"ff02::1", false},
		"nat64":                {"64:ff9b::1", false},
		"6to4":                 {"2002::1", false},
		"teredo":               {"2001::1", false},
		"ipv4 mapped loopback": {"::ffff:127.0.0.1", false},
		"ipv4 mapped private":  {"::ffff:10.0.0.1", false},
		"ipv4 mapped public":   {"::ffff:93.184.216.34", true},
	} {
		ip := net.ParseIP(tc.ip)
		if ip == nil {
			t.Fatalf("%s: bad test address %q", name, tc.ip)
		}
		err := notify.ValidatePublicEndpointIP(ip)
		if tc.want && err != nil {
			t.Fatalf("%s (%s): rejected a public address: %v", name, tc.ip, err)
		}
		if !tc.want && err == nil {
			t.Fatalf("%s (%s): accepted a non-public address", name, tc.ip)
		}
	}
}
