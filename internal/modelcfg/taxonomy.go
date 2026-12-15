package modelcfg

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// The provider taxonomy (issue #372). It is a second axis beside
// ProviderConfig.Type:
//
//   - Type is the *family token* of a provider entry. Its vocabulary is
//     deliberately OPEN: a plugin may declare a family this build has never
//     heard of, and an unrecognized family floors to the generic session
//     surface instead of pretending to be an llm. It is a routing fact.
//   - ProviderKind is the *closed* top-level taxonomy: seven kinds, each with
//     a closed set of subcategories. A token outside it is invalid. It is a
//     classification fact.
//
// The two are not interchangeable and neither replaces the other. A family this
// build does not classify keeps every execution path it has and simply
// publishes no taxonomy kind (TaxonomySourceUnclassified); a taxonomy
// declaration, by contrast, must name one of the seven kinds and one of the
// first-class subcategories of that kind, or it is refused at decode time.
//
// Spec: openspec/changes/keel-provider-taxonomy/specs/provider-taxonomy/spec.md.
// Matrix and the first-class/deferred split: docs/PROVIDER-TAXONOMY.md.

// ProviderKind is the top-level provider taxonomy: the seven capability
// families every provider belongs to. The vocabulary is closed for a running
// build — adding a kind means adding a constant, its subcategory set and its
// capability contract, not accepting an unknown token.
type ProviderKind string

const (
	// ProviderKindLLM is the text-reasoning family: chat, reasoning and code
	// turns, plus vision (image understanding), over an HTTP wire with an SSE
	// stream for incremental output.
	ProviderKindLLM ProviderKind = "llm"
	// ProviderKindRealtime is a live duplex voice channel with VAD and
	// interruption semantics, over a WebSocket.
	ProviderKindRealtime ProviderKind = "realtime"
	// ProviderKindImage generates and transforms images.
	ProviderKindImage ProviderKind = "image"
	// ProviderKindAudio is the speech and non-realtime audio family: ASR and
	// TTS today; voice cloning and music/SFX are deferred subcategories.
	ProviderKindAudio ProviderKind = "audio"
	// ProviderKindEmbedding produces vectors from inputs.
	ProviderKindEmbedding ProviderKind = "embedding"
	// ProviderKindSystemOne is the synchronous low-latency judgement family:
	// moderation, guardrails, classification, rerank and scoring.
	ProviderKindSystemOne ProviderKind = "systemone"
	// ProviderKindVideo generates video, normally through an asynchronous job
	// (poll or webhook).
	ProviderKindVideo ProviderKind = "video"
)

// providerKinds is the closed vocabulary in the display order the taxonomy
// document and the settings surface render. It follows the Owner's list
// (issue #372).
var providerKinds = []ProviderKind{
	ProviderKindLLM,
	ProviderKindRealtime,
	ProviderKindImage,
	ProviderKindAudio,
	ProviderKindEmbedding,
	ProviderKindSystemOne,
	ProviderKindVideo,
}

// ProviderKinds returns a fresh copy of the provider-kind vocabulary in display
// order.
func ProviderKinds() []ProviderKind {
	return append([]ProviderKind(nil), providerKinds...)
}

// ProviderKindTokens returns the vocabulary as strings, for diagnostics and
// API responses.
func ProviderKindTokens() []string {
	out := make([]string, len(providerKinds))
	for i, kind := range providerKinds {
		out[i] = string(kind)
	}
	return out
}

// Valid reports whether k is one of the seven provider kinds.
func (k ProviderKind) Valid() bool {
	for _, known := range providerKinds {
		if k == known {
			return true
		}
	}
	return false
}

