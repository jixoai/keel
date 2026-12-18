package mediaadapter

// Model-supplied media references (issue jixoai/keel#133, PR3).
//
// A media tool result hands the model a durable layerfs reference
// ("sha256:<hex>"). A later image-to-image or image-to-video call may feed that
// reference back as image_url/reference_image_urls. The provider wire cannot
// read layerfs, so the adapter resolves the reference before the provider call.
//
// # Streaming contract
//
// A layerfs image is NEVER read into memory and NEVER base64-encoded as one
// string here. A sha256 reference resolves to a BlobReference (hash, mime,
// size); the provider's streaming JSON writer opens the object and feeds it
// through base64.NewEncoder directly into the request body. A data: URL is
// already a model-supplied string; its payload is size-checked with a bounded
// streaming decoder, then passed through as-is. Do not add io.ReadAll or
// base64.StdEncoding.EncodeToString to this file: a 32MiB image would otherwise
// coexist with its 43MiB base64 copy and the JSON request buffer.
//
// https URLs and data URLs are passed through (the provider fetches/decodes
// them); local paths and non-https schemes are refused because they are either
// meaningless to the provider or an unintended local-file read. Every
// reference is bounded by DefaultAssetBytes and must be a supported raster
// image: a video or arbitrary blob in an image slot is a caller error, not a
// provider request.

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/jixoai/keel/internal/layerfs"
)

// BlobReference is a layerfs object a provider wire can stream. It carries no
// bytes; the provider opens Hash and copies exactly Size bytes through a
// base64 encoder.
type BlobReference struct {
	Hash layerfs.Hash
	Mime string
	Size int64
}

// StreamReference is one image stream a provider wire can copy through a
// base64 encoder without materializing it. It is used for a Desk frame fetched
// through the loopback token client: the bytes never enter a []byte or a
// base64 string in this process. Open is invoked once per request send, never
// during the body-size measurement pass.
type StreamReference struct {
	// Source is a short, credential-free label for failure facts and result
	// metadata ("desk_frame").
	Source string
	Mime   string
	Size   int64
	// MaxBytes bounds Size. Non-positive uses DefaultAssetBytes.
	MaxBytes int64
	// SHA256 and SnapshotID are optional metadata, never content.
	SHA256     string
	SnapshotID string
	Open       func() (io.ReadCloser, error)
}

// Valid reports whether the stream can be copied safely. A size is required:
// it is what makes both the request-size estimate and the read bound exact.
func (s *StreamReference) Valid() bool {
	if s == nil || s.Open == nil {
		return false
	}
	if supportedImageMIME(s.Mime) == "" {
		return false
	}
	if s.Size <= 0 {
		return false
	}
	limit := s.MaxBytes
	if limit <= 0 {
		limit = DefaultAssetBytes
	}
	return s.Size <= limit
}

// MediaInput is one resolved image input: a pass-through URL (https or a data
// URL), a layerfs blob, or a bounded stream (a Desk frame). Exactly one is set.
//
// DataMime and DataBytes describe a validated data: URL so failure envelopes
// can report source/mime/size without echoing the payload. They are zero for
// https references (unknown without fetching) and for blobs (which carry their
// own Mime and Size on BlobReference).
type MediaInput struct {
	URL       string
	Blob      *BlobReference
	Stream    *StreamReference
	DataMime  string
	DataBytes int64
}

// IsZero reports that the input is absent.
func (m MediaInput) IsZero() bool {
	return strings.TrimSpace(m.URL) == "" && m.Blob == nil && m.Stream == nil
}

// LegacyURL returns the string form for a provider that only understands
// URL/data references. A blob or stream has no legacy string form (streaming
// is required); providers must consume Blob/Stream instead.
func (m MediaInput) LegacyURL() string {
	if m.Blob != nil || m.Stream != nil {
		return ""
	}
	return m.URL
}

// ReferenceResolver resolves one media reference into the input a provider
// wire consumes. Store is the process-wide layerfs object store; nil means
// sha256 references cannot be resolved (https/data still work).
type ReferenceResolver struct {
	Store    *layerfs.Store
	MaxBytes int64
}

