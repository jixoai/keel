package main

// Session bash host-exec assembly wiring (change keel-bash-host-exec, #621;
// Slice S2, tasks 2.5, 2.7, 2.8). cmd/keel is the assembly layer: it builds the
// host-exec session builder from the deployment sandbox catalog (host
// executable roots + forbidden roots), the store-backed policy source, the
// session-ownership principal resolver, the host command runner and the
// guardian transport, then hands the builder to jobqueue as the one
// per-session SessionOptions seam.
//
// No new KEEL_BASH_HOST_* env var exists (Owner ruling): the deployment host
// executable roots are the existing sandbox catalog (KEEL_SANDBOX_HOST_PATH,
// default process PATH); openness is governed by `shell.host_exec` policies.

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/approval"
	"github.com/jixoai/keel/internal/bashbridge"
	"github.com/jixoai/keel/internal/execpolicy"
	"github.com/jixoai/keel/internal/hostcmd"
	"github.com/jixoai/keel/internal/hostexec"
	"github.com/jixoai/keel/internal/hostexecguardian"
	"github.com/jixoai/keel/internal/sandbox"
	"github.com/jixoai/keel/internal/store"
)

// hostExecStack is the boot-order holder for the session builder: the bash job
// manager is created before the sandbox catalog, so the jobqueue session
// builder resolves the builder through this holder. Until it is set (before any
// run can execute), SessionOptions is the zero value (virtual shell only).
type hostExecStack struct {
	mu      sync.RWMutex
	builder *hostexec.Builder
}

func (h *hostExecStack) set(builder *hostexec.Builder) {
	h.mu.Lock()
	h.builder = builder
	h.mu.Unlock()
}

func (h *hostExecStack) sessionOptions(ctx context.Context, tenantID, sessionID uuid.UUID) (bashbridge.SessionOptions, error) {
	h.mu.RLock()
	builder := h.builder
	h.mu.RUnlock()
	if builder == nil {
		return bashbridge.SessionOptions{}, nil
	}
	return builder.SessionOptions(ctx, tenantID, sessionID)
}

// hostExecPolicySource adapts *store.Store to hostexec.PolicySource. Reads are
// tenant-scoped by the store; a store error fails the command closed.
type hostExecPolicySource struct {
	store *store.Store
}

func (s hostExecPolicySource) GetPermissionPolicy(ctx context.Context, tenantID uuid.UUID, kind string, subject access.PolicySubject) (access.PermissionPolicy, bool, error) {
	if s.store == nil || tenantID == uuid.Nil {
		// No tenant (the no-auth dev deployment): no policy rows exist, so the
		// deployment default (all-open) applies; the store refuses a nil tenant.
		return access.PermissionPolicy{}, false, nil
	}
	record, found, err := s.store.GetPermissionPolicy(ctx, tenantID, kind, subject.Kind, subject.ID)
	if err != nil || !found {
		return access.PermissionPolicy{}, found, err
	}
	return access.PermissionPolicy{
		ID: record.ID, TenantID: record.TenantID, Kind: record.Kind,
		Subject: access.PolicySubject{Kind: record.SubjectKind, ID: record.SubjectID},
		Default: record.Policy.Default, Rules: append([]execpolicy.Rule(nil), record.Policy.Rules...),
		Revision: record.Revision, CreatedBy: record.CreatedBy, UpdatedBy: record.UpdatedBy,
		UpdatedReason: record.UpdatedReason, CreatedAt: record.CreatedAt, UpdatedAt: record.UpdatedAt,
	}, true, nil
}

// hostExecPrincipals resolves the session's policy chain from durable
// ownership: session → bot (BotID) → account (AccountID) → tenant. A missing
// session row leaves the chain at tenant scope.
type hostExecPrincipals struct {
	store *store.Store
}

