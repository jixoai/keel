package harnessapi

// The project logo is an image reference (change keel-icon-image-storage):
// `{"fileId":"<uuid>"}`, proven to be this tenant's complete image upload. The
// retired text/pattern/gradient recipe is not a persisted shape.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestProjectLogoImageReference(t *testing.T) {
	api, st, tenant, _, _ := newWorkIATestAPI(t)
	server := httptest.NewServer(api)
	defer server.Close()
	ctx := context.Background()

	logoID := completeTestBlob(t, st, tenant, "image/png")

	// A complete image upload is accepted and read back byte-for-byte as a
	// reference document.
	var created struct {
		Project struct {
			ProjectID string         `json:"projectId"`
			Logo      map[string]any `json:"logo"`
		} `json:"project"`
	}
	status := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/projects", tenant, map[string]any{
		"name": "发布准备", "description": "标志是图片", "memberBotIds": []string{},
		"logo": map[string]any{"fileId": logoID.String()},
	}, &created)
	if status != http.StatusCreated {
		t.Fatalf("create project = %d", status)
	}
	if created.Project.Logo["fileId"] != logoID.String() {
		t.Fatalf("created logo = %v", created.Project.Logo)
	}
	if len(created.Project.Logo) != 1 {
		t.Fatalf("created logo carries extra keys: %v", created.Project.Logo)
	}

	// The list projection carries the same reference, and the DB row holds no
	// composition recipe.
	var list struct {
		Projects []struct {
			ProjectID string         `json:"projectId"`
			Logo      map[string]any `json:"logo"`
		} `json:"projects"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/projects", tenant, nil, &list); code != http.StatusOK || len(list.Projects) != 1 {
		t.Fatalf("list = %d %+v", code, list)
	}
	if list.Projects[0].Logo["fileId"] != logoID.String() {
		t.Fatalf("listed logo = %v", list.Projects[0].Logo)
	}
	projectID := uuid.MustParse(list.Projects[0].ProjectID)
	stored, err := st.GetProject(ctx, tenant, projectID)
	if err != nil {
		t.Fatalf("read stored project: %v", err)
	}
	raw := string(stored.Logo)
	for _, retired := range []string{"text", "fontSize", "pattern", "gradientStart", "gradientEnd", "gradientAngle", "shape", "preset"} {
		if strings.Contains(raw, `"`+retired+`"`) {
			t.Fatalf("stored logo carries retired key %q: %s", retired, raw)
		}
	}
	if raw != `{"fileId":"`+logoID.String()+`"}` {
		t.Fatalf("stored logo = %s", raw)
	}

	// Update accepts a different complete image and rejects a recipe.
	nextID := completeTestBlob(t, st, tenant, "image/jpeg")
	status = doJSON(t, server.Client(), http.MethodPatch, server.URL+"/v1/projects/"+projectID.String(), tenant,
		map[string]any{"logo": map[string]any{"fileId": nextID.String()}}, nil)
	if status != http.StatusOK {
		t.Fatalf("update logo = %d", status)
	}
	status = doJSON(t, server.Client(), http.MethodPatch, server.URL+"/v1/projects/"+projectID.String(), tenant,
		map[string]any{"logo": map[string]any{"text": "售", "shape": "square"}}, nil)
	if status != http.StatusBadRequest {
		t.Fatalf("recipe update = %d, want 400", status)
	}
	stored, err = st.GetProject(ctx, tenant, projectID)
	if err != nil || string(stored.Logo) != `{"fileId":"`+nextID.String()+`"}` {
		t.Fatalf("recipe update changed the row: %s err=%v", stored.Logo, err)
	}
}

func TestProjectLogoBlobValidation(t *testing.T) {
	api, st, tenant, _, _ := newWorkIATestAPI(t)
	server := httptest.NewServer(api)
	defer server.Close()

	incomplete := incompleteTestBlob(t, st, tenant, "image/png")
	textBlob := completeTestBlob(t, st, tenant, "text/plain")
	svgBlob := completeTestBlob(t, st, tenant, "image/svg+xml")
	foreignTenant := uuid.New()
	if created, err := st.CreateTenantReport(context.Background(), foreignTenant, "foreign-"+foreignTenant.String()[:8]); err != nil || !created {
		t.Fatalf("create foreign tenant: created=%v err=%v", created, err)
	}
	foreign := completeTestBlob(t, st, foreignTenant, "image/png")

	cases := []struct {
		name string
		logo map[string]any
	}{
		{"incomplete upload", map[string]any{"fileId": incomplete.String()}},
		{"non-image upload", map[string]any{"fileId": textBlob.String()}},
		{"svg is not an identity image", map[string]any{"fileId": svgBlob.String()}},
		{"foreign tenant upload", map[string]any{"fileId": foreign.String()}},
		{"unknown upload", map[string]any{"fileId": uuid.NewString()}},
		{"recipe document", map[string]any{"text": "售", "pattern": "dots", "gradientStart": "#111111"}},
		{"malformed file id", map[string]any{"fileId": "not-a-uuid"}},
	}
	for _, tc := range cases {
		status := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/projects", tenant, map[string]any{
			"name": "拒绝 " + tc.name, "logo": tc.logo,
		}, nil)
		if status != http.StatusBadRequest {
			t.Fatalf("%s: status %d, want 400", tc.name, status)
		}
	}

	// None of the refused creates left a project row behind.
	var list struct {
		Projects []map[string]any `json:"projects"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/projects", tenant, nil, &list); code != http.StatusOK || len(list.Projects) != 0 {
		t.Fatalf("refused creates left rows: %d %+v", code, list)
	}
}
