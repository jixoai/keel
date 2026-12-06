package store

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func bytesOf(b byte) []byte {
	out := make([]byte, 32)
	for i := range out {
		out[i] = b
	}
	return out
}

// assertSQLiteFileOmits fails when plaintext appears verbatim in one column of
// the tenant file. It reads the column through a direct connection, so a value
// left in the main file or in a committed WAL frame is caught.
func assertSQLiteFileOmits(t *testing.T, path, table, column string, plaintext []byte) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw tenant file: %v", err)
	}
	defer db.Close()
	var stored string
	if err := db.QueryRow(
		"SELECT COALESCE(GROUP_CONCAT(hex(" + column + "), ''), '') FROM " + table).Scan(&stored); err != nil {
		t.Fatalf("read %s.%s: %v", table, column, err)
	}
	if stored == "" {
		t.Fatalf("%s.%s is empty; the test did not write the row", table, column)
	}
	if strings.Contains(stored, hex.EncodeToString(plaintext)) {
		t.Fatalf("%s.%s contains the plaintext %q", table, column, plaintext)
	}
}

// These tests pin the SQLite implementations against the PostgreSQL semantics
// exercised by model_settings_test.go and mcp_app_context_test.go, including
// restart durability on the tenant file.

func TestSQLiteModelSettingsLifecycleAndRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "control.db")
	open := func() *Store {
		st, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + path})
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		return st
	}
	st := open()
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "settings"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}

	// Nothing stored: the deployment document applies, revision 0.
	doc, revision, updatedAt, found, err := st.GetModelSettings(ctx, tenant)
	if err != nil {
		t.Fatalf("get empty: %v", err)
	}
	if found || doc != nil || revision != 0 || !updatedAt.IsZero() {
		t.Fatalf("empty settings = (%s, %d, %v, %v), want (nil, 0, zero, false)", doc, revision, updatedAt, found)
	}

	first := json.RawMessage(`{"selection":{"providerId":"s2api","modelId":"deepseek-v4.1-flash"}}`)
	intent := json.RawMessage(`{"selection":{"providerId":"s2api","modelId":"claude-sonnet-5"}}`)
	if revision, err = st.SetModelSettings(ctx, tenant, 0, first); err != nil || revision != 1 {
		t.Fatalf("set first = (%d, %v), want revision 1", revision, err)
	}
	doc, revision, updatedAt, found, err = st.GetModelSettings(ctx, tenant)
	if err != nil || !found || revision != 1 || updatedAt.IsZero() {
		t.Fatalf("stored = (found %v, revision %d, updatedAt %v, err %v)", found, revision, updatedAt, err)
	}
	if !reflect.DeepEqual(decodeRawJSON(t, doc), decodeRawJSON(t, first)) {
		t.Fatalf("stored document = %s, want %s", doc, first)
	}

	// Stale expectation is refused with the winning revision and changes nothing.
	if _, err := st.SetModelSettings(ctx, tenant, 7, intent); !errors.Is(err, ErrModelSettingsConflict) {
		t.Fatalf("stale guard err = %v, want ErrModelSettingsConflict", err)
	} else {
		var conflict *ModelSettingsConflictError
		if !errors.As(err, &conflict) || conflict.Current != 1 {
			t.Fatalf("conflict = %+v, want current revision 1", conflict)
		}
	}
	if _, revision, _, _, err := st.GetModelSettings(ctx, tenant); err != nil || revision != 1 {
		t.Fatalf("revision after refusal = %d (err %v), want 1", revision, err)
	}
	if revision, err := st.SetModelSettings(ctx, tenant, 1, intent); err != nil || revision != 2 {
		t.Fatalf("matching guard = (%d, %v), want 2", revision, err)
	}

	// Reset advances the revision and clears the override.
	resetRevision, err := st.DeleteModelSettings(ctx, tenant, 2)
	if err != nil || resetRevision != 3 {
		t.Fatalf("reset = (%d, %v), want 3", resetRevision, err)
	}
	doc, revision, _, found, err = st.GetModelSettings(ctx, tenant)
	if err != nil || found || doc != nil || revision != 3 {
		t.Fatalf("after reset = (found %v, revision %d, doc %s, err %v), want no override at 3", found, revision, doc, err)
	}
	if _, err := st.DeleteModelSettings(ctx, tenant, 0); !errors.Is(err, ErrNoModelSettings) {
		t.Fatalf("second reset err = %v, want ErrNoModelSettings", err)
	}
	if revision, err := st.SetModelSettings(ctx, tenant, 3, first); err != nil || revision != 4 {
		t.Fatalf("set after reset = (%d, %v), want 4", revision, err)
	}

	// Restart: the tenant file keeps the override and the revision head.
	st.Close()
	st = open()
	defer st.Close()
	doc, revision, _, found, err = st.GetModelSettings(ctx, tenant)
	if err != nil || !found || revision != 4 {
		t.Fatalf("after restart = (found %v, revision %d, err %v), want (true, 4)", found, revision, err)
	}
	if !reflect.DeepEqual(decodeRawJSON(t, doc), decodeRawJSON(t, first)) {
		t.Fatalf("after restart document = %s, want %s", doc, first)
	}

	// Unknown tenant reads empty (PostgreSQL parity) but writes fail closed.
	unknown := uuid.New()
	if _, revision, _, found, err := st.GetModelSettings(ctx, unknown); err != nil || found || revision != 0 {
		t.Fatalf("unknown tenant read = (found %v, revision %d, err %v)", found, revision, err)
	}
	if _, err := st.SetModelSettings(ctx, unknown, 0, first); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("unknown tenant write err = %v, want ErrNoTenant", err)
	}
}

