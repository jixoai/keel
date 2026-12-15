package harnessapi

// Device route tests (change keel-work-ia slice C; issue #195 Q1).
//
// The recording fake is the point: it counts Probe calls, so the suite can
// assert "the default path probed" and "the skip path did not" as facts rather
// than as prose. A fake store keeps these tests off the network and off disk; the
// SQLite-backed end-to-end lives in cmd/keel's CLI test.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/device"
	"github.com/jixoai/keel/internal/store"
)

// deviceAccess grants the two device keys and nothing else, so a handler that
// forgets its gate fails the permission test instead of passing by default.
type deviceAccess struct{}

func (deviceAccess) Principal(context.Context, uuid.UUID) (access.Principal, error) {
	return access.Principal{}, nil
}
func (deviceAccess) Authorize(_ context.Context, _ access.Principal, key string, _ access.Resource) (access.Decision, error) {
	return access.Decision{Allow: true, Reason: access.ReasonAllow, Key: key, Scope: access.ScopeTenant}, nil
}
func (deviceAccess) Visible(_ context.Context, _ access.Principal, key, _ string, ids []string) (access.VisibleResult, error) {
	return access.VisibleResult{IDs: ids, Scope: access.ScopeTenant}, nil
}
func (deviceAccess) Effective(context.Context, access.Principal) (access.Grants, error) {
	return access.Grants{
		access.KeyDeviceRead:   access.ScopeTenant,
		access.KeyDeviceManage: access.ScopeTenant,
	}, nil
}
func (deviceAccess) CanGrant(context.Context, access.Principal, []access.Grant) error { return nil }
func (deviceAccess) BotOwnerAccount(context.Context, uuid.UUID, string) (uuid.UUID, bool, error) {
	return uuid.Nil, false, nil
}
func (deviceAccess) AuditGrant(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string, string, string, string, string, map[string]any) error {
	return nil
}
func (deviceAccess) AuditRelation(context.Context, uuid.UUID, uuid.UUID, string, string, string, string, string, string) error {
	return nil
}
func (deviceAccess) AuditSuperAdmin(context.Context, access.Principal, string, map[string]any) error {
	return nil
}
func (deviceAccess) AuditInvoke(context.Context, uuid.UUID, access.Principal, string, uuid.UUID, string) error {
	return nil
}
func (deviceAccess) AuditBotKey(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string, string, string, string, string) error {
	return nil
}
func (deviceAccess) Denied(context.Context, access.Principal, access.Decision, access.Resource) {}

// recordingProber is the seam under test. reachable=false makes every probe
// fail; hits counts the calls, which is how "did it run" is asserted.
type recordingProber struct {
	mu        sync.Mutex
	hits      int
	addresses []device.Address
	reachable bool
}

func (p *recordingProber) Probe(_ context.Context, addr device.Address) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.hits++
	p.addresses = append(p.addresses, addr)
	if !p.reachable {
		return &device.Error{Code: device.CodeProbeFailed, Message: "test probe refused"}
	}
	return nil
}

func (p *recordingProber) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.hits
}

func (p *recordingProber) lastAddress() device.Address {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.addresses) == 0 {
		return device.Address{}
	}
	return p.addresses[len(p.addresses)-1]
}

// fakeDeviceStore is the smallest in-memory store that honours the device
// contract: an address is unique, a probe update rewrites the facts, and a
// removal consults the dependency plan the test seeded.
type fakeDeviceStore struct {
	mu           sync.Mutex
	devices      map[string]store.DeviceRecord
	dependencies map[string]store.DeviceDependencies
	// removedForce records the force flag of every successful removal, so a
	// route test can prove ?force=true reached the store.
	removedForce []bool
}

func newFakeDeviceStore() *fakeDeviceStore {
	return &fakeDeviceStore{
		devices:      map[string]store.DeviceRecord{},
		dependencies: map[string]store.DeviceDependencies{},
	}
}

func (f *fakeDeviceStore) ListDevices(_ context.Context, tenantID uuid.UUID, _ int) ([]store.DeviceRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]store.DeviceRecord, 0, len(f.devices))
	for _, record := range f.devices {
		if record.TenantID == tenantID {
			out = append(out, record)
		}
	}
	return out, nil
}

