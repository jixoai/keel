// Device HTTP surface (change keel-work-ia slice C; issue #195 Q1).
//
// Four routes: list, add, probe and remove. The add route is where the
// default-on probe lives: it runs the reachability check before writing the
// row, and the request body may opt out. The opt-out is `skipProbe` on the wire
// and `--no-probe` on the CLI; a skipped probe is recorded as `probed:false`
// plus `status:"unverified"`, so a scripted caller can tell an unverified
// device from one that was checked and passed.
//
// Removal is deliberately thin: the store refuses while a child sandbox or a
// session reference remains (ErrDeviceHasSandboxes) and cascades the root
// sandbox otherwise. There is no force flag: a dependency is a fact to show,
// not an obstacle to override.
//
// The probe seam is `device.Prober`. Production passes device.SSHProber; a test
// passes a recording fake, which is how the suite proves the default path
// actually probes instead of reading a comment.

package harnessapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/device"
	"github.com/jixoai/keel/internal/store"
)

// DeviceStore is the device row seam. *store.Store satisfies it verbatim; a
// test can substitute a fake.
type DeviceStore interface {
	ListDevices(ctx context.Context, tenantID uuid.UUID, limit int) ([]store.DeviceRecord, error)
	CreateDevice(ctx context.Context, record store.DeviceRecord) (store.DeviceRecord, error)
	GetDevice(ctx context.Context, tenantID uuid.UUID, deviceID string) (store.DeviceRecord, error)
	SetDeviceProbe(ctx context.Context, tenantID uuid.UUID, deviceID, status string) error
	// DeleteDevice cascades the root sandbox and its associations, and refuses
	// while a child sandbox or a session reference remains. The store owns that
	// guard; the handler only translates the answer.
	DeleteDevice(ctx context.Context, tenantID uuid.UUID, deviceID string) error
}

// deviceView is one row of GET /v1/devices and the answer to POST /v1/devices.
//
// `probed` is the machine-readable half of the skip contract: false means the
// reachability check never ran for this row. `status` is the human half
// (`unverified`). Neither is derived from the other by guessing.
type deviceView struct {
	DeviceID    string `json:"deviceId"`
	Name        string `json:"name"`
	SSHAddress  string `json:"sshAddress"`
	RootAddress string `json:"rootAddress"`
	Probed      bool   `json:"probed"`
	Status      string `json:"status"`
	CreatedAt   string `json:"createdAt"`
}

func deviceViewOf(record store.DeviceRecord) deviceView {
	return deviceView{
		DeviceID:    record.DeviceID,
		Name:        record.Name,
		SSHAddress:  record.SSHAddress,
		RootAddress: record.RootAddress,
		Probed:      record.Probed,
		Status:      record.Status,
		CreatedAt:   record.CreatedAt.UTC().Format(time.RFC3339Nano),
	}
}

// deviceProber resolves the probe seam. A deployment without one answers 501 on
// the add route rather than admitting a device with a fabricated fact.
func (s *Server) deviceProber() device.Prober {
	if s.cfg.DeviceProber != nil {
		return s.cfg.DeviceProber
	}
	return device.DefaultProber
}

func (s *Server) deviceRoutes() {
	s.mux.HandleFunc("GET /v1/devices", s.listDevices)
	s.mux.HandleFunc("POST /v1/devices", s.addDevice)
	s.mux.HandleFunc("POST /v1/devices/{id}/probe", s.probeDevice)
	s.mux.HandleFunc("DELETE /v1/devices/{id}", s.removeDevice)
}

func (s *Server) listDevices(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeyDeviceRead)
	if !ok {
		return
	}
	if s.cfg.Devices == nil {
		notWired(w, "device storage is not wired in this deployment")
		return
	}
	limit, err := identityLimit(r)
	if err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	records, listErr := s.cfg.Devices.ListDevices(r.Context(), tenantID, limit)
	if listErr != nil {
		writeErr(w, http.StatusInternalServerError, listErr)
		return
	}
	views := make([]deviceView, 0, len(records))
	for _, record := range records {
		views = append(views, deviceViewOf(record))
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": views})
}

// addDeviceRequest is the POST body.
//
// `skipProbe` is the wire spelling of `--no-probe`. It is a plain opt-out
// boolean matching the CLI's flag construction: the default is "probe", so the
// flag that turns it off names exactly the probe it turns off. A name like
// "assume reachable" would describe an outcome rather than an action, and
// "skip doctor" (the name this design first proposed) named an internal step
// instead of the behaviour.
type addDeviceRequest struct {
	Name       string `json:"name"`
	SSHAddress string `json:"sshAddress"`
	SkipProbe  bool   `json:"skipProbe"`
}

// ownerBotHandle is the seeded Owner Bot's product id (cmd/keel/owner_bot.go).
// A human operator adding a device is not a Bot, so the device root is owned by
// the tenant's Owner Bot; a Bot principal owns the root itself.
const ownerBotHandle = "owner"

