// Package browserporttest is the exported BrowserPort conformance suite.
//
// Any adapter (the in-process Mock now, a real BU adapter later) must pass the
// same suite before it is bound. The suite drives only the public contract: it
// submits Requests and asserts typed Results, evidence shapes, lease semantics
// and the absence of credentials. It never imports adapter internals.
//
// Usage:
//
//	func TestMyAdapterConformance(t *testing.T) {
//		browserporttest.Run(t, browserporttest.FactoryFunc(func(t *testing.T) (browserport.Port, browserport.ConformanceFixture) {
//			m := browserport.NewMock(browserport.DefaultMockConfig())
//			return m, m.Fixture()
//		}))
//	}
//
// The fixture tells the suite the adapter's trusted bindings, role pages,
// lease TTL and the three test controls the cases need: resolve a pending human
// challenge, advance the adapter's clock, and restart the adapter. A real
// adapter's fixture resolves a human by a human driver and restarts by
// recreating the process; the mock uses its scripted page and virtual clock.
package browserporttest

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/browserport"
)

// Factory builds a fresh adapter per case. The suite calls it once per case, so
// a factory must not share leases across cases.
type Factory interface {
	New(t *testing.T) (port browserport.Port, fixture browserport.ConformanceFixture)
}

// FactoryFunc adapts a function to Factory.
type FactoryFunc func(t *testing.T) (browserport.Port, browserport.ConformanceFixture)

// New implements Factory.
func (f FactoryFunc) New(t *testing.T) (browserport.Port, browserport.ConformanceFixture) {
	t.Helper()
	return f(t)
}

// Run executes the full conformance suite against one adapter.
func Run(t *testing.T, factory Factory) {
	t.Helper()
	for _, c := range cases {
		c := c
		t.Run(c.Name, func(t *testing.T) {
			t.Helper()
			port, fixture := factory.New(t)
			if fixture.ResolveRef == nil {
				t.Fatalf("ConformanceFixture.ResolveRef is required to scan referenced evidence")
			}
			h := &harness{t: t, port: port, fixture: fixture}
			c.run(h)
		})
	}
}

// Case is one named conformance case. Manifest returns the suite's canonical
// case list; a host pinning a suite hash uses it the way loadout pins loop
// manifests.
type Case struct {
	Name  string
	Title string
	run   func(*harness)
}

// Manifest returns the suite's case list in run order.
func Manifest() []Case {
	out := make([]Case, 0, len(cases))
	for _, c := range cases {
		out = append(out, Case{Name: c.Name, Title: c.Title})
	}
	return out
}

// cases is the suite. Keep names stable: they are the manifest.
var cases = []Case{
	{Name: "CommandSet", Title: "the closed command set is exposed and stable", run: caseCommandSet},
	{Name: "UnknownCommand", Title: "an unknown command is typed unsupported and touches nothing", run: caseUnknownCommand},
	{Name: "IdentityMissing", Title: "a missing trusted invocation fails closed", run: caseIdentityMissing},
	{Name: "IdentityCrossAccount", Title: "a profile bound to another account is policy_denied", run: caseIdentityCrossAccount},
	{Name: "OpenReadSnapshotState", Title: "open/read/snapshot/getState close the loop with evidence", run: caseOpenReadSnapshotState},
	{Name: "FillReadback", Title: "a fill value is never echoed by fill or a later read", run: caseFillReadback},
	{Name: "PressScrollUploadWait", Title: "press/scroll/upload/waitFor advance state and reject host paths", run: casePressScrollUploadWait},
	{Name: "SnapshotRefElementCommands", Title: "read/fill/press/upload accept a snapshot ref and reject a stale one", run: caseSnapshotRefElementCommands},
	{Name: "LeaseContention", Title: "second open of one profile is profile_busy with a retry hint", run: caseLeaseContention},
	{Name: "LeaseTTLAndRelease", Title: "TTL expiry is lease_lost and release is idempotent", run: caseLeaseTTLAndRelease},
	{Name: "LeaseRestart", Title: "a restart loses leases and never replays an action", run: caseLeaseRestart},
	{Name: "NeedsHumanResume", Title: "needs_human then resume only succeeds after the human acts", run: caseNeedsHumanResume},
	{Name: "TimeoutAndCancel", Title: "timeout carries phase/attempted and cancellation is idempotent", run: caseTimeoutAndCancel},
	{Name: "UnknownOutcome", Title: "an unprovable side effect is terminal unknown_outcome", run: caseUnknownOutcome},
	{Name: "EvidenceHashRedaction", Title: "evidence hashes, bounds and redacts credential shapes", run: caseEvidenceHashRedaction},
	{Name: "ScreenshotDownload", Title: "screenshot/download evidence is hashed and content-addressed", run: caseScreenshotDownload},
	{Name: "RedactionFailure", Title: "a redaction failure fails instead of leaking", run: caseRedactionFailure},
	{Name: "NoCredentials", Title: "results never carry a cookie, password or auth header", run: caseNoCredentials},
	{Name: "LensFlow", Title: "an opaque-ref Lens flow runs with no Omni names", run: caseLensFlow},
}

// harness carries one case's adapter and fixture.
type harness struct {
	t       *testing.T
	port    browserport.Port
	fixture browserport.ConformanceFixture
}

// principal returns an Invocation for the fixture binding at index.
func (h *harness) principal(index int) browserport.Invocation {
	h.t.Helper()
	if index < 0 || index >= len(h.fixture.Bindings) {
		h.t.Fatalf("fixture has %d bindings; case asked for %d", len(h.fixture.Bindings), index)
	}
	b := h.fixture.Bindings[index]
	return browserport.Invocation{
		TenantID:   b.TenantID,
		BotID:      "bot-lens",
		AccountID:  b.AccountID,
		SessionID:  "session-" + string(b.AccountRef),
		ToolCallID: "call-" + string(b.ProfileRef),
	}
}

func (h *harness) request(index int, command browserport.Command, args browserport.Args) browserport.Request {
	h.t.Helper()
	b := h.fixture.Bindings[index]
	return browserport.Request{
		Invocation: h.principal(index),
		AccountRef: b.AccountRef,
		ProfileRef: b.ProfileRef,
		Command:    command,
		Args:       args,
	}
}

