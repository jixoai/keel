package httpapi

// Incremental JSON response writer (issue #680).
//
// writeJSON and the session-event list used to materialise the complete
// response body with json.Marshal before writing a single byte. A decade-long
// session's event list is unbounded in size, so the HTTP path grew with the
// log exactly like the runner did. These helpers encode JSON node by node:
//
//   - writeJSONStream encodes maps key-by-key and slices element-by-element
//     (delegating custom marshalers to json.Marshal as one bounded unit).
//     writeJSON calls it into a bytes.Buffer so marshal errors still map to
//     500 before the status line; the buffer holds the whole encoded body for
//     the handlers that still use writeJSON (several can be large or
//     unbounded, e.g. externalList, getTenantUsage, pendingInputs, media/chat raw);
//   - streamingEventList streams the events page by page (keyset cursor inside
//     the requested page budget), marshalling each event individually and
//     never holding a []store.Event or the whole encoded response.
//
// Byte formatting matches encoding/json's compact output (sorted object keys,
// same escaping), which existing tests compare verbatim.

import (
	"encoding"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"sort"

	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
)

// marshalJSONField writes value as compact JSON. json.Marshal is used per field
// rather than for the whole envelope so each value's bytes are released before
// the next field is encoded.
func writeJSONField(w io.Writer, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = w.Write(raw)
	return err
}

// writeJSONStream writes body to w without materialising the full document.
// Maps are emitted key-by-key in sorted order, slices element-by-element, and
// every scalar/element is encoded with encoding/json; the written bytes are
// identical to json.Marshal(body). Only one element (or one non-streamable
// struct value) is buffered at a time.
func writeJSONStream(w io.Writer, body any) error {
	return writeStreamValue(w, reflect.ValueOf(body))
}

// writeStreamValue recursively encodes one value. Any node whose type (or,
// when addressable, its pointer type) implements encoding/json.Marshaler,
// encoding.TextAppender or encoding.TextMarshaler is delegated to json.Marshal
// as a bounded unit; the method priority matches encoding/json (Marshaler,
// then TextAppender, then TextMarshaler) and pointer-receiver methods are only
// honoured for addressable values, exactly like json.Marshal. Maps with string
// keys and slices stream element by element.
func writeStreamValue(w io.Writer, v reflect.Value) error {
	if !v.IsValid() {
		_, err := w.Write([]byte("null"))
		return err
	}
	// Interfaces are unwrapped before method dispatch: json.Marshal encodes the
	// dynamic value, so the interface wrapper itself is never a marshaller.
	if v.Kind() == reflect.Interface {
		if v.IsNil() {
			_, err := w.Write([]byte("null"))
			return err
		}
		return writeStreamValue(w, v.Elem())
	}
	if v.Kind() == reflect.Pointer && v.IsNil() {
		_, err := w.Write([]byte("null"))
		return err
	}
	if custom, ok := customMarshalReceiver(v); ok {
		return writeJSONField(w, custom)
	}
	switch v.Kind() {
	case reflect.Pointer:
		return writeStreamValue(w, v.Elem())
	case reflect.Map:
		if v.IsNil() {
			_, err := w.Write([]byte("null"))
			return err
		}
		// encoding/json also supports integer and encoding.TextMarshaler map
		// keys; those maps are delegated as one bounded unit so key ordering
		// and formatting match the json package exactly.
		if v.Type().Key().Kind() != reflect.String {
			return writeJSONField(w, v.Interface())
		}
		keys := v.MapKeys()
		keyStrings := make([]string, len(keys))
		for i, k := range keys {
			keyStrings[i] = k.String()
		}
		sort.Strings(keyStrings)
		if _, err := w.Write([]byte{'{'}); err != nil {
			return err
		}
		for i, key := range keyStrings {
			if i > 0 {
				if _, err := w.Write([]byte{','}); err != nil {
					return err
				}
			}
			if err := writeJSONField(w, key); err != nil {
				return err
			}
			if _, err := w.Write([]byte{':'}); err != nil {
				return err
			}
			if err := writeStreamValue(w, v.MapIndex(reflect.ValueOf(key).Convert(v.Type().Key()))); err != nil {
				return err
			}
		}
		_, err := w.Write([]byte{'}'})
		return err
	case reflect.Slice, reflect.Array:
		if v.Kind() == reflect.Slice && v.IsNil() {
			_, err := w.Write([]byte("null"))
			return err
		}
		// Byte slices / arrays without an element marshaler use encoding/json's
		// special representation (base64 for slices, number array for arrays);
		// delegating the node keeps that byte-identical in one bounded unit.
		if v.Type().Elem().Kind() == reflect.Uint8 && !elemHasCustomMarshaler(v.Type().Elem()) {
			return writeJSONField(w, v.Interface())
		}
		if _, err := w.Write([]byte{'['}); err != nil {
			return err
		}
		for i := 0; i < v.Len(); i++ {
			if i > 0 {
				if _, err := w.Write([]byte{','}); err != nil {
					return err
				}
			}
			if err := writeStreamValue(w, v.Index(i)); err != nil {
				return err
			}
		}
		_, err := w.Write([]byte{']'})
		return err
	default:
		// An addressable struct/scalar is handed to json.Marshal through its
		// address so pointer-receiver methods on slice elements and nested
		// fields see the same addressability json.Marshal gives them.
		if v.CanAddr() && v.Addr().CanInterface() {
			return writeJSONField(w, v.Addr().Interface())
		}
		return writeJSONField(w, v.Interface())
	}
}