func (s *Server) addDevice(w http.ResponseWriter, r *http.Request) {
	principal, tenantID, ok := s.requireKey(w, r, access.KeyDeviceManage)
	if !ok {
		return
	}
	if s.cfg.Devices == nil {
		notWired(w, "device storage is not wired in this deployment")
		return
	}
	var body addDeviceRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "name is required")
		return
	}
	address, err := device.ParseAddress(body.SSHAddress)
	if err != nil {
		writeDeviceError(w, http.StatusBadRequest, err)
		return
	}
	deviceID, err := device.Slug(name)
	if err != nil {
		writeDeviceError(w, http.StatusBadRequest, err)
		return
	}

	// Default ON: probe before admission. The skip path is explicit and
	// recorded; it never fabricates a success.
	probed := false
	status := device.StatusUnverified
	if !body.SkipProbe {
		prober := s.deviceProber()
		if prober == nil {
			notWired(w, "the device probe is not wired in this deployment")
			return
		}
		if probeErr := prober.Probe(r.Context(), address); probeErr != nil {
			// The device was never admitted, so a failed probe is the whole
			// answer: retry once the host is reachable.
			writeDeviceError(w, http.StatusUnprocessableEntity, probeErr)
			return
		}
		probed = true
		status = device.StatusOnline
	}

	// The device root Sandbox is written in the same transaction as the device.
	// A Bot principal owns it; a human's device belongs to the tenant Owner Bot,
	// mirroring the CLI's `--owner` default.
	ownerBotID := principal.BotID
	if ownerBotID == "" {
		ownerBotID = ownerBotHandle
	}
	record, err := s.cfg.Devices.CreateDevice(r.Context(), store.DeviceRecord{
		TenantID:    tenantID,
		DeviceID:    deviceID,
		Name:        name,
		SSHAddress:  address.Raw,
		RootAddress: device.RootAddress(deviceID),
		OwnerBotID:  ownerBotID,
		Probed:      probed,
		Status:      status,
	})
	if err != nil {
		writeDeviceError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"device": deviceViewOf(record)})
}

func (s *Server) probeDevice(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeyDeviceManage)
	if !ok {
		return
	}
	if s.cfg.Devices == nil {
		notWired(w, "device storage is not wired in this deployment")
		return
	}
	deviceID := strings.TrimSpace(r.PathValue("id"))
	if deviceID == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "device id is required")
		return
	}
	record, err := s.cfg.Devices.GetDevice(r.Context(), tenantID, deviceID)
	if err != nil {
		writeDeviceError(w, http.StatusNotFound, err)
		return
	}
	address, err := device.ParseAddress(record.SSHAddress)
	if err != nil {
		writeDeviceError(w, http.StatusUnprocessableEntity, err)
		return
	}
	prober := s.deviceProber()
	if probeErr := prober.Probe(r.Context(), address); probeErr != nil {
		// An explicit probe records the failure. Recording it does not delete
		// the row the operator already accepted; it states the current fact.
		if setErr := s.cfg.Devices.SetDeviceProbe(r.Context(), tenantID, deviceID, device.StatusOffline); setErr != nil && !errors.Is(setErr, store.ErrDeviceNotFound) {
			writeErr(w, http.StatusInternalServerError, setErr)
			return
		}
		writeDeviceError(w, http.StatusUnprocessableEntity, probeErr)
		return
	}
	if err := s.cfg.Devices.SetDeviceProbe(r.Context(), tenantID, deviceID, device.StatusOnline); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	updated, err := s.cfg.Devices.GetDevice(r.Context(), tenantID, deviceID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"device": deviceViewOf(updated)})
}

// removeDevice deletes a device and its root sandbox. The store is the only
// guard: a child sandbox or a session reference refuses the removal with
// device_has_sandboxes, and that message names the dependency that blocked it.
func (s *Server) removeDevice(w http.ResponseWriter, r *http.Request) {
	_, tenantID, ok := s.requireKey(w, r, access.KeyDeviceManage)
	if !ok {
		return
	}
	if s.cfg.Devices == nil {
		notWired(w, "device storage is not wired in this deployment")
		return
	}
	deviceID := strings.TrimSpace(r.PathValue("id"))
	if deviceID == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "device id is required")
		return
	}
	if err := s.cfg.Devices.DeleteDevice(r.Context(), tenantID, deviceID); err != nil {
		writeDeviceError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deviceId": deviceID, "removed": true})
}

// writeDeviceError maps the device package's typed codes and the store's
// sentinels onto status + stable code.
func writeDeviceError(w http.ResponseWriter, status int, err error) {
	var typed *device.Error
	switch {
	case errors.As(err, &typed):
		// The code is device_probe_failed for both an unusable address and an
		// unreachable host (DESIGN §5.6 pins one code), while the HTTP status
		// still separates "fix your request" (400) from "we could not verify this
		// target" (422). The caller picks the status; this function honours it.
		writeIdentityError(w, status, string(typed.Code), typed.Message)
	case errors.Is(err, store.ErrDeviceExists):
		writeIdentityError(w, http.StatusConflict, "device_exists", "a device with this SSH address already exists")
	case errors.Is(err, store.ErrDeviceIDExists):
		// The id is the `device://<id>` segment; a different name that slugs to
		// it would make two rows claim one address. device_id_exists states that
		// precisely instead of reusing the address-duplicate message.
		writeIdentityError(w, http.StatusConflict, "device_id_exists", "a device with this id already exists; choose a different name")
	case errors.Is(err, store.ErrDeviceNotFound):
		writeIdentityError(w, http.StatusNotFound, "device_not_found", "device not found")
	case errors.Is(err, store.ErrDeviceHasSandboxes):
		// The removal guard: the message the store builds names the child count
		// and the device, or the session count using it. Surface it verbatim so
		// an operator knows what to remove first.
		writeIdentityError(w, http.StatusConflict, "device_has_sandboxes", err.Error())
	case errors.Is(err, store.ErrInvalid):
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
	default:
		writeErr(w, http.StatusInternalServerError, err)
	}
}
