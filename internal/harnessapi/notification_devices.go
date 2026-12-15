// Notification delivery device routes (change keel-notify-devices, #349 stages
// 1 and 3): subscribe, manage and disable Web Push subscriptions, and read the
// deployment's public VAPID key.
//
// The routes sit beside the notification read/ack routes in
// notifications.go and share their permission model:
//
//   - notification.write gates subscribe and disable;
//   - notification.read gates the list and the VAPID key;
//   - a cross-account read additionally needs account.read (or super admin),
//   - a cross-account disable additionally needs account.manage (or super
//     admin).
//
// The VAPID route returns the public key and the subject only: the private key
// has no route and no field here. An unconfigured deployment answers 503
// push_unconfigured rather than 501, because the endpoint is implemented and the
// deployment is what lacks the channel.
//
// The request body can never name another account: subscribe always uses
// principal.AccountID. List/disable accept ?accountId= only for the
// cross-account case above. Endpoint and key material never appear in a
// response (notify.DeviceView carries only the endpoint host).

package harnessapi

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/notify"
	"github.com/jixoai/keel/internal/store"
)

const (
	defaultNotificationDeviceLimit = 20
	maxNotificationDeviceLimit     = 100
)

// VAPIDPublicKeySource is the public half of the deployment's VAPID identity
// (internal/webpush.VAPID satisfies it). It deliberately has no private-key
// accessor: nothing in this package can read the secret.
type VAPIDPublicKeySource interface {
	PublicKey() string
	Subject() string
}

func (s *Server) notificationDeviceRoutes() {
	s.mux.HandleFunc("GET /v1/notifications/devices", s.listNotificationDevices)
	s.mux.HandleFunc("POST /v1/notifications/devices", s.subscribeNotificationDevice)
	s.mux.HandleFunc("POST /v1/notifications/devices/{deviceId}/disable", s.disableNotificationDevice)
	// The public VAPID key the browser passes to pushManager.subscribe (#349
	// stage 3). It is public information, so any authenticated caller may read
	// it; notification.read is the same gate the rest of the surface uses.
	s.mux.HandleFunc("GET /v1/notifications/vapid", s.getNotificationVAPIDKey)
}

// getNotificationVAPIDKey answers the deployment's public VAPID identity.
// Unconfigured is 503 push_unconfigured (a deployment fact, not
// "not implemented"), so a client can hide the push affordance.
func (s *Server) getNotificationVAPIDKey(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireKey(w, r, access.KeyNotificationRead); !ok {
		return
	}
	if s.cfg.VAPID == nil || s.cfg.VAPID.PublicKey() == "" {
		writeIdentityError(w, http.StatusServiceUnavailable, "push_unconfigured",
			"this deployment has no Web Push channel")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"publicKey": s.cfg.VAPID.PublicKey(),
		"subject":   s.cfg.VAPID.Subject(),
	})
}

// subscribeNotificationDevice validates and stores one subscription.
func (s *Server) subscribeNotificationDevice(w http.ResponseWriter, r *http.Request) {
	principal, tenantID, ok := s.requireKey(w, r, access.KeyNotificationWrite)
	if !ok {
		return
	}
	if s.cfg.Notifications == nil {
		writeIdentityError(w, http.StatusServiceUnavailable, "notifications_unwired",
			"notifications are not wired in this deployment")
		return
	}
	if principal.AccountID == uuid.Nil {
		writeIdentityError(w, http.StatusForbidden, "forbidden",
			"a device subscription requires an account principal")
		return
	}
	var body struct {
		DeviceID  string `json:"deviceId"`
		Platform  string `json:"platform,omitempty"`
		Label     string `json:"label,omitempty"`
		UserAgent string `json:"userAgent,omitempty"`
		Endpoint  string `json:"endpoint"`
		Keys      struct {
			P256DH string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
	}
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	userAgent := strings.TrimSpace(body.UserAgent)
	if userAgent == "" {
		// A native EventSource cannot set a custom header, but a browser fetch
		// can; the header fallback is what the web client actually sends.
		userAgent = r.Header.Get("User-Agent")
	}
	view, err := s.cfg.Notifications.SubscribeDevice(r.Context(), tenantID, principal.AccountID,
		notify.DeviceSubscription{
			DeviceID: body.DeviceID, Platform: body.Platform, Label: body.Label,
			UserAgent: userAgent, Endpoint: body.Endpoint,
			P256DH: body.Keys.P256DH, Auth: body.Keys.Auth,
		})
	if err != nil {
		writeNotificationDeviceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"device": view})
}

