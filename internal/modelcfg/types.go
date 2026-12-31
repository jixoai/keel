package modelcfg

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// This file defines the data contract of the provider/model configuration
// layer. Provider Config describes how to reach an endpoint; Model Config
// describes what a model can do. Identity is always the pair (providerId,
// modelId): a bare model id is never routed by name guessing.
//
// All types here are pure data. Parsing, validation and resolution live in the
// other files of this package; nothing here performs IO.

// API protocol identifiers. These are the only wire protocols v1 understands.
//
// APITypeDemo is the in-process demo protocol (see demo.go): the provider has
// no endpoint and no credential, and the driver answers from compiled-in data.
// It is a distinct protocol rather than an OpenAI-compatible endpoint with a
// fake base URL, because a fake URL would be dialed the day someone forgets the
// driver branch, and a protocol token makes every switch handle it explicitly.
const (
	APITypeOpenAIChatCompletions = "openai-chat-completions"
	APITypeOpenAIResponses       = "openai-responses"
	APITypeAnthropicMessages     = "anthropic-messages"
	APITypeDemo                  = "demo"
)

// Access type identifiers. v1 supports a single access mechanism: an API key
// referenced by environment variable name or by a tenant secret reference.
//
// AccessTypeNone declares a provider that needs no credential at all. It exists
// for the in-process demo provider (see demo.go) and for a local endpoint that
// genuinely authenticates nobody. It is not a "missing credential" state: a
// provider declaring it is complete without one, and every credential lookup
// resolves it to the empty key instead of asking the environment.
const (
	AccessTypeAPIKey = "api-key"
	AccessTypeNone   = "none"
)

// CredentialFree reports whether an access declaration carries no credential to
// resolve. an empty type is NOT free: an absent access block is an incomplete
// provider, exactly as before.
func (a Access) CredentialFree() bool {
	return strings.EqualFold(strings.TrimSpace(a.Type), AccessTypeNone)
}

// Provider type identifiers. A provider's type names its capability family and
// therefore the session surface its models open. The vocabulary is deliberately
// open (a plugin may declare a family this package has never heard of): the
// resolver accepts any token-shaped type and floors an unrecognized family to
// the generic surface instead of pretending it is an llm.
const (
	ProviderTypeLLM      = "llm"
	ProviderTypeRealtime = "realtime"
	ProviderTypeImage    = "image"
	ProviderTypeVideo    = "video"
	ProviderTypeTTS      = "tts"
	ProviderTypeSTT      = "stt"
	ProviderTypeDecision = "decision"
	ProviderTypeGeneric  = "generic"
)

// Surface kind identifiers. A surface is the session panel a model opens
// (text conversation, live voice, image gallery, ...). The client registry
// (web/src/surfaces/registry.ts) reads surfaceKind/providerType from these
// views; TTS and STT share the speech surface but stay distinct provider types
// so the right workbench opens.
const (
	SurfaceKindLLM      = "llm"
	SurfaceKindRealtime = "realtime"
	SurfaceKindImage    = "image"
	SurfaceKindVideo    = "video"
	SurfaceKindSpeech   = "speech"
	SurfaceKindGeneric  = "generic"
)

// normalizeProviderType returns the provider family token, defaulting an absent
// type to llm so every document that predates provider types keeps resolving
// exactly as before.
func normalizeProviderType(value string) string {
	if token := strings.ToLower(strings.TrimSpace(value)); token != "" {
		return token
	}
	return ProviderTypeLLM
}

// SurfaceKindForType maps a provider family onto the session surface its models
// open. Only the families with a dedicated panel are mapped: everything else
// (including an explicit "generic") resolves to the generic surface, which the
// client renders as the no-dedicated-panel conversation with a reason.
func SurfaceKindForType(providerType string) string {
	switch normalizeProviderType(providerType) {
	case ProviderTypeLLM:
		return SurfaceKindLLM
	case ProviderTypeRealtime:
		return SurfaceKindRealtime
	case ProviderTypeImage:
		return SurfaceKindImage
	case ProviderTypeVideo:
		return SurfaceKindVideo
	case ProviderTypeTTS, ProviderTypeSTT:
		return SurfaceKindSpeech
	default:
		return SurfaceKindGeneric
	}
}

