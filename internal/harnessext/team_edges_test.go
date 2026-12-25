package harnessext_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/kernel"
)

// TestTeamEdgesAreCommittedInTheParentLedger pins jixoai/keel#525 end to end:
// a team start writes one team.started in the captain session; three spawns
// write three agent.dispatch rows correlated by the model toolCallId; every
// child writes one agent.message reply edge; a refused spawn writes no edge.
func TestTeamEdgesAreCommittedInTheParentLedger(t *testing.T) {
	h := newDepthHarness(t, intPtr(3))
	starter := harnessext.NewTurnStarter(h.gate, h.kern, nil, testLogger())
	captain := h.root

	if _, err := starter.StartTurn(context.Background(), harnessext.StartTurnRequest{
		TenantID: h.tenant, SessionID: captain, Text: "start the team", RequestID: "team-start-1",
		TeamStart: &harnessext.TeamStart{
			TeamID: "video-team", TeamRevision: 7, TeamHash: "team-hash",
			CaptainBotID: "captain-bot", Mission: "make a video",
		},
	}); err != nil {
		t.Fatalf("team start: %v", err)
	}

	baseCtx := harnessext.WithRunScope(context.Background(), harnessext.RunScope{
		TenantID: h.tenant, SessionID: captain, RunID: "run_525",
	})
	baseCtx = agentcore.WithToolRunScope(baseCtx, agentcore.ToolRunScope{
		TenantID: h.tenant.String(), SessionID: captain.String(), TeamID: "video-team",
	})
	children := make([]harnessext.SubagentRecord, 0, 3)
	for i := 0; i < 3; i++ {
		task := fmt.Sprintf("task %d", i)
		callID := fmt.Sprintf("call_spawn_%d", i)
		ctx := agentcore.WithToolCallID(baseCtx, callID)
		result, err := h.runner.Spawn(ctx, harnessext.SpawnRequest{
			TenantID: h.tenant, ParentSessionID: captain, Task: task,
		})
		if err != nil {
			t.Fatalf("spawn %d: %v", i, err)
		}
		if result.Status != "done" {
			t.Fatalf("spawn %d status = %q", i, result.Status)
		}
		record, ok := h.runner.Get(uuid.MustParse(result.SessionID))
		if !ok {
			t.Fatalf("spawn %d record missing", i)
		}
		children = append(children, record)
	}

	parentEvents := loadScopeEvents(t, h, h.tenant, captain)
	if got := countEventKind(parentEvents, kernel.KindTeamStarted); got != 1 {
		t.Fatalf("team.started rows = %d, want 1", got)
	}
	if got := countEventKind(parentEvents, kernel.KindAgentDispatch); got != 3 {
		t.Fatalf("agent.dispatch rows = %d, want 3", got)
	}
	var teamPayload struct {
		TeamID           string `json:"teamId"`
		TeamRevision     int64  `json:"teamRevision"`
		TeamHash         string `json:"teamHash"`
		CaptainSessionID string `json:"captainSessionId"`
		CaptainBotID     string `json:"captainBotId"`
		MissionSHA256    string `json:"missionSha256"`
	}
	if err := json.Unmarshal(firstEventOfKind(parentEvents, kernel.KindTeamStarted).Payload, &teamPayload); err != nil {
		t.Fatal(err)
	}
	wantMission := sha256.Sum256([]byte("make a video"))
	if teamPayload.TeamID != "video-team" || teamPayload.TeamRevision != 7 ||
		teamPayload.TeamHash != "team-hash" || teamPayload.CaptainSessionID != captain.String() ||
		teamPayload.CaptainBotID != "captain-bot" ||
		teamPayload.MissionSHA256 != hex.EncodeToString(wantMission[:]) {
		t.Fatalf("team.started payload = %+v", teamPayload)
	}

	seenCalls := make(map[string]bool)
	for _, event := range parentEvents {
		if event.Kind != kernel.KindAgentDispatch {
			continue
		}
		var payload struct {
			ParentSessionID string `json:"parentSessionId"`
			ChildSessionID  string `json:"childSessionId"`
			TeamID          string `json:"teamId"`
			ToolCallID      string `json:"toolCallId"`
			Depth           int    `json:"depth"`
			ModeID          string `json:"modeId"`
			TaskSHA256      string `json:"taskSha256"`
		}
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.ParentSessionID != captain.String() || payload.TeamID != "video-team" ||
			payload.Depth != 1 || payload.ModeID != "subagent" || payload.ToolCallID == "" {
			t.Fatalf("agent.dispatch payload = %+v", payload)
		}
		seenCalls[payload.ToolCallID] = true
	}
	for i := 0; i < 3; i++ {
		if !seenCalls[fmt.Sprintf("call_spawn_%d", i)] {
			t.Fatalf("agent.dispatch missing toolCallId call_spawn_%d (seen %v)", i, seenCalls)
		}
	}

	// The sender-side reply edge is in each child session and names the parent.
	for _, child := range children {
		childID := uuid.MustParse(child.SessionID)
		childEvents := loadScopeEvents(t, h, h.tenant, childID)
		if got := countEventKind(childEvents, kernel.KindAgentMessage); got != 1 {
			t.Fatalf("child %s agent.message rows = %d, want 1", childID, got)
		}
		event := firstEventOfKind(childEvents, kernel.KindAgentMessage)
		var payload struct {
			FromSessionID string `json:"fromSessionId"`
			ToSessionID   string `json:"toSessionId"`
			ToolCallID    string `json:"toolCallId"`
			Direction     string `json:"direction"`
		}
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.FromSessionID != childID.String() || payload.ToSessionID != captain.String() ||
			payload.Direction != "response" || payload.ToolCallID == "" {
			t.Fatalf("agent.message payload = %+v", payload)
		}
	}

	// Replaying from the beginning yields the same edges (the ledger is the
	// truth), and no dispatch was invented for a refused spawn.
	replayed := loadScopeEvents(t, h, h.tenant, captain)
	if got := countEventKind(replayed, kernel.KindAgentDispatch); got != 3 {
		t.Fatalf("replayed agent.dispatch rows = %d, want 3", got)
	}
	forbidden := newDepthHarness(t, intPtr(0))
	if _, err := forbidden.runner.Spawn(context.Background(), harnessext.SpawnRequest{
		TenantID: forbidden.tenant, ParentSessionID: forbidden.root, Task: "refused",
	}); err == nil {
		t.Fatal("depth-0 spawn succeeded")
	}
	if got := countEventKind(loadScopeEvents(t, forbidden, forbidden.tenant, forbidden.root), kernel.KindAgentDispatch); got != 0 {
		t.Fatalf("a refused spawn wrote %d dispatch rows", got)
	}
}

func loadScopeEvents(t *testing.T, h *depthHarness, tenant, session uuid.UUID) []kernel.Event {
	t.Helper()
	events, err := h.kern.LoadEvents(context.Background(), kernel.Scope{TenantID: tenant, SessionID: session}, 0, 500)
	if err != nil {
		t.Fatalf("load events %s: %v", session, err)
	}
	return events
}

func countEventKind(events []kernel.Event, kind kernel.EventKind) int {
	count := 0
	for _, event := range events {
		if event.Kind == kind {
			count++
		}
	}
	return count
}

func firstEventOfKind(events []kernel.Event, kind kernel.EventKind) kernel.Event {
	for _, event := range events {
		if event.Kind == kind {
			return event
		}
	}
	return kernel.Event{}
}