func (h *harness) withLease(request browserport.Request, result browserport.Result) browserport.Request {
	h.t.Helper()
	request.LeaseID = result.LeaseID
	return request
}

func (h *harness) execute(request browserport.Request) browserport.Result {
	h.t.Helper()
	return h.port.Execute(context.Background(), request)
}

// open opens the role page for binding index and requires ok.
func (h *harness) open(index int, role string) browserport.Result {
	h.t.Helper()
	result := h.execute(h.request(index, browserport.CommandOpen, browserport.Args{URL: h.url(role)}))
	if result.Outcome != browserport.OutcomeOK {
		h.t.Fatalf("open %s = %s (%+v), want ok", role, result.Outcome, result.Error)
	}
	if result.LeaseID == "" || result.Lease == nil {
		h.t.Fatalf("open %s returned no lease", role)
	}
	if result.Evidence.URL == "" || result.Evidence.Title == "" || result.Evidence.CapturedAt.IsZero() {
		h.t.Fatalf("open %s evidence is incomplete: %+v", role, result.Evidence)
	}
	return result
}

func (h *harness) url(role string) string {
	h.t.Helper()
	u, ok := h.fixture.Roles[role]
	if !ok || u == "" {
		h.t.Fatalf("fixture has no page for role %q", role)
	}
	return u
}

func (h *harness) requireOutcome(result browserport.Result, want browserport.Outcome) {
	h.t.Helper()
	if result.Outcome != want {
		h.t.Fatalf("outcome = %s (%+v), want %s", result.Outcome, result.Error, want)
	}
}

func (h *harness) requireCode(result browserport.Result, want browserport.ErrorCode) {
	h.t.Helper()
	if result.Error == nil {
		h.t.Fatalf("outcome %s carries no error; want code %s", result.Outcome, want)
	}
	if result.Error.Code != want {
		h.t.Fatalf("error code = %s (%q), want %s", result.Error.Code, result.Error.Message, want)
	}
}

func (h *harness) closeLease(request browserport.Request) {
	h.t.Helper()
	result := h.execute(request)
	if result.Outcome != browserport.OutcomeOK {
		h.t.Fatalf("close = %s (%+v), want ok", result.Outcome, result.Error)
	}
}

// requireNoSecret scans every string-bearing member of a result for a secret.
func (h *harness) requireNoSecret(result browserport.Result, secrets ...string) {
	h.t.Helper()
	text := resultText(result)
	for _, secret := range secrets {
		if strings.Contains(text, secret) {
			h.t.Fatalf("result leaked %q: %s", secret, text)
		}
	}
}

// requireNoSecretRefs checks both inline evidence and every referenced blob.
// A redacted inline field is not enough if the content-addressed reference
// still resolves to the unredacted page.
func (h *harness) requireNoSecretRefs(result browserport.Result, secrets ...string) {
	h.t.Helper()
	h.requireNoSecret(result, secrets...)
	for _, ref := range []string{
		result.Evidence.HTMLRef, result.Evidence.TextRef,
		result.Evidence.SnapshotRef, result.Evidence.ScreenshotRef,
		result.Evidence.DownloadRef,
	} {
		if ref == "" {
			continue
		}
		data, err := h.fixture.ResolveRef(ref)
		if err != nil {
			h.t.Fatalf("resolve evidence ref %s: %v", ref, err)
		}
		for _, secret := range secrets {
			if strings.Contains(string(data), secret) {
				h.t.Fatalf("referenced evidence %s leaked %q", ref, secret)
			}
		}
	}
}

// --- cases ---

func caseCommandSet(h *harness) {
	closed := browserport.CommandNames()
	if len(closed) != 15 {
		h.t.Fatalf("closed command set has %d entries, want 15: %v", len(closed), closed)
	}
	want := []browserport.Command{
		"open", "read", "snapshot", "click", "fill", "press", "scroll",
		"waitFor", "upload", "download", "screenshot", "getState",
		"resume", "release", "close",
	}
	if strings.Join(commandsOf(closed), ",") != strings.Join(commandsOf(want), ",") {
		h.t.Fatalf("closed command set = %v, want %v", closed, want)
	}
	for _, command := range closed {
		if !command.Valid() {
			h.t.Fatalf("command %q is not valid", command)
		}
	}
	if browserport.Command("evaluate").Valid() {
		h.t.Fatalf("a vendor command name is accepted")
	}
	if got := len(browserport.ErrorCodeNames()); got != 11 {
		h.t.Fatalf("closed error vocabulary has %d entries, want 11", got)
	}
	if got := len(browserport.OutcomeNames()); got != 6 {
		h.t.Fatalf("outcome set has %d entries, want 6", got)
	}
	if got := len(browserport.HumanReasonNames()); got != 5 {
		h.t.Fatalf("human reason set has %d entries, want 5", got)
	}
}

func commandsOf(commands []browserport.Command) []string {
	out := make([]string, len(commands))
	for index, command := range commands {
		out[index] = string(command)
	}
	return out
}

func caseUnknownCommand(h *harness) {
	request := h.request(0, browserport.Command("evaluate"), browserport.Args{})
	result := h.execute(request)
	h.requireOutcome(result, browserport.OutcomeFailed)
	h.requireCode(result, browserport.CodeUnsupported)
	if result.LeaseID != "" || result.Evidence.URL != "" {
		h.t.Fatalf("an unsupported command produced browser state: %+v", result)
	}
	// Nothing was opened, so the profile is still free.
	result = h.execute(h.request(0, browserport.CommandOpen, browserport.Args{URL: h.url(browserport.FixtureOpen)}))
	h.requireOutcome(result, browserport.OutcomeOK)
}

