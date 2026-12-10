package modelkind

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Capabilities is the kind-specific capability fact sheet of one model. Every
// execution branch reads these values instead of guessing from a model name.
// The interface is closed over the Kind vocabulary: decodeCapabilities is the
// only constructor, so a caller cannot attach text capabilities to an image
// model.
type Capabilities interface {
	Kind() Kind
	Validate() error
}

// Numeric bounds mirror the published schema (schema/models.v2.schema.json).
// The decoder applies them too, so the schema is a strict superset of the
// documents the decoder accepts: an editor that validates locally never saves
// a document the server then refuses for a value the schema already bounded.
const (
	maxTokenLimit         = 100000000
	maxResolutionSide     = 16384
	maxImageOutputs       = 256
	maxVideoSeconds       = 600
	maxDecisionQuestions  = 4096
	maxDecisionOptions    = 4096
	maxEmbeddingDims      = 100000
	maxRerankDocuments    = 1000000
	minSampleRateHz       = 8000
	maxSampleRateHz       = 192000
	maxVideoFPS           = 240
	maxRealtimeChannelsV2 = 2
)

// ReasoningCapability is the unified thinking-level surface of a text model.
// Levels draw from the runtime vocabulary (the same set agentcore accepts), so
// a value outside it can never be interpreted.
type ReasoningCapability struct {
	Levels  []string `json:"levels"`
	Default string   `json:"default,omitempty"`
}

// Resolution is one supported output size.
type Resolution struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// DurationRange is the supported video duration window, inclusive.
type DurationRange struct {
	MinSeconds float64 `json:"minSeconds"`
	MaxSeconds float64 `json:"maxSeconds"`
}

// TextCapabilities is the capability surface of KindText models. Output is
// always text; input may declare image/audio/video/pdf parts.
type TextCapabilities struct {
	Input            []Modality           `json:"input"`
	ContextWindow    int                  `json:"contextWindow,omitempty"`
	MaxOutputTokens  int                  `json:"maxOutputTokens,omitempty"`
	ToolCall         bool                 `json:"toolCall,omitempty"`
	StructuredOutput bool                 `json:"structuredOutput,omitempty"`
	Reasoning        *ReasoningCapability `json:"reasoning,omitempty"`
}

// Kind implements Capabilities.
func (TextCapabilities) Kind() Kind { return KindText }

// Validate checks modality, limit and reasoning-level rules.
func (c TextCapabilities) Validate() error {
	if err := validateModalities("input", c.Input, true); err != nil {
		return err
	}
	if !hasModality(c.Input, ModalityText) {
		return fmt.Errorf("input must include %q", ModalityText)
	}
	if c.ContextWindow < 0 || c.ContextWindow > maxTokenLimit {
		return fmt.Errorf("contextWindow must be between 0 and %d", maxTokenLimit)
	}
	if c.MaxOutputTokens < 0 || c.MaxOutputTokens > maxTokenLimit {
		return fmt.Errorf("maxOutputTokens must be between 0 and %d", maxTokenLimit)
	}
	if c.Reasoning != nil {
		if len(c.Reasoning.Levels) == 0 {
			return fmt.Errorf("reasoning.levels must declare at least one level")
		}
		seen := make(map[string]struct{}, len(c.Reasoning.Levels))
		for i, level := range c.Reasoning.Levels {
			if !validReasoningLevel(level) {
				return fmt.Errorf("reasoning.levels[%d] %q is not a runtime reasoning level (want %s)", i, level, strings.Join(reasoningLevels, "|"))
			}
			if _, duplicate := seen[level]; duplicate {
				return fmt.Errorf("reasoning.levels[%d] %q is duplicated", i, level)
			}
			seen[level] = struct{}{}
		}
		if c.Reasoning.Default != "" {
			if _, ok := seen[c.Reasoning.Default]; !ok {
				return fmt.Errorf("reasoning.default %q is not one of reasoning.levels", c.Reasoning.Default)
			}
		}
	}
	return nil
}

