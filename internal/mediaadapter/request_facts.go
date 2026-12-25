package mediaadapter

// Pre-send request accounting for media tools (issue jixoai/keel#271).
//
// A media failure is often a body-size failure: a 413 means "too large", yet
// the failure envelope used to report only has_image_url. The facts below are
// derived from the same resolved inputs the wire streams and are safe to put in
// a tool result, a log or a model context:
//
//   - image_inputs: one {source, mime, bytes} summary per input. A URL input
//     reports only source:"url" because a URL may carry a token/query and its
//     size is unknown without fetching it. A data: input never echoes its
//     payload, only the declared MIME and decoded size.
//   - body_bytes_estimate: the serialized request body size, computed by
//     running the wire's own writer against a counting sink before the POST.
//     A layerfs blob contributes its exact base64-expanded length and is not
//     read (see bodySizeWriter).
//
// The same estimate is recorded on success as details.bodyBytes so a
// regression can compare "body size / upstream limit" without resubmitting.

import (
	"io"
	"strings"
)

// MediaInputFact is the credential-free, payload-free summary of one resolved
// image input. Source is "blob", "url" or "data"; Mime and Bytes are omitted
// when they are not known without fetching the input.
type MediaInputFact struct {
	Source     string `json:"source"`
	Mime       string `json:"mime,omitempty"`
	Bytes      int64  `json:"bytes,omitempty"`
	SHA256     string `json:"sha256,omitempty"`
	SnapshotID string `json:"snapshot_id,omitempty"`
}

// RequestFacts is the pre-send accounting attached to a media failure (and
// mirrored into success details as bodyBytes). It never contains a URL or an
// image payload.
type RequestFacts struct {
	ImageInputs       []MediaInputFact `json:"image_inputs,omitempty"`
	BodyBytesEstimate int64            `json:"body_bytes_estimate,omitempty"`
}

// requestFactsFor summarizes resolved inputs and measures the serialized body
// through write, the same function the wire will use to send it. A measurement
// failure (for example a blob without a store) leaves BodyBytesEstimate zero;
// the real send will surface the same failure.
func requestFactsFor(inputs []MediaInput, write func(io.Writer) error) *RequestFacts {
	facts := &RequestFacts{}
	for _, input := range inputs {
		if input.IsZero() {
			continue
		}
		facts.ImageInputs = append(facts.ImageInputs, mediaInputFact(input))
	}
	if write != nil {
		if size, err := measureJSONBody(write); err == nil {
			facts.BodyBytesEstimate = size
		}
	}
	return facts
}

// mediaInputFact summarizes one resolved input without echoing a URL or bytes.
func mediaInputFact(input MediaInput) MediaInputFact {
	if input.Stream != nil {
		source := strings.TrimSpace(input.Stream.Source)
		if source == "" {
			source = "stream"
		}
		return MediaInputFact{
			Source: source, Mime: input.Stream.Mime, Bytes: input.Stream.Size,
			SHA256: input.Stream.SHA256, SnapshotID: input.Stream.SnapshotID,
		}
	}
	if input.Blob != nil {
		return MediaInputFact{Source: "blob", Mime: input.Blob.Mime, Bytes: input.Blob.Size}
	}
	if hasPrefixFold(input.URL, "data:") {
		mime, bytes := input.DataMime, input.DataBytes
		if mime == "" {
			// A direct provider caller may hand a raw data URL that never went
			// through ReferenceResolver; summarize it cheaply, still without
			// decoding or copying the payload.
			mime, bytes = dataURLSummary(input.URL)
		}
		return MediaInputFact{Source: "data", Mime: mime, Bytes: bytes}
	}
	return MediaInputFact{Source: "url"}
}

// dataURLSummary parses the media type and decoded payload length of a data
// URL without decoding it. It is a fallback for inputs that bypassed the
// resolver; the resolver records exact facts while validating.
func dataURLSummary(reference string) (string, int64) {
	comma := strings.IndexByte(reference, ',')
	if comma < 0 {
		return "", 0
	}
	meta := reference[len("data:"):comma]
	parts := strings.Split(meta, ";")
	mime := strings.ToLower(strings.TrimSpace(parts[0]))
	encoded := false
	for _, part := range parts[1:] {
		if strings.EqualFold(strings.TrimSpace(part), "base64") {
			encoded = true
		}
	}
	payload := reference[comma+1:]
	if !encoded {
		decoded, ok := percentDecodedLen(payload)
		if !ok {
			return mime, int64(len(payload))
		}
		return mime, decoded
	}
	// Valid standard base64 has a multiple of four characters and at most two
	// padding characters. The resolver validates the payload before this
	// fallback can matter; a malformed one is summarized by its upper bound.
	padding := 0
	for index := len(payload) - 1; index >= 0 && padding < 2 && payload[index] == '='; index-- {
		padding++
	}
	if len(payload)%4 != 0 {
		return mime, int64(len(payload)) / 4 * 3
	}
	decoded := int64(len(payload)/4*3 - padding)
	if decoded < 0 {
		decoded = 0
	}
	return mime, decoded
}

// attachRequestFacts records pre-send facts on a typed adapter error without
// overwriting facts an inner provider already attached (for example the
// synchronous fallback of the openai-videos wire).
func attachRequestFacts(err error, facts *RequestFacts) error {
	if err == nil || facts == nil {
		return err
	}
	var typed *Error
	if asAdapterError(err, &typed) {
		if typed.RequestFacts == nil {
			copied := *typed
			copied.RequestFacts = facts
			return &copied
		}
	}
	return err
}

// mediaInputList flattens one primary input and its references in wire order,
// skipping absent entries.
func mediaInputList(primary MediaInput, references []MediaInput) []MediaInput {
	inputs := make([]MediaInput, 0, len(references)+1)
	if !primary.IsZero() {
		inputs = append(inputs, primary)
	}
	for _, input := range references {
		if !input.IsZero() {
			inputs = append(inputs, input)
		}
	}
	return inputs
}