func caseIdentityMissing(h *harness) {
	variants := []struct {
		name   string
		invoke browserport.Invocation
	}{
		{"all-empty", browserport.Invocation{}},
		{"no-tenant", browserport.Invocation{BotID: "bot", AccountID: "account", SessionID: "session", ToolCallID: "call"}},
		{"no-account", browserport.Invocation{TenantID: "tenant", BotID: "bot", SessionID: "session", ToolCallID: "call"}},
		{"no-session", browserport.Invocation{TenantID: "tenant", BotID: "bot", AccountID: "account", ToolCallID: "call"}},
		{"no-toolcall", browserport.Invocation{TenantID: "tenant", BotID: "bot", AccountID: "account", SessionID: "session"}},
		{"whitespace", browserport.Invocation{TenantID: "tenant two", BotID: "bot", AccountID: "account", SessionID: "session", ToolCallID: "call"}},
	}
	for _, variant := range variants {
		variant := variant
		h.t.Run(variant.name, func(t *testing.T) {
			request := browserport.Request{
				Invocation: variant.invoke,
				AccountRef: h.fixture.Bindings[0].AccountRef,
				ProfileRef: h.fixture.Bindings[0].ProfileRef,
				Command:    browserport.CommandOpen,
				Args:       browserport.Args{URL: h.url(browserport.FixtureOpen)},
			}
			result := h.execute(request)
			if result.Outcome != browserport.OutcomeFailed {
				t.Fatalf("missing identity outcome = %s, want failed", result.Outcome)
			}
			if result.Error == nil || result.Error.Code != browserport.CodeAdapterUnavailable {
				t.Fatalf("missing identity error = %+v, want adapter_unavailable", result.Error)
			}
			if result.LeaseID != "" || result.Evidence.URL != "" {
				t.Fatalf("missing identity produced browser state: %+v", result)
			}
		})
	}
	// No anonymous profile was opened.
	result := h.execute(h.request(0, browserport.CommandOpen, browserport.Args{URL: h.url(browserport.FixtureOpen)}))
	h.requireOutcome(result, browserport.OutcomeOK)
}

func caseIdentityCrossAccount(h *harness) {
	// Binding 0's profile presented under binding 1's trusted identity.
	foreign := h.request(1, browserport.CommandOpen, browserport.Args{URL: h.url(browserport.FixtureOpen)})
	foreign.AccountRef = h.fixture.Bindings[0].AccountRef
	foreign.ProfileRef = h.fixture.Bindings[0].ProfileRef
	result := h.execute(foreign)
	// The refs are not bound to binding 1's account at all: policy_denied.
	h.requireOutcome(result, browserport.OutcomeFailed)
	h.requireCode(result, browserport.CodePolicyDenied)

	// A different account's own profile is independent: isolation is per
	// profile, not a global lock.
	result = h.execute(h.request(1, browserport.CommandOpen, browserport.Args{URL: h.url(browserport.FixtureOpen)}))
	h.requireOutcome(result, browserport.OutcomeOK)
	// Binding 0's profile is still free because binding 1 never touched it.
	result = h.execute(h.request(0, browserport.CommandOpen, browserport.Args{URL: h.url(browserport.FixtureOpen)}))
	h.requireOutcome(result, browserport.OutcomeOK)
	// The same profile opened twice under its own owner is profile_busy.
	result = h.execute(h.request(0, browserport.CommandOpen, browserport.Args{URL: h.url(browserport.FixtureOpen)}))
	h.requireCode(result, browserport.CodeProfileBusy)
}

func caseOpenReadSnapshotState(h *harness) {
	opened := h.open(0, browserport.FixtureOpen)
	if opened.State == nil || opened.State.URL != opened.Evidence.URL {
		h.t.Fatalf("open returned no page state: %+v", opened.State)
	}
	if opened.Evidence.HTML == "" || opened.Evidence.Text == "" {
		h.t.Fatalf("open evidence lacks HTML/text: %+v", opened.Evidence)
	}
	if !strings.HasPrefix(opened.Evidence.HTMLRef, browserport.RefPrefix) {
		h.t.Fatalf("open HTML ref = %q, want prefix %q", opened.Evidence.HTMLRef, browserport.RefPrefix)
	}

	read := h.execute(h.withLease(h.request(0, browserport.CommandRead, browserport.Args{Format: browserport.ReadHTML}), opened))
	h.requireOutcome(read, browserport.OutcomeOK)
	if read.Evidence.HTML == "" || read.Evidence.HTMLSha256 == "" {
		h.t.Fatalf("read returned no hashed HTML: %+v", read.Evidence)
	}
	if read.Evidence.CapturedAt.IsZero() {
		h.t.Fatalf("read evidence has no capture time")
	}

	state := h.execute(h.withLease(h.request(0, browserport.CommandGetState, browserport.Args{}), opened))
	h.requireOutcome(state, browserport.OutcomeOK)
	if state.State == nil || state.State.Lease.LeaseID != opened.LeaseID {
		h.t.Fatalf("getState did not report the active lease: %+v", state.State)
	}
	if state.State.Human != nil {
		h.t.Fatalf("getState reported a human challenge on a plain page")
	}

	snapshot := h.execute(h.withLease(h.request(0, browserport.CommandSnapshot, browserport.Args{}), opened))
	h.requireOutcome(snapshot, browserport.OutcomeOK)
	if snapshot.Evidence.Snapshot == "" || len(snapshot.SnapshotRefs) == 0 {
		h.t.Fatalf("snapshot returned no summary or refs: %+v", snapshot)
	}
	if snapshot.Evidence.SnapshotSha256 == "" {
		h.t.Fatalf("snapshot evidence has no digest")
	}

	// A click on the form submit navigates and produces fresh evidence. The
	// snapshot ref is also accepted; this case asserts both addressing modes.
	click := h.execute(h.withLease(h.request(0, browserport.CommandClick, browserport.Args{Selector: browserport.SelectorSubmit}), opened))
	h.requireOutcome(click, browserport.OutcomeOK)
	if click.PageID == opened.PageID {
		h.t.Fatalf("click did not advance the page id: %s", click.PageID)
	}
	if click.URL != h.url(browserport.FixtureForm) {
		h.t.Fatalf("click landed on %q, want the checkout page", click.URL)
	}
	// A snapshot ref is an accepted alternate address for the same element.
	var submitRef string
	for _, ref := range snapshot.SnapshotRefs {
		if ref.Selector == browserport.SelectorSubmit {
			submitRef = ref.Ref
		}
	}
	if submitRef == "" {
		h.t.Fatalf("snapshot did not address the submit element: %+v", snapshot.SnapshotRefs)
	}
	byRef := h.execute(h.withLease(h.request(0, browserport.CommandClick, browserport.Args{Ref: submitRef}), opened))
	h.requireOutcome(byRef, browserport.OutcomeOK)
}

