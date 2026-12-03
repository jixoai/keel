package browserport

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestCommandSetIsClosedAndStable(t *testing.T) {
	want := []Command{
		"open", "read", "snapshot", "click", "fill", "press", "scroll",
		"waitFor", "upload", "download", "screenshot", "getState",
		"resume", "release", "close",
	}
	got := CommandNames()
	if len(got) != len(want) {
		t.Fatalf("CommandNames = %v, want %d entries", got, len(want))
	}
	for index, command := range got {
		if command != want[index] {
			t.Fatalf("CommandNames[%d] = %q, want %q", index, command, want[index])
		}
	}
	for _, command := range want {
		if !command.Valid() {
			t.Fatalf("command %q is not valid", command)
		}
	}
	for _, foreign := range []Command{"evaluate", "navigate", "screenshotRegion", "Open", ""} {
		if foreign.Valid() {
			t.Fatalf("foreign command %q is accepted", foreign)
		}
	}
	// Control operations are not page commands; only read-only commands are
	// retry candidates.
	for _, command := range []Command{CommandResume, CommandRelease, CommandClose} {
		if command.IsPageCommand() {
			t.Fatalf("%q is a control operation, not a page command", command)
		}
	}
	for _, command := range []Command{CommandClick, CommandFill, CommandUpload, CommandDownload, CommandOpen} {
		if command.IsReadOnly() {
			t.Fatalf("%q is side-effecting but reports read-only", command)
		}
	}
	for _, command := range []Command{CommandRead, CommandSnapshot, CommandGetState, CommandScreenshot} {
		if !command.IsReadOnly() {
			t.Fatalf("%q is read-only but reports a side effect", command)
		}
	}
}

func TestOutcomesAndCodesAreClosed(t *testing.T) {
	if len(OutcomeNames()) != 6 {
		t.Fatalf("outcome set = %v, want 6", OutcomeNames())
	}
	for _, outcome := range OutcomeNames() {
		if !outcome.Valid() {
			t.Fatalf("outcome %q is not valid", outcome)
		}
	}
	if Outcome("success").Valid() {
		t.Fatalf("an unlisted outcome is accepted")
	}
	if len(ErrorCodeNames()) != 11 {
		t.Fatalf("error-code set = %v, want 11", ErrorCodeNames())
	}
	for _, code := range ErrorCodeNames() {
		if !code.Valid() {
			t.Fatalf("code %q is not valid", code)
		}
	}
	if len(HumanReasonNames()) != 5 {
		t.Fatalf("human reasons = %v, want 5", HumanReasonNames())
	}
	for _, reason := range HumanReasonNames() {
		if !reason.Valid() {
			t.Fatalf("reason %q is not valid", reason)
		}
	}
}

func TestTimeoutPhasesAreClosed(t *testing.T) {
	want := []TimeoutPhase{TimeoutConnect, TimeoutDispatch, TimeoutObserve, TimeoutHuman, TimeoutDownload}
	got := TimeoutPhaseNames()
	if len(got) != len(want) {
		t.Fatalf("TimeoutPhaseNames = %v, want %d entries", got, len(want))
	}
	for index, phase := range got {
		if phase != want[index] || !phase.Valid() {
			t.Fatalf("timeout phase %d = %q, want %q and valid", index, phase, want[index])
		}
	}
	for _, foreign := range []TimeoutPhase{"waitFor", "nav", ""} {
		if foreign.Valid() {
			t.Fatalf("foreign timeout phase %q is accepted", foreign)
		}
	}
}

