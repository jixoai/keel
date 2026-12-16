package harnessapi

// Issue #139 over the HTTP write face: PATCH avatar writes the explicit
// resource_blobs reference in the same transaction, so an aggressive retention
// sweep cannot reap the live avatar; replacing the avatar releases the old
// reference and makes the old blob collectable.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/store"
)

func TestBotAvatarResourceBlobSurvivesAggressiveSweepSQLite(t *testing.T) {
	api, st, tenant, _, botID, fa := newWorkIATestAPIWithAccess(t)
	fa.grants[access.KeyBotManage] = access.ScopeTenant
	fa.grants[access.KeyBotRead] = access.ScopeTenant
	server := httptest.NewServer(api)
	defer server.Close()
	client := server.Client()
	ctx := context.Background()
	botPath := "/v1/bots/" + botID

	live := distinctIconBlob(t, st, tenant, "image/png")
	status, raw := doRawJSON(t, client, http.MethodPatch, server.URL+botPath, tenant, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": live.String()},
	})
	if status != http.StatusOK {
		t.Fatalf("attach avatar = %d body=%s", status, raw)
	}
	// Simulate the day a retention policy marks every upload expired after the
	// Bot already owns it.
	past := time.Now().Add(-time.Hour)
	if ok, err := st.SetBlobExpiry(ctx, tenant, live, &past); err != nil || !ok {
		t.Fatalf("mark live avatar expired: ok=%v err=%v", ok, err)
	}
	sweepExpired(t, st)
	if _, err := st.BlobMetaOf(ctx, tenant, live); err != nil {
		t.Fatalf("live Bot avatar blob reaped by aggressive sweep: %v", err)
	}

	// Replacing releases the reference; the next sweep collects the old blob
	// while keeping the replacement.
	next := distinctIconBlob(t, st, tenant, "image/png")
	status, raw = doRawJSON(t, client, http.MethodPatch, server.URL+botPath, tenant, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": next.String()},
	})
	if status != http.StatusOK {
		t.Fatalf("replace avatar = %d body=%s", status, raw)
	}
	sweepExpired(t, st)
	if _, err := st.BlobMetaOf(ctx, tenant, live); !errors.Is(err, store.ErrNoBlob) {
		t.Fatalf("replaced avatar blob = %v, want ErrNoBlob", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, next); err != nil {
		t.Fatalf("replacement avatar blob reaped: %v", err)
	}
}

// TestWriteStoreErrorMapsMissingIdentityBlob pins the HTTP classification of
// the store's attach/change race refusal: it is a retryable conflict, not a 500.
func TestWriteStoreErrorMapsMissingIdentityBlob(t *testing.T) {
	rec := httptest.NewRecorder()
	writeStoreError(rec, fmt.Errorf("update bot: %w", store.ErrNoBlob))
	if rec.Code != http.StatusConflict {
		t.Fatalf("ErrNoBlob status = %d, want 409", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode refusal: %v body=%s", err, rec.Body.String())
	}
	if body["code"] != "blob_not_found" {
		t.Fatalf("ErrNoBlob code = %v, want blob_not_found", body["code"])
	}
}
