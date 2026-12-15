package webpush

// The real HTTP transport's policy: the dialer's address check (the half of the
// SSRF defense a request-URL check cannot provide), the redirect refusal, and a
// bounded lookup. The dial seam is injectable, so "no connection was attempted"
// is proven rather than inferred; an httptest server listens on loopback, which
// the production policy refuses by design.

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/notify"
)

// recordingDial counts the addresses the policy actually dialed.
type recordingDial struct {
	mu     sync.Mutex
	dialed []string
}

func (d *recordingDial) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	d.mu.Lock()
	d.dialed = append(d.dialed, address)
	d.mu.Unlock()
	var inner net.Dialer
	return inner.DialContext(ctx, network, address)
}

func (d *recordingDial) addresses() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.dialed...)
}

// policyWith builds the production policy over the recording dial.
func policyWith(resolver notify.EndpointResolver, dial *recordingDial) *addressPolicy {
	return &addressPolicy{resolver: resolver, dial: dial.DialContext}
}

// TestDialPolicyRefusesPrivateAddresses: every resolved private/loopback address
// is refused before a connection attempt.
func TestDialPolicyRefusesPrivateAddresses(t *testing.T) {
	for name, address := range map[string]string{
		"loopback":    "127.0.0.1",
		"private":     "10.1.2.3",
		"link local":  "169.254.169.254",
		"cg nat":      "100.64.0.9",
		"ipv6 unique": "fd00::1",
		"ipv4 mapped": "::ffff:127.0.0.1",
		"multicast":   "224.0.0.1",
	} {
		dial := &recordingDial{}
		policy := policyWith(func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: net.ParseIP(address)}}, nil
		}, dial)
		if _, err := policy.DialContext(context.Background(), "tcp", "push.example.test:443"); err == nil {
			t.Fatalf("%s: dialed", name)
		} else if !errors.Is(err, notify.ErrDeviceInvalid) {
			t.Fatalf("%s: err = %v, want the address-policy sentinel", name, err)
		}
		if got := dial.addresses(); len(got) != 0 {
			t.Fatalf("%s: dialed %v despite the refusal", name, got)
		}
	}
}

// TestDialPolicyRefusesALiteralPrivateAddress: a literal in the URL is judged
// without any lookup (design §3.2).
func TestDialPolicyRefusesALiteralPrivateAddress(t *testing.T) {
	dial := &recordingDial{}
	policy := policyWith(nil, dial)
	for name, address := range map[string]string{
		"loopback": "127.0.0.1:443",
		"private":  "10.1.2.3:443",
	} {
		if _, err := policy.DialContext(context.Background(), "tcp", address); err == nil {
			t.Fatalf("%s: dialed", name)
		}
	}
	if got := dial.addresses(); len(got) != 0 {
		t.Fatalf("a literal private address was dialed: %v", got)
	}
}

// TestDialPolicyDialsAPublicAnswer is the positive control: a public answer is
// dialed at the resolved address, never at the hostname.
func TestDialPolicyDialsAPublicAnswer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer server.Close()
	_, serverPort, err := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	dial := &recordingDial{}
	policy := policyWith(func(context.Context, string) ([]net.IPAddr, error) {
		// 93.184.216.34 is public; the recorder dials it (and fails to connect in
		// the test sandbox, which is fine: the policy decision is what is asserted).
		return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}, nil
	}, dial)
	_, err = policy.DialContext(context.Background(), "tcp", "push.example.test:"+serverPort)
	got := dial.addresses()
	if len(got) != 1 || got[0] != "93.184.216.34:"+serverPort {
		t.Fatalf("dialed %v, want the resolved public address once", got)
	}
	if err != nil && errors.Is(err, notify.ErrDeviceInvalid) {
		t.Fatalf("the public answer was refused by the policy: %v", err)
	}
}

// TestDialPolicyBoundsItsLookup: a hostile DNS server cannot hold the dial past
// the policy's own lookup window.
func TestDialPolicyBoundsItsLookup(t *testing.T) {
	policy := policyWith(func(ctx context.Context, _ string) ([]net.IPAddr, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}, &recordingDial{})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	started := time.Now()
	if _, err := policy.DialContext(ctx, "tcp", "push.example.test:443"); err == nil {
		t.Fatal("a stalled lookup dialed")
	}
	if elapsed := time.Since(started); elapsed > 6*time.Second {
		t.Fatalf("the lookup was not bounded: %v", elapsed)
	}
}

// TestNewHTTPClientRefusesRedirects pins the redirect policy: a push service
// that redirects must not be followed, because the redirect target would receive
// the encrypted body and the VAPID token without a fresh address check.
func TestNewHTTPClientRefusesRedirects(t *testing.T) {
	client := NewHTTPClient(notify.DefaultEndpointResolver, &http.Transport{})
	if client.client.CheckRedirect == nil {
		t.Fatal("the client has no redirect policy")
	}
	err := client.client.CheckRedirect(nil, nil)
	if !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatalf("redirect policy = %v, want http.ErrUseLastResponse (a non-followed redirect)", err)
	}
	// The redirect answer is returned to the caller and classified as a failure
	// (3xx is not 2xx/404/410/429/413).
	for _, status := range []int{http.StatusMovedPermanently, http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		if got := classifyResponse(Response{StatusCode: status}); got != notify.TargetFailed {
			t.Fatalf("%d classified as %q, want failed", status, got)
		}
	}
}

// TestHTTPClientBuildFailureNamesNoEndpoint: a request that cannot be built
// reports the failure without echoing the endpoint (capability material).
func TestHTTPClientBuildFailureNamesNoEndpoint(t *testing.T) {
	client := NewHTTPClient(notify.DefaultEndpointResolver, &http.Transport{})
	response := client.Do(context.Background(), Request{
		Endpoint: "https://push.example.test/secret-capability-path",
		Body:     []byte("body"),
	})
	_ = response
	// A control character in the URL makes NewRequest fail; the error must not
	// carry the URL.
	response = client.Do(context.Background(), Request{Endpoint: "https://push.example.test/\x00path", Body: []byte("body")})
	if response.Error == nil {
		t.Fatalf("a malformed endpoint produced status %d", response.StatusCode)
	}
	if strings.Contains(response.Error.Error(), "secret-capability") || strings.Contains(response.Error.Error(), "push.example.test") {
		t.Fatalf("the error echoes the endpoint: %v", response.Error)
	}
}

// TestEndpointOriginShape pins the aud value: scheme and host only, with 443
// folded away and no path or query.
func TestEndpointOriginShape(t *testing.T) {
	for endpoint, want := range map[string]string{
		"https://push.example.test/push/abc":        "https://push.example.test",
		"https://push.example.test:443/push/abc":    "https://push.example.test",
		"https://PUSH.Example.TEST/push/abc":        "https://push.example.test",
		"https://fcm.googleapis.com/fcm/send/x?y=z": "https://fcm.googleapis.com",
	} {
		origin, err := EndpointOrigin(endpoint)
		if err != nil {
			t.Fatalf("origin(%q): %v", endpoint, err)
		}
		if origin != want {
			t.Fatalf("origin(%q) = %q, want %q", endpoint, origin, want)
		}
	}
	for _, endpoint := range []string{
		"http://push.example.test/a",
		"https://push.example.test:8443/a",
		"",
	} {
		if _, err := EndpointOrigin(endpoint); err == nil {
			t.Fatalf("origin(%q) accepted", endpoint)
		}
	}
}
