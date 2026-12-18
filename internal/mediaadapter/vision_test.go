package mediaadapter

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"
)

type fakeVisionProvider struct {
	result *VisionResult
	err    error
	got    VisionRequest
	calls  int
}

func (p *fakeVisionProvider) Ground(_ context.Context, req VisionRequest) (*VisionResult, error) {
	p.calls++
	p.got = req
	if p.err != nil {
		return nil, p.err
	}
	return p.result, nil
}

type recordingVisionProvider struct {
	body  string
	calls int
}

func (p *recordingVisionProvider) Ground(_ context.Context, req VisionRequest) (*VisionResult, error) {
	p.calls++
	var buffer bytes.Buffer
	if err := writeVisionChatRequest(&buffer, "vision-model", visionGroundingPrompt(req.Question), req.Image, nil); err != nil {
		return nil, err
	}
	p.body = buffer.String()
	return &VisionResult{
		Provider: VisionProviderChat,
		Model:    "vision-model",
		BBox:     &VisionBBox{Space: "normalized_0_1", X: 0.1, Y: 0.2, W: 0.3, H: 0.1},
		Action:   VisionAction{Type: VisionActionClick},
	}, nil
}

type fakeDeskFrames struct {
	info    DeskFrameInfo
	data    []byte
	opened  int
	snapErr error
}

func (f *fakeDeskFrames) Snapshot(context.Context, string) (DeskFrameInfo, error) {
	if f.snapErr != nil {
		return DeskFrameInfo{}, f.snapErr
	}
	return f.info, nil
}

func (f *fakeDeskFrames) OpenFrame(context.Context, string) (io.ReadCloser, error) {
	f.opened++
	return io.NopCloser(bytes.NewReader(f.data)), nil
}