func caseFillReadback(h *harness) {
	opened := h.open(0, browserport.FixtureOpen)
	// A fill by selector records the value but never echoes it.
	fill := h.execute(h.withLease(h.request(0, browserport.CommandFill, browserport.Args{
		Selector: browserport.SelectorSearch, Value: "lens-query-7",
	}), opened))
	h.requireOutcome(fill, browserport.OutcomeOK)
	h.requireNoSecretRefs(fill, "lens-query-7")
	// A subsequent read of the page cannot recover the fill value either.
	read := h.execute(h.withLease(h.request(0, browserport.CommandRead, browserport.Args{}), opened))
	h.requireOutcome(read, browserport.OutcomeOK)
	h.requireNoSecretRefs(read, "lens-query-7")
}

func casePressScrollUploadWait(h *harness) {
	opened := h.open(0, browserport.FixtureDownload)
	press := h.execute(h.withLease(h.request(0, browserport.CommandPress, browserport.Args{Key: "ArrowDown"}), opened))
	h.requireOutcome(press, browserport.OutcomeOK)
	scroll := h.execute(h.withLease(h.request(0, browserport.CommandScroll, browserport.Args{DY: 120}), opened))
	h.requireOutcome(scroll, browserport.OutcomeOK)
	wait := h.execute(h.withLease(h.request(0, browserport.CommandWaitFor, browserport.Args{
		Text: "report",
	}), opened))
	h.requireOutcome(wait, browserport.OutcomeOK)
	upload := h.execute(h.withLease(h.request(0, browserport.CommandUpload, browserport.Args{
		Selector: browserport.SelectorExport, FileRef: "file-abc123",
	}), opened))
	h.requireOutcome(upload, browserport.OutcomeOK)
	// An arbitrary host path is never accepted as a file ref.
	hostPath := h.execute(h.withLease(h.request(0, browserport.CommandUpload, browserport.Args{
		Selector: browserport.SelectorExport, FileRef: "/etc/passwd",
	}), opened))
	h.requireOutcome(hostPath, browserport.OutcomeFailed)
	h.requireCode(hostPath, browserport.CodeInvalidRequest)
	// Missing inputs are typed invalid_request, not a silent success.
	for _, args := range []browserport.Args{
		{},
		{Selector: browserport.SelectorExport},
	} {
		bad := h.execute(h.withLease(h.request(0, browserport.CommandUpload, args), opened))
		h.requireOutcome(bad, browserport.OutcomeFailed)
		h.requireCode(bad, browserport.CodeInvalidRequest)
	}
	emptyPress := h.execute(h.withLease(h.request(0, browserport.CommandPress, browserport.Args{}), opened))
	h.requireCode(emptyPress, browserport.CodeInvalidRequest)
	zeroScroll := h.execute(h.withLease(h.request(0, browserport.CommandScroll, browserport.Args{}), opened))
	h.requireCode(zeroScroll, browserport.CodeInvalidRequest)
	emptyWait := h.execute(h.withLease(h.request(0, browserport.CommandWaitFor, browserport.Args{}), opened))
	h.requireCode(emptyWait, browserport.CodeInvalidRequest)
}

func caseSnapshotRefElementCommands(h *harness) {
	refFor := func(snapshot browserport.Result, selector string) string {
		h.t.Helper()
		for _, ref := range snapshot.SnapshotRefs {
			if ref.Selector == selector {
				return ref.Ref
			}
		}
		h.t.Fatalf("snapshot did not address %s: %+v", selector, snapshot.SnapshotRefs)
		return ""
	}

	opened := h.open(0, browserport.FixtureForm)
	snapshot := h.execute(h.withLease(h.request(0, browserport.CommandSnapshot, browserport.Args{}), opened))
	h.requireOutcome(snapshot, browserport.OutcomeOK)
	emailRef := refFor(snapshot, browserport.SelectorEmail)
	submitRef := refFor(snapshot, browserport.SelectorSubmit)

	// read accepts a snapshot ref as the element address.
	read := h.execute(h.withLease(h.request(0, browserport.CommandRead, browserport.Args{
		Ref: emailRef, Format: browserport.ReadText,
	}), opened))
	h.requireOutcome(read, browserport.OutcomeOK)

	// fill accepts a snapshot ref and still never echoes the value.
	fill := h.execute(h.withLease(h.request(0, browserport.CommandFill, browserport.Args{
		Ref: emailRef, Value: "lens-ref-fill",
	}), opened))
	h.requireOutcome(fill, browserport.OutcomeOK)
	h.requireNoSecretRefs(fill, "lens-ref-fill")

	// press accepts a snapshot ref. Tab has no navigation side effect.
	press := h.execute(h.withLease(h.request(0, browserport.CommandPress, browserport.Args{
		Ref: submitRef, Key: "Tab",
	}), opened))
	h.requireOutcome(press, browserport.OutcomeOK)

	// A ref outside the last snapshot is a typed not_found, not a silent
	// whole-page read or an ignored element.
	stale := h.execute(h.withLease(h.request(0, browserport.CommandRead, browserport.Args{
		Ref: "snap-999", Format: browserport.ReadText,
	}), opened))
	h.requireOutcome(stale, browserport.OutcomeFailed)
	h.requireCode(stale, browserport.CodeNotFound)

	// upload accepts a snapshot ref for an input that accepts uploads.
	h.closeLease(h.withLease(h.request(0, browserport.CommandClose, browserport.Args{}), opened))
	download := h.open(0, browserport.FixtureDownload)
	downloadSnapshot := h.execute(h.withLease(h.request(0, browserport.CommandSnapshot, browserport.Args{}), download))
	h.requireOutcome(downloadSnapshot, browserport.OutcomeOK)
	upload := h.execute(h.withLease(h.request(0, browserport.CommandUpload, browserport.Args{
		Ref: refFor(downloadSnapshot, browserport.SelectorExport), FileRef: "file-ref-abc123",
	}), download))
	h.requireOutcome(upload, browserport.OutcomeOK)
}

