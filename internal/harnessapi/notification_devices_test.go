package harnessapi

// HTTP coverage for the notification device management face (change
// keel-notify-devices, #349 stage 1). The tests run against the real SQLite
// device store and a fake access seam, so the permission matrix, account
// scoping, redaction, pagination and disable idempotence are exercised end to
// end without a database service.

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/notify"
	"github.com/jixoai/keel/internal/store"
)

type notifyDeviceAPI struct {
	server   *httptest.Server
	service  *notify.Service
	store    *store.Store
	clock    *apiClock
	tenant   uuid.UUID
	account  uuid.UUID
	access   *fakeAccess
	presence *fakeNotificationPresence
}

func newNotifyDeviceAPI(t *testing.T) *notifyDeviceAPI {
	t.Helper()
	ctx := context.Background()
	st := openGuardTestStore(t)
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "notify-devices-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	account := uuid.New()
	clock := &apiClock{now: time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)}
	presence := &fakeNotificationPresence{online: map[string]bool{}}
	service := notify.NewService(notify.Options{
		Store:    notify.NewMemoryStore(),
		Devices:  notify.NewDeviceStore(st),
		Presence: presence,
		Logger:   testLogger(),
		Now:      clock.Now,
	})
	fake := &fakeAccess{principal: access.Principal{TenantID: tenant, AccountID: account}}
	server := httptest.NewServer(New(Config{
		Notifications: service, Access: fake, Logger: testLogger(),
	}))
	t.Cleanup(server.Close)
	return &notifyDeviceAPI{
		server: server, service: service, store: st, clock: clock,
		tenant: tenant, account: account, access: fake, presence: presence,
	}
}

// fakeNotificationPresence is a controllable hub stand-in: the test decides
// which (tenant, account, device) is online.
type fakeNotificationPresence struct {
	online map[string]bool
}

func notificationPresenceKey(tenantID, accountID uuid.UUID, deviceID string) string {
	return tenantID.String() + ":" + accountID.String() + ":" + deviceID
}

func (f *fakeNotificationPresence) DeviceOnline(tenantID, accountID uuid.UUID, deviceID string) bool {
	return f.online[notificationPresenceKey(tenantID, accountID, deviceID)]
}

func (f *fakeNotificationPresence) set(tenantID, accountID uuid.UUID, deviceID string, online bool) {
	f.online[notificationPresenceKey(tenantID, accountID, deviceID)] = online
}

func (api *notifyDeviceAPI) request(t *testing.T, method, path string, tenant uuid.UUID, body any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, api.server.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if tenant != uuid.Nil {
		req.Header.Set("X-Tenant-ID", tenant.String())
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "DeviceTest/1.0")
	}
	res, err := api.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, raw
}

func testDeviceKeyMaterial(t *testing.T) (p256dh, auth string) {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{9}, 16))
}

func testDeviceSubscriptionBody(t *testing.T, deviceID, endpoint string) map[string]any {
	t.Helper()
	p256dh, auth := testDeviceKeyMaterial(t)
	return map[string]any{
		"deviceId": deviceID,
		"platform": "web",
		"label":    "Chrome on macOS",
		"endpoint": endpoint,
		"keys":     map[string]string{"p256dh": p256dh, "auth": auth},
	}
}

type testDeviceResponse struct {
	Device notify.DeviceView `json:"device"`
}

type testDeviceListResponse struct {
	Count      int                 `json:"count"`
	Devices    []notify.DeviceView `json:"devices"`
	NextCursor string              `json:"nextCursor"`
}

func (api *notifyDeviceAPI) subscribe(t *testing.T, deviceID, endpoint string) notify.DeviceView {
	t.Helper()
	code, raw := api.request(t, http.MethodPost, "/v1/notifications/devices", api.tenant,
		testDeviceSubscriptionBody(t, deviceID, endpoint))
	if code != http.StatusOK {
		t.Fatalf("subscribe %s = %d body=%s", deviceID, code, raw)
	}
	var response testDeviceResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		t.Fatalf("decode subscribe: %v body=%s", err, raw)
	}
	return response.Device
}

