//go:build sqlite

package auth

// SQLite auth-store parity: login, session authentication, setup-token
// bootstrap and bot-key authentication over the per-tenant file backend.

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

func openSQLiteAuthStore(t *testing.T) (*store.Store, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "auth.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "auth-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	return st, tenant
}

func TestSQLiteLoginAndSessionAuthentication(t *testing.T) {
	ctx := context.Background()
	st, tenant := openSQLiteAuthStore(t)
	hash, err := HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	account, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "alice", DisplayName: "Alice",
		Kind: "human", PasswordHash: hash,
	})
	if err != nil {
		t.Fatal(err)
	}
	service := NewService(st, tenant)
	result, err := service.Login(ctx, LoginInput{Username: "alice", Password: "correct horse", IP: "127.0.0.1"})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if result.Principal.AccountID != account.ID || result.Session.SessionID == uuid.Nil {
		t.Fatalf("login result = %+v", result)
	}
	principal, err := service.AuthenticateSession(ctx, result.Session.SessionID)
	if err != nil || principal.AccountID != account.ID {
		t.Fatalf("authenticate = %+v err=%v", principal, err)
	}
	if _, err := service.Login(ctx, LoginInput{Username: "alice", Password: "wrong", IP: "127.0.0.2"}); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password = %v, want ErrInvalidCredentials", err)
	}
	if err := service.Logout(ctx, principal); err != nil {
		t.Fatal(err)
	}
	if _, err := service.AuthenticateSession(ctx, result.Session.SessionID); !errors.Is(err, ErrSessionInvalid) {
		t.Fatalf("authenticate after logout = %v, want ErrSessionInvalid", err)
	}
}

func TestSQLiteBootstrapAndBotKeyAuthentication(t *testing.T) {
	ctx := context.Background()
	st, tenant := openSQLiteAuthStore(t)
	service := NewService(st, tenant)
	required, err := service.BootstrapRequired(ctx)
	if err != nil || !required {
		t.Fatalf("bootstrap required = %v err=%v", required, err)
	}
	plaintext, hash, err := MintSetupToken()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateBootstrapToken(ctx, tenant, hash, time.Now().UTC().Add(time.Hour), "test"); err != nil {
		t.Fatal(err)
	}
	admin, err := service.Bootstrap(ctx, plaintext, "root", "root password", "Root")
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	if !admin.IsSuperAdmin {
		t.Fatalf("bootstrap admin = %+v", admin)
	}
	if required, err := service.BootstrapRequired(ctx); err != nil || required {
		t.Fatalf("bootstrap required after = %v err=%v", required, err)
	}
	if state, err := st.BootstrapTokenState(ctx, tenant, hash, time.Now().UTC()); err != nil || state != store.BootstrapTokenUsed {
		t.Fatalf("redeemed token state = %q err=%v, want used", state, err)
	}
	if _, err := service.Bootstrap(ctx, plaintext, "root2", "another password", "Root Two"); !errors.Is(err, ErrBootstrapTokenInvalid) {
		t.Fatalf("replayed setup token = %v, want ErrBootstrapTokenInvalid", err)
	}

	// A bot is an independent account + role + profile + bot; its key is the
	// only credential and authenticates to the (account, bot) pair.
	botAccount, err := st.CreateAccountAudited(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "bot-account-" + tenant.String()[:8],
		DisplayName: "Bot Account", Kind: "bot",
	}, admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	role, err := st.CreateRole(ctx, store.RoleRecord{
		TenantID: tenant, ID: uuid.New(), Name: "Bot Role",
	})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: botAccount.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	bot, err := st.CreateBotWithOwner(ctx, store.BotRecord{
		TenantID: tenant, ID: "support", Name: "Support", ProfileID: profile.ID,
		ModelKind: "text", DefaultModel: json.RawMessage(`{"providerId":"p","modelId":"m"}`),
		Harness: json.RawMessage(`{"tools":[]}`),
	}, botAccount.ID, admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	adminRecord, err := st.GetAccount(ctx, tenant, admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	actor := Principal{Kind: PrincipalHuman, TenantID: tenant, AccountID: adminRecord.ID, IsSuperAdmin: true}
	issue, err := service.IssueBotKey(ctx, actor, botAccount.ID, bot.ID, "primary")
	if err != nil {
		t.Fatalf("issue bot key: %v", err)
	}
	botPrincipal, err := service.AuthenticateBotKey(ctx, issue.Plaintext)
	if err != nil {
		t.Fatalf("authenticate bot key: %v", err)
	}
	if botPrincipal.BotID != bot.ID || botPrincipal.AccountID != botAccount.ID || botPrincipal.IsSuperAdmin {
		t.Fatalf("bot principal = %+v", botPrincipal)
	}
	if err := service.RevokeBotKey(ctx, actor, issue.Key.KeyID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.AuthenticateBotKey(ctx, issue.Plaintext); !errors.Is(err, ErrInvalidBotKey) {
		t.Fatalf("revoked bot key = %v, want ErrInvalidBotKey", err)
	}
}
