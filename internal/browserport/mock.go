package browserport

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Fixture roles. An adapter's conformance fixture MUST publish a page per role
// under these names (see ConformanceFixture.Roles). The role page semantics are
// part of the conformance contract:
//
//	open       fillable "#search"/"#email"; "#submit" navigates to form;
//	           "#login-link" navigates to human
//	human      opening it raises a login challenge; after the human resolves it,
//	           resume lands on open
//	form       "#email" fillable; "#password" has a stored password value;
//	           "#csrf" is a hidden CSRF input; "#submit" navigates to download
//	download   "#export" triggers a file download
//	unknown    "#pay" is a side effect whose outcome cannot be proven
//	credential page text/HTML/URL carry cookie, bearer, token, CSRF shapes
//	large      HTML/text exceed the evidence bounds
//	timeout    no selector/text condition ever becomes true
const (
	FixtureOpen       = "open"
	FixtureHuman      = "human"
	FixtureForm       = "form"
	FixtureDownload   = "download"
	FixtureUnknown    = "unknown"
	FixtureCredential = "credential"
	FixtureLarge      = "large"
	FixtureTimeout    = "timeout"
)

// Fixture selectors shared by the conformance cases.
const (
	SelectorSearch   = "#search"
	SelectorEmail    = "#email"
	SelectorPassword = "#password"
	SelectorCSRF     = "#csrf"
	SelectorSubmit   = "#submit"
	SelectorLogin    = "#login-link"
	SelectorExport   = "#export"
	SelectorPay      = "#pay"
	SelectorNever    = "#never"
	SelectorContinue = "#continue"
)

// Clock is a deterministic virtual clock. The mock adapter and its lease
// registry read it instead of the wall clock, so lease TTL and human expiry are
// testable without sleeping.
type Clock struct {
	mu sync.Mutex
	at time.Time
}

// NewClock returns a clock pinned at (and stepping from) at.
func NewClock(at time.Time) *Clock { return &Clock{at: at.UTC()} }

// Now returns the current virtual time.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

// Advance moves the clock forward. A negative step is ignored.
func (c *Clock) Advance(d time.Duration) {
	if d < 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

// NewSequentialMinter returns deterministic lease ids ("lease-1", "lease-2", …).
// It keeps mock outputs reproducible across runs.
func NewSequentialMinter() LeaseMinter {
	var counter atomic.Int64
	return func() (string, error) {
		return "lease-" + strconv.FormatInt(counter.Add(1), 10), nil
	}
}

// MockPage is one deterministic scripted page.
type MockPage struct {
	// Role names the page for the conformance fixture.
	Role  string
	URL   string
	Title string
	// HTML may use {{field:#selector}} placeholders; the current input value is
	// substituted at render time and must be redacted from evidence.
	HTML string
	Text string
	// Snapshot overrides the derived accessibility summary.
	Snapshot string
	// Elements lists the selectors present on the page.
	Elements []string
	// Fields holds the initial input values by selector.
	Fields map[string]string
	// Clicks maps a selector to the URL it navigates to; a mapped click is a
	// side effect.
	Clicks map[string]string
	// PressEnter maps the Enter key to the URL it submits/navigates to.
	PressEnter string
	// Downloads maps a selector to the file a download command produces.
	Downloads map[string]MockDownload
	// Uploads lists the selectors that accept an upload.
	Uploads []string
	// Screenshot is the deterministic screenshot; nil derives one from the URL.
	Screenshot *MockScreenshot
	// Human is the challenge an open of this page raises.
	Human *MockHuman
	// Failures are scripted typed outcomes, matched in order.
	Failures []MockFailure
}

// MockHuman scripts a human-in-the-loop challenge.
type MockHuman struct {
	Reason        HumanReason
	Instructions  string
	WindowVisible bool
	// ExpiresIn is relative to the observation that raised the challenge.
	ExpiresIn time.Duration
	// AfterURL is where resume lands once the human completes the challenge.
	AfterURL string
}

// MockDownload is a scripted download payload.
type MockDownload struct {
	Data     []byte
	Filename string
}

// MockScreenshot is a scripted screenshot payload.
type MockScreenshot struct {
	Data   []byte
	Width  int
	Height int
}

// MockFailure scripts one typed outcome for a command (and optionally one
// selector) on a page.
type MockFailure struct {
	Command   Command
	Selector  string
	Outcome   Outcome
	Code      ErrorCode
	Phase     TimeoutPhase
	Attempted bool
	Message   string
}

// MockConfig configures the mock adapter. Zero values select deterministic
// defaults.
type MockConfig struct {
	Clock       *Clock
	TTL         time.Duration
	MaxLifetime time.Duration
	Bindings    []Binding
	Pages       []MockPage
	Redactor    Redactor
	BlobStore   BlobStore
	Mint        LeaseMinter
}

// DefaultMockTime is the fixed observation time the default script uses.
var DefaultMockTime = time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)

// DefaultMockConfig returns the conformance fixture: trusted
// tenant/account/profile bindings and the role pages every conformance case
// needs.
func DefaultMockConfig() MockConfig {
	return MockConfig{
		Clock: NewClock(DefaultMockTime),
		Bindings: []Binding{
			{TenantID: "tenant-a", AccountID: "account-1", AccountRef: "acct-alpha", ProfileRef: "profile-alpha"},
			{TenantID: "tenant-a", AccountID: "account-2", AccountRef: "acct-beta", ProfileRef: "profile-beta"},
			{TenantID: "tenant-b", AccountID: "account-3", AccountRef: "acct-gamma", ProfileRef: "profile-gamma"},
		},
		Pages: defaultMockPages(),
	}
}

