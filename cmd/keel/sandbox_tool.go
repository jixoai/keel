package main

// The sandbox tool backend (change keel-sandbox). It is the product-layer
// adapter between the model-facing `sandbox` tool and internal/sandbox: the
// caller identity comes from the session principal, never from model input, and
// every failure is a typed tool result the model can read.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/bashbridge"
	"github.com/jixoai/keel/internal/sandbox"
	"github.com/jixoai/keel/internal/sandboxguardian"
	"github.com/jixoai/keel/internal/toolsurface"
)

type sandboxToolBackend struct {
	service  *sandbox.Service
	access   *accesswire.Bridge
	guardian *sandboxguardian.Transport
	log      *slog.Logger
}

var _ toolsurface.SandboxBackend = (*sandboxToolBackend)(nil)

func newSandboxToolBackend(service *sandbox.Service, access *accesswire.Bridge, guardian *sandboxguardian.Transport, log *slog.Logger) *sandboxToolBackend {
	if log == nil {
		log = slog.Default()
	}
	return &sandboxToolBackend{service: service, access: access, guardian: guardian, log: log}
}

// sandboxToolInput is the tool's argument document. A create/update call carries
// the definition fields; a run/delete call carries the sandbox reference; a
// decide call carries the guardian request id and the answer.
type sandboxToolInput struct {
	Sandbox           string                `json:"sandbox"`
	Name              string                `json:"name"`
	Kind              string                `json:"kind"`
	Mounts            []sandbox.Mount       `json:"mounts"`
	Files             sandbox.FilePolicy    `json:"files"`
	Commands          sandbox.CommandPolicy `json:"commands"`
	Env               map[string]string     `json:"env"`
	Quota             sandbox.Quota         `json:"quota"`
	GuardianTimeoutMS int64                 `json:"guardianTimeoutMs"`
	Command           string                `json:"command"`
	TimeoutMS         int64                 `json:"timeoutMs"`
	RequestID         string                `json:"requestId"`
	Decision          string                `json:"decision"`
	Reason            string                `json:"reason"`
}

// There is deliberately no approvalToken field: the model-facing tool must not
// be able to supply its own consent for a loosening update. Approval is the
// operator surface's job (sandbox.Approver), and with none wired every loosening
// is refused. The tool can therefore only narrow or keep a definition.

func (in sandboxToolInput) definition() sandbox.Definition {
	return sandbox.Definition{
		Name:              strings.TrimSpace(in.Name),
		Kind:              sandbox.Kind(strings.TrimSpace(in.Kind)),
		Mounts:            in.Mounts,
		Files:             in.Files,
		Commands:          in.Commands,
		Env:               in.Env,
		Quota:             in.Quota,
		GuardianTimeoutMS: in.GuardianTimeoutMS,
	}
}