func TestInvocationFailsClosedOnMissingIdentity(t *testing.T) {
	valid := Invocation{
		TenantID: "tenant", BotID: "bot", AccountID: "account",
		SessionID: "session", ToolCallID: "call",
	}
	if typed := valid.Validate(); typed != nil {
		t.Fatalf("valid invocation rejected: %v", typed)
	}
	cases := map[string]Invocation{
		"empty":        {},
		"no-tenant":    {BotID: "bot", AccountID: "account", SessionID: "session", ToolCallID: "call"},
		"no-bot":       {TenantID: "tenant", AccountID: "account", SessionID: "session", ToolCallID: "call"},
		"no-account":   {TenantID: "tenant", BotID: "bot", SessionID: "session", ToolCallID: "call"},
		"no-session":   {TenantID: "tenant", BotID: "bot", AccountID: "account", ToolCallID: "call"},
		"no-tool-call": {TenantID: "tenant", BotID: "bot", AccountID: "account", SessionID: "session"},
		"whitespace":   {TenantID: "tenant\tx", BotID: "bot", AccountID: "account", SessionID: "session", ToolCallID: "call"},
	}
	for name, invocation := range cases {
		if typed := invocation.Validate(); typed == nil {
			t.Fatalf("%s: an incomplete invocation was accepted", name)
		} else if typed.Code != CodeAdapterUnavailable {
			t.Fatalf("%s: code = %s, want adapter_unavailable", name, typed.Code)
		}
	}
}

func TestOpaqueRefsAreRequired(t *testing.T) {
	if typed := AccountRef("").Validate(); typed == nil || typed.Code != CodePolicyDenied {
		t.Fatalf("empty accountRef = %+v, want policy_denied", typed)
	}
	if typed := ProfileRef("two words").Validate(); typed == nil || typed.Code != CodePolicyDenied {
		t.Fatalf("whitespace profileRef = %+v, want policy_denied", typed)
	}
	if typed := ProfileRef("profile-1").Validate(); typed != nil {
		t.Fatalf("valid profileRef rejected: %v", typed)
	}
}

func TestRedactionRemovesCredentialShapes(t *testing.T) {
	input := strings.Join([]string{
		`<input type="password" name="password" value="hunter2">`,
		`<input type="hidden" name="csrf_token" value="csrf-abc123">`,
		`<input id="plain" name="q" value="search-term">`,
		`Authorization: Bearer tok-live-abc123`,
		`Cookie: sessionid=session-abc123`,
		`Set-Cookie: sid=abc; HttpOnly`,
		`<p>Authorization: Basic dXNlcjpwYXNz</p>`,
		`<p>X-Api-Key: key-4</p>`,
		`<p>Cookie: sid=abc123</p>`,
		`<div>Set-Cookie: sid=abc123</div>`,
		`  X-Api-Key: key-5`,
		`<input name="otp" value="123456">`,
		`{"access_token":"json-abc123","refresh_token":"json-def456"}`,
		`eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.signature-part`,
		`-----BEGIN RSA PRIVATE KEY-----keymaterial-----END RSA PRIVATE KEY-----`,
	}, "\n")
	out, err := DefaultRedaction(input)
	if err != nil {
		t.Fatalf("DefaultRedaction: %v", err)
	}
	for _, secret := range []string{
		"hunter2", "csrf-abc123", "tok-live-abc123", "session-abc123",
		"json-abc123", "json-def456", "eyJhbGciOiJIUzI1NiJ9", "keymaterial",
		"dXNlcjpwYXNz", "key-4", "abc123", "123456",
	} {
		if strings.Contains(out, secret) {
			t.Fatalf("redacted output still contains %q:\n%s", secret, out)
		}
	}
	// A benign value is not destroyed: redaction is shape-based, not blanket.
	if !strings.Contains(out, "search-term") {
		t.Fatalf("a benign input value was redacted: %s", out)
	}
	if !strings.Contains(out, RedactedValue) {
		t.Fatalf("no redaction marker in output: %s", out)
	}
}

func TestRedactionFailsClosedOnUnclassifiableOutput(t *testing.T) {
	// A redactor that returns the input unchanged cannot prove a credential-free
	// result; it must fail, not pass the secret through.
	broken := func(input string) (string, error) { return input, nil }
	_, err := RedactWithValues(broken, `password=leaked-secret`, nil)
	if err == nil {
		t.Fatalf("an identity redactor was accepted for a credential-shaped input")
	}
	if !strings.Contains(err.Error(), "redaction") {
		t.Fatalf("error does not name redaction: %v", err)
	}
	// A known fill value that is present and survives is a failure too.
	leaking := func(input string) (string, error) { return input, nil }
	out, err := RedactWithValues(leaking, "the page echoed fill-value-1 verbatim", []string{"fill-value-1"})
	if err != nil {
		t.Fatalf("a known value present in output was not substituted: %v", err)
	}
	if strings.Contains(out, "fill-value-1") {
		t.Fatalf("a known fill value survived: %s", out)
	}
	// A known value that never appears in the output is not a leak.
	if _, err := RedactWithValues(broken, "page says nothing", []string{"fill-value-1"}); err != nil {
		t.Fatalf("an absent known value was treated as a leak: %v", err)
	}
	// A value too short to distinguish from page text fails closed.
	if _, err := RedactWithValues(nil, "abc", []string{"abc"}); err == nil {
		t.Fatalf("a one-to-three byte secret was accepted")
	}
}

