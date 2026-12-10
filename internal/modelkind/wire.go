package modelkind

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Wire protocol identifiers. A provider declares one wire per model kind it
// serves; the wire names the request/response protocol and endpoint. The model
// kind never implies a protocol by itself (an aggregator can serve a video model
// through a non-OpenAI endpoint tomorrow), so the provider is the only place
// that answers "how do I call it".
const (
	WireOpenAIChatCompletions    = "openai-chat-completions"
	WireOpenAIResponses          = "openai-responses"
	WireAnthropicMessages        = "anthropic-messages"
	WireOpenAIImages             = "openai-images"
	WireOpenAIVideos             = "openai-videos"
	WireOpenAIAudioSpeech        = "openai-audio-speech"
	WireOpenAIAudioTranscription = "openai-audio-transcriptions"
	WireOpenAIRealtime           = "openai-realtime"
	WireOpenAIEmbeddings         = "openai-embeddings"
	WireCohereRerank             = "cohere-rerank"
	WireDemo                     = "demo"
)

var wireTypes = []string{
	WireOpenAIChatCompletions, WireOpenAIResponses, WireAnthropicMessages,
	WireOpenAIImages, WireOpenAIVideos, WireOpenAIAudioSpeech,
	WireOpenAIAudioTranscription, WireOpenAIRealtime, WireOpenAIEmbeddings,
	WireCohereRerank, WireDemo,
}

// WireTypes returns the wire-protocol vocabulary in a stable order.
func WireTypes() []string {
	return append([]string(nil), wireTypes...)
}

// Video job modes. The async job (create → poll → content) is a provider wire
// fact, not a model capability: the same video model family can be served by a
// synchronous endpoint and by an asynchronous job API.
const (
	VideoJobAsync = "async"
	VideoJobSync  = "sync"
)