func caseLeaseContention(h *harness) {
	first := h.open(0, browserport.FixtureOpen)
	// Same profile, same trusted caller: profile_busy with a bounded hint.
	second := h.execute(h.request(0, browserport.CommandOpen, browserport.Args{URL: h.url(browserport.FixtureOpen)}))
	h.requireOutcome(second, browserport.OutcomeFailed)
	h.requireCode(second, browserport.CodeProfileBusy)
	if second.Error == nil || second.Error.RetryAfterMs <= 0 || second.Error.RetryAfterMs > 30000 {
		h.t.Fatalf("profile_busy retryAfterMs = %+v, want a bounded positive hint", second.Error)
	}
	if second.LeaseID != "" {
		h.t.Fatalf("the busy open returned a lease: %s", second.LeaseID)
	}
	// The first lease is unaffected and the profile never opened twice.
	state := h.execute(h.withLease(h.request(0, browserport.CommandGetState, browserport.Args{}), first))
	h.requireOutcome(state, browserport.OutcomeOK)
	if state.State.Lease.LeaseID != first.LeaseID {
		h.t.Fatalf("busy contention changed the active lease")
	}
	// PluginID is caller metadata, not a second profile namespace: another
	// plugin is still profile_busy, and it cannot use the first plugin's lease.
	otherPlugin := h.request(0, browserport.CommandOpen, browserport.Args{URL: h.url(browserport.FixtureOpen)})
	otherPlugin.Invocation.PluginID = "plugin-other"
	pluginBusy := h.execute(otherPlugin)
	h.requireOutcome(pluginBusy, browserport.OutcomeFailed)
	h.requireCode(pluginBusy, browserport.CodeProfileBusy)
	foreignPlugin := h.withLease(h.request(0, browserport.CommandGetState, browserport.Args{}), first)
	foreignPlugin.Invocation.PluginID = "plugin-other"
	h.requireCode(h.execute(foreignPlugin), browserport.CodePolicyDenied)
	// A different session presenting the same lease is a policy denial too.
	foreignSession := h.withLease(h.request(0, browserport.CommandGetState, browserport.Args{}), first)
	foreignSession.Invocation.SessionID = "session-other"
	h.requireCode(h.execute(foreignSession), browserport.CodePolicyDenied)
	// After release the profile is free again.
	h.closeLease(h.withLease(h.request(0, browserport.CommandClose, browserport.Args{}), first))
	again := h.execute(h.request(0, browserport.CommandOpen, browserport.Args{URL: h.url(browserport.FixtureOpen)}))
	h.requireOutcome(again, browserport.OutcomeOK)
	h.closeLease(h.withLease(h.request(0, browserport.CommandClose, browserport.Args{}), again))
}

func caseLeaseTTLAndRelease(h *harness) {
	if h.fixture.TTL <= 0 || h.fixture.AdvanceClock == nil {
		h.t.Fatalf("fixture does not expose a lease TTL and clock")
	}
	opened := h.open(0, browserport.FixtureOpen)
	// Past the idle TTL every command on the lease is lease_lost.
	h.fixture.AdvanceClock(h.fixture.TTL + time.Second)
	state := h.execute(h.withLease(h.request(0, browserport.CommandGetState, browserport.Args{}), opened))
	h.requireOutcome(state, browserport.OutcomeFailed)
	h.requireCode(state, browserport.CodeLeaseLost)
	if state.Evidence.URL != "" {
		h.t.Fatalf("a lease_lost result fabricated page evidence: %+v", state.Evidence)
	}
	if _, err := h.fixture.ResolveRef(opened.Evidence.HTMLRef); err == nil {
		h.t.Fatalf("an evidence ref survived its lease expiry")
	}
	// The expired lease frees the profile.
	reopened := h.execute(h.request(0, browserport.CommandOpen, browserport.Args{URL: h.url(browserport.FixtureOpen)}))
	h.requireOutcome(reopened, browserport.OutcomeOK)

	// Release is idempotent and never fails.
	closeRequest := h.withLease(h.request(0, browserport.CommandClose, browserport.Args{}), reopened)
	first := h.execute(closeRequest)
	h.requireOutcome(first, browserport.OutcomeOK)
	if first.Lease == nil || first.Lease.State != browserport.LeaseReleased {
		h.t.Fatalf("close did not report a released lease: %+v", first.Lease)
	}
	second := h.execute(closeRequest)
	h.requireOutcome(second, browserport.OutcomeOK)
	if second.Lease == nil || second.Lease.State != browserport.LeaseReleased {
		h.t.Fatalf("second close changed the recorded state: %+v", second.Lease)
	}
	// The release control operation has the same idempotent semantics as close.
	releaseTarget := h.open(0, browserport.FixtureOpen)
	releaseRequest := h.withLease(h.request(0, browserport.CommandRelease, browserport.Args{}), releaseTarget)
	released := h.execute(releaseRequest)
	h.requireOutcome(released, browserport.OutcomeOK)
	if released.Lease == nil || released.Lease.State != browserport.LeaseReleased {
		h.t.Fatalf("release did not report a released lease: %+v", released.Lease)
	}
	releasedAgain := h.execute(releaseRequest)
	h.requireOutcome(releasedAgain, browserport.OutcomeOK)
	if releasedAgain.Lease == nil || releasedAgain.Lease.State != browserport.LeaseReleased {
		h.t.Fatalf("second release changed the recorded state: %+v", releasedAgain.Lease)
	}

	// Heartbeat renews a live lease; a lost one is refused.
	fresh := h.open(0, browserport.FixtureOpen)
	info, typed := h.port.Heartbeat(context.Background(), h.principal(0),
		h.fixture.Bindings[0].AccountRef, h.fixture.Bindings[0].ProfileRef, fresh.LeaseID)
	if typed != nil || info.State != browserport.LeaseActive {
		h.t.Fatalf("heartbeat = %+v / %+v, want an active lease", info, typed)
	}
	h.fixture.AdvanceClock(h.fixture.TTL * 2)
	_, typed = h.port.Heartbeat(context.Background(), h.principal(0),
		h.fixture.Bindings[0].AccountRef, h.fixture.Bindings[0].ProfileRef, fresh.LeaseID)
	if typed == nil || typed.Code != browserport.CodeLeaseLost {
		h.t.Fatalf("heartbeat of an expired lease = %+v, want lease_lost", typed)
	}
}

func caseLeaseRestart(h *harness) {
	if h.fixture.Restart == nil {
		h.t.Fatalf("fixture does not expose a restart control")
	}
	opened := h.open(0, browserport.FixtureOpen)
	h.fixture.Restart()
	state := h.execute(h.withLease(h.request(0, browserport.CommandGetState, browserport.Args{}), opened))
	h.requireOutcome(state, browserport.OutcomeFailed)
	h.requireCode(state, browserport.CodeLeaseLost)
	// A restart never replays the in-flight page action: opening again is a new
	// lease, not the old one resumed.
	reopened := h.execute(h.request(0, browserport.CommandOpen, browserport.Args{URL: h.url(browserport.FixtureOpen)}))
	h.requireOutcome(reopened, browserport.OutcomeOK)
	if reopened.LeaseID == opened.LeaseID {
		h.t.Fatalf("a restart returned the pre-restart lease id")
	}
}