func defaultMockPages() []MockPage {
	openURL := "https://mock.example/dashboard"
	humanURL := "https://mock.example/login"
	formURL := "https://mock.example/form"
	downloadURL := "https://mock.example/report"
	unknownURL := "https://mock.example/pay"
	credentialURL := "https://mock.example/callback?token=supers3cret&next=%2Fhome"
	largeURL := "https://mock.example/large"
	timeoutURL := "https://mock.example/slow"
	return []MockPage{
		{
			Role:  FixtureOpen,
			URL:   openURL,
			Title: "Mock Dashboard",
			HTML: `<html><head><title>Mock Dashboard</title></head><body>` +
				`<h1>Dashboard</h1><form action="/form">` +
				`<input id="search" name="q" placeholder="Search" value="{{field:#search}}">` +
				`<input id="email" name="email" placeholder="Email" value="{{field:#email}}">` +
				`<button id="submit">Go</button></form>` +
				`<a id="login-link" href="/login">Sign in</a></body></html>`,
			Text:     "Dashboard Go Sign in",
			Elements: []string{SelectorSearch, SelectorEmail, SelectorSubmit, SelectorLogin},
			Clicks: map[string]string{
				SelectorSubmit: formURL,
				SelectorLogin:  humanURL,
			},
		},
		{
			Role:  FixtureHuman,
			URL:   humanURL,
			Title: "Sign in",
			HTML: `<html><head><title>Sign in</title></head><body>` +
				`<h2>Sign in to continue</h2><form>` +
				`<input id="username" name="username" placeholder="Username">` +
				`<input id="password" type="password" name="password" placeholder="Password">` +
				`<button id="continue">Continue</button></form></body></html>`,
			Text:     "Sign in to continue",
			Elements: []string{"#username", SelectorPassword, SelectorContinue},
			Human: &MockHuman{
				Reason:        HumanLogin,
				Instructions:  "Sign in in the visible browser window.",
				WindowVisible: true,
				ExpiresIn:     2 * time.Minute,
				AfterURL:      openURL,
			},
		},
		{
			Role:  FixtureForm,
			URL:   formURL,
			Title: "Checkout",
			HTML: `<html><head><title>Checkout</title></head><body>` +
				`<form><input id="email" name="email" value="{{field:#email}}">` +
				`<input id="password" type="password" name="password" value="hunter2">` +
				`<input id="csrf" type="hidden" name="csrf_token" value="csrf-abc123">` +
				`<button id="submit">Sign in</button></form></body></html>`,
			Text:     "Checkout Sign in",
			Elements: []string{SelectorEmail, SelectorPassword, SelectorCSRF, SelectorSubmit},
			Clicks:   map[string]string{SelectorSubmit: downloadURL},
		},
		{
			Role:  FixtureDownload,
			URL:   downloadURL,
			Title: "Report ready",
			HTML: `<html><head><title>Report ready</title></head><body>` +
				`<p>Your report is ready.</p><button id="export">Export</button></body></html>`,
			Text:     "Your report is ready. Export",
			Elements: []string{SelectorExport},
			Uploads:  []string{SelectorExport},
			Downloads: map[string]MockDownload{
				SelectorExport: {Data: []byte("id,amount\n1,100\n2,200\n"), Filename: "report.csv"},
			},
		},
		{
			Role:  FixtureUnknown,
			URL:   unknownURL,
			Title: "Confirm payment",
			HTML: `<html><head><title>Confirm payment</title></head><body>` +
				`<button id="pay">Pay</button></body></html>`,
			Text:     "Confirm payment Pay",
			Elements: []string{SelectorPay},
			Failures: []MockFailure{
				{
					Command: CommandClick, Selector: SelectorPay, Outcome: OutcomeUnknownOutcome,
					Code: CodeUnknownOutcome, Phase: TimeoutDispatch, Attempted: true,
					Message: "the submit was dispatched but the response was lost",
				},
			},
		},
		{
			Role:  FixtureCredential,
			URL:   credentialURL,
			Title: "Callback",
			HTML: `<html><head><title>Callback</title></head><body>` +
				`<p>Callback complete</p>` +
				`<p>Authorization: Basic dXNlcjpwYXNz</p>` +
				`<p>X-Api-Key: key-4</p>` +
				`<p>Cookie: sessionid=session-abc123</p>` +
				`<input type="hidden" name="csrf_token" value="csrf-abc123">` +
				`<a id="home" href="/home">Home</a></body></html>`,
			Text:     "Callback complete\nCookie: sessionid=session-abc123\nAuthorization: Bearer tok-live-abc123",
			Elements: []string{"#home", "input[name=csrf_token]"},
		},
		{
			Role:     FixtureLarge,
			URL:      largeURL,
			Title:    "Large page",
			HTML:     "<html><head><title>Large page</title></head><body>" + strings.Repeat("<p>lorem ipsum dolor sit amet</p>", 12000) + "</body></html>",
			Text:     strings.Repeat("lorem ipsum dolor sit amet ", 7000),
			Elements: []string{"#top"},
		},
		{
			Role:     FixtureTimeout,
			URL:      timeoutURL,
			Title:    "Slow page",
			HTML:     `<html><head><title>Slow page</title></head><body><div id="spinner">Loading…</div></body></html>`,
			Text:     "Loading…",
			Elements: []string{"#spinner"},
		},
	}
}

// Mock is the in-process conformance adapter: deterministic scripted pages,
// human states and typed failures. It implements every command and never
// sleeps, starts a browser binary or touches the network.
type Mock struct {
	mu       sync.Mutex
	clock    *Clock
	ttl      time.Duration
	redactor Redactor
	blobs    BlobStore
	bindings []Binding
	pages    map[string]*MockPage
	roles    map[string]string
	leases   *LeaseRegistry
	sessions map[string]*mockSession
	// brokenRedactor, when true, makes every evidence capture fail closed (the
	// conformance fault injection for redaction).
	brokenRedactor bool
	// pendingLeaseEvents collects expiry/lost transitions for the host wire to
	// audit. It is appended under the mock lock and drained after Execute, so
	// the audit ledger is never written while the adapter holds its lock.
	pendingLeaseEvents []LeaseEvent
}

// mockSession is one lease's browser context.
type mockSession struct {
	leaseID  string
	profile  ProfileRef
	page     *MockPage
	url      string
	title    string
	pageSeq  int
	fields   map[string]string
	scrollX  int
	scrollY  int
	uploads  []string
	secrets  []string
	refs     map[string]bool
	human    *humanState
	snapshot []SnapshotRef
}

// humanState is a pending challenge on one lease.
type humanState struct {
	request  HumanRequest
	resolved bool
}