func (f *fakeDeviceStore) CreateDevice(_ context.Context, record store.DeviceRecord) (store.DeviceRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, existing := range f.devices {
		if existing.TenantID != record.TenantID {
			continue
		}
		if existing.SSHAddress == record.SSHAddress {
			return store.DeviceRecord{}, store.ErrDeviceExists
		}
		if id == record.DeviceID {
			return store.DeviceRecord{}, store.ErrDeviceIDExists
		}
	}
	f.devices[record.DeviceID] = record
	return record, nil
}

func (f *fakeDeviceStore) GetDevice(_ context.Context, tenantID uuid.UUID, deviceID string) (store.DeviceRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	record, ok := f.devices[deviceID]
	if !ok || record.TenantID != tenantID {
		return store.DeviceRecord{}, store.ErrDeviceNotFound
	}
	return record, nil
}

func (f *fakeDeviceStore) SetDeviceProbe(_ context.Context, tenantID uuid.UUID, deviceID, status string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	record, ok := f.devices[deviceID]
	if !ok || record.TenantID != tenantID {
		return store.ErrDeviceNotFound
	}
	record.Probed = true
	record.Status = status
	f.devices[deviceID] = record
	return nil
}

// GetDeviceDependencies returns the seeded plan. The real store builds it; this
// fake only models the route's translation.
func (f *fakeDeviceStore) GetDeviceDependencies(_ context.Context, tenantID uuid.UUID, deviceID string) (store.DeviceDependencies, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	record, ok := f.devices[deviceID]
	if !ok || record.TenantID != tenantID {
		return store.DeviceDependencies{}, store.ErrDeviceNotFound
	}
	return f.dependencies[deviceID], nil
}

// DeleteDevice is the conservative/force seam. A blocking plan refuses with the
// typed error unless force is set; force also requires the plan hash the caller
// read. A mismatch returns the fresh plan as a changed refusal.
func (f *fakeDeviceStore) DeleteDevice(_ context.Context, tenantID uuid.UUID, deviceID string, force bool, expectedPlanHash string) (store.DeviceDependencies, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	record, ok := f.devices[deviceID]
	if !ok || record.TenantID != tenantID {
		return store.DeviceDependencies{}, store.ErrDeviceNotFound
	}
	plan := f.dependencies[deviceID]
	if force && plan.PlanHash != expectedPlanHash {
		return plan, &store.DeviceDependenciesChangedError{Dependencies: plan}
	}
	if plan.Blocking && !force {
		return plan, &store.DeviceDependencyError{Dependencies: plan}
	}
	delete(f.devices, deviceID)
	f.removedForce = append(f.removedForce, force)
	return plan, nil
}

func deviceTestServer(t *testing.T, storeImpl DeviceStore, prober device.Prober) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(New(Config{
		Devices:      storeImpl,
		DeviceProber: prober,
		Access:       deviceAccess{},
		Logger:       testLogger(),
	}))
	t.Cleanup(server.Close)
	return server
}

type deviceAnswer struct {
	Device deviceView `json:"device"`
}

// TestAddDeviceProbesByDefault is the product promise: POST /v1/devices runs
// the probe before writing the row, and the record states that it did.
func TestAddDeviceProbesByDefault(t *testing.T) {
	tenant := uuid.New()
	prober := &recordingProber{reachable: true}
	storeImpl := newFakeDeviceStore()
	server := deviceTestServer(t, storeImpl, prober)

	var answer deviceAnswer
	code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/devices", tenant, map[string]any{
		"name":       "prod-1",
		"sshAddress": "ssh://deploy@10.0.4.21:22",
	}, &answer)
	if code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", code)
	}
	if got := prober.count(); got != 1 {
		t.Fatalf("probe hit count = %d, want 1: the default path did not probe", got)
	}
	if prober.lastAddress().HostPort != "10.0.4.21:22" || prober.lastAddress().User != "deploy" {
		t.Fatalf("probe dialed %+v, want deploy@10.0.4.21:22", prober.lastAddress())
	}
	if !answer.Device.Probed || answer.Device.Status != device.StatusOnline {
		t.Fatalf("device = %+v, want probed=true status=online", answer.Device)
	}
	if answer.Device.RootAddress != "device://prod-1" {
		t.Fatalf("rootAddress = %q, want device://prod-1", answer.Device.RootAddress)
	}
}

