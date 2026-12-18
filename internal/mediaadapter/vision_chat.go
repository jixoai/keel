package mediaadapter

// OpenAI-compatible vision chat provider for visual grounding. It sends one
// screenshot as an image_url data URL and asks for one JSON answer. The image
// is streamed through writeMediaInputJSON: a layerfs object or Desk frame is
// never read into a []byte or base64 string here.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"

	"github.com/jixoai/keel/internal/layerfs"
)

const (
	visionChatPath            = "/chat/completions"
	visionChatMaxResponse     = 256 << 10
	visionChatMaxOutputTokens = 1024
)

// VisionChatConfig configures one OpenAI-compatible vision model.
type VisionChatConfig struct {
	BaseURL string
	APIKey  string
	Model   string
	// Store streams a layerfs image reference into the request body.
	Store *layerfs.Store
	// Client is the bounded HTTP client. Nil uses BoundedHTTPClient.
	Client *http.Client
	// MaxResponseBytes bounds one JSON response. Zero uses 256 KiB.
	MaxResponseBytes int64
	// AllowAnonymous is only for an explicitly credential-free local backend.
	AllowAnonymous bool
}

// VisionChatProvider is one configured vision-capable chat model.
type VisionChatProvider struct {
	wire  *wireClient
	model string
	store *layerfs.Store
}

// NewVisionChatProvider validates and builds the provider.
func NewVisionChatProvider(cfg VisionChatConfig) (*VisionChatProvider, error) {
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		return nil, requestError(FamilyVision, "config", "model is required for a vision provider",
			[]FieldError{{Field: "model", Message: "a vision model id is required"}})
	}
	if strings.TrimSpace(cfg.APIKey) == "" && !cfg.AllowAnonymous {
		return nil, &Error{
			Family: FamilyVision, Op: "config", Kind: KindMissingCredentials,
			Message: "vision provider has no credential; refusing an anonymous request",
		}
	}
	maxResponse := cfg.MaxResponseBytes
	if maxResponse <= 0 {
		maxResponse = visionChatMaxResponse
	}
	wire, err := newWireClient(cfg.BaseURL, cfg.APIKey, cfg.Client, maxResponse)
	if err != nil {
		return nil, err
	}
	return &VisionChatProvider{wire: wire, model: model, store: cfg.Store}, nil
}

// Ground implements VisionProvider.
func (p *VisionChatProvider) Ground(ctx context.Context, req VisionRequest) (result *VisionResult, err error) {
	if p == nil || p.wire == nil {
		return nil, configError(FamilyVision, "ground", "vision provider is not configured")
	}
	if req.Image.IsZero() {
		return nil, requestError(FamilyVision, "ground", "image reference is required",
			[]FieldError{{Field: "image_ref", Message: "an image reference is required"}})
	}
	prompt := visionGroundingPrompt(req.Question)
	writeBody := func(w io.Writer) error {
		return writeVisionChatRequest(w, p.model, prompt, req.Image, p.store)
	}
	facts := requestFactsFor([]MediaInput{req.Image}, writeBody)
	defer func() {
		if err != nil {
			err = attachRequestFacts(err, facts)
		}
	}()
	body := streamJSONBody(writeBody)
	defer func() { _ = body.Close() }()
	raw, _, err := p.wire.postStream(ctx, FamilyVision, "ground", visionChatPath, body, nil)
	if err != nil {
		return nil, err
	}
	result, parseErr := parseVisionChatResponse(raw, p.model)
	if parseErr != nil {
		return nil, parseErr
	}
	return result, nil
}

// visionGroundingPrompt bounds the answer shape. It asks for x/y/w/h first but
// the parser also accepts the other common bbox spellings.
func visionGroundingPrompt(question string) string {
	return "You are a visual grounding engine for a desktop computer-use agent. " +
		"Look at the screenshot and locate the UI element the question names. " +
		"Question: " + question + "\n" +
		"Return exactly one JSON object, with no prose and no code fences:\n" +
		`{"bbox":{"x":0.0,"y":0.0,"w":0.0,"h":0.0},"action":{"type":"click","button":"left","click_count":1},"confidence":0.0,"labels":["short label"]}` + "\n" +
		"Coordinates are normalized fractions of the screenshot: x/y is the top-left of the element and w/h its size, each between 0 and 1. " +
		"Use the action type click, type_text (include text when known) or none. " +
		"If the element is not present, return {\"action\":{\"type\":\"none\"},\"confidence\":0.0} and no bbox. " +
		"Do not guess; an absent element is none."
}