// NewMock builds the mock adapter. It panics on a config that cannot be served
// (a duplicate URL/role or a binding with an empty field): a fixture mistake
// must be loud, not a policy bypass.
func NewMock(cfg MockConfig) *Mock {
	defaults := DefaultMockConfig()
	if cfg.Clock == nil {
		cfg.Clock = defaults.Clock
	}
	if len(cfg.Bindings) == 0 {
		cfg.Bindings = defaults.Bindings
	}
	if len(cfg.Pages) == 0 {
		cfg.Pages = defaults.Pages
	}
	if cfg.BlobStore == nil {
		cfg.BlobStore = NewMemoryBlobs()
	}
	if cfg.Mint == nil {
		cfg.Mint = NewSequentialMinter()
	}
	if cfg.Redactor == nil {
		cfg.Redactor = DefaultRedaction
	}
	if cfg.TTL <= 0 {
		cfg.TTL = DefaultLeaseTTL
	}
	if cfg.MaxLifetime <= 0 {
		cfg.MaxLifetime = DefaultLeaseMaxLifetime
	}
	pages := append([]MockPage(nil), cfg.Pages...)
	m := &Mock{
		clock:    cfg.Clock,
		ttl:      cfg.TTL,
		redactor: cfg.Redactor,
		blobs:    cfg.BlobStore,
		bindings: append([]Binding(nil), cfg.Bindings...),
		pages:    make(map[string]*MockPage, len(pages)),
		roles:    make(map[string]string, len(pages)),
		sessions: make(map[string]*mockSession),
	}
	m.leases = NewLeaseRegistry(cfg.Clock.Now, cfg.Mint, cfg.TTL, cfg.MaxLifetime)
	m.leases.SetEventSink(m.collectLeaseEvent)
	for index := range pages {
		page := &pages[index]
		if page.URL == "" {
			panic("browserport: mock page with an empty URL")
		}
		if _, dup := m.pages[page.URL]; dup {
			panic("browserport: duplicate mock page URL " + page.URL)
		}
		if page.Role != "" {
			if _, dup := m.roles[page.Role]; dup {
				panic("browserport: duplicate mock page role " + page.Role)
			}
			m.roles[page.Role] = page.URL
		}
		m.pages[page.URL] = page
	}
	seenProfiles := make(map[struct {
		tenant     string
		accountRef AccountRef
		profileRef ProfileRef
	}]bool, len(m.bindings))
	for _, binding := range m.bindings {
		if binding.TenantID == "" || binding.AccountID == "" ||
			binding.AccountRef == "" || binding.ProfileRef == "" {
			panic("browserport: mock binding has an empty field")
		}
		key := struct {
			tenant     string
			accountRef AccountRef
			profileRef ProfileRef
		}{binding.TenantID, binding.AccountRef, binding.ProfileRef}
		if seenProfiles[key] {
			panic("browserport: duplicate mock profile binding")
		}
		seenProfiles[key] = true
	}
	return m
}

// TTL returns the configured lease idle lifetime. The conformance fixture
// publishes the same value through ConformanceFixture.TTL.
func (m *Mock) TTL() time.Duration { return m.ttl }

// Fixture implements ConformanceAdapter.
func (m *Mock) Fixture() ConformanceFixture {
	roles := make(map[string]string, len(m.roles))
	for role, pageURL := range m.roles {
		roles[role] = pageURL
	}
	var humanTTL time.Duration
	for _, page := range m.pages {
		if page.Human != nil && page.Human.ExpiresIn > 0 {
			humanTTL = page.Human.ExpiresIn
			break
		}
	}
	return ConformanceFixture{
		Bindings:     append([]Binding(nil), m.bindings...),
		Roles:        roles,
		TTL:          m.ttl,
		HumanTTL:     humanTTL,
		AdvanceHuman: m.AdvanceHuman,
		AdvanceClock: m.clock.Advance,
		Restart:      m.Restart,
		ResolveRef:   m.resolveRef,
		ForceRedactionFailure: func(fail bool) {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.brokenRedactor = fail
		},
	}
}

// resolveRef returns evidence bytes only while the producing lease is active.
// The mock's in-memory store is dev-only; the lease check is what makes the
// conformance contract's not_found-after-release behavior observable.
func (m *Mock) resolveRef(ref string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	active := false
	for leaseID, session := range m.sessions {
		if session.refs[ref] && m.leases.Live(leaseID) {
			active = true
			break
		}
	}
	if !active {
		return nil, fmt.Errorf("browserport: evidence ref %q is not active", ref)
	}
	// Keep the mock lock through the read so a concurrent release cannot pass
	// the liveness check and still return bytes.
	return m.blobs.Get(ref)
}

// AdvanceHuman simulates the human completing the challenge for a profile. It
// is a test control, not a port operation: the real-world equivalent is a human
// typing into the visible window.
func (m *Mock) AdvanceHuman(profileRef ProfileRef) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, session := range m.sessions {
		if session.human == nil || session.human.resolved || session.profile != profileRef {
			continue
		}
		session.human.resolved = true
		return nil
	}
	return fmt.Errorf("browserport: no pending human challenge for profile %q", profileRef)
}

// Restart drops every lease and context, as an adapter process restart does.
func (m *Mock) Restart() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.leases.Restart()
	m.sessions = make(map[string]*mockSession)
}

// SetLeaseEventSink installs a synchronous lease-transition observer on the
// mock's registry. The wire uses PeekLeaseEvents/AckLeaseEvents instead; the
// sink seam exists for callers that drive the registry-owning adapter directly.
func (m *Mock) SetLeaseEventSink(sink LeaseEventSink) {
	m.leases.SetEventSink(sink)
}

// collectLeaseEvent is invoked by the registry while the mock lock is held by
// Execute, Heartbeat, Restart or resolveRef; appending is the only work here.
func (m *Mock) collectLeaseEvent(event LeaseEvent) {
	m.pendingLeaseEvents = append(m.pendingLeaseEvents, event)
}

// PeekLeaseEvents returns the queued expiry/lost transitions without removing
// them. It first sweeps the registry clock, so a natural expiry becomes
// observable even when no command calls Lookup/Touch.
func (m *Mock) PeekLeaseEvents() []LeaseEvent {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pendingLeaseEvents = append(m.pendingLeaseEvents, m.leases.Sweep(m.clock.Now())...)
	events := make([]LeaseEvent, len(m.pendingLeaseEvents))
	copy(events, m.pendingLeaseEvents)
	return events
}

// AckLeaseEvents removes the first count events after their audit rows were
// written. A failure keeps the failed event and every later event queued.
func (m *Mock) AckLeaseEvents(count int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if count <= 0 {
		return
	}
	if count >= len(m.pendingLeaseEvents) {
		m.pendingLeaseEvents = nil
		return
	}
	m.pendingLeaseEvents = append([]LeaseEvent(nil), m.pendingLeaseEvents[count:]...)
}

