package mediaadapter

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/jixoai/keel/internal/layerfs"
)

// ImageRequest is one image generation (or reference-guided edit) call. Model
// is provider configuration, not a model-chosen value: the tool shape keeps
// model selection with the user's configured backend.
//
// AspectRatio accepts both the Hermes static aliases (landscape|portrait|square)
// and provider ratio tokens (1:1|16:9|9:16|4:3|3:4|3:2|2:3); the adapter
// normalizes either form to one ratio token and each wire decides how to send
// it. Size is an explicit WIDTHxHEIGHT override: it wins on wires that accept
// pixels and is refused by wires that only accept ratios (the task-job image
// wire). NegativePrompt, N, ImageURL and ReferenceImageURLs are keel extensions
// beyond the Hermes static surface.
type ImageRequest struct {
	Model              string
	Prompt             string
	NegativePrompt     string
	AspectRatio        string
	Size               string
	N                  int
	ImageURL           string
	ReferenceImageURLs []string
	// ImageInput and ReferenceImageInputs are the resolved structured form.
	// A layerfs sha256 reference becomes a Blob and is streamed by the wire;
	// URL/data references carry the pass-through string. Providers prefer these
	// fields when set and fall back to the legacy strings otherwise.
	ImageInput           MediaInput
	ReferenceImageInputs []MediaInput
}

// imageAspectRatioTokens maps every accepted aspect_ratio spelling onto one
// canonical ratio token. The Hermes static surface (landscape|portrait|square)
// is an alias vocabulary; wires that accept ratios send the token itself.
var imageAspectRatioTokens = map[string]string{
	"landscape": "16:9",
	"portrait":  "9:16",
	"square":    "1:1",
	"1:1":       "1:1",
	"16:9":      "16:9",
	"9:16":      "9:16",
	"4:3":       "4:3",
	"3:4":       "3:4",
	"3:2":       "3:2",
	"2:3":       "2:3",
}

// imageAspectRatioChoices is the full accepted spelling set used in refusals.
const imageAspectRatioChoices = "landscape, portrait, square, 1:1, 16:9, 9:16, 4:3, 3:4, 3:2 or 2:3"

// imageAspectRatioSizes maps a canonical ratio token onto the WIDTHxHEIGHT the
// synchronous OpenAI-images wire sends. That wire has no ratio field and its
// historic output sizes are landscape 1536x1024, portrait 1024x1536 and square
// 1024x1024, so every token resolves to its orientation bucket. An explicit
// Size (a keel extension) is the way to request an exact frame and wins.
var imageAspectRatioSizes = map[string]string{
	"1:1":  "1024x1024",
	"16:9": "1536x1024",
	"9:16": "1024x1536",
	"4:3":  "1536x1024",
	"3:4":  "1024x1536",
	"3:2":  "1536x1024",
	"2:3":  "1024x1536",
}

// normalizeImageAspectRatio accepts both aspect_ratio vocabularies and returns
// the canonical ratio token. An empty value stays empty; an unknown value is
// refused (fail-closed) with the full legal set, not silently ignored.
func normalizeImageAspectRatio(family, aspectRatio string) (string, error) {
	aspectRatio = strings.ToLower(strings.TrimSpace(aspectRatio))
	if aspectRatio == "" {
		return "", nil
	}
	if token, ok := imageAspectRatioTokens[aspectRatio]; ok {
		return token, nil
	}
	message := "aspect_ratio must be " + imageAspectRatioChoices
	return "", requestError(family, "generate", message, []FieldError{{
		Field: "aspect_ratio", Message: "must be " + imageAspectRatioChoices,
	}})
}

