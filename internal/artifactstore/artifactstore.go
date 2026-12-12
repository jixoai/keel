// Package artifactstore is the read side of generated media artifacts.
//
// The bytes live in internal/layerfs, content addressed by their sha256. The
// layerfs reference journal records which sessions retain an object, but it
// deliberately carries no media facts (MIME type, kind, name). This package
// adds one small JSON record per (tenant, session, object) so an HTTP read can
// answer with the adapter-declared Content-Type instead of sniffing bytes, and
// it opens an object only when the named session's retention references it:
//
//   - <layerfs root>/artifacts/owners/<hash(tenant, session)>/<sha256>.json:
//     MIME/kind/size/name as that owner stored the object. Metadata is
//     owner-scoped: the same bytes written by another tenant or session keep
//     their own record and never overwrite this one.
//   - <layerfs root>/artifacts/owners/<hash(tenant, session)>/<sha256>: the
//     tenant+session that produced the object (the readback ownership fact).
//   - layerfs refs.log: (session, seq) retention references; the object stays
//     alive while a reference exists.
//
// A missing metadata record is not guessed from the bytes: the artifact is
// simply not readable (ErrNotFound). This is the "无元数据时拒绝，不猜" rule of
// the session-artifacts specification.
//
// Alpha 零兼容：the pre-owner global <layerfs root>/artifacts/<sha256>.json
// layout is not read and is not migrated; those records are treated as missing
// (404).
package artifactstore

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/layerfs"
)

// metadataDirName is the directory beside the layerfs CAS root that holds the
// owner directories (metadata records and owner markers). It is not part of
// the CAS layout: layerfs only scans two-character directories for objects, so
// this name is never mistaken for one.
const metadataDirName = "artifacts"

// maxMetadataBytes bounds one metadata record. The record is written by this
// package and is a few hundred bytes; the bound keeps a corrupt/truncated file
// from being read whole into memory.
const maxMetadataBytes = 64 << 10

var (
	// ErrNotFound is the honest "no readable artifact for this session": the
	// session does not reference the object, the object is gone, or no metadata
	// names a servable type. The HTTP edge maps it to 404, so existence is not
	// leaked to a caller who is not allowed to read it.
	ErrNotFound = errors.New("artifactstore: artifact is not readable for this session")
	// ErrInvalidBlobRef rejects anything that is not the strict display form
	// "sha256:<64 hex>". The prefix is case-insensitive and hex digits are
	// normalized to lowercase, matching the layerfs reference grammar.
	ErrInvalidBlobRef = errors.New("artifactstore: blob reference must be sha256:<64 hex>")
	// ErrCorrupt reports a metadata/object inconsistency (size mismatch, a
	// record naming another object, malformed JSON). The HTTP edge answers 500,
	// never a guessed type or a partial body.
	ErrCorrupt = errors.New("artifactstore: artifact metadata is corrupt")
	// ErrNotConfigured reports a Reader or MetadataStore without its store/dir.
	// A deployment that has no layerfs must answer 501/500 rather than silently
	// serving nothing as a 404.
	ErrNotConfigured = errors.New("artifactstore: artifact store is not configured")
)

// Metadata is the durable read-side fact of one artifact object. BlobID is the
// canonical display form ("sha256:<hex>"); Size is the byte count the adapter
// stored (the CAS size is the authority and must match).
type Metadata struct {
	BlobID         string `json:"blobId"`
	Kind           string `json:"kind"`
	Mime           string `json:"mime"`
	Size           int64  `json:"size"`
	Name           string `json:"name,omitempty"`
	Width          int    `json:"width,omitempty"`
	Height         int    `json:"height,omitempty"`
	DurationMillis int64  `json:"durationMillis,omitempty"`
}

// ValidateServableMime enforces the read route's media allowlist and the
// kind/family relation. mediaType must already be a canonical media type (no
// parameters): image/*, video/*, audio/* are servable, and
// application/octet-stream is allowed for every media kind. A media kind must
// match its own family (an image kind cannot claim video/mp4); an empty kind
// only requires a servable type. The read path keeps its own defensive check
// for records written before this invariant existed.
func ValidateServableMime(kind, mediaType string) error {
	if !servableMime(mediaType) {
		return fmt.Errorf("artifactstore: artifact MIME %q is not servable", mediaType)
	}
	if mediaType == "application/octet-stream" {
		return nil
	}
	switch kind {
	case "":
		return nil
	case "image", "video", "audio":
		if !strings.HasPrefix(mediaType, kind+"/") {
			return fmt.Errorf("artifactstore: artifact kind %q does not match MIME %q", kind, mediaType)
		}
		return nil
	default:
		return fmt.Errorf("artifactstore: artifact kind %q cannot carry MIME %q", kind, mediaType)
	}
}

