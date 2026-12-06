package main

// The host adapter from storagemount.Manager to the harnessapi Storage seam.
// The API package does not import cmd/keel and the Manager does not import the
// HTTP contract, so the conversion lives here: it is the one place that knows
// both shapes.
//
// Every projection is redacted: a mount carries a SQLite path or a PostgreSQL
// schema plus the environment VARIABLE name, never a DSN value. The Manager
// keeps DSN values only in its open-time config map and never copies one into a
// MountStatus, so the adapter has nothing to strip: the guarantee is structural.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jixoai/keel/internal/harnessapi"
	"github.com/jixoai/keel/internal/storageengine"
	"github.com/jixoai/keel/internal/storagemount"
)

// storageSeam adapts one opened Manager to the HTTP seam.
type storageSeam struct {
	manager *storagemount.Manager
}

var _ harnessapi.StorageService = storageSeam{}

// newStorageSeam returns the seam, or a nil interface when no manager was
// opened (the legacy single-store path a test may still build). A nil seam
// answers 503 on every route and reports the capability flags false.
func newStorageSeam(manager *storagemount.Manager) harnessapi.StorageService {
	if manager == nil {
		return nil
	}
	return storageSeam{manager: manager}
}

// Engines lists the compiled-in descriptors; it touches no database.
func (storageSeam) Engines() []storageengine.Descriptor {
	return storageengine.Builtins().List()
}

// Mounts projects every declared mount and the global revision. The seam takes
// the core flag from the Manager so the API does not have to infer it.
func (s storageSeam) Mounts() []harnessapi.StorageMount {
	statuses := s.manager.List()
	out := make([]harnessapi.StorageMount, 0, len(statuses))
	for _, status := range statuses {
		out = append(out, seamMountView(status))
	}
	return out
}

// Mount returns one mount's last known projection.
func (s storageSeam) Mount(name string) (harnessapi.StorageMount, bool) {
	status, ok := s.manager.Status(name)
	if !ok {
		return harnessapi.StorageMount{}, false
	}
	return seamMountView(status), true
}

// Probe runs the read-only check and returns the fresh status. A failed check
// still returns the status (health unavailable plus the detail).
func (s storageSeam) Probe(ctx context.Context, name string) (harnessapi.StorageMount, error) {
	status, err := s.manager.Probe(ctx, name)
	if err != nil {
		// A probe that could not even start (unknown mount, closed manager)
		// carries no useful status; a failed check returns one.
		if status.Name == "" {
			return harnessapi.StorageMount{}, err
		}
	}
	return seamMountView(status), err
}

// Bindings projects the persisted matrix.
func (s storageSeam) Bindings() harnessapi.StorageBindings {
	set := s.manager.Bindings()
	out := harnessapi.StorageBindings{
		Revision: set.Revision,
		Bindings: make([]harnessapi.StorageBindingView, 0, len(set.Bindings)),
	}
	for _, binding := range set.Bindings {
		out.Bindings = append(out.Bindings, harnessapi.StorageBindingView{
			Scope: binding.Scope, Mount: binding.Mount, Revision: binding.Revision,
			UpdatedAt: storageTime(binding.UpdatedAt),
		})
	}
	return out
}

// PutBindings validates through the Manager and returns the committed revision.
// The Manager refreshes its snapshot after the write, so a subsequent Bindings
// call (and the response the API builds from it) reflects the commit.
//
// An undeclared target is translated to the seam sentinel the HTTP layer maps
// to 400; every other refusal keeps the registry sentinel (core, conflict, an
// invalid scope) so the status table stays in one place.
func (s storageSeam) PutBindings(ctx context.Context, updates map[string]string, expectedRevision int64, actor string) (int64, error) {
	revision, err := s.manager.PutBindings(ctx, updates, expectedRevision, actor)
	if err != nil && errors.Is(err, storagemount.ErrMountUnconfigured) {
		return 0, fmt.Errorf("%w: %v", harnessapi.ErrStorageUndeclaredMount, err)
	}
	return revision, err
}

// storageEventSource adapts the Manager's change broadcast onto the API seam.
// The cursor is the Manager's own subscription, so there is no relay goroutine:
// Next blocks on the Manager's bounded channel and Close removes the
// subscription.
type storageEventSource struct {
	manager *storagemount.Manager
}

var _ harnessapi.StorageEventSource = storageEventSource{}

// newStorageEventSource returns nil when no manager was opened, which keeps the
// storage.events capability false on the legacy single-store path.
func newStorageEventSource(manager *storagemount.Manager) harnessapi.StorageEventSource {
	if manager == nil {
		return nil
	}
	return storageEventSource{manager: manager}
}

// SubscribeStorageEvents registers one SSE reader.
func (s storageEventSource) SubscribeStorageEvents() (harnessapi.StorageEventCursor, error) {
	subscription, err := s.manager.Subscribe()
	if err != nil {
		return nil, err
	}
	return storageEventCursor{subscription: subscription}, nil
}

// storageEventCursor is one live subscription on the API seam's cursor shape.
type storageEventCursor struct {
	subscription *storagemount.EventSubscription
}

// Next blocks until the next fact, the subscription ends, or ctx is done.
func (c storageEventCursor) Next(ctx context.Context) (harnessapi.StorageEvent, bool) {
	select {
	case <-ctx.Done():
		return harnessapi.StorageEvent{}, false
	case <-c.subscription.Done():
		return harnessapi.StorageEvent{}, false
	case event := <-c.subscription.Events():
		return storageEventView(event), true
	}
}

// Close releases the subscription.
func (c storageEventCursor) Close() { c.subscription.Close() }

// storageEventView converts one Manager event to the wire shape.
func storageEventView(event storagemount.Event) harnessapi.StorageEvent {
	at := ""
	if !event.At.IsZero() {
		at = event.At.UTC().Format(time.RFC3339)
	}
	return harnessapi.StorageEvent{
		Type: string(event.Type), Revision: event.Revision, Mount: event.Mount,
		Health: event.Health, Scopes: append([]string(nil), event.Scopes...), At: at,
	}
}

// seamMountView converts one Manager status to the wire projection.
func seamMountView(status storagemount.MountStatus) harnessapi.StorageMount {
	return harnessapi.StorageMount{
		Name:        status.Name,
		Engine:      string(status.Engine),
		Core:        status.Core,
		BoundScopes: append([]string(nil), status.Bound...),
		Location:    status.Location,
		Health:      status.Health,
		Detail:      status.Detail,
		CheckedAt:   storageTime(status.CheckedAt),
	}
}

// storageTime renders a timestamp as RFC3339 in UTC, or "" for the zero value
// (a mount that has not been probed since the process started).
func storageTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}