// resolveImageSize is the synchronous images wire form: an explicit Size wins;
// otherwise a ratio token maps to its historic pixel size; with neither the
// wire keeps its own default (no size field).
func resolveImageSize(family, aspectRatio, size string) (string, error) {
	token, err := normalizeImageAspectRatio(family, aspectRatio)
	if err != nil {
		return "", err
	}
	if size = strings.TrimSpace(size); size != "" {
		return size, nil
	}
	if token == "" {
		return "", nil
	}
	mapped, ok := imageAspectRatioSizes[token]
	if !ok {
		// Unreachable while the token and size vocabularies agree; fail closed
		// instead of sending an unknown form.
		return "", requestError(family, "generate",
			fmt.Sprintf("aspect_ratio %q has no pixel size on this wire", token), []FieldError{{
				Field: "aspect_ratio", Message: "no pixel size on this wire",
			}})
	}
	return mapped, nil
}

// ProviderAsset is one asset a provider returned: exactly one of Data and URL
// is set. The adapter persists the bytes; a URL is fetched by the adapter, not
// handed to the model.
type ProviderAsset struct {
	Data           []byte
	URL            string
	Mime           string
	Width          int
	Height         int
	DurationMillis int64
}

// ImageBatch is a provider response before persistence.
type ImageBatch struct {
	Model  string
	Assets []ProviderAsset
	Usage  Usage
	// BodyBytes is the serialized request body size the wire measured before
	// sending. Zero for providers that do not build an HTTP body.
	BodyBytes int64
}

// ImageProvider is the capability interface an image backend implements.
type ImageProvider interface {
	GenerateImage(ctx context.Context, req ImageRequest) (ImageBatch, error)
}

// ImageResult is the adapter result: references only.
type ImageResult struct {
	Model  string     `json:"model"`
	Images []Artifact `json:"images"`
	Usage  Usage      `json:"usage"`
	// BodyBytes is the wire's pre-send serialized body size (see ImageBatch).
	BodyBytes int64 `json:"-"`
}

// ImageAdapter validates a call, invokes the provider behind the panic
// boundary, persists every asset and counts objective usage.
type ImageAdapter struct {
	Provider      ImageProvider
	Store         ArtifactStore
	Fetcher       AssetFetcher
	MaxAssetBytes int64
	// References resolves sha256:/data:/https: image inputs before the provider
	// call. Nil still validates and passes data/https references through, but a
	// sha256 reference then fails closed (no layerfs store).
	References *ReferenceResolver
}

// MaxImagesPerCall bounds one tool call. Providers may cap lower; this is the
// harness-side ceiling.
const MaxImagesPerCall = 8

// MaxReferenceImages bounds reference inputs, matching the tool surface.
const MaxReferenceImages = 8

// MaxPromptBytes bounds one generation prompt. The tool schema declares the
// same number as maxLength; the adapter repeats the check because a tool call
// may arrive from an older client or a direct caller, and an unbounded prompt
// is both a context and a cost hazard.
const MaxPromptBytes = 32 << 10

// validatePrompt is the shared image/video prompt bound.
func validatePrompt(family, prompt string) error {
	if len(prompt) <= MaxPromptBytes {
		return nil
	}
	return requestError(family, "generate",
		fmt.Sprintf("prompt exceeds %d bytes", MaxPromptBytes), []FieldError{{
			Field: "prompt", Message: fmt.Sprintf("at most %d bytes", MaxPromptBytes),
		}})
}

