package harnessapi

// The Bot default thinking level and avatar write surface (issue #66): both are
// ordinary Bot facts, so PATCH writes them and GET/list project them. An image
// avatar must name a real, complete image upload of the tenant.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/store"
)

func completeTestBlob(t *testing.T, st *store.Store, tenant uuid.UUID, mime string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	raw := []byte("avatar-bytes-for-" + mime)
	sum := sha256.Sum256(raw)
	id, _, err := st.CreateBlob(ctx, tenant, uuid.New(), sum[:], int64(len(raw)), mime, store.StoragePGChunked)
	if err != nil {
		t.Fatalf("create blob: %v", err)
	}
	if err := st.AppendChunk(ctx, tenant, id, 0, raw); err != nil {
		t.Fatalf("append blob chunk: %v", err)
	}
	if err := st.CompleteBlob(ctx, tenant, id, 1); err != nil {
		t.Fatalf("complete blob: %v", err)
	}
	return id
}

// incompleteTestBlob reserves metadata for an upload but never marks it
// complete: the reference check must refuse it.
func incompleteTestBlob(t *testing.T, st *store.Store, tenant uuid.UUID, mime string) uuid.UUID {
	t.Helper()
	raw := []byte("incomplete-bytes-for-" + mime)
	sum := sha256.Sum256(raw)
	id, _, err := st.CreateBlob(context.Background(), tenant, uuid.New(), sum[:], int64(len(raw)), mime, store.StoragePGChunked)
	if err != nil {
		t.Fatalf("create incomplete blob: %v", err)
	}
	return id
}

