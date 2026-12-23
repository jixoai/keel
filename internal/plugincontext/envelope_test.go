package plugincontext

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeClock is a deterministic UTC clock shared by a signer and a verifier.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(duration time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(duration)
}

const testSecretText = "0123456789abcdef0123456789abcdef"

func testSecret() []byte { return []byte(testSecretText) }

func testRegistry() *KeyRegistry {
	return NewKeyRegistry([]string{"session.read", "bot.read", "plugin.invoke"})
}

func testPrincipal() Principal {
	return Principal{
		TenantID:    "11111111-1111-4111-8111-111111111111",
		BotID:       "bot-1",
		AccountID:   "22222222-2222-4222-8222-222222222222",
		SessionID:   "33333333-3333-4333-8333-333333333333",
		RunID:       "run-1",
		ToolCallID:  "call-1",
		Permissions: []string{"session.read"},
		Scopes:      map[string]string{"session.read": "team"},
	}
}

func newTestSigner(t *testing.T, clock *fakeClock) *Signer {
	t.Helper()
	replay := NewReplayRegistry(64)
	replay.SetClock(clock.Now)
	signer, err := NewSigner(SignerOptions{
		Secret:   testSecret(),
		Registry: testRegistry(),
		TTL:      30 * time.Second,
		Replay:   replay,
		Now:      clock.Now,
	})
	if err != nil {
		t.Fatalf("NewSigner: %v", err)
	}
	return signer
}

func newTestVerifier(t *testing.T, clock *fakeClock, replay *ReplayRegistry) *Verifier {
	t.Helper()
	if replay != nil {
		replay.SetClock(clock.Now)
	}
	verifier, err := NewVerifier(VerifierOptions{
		Secret:   testSecret(),
		Registry: testRegistry(),
		Replay:   replay,
		Now:      clock.Now,
	})
	if err != nil {
		t.Fatalf("NewVerifier: %v", err)
	}
	return verifier
}

func TestCanonicalFormIsPinned(t *testing.T) {
	envelope := Envelope{
		V:           1,
		TenantID:    "tenant-1",
		BotID:       "bot-1",
		AccountID:   "account-1",
		SessionID:   "session-1",
		RunID:       "run-1",
		ToolCallID:  "call-1",
		RequestID:   "req-1",
		PluginID:    "demo.plugin",
		Tool:        "greet",
		Permissions: []string{"session.read", "bot.read"},
		Scopes:      map[string]string{"session.read": "team"},
		IssuedAt:    1000,
		Exp:         31000,
		Nonce:       "nonce-1",
	}
	want := `keel.invocation.v1` + "\n" +
		`{"v":1,"tenantId":"tenant-1","botId":"bot-1","accountId":"account-1","sessionId":"session-1","runId":"run-1","toolCallId":"call-1","requestId":"req-1","pluginId":"demo.plugin","tool":"greet","permissions":["bot.read","session.read"],"scopes":{"session.read":"team"},"issuedAt":1000,"exp":31000,"nonce":"nonce-1"}`
	if got := string(envelope.CanonicalBytes()); got != want {
		t.Fatalf("canonical form drifted:\n got: %s\nwant: %s", got, want)
	}
}

func TestCanonicalFormIgnoresPermissionOrder(t *testing.T) {
	first := Envelope{Permissions: []string{"b", "a", "b"}}
	second := Envelope{Permissions: []string{"a", "b"}}
	if string(first.CanonicalBytes()) != string(second.CanonicalBytes()) {
		t.Fatalf("permission order changed the canonical bytes")
	}
}