func (b *sandboxToolBackend) Invoke(ctx context.Context, action string, raw json.RawMessage) (agentcore.AgentToolResult, error) {
	if b == nil || b.service == nil {
		return sandboxRefusal(toolsurface.CodeNotWired, "the sandbox service is not configured", nil)
	}
	scope, ok := agentcore.ToolRunScopeFromContext(ctx)
	if !ok {
		return sandboxRefusal(toolsurface.CodeRunScopeMissing, "the sandbox tool needs the run's tenant and session scope", nil)
	}
	tenantID, err := uuid.Parse(strings.TrimSpace(scope.TenantID))
	if err != nil {
		return sandboxRefusal(toolsurface.CodeRunScopeMissing, "the run scope has an invalid tenant id", nil)
	}
	sessionID, err := uuid.Parse(strings.TrimSpace(scope.SessionID))
	if err != nil {
		return sandboxRefusal(toolsurface.CodeRunScopeMissing, "the run scope has an invalid session id", nil)
	}
	caller := sandbox.Caller{TenantID: tenantID, SessionID: sessionID}
	if b.access != nil {
		principal, principalErr := b.access.SessionPrincipal(ctx, tenantID, sessionID)
		if principalErr != nil {
			return sandboxRefusal(toolsurface.CodePermissionDenied, "the session has no usable Bot/account identity", nil)
		}
		caller.AccountID = principal.AccountID
		caller.BotID = principal.BotID
	}
	var input sandboxToolInput
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &input); err != nil {
			return sandboxRefusal(toolsurface.CodeInvalidArguments, "arguments are not valid JSON: "+err.Error(), nil)
		}
	}

	switch action {
	case toolsurface.ActionList:
		summaries, err := b.service.List(ctx, tenantID)
		if err != nil {
			return sandboxErrorResult(err, nil)
		}
		return sandboxJSONResult(map[string]any{"sandboxes": summaries})
	case toolsurface.ActionCreate:
		created, err := b.service.Create(ctx, caller, input.definition())
		if err != nil {
			return sandboxErrorResult(err, nil)
		}
		return sandboxJSONResult(created)
	case toolsurface.ActionUpdate:
		ref := strings.TrimSpace(input.Sandbox)
		if ref == "" {
			ref = strings.TrimSpace(input.Name)
		}
		// No approval token is forwarded from model input: a self-supplied token is
		// not consent. A loosening therefore fails closed through the service.
		updated, err := b.service.Update(ctx, caller, ref, sandbox.UpdateRequest{
			Definition: input.definition(),
		})
		if err != nil {
			return sandboxErrorResult(err, nil)
		}
		return sandboxJSONResult(updated)
	case toolsurface.ActionDelete:
		ref := strings.TrimSpace(input.Sandbox)
		if ref == "" {
			return sandboxRefusal(toolsurface.CodeInvalidArguments, "delete needs the sandbox name or id", nil)
		}
		// No approval token is forwarded from model input: the model-facing tool
		// can only delete an unprotected definition. A protected one fails closed
		// and needs the operator surface (sandbox.Service.DeleteWithRequest).
		if err := b.service.Delete(ctx, caller, ref); err != nil {
			return sandboxErrorResult(err, nil)
		}
		return sandboxJSONResult(map[string]any{"deleted": true, "sandbox": ref})
	case toolsurface.ActionRun:
		ref := strings.TrimSpace(input.Sandbox)
		if ref == "" {
			return sandboxRefusal(toolsurface.CodeInvalidArguments, "run needs the sandbox name or id", nil)
		}
		result, err := b.service.Run(ctx, caller, ref, sandbox.RunRequest{
			Command:   input.Command,
			TimeoutMS: input.TimeoutMS,
		})
		if err != nil {
			extras := map[string]any{
				"sandbox":   ref,
				"exitCode":  result.ExitCode,
				"stdout":    result.Stdout,
				"stderr":    result.Stderr,
				"timedOut":  result.TimedOut,
				"truncated": result.Truncated,
				"denials":   result.Denials,
			}
			if result.SandboxID != uuid.Nil {
				extras["sandboxId"] = result.SandboxID.String()
			}
			return sandboxErrorResult(err, extras)
		}
		return sandboxJSONResult(result)
	case toolsurface.ActionDecide:
		requestID := strings.TrimSpace(input.RequestID)
		if requestID == "" {
			return sandboxRefusal(toolsurface.CodeInvalidArguments, "decide needs the guardian requestId", nil)
		}
		decision := strings.TrimSpace(input.Decision)
		if decision != sandboxguardian.AllowOption && decision != sandboxguardian.DenyOption {
			return sandboxRefusal(toolsurface.CodeInvalidArguments, `decide needs decision "allow" or "deny"`, nil)
		}
		if b.guardian == nil {
			return sandboxRefusal(toolsurface.CodeNotWired, "the guardian decision transport is not configured", nil)
		}
		answer, err := b.guardian.Answer(ctx, caller, requestID, decision, input.Reason)
		if err != nil {
			return sandboxGuardianErrorResult(err, map[string]any{"requestId": requestID})
		}
		return sandboxJSONResult(map[string]any{
			"requestId": requestID,
			"decision":  decision,
			"decidedBy": answer.DecidedBy,
		})
	}
	return toolsurface.ErrorResult(toolsurface.CodeUnknownAction, toolsurface.Sandbox,
		"unknown action "+action, map[string]any{
			"availableActions": []string{toolsurface.ActionList, toolsurface.ActionCreate, toolsurface.ActionUpdate, toolsurface.ActionDelete, toolsurface.ActionRun, toolsurface.ActionDecide},
		})
}

func sandboxRefusal(code, message string, extra map[string]any) (agentcore.AgentToolResult, error) {
	return toolsurface.ErrorResult(code, toolsurface.Sandbox, message, extra)
}

