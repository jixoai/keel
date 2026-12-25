package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/modelcfg"
	"github.com/jixoai/keel/internal/store"
)

// committedUserMessage returns the stored payload of the committed
// user.message carrying requestID. The events table stores jsonb, so the
// read-back is the canonical form of what the edge wrote (Postgres decides key
// order and spacing); the assertion is on the content, not the bytes.
func committedUserMessage(t *testing.T, st *store.Store, tenant, session uuid.UUID, requestID string) (map[string]json.RawMessage, bool) {
	t.Helper()
	events, err := st.LoadEvents(context.Background(), tenant, session, 0, 100)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	for _, ev := range events {
		if ev.Kind != store.EventUserMessage {
			continue
		}
		var payload map[string]json.RawMessage
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			t.Fatalf("decode user message: %v", err)
		}
		var got string
		_ = json.Unmarshal(payload["requestId"], &got)
		if got == requestID {
			return payload, true
		}
	}
	return nil, false
}

// TestInputSelectionPersistsVerbatim pins the ledger rule: a vetted selection
// is stored with the input exactly as sent — including fields this server's
// own types do not know about — while an absent selection leaves the payload
// without the key (old clients keep their byte-identical shape).
func TestInputSelectionPersistsVerbatim(t *testing.T) {
	hs, st := newTestServer(t, func(c *Config) {
		// The product-layer stand-in: it knows providerId/modelId and nothing
		// else, like a validator backed by the resolved catalog.
		c.ValidateSelection = func(raw json.RawMessage) error {
			var sel struct {
				ProviderID string `json:"providerId"`
				ModelID    string `json:"modelId"`
			}
			if err := json.Unmarshal(raw, &sel); err != nil {
				return err
			}
			if sel.ProviderID == "" || sel.ModelID == "" {
				return errors.New("selection requires providerId and modelId")
			}
			return nil
		}
	})
	hc := hs.Client()
	tenant := uuid.NewString()
	session := inputSetup(t, hs, tenant)
	tenantID := uuid.MustParse(tenant)
	url := hs.URL + "/v1/sessions/" + session.String() + "/input"

	// futureOption is a field no Go struct in this server models: a re-encode
	// through the product vocabulary would drop it.
	sent := `{"providerId":"s2api","modelId":"deepseek-v4.1-flash","reasoningLevel":"high","futureOption":{"b":1,"a":2}}`
	body := map[string]any{
		"text":      "hello",
		"requestId": "sel-verbatim",
		"selection": json.RawMessage(sent),
	}
	if code := doJSON(t, hc, "POST", url, tenant, body, nil); code != 201 {
		t.Fatalf("selection input = %d, want 201", code)
	}
	payload, ok := committedUserMessage(t, st, tenantID, session, "sel-verbatim")
	if !ok {
		t.Fatal("no committed user.message for the selection input")
	}
	var stored, want map[string]any
	if err := json.Unmarshal(payload["selection"], &stored); err != nil {
		t.Fatalf("stored selection: %v", err)
	}
	if err := json.Unmarshal([]byte(sent), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(stored, want) {
		t.Fatalf("stored selection = %#v, want %#v", stored, want)
	}

	// A selection rides along with the delivery fact: the downgrade rule still
	// commits guide-as-queue, and the selection is stored either way.
	body = map[string]any{
		"text":      "steer",
		"requestId": "sel-guide",
		"delivery":  "guide",
		"selection": map[string]any{"providerId": "a6api", "modelId": "deepseek-v4.1-flash"},
	}
	if code := doJSON(t, hc, "POST", url, tenant, body, nil); code != 201 {
		t.Fatalf("selection+guide input = %d, want 201", code)
	}
	payload, ok = committedUserMessage(t, st, tenantID, session, "sel-guide")
	if !ok {
		t.Fatal("no committed user.message for the selection+guide input")
	}
	var delivery string
	if err := json.Unmarshal(payload["delivery"], &delivery); err != nil || delivery != "queue" {
		t.Fatalf("downgraded delivery = %q (err %v), want queue", delivery, err)
	}
	if _, present := payload["selection"]; !present {
		t.Fatal("selection was dropped from the downgraded guide input")
	}

	// No selection at all: the payload carries no key, exactly as before this
	// field existed (the idempotent-retry contract depends on it).
	body = map[string]any{"text": "plain", "requestId": "sel-absent"}
	if code := doJSON(t, hc, "POST", url, tenant, body, nil); code != 201 {
		t.Fatalf("plain input = %d, want 201", code)
	}
	payload, ok = committedUserMessage(t, st, tenantID, session, "sel-absent")
	if !ok {
		t.Fatal("no committed user.message for the plain input")
	}
	if _, present := payload["selection"]; present {
		t.Fatalf("absent selection was injected into the payload: %s", payload["selection"])
	}
}

// TestInputSelectionFailClosed: every selection the server cannot vet is a 400
// the moment it arrives, and nothing reaches the log.
func TestInputSelectionFailClosed(t *testing.T) {
	hs, st := newTestServer(t, func(c *Config) {
		c.ValidateSelection = func(raw json.RawMessage) error {
			var sel struct {
				ModelID string `json:"modelId"`
			}
			if err := json.Unmarshal(raw, &sel); err != nil {
				return err
			}
			if sel.ModelID == "" {
				return errors.New(`selection "modelId" is required`)
			}
			return nil
		}
	})
	hc := hs.Client()
	tenant := uuid.NewString()
	session := inputSetup(t, hs, tenant)
	tenantID := uuid.MustParse(tenant)
	url := hs.URL + "/v1/sessions/" + session.String() + "/input"

	cases := []struct {
		name     string
		request  map[string]any
		contains string
	}{
		{
			"validator rejects",
			map[string]any{"text": "hi", "requestId": "sel-invalid", "selection": map[string]any{"providerId": "s2api"}},
			`selection "modelId" is required`,
		},
		{
			"string is not an object",
			map[string]any{"text": "hi", "requestId": "sel-string", "selection": "s2api/deepseek"},
			"selection must be a JSON object",
		},
		{
			"array is not an object",
			map[string]any{"text": "hi", "requestId": "sel-array", "selection": []string{"s2api"}},
			"selection must be a JSON object",
		},
		{
			"null is not an object",
			map[string]any{"text": "hi", "requestId": "sel-null", "selection": nil},
			"selection must be a JSON object",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out struct {
				Error string `json:"error"`
			}
			if code := doJSON(t, hc, "POST", url, tenant, tc.request, &out); code != 400 {
				t.Fatalf("status = %d, want 400", code)
			}
			if !strings.Contains(out.Error, tc.contains) {
				t.Fatalf("error = %q, want it to contain %q", out.Error, tc.contains)
			}
		})
	}

	// Refusal happens before the commit: none of the refused request ids is in
	// the log.
	events, err := st.LoadEvents(context.Background(), tenantID, session, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if ev.Kind != store.EventUserMessage {
			continue
		}
		var payload struct {
			RequestID string `json:"requestId"`
		}
		_ = json.Unmarshal(ev.Payload, &payload)
		if strings.HasPrefix(payload.RequestID, "sel-") {
			t.Fatalf("a refused selection reached the log: %s", payload.RequestID)
		}
	}
}

