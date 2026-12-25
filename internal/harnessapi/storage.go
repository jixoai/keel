package harnessapi

// /v1/storage/* handlers. Every route is super-admin only: the mount topology is
// deployment infrastructure, not a tenant surface. A missing seam answers 503 and
// the capability flags say so, so a client does not offer a dead control.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/auth"
)

// Storage error codes on the wire.
const (
	storageCodeNotConfigured = "storage_not_configured"
	storageCodeForbidden     = "storage_forbidden"
	storageCodeNotFound      = "mount_not_found"
	storageCodeBadRequest    = "storage_bad_request"
	storageCodeCoreImmutable = "core_immutable"
	storageCodeConflict      = "revision_conflict"
	storageCodeProbeFailed   = "storage_probe_failed"
)

// storageActor and storagePrincipal resolve the super-admin caller. It returns
// ok=false after writing the refusal, so a handler returns immediately.
func (s *Server) storageCaller(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	if s.cfg.Storage == nil {
		writeIdentityError(w, http.StatusServiceUnavailable, storageCodeNotConfigured,
			"storage management is not wired in this deployment")
		return auth.Principal{}, false
	}
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		writeIdentityError(w, http.StatusUnauthorized, "unauthorized", "authentication is required")
		return auth.Principal{}, false
	}
	if !principal.IsSuperAdmin {
		// The mount topology is deployment-wide; a tenant grant cannot reach it.
		// A machine credential can never be super admin either, so this one gate
		// covers both.
		if s.cfg.Access != nil {
			s.cfg.Access.Denied(r.Context(), access.Principal{
				TenantID: principal.TenantID, AccountID: principal.AccountID, BotID: principal.BotID,
			}, access.Decision{
				Allow: false, Reason: access.ReasonMissingGrant, Key: access.KeyAccountManage,
				Detail: "storage topology is super-admin only",
			}, access.Resource{TenantID: principal.TenantID, Type: "storage"})
		}
		writeIdentityError(w, http.StatusForbidden, storageCodeForbidden,
			"storage management requires the deployment super admin")
		return auth.Principal{}, false
	}
	return principal, true
}

// --- handlers --------------------------------------------------------------

func (s *Server) storageEngines(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.storageCaller(w, r); !ok {
		return
	}
	response := StorageEnginesResponse{Engines: storageEngineViews(s.cfg.Storage.Engines())}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) storageMounts(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.storageCaller(w, r); !ok {
		return
	}
	set := s.cfg.Storage.Bindings()
	writeJSON(w, http.StatusOK, StorageMountsResponse{
		CoreMount: storageCoreMount(s.cfg.Storage.Mounts()),
		Revision:  set.Revision,
		Mounts:    storageMountsSorted(s.cfg.Storage.Mounts()),
	})
}

func (s *Server) storageMount(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.storageCaller(w, r); !ok {
		return
	}
	name := r.PathValue("name")
	mount, ok := s.cfg.Storage.Mount(name)
	if !ok {
		writeIdentityError(w, http.StatusNotFound, storageCodeNotFound, "mount "+name+" is not declared")
		return
	}
	// A GET reports the last observation; it does not re-probe. A client that
	// wants a fresh check calls the probe route.
	if mount.Health == "" {
		mount.Health = "unchecked"
	}
	writeJSON(w, http.StatusOK, mount)
}