func TestSignVerifyRoundTrip(t *testing.T) {
	clock := newFakeClock()
	signer := newTestSigner(t, clock)
	verifier := newTestVerifier(t, clock, signer.Replay())

	envelope, err := signer.Sign(context.Background(), testPrincipal(), Audience{PluginID: "demo.plugin", Tool: "greet"})
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	if envelope.V != EnvelopeVersion || envelope.Sig == "" || envelope.Nonce == "" {
		t.Fatalf("envelope is incomplete: %+v", envelope)
	}
	if envelope.RequestID != "call-1" {
		t.Errorf("requestId = %q, want the tool call id fallback", envelope.RequestID)
	}
	if envelope.Exp-envelope.IssuedAt != int64((30 * time.Second).Milliseconds()) {
		t.Errorf("window = %dms, want 30s", envelope.Exp-envelope.IssuedAt)
	}
	principal, err := verifier.Verify(envelope, Audience{PluginID: "demo.plugin", Tool: "greet", ToolCallID: "call-1"})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if principal.TenantID != envelope.TenantID || principal.AccountID != envelope.AccountID ||
		principal.SessionID != envelope.SessionID || principal.ToolCallID != envelope.ToolCallID {
		t.Fatalf("principal = %+v, want the signed identity", principal)
	}
	// The non-consuming check leaves the token usable.
	if _, err := verifier.VerifyAndConsume(envelope, Audience{PluginID: "demo.plugin", Tool: "greet"}); err != nil {
		t.Fatalf("VerifyAndConsume: %v", err)
	}
}

func TestSignatureMismatchOnTamperedField(t *testing.T) {
	clock := newFakeClock()
	signer := newTestSigner(t, clock)
	verifier := newTestVerifier(t, clock, signer.Replay())
	envelope, err := signer.Sign(context.Background(), testPrincipal(), Audience{PluginID: "demo.plugin", Tool: "greet"})
	if err != nil {
		t.Fatal(err)
	}
	envelope.AccountID = "99999999-9999-4999-8999-999999999999"
	if _, err := verifier.Verify(envelope, Audience{PluginID: "demo.plugin", Tool: "greet"}); !errors.Is(err, ErrSignature) {
		t.Fatalf("error = %v, want ErrSignature", err)
	}
}

func TestReplayIsRefusedAfterConsume(t *testing.T) {
	clock := newFakeClock()
	signer := newTestSigner(t, clock)
	verifier := newTestVerifier(t, clock, signer.Replay())
	envelope, err := signer.Sign(context.Background(), testPrincipal(), Audience{PluginID: "demo.plugin", Tool: "greet"})
	if err != nil {
		t.Fatal(err)
	}
	audience := Audience{PluginID: "demo.plugin", Tool: "greet"}
	if _, err := verifier.VerifyAndConsume(envelope, audience); err != nil {
		t.Fatalf("first verification: %v", err)
	}
	_, replayErr := verifier.VerifyAndConsume(envelope, audience)
	if !errors.Is(replayErr, ErrReplay) {
		t.Fatalf("second verification error = %v, want ErrReplay", replayErr)
	}
	if code := CodeOf(replayErr); code != CodeReplay {
		t.Fatalf("code = %q, want %q", code, CodeReplay)
	}
}

