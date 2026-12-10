package harnessapi

// The Bot default thinking level and avatar write surface (issue #66): both are
// ordinary Bot facts, so PATCH writes them and GET/list project them. An image
// avatar must name a real, complete image upload of the tenant.

import (
	"context"
	"crypto/sha256"
	"net/http"
	"testing"

	"github.com/google/uuid"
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

	// Text and mascot avatars round-trip, including an explicit preset 0.
	status, body = env.asAlice(http.MethodPatch, botPath, map[string]any{
		"avatar": map[string]any{"kind": "text", "text": "K", "preset": 0},
	})
	wantStatus(t, status, body, http.StatusOK, "write text avatar")
	view, _ = body["bot"].(map[string]any)
	avatar, _ = view["avatar"].(map[string]any)
	if avatar["kind"] != "text" || avatar["text"] != "K" || avatar["preset"] != float64(0) {
		t.Fatalf("text avatar = %v", avatar)
	}
	status, body = env.asAlice(http.MethodPatch, botPath, map[string]any{
		"avatar": map[string]any{"kind": "mascot", "nonce": 3},
	})
	wantStatus(t, status, body, http.StatusOK, "write mascot avatar")

	// An unknown key inside the avatar is refused, not silently dropped.
	status, body = env.asAlice(http.MethodPatch, botPath, map[string]any{
		"avatar": map[string]any{"kind": "text", "text": "K", "bogus": 1},
	})
	wantStatus(t, status, body, http.StatusBadRequest, "unknown avatar key")

	// A missing file and a non-image file are refused.
	status, body = env.asAlice(http.MethodPatch, botPath, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": uuid.NewString()},
	})
	wantStatus(t, status, body, http.StatusBadRequest, "unknown avatar file")
	textID := completeTestBlob(t, env.st, env.tenant, "text/plain")
	status, body = env.asAlice(http.MethodPatch, botPath, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": textID.String()},
	})
	wantStatus(t, status, body, http.StatusBadRequest, "non-image avatar file")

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
	// historical avatar whose blob was reaped after the fact.
	record, err := env.st.GetBot(context.Background(), env.tenant, env.aliceBot.ID)
	if err != nil {
		t.Fatal(err)
	}
	record.Avatar = []byte(`{"kind":"image","fileId":"` + missing + `"}`)
	if _, err := env.st.UpdateBot(context.Background(), record, false); err != nil {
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
