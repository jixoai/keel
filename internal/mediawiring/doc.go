// Package mediawiring assembles internal/mediaadapter into the product runtime.
//
// # What this package owns
//
// mediaadapter is a library: it takes an injected provider, endpoint, credential
// and artifact store. This package is the seam that reads the tenant's model
// configuration (the same modelcfg resolution the llm service runs), resolves a
// media provider's credential with the same ordering an attempt uses, builds the
// per-family adapter, and hands the model-facing tools back to the host
// assembly. cmd/keel passes Build as servicehost.ProductOptions.MediaTools so
// the tools are rebuilt with every generation (a settings write that adds or
// changes a media provider applies to the next run).
//
// # Families
//
// image and video are wired as the image_generate and video_generate tools. The
// tool name is the capability; the backend/model is deployment configuration
// and never a model-chosen argument.
//
// TTS and STT are wired as speech_tts and speech_stt. TTS returns a layerfs
// audio reference. STT resolves a layerfs input reference, sends the bytes to
// the tenant's transcription provider, persists the same bytes as provenance
// and returns transcript/segments plus the reference. Neither tool inlines
// audio. The human-facing demo routes under /v1/media/audio remain a separate
// UI/demo surface, not the tenant runtime.
//
// The decision family has two surfaces. ValidateModels runs the DecisionClient
// Preflight over a decision provider's saved binding, so an unsupported question
// type, an over-limit rubric, a remote image URL or an invalid policy is a field
// error before it can reach a run. At runtime decision_ask executes the saved
// binding (or a call-supplied state/questions) with the binding's policy; the
// model cannot switch enforce to shadow or fail-open. It never calls a provider
// during validation and never fabricates an answer.
//
// vision_ground is the visual grounding tool. It accepts a Desk observe frame
// (streamed through the paired loopback client) or a layerfs/data/https image
// reference, asks a tenant-configured TypeSafe decision model or a
// vision-capable OpenAI-compatible llm where a UI element is, and returns a
// normalized bbox plus a suggested action. The provider/model is tenant
// configuration; the tool schema has no model argument.
//
// # Per-Bot media selection
//
// image and video use a route map over every model the tenant declares. The
// runner stamps the attempt's Bot media choice (issue #133 PR2) on the tool
// context; a complete image/video reference selects that exact provider/model,
// and a zero family keeps the tenant family default. A reference the live
// resolution cannot execute — deleted provider/model, disabled model, wrong
// family, non-executable provider, missing credential, or a stored half
// reference — is a typed config failure that never falls back and never touches
// the wire. The selection is transport context, never a model argument.
//
// The host wires a family tool only when the tenant document has an executable
// default (the pre-PR2 behavior). When a Bot selection names a family the host
// did not wire (deleted provider/model, absent family, disabled-only,
// demo-only, or a half reference), FailClosedMediaTools supplies the real tool
// shape backed by the same typed config failure; the runner appends it only for
// a Harness-granted name the host registry does not serve.
//
// # Failure shape
//
// A configured family with no usable credential still gets its tool, backed by
// a provider that fails with the typed missing_credentials error: the model can
// call the capability and sees a retryable/typed failure instead of a silently
// missing tool, and no unauthenticated request leaves the process. Missing
// channel configuration (no base URL/model/artifact store) omits the tool and
// records a provider-scoped issue for the settings write path.
//
// # Media references
//
// Successful media tools carry a details.media payload naming layerfs
// references and objective usage. This reuses the existing tool.result event;
// no media-specific kernel kind is required. The payload has no price field,
// and kernel blob_refs only counts platform UUID blobs, so a layerfs sha256
// reference stays owned by layerfs retention.
package mediawiring