// listNotificationDevices returns one keyset page. The default scope is the
// caller's own account; ?accountId= or ?all=1 crosses it only with account.read
// (or super admin).
func (s *Server) listNotificationDevices(w http.ResponseWriter, r *http.Request) {
	principal, tenantID, ok := s.requireKey(w, r, access.KeyNotificationRead)
	if !ok {
		return
	}
	if s.cfg.Notifications == nil {
		writeIdentityError(w, http.StatusServiceUnavailable, "notifications_unwired",
			"notifications are not wired in this deployment")
		return
	}
	query := r.URL.Query()
	limit := defaultNotificationDeviceLimit
	if raw := strings.TrimSpace(query.Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > maxNotificationDeviceLimit {
			writeIdentityError(w, http.StatusBadRequest, "invalid_request",
				"limit must be between 1 and 100")
			return
		}
		limit = parsed
	}
	includeDisabled := true
	if raw := strings.TrimSpace(query.Get("includeDisabled")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			writeIdentityError(w, http.StatusBadRequest, "invalid_request",
				"includeDisabled must be a boolean")
			return
		}
		includeDisabled = parsed
	}
	// activeOnly is the accepted alias for the delivery-target view; it wins
	// when both are present because it is the narrower request.
	if raw := strings.TrimSpace(query.Get("activeOnly")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			writeIdentityError(w, http.StatusBadRequest, "invalid_request",
				"activeOnly must be a boolean")
			return
		}
		includeDisabled = !parsed
	}
	var after *store.NotificationDeviceCursor
	if raw := strings.TrimSpace(query.Get("cursor")); raw != "" {
		cursor, err := store.DecodeNotificationDeviceCursor(raw)
		if err != nil {
			writeIdentityError(w, http.StatusBadRequest, "invalid_request", "cursor is malformed")
			return
		}
		after = &cursor
	}
	targetAccount, _, ok := s.notificationDeviceAccountScope(w, r, principal, tenantID, query)
	if !ok {
		return
	}
	views, next, err := s.cfg.Notifications.ListDevices(r.Context(), tenantID, targetAccount,
		includeDisabled, after, limit)
	if err != nil {
		writeNotificationDeviceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"count": len(views), "devices": views, "nextCursor": next,
	})
}

// disableNotificationDevice writes the disabled fact for one device. It is
// idempotent; a missing device inside the visible scope is 404.
func (s *Server) disableNotificationDevice(w http.ResponseWriter, r *http.Request) {
	principal, tenantID, ok := s.requireKey(w, r, access.KeyNotificationWrite)
	if !ok {
		return
	}
	if s.cfg.Notifications == nil {
		writeIdentityError(w, http.StatusServiceUnavailable, "notifications_unwired",
			"notifications are not wired in this deployment")
		return
	}
	targetAccount := principal.AccountID
	if raw := strings.TrimSpace(r.URL.Query().Get("accountId")); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			writeIdentityError(w, http.StatusBadRequest, "invalid_request", "accountId must be a UUID")
			return
		}
		if parsed != principal.AccountID {
			if !s.authorizeCrossAccount(w, r, principal, tenantID, access.KeyAccountManage) {
				return
			}
			targetAccount = parsed
		}
	}
	if targetAccount == uuid.Nil {
		writeIdentityError(w, http.StatusForbidden, "forbidden",
			"a device action requires an account principal")
		return
	}
	view, err := s.cfg.Notifications.DisableDevice(r.Context(), tenantID, targetAccount,
		r.PathValue("deviceId"))
	if err != nil {
		writeNotificationDeviceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"device": view})
}