// writeVisionChatRequest serializes the chat request while streaming the image
// through base64 into the provider body.
func writeVisionChatRequest(w io.Writer, model, prompt string, image MediaInput, store *layerfs.Store) error {
	object := newJSONObject(w)
	if err := object.stringField("model", model); err != nil {
		return err
	}
	if err := object.intField("max_tokens", visionChatMaxOutputTokens); err != nil {
		return err
	}
	if err := object.rawField("messages", func(value io.Writer) error {
		if _, err := io.WriteString(value, `[{"role":"user","content":[{"type":"text","text":`); err != nil {
			return err
		}
		if err := writeJSONString(value, prompt); err != nil {
			return err
		}
		if _, err := io.WriteString(value, `},{"type":"image_url","image_url":{"url":`); err != nil {
			return err
		}
		if err := writeMediaInputJSON(value, image, store); err != nil {
			return err
		}
		_, err := io.WriteString(value, `}}]}]`)
		return err
	}); err != nil {
		return err
	}
	return object.close()
}

type visionChatResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		InputTokens      int `json:"input_tokens"`
		OutputTokens     int `json:"output_tokens"`
	} `json:"usage"`
}

func parseVisionChatResponse(raw []byte, configuredModel string) (*VisionResult, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, &Error{Family: FamilyVision, Op: "ground", Kind: KindUpstream,
			Message: "vision provider returned an empty body"}
	}
	var response visionChatResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, &Error{Family: FamilyVision, Op: "ground", Kind: KindUpstream,
			Message: "vision provider returned invalid JSON", Err: err}
	}
	if len(response.Choices) == 0 {
		return nil, &Error{Family: FamilyVision, Op: "ground", Kind: KindUpstream,
			Message: "vision provider response has no choices"}
	}
	text, err := visionChatContentText(response.Choices[0].Message.Content)
	if err != nil {
		return nil, err
	}
	payload, err := extractVisionJSONObject(text)
	if err != nil {
		return nil, &Error{Family: FamilyVision, Op: "answer", Kind: KindUpstream,
			Message: "vision provider did not return a JSON answer", Err: err}
	}
	answer, err := parseVisionAnswer(payload)
	if err != nil {
		return nil, err
	}
	model := firstNonEmpty(response.Model, configuredModel)
	answer.Provider = VisionProviderChat
	answer.Model = model
	answer.Usage = Usage{
		InputTokens:  firstPositive(response.Usage.PromptTokens, response.Usage.InputTokens),
		OutputTokens: firstPositive(response.Usage.CompletionTokens, response.Usage.OutputTokens),
	}
	return answer, nil
}

func visionChatContentText(raw json.RawMessage) (string, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return "", &Error{Family: FamilyVision, Op: "answer", Kind: KindUpstream,
			Message: "vision provider returned no message content"}
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		if strings.TrimSpace(text) == "" {
			return "", &Error{Family: FamilyVision, Op: "answer", Kind: KindUpstream,
				Message: "vision provider returned empty message content"}
		}
		return text, nil
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parts); err != nil {
		return "", &Error{Family: FamilyVision, Op: "answer", Kind: KindUpstream,
			Message: "vision provider message content is neither text nor a content array"}
	}
	var builder strings.Builder
	for _, part := range parts {
		if part.Type == "" || part.Type == "text" {
			builder.WriteString(part.Text)
		}
	}
	if strings.TrimSpace(builder.String()) == "" {
		return "", &Error{Family: FamilyVision, Op: "answer", Kind: KindUpstream,
			Message: "vision provider returned empty message content"}
	}
	return builder.String(), nil
}

// extractVisionJSONObject finds the first complete JSON object in a model
// answer. It tolerates a Markdown code fence and trailing prose; it does not
// invent a missing object.
func extractVisionJSONObject(text string) ([]byte, error) {
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "```") {
		if newline := strings.IndexByte(trimmed, '\n'); newline >= 0 {
			trimmed = trimmed[newline+1:]
		}
		if end := strings.LastIndex(trimmed, "```"); end >= 0 {
			trimmed = trimmed[:end]
		}
		trimmed = strings.TrimSpace(trimmed)
	}
	start := strings.IndexByte(trimmed, '{')
	if start < 0 {
		return nil, fmt.Errorf("answer contains no JSON object")
	}
	decoder := json.NewDecoder(strings.NewReader(trimmed[start:]))
	var payload json.RawMessage
	if err := decoder.Decode(&payload); err != nil {
		return nil, err
	}
	if len(payload) == 0 || payload[0] != '{' {
		return nil, fmt.Errorf("answer did not start with a JSON object")
	}
	return payload, nil
}

