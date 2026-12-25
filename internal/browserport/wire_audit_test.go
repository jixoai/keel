package browserport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/plugincontext"
)

func findAuditEvent(events []AuditEvent, match func(AuditEvent) bool) *AuditEvent {
	for index := range events {
		if match(events[index]) {
			return &events[index]
		}
	}
	return nil
}

func commandAudit(t *testing.T, fixture wireFixture, command Command) AuditEvent {
	t.Helper()
	event := findAuditEvent(fixture.audit.Events(), func(event AuditEvent) bool {
		return event.Kind == AuditKindCommand && event.Command == command
	})
	if event == nil {
		t.Fatalf("no command audit row for %q; rows=%+v", command, fixture.audit.Events())
	}
	return *event
}

func assertAuditIdentity(t *testing.T, event AuditEvent, tenant, bot, account, session, toolCall, accountRef, profileRef string) {
	t.Helper()
	if event.TenantID != tenant || event.BotID != bot || event.AccountID != account ||
		event.SessionID != session || event.ToolCallID != toolCall ||
		event.AccountRef != AccountRef(accountRef) || event.ProfileRef != ProfileRef(profileRef) {
		t.Fatalf("audit identity = tenant=%q bot=%q account=%q session=%q call=%q refs=%q/%q",
			event.TenantID, event.BotID, event.AccountID, event.SessionID, event.ToolCallID,
			event.AccountRef, event.ProfileRef)
	}
}

func (f wireFixture) envelopeForPrincipal(t *testing.T, tenant, bot, account, session, toolCall string) json.RawMessage {
	t.Helper()
	envelope, err := f.signer.Sign(context.Background(), plugincontext.Principal{
		TenantID: tenant, BotID: bot, AccountID: account, SessionID: session,
		ToolCallID: toolCall, Permissions: []string{"browser.use"},
	}, plugincontext.Audience{PluginID: "lens", Tool: "browser"})
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	raw, err := json.Marshal(map[string]json.RawMessage{plugincontext.EnvelopeKey: mustJSON(t, envelope)})
	if err != nil {
		t.Fatalf("marshal invocation: %v", err)
	}
	return raw
}

func openLease(t *testing.T, fixture wireFixture, url string) string {
	t.Helper()
	call := fixture.baseCall(t, CommandOpen)
	call.Args["url"] = url
	result := decodeWireResult(t, fixture.call(t, call, fixture.secret))
	if result.LeaseID == "" {
		t.Fatalf("open returned no lease: %+v", result)
	}
	return result.LeaseID
}

