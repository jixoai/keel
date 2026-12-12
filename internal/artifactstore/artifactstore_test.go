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

// writeRawMetadata writes a metadata record directly into one owner directory,
// bypassing Put's validation. It models a legacy/corrupt record so the read
// side's defensive checks stay covered.
func writeRawMetadata(t *testing.T, metadata *MetadataStore, tenantID, sessionID string, hash layerfs.Hash, raw []byte) {
	t.Helper()
	owner, _, _, err := ownerKey(tenantID, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(metadata.Dir, owner)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, string(hash)+".json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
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
	tenant, session := uuid.New().String(), uuid.New().String()
	want := Metadata{
		Kind:           "image",
		Mime:           "IMAGE/PNG; charset=binary",
		Size:           11,
		Name:           "lighthouse.png",
		Width:          640,
		Height:         480,
		DurationMillis: 0,
	}
	if err := metadata.Put(tenant, session, hash, want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := metadata.Get(tenant, session, hash)
	if err != nil || !ok {
		t.Fatalf("Get: ok=%v err=%v", ok, err)
	}
	if got.BlobID != hash.Prefixed() || got.Mime != "image/png" || got.Kind != "image" ||
		got.Size != want.Size || got.Name != want.Name || got.Width != want.Width || got.Height != want.Height {
		t.Fatalf("metadata = %+v", got)
	}
	// A missing record is not an error: the reader decides what "not readable"
	// means (404), the store only reports absence.
	if _, ok, err := metadata.Get(tenant, session, layerfs.Hash(strings.Repeat("0", 64))); err != nil || ok {
		t.Fatalf("missing record: ok=%v err=%v", ok, err)
	}
	// Another owner does not see this record even with the same object hash.
	if _, ok, err := metadata.Get(uuid.New().String(), session, hash); err != nil || ok {
		t.Fatalf("other tenant record: ok=%v err=%v", ok, err)
	}
	if _, ok, err := metadata.Get(tenant, uuid.New().String(), hash); err != nil || ok {
		t.Fatalf("other session record: ok=%v err=%v", ok, err)
	}
}

func TestMetadataStoreIsolatedByOwner(t *testing.T) {
	store := openTestCAS(t)
	metadata := NewMetadataStore(store.Root())
	hash := putCAS(t, store, []byte("shared-bytes"))
	tenantA, tenantB := uuid.New().String(), uuid.New().String()
	sessionA, sessionB := uuid.New().String(), uuid.New().String()
	if err := metadata.Put(tenantA, sessionA, hash, Metadata{
		Kind: "image", Mime: "image/png", Size: int64(len("shared-bytes")), Name: "a.png",
	}); err != nil {
		t.Fatal(err)
	}
	if err := metadata.Put(tenantB, sessionB, hash, Metadata{
		Kind: "image", Mime: "image/jpeg", Size: int64(len("shared-bytes")), Name: "b.jpg",
	}); err != nil {
		t.Fatal(err)
	}
	a, ok, err := metadata.Get(tenantA, sessionA, hash)
	if err != nil || !ok || a.Mime != "image/png" || a.Name != "a.png" {
		t.Fatalf("owner A metadata = %+v ok=%v err=%v", a, ok, err)
	}
	b, ok, err := metadata.Get(tenantB, sessionB, hash)
	if err != nil || !ok || b.Mime != "image/jpeg" || b.Name != "b.jpg" {
		t.Fatalf("owner B metadata = %+v ok=%v err=%v", b, ok, err)
	}
	// Records live beside the owner marker, not in the global artifacts dir.
	ownerA, _, _, err := ownerKey(tenantA, sessionA)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(metadata.Dir, ownerA, string(hash)+".json")); err != nil {
		t.Fatalf("owner metadata file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(metadata.Dir, "..", string(hash)+".json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy global metadata path exists: %v", err)
	}
}

func TestMetadataStoreRejectsUnservableMime(t *testing.T) {
	store := openTestCAS(t)
	metadata := NewMetadataStore(store.Root())
	hash := putCAS(t, store, []byte("bytes"))
	tenant, session := uuid.New().String(), uuid.New().String()
	for _, tc := range []struct {
		name string
		kind string
		mime string
	}{
		{name: "active html", kind: "image", mime: "text/html"},
		{name: "kind family mismatch", kind: "image", mime: "video/mp4"},
		{name: "wildcard subtype", kind: "image", mime: "image/*"},
		{name: "wildcard any", kind: "image", mime: "*/*"},
		{name: "unparseable", kind: "image", mime: "not a mime"},
		{name: "empty", kind: "image", mime: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := metadata.Put(tenant, session, hash, Metadata{
				Kind: tc.kind, Mime: tc.mime, Size: 5,
			}); err == nil {
				t.Fatalf("Put accepted kind=%q mime=%q", tc.kind, tc.mime)
			}
		})
	}
	// application/octet-stream is a valid declaration for any media kind.
	if err := metadata.Put(tenant, session, hash, Metadata{
		Kind: "image", Mime: "application/octet-stream", Size: 5,
	}); err != nil {
		t.Fatalf("octet-stream rejected: %v", err)
	}
}

func TestMetadataStoreRejectsBadRecords(t *testing.T) {
	store := openTestCAS(t)
	metadata := NewMetadataStore(store.Root())
	hash := putCAS(t, store, []byte("bytes"))
	tenant, session := uuid.New().String(), uuid.New().String()

	if err := metadata.Put(tenant, session, hash, Metadata{Kind: "image", Mime: "not a mime", Size: 5}); err == nil {
		t.Fatal("Put accepted an unparseable MIME")
	}
	if err := metadata.Put(tenant, session, hash, Metadata{Kind: "image", Mime: "text/html", Size: 5}); err == nil {
		t.Fatal("Put accepted an unservable MIME")
	}
	if err := metadata.Put(tenant, session, hash, Metadata{Kind: "image", Mime: "image/png", Size: 0}); err == nil {
		t.Fatal("Put accepted a zero size")
	}
	// The writer enforces the reader's bound: a record larger than
	// maxMetadataBytes would be written but never readable.
	if err := metadata.Put(tenant, session, hash, Metadata{
		Kind: "image", Mime: "image/png", Size: 5, Name: strings.Repeat("x", maxMetadataBytes),
	}); err == nil {
		t.Fatal("Put accepted an oversized record")
	}

	// Two JSON documents in one record is corruption, not "last wins".
	owner, _, _, err := ownerKey(tenant, session)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(metadata.Dir, owner)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, string(hash)+".json")
	first, _ := json.Marshal(Metadata{BlobID: hash.Prefixed(), Kind: "image", Mime: "image/png", Size: 5})
	if err := os.WriteFile(path, append(first, []byte("\n{}\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := metadata.Get(tenant, session, hash); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("trailing document error = %v, want ErrCorrupt", err)
	}

	// A record naming another object cannot authorize these bytes.
	other := layerfs.Hash(strings.Repeat("1", 64))
	mismatched := Metadata{BlobID: other.Prefixed(), Kind: "image", Mime: "image/png", Size: 5}
	raw, _ := json.Marshal(mismatched)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := metadata.Get(tenant, session, hash); !errors.Is(err, ErrCorrupt) {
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
	if err := metadata.Put(tenant.String(), owner.String(), hash, Metadata{Kind: "video", Mime: "video/mp4", Size: int64(len(raw))}); err != nil {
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

func TestReaderETagCoversOwnerAndRepresentation(t *testing.T) {
	store := openTestCAS(t)
	metadata := NewMetadataStore(store.Root())
	owners := NewOwnerStore(store.Root())
	reader := &Reader{Store: store, Metadata: metadata, Owners: owners}
	ctx := context.Background()
	tenant, otherTenant, session := uuid.New(), uuid.New(), uuid.New()
	raw := []byte("etag-bytes")
	hash := putCAS(t, store, raw)
	if _, err := store.Retain(hash, layerfs.Ref{Session: session.String(), Seq: 1}); err != nil {
		t.Fatal(err)
	}
	if err := owners.Put(tenant.String(), session.String(), hash); err != nil {
		t.Fatal(err)
	}
	putMetadata := func(tenantID uuid.UUID, mime, name string) {
		t.Helper()
		if err := metadata.Put(tenantID.String(), session.String(), hash, Metadata{
			Kind: "image", Mime: mime, Size: int64(len(raw)), Name: name,
		}); err != nil {
			t.Fatal(err)
		}
	}
	open := func(tenantID uuid.UUID) SessionArtifact {
		t.Helper()
		opened, err := reader.OpenSessionArtifact(ctx, tenantID, session, hash.Prefixed())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = opened.Content.Close() })
		return opened
	}
	putMetadata(tenant, "image/png", "a.png")
	first := open(tenant)
	if first.ETag == "" || strings.HasPrefix(first.ETag, "W/") {
		t.Fatalf("ETag = %q, want a strong non-empty validator", first.ETag)
	}
	if first.ETag == `"`+hash.Prefixed()+`"` {
		t.Fatalf("ETag must not be the bare blob id %q", first.ETag)
	}
	if again := open(tenant); again.ETag != first.ETag {
		t.Fatalf("same representation ETag changed: %q -> %q", first.ETag, again.ETag)
	}
	// A name-only metadata change is not a new HTTP representation.
	putMetadata(tenant, "image/png", "renamed.png")
	if renamed := open(tenant); renamed.ETag != first.ETag {
		t.Fatalf("name-only change altered ETag: %q -> %q", first.ETag, renamed.ETag)
	}
	// The same bytes with a different MIME are a different representation.
	putMetadata(tenant, "image/jpeg", "renamed.jpg")
	second := open(tenant)
	if second.ETag == first.ETag {
		t.Fatalf("MIME change kept ETag %q", first.ETag)
	}
	// The same bytes and MIME under another owner also get a distinct
	// validator, so a private cache cannot cross tenants.
	if err := owners.Put(otherTenant.String(), session.String(), hash); err != nil {
		t.Fatal(err)
	}
	putMetadata(otherTenant, "image/jpeg", "renamed.jpg")
	if third := open(otherTenant); third.ETag == second.ETag {
		t.Fatalf("cross-tenant ETag collision: %q", second.ETag)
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

	// An active/non-media provider type is refused by the storage invariant
	// rather than persisted as a record the read route would 404.
	if err := metadata.Put(tenant.String(), session.String(), hash, Metadata{
		Kind: "image", Mime: "text/html", Size: int64(len(raw)),
	}); err == nil {
		t.Fatal("metadata Put accepted text/html")
	}
	// The read path still defends records written around the invariant: a raw
	// text/html record is not servable and answers 404.
	rawRecord, _ := json.Marshal(Metadata{
		BlobID: hash.Prefixed(), Kind: "image", Mime: "text/html", Size: int64(len(raw)),
	})
	writeRawMetadata(t, metadata, tenant.String(), session.String(), hash, rawRecord)
	if _, err := reader.OpenSessionArtifact(ctx, tenant, session, hash.Prefixed()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("text/html error = %v, want ErrNotFound", err)
	}
	// Wildcard subtypes and a kind/family mismatch are also unreadable, even
	// when a legacy/corrupt writer bypassed Put.
	for _, tc := range []struct {
		name string
		kind string
		mime string
	}{
		{name: "wildcard subtype", kind: "image", mime: "image/*"},
		{name: "kind family mismatch", kind: "image", mime: "video/mp4"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rawRecord, _ := json.Marshal(Metadata{
				BlobID: hash.Prefixed(), Kind: tc.kind, Mime: tc.mime, Size: int64(len(raw)),
			})
			writeRawMetadata(t, metadata, tenant.String(), session.String(), hash, rawRecord)
			if _, err := reader.OpenSessionArtifact(ctx, tenant, session, hash.Prefixed()); !errors.Is(err, ErrNotFound) {
				t.Fatalf("%s error = %v, want ErrNotFound", tc.name, err)
			}
		})
	}
}

func TestReaderIgnoresLegacyGlobalMetadata(t *testing.T) {
	store := openTestCAS(t)
	metadata := NewMetadataStore(store.Root())
	owners := NewOwnerStore(store.Root())
	reader := &Reader{Store: store, Metadata: metadata, Owners: owners}
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()
	raw := []byte("legacy-global-record")
	hash := putCAS(t, store, raw)
	if _, err := store.Retain(hash, layerfs.Ref{Session: session.String(), Seq: 1}); err != nil {
		t.Fatal(err)
	}
	if err := owners.Put(tenant.String(), session.String(), hash); err != nil {
		t.Fatal(err)
	}
	// A pre-owner global record is not a fallback: Alpha 零兼容 treats it as
	// missing rather than migrating or reading it.
	legacyDir := filepath.Join(store.Root(), metadataDirName)
	if err := os.MkdirAll(legacyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	legacy, _ := json.Marshal(Metadata{
		BlobID: hash.Prefixed(), Kind: "image", Mime: "image/png", Size: int64(len(raw)),
	})
	if err := os.WriteFile(filepath.Join(legacyDir, string(hash)+".json"), legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.OpenSessionArtifact(ctx, tenant, session, hash.Prefixed()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("legacy global metadata error = %v, want ErrNotFound", err)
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
	if err := metadata.Put(tenant.String(), session.String(), hash, Metadata{Kind: "image", Mime: "image/png", Size: int64(len(raw)) + 1}); err != nil {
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
	if err := metadata.Put(tenant.String(), session.String(), missing, Metadata{Kind: "image", Mime: "image/png", Size: 4}); err != nil {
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
	if err := NewMetadataStore("").Put(uuid.New().String(), uuid.New().String(), layerfs.Hash(strings.Repeat("a", 64)), Metadata{Mime: "image/png", Size: 1}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("empty root error = %v, want ErrNotConfigured", err)
	}
	if err := NewOwnerStore("").Put(uuid.New().String(), uuid.New().String(), layerfs.Hash(strings.Repeat("a", 64))); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("empty owner root error = %v, want ErrNotConfigured", err)
	}
}
