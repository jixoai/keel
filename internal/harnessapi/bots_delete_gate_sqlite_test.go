package harnessapi

// Real-gate denial coverage for DELETE /v1/bots/{id}: the SQLite bot-key
// fixture wires accesswire.Bridge over a real Store and the production ServeMux,
// so a missing or relation-less Bot answers the same 403 as the rest of the
// single-resource identity surface. FakeAccess is deliberately not used here.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/store"
)

func TestDeleteBotGateSQLite(t *testing.T) {
	env := newBotKeyEnv(t)
	ctx := context.Background()

	// Missing id: the bridge refuses before any row read; no existence leak.
	status, body := env.do(http.MethodDelete, "/v1/bots/no-such-bot", nil)
	wantReason(t, status, body, http.StatusForbidden, access.ReasonMissingRelation, "delete missing bot")

	// Existing but unrelated Bot: the same 403, and the row is untouched.
	unowned, err := env.st.CreateBot(ctx, store.BotRecord{
		TenantID: env.tenant, ID: "unowned-bot", Name: "Unowned",
		ProfileID: env.profile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("create unowned bot: %v", err)
	}
	status, body = env.do(http.MethodDelete, "/v1/bots/"+unowned.ID, nil)
	wantReason(t, status, body, http.StatusForbidden, access.ReasonMissingRelation, "delete unrelated bot")
	if _, err := env.st.GetBot(ctx, env.tenant, unowned.ID); err != nil {
		t.Fatalf("denied delete removed the unrelated bot: %v", err)
	}

	// The fixture Bot has the owner relation, so the same real gate deletes it.
	status, body = env.do(http.MethodDelete, "/v1/bots/"+env.botID, nil)
	if status != http.StatusOK {
		t.Fatalf("delete owned bot = %d body=%v, want 200", status, body)
	}
	if body["deleted"] != true || body["botId"] != env.botID {
		t.Fatalf("delete response = %v", body)
	}
	if _, err := env.st.GetBot(ctx, env.tenant, env.botID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted bot read err = %v, want ErrNotFound", err)
	}
}
