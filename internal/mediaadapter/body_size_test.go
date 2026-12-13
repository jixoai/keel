package mediaadapter

// Request-body size diagnostics tests (issue jixoai/keel#271).
//
// The 2026-12-13 i2v failure answered a gateway 413 with has_image_url:true and
// no number. These tests pin the number: a 1,767,653-byte PNG must be reported
// in its base64-expanded range (a missing expansion lands near 1.77MB and must
// fail), the estimate must equal the bytes the streaming writer really emits,
// and the request echo must never carry a URL or inline payload.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/layerfs"
)

// oversizedPNG returns a PNG-sniffable blob of exactly size bytes. The resolver
// sniffs only the 512-byte header, so zero padding keeps the MIME deterministic.
func oversizedPNG(size int) []byte {
	header := pngBytes()
	if size < len(header) {
		return header[:size]
	}
	blob := make([]byte, size)
	copy(blob, header)
	return blob
}

// base64LowerBound is the smallest a correct report can be for a blob input:
// the raw bytes must expand to 4*ceil(size/3) base64 characters.
func base64LowerBound(size int64) int64 {
	return ((size + 2) / 3) * 4
}

func TestMediaBodyEstimateForOversizedImageIncludesBase64Expansion(t *testing.T) {
	const size = 1767653 // the real failing source PNG
	// Hash validity is all the sizing path checks: it never opens the object, so
	// a zero store proves the measurement performs no blob IO.
	hash := layerfs.HashBytes([]byte("not-in-any-store"))
	inputs := []MediaInput{{Blob: &BlobReference{Hash: hash, Mime: "image/png", Size: size}}}

	cases := map[string]func(io.Writer) error{
		"image": func(w io.Writer) error {
			return writeTaskJobImageRequest(w, taskJobImageRequest{
				Model: "muse-image-ext", Prompt: "a red lantern on a windowsill", Size: "1024x1024", N: 1,
			}, inputs, nil)
		},
		"video": func(w io.Writer) error {
			return writeTaskJobVideoRequest(w, taskJobVideoRequest{
				Model: "kling-v2-6", Prompt: "the camera slowly pushes in", Duration: 5, AspectRatio: "16:9",
			}, inputs, nil)
		},
	}
	for name, write := range cases {
		t.Run(name, func(t *testing.T) {
			facts, err := measureMediaBody(write)
			if err != nil {
				t.Fatal(err)
			}
			// The failure envelope reports this exact number. A lower bound of
			// 4*ceil(size/3) rejects an implementation that forgot the base64
			// expansion (it would land near 1.77MB).
			if lower := base64LowerBound(size); facts.bodyBytes < lower {
				t.Fatalf("body bytes = %d, want at least the base64 lower bound %d", facts.bodyBytes, lower)
			}
			// The observed real body was ~2.4MB (2.36MB of base64 plus the JSON
			// envelope). A generous band still catches both a missing expansion
			// (~1.77MB) and a wildly inflated count.
			const low, high = 2_300_000, 2_600_000
			if facts.bodyBytes < low || facts.bodyBytes > high {
				t.Fatalf("body bytes = %d, want within [%d, %d] for a %d-byte PNG", facts.bodyBytes, low, high, size)
			}
			t.Logf("%s body_bytes_estimate for a %d-byte PNG = %d", name, size, facts.bodyBytes)
			if len(facts.inputs) != 1 {
				t.Fatalf("input facts = %+v, want one", facts.inputs)
			}
			fact := facts.inputs[0]
			if fact.Source != mediaInputSourceBlob || fact.Mime != "image/png" || fact.Bytes != size {
				t.Fatalf("input fact = %+v, want {blob image/png %d}", fact, size)
			}
		})
	}
}