// Visibility values. An empty visibility defaults to visible. A hidden
// provider is not part of the resolved configuration at all: it is not
// executable, not selectable, and its identity never appears in a diagnostic
// (see buildResolution).
const (
	VisibilityVisible = "visible"
	VisibilityHidden  = "hidden"
)

// reasoningLevels is the runtime's unified thinking-level vocabulary, in
// ascending order. It is the single set a model's reasoningLevel.values may
// draw from: the execution layer maps these strings onto driver dialects, so a
// value outside the set cannot be interpreted and the model is not executable.
// TestReasoningLevelsMatchAgentcore pins the set against agentcore's level
// constants, so the two can never drift apart.
var reasoningLevels = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}

// validReasoningLevel reports whether value is in the unified vocabulary.
func validReasoningLevel(value string) bool {
	for _, level := range reasoningLevels {
		if value == level {
			return true
		}
	}
	return false
}

// API describes the wire protocol, endpoint and static headers of a provider.
// Headers are static, non-secret values (for example an API-version header);
// credentials belong to Access.
//
// Wire is the media-family transport selector. It is absent on every provider
// that predates it, and an absent value is the existing behaviour: the image
// family speaks the synchronous OpenAI-images wire, the video family the
// OpenAI videos job wire. APITypeTaskJob names the asynchronous task-job wire
// (submit -> GET /tasks/{id} -> result URL) an APIMart-derived gateway needs.
// It is a family-level fact, not a chat protocol: a provider declaring it must
// be an image or video provider.
type API struct {
	Type    string            `json:"type"`
	BaseURL string            `json:"baseUrl"`
	Headers map[string]string `json:"headers,omitempty"`
	Wire    string            `json:"wire,omitempty"`
}

// MediaWireTaskJob is the media wire token for the asynchronous task-job
// transport (submit -> shared /tasks/{id} poll -> result URL). It is a value of
// API.Wire, not of API.Type: the submit endpoints are still the OpenAI-shaped
// image/video generation paths.
const MediaWireTaskJob = "task-job"

// isMediaFamily reports whether a provider family is one the media wires serve.
// A wire token names a transport for image/video; declaring it on another
// family is a configuration error (the chat driver would never read it).
func isMediaFamily(providerType string) bool {
	switch normalizeProviderType(providerType) {
	case ProviderTypeImage, ProviderTypeVideo:
		return true
	default:
		return false
	}
}

// Access references a credential. Env is an environment variable *name*; Ref
// is a tenant secret reference (the legacy apiKeyRef). Neither field may ever
// contain a credential value.
type Access struct {
	Type string `json:"type"`          // "api-key"
	Env  string `json:"env,omitempty"` // env var name only; never a secret value
	Ref  string `json:"ref,omitempty"` // tenant secret reference (apiKeyRef)
}

// MediaIn describes which input modalities a model accepts.
type MediaIn struct {
	Text  bool `json:"text"`
	Image bool `json:"image"`
	Video bool `json:"video"`
	Audio bool `json:"audio"`
	PDF   bool `json:"pdf"`
}

// MediaOut describes which output modalities a model produces. A text model
// declares text; a realtime model declares text and audio (transcripts plus the
// live voice stream); media models may declare image, video or audio alone.
type MediaOut struct {
	Text  bool `json:"text"`
	Image bool `json:"image"`
	Video bool `json:"video"`
	Audio bool `json:"audio"`
}

// Properties is the complete capability fact sheet of a model. Execution
// branches (chat, compaction, subagents, idle work) must read these values
// instead of hard-coding capability by model name.
type Properties struct {
	ContextWindow            int      `json:"contextWindow"`
	InputFormat              MediaIn  `json:"inputFormat"`
	OutputFormat             MediaOut `json:"outputFormat"`
	SupportsToolCall         bool     `json:"supportsToolCall"`
	SupportsJSONSchemaOutput bool     `json:"supportsJsonSchemaOutput"`
	SupportsNativeWebSearch  bool     `json:"supportsNativeWebSearch"`
}