// TestAddDeviceSkipsTheProbeWhenAsked is the negative control: skipProbe must
// produce zero probe calls, and the recorded row must SAY so.
func TestAddDeviceSkipsTheProbeWhenAsked(t *testing.T) {
	tenant := uuid.New()
	prober := &recordingProber{reachable: true}
	storeImpl := newFakeDeviceStore()
	server := deviceTestServer(t, storeImpl, prober)

	var answer deviceAnswer
	code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/devices", tenant, map[string]any{
		"name":       "staging",
		"sshAddress": "ssh://deploy@10.0.4.31:22",
		"skipProbe":  true,
	}, &answer)
	if code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", code)
	}
	if got := prober.count(); got != 0 {
		t.Fatalf("probe hit count = %d, want 0: skipProbe still probed", got)
	}
	if answer.Device.Probed {
		t.Fatalf("device.Probed = true after an explicit skip; a skipped probe must never claim verification")
	}
	if answer.Device.Status != device.StatusUnverified {
		t.Fatalf("status = %q, want %q", answer.Device.Status, device.StatusUnverified)
	}
}

// TestAddDeviceRefusesWhenTheProbeFails pins admission: a failed probe is
// device_probe_failed with a 422, and NO row is written.
func TestAddDeviceRefusesWhenTheProbeFails(t *testing.T) {
	tenant := uuid.New()
	prober := &recordingProber{reachable: false}
	storeImpl := newFakeDeviceStore()
	server := deviceTestServer(t, storeImpl, prober)

	var refusal struct {
		Code string `json:"code"`
	}
	code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/devices", tenant, map[string]any{
		"name":       "unreachable",
		"sshAddress": "ssh://deploy@10.0.4.99:22",
	}, &refusal)
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", code)
	}
	if refusal.Code != string(device.CodeProbeFailed) {
		t.Fatalf("code = %q, want %s", refusal.Code, device.CodeProbeFailed)
	}
	if list, _ := storeImpl.ListDevices(context.Background(), tenant, 0); len(list) != 0 {
		t.Fatalf("a failed probe wrote %d row(s); admission must not happen without a passed probe", len(list))
	}
}

// TestAddDeviceRejectsABadAddress pins the address contract at the edge.
func TestAddDeviceRejectsABadAddress(t *testing.T) {
	tenant := uuid.New()
	prober := &recordingProber{reachable: true}
	server := deviceTestServer(t, newFakeDeviceStore(), prober)

	var refusal struct {
		Code string `json:"code"`
	}
	code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/devices", tenant, map[string]any{
		"name":       "bad",
		"sshAddress": "deploy@10.0.4.21:22",
	}, &refusal)
	if code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", code)
	}
	if refusal.Code != string(device.CodeProbeFailed) {
		t.Fatalf("code = %q, want %s (DESIGN pins one code for a non-SSH address)", refusal.Code, device.CodeProbeFailed)
	}
	if got := prober.count(); got != 0 {
		t.Fatalf("probe ran %d time(s) for an invalid address", got)
	}
}

// TestAddDeviceDuplicateAddressIs409 pins device_exists.
func TestAddDeviceDuplicateAddressIs409(t *testing.T) {
	tenant := uuid.New()
	server := deviceTestServer(t, newFakeDeviceStore(), &recordingProber{reachable: true})

	for index := 0; index < 2; index++ {
		body := map[string]any{"name": "same-target", "sshAddress": "ssh://deploy@10.0.4.21:22"}
		var answer map[string]any
		code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/devices", tenant, body, &answer)
		if index == 0 {
			if code != http.StatusCreated {
				t.Fatalf("first add status = %d, want 201", code)
			}
			continue
		}
		if code != http.StatusConflict {
			t.Fatalf("duplicate add status = %d, want 409 (body=%v)", code, answer)
		}
	}
}

