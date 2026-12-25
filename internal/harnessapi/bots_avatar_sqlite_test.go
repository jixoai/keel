package harnessapi

// Bot avatar storage over a real SQLite tenant (change
// keel-icon-image-storage): a text/emoji input is rendered to an image by the
// client, the write contract only accepts the image document, and a legacy
// text row remains readable.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jixoai/keel/internal/access"
)

func TestBotAvatarTextIsInputOnly(t *testing.T) {
	api, st, tenant, _, botID, fa := newWorkIATestAPIWithAccess(t)
	fa.grants[access.KeyBotManage] = access.ScopeTenant
	fa.grants[access.KeyBotRead] = access.ScopeTenant
	fa.grants[access.KeyBotCreate] = access.ScopeTenant
	server := httptest.NewServer(api)
	defer server.Close()
	ctx := context.Background()
	botPath := "/v1/bots/" + botID

	// The image the client's renderer would upload is the accepted storage.
	imageID := completeTestBlob(t, st, tenant, "image/png")
	status := doJSON(t, server.Client(), http.MethodPatch, server.URL+botPath, tenant, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": imageID.String()},
	}, nil)
	if status != http.StatusOK {
		t.Fatalf("image avatar = %d, want 200", status)
	}

	// A text document is refused with the field error that names the
	// replacement; the stored image is untouched.
	var refused map[string]any
	status = doJSON(t, server.Client(), http.MethodPatch, server.URL+botPath, tenant, map[string]any{
		"avatar": map[string]any{"kind": "text", "text": "售", "preset": 1},
	}, &refused)
	if status != http.StatusBadRequest {
		t.Fatalf("text avatar = %d, want 400; body=%v", status, refused)
	}
	fields, _ := refused["fields"].([]any)
	if len(fields) != 1 {
		t.Fatalf("text avatar refusal fields = %v", refused)
	}
	field, _ := fields[0].(map[string]any)
	if field["field"] != "avatar.kind" || field["code"] != CodeTextAvatarRetired {
		t.Fatalf("text avatar refusal field = %v", field)
	}

	// SVG is not an identity image: the blob route serves user bytes on the app
	// origin, so identity marks accept raster types only.
	svgID := completeTestBlob(t, st, tenant, "image/svg+xml")
	status = doJSON(t, server.Client(), http.MethodPatch, server.URL+botPath, tenant, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": svgID.String()},
	}, nil)
	if status != http.StatusBadRequest {
		t.Fatalf("svg avatar = %d, want 400", status)
	}

	var view map[string]any
	status = doJSON(t, server.Client(), http.MethodGet, server.URL+botPath, tenant, nil, &view)
	if status != http.StatusOK {
		t.Fatalf("read bot = %d", status)
	}
	bot, _ := view["bot"].(map[string]any)
	avatar, _ := bot["avatar"].(map[string]any)
	if avatar["kind"] != "image" || avatar["fileId"] != imageID.String() {
		t.Fatalf("refused text write changed the avatar: %v", avatar)
	}

	// A row written before this change keeps projecting its glyph, and an
	// unrelated rename does not rewrite it.
	legacy, err := st.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatalf("read stored bot: %v", err)
	}
	legacy.Avatar = json.RawMessage(`{"kind":"text","text":"售"}`)
	if _, err := st.UpdateBot(ctx, legacy, false); err != nil {
		t.Fatalf("seed legacy text avatar: %v", err)
	}
	status = doJSON(t, server.Client(), http.MethodGet, server.URL+botPath, tenant, nil, &view)
	if status != http.StatusOK {
		t.Fatalf("read legacy bot = %d", status)
	}
	bot, _ = view["bot"].(map[string]any)
	avatar, _ = bot["avatar"].(map[string]any)
	if avatar["kind"] != "text" || avatar["text"] != "售" {
		t.Fatalf("legacy text avatar read = %v", avatar)
	}
	status = doJSON(t, server.Client(), http.MethodPatch, server.URL+botPath, tenant, map[string]any{"name": "改名后的助手"}, nil)
	if status != http.StatusOK {
		t.Fatalf("unrelated rename = %d, want 200", status)
	}
	status = doJSON(t, server.Client(), http.MethodGet, server.URL+botPath, tenant, nil, &view)
	bot, _ = view["bot"].(map[string]any)
	avatar, _ = bot["avatar"].(map[string]any)
	if avatar["kind"] != "text" || avatar["text"] != "售" {
		t.Fatalf("rename rewrote the legacy avatar: %v", avatar)
	}

	// Saving an image replaces the legacy row.
	status = doJSON(t, server.Client(), http.MethodPatch, server.URL+botPath, tenant, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": imageID.String()},
	}, nil)
	if status != http.StatusOK {
		t.Fatalf("replace legacy avatar = %d", status)
	}
	status = doJSON(t, server.Client(), http.MethodGet, server.URL+botPath, tenant, nil, &view)
	bot, _ = view["bot"].(map[string]any)
	avatar, _ = bot["avatar"].(map[string]any)
	if avatar["kind"] != "image" {
		t.Fatalf("legacy row was not replaced by the image write: %v", avatar)
	}
}

func TestCreateBotRefusesTextAvatar(t *testing.T) {
	api, st, tenant, _, botID, fa := newWorkIATestAPIWithAccess(t)
	fa.grants[access.KeyBotCreate] = access.ScopeTenant
	fa.grants[access.KeyBotRead] = access.ScopeTenant
	server := httptest.NewServer(api)
	defer server.Close()
	ctx := context.Background()
	record, err := st.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatalf("read fixture bot: %v", err)
	}
	status := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/bots", tenant, map[string]any{
		"name": "文本头像创建", "profileId": record.ProfileID.String(), "modelKind": "text",
		"avatar": map[string]any{"kind": "text", "text": "售"},
	}, nil)
	if status != http.StatusBadRequest {
		t.Fatalf("create with text avatar = %d, want 400", status)
	}
}
