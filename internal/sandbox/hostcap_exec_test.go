package sandbox

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/bashbridge"
)

func TestHostCommandGuardianGateAndAliasRefusal(t *testing.T) {
	requireHostCommands(t)
	hostRoot := t.TempDir()
	execRoot := t.TempDir()
	executable := writeMappedExecutable(t, execRoot, "emit", "printf 'ok\\n'\n")
	caller := testCaller(uuid.New())

	// A guardian rule may not alias a mapped host command (same identity rule
	// as a virtual command).
	refuseCatalog, err := NewCatalogWithHost([]string{hostRoot}, nil, []string{execRoot}, nil, bashbridge.DefaultCommandNames())
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	bad := hostCommandSandbox(caller.TenantID, hostRoot,
		CommandRule{Mode: ModeGuardian, Name: "emit", Executable: executable, Alias: "say"})
	if _, err := refuseCatalog.Validate(bad); CodeOf(err) != CodeInvalid {
		t.Fatalf("guardian alias = %v, want invalid", err)
	}

	// No transport wired: guardian denies fail closed without running.
	unavailable, _ := newHostCommandService(t, hostRoot, execRoot, nil, nil)
	def := hostCommandSandbox(caller.TenantID, hostRoot,
		CommandRule{Mode: ModeGuardian, Name: "emit", Executable: executable})
	created, err := unavailable.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	result, err := unavailable.Run(context.Background(), caller, created.Name, RunRequest{Command: "emit"})
	if CodeOf(err) != CodeDenied || !containsDenial(result.Denials, DenialGuardianUnavailable) {
		t.Fatalf("guardian unavailable: err=%v result=%+v", err, result)
	}
	if strings.Contains(result.Stdout, "ok") {
		t.Fatalf("guardian unavailable ran the command: %q", result.Stdout)
	}

	// Allow decision executes and is audited with the resolved identity.
	guardian := GuardianFunc(func(_ context.Context, request GuardianRequest) (GuardianDecision, error) {
		if request.Kind != "command" || request.Resolved != "emit" || request.Rule != "emit" {
			t.Errorf("guardian request = %+v", request)
		}
		return GuardianDecision{Allowed: true, DecidedBy: "bot-owner"}, nil
	})
	service, rec := newHostCommandService(t, hostRoot, execRoot, nil, guardian)
	created, err = service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create with guardian: %v", err)
	}
	result, err = service.Run(context.Background(), caller, created.Name, RunRequest{Command: "emit"})
	if err != nil || !strings.Contains(result.Stdout, "ok") {
		t.Fatalf("guardian allow: err=%v result=%+v", err, result)
	}
	if !hasAuditEvent(rec, "sandbox.guardian") {
		t.Fatalf("guardian allow was not audited: %+v", rec.records)
	}
}

func TestHostCommandTimeoutCancellationAndOutputBudget(t *testing.T) {
	requireHostCommands(t)
	hostRoot := t.TempDir()
	execRoot := t.TempDir()
	sleepy := writeMappedExecutable(t, execRoot, "sleepy", "while :; do :; done\n")
	caller := testCaller(uuid.New())

	// Timeout: the outer sandbox deadline cancels the host process group.
	service, rec := newHostCommandService(t, hostRoot, execRoot, nil, nil)
	def := hostCommandSandbox(caller.TenantID, hostRoot,
		CommandRule{Mode: ModeAllow, Name: "sleepy", Executable: sleepy})
	def.Quota.RunTimeoutMS = 120
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	started := time.Now()
	result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "sleepy"})
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Fatalf("timeout took %s, host process was not killed promptly", elapsed)
	}
	if CodeOf(err) != CodeTimeout || !result.TimedOut || !containsDenial(result.Denials, DenialTimeout) {
		t.Fatalf("timeout: err=%v result=%+v", err, result)
	}
	hostAudit := false
	for _, record := range rec.records {
		if record.Event == "sandbox.host_command" && fmt.Sprint(record.Extra["timed_out"]) == "true" {
			hostAudit = true
		}
	}
	if !hostAudit {
		t.Fatalf("timed-out host command was not audited: %+v", rec.records)
	}
}

func TestHostCommandCancellationKillsProcess(t *testing.T) {
	requireHostCommands(t)
	hostRoot := t.TempDir()
	execRoot := t.TempDir()
	sleepy := writeMappedExecutable(t, execRoot, "sleepy", "while :; do :; done\n")
	service, _ := newHostCommandService(t, hostRoot, execRoot, nil, nil)
	caller := testCaller(uuid.New())
	def := hostCommandSandbox(caller.TenantID, hostRoot,
		CommandRule{Mode: ModeAllow, Name: "sleepy", Executable: sleepy})
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	started := time.Now()
	result, _ := service.Run(ctx, caller, created.Name, RunRequest{Command: "sleepy"})
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Fatalf("cancellation took %s, host process was not killed", elapsed)
	}
	if result.TimedOut {
		t.Fatalf("caller cancellation was reported as the sandbox timeout: %+v", result)
	}
}

func TestHostCommandOutputBudgetTerminates(t *testing.T) {
	requireHostCommands(t)
	hostRoot := t.TempDir()
	execRoot := t.TempDir()
	flood := writeMappedExecutable(t, execRoot, "flood", "while :; do printf 'xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx'; done\n")
	service, _ := newHostCommandService(t, hostRoot, execRoot, nil, nil)
	caller := testCaller(uuid.New())
	def := hostCommandSandbox(caller.TenantID, hostRoot,
		CommandRule{Mode: ModeAllow, Name: "flood", Executable: flood})
	def.Quota.MaxOutputBytes = 128
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	started := time.Now()
	result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "flood"})
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Fatalf("output budget took %s, host process was not terminated", elapsed)
	}
	if CodeOf(err) != CodeDenied || !containsDenial(result.Denials, DenialQuotaExceeded) || !result.Truncated {
		t.Fatalf("output budget: err=%v result=%+v", err, result)
	}
}