var _ LeaseEventDrainer = (*Mock)(nil)

// Execute implements Port.
func (m *Mock) Execute(ctx context.Context, request Request) Result {
	m.mu.Lock()
	defer m.mu.Unlock()
	if typed := request.Invocation.Validate(); typed != nil {
		return refused(typed)
	}
	if typed := request.AccountRef.Validate(); typed != nil {
		return refused(typed)
	}
	if typed := request.ProfileRef.Validate(); typed != nil {
		return refused(typed)
	}
	if !request.Command.Valid() {
		return refused(&Error{Code: CodeUnsupported, Message: "the command is outside the closed set"})
	}
	if request.Command == CommandOpen {
		return m.open(ctx, request)
	}
	if typed := m.bind(request); typed != nil {
		return refused(typed)
	}
	// release/close are control operations: they must work for a lease that is
	// already released (idempotence), so they run before the live-lease lookup.
	if request.Command == CommandRelease || request.Command == CommandClose {
		return m.release(request)
	}
	info, typed := m.leases.Lookup(request.Invocation, request.AccountRef, request.ProfileRef, request.LeaseID)
	if typed != nil {
		if typed.Code == CodeLeaseLost {
			// An expired/lost lease's context and evidence refs are gone.
			delete(m.sessions, request.LeaseID)
		}
		return refused(typed)
	}
	session, ok := m.sessions[info.LeaseID]
	if !ok {
		return refused(&Error{Code: CodeLeaseLost, Message: "the lease context is not active"})
	}
	if ctx.Err() != nil {
		return m.cancelled(request, session)
	}
	result := m.dispatch(request, session, info)
	// A successful page command is activity: renew the idle lease. Renewal
	// never extends the absolute lifetime and a lease that only survives on
	// heartbeats would be denied here as lease_lost.
	if result.Outcome == OutcomeOK || result.Outcome == OutcomeNeedsHuman {
		if _, typed := m.leases.Touch(request.Invocation, request.AccountRef, request.ProfileRef, request.LeaseID); typed != nil {
			return refused(typed)
		}
	}
	return result
}

// dispatch runs the page/control command for an already-validated lease.
func (m *Mock) dispatch(request Request, session *mockSession, info LeaseInfo) Result {
	switch request.Command {
	case CommandGetState:
		return m.getState(request, session, info)
	case CommandRead:
		return m.read(request, session)
	case CommandSnapshot:
		return m.snapshot(request, session)
	case CommandClick:
		return m.click(request, session)
	case CommandFill:
		return m.fill(request, session)
	case CommandPress:
		return m.press(request, session)
	case CommandScroll:
		return m.scroll(request, session)
	case CommandWaitFor:
		return m.waitFor(request, session)
	case CommandUpload:
		return m.upload(request, session)
	case CommandDownload:
		return m.download(request, session)
	case CommandScreenshot:
		return m.screenshot(request, session)
	case CommandResume:
		return m.resume(request, session)
	default:
		return refused(&Error{Code: CodeUnsupported, Message: "the command is outside the closed set"})
	}
}

// Heartbeat implements Port by renewing a lease without a page command.
func (m *Mock) Heartbeat(_ context.Context, invocation Invocation, accountRef AccountRef, profileRef ProfileRef, leaseID string) (LeaseInfo, *Error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := invocation.Validate(); err != nil {
		return LeaseInfo{}, err
	}
	if err := accountRef.Validate(); err != nil {
		return LeaseInfo{}, err
	}
	if err := profileRef.Validate(); err != nil {
		return LeaseInfo{}, err
	}
	request := Request{Invocation: invocation, AccountRef: accountRef, ProfileRef: profileRef, LeaseID: leaseID}
	if typed := m.bind(request); typed != nil {
		return LeaseInfo{}, typed
	}
	return m.leases.Touch(invocation, accountRef, profileRef, leaseID)
}

// bind checks the request's refs against the adapter's own binding table:
// a profile bound to another tenant/account is a policy denial, never a new
// context. It runs before any lease lookup so a foreign ref cannot probe leases.
func (m *Mock) bind(request Request) *Error {
	for _, binding := range m.bindings {
		if binding.matches(request.Invocation.TenantID, request.Invocation.AccountID,
			request.AccountRef, request.ProfileRef) {
			return nil
		}
	}
	return &Error{
		Code:    CodePolicyDenied,
		Message: "the profile binding does not match the trusted tenant/account",
	}
}

func (m *Mock) open(ctx context.Context, request Request) Result {
	if ctx.Err() != nil {
		return Result{Outcome: OutcomeCancelled, Error: &Error{Code: CodeCancelled, Message: "the open was cancelled"}}
	}
	args := request.Args
	if !args.AuthMethod.Valid() {
		return refused(&Error{Code: CodeInvalidRequest, Message: "the authentication method is not in the closed set"})
	}
	switch args.AuthMethod {
	case AuthCACertificate, AuthUSBKey:
		return refused(&Error{Code: CodeUnsupported, Message: "CA certificate and USB key authentication are unsupported"})
	}
	if typed := m.bind(request); typed != nil {
		return refused(typed)
	}
	if args.URL == "" {
		return refused(&Error{Code: CodeInvalidRequest, Message: "open requires a URL"})
	}
	parsed, err := url.Parse(args.URL)
	if err != nil || !parsed.IsAbs() || parsed.Host == "" ||
		(parsed.Scheme != "http" && parsed.Scheme != "https") {
		return refused(&Error{Code: CodeInvalidRequest, Message: "open requires an absolute http(s) URL"})
	}
	page, ok := m.pages[parsed.String()]
	if !ok {
		return refused(&Error{Code: CodeNotFound, Message: "the mock has no scripted page for the URL"})
	}
	lease, typed := m.leases.Acquire(request.Invocation, request.AccountRef, request.ProfileRef)
	if typed != nil {
		return refused(typed)
	}
	session := &mockSession{
		leaseID: lease.ID(),
		profile: request.ProfileRef,
		page:    page,
		url:     page.URL,
		title:   page.Title,
		pageSeq: 1,
		fields:  cloneFields(page.Fields),
	}
	m.sessions[lease.ID()] = session
	if page.Human != nil {
		session.human = &humanState{request: humanRequest(page.Human, m.clock.Now())}
	}
	if session.human != nil {
		evidence, evidenceErr := m.renderEvidence(session)
		if evidenceErr != nil {
			return m.redactionFailure(session)
		}
		return needsHuman(session, evidence)
	}
	evidence, evidenceErr := m.renderEvidence(session)
	if evidenceErr != nil {
		return m.redactionFailure(session)
	}
	return Result{
		Outcome:  OutcomeOK,
		Evidence: evidence,
		LeaseID:  session.leaseID,
		PageID:   pageID(session),
		URL:      evidence.URL,
		Title:    evidence.Title,
		Lease:    leaseInfoPtr(lease.info()),
		State: &PageState{
			URL: evidence.URL, Title: evidence.Title, PageID: pageID(session),
			Lease: lease.info(),
		},
	}
}