// TestVerifyReadOnlyDoesNotConsumeAndStillRechecksFactors pins the read-only
// verification contract used by idempotent read surfaces: every authority
// factor except nonce liveness is checked (so an expired, tampered, foreign or
// over-powered envelope still fails), a live token stays consumable by a
// mutating route, and a consumed token still verifies for a read without
// re-enabling VerifyAndConsume.
func TestVerifyReadOnlyDoesNotConsumeAndStillRechecksFactors(t *testing.T) {
	clock := newFakeClock()
	signer := newTestSigner(t, clock)
	verifier := newTestVerifier(t, clock, signer.Replay())
	audience := Audience{PluginID: "demo.plugin", Tool: "greet", ToolCallID: "call-1"}
	envelope, err := signer.Sign(context.Background(), testPrincipal(), Audience{PluginID: "demo.plugin", Tool: "greet"})
	if err != nil {
		t.Fatal(err)
	}

	principal, err := verifier.VerifyReadOnly(envelope, audience)
	if err != nil {
		t.Fatalf("VerifyReadOnly: %v", err)
	}
	if principal.TenantID != envelope.TenantID || principal.ToolCallID != envelope.ToolCallID {
		t.Fatalf("principal = %+v", principal)
	}
	// Read-only verification did not consume the nonce: the mutating path still
	// succeeds once and then refuses replay.
	if _, err := verifier.VerifyAndConsume(envelope, audience); err != nil {
		t.Fatalf("VerifyAndConsume after VerifyReadOnly: %v", err)
	}
	// A consumed token is still readable (the idempotent read path) but not
	// consumable again.
	if _, err := verifier.VerifyReadOnly(envelope, audience); err != nil {
		t.Fatalf("VerifyReadOnly after consume: %v", err)
	}
	if _, err := verifier.VerifyAndConsume(envelope, audience); !errors.Is(err, ErrReplay) {
		t.Fatalf("replayed VerifyAndConsume error = %v, want ErrReplay", err)
	}

	// Read-only is not a bypass: tampered signature, wrong audience and expiry
	// all still fail.
	tampered := envelope
	tampered.AccountID = "99999999-9999-4999-8999-999999999999"
	if _, err := verifier.VerifyReadOnly(tampered, audience); !errors.Is(err, ErrSignature) {
		t.Fatalf("tampered VerifyReadOnly error = %v, want ErrSignature", err)
	}
	if _, err := verifier.VerifyReadOnly(envelope, Audience{PluginID: "demo.plugin", Tool: "other"}); !errors.Is(err, ErrAudience) {
		t.Fatalf("audience VerifyReadOnly error = %v, want ErrAudience", err)
	}
	expired := envelope
	clock.Advance(31 * time.Second)
	if _, err := verifier.VerifyReadOnly(expired, audience); !errors.Is(err, ErrExpired) {
		t.Fatalf("expired VerifyReadOnly error = %v, want ErrExpired", err)
	}
	var nilVerifier *Verifier
	if _, err := nilVerifier.VerifyReadOnly(envelope, audience); err == nil {
		t.Fatal("nil verifier VerifyReadOnly succeeded")
	}
}

func TestExpiryIsRefused(t *testing.T) {
	clock := newFakeClock()
	signer := newTestSigner(t, clock)
	verifier := newTestVerifier(t, clock, signer.Replay())
	envelope, err := signer.Sign(context.Background(), testPrincipal(), Audience{PluginID: "demo.plugin", Tool: "greet"})
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(31 * time.Second)
	if _, err := verifier.Verify(envelope, Audience{PluginID: "demo.plugin", Tool: "greet"}); !errors.Is(err, ErrExpired) {
		t.Fatalf("error = %v, want ErrExpired", err)
	}
}

func TestTTLBoundedByToolDeadline(t *testing.T) {
	clock := newFakeClock()
	signer := newTestSigner(t, clock)
	ctx, cancel := context.WithDeadline(context.Background(), clock.Now().Add(200*time.Millisecond))
	defer cancel()
	envelope, err := signer.Sign(ctx, testPrincipal(), Audience{PluginID: "demo.plugin", Tool: "greet"})
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	if window := envelope.Exp - envelope.IssuedAt; window > 200 {
		t.Fatalf("window = %dms, want <= 200ms (the call deadline)", window)
	}
}

func TestExpiredDeadlineIsRefused(t *testing.T) {
	clock := newFakeClock()
	signer := newTestSigner(t, clock)
	ctx, cancel := context.WithDeadline(context.Background(), clock.Now().Add(-time.Second))
	defer cancel()
	if _, err := signer.Sign(ctx, testPrincipal(), Audience{PluginID: "demo.plugin", Tool: "greet"}); !errors.Is(err, ErrExpired) {
		t.Fatalf("error = %v, want ErrExpired", err)
	}
}

