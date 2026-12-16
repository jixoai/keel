package store

// PostgreSQL parity for the Work IA store surface (change keel-work-ia, T0
// S.1/S.2). Runs only with KEEL_TEST_DSN, like the other real-PG tests.

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestPGProjectStoreAndPins(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, bot := identityFixture(t, st)
	tenant := account.TenantID

	logoBlob := pgIdentityIconBlob(t, st, tenant, "image/png")
	project, err := st.CreateProject(ctx, ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "PG 项目",
		Logo: json.RawMessage(`{"fileId":"` + logoBlob.String() + `"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := st.GetProject(ctx, tenant, project.ProjectID); err != nil || got.Name != "PG 项目" {
		t.Fatalf("get = %+v err=%v", got, err)
	}
	if created, err := st.AddProjectMember(ctx, tenant, project.ProjectID, bot.ID); err != nil || !created {
		t.Fatalf("member created=%v err=%v", created, err)
	}
	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if created, err := st.LinkProjectSession(ctx, tenant, project.ProjectID, sessionID, false); err != nil || !created {
		t.Fatalf("link created=%v err=%v", created, err)
	}
	if links, err := st.ListProjectSessions(ctx, tenant, project.ProjectID, 0); err != nil || len(links) != 1 {
		t.Fatalf("links = %+v err=%v", links, err)
	}
	if chips, err := st.ListProjectChipsForSessions(ctx, tenant, []uuid.UUID{sessionID}); err != nil || len(chips[sessionID]) != 1 {
		t.Fatalf("chips = %+v err=%v", chips, err)
	}

	// A non-member Bot's session still links and adds no member row.
	if err := st.RemoveProjectMember(ctx, tenant, project.ProjectID, bot.ID); err != nil {
		t.Fatal(err)
	}
	nonMemberSession := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: nonMemberSession, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if created, err := st.LinkProjectSession(ctx, tenant, project.ProjectID, nonMemberSession, false); err != nil || !created {
		t.Fatalf("non-member link created=%v err=%v", created, err)
	}
	if members, err := st.ListProjectMembers(ctx, tenant, project.ProjectID, 0); err != nil || len(members) != 0 {
		t.Fatalf("non-member link members = %+v err=%v", members, err)
	}

	// Create from a session with no explicit members keeps membership empty.
	bundleSession := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: bundleSession, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatal(err)
	}
	bundle, err := st.CreateProjectBundle(ctx, ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "PG 来自会话",
	}, nil, &bundleSession)
	if err != nil {
		t.Fatal(err)
	}
	if members, err := st.ListProjectMembers(ctx, tenant, bundle.ProjectID, 0); err != nil || len(members) != 0 {
		t.Fatalf("create-from-session members = %+v err=%v", members, err)
	}
	if links, err := st.ListProjectSessions(ctx, tenant, bundle.ProjectID, 0); err != nil || len(links) != 1 {
		t.Fatalf("create-from-session links = %+v err=%v", links, err)
	}

	first, version, err := st.PinSession(ctx, tenant, account.ID, sessionID)
	if err != nil || version != 1 || first.SortVersion != 1 {
		t.Fatalf("pin = %+v version=%d err=%v", first, version, err)
	}
	if _, _, err := st.ReorderSessionPins(ctx, tenant, account.ID, []uuid.UUID{sessionID}, 0); err == nil {
		t.Fatal("stale reorder must conflict")
	} else {
		var conflict *PinVersionConflictError
		if !errors.As(err, &conflict) || conflict.CurrentVersion != 1 {
			t.Fatalf("conflict = %#v", err)
		}
	}
	if pins, version, err := st.ReorderSessionPins(ctx, tenant, account.ID, []uuid.UUID{sessionID}, 1); err != nil || version != 2 || len(pins) != 1 {
		t.Fatalf("reorder pins=%+v version=%d err=%v", pins, version, err)
	}
}
