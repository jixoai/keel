package store

// Bot media model persistence (change keel-bot-media-models, jixoai/keel#133
// PR1). The document column is owned by internal/botteam; this layer proves it
// survives every write path on both backends and that the provider deletion
// protection reports it under its own field name.

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// botMediaDocument is the stored shape: one optional reference per family.
// An empty provider names no reference at all, which is how a cleared family
// is represented (the HTTP clear writes the same empty object the domain
// normalizes away).
func botMediaDocument(image, video string) json.RawMessage {
	document := map[string]map[string]string{}
	if image != "" {
		document["image"] = map[string]string{"providerId": image, "modelId": image + "-1"}
	}
	if video != "" {
		document["video"] = map[string]string{"providerId": video, "modelId": video + "-1"}
	}
	raw, _ := json.Marshal(document)
	return raw
}

// assertBotMediaRoundTrip checks one read-back record against an expected
// document. Unset families must be absent (never a zero reference), which is
// the fact the HTTP projection relies on.
func assertBotMediaRoundTrip(t *testing.T, label string, record BotRecord, image, video string) {
	t.Helper()
	var media struct {
		Image *struct {
			ProviderID string `json:"providerId"`
			ModelID    string `json:"modelId"`
		} `json:"image"`
		Video *struct {
			ProviderID string `json:"providerId"`
			ModelID    string `json:"modelId"`
		} `json:"video"`
	}
	if err := json.Unmarshal(record.MediaModels, &media); err != nil {
		t.Fatalf("%s: media document is not decodable: %v (%s)", label, err, record.MediaModels)
	}
	if image == "" {
		if media.Image != nil {
			t.Fatalf("%s: unset image reference came back as %+v", label, media.Image)
		}
	} else if media.Image == nil || media.Image.ProviderID != image || media.Image.ModelID != image+"-1" {
		t.Fatalf("%s: image = %+v, want %s/%s-1", label, media.Image, image, image)
	}
	if video == "" {
		if media.Video != nil {
			t.Fatalf("%s: unset video reference came back as %+v", label, media.Video)
		}
	} else if media.Video == nil || media.Video.ProviderID != video || media.Video.ModelID != video+"-1" {
		t.Fatalf("%s: video = %+v, want %s/%s-1", label, media.Video, video, video)
	}
}