// Generate implements the image family.
func (a *ImageAdapter) Generate(ctx context.Context, session string, req ImageRequest) (ImageResult, error) {
	if a == nil || a.Provider == nil {
		return ImageResult{}, configError(FamilyImage, "generate", "image provider is not configured")
	}
	if a.Store == nil {
		return ImageResult{}, configError(FamilyImage, "generate", "artifact store is not configured")
	}
	req.Prompt = strings.TrimSpace(req.Prompt)
	if req.Prompt == "" {
		return ImageResult{}, requestError(FamilyImage, "generate", "prompt is required", []FieldError{{
			Field: "prompt", Message: "prompt is required",
		}})
	}
	if err := validatePrompt(FamilyImage, req.Prompt); err != nil {
		return ImageResult{}, err
	}
	aspectRatio, err := normalizeImageAspectRatio(FamilyImage, req.AspectRatio)
	if err != nil {
		return ImageResult{}, err
	}
	req.AspectRatio = aspectRatio
	req.Size = strings.TrimSpace(req.Size)
	if req.N == 0 {
		req.N = 1
	}
	if req.N < 1 || req.N > MaxImagesPerCall {
		return ImageResult{}, requestError(FamilyImage, "generate",
			fmt.Sprintf("n must be between 1 and %d", MaxImagesPerCall), []FieldError{{
				Field: "n", Message: fmt.Sprintf("must be between 1 and %d", MaxImagesPerCall),
			}})
	}
	if len(req.ReferenceImageURLs) > MaxReferenceImages {
		return ImageResult{}, requestError(FamilyImage, "generate",
			fmt.Sprintf("at most %d reference images are accepted", MaxReferenceImages), []FieldError{{
				Field:   "reference_image_urls",
				Message: fmt.Sprintf("at most %d reference images are accepted", MaxReferenceImages),
			}})
	}
	if req.Size != "" && !validSize(req.Size) {
		return ImageResult{}, requestError(FamilyImage, "generate",
			"size must look like WIDTHxHEIGHT (for example 1024x1024)", []FieldError{{
				Field: "size", Message: "expected WIDTHxHEIGHT",
			}})
	}
	imageInput, referenceInputs, err := ResolveImageInputs(ctx, a.References, FamilyImage, req.ImageURL, req.ReferenceImageURLs)
	if err != nil {
		return ImageResult{}, err
	}
	req.ImageInput = imageInput
	req.ReferenceImageInputs = referenceInputs
	req.ImageURL = imageInput.LegacyURL()
	req.ReferenceImageURLs = LegacyMediaURLs(referenceInputs)

	batch, err := guard(FamilyImage, "generate", func() (ImageBatch, error) {
		return a.Provider.GenerateImage(ctx, req)
	})
	if err != nil {
		return ImageResult{}, providerError(FamilyImage, "generate", err)
	}
	if len(batch.Assets) == 0 {
		return ImageResult{}, &Error{
			Family:  FamilyImage,
			Op:      "generate",
			Kind:    KindUpstream,
			Message: "provider returned no images",
		}
	}
	// A provider may ignore n or return a larger batch; the harness-side ceiling
	// is what gets persisted (the video adapter truncates the same way).
	if len(batch.Assets) > MaxImagesPerCall {
		batch.Assets = batch.Assets[:MaxImagesPerCall]
	}

	result := ImageResult{Model: firstNonEmpty(batch.Model, req.Model), Usage: batch.Usage, BodyBytes: batch.BodyBytes}
	// The persisted assets are the objective count; a provider-reported image
	// count (or one from a batch that was truncated above) must not double-count.
	result.Usage.Images = 0
	result.Usage.Bytes = 0
	for _, asset := range batch.Assets {
		if artifact, streamed, err := persistStreamedAsset(ctx, a.Fetcher, a.Store, FamilyImage, session, asset, a.MaxAssetBytes); streamed {
			if err != nil {
				var adapterErr *Error
				if ok := asAdapterError(err, &adapterErr); ok {
					return ImageResult{}, adapterErr
				}
				return ImageResult{}, artifactError(FamilyImage, "store", err)
			}
			result.Images = append(result.Images, artifact)
			result.Usage.Images++
			result.Usage.Bytes += artifact.Size
			continue
		}
		data, mime, err := a.assetBytes(ctx, asset, FamilyImage)
		if err != nil {
			return ImageResult{}, err
		}
		artifact, err := a.Store.Put(ctx, ArtifactInput{
			Session: session,
			Kind:    ArtifactImage,
			Mime:    firstNonEmpty(asset.Mime, mime),
			Data:    data,
			Width:   asset.Width,
			Height:  asset.Height,
		})
		if err != nil {
			var adapterErr *Error
			if ok := asAdapterError(err, &adapterErr); ok {
				return ImageResult{}, adapterErr
			}
			return ImageResult{}, artifactError(FamilyImage, "store", err)
		}
		result.Images = append(result.Images, artifact)
		result.Usage.Images++
		result.Usage.Bytes += artifact.Size
	}
	return result, nil
}

