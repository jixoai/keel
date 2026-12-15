package harnessapi

// GET /v1/notifications/vapid (change keel-notify-devices, #349 stage 3): the
// public key plus subject when the deployment is configured, 503
// push_unconfigured when it is not, and the private key nowhere.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/notify"
)

// fakeVAPID is the public projection the route reads. The struct has no
// private-key field, which is the point of the seam.
type fakeVAPID struct {
	publicKey string
	subject   string
}

func (f *fakeVAPID) PublicKey() string { return f.publicKey }
func (f *fakeVAPID) Subject() string   { return f.subject }

// vapidServer builds a server over the existing device fixture with the given
// VAPID seam (nil leaves the endpoint unconfigured).
func vapidServer(t *testing.T, source VAPIDPublicKeySource) (*httptest.Server, *notifyDeviceAPI) {
	t.Helper()
	api := newNotifyDeviceAPI(t)
	api.server.Close()
	service := notify.NewService(notify.Options{
		Store:   notify.NewMemoryStore(),
		Devices: notify.NewDeviceStore(api.store),
		Logger:  testLogger(),
		Now:     api.clock.Now,
	})
	server := httptest.NewServer(New(Config{
		Notifications: service, VAPID: source, Access: api.access, Logger: testLogger(),
	}))
	t.Cleanup(server.Close)
	api.service = service
	api.server = server
	return server, api
}

func TestNotificationVAPIDConfigured(t *testing.T) {
	source := &fakeVAPID{
		// RFC 8292 Figure 2's k parameter: a real public key, no secret.
		publicKey: "BA1Hxzyi1RUM1b5wjxsn7nGxAszw2u61m164i3MrAIxHF6YK5h4SDYic-dRuU_RCPCfA5aq9ojSwk5Y2EmClBPs",
		subject:   "mailto:push@example.test",
	}
	_, api := vapidServer(t, source)
	status, body := api.request(t, http.MethodGet, "/v1/notifications/vapid", api.tenant, nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %s", status, body)
	}
	var response struct {
		PublicKey string `json:"publicKey"`
		Subject   string `json:"subject"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		t.Fatalf("decode: %v (%s)", err, body)
	}
	if response.PublicKey != source.publicKey || response.Subject != source.subject {
		t.Fatalf("response = %+v", response)
	}
	// Neither key material nor any secret may appear anywhere in the answer.
	for _, forbidden := range []string{"private", "p256dh", "auth", "endpoint"} {
		if strings.Contains(string(body), forbidden) {
			t.Fatalf("response carries %q: %s", forbidden, body)
		}
	}
}

func TestNotificationVAPIDUnconfiguredIs503(t *testing.T) {
	for name, source := range map[string]VAPIDPublicKeySource{
		"nil seam":     nil,
		"empty key":    &fakeVAPID{},
		"subject only": &fakeVAPID{subject: "mailto:push@example.test"},
	} {
		_, api := vapidServer(t, source)
		status, body := api.request(t, http.MethodGet, "/v1/notifications/vapid", api.tenant, nil)
		if status != http.StatusServiceUnavailable {
			t.Fatalf("%s: status = %d, want 503 (%s)", name, status, body)
		}
		// 503 push_unconfigured, never 501: the route exists, the deployment
		// lacks the channel.
		var envelope struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(body, &envelope); err != nil || envelope.Code != "push_unconfigured" {
			t.Fatalf("%s: body = %s", name, body)
		}
	}
}

func TestNotificationVAPIDRequiresAuthenticationAndKey(t *testing.T) {
	_, api := vapidServer(t, &fakeVAPID{publicKey: "key", subject: "mailto:x@example.test"})
	// No tenant header: the route refuses before the handler.
	if status, body := api.request(t, http.MethodGet, "/v1/notifications/vapid", uuid.Nil, nil); status != http.StatusUnauthorized {
		t.Fatalf("missing tenant = %d (%s)", status, body)
	}
	// A caller without notification.read is denied, even though the key is
	// public information: the route keeps the one permission model.
	api.access.decisions = map[string]access.Decision{
		access.KeyNotificationRead: {Allow: false, Key: access.KeyNotificationRead, Reason: access.ReasonMissingGrant},
	}
	if status, body := api.request(t, http.MethodGet, "/v1/notifications/vapid", api.tenant, nil); status != http.StatusForbidden {
		t.Fatalf("missing notification.read = %d (%s)", status, body)
	}
}