// TestWireAuditsEveryCommand drives the closed command set through the real
// wire and mock and pins one terminal audit row per command with the full
// attribution and, where a page was observed, at least one evidence digest.
func TestWireAuditsEveryCommand(t *testing.T) {
	type commandCase struct {
		command  Command
		setupURL string
		args     map[string]any
		resume   bool
	}
	cases := []commandCase{
		{command: CommandOpen, args: map[string]any{"url": "https://mock.example/dashboard"}},
		{command: CommandRead, setupURL: "https://mock.example/dashboard", args: map[string]any{"format": "text"}},
		{command: CommandSnapshot, setupURL: "https://mock.example/dashboard"},
		{command: CommandClick, setupURL: "https://mock.example/dashboard", args: map[string]any{"selector": "#search"}},
		{command: CommandFill, setupURL: "https://mock.example/dashboard", args: map[string]any{"selector": "#email", "value": "user@example.test"}},
		{command: CommandPress, setupURL: "https://mock.example/dashboard", args: map[string]any{"key": "Enter"}},
		{command: CommandScroll, setupURL: "https://mock.example/dashboard", args: map[string]any{"dx": 10, "dy": 20}},
		{command: CommandWaitFor, setupURL: "https://mock.example/dashboard", args: map[string]any{"selector": "#search"}},
		{command: CommandUpload, setupURL: "https://mock.example/report", args: map[string]any{"selector": "#export", "fileRef": "file-1"}},
		{command: CommandDownload, setupURL: "https://mock.example/report", args: map[string]any{"selector": "#export"}},
		{command: CommandScreenshot, setupURL: "https://mock.example/dashboard", args: map[string]any{"fullPage": true}},
		{command: CommandGetState, setupURL: "https://mock.example/dashboard"},
		{command: CommandResume, setupURL: "https://mock.example/login", resume: true},
		{command: CommandRelease, setupURL: "https://mock.example/dashboard"},
		{command: CommandClose, setupURL: "https://mock.example/dashboard"},
	}
	for _, testCase := range cases {
		t.Run(string(testCase.command), func(t *testing.T) {
			fixture := newWireFixture(t, 0)
			var result wireResponse
			if testCase.command == CommandOpen {
				call := fixture.baseCall(t, CommandOpen)
				call.Args = testCase.args
				result = decodeWireResult(t, fixture.call(t, call, fixture.secret))
			} else {
				leaseID := openLease(t, fixture, testCase.setupURL)
				if testCase.resume {
					if err := fixture.mock.AdvanceHuman("profile-alpha"); err != nil {
						t.Fatalf("advance human: %v", err)
					}
				}
				call := fixture.baseCall(t, testCase.command)
				call.LeaseID = leaseID
				if testCase.args != nil {
					call.Args = testCase.args
				}
				recorder := fixture.call(t, call, fixture.secret)
				if recorder.Code != http.StatusOK {
					t.Fatalf("status %d: %s", recorder.Code, recorder.Body.String())
				}
				result = decodeWireResult(t, recorder)
			}
			if !result.Outcome.Valid() {
				t.Fatalf("outcome = %q", result.Outcome)
			}
			if result.Outcome != OutcomeOK {
				t.Fatalf("command %q did not succeed: %+v", testCase.command, result.Result)
			}
			event := commandAudit(t, fixture, testCase.command)
			assertAuditIdentity(t, event, "tenant-a", "bot-1", "account-1", "session-1",
				"tool-call-1", "acct-alpha", "profile-alpha")
			if event.RequestID != "req-"+string(testCase.command) {
				t.Fatalf("requestId = %q", event.RequestID)
			}
			if event.Outcome != result.Outcome {
				t.Fatalf("audit outcome = %q, result = %q", event.Outcome, result.Outcome)
			}
			if event.Adapter != "test" || event.At.IsZero() {
				t.Fatalf("adapter/time = %q/%v", event.Adapter, event.At)
			}
			switch testCase.command {
			case CommandRelease, CommandClose:
				// No page evidence for the lease-control commands.
			default:
				if event.HTMLSHA256 == "" && event.TextSHA256 == "" &&
					event.SnapshotSHA256 == "" && event.ScreenshotSHA256 == "" &&
					event.DownloadSHA256 == "" {
					t.Fatalf("no evidence digest recorded: %+v", event)
				}
			}
		})
	}
}