func TestBotMediaModelsRoundTrip(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, profile, _ := identityFixture(t, st)
	tenant := account.TenantID

	created, err := st.CreateBot(ctx, BotRecord{
		TenantID: tenant, ID: "bot-media-" + tenant.String()[:8], Name: "Media One",
		ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"text-prov","modelId":"text-1"}`),
		MediaModels:  botMediaDocument("img-prov", "vid-prov"),
		Harness:      json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("create bot: %v", err)
	}
	assertBotMediaRoundTrip(t, "create", created, "img-prov", "vid-prov")

	// Get and list agree with the create's RETURNING row.
	read, err := st.GetBot(ctx, tenant, created.ID)
	if err != nil {
		t.Fatalf("get bot: %v", err)
	}
	assertBotMediaRoundTrip(t, "get", read, "img-prov", "vid-prov")
	listed, err := st.ListBots(ctx, tenant, false, 0)
	if err != nil {
		t.Fatalf("list bots: %v", err)
	}
	// identityFixture creates its own bot on both backends; the list must
	// carry the one this test wrote, with its media document intact.
	var listedTarget *BotRecord
	for index := range listed {
		if listed[index].ID == created.ID {
			listedTarget = &listed[index]
		}
	}
	if listedTarget == nil {
		t.Fatalf("created bot missing from list: %+v", listed)
	}
	assertBotMediaRoundTrip(t, "list", *listedTarget, "img-prov", "vid-prov")

	// Update: one family replaced, the other kept, then the whole document
	// cleared to an empty one (the HTTP clear semantics).
	record := read
	record.MediaModels = botMediaDocument("img-prov-2", "")
	updated, err := st.UpdateBot(ctx, record, false)
	if err != nil {
		t.Fatalf("update bot: %v", err)
	}
	assertBotMediaRoundTrip(t, "update", updated, "img-prov-2", "")

	record = updated
	record.MediaModels = json.RawMessage(`{}`)
	cleared, err := st.UpdateBot(ctx, record, false)
	if err != nil {
		t.Fatalf("clear media: %v", err)
	}
	assertBotMediaRoundTrip(t, "clear", cleared, "", "")
	if got := string(cleared.MediaModels); got != "{}" {
		t.Fatalf("cleared media document = %q, want {}", got)
	}
}

func TestBotMediaModelsRoundTripSQLite(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "bot-media.db"))
	ctx := context.Background()
	account, _, profile, _ := sqliteIdentityFixture(t, st)
	tenant := account.TenantID

	created, err := st.CreateBot(ctx, BotRecord{
		TenantID: tenant, ID: "bot-media-" + tenant.String()[:8], Name: "Media One",
		ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"text-prov","modelId":"text-1"}`),
		MediaModels:  botMediaDocument("img-prov", "vid-prov"),
		Harness:      json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("create bot: %v", err)
	}
	assertBotMediaRoundTrip(t, "create", created, "img-prov", "vid-prov")

	read, err := st.GetBot(ctx, tenant, created.ID)
	if err != nil {
		t.Fatalf("get bot: %v", err)
	}
	assertBotMediaRoundTrip(t, "get", read, "img-prov", "vid-prov")
	listed, err := st.ListBots(ctx, tenant, false, 0)
	if err != nil {
		t.Fatalf("list bots: %v", err)
	}
	var listedTarget *BotRecord
	for index := range listed {
		if listed[index].ID == created.ID {
			listedTarget = &listed[index]
		}
	}
	if listedTarget == nil {
		t.Fatalf("created bot missing from list: %+v", listed)
	}
	assertBotMediaRoundTrip(t, "list", *listedTarget, "img-prov", "vid-prov")

	record := read
	record.MediaModels = botMediaDocument("", "vid-prov")
	updated, err := st.UpdateBot(ctx, record, false)
	if err != nil {
		t.Fatalf("update bot: %v", err)
	}
	assertBotMediaRoundTrip(t, "update", updated, "", "vid-prov")

	record = updated
	record.MediaModels = json.RawMessage(`{}`)
	cleared, err := st.UpdateBot(ctx, record, false)
	if err != nil {
		t.Fatalf("clear media: %v", err)
	}
	assertBotMediaRoundTrip(t, "clear", cleared, "", "")
}

// TestBotMediaModelsDefaultEmpty pins the migration default and the create path
// that omits the document: both must read back as '{}', never as NULL or empty
// bytes. It runs on whichever backend is (or is not) configured, so the SQLite
// and PostgreSQL halves share one assertion.
func TestBotMediaModelsDefaultEmpty(t *testing.T) {
	for _, test := range []struct {
		name string
		open func(t *testing.T) *Store
	}{
		{"sqlite", func(t *testing.T) *Store {
			return openSQLiteTestStore(t, filepath.Join(t.TempDir(), "bot-media-default.db"))
		}},
		{"postgres", readyTestStore},
	} {
		t.Run(test.name, func(t *testing.T) {
			if test.name == "postgres" && testing.Short() {
				t.Skip("short mode")
			}
			st := test.open(t)
			ctx := context.Background()
			var tenant uuid.UUID
			tenant = uuid.New()
			if test.name == "sqlite" {
				if created, err := st.CreateTenantReport(ctx, tenant, "media-default"); err != nil || !created {
					t.Fatalf("create tenant: created=%v err=%v", created, err)
				}
			} else {
				if err := st.CreateTenant(ctx, tenant, "media-default"); err != nil {
					t.Fatalf("create tenant: %v", err)
				}
			}
			account, err := st.CreateAccount(ctx, AccountRecord{
				TenantID: tenant, ID: uuid.New(), Username: "media-" + tenant.String()[:8],
				DisplayName: "Media", Kind: "human",
			})
			if err != nil {
				t.Fatal(err)
			}
			role, err := st.CreateRole(ctx, RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "R"})
			if err != nil {
				t.Fatal(err)
			}
			profile, err := st.CreateProfile(ctx, ProfileRecord{
				TenantID: tenant, ID: uuid.New(), AccountID: account.ID, RoleID: role.ID,
			})
			if err != nil {
				t.Fatal(err)
			}
			created, err := st.CreateBot(ctx, BotRecord{
				TenantID: tenant, ID: "bot-plain-" + tenant.String()[:8], Name: "Plain",
				ProfileID: profile.ID, ModelKind: "text",
				DefaultModel: json.RawMessage(`{"providerId":"p","modelId":"m"}`),
				Harness:      json.RawMessage(`{}`),
				// MediaModels deliberately omitted: a pre-media caller.
			})
			if err != nil {
				t.Fatalf("create bot without media: %v", err)
			}
			assertBotMediaRoundTrip(t, "create-default", created, "", "")
			if got := string(created.MediaModels); got != "{}" {
				t.Fatalf("default media document = %q, want {}", got)
			}
			read, err := st.GetBot(ctx, tenant, created.ID)
			if err != nil {
				t.Fatalf("get bot: %v", err)
			}
			if got := string(read.MediaModels); got != "{}" {
				t.Fatalf("stored default media document = %q, want {}", got)
			}
		})
	}
}

