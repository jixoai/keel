package mediaadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/artifactstore"
	"github.com/jixoai/keel/internal/layerfs"
)

func openTestLayerFS(t *testing.T) *layerfs.Store {
	t.Helper()
	store, err := layerfs.Open(t.TempDir(), layerfs.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func artifactHash(t *testing.T, artifact Artifact) layerfs.Hash {
	t.Helper()
	hash, err := layerfs.ParseHash(artifact.BlobID)
	if err != nil {
		t.Fatalf("blob id %q: %v", artifact.BlobID, err)
	}
	return hash
}

func readLayerFSObject(t *testing.T, store *layerfs.Store, hash layerfs.Hash) []byte {
	t.Helper()
	object, err := store.Open(hash)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = object.Close() }()
	data, err := io.ReadAll(object)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestLayerFSPutStreamRejectsEmptyObject(t *testing.T) {
	store := openTestLayerFS(t)
	_, err := (&LayerFSStore{Store: store}).PutStream(context.Background(), StreamArtifactInput{
		Session:  "session-empty",
		Kind:     ArtifactImage,
		Mime:     "image/png",
		Body:     bytes.NewReader(nil),
		MaxBytes: 1 << 20,
	})
	if err == nil {
		t.Fatal("an empty stream must not become a persisted artifact")
	}
	var typed *Error
	if !errors.As(err, &typed) || typed.Kind != KindRequest || !strings.Contains(typed.Message, "artifact bytes are empty") {
		t.Fatalf("error = %v, want the same empty-bytes refusal as Put", err)
	}
}

func TestLayerFSStorePersistsEveryMediaFamily(t *testing.T) {
	store := openTestLayerFS(t)
	ctx := context.Background()
	imageBytes := []byte("image-bytes")
	videoBytes := []byte("video-bytes")
	audioBytes := []byte("audio-bytes")

	imageAdapter := &ImageAdapter{
		Provider: &fakeImageProvider{batch: ImageBatch{Assets: []ProviderAsset{{Data: imageBytes, Mime: "image/png", Width: 4, Height: 3}}}},
		Store:    &LayerFSStore{Store: store},
	}
	imageResult, err := imageAdapter.Generate(ctx, "session-image", ImageRequest{Prompt: "x"})
	if err != nil {
		t.Fatal(err)
	}

	videoAdapter := &VideoAdapter{
		Provider: &fakeVideoProvider{batch: VideoBatch{Assets: []ProviderAsset{{Data: videoBytes, Mime: "video/mp4", DurationMillis: 2000}}}},
		Store:    &LayerFSStore{Store: store},
	}
	videoResult, err := videoAdapter.Generate(ctx, "session-video", VideoRequest{Prompt: "x"})
	if err != nil {
		t.Fatal(err)
	}

	speechAdapter := &SpeechAdapter{
		Provider: &fakeSpeechProvider{audio: SpeechAudio{Data: audioBytes, Mime: "audio/wav", DurationMillis: 500}},
		Store:    &LayerFSStore{Store: store},
	}
	speechResult, err := speechAdapter.Synthesize(ctx, "session-speech", SynthesizeRequest{Text: "hello"})
	if err != nil {
		t.Fatal(err)
	}

	for _, testCase := range []struct {
		name     string
		artifact Artifact
		want     []byte
		kind     string
	}{
		{name: "image", artifact: imageResult.Images[0], want: imageBytes, kind: ArtifactImage},
		{name: "video", artifact: videoResult.Videos[0], want: videoBytes, kind: ArtifactVideo},
		{name: "audio", artifact: speechResult.Audio, want: audioBytes, kind: ArtifactAudio},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if testCase.artifact.Kind != testCase.kind {
				t.Fatalf("kind = %q", testCase.artifact.Kind)
			}
			hash := artifactHash(t, testCase.artifact)
			if got := readLayerFSObject(t, store, hash); string(got) != string(testCase.want) {
				t.Fatalf("stored bytes = %q", got)
			}
			if store.RefCount(hash) != 1 {
				t.Fatalf("ref count = %d, want 1", store.RefCount(hash))
			}
			if testCase.artifact.Size != int64(len(testCase.want)) {
				t.Fatalf("reported size = %d", testCase.artifact.Size)
			}
			t.Logf("artifact kind=%s blobId=%s size=%d refs=%d bytes=%q",
				testCase.artifact.Kind, testCase.artifact.BlobID, testCase.artifact.Size,
				store.RefCount(hash), testCase.want)
		})
	}

	// Results carry references, never the bytes themselves.
	for _, result := range []any{imageResult, videoResult, speechResult} {
		raw, _ := json.Marshal(result)
		for _, forbidden := range []string{"image-bytes", "video-bytes", "audio-bytes", "base64"} {
			if strings.Contains(string(raw), forbidden) {
				t.Fatalf("result leaked %q: %s", forbidden, raw)
			}
		}
	}

	// Identical bytes dedupe to one object but keep one reference per session.
	before := store.UsageBytes()
	second, err := imageAdapter.Generate(ctx, "session-image-2", ImageRequest{Prompt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if store.UsageBytes() != before {
		t.Fatalf("dedupe stored the object twice: %d -> %d", before, store.UsageBytes())
	}
	hash := artifactHash(t, second.Images[0])
	if store.RefCount(hash) != 2 {
		t.Fatalf("ref count after second session = %d, want 2", store.RefCount(hash))
	}
}

func TestLayerFSStoreRequiresSession(t *testing.T) {
	store := openTestLayerFS(t)
	adapter := &ImageAdapter{
		Provider: &fakeImageProvider{batch: ImageBatch{Assets: []ProviderAsset{{Data: []byte("x")}}}},
		Store:    &LayerFSStore{Store: store},
	}
	_, err := adapter.Generate(context.Background(), "", ImageRequest{Prompt: "x"})
	var typed *Error
	if !asAdapterError(err, &typed) || typed.Kind != KindRequest {
		t.Fatalf("error = %v", err)
	}
}

// TestLayerFSStoreWritesReadableArtifactMetadata is the writer side of issue
// #133 PR4: a Put writes the MIME/kind/size record the session artifact route
// serves, and the reader opens the object for that session only.
func TestLayerFSStoreWritesReadableArtifactMetadata(t *testing.T) {
	store := openTestLayerFS(t)
	tenant := uuid.New()
	session := uuid.New()
	ctx := agentcore.WithToolRunScope(context.Background(), agentcore.ToolRunScope{
		TenantID: tenant.String(), SessionID: session.String(),
	})
	adapter := &LayerFSStore{
		Store:   store,
		NextSeq: func(context.Context) (int64, error) { return 1, nil },
	}
	payload := []byte("readback-bytes")
	artifact, err := adapter.Put(ctx, ArtifactInput{
		Session: session.String(), Kind: ArtifactImage, Mime: "image/png; charset=binary", Data: payload,
		Name: "lighthouse.png",
	})
	if err != nil {
		t.Fatal(err)
	}
	if artifact.Mime != "image/png" {
		t.Fatalf("artifact MIME = %q, want canonical image/png", artifact.Mime)
	}
	reader := &artifactstore.Reader{Store: store, Metadata: artifactstore.NewMetadataStore(store.Root())}
	opened, err := reader.OpenSessionArtifact(ctx, tenant, session, artifact.BlobID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = opened.Content.Close() }()
	if opened.Mime != "image/png" || opened.Size != int64(len(payload)) || opened.Name != "lighthouse.png" {
		t.Fatalf("opened = %+v", opened)
	}
	body, err := io.ReadAll(opened.Content)
	if err != nil || string(body) != string(payload) {
		t.Fatalf("body = %q err=%v", body, err)
	}
	// Another session (and another tenant with the same session id) cannot read
	// the same object: the owner marker is the tenant-safe authority.
	if _, err := reader.OpenSessionArtifact(ctx, tenant, uuid.New(), artifact.BlobID); !errors.Is(err, artifactstore.ErrNotFound) {
		t.Fatalf("other session error = %v, want ErrNotFound", err)
	}
	if _, err := reader.OpenSessionArtifact(ctx, uuid.New(), session, artifact.BlobID); !errors.Is(err, artifactstore.ErrNotFound) {
		t.Fatalf("other tenant error = %v, want ErrNotFound", err)
	}
}

// TestLayerFSStoreSameBytesKeepPerOwnerMetadata reproduces PR4 review P1: the
// metadata record must belong to the (tenant, session) that wrote it, not to
// the content hash globally. Before the fix, B's Put overwrote A's record and A
// read B's MIME/name.
func TestLayerFSStoreSameBytesKeepPerOwnerMetadata(t *testing.T) {
	store := openTestLayerFS(t)
	reader := &artifactstore.Reader{Store: store, Metadata: artifactstore.NewMetadataStore(store.Root())}
	seq := int64(0)
	put := func(tenant, session uuid.UUID, data []byte, mime, name string) Artifact {
		t.Helper()
		ctx := agentcore.WithToolRunScope(context.Background(), agentcore.ToolRunScope{
			TenantID: tenant.String(), SessionID: session.String(),
		})
		adapter := &LayerFSStore{
			Store:   store,
			NextSeq: func(context.Context) (int64, error) { seq++; return seq, nil },
		}
		artifact, err := adapter.Put(ctx, ArtifactInput{
			Session: session.String(), Kind: ArtifactImage, Mime: mime, Data: data, Name: name,
		})
		if err != nil {
			t.Fatalf("put %s: %v", name, err)
		}
		return artifact
	}
	open := func(tenant, session uuid.UUID, ref string) artifactstore.SessionArtifact {
		t.Helper()
		opened, err := reader.OpenSessionArtifact(context.Background(), tenant, session, ref)
		if err != nil {
			t.Fatalf("open %s: %v", ref, err)
		}
		t.Cleanup(func() { _ = opened.Content.Close() })
		return opened
	}

	payload := []byte("same-bytes-different-metadata")
	tenantA, tenantB := uuid.New(), uuid.New()
	sessionA, sessionB := uuid.New(), uuid.New()
	a := put(tenantA, sessionA, payload, "image/png", "a.png")
	b := put(tenantB, sessionB, payload, "image/jpeg", "b.jpg")
	if a.BlobID != b.BlobID {
		t.Fatalf("same bytes produced different refs: %s vs %s", a.BlobID, b.BlobID)
	}
	if got := open(tenantA, sessionA, a.BlobID); got.Mime != "image/png" || got.Name != "a.png" {
		t.Fatalf("tenant A read %+v, want its own image/png a.png metadata", got)
	}
	if got := open(tenantB, sessionB, b.BlobID); got.Mime != "image/jpeg" || got.Name != "b.jpg" {
		t.Fatalf("tenant B read %+v, want its own image/jpeg b.jpg metadata", got)
	}
	// The old global record must not exist: Alpha has no read fallback to it.
	hash := artifactHash(t, a)
	if _, err := os.Stat(filepath.Join(store.Root(), "artifacts", string(hash)+".json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("global metadata record still exists or stat failed: %v", err)
	}

	// A cannot read B's owner record: a B-only object is a 404 for A even
	// though both tenants share the same layerfs CAS.
	bOnly := put(tenantB, sessionB, []byte("tenant-b-only-bytes"), "image/jpeg", "b-only.jpg")
	if _, err := reader.OpenSessionArtifact(context.Background(), tenantA, sessionA, bOnly.BlobID); !errors.Is(err, artifactstore.ErrNotFound) {
		t.Fatalf("cross-tenant read of B-only object error = %v, want ErrNotFound", err)
	}
	metadata := artifactstore.NewMetadataStore(store.Root())
	bOnlyHash := artifactHash(t, bOnly)
	if _, ok, err := metadata.Get(tenantA.String(), sessionA.String(), bOnlyHash); err != nil || ok {
		t.Fatalf("tenant A sees B's owner metadata: ok=%v err=%v", ok, err)
	}
	if _, ok, err := metadata.Get(tenantB.String(), sessionB.String(), bOnlyHash); err != nil || !ok {
		t.Fatalf("tenant B cannot see its own metadata: ok=%v err=%v", ok, err)
	}

	// Same tenant, different sessions, same bytes: metadata is still isolated.
	tenant := uuid.New()
	session1, session2 := uuid.New(), uuid.New()
	c1 := put(tenant, session1, payload, "image/png", "one.png")
	c2 := put(tenant, session2, payload, "image/jpeg", "two.jpg")
	if c1.BlobID != c2.BlobID {
		t.Fatalf("same bytes produced different refs: %s vs %s", c1.BlobID, c2.BlobID)
	}
	if got := open(tenant, session1, c1.BlobID); got.Mime != "image/png" || got.Name != "one.png" {
		t.Fatalf("session 1 read %+v, want its own metadata", got)
	}
	if got := open(tenant, session2, c2.BlobID); got.Mime != "image/jpeg" || got.Name != "two.jpg" {
		t.Fatalf("session 2 read %+v, want its own metadata", got)
	}
}

// TestLayerFSStoreWithoutRunScopeWritesNoMetadata pins the P1 write rule: the
// readback owner is the tool run scope. Outside a run there is no tenant, so the
// store must not leave a global metadata record behind.
func TestLayerFSStoreWithoutRunScopeWritesNoMetadata(t *testing.T) {
	store := openTestLayerFS(t)
	session := uuid.New()
	adapter := &LayerFSStore{
		Store:   store,
		NextSeq: func(context.Context) (int64, error) { return 1, nil },
	}
	artifact, err := adapter.Put(context.Background(), ArtifactInput{
		Session: session.String(), Kind: ArtifactImage, Mime: "image/png", Data: []byte("no-scope-bytes"),
	})
	if err != nil {
		t.Fatal(err)
	}
	hash := artifactHash(t, artifact)
	if _, err := os.Stat(filepath.Join(store.Root(), "artifacts", string(hash)+".json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("no-scope Put wrote global metadata: %v", err)
	}
	if entries, err := os.ReadDir(filepath.Join(store.Root(), "artifacts", "owners")); err == nil && len(entries) > 0 {
		t.Fatalf("no-scope Put wrote owner records: %v", entries)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stat owner directory: %v", err)
	}
	reader := &artifactstore.Reader{Store: store, Metadata: artifactstore.NewMetadataStore(store.Root())}
	if _, err := reader.OpenSessionArtifact(context.Background(), uuid.New(), session, artifact.BlobID); !errors.Is(err, artifactstore.ErrNotFound) {
		t.Fatalf("no-scope artifact read error = %v, want ErrNotFound", err)
	}
}

// TestLayerFSStoreRejectsUnservableMime pins P2-1: a declared MIME that cannot
// be served must fail the Put before any CAS/retain/metadata write, never
// returning a reference that the readback route would 404.
func TestLayerFSStoreRejectsUnservableMime(t *testing.T) {
	payload := []byte("mime-validation-bytes")
	for _, tc := range []struct {
		name string
		kind string
		mime string
	}{
		{name: "active html", kind: ArtifactImage, mime: "text/html"},
		{name: "kind family mismatch", kind: ArtifactImage, mime: "video/mp4"},
		{name: "wildcard subtype", kind: ArtifactImage, mime: "image/*"},
		{name: "unparseable", kind: ArtifactImage, mime: "not a mime"},
		{name: "audio declared as video", kind: ArtifactVideo, mime: "audio/wav"},
		{name: "image declared as audio", kind: ArtifactAudio, mime: "image/png"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := openTestLayerFS(t)
			tenant, session := uuid.New(), uuid.New()
			ctx := agentcore.WithToolRunScope(context.Background(), agentcore.ToolRunScope{
				TenantID: tenant.String(), SessionID: session.String(),
			})
			adapter := &LayerFSStore{
				Store:   store,
				NextSeq: func(context.Context) (int64, error) { return 1, nil },
			}
			before := store.UsageBytes()
			artifact, err := adapter.Put(ctx, ArtifactInput{
				Session: session.String(), Kind: tc.kind, Mime: tc.mime, Data: payload,
			})
			if err == nil {
				t.Fatalf("Put accepted %s %q and returned %s", tc.kind, tc.mime, artifact.BlobID)
			}
			var typed *Error
			if !asAdapterError(err, &typed) || typed.Kind != KindRequest {
				t.Fatalf("error = %v, want typed invalid_request", err)
			}
			if artifact.BlobID != "" {
				t.Fatalf("failed Put returned blob id %q", artifact.BlobID)
			}
			if store.UsageBytes() != before {
				t.Fatalf("failed Put wrote CAS bytes: %d -> %d", before, store.UsageBytes())
			}
			if got := store.RefCount(layerfs.HashBytes(payload)); got != 0 {
				t.Fatalf("failed Put retained %d references, want 0", got)
			}
		})
	}

	for _, tc := range []struct{ name, mime string }{
		{name: "jpeg", mime: "image/jpeg"},
		{name: "octet stream", mime: "application/octet-stream"},
	} {
		t.Run("accepts "+tc.name, func(t *testing.T) {
			store := openTestLayerFS(t)
			tenant, session := uuid.New(), uuid.New()
			ctx := agentcore.WithToolRunScope(context.Background(), agentcore.ToolRunScope{
				TenantID: tenant.String(), SessionID: session.String(),
			})
			adapter := &LayerFSStore{
				Store:   store,
				NextSeq: func(context.Context) (int64, error) { return 1, nil },
			}
			artifact, err := adapter.Put(ctx, ArtifactInput{
				Session: session.String(), Kind: ArtifactImage, Mime: tc.mime, Data: payload,
			})
			if err != nil {
				t.Fatalf("Put rejected %q: %v", tc.mime, err)
			}
			if artifact.Mime != tc.mime {
				t.Fatalf("artifact MIME = %q, want %q", artifact.Mime, tc.mime)
			}
			reader := &artifactstore.Reader{Store: store, Metadata: artifactstore.NewMetadataStore(store.Root())}
			opened, err := reader.OpenSessionArtifact(ctx, tenant, session, artifact.BlobID)
			if err != nil {
				t.Fatalf("readback: %v", err)
			}
			_ = opened.Content.Close()
			if opened.Mime != tc.mime {
				t.Fatalf("readback MIME = %q, want %q", opened.Mime, tc.mime)
			}
		})
	}
}
