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

// VideoRequest is one video generation call. The shape mirrors Hermes
// video_generate: prompt is required; the rest are capability-gated options
// that a provider may clamp or ignore.
type VideoRequest struct {
	Model              string
	Prompt             string
	NegativePrompt     string
	DurationSeconds    int
	AspectRatio        string
	Resolution         string
	ImageURL           string
	ReferenceImageURLs []string
	Seed               *int
	Audio              *bool
	// ImageInput and ReferenceImageInputs are the resolved structured form.
	// A layerfs sha256 reference becomes a Blob and is streamed by the wire;
	// URL/data references carry the pass-through string. Providers prefer these
	// fields when set and fall back to the legacy strings otherwise.
	ImageInput           MediaInput
	ReferenceImageInputs []MediaInput
}

// VideoBatch is a provider response before persistence.
type VideoBatch struct {
	Model  string
	Assets []ProviderAsset
	Usage  Usage
	// TaskID is the provider's asynchronous job handle when the wire created
	// one. It is the durable handle an external job surfaces on timeout/failure;
	// providers that generate synchronously leave it empty.
	TaskID string
	// BodyBytes is the serialized request body size the wire measured before
	// sending. Zero for providers that do not build an HTTP body.
	BodyBytes int64
}

// VideoProvider is the capability interface a video backend implements.
type VideoProvider interface {
	GenerateVideo(ctx context.Context, req VideoRequest) (VideoBatch, error)
}

// VideoResult is the adapter result: references only.
type VideoResult struct {
	Model  string     `json:"model"`
	Videos []Artifact `json:"videos"`
	Usage  Usage      `json:"usage"`
	// TaskID is the provider's asynchronous job handle when one exists. It is
	// deliberately not part of the model-facing JSON; the external media job
	// surface persists it so a restart can resume the same provider task.
	TaskID string `json:"-"`
	// BodyBytes is the wire's pre-send serialized body size (see VideoBatch).
	BodyBytes int64 `json:"-"`
}

// VideoAdapter validates a call, invokes the provider behind the panic
// boundary, persists every asset and counts objective usage.
type VideoAdapter struct {
	Provider      VideoProvider
	Store         ArtifactStore
	Fetcher       AssetFetcher
	MaxAssetBytes int64
	// References resolves sha256:/data:/https: image inputs (i2v) before the
	// provider call. Nil still validates and passes data/https references
	// through, but a sha256 reference then fails closed (no layerfs store).
	References *ReferenceResolver
}

// MaxVideosPerCall bounds one call; providers normally return one.
const MaxVideosPerCall = 4