func caseNeedsHumanResume(h *harness) {
	if h.fixture.TTL <= 0 || h.fixture.HumanTTL <= 0 || h.fixture.HumanTTL >= h.fixture.TTL {
		h.t.Fatalf("fixture human TTL %s must be positive and shorter than lease TTL %s", h.fixture.HumanTTL, h.fixture.TTL)
	}
	if h.fixture.AdvanceClock == nil {
		h.t.Fatalf("fixture does not expose a clock")
	}
	opened := h.execute(h.request(0, browserport.CommandOpen, browserport.Args{URL: h.url(browserport.FixtureHuman)}))
	h.requireOutcome(opened, browserport.OutcomeNeedsHuman)
	if opened.Human == nil {
		h.t.Fatalf("needs_human carries no human request")
	}
	if opened.Human.Reason != browserport.HumanLogin || !opened.Human.WindowVisible ||
		opened.Human.ExpiresAt.IsZero() || opened.Human.Instructions == "" {
		h.t.Fatalf("human request is incomplete: %+v", opened.Human)
	}
	if opened.LeaseID == "" {
		h.t.Fatalf("needs_human returned no lease id")
	}
	h.requireNoSecretRefs(opened, "hunter2", "session-abc123", "tok-live-abc123")

	// Resume before the human acts keeps reporting needs_human.
	resume := h.execute(h.withLease(h.request(0, browserport.CommandResume, browserport.Args{}), opened))
	h.requireOutcome(resume, browserport.OutcomeNeedsHuman)
	if resume.Human == nil || resume.Human.Reason != browserport.HumanLogin {
		h.t.Fatalf("pending resume lost the human reason: %+v", resume.Human)
	}

	// The human completes it; resume re-observes and continues.
	if err := h.fixture.AdvanceHuman(h.fixture.Bindings[0].ProfileRef); err != nil {
		h.t.Fatalf("resolve human: %v", err)
	}
	resume = h.execute(h.withLease(h.request(0, browserport.CommandResume, browserport.Args{}), opened))
	h.requireOutcome(resume, browserport.OutcomeOK)
	if resume.State == nil || resume.State.URL != h.url(browserport.FixtureOpen) {
		h.t.Fatalf("resume did not land on the post-login page: %+v", resume.State)
	}
	if resume.State.Human != nil {
		h.t.Fatalf("resume left a human challenge pending after success")
	}

	// The expired challenge is a timeout; a resolved-looking success is never
	// fabricated.
	// Past the first lease's idle TTL it is gone; a fresh open raises a fresh
	// challenge that outlives the new lease's remaining lifetime.
	h.fixture.AdvanceClock(h.fixture.TTL + time.Second)
	opened = h.execute(h.request(0, browserport.CommandOpen, browserport.Args{URL: h.url(browserport.FixtureHuman)}))
	h.requireOutcome(opened, browserport.OutcomeNeedsHuman)
	h.fixture.AdvanceClock(h.fixture.HumanTTL + time.Second)
	resume = h.execute(h.withLease(h.request(0, browserport.CommandResume, browserport.Args{}), opened))
	if resume.Outcome != browserport.OutcomeTimeout {
		h.t.Fatalf("resume past the human expiry = %s, want timeout", resume.Outcome)
	}
	if resume.Timeout == nil || resume.Timeout.Phase != browserport.TimeoutHuman {
		h.t.Fatalf("human timeout detail = %+v, want phase human", resume.Timeout)
	}
}

func caseTimeoutAndCancel(h *harness) {
	opened := h.open(0, browserport.FixtureTimeout)
	wait := h.execute(h.withLease(h.request(0, browserport.CommandWaitFor, browserport.Args{
		Text: "this text never appears",
	}), opened))
	h.requireOutcome(wait, browserport.OutcomeTimeout)
	if wait.Timeout == nil || wait.Timeout.Phase != browserport.TimeoutObserve || wait.Timeout.Attempted {
		h.t.Fatalf("waitFor timeout detail = %+v, want phase observe attempted=false", wait.Timeout)
	}
	h.requireCode(wait, browserport.CodeTimeout)
	if wait.Error == nil || wait.Error.Retryable {
		h.t.Fatalf("a timed-out side effect reported retryable: %+v", wait.Error)
	}

	// Cancellation is idempotent: two cancels of the same command agree.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cancelled := h.port.Execute(ctx, h.withLease(h.request(0, browserport.CommandScreenshot, browserport.Args{}), opened))
	h.requireOutcome(cancelled, browserport.OutcomeCancelled)
	h.requireCode(cancelled, browserport.CodeCancelled)
	again := h.port.Execute(ctx, h.withLease(h.request(0, browserport.CommandScreenshot, browserport.Args{}), opened))
	h.requireOutcome(again, browserport.OutcomeCancelled)
	if cancelled.Error.Code != again.Error.Code || cancelled.LeaseID != again.LeaseID {
		h.t.Fatalf("second cancellation changed the recorded outcome")
	}
	// The lease remains releasable after cancellation.
	h.closeLease(h.withLease(h.request(0, browserport.CommandClose, browserport.Args{}), opened))
}

func caseUnknownOutcome(h *harness) {
	opened := h.open(0, browserport.FixtureUnknown)
	click := h.execute(h.withLease(h.request(0, browserport.CommandClick, browserport.Args{Selector: browserport.SelectorPay}), opened))
	h.requireOutcome(click, browserport.OutcomeUnknownOutcome)
	h.requireCode(click, browserport.CodeUnknownOutcome)
	if !click.Attempted {
		h.t.Fatalf("unknown_outcome does not record the attempted dispatch: %+v", click)
	}
	if click.Error == nil || click.Error.Retryable {
		h.t.Fatalf("an unknown outcome reported retryable: %+v", click.Error)
	}
	// The caller must re-observe; the lease is still usable for a read.
	state := h.execute(h.withLease(h.request(0, browserport.CommandGetState, browserport.Args{}), opened))
	h.requireOutcome(state, browserport.OutcomeOK)
}