// TestBotMediaModelsDocumentMustBeJSONObject refuses the shapes that are valid
// JSON but not a media document. JSON null is the dangerous one: it hides every
// reference from the JSON path queries (provider deletion protection included),
// so the store refuses it instead of persisting an unreadable document.
func TestBotMediaModelsDocumentMustBeJSONObject(t *testing.T) {
	for _, test := range []struct {
		name string
		open func(t *testing.T) *Store
	}{
		{"sqlite", func(t *testing.T) *Store {
			return openSQLiteTestStore(t, filepath.Join(t.TempDir(), "bot-media-shape.db"))
		}},
		{"postgres", readyTestStore},
	} {
		t.Run(test.name, func(t *testing.T) {
			if test.name == "postgres" && testing.Short() {
				t.Skip("short mode")
			}
			st := test.open(t)
			ctx := context.Background()
			tenant := uuid.New()
			if test.name == "sqlite" {
				if created, err := st.CreateTenantReport(ctx, tenant, "media-shape"); err != nil || !created {
					t.Fatalf("create tenant: created=%v err=%v", created, err)
				}
			} else if err := st.CreateTenant(ctx, tenant, "media-shape"); err != nil {
				t.Fatalf("create tenant: %v", err)
			}
			account, err := st.CreateAccount(ctx, AccountRecord{
				TenantID: tenant, ID: uuid.New(), Username: "shape-" + tenant.String()[:8],
				DisplayName: "Shape", Kind: "human",
			})
			if err != nil {
				t.Fatal(err)
			}
			role, err := st.CreateRole(ctx, RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "R"})
			if err != nil {
				t.Fatal(err)
			}
			profile, err := st.CreateProfile(ctx, ProfileRecord{
				TenantID: tenant, ID: uuid.New(), AccountID: account.ID, RoleID: role.ID,
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, document := range []string{"null", "[]", `"doc"`, "7"} {
				_, err := st.CreateBot(ctx, BotRecord{
					TenantID: tenant, ID: "bot-shape-" + tenant.String()[:8], Name: "Shape",
					ProfileID: profile.ID, ModelKind: "text",
					DefaultModel: json.RawMessage(`{"providerId":"p","modelId":"m"}`),
					MediaModels:  json.RawMessage(document),
					Harness:      json.RawMessage(`{}`),
				})
				if err == nil {
					t.Fatalf("store accepted media document %s", document)
				}
				if !strings.Contains(err.Error(), "media models must be a JSON object") {
					t.Fatalf("document %s refusal = %v", document, err)
				}
			}
		})
	}
}

// TestProvidersReferencingMediaModels pins the extended deletion protection:
// each referencing field is reported under its own name, and one Bot that
// references the same provider twice yields two rows.
func TestProvidersReferencingMediaModels(t *testing.T) {
	for _, test := range []struct {
		name string
		open func(t *testing.T) *Store
	}{
		{"sqlite", func(t *testing.T) *Store {
			return openSQLiteTestStore(t, filepath.Join(t.TempDir(), "bot-media-refs.db"))
		}},
		{"postgres", readyTestStore},
	} {
		t.Run(test.name, func(t *testing.T) {
			if test.name == "postgres" && testing.Short() {
				t.Skip("short mode")
			}
			st := test.open(t)
			ctx := context.Background()
			tenant := uuid.New()
			if test.name == "sqlite" {
				if created, err := st.CreateTenantReport(ctx, tenant, "media-refs"); err != nil || !created {
					t.Fatalf("create tenant: created=%v err=%v", created, err)
				}
			} else if err := st.CreateTenant(ctx, tenant, "media-refs"); err != nil {
				t.Fatalf("create tenant: %v", err)
			}
			account, err := st.CreateAccount(ctx, AccountRecord{
				TenantID: tenant, ID: uuid.New(), Username: "refs-" + tenant.String()[:8],
				DisplayName: "Refs", Kind: "human",
			})
			if err != nil {
				t.Fatal(err)
			}
			role, err := st.CreateRole(ctx, RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "R"})
			if err != nil {
				t.Fatal(err)
			}
			profile, err := st.CreateProfile(ctx, ProfileRecord{
				TenantID: tenant, ID: uuid.New(), AccountID: account.ID, RoleID: role.ID,
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := st.CreateBot(ctx, BotRecord{
				TenantID: tenant, ID: "bot-refs-" + tenant.String()[:8], Name: "Refs",
				ProfileID: profile.ID, ModelKind: "text",
				DefaultModel: json.RawMessage(`{"providerId":"prov_ref","modelId":"m"}`),
				MediaModels:  botMediaDocument("prov_ref", "prov_other"),
				Harness:      json.RawMessage(`{}`),
			}); err != nil {
				t.Fatalf("create bot: %v", err)
			}
			if _, err := st.CreateBot(ctx, BotRecord{
				TenantID: tenant, ID: "bot-refs2-" + tenant.String()[:8], Name: "Refs Two",
				ProfileID: profile.ID, ModelKind: "text",
				DefaultModel: json.RawMessage(`{"providerId":"prov_other","modelId":"m"}`),
				MediaModels:  botMediaDocument("", "prov_ref"),
				Harness:      json.RawMessage(`{}`),
			}); err != nil {
				t.Fatalf("create second bot: %v", err)
			}
			// Archiving does not remove the reference: an archived Bot can be
			// restored and would resolve the same media model, so provider removal
			// must still be refused.
			if err := st.ArchiveBot(ctx, tenant, "bot-refs2-"+tenant.String()[:8]); err != nil {
				t.Fatalf("archive second bot: %v", err)
			}

			references, err := st.ProvidersReferencingProvider(ctx, tenant, "prov_ref")
			if err != nil {
				t.Fatalf("references: %v", err)
			}
			fields := make([]string, 0, len(references))
			for _, reference := range references {
				if reference.Kind != "bot" || reference.ID == "" || reference.Name == "" {
					t.Fatalf("reference shape = %+v", reference)
				}
				fields = append(fields, reference.ID+"|"+reference.Field)
			}
			sort.Strings(fields)
			want := []string{}
			idOne := "bot-refs-" + tenant.String()[:8]
			idTwo := "bot-refs2-" + tenant.String()[:8]
			want = append(want, idOne+"|defaultModel", idOne+"|media.image", idTwo+"|media.video")
			sort.Strings(want)
			if len(fields) != len(want) {
				t.Fatalf("references = %v, want %v", fields, want)
			}
			for index := range want {
				if fields[index] != want[index] {
					t.Fatalf("references = %v, want %v", fields, want)
				}
			}

			other, err := st.ProvidersReferencingProvider(ctx, tenant, "prov_other")
			if err != nil {
				t.Fatalf("other references: %v", err)
			}
			if len(other) != 2 {
				t.Fatalf("prov_other references = %+v, want defaultModel + media.image", other)
			}
			// Another tenant sees nothing.
			foreign, err := st.ProvidersReferencingProvider(ctx, uuid.New(), "prov_ref")
			if err != nil || len(foreign) != 0 {
				t.Fatalf("foreign references = %+v err=%v", foreign, err)
			}
		})
	}
}
