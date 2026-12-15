package store

// PostgreSQL parity for the sandbox row-visibility predicate and the parent
// filter (change keel-bash-modules, slice 1a). The SQLite twin is
// sandboxes_visibility_test.go; this file proves the UNION/subquery predicate
// and the ORDER BY survive the dialect seam. Skipped without KEEL_TEST_DSN.

import (
	"context"
	"testing"
)

func TestPGSandboxRowVisibilityAndParentFilter(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, profile, ownerBot := identityFixture(t, st)
	fixture := seedSandboxVisibility(t, st, account, profile, ownerBot, "pg")

	manage := SandboxCaller{Manage: true}
	all, err := st.ListSandboxes(ctx, fixture.tenant, SandboxListFilter{Caller: manage}, 500)
	if err != nil {
		t.Fatal(err)
	}
	assertSandboxSet(t, "manage list", all, fixture.All)

	viewer := SandboxCaller{BotID: fixture.viewerBot.ID}
	visible, err := st.ListSandboxes(ctx, fixture.tenant, SandboxListFilter{Caller: viewer}, 500)
	if err != nil {
		t.Fatal(err)
	}
	assertSandboxSet(t, "viewer list", visible, fixture.Viewer)

	children, err := st.ListSandboxes(ctx, fixture.tenant, SandboxListFilter{
		ParentAddress: "device://alpha",
		Caller:        viewer,
	}, 500)
	if err != nil {
		t.Fatal(err)
	}
	assertSandboxSet(t, "viewer children of alpha", children, []string{
		"sandbox://alpha/owned-by-viewer",
		"sandbox://alpha/granted",
		"sandbox://alpha/project",
	})

	empty, err := st.ListSandboxes(ctx, fixture.tenant, SandboxListFilter{Caller: SandboxCaller{}}, 500)
	if err != nil || len(empty) != 0 {
		t.Fatalf("account without manage = %v err=%v, want none", sandboxIDs(empty), err)
	}

	if _, err := st.GetSandboxVisible(ctx, fixture.tenant, fixture.Foreign, viewer); err == nil {
		t.Fatal("foreign visible read succeeded")
	} else if err != ErrSandboxNotFound {
		t.Fatalf("foreign visible read err = %v, want ErrSandboxNotFound", err)
	}
	if record, err := st.GetSandboxVisible(ctx, fixture.tenant, fixture.Granted, viewer); err != nil || record.SandboxID != fixture.Granted {
		t.Fatalf("granted visible read = %+v err=%v", record, err)
	}

	grants, err := st.ListSandboxGrants(ctx, fixture.tenant, fixture.Granted)
	if err != nil || len(grants) != 3 {
		t.Fatalf("grants = %+v err=%v", grants, err)
	}
	if grants[0].GranteeType != SandboxGrantBot || grants[1].GranteeType != SandboxGrantProject ||
		grants[2].GranteeType != SandboxGrantSession {
		t.Fatalf("grant order = %+v, want bot,project,session", grants)
	}
}