// ImageCapabilities is the capability surface of KindImage models.
type ImageCapabilities struct {
	Input          []Modality   `json:"input"`
	Resolutions    []Resolution `json:"resolutions,omitempty"`
	AspectRatios   []string     `json:"aspectRatios,omitempty"`
	MaxImages      int          `json:"maxImages,omitempty"`
	ReferenceImage bool         `json:"referenceImage,omitempty"`
	OutputFormats  []string     `json:"outputFormats,omitempty"`
	Seed           bool         `json:"seed,omitempty"`
}

// Kind implements Capabilities.
func (ImageCapabilities) Kind() Kind { return KindImage }

// Validate checks image modality, resolution, aspect-ratio and format rules.
func (c ImageCapabilities) Validate() error {
	if err := validateModalities("input", c.Input, true); err != nil {
		return err
	}
	if !hasModality(c.Input, ModalityText) {
		return fmt.Errorf("input must include %q", ModalityText)
	}
	if err := validateResolutions("resolutions", c.Resolutions); err != nil {
		return err
	}
	if err := validateAspectRatios("aspectRatios", c.AspectRatios); err != nil {
		return err
	}
	if c.MaxImages < 0 || c.MaxImages > maxImageOutputs {
		return fmt.Errorf("maxImages must be between 0 and %d", maxImageOutputs)
	}
	if err := validateTokenList("outputFormats", c.OutputFormats, false); err != nil {
		return err
	}
	return nil
}

// VideoCapabilities is the capability surface of KindVideo models. The wire
// job mode (async/sync) is a provider fact and lives on the provider wire.
type VideoCapabilities struct {
	Input          []Modality     `json:"input"`
	Resolutions    []Resolution   `json:"resolutions,omitempty"`
	Durations      *DurationRange `json:"durationsSeconds,omitempty"`
	FPS            []int          `json:"fps,omitempty"`
	ReferenceImage bool           `json:"referenceImage,omitempty"`
	FirstFrame     bool           `json:"firstFrame,omitempty"`
	LastFrame      bool           `json:"lastFrame,omitempty"`
	AudioTrack     bool           `json:"audioTrack,omitempty"`
	OutputFormats  []string       `json:"outputFormats,omitempty"`
}

// Kind implements Capabilities.
func (VideoCapabilities) Kind() Kind { return KindVideo }

// Validate checks video modality, resolution, duration and frame-rate rules.
func (c VideoCapabilities) Validate() error {
	if err := validateModalities("input", c.Input, true); err != nil {
		return err
	}
	if !hasModality(c.Input, ModalityText) {
		return fmt.Errorf("input must include %q", ModalityText)
	}
	if err := validateResolutions("resolutions", c.Resolutions); err != nil {
		return err
	}
	if c.Durations != nil {
		if c.Durations.MinSeconds <= 0 || c.Durations.MaxSeconds <= 0 {
			return fmt.Errorf("durationsSeconds minSeconds and maxSeconds must be positive")
		}
		if c.Durations.MinSeconds > c.Durations.MaxSeconds {
			return fmt.Errorf("durationsSeconds minSeconds must not exceed maxSeconds")
		}
		if c.Durations.MaxSeconds > maxVideoSeconds {
			return fmt.Errorf("durationsSeconds maxSeconds must not exceed %d", maxVideoSeconds)
		}
	}
	seen := make(map[int]struct{}, len(c.FPS))
	for i, fps := range c.FPS {
		if fps <= 0 || fps > maxVideoFPS {
			return fmt.Errorf("fps[%d] %d must be between 1 and %d", i, fps, maxVideoFPS)
		}
		if _, duplicate := seen[fps]; duplicate {
			return fmt.Errorf("fps[%d] %d is duplicated", i, fps)
		}
		seen[fps] = struct{}{}
	}
	if err := validateTokenList("outputFormats", c.OutputFormats, false); err != nil {
		return err
	}
	return nil
}