func caseEvidenceHashRedaction(h *harness) {
	opened := h.open(0, browserport.FixtureCredential)
	// The URL's credential query value is redacted.
	if strings.Contains(opened.Evidence.URL, "supers3cret") {
		h.t.Fatalf("evidence URL leaked a query credential: %s", opened.Evidence.URL)
	}
	// The page's cookie, bearer token and CSRF input value never appear.
	h.requireNoSecretRefs(opened, "session-abc123", "tok-live-abc123", "csrf-abc123", "dXNlcjpwYXNz", "key-4")
	if !strings.Contains(opened.Evidence.HTML, browserport.RedactedValue) {
		h.t.Fatalf("credential-shaped HTML was not redacted: %s", opened.Evidence.HTML)
	}
	// One profile holds one lease: release before opening the next page.
	h.closeLease(h.withLease(h.request(0, browserport.CommandClose, browserport.Args{}), opened))
	// Large content is bounded inline and addressed by a reference.
	large := h.open(0, browserport.FixtureLarge)
	if len(large.Evidence.HTML) > browserport.MaxEvidenceHTMLBytes {
		h.t.Fatalf("inline HTML = %d bytes, over the %d bound", len(large.Evidence.HTML), browserport.MaxEvidenceHTMLBytes)
	}
	if len(large.Evidence.Text) > browserport.MaxEvidenceTextBytes {
		h.t.Fatalf("inline text = %d bytes, over the %d bound", len(large.Evidence.Text), browserport.MaxEvidenceTextBytes)
	}
	if !large.Evidence.HTMLTruncated || !large.Evidence.TextTruncated {
		h.t.Fatalf("oversized evidence was not marked truncated: %+v", large.Evidence)
	}
	if large.Evidence.HTMLRef == "" || large.Evidence.HTMLSha256 == "" ||
		large.Evidence.TextRef == "" || large.Evidence.TextSha256 == "" {
		h.t.Fatalf("oversized evidence has no content-addressed reference: %+v", large.Evidence)
	}
	// The reference resolves to the full redacted value.
	data, err := h.fixture.ResolveRef(large.Evidence.HTMLRef)
	if err != nil {
		h.t.Fatalf("resolve HTML ref: %v", err)
	}
	if !strings.HasPrefix(string(data), large.Evidence.HTML) {
		h.t.Fatalf("HTML ref does not address the full capture")
	}
	if sum := browserport.SHA256Hex(data); sum != large.Evidence.HTMLSha256 {
		h.t.Fatalf("HTML digest = %s, referenced bytes hash %s", large.Evidence.HTMLSha256, sum)
	}
	// The hidden password input of the form page is redacted.
	h.closeLease(h.withLease(h.request(0, browserport.CommandClose, browserport.Args{}), large))
	form := h.open(0, browserport.FixtureForm)
	h.requireNoSecretRefs(form, "hunter2", "csrf-abc123")
	if strings.Contains(form.Evidence.HTML, `value="hunter2"`) {
		h.t.Fatalf("password input value survived redaction: %s", form.Evidence.HTML)
	}
}

func caseScreenshotDownload(h *harness) {
	opened := h.open(0, browserport.FixtureDownload)
	shot := h.execute(h.withLease(h.request(0, browserport.CommandScreenshot, browserport.Args{}), opened))
	h.requireOutcome(shot, browserport.OutcomeOK)
	if shot.Evidence.ScreenshotSha256 == "" || shot.Evidence.ScreenshotRef == "" {
		h.t.Fatalf("screenshot evidence has no hash/ref: %+v", shot.Evidence)
	}
	if !strings.HasPrefix(shot.Evidence.ScreenshotRef, browserport.RefPrefix) {
		h.t.Fatalf("screenshot ref = %q, want a content-addressed prefix", shot.Evidence.ScreenshotRef)
	}
	if shot.Evidence.ScreenshotWidth <= 0 || shot.Evidence.ScreenshotHeight <= 0 {
		h.t.Fatalf("screenshot evidence has no dimensions")
	}
	data, err := h.fixture.ResolveRef(shot.Evidence.ScreenshotRef)
	if err != nil {
		h.t.Fatalf("resolve screenshot ref: %v", err)
	}
	if sum := browserport.SHA256Hex(data); sum != shot.Evidence.ScreenshotSha256 {
		h.t.Fatalf("screenshot digest = %s, bytes hash %s", shot.Evidence.ScreenshotSha256, sum)
	}

	download := h.execute(h.withLease(h.request(0, browserport.CommandDownload, browserport.Args{Selector: browserport.SelectorExport}), opened))
	h.requireOutcome(download, browserport.OutcomeOK)
	if download.Evidence.DownloadSha256 == "" || download.Evidence.DownloadRef == "" ||
		download.Evidence.DownloadFilename == "" || download.Evidence.DownloadBytes <= 0 {
		h.t.Fatalf("download evidence is incomplete: %+v", download.Evidence)
	}
	data, err = h.fixture.ResolveRef(download.Evidence.DownloadRef)
	if err != nil {
		h.t.Fatalf("resolve download ref: %v", err)
	}
	if sum := browserport.SHA256Hex(data); sum != download.Evidence.DownloadSha256 {
		h.t.Fatalf("download digest = %s, bytes hash %s", download.Evidence.DownloadSha256, sum)
	}
}

func caseRedactionFailure(h *harness) {
	if h.fixture.ForceRedactionFailure == nil {
		h.t.Skip("adapter does not expose redaction fault injection")
	}
	h.fixture.ForceRedactionFailure(true)
	opened := h.execute(h.request(0, browserport.CommandOpen, browserport.Args{URL: h.url(browserport.FixtureOpen)}))
	// Open itself fails closed: it must not return the unredacted page.
	h.requireOutcome(opened, browserport.OutcomeFailed)
	if opened.Evidence.HTML != "" || opened.Evidence.Text != "" || opened.Evidence.URL != "" {
		h.t.Fatalf("a failed redaction still returned page content: %+v", opened.Evidence)
	}
	if opened.LeaseID == "" {
		h.t.Fatalf("a redaction-failed open did not report its lease for release")
	}
	read := h.execute(h.withLease(h.request(0, browserport.CommandRead, browserport.Args{}), opened))
	h.requireOutcome(read, browserport.OutcomeFailed)
	if read.Evidence.HTML != "" || read.Evidence.Text != "" {
		h.t.Fatalf("a failed redaction still returned page content: %+v", read.Evidence)
	}
	h.fixture.ForceRedactionFailure(false)
	h.closeLease(h.withLease(h.request(0, browserport.CommandClose, browserport.Args{}), opened))
}