func TestNormalizeBBoxRawAcceptsDeskShapes(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want VisionBBox
	}{
		{
			name: "xywh",
			raw:  `{"x":0.1,"y":0.2,"w":0.3,"h":0.4}`,
			want: VisionBBox{Space: "normalized_0_1", X: 0.1, Y: 0.2, W: 0.3, H: 0.4},
		},
		{
			name: "width height",
			raw:  `{"x":0.1,"y":0.2,"width":0.3,"height":0.4}`,
			want: VisionBBox{Space: "normalized_0_1", X: 0.1, Y: 0.2, W: 0.3, H: 0.4},
		},
		{
			name: "edges",
			raw:  `{"left":0.1,"top":0.2,"right":0.4,"bottom":0.6}`,
			want: VisionBBox{Space: "normalized_0_1", X: 0.1, Y: 0.2, W: 0.3, H: 0.4},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got, err := normalizeBBoxRaw(json.RawMessage(test.raw))
			if err != nil {
				t.Fatalf("normalizeBBoxRaw: %v", err)
			}
			if got == nil || *got != test.want {
				t.Fatalf("bbox = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestNormalizeBBoxRawRejectsInvalidAnswers(t *testing.T) {
	cases := map[string]string{
		"missing width":     `{"x":0.1,"y":0.2,"w":0.3}`,
		"inverted":          `{"left":0.6,"top":0.2,"right":0.4,"bottom":0.6}`,
		"negative origin":   `{"x":-0.1,"y":0.2,"w":0.3,"h":0.4}`,
		"outside frame":     `{"x":0.8,"y":0.2,"w":0.3,"h":0.4}`,
		"zero width":        `{"x":0.1,"y":0.2,"w":0,"h":0.4}`,
		"not an object":     `[0.1,0.2,0.3,0.4]`,
		"wrong space":       `{"x":0.1,"y":0.2,"w":0.3,"h":0.4,"space":"pixels"}`,
		"missing all edges": `{"foo":1}`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := normalizeBBoxRaw(json.RawMessage(raw))
			if err == nil {
				t.Fatalf("normalizeBBoxRaw(%s) = %+v, want an error (no fabricated bbox)", raw, got)
			}
		})
	}
}

func TestParseVisionAnswerNormalizesActionAndRejectsViolations(t *testing.T) {
	t.Run("left top right bottom plus type alias", func(t *testing.T) {
		result, err := parseVisionAnswer([]byte(`{
		  "bbox":{"left":0.1,"top":0.2,"right":0.4,"bottom":0.6},
		  "action":{"type":"type","text":"hello","button":"left"},
		  "confidence":0.75,
		  "labels":["send"]
		}`))
		if err != nil {
			t.Fatal(err)
		}
		if result.BBox == nil || result.BBox.W != 0.3 || result.BBox.H != 0.4 {
			t.Fatalf("bbox = %+v", result.BBox)
		}
		if result.Action.Type != VisionActionTypeText || result.Action.Text != "hello" {
			t.Fatalf("action = %+v", result.Action)
		}
		if result.Confidence == nil || *result.Confidence != 0.75 {
			t.Fatalf("confidence = %+v", result.Confidence)
		}
	})

	t.Run("none without bbox", func(t *testing.T) {
		result, err := parseVisionAnswer([]byte(`{"action":{"type":"none"},"confidence":0}`))
		if err != nil {
			t.Fatal(err)
		}
		if result.BBox != nil || result.Action.Type != VisionActionNone {
			t.Fatalf("result = %+v", result)
		}
	})

	cases := map[string]string{
		"missing bbox with click": `{"action":{"type":"click"},"confidence":0.5}`,
		"missing action":          `{"bbox":{"x":0.1,"y":0.2,"w":0.3,"h":0.4},"confidence":0.5}`,
		"inverted bbox":           `{"bbox":{"left":0.6,"top":0.2,"right":0.4,"bottom":0.6},"action":{"type":"click"},"confidence":0.5}`,
		"out of range bbox":       `{"bbox":{"x":0.8,"y":0.2,"w":0.3,"h":0.4},"action":{"type":"click"},"confidence":0.5}`,
		"confidence over one":     `{"bbox":{"x":0.1,"y":0.2,"w":0.3,"h":0.4},"action":{"type":"click"},"confidence":1.2}`,
		"unknown action":          `{"bbox":{"x":0.1,"y":0.2,"w":0.3,"h":0.4},"action":{"type":"drag"},"confidence":0.5}`,
		"click count too high":    `{"bbox":{"x":0.1,"y":0.2,"w":0.3,"h":0.4},"action":{"type":"click","click_count":4},"confidence":0.5}`,
		"unknown button":          `{"bbox":{"x":0.1,"y":0.2,"w":0.3,"h":0.4},"action":{"type":"click","button":"thumb"},"confidence":0.5}`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			result, err := parseVisionAnswer([]byte(raw))
			if err == nil {
				t.Fatalf("parseVisionAnswer(%s) = %+v, want an error", raw, result)
			}
			var typed *Error
			if !errors.As(err, &typed) || typed.Kind != KindUpstream {
				t.Fatalf("error = %v, want a typed upstream answer error", err)
			}
		})
	}
}