// customMarshalReceiver returns the value to hand to json.Marshal when v (or
// its address, when v is addressable) implements a JSON or text marshaling
// interface. Priority follows encoding/json's method order: json.Marshaler
// wins over encoding.TextAppender, which wins over encoding.TextMarshaler.
func customMarshalReceiver(v reflect.Value) (any, bool) {
	candidates := make([]any, 0, 2)
	if v.CanInterface() {
		candidates = append(candidates, v.Interface())
	}
	if v.CanAddr() && v.Addr().CanInterface() {
		candidates = append(candidates, v.Addr().Interface())
	}
	for _, c := range candidates {
		if _, ok := c.(json.Marshaler); ok {
			return c, true
		}
	}
	for _, c := range candidates {
		if _, ok := c.(encoding.TextAppender); ok {
			return c, true
		}
	}
	for _, c := range candidates {
		if _, ok := c.(encoding.TextMarshaler); ok {
			return c, true
		}
	}
	return nil, false
}

// elemHasCustomMarshaler reports whether a byte element type participates in
// encoding/json's custom marshaling, in which case the slice/array is encoded
// element by element instead of through the byte fast path.
func elemHasCustomMarshaler(t reflect.Type) bool {
	if t.Implements(reflect.TypeFor[json.Marshaler]()) ||
		t.Implements(reflect.TypeFor[encoding.TextAppender]()) ||
		t.Implements(reflect.TypeFor[encoding.TextMarshaler]()) {
		return true
	}
	pt := reflect.PointerTo(t)
	return pt.Implements(reflect.TypeFor[json.Marshaler]()) ||
		pt.Implements(reflect.TypeFor[encoding.TextAppender]()) ||
		pt.Implements(reflect.TypeFor[encoding.TextMarshaler]())
}

// writeEventJSON writes one event in the same shape store.Event marshals to
// (field order seq, kind, payload). json.Marshal on the value handles raw
// payload validation/escaping exactly like the historical whole-document
// marshal, while keeping the buffer to one event.
func writeEventJSON(w io.Writer, ev kernel.Event) error {
	return writeJSONField(w, store.Event{Seq: ev.Seq, Kind: string(ev.Kind), Payload: ev.Payload})
}

// writeEventsPageJSON removed (issue #680 P3): streamingEventList writes each
// event as it is read and never builds a page slice of encoded events.

// streamingEventList writes the session events response incrementally: the
// envelope is opened after the first page is loaded (so 404/400 still map to
// proper statuses before any bytes are written), then each event is encoded
// one at a time as pages arrive. limit semantics match Kernel.LoadEvents: a
// non-positive or over-max limit means the default page size.
//
// It returns started=true once the status line was committed; an error after
// that point aborts the stream instead of mapping to a new status.
func streamingEventList(w http.ResponseWriter, r *http.Request, events kernel.Reader, scope kernel.Scope, after int64, requestedLimit int) (started bool, err error) {
	limit := requestedLimit
	if limit <= 0 || limit > kernel.MaxEventPage {
		limit = 200 // kernel.defaultEventPage; the public seam clamps to it
	}
	pageSize := limit
	if pageSize > 200 {
		pageSize = 200
	}
	// First page before headers: a missing or foreign session answers its
	// mapped status instead of a half-written 200.
	first, err := events.LoadEvents(r.Context(), scope, after, pageSize)
	if err != nil {
		return false, err
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	written := 0
	if _, err := w.Write([]byte(`{"events":[`)); err != nil {
		return true, err
	}
	page := first
	cursor := after
	for {
		for _, ev := range page {
			if written > 0 {
				if _, err := w.Write([]byte{','}); err != nil {
					return true, err
				}
			}
			if err := writeEventJSON(w, ev); err != nil {
				return true, err
			}
			written++
			cursor = ev.Seq
			if written >= limit {
				break
			}
		}
		if written >= limit || len(page) < pageSize {
			break
		}
		next, err := events.LoadEvents(r.Context(), scope, cursor, pageSize)
		if err != nil {
			return true, err
		}
		if len(next) == 0 {
			break
		}
		page = next
		if flusher != nil {
			flusher.Flush()
		}
	}
	_, err = w.Write([]byte(`]}`))
	return true, err
}