func (p hostExecPrincipals) SessionPrincipal(ctx context.Context, tenantID, sessionID uuid.UUID) (hostexec.SessionPrincipal, bool, error) {
	if p.store == nil || tenantID == uuid.Nil || sessionID == uuid.Nil {
		return hostexec.SessionPrincipal{}, false, nil
	}
	ownership, err := p.store.GetSessionOwnership(ctx, tenantID, sessionID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return hostexec.SessionPrincipal{}, false, nil
		}
		return hostexec.SessionPrincipal{}, false, err
	}
	accountID := ownership.AccountID
	if accountID == uuid.Nil {
		owner, found, ownerErr := p.store.SessionOwnerAccount(ctx, tenantID, sessionID)
		if ownerErr != nil && !errors.Is(ownerErr, store.ErrNotFound) {
			return hostexec.SessionPrincipal{}, false, ownerErr
		}
		if found {
			accountID = owner
		}
	}
	return hostexec.SessionPrincipal{
		TenantID: tenantID, SessionID: sessionID,
		BotID: ownership.BotID, AccountID: accountID,
	}, true, nil
}

// hostExecAuditSink logs the tenant-safe structured audit events (sandbox
// plane convention: the logger's "session audit" record). Tenant-facing fields
// never include an absolute host path or an ENV value; operator records may.
type hostExecAuditSink struct {
	logger *slog.Logger
}

func newHostExecAuditSink(logger *slog.Logger) *hostExecAuditSink {
	if logger == nil {
		logger = slog.Default()
	}
	return &hostExecAuditSink{logger: logger}
}

// event renders one hostexec.Event as a structured log record.
func (s *hostExecAuditSink) event(ev hostexec.Event) {
	args := []any{
		"event", ev.Event,
		"tenant_id", ev.TenantID,
		"session_id", ev.SessionID,
		"job_id", ev.JobID,
		"call_id", ev.CallID,
		"command", ev.Subject,
		"resolved", ev.Resolved,
		"kind", ev.Kind,
		"scope_kind", ev.ScopeKind,
		"scope_id", ev.ScopeID,
		"rule", ev.Rule,
		"mode", ev.Mode,
		"reason", ev.Reason,
	}
	if ev.Event == hostexec.EventHostCommand {
		args = append(args, "exit_code", ev.ExitCode, "duration_ms", ev.Duration.Milliseconds(),
			"timed_out", ev.TimedOut, "canceled", ev.Canceled, "truncated", ev.Truncated)
	}
	if ev.Error != "" {
		args = append(args, "error", ev.Error)
	}
	if ev.RequestID != "" {
		args = append(args, "request_id", ev.RequestID, "decision", ev.Decision,
			"decided_by", ev.DecidedBy, "deadline", ev.Deadline)
	}
	if ev.Detail != "" {
		args = append(args, "detail", ev.Detail)
	}
	s.logger.Info("session audit", args...)
}

// hostCommandAudit renders one hostcmd tenant-safe event (session.host_command)
// as a session audit record.
func (s *hostExecAuditSink) hostCommandAudit(ev hostcmd.AuditEvent) {
	s.event(hostexec.Event{
		Event: ev.Event, TenantID: ev.TenantID, SessionID: ev.SessionID,
		JobID: ev.JobID, CallID: ev.CallID, Subject: ev.Command, Resolved: ev.Resolved,
		Kind: "command", ScopeKind: ev.ScopeKind, ScopeID: ev.ScopeID,
		Rule: ev.Rule, Mode: ev.Mode, ExitCode: ev.ExitCode, Duration: ev.Duration,
		Canceled: ev.Canceled, TimedOut: ev.TimedOut, Truncated: ev.Truncated, Error: ev.Error,
	})
}

// operatorAudit renders the operator-only companion, which may carry the
// absolute host executable path (sandbox operator convention).
func (s *hostExecAuditSink) operatorAudit(ev hostcmd.OperatorAuditEvent) {
	args := []any{
		"event", ev.Event,
		"tenant_id", ev.TenantID,
		"session_id", ev.SessionID,
		"job_id", ev.JobID,
		"call_id", ev.CallID,
		"command", ev.Command,
		"resolved", ev.Resolved,
		"host_path", ev.HostPath,
		"exit_code", ev.ExitCode,
		"duration_ms", ev.Duration.Milliseconds(),
		"canceled", ev.Canceled,
		"truncated", ev.Truncated,
	}
	if ev.Error != "" {
		args = append(args, "error", ev.Error)
	}
	s.logger.Info("session hostcmd operator", args...)
}

