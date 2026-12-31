package store_test

// Session access mode store tests (change keel-composer-model-context-access,
// #745): default `ask` for pre-column sessions, tenant-scoped round-trip,
// invalid value refused, child inheritance.

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

func openAccessModeStore(t *testing.T) (*store.Store, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "access-mode.db"),
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "access-mode"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	return st, tenant
}

func TestSessionAccessModeDefaultsAndRoundTrip(t *testing.T) {
	ctx := context.Background()
	st, tenant := openAccessModeStore(t)
	session := uuid.New()
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	mode, err := st.GetSessionAccessMode(ctx, tenant, session)
	if err != nil || mode != store.AccessModeAsk {
		t.Fatalf("default mode = %q/%v, want ask", mode, err)
	}
	got, changed, err := st.SetSessionAccessMode(ctx, tenant, session, store.AccessModeAuto)
	if err != nil || !changed || got != store.AccessModeAuto {
		t.Fatalf("set auto = %q/%v/%v, want auto/changed/nil", got, changed, err)
	}
	mode, err = st.GetSessionAccessMode(ctx, tenant, session)
	if err != nil || mode != store.AccessModeAuto {
		t.Fatalf("read back = %q/%v, want auto", mode, err)
	}
	got, changed, err = st.SetSessionAccessMode(ctx, tenant, session, store.AccessModeAuto)
	if err != nil || changed || got != store.AccessModeAuto {
		t.Fatalf("idempotent set = %q/%v/%v, want auto/unchanged/nil", got, changed, err)
	}
	if _, _, err := st.SetSessionAccessMode(ctx, tenant, session, "bogus"); !errors.Is(err, store.ErrInvalidAccessMode) {
		t.Fatalf("invalid mode err = %v, want ErrInvalidAccessMode", err)
	}
}