func TestAudienceMismatchIsRefused(t *testing.T) {
	clock := newFakeClock()
	signer := newTestSigner(t, clock)
	verifier := newTestVerifier(t, clock, signer.Replay())
	envelope, err := signer.Sign(context.Background(), testPrincipal(), Audience{PluginID: "demo.plugin", Tool: "greet"})
	if err != nil {
		t.Fatal(err)
	}
	cases := []Audience{
		{PluginID: "other.plugin", Tool: "greet"},
		{PluginID: "demo.plugin", Tool: "other_tool"},
		{PluginID: "demo.plugin", Tool: "greet", ToolCallID: "other-call"},
	}
	for _, want := range cases {
		if _, err := verifier.Verify(envelope, want); !errors.Is(err, ErrAudience) {
			t.Fatalf("audience %+v: error = %v, want ErrAudience", want, err)
		}
	}
}

func TestUnknownPermissionIsRefused(t *testing.T) {
	clock := newFakeClock()
	signer := newTestSigner(t, clock)
	principal := testPrincipal()
	principal.Permissions = []string{"root.everything"}
	principal.Scopes = nil
	if _, err := signer.Sign(context.Background(), principal, Audience{PluginID: "demo.plugin", Tool: "greet"}); !errors.Is(err, ErrUnknownPermission) {
		t.Fatalf("Sign error = %v, want ErrUnknownPermission", err)
	}

	// A signer whose registry is wider than the verifier's produces a valid
	// signature that the verifier still refuses: the closed registry is
	// checked on both sides.
	wide := NewKeyRegistry([]string{"root.everything"})
	wideReplay := NewReplayRegistry(8)
	wideReplay.SetClock(clock.Now)
	wideSigner, err := NewSigner(SignerOptions{Secret: testSecret(), Registry: wide, Replay: wideReplay, Now: clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := wideSigner.Sign(context.Background(), principal, Audience{PluginID: "demo.plugin", Tool: "greet"})
	if err != nil {
		t.Fatal(err)
	}
	verifier := newTestVerifier(t, clock, wideSigner.Replay())
	if _, err := verifier.Verify(envelope, Audience{PluginID: "demo.plugin", Tool: "greet"}); !errors.Is(err, ErrUnknownPermission) {
		t.Fatalf("Verify error = %v, want ErrUnknownPermission", err)
	}
}

func TestScopesMustBeInPermissions(t *testing.T) {
	clock := newFakeClock()
	signer := newTestSigner(t, clock)
	principal := testPrincipal()
	principal.Scopes = map[string]string{"bot.read": "tenant"}
	if _, err := signer.Sign(context.Background(), principal, Audience{PluginID: "demo.plugin", Tool: "greet"}); !errors.Is(err, ErrUnknownPermission) {
		t.Fatalf("error = %v, want a scope/permission refusal", err)
	}
}

func TestReplayRegistryIsBounded(t *testing.T) {
	clock := newFakeClock()
	registry := NewReplayRegistry(2)
	registry.SetClock(clock.Now)
	exp := clock.Now().Add(time.Minute).UnixMilli()
	if err := registry.Add("one", exp); err != nil {
		t.Fatal(err)
	}
	if err := registry.Add("two", exp); err != nil {
		t.Fatal(err)
	}
	if err := registry.Add("three", exp); !errors.Is(err, ErrReplayCapacity) {
		t.Fatalf("third add error = %v, want ErrReplayCapacity", err)
	}
	if err := registry.Add("one", exp); !errors.Is(err, ErrReplay) {
		t.Fatalf("duplicate add error = %v, want ErrReplay", err)
	}
	// Expired entries are pruned, so the registry stays bounded instead of
	// growing forever.
	clock.Advance(2 * time.Minute)
	if err := registry.Add("three", clock.Now().Add(time.Minute).UnixMilli()); err != nil {
		t.Fatalf("add after expiry: %v", err)
	}
	if registry.Len() != 1 {
		t.Fatalf("len = %d, want 1", registry.Len())
	}
}

func TestTokenAndMetaRoundTrip(t *testing.T) {
	clock := newFakeClock()
	signer := newTestSigner(t, clock)
	envelope, err := signer.Sign(context.Background(), testPrincipal(), Audience{PluginID: "demo.plugin", Tool: "greet"})
	if err != nil {
		t.Fatal(err)
	}
	token, err := Token(envelope)
	if err != nil {
		t.Fatalf("Token: %v", err)
	}
	parsed, err := ParseToken(token)
	if err != nil {
		t.Fatalf("ParseToken: %v", err)
	}
	if parsed.Nonce != envelope.Nonce || parsed.Sig != envelope.Sig {
		t.Fatalf("token round trip changed the envelope")
	}
	meta, err := Meta(envelope)
	if err != nil {
		t.Fatalf("Meta: %v", err)
	}
	decoded, err := DecodeMeta(meta)
	if err != nil {
		t.Fatalf("DecodeMeta: %v", err)
	}
	if decoded.AccountID != envelope.AccountID {
		t.Fatalf("meta round trip changed the envelope")
	}
	if _, err := DecodeMeta(json.RawMessage(`{"other":true}`)); !errors.Is(err, ErrMalformed) {
		t.Fatalf("missing envelope member error = %v, want ErrMalformed", err)
	}
}

func TestParseEnvelopeRejectsClosedMemberSetAndShape(t *testing.T) {
	valid := Envelope{V: 1, TenantID: "t", AccountID: "a", SessionID: "s", ToolCallID: "c",
		PluginID: "p", Tool: "x", IssuedAt: 1, Exp: 2, Nonce: "n", Sig: "s"}
	raw, err := json.Marshal(valid)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseEnvelope(raw); err != nil {
		t.Fatalf("valid envelope: %v", err)
	}
	var members map[string]any
	_ = json.Unmarshal(raw, &members)
	members["futureField"] = true
	extra, _ := json.Marshal(members)
	if _, err := ParseEnvelope(extra); !errors.Is(err, ErrMalformed) {
		t.Fatalf("unknown member error = %v, want ErrMalformed", err)
	}
	if _, err := ParseEnvelope(json.RawMessage(`[]`)); !errors.Is(err, ErrMalformed) {
		t.Fatalf("array error = %v, want ErrMalformed", err)
	}
	broken := valid
	broken.Exp = broken.IssuedAt
	raw, _ = json.Marshal(broken)
	if _, err := ParseEnvelope(raw); !errors.Is(err, ErrMalformed) {
		t.Fatalf("inverted window error = %v, want ErrMalformed", err)
	}
}

func TestWeakSecretIsRefused(t *testing.T) {
	if _, err := NewSigner(SignerOptions{Secret: []byte("short"), Registry: testRegistry()}); !errors.Is(err, ErrWeakSecret) {
		t.Fatalf("error = %v, want ErrWeakSecret", err)
	}
	if _, err := NewSigner(SignerOptions{Secret: testSecret()}); err == nil {
		t.Fatal("a signer without the closed registry was accepted")
	}
}

func TestKeyDerivationIsDomainSeparated(t *testing.T) {
	key, err := DeriveKey(testSecret())
	if err != nil {
		t.Fatal(err)
	}
	if len(key) != 32 {
		t.Fatalf("key length = %d, want 32", len(key))
	}
	if string(key) == testSecretText {
		t.Fatal("the derived key equals the deployment secret")
	}
}

func TestSanitizeArguments(t *testing.T) {
	clean, stripped, err := SanitizeArguments(json.RawMessage(`{"who":"world","botId":"forged","accountId":"forged","sessionId":"forged"}`))
	if err != nil {
		t.Fatalf("SanitizeArguments: %v", err)
	}
	if strings.Join(stripped, ",") != "accountId,botId,sessionId" {
		t.Fatalf("stripped = %v", stripped)
	}
	var fields map[string]any
	if err := json.Unmarshal(clean, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["who"] != "world" || len(fields) != 1 {
		t.Fatalf("clean arguments = %s", clean)
	}

	untouched := json.RawMessage(`{"targetSessionId":"s","nested":{"targetAccountId":"domain"}}`)
	same, stripped, err := SanitizeArguments(untouched)
	if err != nil {
		t.Fatalf("SanitizeArguments: %v", err)
	}
	if len(stripped) != 0 || string(same) != string(untouched) {
		t.Fatalf("untouched arguments changed: %s (stripped %v)", same, stripped)
	}
}

func TestSanitizeArgumentsNormalizesIdentityKeys(t *testing.T) {
	raw := json.RawMessage(`{"TenantID":"t","BOT_ID":"b","Account-Id":"a","Session.Id":"s",
		"options":{"ACCOUNTID":"nested"},"items":[{"RunID":"r"}]}`)
	clean, stripped, err := SanitizeArguments(raw)
	if err != nil {
		t.Fatalf("SanitizeArguments: %v", err)
	}
	if len(stripped) != 6 {
		t.Fatalf("stripped = %v, want all six identity paths", stripped)
	}
	for _, want := range []string{"TenantID", "BOT_ID", "Account-Id", "Session.Id", "options.ACCOUNTID", "items[0].RunID"} {
		found := false
		for _, got := range stripped {
			if got == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("stripped = %v, missing %q", stripped, want)
		}
	}
	var fields map[string]any
	if err := json.Unmarshal(clean, &fields); err != nil {
		t.Fatal(err)
	}
	if _, exists := fields["options"]; !exists {
		t.Fatalf("clean arguments lost the identity-free branch: %s", clean)
	}
}

func TestSanitizeArgumentsRejectsProtocolMeta(t *testing.T) {
	cases := []string{
		`{"_meta":{"keel.invocation":{}}}`,
		`{"_Meta":{"keel.invocation":{}}}`,
		`{"_META":{}}`,
		`{"arguments":{"_meta":{}}}`,
		`{"list":[{"keel.invocation":{}}]}`,
		`{"keelInvocation":{}}`,
		`{"keel-invocation":{}}`,
		`{"a":{"b":{"c":{"d":{"e":{"f":{"g":{"h":{"keel_invocation":{}}}}}}}}}}`,
	}
	for _, raw := range cases {
		if _, _, err := SanitizeArguments(json.RawMessage(raw)); !errors.Is(err, ErrModelMeta) {
			t.Fatalf("%s: error = %v, want ErrModelMeta", raw, err)
		}
	}
}

func TestSanitizeArgumentsKeepsBareMeta(t *testing.T) {
	// `meta` is a common, legitimate tool input. Only the protocol's `_meta`
	// spelling is reserved; rejecting or stripping bare `meta` would break real
	// schemas.
	raw := json.RawMessage(`{"meta":{"source":"clip"},"nested":{"meta":[1,2]}}`)
	clean, stripped, err := SanitizeArguments(raw)
	if err != nil {
		t.Fatalf("SanitizeArguments: %v", err)
	}
	if len(stripped) != 0 || string(clean) != string(raw) {
		t.Fatalf("bare meta changed: %s (stripped %v)", clean, stripped)
	}
}

func TestSanitizeArgumentsDepthNineProtocolKeyAndLimit(t *testing.T) {
	// A protocol key at depth nine (below the old depth-8 scan) must still be
	// rejected; nine nested objects around it.
	nested := `{"_meta":{}}`
	for i := 0; i < 8; i++ {
		nested = `{"level":` + nested + `}`
	}
	raw := json.RawMessage(`{"arguments":` + nested + `}`)
	if _, _, err := SanitizeArguments(raw); !errors.Is(err, ErrModelMeta) {
		t.Fatalf("depth-nine _meta error = %v, want ErrModelMeta", err)
	}

	// Beyond the hard limit the sanitizer fails closed rather than passing an
	// unscanned structure.
	deep := `{"leaf":true}`
	for i := 0; i < MaxArgumentDepth+2; i++ {
		deep = `{"level":` + deep + `}`
	}
	if _, _, err := SanitizeArguments(json.RawMessage(deep)); !errors.Is(err, ErrMalformed) {
		t.Fatalf("over-depth error = %v, want ErrMalformed", err)
	}
}
