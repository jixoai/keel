package mediaadapter

// Model-supplied media references (issue jixoai/keel#133, PR3).
//
// A media tool result hands the model a durable layerfs reference
// ("sha256:<hex>"). A later image-to-image or image-to-video call may feed that
// reference back as image_url/reference_image_urls. The provider wire cannot
// read layerfs, so the adapter resolves the reference to a data URL before the
// provider call. https URLs and data URLs are passed through (the provider
// fetches/decodes them); local paths and non-https schemes are refused because
// they are either meaningless to the provider or an unintended local-file
// read. Every reference is bounded by DefaultAssetBytes and must be a supported
// raster image: a video or arbitrary blob in an image slot is a caller error,
// not a provider request.

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/jixoai/keel/internal/layerfs"
)

// ReferenceResolver resolves one media reference into the wire form a provider
// accepts. Store is the process-wide layerfs object store; nil means sha256
// references cannot be resolved (https/data still work).
type ReferenceResolver struct {
	Store    *layerfs.Store
	MaxBytes int64
}

// Resolve validates and canonicalizes one reference. field is the tool argument
// path ("image_url", "reference_image_urls[0]") used in the typed field error.
func (r *ReferenceResolver) Resolve(ctx context.Context, family, field, reference string) (string, error) {
	reference = strings.TrimSpace(reference)
	if reference == "" {
		return "", referenceError(family, field, "reference is empty")
	}
	lower := strings.ToLower(reference)
	switch {
	case strings.HasPrefix(lower, layerfs.HashPrefix):
		return r.resolveBlob(family, field, reference)
	case strings.HasPrefix(lower, "data:"):
		return r.validateDataURL(family, field, reference)
	case strings.HasPrefix(lower, "https://"):
		return validateHTTPSReference(family, field, reference)
	case strings.HasPrefix(lower, "http://"):
		return "", referenceError(family, field, "http URLs are not accepted; use https, a data URL or a sha256: reference")
	case hasURLScheme(reference):
		return "", referenceError(family, field, "unsupported reference scheme (only https, data and sha256 are accepted)")
	default:
		return "", referenceError(family, field, "local paths are not accepted; use a sha256: reference, an https URL or a data URL")
	}
}

// ResolveImageInputs resolves image_url and reference_image_urls as one input
// set. It is shared by the image (i2i) and video (i2v) adapters.
func ResolveImageInputs(ctx context.Context, resolver *ReferenceResolver, family, imageURL string, references []string) (string, []string, error) {
	if resolver == nil {
		resolver = &ReferenceResolver{}
	}
	if strings.TrimSpace(imageURL) != "" {
		resolved, err := resolver.Resolve(ctx, family, "image_url", imageURL)
		if err != nil {
			return "", nil, err
		}
		imageURL = resolved
	}
	if len(references) == 0 {
		return imageURL, nil, nil
	}
	resolved := make([]string, len(references))
	for index, reference := range references {
		value, err := resolver.Resolve(ctx, family, fmt.Sprintf("reference_image_urls[%d]", index), reference)
		if err != nil {
			return "", nil, err
		}
		resolved[index] = value
	}
	return imageURL, resolved, nil
}

func (r *ReferenceResolver) resolveBlob(family, field, reference string) (string, error) {
	hash, err := layerfs.ParseHash(reference)
	if err != nil {
		return "", referenceError(family, field, "sha256 reference is malformed: "+err.Error())
	}
	if r == nil || r.Store == nil {
		return "", configError(family, "resolve", "sha256 references require an artifact store")
	}
	object, err := r.Store.Open(hash)
	if err != nil {
		// The underlying error can name a local CAS path; keep the tool result
		// stable and path-free while retaining the cause for a local log.
		return "", &Error{
			Family: family, Op: "resolve", Kind: KindRequest,
			Message: fmt.Sprintf("layerfs object %s is not available", hash.Prefixed()),
			Fields: []FieldError{{
				Field: field, Message: "the referenced layerfs object does not exist or cannot be read",
			}},
			Err: err,
		}
	}
	defer func() { _ = object.Close() }()

	limit := r.MaxBytes
	if limit <= 0 {
		limit = DefaultAssetBytes
	}
	if object.Size > limit {
		return "", referenceError(family, field,
			fmt.Sprintf("reference is %d bytes, over the %d-byte limit", object.Size, limit))
	}
	data, err := io.ReadAll(io.LimitReader(object, limit+1))
	if err != nil {
		return "", artifactError(family, "resolve", err)
	}
	if int64(len(data)) > limit {
		return "", referenceError(family, field,
			fmt.Sprintf("reference is over the %d-byte limit", limit))
	}
	mime := supportedImageMIME(http.DetectContentType(data))
	if mime == "" {
		return "", referenceError(family, field,
			"reference is not a supported image (png, jpeg, gif or webp)")
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

func (r *ReferenceResolver) validateDataURL(family, field, reference string) (string, error) {
	comma := strings.IndexByte(reference, ',')
	if comma < 0 {
		return "", referenceError(family, field, "data URL has no payload separator")
	}
	meta := reference[len("data:"):comma]
	if meta == "" {
		return "", referenceError(family, field, "data URL has no media type")
	}
	parts := strings.Split(meta, ";")
	mime := supportedImageMIME(parts[0])
	if mime == "" {
		return "", referenceError(family, field,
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
	var size int64
	if encoded {
		// Bound the encoded text before decoding so a huge data URL cannot
		// force a bigger allocation than the configured asset limit.
		if int64(len(payload)) > limit*4/3+4 {
			return "", referenceError(family, field,
				fmt.Sprintf("reference is over the %d-byte limit", limit))
		}
		decoded, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return "", referenceError(family, field, "data URL payload is not valid base64")
		}
		size = int64(len(decoded))
	} else {
		if int64(len(payload)) > limit {
			return "", referenceError(family, field,
				fmt.Sprintf("reference is over the %d-byte limit", limit))
		}
		decoded, err := url.PathUnescape(payload)
		if err != nil {
			return "", referenceError(family, field, "data URL payload is not valid percent-encoding")
		}
		size = int64(len(decoded))
	}
	if size > limit {
		return "", referenceError(family, field,
			fmt.Sprintf("reference is %d bytes, over the %d-byte limit", size, limit))
	}
	return reference, nil
}

func (r *ReferenceResolver) maxBytes() int64 {
	if r != nil && r.MaxBytes > 0 {
		return r.MaxBytes
	}
	return DefaultAssetBytes
}

func validateHTTPSReference(family, field, reference string) (string, error) {
	parsed, err := url.Parse(reference)
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.Host == "" || parsed.Hostname() == "" {
		return "", referenceError(family, field, "https reference is not an absolute URL")
	}
	if parsed.User != nil {
		return "", referenceError(family, field, "https reference must not carry embedded credentials")
	}
	return reference, nil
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
