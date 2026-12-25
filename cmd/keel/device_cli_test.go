package main

// The device CLI end-to-end (change keel-work-ia slice C; issue #195 Q1).
//
// A real temp SQLite tenant, the production harnessapi handler, and the actual
// `keel device ...` commands. The probe is a real TCP listener that counts
// connections, so the suite measures two facts the product promises:
//
//  1. the default path dials the device (nonzero accepts, probed=true);
//  2. --no-probe dials nothing (zero accepts) AND the output says so in words.
//
// Only the auth edge and the access decision are doubles; storage and the probe
// transport are real.

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/ssh"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/harnessapi"
	"github.com/jixoai/keel/internal/store"
)

// countingSSHServer is a real SSH server that counts every accepted
// connection. It exists so the "probe by default" assertion is about an actual
// successful handshake, not a dial that happens to leave a counter behind: the
// probe can only pass against something that speaks SSH.
type countingSSHServer struct {
	listener net.Listener
	accepts  atomic.Int64
}

func newCountingSSHServer(t *testing.T) *countingSSHServer {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate host key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatalf("host key signer: %v", err)
	}
	config := &ssh.ServerConfig{
		// The probe has no credentials (DESIGN §5.5 keeps them off this seam),
		// so the server must accept the handshake without a password check.
		NoClientAuth: true,
	}
	config.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	server := &countingSSHServer{listener: listener}
	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			server.accepts.Add(1)
			go func() {
				defer conn.Close()
				_, _, _, handshakeErr := ssh.NewServerConn(conn, config)
				if handshakeErr != nil {
					return
				}
				// The probe closes immediately after the handshake; discarding
				// here keeps the server loop from leaking a goroutine per probe.
			}()
		}
	}()
	t.Cleanup(func() { _ = listener.Close() })
	return server
}

func (c *countingSSHServer) address() string { return "ssh://deploy@" + c.listener.Addr().String() }

func (c *countingSSHServer) hits(t *testing.T) int64 {
	t.Helper()
	// The dial returns before the accept necessarily executes in the loop
	// goroutine, so give the counter a short window before reading it.
	deadline := time.Now().Add(2 * time.Second)
	for c.accepts.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	return c.accepts.Load()
}

func deviceCLITestServer(t *testing.T, st *store.Store, tenant, account uuid.UUID) *httptest.Server {
	t.Helper()
	return cliHTTPTestServer(t, st, tenant, deviceCLIAccess{tenant: tenant, accountID: account})
}

// cliHTTPTestServer mounts the production harness API behind the CLI's login
// handshake with an explicit access edge. Tests that need a narrower caller
// (read-only sandbox access, a Bot principal) pass their own edge.
func cliHTTPTestServer(t *testing.T, st *store.Store, tenant uuid.UUID, edge harnessapi.Access) *httptest.Server {
	t.Helper()
	return cliHTTPTestServerFor(t, harnessapi.Config{
		Identity: st,
		Access:   edge,
		Devices:  st,
		// The real prober is left nil: the production default is an SSH
		// handshake, which is exactly what this test wants to exercise.
	}, tenant)
}