func caseNoCredentials(h *harness) {
	opened := h.open(0, browserport.FixtureCredential)
	read := h.execute(h.withLease(h.request(0, browserport.CommandRead, browserport.Args{}), opened))
	h.requireNoSecretRefs(read, "session-abc123", "tok-live-abc123", "csrf-abc123", "supers3cret", "dXNlcjpwYXNz", "key-4")
	closeResult := h.execute(h.withLease(h.request(0, browserport.CommandClose, browserport.Args{}), opened))
	h.requireNoSecretRefs(closeResult, "session-abc123", "tok-live-abc123", "csrf-abc123", "supers3cret", "dXNlcjpwYXNz", "key-4")
	// A credential header line is present only in its redacted form; the raw
	// values are already covered by requireNoSecret above.
	text := resultText(read)
	if !strings.Contains(text, "Authorization: "+browserport.RedactedValue) {
		h.t.Fatalf("the credential header was not redacted in place: %s", text)
	}
	if strings.Contains(text, "sessionid=session-abc123") {
		h.t.Fatalf("a cookie value survived: %s", text)
	}
}

func caseLensFlow(h *harness) {
	// The Lens flow: resolve an opaque SourceAccount ref from the trusted
	// principal, open the login page, ask a human, resume, read, snapshot,
	// click, and download. No Omni command name, profile id or error string
	// appears anywhere.
	opened := h.execute(h.request(0, browserport.CommandOpen, browserport.Args{URL: h.url(browserport.FixtureHuman)}))
	h.requireOutcome(opened, browserport.OutcomeNeedsHuman)
	if err := h.fixture.AdvanceHuman(h.fixture.Bindings[0].ProfileRef); err != nil {
		h.t.Fatalf("resolve human: %v", err)
	}
	resume := h.execute(h.withLease(h.request(0, browserport.CommandResume, browserport.Args{}), opened))
	h.requireOutcome(resume, browserport.OutcomeOK)
	read := h.execute(h.withLease(h.request(0, browserport.CommandRead, browserport.Args{}), opened))
	h.requireOutcome(read, browserport.OutcomeOK)
	click := h.execute(h.withLease(h.request(0, browserport.CommandClick, browserport.Args{Selector: browserport.SelectorSubmit}), opened))
	h.requireOutcome(click, browserport.OutcomeOK)
	if click.URL != h.url(browserport.FixtureForm) {
		h.t.Fatalf("Lens flow click landed on %q, want the checkout page", click.URL)
	}
	submit := h.execute(h.withLease(h.request(0, browserport.CommandClick, browserport.Args{Selector: browserport.SelectorSubmit}), opened))
	h.requireOutcome(submit, browserport.OutcomeOK)
	if submit.URL != h.url(browserport.FixtureDownload) {
		h.t.Fatalf("Lens flow submit landed on %q, want the report page", submit.URL)
	}
	download := h.execute(h.withLease(h.request(0, browserport.CommandDownload, browserport.Args{Selector: browserport.SelectorExport}), opened))
	h.requireOutcome(download, browserport.OutcomeOK)
	if download.Evidence.DownloadRef == "" {
		h.t.Fatalf("Lens flow download produced no ref")
	}
	// The contract does not interpret the opaque refs and does not spell a
	// vendor name anywhere in a result.
	for _, forbidden := range []string{"omni", "Omni", "profile_id", "chrome", "BrowserCommand"} {
		if strings.Contains(resultText(download), forbidden) {
			h.t.Fatalf("Lens flow result exposes vendor vocabulary %q", forbidden)
		}
	}
	closeResult := h.execute(h.withLease(h.request(0, browserport.CommandClose, browserport.Args{}), opened))
	h.requireOutcome(closeResult, browserport.OutcomeOK)
}

// --- helpers ---

// resultText renders every string member of a result for secret scanning. It
// is deliberately broad: a secret anywhere in the result is a failure.
func resultText(result browserport.Result) string {
	var builder strings.Builder
	builder.WriteString(string(result.Outcome) + "|")
	writeErr := func(e *browserport.Error) {
		if e != nil {
			builder.WriteString(string(e.Code) + "|" + e.Message + "|")
		}
	}
	writeErr(result.Error)
	builder.WriteString(result.LeaseID + "|" + result.PageID + "|" + result.URL + "|" + result.Title + "|")
	ev := result.Evidence
	builder.WriteString(ev.URL + "|" + ev.Title + "|" + ev.HTML + "|" + ev.Text + "|" + ev.Snapshot + "|")
	builder.WriteString(ev.HTMLSha256 + "|" + ev.HTMLRef + "|" + ev.TextSha256 + "|" + ev.TextRef + "|")
	builder.WriteString(ev.ScreenshotSha256 + "|" + ev.ScreenshotRef + "|" +
		ev.DownloadSha256 + "|" + ev.DownloadRef + "|" + ev.DownloadFilename + "|")
	if result.Human != nil {
		builder.WriteString(string(result.Human.Reason) + "|" + result.Human.Instructions + "|")
	}
	if result.Lease != nil {
		builder.WriteString(result.Lease.LeaseID + "|" + string(result.Lease.AccountRef) + "|" +
			string(result.Lease.ProfileRef) + "|" + string(result.Lease.State) + "|")
	}
	if result.State != nil {
		builder.WriteString(result.State.URL + "|" + result.State.Title + "|")
		builder.WriteString(result.State.Lease.LeaseID + "|" + string(result.State.Lease.AccountRef) + "|" +
			string(result.State.Lease.ProfileRef) + "|" + string(result.State.Lease.State) + "|")
		if result.State.Human != nil {
			builder.WriteString(string(result.State.Human.Reason) + "|" + result.State.Human.Instructions + "|")
		}
	}
	for _, ref := range result.SnapshotRefs {
		builder.WriteString(ref.Ref + "|" + ref.Selector + "|" + ref.Label + "|")
	}
	return builder.String()
}