func TestSessionAccessModeTenantBoundary(t *testing.T) {
	ctx := context.Background()
	st, tenantA := openAccessModeStore(t)
	tenantB := uuid.New()
	if err := st.CreateTenant(ctx, tenantB, "access-mode-b"); err != nil {
		t.Fatalf("create tenant B: %v", err)
	}
	session := uuid.New()
	if err := st.CreateSession(ctx, tenantA, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if _, err := st.GetSessionAccessMode(ctx, tenantB, session); !errors.Is(err, store.ErrNoSession) {
		t.Fatalf("foreign tenant read err = %v, want ErrNoSession", err)
	}
	if _, _, err := st.SetSessionAccessMode(ctx, tenantB, session, store.AccessModeFull); !errors.Is(err, store.ErrNoSession) {
		t.Fatalf("foreign tenant write err = %v, want ErrNoSession", err)
	}
	mode, err := st.GetSessionAccessMode(ctx, tenantA, session)
	if err != nil || mode != store.AccessModeAsk {
		t.Fatalf("tenant A mode = %q/%v, want ask (unchanged)", mode, err)
	}
	if _, err := st.GetSessionAccessMode(ctx, tenantA, uuid.New()); !errors.Is(err, store.ErrNoSession) {
		t.Fatalf("missing session err = %v, want ErrNoSession", err)
	}
}

func TestSessionAccessModeInheritedByChild(t *testing.T) {
	ctx := context.Background()
	st, tenant := openAccessModeStore(t)
	account, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "owner-" + tenant.String()[:8],
		DisplayName: "Owner", Kind: "human", PasswordHash: "argon2id-demo",
	})
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	role, err := st.CreateRole(ctx, store.RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Support"})
	if err != nil {
		t.Fatalf("create role: %v", err)
	}
	profile, err := st.CreateProfile(ctx, store.ProfileRecord{TenantID: tenant, ID: uuid.New(), AccountID: account.ID, RoleID: role.ID})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	bot, err := st.CreateBot(ctx, store.BotRecord{
		TenantID: tenant, ID: "bot-" + tenant.String()[:8], Name: "Support One",
		ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"magpie","modelId":"qwen"}`),
		Harness:      json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("create bot: %v", err)
	}
	parent, child := uuid.New(), uuid.New()
	if err := st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: tenant, SessionID: parent, BotID: bot.ID, AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatalf("create parent: %v", err)
	}
	if _, _, err := st.SetSessionAccessMode(ctx, tenant, parent, store.AccessModeFull); err != nil {
		t.Fatalf("set parent full: %v", err)
	}
	if err := st.CreateSessionLikeParent(ctx, tenant, parent, child); err != nil {
		t.Fatalf("create child: %v", err)
	}
	mode, err := st.GetSessionAccessMode(ctx, tenant, child)
	if err != nil || mode != store.AccessModeFull {
		t.Fatalf("child mode = %q/%v, want full (inherited)", mode, err)
	}
	// A child of an `ask` parent keeps the default.
	askChild := uuid.New()
	if err := st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: tenant, SessionID: askChild, BotID: bot.ID, AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatalf("create ask child: %v", err)
	}
	if mode, err := st.GetSessionAccessMode(ctx, tenant, askChild); err != nil || mode != store.AccessModeAsk {
		t.Fatalf("default child mode = %q/%v, want ask", mode, err)
	}
	// CreateSpawnedSession with a member Bot also inherits the parent's mode in
	// the same create (change #745: no visible default window).
	memberProfile, err := st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: account.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatalf("create member profile: %v", err)
	}
	memberBot, err := st.CreateBot(ctx, store.BotRecord{
		TenantID: tenant, ID: "member-" + tenant.String()[:8], Name: "Member",
		ProfileID: memberProfile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"magpie","modelId":"qwen"}`),
		Harness:      json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("create member bot: %v", err)
	}
	spawned := uuid.New()
	if err := st.CreateSpawnedSession(ctx, tenant, parent, spawned, memberBot.ID); err != nil {
		t.Fatalf("CreateSpawnedSession: %v", err)
	}
	if mode, err := st.GetSessionAccessMode(ctx, tenant, spawned); err != nil || mode != store.AccessModeFull {
		t.Fatalf("spawned child mode = %q/%v, want full (inherited atomically)", mode, err)
	}
	// A fork (bindingless spawn) of the full parent inherits too.
	fork := uuid.New()
	if err := st.CreateSpawnedSession(ctx, tenant, parent, fork, ""); err != nil {
		t.Fatalf("CreateSpawnedSession fork: %v", err)
	}
	if mode, err := st.GetSessionAccessMode(ctx, tenant, fork); err != nil || mode != store.AccessModeFull {
		t.Fatalf("fork child mode = %q/%v, want full (inherited)", mode, err)
	}
}

func TestTransitionSessionAccessModeReturnsBeforeAfter(t *testing.T) {
	ctx := context.Background()
	st, tenant := openAccessModeStore(t)
	session := uuid.New()
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	before, after, changed, err := st.TransitionSessionAccessMode(ctx, tenant, session, store.AccessModeAuto)
	if err != nil || !changed || before != store.AccessModeAsk || after != store.AccessModeAuto {
		t.Fatalf("transition = before %q after %q changed %v err %v, want ask->auto changed", before, after, changed, err)
	}
	// An unchanged transition reports before==after and changed=false.
	before, after, changed, err = st.TransitionSessionAccessMode(ctx, tenant, session, store.AccessModeAuto)
	if err != nil || changed || before != store.AccessModeAuto || after != store.AccessModeAuto {
		t.Fatalf("repeat transition = before %q after %q changed %v err %v, want auto/auto/false", before, after, changed, err)
	}
	if _, _, _, err := st.TransitionSessionAccessMode(ctx, tenant, session, "bogus"); !errors.Is(err, store.ErrInvalidAccessMode) {
		t.Fatalf("invalid transition err = %v, want ErrInvalidAccessMode", err)
	}
}