// OptionSpecs is the complete option vocabulary of a model. Values is ordered
// and non-empty for executable models; Map is a closed set of request-body
// patch templates (no expressions in v1).
type OptionSpecs struct {
	ReasoningLevel  EnumSpec  `json:"reasoningLevel"`
	MaxOutputTokens LimitSpec `json:"maxOutputTokens"`
}

// Pricing is the model's list price, per one million tokens, as a product fact
// for display and estimates only. It is deliberately NOT part of
// modelprovider.ModelDescriptor (that contract states that pricing belongs to
// the contract side), and the runtime never sends it upstream: a request patch
// carrying a price would be a bug.
//
// Money values are pointers so "no price declared" stays distinguishable from
// "$0": a provider that publishes a free tier declares Free or the zeros, while
// a model nobody priced has no pricing block at all. Currency is an ISO-4217
// code; an absent currency renders as a bare number (the client never invents a
// symbol) and the document never gains one.
type Pricing struct {
	Currency   string   `json:"currency,omitempty"`
	Input      *float64 `json:"input,omitempty"`
	Output     *float64 `json:"output,omitempty"`
	CacheRead  *float64 `json:"cacheRead,omitempty"`
	CacheWrite *float64 `json:"cacheWrite,omitempty"`
	// Free is the explicit free/zero marker: the provider publishes the model
	// at no charge (a local model, a free tier), which a bare $0/1M line would
	// understate. It never changes execution.
	Free bool `json:"free,omitempty"`
	// Notes is a short human note (a discount window, "off-peak", a source
	// URL): at most 200 runes, no line breaks. It is display-only and never
	// used for metering.
	Notes string `json:"notes,omitempty"`
	// Unit is the price denominator. It is optional for legacy flat price
	// blocks; the models-json snapshot shape carries "per_1m_tokens".
	Unit string `json:"unit,omitempty"`
	// Baseline is the models-json baseline price line (the legacy flat fields
	// above mirror its input/output/cacheRead/cacheWrite values when present).
	// Nil means neither the flat fields nor the snapshot declared a base price.
	Baseline *PriceLine `json:"baseline,omitempty"`
	// Tiers are context-size overrides, ascending by MinContextTokens. A tier
	// applies at or above its threshold; omitted fields fall back to the next
	// lower tier and finally to Baseline.
	Tiers []PriceTier `json:"tiers,omitempty"`
	// Source names the upstream that supplied the baseline (models-json
	// provenance). It stays absent when no baseline price was published.
	Source string `json:"source,omitempty"`
	// Raw keeps the unmodified upstream pricing objects (provenance and
	// non-token facets such as per-image, per-request or time-window prices).
	Raw map[string]any `json:"raw,omitempty"`
}

// PriceLine is one token-denominated price line, in the block's currency and
// unit. A nil field is unspecified, never zero: a missing upstream price stays
// absent rather than being invented.
type PriceLine struct {
	Input       *float64 `json:"input,omitempty"`
	Output      *float64 `json:"output,omitempty"`
	CacheRead   *float64 `json:"cacheRead,omitempty"`
	CacheWrite  *float64 `json:"cacheWrite,omitempty"`
	Reasoning   *float64 `json:"reasoning,omitempty"`
	InputAudio  *float64 `json:"inputAudio,omitempty"`
	OutputAudio *float64 `json:"outputAudio,omitempty"`
}

// PriceTier is one context-size price step in the models-json shape. The tier
// applies when the request context is at or above MinContextTokens; choose the
// highest applicable tier, then fall back field-by-field to lower tiers and the
// baseline line for omitted fields.
type PriceTier struct {
	MinContextTokens int       `json:"minContextTokens"`
	Baseline         PriceLine `json:"baseline"`
	Source           string    `json:"source,omitempty"`
}

// EnumSpec maps each allowed value to a JSON Merge Patch template. Every value
// in Values must have an entry in Map for a model to be executable.
type EnumSpec struct {
	Values []string                  `json:"values"`
	Map    map[string]map[string]any `json:"map"`
}

