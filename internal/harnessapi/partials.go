package harnessapi

import (
	"encoding/json"
	"sync"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/httpapi"
)

// PartialSource adapts the in-process partial hub to the SSE seam of
// internal/httpapi. The adapter owns the slow-consumer policy: the hub already
// drops when its subscriber buffer is full, and the adapter does the same while
// converting to the transport frame type.
func PartialSource(hub *harnessext.PartialHub) httpapi.PartialSource {
	if hub == nil {
		return nil
	}
	return &partialSource{hub: hub}
}

type partialSource struct {
	hub *harnessext.PartialHub
}

func (p *partialSource) SubscribePartials(tenantID, sessionID uuid.UUID) (<-chan httpapi.PartialFrame, func()) {
	return p.pump(p.hub.SubscribeResume(tenantID, sessionID))
}

func (p *partialSource) SubscribePartialsAt(tenantID, sessionID uuid.UUID, watermark int64, epoch uint64) (<-chan httpapi.PartialFrame, func()) {
	// SubscribeResumeAt rather than SubscribeResume: the SSE stream's first
	// frame carries the session's LIVE, UNCOMMITTED draft (whole text, Replace
	// set) only while the hub's generation still matches the one the handler
	// sampled before writing its committed backlog. Committed assistant bodies
	// are never served (CommitMessage drops the draft; the committed event
	// stream owns the body — issue #759), and a stale generation is live-only.
	return p.pump(p.hub.SubscribeResumeAt(tenantID, sessionID, watermark, epoch))
}

func (p *partialSource) Epoch(tenantID, sessionID uuid.UUID) uint64 {
	return p.hub.Epoch(tenantID, sessionID)
}

// pump converts the hub's frames to transport frames. The adapter owns the
// slow-consumer policy: the hub already drops when its subscriber buffer is
// full, and the adapter does the same while converting.
func (p *partialSource) pump(in <-chan harnessext.Partial, cancelHub func()) (<-chan httpapi.PartialFrame, func()) {
	out := make(chan httpapi.PartialFrame, partialBufferFrames)
	var once sync.Once
	stop := make(chan struct{})
	go func() {
		defer close(out)
		for {
			select {
			case <-stop:
				return
			case partial, ok := <-in:
				if !ok {
					return
				}
				raw, err := json.Marshal(partial)
				if err != nil {
					continue
				}
				for _, frame := range partialFrames(partial, raw) {
					select {
					case out <- frame:
					case <-stop:
						return
					default:
						// Slow client: drop the frame rather than block the run.
					}
				}
			}
		}
	}()
	cancel := func() {
		once.Do(func() {
			close(stop)
			cancelHub()
		})
	}
	return out, cancel
}

const partialBufferFrames = 16

// toolProgressPayload is the normalized transient frame jixoai/keel#524 asks
// for. It keeps the correlation key (toolCallId) and a millisecond clock.
type toolProgressPayload struct {
	ToolCallID string   `json:"toolCallId"`
	Progress   *float64 `json:"progress,omitempty"`
	Total      *float64 `json:"total,omitempty"`
	Message    string   `json:"message,omitempty"`
	At         int64    `json:"at"`
}

// partialFrames maps one hub frame to its transport frames. The historical
// "partial" event is always preserved byte for byte; an MCP progress frame
// additionally gets the additive "tool.progress" event so a client can key the
// explicit lifecycle without parsing the envelope. Both are id-less (the SSE
// handler never writes an id for a partial), so neither moves a cursor.
func partialFrames(partial harnessext.Partial, raw []byte) []httpapi.PartialFrame {
	frames := make([]httpapi.PartialFrame, 0, 2)
	frames = append(frames, httpapi.PartialFrame{Event: "partial", Data: raw})
	if partial.Type != harnessext.PartialMCPProgress {
		return frames
	}
	at := partial.At
	payload, err := json.Marshal(toolProgressPayload{
		ToolCallID: partial.MessageID,
		Progress:   partial.Progress,
		Total:      partial.Total,
		Message:    partial.Message,
		At:         at.UnixMilli(),
	})
	if err != nil {
		return frames
	}
	return append(frames, httpapi.PartialFrame{Event: "tool.progress", Data: payload})
}