// TestMediaBodyEstimateMatchesTheStreamingWriter is the anti-drift guard: the
// measurement and the real body must come from the same writer, so the byte
// count equals the serialized body it claims to describe.
func TestMediaBodyEstimateMatchesTheStreamingWriter(t *testing.T) {
	store := openTestLayerFS(t)
	raw := pngBytes()
	hash, _, err := store.PutBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	inputs := []MediaInput{
		{Blob: &BlobReference{Hash: hash, Mime: "image/png", Size: int64(len(raw))}},
		{URL: "https://media.example.test/in/a.png?sig=abc"},
		{URL: "data:image/png;base64," + "aGVsbG8gd29ybGQ="},
	}
	payload := taskJobVideoRequest{Model: "kling-v2-6", Prompt: "quoted \"prompt\"\nwith\tescapes", Duration: 5, AspectRatio: "16:9"}

	facts, err := measureMediaBody(func(w io.Writer) error {
		return writeTaskJobVideoRequest(w, payload, inputs, store)
	})
	if err != nil {
		t.Fatal(err)
	}
	var streamed bytes.Buffer
	if err := writeTaskJobVideoRequest(&streamed, payload, inputs, store); err != nil {
		t.Fatal(err)
	}
	if facts.bodyBytes != int64(streamed.Len()) {
		t.Fatalf("estimate = %d, streamed body = %d", facts.bodyBytes, streamed.Len())
	}
	if !json.Valid(streamed.Bytes()) {
		t.Fatalf("streamed body is not JSON: %q", streamed.String())
	}
	if len(facts.inputs) != 3 {
		t.Fatalf("input facts = %+v, want three", facts.inputs)
	}
	if got := facts.inputs[0]; got.Source != "blob" || got.Bytes != int64(len(raw)) {
		t.Fatalf("blob fact = %+v", got)
	}
	// A URL fact is content-free: no host, path or query reaches the envelope.
	if got := facts.inputs[1]; got.Source != "url" || got.Mime != "" || got.Bytes != 0 {
		t.Fatalf("url fact = %+v, want a bare {source:url}", got)
	}
	if got := facts.inputs[2]; got.Source != "data" || got.Mime != "image/png" || got.Bytes != int64(len("aGVsbG8gd29ybGQ=")) {
		t.Fatalf("data fact = %+v", got)
	}
}

// TestTaskJobVideoSubmit413ReportsBodyEstimate reproduces the 2026-12-13 i2v
// failure shape: a gateway 413 on submit must now answer with the body size and
// the input facts, not only has_image_url.
func TestTaskJobVideoSubmit413ReportsBodyEstimate(t *testing.T) {
	fixture := newTaskJobServer(t)
	fixture.submit = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		_, _ = io.WriteString(w, "<html><head><title>413 Request Entity Too Large</title></head></html>")
	}
	store := openTestLayerFS(t)
	const size = 1767653
	hash, realSize, err := store.PutBytes(oversizedPNG(size))
	if err != nil {
		t.Fatal(err)
	}
	if realSize != size {
		t.Fatalf("stored size = %d, want %d", realSize, size)
	}
	provider := newTaskVideoProvider(t, fixture.server.URL, store)
	adapter := &VideoAdapter{
		Provider:   provider,
		Store:      &recordingStore{},
		Fetcher:    newTestFetcher(0),
		References: &ReferenceResolver{Store: store},
	}
	tool := NewVideoTool(adapter)
	result, err := tool.Execute(
		WithArtifactSession(context.Background(), "session-413-video"),
		"call-413-video",
		json.RawMessage(fmt.Sprintf(`{"prompt":"animate this still","duration":5,"aspect_ratio":"16:9","image_url":"sha256:%s"}`, hash)),
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatalf("a 413 must be an error result: %+v", result)
	}
	var failure ToolFailure
	if err := json.Unmarshal([]byte(contentText(t, result.Content)), &failure); err != nil {
		t.Fatal(err)
	}
	if failure.ErrorType != string(KindUpstream) || failure.Retryable {
		t.Fatalf("failure = %+v, want a non-retryable upstream error", failure)
	}
	// The real 2026-12-13 envelope carried the gateway's own HTML 413 text; the
	// diagnostic fields must be added to that envelope, not replace its reason.
	if !strings.Contains(failure.Error, "413 Request Entity Too Large") {
		t.Fatalf("failure.error = %q, want the gateway's 413 reason preserved", failure.Error)
	}
	echo, ok := failure.Request.(map[string]any)
	if !ok {
		t.Fatalf("request echo = %#v", failure.Request)
	}
	estimate, _ := echo["body_bytes_estimate"].(float64)
	if int64(estimate) < base64LowerBound(size) {
		t.Fatalf("body_bytes_estimate = %v, want at least %d", estimate, base64LowerBound(size))
	}
	inputs, _ := echo["image_inputs"].([]any)
	if len(inputs) != 1 {
		t.Fatalf("image_inputs = %#v, want one", echo["image_inputs"])
	}
	fact, _ := inputs[0].(map[string]any)
	if fact["source"] != "blob" || fact["mime"] != "image/png" || int64(fact["bytes"].(float64)) != size {
		t.Fatalf("image_inputs[0] = %#v", fact)
	}
}

