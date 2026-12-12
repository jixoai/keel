package artifactstore

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/layerfs"
)

func openTestCAS(t *testing.T) *layerfs.Store {
	t.Helper()
	store, err := layerfs.Open(t.TempDir(), layerfs.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

// putCAS stores raw bytes and returns their canonical hash.
func putCAS(t *testing.T, store *layerfs.Store, raw []byte) layerfs.Hash {
	t.Helper()
	hash, _, err := store.PutBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

func TestParseBlobRefIsStrict(t *testing.T) {
	digest := strings.Repeat("ab", sha256.Size)
	valid := []string{
		"sha256:" + digest,
		"SHA256:" + digest,
		"Sha256:" + strings.ToUpper(digest),
	}
	for _, raw := range valid {
		hash, err := ParseBlobRef(raw)
		if err != nil {
			t.Fatalf("ParseBlobRef(%q): %v", raw, err)
		}
		if hash.Prefixed() != "sha256:"+digest {
			t.Fatalf("ParseBlobRef(%q) = %q, want canonical lowercase", raw, hash.Prefixed())
		}
	}

	invalid := []string{
		"",
		digest,                              // bare hex is not the route grammar
		"sha256",                            // no colon/digest
		"sha256:",                           // empty digest
		"sha256:" + digest[:63],             // short
		"sha256:" + digest + "ab",           // long
		"md5:" + digest,                     // wrong prefix
		"sha256:" + strings.Repeat("g", 64), // non-hex
		"sha256:" + digest + " ",            // trailing space
		" sha256:" + digest,                 // leading space
		"sha256:" + digest[:63] + "/",       // traversal/slash
		"sha256:" + digest[:60] + "..",      // dot segment
	}
	for _, raw := range invalid {
		if _, err := ParseBlobRef(raw); !errors.Is(err, ErrInvalidBlobRef) {
			t.Fatalf("ParseBlobRef(%q) error = %v, want ErrInvalidBlobRef", raw, err)
		}
	}
}

func TestMetadataStoreRoundTrip(t *testing.T) {
	store := openTestCAS(t)
	metadata := NewMetadataStore(store.Root())
	hash := putCAS(t, store, []byte("image-bytes"))
	want := Metadata{
		Kind:           "image",
		Mime:           "IMAGE/PNG; charset=binary",
		Size:           11,
		Name:           "lighthouse.png",
		Width:          640,
		Height:         480,
		DurationMillis: 0,
	}
	if err := metadata.Put(hash, want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := metadata.Get(hash)
	if err != nil || !ok {
		t.Fatalf("Get: ok=%v err=%v", ok, err)
	}
	if got.BlobID != hash.Prefixed() || got.Mime != "image/png" || got.Kind != "image" ||
		got.Size != want.Size || got.Name != want.Name || got.Width != want.Width || got.Height != want.Height {
		t.Fatalf("metadata = %+v", got)
	}
	// A missing record is not an error: the reader decides what "not readable"
	// means (404), the store only reports absence.
	if _, ok, err := metadata.Get(layerfs.Hash(strings.Repeat("0", 64))); err != nil || ok {
		t.Fatalf("missing record: ok=%v err=%v", ok, err)
	}
}

func TestMetadataStoreRejectsBadRecords(t *testing.T) {
	store := openTestCAS(t)
	metadata := NewMetadataStore(store.Root())
	hash := putCAS(t, store, []byte("bytes"))

	if err := metadata.Put(hash, Metadata{Kind: "image", Mime: "not a mime", Size: 5}); err == nil {
		t.Fatal("Put accepted an unparseable MIME")
	}
	if err := metadata.Put(hash, Metadata{Kind: "image", Mime: "image/png", Size: 0}); err == nil {
		t.Fatal("Put accepted a zero size")
	}
	// The writer enforces the reader's bound: a record larger than
	// maxMetadataBytes would be written but never readable.
	if err := metadata.Put(hash, Metadata{
		Kind: "image", Mime: "image/png", Size: 5, Name: strings.Repeat("x", maxMetadataBytes),
	}); err == nil {
		t.Fatal("Put accepted an oversized record")
	}

	// Two JSON documents in one record is corruption, not "last wins".
	path := filepath.Join(metadata.Dir, string(hash)+".json")
	if err := os.MkdirAll(metadata.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	first, _ := json.Marshal(Metadata{BlobID: hash.Prefixed(), Kind: "image", Mime: "image/png", Size: 5})
	if err := os.WriteFile(path, append(first, []byte("\n{}\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := metadata.Get(hash); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("trailing document error = %v, want ErrCorrupt", err)
	}

	// A record naming another object cannot authorize these bytes.
	other := layerfs.Hash(strings.Repeat("1", 64))
	mismatched := Metadata{BlobID: other.Prefixed(), Kind: "image", Mime: "image/png", Size: 5}
	raw, _ := json.Marshal(mismatched)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := metadata.Get(hash); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("mismatched blob id error = %v, want ErrCorrupt", err)
	}
}

func TestReaderRequiresTheSessionReference(t *testing.T) {
	store := openTestCAS(t)
	metadata := NewMetadataStore(store.Root())
	owners := NewOwnerStore(store.Root())
	reader := &Reader{Store: store, Metadata: metadata, Owners: owners}
	ctx := context.Background()
	tenant, owner, other := uuid.New(), uuid.New(), uuid.New()
	raw := []byte("video-bytes")
	hash := putCAS(t, store, raw)
	if _, err := store.Retain(hash, layerfs.Ref{Session: owner.String(), Seq: 1}); err != nil {
		t.Fatal(err)
	}
	if err := metadata.Put(hash, Metadata{Kind: "video", Mime: "video/mp4", Size: int64(len(raw))}); err != nil {
		t.Fatal(err)
	}
	if err := owners.Put(tenant.String(), owner.String(), hash); err != nil {
		t.Fatal(err)
	}

	opened, err := reader.OpenSessionArtifact(ctx, tenant, owner, hash.Prefixed())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = opened.Content.Close() }()
	if opened.Mime != "video/mp4" || opened.Size != int64(len(raw)) || opened.BlobID != hash.Prefixed() {
		t.Fatalf("opened = %+v", opened)
	}
	body, err := io.ReadAll(opened.Content)
	if err != nil || string(body) != string(raw) {
		t.Fatalf("body = %q err=%v", body, err)
	}

	// Another session (same tenant or another) has no owner marker: 404.
	if _, err := reader.OpenSessionArtifact(ctx, tenant, other, hash.Prefixed()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other session error = %v, want ErrNotFound", err)
	}
	// Another tenant with the same session id is the collision the marker
	// exists to close: no marker for (otherTenant, owner) even though the
	// layerfs ref names owner.
	otherTenant := uuid.New()
	if _, err := reader.OpenSessionArtifact(ctx, otherTenant, owner, hash.Prefixed()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other tenant error = %v, want ErrNotFound", err)
	}
	// The uppercase display form resolves to the same object.
	openedUpper, err := reader.OpenSessionArtifact(ctx, tenant, owner, strings.ToUpper(hash.Prefixed()))
	if err != nil {
		t.Fatalf("uppercase ref: %v", err)
	}
	_ = openedUpper.Content.Close()
	if _, err := reader.OpenSessionArtifact(ctx, tenant, owner, hash.String()); !errors.Is(err, ErrInvalidBlobRef) {
		t.Fatalf("bare hex error = %v, want ErrInvalidBlobRef", err)
	}
}

func TestReaderRefusesWithoutServableMetadata(t *testing.T) {
	store := openTestCAS(t)
	metadata := NewMetadataStore(store.Root())
	owners := NewOwnerStore(store.Root())
	reader := &Reader{Store: store, Metadata: metadata, Owners: owners}
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()
	raw := []byte("bytes-without-metadata")
	hash := putCAS(t, store, raw)
	if _, err := store.Retain(hash, layerfs.Ref{Session: session.String(), Seq: 1}); err != nil {
		t.Fatal(err)
	}
	if err := owners.Put(tenant.String(), session.String(), hash); err != nil {
		t.Fatal(err)
	}
	// A retained object with no metadata record is not guessed from its bytes.
	if _, err := reader.OpenSessionArtifact(ctx, tenant, session, hash.Prefixed()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing metadata error = %v, want ErrNotFound", err)
	}

	// An active/non-media provider type is refused rather than served inline.
	if err := metadata.Put(hash, Metadata{Kind: "image", Mime: "text/html", Size: int64(len(raw))}); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.OpenSessionArtifact(ctx, tenant, session, hash.Prefixed()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("text/html error = %v, want ErrNotFound", err)
	}
}

func TestReaderFailsClosedOnCorruption(t *testing.T) {
	store := openTestCAS(t)
	metadata := NewMetadataStore(store.Root())
	owners := NewOwnerStore(store.Root())
	reader := &Reader{Store: store, Metadata: metadata, Owners: owners}
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()
	raw := []byte("bytes")
	hash := putCAS(t, store, raw)
	if _, err := store.Retain(hash, layerfs.Ref{Session: session.String(), Seq: 1}); err != nil {
		t.Fatal(err)
	}
	if err := owners.Put(tenant.String(), session.String(), hash); err != nil {
		t.Fatal(err)
	}
	if err := metadata.Put(hash, Metadata{Kind: "image", Mime: "image/png", Size: int64(len(raw)) + 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.OpenSessionArtifact(ctx, tenant, session, hash.Prefixed()); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("size mismatch error = %v, want ErrCorrupt", err)
	}

	// Metadata naming an object that is gone is not readable, not a panic.
	missing := layerfs.Hash(strings.Repeat("2", 64))
	if _, err := store.Retain(missing, layerfs.Ref{Session: session.String(), Seq: 2}); err != nil {
		t.Fatal(err)
	}
	if err := owners.Put(tenant.String(), session.String(), missing); err != nil {
		t.Fatal(err)
	}
	if err := metadata.Put(missing, Metadata{Kind: "image", Mime: "image/png", Size: 4}); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.OpenSessionArtifact(ctx, tenant, session, missing.Prefixed()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing object error = %v, want ErrNotFound", err)
	}
}

func TestReaderWithoutConfiguration(t *testing.T) {
	if _, err := (*Reader)(nil).OpenSessionArtifact(context.Background(), uuid.New(), uuid.New(), "sha256:"+strings.Repeat("a", 64)); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("nil reader error = %v, want ErrNotConfigured", err)
	}
	if err := NewMetadataStore("").Put(layerfs.Hash(strings.Repeat("a", 64)), Metadata{Mime: "image/png", Size: 1}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("empty root error = %v, want ErrNotConfigured", err)
	}
	if err := NewOwnerStore("").Put(uuid.New().String(), uuid.New().String(), layerfs.Hash(strings.Repeat("a", 64))); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("empty owner root error = %v, want ErrNotConfigured", err)
	}
}
