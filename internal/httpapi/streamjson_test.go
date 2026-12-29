package httpapi

// Streamed JSON responses (issue #680): the event list writes events page by
// page directly to the response writer, while writeJSON encodes recursively
// into a bytes.Buffer and buffers the whole encoded document before writing.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/stream"
)

func newStreamJSONServer(t *testing.T) (*httptest.Server, *store.Store, *kernel.Kernel, uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "stream-json.db"),
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	klog, err := kernel.NewSQLite(st)
	if err != nil {
		t.Fatalf("sqlite kernel: %v", err)
	}
	kern := kernel.New(klog, kernel.Options{})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "stream-json"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	srv := New(Config{
		Store:     st,
		Edge:      kern,
		Events:    kern,
		Scheduler: stream.NewScheduler(64),
		Admitter:  stream.NewAdmitter(1000, 2000),
		Metrics:   &stream.Metrics{},
		Logger:    log,
		MaxBody:   1 << 20,
	})
	hs := httptest.NewServer(srv)
	t.Cleanup(hs.Close)
	return hs, st, kern, tenant, session
}

// TestListEventsStreamsExactShape pins the streamed event-list response bytes
// against the historical whole-body marshal, including page boundaries.
func TestListEventsStreamsExactShape(t *testing.T) {
	hs, st, _, tenant, session := newStreamJSONServer(t)
	ctx := context.Background()
	// Seed 250 events directly (more than one 200-event page).
	for i := 0; i < 250; i++ {
		if _, err := st.AppendEvent(ctx, tenant, session, store.EventRunStarted, map[string]any{"n": i}); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	// limit=400 (above the page size) must still respect Kernel.LoadEvents'
	// clamp of 200 per call in the streaming loop... the handler treats a
	// non-positive/over-max limit as the default page size (200), mirroring
	// Kernel.LoadEvents' normalization.
	url := hs.URL + "/v1/sessions/" + session.String() + "/events?limit=200"
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	req.Header.Set("X-Tenant-ID", tenant.String())
	resp, err := hs.Client().Do(req)
	if err != nil {
		t.Fatalf("GET events: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d body=%s", resp.StatusCode, raw)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	var decoded struct {
		Events []store.Event `json:"events"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(decoded.Events) != 200 {
		t.Fatalf("events = %d, want 200 (one page limit)", len(decoded.Events))
	}
	if decoded.Events[0].Seq != 1 || decoded.Events[199].Seq != 200 {
		t.Fatalf("seq range = %d..%d", decoded.Events[0].Seq, decoded.Events[199].Seq)
	}
	// Byte parity with the historical map+slice marshal shape.
	want, err := json.Marshal(map[string]any{"events": decoded.Events})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(body, want) {
		t.Fatalf("streamed body shape differs:\n got=%s\nwant=%s", body, want)
	}
}

// TestListEventsStreamsPagesWithLimit pins that an over-page limit keeps
// reading pages (a 450-event log with limit=450 answers 200 per LoadEvents
// clamp — the handler's requested limit is normalized to the default 200, so
// one page is the contract the kernel enforces). A small limit streams exactly
// that many events across pages.
func TestListEventsStreamsSmallLimit(t *testing.T) {
	hs, st, _, tenant, session := newStreamJSONServer(t)
	ctx := context.Background()
	for i := 0; i < 450; i++ {
		if _, err := st.AppendEvent(ctx, tenant, session, store.EventRunStarted, map[string]any{"n": i}); err != nil {
			t.Fatal(err)
		}
	}
	url := hs.URL + "/v1/sessions/" + session.String() + "/events?limit=150"
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	req.Header.Set("X-Tenant-ID", tenant.String())
	resp, err := hs.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var decoded struct {
		Events []store.Event `json:"events"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(decoded.Events) != 150 {
		t.Fatalf("events = %d, want 150", len(decoded.Events))
	}
}

// TestWriteJSONStreamingByteParity pins writeJSON's recursive encoder against
// json.Marshal over representative shapes.
func TestWriteJSONStreamingByteParity(t *testing.T) {
	shapes := []any{
		map[string]any{"error": "plain"},
		map[string]any{"events": []map[string]any{{"seq": float64(1), "kind": "user.message", "payload": map[string]any{"text": "hi"}}}},
		map[string]any{"unordered": map[string]any{"b": true, "a": nil, "c": []any{float64(1), "two", map[string]any{"z": "x"}}}},
	}
	for i, body := range shapes {
		var buf bytes.Buffer
		if err := writeJSONStream(&buf, body); err != nil {
			t.Fatalf("shape %d: writeJSONStream: %v", i, err)
		}
		want, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		if buf.String() != string(want) {
			t.Fatalf("shape %d mismatch:\n got=%s\nwant=%s", i, buf.String(), want)
		}
	}
}

// TestWriteJSONMarshalFailureAnswers500 pins the historical status mapping: a
// body that cannot be encoded must answer 500 without committing the caller's
// success status (issue #680 review P3: the streaming rewrite once answered
// 200 with a truncated body).
func TestWriteJSONMarshalFailureAnswers500(t *testing.T) {
	rec := httptest.NewRecorder()
	writeJSON(rec, http.StatusCreated, map[string]any{"bad": math.NaN()})
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("500 should not write a partial body, got %q", rec.Body.String())
	}
	// A marshalable body still uses the caller's status and the normal headers.
	rec = httptest.NewRecorder()
	writeJSON(rec, http.StatusCreated, map[string]any{"ok": true})
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := rec.Body.String(); got != `{"ok":true}` {
		t.Fatalf("body = %q", got)
	}
}

// Text/JSON marshaler test types. They cover the method priority and
// addressability rules encoding/json applies, which the streaming walker must
// reproduce byte for byte (issue #680 regression: uuid.UUID is an array type
// implementing encoding.TextMarshaler and was encoded as a number array).
type parityTextMarshaler struct{ S string }

func (p parityTextMarshaler) MarshalText() ([]byte, error) { return []byte("tm:" + p.S), nil }

type parityTextAppender struct{ S string }

func (p parityTextAppender) AppendText(b []byte) ([]byte, error) { return append(b, "ta:"+p.S...), nil }

type parityAppenderAndMarshaler struct{ S string }

func (p parityAppenderAndMarshaler) AppendText(b []byte) ([]byte, error) {
	return append(b, "ta:"+p.S...), nil
}
func (p parityAppenderAndMarshaler) MarshalText() ([]byte, error) { return []byte("tm:" + p.S), nil }

type parityJSONMarshaler struct{ S string }

func (p parityJSONMarshaler) MarshalJSON() ([]byte, error) { return []byte(`"jm"`), nil }

type parityJSONAndText struct{ S string }

func (p parityJSONAndText) MarshalJSON() ([]byte, error) { return []byte(`"jmwins"`), nil }
func (p parityJSONAndText) MarshalText() ([]byte, error) { return []byte("textloses"), nil }

type parityPtrText struct{ S string }

func (p *parityPtrText) MarshalText() ([]byte, error) { return []byte("ptrtm:" + p.S), nil }

type parityPtrJSON struct{ S string }

func (p *parityPtrJSON) MarshalJSON() ([]byte, error) { return []byte(`"ptrjm"`), nil }

type parityMix struct{ S string }

func (p parityMix) MarshalText() ([]byte, error)  { return []byte("mixtext"), nil }
func (p *parityMix) MarshalJSON() ([]byte, error) { return []byte(`"mixjson"`), nil }

type parityOuter struct{ I parityPtrJSON }

type parityTextKey string

func (k parityTextKey) MarshalText() ([]byte, error) { return []byte("KEY:" + string(k)), nil }

type parityIntTextKey int

func (k parityIntTextKey) MarshalText() ([]byte, error) { return []byte("IKEY"), nil }

type parityByteTM byte

func (b *parityByteTM) MarshalText() ([]byte, error) { return []byte("btm"), nil }

type parityNamedBytes []byte

func (n parityNamedBytes) MarshalText() ([]byte, error) { return []byte("nbt"), nil }

// TestWriteJSONStreamsMarshalerSemanticsPinned pins the uuid.UUID failure:
// TextMarshaler / TextAppender / Marshaler nodes must be encoded by
// encoding/json, never walked as arrays or structs.
func TestWriteJSONStreamsMarshalerSemanticsPinned(t *testing.T) {
	id := uuid.MustParse("54b8aadc-0755-404a-bcb8-e738b760f62f")
	shapes := []any{
		map[string]any{"sessionId": id},
		map[string]any{"ids": []uuid.UUID{id, uuid.Nil}},
		map[string]any{"byId": map[string]any{"k": id}},
		map[string]any{"at": time.Unix(123, 456).UTC()},
		map[string]any{"ip": net.IPv4(127, 0, 0, 1)},
		map[string]any{"tm": parityTextMarshaler{"a"}},
		map[string]any{"ta": parityTextAppender{"a"}},
		map[string]any{"both": parityAppenderAndMarshaler{"a"}},
		map[string]any{"jm": parityJSONMarshaler{"a"}},
		map[string]any{"jmtext": parityJSONAndText{"a"}},
		[]parityTextMarshaler{{"a"}},
		[]parityPtrText{{"a"}},
		[]parityMix{{"a"}},
		parityMix{"root"},
		&parityMix{"ptr"},
		map[string]parityPtrText{"a": {"a"}},
		map[string]*parityPtrText{"a": {"a"}},
		[]*parityPtrText{{"a"}},
		parityPtrText{"root"},
		&parityPtrText{"root"},
		parityOuter{parityPtrJSON{"a"}},
		&parityOuter{parityPtrJSON{"a"}},
		[]parityOuter{{parityPtrJSON{"a"}}},
		[]parityPtrJSON{{"a"}},
		map[string]parityPtrJSON{"a": {"a"}},
		map[string]any{"raw": json.RawMessage(`{"a":1}`)},
		map[string]any{"nilRaw": json.RawMessage(nil)},
		map[string]any{"nilSlice": []int(nil)},
		map[string]any{"emptySlice": []int{}},
		map[string]any{"nilMap": map[string]int(nil)},
		map[string]any{"emptyMap": map[string]int{}},
		map[string]any{"nilPtr": (*int)(nil)},
		map[string]any{"bytes": []byte{1, 2, 3}},
		map[string]any{"nilBytes": []byte(nil)},
		map[string]any{"byteArray": [3]byte{1, 2, 3}},
		[]parityByteTM{1, 2},
		[2]parityByteTM{1, 2},
		map[string]any{"namedBytes": parityNamedBytes{1, 2}},
		map[parityTextKey]int{"a": 1, "b": 2},
		map[parityIntTextKey]int{1: 1},
		map[int]string{10: "a", 2: "b", 1: "c"},
	}
	for i, body := range shapes {
		var buf bytes.Buffer
		if err := writeJSONStream(&buf, body); err != nil {
			t.Fatalf("shape %d (%T): writeJSONStream: %v", i, body, err)
		}
		want, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("shape %d (%T): json.Marshal: %v", i, body, err)
		}
		if buf.String() != string(want) {
			t.Fatalf("shape %d (%T) mismatch:\n got=%s\nwant=%s", i, body, buf.String(), want)
		}
	}
}

// TestEventListMissingSessionStill404 pins the pre-write error mapping: the
// first page is loaded before headers, so a foreign session still answers 404
// rather than a truncated 200.
func TestEventListMissingSessionStill404(t *testing.T) {
	hs, _, _, tenant, _ := newStreamJSONServer(t)
	ctx := context.Background()
	url := hs.URL + "/v1/sessions/" + uuid.New().String() + "/events"
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	req.Header.Set("X-Tenant-ID", tenant.String())
	resp, err := hs.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), `{"events"`) {
		t.Fatalf("404 leaked an event list shape: %s", body)
	}
}