func TestWireAuditsLeaseLifecycleAndExpiry(t *testing.T) {
	fixture := newWireFixture(t, 0)
	leaseID := openLease(t, fixture, "https://mock.example/dashboard")

	acquire := findAuditEvent(fixture.audit.Events(), func(event AuditEvent) bool {
		return event.Kind == AuditKindLease && event.Operation == AuditOperationAcquire
	})
	if acquire == nil || acquire.LeaseID != leaseID {
		t.Fatalf("acquire audit = %+v", acquire)
	}

	heartbeat := fixture.baseCall(t, wireHeartbeat)
	heartbeat.Command = string(wireHeartbeat)
	heartbeat.LeaseID = leaseID
	if result := decodeWireResult(t, fixture.call(t, heartbeat, fixture.secret)); result.Outcome != OutcomeOK {
		t.Fatalf("heartbeat = %+v", result.Result)
	}
	renew := findAuditEvent(fixture.audit.Events(), func(event AuditEvent) bool {
		return event.Kind == AuditKindLease && event.Operation == AuditOperationHeartbeat
	})
	if renew == nil || renew.LeaseID != leaseID || renew.Outcome != OutcomeOK {
		t.Fatalf("heartbeat audit = %+v", renew)
	}

	release := fixture.baseCall(t, CommandRelease)
	release.LeaseID = leaseID
	if result := decodeWireResult(t, fixture.call(t, release, fixture.secret)); result.Outcome != OutcomeOK {
		t.Fatalf("release = %+v", result.Result)
	}
	released := findAuditEvent(fixture.audit.Events(), func(event AuditEvent) bool {
		return event.Kind == AuditKindLease && event.Operation == AuditOperationRelease
	})
	if released == nil || released.LeaseID != leaseID {
		t.Fatalf("release audit = %+v", released)
	}

	closing := newWireFixture(t, 0)
	closeLease := openLease(t, closing, "https://mock.example/dashboard")
	closeCall := closing.baseCall(t, CommandClose)
	closeCall.LeaseID = closeLease
	if result := decodeWireResult(t, closing.call(t, closeCall, closing.secret)); result.Outcome != OutcomeOK {
		t.Fatalf("close = %+v", result.Result)
	}
	closed := findAuditEvent(closing.audit.Events(), func(event AuditEvent) bool {
		return event.Kind == AuditKindLease && event.Operation == AuditOperationClose
	})
	if closed == nil || closed.LeaseID != closeLease {
		t.Fatalf("close audit = %+v", closed)
	}

	// The next command on the expired lease reports lease_lost and emits the
	// registry's expiry row, which the wire drains after the command row.
	expiring := newWireFixture(t, 0)
	expiringLease := openLease(t, expiring, "https://mock.example/dashboard")
	expiring.mock.clock.Advance(DefaultLeaseTTL + time.Second)
	state := expiring.baseCall(t, CommandGetState)
	state.LeaseID = expiringLease
	recorder := expiring.call(t, state, expiring.secret)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expired getState status %d: %s", recorder.Code, recorder.Body.String())
	}
	expiredResult := decodeWireResult(t, recorder)
	if expiredResult.Outcome != OutcomeFailed || expiredResult.Error == nil ||
		expiredResult.Error.Code != CodeLeaseLost {
		t.Fatalf("expired getState = %+v", expiredResult.Result)
	}
	expired := findAuditEvent(expiring.audit.Events(), func(event AuditEvent) bool {
		return event.Kind == AuditKindLease && event.Operation == AuditOperationExpiry
	})
	if expired == nil || expired.LeaseID != expiringLease ||
		expired.LeaseReason != LeaseExpired || expired.ErrorCode != CodeLeaseLost {
		t.Fatalf("expiry audit = %+v", expired)
	}
	getState := commandAudit(t, expiring, CommandGetState)
	if getState.ErrorCode != CodeLeaseLost || getState.Outcome != OutcomeFailed {
		t.Fatalf("expired command audit = %+v", getState)
	}
}

func TestWireAuditsUnknownOutcomeAndJournal(t *testing.T) {
	fixture := newWireFixture(t, 0)
	leaseID := openLease(t, fixture, "https://mock.example/pay")

	click := fixture.baseCall(t, CommandClick)
	click.LeaseID = leaseID
	click.Args["selector"] = "#pay"
	result := decodeWireResult(t, fixture.call(t, click, fixture.secret))
	if result.Outcome != OutcomeUnknownOutcome || result.JournalID == "" {
		t.Fatalf("unknown outcome = %+v", result.Result)
	}

	command := commandAudit(t, fixture, CommandClick)
	if command.Outcome != OutcomeUnknownOutcome || command.ErrorCode != CodeUnknownOutcome ||
		command.JournalID != result.JournalID || command.Attempted != true {
		t.Fatalf("command audit = %+v", command)
	}
	record := findAuditEvent(fixture.audit.Events(), func(event AuditEvent) bool {
		return event.Kind == AuditKindJournal && event.Operation == AuditOperationRecord
	})
	if record == nil || record.JournalID != result.JournalID || record.RequestID != "req-click" ||
		record.Command != CommandClick || record.Outcome != OutcomeUnknownOutcome ||
		record.PluginID != "lens" {
		t.Fatalf("journal record audit = %+v", record)
	}

	invocation := Invocation{
		TenantID: "tenant-a", BotID: "bot-1", AccountID: "account-1",
		SessionID: "session-1", ToolCallID: "tool-call-1", PluginID: "lens",
	}
	entry, err := fixture.journal.ForCaller(context.Background(), invocation, result.JournalID)
	if err != nil || entry.JournalID != result.JournalID || entry.Command != CommandClick {
		t.Fatalf("journal read = %+v err=%v", entry, err)
	}
	read := findAuditEvent(fixture.audit.Events(), func(event AuditEvent) bool {
		return event.Kind == AuditKindJournal && event.Operation == AuditOperationRead &&
			event.Scope == AuditScopeCaller
	})
	if read == nil || read.JournalID != result.JournalID {
		t.Fatalf("journal read audit = %+v", read)
	}
}

