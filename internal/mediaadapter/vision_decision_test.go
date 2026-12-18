package mediaadapter

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type decisionCapture struct {
	mu       sync.Mutex
	body     string
	header   string
	requests int
}

func newTypeSafeServer(t *testing.T, capture *decisionCapture, response string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		capture.mu.Lock()
		capture.body = string(body)
		capture.header = r.Header.Get("TypeSafe-Danger-Zone-Images")
		capture.requests++
		capture.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestDecisionVisionProviderStreamsImageAndNormalizesBox(t *testing.T) {
	capture := &decisionCapture{}
	server := newTypeSafeServer(t, capture,
		`{"id":"dec-1","model":"jev-1.14","answers":{"target":{"type":"box","box":{"top":0.2,"bottom":0.6,"left":0.1,"right":0.4},"confidence":0.8}},`+
			`"usage":{"input_tokens":30,"output_tokens":4}}`)
	client, err := NewDecisionClient(DecisionConfig{
		Adapter: DecisionAdapterTypeSafe, BaseURL: server.URL, APIKey: "decision-key",
		Model: "jev-1.14", Client: server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	provider := &DecisionVisionProvider{Client: client}
	payload := []byte("screenshot-bytes")
	image := MediaInput{Stream: &StreamReference{
		Source: "desk_frame", Mime: "image/png", Size: int64(len(payload)), MaxBytes: 1024,
		Open: func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(string(payload))), nil },
	}}
	result, err := provider.Ground(context.Background(), VisionRequest{Image: image, Question: "where is send?"})
	if err != nil {
		t.Fatal(err)
	}
	if capture.header != "true" {
		t.Fatalf("TypeSafe box header = %q", capture.header)
	}
	encoded := base64.StdEncoding.EncodeToString(payload)
	if !strings.Contains(capture.body, `"image_url":"data:image/png;base64,`+encoded+`"`) {
		t.Fatalf("request body did not stream the image: %s", capture.body)
	}
	if strings.Contains(capture.body, string(payload)) {
		t.Fatal("request body carried raw image bytes")
	}
	if result.Provider != VisionProviderDecision || result.Model != "jev-1.14" {
		t.Fatalf("result = %+v", result)
	}
	if result.BBox == nil || *result.BBox != (VisionBBox{Space: "normalized_0_1", X: 0.1, Y: 0.2, W: 0.3, H: 0.4}) {
		t.Fatalf("bbox = %+v", result.BBox)
	}
	if result.Action.Type != VisionActionNone {
		t.Fatalf("decision provider fabricated an action: %+v", result.Action)
	}
	if len(result.Warnings) == 0 || !strings.Contains(strings.Join(result.Warnings, " "), "location only") {
		t.Fatalf("warnings = %v", result.Warnings)
	}
	if result.Confidence == nil || *result.Confidence != 0.8 {
		t.Fatalf("confidence = %+v", result.Confidence)
	}
	if result.Usage.InputTokens != 30 || result.Usage.OutputTokens != 4 {
		t.Fatalf("usage = %+v", result.Usage)
	}
}

func TestDecideBoxRejectsAdaptersWithoutBoxBeforeRequest(t *testing.T) {
	capture := &decisionCapture{}
	server := newTypeSafeServer(t, capture, `{}`)
	client, err := NewDecisionClient(DecisionConfig{
		Adapter: DecisionAdapterCloudflare, BaseURL: server.URL, APIKey: "k",
		Model: "@cf/cloudflare/clef", Client: server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	image := MediaInput{URL: "data:image/png;base64,AAAA"}
	_, err = client.DecideBox(context.Background(), image, nil, "where?")
	if err == nil {
		t.Fatal("box accepted by clef")
	}
	var typed *Error
	if !errors.As(err, &typed) || typed.Kind != KindConfig {
		t.Fatalf("error = %v, want config", err)
	}
	if capture.requests != 0 {
		t.Fatalf("provider was called %d times", capture.requests)
	}
}

func TestDecisionVisionProviderRejectsInvalidBoxAnswer(t *testing.T) {
	cases := map[string]string{
		"inverted":        `{"answers":{"target":{"type":"box","box":{"top":0.6,"bottom":0.2,"left":0.1,"right":0.4},"confidence":0.8}}}`,
		"missing edge":    `{"answers":{"target":{"type":"box","box":{"top":0.2,"bottom":0.6,"left":0.1},"confidence":0.8}}}`,
		"out of range":    `{"answers":{"target":{"type":"box","box":{"top":0.2,"bottom":1.4,"left":0.1,"right":0.4},"confidence":0.8}}}`,
		"confidence high": `{"answers":{"target":{"type":"box","box":{"top":0.2,"bottom":0.6,"left":0.1,"right":0.4},"confidence":1.4}}}`,
	}
	for name, response := range cases {
		t.Run(name, func(t *testing.T) {
			capture := &decisionCapture{}
			server := newTypeSafeServer(t, capture, response)
			client, err := NewDecisionClient(DecisionConfig{
				Adapter: DecisionAdapterTypeSafe, BaseURL: server.URL, APIKey: "k",
				Model: "jev-1.14", Client: server.Client(),
			})
			if err != nil {
				t.Fatal(err)
			}
			provider := &DecisionVisionProvider{Client: client}
			_, err = provider.Ground(context.Background(), VisionRequest{
				Image: MediaInput{URL: "data:image/png;base64,AAAA"}, Question: "q",
			})
			if err == nil {
				t.Fatal("invalid box answer accepted")
			}
			var typed *Error
			if !errors.As(err, &typed) || (typed.Kind != KindUpstream && typed.Kind != KindProviderUnavailable) {
				t.Fatalf("error = %v, want a typed provider failure", err)
			}
		})
	}
}

// The box answer is normalized to the same shape as a chat answer.
func TestDecisionVisionProviderBoxIsJSONShapeCompatible(t *testing.T) {
	capture := &decisionCapture{}
	server := newTypeSafeServer(t, capture,
		`{"answers":{"target":{"type":"box","box":{"top":0.2,"bottom":0.6,"left":0.1,"right":0.4},"confidence":0.8}}}`)
	client, err := NewDecisionClient(DecisionConfig{
		Adapter: DecisionAdapterTypeSafe, BaseURL: server.URL, APIKey: "k",
		Model: "jev-1.14", Client: server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := (&DecisionVisionProvider{Client: client}).Ground(context.Background(), VisionRequest{
		Image: MediaInput{URL: "data:image/png;base64,AAAA"}, Question: "q",
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(result.BBox.DeskTarget())
	if string(raw) != `{"kind":"bbox","space":"normalized_0_1","x":0.1,"y":0.2,"w":0.3,"h":0.4}` {
		t.Fatalf("desk target = %s", raw)
	}
}

func TestDecideBoxRejectsOversizeMediaBeforeStreaming(t *testing.T) {
	capture := &decisionCapture{}
	server := newTypeSafeServer(t, capture, `{}`)
	client, err := NewDecisionClient(DecisionConfig{
		Adapter: DecisionAdapterTypeSafe, BaseURL: server.URL, APIKey: "k",
		Model: "jev-1.14", Client: server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	opened := false
	image := MediaInput{Stream: &StreamReference{
		Source: "desk_frame", Mime: "image/png", Size: 17 << 20, MaxBytes: 32 << 20,
		Open: func() (io.ReadCloser, error) {
			opened = true
			return io.NopCloser(strings.NewReader("")), nil
		},
	}}
	_, err = client.DecideBox(context.Background(), image, nil, "where?")
	if err == nil {
		t.Fatal("oversize media accepted")
	}
	var typed *Error
	if !errors.As(err, &typed) || typed.Kind != KindRequest {
		t.Fatalf("error = %v, want request", err)
	}
	if opened {
		t.Fatal("oversize media was opened")
	}
	if capture.requests != 0 {
		t.Fatalf("provider was called %d times", capture.requests)
	}
}