// ParseProviderKind validates a provider-kind token. The empty string is a
// missing kind, not a default: a taxonomy declaration always states its kind.
// The token matches exactly — a padded spelling would be a token no consumer
// can compare, and the published vocabulary does not accept it.
func ParseProviderKind(raw string) (ProviderKind, error) {
	if raw == "" {
		return "", fmt.Errorf("kind is required (want one of %s)", strings.Join(ProviderKindTokens(), "|"))
	}
	if strings.TrimSpace(raw) != raw {
		return "", fmt.Errorf("kind %q must not have surrounding whitespace", raw)
	}
	kind := ProviderKind(raw)
	if !kind.Valid() {
		return "", fmt.Errorf("kind %q is not a provider kind (want one of %s)",
			raw, strings.Join(ProviderKindTokens(), "|"))
	}
	return kind, nil
}

// Subcategory is one second-level category inside a ProviderKind. Each token
// belongs to exactly one kind; Subcategory.Kind reports which, so a document
// cannot file "tts" under image.
type Subcategory string

// LLM subcategories. chat, reasoning and code share the chat wires and are
// distinguished by their declared capability facts; vision is the same wire
// with image input.
const (
	SubcategoryChat      Subcategory = "chat"
	SubcategoryReasoning Subcategory = "reasoning"
	SubcategoryCode      Subcategory = "code"
	SubcategoryVision    Subcategory = "vision"
	SubcategoryOCR       Subcategory = "ocr"
)

// Realtime subcategories.
const (
	SubcategoryVoice Subcategory = "voice"
	SubcategoryOmni  Subcategory = "omni"
)

// Image subcategories.
const (
	SubcategoryT2I     Subcategory = "t2i"
	SubcategoryI2I     Subcategory = "i2i"
	SubcategoryInpaint Subcategory = "inpaint"
	SubcategoryUpscale Subcategory = "upscale"
)

// Audio subcategories.
const (
	SubcategoryASR        Subcategory = "asr"
	SubcategoryTTS        Subcategory = "tts"
	SubcategoryVoiceClone Subcategory = "voice-clone"
	SubcategoryMusic      Subcategory = "music"
)

// Embedding subcategories.
const (
	SubcategoryTextEmbedding Subcategory = "text"
	SubcategoryMultimodal    Subcategory = "multimodal"
)

// SystemOne subcategories.
const (
	SubcategoryModeration     Subcategory = "moderation"
	SubcategoryGuardrail      Subcategory = "guardrail"
	SubcategoryClassification Subcategory = "classification"
	SubcategoryRerank         Subcategory = "rerank"
	SubcategoryScoring        Subcategory = "scoring"
)

// Video subcategories.
const (
	SubcategoryT2V     Subcategory = "t2v"
	SubcategoryI2V     Subcategory = "i2v"
	SubcategoryV2V     Subcategory = "v2v"
	SubcategoryLipSync Subcategory = "lip-sync"
)

// subcategoriesByKind is the closed subcategory vocabulary per kind, in
// display order.
var subcategoriesByKind = map[ProviderKind][]Subcategory{
	ProviderKindLLM: {
		SubcategoryChat, SubcategoryReasoning, SubcategoryCode,
		SubcategoryVision, SubcategoryOCR,
	},
	ProviderKindRealtime: {
		SubcategoryVoice, SubcategoryOmni,
	},
	ProviderKindImage: {
		SubcategoryT2I, SubcategoryI2I, SubcategoryInpaint, SubcategoryUpscale,
	},
	ProviderKindAudio: {
		SubcategoryASR, SubcategoryTTS, SubcategoryVoiceClone, SubcategoryMusic,
	},
	ProviderKindEmbedding: {
		SubcategoryTextEmbedding, SubcategoryMultimodal,
	},
	ProviderKindSystemOne: {
		SubcategoryModeration, SubcategoryGuardrail, SubcategoryClassification,
		SubcategoryRerank, SubcategoryScoring,
	},
	ProviderKindVideo: {
		SubcategoryT2V, SubcategoryI2V, SubcategoryV2V, SubcategoryLipSync,
	},
}

