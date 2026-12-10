package store

// Bot registry reads that the provider settings surface depends on (A4.2b3a):
// provider deletion protection now scans bots.default_model, not the retired
// agents/agent_teams documents.

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/google/uuid"
)

func TestProvidersReferencingProviderScansBots(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, profile, _ := identityFixture(t, st)
	tenant := account.TenantID
	model := func(provider string) json.RawMessage {
		raw, _ := json.Marshal(map[string]string{"providerId": provider, "modelId": "m"})
		return raw
	}
	harness := json.RawMessage(`{"tools":["bash"]}`)
	for _, bot := range []struct {
		id       string
		provider string
		archived bool
	}{
		{"bot-a-" + tenant.String()[:8], "prov_ref", false},
		{"bot-b-" + tenant.String()[:8], "prov_ref", true},
		{"bot-c-" + tenant.String()[:8], "prov_other", false},
	} {
		if _, err := st.CreateBot(ctx, BotRecord{
			TenantID: tenant, ID: bot.id, Name: "Bot " + bot.id, ProfileID: profile.ID,
			ModelKind: "text", DefaultModel: model(bot.provider), Harness: harness,
			Archived: bot.archived,
		}); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = st.PoolForTest().Exec(context.Background(), `DELETE FROM bots WHERE tenant_id = $1`, tenant)
	})

	references, err := st.ProvidersReferencingProvider(ctx, tenant, "prov_ref")
	if err != nil {
		t.Fatal(err)
	}
	if len(references) != 2 {
		t.Fatalf("references = %+v, want two (an archived bot still counts)", references)
	}
	for _, reference := range references {
		if reference.Kind != "bot" || reference.Field != "defaultModel" || reference.Name == "" {
			t.Fatalf("reference = %+v", reference)
		}
	}
	if other, err := st.ProvidersReferencingProvider(ctx, tenant, "prov_other"); err != nil || len(other) != 1 {
		t.Fatalf("other references = %+v err=%v", other, err)
	}
	if foreign, err := st.ProvidersReferencingProvider(ctx, uuid.New(), "prov_ref"); err != nil || len(foreign) != 0 {
		t.Fatalf("foreign references = %+v err=%v", foreign, err)
	}
}

// jsonDocEqual compares two JSON documents by value: PostgreSQL jsonb
// normalizes whitespace and key order, so a byte comparison would be a false
// negative.
func jsonDocEqual(t *testing.T, got json.RawMessage, want string) bool {
	t.Helper()
	var left, right any
	if err := json.Unmarshal(got, &left); err != nil {
		t.Fatalf("decode actual JSON %s: %v", got, err)
	}
	if err := json.Unmarshal([]byte(want), &right); err != nil {
		t.Fatalf("decode expected JSON %s: %v", want, err)
	}
	return reflect.DeepEqual(left, right)
}

// TestUpdateBotWithGrantReplacementKeepsIdentityFacts pins the grant-repair
// write (the owner tool's update_bot path): it rewrites the Bot document
// columns, so the row's default reasoning level and avatar must travel with
// it instead of being reset by the repair.
func TestUpdateBotWithGrantReplacementKeepsIdentityFacts(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	_, _, profile, bot := identityFixture(t, st)
	tenant := bot.TenantID
	// The grant replacement refuses a shared Profile: a Bot-kind account with
	// its own single Profile is the shape the owner tool repairs.
	botAccount, err := st.CreateAccount(context.Background(), AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "bot-" + tenant.String()[:8],
		DisplayName: "Bot Owner", Kind: "bot",
	})
	if err != nil {
		t.Fatalf("create bot account: %v", err)
	}
	role, err := st.CreateRole(context.Background(), RoleRecord{
		TenantID: tenant, ID: uuid.New(), Name: "Repair",
	})
	if err != nil {
		t.Fatalf("create role: %v", err)
	}
	botProfile, err := st.CreateProfile(context.Background(), ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: botAccount.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatalf("create bot profile: %v", err)
	}
	_ = profile
	bot.ProfileID = botProfile.ID

	bot.DefaultReasoning = "high"
	bot.Avatar = json.RawMessage(`{"kind":"text","text":"K","preset":0}`)
	seeded, err := st.UpdateBot(ctx, bot, false)
	if err != nil {
		t.Fatalf("seed identity facts: %v", err)
	}
	if seeded.DefaultReasoning != "high" || len(seeded.Avatar) == 0 {
		t.Fatalf("seed = (%q, %s)", seeded.DefaultReasoning, seeded.Avatar)
	}

	updated, replacement, err := st.UpdateBotWithGrantReplacement(ctx, bot, false,
		botAccount.ID, []GrantKeyScope{{Key: "session.read", Scope: "own"}}, botAccount.ID)
	if err != nil {
		t.Fatalf("grant replacement: %v", err)
	}
	if len(replacement.Granted) == 0 {
		t.Fatalf("replacement granted nothing: %+v", replacement)
	}
	if updated.DefaultReasoning != "high" || len(updated.Avatar) == 0 {
		t.Fatalf("repair cleared identity facts: (%q, %s)",
			updated.DefaultReasoning, updated.Avatar)
	}
	read, err := st.GetBot(ctx, tenant, bot.ID)
	if err != nil {
		t.Fatalf("get after repair: %v", err)
	}
	if read.DefaultReasoning != "high" || !jsonDocEqual(t, read.Avatar, `{"kind":"text","text":"K","preset":0}`) {
		t.Fatalf("read after repair = (%q, %s)", read.DefaultReasoning, read.Avatar)
	}
}