// TestTaskJobImageSubmit413ReportsBodyEstimate covers the image task provider
// with the same 413 shape.
func TestTaskJobImageSubmit413ReportsBodyEstimate(t *testing.T) {
	fixture := newTaskJobServer(t)
	fixture.submit = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		_, _ = io.WriteString(w, "<html>413 Request Entity Too Large</html>")
	}
	store := openTestLayerFS(t)
	raw := oversizedPNG(48 << 10)
	hash, size, err := store.PutBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	provider := newTaskImageProvider(t, fixture.server.URL, store)
	adapter := &ImageAdapter{
		Provider:   provider,
		Store:      &recordingStore{},
		Fetcher:    newTestFetcher(0),
		References: &ReferenceResolver{Store: store},
	}
	tool := NewImageTool(adapter)
	result, err := tool.Execute(
		WithArtifactSession(context.Background(), "session-413-image"),
		"call-413-image",
		json.RawMessage(fmt.Sprintf(`{"prompt":"keep the cup","image_url":"sha256:%s"}`, hash)),
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	var failure ToolFailure
	if err := json.Unmarshal([]byte(contentText(t, result.Content)), &failure); err != nil {
		t.Fatal(err)
	}
	echo, ok := failure.Request.(map[string]any)
	if !ok {
		t.Fatalf("request echo = %#v", failure.Request)
	}
	estimate, _ := echo["body_bytes_estimate"].(float64)
	if int64(estimate) < base64LowerBound(size) {
		t.Fatalf("body_bytes_estimate = %v, want at least %d", estimate, base64LowerBound(size))
	}
	if echo["has_image_url"] != true {
		t.Fatalf("has_image_url = %#v, want the pre-existing field preserved", echo["has_image_url"])
	}
}

// TestMediaRequestEchoDoesNotLeakURLs pins the safety boundary: a URL input is
// reported as a bare source and neither the URL nor its host appears anywhere
// in the failure envelope.
func TestMediaRequestEchoDoesNotLeakURLs(t *testing.T) {
	const (
		host = "private-cdn.example.invalid"
		url  = "https://" + host + "/tenant/secret-image.png?token=super-secret"
	)
	fixture := newTaskJobServer(t)
	fixture.submit = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		_, _ = io.WriteString(w, `<html>413 Request Entity Too Large</html>`)
	}
	provider := newTaskImageProvider(t, fixture.server.URL, nil)
	adapter := &ImageAdapter{
		Provider:   provider,
		Store:      &recordingStore{},
		Fetcher:    newTestFetcher(0),
		References: &ReferenceResolver{},
	}
	tool := NewImageTool(adapter)
	args, _ := json.Marshal(map[string]any{"prompt": "use this image", "image_url": url})
	result, err := tool.Execute(WithArtifactSession(context.Background(), "session-url-leak"), "call-url-leak", args, nil)
	if err != nil {
		t.Fatal(err)
	}
	text := contentText(t, result.Content)
	for _, secret := range []string{url, host, "super-secret", "/tenant/secret-image.png"} {
		if strings.Contains(text, secret) {
			t.Fatalf("failure envelope leaked %q: %s", secret, text)
		}
	}
	var failure ToolFailure
	if err := json.Unmarshal([]byte(text), &failure); err != nil {
		t.Fatal(err)
	}
	echo, ok := failure.Request.(map[string]any)
	if !ok {
		t.Fatalf("request echo = %#v", failure.Request)
	}
	inputs, _ := echo["image_inputs"].([]any)
	if len(inputs) != 1 {
		t.Fatalf("image_inputs = %#v, want one", echo["image_inputs"])
	}
	fact, _ := inputs[0].(map[string]any)
	if fact["source"] != "url" || len(fact) != 1 {
		t.Fatalf("url fact = %#v, want exactly {source:url}", fact)
	}
	if estimate, _ := echo["body_bytes_estimate"].(float64); estimate <= 0 {
		t.Fatalf("body_bytes_estimate = %v, want the URL input's serialized size", echo["body_bytes_estimate"])
	}
}