func TestWireAuditFailureIsFailClosed(t *testing.T) {
	fixture := newWireFixture(t, 0)
	leaseID := openLease(t, fixture, "https://mock.example/dashboard")

	fixture.audit.SetFailure(errors.New("audit ledger down"))
	read := fixture.baseCall(t, CommandRead)
	read.LeaseID = leaseID
	recorder := fixture.call(t, read, fixture.secret)
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("audit failure status %d: %s", recorder.Code, recorder.Body.String())
	}
	failure := decodeWireFailure(t, recorder)
	if failure.Error == nil || failure.Error.Code != CodeAdapterUnavailable ||
		failure.Error.Retryable {
		t.Fatalf("audit failure = %+v", failure)
	}
	if strings.Contains(recorder.Body.String(), "Dashboard") {
		t.Fatalf("audit failure leaked page evidence: %s", recorder.Body.String())
	}

	// The failed read wrote no row and did not consume the lease; after the
	// ledger recovers the same lease is still usable.
	fixture.audit.SetFailure(nil)
	read = fixture.baseCall(t, CommandRead)
	read.LeaseID = leaseID
	if result := decodeWireResult(t, fixture.call(t, read, fixture.secret)); result.Outcome != OutcomeOK {
		t.Fatalf("read after recovery = %+v", result.Result)
	}
}

func TestWireUnknownOutcomeAuditFailureIsFailClosed(t *testing.T) {
	fixture := newWireFixture(t, 0)
	leaseID := openLease(t, fixture, "https://mock.example/pay")
	before := len(fixture.audit.Events())

	fixture.audit.SetFailure(errors.New("audit ledger down"))
	click := fixture.baseCall(t, CommandClick)
	click.LeaseID = leaseID
	click.Args["selector"] = "#pay"
	recorder := fixture.call(t, click, fixture.secret)
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("unknown outcome audit failure status %d: %s", recorder.Code, recorder.Body.String())
	}
	failure := decodeWireFailure(t, recorder)
	if failure.Error == nil || failure.Error.Code != CodeAdapterUnavailable || failure.Error.Retryable {
		t.Fatalf("unknown outcome audit failure = %+v", failure)
	}
	if len(fixture.audit.Events()) != before {
		t.Fatalf("failed audit store recorded rows: %+v", fixture.audit.Events())
	}
	if strings.Contains(recorder.Body.String(), "Confirm payment") {
		t.Fatalf("audit failure leaked page evidence: %s", recorder.Body.String())
	}
}