// Generate implements the video family.
func (a *VideoAdapter) Generate(ctx context.Context, session string, req VideoRequest) (VideoResult, error) {
	if a == nil || a.Provider == nil {
		return VideoResult{}, configError(FamilyVideo, "generate", "video provider is not configured")
	}
	if a.Store == nil {
		return VideoResult{}, configError(FamilyVideo, "generate", "artifact store is not configured")
	}
	req.Prompt = strings.TrimSpace(req.Prompt)
	if req.Prompt == "" {
		return VideoResult{}, requestError(FamilyVideo, "generate", "prompt is required", []FieldError{{
			Field: "prompt", Message: "prompt is required",
		}})
	}
	if err := validatePrompt(FamilyVideo, req.Prompt); err != nil {
		return VideoResult{}, err
	}
	if req.DurationSeconds < 0 || req.DurationSeconds > 300 {
		return VideoResult{}, requestError(FamilyVideo, "generate",
			"duration must be between 0 and 300 seconds", []FieldError{{
				Field: "duration", Message: "must be between 0 and 300 seconds",
			}})
	}
	if len(req.ReferenceImageURLs) > MaxReferenceImages {
		return VideoResult{}, requestError(FamilyVideo, "generate",
			fmt.Sprintf("at most %d reference images are accepted", MaxReferenceImages), []FieldError{{
				Field:   "reference_image_urls",
				Message: fmt.Sprintf("at most %d reference images are accepted", MaxReferenceImages),
			}})
	}
	imageInput, referenceInputs, err := ResolveImageInputs(ctx, a.References, FamilyVideo, req.ImageURL, req.ReferenceImageURLs)
	if err != nil {
		return VideoResult{}, err
	}
	req.ImageInput = imageInput
	req.ReferenceImageInputs = referenceInputs
	req.ImageURL = imageInput.LegacyURL()
	req.ReferenceImageURLs = LegacyMediaURLs(referenceInputs)

	batch, err := guard(FamilyVideo, "generate", func() (VideoBatch, error) {
		return a.Provider.GenerateVideo(ctx, req)
	})
	if err != nil {
		return VideoResult{}, providerError(FamilyVideo, "generate", err)
	}
	if len(batch.Assets) == 0 {
		return VideoResult{}, &Error{
			Family:  FamilyVideo,
			Op:      "generate",
			Kind:    KindUpstream,
			Message: "provider returned no videos",
		}
	}
	if len(batch.Assets) > MaxVideosPerCall {
		batch.Assets = batch.Assets[:MaxVideosPerCall]
	}

	result := VideoResult{Model: firstNonEmpty(batch.Model, req.Model), Usage: batch.Usage, TaskID: batch.TaskID, BodyBytes: batch.BodyBytes}
	// The persisted assets are the objective count; a provider-reported video
	// count (or one from a batch that was truncated above) must not double-count.
	result.Usage.Videos = 0
	result.Usage.Bytes = 0
	for _, asset := range batch.Assets {
		if artifact, streamed, err := persistStreamedAsset(ctx, a.Fetcher, a.Store, FamilyVideo, session, asset, a.MaxAssetBytes); streamed {
			if err != nil {
				var adapterErr *Error
				if ok := asAdapterError(err, &adapterErr); ok {
					return VideoResult{}, adapterErr
				}
				return VideoResult{}, artifactError(FamilyVideo, "store", err)
			}
			result.Videos = append(result.Videos, artifact)
			result.Usage.Videos++
			result.Usage.Bytes += artifact.Size
			continue
		}
		data, mime, err := a.assetBytes(ctx, asset)
		if err != nil {
			return VideoResult{}, err
		}
		artifact, err := a.Store.Put(ctx, ArtifactInput{
			Session:        session,
			Kind:           ArtifactVideo,
			Mime:           firstNonEmpty(asset.Mime, mime),
			Data:           data,
			Width:          asset.Width,
			Height:         asset.Height,
			DurationMillis: asset.DurationMillis,
		})
		if err != nil {
			var adapterErr *Error
			if asAdapterError(err, &adapterErr) {
				return VideoResult{}, adapterErr
			}
			return VideoResult{}, artifactError(FamilyVideo, "store", err)
		}
		result.Videos = append(result.Videos, artifact)
		result.Usage.Videos++
		result.Usage.Bytes += artifact.Size
	}
	return result, nil
}

func (a *VideoAdapter) assetBytes(ctx context.Context, asset ProviderAsset) ([]byte, string, error) {
	switch {
	case len(asset.Data) > 0:
		if err := checkAssetSize(FamilyVideo, len(asset.Data), a.MaxAssetBytes); err != nil {
			return nil, "", err
		}
		return asset.Data, asset.Mime, nil
	case strings.TrimSpace(asset.URL) != "":
		if a.Fetcher == nil {
			return nil, "", &Error{
				Family:  FamilyVideo,
				Op:      "fetch",
				Kind:    KindConfig,
				Message: "provider returned an asset URL but no asset fetcher is configured",
			}
		}
		fetched, err := a.Fetcher.Fetch(ctx, asset.URL)
		if err != nil {
			return nil, "", providerError(FamilyVideo, "fetch", err)
		}
		if err := checkAssetSize(FamilyVideo, len(fetched.Data), a.MaxAssetBytes); err != nil {
			return nil, "", err
		}
		return fetched.Data, fetched.Mime, nil
	default:
		return nil, "", &Error{
			Family:  FamilyVideo,
			Op:      "generate",
			Kind:    KindUpstream,
			Message: "provider returned an asset with no bytes and no URL",
		}
	}
}

func checkAssetSize(family string, size int, limit int64) error {
	if limit <= 0 {
		limit = DefaultAssetBytes
	}
	if int64(size) > limit {
		return &Error{
			Family:  family,
			Op:      "store",
			Kind:    KindUpstream,
			Message: fmt.Sprintf("generated asset exceeds the %d-byte limit", limit),
		}
	}
	return nil
}