// newHostExecStack builds the session builder and the guardian transport for
// the serving deployment.
//
// Roots: the same deployment host executable roots and forbidden roots the
// sandbox catalog resolved (sandboxService.HostExecutableRoots()/ForbiddenRoots()).
// On a platform where host commands are unsupported the runner still refuses
// typed unsupported; the virtual shell and the command view stay available.
func newHostExecStack(st *store.Store, sandboxService *sandbox.Service, guardian *hostexecguardian.Transport, log *slog.Logger) (*hostexec.Builder, error) {
	var resolver hostcmd.Resolver
	if sandboxService != nil {
		resolver = hostcmd.NewResolver(sandboxService.HostExecutableRoots(), sandboxService.ForbiddenRoots())
	}
	sink := newHostExecAuditSink(log)
	runner := hostcmd.NewRunner(hostcmd.RunnerOptions{
		Resolver:      resolver,
		Audit:         sink.hostCommandAudit,
		OperatorAudit: sink.operatorAudit,
	})
	builder := hostexec.NewBuilder(hostexec.SessionBuilderOptions{
		Source:     hostExecPolicySource{store: st},
		Principals: hostExecPrincipals{store: st},
		Resolver:   resolver,
		Runner:     runner,
		Guardian:   guardian,
		Audit:      sink.event,
		// ExtraCommands / JobBase belong to slice 1b and the job-command bridge
		// configuration; the job commands are registered by the bridge itself.
	})
	return builder, nil
}

// hostExecGuardianAnswerGate adapts the sandbox service and the host-exec
// guardian transport to the harnessapi GuardianAnswerGateByKind seam: the
// answer route dispatches by the pending decision's kind. Sandbox guardians
// keep the sandbox owner rule; bash host-exec guardians check the declaring
// policy subject's authority and exact parent session.
type hostExecGuardianAnswerGate struct {
	sandbox  *sandbox.Service
	hostExec *hostexecguardian.Transport
}

func (g hostExecGuardianAnswerGate) AuthorizeGuardianAnswer(ctx context.Context, tenantID, sessionID, decisionID uuid.UUID, caller sandbox.Caller) (time.Time, error) {
	if g.sandbox == nil {
		return time.Time{}, errors.New("sandbox guardian answers are not wired")
	}
	return g.sandbox.AuthorizeGuardianAnswer(ctx, tenantID, sessionID, decisionID, caller)
}

// BashHostExecGuardian reports whether decisionID is a pending host-exec
// guardian decision (so the route dispatches it to the host-exec gate instead
// of the sandbox owner rule).
func (g hostExecGuardianAnswerGate) BashHostExecGuardian(decisionID uuid.UUID) bool {
	if g.hostExec == nil {
		return false
	}
	return g.hostExec.PendingDecisionKind(decisionID)
}

func (g hostExecGuardianAnswerGate) AuthorizeGuardianAnswerKind(ctx context.Context, kind string, tenantID, sessionID, decisionID uuid.UUID, caller sandbox.Caller) (time.Time, error) {
	if kind == approval.KindHostExecGuardian {
		if g.hostExec == nil {
			return time.Time{}, hostexec.ErrGuardianUnavailable
		}
		return g.hostExec.AuthorizeAnswer(ctx, tenantID, sessionID, decisionID, hostexec.Caller{
			TenantID: caller.TenantID, AccountID: caller.AccountID, BotID: caller.BotID, SessionID: caller.SessionID,
		})
	}
	return g.AuthorizeGuardianAnswer(ctx, tenantID, sessionID, decisionID, caller)
}

// hostExecShellCaller resolves the decide action's caller identity from the
// session ownership through the shared access bridge.
func hostExecShellCaller(accessBridge trustedAccessBridge) func(ctx context.Context, tenantID, sessionID uuid.UUID) (hostexec.Caller, error) {
	return func(ctx context.Context, tenantID, sessionID uuid.UUID) (hostexec.Caller, error) {
		if accessBridge == nil {
			return hostexec.Caller{}, errors.New("the access bridge is not wired")
		}
		principal, err := accessBridge.SessionPrincipal(ctx, tenantID, sessionID)
		if err != nil {
			return hostexec.Caller{}, err
		}
		return hostexec.Caller{
			TenantID: principal.TenantID, AccountID: principal.AccountID,
			BotID: principal.BotID, SessionID: sessionID,
		}, nil
	}
}

var _ hostexec.PolicySource = hostExecPolicySource{}
var _ hostexec.PrincipalResolver = hostExecPrincipals{}
