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
	return p.subscribePartials(tenantID, sessionID, false, 0)
}

func (p *partialSource) SubscribePartialsIf(tenantID, sessionID uuid.UUID, epoch uint64) (<-chan httpapi.PartialFrame, func()) {
	return p.subscribePartials(tenantID, sessionID, true, epoch)
}

func (p *partialSource) Epoch(tenantID, sessionID uuid.UUID) uint64 {
	return p.hub.Epoch(tenantID, sessionID)
}

func (p *partialSource) subscribePartials(tenantID, sessionID uuid.UUID, checkEpoch bool, epoch uint64) (<-chan httpapi.PartialFrame, func()) {
	// SubscribeResume rather than Subscribe: this adapter serves the SSE
	// stream, and its first frame carries the session's current assistant text
	// (Replace set) so a reconnect mid-run resumes the in-flight preview
	// instead of silently appending to a stale one (issue #117 review P2.1).
	var in <-chan harnessext.Partial
	var cancelHub func()
	if checkEpoch {
		in, cancelHub = p.hub.SubscribeResumeIf(tenantID, sessionID, epoch)
	} else {
		in, cancelHub = p.hub.SubscribeResume(tenantID, sessionID)
	}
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
				select {
				case out <- httpapi.PartialFrame{Event: "partial", Data: raw}:
				case <-stop:
					return
				default:
					// Slow client: drop the frame rather than block the run.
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