// TestInputSelectionRefusedWithoutValidator: the shell with no wired product
// validator accepts nothing but absent fields — it must not store a selection
// it cannot honour.
func TestInputSelectionRefusedWithoutValidator(t *testing.T) {
	hs, st := newTestServer(t)
	hc := hs.Client()
	tenant := uuid.NewString()
	session := inputSetup(t, hs, tenant)
	tenantID := uuid.MustParse(tenant)

	var out struct {
		Error string `json:"error"`
	}
	body := map[string]any{"text": "hi", "requestId": "sel-unwired",
		"selection": map[string]any{"providerId": "s2api", "modelId": "deepseek-v4.1-flash"}}
	if code := doJSON(t, hc, "POST", hs.URL+"/v1/sessions/"+session.String()+"/input", tenant, body, &out); code != 400 {
		t.Fatalf("unwired selection = %d, want 400", code)
	}
	if !strings.Contains(out.Error, "selection is not supported by this server") {
		t.Fatalf("error = %q", out.Error)
	}
	events, err := st.LoadEvents(context.Background(), tenantID, session, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		var payload struct {
			RequestID string `json:"requestId"`
		}
		_ = json.Unmarshal(ev.Payload, &payload)
		if payload.RequestID == "sel-unwired" {
			t.Fatal("the refused selection reached the log")
		}
	}
}