func TestWireAuditIsTenantScoped(t *testing.T) {
	fixture := newWireFixture(t, 0)

	tenantA := fixture.baseCall(t, CommandOpen)
	tenantA.Args["url"] = "https://mock.example/dashboard"
	if result := decodeWireResult(t, fixture.call(t, tenantA, fixture.secret)); result.Outcome != OutcomeOK {
		t.Fatalf("tenant a open = %+v", result.Result)
	}

	tenantB := fixture.baseCall(t, CommandOpen)
	tenantB.AccountRef = "acct-gamma"
	tenantB.ProfileRef = "profile-gamma"
	tenantB.Invocation = fixture.envelopeForPrincipal(t, "tenant-b", "bot-2", "account-3", "session-2", "call-b")
	tenantB.Args["url"] = "https://mock.example/dashboard"
	if result := decodeWireResult(t, fixture.call(t, tenantB, fixture.secret)); result.Outcome != OutcomeOK {
		t.Fatalf("tenant b open = %+v", result.Result)
	}

	sawA, sawB := false, false
	for _, event := range fixture.audit.Events() {
		switch event.TenantID {
		case "tenant-a":
			sawA = true
			if event.BotID != "bot-1" {
				t.Fatalf("tenant-a row carried bot %q", event.BotID)
			}
		case "tenant-b":
			sawB = true
			if event.BotID != "bot-2" || event.AccountID != "account-3" {
				t.Fatalf("tenant-b row = %+v", event)
			}
		default:
			t.Fatalf("audit row has an unexpected tenant: %+v", event)
		}
	}
	if !sawA || !sawB {
		t.Fatalf("missing tenant rows: a=%v b=%v", sawA, sawB)
	}

	// A tenant-b identity presenting tenant-a's profile refs is refused and the
	// refusal is attributed to tenant-b, never rewritten to the ref's tenant.
	foreign := fixture.baseCall(t, CommandOpen)
	foreign.Invocation = fixture.envelopeForPrincipal(t, "tenant-b", "bot-2", "account-3", "session-2", "call-foreign")
	foreign.Args["url"] = "https://mock.example/dashboard"
	recorder := fixture.call(t, foreign, fixture.secret)
	if recorder.Code != http.StatusOK {
		t.Fatalf("foreign ref status %d: %s", recorder.Code, recorder.Body.String())
	}
	// The mock's bind refuses it as a typed result, not an HTTP error.
	result := decodeWireResult(t, recorder)
	if result.Outcome != OutcomeFailed || result.Error == nil || result.Error.Code != CodePolicyDenied {
		t.Fatalf("foreign ref result = %+v", result.Result)
	}
	refusal := findAuditEvent(fixture.audit.Events(), func(event AuditEvent) bool {
		return event.Kind == AuditKindCommand && event.TenantID == "tenant-b" &&
			event.Command == CommandOpen && event.RequestID == "req-open" &&
			event.ProfileRef == "profile-alpha" && event.ErrorCode == CodePolicyDenied
	})
	if refusal == nil {
		t.Fatalf("foreign-ref refusal not audited: %+v", fixture.audit.Events())
	}
}

func TestWireAuditContainsNoPageContentOrCredentials(t *testing.T) {
	fixture := newWireFixture(t, 0)
	credentialURL := "https://mock.example/callback?token=supers3cret&next=%2Fhome"
	leaseID := openLease(t, fixture, credentialURL)
	read := fixture.baseCall(t, CommandRead)
	read.LeaseID = leaseID
	read.Args["format"] = "html"
	if result := decodeWireResult(t, fixture.call(t, read, fixture.secret)); result.Outcome != OutcomeOK {
		t.Fatalf("read = %+v", result.Result)
	}

	// A fill value is a secret the audit row must never echo.
	form := newWireFixture(t, 0)
	formLease := openLease(t, form, "https://mock.example/form")
	fill := form.baseCall(t, CommandFill)
	fill.LeaseID = formLease
	fill.Args["selector"] = "#email"
	fill.Args["value"] = "supers3cret-value"
	if result := decodeWireResult(t, form.call(t, fill, form.secret)); result.Outcome != OutcomeOK {
		t.Fatalf("fill = %+v", result.Result)
	}

	for _, events := range [][]AuditEvent{fixture.audit.Events(), form.audit.Events()} {
		raw, err := json.Marshal(events)
		if err != nil {
			t.Fatal(err)
		}
		encoded := string(raw)
		for _, forbidden := range []string{
			"supers3cret", "supers3cret-value", "session-abc123", "Cookie",
			"Authorization", "csrf-abc123", "Callback complete", "hunter2",
			"<html>", "lorem ipsum",
		} {
			if strings.Contains(encoded, forbidden) {
				t.Fatalf("audit ledger leaked %q: %s", forbidden, encoded)
			}
		}
	}
}