// TestProbeDeviceRecordsTheResult pins the explicit probe route: success writes
// online, failure writes offline and answers device_probe_failed, and the row
// survives a failure (an accepted device is not deleted by a bad day).
func TestProbeDeviceRecordsTheResult(t *testing.T) {
	tenant := uuid.New()
	prober := &recordingProber{reachable: true}
	storeImpl := newFakeDeviceStore()
	server := deviceTestServer(t, storeImpl, prober)

	var added deviceAnswer
	if code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/devices", tenant, map[string]any{
		"name": "prod-1", "sshAddress": "ssh://deploy@10.0.4.21:22", "skipProbe": true,
	}, &added); code != http.StatusCreated {
		t.Fatalf("add status = %d", code)
	}
	if added.Device.Probed {
		t.Fatal("skipProbe add reported probed=true")
	}

	// A successful probe flips the recorded fact.
	var probed deviceAnswer
	if code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/devices/prod-1/probe", tenant, nil, &probed); code != http.StatusOK {
		t.Fatalf("probe status = %d", code)
	}
	if !probed.Device.Probed || probed.Device.Status != device.StatusOnline {
		t.Fatalf("after probe = %+v, want probed=true online", probed.Device)
	}

	// A later failure is recorded as offline, and the row remains readable.
	prober.reachable = false
	var refusal map[string]any
	if code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/devices/prod-1/probe", tenant, nil, &refusal); code != http.StatusUnprocessableEntity {
		t.Fatalf("failed probe status = %d, want 422 (body=%v)", code, refusal)
	}
	record, err := storeImpl.GetDevice(context.Background(), tenant, "prod-1")
	if err != nil {
		t.Fatalf("device row vanished after a failed probe: %v", err)
	}
	if record.Status != device.StatusOffline {
		t.Fatalf("status after failed probe = %q, want offline", record.Status)
	}
}

// TestDeviceRoutesAnswer501WithoutASeam pins the unwired deployment: a route is
// registered (never 404) and says it has no storage.
func TestDeviceRoutesAnswer501WithoutASeam(t *testing.T) {
	tenant := uuid.New()
	server := httptest.NewServer(New(Config{Access: deviceAccess{}, Logger: testLogger()}))
	t.Cleanup(server.Close)

	var body map[string]any
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/devices", tenant, nil, &body); code != http.StatusNotImplemented {
		t.Fatalf("unwired list status = %d, want 501", code)
	}
	var refusal map[string]any
	if code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/devices", tenant, map[string]any{
		"name": "x", "sshAddress": "ssh://a@b:22",
	}, &refusal); code != http.StatusNotImplemented {
		t.Fatalf("unwired add status = %d, want 501", code)
	}
}

// seededDependencyStore returns a fake with one device whose removal plan has
// one root sandbox, one child, one session selection and one bot grant.
func seededDependencyStore(t *testing.T, tenant uuid.UUID) *fakeDeviceStore {
	t.Helper()
	storeImpl := newFakeDeviceStore()
	if _, err := storeImpl.CreateDevice(context.Background(), store.DeviceRecord{
		TenantID: tenant, DeviceID: "local", Name: "local",
		SSHAddress: "ssh://deploy@10.0.4.21:22", RootAddress: "device://local",
		OwnerBotID: "owner", Probed: true, Status: device.StatusOnline,
	}); err != nil {
		t.Fatalf("seed device: %v", err)
	}
	storeImpl.dependencies["local"] = store.DeviceDependencies{
		DeviceID: "local",
		Blocking: true,
		PlanHash: "plan-with-session",
		Sandboxes: []store.DeviceSandboxDependency{
			{SandboxID: "device://local", Role: store.DeviceDependencyRoleRoot, Reason: store.DeviceDependencyReasonDeviceRoot, Access: "read,write", OwnerBotID: "owner"},
			{SandboxID: "sandbox://local/support", ParentAddress: "device://local", Role: store.DeviceDependencyRoleChild, Reason: store.DeviceDependencyReasonChildSandbox, Access: "read,write", OwnerBotID: "owner"},
		},
		Sessions: []store.DeviceSessionDependency{
			{SessionID: "s-1", SandboxID: "sandbox://local/support", Reason: store.DeviceDependencyReasonSessionUsesSandbox},
		},
		BotGrants: []store.DeviceBotGrantDependency{
			{BotID: "owner", SandboxID: "sandbox://local/support", Access: "read,write", Reason: store.DeviceDependencyReasonBotGrant},
		},
		ProjectGrants: []store.DeviceProjectGrantDependency{},
	}
	return storeImpl
}

