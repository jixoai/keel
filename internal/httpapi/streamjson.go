package httpapi

// Streaming JSON response writer (issue #680).
//
// writeJSON and the session-event list used to materialise the complete
// response body with json.Marshal before writing a single byte. A decade-long
// session's event list is unbounded in size, so the HTTP path grew with the
// log exactly like the runner did. These helpers encode JSON incrementally:
//
//   - writeJSON writes a top-level object field by field (each value is
//     marshalled on its own and released), so peak memory is the largest single
//     field rather than the whole document;
//   - writeEventListJSON streams the events page by page (keyset cursor inside
//     the requested page budget), marshalling each event individually and
//     never holding a []store.Event for the whole response.
//
// Byte formatting matches encoding/json's compact output (sorted object keys,
// same escaping), which existing tests compare verbatim.

import (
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

// writeStreamValue recursively encodes one value. Values that implement
// json.Marshaler (or are not a plain map/slice) are delegated to json.Marshal
// as a bounded unit; maps with string keys and slices stream element by
// element.
func writeStreamValue(w io.Writer, v reflect.Value) error {
	if !v.IsValid() {
		_, err := w.Write([]byte("null"))
		return err
	}
	// A nil pointer/interface/slice/map encodes as null.
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() {
			_, err := w.Write([]byte("null"))
			return err
		}
	}
	if v.CanInterface() {
		if _, ok := v.Interface().(json.Marshaler); ok {
			return writeJSONField(w, v.Interface())
		}
	}
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		return writeStreamValue(w, v.Elem())
	case reflect.Map:
		if v.IsNil() {
			_, err := w.Write([]byte("null"))
			return err
		}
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
		if v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.Uint8 {
			// []byte encodes as a base64 string under encoding/json.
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
		return writeJSONField(w, v.Interface())
	}
}

// writeEventJSON writes one event in the same shape store.Event marshals to
// (field order seq, kind, payload). json.Marshal on the value handles raw
// payload validation/escaping exactly like the historical whole-document
// marshal, while keeping the buffer to one event.
func writeEventJSON(w io.Writer, ev kernel.Event) error {
	return writeJSONField(w, store.Event{Seq: ev.Seq, Kind: string(ev.Kind), Payload: ev.Payload})
}

// writeEventsPageJSON streams one events page as an array, releasing each
// marshalled event as it is written.
func writeEventsPageJSON(w io.Writer, events []kernel.Event) error {
	for _, ev := range events {
		if err := writeEventJSON(w, ev); err != nil {
			return err
		}
	}
	return nil
}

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