// TestMediaRequestEchoReportsDataURLWithoutPayload covers a data: input: the
// fact reports the declared MIME and payload length, never the payload.
func TestMediaRequestEchoReportsDataURLWithoutPayload(t *testing.T) {
	payload := "aGVsbG8td29ybGQtcGF5bG9hZA=="
	imageURL := "data:image/png;base64," + payload
	fixture := newTaskJobServer(t)
	fixture.submit = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		_, _ = io.WriteString(w, "<html>413 Request Entity Too Large</html>")
	}
	provider := newTaskVideoProvider(t, fixture.server.URL, nil)
	adapter := &VideoAdapter{
		Provider:   provider,
		Store:      &recordingStore{},
		Fetcher:    newTestFetcher(0),
		References: &ReferenceResolver{},
	}
	tool := NewVideoTool(adapter)
	args, _ := json.Marshal(map[string]any{"prompt": "animate", "image_url": imageURL})
	result, err := tool.Execute(WithArtifactSession(context.Background(), "session-data"), "call-data", args, nil)
	if err != nil {
		t.Fatal(err)
	}
	text := contentText(t, result.Content)
	if strings.Contains(text, payload[:16]) {
		t.Fatalf("failure envelope leaked the data URL payload: %s", text)
	}
	var failure ToolFailure
	if err := json.Unmarshal([]byte(text), &failure); err != nil {
		t.Fatal(err)
	}
	echo := failure.Request.(map[string]any)
	inputs := echo["image_inputs"].([]any)
	fact := inputs[0].(map[string]any)
	if fact["source"] != "data" || fact["mime"] != "image/png" || int64(fact["bytes"].(float64)) != int64(len(payload)) {
		t.Fatalf("data fact = %#v", fact)
	}
	if estimate, _ := echo["body_bytes_estimate"].(float64); int64(estimate) < int64(len(imageURL)) {
		t.Fatalf("body_bytes_estimate = %v, want at least the data URL length", echo["body_bytes_estimate"])
	}
}

// TestSyncImage413ReportsBodyEstimate covers the synchronous image wire with the
// same diagnostic fields (its body writer shares the measurement path).
func TestSyncImage413ReportsBodyEstimate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		_, _ = io.WriteString(w, "<html>413 Request Entity Too Large</html>")
	}))
	defer server.Close()
	store := openTestLayerFS(t)
	raw := oversizedPNG(24 << 10)
	hash, size, err := store.PutBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	provider, err := NewHTTPImageProvider(HTTPImageConfig{BaseURL: server.URL, Model: "img-1", Store: store})
	if err != nil {
		t.Fatal(err)
	}
	adapter := &ImageAdapter{
		Provider:   provider,
		Store:      &recordingStore{},
		Fetcher:    newTestFetcher(0),
		References: &ReferenceResolver{Store: store},
	}
	tool := NewImageTool(adapter)
	result, err := tool.Execute(
		WithArtifactSession(context.Background(), "session-sync-413"),
		"call-sync-413",
		json.RawMessage(fmt.Sprintf(`{"prompt":"edit","image_url":"sha256:%s"}`, hash)),
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	var failure ToolFailure
	if err := json.Unmarshal([]byte(contentText(t, result.Content)), &failure); err != nil {
		t.Fatal(err)
	}
	echo := failure.Request.(map[string]any)
	estimate, _ := echo["body_bytes_estimate"].(float64)
	if int64(estimate) < base64LowerBound(size) {
		t.Fatalf("body_bytes_estimate = %v, want at least %d", estimate, base64LowerBound(size))
	}
}