// cliHTTPTestServerFor is cliHTTPTestServer over a caller-supplied API config
// (the board-availability closure, for example), with the same login handshake
// and tenant header.
func cliHTTPTestServerFor(t *testing.T, config harnessapi.Config, tenant uuid.UUID) *httptest.Server {
	t.Helper()
	api := harnessapi.New(config)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/auth/session", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"authenticated":false,"bootstrapRequired":false}`))
	})
	mux.HandleFunc("POST /v1/auth/login", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"token":"keel_sess_cli_device"}`))
	})
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Tenant-ID", tenant.String())
		api.ServeHTTP(w, r)
	}))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

// deviceCLIAccess is the auth edge double: it allows the device and sandbox
// keys. A test that needs a different caller sets botID/grants.
type deviceCLIAccess struct {
	tenant    uuid.UUID
	accountID uuid.UUID
	botID     string
	grants    access.Grants
}

func (a deviceCLIAccess) Principal(context.Context, uuid.UUID) (access.Principal, error) {
	return access.Principal{TenantID: a.tenant, AccountID: a.accountID, BotID: a.botID}, nil
}
func (a deviceCLIAccess) Authorize(_ context.Context, _ access.Principal, key string, _ access.Resource) (access.Decision, error) {
	return access.Decision{Allow: true, Reason: access.ReasonAllow, Key: key, Scope: access.ScopeTenant}, nil
}
func (a deviceCLIAccess) Visible(_ context.Context, _ access.Principal, key, _ string, ids []string) (access.VisibleResult, error) {
	// The permissive edge double allows the key-level gate too: a VisibleResult
	// without an Allowed decision reads as a denial to every caller.
	return access.VisibleResult{
		IDs: ids, Scope: access.ScopeTenant,
		Decision: access.Decision{Allow: true, Reason: access.ReasonAllow, Key: key, Scope: access.ScopeTenant},
	}, nil
}
func (a deviceCLIAccess) Effective(context.Context, access.Principal) (access.Grants, error) {
	if a.grants != nil {
		return a.grants, nil
	}
	return access.Grants{
		access.KeyDeviceRead:    access.ScopeTenant,
		access.KeyDeviceManage:  access.ScopeTenant,
		access.KeySandboxRead:   access.ScopeTenant,
		access.KeySandboxManage: access.ScopeTenant,
	}, nil
}
func (a deviceCLIAccess) CanGrant(context.Context, access.Principal, []access.Grant) error {
	return nil
}
func (a deviceCLIAccess) BotOwnerAccount(context.Context, uuid.UUID, string) (uuid.UUID, bool, error) {
	return a.accountID, false, nil
}
func (a deviceCLIAccess) AuditGrant(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string, string, string, string, string, map[string]any) error {
	return nil
}
func (a deviceCLIAccess) AuditRelation(context.Context, uuid.UUID, uuid.UUID, string, string, string, string, string, string) error {
	return nil
}
func (a deviceCLIAccess) AuditSuperAdmin(context.Context, access.Principal, string, map[string]any) error {
	return nil
}
func (a deviceCLIAccess) AuditInvoke(context.Context, uuid.UUID, access.Principal, string, uuid.UUID, string) error {
	return nil
}
func (a deviceCLIAccess) AuditBotKey(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string, string, string, string, string) error {
	return nil
}
func (a deviceCLIAccess) Denied(context.Context, access.Principal, access.Decision, access.Resource) {
}

// TestDeviceCLIAddProbesByDefault is the behaviour #195 Q1 decided: the default
// path checks reachability before the device is accepted.
func TestDeviceCLIAddProbesByDefault(t *testing.T) {
	st := openDeviceCLIStore(t, filepath.Join(t.TempDir(), "device-cli.db"))
	tenant, account := seedDeviceCLITenant(t, st)
	server := deviceCLITestServer(t, st, tenant, account)
	setAccountEnv(t, "owner", "correct horse")

	listener := newCountingSSHServer(t)
	code, stdout, stderr := runCLI(t, "device", "add",
		"--server", server.URL, "--name", "prod-1", "--address", listener.address())
	if code != 0 {
		t.Fatalf("device add exit=%d stderr=%s", code, stderr)
	}
	if hits := listener.hits(t); hits != 1 {
		t.Fatalf("listener accepted %d connection(s), want 1: the default path did not probe", hits)
	}
	if !strings.Contains(stdout, "added prod-1") {
		t.Fatalf("add output:\n%s", stdout)
	}
	if strings.Contains(stdout, "NOT verified") {
		t.Fatalf("default path printed a skip notice:\n%s", stdout)
	}

	// The stored row carries the verified fact.
	var listAnswer struct {
		Devices []struct {
			DeviceID    string `json:"deviceId"`
			Probed      bool   `json:"probed"`
			Status      string `json:"status"`
			RootAddress string `json:"rootAddress"`
		} `json:"devices"`
	}
	code, stdout, stderr = runCLI(t, "device", "list", "--server", server.URL, "--json")
	if code != 0 {
		t.Fatalf("device list exit=%d stderr=%s", code, stderr)
	}
	if err := json.Unmarshal([]byte(stdout), &listAnswer); err != nil {
		t.Fatalf("list json: %v\n%s", err, stdout)
	}
	if len(listAnswer.Devices) != 1 {
		t.Fatalf("devices = %d, want 1", len(listAnswer.Devices))
	}
	device := listAnswer.Devices[0]
	if !device.Probed || device.Status != "online" {
		t.Fatalf("list row = %+v, want probed=true status=online", device)
	}
	if device.RootAddress != "device://prod-1" {
		t.Fatalf("rootAddress = %q, want device://prod-1", device.RootAddress)
	}
}

// TestDeviceCLIAddNoProbeSkipsAndSaysSo is the negative control: --no-probe
// performs zero probe calls, and BOTH the human output and the JSON answer state
// that reachability was not verified.
func TestDeviceCLIAddNoProbeSkipsAndSaysSo(t *testing.T) {
	st := openDeviceCLIStore(t, filepath.Join(t.TempDir(), "device-cli-skip.db"))
	tenant, account := seedDeviceCLITenant(t, st)
	server := deviceCLITestServer(t, st, tenant, account)
	setAccountEnv(t, "owner", "correct horse")

	listener := newCountingSSHServer(t)
	code, stdout, stderr := runCLI(t, "device", "add",
		"--server", server.URL, "--name", "staging", "--address", listener.address(), "--no-probe")
	if code != 0 {
		t.Fatalf("device add --no-probe exit=%d stderr=%s", code, stderr)
	}
	if hits := listener.hits(t); hits != 0 {
		t.Fatalf("listener accepted %d connection(s), want 0: --no-probe still probed", hits)
	}
	// The human output must SAY the check did not happen, never imply success.
	if !strings.Contains(stdout, "reachability NOT verified") {
		t.Fatalf("--no-probe output did not state the skip:\n%s", stdout)
	}
	if !strings.Contains(stdout, "keel device probe staging") {
		t.Fatalf("--no-probe output did not offer the verification path:\n%s", stdout)
	}

	// The JSON answer carries the machine-readable half for a scripted caller:
	// a list read must show probed=false, status=unverified, one row only.
	var listAnswer struct {
		Devices []struct {
			DeviceID string `json:"deviceId"`
			Probed   bool   `json:"probed"`
			Status   string `json:"status"`
		} `json:"devices"`
	}
	code, stdout, stderr = runCLI(t, "device", "list", "--server", server.URL, "--json")
	if code != 0 {
		t.Fatalf("device list exit=%d stderr=%s", code, stderr)
	}
	if err := json.Unmarshal([]byte(stdout), &listAnswer); err != nil {
		t.Fatalf("list json: %v\n%s", err, stdout)
	}
	if len(listAnswer.Devices) != 1 {
		t.Fatalf("devices = %d, want 1", len(listAnswer.Devices))
	}
	if listAnswer.Devices[0].Probed {
		t.Fatalf("stored row claims probed=true after --no-probe: %+v", listAnswer.Devices[0])
	}
	if listAnswer.Devices[0].Status != "unverified" {
		t.Fatalf("status = %q, want unverified", listAnswer.Devices[0].Status)
	}
}

// TestDeviceCLIAddDefaultFailsOnAnUnreachableTarget pins admission: the default
// probe refuses a device it cannot reach, and writes nothing.
func TestDeviceCLIAddDefaultFailsOnAnUnreachableTarget(t *testing.T) {
	st := openDeviceCLIStore(t, filepath.Join(t.TempDir(), "device-cli-fail.db"))
	tenant, account := seedDeviceCLITenant(t, st)
	server := deviceCLITestServer(t, st, tenant, account)
	setAccountEnv(t, "owner", "correct horse")

	// A port with nothing listening: the dial fails.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := "ssh://deploy@" + listener.Addr().String()
	_ = listener.Close()

	code, _, stderr := runCLI(t, "device", "add",
		"--server", server.URL, "--name", "ghost", "--address", address)
	if code == 0 {
		t.Fatalf("device add accepted an unreachable target; stderr=%s", stderr)
	}
	if !strings.Contains(stderr, "device_probe_failed") {
		t.Fatalf("stderr did not name device_probe_failed:\n%s", stderr)
	}
	code, stdout, stderr := runCLI(t, "device", "list", "--server", server.URL, "--json")
	if code != 0 {
		t.Fatalf("device list exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, `"devices": []`) {
		t.Fatalf("a failed probe left a row behind:\n%s", stdout)
	}
}

// TestDeviceCLIProbeVerifiesASkippedDevice pins the recovery path the skip
// output advertises: a device added with --no-probe can be verified later, and
// the recorded fact moves from unverified to online.
func TestDeviceCLIProbeVerifiesASkippedDevice(t *testing.T) {
	st := openDeviceCLIStore(t, filepath.Join(t.TempDir(), "device-cli-probe.db"))
	tenant, account := seedDeviceCLITenant(t, st)
	server := deviceCLITestServer(t, st, tenant, account)
	setAccountEnv(t, "owner", "correct horse")

	sshServer := newCountingSSHServer(t)
	if code, _, stderr := runCLI(t, "device", "add",
		"--server", server.URL, "--name", "later", "--address", sshServer.address(), "--no-probe"); code != 0 {
		t.Fatalf("add exit=%d stderr=%s", code, stderr)
	}
	// Before the probe the row says so.
	var before struct {
		Devices []struct {
			Probed bool   `json:"probed"`
			Status string `json:"status"`
		} `json:"devices"`
	}
	code, stdout, stderr := runCLI(t, "device", "list", "--server", server.URL, "--json")
	if code != 0 {
		t.Fatalf("list exit=%d stderr=%s", code, stderr)
	}
	if err := json.Unmarshal([]byte(stdout), &before); err != nil {
		t.Fatal(err)
	}
	if len(before.Devices) != 1 || before.Devices[0].Probed || before.Devices[0].Status != "unverified" {
		t.Fatalf("before probe = %+v, want probed=false unverified", before.Devices)
	}

	// The explicit probe verifies the device and records online.
	if code, _, stderr := runCLI(t, "device", "probe", "--server", server.URL, "later"); code != 0 {
		t.Fatalf("probe exit=%d stderr=%s", code, stderr)
	}
	var after struct {
		Devices []struct {
			Probed bool   `json:"probed"`
			Status string `json:"status"`
		} `json:"devices"`
	}
	code, stdout, stderr = runCLI(t, "device", "list", "--server", server.URL, "--json")
	if code != 0 {
		t.Fatalf("list exit=%d stderr=%s", code, stderr)
	}
	if err := json.Unmarshal([]byte(stdout), &after); err != nil {
		t.Fatal(err)
	}
	if len(after.Devices) != 1 || !after.Devices[0].Probed || after.Devices[0].Status != "online" {
		t.Fatalf("after probe = %+v, want probed=true online", after.Devices)
	}
}

func openDeviceCLIStore(t *testing.T, path string) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + path,
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(st.Close)
	return st
}

func seedDeviceCLITenant(t *testing.T, st *store.Store) (uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "cli-device-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	account, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "owner-" + tenant.String()[:8],
		DisplayName: "Owner", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Device admission writes its root Sandbox, which names the tenant Owner
	// Bot (the same handle cmd/keel seeds at boot and harnessapi falls back to
	// for a human caller).
	role, err := st.CreateRole(ctx, store.RoleRecord{
		TenantID: tenant, ID: uuid.New(), Name: "Owner",
	})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: account.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateBot(ctx, store.BotRecord{
		TenantID: tenant, ID: "owner", Name: "Owner Bot",
		ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      json.RawMessage(`{}`),
	}); err != nil {
		t.Fatal(err)
	}
	return tenant, account.ID
}