func (s *Server) storageProbeMount(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.storageCaller(w, r); !ok {
		return
	}
	name := r.PathValue("name")
	if _, declared := s.cfg.Storage.Mount(name); !declared {
		writeIdentityError(w, http.StatusNotFound, storageCodeNotFound, "mount "+name+" is not declared")
		return
	}
	mount, err := s.cfg.Storage.Probe(r.Context(), name)
	response := StorageProbeResponse{Mount: mount}
	if err != nil {
		// The mount was found and probed; the check failed. 503 keeps "not
		// configured" (also 503) distinguishable by the code field, and the
		// body still carries the redacted mount.
		response.Error = err.Error()
		response.Code = storageCodeProbeFailed
		writeJSON(w, http.StatusServiceUnavailable, response)
		return
	}
	if response.Mount.Health == "" {
		response.Mount.Health = "healthy"
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) storageBindings(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.storageCaller(w, r); !ok {
		return
	}
	writeJSON(w, http.StatusOK, storageBindingsView(s.cfg.Storage.Bindings()))
}

func (s *Server) storagePutBindings(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.storageCaller(w, r)
	if !ok {
		return
	}
	var body StorageBindingsWriteRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		writeIdentityError(w, http.StatusBadRequest, storageCodeBadRequest, "invalid request body: "+err.Error())
		return
	}
	if len(body.Bindings) == 0 {
		writeIdentityError(w, http.StatusBadRequest, storageCodeBadRequest, "bindings must name at least one scope")
		return
	}
	actor := storageActorName(principal)
	revision, err := s.cfg.Storage.PutBindings(r.Context(), body.Bindings, body.ExpectedRevision, actor)
	if err != nil {
		s.writeStorageWriteError(w, err)
		return
	}
	// The seam refreshed its own snapshot on success; re-read it so the response
	// carries the committed matrix, not the request. The rows are sorted like
	// GET so a client can compare the two bodies.
	set := s.cfg.Storage.Bindings()
	if err := s.auditStorageBindings(r.Context(), principal, revision); err != nil {
		// The binding write already committed; a missing super-admin audit row
		// is reported to the caller rather than logged as a warning (the same
		// rule the account/bot writes follow). The registry's own storage_audit
		// batch row is already persisted.
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	rows := append([]StorageBindingView(nil), set.Bindings...)
	sortBindingsByScope(rows)
	writeJSON(w, http.StatusOK, StorageBindingsWriteResponse{
		Revision:        revision,
		RestartRequired: true,
		Bindings:        rows,
	})
}

// writeStorageWriteError maps the registry/manager taxonomy to HTTP. The
// sentinels are stable across dialects; a message never carries a secret.
func (s *Server) writeStorageWriteError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrStorageCoreImmutable):
		writeIdentityError(w, http.StatusBadRequest, storageCodeCoreImmutable,
			"core is fixed by storage.core_mount and cannot be rebound")
	case errors.Is(err, ErrStorageRevisionConflict):
		writeIdentityError(w, http.StatusConflict, storageCodeConflict,
			"the binding revision moved; re-read bindings and retry")
	case errors.Is(err, ErrStorageInvalidScope):
		writeIdentityError(w, http.StatusBadRequest, storageCodeBadRequest, err.Error())
	case errors.Is(err, ErrStorageInvalidMountName), errors.Is(err, ErrStorageNoBindings):
		writeIdentityError(w, http.StatusBadRequest, storageCodeBadRequest, err.Error())
	case errors.Is(err, ErrStorageUndeclaredMount):
		// A target the config does not declare is a caller error, not a
		// server failure: the message names the scope and the mount.
		writeIdentityError(w, http.StatusBadRequest, storageCodeBadRequest, err.Error())
	default:
		writeIdentityError(w, http.StatusInternalServerError, "storage_write_failed", "the binding write failed")
	}
}

// auditStorageBindings records the super-admin action through the edge bridge.
// The registry already wrote its own storage_audit batch row; this is the
// deployment-level audit trail. A nil bridge is a no-op (a host that serves no
// access surface has no super-admin trail to write).
func (s *Server) auditStorageBindings(ctx context.Context, principal auth.Principal, revision int64) error {
	if s.cfg.Access == nil {
		return nil
	}
	return s.cfg.Access.AuditSuperAdmin(ctx, access.Principal{
		TenantID: principal.TenantID, AccountID: principal.AccountID, IsSuperAdmin: principal.IsSuperAdmin,
	}, "storage.bindings.put", map[string]any{"revision": revision})
}

// storageActorName is the audit actor for a principal: a stable, non-secret
// identifier (never a token).
func storageActorName(principal auth.Principal) string {
	if principal.AccountID != uuid.Nil {
		return "account:" + principal.AccountID.String()
	}
	if principal.BotID != "" {
		return "bot:" + principal.BotID
	}
	return "unknown"
}

// storageCoreMount finds the core flag from the projection. The seam's Mounts
// list is the only source; the first Core entry wins.
func storageCoreMount(mounts []StorageMount) string {
	for _, mount := range mounts {
		if mount.Core {
			return mount.Name
		}
	}
	return ""
}

// storageMountsSorted returns the mounts in name order so the response is stable.
func storageMountsSorted(mounts []StorageMount) []StorageMount {
	out := append([]StorageMount(nil), mounts...)
	sortMountsByName(out)
	return out
}

// sortMountsByName sorts the projection.
func sortMountsByName(mounts []StorageMount) {
	for i := 1; i < len(mounts); i++ {
		for j := i; j > 0 && mounts[j].Name < mounts[j-1].Name; j-- {
			mounts[j], mounts[j-1] = mounts[j-1], mounts[j]
		}
	}
}