func (a *ImageAdapter) assetBytes(ctx context.Context, asset ProviderAsset, family string) ([]byte, string, error) {
	switch {
	case len(asset.Data) > 0:
		if err := a.checkAssetSize(len(asset.Data)); err != nil {
			return nil, "", err
		}
		return asset.Data, asset.Mime, nil
	case strings.TrimSpace(asset.URL) != "":
		if a.Fetcher == nil {
			return nil, "", &Error{
				Family:  family,
				Op:      "fetch",
				Kind:    KindConfig,
				Message: "provider returned an asset URL but no asset fetcher is configured",
			}
		}
		fetched, err := a.Fetcher.Fetch(ctx, asset.URL)
		if err != nil {
			return nil, "", providerError(family, "fetch", err)
		}
		if err := a.checkAssetSize(len(fetched.Data)); err != nil {
			return nil, "", err
		}
		return fetched.Data, fetched.Mime, nil
	default:
		return nil, "", &Error{
			Family:  family,
			Op:      "generate",
			Kind:    KindUpstream,
			Message: "provider returned an asset with no bytes and no URL",
		}
	}
}

func (a *ImageAdapter) checkAssetSize(size int) error {
	limit := a.MaxAssetBytes
	if limit <= 0 {
		limit = DefaultAssetBytes
	}
	if int64(size) > limit {
		return &Error{
			Family:  FamilyImage,
			Op:      "store",
			Kind:    KindUpstream,
			Message: fmt.Sprintf("generated asset exceeds the %d-byte limit", limit),
		}
	}
	return nil
}

