package harnessapi

// Issue #326 lifecycle coverage over a real SQLite tenant: identity icon blobs
// follow the normal expires_at/reaper path on replacement, clear and delete,
// shared icon blobs keep a live reference, and every blob-state refusal answers
// with one indistinguishable message.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/store"
)

func distinctIconBlob(t *testing.T, st *store.Store, tenant uuid.UUID, mime string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	raw := []byte("icon-blob-" + mime + "-" + uuid.NewString())
	sum := sha256.Sum256(raw)
	id, _, err := st.CreateBlob(ctx, tenant, uuid.New(), sum[:], int64(len(raw)), mime, store.StoragePGChunked)
	if err != nil {
		t.Fatalf("create blob (%s): %v", mime, err)
	}
	if err := st.AppendChunk(ctx, tenant, id, 0, raw); err != nil {
		t.Fatalf("append chunk (%s): %v", mime, err)
	}
	if err := st.CompleteBlob(ctx, tenant, id, 1); err != nil {
		t.Fatalf("complete blob (%s): %v", mime, err)
	}
	return id
}

func doRawJSON(t *testing.T, client *http.Client, method, url string, tenant uuid.UUID, body any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if tenant != uuid.Nil {
		req.Header.Set("X-Tenant-ID", tenant.String())
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, raw
}

func mustExpired(t *testing.T, st *store.Store, tenant, blobID uuid.UUID) {
	t.Helper()
	meta, err := st.BlobMetaOf(context.Background(), tenant, blobID)
	if err != nil {
		t.Fatalf("read blob %s: %v", blobID, err)
	}
	if meta.ExpiresAt == nil || meta.ExpiresAt.After(time.Now()) {
		t.Fatalf("blob %s expires_at = %v, want expired mark", blobID, meta.ExpiresAt)
	}
}

func mustNotExpired(t *testing.T, st *store.Store, tenant, blobID uuid.UUID) {
	t.Helper()
	meta, err := st.BlobMetaOf(context.Background(), tenant, blobID)
	if err != nil {
		t.Fatalf("read blob %s: %v", blobID, err)
	}
	if meta.ExpiresAt != nil {
		t.Fatalf("blob %s expires_at = %v, want active (nil)", blobID, meta.ExpiresAt)
	}
}

func sweepExpired(t *testing.T, st *store.Store) {
	t.Helper()
	waitClockAdvance(t, time.Now())
	if _, err := st.ReleaseExpired(context.Background(), 100); err != nil {
		t.Fatalf("release expired: %v", err)
	}
}

func mustBlobGone(t *testing.T, st *store.Store, tenant, blobID uuid.UUID) {
	t.Helper()
	if _, err := st.BlobMetaOf(context.Background(), tenant, blobID); !errors.Is(err, store.ErrNoBlob) {
		t.Fatalf("blob %s after sweep = %v, want ErrNoBlob", blobID, err)
	}
}

func TestProjectLogoBlobLifecycleReplacementClearDelete(t *testing.T) {
	api, st, tenant, _, _ := newWorkIATestAPI(t)
	server := httptest.NewServer(api)
	defer server.Close()
	client := server.Client()
	ctx := context.Background()

	first := distinctIconBlob(t, st, tenant, "image/png")
	status, raw := doRawJSON(t, client, http.MethodPost, server.URL+"/v1/projects", tenant, map[string]any{
		"name": "图标生命周期", "logo": map[string]any{"fileId": first.String()},
	})
	if status != http.StatusCreated {
		t.Fatalf("create project = %d body=%s", status, raw)
	}
	var created struct {
		Project struct {
			ProjectID string `json:"projectId"`
		} `json:"project"`
	}
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	projectID := created.Project.ProjectID
	projectPath := "/v1/projects/" + projectID
	mustNotExpired(t, st, tenant, first)

	// Replacement expires the old logo blob and retains the new one; the
	// existing reaper reclaims the old row.
	second := distinctIconBlob(t, st, tenant, "image/png")
	status, raw = doRawJSON(t, client, http.MethodPatch, server.URL+projectPath, tenant, map[string]any{
		"logo": map[string]any{"fileId": second.String()},
	})
	if status != http.StatusOK {
		t.Fatalf("replace logo = %d body=%s", status, raw)
	}
	mustExpired(t, st, tenant, first)
	mustNotExpired(t, st, tenant, second)
	sweepExpired(t, st)
	mustBlobGone(t, st, tenant, first)
	mustNotExpired(t, st, tenant, second)

	// Clearing the logo expires the current blob.
	status, raw = doRawJSON(t, client, http.MethodPatch, server.URL+projectPath, tenant, map[string]any{
		"logo": map[string]any{},
	})
	if status != http.StatusOK {
		t.Fatalf("clear logo = %d body=%s", status, raw)
	}
	mustExpired(t, st, tenant, second)
	sweepExpired(t, st)
	mustBlobGone(t, st, tenant, second)

	// Deleting the project releases its logo blob.
	third := distinctIconBlob(t, st, tenant, "image/png")
	status, raw = doRawJSON(t, client, http.MethodPatch, server.URL+projectPath, tenant, map[string]any{
		"logo": map[string]any{"fileId": third.String()},
	})
	if status != http.StatusOK {
		t.Fatalf("set logo before delete = %d body=%s", status, raw)
	}
	mustNotExpired(t, st, tenant, third)
	status, raw = doRawJSON(t, client, http.MethodDelete, server.URL+projectPath, tenant, nil)
	if status != http.StatusOK {
		t.Fatalf("delete project = %d body=%s", status, raw)
	}
	mustExpired(t, st, tenant, third)
	sweepExpired(t, st)
	mustBlobGone(t, st, tenant, third)
	if _, err := st.GetProject(ctx, tenant, uuid.MustParse(projectID)); !errors.Is(err, store.ErrProjectNotFound) {
		t.Fatalf("deleted project read = %v, want ErrProjectNotFound", err)
	}

	// Create retains a previously expired (content-deduped) blob again.
	fourth := distinctIconBlob(t, st, tenant, "image/png")
	past := time.Now().Add(-time.Hour)
	if ok, err := st.SetBlobExpiry(ctx, tenant, fourth, &past); err != nil || !ok {
		t.Fatalf("seed expired logo blob: ok=%v err=%v", ok, err)
	}
	status, raw = doRawJSON(t, client, http.MethodPost, server.URL+"/v1/projects", tenant, map[string]any{
		"name": "复用图标", "logo": map[string]any{"fileId": fourth.String()},
	})
	if status != http.StatusCreated {
		t.Fatalf("create project with retained logo = %d body=%s", status, raw)
	}
	mustNotExpired(t, st, tenant, fourth)
	sweepExpired(t, st)
	if _, err := st.BlobMetaOf(ctx, tenant, fourth); err != nil {
		t.Fatalf("retained project logo disappeared: %v", err)
	}
}

func TestBotAvatarBlobLifecycleReplacementClearAndKindChange(t *testing.T) {
	api, st, tenant, _, botID, fa := newWorkIATestAPIWithAccess(t)
	fa.grants[access.KeyBotManage] = access.ScopeTenant
	fa.grants[access.KeyBotRead] = access.ScopeTenant
	fa.grants[access.KeyBotCreate] = access.ScopeTenant
	server := httptest.NewServer(api)
	defer server.Close()
	client := server.Client()
	botPath := "/v1/bots/" + botID

	first := distinctIconBlob(t, st, tenant, "image/png")
	status, raw := doRawJSON(t, client, http.MethodPatch, server.URL+botPath, tenant, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": first.String()},
	})
	if status != http.StatusOK {
		t.Fatalf("attach avatar = %d body=%s", status, raw)
	}
	mustNotExpired(t, st, tenant, first)

	// Replacement.
	second := distinctIconBlob(t, st, tenant, "image/png")
	status, raw = doRawJSON(t, client, http.MethodPatch, server.URL+botPath, tenant, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": second.String()},
	})
	if status != http.StatusOK {
		t.Fatalf("replace avatar = %d body=%s", status, raw)
	}
	mustExpired(t, st, tenant, first)
	mustNotExpired(t, st, tenant, second)
	sweepExpired(t, st)
	mustBlobGone(t, st, tenant, first)
	mustNotExpired(t, st, tenant, second)

	// Clear.
	status, raw = doRawJSON(t, client, http.MethodPatch, server.URL+botPath, tenant, map[string]any{
		"avatar": nil,
	})
	if status != http.StatusOK {
		t.Fatalf("clear avatar = %d body=%s", status, raw)
	}
	mustExpired(t, st, tenant, second)
	sweepExpired(t, st)
	mustBlobGone(t, st, tenant, second)

	// Switching from image to mascot releases the image blob too.
	third := distinctIconBlob(t, st, tenant, "image/png")
	status, raw = doRawJSON(t, client, http.MethodPatch, server.URL+botPath, tenant, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": third.String()},
	})
	if status != http.StatusOK {
		t.Fatalf("attach avatar before mascot = %d body=%s", status, raw)
	}
	status, raw = doRawJSON(t, client, http.MethodPatch, server.URL+botPath, tenant, map[string]any{
		"avatar": map[string]any{"kind": "mascot", "nonce": 0},
	})
	if status != http.StatusOK {
		t.Fatalf("switch to mascot = %d body=%s", status, raw)
	}
	mustExpired(t, st, tenant, third)
	sweepExpired(t, st)
	mustBlobGone(t, st, tenant, third)

	// Creating a Bot with a previously expired (deduped) blob retains it again.
	fourth := distinctIconBlob(t, st, tenant, "image/png")
	past := time.Now().Add(-time.Hour)
	if ok, err := st.SetBlobExpiry(context.Background(), tenant, fourth, &past); err != nil || !ok {
		t.Fatalf("seed expired blob: ok=%v err=%v", ok, err)
	}
	fixture, err := st.GetBot(context.Background(), tenant, botID)
	if err != nil {
		t.Fatalf("read fixture bot: %v", err)
	}
	status, raw = doRawJSON(t, client, http.MethodPost, server.URL+"/v1/bots", tenant, map[string]any{
		"name": "带图标的新助手", "profileId": fixture.ProfileID.String(), "modelKind": "text",
		"defaultModel": map[string]any{"providerId": "fake", "modelId": "fake"},
		"avatar":       map[string]any{"kind": "image", "fileId": fourth.String()},
	})
	if status != http.StatusCreated {
		t.Fatalf("create bot with avatar = %d body=%s", status, raw)
	}
	mustNotExpired(t, st, tenant, fourth)
	sweepExpired(t, st)
	if _, err := st.BlobMetaOf(context.Background(), tenant, fourth); err != nil {
		t.Fatalf("retained avatar disappeared: %v", err)
	}
}