// HTTPVideoProvider is the request/response wire client for a video backend.
// The wire is deliberately capability-shaped rather than vendor-shaped; a
// deployment points BaseURL at its gateway, and the gateway maps the fields it
// supports.
type HTTPVideoProvider struct {
	wire  *wireClient
	model string
	path  string
	store *layerfs.Store
	name  string
}

// HTTPVideoConfig configures one video endpoint.
type HTTPVideoConfig struct {
	BaseURL string
	APIKey  string
	Model   string
	// Path defaults to /videos/generations.
	Path             string
	Client           *http.Client
	MaxResponseBytes int64
	// Store is the layerfs store used to stream sha256 image inputs. Nil is
	// legal for URL/data references; a Blob input then fails closed.
	Store *layerfs.Store
}

// NewHTTPVideoProvider validates and builds one video wire client.
func NewHTTPVideoProvider(cfg HTTPVideoConfig) (*HTTPVideoProvider, error) {
	wire, err := newWireClient(cfg.BaseURL, cfg.APIKey, cfg.Client, cfg.MaxResponseBytes)
	if err != nil {
		return nil, err
	}
	path := strings.TrimSpace(cfg.Path)
	if path == "" {
		path = "/videos/generations"
	}
	return &HTTPVideoProvider{wire: wire, model: strings.TrimSpace(cfg.Model), path: path, store: cfg.Store, name: "http-videos"}, nil
}

var _ VideoProvider = (*HTTPVideoProvider)(nil)

// Name reports the wire family, for diagnostics.
func (p *HTTPVideoProvider) Name() string { return p.name }

type videoWireRequest struct {
	Model          string `json:"model,omitempty"`
	Prompt         string `json:"prompt"`
	NegativePrompt string `json:"negative_prompt,omitempty"`
	Duration       int    `json:"duration,omitempty"`
	AspectRatio    string `json:"aspect_ratio,omitempty"`
	Resolution     string `json:"resolution,omitempty"`
	Seed           *int   `json:"seed,omitempty"`
	Audio          *bool  `json:"audio,omitempty"`
}