// RealtimeCapabilities is the capability surface of KindRealtime models.
type RealtimeCapabilities struct {
	Input        []Modality `json:"input"`
	Output       []Modality `json:"output"`
	SampleRates  []int      `json:"sampleRatesHz,omitempty"`
	Channels     *int       `json:"channels,omitempty"`
	Encodings    []string   `json:"encodings,omitempty"`
	VAD          bool       `json:"vad,omitempty"`
	Duplex       bool       `json:"duplex,omitempty"`
	Interruption bool       `json:"interruption,omitempty"`
	TextFallback bool       `json:"textFallback,omitempty"`
	// ToolCall declares that the live channel accepts function/tool calling
	// (for example a realtime endpoint that can run tools mid-call). It is
	// optional: absent means "not declared", false means "declared absent".
	ToolCall bool `json:"toolCall,omitempty"`
}

// Kind implements Capabilities.
func (RealtimeCapabilities) Kind() Kind { return KindRealtime }

// Validate checks duplex modality and audio-format rules.
func (c RealtimeCapabilities) Validate() error {
	if err := validateModalities("input", c.Input, true, ModalityText, ModalityAudio); err != nil {
		return err
	}
	if !hasModality(c.Input, ModalityAudio) {
		return fmt.Errorf("input must include %q", ModalityAudio)
	}
	if err := validateModalities("output", c.Output, true, ModalityText, ModalityAudio); err != nil {
		return err
	}
	if !hasModality(c.Output, ModalityAudio) {
		return fmt.Errorf("output must include %q", ModalityAudio)
	}
	if err := validateSampleRates("sampleRatesHz", c.SampleRates); err != nil {
		return err
	}
	// Channels is a pointer so "not declared" (nil) is distinct from a declared
	// 0: the schema permits only 1..2, and an absent field must not be read as
	// an impossible channel count.
	if c.Channels != nil && (*c.Channels < 1 || *c.Channels > maxRealtimeChannelsV2) {
		return fmt.Errorf("channels %d must be between 1 and %d", *c.Channels, maxRealtimeChannelsV2)
	}
	seen := make(map[string]struct{}, len(c.Encodings))
	for i, encoding := range c.Encodings {
		if !validAudioEncoding(encoding) {
			return fmt.Errorf("encodings[%d] %q is not a known audio encoding (want %s)", i, encoding, strings.Join(audioEncodings, "|"))
		}
		if _, duplicate := seen[encoding]; duplicate {
			return fmt.Errorf("encodings[%d] %q is duplicated", i, encoding)
		}
		seen[encoding] = struct{}{}
	}
	return nil
}

// DecisionCapabilities is the capability surface of KindDecision models.
type DecisionCapabilities struct {
	Input           []Modality `json:"input"`
	MaxQuestions    int        `json:"maxQuestions,omitempty"`
	MaxOptions      int        `json:"maxOptions,omitempty"`
	AllowScores     bool       `json:"allowScores,omitempty"`
	MaxOutputTokens int        `json:"maxOutputTokens,omitempty"`
}

// Kind implements Capabilities.
func (DecisionCapabilities) Kind() Kind { return KindDecision }

// Validate checks decision modality and output-constraint rules.
func (c DecisionCapabilities) Validate() error {
	if err := validateModalities("input", c.Input, true); err != nil {
		return err
	}
	if c.MaxQuestions < 0 || c.MaxQuestions > maxDecisionQuestions {
		return fmt.Errorf("maxQuestions must be between 0 and %d", maxDecisionQuestions)
	}
	if c.MaxOptions < 0 || c.MaxOptions > maxDecisionOptions {
		return fmt.Errorf("maxOptions must be between 0 and %d", maxDecisionOptions)
	}
	if c.MaxOutputTokens < 0 || c.MaxOutputTokens > maxTokenLimit {
		return fmt.Errorf("maxOutputTokens must be between 0 and %d", maxTokenLimit)
	}
	return nil
}