func TestSharedIdentityBlobSurvivesUntilLastReference(t *testing.T) {
	api, st, tenant, _, botID, fa := newWorkIATestAPIWithAccess(t)
	fa.grants[access.KeyBotManage] = access.ScopeTenant
	fa.grants[access.KeyBotRead] = access.ScopeTenant
	server := httptest.NewServer(api)
	defer server.Close()
	client := server.Client()

	shared := distinctIconBlob(t, st, tenant, "image/png")
	replacement := distinctIconBlob(t, st, tenant, "image/png")

	createProject := func(name string) string {
		t.Helper()
		status, raw := doRawJSON(t, client, http.MethodPost, server.URL+"/v1/projects", tenant, map[string]any{
			"name": name, "logo": map[string]any{"fileId": shared.String()},
		})
		if status != http.StatusCreated {
			t.Fatalf("create project %s = %d body=%s", name, status, raw)
		}
		var body struct {
			Project struct {
				ProjectID string `json:"projectId"`
			} `json:"project"`
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		return body.Project.ProjectID
	}
	firstProject := createProject("共享一")
	secondProject := createProject("共享二")
	status, raw := doRawJSON(t, client, http.MethodPatch, server.URL+"/v1/bots/"+botID, tenant, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": shared.String()},
	})
	if status != http.StatusOK {
		t.Fatalf("attach shared avatar = %d body=%s", status, raw)
	}

	// Project one moves away; two other identity documents still own the blob,
	// so it must stay active and survive a sweep.
	status, raw = doRawJSON(t, client, http.MethodPatch, server.URL+"/v1/projects/"+firstProject, tenant, map[string]any{
		"logo": map[string]any{"fileId": replacement.String()},
	})
	if status != http.StatusOK {
		t.Fatalf("replace first shared logo = %d body=%s", status, raw)
	}
	mustNotExpired(t, st, tenant, shared)
	sweepExpired(t, st)
	if _, err := st.BlobMetaOf(context.Background(), tenant, shared); err != nil {
		t.Fatalf("shared blob reaped while referenced: %v", err)
	}

	// Clearing the second project still leaves the Bot avatar reference.
	status, raw = doRawJSON(t, client, http.MethodPatch, server.URL+"/v1/projects/"+secondProject, tenant, map[string]any{
		"logo": map[string]any{},
	})
	if status != http.StatusOK {
		t.Fatalf("clear second shared logo = %d body=%s", status, raw)
	}
	mustNotExpired(t, st, tenant, shared)
	sweepExpired(t, st)
	if _, err := st.BlobMetaOf(context.Background(), tenant, shared); err != nil {
		t.Fatalf("shared blob reaped while bot owns it: %v", err)
	}

	// The last identity reference releases it; the next sweep reclaims it and
	// leaves the still-referenced replacement alive.
	status, raw = doRawJSON(t, client, http.MethodPatch, server.URL+"/v1/bots/"+botID, tenant, map[string]any{
		"avatar": nil,
	})
	if status != http.StatusOK {
		t.Fatalf("clear shared avatar = %d body=%s", status, raw)
	}
	mustExpired(t, st, tenant, shared)
	mustNotExpired(t, st, tenant, replacement)
	sweepExpired(t, st)
	mustBlobGone(t, st, tenant, shared)
	if _, err := st.BlobMetaOf(context.Background(), tenant, replacement); err != nil {
		t.Fatalf("replacement blob reaped: %v", err)
	}
}