// TestEdgeEventSelectionIsVetted pins the second door into the event log: the
// edge event endpoint must apply the same selection gate as POST /input.
// Without it a selection the server cannot honour is persisted verbatim, and
// the runner — which resolves the newest user.message carrying a selection —
// would fail every later attempt of that session before any commit, which no
// client-side retry can recover from.
func TestEdgeEventSelectionIsVetted(t *testing.T) {
	hs, st := newTestServer(t, func(c *Config) {
		c.ValidateSelection = func(raw json.RawMessage) error {
			var sel struct {
				TeamBotID string `json:"teamBotId"`
			}
			if err := json.Unmarshal(raw, &sel); err != nil {
				return err
			}
			if sel.TeamBotID != "" {
				return errors.New(`selection binding is not available: teamBotId "` + sel.TeamBotID + `" does not exist`)
			}
			return nil
		}
	})
	hc := hs.Client()
	tenant := uuid.NewString()
	session := inputSetup(t, hs, tenant)
	tenantID := uuid.MustParse(tenant)
	url := hs.URL + "/v1/sessions/" + session.String() + "/events"

	var out struct {
		Error string `json:"error"`
	}
	body := map[string]any{
		"kind": "user.message",
		"payload": map[string]any{
			"text":      "smuggle a binding",
			"requestId": "evt-bad-team",
			"selection": map[string]any{"teamBotId": "team_x", "botId": "bot_nope"},
		},
	}
	if code := doJSON(t, hc, "POST", url, tenant, body, &out); code != 400 {
		t.Fatalf("edge event with an unresolvable selection = %d (%+v), want 400", code, out)
	}
	if !strings.Contains(out.Error, "team_x") {
		t.Fatalf("error should name the refused binding, got %q", out.Error)
	}
	events, err := st.LoadEvents(context.Background(), tenantID, session, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		var payload struct {
			RequestID string `json:"requestId"`
		}
		_ = json.Unmarshal(ev.Payload, &payload)
		if payload.RequestID == "evt-bad-team" {
			t.Fatal("the refused selection reached the log through the edge event door")
		}
	}

	// A selection-free edge event still passes byte-for-byte (the gate must not
	// narrow the endpoint's contract).
	ok := map[string]any{"kind": "user.message",
		"payload": map[string]any{"text": "plain", "requestId": "evt-plain"}}
	if code := doJSON(t, hc, "POST", url, tenant, ok, nil); code != 201 {
		t.Fatalf("selection-free edge event = %d, want 201", code)
	}
}

// TestInputSelectionRefusesRetiredAgentKeys pins A4.2b3a's dead-key rule at the
// HTTP edge: a selection fact that still says agentId/teamId is an unknown-key
// 400 (never a silent no-op), while the botId/teamBotId spellings are accepted.
func TestInputSelectionRefusesRetiredAgentKeys(t *testing.T) {
	hs, _ := newTestServer(t, func(c *Config) {
		c.ValidateSelection = func(raw json.RawMessage) error {
			return modelcfg.ValidateSelectionFact(raw)
		}
	})
	hc := hs.Client()
	tenant := uuid.NewString()
	session := inputSetup(t, hs, tenant)
	url := hs.URL + "/v1/sessions/" + session.String() + "/input"
	for _, retired := range []map[string]any{
		{"agentId": "agent_legacy"},
		{"teamId": "team_legacy"},
	} {
		code := doJSON(t, hc, "POST", url, tenant, map[string]any{
			"text": "hello", "requestId": uuid.NewString(), "selection": retired,
		}, nil)
		if code != 400 {
			t.Fatalf("retired selection %v = %d, want 400", retired, code)
		}
	}
	if code := doJSON(t, hc, "POST", url, tenant, map[string]any{
		"text": "hello", "requestId": uuid.NewString(),
		"selection": map[string]any{"botId": "bot_1", "modelId": "m", "providerId": "p"},
	}, nil); code != 201 {
		t.Fatalf("botId selection = %d, want 201", code)
	}
}

// P1-3: the HTTP input edge must use the session-aware binding gate when the
// product layer wires it. A team selection whose captain is not an executable
// text model is refused before the event is committed, and the gate receives
// the request's tenant and session (the same identity the attempt will use).
func TestInputSelectionUsesSessionAwareCaptainGate(t *testing.T) {
	var gotTenant, gotSession uuid.UUID
	hs, st := newTestServer(t, func(c *Config) {
		c.ValidateSessionSelection = func(_ context.Context, tenantID, sessionID uuid.UUID, _ json.RawMessage) error {
			gotTenant, gotSession = tenantID, sessionID
			return &botteam.ValidationError{Errors: []botteam.FieldError{{
				Field: "defaultModel", Code: botteam.CodeCaptainRequiresTextModel,
				Message: `captain "judge": model is a decision family model`,
			}}}
		}
	})
	hc := hs.Client()
	tenant := uuid.NewString()
	session := inputSetup(t, hs, tenant)
	tenantID := uuid.MustParse(tenant)

	var out struct {
		Error string `json:"error"`
	}
	body := map[string]any{
		"text":      "run the team",
		"requestId": "captain-gate",
		"selection": map[string]any{"teamBotId": "judge-team"},
	}
	url := hs.URL + "/v1/sessions/" + session.String() + "/input"
	if code := doJSON(t, hc, "POST", url, tenant, body, &out); code != 400 {
		t.Fatalf("captain refusal = %d (%+v), want 400", code, out)
	}
	if !strings.Contains(out.Error, botteam.CodeCaptainRequiresTextModel) {
		t.Fatalf("error does not name the captain refusal: %q", out.Error)
	}
	if gotTenant != tenantID || gotSession != session {
		t.Fatalf("gate got tenant/session %s/%s, want %s/%s", gotTenant, gotSession, tenantID, session)
	}
	events, err := st.LoadEvents(context.Background(), tenantID, session, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		var payload struct {
			RequestID string `json:"requestId"`
		}
		_ = json.Unmarshal(ev.Payload, &payload)
		if payload.RequestID == "captain-gate" {
			t.Fatal("the refused captain selection reached the log")
		}
	}
}