// deferredSubcategories marks the subcategories this build cannot express: no
// wire, capability field or request shape carries them, so a document MUST NOT
// declare them. They stay in the vocabulary because they are part of the
// agreed taxonomy and the settings surface will offer them once their shape
// lands. Every other subcategory is first-class.
//
// The reason for each entry is the absent shape, not vendor support:
//   - ocr: no OCR wire or capability field (attachment dispatch declines OCR);
//   - omni: RealtimeCapabilities restricts input/output to text|audio;
//   - inpaint: ImageRequest and ImageCapabilities carry no mask;
//   - upscale: no scale/upscale parameter or wire;
//   - voice-clone: TTSCapabilities names preset voices, no cloning endpoint;
//   - music: no non-realtime music/SFX wire;
//   - multimodal: the embeddings wire is text-only;
//   - v2v: the video wires accept one image input reference, not a video;
//   - lip-sync: no lip-sync parameter or wire.
var deferredSubcategories = map[Subcategory]bool{
	SubcategoryOCR:        true,
	SubcategoryOmni:       true,
	SubcategoryInpaint:    true,
	SubcategoryUpscale:    true,
	SubcategoryVoiceClone: true,
	SubcategoryMusic:      true,
	SubcategoryMultimodal: true,
	SubcategoryV2V:        true,
	SubcategoryLipSync:    true,
}

// Subcategories returns the subcategory vocabulary of kind in display order.
// An unknown kind returns nil: it owns no subcategories, and a caller MUST NOT
// read nil as "any subcategory".
func Subcategories(kind ProviderKind) []Subcategory {
	return append([]Subcategory(nil), subcategoriesByKind[kind]...)
}

// SubcategoryTokens returns the subcategory vocabulary of kind as strings.
func SubcategoryTokens(kind ProviderKind) []string {
	values := subcategoriesByKind[kind]
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = string(value)
	}
	return out
}

// AllSubcategoryTokens returns every subcategory token in kind then display
// order, for diagnostics that name the whole vocabulary.
func AllSubcategoryTokens() []string {
	out := make([]string, 0, 32)
	for _, kind := range providerKinds {
		out = append(out, SubcategoryTokens(kind)...)
	}
	return out
}

// Valid reports whether s is a known subcategory, in any kind.
func (s Subcategory) Valid() bool {
	return s.Kind() != ""
}

// Kind returns the provider kind that owns s, or "" for an unknown
// subcategory. Each token belongs to exactly one kind, so this lookup is
// unambiguous.
func (s Subcategory) Kind() ProviderKind {
	for _, kind := range providerKinds {
		for _, candidate := range subcategoriesByKind[kind] {
			if candidate == s {
				return kind
			}
		}
	}
	return ""
}

// FirstClass reports whether this build can express s. A deferred subcategory
// is still vocabulary, but a document MUST NOT declare it.
func (s Subcategory) FirstClass() bool {
	return s.Valid() && !deferredSubcategories[s]
}

// Deferred reports the inverse of FirstClass.
func (s Subcategory) Deferred() bool {
	return deferredSubcategories[s]
}

// FirstClassSubcategories returns the declarable subcategories of kind.
func FirstClassSubcategories(kind ProviderKind) []Subcategory {
	out := make([]Subcategory, 0, len(subcategoriesByKind[kind]))
	for _, value := range subcategoriesByKind[kind] {
		if value.FirstClass() {
			out = append(out, value)
		}
	}
	return out
}

// DeferredSubcategories returns the subcategories of kind this build cannot
// express yet.
func DeferredSubcategories(kind ProviderKind) []Subcategory {
	out := make([]Subcategory, 0)
	for _, value := range subcategoriesByKind[kind] {
		if value.Deferred() {
			out = append(out, value)
		}
	}
	return out
}