func TestBotsHTTPDefaultReasoningAndAvatar(t *testing.T) {
	env := newIdentityEnv(t)
	botPath := "/v1/bots/" + env.aliceBot.ID

	// Write and read the Bot default thinking level.
	status, body := env.asAlice(http.MethodPatch, botPath, map[string]any{"defaultReasoning": "high"})
	wantStatus(t, status, body, http.StatusOK, "write default reasoning")
	view, _ := body["bot"].(map[string]any)
	if view["defaultReasoning"] != "high" {
		t.Fatalf("write response bot = %v", view)
	}
	status, body = env.asAlice(http.MethodGet, botPath, nil)
	wantStatus(t, status, body, http.StatusOK, "read default reasoning")
	view, _ = body["bot"].(map[string]any)
	if view["defaultReasoning"] != "high" {
		t.Fatalf("read response bot = %v", view)
	}

	// Changing only the default model must not clear the stored level.
	status, body = env.asAlice(http.MethodPatch, botPath, map[string]any{
		"defaultModel": map[string]any{"providerId": "fake", "modelId": "fake"},
	})
	wantStatus(t, status, body, http.StatusOK, "model-only patch")
	view, _ = body["bot"].(map[string]any)
	if view["defaultReasoning"] != "high" {
		t.Fatalf("model-only patch cleared the level: %v", view)
	}

	// Unknown levels are field-level refusals, and nothing changes.
	status, body = env.asAlice(http.MethodPatch, botPath, map[string]any{"defaultReasoning": "extreme"})
	wantStatus(t, status, body, http.StatusBadRequest, "unknown reasoning level")
	fields, _ := body["fields"].([]any)
	if len(fields) == 0 {
		t.Fatalf("unknown level body = %v", body)
	}
	status, body = env.asAlice(http.MethodGet, botPath, nil)
	wantStatus(t, status, body, http.StatusOK, "read after refused level")
	view, _ = body["bot"].(map[string]any)
	if view["defaultReasoning"] != "high" {
		t.Fatalf("refused write changed the level: %v", view)
	}

	// An image avatar must name a complete image upload.
	imageID := completeTestBlob(t, env.st, env.tenant, "image/png")
	status, body = env.asAlice(http.MethodPatch, botPath, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": imageID.String()},
	})
	wantStatus(t, status, body, http.StatusOK, "write image avatar")
	view, _ = body["bot"].(map[string]any)
	avatar, _ := view["avatar"].(map[string]any)
	if avatar["kind"] != "image" || avatar["fileId"] != imageID.String() {
		t.Fatalf("image avatar = %v", avatar)
	}

	// The list projection carries the same avatar.
	status, body = env.asAlice(http.MethodGet, "/v1/bots", nil)
	wantStatus(t, status, body, http.StatusOK, "list bots")
	bots, _ := body["bots"].([]any)
	var listed map[string]any
	for _, raw := range bots {
		candidate, _ := raw.(map[string]any)
		if candidate["botId"] == env.aliceBot.ID {
			listed = candidate
		}
	}
	if listed == nil {
		t.Fatalf("alice bot missing from list: %v", body)
	}
	listedAvatar, _ := listed["avatar"].(map[string]any)
	if listedAvatar["fileId"] != imageID.String() {
		t.Fatalf("listed avatar = %v", listedAvatar)
	}

	// Text avatars are retired as a write shape (change
	// keel-icon-image-storage): the client renders the glyph and sends an image.
	// The refusal names the field and leaves the stored image untouched.
	status, body = env.asAlice(http.MethodPatch, botPath, map[string]any{
		"avatar": map[string]any{"kind": "text", "text": "K", "preset": 0},
	})
	wantStatus(t, status, body, http.StatusBadRequest, "write text avatar")
	if fields, _ := body["fields"].([]any); len(fields) == 0 {
		t.Fatalf("text avatar refusal carries no fields: %v", body)
	}
	status, body = env.asAlice(http.MethodGet, botPath, nil)
	wantStatus(t, status, body, http.StatusOK, "read after refused text avatar")
	view, _ = body["bot"].(map[string]any)
	avatar, _ = view["avatar"].(map[string]any)
	if avatar["kind"] != "image" || avatar["fileId"] != imageID.String() {
		t.Fatalf("refused text write changed the avatar: %v", avatar)
	}

	// A legacy text row (written before the change) is still projected
	// honestly; the read path does not rewrite it into another kind.
	legacy := env.aliceBot
	legacy.Avatar = json.RawMessage(`{"kind":"text","text":"K","preset":0}`)
	if _, err := env.st.UpdateBot(context.Background(), legacy, false); err != nil {
		t.Fatalf("seed legacy text avatar: %v", err)
	}
	status, body = env.asAlice(http.MethodGet, botPath, nil)
	wantStatus(t, status, body, http.StatusOK, "read legacy text avatar")
	view, _ = body["bot"].(map[string]any)
	avatar, _ = view["avatar"].(map[string]any)
	if avatar["kind"] != "text" || avatar["text"] != "K" {
		t.Fatalf("legacy text avatar = %v", avatar)
	}

	// mascot avatars remain writable and keep an explicit 0 nonce.
	status, body = env.asAlice(http.MethodPatch, botPath, map[string]any{
		"avatar": map[string]any{"kind": "mascot", "nonce": 0},
	})
	wantStatus(t, status, body, http.StatusOK, "write mascot avatar")
	view, _ = body["bot"].(map[string]any)
	avatar, _ = view["avatar"].(map[string]any)
	if avatar["kind"] != "mascot" || avatar["nonce"] != float64(0) {
		t.Fatalf("mascot avatar = %v", avatar)
	}

	// An unknown key inside the avatar is refused, not silently dropped.
	status, body = env.asAlice(http.MethodPatch, botPath, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": imageID.String(), "bogus": 1},
	})
	wantStatus(t, status, body, http.StatusBadRequest, "unknown avatar key")

	// A missing file, an incomplete upload, a non-image file and a foreign
	// tenant's blob are all refused.
	status, body = env.asAlice(http.MethodPatch, botPath, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": uuid.NewString()},
	})
	wantStatus(t, status, body, http.StatusBadRequest, "unknown avatar file")
	incompleteID := incompleteTestBlob(t, env.st, env.tenant, "image/png")
	status, body = env.asAlice(http.MethodPatch, botPath, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": incompleteID.String()},
	})
	wantStatus(t, status, body, http.StatusBadRequest, "incomplete avatar file")
	textID := completeTestBlob(t, env.st, env.tenant, "text/plain")
	status, body = env.asAlice(http.MethodPatch, botPath, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": textID.String()},
	})
	wantStatus(t, status, body, http.StatusBadRequest, "non-image avatar file")
	svgID := completeTestBlob(t, env.st, env.tenant, "image/svg+xml")
	status, body = env.asAlice(http.MethodPatch, botPath, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": svgID.String()},
	})
	wantStatus(t, status, body, http.StatusBadRequest, "svg avatar file")
	foreignID := completeTestBlob(t, env.st, env.otherTenant, "image/png")
	status, body = env.asAlice(http.MethodPatch, botPath, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": foreignID.String()},
	})
	wantStatus(t, status, body, http.StatusBadRequest, "foreign tenant avatar file")

	// null clears the avatar.
	status, body = env.asAlice(http.MethodPatch, botPath, map[string]any{"avatar": nil})
	wantStatus(t, status, body, http.StatusOK, "clear avatar")
	view, _ = body["bot"].(map[string]any)
	if _, present := view["avatar"]; present {
		t.Fatalf("cleared bot still carries an avatar: %v", view)
	}
	status, body = env.asAlice(http.MethodGet, botPath, nil)
	wantStatus(t, status, body, http.StatusOK, "read cleared avatar")
	view, _ = body["bot"].(map[string]any)
	if _, present := view["avatar"]; present {
		t.Fatalf("GET after clear carries an avatar: %v", view)
	}
}

