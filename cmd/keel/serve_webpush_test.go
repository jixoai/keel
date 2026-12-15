package main

// The serve-level Web Push wiring (change keel-notify-devices, #349 stage 3):
// the composite dispatcher the notification service receives, the VAPID
// public-key seam the product API reads, the boot-time configuration outcomes,
// and the recipient-account rule (the session's initiator wins over the Bot
// owner, so a human chat pushes to the human's devices).

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/notify"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/webpush"
)

// TestNewNotificationPusherUnconfiguredRecordsTheGap pins the deployment without
// VAPID: the web channel records webpush_unconfigured (the same fact the route
// answers as 503) and no sender is involved.
func TestNewNotificationPusherUnconfiguredRecordsTheGap(t *testing.T) {
	pusher := newNotificationPusher(nil)
	if pusher == nil {
		t.Fatal("newNotificationPusher(nil) returned nil")
	}
	result, err := pusher.Push(context.Background(), notify.PushRequestInfo{Channel: notify.ChannelWeb})
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if !result.Degraded || result.Gap != "webpush_unconfigured" {
		t.Fatalf("result = %+v, want webpush_unconfigured", result)
	}
	if result.Channel != notify.ChannelWebPush {
		t.Fatalf("channel = %q, want %q", result.Channel, notify.ChannelWebPush)
	}
	// The native plan keeps the pre-stage-3 behaviour: nothing routes it.
	if _, err := pusher.Push(context.Background(), notify.PushRequestInfo{Channel: notify.ConsumerNative}); err != nil {
		t.Fatalf("native push: %v", err)
	}
}

// TestWebPushPublicKeySourceProjectsOnlyPublicFacts pins the seam the VAPID
// route reads: an unconfigured deployment passes nil (never a typed-nil that
// would satisfy the interface and panic on access), and a configured one exposes
// the public key and subject only.
func TestWebPushPublicKeySourceProjectsOnlyPublicFacts(t *testing.T) {
	if source := webPushPublicKeySource(webpush.Config{}); source != nil {
		t.Fatalf("unconfigured source = %#v, want nil", source)
	}
	publicKey, privateKey := testServeVAPIDKeys(t)
	vapid, err := webpush.NewVAPID(webpush.VAPIDOptions{
		PublicKey: publicKey, PrivateKey: privateKey, Subject: "mailto:owner@example.test",
	})
	if err != nil {
		t.Fatalf("NewVAPID: %v", err)
	}
	source := webPushPublicKeySource(webpush.Config{Configured: true, VAPID: vapid})
	if source == nil || source.PublicKey() != publicKey || source.Subject() != "mailto:owner@example.test" {
		t.Fatalf("source = %#v", source)
	}
	// The private key is not on the seam: the interface has two accessors and
	// neither returns secret material.
	if source.PublicKey() == "" {
		t.Fatal("configured source has an empty public key")
	}
}

// testServeVAPIDKeys generates one P-256 pair in the environment encoding.
func testServeVAPIDKeys(t *testing.T) (publicKey, privateKey string) {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate the VAPID key: %v", err)
	}
	return base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		base64.RawURLEncoding.EncodeToString(key.Bytes())
}

// TestWebPushConfigFromEnvInServeShapes pins the three boot outcomes the serve
// wiring branches on: an empty environment boots (unconfigured), and a partial
// set fails startup.
func TestWebPushConfigFromEnvInServeShapes(t *testing.T) {
	config, err := webpush.ConfigFromEnv(func(string) string { return "" })
	if err != nil {
		t.Fatalf("an empty environment failed the boot: %v", err)
	}
	if config.Configured || config.VAPID != nil {
		t.Fatalf("empty environment config = %+v", config)
	}
	_, err = webpush.ConfigFromEnv(func(key string) string {
		if key == webpush.EnvVAPIDPublicKey {
			return "not-a-key"
		}
		return ""
	})
	if err == nil {
		t.Fatal("a partial VAPID set booted")
	}
}

// TestWebPushAccountResolverPrefersTheInitiator pins design §4.1's recipient
// rule on a real SQLite store: a session created by human account A on a Bot
// owned by B resolves to A, and a Bot-owned session without an initiator falls
// back to the Bot's account.
func TestWebPushAccountResolverPrefersTheInitiator(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "serve-webpush-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	human, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "human-" + tenant.String()[:8],
		DisplayName: "Human", Kind: "human",
	})
	if err != nil {
		t.Fatalf("create the human account: %v", err)
	}
	botOwner, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "bot-owner-" + tenant.String()[:8],
		DisplayName: "Bot owner", Kind: "bot",
	})
	if err != nil {
		t.Fatalf("create the Bot owner account: %v", err)
	}
	// Every session belongs to a Bot, and the Bot's Profile names its owner
	// account: those rows are the prerequisites of CreateOwnedSession.
	role, err := st.CreateRole(ctx, store.RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Support"})
	if err != nil {
		t.Fatalf("create role: %v", err)
	}
	profile, err := st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: botOwner.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	botID := "bot-" + tenant.String()[:8]
	if _, err := st.CreateBot(ctx, store.BotRecord{
		TenantID: tenant, ID: botID, Name: "Support One", ProfileID: profile.ID,
		ModelKind: "text", DefaultModel: json.RawMessage(`{"providerId":"magpie","modelId":"qwen"}`),
		Harness: json.RawMessage(`{"tools":["bash"]}`),
	}); err != nil {
		t.Fatalf("create bot: %v", err)
	}
	session := uuid.New()
	if err := st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: tenant, SessionID: session, BotID: botID,
		AccountID: botOwner.ID, CreatedByAccountID: human.ID,
	}); err != nil {
		t.Fatalf("create owned session: %v", err)
	}
	resolve := webPushAccountResolver(st)
	account, err := resolve(ctx, tenant, session)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if account != human.ID {
		t.Fatalf("recipient = %s, want the initiator %s", account, human.ID)
	}

	// A session the Bot started for itself (initiator == owner) resolves to the
	// Bot's account; the resolver's `CreatedByAccountID == uuid.Nil` fallback is
	// the legacy unowned-row path, covered by the webpush package's injection test
	// because CreateOwnedSession now always requires an initiator.
	botOnly := uuid.New()
	if err := st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: tenant, SessionID: botOnly, BotID: botID,
		AccountID: botOwner.ID, CreatedByAccountID: botOwner.ID,
	}); err != nil {
		t.Fatalf("create bot-started session: %v", err)
	}
	account, err = resolve(ctx, tenant, botOnly)
	if err != nil {
		t.Fatalf("resolve bot-started: %v", err)
	}
	if account != botOwner.ID {
		t.Fatalf("bot-started recipient = %s, want %s", account, botOwner.ID)
	}

	// A missing session is an error; the sender turns it into the unresolved gap
	// rather than pushing to an arbitrary account.
	if _, err := resolve(ctx, tenant, uuid.New()); err == nil {
		t.Fatal("a missing session resolved to an account")
	}
}
