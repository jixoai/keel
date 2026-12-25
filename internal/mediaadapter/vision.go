package mediaadapter

// Visual grounding (change keel-cu-ownerbot-team, task 4.2a).
//
// A Captain/worker hands the tool a frame/image reference and a natural-language
// question. The adapter resolves the reference to a MediaInput (layerfs blob,
// data URL, https URL or a bounded Desk frame stream), calls one configured
// vision provider, and returns a normalized bbox plus a suggested action. It
// never materializes the image: a layerfs object and a Desk frame are streamed
// through writeMediaInputJSON into the provider request body.
//
// The result's bbox uses the same normalized_0_1 space as Desk's act.target:
//
//	{"kind":"bbox","space":"normalized_0_1","x":0.1,"y":0.2,"w":0.05,"h":0.02}
//
// x/y is the top-left corner and w/h the size, all fractions of the frame.
// Provider answers may arrive as x/y/w/h, x/y/width/height or
// left/top/right/bottom; all are normalized here and invalid answers are
// rejected instead of being repaired into a fabricated box.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strings"
)

var (
	visionDataURLPattern    = regexp.MustCompile(`(?i)data:image/[a-z0-9.+-]+(?:;base64)?,[^\s"'<>]+`)
	visionLongBase64Pattern = regexp.MustCompile(`[A-Za-z0-9+/]{120,}={0,2}`)
)

// Vision provider kinds.
const (
	VisionProviderDecision = "decision"
	VisionProviderChat     = "vision"
)

// Suggested action types. The tool only suggests; Desk act executes and
// verifies.
const (
	VisionActionClick    = "click"
	VisionActionTypeText = "type_text"
	VisionActionNone     = "none"
)

// Input bounds. A question is short natural language; a reference is a URL or
// opaque id, never a payload.
const (
	VisionMaxQuestionBytes = 4096
	VisionMaxActionText    = 4096
	VisionMaxReferenceLen  = 2048
	VisionMaxSnapshotID    = 200
	VisionMaxLabels        = 16
	// visionMaxDataURLBytes bounds an inline image reference by the asset
	// policy, not by the short URL limit: a normal screenshot data URL is
	// larger than 2 KiB. Base64 expands three bytes to four, plus the prefix.
	visionMaxDataURLBytes = DefaultAssetBytes/3*4 + 4096
	// maxDeskFrameBytes is the Desk contract's single-frame ceiling. A
	// caller-supplied `bytes` above it must not widen the stream bound.
	maxDeskFrameBytes = 8 << 20
)

// VisionFrame names the coordinate space the bbox is relative to. Desk's
// observe response reports normalized_space "capture_bounds"; a reference that
// is just an image uses "image".
type VisionFrame struct {
	Width           int    `json:"width,omitempty"`
	Height          int    `json:"height,omitempty"`
	NormalizedSpace string `json:"normalized_space"`
}

// VisionBBox is a normalized rectangle in a frame/image.
type VisionBBox struct {
	Space string  `json:"space"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
}

// VisionTarget is the Desk `act.target` shape a Captain can pass through
// unchanged. It is deliberately a separate field from bbox: the bbox carries
// the grounding fact while target carries the execution envelope.
type VisionTarget struct {
	Kind  string  `json:"kind"`
	Space string  `json:"space"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
}

// DeskTarget converts the bbox into the Desk act target shape.
func (b VisionBBox) DeskTarget() VisionTarget {
	return VisionTarget{Kind: "bbox", Space: b.Space, X: b.X, Y: b.Y, W: b.W, H: b.H}
}

// VisionAction is the suggested next action. Text is only carried for
// type_text when the provider supplied it; the Captain may supply the final
// text.
type VisionAction struct {
	Type       string `json:"type"`
	Button     string `json:"button,omitempty"`
	ClickCount int    `json:"click_count,omitempty"`
	Text       string `json:"text,omitempty"`
}

