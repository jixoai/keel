package harnessapi

// GET /v1/storage/events: the storage page's realtime tail (change
// keel-storage-mounts, SSE). One super-admin client subscribes once and receives
//
//	event: snapshot   the current mounts + bindings (so a reconnect renders
//	                  immediately)
//	event: storage    one mount/binding fact after the next successful probe or
//	                  binding commit
//	: ping            every 15s, so an idle proxy does not drop the stream
//
// The handler owns the subscription: it closes it on every exit path (context
// cancellation, a write failure, the manager closing), so no goroutine or
// subscriber slot leaks. The facts are invalidation hints, not rows: a client
// re-reads GET /v1/storage/mounts or /v1/storage/bindings after one.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// storageEventHeartbeatDefault stays under a typical 75s proxy idle timeout.
const storageEventHeartbeatDefault = 15 * time.Second

// storageCodeEventsUnavailable marks a deployment whose seam has no event
// source, so a client can tell it apart from a transient failure.
const storageCodeEventsUnavailable = "storage_events_unavailable"

func (s *Server) storageEvents(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.storageCaller(w, r); !ok {
		return
	}
	source := s.cfg.StorageEvents
	if source == nil {
		writeIdentityError(w, http.StatusServiceUnavailable, storageCodeEventsUnavailable,
			"storage events are not wired in this deployment")
		return
	}
	// Subscribe before the first write: an event published while the snapshot is
	// being written queues in the cursor instead of being lost.
	cursor, err := source.SubscribeStorageEvents()
	if err != nil {
		// The subscriber budget is the expected refusal; the body still says why.
		writeIdentityError(w, http.StatusServiceUnavailable, storageCodeEventsUnavailable, err.Error())
		return
	}
	defer cursor.Close()

	// Next blocks; a derived context lets a write failure unblock it without
	// waiting for the client to disconnect.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	// The spec's wording (and the one EventSource clients expect); X-Accel
	// stops an nginx-style proxy from buffering the stream into uselessness.
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher := http.NewResponseController(w)
	// A reconnect hint: the facts are not replayable, but the snapshot frame is
	// regenerated on every connection, so a reconnected client is complete.
	if _, err := fmt.Fprint(w, "retry: 2000\n\n"); err != nil {
		return
	}
	if err := flusher.Flush(); err != nil {
		return
	}
	if err := s.writeStorageSSE(w, flusher, "snapshot", s.storageEventsSnapshot()); err != nil {
		return
	}

	heartbeat := s.cfg.StorageEventsHeartbeat
	if heartbeat <= 0 {
		heartbeat = storageEventHeartbeatDefault
	}
	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()

	// One reader goroutine per connection, bounded by the cursor's own buffer;
	// it exits when the handler returns (cancel) or the subscription ends.
	events := make(chan StorageEvent)
	readerDone := make(chan struct{})
	defer close(readerDone)
	go func() {
		defer close(events)
		for {
			event, ok := cursor.Next(ctx)
			if !ok {
				return
			}
			select {
			case events <- event:
			case <-readerDone:
				return
			case <-ctx.Done():
				return
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			if err := flusher.Flush(); err != nil {
				return
			}
		case event, ok := <-events:
			if !ok {
				return
			}
			if err := s.writeStorageSSE(w, flusher, "storage", event); err != nil {
				return
			}
		}
	}
}

// writeStorageSSE writes one named frame and flushes it. The payload is
// marshalled first so a partial frame never reaches the client.
func (s *Server) writeStorageSSE(w http.ResponseWriter, flusher *http.ResponseController, name string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, raw); err != nil {
		return err
	}
	return flusher.Flush()
}

// storageEventsReady reports whether the live storage page is available: it
// needs both halves of the seam (the projections for the snapshot and the source
// for the facts).
func (s *Server) storageEventsReady() bool {
	return s.cfg.Storage != nil && s.cfg.StorageEvents != nil
}

// storageEventsSnapshot builds the first frame from the ordinary projections.
func (s *Server) storageEventsSnapshot() StorageEventsSnapshot {
	seam := s.cfg.Storage
	if seam == nil {
		return StorageEventsSnapshot{}
	}
	set := storageBindingsView(seam.Bindings())
	return StorageEventsSnapshot{
		CoreMount: storageCoreMount(seam.Mounts()),
		Revision:  set.Revision,
		Mounts:    storageMountsSorted(seam.Mounts()),
		Bindings:  set.Bindings,
	}
}
