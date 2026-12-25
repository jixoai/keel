package modelkind

import (
	"fmt"
	"strings"
)

// Kind is the top-level model class. It is the single classification fact the
// runtime, the settings surface and a Bot filter on; a model is never typed by
// its name, its provider or a UI-only special case.
//
// The vocabulary is closed for a running build: adding a kind means adding a
// constant, a capability struct and its wire protocol (see wire.go), not
// accepting an unknown token. An unknown kind is rejected at decode time so a
// typo cannot silently become a new family with no capability contract.
type Kind string

const (
	// KindText is a conversational text model. Its input may accept images,
	// audio, video or PDFs in addition to text; its output is text.
	KindText Kind = "text"
	// KindImage generates or edits images; input is normally text plus an
	// optional reference image.
	KindImage Kind = "image"
	// KindVideo generates video; input is text plus optional image/video
	// references, output is a video (with an optional audio track).
	KindVideo Kind = "video"
	// KindRealtime is a live duplex channel (text and audio) with VAD and
	// interruption semantics.
	KindRealtime Kind = "realtime"
	// KindDecision is a System One decision endpoint: structured questions in,
	// constrained JSON out. It is executable but opens no conversation surface.
	KindDecision Kind = "decision"
	// KindTTS synthesizes speech from text.
	KindTTS Kind = "tts"
	// KindASR transcribes speech to text.
	KindASR Kind = "asr"
	// KindEmbedding produces vectors from text (and optionally other inputs).
	KindEmbedding Kind = "embedding"
	// KindRerank scores a query against a set of documents.
	KindRerank Kind = "rerank"
)

// kinds is the closed vocabulary in a stable display order. It is the order the
// settings surface and reference table render.
var kinds = []Kind{
	KindText, KindImage, KindVideo, KindRealtime, KindDecision, KindTTS, KindASR, KindEmbedding, KindRerank,
}

// Kinds returns a fresh copy of the model-kind vocabulary in display order.
func Kinds() []Kind {
	return append([]Kind(nil), kinds...)
}

// KindTokens returns the vocabulary as strings, for diagnostics and API
// responses.
func KindTokens() []string {
	out := make([]string, len(kinds))
	for i, kind := range kinds {
		out[i] = string(kind)
	}
	return out
}

// Valid reports whether k is one of the known model kinds.
func (k Kind) Valid() bool {
	for _, known := range kinds {
		if k == known {
			return true
		}
	}
	return false
}

// ParseKind validates a model-kind token. The empty string is a missing kind,
// not a default: the v2 document requires an explicit kind on every model.
func ParseKind(raw string) (Kind, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", fmt.Errorf("kind is required (want one of %s)", strings.Join(KindTokens(), "|"))
	}
	kind := Kind(value)
	if !kind.Valid() {
		return "", fmt.Errorf("kind %q is not a model kind (want one of %s)", value, strings.Join(KindTokens(), "|"))
	}
	return kind, nil
}

// SurfaceKind maps a model kind onto the session surface a client opens. A
// decision/embedding/rerank model has no dedicated panel and maps to the
// generic surface; a TTS and ASR model share the speech workbench.
func (k Kind) SurfaceKind() string {
	switch k {
	case KindText:
		return "llm"
	case KindImage:
		return "image"
	case KindVideo:
		return "video"
	case KindRealtime:
		return "realtime"
	case KindTTS, KindASR:
		return "speech"
	default:
		return "generic"
	}
}
