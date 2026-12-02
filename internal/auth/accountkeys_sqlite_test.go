//go:build sqlite

package auth

// SQLite auth-store parity for account-level service credentials.

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

func issueServiceKey(t *testing.T, st *store.Store, tenant, accountID uuid.UUID) string {
	t.Helper()
	minted, err := MintServiceKey()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAccountAPIKey(context.Background(), tenant, uuid.New(), minted.Hash,
		minted.Prefix, accountID, "test"); err != nil {
		t.Fatal(err)
	}
	return minted.Plaintext
}

func TestSQLiteServiceKeyAuthentication(t *testing.T) {
	ctx := context.Background()
	st, tenant := openSQLiteAuthStore(t)
	service := NewService(st, tenant)
	account, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "svc-" + tenant.String()[:8],
		DisplayName: "Service", Kind: "service",
	})
	if err != nil {
		t.Fatal(err)
	}
	plaintext := issueServiceKey(t, st, tenant, account.ID)
	principal, err := service.AuthenticateServiceKey(ctx, plaintext)
	if err != nil {
		t.Fatalf("authenticate service key: %v", err)
	}
	if principal.Kind != PrincipalService || principal.BotID != "" ||
		principal.AccountID != account.ID || principal.TenantID != tenant {
		t.Fatalf("service principal = %+v", principal)
	}
	if principal.IsSuperAdmin {
		t.Fatal("a service key inherited super-admin authority")
	}
	if !principal.IsMachine() || principal.IsBot() || !principal.IsService() {
		t.Fatalf("service principal kind helpers disagree: %+v", principal)
	}

	// Revoking the key makes the next authentication fail with the one 401
	// error.
	keyID := principal.KeyID
	if err := st.RevokeAccountAPIKey(ctx, tenant, keyID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.AuthenticateServiceKey(ctx, plaintext); !errors.Is(err, ErrInvalidServiceKey) {
		t.Fatalf("revoked service key = %v, want ErrInvalidServiceKey", err)
	}

	// A disabled account invalidates its live keys without per-key revoke.
	second := issueServiceKey(t, st, tenant, account.ID)
	if err := st.SetAccountDisabled(ctx, tenant, account.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.AuthenticateServiceKey(ctx, second); !errors.Is(err, ErrInvalidServiceKey) {
		t.Fatalf("disabled account key = %v, want ErrInvalidServiceKey", err)
	}
	if err := st.SetAccountDisabled(ctx, tenant, account.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := service.AuthenticateServiceKey(ctx, second); err != nil {
		t.Fatalf("re-enabled account key: %v", err)
	}
}

func TestSQLiteServiceKeyTenantAndKindBoundaries(t *testing.T) {
	ctx := context.Background()
	st, tenant := openSQLiteAuthStore(t)
	service := NewService(st, tenant)

	// A key minted for another tenant is not accepted by this serving process.
	otherTenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, otherTenant, "auth-other-"+otherTenant.String()[:8]); err != nil || !created {
		t.Fatalf("create other tenant: created=%v err=%v", created, err)
	}
	otherAccount, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: otherTenant, ID: uuid.New(), Username: "svc-" + otherTenant.String()[:8],
		DisplayName: "Other Service", Kind: "service",
	})
	if err != nil {
		t.Fatal(err)
	}
	foreign := issueServiceKey(t, st, otherTenant, otherAccount.ID)
	if _, err := service.AuthenticateServiceKey(ctx, foreign); !errors.Is(err, ErrInvalidServiceKey) {
		t.Fatalf("foreign-tenant service key = %v, want ErrInvalidServiceKey", err)
	}

	// A credential row attached to a non-service account is refused even if it
	// was written around the issuance path.
	wrong, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "human-" + tenant.String()[:8],
		DisplayName: "Human", Kind: "service",
	})
	if err != nil {
		t.Fatal(err)
	}
	wrongKey := issueServiceKey(t, st, tenant, wrong.ID)
	if err := st.TenantScoped(ctx, tenant, func(tx store.TenantTx) error {
		_, err := tx.Exec(ctx, `UPDATE accounts SET kind = 'human' WHERE tenant_id = $1 AND account_id = $2`,
			tenant.String(), wrong.ID.String())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.AuthenticateServiceKey(ctx, wrongKey); !errors.Is(err, ErrInvalidServiceKey) {
		t.Fatalf("non-service account key = %v, want ErrInvalidServiceKey", err)
	}
}
