package harnessapi

// Bot media model HTTP surface (change keel-bot-media-models, jixoai/keel#133
// PR1): the write edge accepts the document, the catalog refuses an
// unexecutable reference, the read projection is backward compatible, and the
// clear semantics match the existing PATCH contract. The store is the real
// SQLite tenant-file backend, so the round trip is the same one production
// uses.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/modelcfg"
	"github.com/jixoai/keel/internal/store"
)

// mediaCatalog builds the tenant model catalog these tests validate against:
// one text model, one executable image model, one executable video model and
// one disabled image model. Every provider is visible and executable.
func mediaCatalog() stubCatalog {
	provider := func(id string) modelcfg.ProviderView {
		return modelcfg.ProviderView{
			ProviderID:   id,
			Name:         id,
			ProviderType: modelcfg.ProviderTypeImage,
			SurfaceKind:  modelcfg.SurfaceKindImage,
			Visibility:   modelcfg.VisibilityVisible,
			Access:       modelcfg.Access{Type: modelcfg.AccessTypeNone},
			Executable:   true,
			Selectable:   true,
		}
	}
	model := func(providerID, modelID, family string, enabled, executable bool) modelcfg.ModelView {
		return modelcfg.ModelView{
			ProviderID:   providerID,
			ModelID:      modelID,
			ProviderType: family,
			SurfaceKind:  modelcfg.SurfaceKindForType(family),
			Enabled:      enabled,
			Executable:   executable,
		}
	}
	text := provider("textprov")
	text.ProviderType = modelcfg.ProviderTypeLLM
	text.SurfaceKind = modelcfg.SurfaceKindLLM
	text.Models = []modelcfg.ModelView{
		model("textprov", "text-1", modelcfg.ProviderTypeLLM, true, true),
	}
	image := provider("imgprov")
	image.Models = []modelcfg.ModelView{
		model("imgprov", "img-1", modelcfg.ProviderTypeImage, true, true),
		model("imgprov", "img-off", modelcfg.ProviderTypeImage, false, true),
		model("imgprov", "img-broken", modelcfg.ProviderTypeImage, true, false),
	}
	video := provider("vidprov")
	video.ProviderType = modelcfg.ProviderTypeVideo
	video.SurfaceKind = modelcfg.SurfaceKindVideo
	video.Models = []modelcfg.ModelView{
		model("vidprov", "vid-1", modelcfg.ProviderTypeVideo, true, true),
	}
	// A visible provider missing its base URL/credential: the resolver marks it
	// neither executable nor selectable, while its member model still carries
	// enabled/executable=true, so only the provider-level gate can refuse a
	// reference to it. This is the exact state a settings save leaves behind
	// when a provider is half-configured.
	dead := provider("deadprov")
	dead.Executable = false
	dead.Selectable = false
	dead.Models = []modelcfg.ModelView{
		model("deadprov", "dead-1", modelcfg.ProviderTypeImage, true, true),
	}
	return stubCatalog{
		providers: []modelcfg.ProviderView{text, image, video, dead},
		models: []modelcfg.ModelView{
			text.Models[0], image.Models[0], image.Models[1], image.Models[2], video.Models[0],
		},
	}
}

// newMediaBotAPI opens the real SQLite identity store plus a catalog seam.
func newMediaBotAPI(t *testing.T, catalog ModelCatalog) (*Server, *store.Store, uuid.UUID, *fakeAccess) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "bot-media-http.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "media-http-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	actor, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "actor-" + tenant.String()[:8],
		DisplayName: "Actor", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	fa := &fakeAccess{
		principal: access.Principal{TenantID: tenant, AccountID: actor.ID},
		// The relation filter is exercised by the identity suites; these media
		// tests need the list to return what the store holds.
		visibleAll: true,
	}
	cfg := Config{Identity: st, Access: fa, Logger: testLogger()}
	if catalog != nil {
		cfg.Models = catalog
	}
	return New(cfg), st, tenant, fa
}

