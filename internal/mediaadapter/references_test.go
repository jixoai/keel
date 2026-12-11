package mediaadapter

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/layerfs"
)

func pngBytes() []byte {
	return []byte("\x89PNG\r\n\x1a\nreference-image-bytes")
}

func TestReferenceResolverSha256BecomesImageDataURL(t *testing.T) {
	store := openLayerFS(t)
	raw := pngBytes()
	hash, _, err := store.PutBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	resolver := &ReferenceResolver{Store: store}
	resolved, err := resolver.Resolve(context.Background(), FamilyImage, "image_url", hash.Prefixed())
	if err != nil {
		t.Fatal(err)
	}
	const prefix = "data:image/png;base64,"
	if !strings.HasPrefix(resolved, prefix) {
		t.Fatalf("resolved = %q, want the png data URL prefix", resolved)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(resolved, prefix))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(decoded, raw) {
		t.Fatalf("decoded bytes = %q, want %q", decoded, raw)
	}
}

func TestReferenceResolverPassesHTTPSAndDataThrough(t *testing.T) {
	resolver := &ReferenceResolver{}
	tests := []string{
		"https://example.com/reference.png",
		"data:image/png;base64,AAAA",
		"data:image/jpg;base64,AAAA",
		"data:image/webp;charset=utf-8;base64,AAAA",
	}
	for _, reference := range tests {
		resolved, err := resolver.Resolve(context.Background(), FamilyVideo, "image_url", reference)
		if err != nil {
			t.Fatalf("%s: %v", reference, err)
		}
		if resolved != reference {
			t.Fatalf("%s: resolved = %q, want pass-through", reference, resolved)
		}
	}
}

func TestReferenceResolverRejectsLocalPathsAndUnsupportedSchemes(t *testing.T) {
	resolver := &ReferenceResolver{}
	tests := []struct {
		name      string
		field     string
		reference string
		want      string
	}{
		{name: "absolute local path", field: "image_url", reference: "/tmp/reference.png", want: "local paths"},
		{name: "relative local path", field: "image_url", reference: "./reference.png", want: "local paths"},
		{name: "home path", field: "image_url", reference: "~/reference.png", want: "local paths"},
		{name: "windows path", field: "image_url", reference: `C:\tmp\reference.png`, want: "local paths"},
		{name: "http URL", field: "image_url", reference: "http://example.com/reference.png", want: "http URLs"},
		{name: "file URL", field: "image_url", reference: "file:///tmp/reference.png", want: "unsupported reference scheme"},
		{name: "ftp URL", field: "image_url", reference: "ftp://example.com/reference.png", want: "unsupported reference scheme"},
		{name: "embedded credentials", field: "image_url", reference: "https://user:pass@example.com/reference.png", want: "embedded credentials"},
		{name: "data text", field: "image_url", reference: "data:text/plain;base64,aGVsbG8=", want: "supported image MIME"},
		{name: "data svg", field: "image_url", reference: "data:image/svg+xml;base64,PHN2Zy8+", want: "supported image MIME"},
		{name: "data invalid base64", field: "image_url", reference: "data:image/png;base64,!!!", want: "not valid base64"},
		{name: "empty", field: "reference_image_urls[0]", reference: "   ", want: "empty"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := resolver.Resolve(context.Background(), FamilyImage, test.field, test.reference)
			var typed *Error
			if !asAdapterError(err, &typed) {
				t.Fatalf("error = %v, want *Error", err)
			}
			if typed.Kind != KindRequest {
				t.Fatalf("kind = %q, want invalid_request", typed.Kind)
			}
			if !strings.Contains(typed.Message, test.want) {
				t.Fatalf("message = %q, want substring %q", typed.Message, test.want)
			}
			if len(typed.Fields) != 1 || typed.Fields[0].Field != test.field {
				t.Fatalf("fields = %+v, want %s", typed.Fields, test.field)
			}
		})
	}
}

func TestReferenceResolverRejectsMissingNonImageAndOversizedObjects(t *testing.T) {
	store := openLayerFS(t)
	missing := layerfs.HashBytes([]byte("absent object"))
	nonImage, _, err := store.PutBytes([]byte("not an image"))
	if err != nil {
		t.Fatal(err)
	}
	oversized, _, err := store.PutBytes(pngBytes())
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name      string
		resolver  *ReferenceResolver
		reference string
		want      string
	}{
		{name: "missing object", resolver: &ReferenceResolver{Store: store}, reference: missing.Prefixed(), want: "not available"},
		{name: "non image", resolver: &ReferenceResolver{Store: store}, reference: nonImage.Prefixed(), want: "not a supported image"},
		{name: "oversized", resolver: &ReferenceResolver{Store: store, MaxBytes: 8}, reference: oversized.Prefixed(), want: "over the 8-byte limit"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := test.resolver.Resolve(context.Background(), FamilyVideo, "image_url", test.reference)
			var typed *Error
			if !asAdapterError(err, &typed) || typed.Kind != KindRequest {
				t.Fatalf("error = %v, want invalid_request", err)
			}
			if !strings.Contains(typed.Message, test.want) {
				t.Fatalf("message = %q, want %q", typed.Message, test.want)
			}
		})
	}
}