// Resolve validates and canonicalizes one reference. field is the tool argument
// path ("image_url", "reference_image_urls[0]") used in the typed field error.
func (r *ReferenceResolver) Resolve(ctx context.Context, family, field, reference string) (MediaInput, error) {
	reference = strings.TrimSpace(reference)
	if reference == "" {
		return MediaInput{}, referenceError(family, field, "reference is empty")
	}
	// Compare only the fixed-width scheme prefix case-insensitively. Do not
	// normalize the whole reference: a 64MiB data URL would allocate a second
	// 64MiB string before the bounded size check can reject it.
	switch {
	case hasPrefixFold(reference, layerfs.HashPrefix):
		return r.resolveBlob(family, field, reference)
	case hasPrefixFold(reference, "data:"):
		return r.validateDataURL(family, field, reference)
	case hasPrefixFold(reference, "https://"):
		return validateHTTPSReference(family, field, reference)
	case hasPrefixFold(reference, "http://"):
		return MediaInput{}, referenceError(family, field, "http URLs are not accepted; use https, a data URL or a sha256: reference")
	case hasURLScheme(reference):
		return MediaInput{}, referenceError(family, field, "unsupported reference scheme (only https, data and sha256 are accepted)")
	default:
		return MediaInput{}, referenceError(family, field, "local paths are not accepted; use a sha256: reference, an https URL or a data URL")
	}
}

// hasPrefixFold compares only the bounded prefix. It never allocates or copies
// the remainder of value.
func hasPrefixFold(value, prefix string) bool {
	return len(value) >= len(prefix) && strings.EqualFold(value[:len(prefix)], prefix)
}

// ResolveImageInputs resolves image_url and reference_image_urls as one input
// set. It is shared by the image (i2i) and video (i2v) adapters.
func ResolveImageInputs(ctx context.Context, resolver *ReferenceResolver, family, imageURL string, references []string) (MediaInput, []MediaInput, error) {
	if resolver == nil {
		resolver = &ReferenceResolver{}
	}
	var primary MediaInput
	if strings.TrimSpace(imageURL) != "" {
		resolved, err := resolver.Resolve(ctx, family, "image_url", imageURL)
		if err != nil {
			return MediaInput{}, nil, err
		}
		primary = resolved
	}
	if len(references) == 0 {
		return primary, nil, nil
	}
	resolved := make([]MediaInput, len(references))
	for index, reference := range references {
		value, err := resolver.Resolve(ctx, family, fmt.Sprintf("reference_image_urls[%d]", index), reference)
		if err != nil {
			return MediaInput{}, nil, err
		}
		resolved[index] = value
	}
	return primary, resolved, nil
}

// LegacyMediaURLs returns the legacy string fields for a structured input set.
// Blob inputs have no string form; providers must use the structured fields.
func LegacyMediaURLs(inputs []MediaInput) []string {
	if len(inputs) == 0 {
		return nil
	}
	urls := make([]string, len(inputs))
	for index, input := range inputs {
		urls[index] = input.LegacyURL()
	}
	return urls
}

func (r *ReferenceResolver) resolveBlob(family, field, reference string) (MediaInput, error) {
	const maxHashReference = len(layerfs.HashPrefix) + sha256.Size*2
	if len(reference) > maxHashReference {
		// Bound before ParseHash: ParseHash lowercases its input, and an
		// oversized "sha256:" reference must not be copied just to be rejected.
		return MediaInput{}, referenceError(family, field, "sha256 reference is malformed: hash is too long")
	}
	if !strings.HasPrefix(reference, layerfs.HashPrefix) {
		// Scheme matching is case-insensitive; normalize only the seven-byte
		// prefix, never the rest of the reference.
		if hasPrefixFold(reference, layerfs.HashPrefix) {
			reference = layerfs.HashPrefix + reference[len(layerfs.HashPrefix):]
		}
	}
	hash, err := layerfs.ParseHash(reference)
	if err != nil {
		return MediaInput{}, referenceError(family, field, "sha256 reference is malformed: "+err.Error())
	}
	if r == nil || r.Store == nil {
		return MediaInput{}, configError(family, "resolve", "sha256 references require an artifact store")
	}
	object, err := r.Store.Open(hash)
	if err != nil {
		// The underlying error can name a local CAS path; keep the tool result
		// stable and path-free while retaining the cause for a local log.
		return MediaInput{}, &Error{
			Family: family, Op: "resolve", Kind: KindRequest,
			Message: fmt.Sprintf("layerfs object %s is not available", hash.Prefixed()),
			Fields: []FieldError{{
				Field: field, Message: "the referenced layerfs object does not exist or cannot be read",
			}},
			Err: err,
		}
	}
	defer func() { _ = object.Close() }()

	limit := r.maxBytes()
	if object.Size <= 0 {
		return MediaInput{}, referenceError(family, field, "reference object is empty")
	}
	if object.Size > limit {
		return MediaInput{}, referenceError(family, field,
			fmt.Sprintf("reference is %d bytes, over the %d-byte limit", object.Size, limit))
	}
	// Sniff the type from a small prefix only. The image itself stays on disk;
	// the provider streams it later. This is the memory red line.
	header := make([]byte, 512)
	read, err := io.ReadFull(object, header)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return MediaInput{}, artifactError(family, "resolve", err)
	}
	mime := supportedImageMIME(http.DetectContentType(header[:read]))
	if mime == "" {
		return MediaInput{}, referenceError(family, field,
			"reference is not a supported image (png, jpeg, gif or webp)")
	}
	return MediaInput{Blob: &BlobReference{Hash: hash, Mime: mime, Size: object.Size}}, nil
}

