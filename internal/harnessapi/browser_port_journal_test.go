package harnessapi

// Operator BrowserPort journal read route tests: the admin surface requires
// the deployment operator credential, is tenant-scoped (X-Tenant-ID or
// ?tenantId=), returns only the identifier/hash JournalEntry (including the
// opaque accountRef/profileRef, never blob refs or page content), and writes the
// operator-scoped browser_port.journal read audit row. The journal and audit are
// the production SQLite adapters, not test fakes, so the whole path is real.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/browserport"
	browserportstoreadapter "github.com/jixoai/keel/internal/browserport/storeadapter"
	"github.com/jixoai/keel/internal/store"
)

type browserPortJournalTestFixture struct {
	api      *Server
	store    *store.Store
	journal  *browserport.Journal
	audit    *browserport.MemoryAudit
	tenant   uuid.UUID
	account  uuid.UUID
	session  uuid.UUID
	entry    browserport.JournalEntry
	adminKey string
}

func newBrowserPortJournalTestFixture(t *testing.T) *browserPortJournalTestFixture {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "browser-port-journal.db"),
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	tenant, account, session := uuid.New(), uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "browser-port-journal"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	memory := browserport.NewMemoryAudit()
	auditor, err := browserport.NewAuditor(memory)
	if err != nil {
		t.Fatalf("auditor: %v", err)
	}
	journal, err := browserport.NewJournal(browserportstoreadapter.New(st), 0)
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	journal.SetAuditor(auditor)
	invocation := browserport.Invocation{
		TenantID: tenant.String(), BotID: "bot-1", AccountID: account.String(),
		SessionID: session.String(), ToolCallID: "call-1", PluginID: "lens",
	}
	entry, err := journal.RecordUnknown(ctx, invocation, "req-1", browserport.Request{
		Invocation: invocation, AccountRef: "acct-alpha", ProfileRef: "profile-alpha",
		Command: browserport.CommandClick, LeaseID: "lease-1",
	}, browserport.Result{
		Outcome: browserport.OutcomeUnknownOutcome, Attempted: true,
		Evidence: browserport.Evidence{
			HTML:       "<html><body>secret page body hunter2</body></html>",
			Text:       "secret text Authorization: Bearer tok-live",
			HTMLRef:    "blob:sha256:deadbeef",
			HTMLSha256: strings.Repeat("a", 64),
		},
	})
	if err != nil {
		t.Fatalf("record unknown: %v", err)
	}
	// Reset the audit ledger after the record row so each test asserts its own
	// read attempts.
	memory.Reset()
	const adminKey = "browser-port-operator-key"
	t.Setenv("KEEL_ADMIN_KEY", adminKey)
	api := New(Config{BrowserPortJournal: journal, AdminKey: adminKeyFromHeader(adminKey), Logger: testLogger()})
	return &browserPortJournalTestFixture{
		api: api, store: st, journal: journal, audit: memory,
		tenant: tenant, account: account, session: session, entry: entry, adminKey: adminKey,
	}
}

// adminKeyFromHeader mirrors cmd/keel's adminKeyFromEnv seam in a test form;
// the handler also reads KEEL_ADMIN_KEY from the environment.
func adminKeyFromHeader(key string) func(r *http.Request) bool {
	return func(r *http.Request) bool {
		header := strings.TrimSpace(r.Header.Get("Authorization"))
		scheme, token, found := strings.Cut(header, " ")
		return found && strings.EqualFold(scheme, "bearer") && strings.TrimSpace(token) == key
	}
}

func (f *browserPortJournalTestFixture) do(t *testing.T, method, path string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	recorder := httptest.NewRecorder()
	f.api.ServeHTTP(recorder, req)
	return recorder
}