// createMediaBot creates a Bot through the HTTP edge (inline identity so the
// request carries no pre-made profile) and returns its id.
func createMediaBot(t *testing.T, api *Server, tenant uuid.UUID, suffix string) string {
	t.Helper()
	recorder := postBot(t, api, tenant, map[string]any{
		"botId":     "bot-media-" + suffix,
		"name":      "Media " + suffix,
		"modelKind": "text",
		"defaultModel": map[string]any{
			"providerId": "textprov", "modelId": "text-1",
		},
		"account": map[string]any{"username": "media-" + suffix + "-" + tenant.String()[:8], "displayName": "Media"},
		"persona": map[string]any{"name": "Media", "instruction": "Be precise."},
	})
	if recorder.Code != http.StatusCreated {
		t.Fatalf("create bot status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	return "bot-media-" + suffix
}

// patchBotRaw sends a raw PATCH body so a test can express null/omitted fields
// (the shared patchBot helper marshals a Go value and cannot spell "media":null).
func patchBotRaw(t *testing.T, api *Server, tenant uuid.UUID, botID, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPatch, "/v1/bots/"+botID, bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", tenant.String())
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	return rec
}

// getBotBody answers the single-bot projection as the raw JSON document, so a
// test can assert field presence (not just decoded zero values).
func getBotBody(t *testing.T, api *Server, tenant uuid.UUID, botID string) map[string]json.RawMessage {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/v1/bots/"+botID, nil)
	req.Header.Set("X-Tenant-ID", tenant.String())
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET bot status = %d body=%s", rec.Code, rec.Body.String())
	}
	var envelope struct {
		Bot map[string]json.RawMessage `json:"bot"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode bot body: %v (%s)", err, rec.Body.String())
	}
	return envelope.Bot
}

// botMediaOf decodes the media document of a GET answer.
func botMediaOf(t *testing.T, bot map[string]json.RawMessage) map[string]map[string]string {
	t.Helper()
	raw, present := bot["media"]
	if !present {
		return map[string]map[string]string{}
	}
	var media map[string]map[string]string
	if err := json.Unmarshal(raw, &media); err != nil {
		t.Fatalf("decode media: %v (%s)", err, raw)
	}
	return media
}

func TestBotMediaModelsHTTPWriteReadClear(t *testing.T) {
	api, _, tenant, _ := newMediaBotAPI(t, mediaCatalog())
	botID := createMediaBot(t, api, tenant, "rw")

	// A freshly created Bot declares no media model: the field must be absent
	// (the pre-media response shape), not an empty object.
	if bot := getBotBody(t, api, tenant, botID); bot["media"] != nil {
		t.Fatalf("unset media leaked into the projection: %s", bot["media"])
	}

	// Write both families and read them back.
	written := patchBotRaw(t, api, tenant, botID, `{
	  "media": {"image": {"providerId": "imgprov", "modelId": "img-1"},
	            "video": {"providerId": "vidprov", "modelId": "vid-1"}}}`)
	if written.Code != http.StatusOK {
		t.Fatalf("write status = %d body=%s", written.Code, written.Body.String())
	}
	media := botMediaOf(t, getBotBody(t, api, tenant, botID))
	if media["image"]["providerId"] != "imgprov" || media["image"]["modelId"] != "img-1" {
		t.Fatalf("image after write = %+v", media["image"])
	}
	if media["video"]["providerId"] != "vidprov" || media["video"]["modelId"] != "vid-1" {
		t.Fatalf("video after write = %+v", media["video"])
	}

	// The list projection carries the same document.
	listReq := httptest.NewRequest(http.MethodGet, "/v1/bots", nil)
	listReq.Header.Set("X-Tenant-ID", tenant.String())
	listRec := httptest.NewRecorder()
	api.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list status = %d body=%s", listRec.Code, listRec.Body.String())
	}
	var listed struct {
		Bots []struct {
			BotID string `json:"botId"`
			Media *struct {
				Image struct {
					ProviderID string `json:"providerId"`
					ModelID    string `json:"modelId"`
				} `json:"image"`
			} `json:"media"`
		} `json:"bots"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode list: %v (%s)", err, listRec.Body.String())
	}
	var found bool
	for _, item := range listed.Bots {
		if item.BotID == botID {
			found = true
			if item.Media == nil || item.Media.Image.ProviderID != "imgprov" || item.Media.Image.ModelID != "img-1" {
				t.Fatalf("list projection lost the image reference: %+v", item.Media)
			}
		}
	}
	if !found {
		t.Fatalf("created bot missing from list: %s", listRec.Body.String())
	}

	// A PATCH that does not name media keeps both references untouched.
	renamed := patchBotRaw(t, api, tenant, botID, `{"name":"Renamed"}`)
	if renamed.Code != http.StatusOK {
		t.Fatalf("rename status = %d body=%s", renamed.Code, renamed.Body.String())
	}
	media = botMediaOf(t, getBotBody(t, api, tenant, botID))
	if media["image"]["providerId"] != "imgprov" || media["video"]["providerId"] != "vidprov" {
		t.Fatalf("omitted media did not stay put: %+v", media)
	}

	// A media object replaces the WHOLE document: naming only image clears the
	// video family even though image itself did not change. A client that edits
	// one family must name the other family in the same object (the CLI does
	// this carry-over) — this is the documented "object = whole replacement".
	imageOnly := patchBotRaw(t, api, tenant, botID,
		`{"media": {"image": {"providerId": "imgprov", "modelId": "img-1"}}}`)
	if imageOnly.Code != http.StatusOK {
		t.Fatalf("image-only status = %d body=%s", imageOnly.Code, imageOnly.Body.String())
	}
	media = botMediaOf(t, getBotBody(t, api, tenant, botID))
	if media["image"]["modelId"] != "img-1" {
		t.Fatalf("image-only write lost image: %+v", media)
	}
	if _, present := media["video"]; present {
		t.Fatalf("image-only object kept the omitted video family: %+v", media)
	}

	// Restore both families for the clear-one-family scenarios below.
	restore := patchBotRaw(t, api, tenant, botID, `{
	  "media": {"image": {"providerId": "imgprov", "modelId": "img-1"},
	            "video": {"providerId": "vidprov", "modelId": "vid-1"}}}`)
	if restore.Code != http.StatusOK {
		t.Fatalf("restore status = %d body=%s", restore.Code, restore.Body.String())
	}

	// media:null is the same no-op as an omitted field, exactly like the
	// existing defaultModel contract (a null pointer keeps the stored document).
	nulled := patchBotRaw(t, api, tenant, botID, `{"media": null}`)
	if nulled.Code != http.StatusOK {
		t.Fatalf("null media status = %d body=%s", nulled.Code, nulled.Body.String())
	}
	media = botMediaOf(t, getBotBody(t, api, tenant, botID))
	if media["image"]["modelId"] != "img-1" || media["video"]["modelId"] != "vid-1" {
		t.Fatalf("media:null unexpectedly changed the document: %+v", media)
	}

	// Clearing one family while keeping the other is expressed by naming BOTH
	// families in the replacement object: the empty image pair clears image and
	// the complete video pair keeps video.
	clearedImage := patchBotRaw(t, api, tenant, botID, `{
	  "media": {"image": {"providerId": "", "modelId": ""},
	            "video": {"providerId": "vidprov", "modelId": "vid-1"}}}`)
	if clearedImage.Code != http.StatusOK {
		t.Fatalf("clear image status = %d body=%s", clearedImage.Code, clearedImage.Body.String())
	}
	media = botMediaOf(t, getBotBody(t, api, tenant, botID))
	if _, present := media["image"]; present {
		t.Fatalf("cleared image reference is still projected: %+v", media)
	}
	if media["video"]["modelId"] != "vid-1" {
		t.Fatalf("clearing image disturbed video: %+v", media)
	}

	// Restore both again, then pin the single-family clear shape: an object that
	// names only image with an empty pair replaces the document with an empty
	// one, so video is cleared too (the omitted family is not carried over).
	restore = patchBotRaw(t, api, tenant, botID, `{
	  "media": {"image": {"providerId": "imgprov", "modelId": "img-1"},
	            "video": {"providerId": "vidprov", "modelId": "vid-1"}}}`)
	if restore.Code != http.StatusOK {
		t.Fatalf("second restore status = %d body=%s", restore.Code, restore.Body.String())
	}
	clearedSingle := patchBotRaw(t, api, tenant, botID,
		`{"media": {"image": {"providerId": "", "modelId": ""}}}`)
	if clearedSingle.Code != http.StatusOK {
		t.Fatalf("single-family clear status = %d body=%s", clearedSingle.Code, clearedSingle.Body.String())
	}
	if bot := getBotBody(t, api, tenant, botID); bot["media"] != nil {
		t.Fatalf("single-family clear kept the omitted family: %s", bot["media"])
	}

	// Restore both and pin {} as the explicit whole-field clear, which is
	// distinct from an omitted field (that one kept the document above).
	restore = patchBotRaw(t, api, tenant, botID, `{
	  "media": {"image": {"providerId": "imgprov", "modelId": "img-1"},
	            "video": {"providerId": "vidprov", "modelId": "vid-1"}}}`)
	if restore.Code != http.StatusOK {
		t.Fatalf("third restore status = %d body=%s", restore.Code, restore.Body.String())
	}
	emptied := patchBotRaw(t, api, tenant, botID, `{"media": {}}`)
	if emptied.Code != http.StatusOK {
		t.Fatalf("empty media status = %d body=%s", emptied.Code, emptied.Body.String())
	}
	if bot := getBotBody(t, api, tenant, botID); bot["media"] != nil {
		t.Fatalf("media:{} did not clear the document: %s", bot["media"])
	}

	// A PATCH that omits media after a clear does not resurrect it.
	renamed = patchBotRaw(t, api, tenant, botID, `{"name":"Still Cleared"}`)
	if renamed.Code != http.StatusOK {
		t.Fatalf("rename after clear status = %d body=%s", renamed.Code, renamed.Body.String())
	}
	if bot := getBotBody(t, api, tenant, botID); bot["media"] != nil {
		t.Fatalf("clear was not sticky: %s", bot["media"])
	}
}

// TestBotMediaModelsCreateWithMedia pins the create path end to end: POST
// /v1/bots accepts a media document in the same request that mints the
// identity, validates it against the catalog before any row is written, and
// the created Bot reads the document back.
func TestBotMediaModelsCreateWithMedia(t *testing.T) {
	api, _, tenant, _ := newMediaBotAPI(t, mediaCatalog())
	recorder := postBot(t, api, tenant, map[string]any{
		"botId":     "bot-media-create",
		"name":      "Media Create",
		"modelKind": "text",
		"defaultModel": map[string]any{
			"providerId": "textprov", "modelId": "text-1",
		},
		"media": map[string]any{
			"image": map[string]any{"providerId": "imgprov", "modelId": "img-1"},
			"video": map[string]any{"providerId": "vidprov", "modelId": "vid-1"},
		},
		"account": map[string]any{
			"username": "media-create-" + tenant.String()[:8], "displayName": "Media Create",
		},
		"persona": map[string]any{"name": "Media Create", "instruction": "Be precise."},
	})
	if recorder.Code != http.StatusCreated {
		t.Fatalf("create with media status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	media := botMediaOf(t, getBotBody(t, api, tenant, "bot-media-create"))
	if media["image"]["providerId"] != "imgprov" || media["image"]["modelId"] != "img-1" {
		t.Fatalf("created image reference = %+v", media["image"])
	}
	if media["video"]["providerId"] != "vidprov" || media["video"]["modelId"] != "vid-1" {
		t.Fatalf("created video reference = %+v", media["video"])
	}
}

func TestBotMediaModelsHTTPHalfReferenceRefused(t *testing.T) {
	api, _, tenant, _ := newMediaBotAPI(t, mediaCatalog())
	botID := createMediaBot(t, api, tenant, "half")

	for _, body := range []string{
		`{"media": {"image": {"providerId": "imgprov"}}}`,
		`{"media": {"video": {"modelId": "vid-1"}}}`,
	} {
		recorder := patchBotRaw(t, api, tenant, botID, body)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("half reference status = %d body=%s", recorder.Code, recorder.Body.String())
		}
		var payload struct {
			Fields []struct {
				Field string `json:"field"`
				Code  string `json:"code"`
			} `json:"fields"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode refusal: %v (%s)", err, recorder.Body.String())
		}
		if len(payload.Fields) != 1 || payload.Fields[0].Code != "incomplete_model" {
			t.Fatalf("refusal fields = %+v body=%s", payload.Fields, recorder.Body.String())
		}
		want := "media.image"
		if payload.Fields[0].Field != want && payload.Fields[0].Field != "media.video" {
			t.Fatalf("refusal field = %q, want media.image or media.video", payload.Fields[0].Field)
		}
	}
	// Nothing was written.
	if bot := getBotBody(t, api, tenant, botID); bot["media"] != nil {
		t.Fatalf("a refused write persisted: %s", bot["media"])
	}
}

func TestBotMediaModelsCatalogValidation(t *testing.T) {
	api, _, tenant, _ := newMediaBotAPI(t, mediaCatalog())
	botID := createMediaBot(t, api, tenant, "catalog")

	// A text model in the image slot is the wrong family.
	wrongFamily := patchBotRaw(t, api, tenant, botID,
		`{"media": {"image": {"providerId": "textprov", "modelId": "text-1"}}}`)
	if wrongFamily.Code != http.StatusBadRequest {
		t.Fatalf("wrong-family status = %d body=%s", wrongFamily.Code, wrongFamily.Body.String())
	}
	if fields := refusalFields(t, wrongFamily.Body.Bytes()); len(fields) != 1 ||
		fields[0].Field != "media.image" || fields[0].Code != "invalid_model_family" {
		t.Fatalf("wrong-family fields = %+v", fields)
	}

	// An unknown model is refused.
	missing := patchBotRaw(t, api, tenant, botID,
		`{"media": {"video": {"providerId": "vidprov", "modelId": "vid-404"}}}`)
	if missing.Code != http.StatusBadRequest {
		t.Fatalf("missing-model status = %d body=%s", missing.Code, missing.Body.String())
	}
	if fields := refusalFields(t, missing.Body.Bytes()); len(fields) != 1 ||
		fields[0].Field != "media.video" || fields[0].Code != "missing_model" {
		t.Fatalf("missing-model fields = %+v", fields)
	}

	// A disabled model and an incomplete model are refused with their own code.
	for _, test := range []struct{ modelID, code string }{
		{"img-off", "model_not_executable"},
		{"img-broken", "model_not_executable"},
	} {
		recorder := patchBotRaw(t, api, tenant, botID,
			`{"media": {"image": {"providerId": "imgprov", "modelId": "`+test.modelID+`"}}}`)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d body=%s", test.modelID, recorder.Code, recorder.Body.String())
		}
		if fields := refusalFields(t, recorder.Body.Bytes()); len(fields) != 1 ||
			fields[0].Field != "media.image" || fields[0].Code != test.code {
			t.Fatalf("%s fields = %+v", test.modelID, fields)
		}
	}

	// A provider whose credential did not resolve is refused even when the
	// member model's own flags are true: the reference could never run.
	deadProvider := patchBotRaw(t, api, tenant, botID,
		`{"media": {"image": {"providerId": "deadprov", "modelId": "dead-1"}}}`)
	if deadProvider.Code != http.StatusBadRequest {
		t.Fatalf("dead-provider status = %d body=%s", deadProvider.Code, deadProvider.Body.String())
	}
	if fields := refusalFields(t, deadProvider.Body.Bytes()); len(fields) != 1 ||
		fields[0].Field != "media.image" || fields[0].Code != "model_not_executable" {
		t.Fatalf("dead-provider fields = %+v", fields)
	}

	// Nothing persisted through the refusals.
	if bot := getBotBody(t, api, tenant, botID); bot["media"] != nil {
		t.Fatalf("a refused catalog write persisted: %s", bot["media"])
	}
}

// TestBotMediaModelsStoredReferencesDoNotLockUnrelatedUpdates pins the
// save-honesty boundary: a PATCH validates only the families it names. After a
// settings change disables a stored model, rename/defaultModel/harness edits
// still succeed; touching the disabled family is refused; clearing the document
// is the repair path and a later valid write works again.
func TestBotMediaModelsStoredReferencesDoNotLockUnrelatedUpdates(t *testing.T) {
	api, st, tenant, fa := newMediaBotAPI(t, mediaCatalog())
	botID := createMediaBot(t, api, tenant, "drift")
	write := patchBotRaw(t, api, tenant, botID, `{
	  "media": {"image": {"providerId": "imgprov", "modelId": "img-1"},
	            "video": {"providerId": "vidprov", "modelId": "vid-1"}}}`)
	if write.Code != http.StatusOK {
		t.Fatalf("write status = %d body=%s", write.Code, write.Body.String())
	}

	// Settings replaced the model document: the stored image model is now
	// disabled. The Bot document itself did not change.
	driftedCatalog := mediaCatalog()
	for providerIndex := range driftedCatalog.providers {
		if driftedCatalog.providers[providerIndex].ProviderID != "imgprov" {
			continue
		}
		for modelIndex := range driftedCatalog.providers[providerIndex].Models {
			if driftedCatalog.providers[providerIndex].Models[modelIndex].ModelID == "img-1" {
				driftedCatalog.providers[providerIndex].Models[modelIndex].Enabled = false
			}
		}
	}
	drifted := New(Config{Identity: st, Access: fa, Logger: testLogger(), Models: driftedCatalog})

	// An unrelated edit does not re-validate the stored reference.
	for _, body := range []string{
		`{"name":"Renamed After Drift"}`,
		`{"defaultModel":{"providerId":"textprov","modelId":"text-1"}}`,
		`{"harness":{"tools":[],"context":{"permissions":[]}}}`,
		`{"archived":false}`,
	} {
		recorder := patchBotRaw(t, drifted, tenant, botID, body)
		if recorder.Code != http.StatusOK {
			t.Fatalf("unrelated patch %s = %d body=%s", body, recorder.Code, recorder.Body.String())
		}
	}
	media := botMediaOf(t, getBotBody(t, drifted, tenant, botID))
	if media["image"]["modelId"] != "img-1" || media["video"]["modelId"] != "vid-1" {
		t.Fatalf("unrelated updates disturbed stored media: %+v", media)
	}

	// Touching the now-disabled family is refused (the request named it).
	touched := patchBotRaw(t, drifted, tenant, botID,
		`{"media": {"image": {"providerId": "imgprov", "modelId": "img-1"}}}`)
	if touched.Code != http.StatusBadRequest {
		t.Fatalf("touch disabled status = %d body=%s", touched.Code, touched.Body.String())
	}
	if fields := refusalFields(t, touched.Body.Bytes()); len(fields) != 1 ||
		fields[0].Field != "media.image" || fields[0].Code != "model_not_executable" {
		t.Fatalf("touch disabled fields = %+v", fields)
	}

	// Replacing the document with the still-valid video family is allowed; the
	// whole-replacement rule clears the stale image instead of carrying it.
	replaced := patchBotRaw(t, drifted, tenant, botID,
		`{"media": {"video": {"providerId": "vidprov", "modelId": "vid-1"}}}`)
	if replaced.Code != http.StatusOK {
		t.Fatalf("replace with video status = %d body=%s", replaced.Code, replaced.Body.String())
	}
	media = botMediaOf(t, getBotBody(t, drifted, tenant, botID))
	if _, present := media["image"]; present {
		t.Fatalf("stale image survived a whole-document replacement: %+v", media)
	}

	// {} is the explicit clear, and the still-healthy catalog can then write a
	// new reference (the repair path after a settings change).
	cleared := patchBotRaw(t, drifted, tenant, botID, `{"media": {}}`)
	if cleared.Code != http.StatusOK {
		t.Fatalf("clear status = %d body=%s", cleared.Code, cleared.Body.String())
	}
	if bot := getBotBody(t, drifted, tenant, botID); bot["media"] != nil {
		t.Fatalf("clear left media behind: %s", bot["media"])
	}
	repair := patchBotRaw(t, api, tenant, botID,
		`{"media": {"image": {"providerId": "imgprov", "modelId": "img-1"}}}`)
	if repair.Code != http.StatusOK {
		t.Fatalf("repair status = %d body=%s", repair.Code, repair.Body.String())
	}
	media = botMediaOf(t, getBotBody(t, api, tenant, botID))
	if media["image"]["modelId"] != "img-1" {
		t.Fatalf("repair did not persist: %+v", media)
	}
}

// TestBotMediaModelsShapeOnlyWithoutCatalog pins the missing-seam policy: a
// deployment with no model catalog still accepts a shape-valid reference (the
// run path fails closed later), exactly like validateHarnessTools with a nil
// ToolExists.
// TestBotMediaModelsRenameSucceedsAfterModelDisabled is the focused stale-media
// regression: the stored reference may point at a model settings has since
// disabled, and a rename-only PATCH must still succeed with the document intact.
// The stale reference is a run-time fail-closed fact (PR2), not a write lock.
func TestBotMediaModelsRenameSucceedsAfterModelDisabled(t *testing.T) {
	api, st, tenant, fa := newMediaBotAPI(t, mediaCatalog())
	botID := createMediaBot(t, api, tenant, "stale-rename")
	write := patchBotRaw(t, api, tenant, botID,
		`{"media": {"image": {"providerId": "imgprov", "modelId": "img-1"}}}`)
	if write.Code != http.StatusOK {
		t.Fatalf("write status = %d body=%s", write.Code, write.Body.String())
	}

	driftedCatalog := mediaCatalog()
	for providerIndex := range driftedCatalog.providers {
		if driftedCatalog.providers[providerIndex].ProviderID != "imgprov" {
			continue
		}
		for modelIndex := range driftedCatalog.providers[providerIndex].Models {
			if driftedCatalog.providers[providerIndex].Models[modelIndex].ModelID == "img-1" {
				driftedCatalog.providers[providerIndex].Models[modelIndex].Enabled = false
			}
		}
	}
	drifted := New(Config{Identity: st, Access: fa, Logger: testLogger(), Models: driftedCatalog})

	renamed := patchBotRaw(t, drifted, tenant, botID, `{"name":"Renamed After Disable"}`)
	if renamed.Code != http.StatusOK {
		t.Fatalf("rename-only status = %d body=%s (stale media locked an unrelated write)",
			renamed.Code, renamed.Body.String())
	}
	bot := getBotBody(t, drifted, tenant, botID)
	var name string
	if err := json.Unmarshal(bot["name"], &name); err != nil || name != "Renamed After Disable" {
		t.Fatalf("rename did not persist: name=%q err=%v", name, err)
	}
	media := botMediaOf(t, bot)
	if media["image"]["providerId"] != "imgprov" || media["image"]["modelId"] != "img-1" {
		t.Fatalf("rename disturbed the stale reference: %+v", media["image"])
	}

	// Naming the disabled family is still refused: only an untouched document
	// skips catalog re-validation.
	touched := patchBotRaw(t, drifted, tenant, botID,
		`{"media": {"image": {"providerId": "imgprov", "modelId": "img-1"}}}`)
	if touched.Code != http.StatusBadRequest {
		t.Fatalf("touch disabled status = %d body=%s", touched.Code, touched.Body.String())
	}
}

// TestBotMediaModelsStoredHalfReferenceDoesNotLockUnrelatedUpdates pins the
// shape half of the same rule: a stored document that is already a half
// reference (a row written before this edge existed, or by a non-HTTP writer)
// must not make every later PATCH a 400. The untouched document is carried
// verbatim; only a request that names the broken family is refused.
func TestBotMediaModelsStoredHalfReferenceDoesNotLockUnrelatedUpdates(t *testing.T) {
	api, st, tenant, _ := newMediaBotAPI(t, mediaCatalog())
	botID := createMediaBot(t, api, tenant, "stored-half")
	stored, err := st.GetBot(context.Background(), tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	// Bypass the edge once: the store accepts a shape-valid object whose
	// image family is a half reference (the domain check lives at the edge).
	stored.MediaModels = json.RawMessage(`{"image":{"providerId":"imgprov"}}`)
	if _, err := st.UpdateBot(context.Background(), stored, false); err != nil {
		t.Fatalf("seed stored half reference: %v", err)
	}

	renamed := patchBotRaw(t, api, tenant, botID, `{"name":"Renamed Around Half"}`)
	if renamed.Code != http.StatusOK {
		t.Fatalf("rename-only status = %d body=%s (a stored half reference locked an unrelated write)",
			renamed.Code, renamed.Body.String())
	}
	bot := getBotBody(t, api, tenant, botID)
	var name string
	if err := json.Unmarshal(bot["name"], &name); err != nil || name != "Renamed Around Half" {
		t.Fatalf("rename did not persist: name=%q err=%v", name, err)
	}
	if raw := string(bot["media"]); !strings.Contains(raw, `"providerId":"imgprov"`) {
		t.Fatalf("rename disturbed the stored document: %s", raw)
	}

	// Naming a family is judged as a shape, so the same half reference is
	// refused when the request supplies it.
	touched := patchBotRaw(t, api, tenant, botID,
		`{"media": {"image": {"providerId": "imgprov"}}}`)
	if touched.Code != http.StatusBadRequest {
		t.Fatalf("touched half status = %d body=%s", touched.Code, touched.Body.String())
	}
	if fields := refusalFields(t, touched.Body.Bytes()); len(fields) != 1 ||
		fields[0].Field != "media.image" || fields[0].Code != "incomplete_model" {
		t.Fatalf("touched half fields = %+v", fields)
	}
}

func TestBotMediaModelsShapeOnlyWithoutCatalog(t *testing.T) {
	api, _, tenant, _ := newMediaBotAPI(t, nil)
	botID := createMediaBot(t, api, tenant, "noshape")
	recorder := patchBotRaw(t, api, tenant, botID,
		`{"media": {"image": {"providerId": "nobody", "modelId": "nothing"}}}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("shape-only status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	media := botMediaOf(t, getBotBody(t, api, tenant, botID))
	if media["image"]["providerId"] != "nobody" {
		t.Fatalf("shape-only write = %+v", media)
	}
}

// TestBotMediaModelsPermissionBoundary pins that a media edit is a bot.manage
// action: without the key the write is denied before any row changes, and the
// reference itself never asks for media.invoke.
func TestBotMediaModelsPermissionBoundary(t *testing.T) {
	api, _, tenant, fa := newMediaBotAPI(t, mediaCatalog())
	botID := createMediaBot(t, api, tenant, "perm")

	fa.decisions = map[string]access.Decision{
		access.KeyBotManage: {Allow: false, Key: access.KeyBotManage,
			Reason: access.ReasonMissingGrant, Detail: "test denial"},
	}
	denied := patchBotRaw(t, api, tenant, botID,
		`{"media": {"image": {"providerId": "imgprov", "modelId": "img-1"}}}`)
	if denied.Code != http.StatusForbidden {
		t.Fatalf("denied status = %d body=%s", denied.Code, denied.Body.String())
	}
	fa.decisions = nil
	if bot := getBotBody(t, api, tenant, botID); bot["media"] != nil {
		t.Fatalf("a denied write persisted: %s", bot["media"])
	}

	// The same write with bot.manage is allowed even though the Harness holds
	// no media.invoke: the reference is a model fact, not a permission.
	allowed := patchBotRaw(t, api, tenant, botID,
		`{"media": {"image": {"providerId": "imgprov", "modelId": "img-1"}}}`)
	if allowed.Code != http.StatusOK {
		t.Fatalf("allowed status = %d body=%s", allowed.Code, allowed.Body.String())
	}
}

// TestBotMediaModelsTenantBoundary pins the isolation facts the media write
// inherits: a forged tenant header cannot reach the Bot, a foreign tenant
// cannot read it, and a reader without bot.read is denied before the row is
// read.
func TestBotMediaModelsTenantBoundary(t *testing.T) {
	api, _, tenant, fa := newMediaBotAPI(t, mediaCatalog())
	botID := createMediaBot(t, api, tenant, "tenant")

	// A forged/unknown tenant header: the access seam's principal is still the
	// real tenant, while the route's tenant is the foreign one, so the Bot
	// resource check fails closed (403/404, never 200 with the document).
	foreign := uuid.New()
	foreignReq := httptest.NewRequest(http.MethodGet, "/v1/bots/"+botID, nil)
	foreignReq.Header.Set("X-Tenant-ID", foreign.String())
	foreignRec := httptest.NewRecorder()
	api.ServeHTTP(foreignRec, foreignReq)
	if foreignRec.Code == http.StatusOK {
		t.Fatalf("a foreign tenant read the Bot: %d %s", foreignRec.Code, foreignRec.Body.String())
	}
	if foreignRec.Code != http.StatusForbidden && foreignRec.Code != http.StatusNotFound {
		t.Fatalf("foreign tenant status = %d body=%s", foreignRec.Code, foreignRec.Body.String())
	}

	// bot.read denied: the read is refused, and the refusal happens before the
	// row is projected (the media document never appears in the answer).
	fa.decisions = map[string]access.Decision{
		access.KeyBotRead: {Allow: false, Key: access.KeyBotRead,
			Reason: access.ReasonMissingGrant, Detail: "test denial"},
	}
	readDenied := httptest.NewRequest(http.MethodGet, "/v1/bots/"+botID, nil)
	readDenied.Header.Set("X-Tenant-ID", tenant.String())
	readDeniedRec := httptest.NewRecorder()
	api.ServeHTTP(readDeniedRec, readDenied)
	if readDeniedRec.Code != http.StatusForbidden {
		t.Fatalf("denied read status = %d body=%s", readDeniedRec.Code, readDeniedRec.Body.String())
	}
	fa.decisions = nil
}

func refusalFields(t *testing.T, body []byte) []struct {
	Field string `json:"field"`
	Code  string `json:"code"`
} {
	t.Helper()
	var payload struct {
		Fields []struct {
			Field string `json:"field"`
			Code  string `json:"code"`
		} `json:"fields"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode refusal: %v (%s)", err, body)
	}
	return payload.Fields
}

// TestProviderRemovalRefusedByBotMediaReference pins the settings 409 shape for
// a media-only reference: the refusal carries the Bot and the exact field the
// operator must repoint (media.image), which is what the store's extended
// ProvidersReferencingProvider reports.
func TestProviderRemovalRefusedByBotMediaReference(t *testing.T) {
	settings := newFakeModelSettingsStore()
	tenant := uuid.New()
	serving := `{"providers":[{"id":"imgprov","api":{"type":"openai-chat-completions","baseUrl":"https://img.example.test/v1"},"modelIds":["img-1"]}],"selection":{"providerId":"imgprov","modelId":"img-1"}}`
	if _, err := settings.SetModelSettings(context.Background(), tenant, 0, json.RawMessage(serving)); err != nil {
		t.Fatalf("seed override: %v", err)
	}
	runtime := &fakeSettingsRuntime{
		candidate: ModelCandidate{
			Selection:        modelcfg.Selection{ProviderID: "s2api", ModelID: "deepseek-v4.1-flash"},
			ProviderIDs:      []string{"s2api"},
			ModelsSelectable: 1,
		},
	}
	references := &fakeProviderReferences{refs: map[string][]store.ProviderReference{
		"imgprov": {{Kind: "bot", ID: "bot-media-rw", Name: "Media rw", Field: "media.image"}},
	}}
	server := settingsServer(t, func(cfg *Config) {
		cfg.ModelSettingsStore = settings
		cfg.ModelSettingsRuntime = runtime
		cfg.ProviderReferences = references
		cfg.Models = stubCatalog{}
	})
	document := map[string]any{
		"providers": []any{
			map[string]any{"id": "s2api", "modelIds": []string{"deepseek-v4.1-flash"}},
		},
		"selection": map[string]any{"providerId": "s2api", "modelId": "deepseek-v4.1-flash"},
	}
	var refusal struct {
		Code       string              `json:"code"`
		References []ProviderReference `json:"references"`
	}
	if code := doSettingsJSON(t, server.Client(), http.MethodPut, server.URL+"/v1/settings/models", tenant, document, &refusal); code != 409 {
		t.Fatalf("PUT removing a media-referenced provider = %d (%+v), want 409", code, refusal)
	}
	if refusal.Code != "provider_in_use" || len(refusal.References) != 1 {
		t.Fatalf("refusal = %+v", refusal)
	}
	got := refusal.References[0]
	if got.ProviderID != "imgprov" || got.Kind != "bot" || got.ID != "bot-media-rw" || got.Field != "media.image" {
		t.Fatalf("reference = %+v", got)
	}
}

// TestBotMediaModelsCreateRefusalWritesNothing pins the create path: the
// catalog check runs before the identity transaction, so a refused reference
// leaves no Account/Role/Profile/Bot behind.
func TestBotMediaModelsCreateRefusalWritesNothing(t *testing.T) {
	api, st, tenant, _ := newMediaBotAPI(t, mediaCatalog())
	ctx := context.Background()

	recorder := postBot(t, api, tenant, map[string]any{
		"botId":     "bot-media-create",
		"name":      "Create Refused",
		"modelKind": "text",
		"defaultModel": map[string]any{
			"providerId": "textprov", "modelId": "text-1",
		},
		"media": map[string]any{
			"image": map[string]any{"providerId": "textprov", "modelId": "text-1"},
		},
		"account": map[string]any{"username": "create-refused-" + tenant.String()[:8], "displayName": "Refused"},
		"persona": map[string]any{"name": "Refused", "instruction": "Be precise."},
	})
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("create status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if fields := refusalFields(t, recorder.Body.Bytes()); len(fields) != 1 ||
		fields[0].Field != "media.image" || fields[0].Code != "invalid_model_family" {
		t.Fatalf("create refusal fields = %+v", fields)
	}
	if _, err := st.GetBot(ctx, tenant, "bot-media-create"); err == nil {
		t.Fatal("a refused create wrote the Bot row")
	}
	accounts, err := st.ListAccounts(ctx, tenant, 100)
	if err != nil || len(accounts) != 1 {
		t.Fatalf("accounts after refused create = %d err=%v (want only the actor)", len(accounts), err)
	}
	bots, err := st.ListBots(ctx, tenant, true, 100)
	if err != nil || len(bots) != 0 {
		t.Fatalf("bots after refused create = %d err=%v", len(bots), err)
	}
}