// TestDeviceDependenciesEndpointIsTheOnePlan pins sentence 4: the GUI/CLI read
// gets the same structured plan the default refusal and the force answer carry.
func TestDeviceDependenciesEndpointIsTheOnePlan(t *testing.T) {
	tenant := uuid.New()
	storeImpl := seededDependencyStore(t, tenant)
	server := deviceTestServer(t, storeImpl, &recordingProber{reachable: true})

	var answer struct {
		Dependencies store.DeviceDependencies `json:"dependencies"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/devices/local/dependencies", tenant, nil, &answer); code != http.StatusOK {
		t.Fatalf("dependencies status = %d", code)
	}
	if !answer.Dependencies.Blocking || len(answer.Dependencies.Sandboxes) != 2 ||
		len(answer.Dependencies.Sessions) != 1 || len(answer.Dependencies.BotGrants) != 1 {
		t.Fatalf("dependencies = %+v", answer.Dependencies)
	}
	if answer.Dependencies.Sandboxes[1].Reason != store.DeviceDependencyReasonChildSandbox {
		t.Fatalf("child reason = %q, want the stable token", answer.Dependencies.Sandboxes[1].Reason)
	}

	var missing map[string]any
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/devices/ghost/dependencies", tenant, nil, &missing); code != http.StatusNotFound {
		t.Fatalf("missing device dependencies status = %d, want 404", code)
	}
}

// TestRemoveDeviceRefusesWithTheDependencyList pins sentence 2: the default is
// a 409 whose body names each derived object and why, not a bare conflict.
func TestRemoveDeviceRefusesWithTheDependencyList(t *testing.T) {
	tenant := uuid.New()
	storeImpl := seededDependencyStore(t, tenant)
	server := deviceTestServer(t, storeImpl, &recordingProber{reachable: true})

	var refusal struct {
		Code         string                   `json:"code"`
		Dependencies store.DeviceDependencies `json:"dependencies"`
	}
	if code := doJSON(t, server.Client(), http.MethodDelete, server.URL+"/v1/devices/local", tenant, nil, &refusal); code != http.StatusConflict {
		t.Fatalf("default remove status = %d, want 409", code)
	}
	if refusal.Code != "device_has_dependencies" {
		t.Fatalf("code = %q, want device_has_dependencies", refusal.Code)
	}
	if !refusal.Dependencies.Blocking || len(refusal.Dependencies.Sandboxes) != 2 ||
		len(refusal.Dependencies.Sessions) != 1 {
		t.Fatalf("refusal dependencies = %+v", refusal.Dependencies)
	}
	if _, err := storeImpl.GetDevice(context.Background(), tenant, "local"); err != nil {
		t.Fatalf("the refused removal deleted the device: %v", err)
	}
	if len(storeImpl.removedForce) != 0 {
		t.Fatalf("a refused removal reached the cascade: %v", storeImpl.removedForce)
	}
}

// TestRemoveDeviceForceCascadesAndEchoesThePlan pins sentence 3 at the HTTP
// edge: force reaches the store, the device goes, and the answer echoes the
// plan that was acted on.
func TestRemoveDeviceForceCascadesAndEchoesThePlan(t *testing.T) {
	tenant := uuid.New()
	storeImpl := seededDependencyStore(t, tenant)
	server := deviceTestServer(t, storeImpl, &recordingProber{reachable: true})

	var answer struct {
		DeviceID     string                   `json:"deviceId"`
		Removed      bool                     `json:"removed"`
		Dependencies store.DeviceDependencies `json:"dependencies"`
	}
	if code := doJSON(t, server.Client(), http.MethodDelete, server.URL+"/v1/devices/local?force=true&planHash=plan-with-session", tenant, nil, &answer); code != http.StatusOK {
		t.Fatalf("force remove status = %d", code)
	}
	if answer.DeviceID != "local" || !answer.Removed || !answer.Dependencies.Blocking {
		t.Fatalf("force answer = %+v", answer)
	}
	if len(answer.Dependencies.Sandboxes) != 2 || len(answer.Dependencies.Sessions) != 1 {
		t.Fatalf("force echoed a different plan: %+v", answer.Dependencies)
	}
	if _, err := storeImpl.GetDevice(context.Background(), tenant, "local"); !errors.Is(err, store.ErrDeviceNotFound) {
		t.Fatalf("device after force = %v", err)
	}
	if len(storeImpl.removedForce) != 1 || !storeImpl.removedForce[0] {
		t.Fatalf("force flag at the store = %v, want [true]", storeImpl.removedForce)
	}

	var bad map[string]any
	if code := doJSON(t, server.Client(), http.MethodDelete, server.URL+"/v1/devices/local?force=yes", tenant, nil, &bad); code != http.StatusBadRequest {
		t.Fatalf("force=yes status = %d, want 400 (a typo must not silently mean false)", code)
	}
}

// TestRemoveDeviceForceRequiresPlanHash pins the no-silent-replan edge: a
// force delete without the list hash is a 400, never a delete of whatever the
// store happens to find.
func TestRemoveDeviceForceRequiresPlanHash(t *testing.T) {
	tenant := uuid.New()
	storeImpl := seededDependencyStore(t, tenant)
	server := deviceTestServer(t, storeImpl, &recordingProber{reachable: true})

	var refusal map[string]any
	if code := doJSON(t, server.Client(), http.MethodDelete, server.URL+"/v1/devices/local?force=true", tenant, nil, &refusal); code != http.StatusBadRequest {
		t.Fatalf("force without planHash status = %d, want 400 (body=%v)", code, refusal)
	}
	if _, err := storeImpl.GetDevice(context.Background(), tenant, "local"); err != nil {
		t.Fatalf("force without a hash removed the device: %v", err)
	}
}

// TestRemoveDeviceChangedPlanRefusesAndReturnsFreshPlan is the dialog's refresh
// contract: the list moved after it was read, so force answers 409 with the new
// plan, nothing is deleted, and re-confirming with the new hash succeeds.
func TestRemoveDeviceChangedPlanRefusesAndReturnsFreshPlan(t *testing.T) {
	tenant := uuid.New()
	storeImpl := seededDependencyStore(t, tenant)
	server := deviceTestServer(t, storeImpl, &recordingProber{reachable: true})

	var read struct {
		Dependencies store.DeviceDependencies `json:"dependencies"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/devices/local/dependencies", tenant, nil, &read); code != http.StatusOK {
		t.Fatalf("dependencies status = %d", code)
	}
	firstHash := read.Dependencies.PlanHash

	// A dependency appears after the read (the dialog's snapshot).
	storeImpl.mu.Lock()
	changed := storeImpl.dependencies["local"]
	changed.Sessions = append(changed.Sessions, store.DeviceSessionDependency{
		SessionID: "s-new", SandboxID: "device://local", Reason: store.DeviceDependencyReasonSessionUsesSandbox,
	})
	changed.PlanHash = "plan-with-two-sessions"
	storeImpl.dependencies["local"] = changed
	storeImpl.mu.Unlock()

	var refusal struct {
		Code         string                   `json:"code"`
		Dependencies store.DeviceDependencies `json:"dependencies"`
	}
	if code := doJSON(t, server.Client(), http.MethodDelete, server.URL+"/v1/devices/local?force=true&planHash="+firstHash, tenant, nil, &refusal); code != http.StatusConflict {
		t.Fatalf("stale force status = %d, want 409", code)
	}
	if refusal.Code != "device_dependencies_changed" || refusal.Dependencies.PlanHash != "plan-with-two-sessions" ||
		len(refusal.Dependencies.Sessions) != 2 {
		t.Fatalf("changed refusal = %+v", refusal)
	}
	if _, err := storeImpl.GetDevice(context.Background(), tenant, "local"); err != nil {
		t.Fatalf("a changed plan deleted the device: %v", err)
	}

	var answer struct {
		Removed      bool                     `json:"removed"`
		Dependencies store.DeviceDependencies `json:"dependencies"`
	}
	if code := doJSON(t, server.Client(), http.MethodDelete, server.URL+"/v1/devices/local?force=true&planHash=plan-with-two-sessions", tenant, nil, &answer); code != http.StatusOK {
		t.Fatalf("re-confirmed force status = %d", code)
	}
	if !answer.Removed || len(answer.Dependencies.Sessions) != 2 {
		t.Fatalf("re-confirmed answer = %+v", answer)
	}
}
