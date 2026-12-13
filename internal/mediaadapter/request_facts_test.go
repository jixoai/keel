package mediaadapter

// Regression tests for jixoai/keel#271: a media failure envelope used to say
// only has_image_url, so a 413 could not be diagnosed ("how large was the
// body?"). These tests pin the resolved input sizes, the pre-send body size,
// the URL/data redaction rules, and the success details mirror.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

type mediaFailureEnvelope struct {
	Success   bool   `json:"success"`
	Error     string `json:"error"`
	ErrorType string `json:"error_type"`
	Request   struct {
		Prompt      string `json:"prompt"`
		ImageInputs []struct {
			Source string `json:"source"`
			Mime   string `json:"mime"`
			Bytes  int64  `json:"bytes"`
		} `json:"image_inputs"`
		BodyBytesEstimate int64 `json:"body_bytes_estimate"`
	} `json:"request"`
}

func require413Submit(fixture *taskJobServer) {
	fixture.setSubmit(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		_, _ = io.WriteString(w, "<html><head><title>413 Request Entity Too Large</title></head></html>")
	})
}

func decodeMediaFailure(t *testing.T, content string) mediaFailureEnvelope {
	t.Helper()
	var failure mediaFailureEnvelope
	if err := json.Unmarshal([]byte(content), &failure); err != nil {
		t.Fatalf("failure envelope is not JSON: %v\n%s", err, content)
	}
	if failure.ErrorType != string(KindUpstream) {
		t.Fatalf("error_type = %q, want upstream_error\n%s", failure.ErrorType, content)
	}
	return failure
}

func TestMediaFailureEnvelopeReportsBlobBytesAndBodyEstimate(t *testing.T) {
	fixture := newTaskJobServer(t)
	require413Submit(fixture)
	store := openTestLayerFS(t)
	const size = 1_767_653 // the real i2v still from the issue
	blob := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0x5a}, size-8)...)
	hash, _, err := store.PutBytes(blob)
	if err != nil {
		t.Fatal(err)
	}
	provider := newTaskImageProvider(t, fixture.server.URL, store)
	tool := NewImageTool(&ImageAdapter{
		Provider:   provider,
		Store:      &LayerFSStore{Store: store},
		Fetcher:    newTestFetcher(DefaultAssetBytes),
		References: &ReferenceResolver{Store: store},
	})
	ctx := WithArtifactSession(context.Background(), "session-271-blob")
	args := json.RawMessage(`{"prompt":"animate this still","image_url":"` + hash.Prefixed() + `"}`)

	result, err := tool.Execute(ctx, "call-271-blob-413", args, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatalf("413 was not reported as a tool failure: %+v", result)
	}
	failure := decodeMediaFailure(t, contentText(t, result.Content))
	if len(failure.Request.ImageInputs) != 1 {
		t.Fatalf("image_inputs = %+v, want one blob", failure.Request.ImageInputs)
	}
	input := failure.Request.ImageInputs[0]
	if input.Source != "blob" || input.Mime != "image/png" || input.Bytes != size {
		t.Fatalf("image_inputs[0] = %+v, want {blob image/png %d}", input, size)
	}
	estimate := failure.Request.BodyBytesEstimate
	// 1,767,653 raw bytes expand to ~2.36MB of base64 plus JSON framing. An
	// implementation that forgets the expansion lands near 1.77MB and must fail.
	if estimate < 2_300_000 || estimate > 2_600_000 {
		t.Fatalf("body_bytes_estimate = %d, want 2.3MB..2.6MB for the %d-byte blob (base64 expansion missing?)",
			estimate, size)
	}

	// The same request succeeds when the provider accepts it; details must
	// carry the identical number, and the wire body must be exactly that big.
	fixture.setSubmit(nil)
	ok, err := tool.Execute(ctx, "call-271-blob-ok", args, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ok.IsError != nil && *ok.IsError {
		t.Fatalf("success path failed: %+v", ok)
	}
	details, err := json.Marshal(ok.Details)
	if err != nil {
		t.Fatal(err)
	}
	var detailMap map[string]any
	if err := json.Unmarshal(details, &detailMap); err != nil {
		t.Fatal(err)
	}
	bodyBytes, okDetail := detailMap["bodyBytes"].(float64)
	if !okDetail {
		t.Fatalf("details.bodyBytes missing: %s", details)
	}
	if int64(bodyBytes) != estimate {
		t.Fatalf("details.bodyBytes = %v, want the failure envelope's %d", bodyBytes, estimate)
	}
	sizes := fixture.submitBodyBytes()
	if len(sizes) != 2 || sizes[0] != estimate || sizes[1] != estimate {
		t.Fatalf("serialized submit bodies = %v, want two %d-byte bodies", sizes, estimate)
	}
}