// ParseSubcategory validates a subcategory token without declaring a kind.
// Unlike DeclaredSubcategory it does not refuse the deferred set: a caller that
// renders the whole vocabulary (a taxonomy document, a picker listing "coming
// later" entries) needs every token, and only a *declaration* must be refused.
func ParseSubcategory(raw string) (Subcategory, error) {
	if raw == "" {
		return "", fmt.Errorf("subcategory is required (want one of %s)",
			strings.Join(AllSubcategoryTokens(), "|"))
	}
	if strings.TrimSpace(raw) != raw {
		return "", fmt.Errorf("subcategory %q must not have surrounding whitespace", raw)
	}
	value := Subcategory(raw)
	if !value.Valid() {
		return "", fmt.Errorf("subcategory %q is not a provider subcategory (want one of %s)",
			raw, strings.Join(AllSubcategoryTokens(), "|"))
	}
	return value, nil
}

// DeclaredSubcategory validates a subcategory a document declares for kind:
// the token MUST belong to that kind and MUST be first-class in this build.
// Deferred tokens are refused with the declarable set named, because a
// declaration must not claim a capability nothing serves.
func DeclaredSubcategory(kind ProviderKind, raw string) (Subcategory, error) {
	value, err := ParseSubcategory(raw)
	if err != nil {
		return "", err
	}
	if !kind.Valid() {
		return "", fmt.Errorf("kind %q is not a provider kind (want one of %s)",
			kind, strings.Join(ProviderKindTokens(), "|"))
	}
	if owner := value.Kind(); owner != kind {
		return "", fmt.Errorf("subcategory %q belongs to kind %q, not %q (want one of %s)",
			raw, owner, kind, strings.Join(DeclarableSubcategoryTokens(kind), "|"))
	}
	if value.Deferred() {
		return "", fmt.Errorf("subcategory %q is not implemented by this build (want one of %s)",
			raw, strings.Join(DeclarableSubcategoryTokens(kind), "|"))
	}
	return value, nil
}

// DeclarableSubcategoryTokens returns the first-class subcategory tokens of
// kind, for refusal messages and pickers.
func DeclarableSubcategoryTokens(kind ProviderKind) []string {
	values := FirstClassSubcategories(kind)
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = string(value)
	}
	return out
}

// Taxonomy source values. They say how a published Taxonomy was established: a
// declaration in the document, a derivation from the family token, or nothing
// at all because the family is outside the taxonomy.
const (
	// TaxonomySourceDeclared: the provider or model declared its taxonomy.
	TaxonomySourceDeclared = "declared"
	// TaxonomySourceDerived: the family token named a kind (and, for a family
	// whose token states it, its subcategory). Nothing finer was declared.
	TaxonomySourceDerived = "derived"
	// TaxonomySourceUnclassified: the family is outside the taxonomy (a plugin
	// family, "generic", or an unknown token). The entry stays executable; it
	// simply publishes no kind rather than guessing one.
	TaxonomySourceUnclassified = "unclassified"
)

// Taxonomy is one resolved position in the provider taxonomy. Kind is empty
// exactly when Source is TaxonomySourceUnclassified.
//
// Subcategories is the declared (or family-implied) fine classification, in
// declaration order. It stays empty for a family that serves several
// subcategories (llm, image, video, systemone): a family name does not state
// which of them a given endpoint serves, and inventing one would be a fabricated
// fact.
type Taxonomy struct {
	Kind          ProviderKind  `json:"kind"`
	Subcategories []Subcategory `json:"subcategories,omitempty"`
	Source        string        `json:"source"`
}

// Unclassified reports that the family is outside the taxonomy. It is not an
// error: an open family vocabulary is the design, and such an entry keeps every
// execution path it had.
func (t Taxonomy) Unclassified() bool {
	return t.Kind == ""
}

// Has reports whether the taxonomy names subcategory s.
func (t Taxonomy) Has(s Subcategory) bool {
	for _, value := range t.Subcategories {
		if value == s {
			return true
		}
	}
	return false
}

