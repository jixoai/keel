package store

// PostgreSQL parity for account-level service keys (change
// keel-account-api-keys). Runs only when KEEL_TEST_DSN names a database; the
// SQLite build's equivalent test always runs.

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestAccountAPIKeysStore(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	owner, _, _, _ := identityFixture(t, st)
	tenant := owner.TenantID
	service, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "svc-" + tenant.String()[:8],
		DisplayName: "Service", Kind: "service",
	})
	if err != nil {
		t.Fatal(err)
	}

	keyID := uuid.New()
	hash := AccountAPIKeyHash("keel_svc_plaintext_" + uuid.NewString())
	key, err := st.CreateAccountAPIKey(ctx, tenant, keyID, hash, "keel_svc_abcd1234", service.ID, "ci")
	if err != nil {
		t.Fatal(err)
	}
	if key.KeyID != keyID || key.AccountID != service.ID || key.Prefix != "keel_svc_abcd1234" || key.Label != "ci" {
		t.Fatalf("created key = %+v", key)
	}
	if _, err := st.CreateAccountAPIKey(ctx, tenant, uuid.New(), hash, "keel_svc_other", service.ID, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate hash err = %v, want ErrConflict", err)
	}
	if _, err := st.CreateAccountAPIKey(ctx, tenant, uuid.New(), AccountAPIKeyHash("human-"+uuid.NewString()),
		"keel_svc_human123", owner.ID, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("human account err = %v, want ErrInvalid", err)
	}

	lookedUp, err := st.LookupAccountAPIKey(ctx, hash)
	if err != nil || lookedUp.KeyID != keyID {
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
		t.Fatalf("keys = %+v err=%v", keys, err)
	}
	if err := st.RevokeAccountAPIKey(ctx, tenant, keyID); err != nil {
		t.Fatal(err)
	}
	if err := st.RevokeAccountAPIKey(ctx, tenant, keyID); err != nil {
		t.Fatalf("revoke is not idempotent: %v", err)
	}
	if _, err := st.LookupAccountAPIKey(ctx, hash); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoked lookup err = %v, want ErrNotFound", err)
	}
	if keys, err := st.ListAccountAPIKeys(ctx, tenant, service.ID, 0); err != nil || len(keys) != 1 || keys[0].RevokedAt == nil {
		t.Fatalf("revoked list = %+v err=%v", keys, err)
	}

	other := uuid.New()
	if err := st.CreateTenant(ctx, other, "account-key-other-"+other.String()[:8]); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetAccountAPIKey(ctx, other, keyID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign key err = %v, want ErrNotFound", err)
	}
	if keys, err := st.ListAccountAPIKeys(ctx, other, service.ID, 0); err != nil || len(keys) != 0 {
		t.Fatalf("foreign keys = %+v err=%v", keys, err)
	}
}

func TestCreateAccountWithAPIKeyIsAtomicPG(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	owner, _, _, _ := identityFixture(t, st)
	tenant := owner.TenantID

	record := AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "ci-" + tenant.String()[:8],
		DisplayName: "CI", Kind: "service",
	}
	keyID := uuid.New()
	hash := AccountAPIKeyHash("keel_svc_plaintext_" + uuid.NewString())
	created, key, err := st.CreateAccountWithAPIKeyAudited(ctx, record, keyID, hash, "keel_svc_abcd1234",
		"initial", owner.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != record.ID || key.KeyID != keyID || key.AccountID != record.ID {
		t.Fatalf("created = %+v key = %+v", created, key)
	}
	if _, err := st.LookupAccountAPIKey(ctx, hash); err != nil {
		t.Fatalf("issued key is not live: %v", err)
	}

	duplicateHash := AccountAPIKeyHash("keel_svc_plaintext_" + uuid.NewString())
	_, _, err = st.CreateAccountWithAPIKeyAudited(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: record.Username,
		DisplayName: "Duplicate", Kind: "service",
	}, uuid.New(), duplicateHash, "keel_svc_dup12345", "", owner.ID, false)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate create err = %v, want ErrConflict", err)
	}
	if _, err := st.LookupAccountAPIKey(ctx, duplicateHash); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rolled-back key err = %v, want ErrNotFound", err)
	}
}