// MetadataStore persists one Metadata record per (tenant, session, object
// hash). Records live in the owner directory beside the owner marker, so the
// same bytes written by different tenants/sessions never overwrite each other.
// Safe for concurrent use: every write goes through a temporary file and a
// rename.
type MetadataStore struct {
	// Dir is <layerfs root>/artifacts/owners.
	Dir string
}

// NewMetadataStore places the records under one layerfs root. An empty root
// returns a store without a directory; Put then fails closed instead of
// writing into the process working directory.
func NewMetadataStore(layerfsRoot string) *MetadataStore {
	root := strings.TrimSpace(layerfsRoot)
	if root == "" {
		return &MetadataStore{}
	}
	return &MetadataStore{Dir: filepath.Join(root, metadataDirName, "owners")}
}

// Put records the metadata of one object for one (tenant, session) owner. It
// normalizes BlobID to the hash and MIME to its canonical media type
// (parameters are dropped) and rejects an unparseable or unservable MIME: a
// record that cannot be served must never be written.
func (s *MetadataStore) Put(tenantID, sessionID string, hash layerfs.Hash, meta Metadata) error {
	if s == nil || strings.TrimSpace(s.Dir) == "" {
		return ErrNotConfigured
	}
	if !hash.Valid() {
		return fmt.Errorf("artifactstore: invalid object hash %q", string(hash))
	}
	owner, _, _, err := ownerKey(tenantID, sessionID)
	if err != nil {
		return err
	}
	mediaType, _, err := mime.ParseMediaType(strings.TrimSpace(meta.Mime))
	if err != nil || mediaType == "" {
		return fmt.Errorf("artifactstore: invalid artifact MIME %q", meta.Mime)
	}
	if err := ValidateServableMime(meta.Kind, mediaType); err != nil {
		return err
	}
	if meta.Size <= 0 {
		return fmt.Errorf("artifactstore: artifact size %d is not positive", meta.Size)
	}
	meta.BlobID = hash.Prefixed()
	meta.Mime = mediaType
	raw, err := json.Marshal(meta)
	if err != nil {
		return fmt.Errorf("artifactstore: encode metadata: %w", err)
	}
	raw = append(raw, '\n')
	// The read side refuses records beyond this bound; writing one would make
	// the artifact silently unreadable, so the writer enforces the same limit.
	if len(raw) > maxMetadataBytes {
		return fmt.Errorf("artifactstore: metadata record is %d bytes (max %d)", len(raw), maxMetadataBytes)
	}

	dir := filepath.Join(s.Dir, owner)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("artifactstore: create metadata directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "artifact-*.json")
	if err != nil {
		return fmt.Errorf("artifactstore: create metadata record: %w", err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("artifactstore: set metadata mode: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("artifactstore: write metadata record: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("artifactstore: sync metadata record: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("artifactstore: close metadata record: %w", err)
	}
	path := s.path(owner, hash)
	if err := os.Rename(tmpName, path); err != nil {
		// Windows refuses a rename over an existing file. The record for one
		// owner+hash is tiny; removing then renaming is the same accepted
		// fallback the settings file uses.
		if removeErr := os.Remove(path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			return fmt.Errorf("artifactstore: replace metadata record: %w", err)
		}
		if renameErr := os.Rename(tmpName, path); renameErr != nil {
			return fmt.Errorf("artifactstore: replace metadata record: %w", renameErr)
		}
	}
	// Best-effort directory fsync so the rename survives a crash; a platform
	// that cannot sync a directory (Windows) still keeps the record visible.
	if directory, openErr := os.Open(dir); openErr == nil {
		_ = directory.Sync()
		_ = directory.Close()
	}
	if directory, openErr := os.Open(s.Dir); openErr == nil {
		_ = directory.Sync()
		_ = directory.Close()
	}
	return nil
}

// Get reads one owner's metadata record. ok is false when no record exists for
// this (tenant, session) or when the record names no servable MIME type;
// callers treat both as not readable. A malformed record, a mismatched blob id
// or a non-positive size is ErrCorrupt.
func (s *MetadataStore) Get(tenantID, sessionID string, hash layerfs.Hash) (Metadata, bool, error) {
	if s == nil || strings.TrimSpace(s.Dir) == "" {
		return Metadata{}, false, ErrNotConfigured
	}
	if !hash.Valid() {
		return Metadata{}, false, ErrInvalidBlobRef
	}
	owner, _, _, err := ownerKey(tenantID, sessionID)
	if err != nil {
		return Metadata{}, false, err
	}
	file, err := os.Open(s.path(owner, hash))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Metadata{}, false, nil
		}
		return Metadata{}, false, fmt.Errorf("artifactstore: open metadata record: %w", err)
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return Metadata{}, false, fmt.Errorf("artifactstore: stat metadata record: %w", err)
	}
	if info.Size() > maxMetadataBytes {
		return Metadata{}, false, fmt.Errorf("%w: metadata record is %d bytes (max %d)",
			ErrCorrupt, info.Size(), maxMetadataBytes)
	}

	var meta Metadata
	decoder := json.NewDecoder(io.LimitReader(file, maxMetadataBytes+1))
	if err := decoder.Decode(&meta); err != nil {
		return Metadata{}, false, fmt.Errorf("%w: decode metadata: %v", ErrCorrupt, err)
	}
	// One document per record, no second value or trailing garbage: a torn or
	// concatenated file is corrupt, not "the last record wins".
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return Metadata{}, false, fmt.Errorf("%w: metadata has trailing bytes", ErrCorrupt)
	}
	if meta.BlobID != hash.Prefixed() {
		return Metadata{}, false, fmt.Errorf("%w: metadata names %q, expected %q",
			ErrCorrupt, meta.BlobID, hash.Prefixed())
	}
	if meta.Size <= 0 {
		return Metadata{}, false, fmt.Errorf("%w: metadata size %d is not positive", ErrCorrupt, meta.Size)
	}
	mediaType, _, err := mime.ParseMediaType(strings.TrimSpace(meta.Mime))
	if err != nil || mediaType == "" {
		// The record exists but names no type: refuse to guess, exactly like a
		// missing record.
		return Metadata{}, false, nil
	}
	meta.Mime = mediaType
	return meta, true, nil
}

func (s *MetadataStore) path(owner string, hash layerfs.Hash) string {
	return filepath.Join(s.Dir, owner, string(hash)+".json")
}

// OwnerStore records which (tenant, session) produced one artifact object.
// The layerfs reference journal names the session only (it is the retention
// journal), while tenancy lives in the store's session rows; a client-supplied
// session UUID can exist in two tenants. This marker keyed by the canonical
// (tenant, session) pair is the artifact route's ownership fact, so the same
// blob ref cannot be read through a colliding session id in another tenant.
type OwnerStore struct {
	Dir string
}

// NewOwnerStore places the ownership markers under one layerfs root.
func NewOwnerStore(layerfsRoot string) *OwnerStore {
	root := strings.TrimSpace(layerfsRoot)
	if root == "" {
		return &OwnerStore{}
	}
	return &OwnerStore{Dir: filepath.Join(root, metadataDirName, "owners")}
}

// Put records that (tenant, session) produced hash. Production passes canonical
// UUIDs; a test/embedding scope may use another non-empty stable string, which
// is normalized by ownerKey so the reader can match the same pair. Empty ids
// are refused.
func (s *OwnerStore) Put(tenantID, sessionID string, hash layerfs.Hash) error {
	if s == nil || strings.TrimSpace(s.Dir) == "" {
		return ErrNotConfigured
	}
	if !hash.Valid() {
		return fmt.Errorf("artifactstore: invalid object hash %q", string(hash))
	}
	owner, tenant, session, err := ownerKey(tenantID, sessionID)
	if err != nil {
		return err
	}
	dir := filepath.Join(s.Dir, owner)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("artifactstore: create owner directory: %w", err)
	}
	path := filepath.Join(dir, string(hash))
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("artifactstore: write owner marker: %w", err)
	}
	if _, err := fmt.Fprintln(file, tenant); err != nil {
		_ = file.Close()
		return fmt.Errorf("artifactstore: write owner marker: %w", err)
	}
	if _, err := fmt.Fprintln(file, session); err != nil {
		_ = file.Close()
		return fmt.Errorf("artifactstore: write owner marker: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return fmt.Errorf("artifactstore: sync owner marker: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("artifactstore: close owner marker: %w", err)
	}
	// Best-effort directory fsync so the marker and its owner directory survive
	// a crash before the retention reference is written.
	if directory, openErr := os.Open(dir); openErr == nil {
		_ = directory.Sync()
		_ = directory.Close()
	}
	if directory, openErr := os.Open(s.Dir); openErr == nil {
		_ = directory.Sync()
		_ = directory.Close()
	}
	return nil
}