// TaxonomyDeclaration is the document form of a taxonomy claim: a provider or
// model entry's optional "taxonomy" block. It deliberately has no Source field —
// source is a resolved fact, and a document that wrote one would be stating how
// it should be interpreted. Unknown fields (including "source") are refused by
// the surrounding strict decode.
type TaxonomyDeclaration struct {
	Kind          string   `json:"kind"`
	Subcategories []string `json:"subcategories,omitempty"`
}

// Validate checks one declaration: the kind is a provider kind, every
// subcategory belongs to that kind and is first-class, and no subcategory
// repeats. It returns the parsed form so the resolver does not parse twice.
func (d TaxonomyDeclaration) Validate() (ProviderKind, []Subcategory, error) {
	kind, err := ParseProviderKind(d.Kind)
	if err != nil {
		return "", nil, err
	}
	if len(d.Subcategories) == 0 {
		return kind, nil, nil
	}
	declared := make([]Subcategory, 0, len(d.Subcategories))
	seen := make(map[Subcategory]struct{}, len(d.Subcategories))
	for i, raw := range d.Subcategories {
		value, err := DeclaredSubcategory(kind, raw)
		if err != nil {
			return "", nil, fmt.Errorf("subcategories[%d]: %w", i, err)
		}
		if _, duplicate := seen[value]; duplicate {
			return "", nil, fmt.Errorf("subcategories[%d] %q is duplicated", i, value)
		}
		seen[value] = struct{}{}
		declared = append(declared, value)
	}
	return kind, declared, nil
}

// familyClassification is one row of the family-token table: the kind (and,
// when the token itself states it, the subcategory) a family already names.
type familyClassification struct {
	kind        ProviderKind
	subcategory Subcategory
}

// familyClassifications is the alias table. It contains ONLY tokens this
// repository already uses as a provider family or as a model kind naming the
// same family:
//
//	llm, text          -> llm
//	realtime           -> realtime
//	image              -> image
//	video              -> video
//	audio              -> audio
//	tts                -> audio/tts
//	stt, asr           -> audio/asr
//	embedding          -> embedding
//	decision           -> systemone
//	rerank             -> systemone/rerank
//	systemone          -> systemone
//
// The client-side dialect (chat, voice, t2i, t2v, text-to-speech, ...) is
// deliberately absent: it lives in web/src/surfaces/registry.ts, and the
// settings surface replaces it with the published vocabulary (see
// docs/PROVIDER-TAXONOMY.md §5). "generic" and every plugin-declared family
// are absent too: they classify to nothing and stay executable.
var familyClassifications = map[string]familyClassification{
	"llm":       {kind: ProviderKindLLM},
	"text":      {kind: ProviderKindLLM},
	"realtime":  {kind: ProviderKindRealtime},
	"image":     {kind: ProviderKindImage},
	"video":     {kind: ProviderKindVideo},
	"audio":     {kind: ProviderKindAudio},
	"tts":       {kind: ProviderKindAudio, subcategory: SubcategoryTTS},
	"stt":       {kind: ProviderKindAudio, subcategory: SubcategoryASR},
	"asr":       {kind: ProviderKindAudio, subcategory: SubcategoryASR},
	"embedding": {kind: ProviderKindEmbedding},
	"decision":  {kind: ProviderKindSystemOne},
	"rerank":    {kind: ProviderKindSystemOne, subcategory: SubcategoryRerank},
	"systemone": {kind: ProviderKindSystemOne},
}

// ClassifyFamily maps a provider family token onto the taxonomy. The token is
// trimmed and lowercased first, exactly as the resolver normalizes it, so a
// document's " LLM " and "llm" classify identically. An absent family is the
// legacy llm family (normalizeProviderType's documented default), so it
// classifies as llm rather than as an unknown token. ok is false for a family
// the taxonomy does not classify (a plugin family, "generic", an unknown
// token); the caller MUST then publish no kind rather than guess one.
//
// The derived subcategory is populated only when the family token itself names
// one (tts -> audio/tts, stt/asr -> audio/asr, rerank -> systemone/rerank). A
// family that serves several subcategories derives the kind alone: the finer
// fact is a declaration, not something a family name states.
func ClassifyFamily(family string) (kind ProviderKind, subcategory Subcategory, ok bool) {
	token := normalizeProviderType(family)
	row, found := familyClassifications[token]
	if !found {
		return "", "", false
	}
	return row.kind, row.subcategory, true
}