// TestBotsHTTPAPaddingModelCannotDodgeTheLevelCheck pins the normalization at
// the write edge: " demo " / "demo-llm " padded halves name the same model at
// run time, so the level check must see the trimmed identity.
func TestBotsHTTPAPaddingModelCannotDodgeTheLevelCheck(t *testing.T) {
	env := newIdentityEnv(t)
	botPath := "/v1/bots/" + env.aliceBot.ID

	status, body := env.asAlice(http.MethodPatch, botPath, map[string]any{
		"defaultModel":     map[string]any{"providerId": " fake ", "modelId": " fake "},
		"defaultReasoning": "high",
	})
	wantStatus(t, status, body, http.StatusOK, "padded model write")
	view, _ := body["bot"].(map[string]any)
	stored, _ := view["defaultModel"].(map[string]any)
	if stored["providerId"] != "fake" || stored["modelId"] != "fake" {
		t.Fatalf("stored default model kept padding: %v", stored)
	}
	if view["defaultReasoning"] != "high" {
		t.Fatalf("level not stored: %v", view)
	}
}

// TestBotsHTTPUnrelatedPatchSkipsHistoricalDefaultChecks pins the PATCH scope:
// a stored image avatar whose blob is gone must not block a rename, because the
// request does not touch the avatar.
func TestBotsHTTPUnrelatedPatchSkipsHistoricalDefaultChecks(t *testing.T) {
	env := newIdentityEnv(t)
	botPath := "/v1/bots/" + env.aliceBot.ID

	missing := uuid.NewString()
	status, body := env.asAlice(http.MethodPatch, botPath, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": missing},
	})
	wantStatus(t, status, body, http.StatusBadRequest, "unknown avatar file is refused when carried")

	// Store the reference directly (the edge refused it above) to model a
	// historical avatar whose blob was reaped after the fact. The raw SQL
	// bypasses the production store path, which now rolls back a new attach to
	// a missing blob.
	if _, err := env.st.PoolForTest().Exec(context.Background(),
		`UPDATE bots SET avatar = $3::jsonb, updated_at = now()
		  WHERE tenant_id = $1 AND bot_id = $2`,
		env.tenant, env.aliceBot.ID, `{"kind":"image","fileId":"`+missing+`"}`); err != nil {
		t.Fatal(err)
	}

	status, body = env.asAlice(http.MethodPatch, botPath, map[string]any{"name": "Renamed"})
	wantStatus(t, status, body, http.StatusOK, "rename with a dangling stored avatar")
	view, _ := body["bot"].(map[string]any)
	if view["name"] != "Renamed" {
		t.Fatalf("rename did not persist: %v", view)
	}
	avatar, _ := view["avatar"].(map[string]any)
	if avatar["fileId"] != missing {
		t.Fatalf("stored avatar not projected unchanged: %v", avatar)
	}
}

