//go:build sqlite

package store

// SQLite parity for account-level service keys (change
// keel-account-api-keys): create/lookup/revoke/touch/list, tenant isolation,
// service-kind enforcement, atomic create-with-key and audit rows.

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func sqliteServiceAccount(t *testing.T, st *Store, tenant uuid.UUID, username string) AccountRecord {
	t.Helper()
	account, err := st.CreateAccount(context.Background(), AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: username,
		DisplayName: username, Kind: "service",
	})
	if err != nil {
		t.Fatalf("create service account: %v", err)
	}
	return account
}

func TestSQLiteAccountAPIKeys(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "account-keys.db"))
	ctx := context.Background()
	owner, _, _, _ := sqliteIdentityFixture(t, st)
	tenant := owner.TenantID
	service := sqliteServiceAccount(t, st, tenant, "svc-"+tenant.String()[:8])

	keyID := uuid.New()
	hash := AccountAPIKeyHash("keel_svc_" + uuid.NewString())
	prefix := "keel_svc_abcd1234"
	key, err := st.CreateAccountAPIKey(ctx, tenant, keyID, hash, prefix, service.ID, "ci")
	if err != nil {
		t.Fatalf("create account key: %v", err)
	}
	if key.KeyID != keyID || key.AccountID != service.ID || key.Prefix != prefix || key.Label != "ci" {
		t.Fatalf("created key = %+v", key)
	}
	if _, err := st.CreateAccountAPIKey(ctx, tenant, uuid.New(), hash, prefix, service.ID, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate hash err = %v, want ErrConflict", err)
	}
	if _, err := st.CreateAccountAPIKey(ctx, tenant, uuid.New(), hash[:16], prefix, service.ID, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("short hash err = %v, want ErrInvalid", err)
	}
	// A human account cannot receive an account key, even through the store.
	if _, err := st.CreateAccountAPIKey(ctx, tenant, uuid.New(), AccountAPIKeyHash("human-"+uuid.NewString()),
		prefix, owner.ID, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("human account key err = %v, want ErrInvalid", err)
	}

	lookedUp, err := st.LookupAccountAPIKey(ctx, hash)
	if err != nil || lookedUp.KeyID != keyID || lookedUp.AccountID != service.ID {
		t.Fatalf("lookup = %+v err=%v", lookedUp, err)
	}
	first := time.Now().UTC().Truncate(time.Microsecond)
	if err := st.TouchAccountAPIKey(ctx, tenant, keyID, first); err != nil {
		t.Fatal(err)
	}
	if err := st.TouchAccountAPIKey(ctx, tenant, keyID, first.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	touched, err := st.GetAccountAPIKey(ctx, tenant, keyID)
	if err != nil || touched.LastUsedAt == nil || !touched.LastUsedAt.Equal(first) {
		t.Fatalf("last_used_at = %v err=%v, want %v", touched.LastUsedAt, err, first)
	}
	if keys, err := st.ListAccountAPIKeys(ctx, tenant, service.ID, 0); err != nil || len(keys) != 1 {
		t.Fatalf("keys by account = %+v err=%v", keys, err)
	}
	if err := st.RevokeAccountAPIKey(ctx, tenant, keyID); err != nil {
		t.Fatal(err)
	}
	if err := st.RevokeAccountAPIKey(ctx, tenant, keyID); err != nil {
		t.Fatalf("revoke is not idempotent: %v", err)
	}
	if _, err := st.LookupAccountAPIKey(ctx, hash); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoked key lookup err = %v, want ErrNotFound", err)
	}
	if keys, err := st.ListAccountAPIKeys(ctx, tenant, service.ID, 0); err != nil || len(keys) != 1 || keys[0].RevokedAt == nil {
		t.Fatalf("revoked key list = %+v err=%v", keys, err)
	}

	// Another tenant cannot read the key row.
	other := uuid.New()
	if created, err := st.CreateTenantReport(ctx, other, "account-key-other"); err != nil || !created {
		t.Fatalf("create other tenant: created=%v err=%v", created, err)
	}
	if _, err := st.GetAccountAPIKey(ctx, other, keyID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign key err = %v, want ErrNotFound", err)
	}
	if keys, err := st.ListAccountAPIKeys(ctx, other, service.ID, 0); err != nil || len(keys) != 0 {
		t.Fatalf("foreign keys = %+v err=%v", keys, err)
	}
}