// TTSCapabilities is the capability surface of KindTTS models.
type TTSCapabilities struct {
	Voices     []string `json:"voices,omitempty"`
	Formats    []string `json:"formats,omitempty"`
	SampleRate []int    `json:"sampleRatesHz,omitempty"`
	Languages  []string `json:"languages,omitempty"`
	Streaming  bool     `json:"streaming,omitempty"`
}

// Kind implements Capabilities.
func (TTSCapabilities) Kind() Kind { return KindTTS }

// Validate checks voice, format, sample-rate and language rules.
func (c TTSCapabilities) Validate() error {
	if err := validateNameList("voices", c.Voices); err != nil {
		return err
	}
	if err := validateTokenList("formats", c.Formats, false); err != nil {
		return err
	}
	if err := validateSampleRates("sampleRatesHz", c.SampleRate); err != nil {
		return err
	}
	if err := validateLanguageList("languages", c.Languages); err != nil {
		return err
	}
	return nil
}

// ASRCapabilities is the capability surface of KindASR models.
type ASRCapabilities struct {
	Formats     []string `json:"formats,omitempty"`
	SampleRate  []int    `json:"sampleRatesHz,omitempty"`
	Languages   []string `json:"languages,omitempty"`
	Streaming   bool     `json:"streaming,omitempty"`
	Diarization bool     `json:"diarization,omitempty"`
	Timestamps  bool     `json:"timestamps,omitempty"`
}

// Kind implements Capabilities.
func (ASRCapabilities) Kind() Kind { return KindASR }

// Validate checks format, sample-rate and language rules.
func (c ASRCapabilities) Validate() error {
	if err := validateTokenList("formats", c.Formats, false); err != nil {
		return err
	}
	if err := validateSampleRates("sampleRatesHz", c.SampleRate); err != nil {
		return err
	}
	if err := validateLanguageList("languages", c.Languages); err != nil {
		return err
	}
	return nil
}

// EmbeddingCapabilities is the capability surface of KindEmbedding models.
type EmbeddingCapabilities struct {
	Input          []Modality `json:"input"`
	Dimensions     int        `json:"dimensions"`
	MaxInputTokens int        `json:"maxInputTokens,omitempty"`
}

// Kind implements Capabilities.
func (EmbeddingCapabilities) Kind() Kind { return KindEmbedding }

// Validate checks embedding input and dimension rules.
func (c EmbeddingCapabilities) Validate() error {
	if err := validateModalities("input", c.Input, true); err != nil {
		return err
	}
	if c.Dimensions <= 0 || c.Dimensions > maxEmbeddingDims {
		return fmt.Errorf("dimensions must be a positive integer at most %d", maxEmbeddingDims)
	}
	if c.MaxInputTokens < 0 || c.MaxInputTokens > maxTokenLimit {
		return fmt.Errorf("maxInputTokens must be between 0 and %d", maxTokenLimit)
	}
	return nil
}

// RerankCapabilities is the capability surface of KindRerank models.
type RerankCapabilities struct {
	Input          []Modality `json:"input"`
	MaxDocuments   int        `json:"maxDocuments,omitempty"`
	MaxQueryTokens int        `json:"maxQueryTokens,omitempty"`
	Scores         bool       `json:"scores,omitempty"`
}

// Kind implements Capabilities.
func (RerankCapabilities) Kind() Kind { return KindRerank }

// Validate checks rerank input and bound rules.
func (c RerankCapabilities) Validate() error {
	if err := validateModalities("input", c.Input, true); err != nil {
		return err
	}
	if c.MaxDocuments < 0 || c.MaxDocuments > maxRerankDocuments {
		return fmt.Errorf("maxDocuments must be between 0 and %d", maxRerankDocuments)
	}
	if c.MaxQueryTokens < 0 || c.MaxQueryTokens > maxTokenLimit {
		return fmt.Errorf("maxQueryTokens must be between 0 and %d", maxTokenLimit)
	}
	return nil
}