// Has reports whether (tenant, session) produced hash.
func (s *OwnerStore) Has(tenantID, sessionID string, hash layerfs.Hash) (bool, error) {
	if s == nil || strings.TrimSpace(s.Dir) == "" {
		return false, ErrNotConfigured
	}
	if !hash.Valid() {
		return false, ErrInvalidBlobRef
	}
	owner, _, _, err := ownerKey(tenantID, sessionID)
	if err != nil {
		return false, err
	}
	_, err = os.Stat(filepath.Join(s.Dir, owner, string(hash)))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("artifactstore: stat owner marker: %w", err)
	}
	return true, nil
}

// ownerKey normalizes the two ids and returns the directory name plus the
// normalized strings (the marker content). Production passes canonical UUIDs;
// a test/embedding scope may use another non-empty stable string, which is
// hashed as-is so a media call does not fail merely because its ids are not
// UUIDs. The hash is content-addressed, so a collision in the key would need a
// SHA-256 collision; the raw ids never enter a path.
func ownerKey(tenantID, sessionID string) (string, string, string, error) {
	tenant := strings.TrimSpace(tenantID)
	if tenant == "" {
		return "", "", "", fmt.Errorf("artifactstore: tenant id is required")
	}
	if parsed, err := uuid.Parse(tenant); err == nil && parsed != uuid.Nil {
		tenant = parsed.String()
	}
	session := strings.TrimSpace(sessionID)
	if session == "" {
		return "", "", "", fmt.Errorf("artifactstore: session id is required")
	}
	if parsed, err := uuid.Parse(session); err == nil && parsed != uuid.Nil {
		session = parsed.String()
	}
	sum := sha256.Sum256([]byte(tenant + "\x00" + session))
	return fmt.Sprintf("%x", sum), tenant, session, nil
}