func TestRedactURLRemovesSecretsAndUserinfo(t *testing.T) {
	out, err := RedactURL("https://user:pass@mock.example/callback?token=abc&next=%2Fhome#access_token=frag")
	if err != nil {
		t.Fatalf("RedactURL: %v", err)
	}
	for _, secret := range []string{"user:pass", "token=abc", "frag"} {
		if strings.Contains(out, secret) {
			t.Fatalf("redacted URL contains %q: %s", secret, out)
		}
	}
	if !strings.Contains(out, "next=%2Fhome") {
		t.Fatalf("redaction removed a benign query parameter: %s", out)
	}
	// Session-cookie names are credential-shaped in a URL query too.
	sessionURL, err := RedactURL("https://mock.example/cb?PHPSESSID=php-session-1&sid=sid-value")
	if err != nil {
		t.Fatalf("RedactURL session: %v", err)
	}
	for _, secret := range []string{"php-session-1", "sid-value"} {
		if strings.Contains(sessionURL, secret) {
			t.Fatalf("session URL leaked %q: %s", secret, sessionURL)
		}
	}
	// A non-parseable URL is a redaction failure, never a raw echo.
	if _, err := RedactURL("https://mock.example/%zz"); err == nil {
		t.Fatalf("an unparseable URL was accepted")
	}
}

func TestEvidenceURLRedactsKnownFillValue(t *testing.T) {
	builder := EvidenceBuilder{Store: NewMemoryBlobs()}
	evidence, err := builder.BuildEvidence(observation{
		url:        "https://mock.example/results?q=lens-query-7&next=%2Fhome",
		title:      "Results",
		capturedAt: time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC),
	}, "<p>Results</p>", "Results", []string{"lens-query-7"})
	if err != nil {
		t.Fatalf("BuildEvidence: %v", err)
	}
	if strings.Contains(evidence.URL, "lens-query-7") {
		t.Fatalf("evidence URL leaked a known fill value: %s", evidence.URL)
	}
	if !strings.Contains(evidence.URL, "next=%2Fhome") {
		t.Fatalf("evidence URL lost a benign query parameter: %s", evidence.URL)
	}
}

func TestRedactionRemovesHTMLEscapedKnownValues(t *testing.T) {
	input := `<div title="a&amp;b=c">a&amp;b=c</div>` +
		`<div title="ab&quot;cd">ab&quot;cd</div>` +
		`<div title="a&#38;b=c">a&#38;b=c</div>`
	out, err := RedactWithValues(nil, input, []string{"a&b=c", `ab"cd`})
	if err != nil {
		t.Fatalf("RedactWithValues: %v", err)
	}
	for _, form := range []string{
		"a&b=c", "a&amp;b=c", "a&#38;b=c", `ab"cd`, "ab&quot;cd", "ab&#34;cd",
	} {
		if strings.Contains(out, form) {
			t.Fatalf("escaped known value %q survived: %s", form, out)
		}
	}
	if !strings.Contains(out, RedactedValue) {
		t.Fatalf("no redaction marker in output: %s", out)
	}
	// An entity spelling outside the replacement set must fail closed rather
	// than return the decoded secret.
	if _, err := RedactWithValues(nil, "a&#x00026;b=c", []string{"a&b=c"}); err == nil {
		t.Fatalf("an unhandled HTML entity spelling was accepted")
	}
}

