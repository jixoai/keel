package mediaadapter

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWriteJSONStringRoundTrip(t *testing.T) {
	values := []string{
		"plain",
		`quoted "prompt"`,
		`back\slash`,
		"line\nbreak",
		"tab\tcr\r",
		string([]byte{0x01, 0x1f}),
		"中文 🚀",
		`mixed "quote" and \backslash`,
	}
	for _, value := range values {
		var buffer bytes.Buffer
		if err := writeJSONString(&buffer, value); err != nil {
			t.Fatalf("writeJSONString(%q): %v", value, err)
		}
		if !json.Valid(buffer.Bytes()) {
			t.Fatalf("writeJSONString(%q) produced invalid JSON: %q", value, buffer.String())
		}
		var decoded string
		if err := json.Unmarshal(buffer.Bytes(), &decoded); err != nil {
			t.Fatalf("writeJSONString(%q) is not decodable: %v (%q)", value, err, buffer.String())
		}
		if decoded != value {
			t.Fatalf("round trip = %q, want %q", decoded, value)
		}
	}
}

func TestImageWireJSONEscapingRoundTrip(t *testing.T) {
	prompt := "quoted \"prompt\" and \\ slash\nnew\tline\r\x01 中文 🚀"
	var received string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/images/generations" {
			http.NotFound(w, r)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode image body: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		received, _ = body["prompt"].(string)
		png := base64.StdEncoding.EncodeToString([]byte("png"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"b64_json":"`+png+`","mime_type":"image/png"}]}`)
	}))
	defer server.Close()

	provider, err := NewHTTPImageProvider(HTTPImageConfig{BaseURL: server.URL, Model: "img-1"})
	if err != nil {
		t.Fatal(err)
	}
	adapter := &ImageAdapter{Provider: provider, Store: &recordingStore{}}
	if _, err := adapter.Generate(context.Background(), "session-escape", ImageRequest{Prompt: prompt}); err != nil {
		t.Fatal(err)
	}
	if received != prompt {
		t.Fatalf("provider prompt = %q, want %q", received, prompt)
	}
	if strings.Contains(received, `\\"`) {
		t.Fatalf("prompt still carries doubled escaping: %q", received)
	}
}