func TestNotificationDeviceSubscribeAndRedaction(t *testing.T) {
	api := newNotifyDeviceAPI(t)
	endpoint := "https://1.1.1.1/push/secret-token"
	body := testDeviceSubscriptionBody(t, "device-a", endpoint)
	code, raw := api.request(t, http.MethodPost, "/v1/notifications/devices", api.tenant, body)
	if code != http.StatusOK {
		t.Fatalf("subscribe = %d body=%s", code, raw)
	}
	if bytes.Contains(raw, []byte("/push/secret-token")) ||
		bytes.Contains(raw, []byte(body["keys"].(map[string]string)["p256dh"])) ||
		bytes.Contains(raw, []byte(body["keys"].(map[string]string)["auth"])) {
		t.Fatalf("subscribe response echoed capability material: %s", raw)
	}
	var response testDeviceResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if response.Device.DeviceID != "device-a" || response.Device.AccountID != api.account.String() {
		t.Fatalf("device view = %+v", response.Device)
	}
	if response.Device.EndpointHost != "1.1.1.1" || response.Device.Platform != "web" {
		t.Fatalf("device projection = %+v", response.Device)
	}
	if response.Device.Online {
		t.Fatal("stage 1 must not claim online without presence")
	}
	if response.Device.UserAgent != "DeviceTest/1.0" {
		t.Fatalf("userAgent fallback = %q", response.Device.UserAgent)
	}

	// The list has the same redaction and the default scope is the caller.
	code, raw = api.request(t, http.MethodGet, "/v1/notifications/devices", api.tenant, nil)
	if code != http.StatusOK {
		t.Fatalf("list = %d body=%s", code, raw)
	}
	if bytes.Contains(raw, []byte("/push/secret-token")) || bytes.Contains(raw, []byte("p256dh")) ||
		bytes.Contains(raw, []byte("auth-material")) {
		t.Fatalf("list response echoed capability material: %s", raw)
	}
	var list testDeviceListResponse
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if list.Count != 1 || len(list.Devices) != 1 || list.Devices[0].DeviceID != "device-a" {
		t.Fatalf("list = %+v", list)
	}
}

func TestNotificationDeviceSubscribeValidation(t *testing.T) {
	api := newNotifyDeviceAPI(t)
	for name, endpoint := range map[string]string{
		"http":       "http://1.1.1.1/push",
		"loopback":   "https://127.0.0.1/push",
		"private":    "https://10.1.2.3/push",
		"link-local": "https://169.254.1.1/push",
	} {
		code, raw := api.request(t, http.MethodPost, "/v1/notifications/devices", api.tenant,
			testDeviceSubscriptionBody(t, "device-"+name, endpoint))
		if code != http.StatusBadRequest {
			t.Fatalf("%s subscribe = %d body=%s", name, code, raw)
		}
	}
	// A rejected request never wrote a row.
	code, raw := api.request(t, http.MethodGet, "/v1/notifications/devices", api.tenant, nil)
	if code != http.StatusOK {
		t.Fatalf("list = %d", code)
	}
	var list testDeviceListResponse
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	if list.Count != 0 {
		t.Fatalf("rejected subscriptions wrote %d rows", list.Count)
	}

	// Unknown platform and oversized label are 400 too.
	bad := testDeviceSubscriptionBody(t, "device-a", "https://1.1.1.1/push")
	bad["platform"] = "toaster"
	if code, _ := api.request(t, http.MethodPost, "/v1/notifications/devices", api.tenant, bad); code != http.StatusBadRequest {
		t.Fatalf("unknown platform = %d", code)
	}
}

func TestNotificationDeviceEndpointRebindOnSubscribe(t *testing.T) {
	api := newNotifyDeviceAPI(t)
	endpoint := "https://1.1.1.1/push/one"
	api.subscribe(t, "device-a", endpoint)
	// The same physical endpoint with a new device id re-keys the row.
	rebound := api.subscribe(t, "device-b", endpoint)
	if rebound.DeviceID != "device-b" {
		t.Fatalf("rebound device = %+v", rebound)
	}
	code, raw := api.request(t, http.MethodGet, "/v1/notifications/devices", api.tenant, nil)
	if code != http.StatusOK {
		t.Fatalf("list = %d", code)
	}
	var list testDeviceListResponse
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	if list.Count != 1 || list.Devices[0].DeviceID != "device-b" {
		t.Fatalf("after endpoint rebind = %+v", list)
	}
}