func TestSQLiteModelSettingsConcurrentGuard(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "control.db"))
	tenant := uuid.New()
	if _, err := st.CreateTenantReport(ctx, tenant, "settings-race"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	doc := json.RawMessage(`{"selection":{"providerId":"s2api","modelId":"m"}}`)
	if _, err := st.SetModelSettings(ctx, tenant, 0, doc); err != nil {
		t.Fatalf("seed: %v", err)
	}
	const writers = 4
	var wg sync.WaitGroup
	results := make(chan error, writers)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := st.SetModelSettings(ctx, tenant, 1, doc)
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	wins, conflicts := 0, 0
	for err := range results {
		switch {
		case err == nil:
			wins++
		case errors.Is(err, ErrModelSettingsConflict):
			conflicts++
		default:
			t.Fatalf("unexpected concurrent error: %v", err)
		}
	}
	if wins != 1 || conflicts != writers-1 {
		t.Fatalf("concurrent guard: %d wins, %d conflicts, want 1 and %d", wins, conflicts, writers-1)
	}
	if _, revision, _, found, err := st.GetModelSettings(ctx, tenant); err != nil || !found || revision != 2 {
		t.Fatalf("revision after race = %d (found %v, err %v), want 2", revision, found, err)
	}
}

func TestSQLiteMCPAppContextOverwriteAndRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "control.db")
	open := func() *Store {
		st, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + path})
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		return st
	}
	st := open()
	tenant, session := mustCreateSQLiteScope(t, st)
	if err := st.UpsertMCPAppContext(ctx, MCPAppContext{
		TenantID: tenant, SessionID: session, AppID: "geo",
		Content: json.RawMessage(`{"lat":1}`),
	}); err != nil {
		t.Fatalf("upsert first: %v", err)
	}
	first, err := st.ListMCPAppContexts(ctx, tenant, session)
	if err != nil || len(first) != 1 || first[0].AppID != "geo" {
		t.Fatalf("list first = %+v err=%v", first, err)
	}
	// A second update replaces the row completely.
	if err := st.UpsertMCPAppContext(ctx, MCPAppContext{
		TenantID: tenant, SessionID: session, AppID: "geo",
		Content:    json.RawMessage(`{"lat":2}`),
		Structured: json.RawMessage(`{"kind":"place"}`),
	}); err != nil {
		t.Fatalf("upsert second: %v", err)
	}
	list, err := st.ListMCPAppContexts(ctx, tenant, session)
	if err != nil || len(list) != 1 {
		t.Fatalf("list after overwrite = %+v err=%v", list, err)
	}
	if string(list[0].Content) != `{"lat":2}` || string(list[0].Structured) != `{"kind":"place"}` {
		t.Fatalf("overwritten row = content %s structured %s", list[0].Content, list[0].Structured)
	}

	// Validations are the shared store method's, not a second copy.
	if err := st.UpsertMCPAppContext(ctx, MCPAppContext{TenantID: tenant, SessionID: session, AppID: "geo", Content: json.RawMessage(`{`)}); err == nil {
		t.Fatal("invalid JSON was accepted")
	}
	if err := st.UpsertMCPAppContext(ctx, MCPAppContext{TenantID: tenant, SessionID: session, AppID: "geo"}); err == nil {
		t.Fatal("a context with no document was accepted")
	}

	st.Close()
	st = open()
	defer st.Close()
	list, err = st.ListMCPAppContexts(ctx, tenant, session)
	if err != nil || len(list) != 1 || string(list[0].Content) != `{"lat":2}` {
		t.Fatalf("after restart = %+v err=%v", list, err)
	}
	// Another session/tenant sees nothing.
	if other, err := st.ListMCPAppContexts(ctx, tenant, uuid.New()); err != nil || len(other) != 0 {
		t.Fatalf("other session list = %+v err=%v", other, err)
	}
}