// Wire is one protocol binding of a provider. BaseURL is the endpoint prefix for
// the kind; Headers are static, non-secret header values. Job is only meaningful
// for WireOpenAIVideos (async|sync) and is rejected on every other wire.
type Wire struct {
	Type    string            `json:"type"`
	BaseURL string            `json:"baseUrl,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Job     string            `json:"job,omitempty"`
}

// Access references a credential. Env is an environment variable *name*; Ref is
// a tenant secret reference. Neither field may ever contain a credential value.
type Access struct {
	Type string `json:"type"`
	Env  string `json:"env,omitempty"`
	Ref  string `json:"ref,omitempty"`
}

// DecisionProviderConfig is the decision family's provider-level configuration:
// which System One adapter answers, and its protocol version. It is legal only
// on a provider that declares a decision wire.
type DecisionProviderConfig struct {
	Adapter         string `json:"adapter,omitempty"`
	ProtocolVersion string `json:"protocolVersion,omitempty"`
}

// ProviderCapabilities is the provider-level fact sheet. Native web search is
// deliberately here, not on a model: the search integration is a property of the
// provider account/endpoint, shared by every text model it serves.
type ProviderCapabilities struct {
	NativeWebSearch bool                    `json:"nativeWebSearch,omitempty"`
	Decision        *DecisionProviderConfig `json:"decision,omitempty"`
}

func allowedWireTypes(kind Kind) []string {
	switch kind {
	case KindText:
		return []string{WireOpenAIChatCompletions, WireOpenAIResponses, WireAnthropicMessages, WireDemo}
	case KindImage:
		return []string{WireOpenAIImages, WireDemo}
	case KindVideo:
		return []string{WireOpenAIVideos, WireDemo}
	case KindRealtime:
		return []string{WireOpenAIRealtime, WireDemo}
	case KindDecision:
		return []string{WireOpenAIChatCompletions, WireOpenAIResponses, WireAnthropicMessages, WireDemo}
	case KindTTS:
		return []string{WireOpenAIAudioSpeech, WireDemo}
	case KindASR:
		return []string{WireOpenAIAudioTranscription, WireDemo}
	case KindEmbedding:
		return []string{WireOpenAIEmbeddings, WireDemo}
	case KindRerank:
		return []string{WireCohereRerank, WireDemo}
	default:
		return nil
	}
}

func validWireType(value string) bool {
	for _, known := range wireTypes {
		if value == known {
			return true
		}
	}
	return false
}

// validateWire checks one kind's wire binding.
func validateWire(kind Kind, wire Wire) error {
	wireType := strings.TrimSpace(wire.Type)
	if wireType == "" {
		return errors.New("type is required")
	}
	// The published schema matches the enum exactly, so a padded token must be
	// refused here rather than silently trimmed: otherwise the editor and the
	// server disagree about a document's validity.
	if wire.Type != wireType {
		return errors.New("type must not have surrounding whitespace")
	}
	if !validWireType(wireType) {
		return fmt.Errorf("type %q is not supported (want %s)", wireType, strings.Join(wireTypes, "|"))
	}
	allowed := allowedWireTypes(kind)
	ok := false
	for _, candidate := range allowed {
		if wireType == candidate {
			ok = true
			break
		}
	}
	if !ok {
		return fmt.Errorf("type %q is not valid for kind %q (want %s)", wireType, kind, strings.Join(allowed, "|"))
	}
	if wireType != WireDemo {
		if wire.BaseURL == "" {
			return errors.New("baseUrl is required")
		}
		// A realtime channel may be addressed by a WebSocket URL; every other
		// wire speaks HTTP(S).
		if kind == KindRealtime {
			if err := validateBaseURL(wire.BaseURL, "http", "https", "ws", "wss"); err != nil {
				return fmt.Errorf("baseUrl: %w", err)
			}
		} else if err := validateBaseURL(wire.BaseURL, "http", "https"); err != nil {
			return fmt.Errorf("baseUrl: %w", err)
		}
	} else if wire.BaseURL != "" {
		return errors.New("baseUrl is not allowed for the demo wire")
	}
	if err := validateHeaders(wire.Headers); err != nil {
		return err
	}
	switch wireType {
	case WireOpenAIVideos:
		if wire.Job == "" {
			return fmt.Errorf("job is required for %s (want %s|%s)", WireOpenAIVideos, VideoJobAsync, VideoJobSync)
		}
		if wire.Job != VideoJobAsync && wire.Job != VideoJobSync {
			return fmt.Errorf("job %q is not supported (want %s|%s)", wire.Job, VideoJobAsync, VideoJobSync)
		}
	default:
		if wire.Job != "" {
			return fmt.Errorf("job is only legal for %s", WireOpenAIVideos)
		}
	}
	return nil
}

var (
	envNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// secretRefPattern mirrors internal/host/config.go and internal/modelcfg:
	// a credential is always an indirection, never a literal value.
	secretRefPattern = regexp.MustCompile(`^(?:\$\{[A-Za-z_][A-Za-z0-9_]{0,63}\}|(?:env|secret):[A-Za-z_][A-Za-z0-9_]{0,63})$`)
)

// validateAccess checks the credential reference vocabulary. The credential
// value itself never appears in a document.
func validateAccess(access Access) error {
	switch access.Type {
	case "api-key":
		if access.Env == "" && access.Ref == "" {
			return errors.New("access.env or access.ref is required for api-key")
		}
		if access.Env != "" && !envNamePattern.MatchString(access.Env) {
			return fmt.Errorf("access.env %q must be an environment variable name, never a credential", access.Env)
		}
		if access.Ref != "" && !secretRefPattern.MatchString(access.Ref) {
			return errors.New("access.ref must be a secret reference (${NAME}, env:NAME, or secret:NAME); literal secrets are not allowed")
		}
	case "none":
		if access.Env != "" || access.Ref != "" {
			return errors.New("access.none must not declare env or ref")
		}
	case "":
		return errors.New("access.type is required (want api-key|none)")
	default:
		return fmt.Errorf("access.type %q is not supported (want api-key|none)", access.Type)
	}
	// The schema's access.type enum matches exactly, and it also constrains
	// env/ref shapes; a padded or mixed-case type must be refused here too.
	if access.Type != strings.TrimSpace(access.Type) {
		return fmt.Errorf("access.type %q must not have surrounding whitespace", access.Type)
	}
	return nil
}

func validateBaseURL(raw string, schemes ...string) error {
	if strings.TrimSpace(raw) != raw {
		return errors.New("must not have surrounding whitespace")
	}
	if strings.ContainsAny(raw, " \t\r\n") {
		return errors.New("must not contain whitespace")
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return err
	}
	allowed := false
	for _, scheme := range schemes {
		if strings.EqualFold(parsed.Scheme, scheme) {
			allowed = true
			break
		}
	}
	if !allowed {
		return fmt.Errorf("must use %s", strings.Join(schemes, " or "))
	}
	if parsed.Host == "" {
		return errors.New("must include a host")
	}
	if parsed.User != nil {
		return errors.New("must not embed credentials; use access")
	}
	return nil
}

func validateHeaders(headers map[string]string) error {
	for name, value := range headers {
		if strings.TrimSpace(name) == "" {
			return errors.New("headers contains an empty header name")
		}
		if strings.ContainsAny(name, " \t\r\n:") {
			return fmt.Errorf("headers name %q is invalid", name)
		}
		if strings.ContainsAny(value, "\r\n") {
			return fmt.Errorf("headers[%q] must not contain line breaks", name)
		}
		switch strings.ToLower(name) {
		case "authorization", "proxy-authorization", "x-api-key", "api-key", "x-goog-api-key":
			// Any non-empty raw value is refused, including a whitespace-only
			// one: the published schema pins these names to maxLength 0, so
			// the decoder must refuse exactly the same values or an editor
			// would block a document the server accepts.
			if value != "" {
				return fmt.Errorf("headers[%q] must not carry a credential; use access", name)
			}
		}
	}
	return nil
}

func validateIdentifier(value, field string) error {
	if value == "" {
		return fmt.Errorf("%s is required", field)
	}
	if strings.TrimSpace(value) != value {
		return fmt.Errorf("%s %q must not have surrounding whitespace", field, value)
	}
	for _, r := range value {
		if r <= 0x20 || r == 0x7f {
			return fmt.Errorf("%s %q must not contain whitespace or control characters", field, value)
		}
	}
	return nil
}