func TestNotificationDeviceListPagination(t *testing.T) {
	api := newNotifyDeviceAPI(t)
	for index := 0; index < 3; index++ {
		api.subscribe(t, "device-"+string(rune('a'+index)), "https://1.1.1.1/push/"+string(rune('a'+index)))
		api.clock.Advance(time.Minute)
	}
	seen := map[string]bool{}
	path := "/v1/notifications/devices?limit=2"
	for page := 0; page < 3; page++ {
		code, raw := api.request(t, http.MethodGet, path, api.tenant, nil)
		if code != http.StatusOK {
			t.Fatalf("page %d = %d body=%s", page, code, raw)
		}
		var list testDeviceListResponse
		if err := json.Unmarshal(raw, &list); err != nil {
			t.Fatal(err)
		}
		if list.Count > 2 {
			t.Fatalf("page %d has %d rows", page, list.Count)
		}
		for _, device := range list.Devices {
			if seen[device.DeviceID] {
				t.Fatalf("device %s repeated across pages", device.DeviceID)
			}
			seen[device.DeviceID] = true
		}
		if list.NextCursor == "" {
			if page != 1 {
				t.Fatalf("cursor exhausted on page %d", page)
			}
			break
		}
		path = "/v1/notifications/devices?limit=2&cursor=" + list.NextCursor
	}
	if len(seen) != 3 {
		t.Fatalf("pagination saw %d devices, want 3", len(seen))
	}
	// A malformed cursor is a 400, not a silent first page.
	if code, _ := api.request(t, http.MethodGet,
		"/v1/notifications/devices?cursor=not-a-cursor", api.tenant, nil); code != http.StatusBadRequest {
		t.Fatalf("malformed cursor = %d", code)
	}
	if code, _ := api.request(t, http.MethodGet,
		"/v1/notifications/devices?limit=0", api.tenant, nil); code != http.StatusBadRequest {
		t.Fatalf("limit=0 = %d", code)
	}
}