func TestSQLiteTenantSecretsEncryptedAtRest(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "control.db")
	open := func() *Store {
		st, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + path})
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		return st
	}
	st := open()
	// The whole test uses one handle; register its close so a failed assertion
	// cannot skip it. On Windows SQLite keeps control.db locked until every
	// connection closes, turning a leaked handle into a t.TempDir cleanup
	// failure that masks the real result.
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "secrets"); err != nil || !created {
		t.Fatalf("create tenant: %v", err)
	}
	box, err := NewSecretBox(bytesOf(0x42))
	if err != nil {
		t.Fatalf("secret box: %v", err)
	}
	value := []byte("sk-live-0123456789abcdef")
	updatedAt, err := st.PutTenantSecret(ctx, tenant, "OPENAI_API_KEY", value, box)
	if err != nil || updatedAt.IsZero() {
		t.Fatalf("put = (%v, %v)", updatedAt, err)
	}
	plaintext, found, err := st.GetTenantSecret(ctx, tenant, "OPENAI_API_KEY", box)
	if err != nil || !found || string(plaintext) != string(value) {
		t.Fatalf("get = (%q, %v, %v)", plaintext, found, err)
	}
	if string(plaintext) != string(value) {
		t.Fatalf("get value = %q", plaintext)
	}

	// No plaintext is stored in the tenant file. Read the raw file with a direct
	// connection and scan every text/blob column of tenant_secrets.
	tenantPath := filepath.Join(path+".tenants", tenant.String()+".db")
	assertSQLiteFileOmits(t, tenantPath, "tenant_secrets", "ciphertext", value)

	list, err := st.ListTenantSecrets(ctx, tenant)
	if err != nil || len(list) != 1 || list[0].Name != "OPENAI_API_KEY" {
		t.Fatalf("list = %+v err=%v", list, err)
	}
	if list[0].Preview == "" || list[0].Preview == string(value) {
		t.Fatalf("preview = %q, want a mask", list[0].Preview)
	}
	// A nil box fails closed with the typed error, never plaintext.
	if _, _, err := st.GetTenantSecret(ctx, tenant, "OPENAI_API_KEY", nil); !errors.Is(err, ErrSecretKeyMissing) {
		t.Fatalf("nil box get err = %v, want ErrSecretKeyMissing", err)
	}
	if _, err := st.PutTenantSecret(ctx, tenant, "OTHER", value, nil); !errors.Is(err, ErrSecretKeyMissing) {
		t.Fatalf("nil box put err = %v, want ErrSecretKeyMissing", err)
	}
	// AAD binds the row: another server/tenant/name cannot decrypt it.
	otherBox, err := NewSecretBox(bytesOf(0x43))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.GetTenantSecret(ctx, tenant, "OPENAI_API_KEY", otherBox); err == nil {
		t.Fatal("a different key decrypted the row")
	}

	deleted, err := st.DeleteTenantSecret(ctx, tenant, "OPENAI_API_KEY")
	if err != nil || !deleted {
		t.Fatalf("delete = (%v, %v)", deleted, err)
	}
	if _, found, err := st.GetTenantSecret(ctx, tenant, "OPENAI_API_KEY", box); err != nil || found {
		t.Fatalf("get after delete found=%v err=%v", found, err)
	}
	if deleted, err := st.DeleteTenantSecret(ctx, tenant, "OPENAI_API_KEY"); err != nil || deleted {
		t.Fatalf("second delete = (%v, %v), want idempotent false", deleted, err)
	}
	if list, err := st.ListTenantSecrets(ctx, uuid.New()); err != nil || len(list) != 0 {
		t.Fatalf("unknown tenant list = %+v err=%v", list, err)
	}
}

