package pluginhost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// FileIdempotencyStore is a durable, process-local IdempotencyStore backed by a
// single JSON file. It is a reference implementation a simple process plugin
// can use when its own storage namespace is a file; a database-backed plugin
// should implement IdempotencyStore with the same atomic-save semantics.
//
// TTL is optional: a positive value expires records for lookup and permits a
// fresh Save for the same key. Zero keeps records forever. The file is written
// with mode 0600 and replaced atomically.
type FileIdempotencyStore struct {
	path string
	ttl  time.Duration

	// now is a same-package test seam; nil uses time.Now. Tests drive expiry
	// by advancing the clock instead of racing real sleeps against the TTL.
	now func() time.Time

	mu    sync.Mutex
	items map[string]fileStoreItem
}

type fileStoreItem struct {
	Result  StoredResult `json:"result"`
	SavedAt time.Time    `json:"saved_at"`
}

type fileStoreData struct {
	Version int                      `json:"version"`
	Items   map[string]fileStoreItem `json:"items"`
}

const fileStoreVersion = 1

// NewFileIdempotencyStore loads (or creates) the store at path. ttl <= 0 means
// records never expire.
func NewFileIdempotencyStore(path string, ttl time.Duration) (*FileIdempotencyStore, error) {
	if path == "" {
		return nil, errors.New("pluginhost: idempotency store path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("pluginhost: create idempotency directory: %w", err)
	}
	store := &FileIdempotencyStore{path: path, ttl: ttl, items: make(map[string]fileStoreItem)}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, fmt.Errorf("pluginhost: read idempotency store: %w", err)
	}
	var decoded fileStoreData
	if err := json.Unmarshal(data, &decoded); err != nil {
		return nil, fmt.Errorf("pluginhost: decode idempotency store: %w", err)
	}
	if decoded.Version != 0 && decoded.Version != fileStoreVersion {
		return nil, fmt.Errorf("pluginhost: idempotency store version %d is unsupported", decoded.Version)
	}
	if decoded.Items != nil {
		store.items = decoded.Items
	}
	return store, nil
}

func (s *FileIdempotencyStore) nowTime() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// Durable implements IdempotencyStore.
func (s *FileIdempotencyStore) Durable() bool { return true }

// Lookup implements IdempotencyStore.
func (s *FileIdempotencyStore) Lookup(_ context.Context, key string) (StoredResult, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.items[key]
	if !ok {
		return StoredResult{}, false, nil
	}
	if s.expired(item) {
		return StoredResult{}, false, nil
	}
	return item.Result.clone(), true, nil
}

// Save implements IdempotencyStore. The first unexpired value for a key wins.
func (s *FileIdempotencyStore) Save(_ context.Context, key string, result StoredResult) error {
	if key == "" {
		return errors.New("pluginhost: idempotency key is required")
	}
	if result.Method == "" || result.Fingerprint == "" {
		return errors.New("pluginhost: stored result needs a method and params fingerprint")
	}
	if problem := validateStoredResult(result); problem != "" {
		return errors.New("pluginhost: " + problem)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.items[key]; ok && !s.expired(existing) {
		return nil
	}
	next := make(map[string]fileStoreItem, len(s.items)+1)
	for existingKey, item := range s.items {
		if existingKey != key && !s.expired(item) {
			next[existingKey] = item
		}
	}
	next[key] = fileStoreItem{Result: result.clone(), SavedAt: s.nowTime().UTC()}
	encoded, err := json.Marshal(fileStoreData{Version: fileStoreVersion, Items: next})
	if err != nil {
		return fmt.Errorf("pluginhost: encode idempotency store: %w", err)
	}
	if err := writeFileAtomic(s.path, encoded, 0o600); err != nil {
		return fmt.Errorf("pluginhost: write idempotency store: %w", err)
	}
	s.items = next
	return nil
}

// Len reports the number of stored records, including expired ones not yet
// pruned.
func (s *FileIdempotencyStore) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.items)
}

func (s *FileIdempotencyStore) expired(item fileStoreItem) bool {
	return s.ttl > 0 && s.nowTime().Sub(item.SavedAt) > s.ttl
}
