package browserport

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync"
	"time"
	"unicode/utf8"
)

// BlobStore is the content-addressed storage the evidence layer writes to. The
// mock uses an in-memory, dev-only implementation; a real adapter binds an
// adapter-local store whose refs are valid only while the lease is live. Put is
// idempotent per digest.
type BlobStore interface {
	Put(data []byte) (ref string, sha256Hex string, err error)
	Get(ref string) ([]byte, error)
}

// MemoryBlobs is a dev-only in-memory content-addressed store. It is not
// lease-scoped or durable: the real adapter owns evidence lifetime. Immutable:
// a ref always returns the bytes it was created from, and an updated page
// produces a new capture with a new ref.
type MemoryBlobs struct {
	mu      sync.RWMutex
	objects map[string][]byte
}

// NewMemoryBlobs returns an empty in-memory store.
func NewMemoryBlobs() *MemoryBlobs {
	return &MemoryBlobs{objects: make(map[string][]byte)}
}

// Put stores data and returns its content-addressed reference.
func (m *MemoryBlobs) Put(data []byte) (string, string, error) {
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	ref := RefPrefix + digest
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.objects[ref]; ok {
		if len(existing) != len(data) {
			return "", "", fmt.Errorf("browserport: digest collision for %s", ref)
		}
		return ref, digest, nil
	}
	m.objects[ref] = append([]byte(nil), data...)
	return ref, digest, nil
}

// Get returns the bytes behind a reference.
func (m *MemoryBlobs) Get(ref string) ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	data, ok := m.objects[ref]
	if !ok {
		return nil, fmt.Errorf("browserport: no evidence object %q", ref)
	}
	return append([]byte(nil), data...), nil
}

// Len reports the number of stored objects (test helper).
func (m *MemoryBlobs) Len() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.objects)
}

// BoundedCapture is one redacted observation, hashed and bounded for the
// caller. The full value is always stored as a content-addressed object.
type BoundedCapture struct {
	Inline    string
	Truncated bool
	Sha256    string
	Ref       string
}

// capture bounds value to limit bytes, stores the full value, and returns the
// inline part plus its digest. The digest is over the full redacted value, so a
// reference is stable across callers that request different inline limits.
func capture(store BlobStore, value string, limit int) (BoundedCapture, error) {
	if store == nil {
		return BoundedCapture{}, fmt.Errorf("browserport: evidence capture requires a blob store")
	}
	ref, digest, err := store.Put([]byte(value))
	if err != nil {
		return BoundedCapture{}, err
	}
	inline := value
	truncated := false
	if limit > 0 && len(inline) > limit {
		inline = truncateUTF8(inline, limit)
		truncated = true
	}
	return BoundedCapture{Inline: inline, Truncated: truncated, Sha256: digest, Ref: ref}, nil
}

// truncateUTF8 cuts value to at most limit bytes without splitting a rune, so
// an inline evidence string is always valid UTF-8 (and therefore valid JSON).
func truncateUTF8(value string, limit int) string {
	if limit <= 0 || len(value) <= limit {
		return value
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return value[:cut]
}

// observation assembles the observation fields shared by every capture.
type observation struct {
	url        string
	title      string
	capturedAt time.Time
}

// EvidenceBuilder builds bounded, redacted evidence for one observation.
// Every failure is a redaction/storage failure, which fails the command rather
// than returning an unredacted or unbounded value.
type EvidenceBuilder struct {
	Redactor Redactor
	Store    BlobStore
}

// BuildEvidence redacts URL, title, HTML and text, then bounds and hashes them.
// The known values (fill values) are stripped from both inline and stored
// copies.
func (b EvidenceBuilder) BuildEvidence(obs observation, html, text string, secrets []string) (Evidence, error) {
	redactedURL, err := RedactURL(obs.url)
	if err != nil {
		return Evidence{}, err
	}
	// A URL can echo a fill value under a benign query key (`?q=...`), not only
	// under a credential-shaped one. RedactURL handles the latter; known caller
	// values must be removed from the URL too, or evidence.URL leaks them.
	redactedURL, err = redactKnownValues(redactedURL, secrets)
	if err != nil {
		return Evidence{}, err
	}
	redactedTitle, err := RedactWithValues(b.Redactor, obs.title, secrets)
	if err != nil {
		return Evidence{}, err
	}
	redactedHTML, err := RedactWithValues(b.Redactor, html, secrets)
	if err != nil {
		return Evidence{}, err
	}
	if text == "" {
		text = deriveText(html)
	}
	redactedText, err := RedactWithValues(b.Redactor, text, secrets)
	if err != nil {
		return Evidence{}, err
	}
	htmlCapture, err := capture(b.Store, redactedHTML, MaxEvidenceHTMLBytes)
	if err != nil {
		return Evidence{}, err
	}
	textCapture, err := capture(b.Store, redactedText, MaxEvidenceTextBytes)
	if err != nil {
		return Evidence{}, err
	}
	return Evidence{
		URL:           redactedURL,
		Title:         redactedTitle,
		CapturedAt:    obs.capturedAt,
		HTML:          htmlCapture.Inline,
		HTMLTruncated: htmlCapture.Truncated,
		HTMLSha256:    htmlCapture.Sha256,
		HTMLRef:       htmlCapture.Ref,
		Text:          textCapture.Inline,
		TextTruncated: textCapture.Truncated,
		TextSha256:    textCapture.Sha256,
		TextRef:       textCapture.Ref,
	}, nil
}

// AddSnapshot appends the bounded snapshot summary to evidence.
func (b EvidenceBuilder) AddSnapshot(evidence Evidence, snapshot string, secrets []string) (Evidence, error) {
	redacted, err := RedactWithValues(b.Redactor, snapshot, secrets)
	if err != nil {
		return Evidence{}, err
	}
	result, err := capture(b.Store, redacted, MaxEvidenceSnapshotBytes)
	if err != nil {
		return Evidence{}, err
	}
	evidence.Snapshot = result.Inline
	evidence.SnapshotTruncated = result.Truncated
	evidence.SnapshotSha256 = result.Sha256
	evidence.SnapshotRef = result.Ref
	return evidence, nil
}

// AddScreenshot hashes and stores screenshot bytes, never inlining them.
func (b EvidenceBuilder) AddScreenshot(evidence Evidence, data []byte, width, height int) (Evidence, error) {
	if b.Store == nil {
		return Evidence{}, fmt.Errorf("browserport: evidence capture requires a blob store")
	}
	ref, digest, err := b.Store.Put(data)
	if err != nil {
		return Evidence{}, err
	}
	evidence.ScreenshotRef = ref
	evidence.ScreenshotSha256 = digest
	evidence.ScreenshotWidth = width
	evidence.ScreenshotHeight = height
	return evidence, nil
}

// AddDownload hashes and stores download bytes, never inlining them.
func (b EvidenceBuilder) AddDownload(evidence Evidence, data []byte, filename string) (Evidence, error) {
	if b.Store == nil {
		return Evidence{}, fmt.Errorf("browserport: evidence capture requires a blob store")
	}
	ref, digest, err := b.Store.Put(data)
	if err != nil {
		return Evidence{}, err
	}
	evidence.DownloadRef = ref
	evidence.DownloadSha256 = digest
	evidence.DownloadFilename = filename
	evidence.DownloadBytes = int64(len(data))
	return evidence, nil
}