func TestSQLiteAccountAPIKeyAudit(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "account-key-audit.db"))
	ctx := context.Background()
	owner, _, _, _ := sqliteIdentityFixture(t, st)
	tenant := owner.TenantID
	service := sqliteServiceAccount(t, st, tenant, "svc-"+tenant.String()[:8])
	keyID := uuid.New()
	hash := AccountAPIKeyHash("keel_svc_" + uuid.NewString())
	if _, err := st.CreateAccountAPIKeyAudited(ctx, tenant, keyID, hash, "keel_svc_abcd1234",
		service.ID, "audited", owner.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.RevokeAccountAPIKeyAudited(ctx, tenant, keyID, owner.ID); err != nil {
		t.Fatal(err)
	}
	// An idempotent repeat must not duplicate the revoke event.
	if _, err := st.RevokeAccountAPIKeyAudited(ctx, tenant, keyID, owner.ID); err != nil {
		t.Fatal(err)
	}
	issued, err := st.ListAuthEvents(ctx, tenant, AuthEventFilter{Kind: AuthEventAccountKeyIssued}, 0)
	if err != nil || len(issued) != 1 {
		t.Fatalf("issued events = %+v err=%v", issued, err)
	}
	revoked, err := st.ListAuthEvents(ctx, tenant, AuthEventFilter{Kind: AuthEventAccountKeyRevoked}, 0)
	if err != nil || len(revoked) != 1 {
		t.Fatalf("revoked events = %+v err=%v", revoked, err)
	}
	detail := issued[0].Detail
	if detail["key_prefix"] != "keel_svc_abcd1234" || detail["key_id"] != keyID.String() {
		t.Fatalf("issued detail = %+v", detail)
	}
	for _, raw := range []string{"plaintext", "key_hash"} {
		if _, leaked := detail[raw]; leaked {
			t.Fatalf("audit detail leaked %s: %+v", raw, detail)
		}
	}
}

func TestSQLiteCreateAccountWithAPIKeyIsAtomic(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "account-key-create.db"))
	ctx := context.Background()
	owner, _, _, _ := sqliteIdentityFixture(t, st)
	tenant := owner.TenantID

	record := AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "ci-" + tenant.String()[:8],
		DisplayName: "CI", Kind: "service",
	}
	keyID := uuid.New()
	hash := AccountAPIKeyHash("keel_svc_" + uuid.NewString())
	created, key, err := st.CreateAccountWithAPIKeyAudited(ctx, record, keyID, hash, "keel_svc_abcd1234",
		"initial", owner.ID, false)
	if err != nil {
		t.Fatalf("create service account with key: %v", err)
	}
	if created.ID != record.ID || key.KeyID != keyID || key.AccountID != record.ID {
		t.Fatalf("created = %+v key = %+v", created, key)
	}
	if _, err := st.LookupAccountAPIKey(ctx, hash); err != nil {
		t.Fatalf("issued key is not live: %v", err)
	}
	if events, err := st.ListAuthEvents(ctx, tenant, AuthEventFilter{Kind: AuthEventAccountCreated}, 0); err != nil || len(events) != 1 {
		t.Fatalf("account.created events = %+v err=%v", events, err)
	}
	if events, err := st.ListAuthEvents(ctx, tenant, AuthEventFilter{Kind: AuthEventAccountKeyIssued}, 0); err != nil || len(events) != 1 {
		t.Fatalf("account_key.issued events = %+v err=%v", events, err)
	}

	// Duplicate username rolls back the account, the key and both events.
	duplicateHash := AccountAPIKeyHash("keel_svc_" + uuid.NewString())
	_, _, err = st.CreateAccountWithAPIKeyAudited(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: record.Username,
		DisplayName: "Duplicate", Kind: "service",
	}, uuid.New(), duplicateHash, "keel_svc_dup12345", "", owner.ID, false)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate create err = %v, want ErrConflict", err)
	}
	if _, err := st.LookupAccountAPIKey(ctx, duplicateHash); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rolled-back key lookup err = %v, want ErrNotFound", err)
	}
	if accounts, err := st.ListAccounts(ctx, tenant, 0); err != nil || len(accounts) != 2 {
		// owner + the one successfully created service account.
		t.Fatalf("accounts after rollback = %+v err=%v", accounts, err)
	}

	// A human record is refused before any row is written.
	if _, _, err := st.CreateAccountWithAPIKeyAudited(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "human-" + tenant.String()[:8],
		DisplayName: "Human", Kind: "human",
	}, uuid.New(), AccountAPIKeyHash("human-"+uuid.NewString()), "keel_svc_human123", "", owner.ID, false); !errors.Is(err, ErrInvalid) {
		t.Fatalf("human create-with-key err = %v, want ErrInvalid", err)
	}
	// The key material is validated before the account insert too.
	if _, _, err := st.CreateAccountWithAPIKeyAudited(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "badkey-" + tenant.String()[:8],
		DisplayName: "Bad Key", Kind: "service",
	}, uuid.New(), []byte("short"), "keel_svc_short", "", owner.ID, false); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad key material err = %v, want ErrInvalid", err)
	}
}