// ProviderKindForModelKind maps a model-kind token onto the provider kind that
// serves it. The argument is the v2 model document's Kind vocabulary
// (internal/modelkind); it is a string here because this package does not
// import that one, and internal/modelkind pins the two vocabularies against
// each other in its external test.
//
// An unknown model kind returns "" — it has no provider kind, and a caller MUST
// NOT read "" as llm.
func ProviderKindForModelKind(modelKind string) ProviderKind {
	switch strings.ToLower(strings.TrimSpace(modelKind)) {
	case "text":
		return ProviderKindLLM
	case "image":
		return ProviderKindImage
	case "video":
		return ProviderKindVideo
	case "realtime":
		return ProviderKindRealtime
	case "decision", "rerank":
		return ProviderKindSystemOne
	case "tts", "asr":
		return ProviderKindAudio
	case "embedding":
		return ProviderKindEmbedding
	default:
		return ""
	}
}

// deriveTaxonomy resolves one entry's taxonomy: the declaration when present,
// otherwise the family token alone. A declared kind that contradicts a
// classified family returns the family-derived fallback plus a conflict error,
// so the caller reports the conflict as an issue while the entry stays
// executable.
//
// A contradiction is deliberately NOT a decode error. The document's shape is
// valid and the wire family is what executes; treating the clash as an issue
// (never a completeness defect) is what keeps an existing provider executable
// when a taxonomy declaration is wrong.
func deriveTaxonomy(family string, declared *TaxonomyDeclaration) (Taxonomy, error) {
	classified, derivedSub, classifiedOK := ClassifyFamily(family)
	if declared != nil {
		kind, subcategories, err := declared.Validate()
		if err != nil {
			// Unreachable for a document that passed validation; a hand-built
			// declaration still gets the family answer rather than a fabricated
			// one.
			return familyTaxonomy(classified, derivedSub, classifiedOK), err
		}
		if classifiedOK && kind != classified {
			return familyTaxonomy(classified, derivedSub, classifiedOK),
				fmt.Errorf("taxonomy.kind %q contradicts the family %q, which is kind %q",
					kind, strings.ToLower(strings.TrimSpace(family)), classified)
		}
		return Taxonomy{
			Kind:          kind,
			Subcategories: subcategories,
			Source:        TaxonomySourceDeclared,
		}, nil
	}
	return familyTaxonomy(classified, derivedSub, classifiedOK), nil
}

// familyTaxonomy renders the derivation from the family token alone.
func familyTaxonomy(kind ProviderKind, subcategory Subcategory, ok bool) Taxonomy {
	if !ok {
		return Taxonomy{Source: TaxonomySourceUnclassified}
	}
	taxonomy := Taxonomy{Kind: kind, Source: TaxonomySourceDerived}
	if subcategory != "" {
		taxonomy.Subcategories = []Subcategory{subcategory}
	}
	return taxonomy
}

// validateTaxonomyDeclaration checks one document taxonomy block. A nil block
// means derivation, not an error.
func validateTaxonomyDeclaration(declaration *TaxonomyDeclaration, field string) error {
	if declaration == nil {
		return nil
	}
	if _, _, err := declaration.Validate(); err != nil {
		return fmt.Errorf("%s: %w", field, err)
	}
	return nil
}