func TestVisionAdapterGroundsAndRedactsImageInput(t *testing.T) {
	provider := &fakeVisionProvider{result: &VisionResult{
		Provider:   VisionProviderChat,
		Model:      "vision-model",
		BBox:       &VisionBBox{Space: "normalized_0_1", X: 0.1, Y: 0.2, W: 0.3, H: 0.1},
		Action:     VisionAction{Type: VisionActionClick, Button: "left", ClickCount: 1},
		Confidence: floatPtr(0.9),
		Labels:     []string{"send"},
	}}
	adapter := &VisionAdapter{Provider: provider}
	ref, err := VisionImageRefOf(json.RawMessage(`"data:image/png;base64,` + base64.StdEncoding.EncodeToString([]byte{1, 2, 3}) + `"`))
	if err != nil {
		t.Fatal(err)
	}
	image, fact, frame, err := adapter.ResolveImageRef(context.Background(), ref, VisionFrame{})
	if err != nil {
		t.Fatal(err)
	}
	if len(provider.got.Image.URL) != 0 {
		t.Fatal("test provider must not have been called before Ground")
	}
	result, err := adapter.Ground(context.Background(), VisionRequest{
		Image: image, ImageFact: fact, Question: "where is send?", Frame: frame,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Frame.NormalizedSpace != "image" {
		t.Fatalf("frame = %+v, want image space", result.Frame)
	}
	if result.Image.Source != "data" || result.Image.Mime != "image/png" || result.Image.Bytes != 3 {
		t.Fatalf("image fact = %+v", result.Image)
	}
	encoded, _ := json.Marshal(result)
	if strings.Contains(string(encoded), base64.StdEncoding.EncodeToString([]byte{1, 2, 3})) {
		t.Fatal("result echoed the image payload")
	}
	// The adapter passes the resolved input to the provider; the provider is
	// responsible for streaming it into the request body.
	if provider.got.Image.IsZero() {
		t.Fatal("provider received no image")
	}
}

func TestVisionAdapterRejectsLocalPathsAndRemoteHTTP(t *testing.T) {
	adapter := &VisionAdapter{Provider: &fakeVisionProvider{}}
	cases := []VisionImageRef{
		{Path: `C:\Users\me\shot.png`},
		{URL: "http://example.com/shot.png"},
		{SHA256: "abc"},
	}
	for _, ref := range cases {
		if _, _, _, err := adapter.ResolveImageRef(context.Background(), ref, VisionFrame{}); err == nil {
			t.Fatalf("reference %+v was accepted", ref)
		}
	}
	if _, _, _, err := adapter.ResolveImageRef(context.Background(), VisionImageRef{Ref: "http://example.com/shot.png"}, VisionFrame{}); err == nil {
		t.Fatal("remote http reference was accepted")
	}
}

func TestVisionAdapterStreamsDeskFrameWithBoundedSize(t *testing.T) {
	payload := []byte("desk-frame-bytes")
	provider := &recordingVisionProvider{}
	adapter := &VisionAdapter{
		Provider: provider,
		DeskFrames: &fakeDeskFrames{
			info: DeskFrameInfo{SnapshotID: "snap_1", Mime: "image/png", Width: 10, Height: 5, Bytes: int64(len(payload)), SHA256: "abc"},
			data: payload,
		},
		MaxBytes: 1024,
	}
	ref, err := VisionImageRefOf(json.RawMessage(`{"snapshot_id":"snap_1","width":10,"height":5,"mime":"image/png","bytes":16,"sha256":"abc"}`))
	if err != nil {
		t.Fatal(err)
	}
	image, fact, frame, err := adapter.ResolveImageRef(context.Background(), ref, VisionFrame{})
	if err != nil {
		t.Fatal(err)
	}
	if image.Stream == nil || image.Stream.SnapshotID != "snap_1" || image.Stream.Size != int64(len(payload)) {
		t.Fatalf("stream = %+v", image.Stream)
	}
	if fact.Source != "desk_frame" || fact.SnapshotID != "snap_1" {
		t.Fatalf("fact = %+v", fact)
	}
	if frame.NormalizedSpace != "capture_bounds" || frame.Width != 10 || frame.Height != 5 {
		t.Fatalf("frame = %+v", frame)
	}
	result, err := adapter.Ground(context.Background(), VisionRequest{
		Image: image, ImageFact: fact, Question: "where is send?", Frame: frame,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.BBox == nil {
		t.Fatal("no bbox")
	}
	if !strings.Contains(provider.body, base64.StdEncoding.EncodeToString(payload)) {
		t.Fatal("provider body did not contain the streamed frame")
	}
	if strings.Contains(provider.body, string(payload)) {
		t.Fatal("provider body contained raw frame bytes")
	}
	if desk, ok := adapter.DeskFrames.(*fakeDeskFrames); ok && desk.opened != 1 {
		t.Fatalf("frame opened %d times, want once", desk.opened)
	}
}

func TestVisionAdapterRejectsOversizeDeskFrameBeforeStreaming(t *testing.T) {
	adapter := &VisionAdapter{
		Provider: &fakeVisionProvider{},
		DeskFrames: &fakeDeskFrames{
			info: DeskFrameInfo{SnapshotID: "snap_1", Mime: "image/png", Width: 10, Height: 5, Bytes: 2048},
			data: bytes.Repeat([]byte("x"), 2048),
		},
		MaxBytes: 1024,
	}
	ref, _ := VisionImageRefOf(json.RawMessage(`{"snapshot_id":"snap_1","mime":"image/png","bytes":2048}`))
	if _, _, _, err := adapter.ResolveImageRef(context.Background(), ref, VisionFrame{}); err == nil {
		t.Fatal("oversize frame was accepted")
	} else {
		var typed *Error
		if !errors.As(err, &typed) || typed.Kind != KindRequest {
			t.Fatalf("error = %v, want a typed request error", err)
		}
	}
	if adapter.DeskFrames.(*fakeDeskFrames).opened != 0 {
		t.Fatal("oversize frame was opened")
	}
}

func TestVisionAdapterCancellationAndDeadlineAreTyped(t *testing.T) {
	blocking := &blockingVisionProvider{}
	adapter := &VisionAdapter{Provider: blocking}
	ref, _ := VisionImageRefOf(json.RawMessage(`"data:image/png;base64,AAAA"`))
	image, fact, frame, err := adapter.ResolveImageRef(context.Background(), ref, VisionFrame{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = adapter.Ground(ctx, VisionRequest{Image: image, ImageFact: fact, Question: "q", Frame: frame})
	if err == nil {
		t.Fatal("cancelled grounding returned no error")
	}
	var typed *Error
	if !errors.As(err, &typed) || typed.Kind != KindCancelled {
		t.Fatalf("error = %v, want cancelled", err)
	}
}

type blockingVisionProvider struct{}

func (blockingVisionProvider) Ground(ctx context.Context, _ VisionRequest) (*VisionResult, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

type panicVisionProvider struct{}

func (panicVisionProvider) Ground(context.Context, VisionRequest) (*VisionResult, error) {
	panic("boom")
}

func TestVisionAdapterRecoversProviderPanicAsUnavailable(t *testing.T) {
	adapter := &VisionAdapter{Provider: panicVisionProvider{}}
	ref, _ := VisionImageRefOf(json.RawMessage(`"data:image/png;base64,AAAA"`))
	image, fact, frame, err := adapter.ResolveImageRef(context.Background(), ref, VisionFrame{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = adapter.Ground(context.Background(), VisionRequest{Image: image, ImageFact: fact, Question: "q", Frame: frame})
	if err == nil {
		t.Fatal("provider panic returned no error")
	}
	var typed *Error
	if !errors.As(err, &typed) || typed.Kind != KindProviderUnavailable {
		t.Fatalf("error = %v, want provider_unavailable", err)
	}
}

func TestVisionGroundToolFailureRedactsReferenceAndImage(t *testing.T) {
	payload := base64.StdEncoding.EncodeToString([]byte("secret-image-bytes"))
	tool := NewVisionGroundTool(&VisionAdapter{Provider: &fakeVisionProvider{err: errors.New("provider unavailable")}})
	result, err := tool.Execute(context.Background(), "call", json.RawMessage(`{
	  "image_ref":"data:image/png;base64,`+payload+`",
	  "question":"where is send?"
	}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("failure must set IsError")
	}
	text := contentText(t, result.Content)
	if strings.Contains(text, payload) || strings.Contains(text, "secret-image-bytes") {
		t.Fatalf("failure leaked image bytes: %s", text)
	}
	var failure ToolFailure
	if err := json.Unmarshal([]byte(text), &failure); err != nil {
		t.Fatal(err)
	}
	if failure.ErrorType == "" || failure.Success {
		t.Fatalf("failure = %+v", failure)
	}
}

func TestVisionGroundToolOutputMatchesDeskActTargetShape(t *testing.T) {
	payload := []byte("\x89PNG\r\n\x1a\nframe")
	adapter := &VisionAdapter{
		Provider: &fakeVisionProvider{result: &VisionResult{
			Provider:   VisionProviderChat,
			Model:      "vision-model",
			BBox:       &VisionBBox{Space: "normalized_0_1", X: 0.83, Y: 0.88, W: 0.07, H: 0.05},
			Action:     VisionAction{Type: VisionActionClick, Button: "left", ClickCount: 1},
			Confidence: floatPtr(0.92),
		}},
		DeskFrames: &fakeDeskFrames{
			info: DeskFrameInfo{SnapshotID: "snap_1", Mime: "image/png", Width: 1280, Height: 832, Bytes: int64(len(payload)), SHA256: "abc"},
			data: payload,
		},
	}
	tool := NewVisionGroundTool(adapter)
	result, err := tool.Execute(context.Background(), "call", json.RawMessage(`{
	  "image_ref":{"snapshot_id":"snap_1","mime":"image/png","bytes":`+strconv.Itoa(len(payload))+`, "width":1280,"height":832,"sha256":"abc"},
	  "question":"where is send?",
	  "frame":{"width":1280,"height":832}
	}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError != nil && *result.IsError {
		t.Fatalf("unexpected failure: %s", contentText(t, result.Content))
	}
	var output VisionGroundOutput
	if err := json.Unmarshal([]byte(contentText(t, result.Content)), &output); err != nil {
		t.Fatal(err)
	}
	if output.Target == nil {
		t.Fatal("target is required for a Desk snapshot")
	}
	want := VisionTarget{Kind: "bbox", Space: "normalized_0_1", X: 0.83, Y: 0.88, W: 0.07, H: 0.05}
	if *output.Target != want {
		t.Fatalf("target = %+v, want %+v", *output.Target, want)
	}
	if output.Frame.Width != 1280 || output.Frame.Height != 832 {
		t.Fatalf("frame = %+v", output.Frame)
	}
	if output.Image.Source != "desk_frame" || output.Image.SnapshotID != "snap_1" {
		t.Fatalf("image = %+v", output.Image)
	}
}

func TestVisionGroundOmitsDeskTargetForNonSnapshotImage(t *testing.T) {
	adapter := &VisionAdapter{Provider: &fakeVisionProvider{result: &VisionResult{
		Provider: VisionProviderChat,
		BBox:     &VisionBBox{Space: "normalized_0_1", X: 0.1, Y: 0.2, W: 0.3, H: 0.1},
		Action:   VisionAction{Type: VisionActionClick},
	}}}
	result, err := NewVisionGroundTool(adapter).Execute(context.Background(), "call", json.RawMessage(`{
	  "image_ref":"data:image/png;base64,AAAA",
	  "question":"where is send?"
	}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	var output VisionGroundOutput
	if err := json.Unmarshal([]byte(contentText(t, result.Content)), &output); err != nil {
		t.Fatal(err)
	}
	if output.Target != nil {
		t.Fatalf("non-Desk image produced a target: %+v", output.Target)
	}
	if len(output.Warnings) == 0 || !strings.Contains(strings.Join(output.Warnings, " "), "snapshot_id") {
		t.Fatalf("warnings = %v", output.Warnings)
	}
	if output.BBox == nil {
		t.Fatal("bbox is still required")
	}
}

func TestVisionImageRefAllowsScreenshotSizedDataURL(t *testing.T) {
	payload := strings.Repeat("A", 4000)
	ref, err := VisionImageRefOf(json.RawMessage(`"data:image/png;base64,` + payload + `"`))
	if err != nil {
		t.Fatalf("data URL over the legacy 2 KiB bound was rejected: %v", err)
	}
	adapter := &VisionAdapter{Provider: &fakeVisionProvider{}}
	image, fact, _, err := adapter.ResolveImageRef(context.Background(), ref, VisionFrame{})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if image.IsZero() || fact.Source != "data" || fact.Bytes != 3000 {
		t.Fatalf("image/fact = %+v / %+v", image, fact)
	}
}

func TestVisionImageRefRejectsOversizeNonDataReference(t *testing.T) {
	ref := "sha256:" + strings.Repeat("a", 3000)
	if _, err := VisionImageRefOf(json.RawMessage(`"` + ref + `"`)); err == nil {
		t.Fatal("oversize non-data reference was accepted")
	}
}

func TestVisionAdapterMapsInvalidProviderResultToUpstream(t *testing.T) {
	adapter := &VisionAdapter{Provider: &fakeVisionProvider{result: &VisionResult{
		Provider: VisionProviderChat,
		BBox:     &VisionBBox{Space: "normalized_0_1", X: 2, Y: 0.2, W: 0.3, H: 0.1},
		Action:   VisionAction{Type: VisionActionClick},
	}}}
	ref, _ := VisionImageRefOf(json.RawMessage(`"data:image/png;base64,AAAA"`))
	image, fact, frame, err := adapter.ResolveImageRef(context.Background(), ref, VisionFrame{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = adapter.Ground(context.Background(), VisionRequest{Image: image, ImageFact: fact, Question: "q", Frame: frame})
	if err == nil {
		t.Fatal("invalid provider result accepted")
	}
	var typed *Error
	if !errors.As(err, &typed) || typed.Kind != KindUpstream {
		t.Fatalf("error = %v, want upstream_error", err)
	}
}

func TestVisionProviderErrorRedactsImagePayloads(t *testing.T) {
	payload := strings.Repeat("A", 400)
	provider := &fakeVisionProvider{err: &Error{
		Family: FamilyVision, Op: "ground", Kind: KindUpstream,
		Message: "upstream echoed data:image/png;base64," + payload,
	}}
	adapter := &VisionAdapter{Provider: provider}
	ref, _ := VisionImageRefOf(json.RawMessage(`"data:image/png;base64,AAAA"`))
	image, fact, frame, err := adapter.ResolveImageRef(context.Background(), ref, VisionFrame{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = adapter.Ground(context.Background(), VisionRequest{Image: image, ImageFact: fact, Question: "q", Frame: frame})
	if err == nil {
		t.Fatal("provider error returned nil")
	}
	message := err.Error()
	if strings.Contains(message, payload) || strings.Contains(message, "base64,"+payload) {
		t.Fatalf("provider error leaked the image payload: %s", message)
	}
	if !strings.Contains(message, "[redacted-image]") {
		t.Fatalf("provider error was not redacted: %s", message)
	}
}

func TestVisionAdapterQuestionLimitIsBytes(t *testing.T) {
	provider := &fakeVisionProvider{result: &VisionResult{
		Provider: VisionProviderChat,
		BBox:     &VisionBBox{Space: "normalized_0_1", X: 0.1, Y: 0.2, W: 0.3, H: 0.1},
		Action:   VisionAction{Type: VisionActionClick},
	}}
	adapter := &VisionAdapter{Provider: provider}
	ref, _ := VisionImageRefOf(json.RawMessage(`"data:image/png;base64,AAAA"`))
	image, fact, frame, err := adapter.ResolveImageRef(context.Background(), ref, VisionFrame{})
	if err != nil {
		t.Fatal(err)
	}
	question := strings.Repeat("界", VisionMaxQuestionBytes/3+1)
	_, err = adapter.Ground(context.Background(), VisionRequest{Image: image, ImageFact: fact, Question: question, Frame: frame})
	if err == nil {
		t.Fatal("multi-byte question over the byte limit was accepted")
	}
	if provider.calls != 0 {
		t.Fatalf("provider was called %d times for an invalid question", provider.calls)
	}
}

func TestVisionAdapterRejectsDotSnapshotIDs(t *testing.T) {
	frames := &fakeDeskFrames{info: DeskFrameInfo{SnapshotID: "snap_1", Mime: "image/png", Bytes: 4}}
	adapter := &VisionAdapter{Provider: &fakeVisionProvider{}, DeskFrames: frames}
	for _, id := range []string{".", ".."} {
		ref, err := VisionImageRefOf(json.RawMessage(`{"snapshot_id":"` + id + `"}`))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := adapter.ResolveImageRef(context.Background(), ref, VisionFrame{}); err == nil {
			t.Fatalf("snapshot id %q was accepted", id)
		}
	}
}