func TestIdentityIconBlobRefusalsAreIndistinguishable(t *testing.T) {
	api, st, tenant, _, botID, fa := newWorkIATestAPIWithAccess(t)
	fa.grants[access.KeyBotManage] = access.ScopeTenant
	fa.grants[access.KeyBotRead] = access.ScopeTenant
	fa.grants[access.KeyBotCreate] = access.ScopeTenant
	server := httptest.NewServer(api)
	defer server.Close()
	client := server.Client()
	ctx := context.Background()

	decodeProjectID := func(raw []byte) string {
		t.Helper()
		var body struct {
			Project struct {
				ProjectID string `json:"projectId"`
			} `json:"project"`
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("decode project: %v", err)
		}
		return body.Project.ProjectID
	}

	foreignTenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, foreignTenant, "foreign-"+foreignTenant.String()[:8]); err != nil || !created {
		t.Fatalf("create foreign tenant: created=%v err=%v", created, err)
	}
	svg := distinctIconBlob(t, st, tenant, "image/svg+xml")
	textBlob := distinctIconBlob(t, st, tenant, "text/plain")
	foreign := distinctIconBlob(t, st, foreignTenant, "image/png")
	incompleteSum := sha256.Sum256([]byte("incomplete-icon-" + uuid.NewString()))
	incomplete := uuid.New()
	if _, _, err := st.CreateBlob(ctx, tenant, incomplete, incompleteSum[:], 20, "image/png", store.StoragePGChunked); err != nil {
		t.Fatal(err)
	}
	badIDs := []string{
		uuid.NewString(),
		foreign.String(),
		incomplete.String(),
		textBlob.String(),
		svg.String(),
	}

	// Project create: every blob-state refusal is byte-for-byte the same and
	// writes no project row.
	var firstProjectRefusal []byte
	for index, id := range badIDs {
		status, raw := doRawJSON(t, client, http.MethodPost, server.URL+"/v1/projects", tenant, map[string]any{
			"name": "拒绝 " + id, "logo": map[string]any{"fileId": id},
		})
		if status != http.StatusBadRequest {
			t.Fatalf("project refusal %d (%s) = %d body=%s", index, id, status, raw)
		}
		if index == 0 {
			firstProjectRefusal = raw
		} else if !bytes.Equal(raw, firstProjectRefusal) {
			t.Fatalf("project refusal %d differs:\nfirst=%s\n now=%s", index, firstProjectRefusal, raw)
		}
	}
	projects, err := st.ListProjects(ctx, tenant, true, 0)
	if err != nil || len(projects) != 0 {
		t.Fatalf("refused project creates left rows: %+v err=%v", projects, err)
	}

	// A valid raster logo still writes, and the same refusals on update leave it
	// untouched.
	validLogo := distinctIconBlob(t, st, tenant, "image/png")
	status, raw := doRawJSON(t, client, http.MethodPost, server.URL+"/v1/projects", tenant, map[string]any{
		"name": "有效图标", "logo": map[string]any{"fileId": validLogo.String()},
	})
	if status != http.StatusCreated {
		t.Fatalf("valid project logo = %d body=%s", status, raw)
	}
	projectID := decodeProjectID(raw)
	projectPath := "/v1/projects/" + projectID
	var firstUpdateRefusal []byte
	for index, id := range badIDs {
		status, raw := doRawJSON(t, client, http.MethodPatch, server.URL+projectPath, tenant, map[string]any{
			"logo": map[string]any{"fileId": id},
		})
		if status != http.StatusBadRequest {
			t.Fatalf("project update refusal %d = %d body=%s", index, status, raw)
		}
		if index == 0 {
			firstUpdateRefusal = raw
		} else if !bytes.Equal(raw, firstUpdateRefusal) {
			t.Fatalf("project update refusal %d differs:\nfirst=%s\n now=%s", index, firstUpdateRefusal, raw)
		}
	}
	stored, err := st.GetProject(ctx, tenant, uuid.MustParse(projectID))
	if err != nil || string(stored.Logo) != `{"fileId":"`+validLogo.String()+`"}` {
		t.Fatalf("refused updates changed logo: %s err=%v", stored.Logo, err)
	}

	// Bot avatar: same unified refusal and no write side effect.
	var firstAvatarRefusal []byte
	for index, id := range badIDs {
		status, raw := doRawJSON(t, client, http.MethodPatch, server.URL+"/v1/bots/"+botID, tenant, map[string]any{
			"avatar": map[string]any{"kind": "image", "fileId": id},
		})
		if status != http.StatusBadRequest {
			t.Fatalf("avatar refusal %d (%s) = %d body=%s", index, id, status, raw)
		}
		if index == 0 {
			firstAvatarRefusal = raw
		} else if !bytes.Equal(raw, firstAvatarRefusal) {
			t.Fatalf("avatar refusal %d differs:\nfirst=%s\n now=%s", index, firstAvatarRefusal, raw)
		}
	}
	botRecord, err := st.GetBot(ctx, tenant, botID)
	if err != nil || len(botRecord.Avatar) != 0 {
		t.Fatalf("refused avatar writes stored a value: %s err=%v", botRecord.Avatar, err)
	}
	status, raw = doRawJSON(t, client, http.MethodPatch, server.URL+"/v1/bots/"+botID, tenant, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": validLogo.String()},
	})
	if status != http.StatusOK {
		t.Fatalf("valid avatar = %d body=%s", status, raw)
	}
	status, raw = doRawJSON(t, client, http.MethodPatch, server.URL+"/v1/bots/"+botID, tenant, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": svg.String()},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("svg avatar = %d body=%s, want 400", status, raw)
	}
	botRecord, err = st.GetBot(ctx, tenant, botID)
	if err != nil || !bytes.Contains(botRecord.Avatar, []byte(validLogo.String())) {
		t.Fatalf("svg refusal changed the avatar: %s err=%v", botRecord.Avatar, err)
	}

	// Create write path keeps rejecting SVG too.
	fixture, err := st.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	status, raw = doRawJSON(t, client, http.MethodPost, server.URL+"/v1/bots", tenant, map[string]any{
		"name": "SVG 头像", "profileId": fixture.ProfileID.String(), "modelKind": "text",
		"defaultModel": map[string]any{"providerId": "fake", "modelId": "fake"},
		"avatar":       map[string]any{"kind": "image", "fileId": svg.String()},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("create bot with svg avatar = %d body=%s, want 400", status, raw)
	}
}
