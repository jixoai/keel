package httpapi

// Token-level partial bypass (keel-agent A5).
//
// A partial frame is NOT an event: it is never stored, never replayed from the
// event log and never carries an SSE id, so it cannot move a client's
// Last-Event-ID cursor. The runtime's SSE handler subscribes only when the
// client asks for `?partials=1`; the producer is an in-process hub
// (internal/harnessext). The first frame a reconnect receives may be the hub's
// current-text snapshot (a partial-shaped, id-less replacement frame) so the
// in-flight preview resumes; the committed event stream remains authoritative
// for everything a client resumes its cursor from.

import "github.com/google/uuid"

// PartialFrame is one transport frame of the bypass. Event names are stable
// strings (for example "partial"); Data is the JSON document.
type PartialFrame struct {
	Event string
	Data  []byte
}

// PartialSource is the subscription seam of the SSE handler. A session with no
// subscribers costs nothing: the source is consulted only for a request that
// asked for partials.
type PartialSource interface {
	// SubscribePartials returns a channel and a cancel function. The channel is
	// closed by the source when it stops; a slow consumer drops frames instead
	// of blocking the producer (the source owns the back-pressure policy).
	SubscribePartials(tenantID, sessionID uuid.UUID) (<-chan PartialFrame, func())
	// SubscribePartialsAt is SubscribePartials gated on the resume pair the
	// caller fixed before writing its committed backlog: the committed
	// watermark and the source's snapshot generation. The snapshot is the
	// session's live UNCOMMITTED draft only, served (Replace set, whole draft)
	// while the generation is unchanged; a committed assistant.message body is
	// never served (the committed event stream owns it; replaying it painted
	// the paragraph twice — issue #759). The watermark orders the committed
	// backlog; it does not select snapshot text. A stale generation is
	// live-only.
	SubscribePartialsAt(tenantID, sessionID uuid.UUID, watermark int64, epoch uint64) (<-chan PartialFrame, func())
	// Epoch returns the source's current snapshot generation.
	Epoch(tenantID, sessionID uuid.UUID) uint64
}
