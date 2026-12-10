package store

// PostgreSQL half of the atomic grant replacement: the review found that
// pgx rejects an Exec while a Query result set is open ("conn busy"), so the
// delete branch never worked on PG and no test exercised it. These tests skip
// without KEEL_TEST_DSN, like the rest of the identity PG suite.

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"
)

func pgBotGrantsFixture(t *testing.T, st *Store) (tenant uuid.UUID, account AccountRecord, role RoleRecord, profile ProfileRecord, bot BotRecord) {
	t.Helper()
	ctx := context.Background()
	tenant = uuid.New()
	if err := st.CreateTenant(ctx, tenant, "bot-grants-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	account, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "grants-" + tenant.String()[:8],
		DisplayName: "Grants", Kind: "bot",
	})
	if err != nil {
		t.Fatal(err)
	}
	role, err = st.CreateRole(ctx, RoleRecord{
		TenantID: tenant, ID: uuid.New(), Name: "Grants Role", Instruction: "Work.",
	})
	if err != nil {
		t.Fatal(err)
	}
	profile, err = st.CreateProfile(ctx, ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: account.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	bot, err = st.CreateBot(ctx, BotRecord{
		TenantID: tenant, ID: "grants-bot", Name: "Grants Bot", ProfileID: profile.ID,
		ModelKind: "text", DefaultModel: json.RawMessage(`{"providerId":"p","modelId":"m"}`),
		Harness: json.RawMessage(`{"tools":["read"],"context":{"permissions":["file.read"]}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	return tenant, account, role, profile, bot
}

// TestPGUpdateBotWithGrantReplacementRevokes removes one of two grants on PG.
// Before the fix this fails with a backend error ("conn busy") and the old
// grants survive the rollback.
func TestPGUpdateBotWithGrantReplacementRevokes(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	tenant, account, _, _, bot := pgBotGrantsFixture(t, st)
	if err := st.CreateAccountGrants(ctx, tenant, account.ID, []GrantKeyScope{
		{Key: "file.read", Scope: "tenant"},
		{Key: "file.write", Scope: "tenant"},
	}, account.ID); err != nil {
		t.Fatal(err)
	}
	updated, replacement, err := st.UpdateBotWithGrantReplacement(ctx,
		BotRecord{
			TenantID: tenant, ID: bot.ID, Name: bot.Name, ProfileID: bot.ProfileID,
			ModelKind: bot.ModelKind, DefaultModel: bot.DefaultModel,
			MediaModels: json.RawMessage(`{"image":{"providerId":"imgprov","modelId":"img-1"}}`),
			Harness:     json.RawMessage(`{"tools":["read"],"context":{"permissions":["file.read"]}}`),
		}, false, account.ID,
		[]GrantKeyScope{{Key: "file.read", Scope: "tenant"}}, account.ID)
	if err != nil {
		t.Fatalf("revoking replacement: %v", err)
	}
	// jsonb normalizes whitespace; compare the document semantically.
	var gotHarness, wantHarness any
	if err := json.Unmarshal(updated.Harness, &gotHarness); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"tools":["read"],"context":{"permissions":["file.read"]}}`), &wantHarness); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotHarness, wantHarness) {
		t.Fatalf("harness = %s", updated.Harness)
	}
	// The replacement writes the whole Bot document; the media document must
	// survive it (the same column-loss class the grant path was fixed for).
	var gotMedia, wantMedia any
	if err := json.Unmarshal(updated.MediaModels, &gotMedia); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"image":{"providerId":"imgprov","modelId":"img-1"}}`), &wantMedia); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotMedia, wantMedia) {
		t.Fatalf("media after grant replacement = %s", updated.MediaModels)
	}
	stored, err := st.GetBot(ctx, tenant, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(stored.MediaModels, &gotMedia); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotMedia, wantMedia) {
		t.Fatalf("stored media after grant replacement = %s", stored.MediaModels)
	}
	if len(replacement.Granted) != 0 || len(replacement.Revoked) != 1 || replacement.Revoked[0].Key != "file.write" {
		t.Fatalf("replacement = %+v, want only file.write revoked", replacement)
	}
	rows, err := st.ListPermissionGrants(ctx, tenant, PermissionSubjectAccount, account.ID, 100)
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]string, len(rows))
	for _, row := range rows {
		got[row.PermissionKey] = row.Scope
	}
	if len(got) != 1 || got["file.read"] != "tenant" {
		t.Fatalf("grants = %v, want file.read only", got)
	}
}

// TestPGUpdateBotWithGrantReplacementRejectsSharedProfile keeps the PG
// exclusivity path honest after the delete fix: a second Bot on the profile
// still refuses and leaves the grants alone.
func TestPGUpdateBotWithGrantReplacementRejectsSharedProfile(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	tenant, account, _, profile, bot := pgBotGrantsFixture(t, st)
	if err := st.CreateAccountGrants(ctx, tenant, account.ID,
		[]GrantKeyScope{{Key: "file.read", Scope: "tenant"}}, account.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateBot(ctx, BotRecord{
		TenantID: tenant, ID: "shared-bot", Name: "Shared Bot", ProfileID: profile.ID,
		ModelKind: "text", DefaultModel: json.RawMessage(`{"providerId":"p","modelId":"m"}`),
		Harness: json.RawMessage(`{"tools":["read"],"context":{"permissions":["file.read"]}}`),
	}); err != nil {
		t.Fatal(err)
	}
	_, _, err := st.UpdateBotWithGrantReplacement(ctx, BotRecord{
		TenantID: tenant, ID: bot.ID, Name: bot.Name, ProfileID: bot.ProfileID,
		ModelKind: bot.ModelKind, DefaultModel: bot.DefaultModel,
		Harness: json.RawMessage(`{"tools":["read"],"context":{"permissions":["file.read"]}}`),
	}, false, account.ID, []GrantKeyScope{{Key: "file.read", Scope: "tenant"}}, account.ID)
	var shared *SharedProfileError
	if !errors.As(err, &shared) {
		t.Fatalf("err = %v, want *SharedProfileError", err)
	}
	rows, listErr := st.ListPermissionGrants(ctx, tenant, PermissionSubjectAccount, account.ID, 100)
	if listErr != nil {
		t.Fatal(listErr)
	}
	if len(rows) != 1 || rows[0].PermissionKey != "file.read" {
		t.Fatalf("grants after refusal = %+v", rows)
	}
}
