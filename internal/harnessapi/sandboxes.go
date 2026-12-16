package harnessapi

// The sandbox HTTP surface (change keel-sandbox, slices 1 and 1c): the tenant
// read projection plus the sandbox.run execution route. Definitions themselves
// are written by the model-facing `sandbox` tool over the same service; the
// settings write surface arrives with the settings slice.
//
// The read route is gated by `sandbox.read`; the run route is gated by
// `sandbox.run` in the matrix and re-checked by the handler. A deployment
// without a sandbox service answers 501, never an empty list that looks like
// "no sandboxes exist".

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/logsafe"
	"github.com/jixoai/keel/internal/sandbox"
)

// SandboxLister is the read seam the route drives. *sandbox.Service satisfies
// it verbatim; a test can substitute a fake.
type SandboxLister interface {
	List(ctx context.Context, tenantID uuid.UUID) ([]sandbox.Summary, error)
}

// SandboxRunner is the execution seam behind POST /v1/sandboxes/{ref}/runs.
// *sandbox.Service satisfies it verbatim. The route is gated by sandbox.run in
// the accessgate matrix and the handler re-checks the same key.
type SandboxRunner interface {
	Run(ctx context.Context, caller sandbox.Caller, ref string, req sandbox.RunRequest) (sandbox.RunResult, error)
}

// sandboxesResponse is the GET /v1/sandboxes body. The policy block states the
// deployment facts a settings page must not guess: whether host devices are
// possible at all, and what the definition bounds are.
type sandboxesResponse struct {
	Sandboxes []sandbox.Summary `json:"sandboxes"`
	Policy    sandboxPolicyWire `json:"policy"`
}

type sandboxPolicyWire struct {
	// HostDevices is false when the deployment configures no host roots; a
	// settings page must then offer only virtual sandboxes.
	HostDevices bool `json:"hostDevices"`
	// HostCommands is true when the deployment resolved mapped host commands.
	HostCommands bool `json:"hostCommands"`
	// WritableDevices is always false in the virtual slice.
	WritableDevices bool `json:"writableDevices"`
	// Execution states where a sandbox run happens: the gbash virtual shell.
	Execution string `json:"execution"`
	// Guardian states the decision default.
	Guardian string `json:"guardian"`
}

func (s *Server) sandboxesRoutes() {
	s.mux.HandleFunc("GET /v1/sandboxes", s.listSandboxes)
	s.mux.HandleFunc("POST /v1/sandboxes/{ref}/runs", s.runSandbox)
}

func (s *Server) listSandboxes(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.Sandboxes == nil {
		notWired(w, "the sandbox service is not wired in this deployment")
		return
	}
	summaries, err := s.cfg.Sandboxes.List(r.Context(), tenantID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if summaries == nil {
		summaries = []sandbox.Summary{}
	}
	writeJSON(w, http.StatusOK, sandboxesResponse{
		Sandboxes: summaries,
		Policy: sandboxPolicyWire{
			HostDevices:     s.cfg.SandboxHostDevices,
			HostCommands:    s.cfg.SandboxHostCommands,
			WritableDevices: false,
			Execution:       "virtual",
			Guardian:        "deny_by_default",
		},
	})
}

type sandboxRunRequestWire struct {
	Command   string `json:"command"`
	TimeoutMS int64  `json:"timeoutMs,omitempty"`
}

// runSandbox executes one command in a definition the authenticated principal
// owns. The caller identity is the principal (never model or body input), and
// the route fails closed on a missing sandbox.run even though the matrix also
// declares it.
func (s *Server) runSandbox(w http.ResponseWriter, r *http.Request) {
	principal, tenantID, ok := s.requireKey(w, r, access.KeySandboxRun)
	if !ok {
		return
	}
	if s.cfg.SandboxRunner == nil {
		notWired(w, "the sandbox service is not wired in this deployment")
		return
	}
	ref := strings.TrimSpace(r.PathValue("ref"))
	if ref == "" {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "sandbox ref is required")
		return
	}
	var body sandboxRunRequestWire
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	caller := sandbox.Caller{
		TenantID:  tenantID,
		AccountID: principal.AccountID,
		BotID:     principal.BotID,
	}
	result, err := s.cfg.SandboxRunner.Run(r.Context(), caller, ref, sandbox.RunRequest{
		Command:   body.Command,
		TimeoutMS: body.TimeoutMS,
	})
	if err != nil {
		writeSandboxRunError(w, err, result)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": result})
}

func writeSandboxRunError(w http.ResponseWriter, err error, result sandbox.RunResult) {
	status := http.StatusInternalServerError
	code := "sandbox_error"
	message := err.Error()
	var typed *sandbox.Error
	if errors.As(err, &typed) {
		code = string(typed.Code)
		message = typed.Message
		switch typed.Code {
		case sandbox.CodeInvalid:
			status = http.StatusBadRequest
		case sandbox.CodeNotFound:
			status = http.StatusNotFound
		case sandbox.CodeNotOwner, sandbox.CodeDenied, sandbox.CodeNotApproved:
			status = http.StatusForbidden
		case sandbox.CodeQuotaExceeded:
			status = http.StatusTooManyRequests
		case sandbox.CodeTimeout:
			status = http.StatusGatewayTimeout
		case sandbox.CodeUnsupported:
			status = http.StatusNotImplemented
		case sandbox.CodeHostRootDenied, sandbox.CodeHostCommandDenied:
			status = http.StatusBadRequest
		case sandbox.CodeProtectionUnavailable:
			// The tenant's host-protection set could not be evaluated; the run
			// is refused rather than executed without its inherited rules.
			status = http.StatusServiceUnavailable
		}
	}
	body := map[string]any{"error": logsafe.Redact(message), "code": code}
	if typed != nil && len(typed.Denials) > 0 {
		body["denials"] = typed.Denials
	}
	if result.SandboxID != uuid.Nil || result.Sandbox != "" {
		body["run"] = result
	}
	writeJSON(w, status, body)
}
