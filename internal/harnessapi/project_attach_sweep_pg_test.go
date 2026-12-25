package harnessapi

// Issue #139 review: Project logo first attach must surface the same sweep
// race as Bot avatars. The handler validates the blob, blocks on the Project
// row lock, the sweep deletes the blob, and the store must answer 409
// blob_not_found instead of the generic 500.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/store"
)

func TestProjectLogoFirstAttachVsSweepPG(t *testing.T) {
	env := newIdentityEnv(t)
	ctx := context.Background()

	project, err := env.st.CreateProject(ctx, store.ProjectRecord{
		TenantID: env.tenant, ProjectID: uuid.New(), Name: "Sweep logo",
		Logo: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	logo := completeTestBlob(t, env.st, env.tenant, "image/png")
	past := time.Now().Add(-time.Hour)
	if ok, err := env.st.SetBlobExpiry(ctx, env.tenant, logo, &past); err != nil || !ok {
		t.Fatalf("expire logo target: ok=%v err=%v", ok, err)
	}

	// Hold the Project row so the handler completes logo validation, then
	// blocks in UpdateProject before the reference write.
	tx, err := env.st.PoolForTest().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL idle_in_transaction_session_timeout = 0"); err != nil {
		t.Fatalf("relax idle timeout: %v", err)
	}
	var locked uuid.UUID
	if err := tx.QueryRow(ctx,
		`SELECT project_id FROM projects WHERE tenant_id = $1 AND project_id = $2 FOR UPDATE`,
		env.tenant, project.ProjectID).Scan(&locked); err != nil {
		t.Fatalf("lock project row: %v", err)
	}

	type response struct {
		status int
		body   map[string]any
	}
	respCh := make(chan response, 1)
	go func() {
		status, body := env.do(http.MethodPatch, "/v1/projects/"+project.ProjectID.String(), env.alice, false,
			map[string]any{"logo": map[string]any{"fileId": logo.String()}})
		respCh <- response{status: status, body: body}
	}()
	waitForIdentityLockWait(t, env.st, "SELECT logo FROM projects")

	if _, err := env.st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatalf("sweep logo target: %v", err)
	}
	if _, err := env.st.BlobMetaOf(ctx, env.tenant, logo); !errors.Is(err, store.ErrNoBlob) {
		t.Fatalf("logo target after sweep = %v, want ErrNoBlob", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("release project row lock: %v", err)
	}

	select {
	case resp := <-respCh:
		if resp.status != http.StatusConflict {
			t.Fatalf("project logo attach vs sweep = %d body=%v, want 409", resp.status, resp.body)
		}
		if resp.body["code"] != "blob_not_found" {
			t.Fatalf("project logo attach vs sweep code = %v, want blob_not_found", resp.body["code"])
		}
	case <-time.After(5 * time.Second):
		t.Fatal("project PATCH never returned after the sweeper committed")
	}

	stored, err := env.st.GetProject(ctx, env.tenant, project.ProjectID)
	if err != nil {
		t.Fatalf("read project after refused attach: %v", err)
	}
	if string(stored.Logo) != `{}` {
		t.Fatalf("refused project attach stored logo %s, want {}", stored.Logo)
	}
	var refs int
	if err := env.st.PoolForTest().QueryRow(ctx,
		`SELECT count(*) FROM resource_blobs WHERE tenant_id = $1 AND resource_type = 'project' AND resource_id = $2`,
		env.tenant, project.ProjectID.String()).Scan(&refs); err != nil {
		t.Fatalf("count project resource refs: %v", err)
	}
	if refs != 0 {
		t.Fatalf("refused project attach resource_blobs rows = %d, want 0", refs)
	}
}