// TestBotsHTTPAvatarWithoutKindIsRefused pins P1-N1: an avatar object without a
// kind is a malformed write, not "no avatar". It must be a field-level 400 on
// both create and PATCH, and a PATCH must leave the stored avatar untouched.
func TestBotsHTTPAvatarWithoutKindIsRefused(t *testing.T) {
	env := newIdentityEnv(t)
	botPath := "/v1/bots/" + env.aliceBot.ID

	// Seed a real image avatar first so a silent overwrite would be visible.
	imageID := completeTestBlob(t, env.st, env.tenant, "image/png")
	status, body := env.asAlice(http.MethodPatch, botPath, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": imageID.String()},
	})
	wantStatus(t, status, body, http.StatusOK, "seed image avatar")

	for _, avatar := range []map[string]any{
		{},
		{"kind": "   "},
	} {
		status, body = env.asAlice(http.MethodPatch, botPath, map[string]any{"avatar": avatar})
		wantStatus(t, status, body, http.StatusBadRequest, "PATCH avatar without a kind")
		fields, _ := body["fields"].([]any)
		if len(fields) == 0 {
			t.Fatalf("kind-less avatar refusal has no fields: %v", body)
		}
		field, _ := fields[0].(map[string]any)
		if field["field"] != "avatar.kind" {
			t.Fatalf("kind-less avatar field = %v, want avatar.kind", field)
		}
		code, _ := field["code"].(string)
		if code != botteam.CodeMissingAvatarKind {
			t.Fatalf("kind-less avatar code = %q, want %q", code, botteam.CodeMissingAvatarKind)
		}
	}

	// The stored avatar is the seeded one, unchanged.
	status, body = env.asAlice(http.MethodGet, botPath, nil)
	wantStatus(t, status, body, http.StatusOK, "GET after refused kind-less writes")
	view, _ := body["bot"].(map[string]any)
	avatar, _ := view["avatar"].(map[string]any)
	if avatar["kind"] != "image" || avatar["fileId"] != imageID.String() {
		t.Fatalf("refused writes destroyed the stored avatar: %v", avatar)
	}

	// Create refuses the same document; no Bot is created.
	status, body = env.asAlice(http.MethodPost, "/v1/bots", map[string]any{
		"botId": "kindless-create", "name": "Kindless", "profileId": env.aliceProfile.ID.String(),
		"modelKind":    "text",
		"defaultModel": map[string]any{"providerId": "fake", "modelId": "fake"},
		"harness":      map[string]any{"tools": []string{}, "context": map[string]any{"permissions": []string{"session.read"}}},
		"avatar":       map[string]any{},
	})
	wantStatus(t, status, body, http.StatusBadRequest, "create with an avatar without a kind")
	fields, _ := body["fields"].([]any)
	if len(fields) == 0 {
		t.Fatalf("create refusal has no fields: %v", body)
	}
	if _, err := env.st.GetBot(context.Background(), env.tenant, "kindless-create"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("refused create left a bot row behind: %v", err)
	}
}

// TestBotsHTTPAvatarFileFacts pins the two blob facts the edge owns:
//   - an upload that never completed (complete=false) is refused;
//   - a blob in another tenant is refused exactly like a missing one (no
//     existence leak across tenants).
//
// The complete/foreign cases come from the store directly (the upload edge is
// not what this test is about).
func TestBotsHTTPAvatarFileFacts(t *testing.T) {
	env := newIdentityEnv(t)
	botPath := "/v1/bots/" + env.aliceBot.ID

	// An incomplete upload: metadata exists, bytes were never completed.
	ctx := context.Background()
	raw := []byte("incomplete-avatar")
	sum := sha256.Sum256(raw)
	incomplete, _, err := env.st.CreateBlob(ctx, env.tenant, uuid.New(), sum[:], int64(len(raw)),
		"image/png", store.StoragePGChunked)
	if err != nil {
		t.Fatalf("create incomplete blob: %v", err)
	}
	status, body := env.asAlice(http.MethodPatch, botPath, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": incomplete.String()},
	})
	wantStatus(t, status, body, http.StatusBadRequest, "incomplete upload avatar")
	fields, _ := body["fields"].([]any)
	if len(fields) == 0 {
		t.Fatalf("incomplete upload refusal has no fields: %v", body)
	}

	// Another tenant's complete image blob answers like a missing one.
	foreignTenant := uuid.New()
	if err := env.st.CreateTenant(ctx, foreignTenant, "avatar-foreign-"+foreignTenant.String()[:8]); err != nil {
		t.Fatalf("create foreign tenant: %v", err)
	}
	foreignID := completeTestBlob(t, env.st, foreignTenant, "image/png")
	status, body = env.asAlice(http.MethodPatch, botPath, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": foreignID.String()},
	})
	wantStatus(t, status, body, http.StatusBadRequest, "foreign tenant avatar")
	fields, _ = body["fields"].([]any)
	if len(fields) == 0 {
		t.Fatalf("foreign avatar refusal has no fields: %v", body)
	}
	// Neither refusal wrote anything: the bot row is intact and carries no avatar.
	record, err := env.st.GetBot(ctx, env.tenant, env.aliceBot.ID)
	if err != nil {
		t.Fatalf("refused writes lost the bot: %v", err)
	}
	if len(record.Avatar) != 0 {
		t.Fatalf("refused writes stored an avatar: %s", record.Avatar)
	}
}