// VisionResult is one provider answer after normalization. Confidence is a
// pointer because a provider that did not report one must not be given a
// fabricated zero.
type VisionResult struct {
	Provider   string         `json:"provider"`
	Model      string         `json:"model,omitempty"`
	Frame      VisionFrame    `json:"frame"`
	BBox       *VisionBBox    `json:"bbox,omitempty"`
	Action     VisionAction   `json:"action"`
	Confidence *float64       `json:"confidence,omitempty"`
	Labels     []string       `json:"labels,omitempty"`
	Warnings   []string       `json:"warnings,omitempty"`
	Usage      Usage          `json:"usage"`
	Image      MediaInputFact `json:"image"`
}

// VisionRequest is one resolved grounding call.
type VisionRequest struct {
	Image     MediaInput
	ImageFact MediaInputFact
	Question  string
	Frame     VisionFrame
}

// VisionProvider is one configured vision backend.
type VisionProvider interface {
	Ground(ctx context.Context, req VisionRequest) (*VisionResult, error)
}

// DeskFrameInfo is the metadata of one Desk snapshot frame (contract §5.2).
type DeskFrameInfo struct {
	SnapshotID string
	Mime       string
	Width      int
	Height     int
	Bytes      int64
	SHA256     string
}

// DeskFrameSource reads a Desk snapshot frame through the loopback Bearer
// client. OpenFrame returns a streaming body; the caller closes it.
type DeskFrameSource interface {
	Snapshot(ctx context.Context, snapshotID string) (DeskFrameInfo, error)
	OpenFrame(ctx context.Context, snapshotID string) (io.ReadCloser, error)
}