type visionAnswerWire struct {
	BBox       json.RawMessage `json:"bbox"`
	Box        json.RawMessage `json:"box"`
	Confidence *float64        `json:"confidence"`
	Labels     []string        `json:"labels"`
	Action     json.RawMessage `json:"action"`
}

func parseVisionAnswer(payload []byte) (*VisionResult, error) {
	var wire visionAnswerWire
	if err := json.Unmarshal(payload, &wire); err != nil {
		return nil, &Error{Family: FamilyVision, Op: "answer", Kind: KindUpstream,
			Message: "vision answer is not a valid object", Err: err}
	}
	action, err := normalizeVisionAction(wire.Action)
	if err != nil {
		return nil, &Error{Family: FamilyVision, Op: "answer", Kind: KindUpstream,
			Message: "vision answer has an invalid action",
			Fields:  []FieldError{{Field: "action", Message: err.Error()}}}
	}
	rawBBox := wire.BBox
	if len(strings.TrimSpace(string(rawBBox))) == 0 || strings.TrimSpace(string(rawBBox)) == "null" {
		rawBBox = wire.Box
	}
	bbox, bboxErr := normalizeBBoxRaw(rawBBox)
	if bboxErr != nil {
		return nil, &Error{Family: FamilyVision, Op: "answer", Kind: KindUpstream,
			Message: "vision answer has an invalid bbox",
			Fields:  []FieldError{{Field: "bbox", Message: bboxErr.Error()}}}
	}
	if wire.Confidence != nil {
		if math.IsNaN(*wire.Confidence) || math.IsInf(*wire.Confidence, 0) || *wire.Confidence < 0 || *wire.Confidence > 1 {
			return nil, &Error{Family: FamilyVision, Op: "answer", Kind: KindUpstream,
				Message: "vision answer has an invalid confidence",
				Fields:  []FieldError{{Field: "confidence", Message: "confidence must be between 0 and 1"}}}
		}
	}
	if len(wire.Labels) > VisionMaxLabels {
		wire.Labels = wire.Labels[:VisionMaxLabels]
	}
	result := &VisionResult{
		BBox: bbox, Action: action, Confidence: wire.Confidence,
		Labels: append([]string(nil), wire.Labels...),
	}
	if wire.Confidence == nil {
		result.Warnings = append(result.Warnings, "provider did not report confidence")
	}
	if fields := ValidateVisionResult(result); len(fields) > 0 {
		return nil, &Error{Family: FamilyVision, Op: "answer", Kind: KindUpstream,
			Message: "vision answer violates the grounding contract", Fields: fields}
	}
	return result, nil
}

func normalizeVisionAction(raw json.RawMessage) (VisionAction, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return VisionAction{}, fmt.Errorf("action is required")
	}
	var wire struct {
		Type       string `json:"type"`
		Button     string `json:"button"`
		ClickCount int    `json:"click_count"`
		Text       string `json:"text"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return VisionAction{}, fmt.Errorf("action is not an object")
	}
	actionType := strings.ToLower(strings.TrimSpace(wire.Type))
	switch actionType {
	case "type":
		actionType = VisionActionTypeText
	case "noop":
		actionType = VisionActionNone
	}
	action := VisionAction{
		Type:       actionType,
		Button:     strings.ToLower(strings.TrimSpace(wire.Button)),
		ClickCount: wire.ClickCount,
		Text:       wire.Text,
	}
	switch actionType {
	case VisionActionClick:
		if action.Button != "" {
			switch action.Button {
			case "left", "right", "middle":
			default:
				return VisionAction{}, fmt.Errorf("button must be left, right or middle")
			}
		}
		if action.ClickCount != 0 && (action.ClickCount < 1 || action.ClickCount > 3) {
			return VisionAction{}, fmt.Errorf("click_count must be between 1 and 3")
		}
	case VisionActionTypeText:
		if len(action.Text) > VisionMaxActionText {
			return VisionAction{}, fmt.Errorf("text exceeds the %d-byte limit", VisionMaxActionText)
		}
	case VisionActionNone:
	default:
		return VisionAction{}, fmt.Errorf("type %q is not supported (click, type_text or none)", wire.Type)
	}
	return action, nil
}
