package mediaadapter

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type visionChatRequestCapture struct {
	mu   sync.Mutex
	body string
	auth string
	path string
}

func newVisionChatServer(t *testing.T, capture *visionChatRequestCapture, response string, delay time.Duration) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		capture.mu.Lock()
		capture.body = string(body)
		capture.auth = r.Header.Get("Authorization")
		capture.path = r.URL.Path
		capture.mu.Unlock()
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(server.Close)
	return server
}

func visionChatAnswer(content string) string {
	encoded, _ := json.Marshal(content)
	return `{"id":"chatcmpl-1","model":"v1","choices":[{"index":0,"message":{"role":"assistant","content":` +
		string(encoded) + `}}],"usage":{"prompt_tokens":12,"completion_tokens":8}}`
}

func TestVisionChatProviderStreamsImageAndParsesAnswer(t *testing.T) {
	capture := &visionChatRequestCapture{}
	answer := `{"bbox":{"left":0.1,"top":0.2,"right":0.4,"bottom":0.6},"action":{"type":"click","button":"left","click_count":1},"confidence":0.9,"labels":["send"]}`
	server := newVisionChatServer(t, capture, visionChatAnswer(answer), 0)
	provider, err := NewVisionChatProvider(VisionChatConfig{
		BaseURL: server.URL, APIKey: "vision-key", Model: "v1", Client: server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("png-bytes")
	image := MediaInput{Stream: &StreamReference{
		Source: "desk_frame", Mime: "image/png", Size: int64(len(payload)), MaxBytes: 1024,
		Open: func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(string(payload))), nil },
	}}
	result, err := provider.Ground(context.Background(), VisionRequest{Image: image, Question: "where is send?"})
	if err != nil {
		t.Fatal(err)
	}
	if capture.path != "/chat/completions" {
		t.Fatalf("path = %q", capture.path)
	}
	if capture.auth != "Bearer vision-key" {
		t.Fatalf("auth = %q", capture.auth)
	}
	encoded := base64.StdEncoding.EncodeToString(payload)
	if !strings.Contains(capture.body, `"url":"data:image/png;base64,`+encoded+`"`) {
		t.Fatalf("request body did not carry the streamed image: %s", capture.body)
	}
	if strings.Contains(capture.body, string(payload)) {
		t.Fatal("request body carried raw image bytes")
	}
	if result.Provider != VisionProviderChat || result.Model != "v1" {
		t.Fatalf("result = %+v", result)
	}
	if result.BBox == nil || *result.BBox != (VisionBBox{Space: "normalized_0_1", X: 0.1, Y: 0.2, W: 0.3, H: 0.4}) {
		t.Fatalf("bbox = %+v", result.BBox)
	}
	if result.Action.Type != VisionActionClick || result.Action.Button != "left" || result.Action.ClickCount != 1 {
		t.Fatalf("action = %+v", result.Action)
	}
	if result.Confidence == nil || *result.Confidence != 0.9 {
		t.Fatalf("confidence = %+v", result.Confidence)
	}
	if result.Usage.InputTokens != 12 || result.Usage.OutputTokens != 8 {
		t.Fatalf("usage = %+v", result.Usage)
	}
}

func TestVisionChatProviderRejectsInvalidAnswers(t *testing.T) {
	cases := map[string]string{
		"missing action":  `{"bbox":{"x":0.1,"y":0.2,"w":0.3,"h":0.4},"confidence":0.5}`,
		"missing bbox":    `{"action":{"type":"click"},"confidence":0.5}`,
		"inverted":        `{"bbox":{"left":0.6,"top":0.2,"right":0.4,"bottom":0.6},"action":{"type":"click"},"confidence":0.5}`,
		"out of frame":    `{"bbox":{"x":0.8,"y":0.2,"w":0.3,"h":0.4},"action":{"type":"click"},"confidence":0.5}`,
		"confidence high": `{"bbox":{"x":0.1,"y":0.2,"w":0.3,"h":0.4},"action":{"type":"click"},"confidence":1.1}`,
		"unknown action":  `{"bbox":{"x":0.1,"y":0.2,"w":0.3,"h":0.4},"action":{"type":"drag"},"confidence":0.5}`,
	}
	for name, answer := range cases {
		t.Run(name, func(t *testing.T) {
			capture := &visionChatRequestCapture{}
			server := newVisionChatServer(t, capture, visionChatAnswer(answer), 0)
			provider, err := NewVisionChatProvider(VisionChatConfig{
				BaseURL: server.URL, APIKey: "k", Model: "v1", Client: server.Client(),
			})
			if err != nil {
				t.Fatal(err)
			}
			image := MediaInput{URL: "data:image/png;base64,AAAA"}
			result, err := provider.Ground(context.Background(), VisionRequest{Image: image, Question: "q"})
			if err == nil {
				t.Fatalf("invalid answer accepted: %+v", result)
			}
			var typed *Error
			if !errors.As(err, &typed) || typed.Kind != KindUpstream {
				t.Fatalf("error = %v, want typed upstream", err)
			}
		})
	}
}