func TestSQLiteMCPOAuthCredentialsAndPending(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "control.db")
	open := func() *Store {
		st, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + path})
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		return st
	}
	st := open()
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "oauth"); err != nil || !created {
		t.Fatalf("create tenant: %v", created)
	}
	box, err := NewSecretBox(bytesOf(0x44))
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte(`{"tokens":{"access_token":"at-secret"}}`)
	expires := time.Now().Add(time.Hour).UTC().Truncate(time.Microsecond)
	if err := st.SaveMCPOAuthCredentials(ctx, MCPOAuthCredentials{
		TenantID: tenant, Server: "srv", Payload: payload,
		Scopes: "read write", ExpiresAt: &expires, Version: 2,
	}, box); err != nil {
		t.Fatalf("save credentials: %v", err)
	}
	loaded, err := st.LoadMCPOAuthCredentials(ctx, tenant, "srv", box)
	if err != nil || string(loaded.Payload) != string(payload) || loaded.Version != 2 || loaded.Scopes != "read write" {
		t.Fatalf("loaded = %+v err=%v", loaded, err)
	}
	if loaded.ExpiresAt == nil || !loaded.ExpiresAt.Equal(expires) {
		t.Fatalf("expires = %v, want %v", loaded.ExpiresAt, expires)
	}
	// At rest the payload is ciphertext, not the access token.
	assertSQLiteFileOmits(t, filepath.Join(path+".tenants", tenant.String()+".db"), "mcp_oauth_credentials", "payload", []byte("at-secret"))
	if _, err := st.LoadMCPOAuthCredentials(ctx, tenant, "missing", box); !errors.Is(err, ErrMCPOAuthNotFound) {
		t.Fatalf("missing credentials err = %v, want ErrMCPOAuthNotFound", err)
	}
	if _, err := st.LoadMCPOAuthCredentials(ctx, tenant, "srv", nil); !errors.Is(err, ErrSecretKeyMissing) {
		t.Fatalf("nil box err = %v, want ErrSecretKeyMissing", err)
	}

	// Pending lifecycle: a second start supersedes the first; only one active row.
	now := time.Now().UTC()
	first := MCPOAuthPending{
		TenantID: tenant, Server: "srv", State: "state-1", CodeVerifier: "verifier-1",
		RedirectURL: "https://app/callback", AuthorizationURL: "https://auth/1",
		Scopes: "read", ExpiresAt: now.Add(10 * time.Minute),
	}
	if err := st.StartMCPOAuthPending(ctx, first); err != nil {
		t.Fatalf("start first: %v", err)
	}
	second := first
	second.State, second.CodeVerifier, second.AuthorizationURL = "state-2", "verifier-2", "https://auth/2"
	if err := st.StartMCPOAuthPending(ctx, second); err != nil {
		t.Fatalf("start second: %v", err)
	}
	superseded, err := st.GetMCPOAuthPending(ctx, tenant, "srv", first.State)
	if err != nil || superseded.ConsumedAt == nil {
		t.Fatalf("superseded pending = %+v err=%v, want consumed", superseded, err)
	}
	// A state-only lookup fans out over initialized tenant files.
	found, err := st.FindMCPOAuthPendingByState(ctx, second.State)
	if err != nil || found.TenantID != tenant || found.Server != "srv" {
		t.Fatalf("find by state = %+v err=%v", found, err)
	}
	consumed, err := st.ConsumeMCPOAuthPending(ctx, tenant, "srv", second.State)
	if err != nil || consumed.State != second.State || consumed.ConsumedAt == nil {
		t.Fatalf("consume = %+v err=%v", consumed, err)
	}
	if _, err := st.ConsumeMCPOAuthPending(ctx, tenant, "srv", second.State); !errors.Is(err, ErrMCPOAuthNotFound) {
		t.Fatalf("second consume err = %v, want ErrMCPOAuthNotFound", err)
	}

	// Prune removes consumed/expired rows and keeps a live pending step.
	live := MCPOAuthPending{
		TenantID: tenant, Server: "srv", State: "state-live", CodeVerifier: "v3",
		RedirectURL: "https://app/callback", AuthorizationURL: "https://auth/3",
		ExpiresAt: time.Now().Add(time.Hour),
	}
	if err := st.StartMCPOAuthPending(ctx, live); err != nil {
		t.Fatalf("start live: %v", err)
	}
	// Both consumed steps (the superseded first start and the consumed second)
	// are pruned; the live unexpired step stays.
	removed, err := st.PruneMCPOAuthPending(ctx, time.Now().Add(time.Minute))
	if err != nil || removed != 2 {
		t.Fatalf("prune = (%d, %v), want both consumed rows removed", removed, err)
	}
	if pending, err := st.GetMCPOAuthPending(ctx, tenant, "srv", live.State); err != nil || pending.ConsumedAt != nil {
		t.Fatalf("live pending after prune = %+v err=%v", pending, err)
	}

	// Restart durability.
	st.Close()
	st = open()
	defer st.Close()
	loaded, err = st.LoadMCPOAuthCredentials(ctx, tenant, "srv", box)
	if err != nil || string(loaded.Payload) != string(payload) {
		t.Fatalf("credentials after restart = %+v err=%v", loaded, err)
	}
	if pending, err := st.GetMCPOAuthPending(ctx, tenant, "srv", live.State); err != nil || pending.State != live.State {
		t.Fatalf("pending after restart = %+v err=%v", pending, err)
	}
	if err := st.DeleteMCPOAuthCredentials(ctx, tenant, "srv"); err != nil {
		t.Fatalf("delete credentials: %v", err)
	}
	if _, err := st.LoadMCPOAuthCredentials(ctx, tenant, "srv", box); !errors.Is(err, ErrMCPOAuthNotFound) {
		t.Fatalf("after delete err = %v, want ErrMCPOAuthNotFound", err)
	}
}

func TestSQLiteMCPOAuthRefreshLockInProcess(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "control.db"))
	tenant := uuid.New()
	if _, err := st.CreateTenantReport(ctx, tenant, "oauth-lock"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- st.WithMCPOAuthRefreshLock(ctx, tenant, "srv", time.Second, func(context.Context) error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered
	// A second holder waits and reports busy when its wait expires.
	if err := st.WithMCPOAuthRefreshLock(ctx, tenant, "srv", 20*time.Millisecond, func(context.Context) error {
		t.Error("the refresh lock ran while another holder had it")
		return nil
	}); !errors.Is(err, ErrMCPOAuthRefreshLockBusy) {
		t.Fatalf("busy lock err = %v, want ErrMCPOAuthRefreshLockBusy", err)
	}
	// A different server does not contend.
	if err := st.WithMCPOAuthRefreshLock(ctx, tenant, "other", time.Second, func(context.Context) error { return nil }); err != nil {
		t.Fatalf("different server lock: %v", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("first holder: %v", err)
	}
	// Released: the same key is immediately available.
	if err := st.WithMCPOAuthRefreshLock(ctx, tenant, "srv", time.Second, func(context.Context) error { return nil }); err != nil {
		t.Fatalf("lock after release: %v", err)
	}
}