// ParseBlobRef parses the route's strict blob reference. Unlike
// layerfs.ParseHash it does not accept a bare hex digest and does not trim
// spaces: a URL path segment is either exactly "sha256:<64 hex>" (prefix
// case-insensitive, hex case-insensitive) or a client error.
func ParseBlobRef(value string) (layerfs.Hash, error) {
	prefix := layerfs.HashPrefix
	if len(value) != len(prefix)+sha256.Size*2 {
		return "", ErrInvalidBlobRef
	}
	if !strings.EqualFold(value[:len(prefix)], prefix) {
		return "", ErrInvalidBlobRef
	}
	// layerfs.ParseHash validates the digest and lowercases it (the storage
	// spelling); the length check above already excludes surrounding space.
	hash, err := layerfs.ParseHash(value[len(prefix):])
	if err != nil {
		return "", ErrInvalidBlobRef
	}
	return hash, nil
}

// SessionArtifact is one readable artifact: an open seekable layerfs object
// plus the metadata the HTTP edge needs. The caller closes Content.
type SessionArtifact struct {
	Content io.ReadSeekCloser
	BlobID  string
	// ETag is the strong representation validator for this owner's response.
	// It covers the blob identity, canonical MIME, size and owner key, so a
	// metadata change (or the same bytes read through another owner) cannot
	// reuse a stale 304. The HTTP edge sets it verbatim.
	ETag string
	Mime string
	Name string
	Size int64
}

// Reader opens artifacts for one (tenant, session). A session may read an
// object only when it produced it (the tenant+session owner marker written at
// Put) and its layerfs retention still references it. Metadata is read from
// that same owner directory, so a different tenant/session that stored the
// same bytes cannot change this reader's Content-Type/kind/name. The handler
// performs the tenant/session lookup and relation decision before calling it;
// this marker additionally prevents a colliding client-supplied session UUID
// in another tenant from reaching the bytes.
type Reader struct {
	Store    *layerfs.Store
	Metadata *MetadataStore
	// Owners defaults to NewOwnerStore(Store.Root()).
	Owners *OwnerStore
}

var _ interface {
	OpenSessionArtifact(context.Context, uuid.UUID, uuid.UUID, string) (SessionArtifact, error)
} = (*Reader)(nil)