// LimitSpec describes the maximum output token budget and an optional patch
// template. The default template is stored under the empty key (""); "*" is
// accepted as an equivalent wildcard key. Both are applied in that order when
// present.
type LimitSpec struct {
	Max int                       `json:"max"`
	Map map[string]map[string]any `json:"map"`
}

// ProviderConfig is one provider entry. ModelIDs lists the provider's member
// models in display order. Visibility is "visible" (default) or "hidden". Type
// is the provider family (llm/realtime/image/video/tts/stt, or a plugin family
// this package does not know); absent means llm, so a document written before
// provider types existed resolves unchanged.
type ProviderConfig struct {
	ID         string   `json:"id"`
	Name       string   `json:"name,omitempty"`
	Type       string   `json:"type,omitempty"` // provider family; empty = llm
	API        API      `json:"api"`
	Access     Access   `json:"access"`
	ModelIDs   []string `json:"modelIds,omitempty"`
	Visibility string   `json:"visibility,omitempty"` // "visible"|"hidden"
	// Taxonomy is the optional classification claim (issue #372): one of the
	// seven provider kinds plus zero or more first-class subcategories. Absent
	// means "derive from Type", which is what every document written before the
	// taxonomy existed does. A declared kind that contradicts Type is reported
	// as an issue, never as a completeness defect: the wire family still
	// executes.
	Taxonomy *TaxonomyDeclaration `json:"taxonomy,omitempty"`
	// Decision carries the decision-family configuration (System One adapter
	// and an optional saved binding). It is absent on every other family; a
	// provider whose effective model family is decision without it cannot be
	// executed by the decision adapter.
	Decision *DecisionProviderConfig `json:"decision,omitempty"`
	// Logo is the reader-uploaded provider mark (issue #145/#161). It is a
	// presentation reference only: the settings write path proves the blob is
	// this tenant's complete raster upload before storing the document. An
	// absent logo keeps the builtin vendor mark.
	Logo *ProviderLogoConfig `json:"logo,omitempty"`
}

// ProviderLogoConfig is the only accepted custom-logo shape: {"fileId":"..."}.
// Custom UnmarshalJSON keeps the nested object strict (the surrounding
// provider decode already disallows unknown fields); a retired text/pattern
// recipe is refused instead of silently accepted.
type ProviderLogoConfig struct {
	FileID string `json:"fileId"`
}

func (l *ProviderLogoConfig) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		*l = ProviderLogoConfig{}
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	var wire struct {
		FileID string `json:"fileId"`
	}
	if err := dec.Decode(&wire); err != nil {
		return fmt.Errorf(`logo must be {"fileId":"<uuid>"}: %w`, err)
	}
	if err := dec.Decode(new(struct{})); err != io.EOF {
		return errors.New("logo must be one JSON object")
	}
	l.FileID = strings.TrimSpace(wire.FileID)
	if l.FileID == "" {
		return errors.New(`logo must be {"fileId":"<uuid>"}`)
	}
	return nil
}

// DecisionProviderConfig is the decision family's provider-level slice. The
// adapter names the System One backend (typesafe|cloudflare|openrouter|openjev);
// it is deliberately not inferred from the provider id or host. Binding is the
// saved decision binding this provider answers: the settings write path runs
// the mediaadapter Preflight over it, so an unsupported question type or an
// over-limit rubric is refused before it can reach a run. No answer is ever
// stored or synthesized here.
type DecisionProviderConfig struct {
	Adapter         string                 `json:"adapter,omitempty"`
	ProtocolVersion string                 `json:"protocolVersion,omitempty"`
	Binding         *DecisionBindingConfig `json:"binding,omitempty"`
}

// DecisionBindingConfig is one saved System One binding. State and Questions
// are raw JSON because the decision adapter owns their shape; this package
// only guarantees they are valid JSON. Mode/FailPolicy/Threshold are the
// decision policy fields the spec exposes (no temperature/tools/stream/max
// tokens).
type DecisionBindingConfig struct {
	State      json.RawMessage `json:"state,omitempty"`
	Questions  json.RawMessage `json:"questions,omitempty"`
	Mode       string          `json:"mode,omitempty"`
	FailPolicy string          `json:"failPolicy,omitempty"`
	Threshold  *float64        `json:"threshold,omitempty"`
}