func TestReferenceResolverRejectsOversizedDataURL(t *testing.T) {
	resolver := &ReferenceResolver{MaxBytes: 8}
	encoded := base64.StdEncoding.EncodeToString(pngBytes())
	_, err := resolver.Resolve(context.Background(), FamilyImage, "image_url", "data:image/png;base64,"+encoded)
	var typed *Error
	if !asAdapterError(err, &typed) || typed.Kind != KindRequest {
		t.Fatalf("error = %v, want invalid_request", err)
	}
	if !strings.Contains(typed.Message, "over the 8-byte limit") {
		t.Fatalf("message = %q", typed.Message)
	}
}

func TestReferenceResolverSha256WithoutStoreFailsClosed(t *testing.T) {
	hash := layerfs.HashBytes(pngBytes())
	_, err := (&ReferenceResolver{}).Resolve(context.Background(), FamilyImage, "image_url", hash.Prefixed())
	var typed *Error
	if !asAdapterError(err, &typed) {
		t.Fatalf("error = %v, want *Error", err)
	}
	if typed.Kind != KindConfig {
		t.Fatalf("kind = %q, want config", typed.Kind)
	}
}

func TestResolveImageInputsReportsTheIndexedField(t *testing.T) {
	resolver := &ReferenceResolver{}
	_, _, err := ResolveImageInputs(context.Background(), resolver, FamilyVideo, "",
		[]string{"https://example.com/a.png", "/tmp/local.png"})
	var typed *Error
	if !asAdapterError(err, &typed) {
		t.Fatalf("error = %v, want *Error", err)
	}
	if len(typed.Fields) != 1 || typed.Fields[0].Field != "reference_image_urls[1]" {
		t.Fatalf("fields = %+v", typed.Fields)
	}
}

func TestImageAdapterResolvesLayerFSReferencesBeforeProvider(t *testing.T) {
	store := openLayerFS(t)
	hash, _, err := store.PutBytes(pngBytes())
	if err != nil {
		t.Fatal(err)
	}
	provider := &fakeImageProvider{batch: ImageBatch{
		Model:  "img-1",
		Assets: []ProviderAsset{{Data: []byte("png"), Mime: "image/png"}},
	}}
	adapter := &ImageAdapter{
		Provider:   provider,
		Store:      &recordingStore{},
		References: &ReferenceResolver{Store: store},
	}
	_, err = adapter.Generate(context.Background(), "session-i2i", ImageRequest{
		Prompt:             "edit this",
		ImageURL:           hash.Prefixed(),
		ReferenceImageURLs: []string{hash.Prefixed()},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(provider.requests) != 1 {
		t.Fatalf("provider calls = %d", len(provider.requests))
	}
	request := provider.requests[0]
	if !strings.HasPrefix(request.ImageURL, "data:image/png;base64,") {
		t.Fatalf("image_url = %q", request.ImageURL)
	}
	if len(request.ReferenceImageURLs) != 1 || !strings.HasPrefix(request.ReferenceImageURLs[0], "data:image/png;base64,") {
		t.Fatalf("references = %q", request.ReferenceImageURLs)
	}
}

func TestAdaptersRejectBadReferencesWithoutCallingTheProvider(t *testing.T) {
	imageProvider := &fakeImageProvider{batch: ImageBatch{
		Assets: []ProviderAsset{{Data: []byte("png"), Mime: "image/png"}},
	}}
	videoProvider := &fakeVideoProvider{batch: VideoBatch{
		Assets: []ProviderAsset{{Data: []byte("mp4"), Mime: "video/mp4"}},
	}}
	image := &ImageAdapter{Provider: imageProvider, Store: &recordingStore{}}
	video := &VideoAdapter{Provider: videoProvider, Store: &recordingStore{}}

	_, err := image.Generate(context.Background(), "session", ImageRequest{Prompt: "x", ImageURL: "/tmp/local.png"})
	if err == nil || len(imageProvider.requests) != 0 {
		t.Fatalf("image local path: err=%v provider calls=%d", err, len(imageProvider.requests))
	}
	_, err = video.Generate(context.Background(), "session", VideoRequest{Prompt: "x", ImageURL: "http://example.com/a.png"})
	if err == nil || len(videoProvider.requests) != 0 {
		t.Fatalf("video http URL: err=%v provider calls=%d", err, len(videoProvider.requests))
	}
}

func TestImageAndVideoAdaptersPassHTTPSReferencesThrough(t *testing.T) {
	imageProvider := &fakeImageProvider{batch: ImageBatch{
		Assets: []ProviderAsset{{Data: []byte("png"), Mime: "image/png"}},
	}}
	videoProvider := &fakeVideoProvider{batch: VideoBatch{
		Assets: []ProviderAsset{{Data: []byte("mp4"), Mime: "video/mp4"}},
	}}
	image := &ImageAdapter{Provider: imageProvider, Store: &recordingStore{}}
	video := &VideoAdapter{Provider: videoProvider, Store: &recordingStore{}}

	if _, err := image.Generate(context.Background(), "session", ImageRequest{Prompt: "x", ImageURL: "https://example.com/a.png"}); err != nil {
		t.Fatal(err)
	}
	if imageProvider.requests[0].ImageURL != "https://example.com/a.png" {
		t.Fatalf("image_url = %q", imageProvider.requests[0].ImageURL)
	}
	if _, err := video.Generate(context.Background(), "session", VideoRequest{Prompt: "x", ImageURL: "https://example.com/a.png"}); err != nil {
		t.Fatal(err)
	}
	if videoProvider.requests[0].ImageURL != "https://example.com/a.png" {
		t.Fatalf("image_url = %q", videoProvider.requests[0].ImageURL)
	}
}