func TestVisionChatProviderAcceptsFencedJSON(t *testing.T) {
	capture := &visionChatRequestCapture{}
	answer := "```json\n{\"bbox\":{\"x\":0.1,\"y\":0.2,\"w\":0.3,\"h\":0.4},\"action\":{\"type\":\"none\"},\"confidence\":0.2}\n```"
	server := newVisionChatServer(t, capture, visionChatAnswer(answer), 0)
	provider, err := NewVisionChatProvider(VisionChatConfig{
		BaseURL: server.URL, APIKey: "k", Model: "v1", Client: server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := provider.Ground(context.Background(), VisionRequest{
		Image: MediaInput{URL: "data:image/png;base64,AAAA"}, Question: "q",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Action.Type != VisionActionNone || result.BBox == nil {
		t.Fatalf("result = %+v", result)
	}
}

func TestVisionChatProviderResponseLimit(t *testing.T) {
	capture := &visionChatRequestCapture{}
	server := newVisionChatServer(t, capture, strings.Repeat("x", 4096), 0)
	provider, err := NewVisionChatProvider(VisionChatConfig{
		BaseURL: server.URL, APIKey: "k", Model: "v1", Client: server.Client(),
		MaxResponseBytes: 64,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.Ground(context.Background(), VisionRequest{
		Image: MediaInput{URL: "data:image/png;base64,AAAA"}, Question: "q",
	})
	if err == nil {
		t.Fatal("oversize response accepted")
	}
	if !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("error = %v, want a size-limit error", err)
	}
}

func TestVisionChatProviderTimeout(t *testing.T) {
	capture := &visionChatRequestCapture{}
	server := newVisionChatServer(t, capture, visionChatAnswer(`{"action":{"type":"none"}}`), 200*time.Millisecond)
	provider, err := NewVisionChatProvider(VisionChatConfig{
		BaseURL: server.URL, APIKey: "k", Model: "v1", Client: server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err = provider.Ground(ctx, VisionRequest{
		Image: MediaInput{URL: "data:image/png;base64,AAAA"}, Question: "q",
	})
	if err == nil {
		t.Fatal("timeout produced no error")
	}
	var typed *Error
	if !errors.As(err, &typed) || typed.Kind != KindTimeout {
		t.Fatalf("error = %v, want timeout", err)
	}
}

func TestVisionChatProviderMissingCredentialIsTyped(t *testing.T) {
	_, err := NewVisionChatProvider(VisionChatConfig{BaseURL: "https://vision.example/v1", Model: "v1"})
	if err == nil {
		t.Fatal("missing credential accepted")
	}
	var typed *Error
	if !errors.As(err, &typed) || typed.Kind != KindMissingCredentials {
		t.Fatalf("error = %v, want missing_credentials", err)
	}
}

func TestVisionChatProviderContentArrayAnswer(t *testing.T) {
	capture := &visionChatRequestCapture{}
	response := `{"model":"v1","choices":[{"message":{"content":[{"type":"text","text":"{\"bbox\":{\"x\":0.1,\"y\":0.2,\"w\":0.3,\"h\":0.4},\"action\":{\"type\":\"click\"},\"confidence\":0.5}"}]}}]}`
	server := newVisionChatServer(t, capture, response, 0)
	provider, err := NewVisionChatProvider(VisionChatConfig{
		BaseURL: server.URL, APIKey: "k", Model: "v1", Client: server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := provider.Ground(context.Background(), VisionRequest{
		Image: MediaInput{URL: "data:image/png;base64,AAAA"}, Question: "q",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.BBox == nil || result.Action.Type != VisionActionClick {
		t.Fatalf("result = %+v", result)
	}
}

func TestVisionChatProviderRejectsLayerfsWithoutStore(t *testing.T) {
	capture := &visionChatRequestCapture{}
	server := newVisionChatServer(t, capture, visionChatAnswer(`{"action":{"type":"none"}}`), 0)
	provider, err := NewVisionChatProvider(VisionChatConfig{
		BaseURL: server.URL, APIKey: "k", Model: "v1", Client: server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.Ground(context.Background(), VisionRequest{
		Image:    MediaInput{Blob: &BlobReference{}},
		Question: "q",
	})
	if err == nil {
		t.Fatal("blob without store accepted")
	}
}

func TestParseVisionAnswerTruncatesLabelsAndAcceptsCaptureBounds(t *testing.T) {
	labels := make([]string, 0, 20)
	for i := 0; i < 20; i++ {
		labels = append(labels, fmt.Sprintf("label-%d", i))
	}
	encoded, _ := json.Marshal(labels)
	result, err := parseVisionAnswer([]byte(`{"bbox":{"space":"capture_bounds","x":0.1,"y":0.2,"w":0.3,"h":0.4},"action":{"type":"click"},"labels":` + string(encoded) + `}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.BBox == nil || result.BBox.Space != "normalized_0_1" {
		t.Fatalf("bbox = %+v", result.BBox)
	}
	if len(result.Labels) != VisionMaxLabels {
		t.Fatalf("labels = %d, want %d", len(result.Labels), VisionMaxLabels)
	}
}