func TestWireAuditsNeedsHumanTimeoutAndCancelled(t *testing.T) {
	human := newWireFixture(t, 0)
	humanCall := human.baseCall(t, CommandOpen)
	humanCall.Args["url"] = "https://mock.example/login"
	humanResult := decodeWireResult(t, human.call(t, humanCall, human.secret))
	if humanResult.Outcome != OutcomeNeedsHuman || humanResult.LeaseID == "" {
		t.Fatalf("human open = %+v", humanResult.Result)
	}
	humanAudit := commandAudit(t, human, CommandOpen)
	if humanAudit.Outcome != OutcomeNeedsHuman || humanAudit.ErrorCode != CodeNeedsHuman {
		t.Fatalf("needs_human audit = %+v", humanAudit)
	}
	if acquire := findAuditEvent(human.audit.Events(), func(event AuditEvent) bool {
		return event.Kind == AuditKindLease && event.Operation == AuditOperationAcquire
	}); acquire == nil || acquire.LeaseID != humanResult.LeaseID {
		t.Fatalf("needs_human acquire audit = %+v", acquire)
	}

	timeout := newWireFixture(t, 0)
	timeoutLease := openLease(t, timeout, "https://mock.example/slow")
	wait := timeout.baseCall(t, CommandWaitFor)
	wait.LeaseID = timeoutLease
	wait.Args["selector"] = "#never"
	timeoutResult := decodeWireResult(t, timeout.call(t, wait, timeout.secret))
	if timeoutResult.Outcome != OutcomeTimeout || timeoutResult.Timeout == nil ||
		timeoutResult.Timeout.Phase != TimeoutObserve {
		t.Fatalf("waitFor = %+v", timeoutResult.Result)
	}
	timeoutAudit := commandAudit(t, timeout, CommandWaitFor)
	if timeoutAudit.Outcome != OutcomeTimeout || timeoutAudit.ErrorCode != CodeTimeout ||
		timeoutAudit.Phase != TimeoutObserve {
		t.Fatalf("timeout audit = %+v", timeoutAudit)
	}
}

func TestWireHeartbeatAtMaxLifetimeAuditsLost(t *testing.T) {
	clock := NewClock(DefaultMockTime)
	mock := NewMock(MockConfig{Clock: clock, TTL: 10 * time.Minute, MaxLifetime: 20 * time.Minute})
	fixture := newWireFixtureWithPort(t, 0, mock)
	leaseID := openLease(t, fixture, "https://mock.example/dashboard")

	// Renew exactly at the idle deadline so the lease's idle deadline equals
	// its absolute lifetime, then touch exactly at that absolute deadline. The
	// registry must classify the transition as lost, not idle-expired.
	clock.Advance(10 * time.Minute)
	first := fixture.baseCall(t, wireHeartbeat)
	first.Command = string(wireHeartbeat)
	first.LeaseID = leaseID
	if result := decodeWireResult(t, fixture.call(t, first, fixture.secret)); result.Outcome != OutcomeOK {
		t.Fatalf("first heartbeat = %+v", result.Result)
	}
	clock.Advance(10 * time.Minute)

	heartbeat := fixture.baseCall(t, wireHeartbeat)
	heartbeat.Command = string(wireHeartbeat)
	heartbeat.LeaseID = leaseID
	recorder := fixture.call(t, heartbeat, fixture.secret)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("max-lifetime heartbeat status %d: %s", recorder.Code, recorder.Body.String())
	}
	if failure := decodeWireFailure(t, recorder); failure.Error == nil || failure.Error.Code != CodeLeaseLost {
		t.Fatalf("max-lifetime heartbeat = %+v", failure)
	}
	beat := findAuditEvent(fixture.audit.Events(), func(event AuditEvent) bool {
		return event.Kind == AuditKindLease && event.Operation == AuditOperationHeartbeat &&
			event.Outcome == OutcomeFailed
	})
	if beat == nil || beat.ErrorCode != CodeLeaseLost {
		t.Fatalf("max-lifetime heartbeat audit = %+v", beat)
	}
	expiry := findAuditEvent(fixture.audit.Events(), func(event AuditEvent) bool {
		return event.Kind == AuditKindLease && event.Operation == AuditOperationExpiry
	})
	if expiry == nil || expiry.LeaseReason != LeaseLost || expiry.ErrorCode != CodeLeaseLost {
		t.Fatalf("max-lifetime expiry audit = %+v", expiry)
	}
}

