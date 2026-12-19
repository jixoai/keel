package harnessapi

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/mcp"
)

// TestPartialSourceEmitsToolProgress pins jixoai/keel#524's transient frame:
// one MCP progress notification yields the historical "partial" frame byte for
// byte AND the additive "tool.progress" frame with the correlation key and an
// epoch-millisecond clock. Neither frame is durable.
func TestPartialSourceEmitsToolProgress(t *testing.T) {
	hub := harnessext.NewPartialHub()
	source := PartialSource(hub)
	tenant, session := uuid.New(), uuid.New()
	ch, cancel := source.SubscribePartials(tenant, session)
	defer cancel()

	total := 4.0
	if !hub.PublishMCPProgress(tenant, session, "call_524", mcp.ProgressNotification{
		Progress: 3, Total: &total, Message: "render 37%",
	}) {
		t.Fatal("progress frame was not delivered")
	}

	frames := make([]struct {
		event string
		data  []byte
	}, 0, 2)
	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	for len(frames) < 2 {
		select {
		case frame, ok := <-ch:
			if !ok {
				t.Fatalf("partial channel closed after %d frames", len(frames))
			}
			frames = append(frames, struct {
				event string
				data  []byte
			}{frame.Event, frame.Data})
		case <-deadline.C:
			t.Fatalf("frames = %+v, want partial and tool.progress", frames)
		}
	}
	if frames[0].event != "partial" {
		t.Fatalf("first frame event = %q, want the unchanged partial envelope", frames[0].event)
	}
	if frames[1].event != "tool.progress" {
		t.Fatalf("second frame event = %q, want tool.progress", frames[1].event)
	}
	var payload struct {
		ToolCallID string  `json:"toolCallId"`
		Progress   float64 `json:"progress"`
		Total      float64 `json:"total"`
		Message    string  `json:"message"`
		At         int64   `json:"at"`
	}
	if err := json.Unmarshal(frames[1].data, &payload); err != nil {
		t.Fatalf("decode tool.progress: %v", err)
	}
	if payload.ToolCallID != "call_524" || payload.Progress != 3 || payload.Total != 4 {
		t.Fatalf("tool.progress payload = %+v", payload)
	}
	if payload.Message != "render 37%" || payload.At <= 0 {
		t.Fatalf("tool.progress message/at = %q/%d", payload.Message, payload.At)
	}
}