// notificationDeviceAccountScope resolves the list target. The default is the
// caller's account; ?accountId= or ?all=1 is a cross-account read and requires
// account.read (or super admin). A caller without an account cannot list.
func (s *Server) notificationDeviceAccountScope(w http.ResponseWriter, r *http.Request,
	principal access.Principal, tenantID uuid.UUID, query map[string][]string) (uuid.UUID, bool, bool) {
	rawAccount := ""
	if values := query["accountId"]; len(values) > 0 {
		rawAccount = strings.TrimSpace(values[0])
	}
	all := false
	if values, present := query["all"]; present {
		raw := ""
		if len(values) > 0 {
			raw = strings.TrimSpace(values[0])
		}
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			writeIdentityError(w, http.StatusBadRequest, "invalid_request", "all must be a boolean")
			return uuid.Nil, false, false
		}
		all = parsed
	}
	if all && rawAccount != "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request",
			"accountId and all are mutually exclusive")
		return uuid.Nil, false, false
	}
	if all {
		if !s.authorizeCrossAccount(w, r, principal, tenantID, access.KeyAccountRead) {
			return uuid.Nil, false, false
		}
		return uuid.Nil, true, true
	}
	if rawAccount == "" {
		if principal.AccountID == uuid.Nil {
			writeIdentityError(w, http.StatusForbidden, "forbidden",
				"a device list requires an account principal")
			return uuid.Nil, false, false
		}
		return principal.AccountID, false, true
	}
	// Parse before authorizing so a malformed accountId is always a 400 (not a
	// 403 for a caller who happens to lack account.read).
	parsed, err := uuid.Parse(rawAccount)
	if err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "accountId must be a UUID")
		return uuid.Nil, false, false
	}
	if parsed == principal.AccountID {
		// Naming your own account is the default scope, not a cross-account
		// read: it must not require account.read.
		return parsed, false, true
	}
	if !s.authorizeCrossAccount(w, r, principal, tenantID, access.KeyAccountRead) {
		return uuid.Nil, false, false
	}
	return parsed, true, true
}

// authorizeCrossAccount applies account.read/account.manage at tenant scope.
// The tenant is part of the resource so a grant must reach this tenant.
func (s *Server) authorizeCrossAccount(w http.ResponseWriter, r *http.Request,
	principal access.Principal, tenantID uuid.UUID, key string) bool {
	spec, known := access.Lookup(key)
	if !known {
		writeErr(w, http.StatusInternalServerError,
			fmt.Errorf("internal error: authorizeCrossAccount called with unregistered key %q", key))
		return false
	}
	if spec.RequiresRelation() {
		// A resource-scoped key needs a resource reference; this helper only
		// carries the tenant. Refuse the call like requireKey does rather than
		// silently degrading the key to a relation-free tenant check.
		writeErr(w, http.StatusInternalServerError,
			fmt.Errorf("internal error: authorizeCrossAccount called with resource-scoped key %q", key))
		return false
	}
	if principal.IsSuperAdmin {
		return true
	}
	if s.cfg.Access == nil {
		writeIdentityError(w, http.StatusServiceUnavailable, "identity_unwired",
			"the identity surface is not wired in this deployment")
		return false
	}
	decision, err := s.cfg.Access.Authorize(r.Context(), principal, key,
		access.Resource{TenantID: tenantID})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return false
	}
	if decision.Denied() {
		writeDenied(w, decision)
		return false
	}
	return true
}

// writeNotificationDeviceError maps the device seam's errors. A missing device
// is 404 (inside the visible account scope), a bad request is 400, and an
// unwired deployment is 503.
func writeNotificationDeviceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, notify.ErrDeviceStoreUnwired):
		writeIdentityError(w, http.StatusServiceUnavailable, "notification_devices_unwired",
			"notification devices are not wired in this deployment")
	case errors.Is(err, notify.ErrDeviceInvalid):
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, store.ErrInvalid):
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, store.ErrNotFound):
		writeIdentityError(w, http.StatusNotFound, "not_found", "notification device not found")
	default:
		writeErr(w, http.StatusInternalServerError, err)
	}
}
