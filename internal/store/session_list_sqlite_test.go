package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

func secondBotForTenant(t *testing.T, st *Store, tenant uuid.UUID, account AccountRecord) BotRecord {
	t.Helper()
	ctx := context.Background()
	role, err := st.CreateRole(ctx, RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Second Role"})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := st.CreateProfile(ctx, ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: account.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	bot, err := st.CreateBot(ctx, BotRecord{
		TenantID: tenant, ID: "second-" + tenant.String()[:8], Name: "Second Bot",
		ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"p","modelId":"m"}`),
		Harness:      json.RawMessage(`{"tools":[]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	return bot
}

func TestSQLiteListSessionBriefsFiltersBotArchiveAndLimit(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "session-list.db"))
	ctx := context.Background()
	tenant, otherTenant := uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{tenant, otherTenant} {
		if created, err := st.CreateTenantReport(ctx, id, "list-"+id.String()[:8]); err != nil || !created {
			t.Fatalf("create tenant: created=%v err=%v", created, err)
		}
	}
	account, _, _, botA := sqliteIdentityFixtureForTenant(t, st, tenant)
	botB := secondBotForTenant(t, st, tenant, account)
	foreignAccount, _, _, foreignBot := sqliteIdentityFixtureForTenant(t, st, otherTenant)
	accounts := map[string]uuid.UUID{botA.ID: account.ID, botB.ID: account.ID, foreignBot.ID: foreignAccount.ID}

	mk := func(tenantID uuid.UUID, botID string, text string, archive bool) uuid.UUID {
		id := uuid.New()
		if err := st.CreateOwnedSession(ctx, SessionOwnership{
			TenantID: tenantID, SessionID: id, BotID: botID,
			AccountID: accounts[botID], CreatedByAccountID: account.ID,
		}); err != nil {
			t.Fatalf("create owned session: %v", err)
		}
		if text != "" {
			if _, err := st.AppendEvent(ctx, tenantID, id, "user.message", map[string]any{"text": text}); err != nil {
				t.Fatalf("append event: %v", err)
			}
		}
		if archive {
			if found, err := st.ArchiveSession(ctx, tenantID, id); err != nil || !found {
				t.Fatalf("archive: found=%v err=%v", found, err)
			}
		}
		time.Sleep(2 * time.Millisecond)
		return id
	}
	oldA := mk(tenant, botA.ID, "first owner message that is quite long and will be cut by the title rule maybe yes it is very long indeed", false)
	newA := mk(tenant, botA.ID, "newest A session", false)
	archivedA := mk(tenant, botA.ID, "archived A session", true)
	bB := mk(tenant, botB.ID, "B session", false)
	foreign := mk(otherTenant, foreignBot.ID, "foreign session", false)

	all, err := st.ListSessionBriefs(ctx, tenant, "", false, 10)
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("active sessions = %d, want 3 (archive excluded, foreign excluded): %+v", len(all), all)
	}
	if all[0].SessionID != bB || all[1].SessionID != newA || all[2].SessionID != oldA {
		t.Fatalf("order = %v, want [%s %s %s] newest updated_at first", all, bB, newA, oldA)
	}
	for _, row := range all {
		if row.TenantID != tenant {
			t.Fatalf("tenant = %s, want %s", row.TenantID, tenant)
		}
		if row.SessionID == foreign {
			t.Fatal("foreign-tenant session leaked into the tenant listing")
		}
	}
	if all[2].Title == "" || len([]rune(all[2].Title)) > 60 {
		t.Fatalf("title = %q, want derived and bounded to 60 runes", all[2].Title)
	}

	onlyA, err := st.ListSessionBriefs(ctx, tenant, botA.ID, false, 10)
	if err != nil {
		t.Fatalf("list bot A: %v", err)
	}
	if len(onlyA) != 2 || onlyA[0].SessionID != newA || onlyA[1].SessionID != oldA {
		t.Fatalf("bot A sessions = %+v", onlyA)
	}
	for _, row := range onlyA {
		if row.BotID != botA.ID {
			t.Fatalf("botId = %q, want %q", row.BotID, botA.ID)
		}
	}

	withArchived, err := st.ListSessionBriefs(ctx, tenant, botA.ID, true, 10)
	if err != nil {
		t.Fatalf("list bot A archived: %v", err)
	}
	if len(withArchived) != 3 {
		t.Fatalf("includeArchived sessions = %d, want 3", len(withArchived))
	}
	foundArchived := false
	for _, row := range withArchived {
		if row.SessionID == archivedA {
			foundArchived = true
			if !row.Archived {
				t.Fatal("archived session row is not marked archived")
			}
		}
	}
	if !foundArchived {
		t.Fatal("archived session missing from includeArchived listing")
	}

	limited, err := st.ListSessionBriefs(ctx, tenant, "", false, 1)
	if err != nil {
		t.Fatalf("list limit: %v", err)
	}
	if len(limited) != 1 || limited[0].SessionID != bB {
		t.Fatalf("limit 1 = %+v, want the newest row", limited)
	}

	if _, err := st.ListSessionBriefs(ctx, uuid.Nil, "", false, 10); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil tenant err = %v, want ErrInvalid", err)
	}
	empty, err := st.ListSessionBriefs(ctx, uuid.New(), "", false, 10)
	if err != nil || len(empty) != 0 {
		t.Fatalf("unknown tenant = %+v err=%v, want empty", empty, err)
	}
}
