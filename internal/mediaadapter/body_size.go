package mediaadapter

// Request-body size diagnostics (issue jixoai/keel#271).
//
// A 413 from an upstream gateway says only "too large": the number is the one
// fact a caller needs and the one fact a 413 does not carry. The size is
// knowable before the request is sent: a media input is either a pass-through
// string already in memory, or a layerfs BlobReference whose Size the resolver
// read from the CAS entry (references.go). The serialized length of a blob
// needs no second read: its base64 expansion is the fixed formula
// 4*ceil(size/3), plus the fixed `data:` prefix and the JSON quotes.
//
// The measurement below runs the real streaming writer (stream_json.go)
// against a byte-counting sink, so the reported bytes and the bytes eventually
// sent come from the same code path instead of two estimators that can drift.
// writeMediaInputJSON recognizes the sink and substitutes the blob formula for
// the stream: measuring never opens the layerfs object (a 32MiB image is not
// read twice), and measuring a URL input applies the same escaping writer that
// serializes it for real.
//
// The facts are reporting-only. They never contain a URL (host, path or
// query), a credential, or any inline/base64 bytes: a data URL contributes its
// declared MIME and payload length and nothing else.

import (
	"io"
	"strings"
)

// MediaInputFact is one media input as the diagnostic envelope reports it.
// Source is "blob" (a layerfs reference), "data" (a data: URL) or "url" (a
// pass-through https URL). Bytes is the original byte count for a blob and the
// payload byte length for a data URL; a URL input reports no bytes and no URL.
type MediaInputFact struct {
	Source string `json:"source"`
	Mime   string `json:"mime,omitempty"`
	Bytes  int64  `json:"bytes,omitempty"`
}

const (
	mediaInputSourceBlob = "blob"
	mediaInputSourceURL  = "url"
	mediaInputSourceData = "data"
)

// mediaBodyFacts is the measured serialized request body plus the per-input
// facts that explain it.
type mediaBodyFacts struct {
	bodyBytes int64
	inputs    []MediaInputFact
}

// measured reports that a body was actually serialized. A zero value means
// "no body was built on this path" (for example a replayed task that resumes
// a journaled submit instead of POSTing again), not "an empty body".
func (f mediaBodyFacts) measured() bool { return f.bodyBytes > 0 }

// bodySizeSink counts written bytes without retaining them and records one
// fact per media input. It implements io.Writer so the real JSON writers can
// run unchanged against it.
type bodySizeSink struct {
	bytes  int64
	inputs []MediaInputFact
}

func (s *bodySizeSink) Write(p []byte) (int, error) {
	s.bytes += int64(len(p))
	return len(p), nil
}

// WriteString avoids the []byte conversion io.WriteString would otherwise make
// per 32KiB chunk of a large data URL; the measurement stays allocation-free.
func (s *bodySizeSink) WriteString(value string) (int, error) {
	s.bytes += int64(len(value))
	return len(value), nil
}

// mediaInput measures one serialized media-input JSON value. For a blob it
// applies the exact formula and records the blob's original size; for a URL it
// runs the same escaping writer the real body uses and records a content-free
// description. It is the sizing branch of writeMediaInputJSON.
func (s *bodySizeSink) mediaInput(input MediaInput) error {
	if input.Blob != nil {
		// Mirror writeMediaInputJSON's own malformed check so measurement and
		// streaming refuse the same inputs.
		if !input.Blob.Hash.Valid() || input.Blob.Size <= 0 || supportedImageMIME(input.Blob.Mime) == "" {
			return configError("media", "stream", "the layerfs image reference is malformed")
		}
		s.bytes += quotedDataURLBytes(input.Blob.Mime, input.Blob.Size)
		s.inputs = append(s.inputs, MediaInputFact{
			Source: mediaInputSourceBlob,
			Mime:   input.Blob.Mime,
			Bytes:  input.Blob.Size,
		})
		return nil
	}
	s.inputs = append(s.inputs, describeMediaURL(input.URL))
	return writeJSONString(s, input.URL)
}

// describeMediaURL classifies one pass-through input without echoing it. A
// data URL reports its declared MIME and payload length; any other URL reports
// only that it was a URL. The URL string itself never appears here.
func describeMediaURL(value string) MediaInputFact {
	if !hasPrefixFold(value, "data:") {
		return MediaInputFact{Source: mediaInputSourceURL}
	}
	fact := MediaInputFact{Source: mediaInputSourceData}
	if comma := strings.IndexByte(value, ','); comma > len("data:") {
		fact.Mime = supportedImageMIME(value[len("data:"):comma])
		fact.Bytes = int64(len(value) - comma - 1)
	}
	return fact
}

// measureMediaBody serializes one request body into a counting sink using the
// provider's own streaming writer. It is called before the request is emitted,
// so the size is available to every failure path (and to the success batch)
// without depending on the transport consuming the body.
func measureMediaBody(write func(io.Writer) error) (mediaBodyFacts, error) {
	sink := &bodySizeSink{}
	if err := write(sink); err != nil {
		return mediaBodyFacts{}, err
	}
	return mediaBodyFacts{bodyBytes: sink.bytes, inputs: sink.inputs}, nil
}

// withBodyFacts copies the measured facts onto a typed adapter error. It only
// adds reporting fields: Kind, Op, Status, Message, Retryable and TaskID are
// preserved, so no failure classification changes.
func withBodyFacts(err error, facts mediaBodyFacts) error {
	var typed *Error
	if err == nil || !facts.measured() || !asAdapterError(err, &typed) {
		return err
	}
	if typed.BodyBytesEstimate != 0 || len(typed.ImageInputs) != 0 {
		return err
	}
	copied := *typed
	copied.BodyBytesEstimate = facts.bodyBytes
	copied.ImageInputs = facts.inputs
	return &copied
}

// quotedDataURLBytes is the exact serialized length of a blob input: two JSON
// quotes, the `data:<mime>;base64,` prefix and the base64 expansion. The
// streaming writer emits precisely these bytes, and the anti-drift test
// (TestMediaBodyEstimateMatchesTheStreamingWriter) keeps them equal.
func quotedDataURLBytes(mime string, size int64) int64 {
	return 2 + int64(len(dataURLPrefix(mime))) + base64EncodedLen(size)
}

// base64EncodedLen is base64.StdEncoding.EncodedLen without importing the
// codec into a sizing-only path.
func base64EncodedLen(size int64) int64 {
	if size <= 0 {
		return 0
	}
	return ((size + 2) / 3) * 4
}

// dataURLPrefix is the single source of the data-URL prefix both the streaming
// writer and the size formula use.
func dataURLPrefix(mime string) string { return "data:" + mime + ";base64," }
