package harnessapi

// SQLite regression coverage for the identity write faces already delivered by
// keel-bot-reasoning-avatar (#66): Bot defaultReasoning and Bot avatar. The PG
// equivalents live in identity_bots_defaults_pg_test.go and skip without
// KEEL_TEST_DSN; these always run.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jixoai/keel/internal/access"
)

func TestBotsHTTPDefaultReasoningSQLite(t *testing.T) {
	api, st, tenant, _, botID, fa := newWorkIATestAPIWithAccess(t)
	fa.grants[access.KeyBotManage] = access.ScopeTenant
	fa.grants[access.KeyBotRead] = access.ScopeTenant
	server := httptest.NewServer(api)
	defer server.Close()
	client := server.Client()
	botPath := "/v1/bots/" + botID

	status, raw := doRawJSON(t, client, http.MethodPatch, server.URL+botPath, tenant,
		map[string]any{"defaultReasoning": "high"})
	if status != http.StatusOK {
		t.Fatalf("write defaultReasoning = %d body=%s", status, raw)
	}
	status, raw = doRawJSON(t, client, http.MethodGet, server.URL+botPath, tenant, nil)
	if status != http.StatusOK {
		t.Fatalf("read defaultReasoning bot = %d body=%s", status, raw)
	}
	var read struct {
		Bot struct {
			DefaultReasoning string `json:"defaultReasoning"`
		} `json:"bot"`
	}
	if err := json.Unmarshal(raw, &read); err != nil {
		t.Fatalf("decode bot: %v body=%s", err, raw)
	}
	if read.Bot.DefaultReasoning != "high" {
		t.Fatalf("defaultReasoning = %q, want high", read.Bot.DefaultReasoning)
	}

	// Unknown levels are field-level 400s and leave the stored value intact.
	status, raw = doRawJSON(t, client, http.MethodPatch, server.URL+botPath, tenant,
		map[string]any{"defaultReasoning": "extreme"})
	if status != http.StatusBadRequest {
		t.Fatalf("invalid defaultReasoning = %d body=%s, want 400", status, raw)
	}
	status, raw = doRawJSON(t, client, http.MethodPatch, server.URL+botPath, tenant,
		map[string]any{"defaultReasoning": ""})
	if status != http.StatusOK {
		t.Fatalf("clear defaultReasoning = %d body=%s", status, raw)
	}
	record, err := st.GetBot(context.Background(), tenant, botID)
	if err != nil {
		t.Fatalf("read stored bot: %v", err)
	}
	if record.DefaultReasoning != "" {
		t.Fatalf("stored defaultReasoning = %q, want cleared", record.DefaultReasoning)
	}
}

func TestBotsHTTPAvatarWriteSQLite(t *testing.T) {
	api, st, tenant, _, botID, fa := newWorkIATestAPIWithAccess(t)
	fa.grants[access.KeyBotManage] = access.ScopeTenant
	fa.grants[access.KeyBotRead] = access.ScopeTenant
	server := httptest.NewServer(api)
	defer server.Close()
	client := server.Client()
	botPath := "/v1/bots/" + botID

	imageID := distinctIconBlob(t, st, tenant, "image/png")
	status, raw := doRawJSON(t, client, http.MethodPatch, server.URL+botPath, tenant,
		map[string]any{"avatar": map[string]any{"kind": "image", "fileId": imageID.String()}})
	if status != http.StatusOK {
		t.Fatalf("write image avatar = %d body=%s", status, raw)
	}
	var read struct {
		Bot struct {
			Avatar *struct {
				Kind   string `json:"kind"`
				FileID string `json:"fileId"`
			} `json:"avatar"`
		} `json:"bot"`
	}
	status, raw = doRawJSON(t, client, http.MethodGet, server.URL+botPath, tenant, nil)
	if status != http.StatusOK {
		t.Fatalf("read avatar bot = %d body=%s", status, raw)
	}
	if err := json.Unmarshal(raw, &read); err != nil {
		t.Fatalf("decode bot: %v body=%s", err, raw)
	}
	if read.Bot.Avatar == nil || read.Bot.Avatar.Kind != "image" || read.Bot.Avatar.FileID != imageID.String() {
		t.Fatalf("avatar = %+v, want image %s", read.Bot.Avatar, imageID)
	}

	// null clears the avatar fact.
	status, raw = doRawJSON(t, client, http.MethodPatch, server.URL+botPath, tenant,
		map[string]any{"avatar": nil})
	if status != http.StatusOK {
		t.Fatalf("clear avatar = %d body=%s", status, raw)
	}
	record, err := st.GetBot(context.Background(), tenant, botID)
	if err != nil {
		t.Fatalf("read stored bot: %v", err)
	}
	if len(record.Avatar) != 0 {
		t.Fatalf("stored avatar after clear = %s, want nil", record.Avatar)
	}
}
