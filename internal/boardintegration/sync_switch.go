package boardintegration

// The tenant-level sync switch (issue #197 P1-5).
//
// `board.sync.enabled` lives in the tenant configuration document, not in the
// board store. board v0.1.0 exposes GET /v1/board/sync/status but no mutation,
// so the mount layer adds POST /v1/board/sync/enabled:
//
//   - auth: board.manage at tenant scope (the same key the sync surface needs);
//   - body: {"enabled": true|false}, strict (no unknown fields, no trailing
//     JSON), so a client cannot smuggle another configuration key through it;
//   - storage: the tenant document via store.SetTenantConfig, which is the
//     existing SQLite/PostgreSQL control-file seam;
//   - idempotent: repeating the current value answers 200 without a write;
//   - effect: the per-request flag reader is invalidated, so the sync routes
//     and workers observe the new state immediately instead of after the TTL.
//
// The route is deliberately exempt from the sync flag gate: a disabled tenant
// must be able to turn sync back on through the same UI.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

// syncSwitchMutation is the response: the effective flags after the write.
// `syncEnabled` is false when the board itself is disabled, because sync is a
// narrowing that cannot escape a disabled board.
type syncSwitchMutation struct {
	SyncEnabled  bool  `json:"syncEnabled"`
	BoardEnabled bool  `json:"boardEnabled"`
	Revision     int64 `json:"revision"`
}

// setSyncEnabledDocument edits only board.sync.enabled, preserving every other
// key in the tenant document (telemetry, quotas, other board fields). It
// returns the original document and changed=false when the stored value
// already matches, so a repeated call is a true no-op.
func setSyncEnabledDocument(document []byte, enabled bool) (updated []byte, flags BoardFlags, changed bool, err error) {
	if len(bytes.TrimSpace(document)) == 0 {
		document = []byte("{}")
	}
	var root map[string]any
	if err := json.Unmarshal(document, &root); err != nil {
		return nil, BoardFlags{}, false, fmt.Errorf("tenant configuration is not valid JSON: %w", err)
	}
	if root == nil {
		root = map[string]any{}
	}
	board, err := documentObject(root, "board")
	if err != nil {
		return nil, BoardFlags{}, false, err
	}
	syncSection, err := documentObject(board, "sync")
	if err != nil {
		return nil, BoardFlags{}, false, err
	}
	current, known := syncSection["enabled"].(bool)
	if known && current == enabled {
		flags, err := ParseBoardFlags(document)
		if err != nil {
			return nil, BoardFlags{}, false, err
		}
		return document, flags, false, nil
	}
	syncSection["enabled"] = enabled
	updated, err = json.Marshal(root)
	if err != nil {
		return nil, BoardFlags{}, false, fmt.Errorf("encode tenant configuration: %w", err)
	}
	flags, err = ParseBoardFlags(updated)
	if err != nil {
		return nil, BoardFlags{}, false, err
	}
	return updated, flags, true, nil
}

// documentObject returns parent[key] as a JSON object, creating an empty one
// when the key is absent. A non-object value is an error: silently replacing
// an operator's malformed section would hide the configuration defect.
func documentObject(parent map[string]any, key string) (map[string]any, error) {
	raw, ok := parent[key]
	if !ok || raw == nil {
		child := map[string]any{}
		parent[key] = child
		return child, nil
	}
	child, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("tenant configuration %q is not an object", key)
	}
	return child, nil
}

// handlesSyncSwitch is split out so the route match is testable without a
// request.
func handlesSyncSwitch(method, path string) bool {
	return method == http.MethodPost && strings.TrimSuffix(path, "/") == "/v1/board/sync/enabled"
}

func (a *syncAdmin) setSyncEnabled(w http.ResponseWriter, r *http.Request, tenantID uuid.UUID) {
	body, ok := readAdminBody(w, r)
	if !ok {
		return
	}
	var request struct {
		Enabled *bool `json:"enabled"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || request.Enabled == nil {
		writeAdminError(w, http.StatusBadRequest, "invalid", `body must be {"enabled": true|false}`)
		return
	}
	if a.store == nil {
		writeAdminError(w, http.StatusServiceUnavailable, "unavailable", "tenant configuration is unavailable")
		return
	}
	record, err := a.store.GetTenantConfig(r.Context(), tenantID)
	if errors.Is(err, store.ErrNoTenant) {
		writeAdminError(w, http.StatusNotFound, "not_found", "no such tenant")
		return
	}
	if err != nil {
		writeAdminError(w, http.StatusServiceUnavailable, "unavailable", "tenant configuration is unavailable")
		return
	}
	updated, flags, changed, err := setSyncEnabledDocument(record.Config, *request.Enabled)
	if err != nil {
		writeAdminError(w, http.StatusInternalServerError, "invalid", err.Error())
		return
	}
	revision := record.Revision
	if changed {
		revision, err = a.store.SetTenantConfig(r.Context(), tenantID, json.RawMessage(updated))
		if err != nil {
			writeAdminError(w, http.StatusServiceUnavailable, "unavailable", "tenant configuration was not written")
			return
		}
	}
	if a.flags != nil {
		// Invalidate on both success paths: a no-op can still follow an
		// out-of-band admin PUT (or another replica's write) that this
		// process's flag cache has not seen yet. Without the drop the client's
		// immediate status read could use the stale value and flip the switch
		// back for one TTL.
		a.flags.Invalidate(tenantID)
	}
	writeAdminJSON(w, http.StatusOK, syncSwitchMutation{
		SyncEnabled:  flags.FullyEnabled(),
		BoardEnabled: flags.Enabled,
		Revision:     revision,
	})
}
