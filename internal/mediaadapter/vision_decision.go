package mediaadapter

// Decision/Jev grounding path. The System One box question already returns
// normalized top/bottom/left/right plus confidence; this file streams the
// screenshot into that request and converts the answer to the same x/y/w/h
// bbox the vision chat provider returns.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/jixoai/keel/internal/layerfs"
)

// DecisionVisionProvider wraps one configured System One client.
type DecisionVisionProvider struct {
	Client *DecisionClient
	// Store streams a layerfs image reference. It may be nil for data/https
	// references, but a blob input then fails closed.
	Store *layerfs.Store
}

// Ground implements VisionProvider.
func (p *DecisionVisionProvider) Ground(ctx context.Context, req VisionRequest) (*VisionResult, error) {
	if p == nil || p.Client == nil {
		return nil, configError(FamilyVision, "ground", "decision vision provider is not configured")
	}
	outcome, err := p.Client.DecideBox(ctx, req.Image, p.Store, req.Question)
	if err != nil {
		return nil, err
	}
	if outcome == nil {
		return nil, &Error{Family: FamilyVision, Op: "ground", Kind: KindProviderUnavailable,
			Message: "decision provider returned no outcome", Retryable: true}
	}
	raw, ok := outcome.Answers["target"]
	if !ok {
		return nil, &Error{Family: FamilyVision, Op: "answer", Kind: KindUpstream,
			Message: "decision provider returned no target answer"}
	}
	bbox, confidence, err := decisionBoxAnswer(raw)
	if err != nil {
		return nil, &Error{Family: FamilyVision, Op: "answer", Kind: KindUpstream,
			Message: "decision provider returned an invalid box answer",
			Fields:  []FieldError{{Field: "answers.target.box", Message: err.Error()}}}
	}
	return &VisionResult{
		Provider:   VisionProviderDecision,
		Model:      outcome.Model,
		BBox:       bbox,
		Action:     VisionAction{Type: VisionActionNone},
		Confidence: &confidence,
		Usage:      outcome.Usage,
		Warnings:   []string{"decision box provider supplies a location only; choose the action from the task context"},
	}, nil
}