// reasoningLevels mirrors the runtime's unified thinking-level vocabulary.
// ReasoningLevels publishes it; a test pins it to agentcore's level constants,
// which is the same single source internal/modelcfg's own vocabulary test
// pins, so the two copies can never drift apart.
var reasoningLevels = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}

// ReasoningLevels returns the runtime thinking-level vocabulary in ascending
// order. It is the set a text model's reasoning.levels may draw from.
func ReasoningLevels() []string {
	return append([]string(nil), reasoningLevels...)
}

func validReasoningLevel(value string) bool {
	for _, level := range reasoningLevels {
		if value == level {
			return true
		}
	}
	return false
}

// audioEncodings is the realtime channel vocabulary shared with
// internal/modelprovider's AudioEncodings. AudioEncodings publishes it, and a
// test pins the two sets to each other.
var audioEncodings = []string{"pcm16", "pcm24", "pcm32", "opus", "g711_ulaw", "g711_alaw"}

// AudioEncodings returns the realtime audio-encoding vocabulary in a stable
// order.
func AudioEncodings() []string {
	return append([]string(nil), audioEncodings...)
}

func validAudioEncoding(value string) bool {
	for _, encoding := range audioEncodings {
		if value == encoding {
			return true
		}
	}
	return false
}

var (
	// tokenPattern is the wire token grammar for formats and other closed-ish
	// enumerations whose membership the adapter owns. Shape is checked, not
	// membership, so a provider format this build has not heard of is still a
	// legal token rather than a silent capability.
	tokenPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
	// aspectRatioPattern accepts 1:1, 16:9, 2.35:1.
	aspectRatioPattern = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?:[0-9]+(?:\.[0-9]+)?$`)
	// languagePattern accepts BCP-47-ish tags (zh, zh-CN, en-US).
	languagePattern = regexp.MustCompile(`^[A-Za-z]{2,3}(?:-[A-Za-z0-9]{2,8})*$`)
)

func validateResolutions(field string, values []Resolution) error {
	seen := make(map[Resolution]struct{}, len(values))
	for i, resolution := range values {
		if resolution.Width <= 0 || resolution.Height <= 0 {
			return fmt.Errorf("%s[%d] width and height must be positive integers", field, i)
		}
		if resolution.Width > maxResolutionSide || resolution.Height > maxResolutionSide {
			return fmt.Errorf("%s[%d] width and height must be at most %d", field, i, maxResolutionSide)
		}
		if _, duplicate := seen[resolution]; duplicate {
			return fmt.Errorf("%s[%d] %dx%d is duplicated", field, i, resolution.Width, resolution.Height)
		}
		seen[resolution] = struct{}{}
	}
	return nil
}

func validateAspectRatios(field string, values []string) error {
	seen := make(map[string]struct{}, len(values))
	for i, value := range values {
		if !aspectRatioPattern.MatchString(value) {
			return fmt.Errorf("%s[%d] %q must be a ratio like 16:9", field, i, value)
		}
		if _, duplicate := seen[value]; duplicate {
			return fmt.Errorf("%s[%d] %q is duplicated", field, i, value)
		}
		seen[value] = struct{}{}
	}
	return nil
}

func validateTokenList(field string, values []string, required bool) error {
	if len(values) == 0 {
		if required {
			return fmt.Errorf("%s must declare at least one value", field)
		}
		return nil
	}
	seen := make(map[string]struct{}, len(values))
	for i, value := range values {
		if !tokenPattern.MatchString(value) {
			return fmt.Errorf("%s[%d] %q must be a lowercase token of letters, digits, '.', '_' or '-'", field, i, value)
		}
		if _, duplicate := seen[value]; duplicate {
			return fmt.Errorf("%s[%d] %q is duplicated", field, i, value)
		}
		seen[value] = struct{}{}
	}
	return nil
}

func validateNameList(field string, values []string) error {
	seen := make(map[string]struct{}, len(values))
	for i, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			return fmt.Errorf("%s[%d] must be a non-empty string", field, i)
		}
		if trimmed != value {
			return fmt.Errorf("%s[%d] must not have surrounding whitespace", field, i)
		}
		if strings.ContainsAny(value, "\r\n") {
			return fmt.Errorf("%s[%d] must not contain line breaks", field, i)
		}
		if _, duplicate := seen[value]; duplicate {
			return fmt.Errorf("%s[%d] %q is duplicated", field, i, value)
		}
		seen[value] = struct{}{}
	}
	return nil
}

func validateLanguageList(field string, values []string) error {
	seen := make(map[string]struct{}, len(values))
	for i, value := range values {
		if !languagePattern.MatchString(value) {
			return fmt.Errorf("%s[%d] %q must be a language tag like en or zh-CN", field, i, value)
		}
		if _, duplicate := seen[value]; duplicate {
			return fmt.Errorf("%s[%d] %q is duplicated", field, i, value)
		}
		seen[value] = struct{}{}
	}
	return nil
}

func validateSampleRates(field string, values []int) error {
	seen := make(map[int]struct{}, len(values))
	for i, rate := range values {
		if rate < minSampleRateHz || rate > maxSampleRateHz {
			return fmt.Errorf("%s[%d] %d must be between %d and %d Hz", field, i, rate, minSampleRateHz, maxSampleRateHz)
		}
		if _, duplicate := seen[rate]; duplicate {
			return fmt.Errorf("%s[%d] %d is duplicated", field, i, rate)
		}
		seen[rate] = struct{}{}
	}
	return nil
}

// decodeCapabilities decodes a capability object for kind strictly: a field of
// another kind is an unknown field, not a harmless extra.
func decodeCapabilities(kind Kind, raw json.RawMessage) (Capabilities, error) {
	if len(raw) == 0 || strings.TrimSpace(string(raw)) == "null" {
		return nil, fmt.Errorf("capabilities is required")
	}
	switch kind {
	case KindText:
		var caps TextCapabilities
		if err := decodeStrict(raw, &caps); err != nil {
			return nil, err
		}
		return caps, caps.Validate()
	case KindImage:
		var caps ImageCapabilities
		if err := decodeStrict(raw, &caps); err != nil {
			return nil, err
		}
		return caps, caps.Validate()
	case KindVideo:
		var caps VideoCapabilities
		if err := decodeStrict(raw, &caps); err != nil {
			return nil, err
		}
		return caps, caps.Validate()
	case KindRealtime:
		var caps RealtimeCapabilities
		if err := decodeStrict(raw, &caps); err != nil {
			return nil, err
		}
		return caps, caps.Validate()
	case KindDecision:
		var caps DecisionCapabilities
		if err := decodeStrict(raw, &caps); err != nil {
			return nil, err
		}
		return caps, caps.Validate()
	case KindTTS:
		var caps TTSCapabilities
		if err := decodeStrict(raw, &caps); err != nil {
			return nil, err
		}
		return caps, caps.Validate()
	case KindASR:
		var caps ASRCapabilities
		if err := decodeStrict(raw, &caps); err != nil {
			return nil, err
		}
		return caps, caps.Validate()
	case KindEmbedding:
		var caps EmbeddingCapabilities
		if err := decodeStrict(raw, &caps); err != nil {
			return nil, err
		}
		return caps, caps.Validate()
	case KindRerank:
		var caps RerankCapabilities
		if err := decodeStrict(raw, &caps); err != nil {
			return nil, err
		}
		return caps, caps.Validate()
	default:
		return nil, fmt.Errorf("kind %q has no capability contract", kind)
	}
}