func validSize(size string) bool {
	size = strings.TrimSpace(size)
	parts := strings.Split(size, "x")
	if len(parts) != 2 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return true
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func asAdapterError(err error, target **Error) bool {
	if err == nil {
		return false
	}
	if typed, ok := err.(*Error); ok {
		*target = typed
		return true
	}
	return false
}

// HTTPImageProvider is the OpenAI-images-compatible wire client. The wire
// accepts the keel-extended optional fields (negative prompt, references, size)
// and both asset forms providers return: an inline b64_json or a URL the adapter
// fetches.
type HTTPImageProvider struct {
	wire  *wireClient
	model string
	path  string
	store *layerfs.Store

	name string
}

// HTTPImageConfig configures one image endpoint.
type HTTPImageConfig struct {
	BaseURL string
	APIKey  string
	Model   string
	// Path defaults to /images/generations.
	Path string
	// Client and MaxResponseBytes are optional overrides.
	Client           *http.Client
	MaxResponseBytes int64
	// Store is the layerfs store used to stream sha256 image inputs. Nil is
	// legal for URL/data references; a Blob input then fails closed.
	Store *layerfs.Store
}

// NewHTTPImageProvider validates and builds one image wire client.
func NewHTTPImageProvider(cfg HTTPImageConfig) (*HTTPImageProvider, error) {
	wire, err := newWireClient(cfg.BaseURL, cfg.APIKey, cfg.Client, cfg.MaxResponseBytes)
	if err != nil {
		return nil, err
	}
	path := strings.TrimSpace(cfg.Path)
	if path == "" {
		path = "/images/generations"
	}
	return &HTTPImageProvider{
		wire:  wire,
		model: strings.TrimSpace(cfg.Model),
		path:  path,
		store: cfg.Store,
		name:  "http-images",
	}, nil
}

var _ ImageProvider = (*HTTPImageProvider)(nil)

// Name reports the wire family, for diagnostics.
func (p *HTTPImageProvider) Name() string { return p.name }

type imageWireRequest struct {
	Model          string `json:"model,omitempty"`
	Prompt         string `json:"prompt"`
	N              int    `json:"n,omitempty"`
	Size           string `json:"size,omitempty"`
	NegativePrompt string `json:"negative_prompt,omitempty"`
}

type imageWireAsset struct {
	URL      string `json:"url"`
	B64JSON  string `json:"b64_json"`
	Mime     string `json:"mime_type"`
	MimeAlt  string `json:"mime"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Duration int64  `json:"duration_ms"`
}

type imageWireResponse struct {
	Model  string            `json:"model"`
	Data   []json.RawMessage `json:"data"`
	Images []json.RawMessage `json:"images"`
	Usage  struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
		PromptTokens int `json:"prompt_tokens"`
		TotalTokens  int `json:"total_tokens"`
	} `json:"usage"`
}

// GenerateImage implements ImageProvider. The synchronous wire has no
// aspect_ratio field: a normalized ratio token is mapped to the wire's pixel
// size, and an explicit Size wins.
func (p *HTTPImageProvider) GenerateImage(ctx context.Context, req ImageRequest) (batch ImageBatch, err error) {
	if p == nil || p.wire == nil {
		return ImageBatch{}, configError(FamilyImage, "generate", "image wire is not configured")
	}
	size, err := resolveImageSize(FamilyImage, req.AspectRatio, req.Size)
	if err != nil {
		return ImageBatch{}, err
	}
	payload := imageWireRequest{
		Model:          firstNonEmpty(req.Model, p.model),
		Prompt:         strings.TrimSpace(req.Prompt),
		N:              req.N,
		Size:           size,
		NegativePrompt: strings.TrimSpace(req.NegativePrompt),
	}
	imageInput := effectiveMediaInput(req.ImageInput, req.ImageURL)
	referenceInputs := effectiveMediaInputs(req.ReferenceImageInputs, req.ReferenceImageURLs)
	writeBody := func(w io.Writer) error {
		return writeImageWireRequest(w, payload, imageInput, referenceInputs, p.store)
	}
	facts := requestFactsFor(mediaInputList(imageInput, referenceInputs), writeBody)
	defer func() {
		if err != nil {
			err = attachRequestFacts(err, facts)
			return
		}
		batch.BodyBytes = facts.BodyBytesEstimate
	}()
	body := streamJSONBody(writeBody)
	defer func() { _ = body.Close() }()
	raw, _, err := p.wire.postStream(ctx, FamilyImage, "generate", p.path, body, nil)
	if err != nil {
		return ImageBatch{}, err
	}
	assets, err := parseImageAssets(raw, p.wire.maxResponse)
	if err != nil {
		return ImageBatch{}, err
	}
	var decoded imageWireResponse
	_ = json.Unmarshal(raw, &decoded)
	batch = ImageBatch{
		Model:  firstNonEmpty(decoded.Model, payload.Model),
		Assets: assets,
		Usage: Usage{
			InputTokens:  firstPositive(decoded.Usage.InputTokens, decoded.Usage.PromptTokens),
			OutputTokens: decoded.Usage.OutputTokens,
		},
	}
	return batch, nil
}

// writeImageWireRequest serializes the image request while streaming layerfs
// image inputs through base64.NewEncoder. Scalar fields only are materialized.
func writeImageWireRequest(w io.Writer, payload imageWireRequest, imageInput MediaInput, referenceInputs []MediaInput, store *layerfs.Store) error {
	object := newJSONObject(w)
	if payload.Model != "" {
		if err := object.stringField("model", payload.Model); err != nil {
			return err
		}
	}
	if err := object.stringField("prompt", payload.Prompt); err != nil {
		return err
	}
	if err := object.optionalInt("n", payload.N); err != nil {
		return err
	}
	if err := object.optionalString("size", payload.Size); err != nil {
		return err
	}
	if err := object.optionalString("negative_prompt", payload.NegativePrompt); err != nil {
		return err
	}
	if !imageInput.IsZero() {
		if err := object.rawField("image_url", func(value io.Writer) error {
			return writeMediaInputJSON(value, imageInput, store)
		}); err != nil {
			return err
		}
	}
	if len(referenceInputs) > 0 {
		if err := object.rawField("reference_image_urls", func(value io.Writer) error {
			return writeMediaInputsArray(value, referenceInputs, store)
		}); err != nil {
			return err
		}
	}
	return object.close()
}

// parseImageAssets accepts either an OpenAI images envelope (data[] entries
// with url/b64_json) or a provider-shaped images[] list (strings or objects).
func parseImageAssets(raw []byte, maxBytes int64) ([]ProviderAsset, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, &Error{Family: FamilyImage, Op: "generate", Kind: KindUpstream, Message: "provider returned an empty body"}
	}
	if strings.HasPrefix(trimmed, "\"") || strings.HasPrefix(trimmed, "[") {
		// A bare JSON string (one URL) or a bare array of assets.
		var asString string
		if json.Unmarshal(raw, &asString) == nil {
			return []ProviderAsset{{URL: asString}}, nil
		}
		var list []json.RawMessage
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, &Error{Family: FamilyImage, Op: "generate", Kind: KindUpstream, Message: "provider returned invalid JSON", Err: err}
		}
		return parseImageAssetList(list, maxBytes)
	}
	var envelope imageWireResponse
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, &Error{Family: FamilyImage, Op: "generate", Kind: KindUpstream, Message: "provider returned invalid JSON", Err: err}
	}
	list := envelope.Data
	if len(list) == 0 {
		list = envelope.Images
	}
	if len(list) == 0 {
		return nil, &Error{Family: FamilyImage, Op: "generate", Kind: KindUpstream, Message: "provider returned no images"}
	}
	return parseImageAssetList(list, maxBytes)
}

func parseImageAssetList(list []json.RawMessage, maxBytes int64) ([]ProviderAsset, error) {
	assets := make([]ProviderAsset, 0, len(list))
	for _, item := range list {
		var asString string
		if json.Unmarshal(item, &asString) == nil {
			if strings.TrimSpace(asString) == "" {
				continue
			}
			assets = append(assets, ProviderAsset{URL: asString})
			continue
		}
		var wire imageWireAsset
		if err := json.Unmarshal(item, &wire); err != nil {
			continue
		}
		asset := ProviderAsset{
			URL:            strings.TrimSpace(wire.URL),
			Mime:           firstNonEmpty(wire.Mime, wire.MimeAlt),
			Width:          wire.Width,
			Height:         wire.Height,
			DurationMillis: wire.Duration,
		}
		if wire.B64JSON != "" {
			limit := maxBytes
			if limit <= 0 {
				limit = DefaultAssetBytes
			}
			if int64(len(wire.B64JSON)) > limit*4/3+4 {
				return nil, &Error{
					Family:  FamilyImage,
					Op:      "generate",
					Kind:    KindUpstream,
					Message: fmt.Sprintf("provider returned an inline image over the %d-byte limit", limit),
				}
			}
			data, err := base64.StdEncoding.DecodeString(wire.B64JSON)
			if err != nil {
				return nil, &Error{Family: FamilyImage, Op: "generate", Kind: KindUpstream, Message: "provider returned invalid base64 image data", Err: err}
			}
			asset.Data = data
		}
		if len(asset.Data) == 0 && asset.URL == "" {
			continue
		}
		assets = append(assets, asset)
	}
	if len(assets) == 0 {
		return nil, &Error{Family: FamilyImage, Op: "generate", Kind: KindUpstream, Message: "provider returned no usable images"}
	}
	return assets, nil
}

func firstPositive(values ...int) int {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}
