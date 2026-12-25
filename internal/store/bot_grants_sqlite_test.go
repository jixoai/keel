package store

// The atomic Bot grant repair on SQLite: authoritative exclusivity (no page
// limit), the grant+Harness transaction, and all-or-nothing grant creation.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func botGrantsFixture(t *testing.T, st *Store, accountKind string) (tenant uuid.UUID, account AccountRecord, profile ProfileRecord, bot BotRecord) {
	t.Helper()
	ctx := context.Background()
	tenant = uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "grants-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	account, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "grants-" + tenant.String()[:8],
		DisplayName: "Grants", Kind: accountKind,
	})
	if err != nil {
		t.Fatal(err)
	}
	role, err := st.CreateRole(ctx, RoleRecord{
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
	bot, err = st.CreateBot(ctx, botGrantsRecord(tenant, "grants-bot", profile.ID,
		`{"tools":["read"],"context":{"permissions":["file.read"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	return tenant, account, profile, bot
}

func botGrantsRecord(tenant uuid.UUID, botID string, profileID uuid.UUID, harness string) BotRecord {
	return BotRecord{
		TenantID: tenant, ID: botID, Name: "Grants " + botID, ProfileID: profileID,
		ModelKind: "text", DefaultModel: json.RawMessage(`{"providerId":"p","modelId":"m"}`),
		Harness: json.RawMessage(harness),
	}
}

func permissionKeys(t *testing.T, st *Store, tenant, accountID uuid.UUID) map[string]string {
	t.Helper()
	rows, err := st.ListPermissionGrants(context.Background(), tenant, PermissionSubjectAccount, accountID, 1000)
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		out[row.PermissionKey] = row.Scope
	}
	return out
}

func TestSQLiteUpdateBotWithGrantReplacementIsAtomic(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "bot-grants.db"))
	ctx := context.Background()
	tenant, account, _, bot := botGrantsFixture(t, st, "bot")
	if err := st.CreateAccountGrants(ctx, tenant, account.ID,
		[]GrantKeyScope{{Key: "file.read", Scope: "tenant"}}, account.ID); err != nil {
		t.Fatal(err)
	}

	newHarness := `{"tools":["read","write"],"context":{"permissions":["file.read","file.write"]}}`
	record := botGrantsRecord(tenant, bot.ID, bot.ProfileID, newHarness)
	record.MediaModels = json.RawMessage(`{"image":{"providerId":"imgprov","modelId":"img-1"}}`)
	updated, replacement, err := st.UpdateBotWithGrantReplacement(ctx,
		record, false, account.ID,
		[]GrantKeyScope{{Key: "file.read", Scope: "tenant"}, {Key: "file.write", Scope: "tenant"}}, account.ID)
	if err != nil {
		t.Fatalf("replacement: %v", err)
	}
	if string(updated.Harness) != newHarness {
		t.Fatalf("harness = %s, want %s", updated.Harness, newHarness)
	}
	if string(updated.MediaModels) != string(record.MediaModels) {
		t.Fatalf("media after grant replacement = %s, want %s", updated.MediaModels, record.MediaModels)
	}
	stored, err := st.GetBot(ctx, tenant, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if string(stored.MediaModels) != string(record.MediaModels) {
		t.Fatalf("stored media after grant replacement = %s, want %s", stored.MediaModels, record.MediaModels)
	}
	if len(replacement.Granted) != 1 || replacement.Granted[0].Key != "file.write" || len(replacement.Revoked) != 0 {
		t.Fatalf("replacement diff = %+v", replacement)
	}
	grants := permissionKeys(t, st, tenant, account.ID)
	if len(grants) != 2 || grants["file.read"] != "tenant" || grants["file.write"] != "tenant" {
		t.Fatalf("grants = %v", grants)
	}

	// A second Bot on the same profile makes the account non-exclusive; the
	// refused replacement leaves both the grants and the Harness untouched.
	if _, err := st.CreateBot(ctx, botGrantsRecord(tenant, "shared-bot", bot.ProfileID,
		`{"tools":["read"],"context":{"permissions":["file.read"]}}`)); err != nil {
		t.Fatal(err)
	}
	beforeHarness := string(updated.Harness)
	_, _, err = st.UpdateBotWithGrantReplacement(ctx,
		botGrantsRecord(tenant, bot.ID, bot.ProfileID,
			`{"tools":["read"],"context":{"permissions":["file.read"]}}`), false, account.ID,
		[]GrantKeyScope{{Key: "file.read", Scope: "tenant"}}, account.ID)
	var shared *SharedProfileError
	if !errors.As(err, &shared) {
		t.Fatalf("err = %v, want *SharedProfileError", err)
	}
	if len(shared.OtherBotIDs) != 1 || shared.OtherBotIDs[0] != "shared-bot" {
		t.Fatalf("shared = %+v", shared)
	}
	if got := permissionKeys(t, st, tenant, account.ID); len(got) != 2 {
		t.Fatalf("grants after refusal = %v, want the original two", got)
	}
	stored, err = st.GetBot(ctx, tenant, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if string(stored.Harness) != beforeHarness {
		t.Fatalf("harness after refusal = %s, want %s", stored.Harness, beforeHarness)
	}
}

func TestSQLiteUpdateBotWithGrantReplacementRefusesNonBotAccount(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "bot-grants-human.db"))
	tenant, account, _, bot := botGrantsFixture(t, st, "human")
	_, _, err := st.UpdateBotWithGrantReplacement(context.Background(),
		botGrantsRecord(tenant, bot.ID, bot.ProfileID,
			`{"tools":["read"],"context":{"permissions":["file.read"]}}`), false, account.ID,
		[]GrantKeyScope{{Key: "file.read", Scope: "tenant"}}, account.ID)
	var shared *SharedProfileError
	if !errors.As(err, &shared) {
		t.Fatalf("err = %v, want *SharedProfileError", err)
	}
	if shared.AccountKind != "human" {
		t.Fatalf("account kind = %q", shared.AccountKind)
	}
}

// TestSQLiteGrantExclusivityIsNotLimitedToAPage pins the review finding: a
// bounded bot scan would miss the sharer once the tenant has more than the
// list ceiling. The store counts without a LIMIT inside the transaction, so a
// 501-bot profile is refused no matter how the sharer sorts.
func TestSQLiteGrantExclusivityIsNotLimitedToAPage(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "bot-grants-many.db"))
	ctx := context.Background()
	tenant, account, profile, target := botGrantsFixture(t, st, "bot")
	if err := st.CreateAccountGrants(ctx, tenant, account.ID,
		[]GrantKeyScope{{Key: "file.read", Scope: "tenant"}}, account.ID); err != nil {
		t.Fatal(err)
	}
	const total = 501
	for index := 1; index < total; index++ {
		botID := fmt.Sprintf("bot-%04d", index)
		if _, err := st.CreateBot(ctx, botGrantsRecord(tenant, botID, profile.ID,
			`{"tools":["read"],"context":{"permissions":["file.read"]}}`)); err != nil {
			t.Fatalf("create noise bot %s: %v", botID, err)
		}
	}
	_, _, err := st.UpdateBotWithGrantReplacement(ctx,
		botGrantsRecord(tenant, target.ID, target.ProfileID,
			`{"tools":["read"],"context":{"permissions":["file.read"]}}`), false, account.ID,
		[]GrantKeyScope{{Key: "file.read", Scope: "tenant"}}, account.ID)
	var shared *SharedProfileError
	if !errors.As(err, &shared) {
		t.Fatalf("err = %v, want *SharedProfileError with the unseen sharers", err)
	}
	if len(shared.OtherBotIDs) != total-1 {
		t.Fatalf("other bots = %d, want %d (no page limit)", len(shared.OtherBotIDs), total-1)
	}
	if got := permissionKeys(t, st, tenant, account.ID); len(got) != 1 || got["file.read"] != "tenant" {
		t.Fatalf("grants after refusal = %v", got)
	}
}

func TestSQLiteCreateAccountGrantsIsAllOrNothing(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "bot-grants-create.db"))
	ctx := context.Background()
	tenant, account, _, _ := botGrantsFixture(t, st, "bot")
	if err := st.CreateAccountGrants(ctx, tenant, account.ID,
		[]GrantKeyScope{{Key: "file.write", Scope: "tenant"}}, account.ID); err != nil {
		t.Fatal(err)
	}
	// file.read sorts first and would insert; file.write then conflicts. The
	// transaction must roll the first insert back.
	err := st.CreateAccountGrants(ctx, tenant, account.ID, []GrantKeyScope{
		{Key: "file.read", Scope: "tenant"},
		{Key: "file.write", Scope: "tenant"},
	}, account.ID)
	if err == nil {
		t.Fatal("duplicate grant set was accepted")
	}
	got := permissionKeys(t, st, tenant, account.ID)
	if _, exists := got["file.read"]; exists {
		t.Fatalf("a half-applied grant survived the rollback: %v", got)
	}
	if len(got) != 1 || got["file.write"] != "tenant" {
		t.Fatalf("grants = %v", got)
	}
}

// TestSQLiteGrantReplacementRollsBackWhenBotWriteFails forces the Bot CAS to
// fail after the grant rows were already replaced inside the transaction: the
// rollback must restore the old grant set and the old Harness together.
func TestSQLiteGrantReplacementRollsBackWhenBotWriteFails(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "bot-grants-cas.db"))
	ctx := context.Background()
	tenant, account, _, bot := botGrantsFixture(t, st, "bot")
	if err := st.CreateAccountGrants(ctx, tenant, account.ID,
		[]GrantKeyScope{{Key: "file.read", Scope: "tenant"}}, account.ID); err != nil {
		t.Fatal(err)
	}
	newHarness := `{"tools":["read","write"],"context":{"permissions":["file.read","file.write"]}}`
	// The Bot is not archived; telling the store it is expects a lifecycle CAS
	// failure after the grants have been replaced inside the transaction.
	_, _, err := st.UpdateBotWithGrantReplacement(ctx,
		botGrantsRecord(tenant, bot.ID, bot.ProfileID, newHarness), true, account.ID,
		[]GrantKeyScope{{Key: "file.read", Scope: "tenant"}, {Key: "file.write", Scope: "tenant"}}, account.ID)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("err = %v, want ErrConflict", err)
	}
	got := permissionKeys(t, st, tenant, account.ID)
	if len(got) != 1 || got["file.read"] != "tenant" {
		t.Fatalf("grants = %v, want the pre-call set", got)
	}
	stored, err := st.GetBot(ctx, tenant, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if string(stored.Harness) != string(bot.Harness) {
		t.Fatalf("harness = %s, want the pre-call document %s", stored.Harness, bot.Harness)
	}
}

// TestSQLiteGrantReplacementRevokesRemovedKeys is the delete branch the P1
// review found untested: two grants become one, and the removed row is gone
// while the kept row keeps its scope.
func TestSQLiteGrantReplacementRevokesRemovedKeys(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "bot-grants-revoke.db"))
	ctx := context.Background()
	tenant, account, _, bot := botGrantsFixture(t, st, "bot")
	if err := st.CreateAccountGrants(ctx, tenant, account.ID, []GrantKeyScope{
		{Key: "file.read", Scope: "tenant"},
		{Key: "file.write", Scope: "tenant"},
	}, account.ID); err != nil {
		t.Fatal(err)
	}
	updated, replacement, err := st.UpdateBotWithGrantReplacement(ctx,
		botGrantsRecord(tenant, bot.ID, bot.ProfileID,
			`{"tools":["read"],"context":{"permissions":["file.read"]}}`), false, account.ID,
		[]GrantKeyScope{{Key: "file.read", Scope: "tenant"}}, account.ID)
	if err != nil {
		t.Fatalf("revoking replacement: %v", err)
	}
	if string(updated.Harness) != `{"tools":["read"],"context":{"permissions":["file.read"]}}` {
		t.Fatalf("harness = %s", updated.Harness)
	}
	if len(replacement.Granted) != 0 || len(replacement.Revoked) != 1 || replacement.Revoked[0].Key != "file.write" {
		t.Fatalf("replacement = %+v, want only file.write revoked", replacement)
	}
	got := permissionKeys(t, st, tenant, account.ID)
	if len(got) != 1 || got["file.read"] != "tenant" {
		t.Fatalf("grants = %v, want file.read only", got)
	}
}