// DecideBox runs one box question with a streamed image. It is the streaming
// counterpart of Decide: the state object carries image_url, the image is
// copied through base64 into the request body, and the same answer contract
// validation applies. Box is TypeSafe-only, so another adapter is a config
// error rather than a silently changed question type.
func (c *DecisionClient) DecideBox(ctx context.Context, image MediaInput, store *layerfs.Store, question string) (outcome *DecisionOutcome, err error) {
	if c == nil {
		return nil, configError(FamilyDecision, "decide", "decision client is not configured")
	}
	question = strings.TrimSpace(question)
	if question == "" {
		return nil, requestError(FamilyDecision, "decide", "question is required",
			[]FieldError{{Field: "question", Message: "a non-empty question is required"}})
	}
	if len(question) > VisionMaxQuestionBytes {
		return nil, requestError(FamilyDecision, "decide",
			fmt.Sprintf("question exceeds the %d-byte limit", VisionMaxQuestionBytes),
			[]FieldError{{Field: "question", Message: "question is too long"}})
	}
	if image.IsZero() {
		return nil, requestError(FamilyDecision, "decide", "image reference is required",
			[]FieldError{{Field: "image_ref", Message: "an image reference is required"}})
	}
	if !containsString(c.descriptor.QuestionTypes, QuestionBox) {
		return nil, configError(FamilyDecision, "decide",
			fmt.Sprintf("adapter %s does not support box questions", c.descriptor.Adapter))
	}
	if !containsString(c.descriptor.InputModalities, "image") {
		return nil, configError(FamilyDecision, "decide",
			fmt.Sprintf("adapter %s does not accept image input", c.descriptor.Adapter))
	}
	mediaBytes := resolvedMediaBytes(image)
	if c.descriptor.MaxMediaBytes > 0 && mediaBytes > c.descriptor.MaxMediaBytes {
		return nil, requestError(FamilyDecision, "decide",
			fmt.Sprintf("image is %d bytes, over the %d-byte media limit", mediaBytes, c.descriptor.MaxMediaBytes),
			[]FieldError{{Field: "image_ref", Message: "image is over the adapter's media limit"}})
	}
	instructions, err := json.Marshal(question)
	if err != nil {
		return nil, requestError(FamilyDecision, "decide", "question could not be encoded", nil)
	}
	questions := map[string]DecisionQuestion{
		"target": {Type: QuestionBox, Instructions: instructions},
	}
	encodedQuestions, err := json.Marshal(questions)
	if err != nil {
		return nil, requestError(FamilyDecision, "decide", "questions could not be encoded", nil)
	}
	model := c.descriptor.Model
	writeBody := func(w io.Writer) error {
		object := newJSONObject(w)
		if err := object.rawField("state", func(value io.Writer) error {
			state := newJSONObject(value)
			if err := state.rawField("image_url", func(imageValue io.Writer) error {
				return writeMediaInputJSON(imageValue, image, store)
			}); err != nil {
				return err
			}
			return state.close()
		}); err != nil {
			return err
		}
		if model != "" {
			if err := object.stringField("model", model); err != nil {
				return err
			}
		}
		if err := object.rawField("questions", func(value io.Writer) error {
			_, err := value.Write(encodedQuestions)
			return err
		}); err != nil {
			return err
		}
		return object.close()
	}
	facts := requestFactsFor([]MediaInput{image}, writeBody)
	defer func() {
		if err != nil {
			err = attachRequestFacts(err, facts)
		}
	}()
	if c.descriptor.MaxBodyBytes > 0 && facts.BodyBytesEstimate > c.descriptor.MaxBodyBytes {
		return c.failure(DefaultDecisionPolicy(), 1, requestError(FamilyDecision, "decide",
			fmt.Sprintf("request body is %d bytes, over the %d-byte body limit", facts.BodyBytesEstimate, c.descriptor.MaxBodyBytes),
			[]FieldError{{Field: "image_ref", Message: "image is over the adapter's body limit"}}))
	}
	body := streamJSONBody(writeBody)
	defer func() { _ = body.Close() }()
	headers := map[string]string{"TypeSafe-Danger-Zone-Images": "true"}
	raw, _, err := c.wire.postStream(ctx, FamilyDecision, "decide", c.endpoint, body, headers)
	if err != nil {
		return c.failure(DefaultDecisionPolicy(), 1, err)
	}
	parsed, parseErr := parseSystemOneResponse(raw)
	if parseErr != nil {
		return c.failure(DefaultDecisionPolicy(), 1, parseErr)
	}
	if fields := validateAnswers(questions, parsed.Answers); len(fields) > 0 {
		return c.failure(DefaultDecisionPolicy(), 1, requestError(FamilyDecision, "answer",
			"provider returned answers that violate the System One contract", fields))
	}
	return &DecisionOutcome{
		Answers:   parsed.Answers,
		Model:     firstNonEmpty(parsed.Model, model),
		Usage:     decisionUsage(parsed, 1),
		Mode:      DecisionModeEnforce,
		RequestID: parsed.ID,
	}, nil
}

func decisionBoxAnswer(raw json.RawMessage) (*VisionBBox, float64, error) {
	var answer struct {
		Box *struct {
			Top    *float64 `json:"top"`
			Bottom *float64 `json:"bottom"`
			Left   *float64 `json:"left"`
			Right  *float64 `json:"right"`
		} `json:"box"`
		Confidence *float64 `json:"confidence"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		return nil, 0, fmt.Errorf("answer is not an object")
	}
	if answer.Box == nil {
		return nil, 0, fmt.Errorf("box is required")
	}
	if answer.Box.Top == nil || answer.Box.Bottom == nil || answer.Box.Left == nil || answer.Box.Right == nil {
		return nil, 0, fmt.Errorf("top/bottom/left/right must all be present")
	}
	if answer.Confidence == nil {
		return nil, 0, fmt.Errorf("confidence is required")
	}
	box := VisionBBox{
		Space: "normalized_0_1",
		X:     normalizeFraction(*answer.Box.Left),
		Y:     normalizeFraction(*answer.Box.Top),
		W:     normalizeFraction(*answer.Box.Right - *answer.Box.Left),
		H:     normalizeFraction(*answer.Box.Bottom - *answer.Box.Top),
	}
	if err := validateBBox(box); err != nil {
		return nil, 0, err
	}
	if *answer.Confidence < 0 || *answer.Confidence > 1 {
		return nil, 0, fmt.Errorf("confidence must be between 0 and 1")
	}
	return &box, *answer.Confidence, nil
}