func (m *Mock) getState(_ Request, session *mockSession, info LeaseInfo) Result {
	evidence, typed := m.renderEvidence(session)
	if typed != nil {
		return m.redactionFailure(session)
	}
	state := &PageState{
		URL: evidence.URL, Title: evidence.Title, PageID: pageID(session),
		Lease: info, Human: humanRequestOrNil(session),
	}
	return Result{
		Outcome:  OutcomeOK,
		Evidence: evidence,
		LeaseID:  session.leaseID,
		PageID:   pageID(session),
		URL:      evidence.URL,
		Title:    evidence.Title,
		State:    state,
	}
}

func (m *Mock) read(request Request, session *mockSession) Result {
	if !request.Args.Format.Valid() {
		return refused(&Error{Code: CodeInvalidRequest, Message: "the read format is not in the closed set"})
	}
	if request.Args.Selector != "" && !containsElement(session.page, request.Args.Selector) {
		return refused(&Error{Code: CodeNotFound, Message: "the selector is not on the page"})
	}
	if failure := m.scriptedFailure(request, session, request.Args.Selector); failure != nil {
		return m.failureResult(request, session, failure)
	}
	evidence, typed := m.renderEvidence(session)
	if typed != nil {
		return m.redactionFailure(session)
	}
	return successResult(session, evidence)
}

func (m *Mock) snapshot(request Request, session *mockSession) Result {
	if failure := m.scriptedFailure(request, session, ""); failure != nil {
		return m.failureResult(request, session, failure)
	}
	evidence, typed := m.renderEvidence(session)
	if typed != nil {
		return m.redactionFailure(session)
	}
	snapshot := session.page.Snapshot
	if snapshot == "" {
		snapshot = buildSnapshotText(session.page)
	}
	refs := buildSnapshotRefs(session.page)
	session.snapshot = refs
	evidence, err := m.evidenceBuilder().AddSnapshot(evidence, snapshot, session.secrets)
	if err != nil {
		return m.redactionFailure(session)
	}
	m.registerRefs(session, evidence.SnapshotRef)
	return Result{
		Outcome:      OutcomeOK,
		Evidence:     evidence,
		LeaseID:      session.leaseID,
		PageID:       pageID(session),
		URL:          evidence.URL,
		Title:        evidence.Title,
		SnapshotRefs: refs,
	}
}

func (m *Mock) click(request Request, session *mockSession) Result {
	selector := m.resolveSelector(request, session)
	if selector == "" {
		return refused(&Error{Code: CodeInvalidRequest, Message: "click requires a selector or snapshot ref"})
	}
	if !containsElement(session.page, selector) {
		return refused(&Error{Code: CodeNotFound, Message: "the selector is not on the page"})
	}
	if failure := m.scriptedFailure(request, session, selector); failure != nil {
		return m.failureResult(request, session, failure)
	}
	if session.human != nil && !session.human.resolved {
		evidence, typed := m.renderEvidence(session)
		if typed != nil {
			return m.redactionFailure(session)
		}
		return needsHuman(session, evidence)
	}
	if target, ok := session.page.Clicks[selector]; ok {
		if m.navigate(session, target) {
			evidence, typed := m.renderEvidence(session)
			if typed != nil {
				return m.redactionFailure(session)
			}
			return Result{
				Outcome:  OutcomeOK,
				Evidence: evidence,
				LeaseID:  session.leaseID,
				PageID:   pageID(session),
				URL:      evidence.URL,
				Title:    evidence.Title,
			}
		}
		// The click dispatched but the navigation target is unknown: the side
		// effect cannot be proven, so the outcome is terminal for automation.
		return m.unknownOutcome(session, "the click was dispatched but the destination could not be observed")
	}
	evidence, typed := m.renderEvidence(session)
	if typed != nil {
		return m.redactionFailure(session)
	}
	return successResult(session, evidence)
}

func (m *Mock) fill(request Request, session *mockSession) Result {
	selector := request.Args.Selector
	if selector == "" {
		return refused(&Error{Code: CodeInvalidRequest, Message: "fill requires a selector"})
	}
	if request.Args.Value == "" {
		return refused(&Error{Code: CodeInvalidRequest, Message: "fill requires a value"})
	}
	if !containsElement(session.page, selector) {
		return refused(&Error{Code: CodeNotFound, Message: "the selector is not on the page"})
	}
	if failure := m.scriptedFailure(request, session, selector); failure != nil {
		return m.failureResult(request, session, failure)
	}
	if session.human != nil && !session.human.resolved {
		evidence, typed := m.renderEvidence(session)
		if typed != nil {
			return m.redactionFailure(session)
		}
		return needsHuman(session, evidence)
	}
	// The fill value is a secret: it is recorded for redaction and never
	// echoed. A value too short to redact fails closed.
	if len(request.Args.Value) < 4 {
		return refused(&Error{Code: CodeInvalidRequest, Message: "the fill value is too short to prove redaction"})
	}
	session.fields[selector] = request.Args.Value
	session.secrets = append(session.secrets, request.Args.Value)
	evidence, typed := m.renderEvidence(session)
	if typed != nil {
		return m.redactionFailure(session)
	}
	return successResult(session, evidence)
}

