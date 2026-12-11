package harnessapi

// The sandbox read surface (change keel-sandbox, slice 1). It is deliberately
// read-only: definitions are written by the model-facing `sandbox` tool over the
// same service, and the settings write surface arrives with the settings slice.
//
// The permission gate is the route matrix (`sandbox.read`); the handler only
// reads the tenant-scoped projection. A deployment without a sandbox service
// answers 501, never an empty list that looks like "no sandboxes exist".

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/sandbox"
)

// SandboxLister is the read seam the route drives. *sandbox.Service satisfies
// it verbatim; a test can substitute a fake.
type SandboxLister interface {
	List(ctx context.Context, tenantID uuid.UUID) ([]sandbox.Summary, error)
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
	// WritableDevices is always false in the virtual slice.
	WritableDevices bool `json:"writableDevices"`
	// Execution states where a sandbox run happens: the gbash virtual shell.
	Execution string `json:"execution"`
	// Guardian states the decision default.
	Guardian string `json:"guardian"`
}

func (s *Server) sandboxesRoutes() {
	s.mux.HandleFunc("GET /v1/sandboxes", s.listSandboxes)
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
			WritableDevices: false,
			Execution:       "virtual",
			Guardian:        "deny_by_default",
		},
	})
}