// TestSQLiteAccountKeyDetailNeverStoresPlaintext pins the stored projection:
// the row carries a display prefix and a digest, never the credential body.
func TestSQLiteAccountKeyDetailNeverStoresPlaintext(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "account-key-projection.db"))
	ctx := context.Background()
	owner, _, _, _ := sqliteIdentityFixture(t, st)
	tenant := owner.TenantID
	service := sqliteServiceAccount(t, st, tenant, "svc-"+tenant.String()[:8])
	plaintext := "keel_svc_" + strings.Repeat("A", 43)
	hash := AccountAPIKeyHash(plaintext)
	if _, err := st.CreateAccountAPIKey(ctx, tenant, uuid.New(), hash, "keel_svc_AAAAAAAA", service.ID, ""); err != nil {
		t.Fatal(err)
	}
	var stored []byte
	if err := st.TenantRead(ctx, tenant, func(q TenantQuerier) error {
		return q.QueryRow(ctx, `SELECT key_hash FROM account_api_keys WHERE tenant_id = $1`, tenant.String()).Scan(&stored)
	}); err != nil {
		t.Fatal(err)
	}
	if string(stored) == plaintext {
		t.Fatal("the plaintext key was stored in key_hash")
	}
	if len(stored) != 32 {
		t.Fatalf("stored digest length = %d, want 32", len(stored))
	}
}

// TestSQLiteSuperAdminCreateWithKeyAuditIsAtomic: the super-admin action is
// part of the same transaction as the account and key. A forced audit failure
// rolls all three back, so the caller never sees a 500 over a live credential.
func TestSQLiteSuperAdminCreateWithKeyAuditIsAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "account-key-superadmin.db")
	st := openSQLiteTestStore(t, path)
	ctx := context.Background()
	owner, _, _, _ := sqliteIdentityFixture(t, st)
	tenant := owner.TenantID

	record := AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "sa-" + tenant.String()[:8],
		DisplayName: "Super Admin Created", Kind: "service",
	}
	hash := AccountAPIKeyHash("keel_svc_" + uuid.NewString())
	created, key, err := st.CreateAccountWithAPIKeyAudited(ctx, record, uuid.New(), hash,
		"keel_svc_superadm", "initial", owner.ID, true)
	if err != nil {
		t.Fatalf("create service account with super-admin audit: %v", err)
	}
	if created.ID != record.ID || key.AccountID != record.ID {
		t.Fatalf("created = %+v key = %+v", created, key)
	}
	events, err := st.ListAuthEvents(ctx, tenant, AuthEventFilter{Kind: AuthEventSuperAdmin}, 0)
	if err != nil || len(events) != 1 {
		t.Fatalf("superadmin events = %+v err=%v", events, err)
	}
	if events[0].Detail["target_account_id"] != record.ID.String() || events[0].Detail["issue_key"] != true {
		t.Fatalf("superadmin detail = %+v", events[0].Detail)
	}

	// A super-admin audit without an actor is refused inside the transaction;
	// the account and key must roll back with it.
	failed := AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "sa-fail-" + tenant.String()[:8],
		DisplayName: "Super Admin Failed", Kind: "service",
	}
	failedHash := AccountAPIKeyHash("keel_svc_" + uuid.NewString())
	if _, _, err := st.CreateAccountWithAPIKeyAudited(ctx, failed, uuid.New(), failedHash,
		"keel_svc_fail", "initial", uuid.Nil, true); !errors.Is(err, ErrInvalid) {
		t.Fatalf("create with a missing super-admin audit actor = %v, want ErrInvalid", err)
	}
	if _, err := st.GetAccountByUsername(ctx, tenant, failed.Username); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rolled-back account = %v, want ErrNotFound", err)
	}
	if _, err := st.LookupAccountAPIKey(ctx, failedHash); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rolled-back key = %v, want ErrNotFound", err)
	}
}