func (m *Mock) press(request Request, session *mockSession) Result {
	if request.Args.Key == "" {
		return refused(&Error{Code: CodeInvalidRequest, Message: "press requires a key"})
	}
	if request.Args.Selector != "" && !containsElement(session.page, request.Args.Selector) {
		return refused(&Error{Code: CodeNotFound, Message: "the selector is not on the page"})
	}
	if failure := m.scriptedFailure(request, session, request.Args.Selector); failure != nil {
		return m.failureResult(request, session, failure)
	}
	if session.human != nil && !session.human.resolved {
		evidence, typed := m.renderEvidence(session)
		if typed != nil {
			return m.redactionFailure(session)
		}
		return needsHuman(session, evidence)
	}
	if request.Args.Key == "Enter" && session.page.PressEnter != "" {
		if m.navigate(session, session.page.PressEnter) {
			evidence, typed := m.renderEvidence(session)
			if typed != nil {
				return m.redactionFailure(session)
			}
			return Result{
				Outcome:  OutcomeOK,
				Evidence: evidence,
				LeaseID:  session.leaseID,
				PageID:   pageID(session),
				URL:      evidence.URL,
				Title:    evidence.Title,
			}
		}
		return m.unknownOutcome(session, "the submit was dispatched but the destination could not be observed")
	}
	evidence, typed := m.renderEvidence(session)
	if typed != nil {
		return m.redactionFailure(session)
	}
	return successResult(session, evidence)
}

func (m *Mock) scroll(request Request, session *mockSession) Result {
	if request.Args.DX == 0 && request.Args.DY == 0 {
		return refused(&Error{Code: CodeInvalidRequest, Message: "scroll requires a non-zero dx/dy"})
	}
	if failure := m.scriptedFailure(request, session, ""); failure != nil {
		return m.failureResult(request, session, failure)
	}
	session.scrollX += request.Args.DX
	session.scrollY += request.Args.DY
	evidence, typed := m.renderEvidence(session)
	if typed != nil {
		return m.redactionFailure(session)
	}
	return successResult(session, evidence)
}

func (m *Mock) waitFor(request Request, session *mockSession) Result {
	condition := WaitCondition{
		Selector: request.Args.Selector, Text: request.Args.Text, URL: request.Args.URL,
	}
	if condition.Empty() {
		return refused(&Error{Code: CodeInvalidRequest, Message: "waitFor requires a selector, text or URL condition"})
	}
	if failure := m.scriptedFailure(request, session, ""); failure != nil {
		return m.failureResult(request, session, failure)
	}
	evidence, typed := m.renderEvidence(session)
	if typed != nil {
		return m.redactionFailure(session)
	}
	if m.conditionHolds(condition, session) {
		return Result{
			Outcome:  OutcomeOK,
			Evidence: evidence,
			LeaseID:  session.leaseID,
			PageID:   pageID(session),
			URL:      evidence.URL,
			Title:    evidence.Title,
		}
	}
	// The mock never sleeps: an unmet condition at the deadline is a typed
	// timeout with the waitFor phase and no attempted side effect.
	return timeoutResult(session, evidence, TimeoutObserve, false, "the condition was not satisfied within the deadline")
}

func (m *Mock) upload(request Request, session *mockSession) Result {
	if request.Args.FileRef == "" {
		return refused(&Error{Code: CodeInvalidRequest, Message: "upload requires a Keel file reference"})
	}
	if looksLikeHostPath(request.Args.FileRef) {
		return refused(&Error{Code: CodeInvalidRequest, Message: "upload accepts a Keel file reference, never a host path"})
	}
	selector := request.Args.Selector
	if selector == "" {
		return refused(&Error{Code: CodeInvalidRequest, Message: "upload requires a selector"})
	}
	if !containsElement(session.page, selector) || !pageAcceptsUpload(session.page, selector) {
		return refused(&Error{Code: CodeNotFound, Message: "the selector does not accept an upload"})
	}
	if failure := m.scriptedFailure(request, session, selector); failure != nil {
		return m.failureResult(request, session, failure)
	}
	session.uploads = append(session.uploads, request.Args.FileRef)
	evidence, typed := m.renderEvidence(session)
	if typed != nil {
		return m.redactionFailure(session)
	}
	return successResult(session, evidence)
}

func (m *Mock) download(request Request, session *mockSession) Result {
	selector := m.resolveSelector(request, session)
	if selector == "" {
		return refused(&Error{Code: CodeInvalidRequest, Message: "download requires a selector or snapshot ref"})
	}
	download, ok := session.page.Downloads[selector]
	if !ok {
		return refused(&Error{Code: CodeNotFound, Message: "the selector does not trigger a download"})
	}
	if failure := m.scriptedFailure(request, session, selector); failure != nil {
		return m.failureResult(request, session, failure)
	}
	evidence, typed := m.renderEvidence(session)
	if typed != nil {
		return m.redactionFailure(session)
	}
	updated, err := m.evidenceBuilder().AddDownload(evidence, download.Data, download.Filename)
	if err != nil {
		return m.redactionFailure(session)
	}
	m.registerRefs(session, updated.DownloadRef)
	return Result{
		Outcome:  OutcomeOK,
		Evidence: updated,
		LeaseID:  session.leaseID,
		PageID:   pageID(session),
		URL:      updated.URL,
		Title:    updated.Title,
	}
}

func (m *Mock) screenshot(_ Request, session *mockSession) Result {
	if failure := m.scriptedFailure(Request{Command: CommandScreenshot}, session, ""); failure != nil {
		return m.failureResult(Request{Command: CommandScreenshot}, session, failure)
	}
	shot := session.page.Screenshot
	if shot == nil {
		shot = &MockScreenshot{Data: []byte("mock-screenshot|" + session.page.URL), Width: 1280, Height: 800}
	}
	width, height := shot.Width, shot.Height
	if width <= 0 {
		width = 1280
	}
	if height <= 0 {
		height = 800
	}
	evidence, typed := m.renderEvidence(session)
	if typed != nil {
		return m.redactionFailure(session)
	}
	updated, err := m.evidenceBuilder().AddScreenshot(evidence, shot.Data, width, height)
	if err != nil {
		return m.redactionFailure(session)
	}
	m.registerRefs(session, updated.ScreenshotRef)
	return Result{
		Outcome:  OutcomeOK,
		Evidence: updated,
		LeaseID:  session.leaseID,
		PageID:   pageID(session),
		URL:      updated.URL,
		Title:    updated.Title,
	}
}