// ModelConfig is a sparse model configuration. It is the shape carried by
// every rule and by a tenant's per-model overrides: absent fields inherit,
// explicit null clears, and concrete values replace.
//
// ProviderType overrides the provider's family for this one model. It exists
// because one provider can serve several families (an aggregator gateway sells
// text and image models behind one endpoint; the built-in demo provider declares
// one model per family). Absent means "inherit the provider's family", so every
// existing document resolves exactly as before.
type ModelConfig struct {
	Enabled      *bool        `json:"enabled,omitempty"`
	ProviderType string       `json:"providerType,omitempty"`
	Properties   *Properties  `json:"properties,omitempty"`
	Options      *OptionSpecs `json:"options,omitempty"`
	// Taxonomy is the optional per-model classification claim (issue #372).
	// It is the finer fact when one provider serves several kinds (an
	// aggregator selling text and image models, the multi-family demo
	// provider): the provider declares its own taxonomy and a model declares
	// the subcategory it actually implements. Absent means "inherit the
	// provider's".
	Taxonomy *TaxonomyDeclaration `json:"taxonomy,omitempty"`
	// Pricing is display/metering metadata, never an execution fact: a model
	// without it is executable, and the value never reaches a request patch.
	Pricing *Pricing `json:"pricing,omitempty"`
}

// Selection names a model identity. It deliberately carries no endpoint,
// capability or credential data: those are resolved from configuration.
// providerType and surfaceKind are client-supplied UI hints (the picker records
// which panel a demo or newly registered provider opens); resolution never
// routes on them, and an absent hint is the normal case.
type Selection struct {
	ProviderID     string `json:"providerId,omitempty"`
	ModelID        string `json:"modelId"`
	ReasoningLevel string `json:"reasoningLevel,omitempty"`
	ProviderType   string `json:"providerType,omitempty"`
	SurfaceKind    string `json:"surfaceKind,omitempty"`
	// BotID and TeamBotID are the input fact's execution binding (change
	// keel-bot-identity-access, A4.2b3a): they name the configured Bot
	// (standard mode) or TeamBot (team mode) that answers this input. They never
	// select a model — the resolver reads them for the prompt and tool surface —
	// and a tenant document must not carry them (see SelectionScopeDocument).
	// The retired agentId/teamId spellings are unknown keys, so an old client is
	// refused at the edge instead of silently selecting nothing.
	BotID     string `json:"botId,omitempty"`
	TeamBotID string `json:"teamBotId,omitempty"`
	// NativeWebSearch is the per-selection provider-native web search switch
	// (issue #761). Nil inherits the tenant default; true requires a model that
	// declares support and fails closed otherwise; false disables the wire's
	// native search construct for this selection.
	NativeWebSearch *bool `json:"nativeWebSearch,omitempty"`
}

// Issue is one configuration problem tied to a dotted field path.
type Issue struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ModelView is the resolved view of one model. It is present in Settings even
// when incomplete or disabled; Enabled reports the configured enabled flag
// (default true), Executable reports completeness, and Selectable reports
// "may be chosen as a session model": completeness + enabled + a usable
// provider + a family a client can open a session surface for. A decision model
// is executable but never selectable — it is a capability endpoint
// (/v1/decisions/ask), not a conversation — and it keeps an issue saying so.
// Baseline reports that no rule named this model: its facts were patched in by
// wildcard/baseline rules, so they are a heuristic about the model rather than
// a declaration about it (servicehost therefore does not hand a
// baseline-derived context window to the compaction path).
type ModelView struct {
	ProviderID string `json:"providerId"`
	ModelID    string `json:"modelId"`
	// ProviderType is the provider family (llm/realtime/image/video/tts/stt or
	// a plugin family) and SurfaceKind the session panel it opens. Both are
	// always present: a legacy document without a provider type reads as
	// llm/llm, never as "unknown".
	ProviderType string      `json:"providerType"`
	SurfaceKind  string      `json:"surfaceKind"`
	API          API         `json:"api"`
	Properties   Properties  `json:"properties"`
	Options      OptionSpecs `json:"options"`
	// Taxonomy is the model's resolved position in the seven-kind provider
	// taxonomy (issue #372). A resolved view always carries it; a family outside
	// the taxonomy carries kind "" with source "unclassified", never a guessed
	// kind. An absent block (a view assembled by hand that classified nothing)
	// reads the same way — no kind — so a client has one question to ask:
	// "is taxonomy.kind present and non-empty?".
	Taxonomy *Taxonomy `json:"taxonomy,omitempty"`
	// Pricing is the model's declared price list (per 1M tokens) for display
	// and estimates. Absent means "未声明"; it never affects executability.
	Pricing    *Pricing `json:"pricing,omitempty"`
	Enabled    bool     `json:"enabled"`
	Executable bool     `json:"executable"`
	Selectable bool     `json:"selectable"`
	Baseline   bool     `json:"baseline"`
	Issues     []Issue  `json:"issues,omitempty"`
}