func TestJSONCredentialShapesAreRedacted(t *testing.T) {
	input := `{"accessToken":"opaque-live-token-123","refreshToken":"refresh-456",` +
		`"access-token":"hyphen-token","cookie":"sid=abc",` +
		`"authorization":"Basic dXNlcjpwYXNz","x-api-key":"key-789",` +
		`"clientSecret":"client-secret","idToken":"id-token",` +
		`"PHPSESSID":"php-session-1","JSESSIONID":"j-session-2",` +
		`"sid":"sid-value","otp":"123456","one-time-code":"654321"}`
	out, err := DefaultRedaction(input)
	if err != nil {
		t.Fatalf("DefaultRedaction: %v", err)
	}
	for _, secret := range []string{
		"opaque-live-token-123", "refresh-456", "hyphen-token", "sid=abc",
		"Basic dXNlcjpwYXNz", "key-789", "client-secret", "id-token",
		"php-session-1", "j-session-2", "sid-value", "123456", "654321",
	} {
		if strings.Contains(out, secret) {
			t.Fatalf("JSON credential %q survived redaction: %s", secret, out)
		}
	}
}

func TestKnownValueLowercasePercentEncodingIsRedacted(t *testing.T) {
	out, err := RedactWithValues(nil, "path=abc%2fdef", []string{"abc/def"})
	if err != nil {
		t.Fatalf("RedactWithValues: %v", err)
	}
	if strings.Contains(out, "abc%2fdef") {
		t.Fatalf("lowercase percent-encoded known value survived: %s", out)
	}
}

func TestCredentialKeyClassification(t *testing.T) {
	for _, key := range []string{
		"password", "PASSWORD", "access_token", "refreshToken", "csrf_token",
		"XSRF-TOKEN", "api_key", "apikey", "session_id", "client_secret",
		"accessToken", "access-token", "idToken", "clientSecret", "cookie",
		"set-cookie", "authorization", "Authorization", "x-api-key", "X-Api-Key",
		"PHPSESSID", "JSESSIONID", "sid", "otp", "one-time-code", "totp",
	} {
		if !IsCredentialKey(key) {
			t.Fatalf("credential key %q is not classified as one", key)
		}
	}
	for _, key := range []string{"q", "page", "next", "email", "item_id", "author"} {
		if IsCredentialKey(key) {
			t.Fatalf("benign key %q is classified as a credential", key)
		}
	}
}

func TestEvidenceBoundsAreUTF8Safe(t *testing.T) {
	// A multi-byte rune straddling the limit must be trimmed, not split.
	value := strings.Repeat("é", MaxEvidenceTextBytes/2+64)
	store := NewMemoryBlobs()
	result, err := capture(store, value, MaxEvidenceTextBytes)
	if err != nil {
		t.Fatalf("capture: %v", err)
	}
	if len(result.Inline) > MaxEvidenceTextBytes {
		t.Fatalf("inline = %d bytes, over the bound", len(result.Inline))
	}
	if !utf8.ValidString(result.Inline) {
		t.Fatalf("inline evidence is not valid UTF-8")
	}
	if !result.Truncated || result.Ref == "" || result.Sha256 == "" {
		t.Fatalf("bounded capture = %+v, want truncation with a ref", result)
	}
	data, err := store.Get(result.Ref)
	if err != nil {
		t.Fatalf("resolve ref: %v", err)
	}
	if string(data) != value {
		t.Fatalf("the reference does not address the full redacted value")
	}
}

func TestMemoryBlobsAreContentAddressedAndImmutable(t *testing.T) {
	store := NewMemoryBlobs()
	ref, digest, err := store.Put([]byte("first"))
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	if !strings.HasPrefix(ref, RefPrefix) || strings.HasPrefix(ref, RefPrefix+strings.ToUpper(digest)) {
		t.Fatalf("ref = %q, digest = %q", ref, digest)
	}
	if SHA256Hex([]byte("first")) != digest {
		t.Fatalf("digest does not match SHA256Hex")
	}
	if _, _, err := store.Put([]byte("first")); err != nil {
		t.Fatalf("idempotent Put: %v", err)
	}
	if store.Len() != 1 {
		t.Fatalf("store holds %d objects after a duplicate put", store.Len())
	}
	// A distinct capture is a distinct object, not an overwrite.
	second, _, err := store.Put([]byte("second"))
	if err != nil || second == ref {
		t.Fatalf("second put = %q / %v, want a distinct ref", second, err)
	}
	if store.Len() != 2 {
		t.Fatalf("store holds %d objects, want 2", store.Len())
	}
}