func TestMediaFailureEnvelopeReportsDataURLWithoutPayload(t *testing.T) {
	fixture := newTaskJobServer(t)
	require413Submit(fixture)
	raw := []byte("\x89PNG\r\n\x1a\nreference-image-bytes")
	payload := base64.StdEncoding.EncodeToString(raw)
	reference := "data:image/png;base64," + payload
	store := openTestLayerFS(t)
	provider := newTaskImageProvider(t, fixture.server.URL, store)
	tool := NewImageTool(&ImageAdapter{
		Provider:   provider,
		Store:      &LayerFSStore{Store: store},
		Fetcher:    newTestFetcher(DefaultAssetBytes),
		References: &ReferenceResolver{Store: store},
	})
	ctx := WithArtifactSession(context.Background(), "session-271-data")
	args := json.RawMessage(`{"prompt":"x","image_url":"` + reference + `"}`)

	result, err := tool.Execute(ctx, "call-271-data-413", args, nil)
	if err != nil {
		t.Fatal(err)
	}
	content := contentText(t, result.Content)
	failure := decodeMediaFailure(t, content)
	if len(failure.Request.ImageInputs) != 1 {
		t.Fatalf("image_inputs = %+v, want one data input", failure.Request.ImageInputs)
	}
	input := failure.Request.ImageInputs[0]
	if input.Source != "data" || input.Mime != "image/png" || input.Bytes != int64(len(raw)) {
		t.Fatalf("image_inputs[0] = %+v, want {data image/png %d}", input, len(raw))
	}
	if failure.Request.BodyBytesEstimate < int64(len(raw))*4/3 {
		t.Fatalf("body_bytes_estimate = %d, want the base64-expanded size for %d bytes",
			failure.Request.BodyBytesEstimate, len(raw))
	}
	if strings.Contains(content, payload[:16]) {
		t.Fatalf("failure envelope echoed the data URL payload: %s", content)
	}
}

func TestMediaFailureEnvelopeDoesNotEchoSourceURL(t *testing.T) {
	fixture := newTaskJobServer(t)
	require413Submit(fixture)
	store := openTestLayerFS(t)
	provider := newTaskImageProvider(t, fixture.server.URL, store)
	tool := NewImageTool(&ImageAdapter{
		Provider:   provider,
		Store:      &LayerFSStore{Store: store},
		Fetcher:    newTestFetcher(DefaultAssetBytes),
		References: &ReferenceResolver{Store: store},
	})
	const reference = "https://example.com/private-token/reference.png?token=secret-token"
	ctx := WithArtifactSession(context.Background(), "session-271-url")
	args := json.RawMessage(`{"prompt":"x","image_url":"` + reference + `"}`)

	result, err := tool.Execute(ctx, "call-271-url-413", args, nil)
	if err != nil {
		t.Fatal(err)
	}
	content := contentText(t, result.Content)
	failure := decodeMediaFailure(t, content)
	if len(failure.Request.ImageInputs) != 1 {
		t.Fatalf("image_inputs = %+v, want one url input", failure.Request.ImageInputs)
	}
	input := failure.Request.ImageInputs[0]
	if input.Source != "url" || input.Mime != "" || input.Bytes != 0 {
		t.Fatalf("image_inputs[0] = %+v, want {url} with no mime/bytes", input)
	}
	for _, secret := range []string{"example.com", "private-token", "secret-token", "?"} {
		if strings.Contains(content, secret) {
			t.Fatalf("failure envelope leaked URL part %q: %s", secret, content)
		}
	}
	if failure.Request.BodyBytesEstimate <= 0 {
		t.Fatalf("body_bytes_estimate = %d, want a pre-send size", failure.Request.BodyBytesEstimate)
	}
}

// TestMediaRequestBodyWritersStayStreaming pins the streaming contract in the
// files that turn a sha256 reference into a request body.
func TestMediaRequestBodyWritersStayStreaming(t *testing.T) {
	for _, name := range []string{"references.go", "stream_json.go"} {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(raw), "\n") {
			code := strings.TrimSpace(line)
			if strings.HasPrefix(code, "//") {
				continue // the contract comment itself names the forbidden calls
			}
			for _, forbidden := range []string{"io.ReadAll(", "base64.StdEncoding.EncodeToString("} {
				if strings.Contains(code, forbidden) {
					t.Fatalf("%s uses %s; the request body must stay streamed", name, forbidden)
				}
			}
		}
	}
}