// ProviderView is the resolved view of one provider. Models contains every
// resolved member model (including incomplete/disabled ones). Executable
// reports that the provider itself is complete enough to be used; Selectable
// reports that it is visible and has at least one selectable model. Hidden
// providers are not resolved at all, so they appear in no view.
//
// Decision is the decision-family configuration the media wiring validates. It
// is deliberately excluded from the JSON projection: the binding's state is
// caller data (it may carry a customer's text or an image), and the settings
// surface reads the document itself, where the client already holds it. A
// provider view must never become a second, unreviewed copy of that state.
type ProviderView struct {
	ProviderID   string `json:"providerId"`
	Name         string `json:"name,omitempty"`
	ProviderType string `json:"providerType"`
	SurfaceKind  string `json:"surfaceKind"`
	Visibility   string `json:"visibility"`
	API          API    `json:"api"`
	Access       Access `json:"access"`
	// Taxonomy is the provider's resolved position in the seven-kind taxonomy
	// (issue #372): the declaration when the document carries one, otherwise the
	// derivation from ProviderType. An unclassified family publishes kind ""
	// with source "unclassified", never a guessed kind.
	Taxonomy *Taxonomy               `json:"taxonomy,omitempty"`
	Decision *DecisionProviderConfig `json:"-"`
	Models   []ModelView             `json:"models"`
	Issues   []Issue                 `json:"issues,omitempty"`
	// Executable reports that the provider itself is complete enough to be used.
	Executable bool `json:"executable"`
	// Selectable reports that it is visible and has at least one selectable
	// model.
	Selectable bool `json:"selectable"`
}

// Resolution is one complete parse of catalog + tenant overlay. Settings and
// the executable registry are projections of the same value, so they cannot
// drift apart. Hidden providers are dropped while the resolution is built, so
// neither projection (nor a Factory built from the resolution) can reach them.
type Resolution struct {
	Providers []ProviderView `json:"providers"`
}

// ActiveModel is the immutable result of a factory resolution. A run pins one
// ActiveModel at claim time; later configuration updates only affect runs that
// start afterwards.
type ActiveModel struct {
	ProviderID      string         `json:"providerId"`
	ModelID         string         `json:"modelId"`
	API             API            `json:"api"`
	Access          Access         `json:"access"`
	Properties      Properties     `json:"properties"`
	Options         OptionSpecs    `json:"options"`
	ReasoningLevel  string         `json:"reasoningLevel"`
	MaxOutputTokens int            `json:"maxOutputTokens"`
	RequestPatch    map[string]any `json:"requestPatch"`
	// NativeWebSearchEnabled is the effective provider-native web search switch
	// of this attempt (issue #761): true only when the model declares support
	// and neither the tenant nor the selection disabled it.
	NativeWebSearchEnabled bool `json:"nativeWebSearchEnabled"`
}

// LegacyAgent is the flat host.AgentConfig subset that predates provider
// configuration. It is normalized into one anonymous provider plus a
// selection when the tenant document carries no providers or rules.
type LegacyAgent struct {
	Provider  string
	Model     string
	BaseURL   string
	Protocol  string
	APIKeyRef string
}