func (m *Mock) resume(request Request, session *mockSession) Result {
	if session.human == nil {
		return refused(&Error{Code: CodeInvalidRequest, Message: "there is no pending human challenge"})
	}
	if m.clock.Now().After(session.human.request.ExpiresAt) {
		session.human = nil
		evidence, typed := m.renderEvidence(session)
		if typed != nil {
			return m.redactionFailure(session)
		}
		return timeoutResult(session, evidence, TimeoutHuman, false, "the human challenge expired before it was resolved")
	}
	if !session.human.resolved {
		// Re-observe and report the still-pending challenge; never fabricate
		// success.
		evidence, typed := m.renderEvidence(session)
		if typed != nil {
			return m.redactionFailure(session)
		}
		return needsHuman(session, evidence)
	}
	// The human resolved it: re-observe before continuing. The challenge page
	// names where the flow continues.
	after := session.url
	if session.page.Human != nil && session.page.Human.AfterURL != "" {
		after = session.page.Human.AfterURL
	}
	session.human = nil
	if !m.navigate(session, after) {
		return m.unknownOutcome(session, "the post-login page could not be observed")
	}
	if _, typed := m.leases.Touch(request.Invocation, request.AccountRef, request.ProfileRef, session.leaseID); typed != nil {
		return refused(typed)
	}
	evidence, typed := m.renderEvidence(session)
	if typed != nil {
		return m.redactionFailure(session)
	}
	return Result{
		Outcome:  OutcomeOK,
		Evidence: evidence,
		LeaseID:  session.leaseID,
		PageID:   pageID(session),
		URL:      evidence.URL,
		Title:    evidence.Title,
		State: &PageState{
			URL: evidence.URL, Title: evidence.Title, PageID: pageID(session),
			Lease: m.leaseInfoFor(request),
		},
	}
}

func (m *Mock) release(request Request) Result {
	info, typed := m.leases.Release(request.Invocation, request.AccountRef, request.ProfileRef, request.LeaseID)
	if typed != nil {
		return refused(typed)
	}
	delete(m.sessions, request.LeaseID)
	return Result{
		Outcome: OutcomeOK,
		LeaseID: request.LeaseID,
		Lease:   leaseInfoPtr(info),
	}
}

// cancelled is the idempotent cancellation result. It records no outcome that
// a second cancellation could change.
func (m *Mock) cancelled(request Request, session *mockSession) Result {
	evidence, typed := m.renderEvidence(session)
	if typed != nil {
		evidence = Evidence{}
	}
	return Result{
		Outcome:  OutcomeCancelled,
		Evidence: evidence,
		LeaseID:  session.leaseID,
		PageID:   pageID(session),
		URL:      evidence.URL,
		Title:    evidence.Title,
		Error: &Error{
			Code:      CodeCancelled,
			Message:   "the command was cancelled before the side effect was dispatched",
			Retryable: request.Command.IsReadOnly(),
		},
	}
}

// navigate switches the session to a page, incrementing the page id.
func (m *Mock) navigate(session *mockSession, target string) bool {
	page, ok := m.pages[target]
	if !ok {
		return false
	}
	session.page = page
	session.url = page.URL
	session.title = page.Title
	session.fields = cloneFields(page.Fields)
	session.pageSeq++
	session.scrollX, session.scrollY = 0, 0
	session.uploads = nil
	return true
}

func (m *Mock) registerRefs(session *mockSession, refs ...string) {
	if session.refs == nil {
		session.refs = make(map[string]bool)
	}
	for _, ref := range refs {
		if ref != "" {
			session.refs[ref] = true
		}
	}
}

// renderEvidence redacts, bounds and hashes the page observation. Any failure
// is a redaction/storage failure: the command fails instead of returning an
// unredacted value.
func (m *Mock) renderEvidence(session *mockSession) (Evidence, *Error) {
	obs := observation{
		url:        session.url,
		title:      session.title,
		capturedAt: m.clock.Now(),
	}
	builder := m.evidenceBuilder()
	evidence, err := builder.BuildEvidence(obs, m.renderHTML(session), m.renderText(session), session.secrets)
	if err != nil {
		return Evidence{}, &Error{Code: CodePolicyDenied, Message: "evidence redaction failed; the secret was not returned"}
	}
	m.registerRefs(session, evidence.HTMLRef, evidence.TextRef)
	return evidence, nil
}

func (m *Mock) evidenceBuilder() EvidenceBuilder {
	redactor := m.redactor
	if m.brokenRedactor {
		redactor = func(string) (string, error) {
			return "", fmt.Errorf("%w: injected redaction failure", ErrRedaction)
		}
	}
	return EvidenceBuilder{Redactor: redactor, Store: m.blobs}
}

// redactionFailure turns a redaction/storage error into a failed command; the
// secret is never returned and no page evidence is included.
func (m *Mock) redactionFailure(session *mockSession) Result {
	return Result{
		Outcome: OutcomeFailed,
		Error: &Error{
			Code:      CodePolicyDenied,
			Message:   "evidence redaction failed; the secret was not returned",
			Retryable: false,
		},
		LeaseID: session.leaseID,
		PageID:  pageID(session),
	}
}

// fieldPlaceholder matches one {{field:#selector}} substitution point.
var fieldPlaceholder = regexp.MustCompile(`\{\{field:([^}]*)\}\}`)

// renderHTML substitutes {{field:selector}} placeholders with current values.
// A placeholder without a recorded value renders empty, so the template syntax
// never reaches evidence.
func (m *Mock) renderHTML(session *mockSession) string {
	return fieldPlaceholder.ReplaceAllStringFunc(session.page.HTML, func(placeholder string) string {
		selector := fieldPlaceholder.FindStringSubmatch(placeholder)[1]
		return session.fields[selector]
	})
}

// renderText returns the page text, deriving it from HTML when absent.
func (m *Mock) renderText(session *mockSession) string {
	if session.page.Text != "" {
		return session.page.Text
	}
	return deriveText(m.renderHTML(session))
}

// scriptedFailure matches a page's typed-failure script for the command and
// optional selector.
func (m *Mock) scriptedFailure(request Request, session *mockSession, selector string) *MockFailure {
	for index := range session.page.Failures {
		failure := &session.page.Failures[index]
		if failure.Command != request.Command {
			continue
		}
		if failure.Selector != "" && failure.Selector != selector {
			continue
		}
		return failure
	}
	return nil
}

// failureResult converts a scripted failure into a typed result.
func (m *Mock) failureResult(_ Request, session *mockSession, failure *MockFailure) Result {
	evidence, typed := m.renderEvidence(session)
	if typed != nil {
		return m.redactionFailure(session)
	}
	code := failure.Code
	message := failure.Message
	result := Result{
		Outcome:  failure.Outcome,
		Evidence: evidence,
		LeaseID:  session.leaseID,
		PageID:   pageID(session),
		URL:      evidence.URL,
		Title:    evidence.Title,
		Error:    &Error{Code: code, Message: message, Retryable: false},
	}
	switch failure.Outcome {
	case OutcomeUnknownOutcome:
		result.Attempted = failure.Attempted
	case OutcomeTimeout:
		result.Timeout = &TimeoutDetail{Phase: failure.Phase, Attempted: failure.Attempted}
	}
	return result
}