func TestLeaseRegistrySingleActiveAndTypedLosses(t *testing.T) {
	clock := NewClock(time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC))
	registry := NewLeaseRegistry(clock.Now, NewSequentialMinter(), time.Minute, 10*time.Minute)
	inv := Invocation{TenantID: "t", BotID: "b", AccountID: "a", SessionID: "s", ToolCallID: "c"}
	aw := AccountRef("acct-1")
	pw := ProfileRef("profile-1")

	lease, typed := registry.Acquire(inv, aw, pw)
	if typed != nil {
		t.Fatalf("Acquire: %v", typed)
	}
	if lease.ID() != "lease-1" {
		t.Fatalf("lease id = %q, want the deterministic mint", lease.ID())
	}
	// A second acquire is profile_busy with a bounded hint, not a second lease.
	_, typed = registry.Acquire(inv, aw, pw)
	if typed == nil || typed.Code != CodeProfileBusy {
		t.Fatalf("second acquire = %+v, want profile_busy", typed)
	}
	if typed.RetryAfterMs <= 0 || typed.RetryAfterMs > maxBusyRetryAfter.Milliseconds() {
		t.Fatalf("retryAfterMs = %d, want a bounded hint", typed.RetryAfterMs)
	}

	// The same ref under another tenant or account is a policy denial.
	other := inv
	other.AccountID = "a2"
	if _, typed := registry.Lookup(other, aw, pw, lease.ID()); typed == nil || typed.Code != CodePolicyDenied {
		t.Fatalf("cross-account lookup = %+v, want policy_denied", typed)
	}
	// A different session is a foreign lease too.
	foreignSession := inv
	foreignSession.SessionID = "s2"
	if _, typed := registry.Lookup(foreignSession, aw, pw, lease.ID()); typed == nil || typed.Code != CodePolicyDenied {
		t.Fatalf("cross-session lookup = %+v, want policy_denied", typed)
	}

	// Idle expiry is lease_lost and frees the key.
	clock.Advance(2 * time.Minute)
	if _, typed := registry.Lookup(inv, aw, pw, lease.ID()); typed == nil || typed.Code != CodeLeaseLost {
		t.Fatalf("expired lookup = %+v, want lease_lost", typed)
	}
	if _, typed := registry.Acquire(inv, aw, pw); typed != nil {
		t.Fatalf("acquire after expiry = %+v, want success", typed)
	}

	// Release is idempotent.
	if info, typed := registry.Release(inv, aw, pw, "lease-2"); typed != nil || info.State != LeaseReleased {
		t.Fatalf("Release = %+v / %+v, want released", info, typed)
	}
	if info, typed := registry.Release(inv, aw, pw, "lease-2"); typed != nil || info.State != LeaseReleased {
		t.Fatalf("second Release = %+v / %+v, want released", info, typed)
	}
	// Release of an unknown id is idempotent; release of a foreign lease is not.
	if _, typed := registry.Release(inv, aw, pw, "lease-unknown"); typed != nil {
		t.Fatalf("release of an unknown id = %+v, want nil", typed)
	}
	third, _ := registry.Acquire(inv, aw, pw)
	if _, typed := registry.Release(other, aw, pw, third.ID()); typed == nil || typed.Code != CodePolicyDenied {
		t.Fatalf("foreign release = %+v, want policy_denied", typed)
	}
	// The foreign release attempt did not destroy the rightful lease.
	if _, typed := registry.Lookup(inv, aw, pw, third.ID()); typed != nil {
		t.Fatalf("a foreign release destroyed the lease: %v", typed)
	}
}