type videoWireAsset struct {
	URL      string `json:"url"`
	B64JSON  string `json:"b64_json"`
	Mime     string `json:"mime_type"`
	MimeAlt  string `json:"mime"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Duration int64  `json:"duration_ms"`
}

type videoWireResponse struct {
	Model  string            `json:"model"`
	Data   []json.RawMessage `json:"data"`
	Videos []json.RawMessage `json:"videos"`
	Video  string            `json:"video"`
	Usage  struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
		PromptTokens int `json:"prompt_tokens"`
	} `json:"usage"`
}

// GenerateVideo implements VideoProvider.
func (p *HTTPVideoProvider) GenerateVideo(ctx context.Context, req VideoRequest) (batch VideoBatch, err error) {
	if p == nil || p.wire == nil {
		return VideoBatch{}, configError(FamilyVideo, "generate", "video wire is not configured")
	}
	payload := videoWireRequest{
		Model:          firstNonEmpty(req.Model, p.model),
		Prompt:         strings.TrimSpace(req.Prompt),
		NegativePrompt: strings.TrimSpace(req.NegativePrompt),
		Duration:       req.DurationSeconds,
		AspectRatio:    strings.TrimSpace(req.AspectRatio),
		Resolution:     strings.TrimSpace(req.Resolution),
		Seed:           req.Seed,
		Audio:          req.Audio,
	}
	imageInput := effectiveMediaInput(req.ImageInput, req.ImageURL)
	referenceInputs := effectiveMediaInputs(req.ReferenceImageInputs, req.ReferenceImageURLs)
	writeBody := func(w io.Writer) error {
		return writeVideoWireRequest(w, payload, imageInput, referenceInputs, p.store)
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
	raw, _, err := p.wire.postStream(ctx, FamilyVideo, "generate", p.path, body, syncVideoIdempotencyHeaders(ctx))
	if err != nil {
		return VideoBatch{}, err
	}
	assets, model, usage, err := parseVideoAssets(raw, p.wire.maxResponse)
	if err != nil {
		return VideoBatch{}, err
	}
	batch = VideoBatch{
		Model:  firstNonEmpty(model, payload.Model),
		Assets: assets,
		Usage:  usage,
	}
	return batch, nil
}

// writeVideoWireRequest serializes the legacy synchronous video request while
// streaming layerfs image inputs through base64.NewEncoder.
func writeVideoWireRequest(w io.Writer, payload videoWireRequest, imageInput MediaInput, referenceInputs []MediaInput, store *layerfs.Store) error {
	object := newJSONObject(w)
	if payload.Model != "" {
		if err := object.stringField("model", payload.Model); err != nil {
			return err
		}
	}
	if err := object.stringField("prompt", payload.Prompt); err != nil {
		return err
	}
	if err := object.optionalString("negative_prompt", payload.NegativePrompt); err != nil {
		return err
	}
	if err := object.optionalInt("duration", payload.Duration); err != nil {
		return err
	}
	if err := object.optionalString("aspect_ratio", payload.AspectRatio); err != nil {
		return err
	}
	if err := object.optionalString("resolution", payload.Resolution); err != nil {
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
	if err := object.optionalIntPtr("seed", payload.Seed); err != nil {
		return err
	}
	if err := object.optionalBool("audio", payload.Audio); err != nil {
		return err
	}
	return object.close()
}

// syncVideoIdempotencyHeaders adds the second-line idempotency defense to the
// legacy synchronous wire. It uses a distinct namespace from the job endpoint
// so a provider cannot confuse a failed job create (404) with the fallback
// generation. Missing tool call context simply omits the header.
func syncVideoIdempotencyHeaders(ctx context.Context) map[string]string {
	session, ok := artifactSession(ctx)
	if !ok {
		return nil
	}
	callID, ok := ToolCallIDFromContext(ctx)
	if !ok {
		return nil
	}
	key, err := videoJobJournalKey(session, callID)
	if err != nil {
		return nil
	}
	return map[string]string{"Idempotency-Key": videoJobIdempotencyKey("sync\x00" + key)}
}

func parseVideoAssets(raw []byte, maxBytes int64) ([]ProviderAsset, string, Usage, error) {
	var envelope videoWireResponse
	if err := json.Unmarshal(raw, &envelope); err != nil {
		var asString string
		if json.Unmarshal(raw, &asString) == nil && strings.TrimSpace(asString) != "" {
			return []ProviderAsset{{URL: asString}}, "", Usage{}, nil
		}
		return nil, "", Usage{}, &Error{Family: FamilyVideo, Op: "generate", Kind: KindUpstream, Message: "provider returned invalid JSON", Err: err}
	}
	list := envelope.Data
	if len(list) == 0 {
		list = envelope.Videos
	}
	if len(list) == 0 && strings.TrimSpace(envelope.Video) != "" {
		return []ProviderAsset{{URL: envelope.Video}}, envelope.Model, Usage{}, nil
	}
	if len(list) == 0 {
		return nil, "", Usage{}, &Error{Family: FamilyVideo, Op: "generate", Kind: KindUpstream, Message: "provider returned no videos"}
	}
	assets := make([]ProviderAsset, 0, len(list))
	for _, item := range list {
		var asString string
		if json.Unmarshal(item, &asString) == nil {
			if strings.TrimSpace(asString) != "" {
				assets = append(assets, ProviderAsset{URL: asString})
			}
			continue
		}
		var wire videoWireAsset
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
				return nil, "", Usage{}, &Error{
					Family:  FamilyVideo,
					Op:      "generate",
					Kind:    KindUpstream,
					Message: fmt.Sprintf("provider returned an inline video over the %d-byte limit", limit),
				}
			}
			data, err := base64.StdEncoding.DecodeString(wire.B64JSON)
			if err != nil {
				return nil, "", Usage{}, &Error{Family: FamilyVideo, Op: "generate", Kind: KindUpstream, Message: "provider returned invalid base64 video data", Err: err}
			}
			asset.Data = data
		}
		if len(asset.Data) == 0 && asset.URL == "" {
			continue
		}
		assets = append(assets, asset)
	}
	if len(assets) == 0 {
		return nil, "", Usage{}, &Error{Family: FamilyVideo, Op: "generate", Kind: KindUpstream, Message: "provider returned no usable videos"}
	}
	usage := Usage{
		InputTokens:  firstPositive(envelope.Usage.InputTokens, envelope.Usage.PromptTokens),
		OutputTokens: envelope.Usage.OutputTokens,
	}
	return assets, envelope.Model, usage, nil
}