// unknownOutcome reports a side effect that may have happened but cannot be
// proven. The host MUST NOT automatically retry it.
func (m *Mock) unknownOutcome(session *mockSession, message string) Result {
	evidence, typed := m.renderEvidence(session)
	if typed != nil {
		return m.redactionFailure(session)
	}
	return Result{
		Outcome:   OutcomeUnknownOutcome,
		Evidence:  evidence,
		LeaseID:   session.leaseID,
		PageID:    pageID(session),
		URL:       evidence.URL,
		Title:     evidence.Title,
		Attempted: true,
		Error:     &Error{Code: CodeUnknownOutcome, Message: message, Retryable: false},
	}
}

// conditionHolds evaluates a waitFor predicate against the page.
func (m *Mock) conditionHolds(condition WaitCondition, session *mockSession) bool {
	if condition.Selector != "" && !containsElement(session.page, condition.Selector) {
		return false
	}
	if condition.Text != "" && !strings.Contains(strings.ToLower(m.renderText(session)), strings.ToLower(condition.Text)) {
		return false
	}
	if condition.URL != "" && !strings.Contains(session.url, condition.URL) {
		return false
	}
	return true
}

// resolveSelector prefers an explicit selector, then resolves a snapshot ref
// from this lease's last snapshot.
func (m *Mock) resolveSelector(request Request, session *mockSession) string {
	if request.Args.Selector != "" {
		return request.Args.Selector
	}
	if request.Args.Ref == "" {
		return ""
	}
	for _, ref := range session.snapshot {
		if ref.Ref == request.Args.Ref {
			return ref.Selector
		}
	}
	return ""
}

// leaseInfoFor returns a fresh lease snapshot for a request.
func (m *Mock) leaseInfoFor(request Request) LeaseInfo {
	info, typed := m.leases.Lookup(request.Invocation, request.AccountRef, request.ProfileRef, request.LeaseID)
	if typed != nil {
		return LeaseInfo{LeaseID: request.LeaseID, State: LeaseLost}
	}
	return info
}

// humanRequest copies a script into a concrete challenge.
func humanRequest(human *MockHuman, at time.Time) HumanRequest {
	expires := human.ExpiresIn
	if expires <= 0 {
		expires = 2 * time.Minute
	}
	return HumanRequest{
		Reason:        human.Reason,
		Instructions:  human.Instructions,
		WindowVisible: human.WindowVisible,
		ExpiresAt:     at.Add(expires),
	}
}

// --- result constructors ---

// successResult builds an ok result from the redacted evidence: the top-level
// URL and title are the evidence values, never the raw observation.
func successResult(session *mockSession, evidence Evidence) Result {
	return Result{
		Outcome:  OutcomeOK,
		Evidence: evidence,
		LeaseID:  session.leaseID,
		PageID:   pageID(session),
		URL:      evidence.URL,
		Title:    evidence.Title,
	}
}

func refused(typed *Error) Result {
	msg := typed.Message
	if msg == "" {
		msg = string(typed.Code)
	}
	return Result{
		Outcome: OutcomeFailed,
		Error: &Error{
			Code:         typed.Code,
			Message:      msg,
			Retryable:    typed.Retryable,
			RetryAfterMs: typed.RetryAfterMs,
		},
	}
}

func needsHuman(session *mockSession, evidence Evidence) Result {
	human := session.human.request
	return Result{
		Outcome:  OutcomeNeedsHuman,
		Evidence: evidence,
		LeaseID:  session.leaseID,
		PageID:   pageID(session),
		URL:      evidence.URL,
		Title:    evidence.Title,
		Human:    &human,
		Error:    &Error{Code: CodeNeedsHuman, Message: "a human is required in the visible window"},
	}
}

func timeoutResult(session *mockSession, evidence Evidence, phase TimeoutPhase, attempted bool, message string) Result {
	return Result{
		Outcome:  OutcomeTimeout,
		Evidence: evidence,
		LeaseID:  session.leaseID,
		PageID:   pageID(session),
		URL:      evidence.URL,
		Title:    evidence.Title,
		Timeout:  &TimeoutDetail{Phase: phase, Attempted: attempted},
		Error:    &Error{Code: CodeTimeout, Message: message, Retryable: false},
	}
}

// --- small helpers ---

func leaseInfoPtr(info LeaseInfo) *LeaseInfo { return &info }

func pageID(session *mockSession) string {
	return "page-" + strconv.Itoa(session.pageSeq)
}

func humanRequestOrNil(session *mockSession) *HumanRequest {
	if session.human == nil {
		return nil
	}
	human := session.human.request
	return &human
}

func cloneFields(fields map[string]string) map[string]string {
	out := make(map[string]string, len(fields))
	for key, value := range fields {
		out[key] = value
	}
	return out
}

func containsElement(page *MockPage, selector string) bool {
	for _, element := range page.Elements {
		if element == selector {
			return true
		}
	}
	return false
}

func pageAcceptsUpload(page *MockPage, selector string) bool {
	for _, element := range page.Uploads {
		if element == selector {
			return true
		}
	}
	return false
}

func looksLikeHostPath(value string) bool {
	return strings.ContainsAny(value, `/\`) || strings.Contains(value, "..") ||
		strings.Contains(value, "file:")
}

func buildSnapshotText(page *MockPage) string {
	sorted := append([]string(nil), page.Elements...)
	sort.Strings(sorted)
	var builder strings.Builder
	for index, element := range sorted {
		if index > 0 {
			builder.WriteByte('\n')
		}
		fmt.Fprintf(&builder, "[%d] %s", index+1, element)
	}
	return builder.String()
}

func buildSnapshotRefs(page *MockPage) []SnapshotRef {
	sorted := append([]string(nil), page.Elements...)
	sort.Strings(sorted)
	refs := make([]SnapshotRef, 0, len(sorted))
	for index, element := range sorted {
		refs = append(refs, SnapshotRef{
			Ref:      "snap-" + strconv.Itoa(index+1),
			Selector: element,
		})
	}
	return refs
}