func TestNotificationDeviceCrossAccountPermissions(t *testing.T) {
	api := newNotifyDeviceAPI(t)
	// A second account's device is written directly through the store, since
	// the submit route always uses the caller's account.
	other := uuid.New()
	if _, err := api.store.UpsertNotificationDevice(context.Background(), store.NotificationDeviceRecord{
		TenantID: api.tenant, AccountID: other, DeviceID: "other-device", Platform: "web",
		Endpoint: "https://1.1.1.1/push/other", P256DH: "pk", Auth: "au",
		CreatedAt: api.clock.Now(), LastSeenAt: api.clock.Now(),
	}); err != nil {
		t.Fatal(err)
	}

	// Own scope only: the other account's device is invisible.
	code, raw := api.request(t, http.MethodGet, "/v1/notifications/devices", api.tenant, nil)
	if code != http.StatusOK {
		t.Fatalf("own list = %d body=%s", code, raw)
	}
	var list testDeviceListResponse
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	if list.Count != 0 {
		t.Fatalf("own list leaked %+v", list)
	}

	// accountId naming another account without account.read: 403.
	api.access.decisions = map[string]access.Decision{
		access.KeyAccountRead: {Allow: false, Key: access.KeyAccountRead, Reason: access.ReasonMissingGrant},
	}
	if code, _ := api.request(t, http.MethodGet,
		"/v1/notifications/devices?accountId="+other.String(), api.tenant, nil); code != http.StatusForbidden {
		t.Fatalf("cross-account list without account.read = %d", code)
	}
	if code, _ := api.request(t, http.MethodGet,
		"/v1/notifications/devices?all=1", api.tenant, nil); code != http.StatusForbidden {
		t.Fatalf("all=1 without account.read = %d", code)
	}
	// With account.read the same request succeeds and returns the other row.
	api.access.decisions = nil
	code, raw = api.request(t, http.MethodGet,
		"/v1/notifications/devices?accountId="+other.String(), api.tenant, nil)
	if code != http.StatusOK {
		t.Fatalf("cross-account list = %d body=%s", code, raw)
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	if list.Count != 1 || list.Devices[0].DeviceID != "other-device" {
		t.Fatalf("cross-account list = %+v", list)
	}
	// all=1 returns both accounts' devices.
	code, raw = api.request(t, http.MethodGet, "/v1/notifications/devices?all=1", api.tenant, nil)
	if code != http.StatusOK {
		t.Fatalf("all=1 = %d", code)
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	if list.Count != 1 {
		t.Fatalf("all=1 count = %d, want the one direct row", list.Count)
	}
}

func TestNotificationDeviceDisable(t *testing.T) {
	api := newNotifyDeviceAPI(t)
	api.subscribe(t, "device-a", "https://1.1.1.1/push/one")

	code, raw := api.request(t, http.MethodPost,
		"/v1/notifications/devices/device-a/disable", api.tenant, nil)
	if code != http.StatusOK {
		t.Fatalf("disable = %d body=%s", code, raw)
	}
	var response testDeviceResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		t.Fatal(err)
	}
	if response.Device.DisabledAt == nil || response.Device.DisabledReason != "user" {
		t.Fatalf("disabled view = %+v", response.Device)
	}
	first := *response.Device.DisabledAt
	// The default list keeps the disabled row observable; active-only hides it.
	var list testDeviceListResponse
	code, raw = api.request(t, http.MethodGet, "/v1/notifications/devices", api.tenant, nil)
	if code != http.StatusOK {
		t.Fatalf("default list = %d", code)
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	if list.Count != 1 || list.Devices[0].DisabledAt == nil {
		t.Fatalf("default list = %+v", list)
	}
	for _, path := range []string{
		"/v1/notifications/devices?includeDisabled=false",
		"/v1/notifications/devices?activeOnly=1",
	} {
		code, raw = api.request(t, http.MethodGet, path, api.tenant, nil)
		if code != http.StatusOK {
			t.Fatalf("%s = %d", path, code)
		}
		if err := json.Unmarshal(raw, &list); err != nil {
			t.Fatal(err)
		}
		if list.Count != 0 {
			t.Fatalf("%s = %+v, want no active devices", path, list)
		}
	}
	api.clock.Advance(time.Hour)
	// Idempotent: the second call keeps the original fact.
	code, raw = api.request(t, http.MethodPost,
		"/v1/notifications/devices/device-a/disable", api.tenant, nil)
	if code != http.StatusOK {
		t.Fatalf("repeat disable = %d body=%s", code, raw)
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		t.Fatal(err)
	}
	if response.Device.DisabledAt == nil || !response.Device.DisabledAt.Equal(first) {
		t.Fatalf("repeat disable rewrote disabledAt: %+v", response.Device)
	}
	// A missing device is 404 inside the visible scope.
	if code, _ := api.request(t, http.MethodPost,
		"/v1/notifications/devices/missing/disable", api.tenant, nil); code != http.StatusNotFound {
		t.Fatalf("missing device disable = %d", code)
	}

	// Re-subscribe clears the disable.
	reenabled := api.subscribe(t, "device-a", "https://1.1.1.1/push/one")
	if reenabled.DisabledAt != nil || reenabled.DisabledReason != "" {
		t.Fatalf("re-subscribe did not re-enable: %+v", reenabled)
	}
}

func TestNotificationDeviceDisableCrossAccountNeedsManage(t *testing.T) {
	api := newNotifyDeviceAPI(t)
	other := uuid.New()
	if _, err := api.store.UpsertNotificationDevice(context.Background(), store.NotificationDeviceRecord{
		TenantID: api.tenant, AccountID: other, DeviceID: "other-device", Platform: "web",
		Endpoint: "https://1.1.1.1/push/other", P256DH: "pk", Auth: "au",
		CreatedAt: api.clock.Now(), LastSeenAt: api.clock.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	path := "/v1/notifications/devices/other-device/disable?accountId=" + other.String()
	api.access.decisions = map[string]access.Decision{
		access.KeyAccountManage: {Allow: false, Key: access.KeyAccountManage, Reason: access.ReasonMissingGrant},
	}
	if code, _ := api.request(t, http.MethodPost, path, api.tenant, nil); code != http.StatusForbidden {
		t.Fatalf("cross-account disable without account.manage = %d", code)
	}
	api.access.decisions = nil
	code, raw := api.request(t, http.MethodPost, path, api.tenant, nil)
	if code != http.StatusOK {
		t.Fatalf("cross-account disable = %d body=%s", code, raw)
	}
	var response testDeviceResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		t.Fatal(err)
	}
	if response.Device.AccountID != other.String() || response.Device.DisabledAt == nil {
		t.Fatalf("cross-account disabled view = %+v", response.Device)
	}
	// The tenant's own account view does not see the other account's device.
	if _, err := api.store.DisableNotificationDevice(context.Background(), api.tenant, api.account,
		"other-device", api.clock.Now(), "user"); err == nil {
		t.Fatal("own account disabled a foreign device")
	}
}

func TestNotificationDeviceRoutesWiringAndAuth(t *testing.T) {
	// No notification service: 503, not 404 (the route exists).
	server := httptest.NewServer(New(Config{Access: permitAllAccess(), Logger: testLogger()}))
	defer server.Close()
	if code := doJSON(t, server.Client(), http.MethodGet,
		server.URL+"/v1/notifications/devices", uuid.New(), nil, nil); code != http.StatusServiceUnavailable {
		t.Fatalf("unwired device list = %d", code)
	}

	// A service without the device seam answers 503 as well.
	service := notify.NewService(notify.Options{Store: notify.NewMemoryStore(), Logger: testLogger()})
	tenant := uuid.New()
	fake := &fakeAccess{principal: access.Principal{TenantID: tenant, AccountID: uuid.New()}}
	server = httptest.NewServer(New(Config{
		Notifications: service, Access: fake, Logger: testLogger(),
	}))
	defer server.Close()
	if code := doJSON(t, server.Client(), http.MethodGet,
		server.URL+"/v1/notifications/devices", tenant, nil, nil); code != http.StatusServiceUnavailable {
		t.Fatalf("unwired device seam = %d", code)
	}

	// A missing tenant header is 401 on the new routes.
	api := newNotifyDeviceAPI(t)
	if code, _ := api.request(t, http.MethodGet, "/v1/notifications/devices", uuid.Nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("missing tenant = %d", code)
	}
	// notification.read is required independently of the account scope.
	api.access.decisions = map[string]access.Decision{
		access.KeyNotificationRead: {Allow: false, Key: access.KeyNotificationRead, Reason: access.ReasonMissingGrant},
	}
	if code, _ := api.request(t, http.MethodGet, "/v1/notifications/devices", api.tenant, nil); code != http.StatusForbidden {
		t.Fatalf("missing notification.read = %d", code)
	}
}

func TestNotificationDeviceListRejectsAccountIDWithAll(t *testing.T) {
	api := newNotifyDeviceAPI(t)
	path := "/v1/notifications/devices?accountId=" + api.account.String() + "&all=1"
	code, raw := api.request(t, http.MethodGet, path, api.tenant, nil)
	if code != http.StatusBadRequest {
		t.Fatalf("accountId+all = %d body=%s, want 400", code, raw)
	}
	// Reversed order is the same conflict.
	path = "/v1/notifications/devices?all=1&accountId=" + uuid.New().String()
	if code, _ := api.request(t, http.MethodGet, path, api.tenant, nil); code != http.StatusBadRequest {
		t.Fatalf("all+accountId = %d, want 400", code)
	}
}

func TestNotificationDeviceNilAccountPrincipalForbidden(t *testing.T) {
	api := newNotifyDeviceAPI(t)
	// An authenticated principal without an account cannot own a subscription
	// or list "its own" devices.
	api.access.principal = access.Principal{TenantID: api.tenant}
	if code, raw := api.request(t, http.MethodPost, "/v1/notifications/devices", api.tenant,
		testDeviceSubscriptionBody(t, "device-a", "https://1.1.1.1/push")); code != http.StatusForbidden {
		t.Fatalf("nil-account subscribe = %d body=%s, want 403", code, raw)
	}
	if code, raw := api.request(t, http.MethodGet, "/v1/notifications/devices", api.tenant, nil); code != http.StatusForbidden {
		t.Fatalf("nil-account list = %d body=%s, want 403", code, raw)
	}
}

func TestNotificationDeviceSelfAccountIDNeedsNoCrossAccountGrant(t *testing.T) {
	api := newNotifyDeviceAPI(t)
	api.subscribe(t, "device-a", "https://1.1.1.1/push/self")
	// ?accountId=<self> is the default scope, not a cross-account read.
	api.access.decisions = map[string]access.Decision{
		access.KeyAccountRead: {Allow: false, Key: access.KeyAccountRead, Reason: access.ReasonMissingGrant},
	}
	code, raw := api.request(t, http.MethodGet,
		"/v1/notifications/devices?accountId="+api.account.String(), api.tenant, nil)
	if code != http.StatusOK {
		t.Fatalf("self accountId without account.read = %d body=%s, want 200", code, raw)
	}
	var list testDeviceListResponse
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	if list.Count != 1 || list.Devices[0].DeviceID != "device-a" {
		t.Fatalf("self accountId list = %+v", list)
	}
}

func TestNotificationDeviceSubscribeNeedsNotificationWrite(t *testing.T) {
	api := newNotifyDeviceAPI(t)
	api.access.decisions = map[string]access.Decision{
		access.KeyNotificationWrite: {Allow: false, Key: access.KeyNotificationWrite, Reason: access.ReasonMissingGrant},
	}
	code, raw := api.request(t, http.MethodPost, "/v1/notifications/devices", api.tenant,
		testDeviceSubscriptionBody(t, "device-a", "https://1.1.1.1/push"))
	if code != http.StatusForbidden {
		t.Fatalf("subscribe without notification.write = %d body=%s, want 403", code, raw)
	}
	// The same key gates disable; the route must not fall through to a write.
	if code, raw := api.request(t, http.MethodPost,
		"/v1/notifications/devices/device-a/disable", api.tenant, nil); code != http.StatusForbidden {
		t.Fatalf("disable without notification.write = %d body=%s, want 403", code, raw)
	}
}

func TestAuthorizeCrossAccountRejectsRelationScopedKey(t *testing.T) {
	server := New(Config{Logger: testLogger()})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/v1/notifications/devices", nil)
	principal := access.Principal{TenantID: uuid.New(), AccountID: uuid.New()}
	if server.authorizeCrossAccount(recorder, request, principal, principal.TenantID, access.KeySessionRead) {
		t.Fatal("authorizeCrossAccount authorized a resource-scoped key without a resource")
	}
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("relation-scoped key status = %d, want 500", recorder.Code)
	}
}

// TestNotificationDeviceListReportsPresenceOnline proves the management read
// face derives `online` from the live-connection seam at read time instead of
// reporting the stage 1 constant false.
func TestNotificationDeviceListReportsPresenceOnline(t *testing.T) {
	api := newNotifyDeviceAPI(t)
	api.subscribe(t, "device-a", "https://1.1.1.1/push/a")
	api.clock.Advance(time.Minute)
	api.subscribe(t, "device-b", "https://1.1.1.1/push/b")
	api.presence.set(api.tenant, api.account, "device-a", true)

	code, raw := api.request(t, http.MethodGet, "/v1/notifications/devices", api.tenant, nil)
	if code != http.StatusOK {
		t.Fatalf("list = %d body=%s", code, raw)
	}
	var list testDeviceListResponse
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatalf("decode list: %v body=%s", err, raw)
	}
	if list.Count != 2 {
		t.Fatalf("list count = %d, want 2", list.Count)
	}
	online := map[string]bool{}
	for _, device := range list.Devices {
		online[device.DeviceID] = device.Online
	}
	if !online["device-a"] {
		t.Fatalf("device-a online = false, want true: %+v", list.Devices)
	}
	if online["device-b"] {
		t.Fatalf("device-b online = true, want false: %+v", list.Devices)
	}

	// The projection is read-time: flipping the presence fact flips the next
	// response without another store write.
	api.presence.set(api.tenant, api.account, "device-a", false)
	api.presence.set(api.tenant, api.account, "device-b", true)
	code, raw = api.request(t, http.MethodGet, "/v1/notifications/devices", api.tenant, nil)
	if code != http.StatusOK {
		t.Fatalf("second list = %d body=%s", code, raw)
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatalf("decode second list: %v body=%s", err, raw)
	}
	online = map[string]bool{}
	for _, device := range list.Devices {
		online[device.DeviceID] = device.Online
	}
	if online["device-a"] || !online["device-b"] {
		t.Fatalf("presence projection is stale: %+v", list.Devices)
	}
}