// decodeTaxonomyDeclarationMap decodes one taxonomy block from a decoded JSON
// value (a rule's config map, or a tenant provider patch). The block is strict
// for the same reason every other declaration is: an unknown member would be a
// fact no consumer reads.
func decodeTaxonomyDeclarationMap(value any) (*TaxonomyDeclaration, error) {
	obj, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("taxonomy must be an object")
	}
	raw, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var declaration TaxonomyDeclaration
	if err := dec.Decode(&declaration); err != nil {
		return nil, err
	}
	return &declaration, nil
}

// cloneTaxonomy deep-copies one resolved taxonomy so a settings read cannot
// mutate the classification a later resolution reads.
func cloneTaxonomy(taxonomy *Taxonomy) *Taxonomy {
	if taxonomy == nil {
		return nil
	}
	out := *taxonomy
	out.Subcategories = append([]Subcategory(nil), taxonomy.Subcategories...)
	return &out
}

// TaxonomyVocabulary is the published form of the taxonomy: the seven kinds,
// each with its subcategory vocabulary marked first-class or deferred, plus the
// family-token derivation table. It is the single value a client renders its
// kind picker from, so a new subcategory never needs a UI release.
//
// It is a product-facing projection, not a routing fact: nothing in the runtime
// reads it, and the resolver publishes per-entry Taxonomy blocks beside it.
type TaxonomyVocabulary struct {
	Kinds []TaxonomyKind `json:"kinds"`
	// FamilyTokens is the derivation table: which provider family token names
	// which kind (and subcategory, when the token states one). A client shows
	// the derived position for a document that declares nothing.
	FamilyTokens []TaxonomyFamilyToken `json:"familyTokens"`
}

// TaxonomyKind is one kind's row in the published vocabulary.
type TaxonomyKind struct {
	Kind          ProviderKind          `json:"kind"`
	Subcategories []TaxonomySubcategory `json:"subcategories"`
}

// TaxonomySubcategory is one subcategory's row. FirstClass is published
// explicitly so a picker can disable a coming-later entry instead of hiding it
// (the taxonomy is agreed, the implementation is not).
type TaxonomySubcategory struct {
	Subcategory Subcategory `json:"subcategory"`
	FirstClass  bool        `json:"firstClass"`
}

// TaxonomyFamilyToken is one row of the derivation table.
type TaxonomyFamilyToken struct {
	Family      string       `json:"family"`
	Kind        ProviderKind `json:"kind"`
	Subcategory Subcategory  `json:"subcategory,omitempty"`
}

// Vocabulary renders one kind's published row: its subcategories in display
// order, each marked first-class or deferred.
func (k ProviderKind) Vocabulary() TaxonomyKind {
	values := subcategoriesByKind[k]
	subcategories := make([]TaxonomySubcategory, len(values))
	for i, value := range values {
		subcategories[i] = TaxonomySubcategory{Subcategory: value, FirstClass: value.FirstClass()}
	}
	return TaxonomyKind{Kind: k, Subcategories: subcategories}
}

// PublishTaxonomy renders the whole published vocabulary in display order. It
// is built from the closed sets above, so the response and the validation rules
// cannot disagree.
func PublishTaxonomy() TaxonomyVocabulary {
	kinds := make([]TaxonomyKind, len(providerKinds))
	for i, kind := range providerKinds {
		kinds[i] = kind.Vocabulary()
	}
	// The derivation table is emitted in kind then token order, so the response
	// is deterministic (map iteration is never involved).
	tokens := make([]TaxonomyFamilyToken, 0, len(familyClassifications))
	for _, kind := range providerKinds {
		row := make([]TaxonomyFamilyToken, 0, 4)
		for family, entry := range familyClassifications {
			if entry.kind != kind {
				continue
			}
			row = append(row, TaxonomyFamilyToken{
				Family:      family,
				Kind:        entry.kind,
				Subcategory: entry.subcategory,
			})
		}
		sort.Slice(row, func(a, b int) bool { return row[a].Family < row[b].Family })
		tokens = append(tokens, row...)
	}
	return TaxonomyVocabulary{Kinds: kinds, FamilyTokens: tokens}
}