func TestLeaseRegistryOneProfileOneLeaseAcrossPlugins(t *testing.T) {
	clock := NewClock(time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC))
	registry := NewLeaseRegistry(clock.Now, NewSequentialMinter(), time.Minute, 10*time.Minute)
	inv := Invocation{
		TenantID: "t", BotID: "b", AccountID: "a", SessionID: "s",
		ToolCallID: "c", PluginID: "plugin-a",
	}
	aw := AccountRef("acct")
	pw := ProfileRef("profile")
	lease, typed := registry.Acquire(inv, aw, pw)
	if typed != nil {
		t.Fatalf("Acquire: %v", typed)
	}
	// PluginID is caller metadata, not part of the profile identity. A second
	// plugin must not be able to open a second context for the same profile.
	other := inv
	other.PluginID = "plugin-b"
	if _, typed := registry.Acquire(other, aw, pw); typed == nil || typed.Code != CodeProfileBusy {
		t.Fatalf("cross-plugin acquire = %+v, want profile_busy", typed)
	}
	// The other plugin still cannot use the first plugin's lease.
	if _, typed := registry.Lookup(other, aw, pw, lease.ID()); typed == nil || typed.Code != CodePolicyDenied {
		t.Fatalf("cross-plugin lookup = %+v, want policy_denied", typed)
	}
}

func TestLeaseRegistryOneProfileAcrossAccounts(t *testing.T) {
	clock := NewClock(time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC))
	registry := NewLeaseRegistry(clock.Now, NewSequentialMinter(), time.Minute, 10*time.Minute)
	inv := Invocation{TenantID: "t", BotID: "b", AccountID: "a", SessionID: "s", ToolCallID: "c"}
	aw := AccountRef("acct")
	pw := ProfileRef("profile")
	lease, typed := registry.Acquire(inv, aw, pw)
	if typed != nil {
		t.Fatalf("Acquire: %v", typed)
	}
	other := inv
	other.AccountID = "a2"
	if _, typed := registry.Acquire(other, aw, pw); typed == nil || typed.Code != CodeProfileBusy {
		t.Fatalf("cross-account acquire = %+v, want profile_busy", typed)
	}
	if _, typed := registry.Lookup(other, aw, pw, lease.ID()); typed == nil || typed.Code != CodePolicyDenied {
		t.Fatalf("cross-account lookup = %+v, want policy_denied", typed)
	}
}

func TestNewMockRejectsDuplicateProfileBindings(t *testing.T) {
	cfg := DefaultMockConfig()
	cfg.Bindings = append(cfg.Bindings, Binding{
		TenantID: "tenant-a", AccountID: "account-99",
		AccountRef: "acct-alpha", ProfileRef: "profile-alpha",
	})
	defer func() {
		if recover() == nil {
			t.Fatalf("duplicate profile bindings were accepted")
		}
	}()
	NewMock(cfg)
}

func TestLeaseRegistryHeartbeatRespectsAbsoluteLifetime(t *testing.T) {
	clock := NewClock(time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC))
	registry := NewLeaseRegistry(clock.Now, NewSequentialMinter(), time.Minute, 3*time.Minute)
	inv := Invocation{TenantID: "t", BotID: "b", AccountID: "a", SessionID: "s", ToolCallID: "c"}
	lease, typed := registry.Acquire(inv, AccountRef("acct"), ProfileRef("profile"))
	if typed != nil {
		t.Fatalf("Acquire: %v", typed)
	}
	// Heartbeats inside the idle TTL keep it alive but never past maxAge.
	for step := 0; step < 3; step++ {
		clock.Advance(50 * time.Second)
		if _, typed := registry.Touch(inv, AccountRef("acct"), ProfileRef("profile"), lease.ID()); typed != nil {
			t.Fatalf("heartbeat %d: %v", step, typed)
		}
	}
	clock.Advance(30 * time.Second) // now past the absolute 3m deadline
	if _, typed := registry.Touch(inv, AccountRef("acct"), ProfileRef("profile"), lease.ID()); typed == nil || typed.Code != CodeLeaseLost {
		t.Fatalf("heartbeat past max lifetime = %+v, want lease_lost", typed)
	}
}