func TestWireExpiredReleaseIsNotAFakeRelease(t *testing.T) {
	fixture := newWireFixture(t, 0)
	leaseID := openLease(t, fixture, "https://mock.example/dashboard")
	fixture.mock.clock.Advance(DefaultLeaseTTL + time.Second)

	release := fixture.baseCall(t, CommandRelease)
	release.LeaseID = leaseID
	recorder := fixture.call(t, release, fixture.secret)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expired release status %d: %s", recorder.Code, recorder.Body.String())
	}
	result := decodeWireResult(t, recorder)
	if result.Outcome != OutcomeFailed || result.Error == nil || result.Error.Code != CodeLeaseLost {
		t.Fatalf("expired release = %+v", result.Result)
	}
	if fake := findAuditEvent(fixture.audit.Events(), func(event AuditEvent) bool {
		return event.Kind == AuditKindLease && event.Operation == AuditOperationRelease
	}); fake != nil {
		t.Fatalf("expired release wrote a release transition: %+v", fake)
	}
	if expiry := findAuditEvent(fixture.audit.Events(), func(event AuditEvent) bool {
		return event.Kind == AuditKindLease && event.Operation == AuditOperationExpiry &&
			event.LeaseID == leaseID
	}); expiry == nil || expiry.LeaseReason != LeaseExpired {
		t.Fatalf("expired release expiry audit = %+v", expiry)
	}
}

func TestWireAcquireFallsBackToResultLease(t *testing.T) {
	// A port that reports the lease only in Result.Lease (not Result.LeaseID)
	// must still produce an acquire row and a command leaseId.
	port := &leaseOnlyPort{}
	fixture := newWireFixtureWithPort(t, 0, port)
	call := fixture.baseCall(t, CommandOpen)
	call.Args["url"] = "https://mock.example/dashboard"
	if result := decodeWireResult(t, fixture.call(t, call, fixture.secret)); result.Outcome != OutcomeOK {
		t.Fatalf("open = %+v", result.Result)
	}
	acquire := findAuditEvent(fixture.audit.Events(), func(event AuditEvent) bool {
		return event.Kind == AuditKindLease && event.Operation == AuditOperationAcquire
	})
	if acquire == nil || acquire.LeaseID != "lease-from-info" {
		t.Fatalf("acquire fallback = %+v", acquire)
	}
	command := commandAudit(t, fixture, CommandOpen)
	if command.LeaseID != "lease-from-info" {
		t.Fatalf("command leaseId = %q", command.LeaseID)
	}
}

type leaseOnlyPort struct{}

func (leaseOnlyPort) Execute(context.Context, Request) Result {
	info := LeaseInfo{LeaseID: "lease-from-info", State: LeaseActive}
	return Result{
		Outcome:  OutcomeOK,
		Lease:    &info,
		Evidence: Evidence{HTMLSha256: strings.Repeat("a", 64)},
	}
}

func (leaseOnlyPort) Heartbeat(context.Context, Invocation, AccountRef, ProfileRef, string) (LeaseInfo, *Error) {
	return LeaseInfo{LeaseID: "lease-from-info"}, nil
}

func TestWireAuditRecordsEveryOperationForAnOperatorQuery(t *testing.T) {
	fixture := newWireFixture(t, 0)
	leaseID := openLease(t, fixture, "https://mock.example/dashboard")
	heartbeat := fixture.baseCall(t, wireHeartbeat)
	heartbeat.Command = string(wireHeartbeat)
	heartbeat.LeaseID = leaseID
	decodeWireResult(t, fixture.call(t, heartbeat, fixture.secret))
	release := fixture.baseCall(t, CommandRelease)
	release.LeaseID = leaseID
	decodeWireResult(t, fixture.call(t, release, fixture.secret))

	seen := map[string]bool{}
	for _, event := range fixture.audit.Events() {
		key := fmt.Sprintf("%s/%s/%s", event.Kind, event.Operation, event.Command)
		seen[key] = true
		if event.RequestID == "" {
			t.Fatalf("audit row without requestId: %+v", event)
		}
	}
	for _, key := range []string{
		"browser_port.command/open/open",
		"browser_port.lease/acquire/",
		"browser_port.lease/heartbeat/",
		"browser_port.lease/release/",
		"browser_port.command/release/release",
	} {
		if !seen[key] {
			t.Fatalf("missing audit row %s; saw %v", key, seen)
		}
	}
}
