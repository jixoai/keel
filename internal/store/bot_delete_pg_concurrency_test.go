package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// The delete guards are only useful if the row they check cannot gain a new
// reference after the check. These PostgreSQL-only tests hold DeleteBot at the
// seam after its Bot row lock and guard reads, start the writer, and assert the
// writer either waits (and fails after the delete) or the delete sees it. The
// old read-only guard lets the writer commit and leaves a dangling reference.

func TestDeleteBotSerializesSandboxOwnerCreate(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, bot := identityFixture(t, st)
	tenant := account.TenantID

	otherRole, err := st.CreateRole(ctx, RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Sandbox Owner"})
	if err != nil {
		t.Fatalf("create other role: %v", err)
	}
	otherProfile, err := st.CreateProfile(ctx, ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: account.ID, RoleID: otherRole.ID,
	})
	if err != nil {
		t.Fatalf("create other profile: %v", err)
	}
	otherBot, err := st.CreateBot(ctx, BotRecord{
		TenantID: tenant, ID: "sandbox-owner-" + tenant.String()[:8], Name: "Sandbox Owner",
		ProfileID: otherProfile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("create other bot: %v", err)
	}
	const deviceID = "race-device"
	if _, err := st.CreateDevice(ctx, DeviceRecord{
		TenantID: tenant, DeviceID: deviceID, Name: "Race Device",
		SSHAddress: "ssh://race@example.com:22", RootAddress: "device://" + deviceID,
		OwnerBotID: otherBot.ID, Probed: true, Status: "online",
	}); err != nil {
		t.Fatalf("create device: %v", err)
	}

	locked := make(chan struct{})
	release := make(chan struct{})
	var lockedOnce, releaseOnce sync.Once
	releaseDelete := func() { releaseOnce.Do(func() { close(release) }) }
	st.botDeleteGuardLocked = func() {
		lockedOnce.Do(func() { close(locked) })
		<-release
	}
	t.Cleanup(func() {
		releaseDelete()
		st.botDeleteGuardLocked = nil
	})

	deleteDone := make(chan error, 1)
	go func() { deleteDone <- st.DeleteBot(ctx, tenant, bot.ID) }()
	<-locked

	sandboxDone := make(chan error, 1)
	go func() {
		_, err := st.CreateSandbox(ctx, SandboxRecord{
			TenantID: tenant, SandboxID: "sandbox://" + deviceID + "/new", DeviceID: deviceID,
			ParentAddress: "device://" + deviceID, OwnerBotID: bot.ID,
		})
		sandboxDone <- err
	}()
	select {
	case err := <-sandboxDone:
		t.Fatalf("sandbox create completed before the Bot delete released: %v", err)
	case <-time.After(200 * time.Millisecond):
	}

	releaseDelete()
	if err := <-deleteDone; err != nil {
		t.Fatalf("delete bot: %v", err)
	}
	if err := <-sandboxDone; err == nil {
		t.Fatal("sandbox create succeeded after the owner Bot was deleted")
	}
	var owned int
	if err := st.PoolForTest().QueryRow(ctx,
		`SELECT count(*) FROM sandboxes WHERE tenant_id = $1 AND owner_bot_id = $2`,
		tenant, bot.ID).Scan(&owned); err != nil {
		t.Fatalf("count sandboxes: %v", err)
	}
	if owned != 0 {
		t.Fatalf("dangling sandboxes owned by the deleted bot = %d", owned)
	}
}

func TestDeleteBotSerializesTeamRosterAdd(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, bot := identityFixture(t, st)
	tenant := account.TenantID
	team, err := st.CreateTeamBot(ctx, TeamBotRecord{
		TenantID: tenant, ID: "race-team-" + tenant.String()[:8], Name: "Race Team",
		Mission: "race", Roster: json.RawMessage(`[]`),
	})
	if err != nil {
		t.Fatalf("create team: %v", err)
	}

	locked := make(chan struct{})
	release := make(chan struct{})
	var lockedOnce, releaseOnce sync.Once
	releaseDelete := func() { releaseOnce.Do(func() { close(release) }) }
	st.botDeleteGuardLocked = func() {
		lockedOnce.Do(func() { close(locked) })
		<-release
	}
	t.Cleanup(func() {
		releaseDelete()
		st.botDeleteGuardLocked = nil
	})

	deleteDone := make(chan error, 1)
	go func() { deleteDone <- st.DeleteBot(ctx, tenant, bot.ID) }()
	<-locked

	writer := team
	writer.Roster = json.RawMessage(`[{"botId":"` + bot.ID + `","role":"captain"}]`)
	writer.Revision = 1
	writerDone := make(chan error, 1)
	go func() {
		_, err := st.UpdateTeamBot(ctx, writer, 0)
		writerDone <- err
	}()
	select {
	case err := <-writerDone:
		t.Fatalf("roster update completed before the Bot delete released: %v", err)
	case <-time.After(200 * time.Millisecond):
	}

	releaseDelete()
	if err := <-deleteDone; err != nil {
		t.Fatalf("delete bot: %v", err)
	}
	if err := <-writerDone; !errors.Is(err, ErrBotNotFound) {
		t.Fatalf("roster update after delete err = %v, want ErrBotNotFound", err)
	}
	var roster []byte
	if err := st.PoolForTest().QueryRow(ctx,
		`SELECT roster FROM team_bots WHERE tenant_id = $1 AND team_bot_id = $2`,
		tenant, team.ID).Scan(&roster); err != nil {
		t.Fatalf("read roster: %v", err)
	}
	if strings.Contains(string(roster), bot.ID) {
		t.Fatalf("roster still names the deleted bot: %s", roster)
	}
}