func TestLeaseRegistryRestartLosesEveryLease(t *testing.T) {
	clock := NewClock(time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC))
	registry := NewLeaseRegistry(clock.Now, NewSequentialMinter(), time.Minute, 10*time.Minute)
	inv := Invocation{TenantID: "t", BotID: "b", AccountID: "a", SessionID: "s", ToolCallID: "c"}
	lease, typed := registry.Acquire(inv, AccountRef("acct"), ProfileRef("profile"))
	if typed != nil {
		t.Fatalf("Acquire: %v", typed)
	}
	if lost := registry.Restart(); lost != 1 {
		t.Fatalf("Restart lost %d leases, want 1", lost)
	}
	if _, typed := registry.Lookup(inv, AccountRef("acct"), ProfileRef("profile"), lease.ID()); typed == nil || typed.Code != CodeLeaseLost {
		t.Fatalf("lookup after restart = %+v, want lease_lost", typed)
	}
	// A restart never replays the old lease: a new acquire is a new id.
	next, typed := registry.Acquire(inv, AccountRef("acct"), ProfileRef("profile"))
	if typed != nil {
		t.Fatalf("Acquire after restart: %v", typed)
	}
	if next.ID() == lease.ID() {
		t.Fatalf("a restart reused the pre-restart lease id")
	}
}

func TestErrorRendersWithoutSecrets(t *testing.T) {
	typed := &Error{Code: CodeProfileBusy, Message: "the profile is busy", RetryAfterMs: 2000}
	if typed.Error() != "profile_busy: the profile is busy" {
		t.Fatalf("Error() = %q", typed.Error())
	}
	if (&Error{Code: CodeLeaseLost}).Error() != "lease_lost" {
		t.Fatalf("Error() without a message included one")
	}
}

func TestCredentialKeyClassificationSessionCookieVariants(t *testing.T) {
	for _, key := range []string{
		"session-id", "_session_id", "sessionid", "connect.sid",
		"laravel_session", "ASP.NET_SessionId", "phpsessid", "jsessionid",
	} {
		if !IsCredentialKey(key) {
			t.Fatalf("session cookie key %q is not classified as a credential", key)
		}
	}
}

func TestEmbeddedHeaderAndDerivedTextAreRedacted(t *testing.T) {
	input := `Callback complete Authorization: Basic dXNlcjpwYXNz X-Api-Key: key-4 Cookie: sid=abc123`
	out, err := DefaultRedaction(input)
	if err != nil {
		t.Fatalf("Redact: %v", err)
	}
	for _, secret := range []string{"dXNlcjpwYXNz", "key-4", "sid=abc123"} {
		if strings.Contains(out, secret) {
			t.Fatalf("embedded header secret %q survived: %s", secret, out)
		}
	}
	// Derived text (tags replaced with spaces) must use the same boundary.
	derived := `Callback complete <p>Authorization: Basic dXNlcjpwYXNz</p> <p>X-Api-Key: key-4</p>`
	out, err = DefaultRedaction(derived)
	if err != nil {
		t.Fatalf("Redact derived: %v", err)
	}
	if strings.Contains(out, "dXNlcjpwYXNz") || strings.Contains(out, "key-4") {
		t.Fatalf("HTML-embedded header secret survived: %s", out)
	}
}

func TestEvidenceRefsExpireWithTheLease(t *testing.T) {
	mock := NewMock(DefaultMockConfig())
	ctx := context.Background()
	inv := Invocation{TenantID: "tenant-a", BotID: "bot-a", AccountID: "account-1", SessionID: "session-a", ToolCallID: "call-a"}
	result := mock.Execute(ctx, Request{
		Invocation: inv, AccountRef: "acct-alpha", ProfileRef: "profile-alpha", Command: CommandOpen,
		Args: Args{URL: "https://mock.example/dashboard"},
	})
	if result.Outcome != OutcomeOK || result.Evidence.HTMLRef == "" {
		t.Fatalf("open = %+v, want evidence with an HTML ref", result)
	}
	fixture := mock.Fixture()
	fixture.AdvanceClock(DefaultLeaseTTL + time.Second)
	if _, err := fixture.ResolveRef(result.Evidence.HTMLRef); err == nil {
		t.Fatal("an evidence ref resolved after its lease expired; refs must be lease-scoped")
	}
}