// OpenSessionArtifact validates the reference, checks the tenant/session owner
// marker and the retention reference, loads the artifact metadata and opens the
// CAS object for a streaming read. The object is never read into memory here;
// the HTTP edge passes the returned file to http.ServeContent, which streams
// ranges.
func (r *Reader) OpenSessionArtifact(ctx context.Context, tenantID, sessionID uuid.UUID, blobRef string) (SessionArtifact, error) {
	if r == nil || r.Store == nil || r.Metadata == nil {
		return SessionArtifact{}, ErrNotConfigured
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return SessionArtifact{}, err
		}
	}
	hash, err := ParseBlobRef(blobRef)
	if err != nil {
		return SessionArtifact{}, err
	}
	owners := r.Owners
	if owners == nil {
		owners = NewOwnerStore(r.Store.Root())
	}
	owned, err := owners.Has(tenantID.String(), sessionID.String(), hash)
	if err != nil {
		return SessionArtifact{}, err
	}
	if !owned || !referencedBySession(r.Store, hash, sessionID.String()) {
		return SessionArtifact{}, ErrNotFound
	}
	meta, ok, err := r.Metadata.Get(tenantID.String(), sessionID.String(), hash)
	if err != nil {
		return SessionArtifact{}, err
	}
	if !ok {
		return SessionArtifact{}, ErrNotFound
	}
	// Re-apply the write-side invariant to records that may predate it or were
	// written around Put (legacy/corrupt files): an unservable MIME, a wildcard
	// subtype or a kind/family mismatch is not a servable representation.
	if err := ValidateServableMime(meta.Kind, meta.Mime); err != nil {
		return SessionArtifact{}, ErrNotFound
	}
	object, err := r.Store.Open(hash)
	if err != nil {
		if errors.Is(err, layerfs.ErrNotFound) {
			return SessionArtifact{}, ErrNotFound
		}
		return SessionArtifact{}, fmt.Errorf("artifactstore: open object: %w", err)
	}
	if object.Size != meta.Size {
		_ = object.Close()
		return SessionArtifact{}, fmt.Errorf("%w: metadata size %d, object size %d",
			ErrCorrupt, meta.Size, object.Size)
	}
	owner, _, _, err := ownerKey(tenantID.String(), sessionID.String())
	if err != nil {
		_ = object.Close()
		return SessionArtifact{}, err
	}
	return SessionArtifact{
		Content: object,
		BlobID:  hash.Prefixed(),
		ETag:    representationETag(owner, hash, meta),
		Mime:    meta.Mime,
		Name:    meta.Name,
		Size:    object.Size,
	}, nil
}

// representationETag builds a strong validator for the response
// representation. It covers the owner, blob identity, canonical MIME and
// size: identical bytes stored with a different MIME (or by a different
// owner) yield a different validator, so a conditional request can never
// reuse a 304 for a stale Content-Type.
func representationETag(owner string, hash layerfs.Hash, meta Metadata) string {
	sum := sha256.Sum256([]byte(owner + "\x00" + hash.Prefixed() + "\x00" +
		meta.Mime + "\x00" + fmt.Sprintf("%d", meta.Size)))
	return `"repr-` + fmt.Sprintf("%x", sum) + `"`
}

// referencedBySession reports whether the session's retention references the
// object. The layerfs reference journal is the ownership record for generated
// bytes: a reference is written by the tool call that stored them and by the
// file manifest write path, so "produced or referenced by this session" has a
// single source.
func referencedBySession(store *layerfs.Store, hash layerfs.Hash, session string) bool {
	if store == nil || session == "" {
		return false
	}
	for _, ref := range store.Refs(hash) {
		if ref.Session == session {
			return true
		}
	}
	return false
}

// servableMime keeps the response to the media families this artifact route
// serves. A provider-controlled text/html (or any other active type) must not
// be served inline from the API origin; application/octet-stream is safe to
// serve as a download. The check rejects rather than rewrites, so the route
// never invents a Content-Type.
func servableMime(mediaType string) bool {
	// Wildcard subtypes parse successfully but name no concrete representation.
	if strings.HasSuffix(mediaType, "/*") {
		return false
	}
	switch {
	case strings.HasPrefix(mediaType, "image/"),
		strings.HasPrefix(mediaType, "video/"),
		strings.HasPrefix(mediaType, "audio/"):
		return true
	case mediaType == "application/octet-stream":
		return true
	default:
		return false
	}
}