func TestBrowserPortJournalAdminReadsTenantRow(t *testing.T) {
	fixture := newBrowserPortJournalTestFixture(t)
	path := "/v1/admin/browser-port/journal/" + fixture.entry.JournalID

	recorder := fixture.do(t, http.MethodGet, path, map[string]string{
		"Authorization": "Bearer " + fixture.adminKey,
		"X-Tenant-ID":   fixture.tenant.String(),
	})
	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		V       int                      `json:"v"`
		Journal browserport.JournalEntry `json:"journal"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode: %v (%s)", err, recorder.Body.String())
	}
	if response.V != 1 || response.Journal.JournalID != fixture.entry.JournalID ||
		response.Journal.TenantID != fixture.tenant.String() ||
		response.Journal.BotID != "bot-1" ||
		response.Journal.AccountRef != fixture.entry.AccountRef ||
		response.Journal.ProfileRef != fixture.entry.ProfileRef ||
		response.Journal.HTMLSHA256 != strings.Repeat("a", 64) {
		t.Fatalf("journal response = %+v", response)
	}
	body := recorder.Body.String()
	for _, forbidden := range []string{"secret page", "hunter2", "blob:", "tok-live", "Bearer", "<html>"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("operator journal response leaked %q: %s", forbidden, body)
		}
	}

	// The read is audited as an operator-scoped browser_port.journal row.
	events := fixture.audit.Events()
	found := false
	for _, event := range events {
		if event.Kind == browserport.AuditKindJournal && event.Operation == browserport.AuditOperationRead &&
			event.Scope == browserport.AuditScopeOperator && event.JournalID == fixture.entry.JournalID &&
			event.Outcome == browserport.OutcomeOK && event.TenantID == fixture.tenant.String() {
			found = true
			if event.BotID != "" || event.AccountID != "" || event.SessionID != "" {
				t.Fatalf("operator row carries caller identity: %+v", event)
			}
		}
	}
	if !found {
		t.Fatalf("no operator journal read audit row; events=%+v", events)
	}
	raw, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"secret page", "hunter2", "blob:", "tok-live", "Bearer"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("operator audit leaked %q: %s", forbidden, raw)
		}
	}
}

func TestBrowserPortJournalAdminRequiresOperatorCredential(t *testing.T) {
	fixture := newBrowserPortJournalTestFixture(t)
	path := "/v1/admin/browser-port/journal/" + fixture.entry.JournalID

	cases := []struct {
		name    string
		headers map[string]string
	}{
		{"no credential", map[string]string{"X-Tenant-ID": fixture.tenant.String()}},
		{"wrong operator key", map[string]string{
			"Authorization": "Bearer wrong-key", "X-Tenant-ID": fixture.tenant.String()}},
		{"browser port service secret is not operator auth", map[string]string{
			"Authorization": "Bearer browser-port-service-secret", "X-Tenant-ID": fixture.tenant.String()}},
		{"session bearer", map[string]string{
			"Authorization": "Bearer keel_sess_abcdef", "X-Tenant-ID": fixture.tenant.String()}},
		{"bot key", map[string]string{
			"Authorization": "Bearer keel_bot_abcdef", "X-Tenant-ID": fixture.tenant.String()}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := fixture.do(t, http.MethodGet, path, testCase.headers)
			if recorder.Code != http.StatusUnauthorized {
				t.Fatalf("status %d: %s", recorder.Code, recorder.Body.String())
			}
			if strings.Contains(recorder.Body.String(), fixture.entry.JournalID) {
				t.Fatalf("unauthorized response leaked the journal: %s", recorder.Body.String())
			}
		})
	}
	// A non-GET method is not the route.
	if recorder := fixture.do(t, http.MethodPost, path, map[string]string{
		"Authorization": "Bearer " + fixture.adminKey, "X-Tenant-ID": fixture.tenant.String(),
	}); recorder.Code == http.StatusOK {
		t.Fatalf("POST journal admin route answered 200")
	}
}

func TestBrowserPortJournalAdminIsTenantScoped(t *testing.T) {
	fixture := newBrowserPortJournalTestFixture(t)
	path := "/v1/admin/browser-port/journal/" + fixture.entry.JournalID
	otherTenant := uuid.New()

	// Another tenant reads 404, never the row.
	recorder := fixture.do(t, http.MethodGet, path, map[string]string{
		"Authorization": "Bearer " + fixture.adminKey,
		"X-Tenant-ID":   otherTenant.String(),
	})
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("foreign tenant: status %d: %s", recorder.Code, recorder.Body.String())
	}
	if strings.Contains(recorder.Body.String(), fixture.entry.JournalID) ||
		strings.Contains(recorder.Body.String(), fixture.tenant.String()) {
		t.Fatalf("foreign tenant read leaked row content: %s", recorder.Body.String())
	}
	// ?tenantId= overrides the header explicitly.
	recorder = fixture.do(t, http.MethodGet, path+"?tenantId="+fixture.tenant.String(), map[string]string{
		"Authorization": "Bearer " + fixture.adminKey,
		"X-Tenant-ID":   otherTenant.String(),
	})
	if recorder.Code != http.StatusOK {
		t.Fatalf("explicit tenantId: status %d: %s", recorder.Code, recorder.Body.String())
	}
	// An absent or malformed tenant fails closed.
	for _, raw := range []string{"", "not-a-uuid"} {
		recorder = fixture.do(t, http.MethodGet, path, map[string]string{
			"Authorization": "Bearer " + fixture.adminKey,
			"X-Tenant-ID":   raw,
		})
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("tenant %q: status %d: %s", raw, recorder.Code, recorder.Body.String())
		}
	}
	// A missing journal id / row is 404.
	recorder = fixture.do(t, http.MethodGet, "/v1/admin/browser-port/journal/bpj_missing", map[string]string{
		"Authorization": "Bearer " + fixture.adminKey,
		"X-Tenant-ID":   fixture.tenant.String(),
	})
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("missing row: status %d: %s", recorder.Code, recorder.Body.String())
	}
	// The foreign-tenant and missing attempts are audited as failed reads.
	failed := 0
	for _, event := range fixture.audit.Events() {
		if event.Kind == browserport.AuditKindJournal && event.Operation == browserport.AuditOperationRead &&
			event.Scope == browserport.AuditScopeOperator && event.Outcome == browserport.OutcomeFailed &&
			event.ErrorCode == browserport.CodeNotFound {
			failed++
		}
	}
	if failed < 2 {
		t.Fatalf("failed operator reads audited = %d, want at least 2; events=%+v", failed, fixture.audit.Events())
	}
}

func TestBrowserPortJournalAdminFailsClosedWithoutWiring(t *testing.T) {
	t.Setenv("KEEL_ADMIN_KEY", "browser-port-operator-key")
	api := New(Config{Logger: testLogger()})
	req := httptest.NewRequest(http.MethodGet, "/v1/admin/browser-port/journal/bpj_x", nil)
	req.Header.Set("Authorization", "Bearer browser-port-operator-key")
	req.Header.Set("X-Tenant-ID", uuid.New().String())
	recorder := httptest.NewRecorder()
	api.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("unwired journal: status %d: %s", recorder.Code, recorder.Body.String())
	}
}