// sandboxGuardianErrorResult maps the guardian transport's refusals onto the
// tool vocabulary. The distinctions are the model's: an unknown request is not
// a permission failure, and a settled request is a conflict, while a caller
// outside the owning parent session is a permission refusal.
func sandboxGuardianErrorResult(err error, extra map[string]any) (agentcore.AgentToolResult, error) {
	switch {
	case errors.Is(err, sandboxguardian.ErrRequestNotFound):
		return toolsurface.ErrorResult(toolsurface.CodeNotFound, toolsurface.Sandbox, err.Error(), extra)
	case errors.Is(err, sandboxguardian.ErrNotOwner), errors.Is(err, sandboxguardian.ErrNotParent):
		return toolsurface.ErrorResult(toolsurface.CodePermissionDenied, toolsurface.Sandbox, err.Error(), extra)
	case errors.Is(err, sandboxguardian.ErrStale):
		return toolsurface.ErrorResult(toolsurface.CodeConflict, toolsurface.Sandbox, err.Error(), extra)
	case errors.Is(err, sandboxguardian.ErrInvalidDecision):
		return toolsurface.ErrorResult(toolsurface.CodeInvalidArguments, toolsurface.Sandbox, err.Error(), extra)
	case errors.Is(err, sandboxguardian.ErrNotBound):
		return toolsurface.ErrorResult(toolsurface.CodeNotWired, toolsurface.Sandbox, err.Error(), extra)
	case errors.Is(err, sandbox.ErrGuardianTimeout), errors.Is(err, sandbox.ErrGuardianUnavailable):
		return toolsurface.ErrorResult(string(sandbox.CodeDenied), toolsurface.Sandbox, err.Error(), extra)
	default:
		return toolsurface.ErrorResult(toolsurface.CodeBackendFailed, toolsurface.Sandbox, err.Error(), extra)
	}
}

// sandboxErrorResult maps the sandbox package's typed errors onto the tool's
// error document. The sandbox codes are stable, so they are passed through
// unchanged; an untyped failure is a backend error.
func sandboxErrorResult(err error, extra map[string]any) (agentcore.AgentToolResult, error) {
	var typed *sandbox.Error
	if errors.As(err, &typed) {
		document := map[string]any{}
		for key, value := range extra {
			document[key] = value
		}
		if len(typed.Denials) > 0 {
			document["denials"] = typed.Denials
		}
		return toolsurface.ErrorResult(string(typed.Code), toolsurface.Sandbox, typed.Message, document)
	}
	// A platform without host devices answers "unsupported", never "invalid":
	// the definition is fine, this deployment simply cannot mount host files.
	if errors.Is(err, bashbridge.ErrHostUnsupported) {
		return toolsurface.ErrorResult(string(sandbox.CodeUnsupported), toolsurface.Sandbox,
			"host-backed sandbox devices are unsupported on this platform", extra)
	}
	return toolsurface.ErrorResult(toolsurface.CodeBackendFailed, toolsurface.Sandbox, err.Error(), extra)
}

func sandboxJSONResult(document any) (agentcore.AgentToolResult, error) {
	encoded, err := json.Marshal(document)
	if err != nil {
		return sandboxRefusal(toolsurface.CodeBackendFailed, "encode result: "+err.Error(), nil)
	}
	return agentcore.AgentToolResult{
		Content:           agentcore.ContentList{agentcore.NewTextContent(string(encoded))},
		StructuredContent: document,
	}, nil
}

// sandboxHostRoots parses the deployment's host-root allowlist. An empty list
// means no host sandbox can be created; the default install exposes nothing.
func sandboxHostRoots(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	return strings.Split(raw, ",")
}

// sandboxHostPathDirs parses the deployment's host executable search path. An
// explicit KEEL_SANDBOX_HOST_PATH wins; otherwise the process PATH is the
// resolved direction, so a configured deployment can map the host commands it
// already runs. A default install with no host roots still refuses host
// sandboxes at create.
func sandboxHostPathDirs(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = os.Getenv("PATH")
	}
	if raw == "" {
		return nil
	}
	return filepath.SplitList(raw)
}

// sandboxHostCommandNames is the root sandbox template's command list. The
// explicit KEEL_SANDBOX_HOST_COMMANDS wins; otherwise the small default set is
// resolved against sandboxHostPathDirs and missing names are simply skipped.
// The default deliberately excludes shells and language interpreters; mapping
// one is an explicit operator capability, never a default.
func sandboxHostCommandNames(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = "browser,git"
	}
	parts := strings.Split(raw, ",")
	names := make([]string, 0, len(parts))
	for _, part := range parts {
		if name := strings.TrimSpace(part); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// sandboxForbiddenRoots are paths a host device may never map: the layerfs/CAS
// directory (it holds other sessions' objects), the keel home (secrets,
// configuration, the local database) and the ephemeral layerfs root used when
// KEEL_CAS_DIR is unset (os.TempDir()/keel-layerfs holds the same objects).
func sandboxForbiddenRoots(casDir string) []string {
	roots := make([]string, 0, 3)
	if strings.TrimSpace(casDir) != "" {
		roots = append(roots, casDir)
	}
	if home := keelHome(); home != "" {
		roots = append(roots, home)
	}
	roots = append(roots, filepath.Join(os.TempDir(), "keel-layerfs"))
	return roots
}