func (r *ReferenceResolver) validateDataURL(family, field, reference string) (MediaInput, error) {
	comma := strings.IndexByte(reference, ',')
	if comma < 0 {
		return MediaInput{}, referenceError(family, field, "data URL has no payload separator")
	}
	meta := reference[len("data:"):comma]
	if meta == "" {
		return MediaInput{}, referenceError(family, field, "data URL has no media type")
	}
	parts := strings.Split(meta, ";")
	mime := supportedImageMIME(parts[0])
	if mime == "" {
		return MediaInput{}, referenceError(family, field,
			"data URL must declare a supported image MIME (png, jpeg, gif or webp)")
	}
	encoded := false
	for _, part := range parts[1:] {
		if strings.EqualFold(strings.TrimSpace(part), "base64") {
			encoded = true
		}
	}
	payload := reference[comma+1:]
	limit := r.maxBytes()
	var decodedSize int64
	if encoded {
		// Bounded streaming validation: no decoded image buffer is built. The
		// limiter stops after limit+1 bytes, so an oversized payload fails
		// without decoding the rest.
		decoder := base64.NewDecoder(base64.StdEncoding, strings.NewReader(payload))
		size, err := io.Copy(io.Discard, io.LimitReader(decoder, limit+1))
		if err != nil {
			return MediaInput{}, referenceError(family, field, "data URL payload is not valid base64")
		}
		if size > limit {
			return MediaInput{}, referenceError(family, field,
				fmt.Sprintf("reference is over the %d-byte limit", limit))
		}
		decodedSize = size
	} else {
		// Percent-encoded data can only shrink when decoded; the encoded length
		// is a safe upper bound and no decode is needed to refuse an oversized
		// payload. Still validate the percent escapes without allocating.
		decoded, valid := percentDecodedLen(payload)
		if !valid {
			return MediaInput{}, referenceError(family, field, "data URL payload is not valid percent-encoding")
		}
		if int64(len(payload)) > limit {
			return MediaInput{}, referenceError(family, field,
				fmt.Sprintf("reference is over the %d-byte limit", limit))
		}
		decodedSize = decoded
	}
	return MediaInput{URL: reference, DataMime: mime, DataBytes: decodedSize}, nil
}

// percentDecodedLen returns the decoded length of a percent-encoded payload and
// whether every escape is valid. It never allocates: each %XX is one byte and
// every other byte is one byte.
func percentDecodedLen(value string) (int64, bool) {
	decoded := int64(0)
	for index := 0; index < len(value); index++ {
		if value[index] == '%' {
			if index+2 >= len(value) || !isHexDigit(value[index+1]) || !isHexDigit(value[index+2]) {
				return 0, false
			}
			index += 2
		}
		decoded++
	}
	return decoded, true
}

func isHexDigit(value byte) bool {
	return (value >= '0' && value <= '9') || (value >= 'a' && value <= 'f') || (value >= 'A' && value <= 'F')
}

func (r *ReferenceResolver) maxBytes() int64 {
	if r != nil && r.MaxBytes > 0 {
		return r.MaxBytes
	}
	return DefaultAssetBytes
}

func validateHTTPSReference(family, field, reference string) (MediaInput, error) {
	parsed, err := url.Parse(reference)
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.Host == "" || parsed.Hostname() == "" {
		return MediaInput{}, referenceError(family, field, "https reference is not an absolute URL")
	}
	if parsed.User != nil {
		return MediaInput{}, referenceError(family, field, "https reference must not carry embedded credentials")
	}
	return MediaInput{URL: reference}, nil
}

func hasURLScheme(reference string) bool {
	index := strings.Index(reference, ":")
	if index <= 1 {
		return false
	}
	for _, r := range reference[:index] {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '+', r == '-', r == '.':
			continue
		default:
			return false
		}
	}
	return true
}

func referenceError(family, field, message string) *Error {
	return requestError(family, "resolve", message, []FieldError{{Field: field, Message: message}})
}

func supportedImageMIME(value string) string {
	mime := strings.ToLower(strings.TrimSpace(strings.Split(value, ";")[0]))
	switch mime {
	case "image/png":
		return "image/png"
	case "image/jpeg", "image/jpg":
		return "image/jpeg"
	case "image/gif":
		return "image/gif"
	case "image/webp":
		return "image/webp"
	default:
		return ""
	}
}