// VisionImageRef is the tool's accepted image reference object. The string
// form is a layerfs/data/https reference resolved by ReferenceResolver. The
// object form additionally accepts a Desk snapshot id; local paths and remote
// URLs are explicitly refused so arbitrary local-file reads and SSRF cannot
// ride this tool.
type VisionImageRef struct {
	Ref        string `json:"ref,omitempty"`
	SnapshotID string `json:"snapshot_id,omitempty"`
	SHA256     string `json:"sha256,omitempty"`
	Mime       string `json:"mime,omitempty"`
	Bytes      int64  `json:"bytes,omitempty"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	Path       string `json:"path,omitempty"`
	URL        string `json:"url,omitempty"`
}

// VisionAdapter resolves tool references and calls one configured provider.
type VisionAdapter struct {
	Provider   VisionProvider
	References *ReferenceResolver
	DeskFrames DeskFrameSource
	MaxBytes   int64
}

// Ground validates one call and returns the provider's normalized answer.
func (a *VisionAdapter) Ground(ctx context.Context, req VisionRequest) (*VisionResult, error) {
	if a == nil || a.Provider == nil {
		return nil, configError(FamilyVision, "ground", "no vision provider is configured")
	}
	question := strings.TrimSpace(req.Question)
	if question == "" {
		return nil, requestError(FamilyVision, "ground", "question is required",
			[]FieldError{{Field: "question", Message: "a non-empty question is required"}})
	}
	if len(question) > VisionMaxQuestionBytes {
		return nil, requestError(FamilyVision, "ground",
			fmt.Sprintf("question exceeds the %d-byte limit", VisionMaxQuestionBytes),
			[]FieldError{{Field: "question", Message: fmt.Sprintf("at most %d bytes", VisionMaxQuestionBytes)}})
	}
	if req.Image.IsZero() {
		return nil, requestError(FamilyVision, "ground", "image reference is required",
			[]FieldError{{Field: "image_ref", Message: "an image reference is required"}})
	}
	if req.Frame.Width < 0 || req.Frame.Height < 0 {
		return nil, requestError(FamilyVision, "ground", "frame dimensions must not be negative",
			[]FieldError{{Field: "frame", Message: "width and height must be positive when supplied"}})
	}
	if req.Frame.Width > 0 && req.Frame.Height == 0 || req.Frame.Height > 0 && req.Frame.Width == 0 {
		return nil, requestError(FamilyVision, "ground", "frame width and height must be supplied together",
			[]FieldError{{Field: "frame", Message: "supply both width and height, or neither"}})
	}
	if req.Frame.NormalizedSpace == "" {
		if req.Image.Stream != nil && req.Image.Stream.Source == "desk_frame" {
			req.Frame.NormalizedSpace = "capture_bounds"
		} else {
			req.Frame.NormalizedSpace = "image"
		}
	}
	req.Question = question

	result, err := guard(FamilyVision, "ground", func() (*VisionResult, error) {
		return a.Provider.Ground(ctx, req)
	})
	if err != nil {
		return nil, visionProviderError(err)
	}
	if result == nil {
		return nil, &Error{
			Family: FamilyVision, Op: "ground", Kind: KindProviderUnavailable,
			Message: "vision provider returned no result", Retryable: true,
		}
	}
	if result.Frame.Width == 0 && result.Frame.Height == 0 {
		result.Frame.Width, result.Frame.Height = req.Frame.Width, req.Frame.Height
	}
	if result.Frame.NormalizedSpace == "" {
		result.Frame.NormalizedSpace = req.Frame.NormalizedSpace
	}
	result.Image = req.ImageFact
	if fields := ValidateVisionResult(result); len(fields) > 0 {
		return nil, &Error{
			Family: FamilyVision, Op: "answer", Kind: KindUpstream,
			Message: "vision provider returned an invalid grounding answer", Fields: fields,
		}
	}
	return result, nil
}

// ResolveImageRef validates one tool reference and returns the streaming input
// the provider wire consumes. A Desk frame is never read here; the stream is
// opened only when the request body is written.
func (a *VisionAdapter) ResolveImageRef(ctx context.Context, ref VisionImageRef, frame VisionFrame) (MediaInput, MediaInputFact, VisionFrame, error) {
	if a == nil {
		return MediaInput{}, MediaInputFact{}, frame, configError(FamilyVision, "resolve", "vision adapter is not configured")
	}
	if strings.TrimSpace(ref.Path) != "" || strings.TrimSpace(ref.URL) != "" {
		return MediaInput{}, MediaInputFact{}, frame, requestError(FamilyVision, "resolve",
			"local paths and remote URLs are not accepted; pass a Desk snapshot_id or a sha256:/data:/https: reference",
			[]FieldError{{Field: "image_ref", Message: "use snapshot_id for a Desk frame or ref for a layerfs/data/https reference"}})
	}
	if strings.TrimSpace(ref.SnapshotID) != "" && strings.TrimSpace(ref.Ref) != "" {
		return MediaInput{}, MediaInputFact{}, frame, requestError(FamilyVision, "resolve",
			"image_ref must name either snapshot_id or ref, not both",
			[]FieldError{{Field: "image_ref", Message: "choose one reference kind"}})
	}
	if strings.TrimSpace(ref.SnapshotID) != "" {
		return a.resolveDeskFrame(ctx, ref, frame)
	}
	reference := strings.TrimSpace(ref.Ref)
	if reference == "" {
		return MediaInput{}, MediaInputFact{}, frame, requestError(FamilyVision, "resolve",
			"image_ref is empty", []FieldError{{Field: "image_ref", Message: "a reference is required"}})
	}
	if !visionReferenceWithinLimit(reference) {
		return MediaInput{}, MediaInputFact{}, frame, requestError(FamilyVision, "resolve",
			"image_ref exceeds the reference size limit",
			[]FieldError{{Field: "image_ref", Message: "reference is too long"}})
	}
	resolver := a.References
	if resolver == nil {
		resolver = &ReferenceResolver{MaxBytes: a.maxBytes()}
	}
	input, err := resolver.Resolve(ctx, FamilyVision, "image_ref", reference)
	if err != nil {
		return MediaInput{}, MediaInputFact{}, frame, err
	}
	if frame.NormalizedSpace == "" {
		frame.NormalizedSpace = "image"
	}
	return input, mediaInputFact(input), frame, nil
}

func (a *VisionAdapter) resolveDeskFrame(ctx context.Context, ref VisionImageRef, frame VisionFrame) (MediaInput, MediaInputFact, VisionFrame, error) {
	snapshotID := strings.TrimSpace(ref.SnapshotID)
	if snapshotID == "." || snapshotID == ".." || len(snapshotID) > VisionMaxSnapshotID || strings.ContainsAny(snapshotID, "\x00\r\n\t/\\") {
		return MediaInput{}, MediaInputFact{}, frame, requestError(FamilyVision, "resolve",
			"snapshot_id is not a valid opaque id",
			[]FieldError{{Field: "image_ref.snapshot_id", Message: "invalid snapshot id"}})
	}
	if a == nil || a.DeskFrames == nil {
		return MediaInput{}, MediaInputFact{}, frame, configError(FamilyVision, "resolve",
			"Desk frame references need a configured Desk loopback client; configure Desk CU pairing or use a sha256:/data:/https: reference")
	}
	// Always read the trusted metadata. Caller-supplied observe fields are
	// assertions checked against it, not a way to skip the Desk read (and thus
	// skip sha256/size validation).
	discovered, err := a.DeskFrames.Snapshot(ctx, snapshotID)
	if err != nil {
		var typed *Error
		if errors.As(err, &typed) {
			return MediaInput{}, MediaInputFact{}, frame, typed
		}
		return MediaInput{}, MediaInputFact{}, frame, &Error{
			Family: FamilyVision, Op: "resolve", Kind: KindUpstream,
			Message: "Desk frame metadata could not be read: " + sanitize(err.Error(), ""), Err: err,
		}
	}
	info := discovered
	info.SnapshotID = snapshotID
	if info.Mime == "" {
		info.Mime = strings.TrimSpace(ref.Mime)
	}
	if info.Bytes <= 0 {
		info.Bytes = ref.Bytes
	}
	if info.Width <= 0 {
		info.Width = ref.Width
	}
	if info.Height <= 0 {
		info.Height = ref.Height
	}
	if info.SHA256 == "" {
		info.SHA256 = strings.TrimSpace(ref.SHA256)
	}
	if supplied := strings.TrimSpace(ref.Mime); supplied != "" && discovered.Mime != "" && !strings.EqualFold(supplied, discovered.Mime) {
		return MediaInput{}, MediaInputFact{}, frame, requestError(FamilyVision, "resolve",
			"snapshot mime does not match the Desk metadata",
			[]FieldError{{Field: "image_ref.mime", Message: "mime mismatch"}})
	}
	if ref.Bytes > 0 && discovered.Bytes > 0 && ref.Bytes != discovered.Bytes {
		return MediaInput{}, MediaInputFact{}, frame, requestError(FamilyVision, "resolve",
			"snapshot bytes do not match the Desk metadata",
			[]FieldError{{Field: "image_ref.bytes", Message: "byte size mismatch"}})
	}
	if ref.Width > 0 && discovered.Width > 0 && ref.Width != discovered.Width {
		return MediaInput{}, MediaInputFact{}, frame, requestError(FamilyVision, "resolve",
			"snapshot width does not match the Desk metadata",
			[]FieldError{{Field: "image_ref.width", Message: "width mismatch"}})
	}
	if ref.Height > 0 && discovered.Height > 0 && ref.Height != discovered.Height {
		return MediaInput{}, MediaInputFact{}, frame, requestError(FamilyVision, "resolve",
			"snapshot height does not match the Desk metadata",
			[]FieldError{{Field: "image_ref.height", Message: "height mismatch"}})
	}
	if supplied := strings.TrimSpace(ref.SHA256); supplied != "" && info.SHA256 != "" && !strings.EqualFold(supplied, info.SHA256) {
		return MediaInput{}, MediaInputFact{}, frame, requestError(FamilyVision, "resolve",
			"snapshot sha256 does not match the Desk metadata",
			[]FieldError{{Field: "image_ref.sha256", Message: "sha256 mismatch"}})
	}
	if frame.Width > 0 && info.Width > 0 && frame.Width != info.Width {
		return MediaInput{}, MediaInputFact{}, frame, requestError(FamilyVision, "resolve",
			"frame width does not match the Desk metadata",
			[]FieldError{{Field: "frame.width", Message: "width mismatch"}})
	}
	if frame.Height > 0 && info.Height > 0 && frame.Height != info.Height {
		return MediaInput{}, MediaInputFact{}, frame, requestError(FamilyVision, "resolve",
			"frame height does not match the Desk metadata",
			[]FieldError{{Field: "frame.height", Message: "height mismatch"}})
	}
	mime := supportedImageMIME(info.Mime)
	if mime == "" {
		return MediaInput{}, MediaInputFact{}, frame, requestError(FamilyVision, "resolve",
			"Desk frame is not a supported image (png, jpeg, gif or webp)",
			[]FieldError{{Field: "image_ref.mime", Message: "unsupported image MIME"}})
	}
	if info.Bytes <= 0 {
		return MediaInput{}, MediaInputFact{}, frame, requestError(FamilyVision, "resolve",
			"Desk frame size is unknown; pass the observe frame bytes or refresh the snapshot",
			[]FieldError{{Field: "image_ref.bytes", Message: "frame byte size is required"}})
	}
	limit := a.maxBytes()
	if limit > maxDeskFrameBytes {
		limit = maxDeskFrameBytes
	}
	if info.Bytes > maxDeskFrameBytes {
		return MediaInput{}, MediaInputFact{}, frame, requestError(FamilyVision, "resolve",
			fmt.Sprintf("Desk frame is %d bytes, over the %d-byte frame limit", info.Bytes, maxDeskFrameBytes),
			[]FieldError{{Field: "image_ref.bytes", Message: "frame is over the Desk frame limit"}})
	}
	if info.Bytes > limit {
		return MediaInput{}, MediaInputFact{}, frame, requestError(FamilyVision, "resolve",
			fmt.Sprintf("Desk frame is %d bytes, over the %d-byte limit", info.Bytes, limit),
			[]FieldError{{Field: "image_ref.bytes", Message: "frame is over the size limit"}})
	}
	if frame.Width <= 0 {
		frame.Width = info.Width
	}
	if frame.Height <= 0 {
		frame.Height = info.Height
	}
	if frame.NormalizedSpace == "" {
		frame.NormalizedSpace = "capture_bounds"
	}
	source := a.DeskFrames
	stream := &StreamReference{
		Source: "desk_frame", Mime: mime, Size: info.Bytes, MaxBytes: limit,
		SHA256: info.SHA256, SnapshotID: snapshotID,
		Open: func() (io.ReadCloser, error) { return source.OpenFrame(ctx, snapshotID) },
	}
	input := MediaInput{Stream: stream}
	return input, mediaInputFact(input), frame, nil
}

func (a *VisionAdapter) maxBytes() int64 {
	if a != nil && a.MaxBytes > 0 {
		return a.MaxBytes
	}
	return DefaultAssetBytes
}

// VisionImageRefOf decodes the tool's string-or-object image_ref. Unknown
// object keys are refused so a misspelled field cannot silently select
// another reference path.
func VisionImageRefOf(raw json.RawMessage) (VisionImageRef, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return VisionImageRef{}, requestError(FamilyVision, "parse", "image_ref is required",
			[]FieldError{{Field: "image_ref", Message: "a reference is required"}})
	}
	if trimmed[0] == '"' {
		var reference string
		if err := json.Unmarshal(trimmed, &reference); err != nil {
			return VisionImageRef{}, requestError(FamilyVision, "parse", "image_ref is not a valid string",
				[]FieldError{{Field: "image_ref", Message: "invalid string"}})
		}
		if !visionReferenceWithinLimit(reference) {
			return VisionImageRef{}, requestError(FamilyVision, "parse",
				"image_ref exceeds the reference size limit",
				[]FieldError{{Field: "image_ref", Message: "reference is too long"}})
		}
		return VisionImageRef{Ref: reference}, nil
	}
	if trimmed[0] != '{' {
		return VisionImageRef{}, requestError(FamilyVision, "parse",
			"image_ref must be a string or an object",
			[]FieldError{{Field: "image_ref", Message: "expected a string or object"}})
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	var ref VisionImageRef
	if err := decoder.Decode(&ref); err != nil {
		return VisionImageRef{}, requestError(FamilyVision, "parse",
			"image_ref object has an unknown or invalid field: "+err.Error(),
			[]FieldError{{Field: "image_ref", Message: "invalid reference object"}})
	}
	if !visionReferenceWithinLimit(ref.Ref) || len(trimmed) > visionMaxDataURLBytes+4096 {
		return VisionImageRef{}, requestError(FamilyVision, "parse",
			"image_ref exceeds the reference size limit",
			[]FieldError{{Field: "image_ref", Message: "reference is too long"}})
	}
	return ref, nil
}

// visionReferenceWithinLimit applies the short URL bound to normal references
// and the asset bound (base64-expanded) to an inline data URL.
func visionReferenceWithinLimit(reference string) bool {
	if len(reference) <= VisionMaxReferenceLen {
		return true
	}
	return hasPrefixFold(reference, "data:") && len(reference) <= visionMaxDataURLBytes
}

// resolvedMediaBytes is the decoded byte size when it is known without
// fetching (layerfs blob, Desk stream or validated data URL).
func resolvedMediaBytes(input MediaInput) int64 {
	switch {
	case input.Blob != nil:
		return input.Blob.Size
	case input.Stream != nil:
		return input.Stream.Size
	case input.DataBytes > 0:
		return input.DataBytes
	default:
		return 0
	}
}

// ValidateVisionResult enforces the answer contract. It never repairs an
// answer: a missing edge, an inverted rectangle, an out-of-range coordinate or
// an unknown action is a caller-visible contract error.
func ValidateVisionResult(result *VisionResult) []FieldError {
	if result == nil {
		return []FieldError{{Field: "result", Message: "result is required"}}
	}
	var fields []FieldError
	add := func(field, message string) {
		fields = append(fields, FieldError{Field: field, Message: message})
	}
	actionType := strings.ToLower(strings.TrimSpace(result.Action.Type))
	switch actionType {
	case VisionActionClick:
		if result.Action.Button != "" {
			switch strings.ToLower(result.Action.Button) {
			case "left", "right", "middle":
			default:
				add("action.button", "button must be left, right or middle")
			}
		}
		if result.Action.ClickCount < 0 || result.Action.ClickCount > 3 {
			add("action.click_count", "click_count must be between 1 and 3 when supplied")
		}
	case VisionActionTypeText:
		if len(result.Action.Text) > VisionMaxActionText {
			add("action.text", fmt.Sprintf("text exceeds the %d-byte limit", VisionMaxActionText))
		}
	case VisionActionNone:
		// No bbox is legal for "none".
	default:
		add("action.type", fmt.Sprintf("action type %q is not supported (click, type_text or none)", result.Action.Type))
	}
	if result.BBox == nil {
		if actionType != VisionActionNone {
			add("bbox", "a bbox is required unless the action is none")
		}
	} else {
		if result.BBox.Space == "" {
			result.BBox.Space = "normalized_0_1"
		}
		if err := validateBBox(*result.BBox); err != nil {
			add("bbox", err.Error())
		}
	}
	if result.Confidence != nil {
		if math.IsNaN(*result.Confidence) || math.IsInf(*result.Confidence, 0) || *result.Confidence < 0 || *result.Confidence > 1 {
			add("confidence", "confidence must be between 0 and 1")
		}
	}
	if len(result.Labels) > VisionMaxLabels {
		add("labels", fmt.Sprintf("at most %d labels are accepted", VisionMaxLabels))
	}
	sort.SliceStable(fields, func(i, j int) bool { return fields[i].Field < fields[j].Field })
	return fields
}

func validateBBox(box VisionBBox) error {
	if box.Space == "" {
		box.Space = "normalized_0_1"
	}
	if box.Space != "normalized_0_1" {
		return fmt.Errorf("bbox space must be normalized_0_1")
	}
	values := []float64{box.X, box.Y, box.W, box.H}
	for _, value := range values {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return fmt.Errorf("bbox coordinates must be finite numbers")
		}
	}
	if box.X < 0 || box.X > 1 || box.Y < 0 || box.Y > 1 {
		return fmt.Errorf("bbox origin must be between 0 and 1")
	}
	if box.W <= 0 || box.H <= 0 {
		return fmt.Errorf("bbox must be a non-degenerate rectangle (w > 0 and h > 0)")
	}
	if box.W > 1 || box.H > 1 {
		return fmt.Errorf("bbox size must not exceed the frame")
	}
	if box.X+box.W > 1+1e-9 || box.Y+box.H > 1+1e-9 {
		return fmt.Errorf("bbox must lie inside the frame (x+w <= 1 and y+h <= 1)")
	}
	return nil
}

// visionProviderError normalizes a provider/transport failure into the vision
// family while preserving the kind, status and retryable fact. It never
// includes a credential.
func visionProviderError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return &Error{Family: FamilyVision, Op: "ground", Kind: KindCancelled,
			Message: "vision request was cancelled"}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{Family: FamilyVision, Op: "ground", Kind: KindTimeout,
			Message: "vision request timed out", Retryable: true}
	}
	var typed *Error
	if errors.As(err, &typed) {
		copied := *typed
		copied.Family = FamilyVision
		if copied.Op == "" {
			copied.Op = "ground"
		}
		copied.Message = sanitizeVisionMessage(copied.Message)
		copied.Fields = sanitizeVisionFields(copied.Fields)
		return &copied
	}
	wrapped := providerError(FamilyVision, "ground", err)
	copied := *wrapped
	copied.Message = sanitizeVisionMessage(copied.Message)
	copied.Fields = sanitizeVisionFields(copied.Fields)
	return &copied
}

func sanitizeVisionFields(fields []FieldError) []FieldError {
	if len(fields) == 0 {
		return fields
	}
	out := make([]FieldError, len(fields))
	for index, field := range fields {
		out[index] = FieldError{Field: field.Field, Message: sanitizeVisionMessage(field.Message)}
	}
	return out
}

// sanitizeVisionMessage removes inline image payloads an upstream error body
// may echo. The generic sanitizer only knows the credential; a Provider error
// can otherwise return the first 512 bytes of a data URL.
func sanitizeVisionMessage(message string) string {
	message = visionDataURLPattern.ReplaceAllString(message, "[redacted-image]")
	message = visionLongBase64Pattern.ReplaceAllString(message, "[redacted-base64]")
	return sanitize(message, "")
}

// normalizeBBoxRaw accepts the bbox shapes providers actually return.
func normalizeBBoxRaw(raw json.RawMessage) (*VisionBBox, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	var wire struct {
		X      *float64 `json:"x"`
		Y      *float64 `json:"y"`
		W      *float64 `json:"w"`
		H      *float64 `json:"h"`
		Width  *float64 `json:"width"`
		Height *float64 `json:"height"`
		Left   *float64 `json:"left"`
		Top    *float64 `json:"top"`
		Right  *float64 `json:"right"`
		Bottom *float64 `json:"bottom"`
		Space  string   `json:"space,omitempty"`
	}
	if err := json.Unmarshal(trimmed, &wire); err != nil {
		return nil, fmt.Errorf("bbox is not an object")
	}
	box := VisionBBox{Space: "normalized_0_1"}
	switch {
	case wire.Left != nil || wire.Top != nil || wire.Right != nil || wire.Bottom != nil:
		if wire.Left == nil || wire.Top == nil || wire.Right == nil || wire.Bottom == nil {
			return nil, fmt.Errorf("bbox left/top/right/bottom must all be present")
		}
		box.X, box.Y = *wire.Left, *wire.Top
		box.W, box.H = *wire.Right-*wire.Left, *wire.Bottom-*wire.Top
	case wire.X != nil && wire.Y != nil && (wire.W != nil || wire.Width != nil) && (wire.H != nil || wire.Height != nil):
		box.X, box.Y = *wire.X, *wire.Y
		if wire.W != nil {
			box.W = *wire.W
		} else {
			box.W = *wire.Width
		}
		if wire.H != nil {
			box.H = *wire.H
		} else {
			box.H = *wire.Height
		}
	default:
		return nil, fmt.Errorf("bbox must carry x/y/w/h or left/top/right/bottom")
	}
	if wire.Space != "" && wire.Space != "normalized_0_1" && wire.Space != "capture_bounds" {
		return nil, fmt.Errorf("bbox space %q is not normalized_0_1", wire.Space)
	}
	box.X, box.Y, box.W, box.H = normalizeFraction(box.X), normalizeFraction(box.Y), normalizeFraction(box.W), normalizeFraction(box.H)
	if err := validateBBox(box); err != nil {
		return nil, err
	}
	return &box, nil
}

// normalizeFraction rounds a normalized coordinate to nanounits so an edge
// subtraction (right-left) does not return 0.30000000000000004 in a tool result.
func normalizeFraction(value float64) float64 {
	return math.Round(value*1e9) / 1e9
}
