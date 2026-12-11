package auth

// The local desktop's administrator session (change keel-local-admin): only
// the explicitly configured local-admin account may hold a session while its
// account kind is service; every other non-human account stays session-less.

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

func TestLocalAdminSessionAuthentication(t *testing.T) {
	ctx := context.Background()
	st, tenant := openSQLiteAuthStore(t)
	admin, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "local-admin", DisplayName: "Local Admin",
		Kind: "service", IsSuperAdmin: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	mint := func() store.AuthSession {
		t.Helper()
		session, err := st.CreateAuthSession(ctx, store.AuthSession{
			TenantID: tenant, SessionID: uuid.New(), AccountID: admin.ID,
			IssuedAt: time.Now().UTC(), ExpiresAt: time.Now().UTC().Add(time.Hour),
		})
		if err != nil {
			t.Fatal(err)
		}
		return session
	}

	// Without the local-admin wiring the service account is not a session
	// subject: the row is rejected and revoked (the pre-existing rule).
	plain := NewService(st, tenant)
	rejected := mint()
	if _, err := plain.AuthenticateSession(ctx, rejected.SessionID); !errors.Is(err, ErrSessionInvalid) {
		t.Fatalf("service session without local-admin wiring = %v, want ErrSessionInvalid", err)
	}
	if _, err := plain.IssueLocalSession(ctx, Principal{AccountID: admin.ID}, "", ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("IssueLocalSession without wiring = %v, want ErrForbidden", err)
	}

	// With the wiring the same account resolves as the local principal.
	service := NewService(st, tenant)
	service.LocalAdminAccountID = admin.ID
	principal, err := service.AuthenticateSession(ctx, mint().SessionID)
	if err != nil {
		t.Fatalf("local admin session: %v", err)
	}
	if principal.Kind != PrincipalLocal || principal.AccountID != admin.ID ||
		!principal.IsSuperAdmin || principal.SessionID == uuid.Nil {
		t.Fatalf("local admin principal = %+v", principal)
	}

	// Issuance is restricted to the configured account.
	if _, err := service.IssueLocalSession(ctx, Principal{AccountID: uuid.New()}, "", ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("IssueLocalSession for a foreign account = %v, want ErrForbidden", err)
	}
	result, err := service.IssueLocalSession(ctx, Principal{AccountID: admin.ID}, "test-agent", "127.0.0.1")
	if err != nil {
		t.Fatalf("IssueLocalSession: %v", err)
	}
	if result.Principal.Kind != PrincipalLocal || result.Principal.SessionID != result.Session.SessionID {
		t.Fatalf("issued local session = %+v", result)
	}
	resolved, err := service.AuthenticateSession(ctx, result.Session.SessionID)
	if err != nil || resolved.AccountID != admin.ID || resolved.Kind != PrincipalLocal {
		t.Fatalf("issued session resolves = %+v err=%v", resolved, err)
	}
}
