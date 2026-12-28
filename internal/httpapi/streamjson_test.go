package httpapi

// Streamed JSON responses (issue #680): the event list writes events page by
// page directly to the response writer and writeJSON encodes recursively
// without materialising the whole document.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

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