// TestMediaToolSuccessRecordsBodyBytes pins the success-path detail: a run that
// stayed under the gateway limit still reports what it sent, so a regression
// can be compared across model/prompt changes.
func TestMediaToolSuccessRecordsBodyBytes(t *testing.T) {
	fixture := newTaskJobServer(t)
	store := openTestLayerFS(t)
	raw := oversizedPNG(32 << 10)
	hash, _, err := store.PutBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	provider := newTaskImageProvider(t, fixture.server.URL, store)
	adapter := &ImageAdapter{
		Provider:   provider,
		Store:      &recordingStore{},
		Fetcher:    newTestFetcher(0),
		References: &ReferenceResolver{Store: store},
	}
	tool := NewImageTool(adapter)
	result, err := tool.Execute(
		WithArtifactSession(context.Background(), "session-success"),
		"call-success",
		json.RawMessage(fmt.Sprintf(`{"prompt":"keep the cup","image_url":"sha256:%s"}`, hash)),
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError != nil && *result.IsError {
		t.Fatalf("success path returned an error: %s", contentText(t, result.Content))
	}
	details, ok := result.Details.(map[string]any)
	if !ok {
		t.Fatalf("details = %#v", result.Details)
	}
	bodyBytes, _ := details["bodyBytes"].(int64)
	if bodyBytes < base64LowerBound(int64(len(raw))) {
		t.Fatalf("details.bodyBytes = %#v, want at least %d", details["bodyBytes"], base64LowerBound(int64(len(raw))))
	}
}

// TestMediaBodySizeIsMeasuredWithoutReadingTheBlob proves the sizing pass never
// opens the layerfs object: an empty store still measures a valid blob, and the
// measurement's allocation stays bounded for a large payload.
func TestMediaBodySizeIsMeasuredWithoutReadingTheBlob(t *testing.T) {
	hash := layerfs.HashBytes([]byte("absent"))
	input := MediaInput{Blob: &BlobReference{Hash: hash, Mime: "image/png", Size: 4 << 20}}
	facts, err := measureMediaBody(func(w io.Writer) error {
		return writeTaskJobImageRequest(w, taskJobImageRequest{Prompt: "x"}, []MediaInput{input}, nil)
	})
	if err != nil {
		t.Fatalf("measurement must not need the object: %v", err)
	}
	if facts.bodyBytes < base64LowerBound(4<<20) {
		t.Fatalf("body bytes = %d", facts.bodyBytes)
	}
	// The streaming writer must still fail closed for the same input: the
	// measurement is a reporting path, not a replacement for the real write.
	var buffer bytes.Buffer
	if err := writeTaskJobImageRequest(&buffer, taskJobImageRequest{Prompt: "x"}, []MediaInput{input}, nil); err == nil {
		t.Fatal("streaming a blob without a store must fail closed")
	}
}

// TestMediaBodyMeasurementAllocationStaysBounded guards the memory red line for
// the new pre-emit pass: sizing a 4MiB blob must not read or copy it.
func TestMediaBodyMeasurementAllocationStaysBounded(t *testing.T) {
	const size = 4 << 20
	store := openTestLayerFS(t)
	hash, _, err := store.PutBytes(bytes.Repeat([]byte{0x5a}, size))
	if err != nil {
		t.Fatal(err)
	}
	input := MediaInput{Blob: &BlobReference{Hash: hash, Mime: "image/png", Size: size}}
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, err := measureMediaBody(func(w io.Writer) error {
		return writeTaskJobImageRequest(w, taskJobImageRequest{Prompt: "reference"}, []MediaInput{input}, store)
	}); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 1<<20 {
		t.Fatalf("measuring a %d-byte blob allocated %d bytes (it must not read the blob)", size, allocated)
	}
}

// TestMediaRequestBodyWritersDoNotReadWholeBodies is the source-level guard
// requested with the fix: the request-body path must never grow an io.ReadAll
// or a whole-blob base64 string. It also fails if any io.ReadAll in this
// package loses its io.LimitReader bound: wire.go, video_job.go and the speech
// wires legitimately read bounded responses, but an unbounded read anywhere is
// a memory regression.
func TestMediaRequestBodyWritersDoNotReadWholeBodies(t *testing.T) {
	forbidden := []string{"io.ReadAll(", "EncodeToString("}
	for _, name := range []string{"references.go", "stream_json.go", "body_size.go"} {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, token := range forbidden {
			if bytes.Contains(raw, []byte(token)) {
				t.Fatalf("%s contains %q; the request-body path must stream, not buffer", name, token)
			}
		}
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for offset := 0; ; {
			index := bytes.Index(raw[offset:], []byte("io.ReadAll("))
			if index < 0 {
				break
			}
			rest := raw[offset+index+len("io.ReadAll("):]
			if !bytes.HasPrefix(rest, []byte("io.LimitReader(")) {
				t.Fatalf("%s has an unbounded io.ReadAll; every response read must use io.LimitReader", name)
			}
			offset += index + len("io.ReadAll(")
		}
	}
}
