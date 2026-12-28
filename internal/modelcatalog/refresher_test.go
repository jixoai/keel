package modelcatalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/modelcfg"
)

// releaseFixture is a local models-json release server. The routes mirror the
// public repository shape the refresher consumes:
//
//	/releases/latest                       302 -> /releases/tag/<tag>
//	/releases/tag/<tag>                    HTML with commit link
//	/releases/download/<tag>/SHA256SUMS.txt
//	/releases/download/<tag>/models.csv
//	/releases/download/<tag>/models.csv.columns.json
type releaseFixture struct {
	t        *testing.T
	server   *httptest.Server
	mu       sync.Mutex
	tag      string
	commit   string
	csv      []byte
	columns  []byte
	sums     string
	requests atomic.Int32
}

func newReleaseFixture(t *testing.T, tag string) *releaseFixture {
	t.Helper()
	raw := modelcfg.EmbeddedCSVRawCSV()
	// One unique field change so the refreshed catalog is observably different
	// from the embedded one while keeping the 700-row / 42-provider counts.
	const (
		from = `openai,gpt-5.2,GPT-5.2,gpt,96,llm,`
		to   = `openai,gpt-5.2,GPT-5.2 Refreshed,gpt,96,llm,`
	)
	if strings.Count(string(raw), from) != 1 {
		t.Fatalf("fixture anchor found %d times", strings.Count(string(raw), from))
	}
	raw = bytes.Replace(raw, []byte(from), []byte(to), 1)
	f := &releaseFixture{
		t:       t,
		tag:     tag,
		commit:  strings.Repeat("a", 40),
		csv:     raw,
		columns: modelcfg.EmbeddedCSVColumnsContractJSON(),
	}
	f.rebuildSums()
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}

func (f *releaseFixture) rebuildSums() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sums = sha256Hex(f.csv) + "  models.csv\n" + sha256Hex(f.columns) + "  models.csv.columns.json\n"
}

func (f *releaseFixture) setCSV(csv []byte) {
	f.mu.Lock()
	f.csv = csv
	f.mu.Unlock()
	f.rebuildSums()
}

// tamperCSV swaps the served CSV bytes without updating SHA256SUMS.txt (the
// digest-mismatch failure path).
func (f *releaseFixture) tamperCSV(csv []byte) {
	f.mu.Lock()
	f.csv = csv
	f.mu.Unlock()
}

func (f *releaseFixture) setColumns(columns []byte) {
	f.mu.Lock()
	f.columns = columns
	f.mu.Unlock()
	f.rebuildSums()
}

func (f *releaseFixture) setSums(sums string) {
	f.mu.Lock()
	f.sums = sums
	f.mu.Unlock()
}

func (f *releaseFixture) snapshot() (tag, commit string, csv, columns []byte, sums string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tag, f.commit, append([]byte(nil), f.csv...), append([]byte(nil), f.columns...), f.sums
}

func (f *releaseFixture) serve(w http.ResponseWriter, r *http.Request) {
	f.requests.Add(1)
	tag, commit, csv, columns, sums := f.snapshot()
	switch {
	case r.URL.Path == "/releases/latest":
		http.Redirect(w, r, "/releases/tag/"+tag, http.StatusFound)
	case r.URL.Path == "/releases/tag/"+tag:
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `<html><a href="/jixoai/models-json/commit/`+commit+`">commit</a></html>`)
	case r.URL.Path == "/releases/download/"+tag+"/SHA256SUMS.txt":
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, sums)
	case r.URL.Path == "/releases/download/"+tag+"/models.csv":
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(csv)
	case r.URL.Path == "/releases/download/"+tag+"/models.csv.columns.json":
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(columns)
	default:
		http.NotFound(w, r)
	}
}

func newTestRefresher(t *testing.T, f *releaseFixture, cacheDir string, interval time.Duration) *Refresher {
	t.Helper()
	refresher, err := New(Options{
		CacheDir: cacheDir,
		BaseURL:  f.server.URL,
		Client:   f.server.Client(),
		Interval: interval,
		Jitter:   func(time.Duration) time.Duration { return 0 },
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() {
		refresher.Stop()
		modelcfg.InstallCSVCatalog(nil)
	})
	return refresher
}

func modelName(t *testing.T, providerID, modelID string) string {
	t.Helper()
	model, ok := modelcfg.ActiveCSVCatalog().FindModel(providerID, modelID)
	if !ok {
		t.Fatalf("active catalog lacks %s/%s", providerID, modelID)
	}
	return model.DisplayName
}

func TestRefreshSwapsCatalogPersistsAndSurvivesRestart(t *testing.T) {
	f := newReleaseFixture(t, "v2026.12.28.1")
	cache := t.TempDir()
	refresher := newTestRefresher(t, f, cache, time.Hour)
	if got := modelName(t, "openai", "gpt-5.2"); got != "GPT-5.2" {
		t.Fatalf("before refresh displayName = %q", got)
	}
	if _, err := refresher.LoadPersisted(); err != nil {
		t.Fatalf("LoadPersisted on empty cache: %v", err)
	}
	if err := refresher.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if got := modelName(t, "openai", "gpt-5.2"); got != "GPT-5.2 Refreshed" {
		t.Fatalf("after refresh displayName = %q", got)
	}
	catalog := modelcfg.ActiveCSVCatalog()
	if catalog.CSVSHA256() != sha256Hex(f.csv) {
		t.Fatalf("active sha = %s, want %s", catalog.CSVSHA256(), sha256Hex(f.csv))
	}
	status := refresher.Status()
	if status.Source != "refreshed" || status.Release != "v2026.12.28.1" || status.Commit != strings.Repeat("a", 40) ||
		status.SHA256 != catalog.CSVSHA256() || status.Rows != 700 || status.Providers != 42 || status.Columns != 41 {
		t.Fatalf("refreshed status = %+v", status)
	}
	if status.LastAttemptAt == "" || status.LastSuccessAt == "" || status.LastError != "" || status.RefreshInterval != "1h0m0s" {
		t.Fatalf("refresh timestamps = %+v", status)
	}
	// The manifest attached by the release loader carries the release tag and
	// commit (provenance shown by lookup results).
	manifest, ok := catalog.Manifest()
	if !ok || manifest.Source.Release != "v2026.12.28.1" || manifest.Source.Commit != strings.Repeat("a", 40) ||
		manifest.Catalog.Rows != 700 || manifest.Catalog.Columns != 41 {
		t.Fatalf("refreshed manifest = %+v ok=%v", manifest, ok)
	}

	// The persisted copy is the exact downloaded bytes and meta.json is the
	// commit record; no temporary files remain.
	for name, want := range map[string][]byte{
		persistedCSVName:     f.csv,
		persistedColumnsName: f.columns,
	} {
		got, err := os.ReadFile(filepath.Join(cache, name))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("persisted %s mismatch: err=%v len=%d", name, err, len(got))
		}
	}
	var meta persistedMeta
	metaRaw, err := os.ReadFile(filepath.Join(cache, persistedMetaName))
	if err != nil || json.Unmarshal(metaRaw, &meta) != nil {
		t.Fatalf("persisted meta.json: %v %s", err, metaRaw)
	}
	if meta.Release != "v2026.12.28.1" || meta.Commit != strings.Repeat("a", 40) ||
		meta.SHA256 != sha256Hex(f.csv) || meta.Rows != 700 || meta.Providers != 42 || meta.Columns != 41 {
		t.Fatalf("persisted meta = %+v", meta)
	}
	entries, err := os.ReadDir(cache)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".model-catalog-") || strings.HasSuffix(entry.Name(), ".tmp") {
			t.Fatalf("temporary file left behind: %s", entry.Name())
		}
	}

	// Restart: a fresh process starts from the embedded catalog, loads the
	// persisted copy synchronously (disk only, no requests), and resolves the
	// refreshed model.
	modelcfg.InstallCSVCatalog(nil)
	if got := modelName(t, "openai", "gpt-5.2"); got != "GPT-5.2" {
		t.Fatalf("reset to embedded displayName = %q", got)
	}
	before := f.requests.Load()
	restarted := newTestRefresher(t, f, cache, time.Hour)
	loaded, err := restarted.LoadPersisted()
	if err != nil || !loaded {
		t.Fatalf("LoadPersisted after restart = %v, %v", loaded, err)
	}
	if got := modelName(t, "openai", "gpt-5.2"); got != "GPT-5.2 Refreshed" {
		t.Fatalf("restart displayName = %q", got)
	}
	if loadedStatus := restarted.Status(); loadedStatus.Source != "persisted" || loadedStatus.Release != "v2026.12.28.1" ||
		loadedStatus.SHA256 != sha256Hex(f.csv) || loadedStatus.LastSuccessAt == "" {
		t.Fatalf("persisted status = %+v", loadedStatus)
	}
	if f.requests.Load() != before {
		t.Fatal("LoadPersisted performed network I/O")
	}
}

func TestRefreshRejectsDigestMismatchAndKeepsPreviousCatalog(t *testing.T) {
	f := newReleaseFixture(t, "v2026.12.28.1")
	cache := t.TempDir()
	refresher := newTestRefresher(t, f, cache, time.Hour)
	if err := refresher.Refresh(context.Background()); err != nil {
		t.Fatalf("seed Refresh: %v", err)
	}
	seedSHA := modelcfg.ActiveCSVCatalog().CSVSHA256()
	_, _, seedCSV, seedColumns, _ := f.snapshot()

	// A tampered CSV whose digest no longer matches SHA256SUMS.txt.
	tampered := bytes.Replace(seedCSV, []byte("GPT-5.2 Refreshed"), []byte("GPT-5.2 Tampered"), 1)
	f.tamperCSV(tampered)
	if err := refresher.Refresh(context.Background()); err == nil || !strings.Contains(err.Error(), "does not match SHA256SUMS.txt") {
		t.Fatalf("digest mismatch err = %v", err)
	}
	if got := modelcfg.ActiveCSVCatalog().CSVSHA256(); got != seedSHA {
		t.Fatalf("failed refresh swapped the catalog: %s -> %s", seedSHA, got)
	}
	if got := modelName(t, "openai", "gpt-5.2"); got != "GPT-5.2 Refreshed" {
		t.Fatalf("previous catalog displayName = %q", got)
	}
	status := refresher.Status()
	if status.Source != "refreshed" || status.SHA256 != seedSHA || status.LastError == "" || status.LastAttemptAt == "" {
		t.Fatalf("status after digest failure = %+v", status)
	}
	// Persisted copy still holds the last good seed bytes.
	persisted, err := os.ReadFile(filepath.Join(cache, persistedCSVName))
	if err != nil || !bytes.Equal(persisted, seedCSV) {
		t.Fatalf("persisted copy was overwritten on failure: err=%v sha=%s", err, sha256Hex(persisted))
	}

	// A CSV with a valid checksum but a broken contract is rejected before any
	// swap. Restore the good CSV, then serve a contract whose sidecarVersion is
	// not 1 (checksums agree, validation must still fail closed).
	f.setCSV(seedCSV)
	badColumns := bytes.Replace(seedColumns, []byte(`"sidecarVersion": "1"`), []byte(`"sidecarVersion": "9"`), 1)
	if bytes.Equal(badColumns, seedColumns) {
		t.Fatal("fixture contract has no sidecarVersion")
	}
	f.setColumns(badColumns)
	if err := refresher.Refresh(context.Background()); err == nil || !strings.Contains(err.Error(), "sidecarVersion") {
		t.Fatalf("bad contract err = %v", err)
	}
	if got := modelcfg.ActiveCSVCatalog().CSVSHA256(); got != seedSHA {
		t.Fatalf("invalid contract swapped the catalog: %s", got)
	}
	if persisted, err := os.ReadFile(filepath.Join(cache, persistedCSVName)); err != nil || !bytes.Equal(persisted, seedCSV) {
		t.Fatalf("invalid contract overwrote the persisted copy: err=%v", err)
	}
}

func TestRefreshHandlesNetworkAndMissingAssetFailures(t *testing.T) {
	f := newReleaseFixture(t, "v2026.12.28.1")
	cache := t.TempDir()
	refresher := newTestRefresher(t, f, cache, time.Hour)
	if err := refresher.Refresh(context.Background()); err != nil {
		t.Fatalf("seed Refresh: %v", err)
	}
	seedSHA := modelcfg.ActiveCSVCatalog().CSVSHA256()

	// points to a dead port after the seeded refresh.
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := dead.URL
	dead.Close()
	boom, err := New(Options{
		CacheDir: cache,
		BaseURL:  deadURL,
		Client:   &http.Client{Timeout: 2 * time.Second},
		Interval: time.Hour,
		Jitter:   func(time.Duration) time.Duration { return 0 },
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatalf("New dead base: %v", err)
	}
	t.Cleanup(func() { boom.Stop(); modelcfg.InstallCSVCatalog(nil) })
	if err := boom.Refresh(context.Background()); err == nil {
		t.Fatal("network failure must return an error")
	}
	if got := modelcfg.ActiveCSVCatalog().CSVSHA256(); got != seedSHA {
		t.Fatalf("network failure swapped the catalog: %s -> %s", seedSHA, got)
	}
	if boom.Status().LastError == "" || boom.Status().Source != "embedded" {
		t.Fatalf("network failure status = %+v", boom.Status())
	}

	// A 200 release with a missing SHA256SUMS entry for the columns contract.
	f.setSums(sha256Hex(f.csv) + "  models.csv\n")
	if err := refresher.Refresh(context.Background()); err == nil || !strings.Contains(err.Error(), "models.csv.columns.json") {
		t.Fatalf("missing checksum err = %v", err)
	}
	if got := modelcfg.ActiveCSVCatalog().CSVSHA256(); got != seedSHA {
		t.Fatalf("missing checksum swapped the catalog: %s", got)
	}
}

func TestRefresherStartDoesNotFetchAtStartupAndRunsOnInterval(t *testing.T) {
	f := newReleaseFixture(t, "v2026.12.28.2")
	cache := t.TempDir()
	refresher := newTestRefresher(t, f, cache, 20*time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	refresher.Start(ctx)
	if got := f.requests.Load(); got != 0 {
		t.Fatalf("Start performed %d network requests before the first interval", got)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		if refresher.Status().Source == "refreshed" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("background loop did not refresh: %+v", refresher.Status())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if modelName(t, "openai", "gpt-5.2") != "GPT-5.2 Refreshed" {
		t.Fatal("background refresh did not swap the active catalog")
	}
	refresher.Stop()
	stopped := f.requests.Load()
	time.Sleep(60 * time.Millisecond)
	if f.requests.Load() != stopped {
		t.Fatal("Stop left the refresh loop running")
	}
	// Stop is idempotent.
	refresher.Stop()
}

func TestRefresherConcurrentReadersAndSwaps(t *testing.T) {
	f := newReleaseFixture(t, "v2026.12.28.1")
	refresher := newTestRefresher(t, f, t.TempDir(), time.Hour)
	if err := refresher.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	refreshedSHA := modelcfg.ActiveCSVCatalog().CSVSHA256()
	seed := modelcfg.EmbeddedCSVCatalog()
	embeddedSHA := seed.CSVSHA256()

	var wg sync.WaitGroup
	stop := make(chan struct{})
	errCh := make(chan error, 16)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				catalog := modelcfg.ActiveCSVCatalog()
				sha := catalog.CSVSHA256()
				if sha != refreshedSHA && sha != embeddedSHA {
					select {
					case errCh <- errors.New("observed unknown catalog sha " + sha):
					default:
					}
					return
				}
				rows, providers := catalog.Counts()
				if rows != 700 || providers != 42 {
					select {
					case errCh <- errors.New("observed incomplete catalog"):
					default:
					}
					return
				}
				if _, ok := catalog.FindModel("openai", "gpt-5.2"); !ok {
					select {
					case errCh <- errors.New("complete catalog lacks openai/gpt-5.2"):
					default:
					}
					return
				}
				_ = catalog.MatchModelByID("gpt-5.2", modelcfg.MatchOptions{})
			}
		}()
	}
	// Hammer atomic installs while readers run; the refresher's Refresh path
	// itself stays serialized by refreshMu (tested through repeated calls).
	for i := 0; i < 40; i++ {
		modelcfg.InstallCSVCatalog(seed)
		if err := refresher.Refresh(context.Background()); err != nil {
			t.Fatalf("Refresh %d: %v", i, err)
		}
	}
	close(stop)
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	if modelcfg.ActiveCSVCatalog().CSVSHA256() != refreshedSHA {
		t.Fatal("catalog did not end on the refreshed copy")
	}
}

func TestRefreshFailureKeepsLastSuccessAndSerializesConcurrentCalls(t *testing.T) {
	f := newReleaseFixture(t, "v2026.12.28.1")
	refresher := newTestRefresher(t, f, t.TempDir(), time.Hour)
	if err := refresher.Refresh(context.Background()); err != nil {
		t.Fatalf("seed Refresh: %v", err)
	}
	seed := refresher.Status()
	if seed.LastSuccessAt == "" || seed.LastError != "" || seed.Source != "refreshed" {
		t.Fatalf("seed status = %+v", seed)
	}
	_, _, seedCSV, _, _ := f.snapshot()
	before := seeds(seedCSV)
	// A failure after a success must keep Source/Release/LastSuccessAt and
	// record the new error + attempt time.
	tampered := bytes.Replace(seedCSV, []byte("GPT-5.2 Refreshed"), []byte("GPT-5.2 Broken"), 1)
	f.tamperCSV(tampered)
	if err := refresher.Refresh(context.Background()); err == nil {
		t.Fatal("tampered refresh must fail")
	}
	failed := refresher.Status()
	if failed.Source != "refreshed" || failed.Release != seed.Release || failed.SHA256 != seed.SHA256 ||
		failed.LastSuccessAt != seed.LastSuccessAt || failed.LastError == "" || failed.LastAttemptAt == "" {
		t.Fatalf("status after failed refresh = %+v (seed %+v)", failed, seed)
	}
	if before != "GPT-5.2 Refreshed" {
		t.Fatalf("seed fixture unexpected display %q", before)
	}

	// Concurrent Refresh calls are serialized by refreshMu: two goroutines
	// racing one valid refresh both succeed and finish with one consistent
	// catalog/status (run under -race).
	f.setCSV(seedCSV)
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := refresher.Refresh(context.Background()); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Refresh: %v", err)
	}
	final := refresher.Status()
	if final.Source != "refreshed" || final.SHA256 != modelcfg.ActiveCSVCatalog().CSVSHA256() ||
		modelName(t, "openai", "gpt-5.2") != "GPT-5.2 Refreshed" || final.LastError != "" {
		t.Fatalf("final status = %+v", final)
	}
}

func seeds(csv []byte) string {
	for _, line := range bytes.Split(csv, []byte("\n")) {
		if bytes.HasPrefix(line, []byte("openai,gpt-5.2,")) {
			fields := bytes.Split(line, []byte(","))
			if len(fields) > 2 {
				return string(fields[2])
			}
		}
	}
	return ""
}

func TestLoadPersistedRejectsCorruptionAndIncompleteCopies(t *testing.T) {
	f := newReleaseFixture(t, "v2026.12.28.1")
	cache := t.TempDir()
	seedRefresher := newTestRefresher(t, f, cache, time.Hour)
	if err := seedRefresher.Refresh(context.Background()); err != nil {
		t.Fatalf("seed Refresh: %v", err)
	}
	modelcfg.InstallCSVCatalog(nil)

	readPersistedMeta := func() map[string]any {
		t.Helper()
		metaRaw, err := os.ReadFile(filepath.Join(cache, persistedMetaName))
		if err != nil {
			t.Fatal(err)
		}
		var meta map[string]any
		if err := json.Unmarshal(metaRaw, &meta); err != nil {
			t.Fatal(err)
		}
		return meta
	}
	writePersistedMeta := func(meta map[string]any) {
		t.Helper()
		out, err := json.MarshalIndent(meta, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cache, persistedMetaName), append(out, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_, _, validCSV, validColumns, _ := f.snapshot()

	// Valid CSV and columns, but meta.json carries a different CSV digest: the
	// persisted copy must be refused even though the files parse.
	meta := readPersistedMeta()
	meta["sha256"] = strings.Repeat("f", 64)
	writePersistedMeta(meta)
	refresher := newTestRefresher(t, f, cache, time.Hour)
	if loaded, err := refresher.LoadPersisted(); err == nil || loaded || !strings.Contains(err.Error(), "models.csv") {
		t.Fatalf("persisted CSV digest mismatch LoadPersisted = %v, %v", loaded, err)
	}
	if modelcfg.ActiveCSVCatalog().CSVSHA256() != modelcfg.EmbeddedCSVCatalog().CSVSHA256() {
		t.Fatal("digest-mismatched persisted copy replaced the embedded catalog")
	}

	// Valid CSV and columns with a changed columns digest: same guard.
	if err := os.WriteFile(filepath.Join(cache, persistedCSVName), validCSV, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, persistedColumnsName), validColumns, 0o600); err != nil {
		t.Fatal(err)
	}
	meta = readPersistedMeta()
	meta["sha256"] = sha256Hex(validCSV)
	meta["columnsSha256"] = strings.Repeat("e", 64)
	writePersistedMeta(meta)
	refresher = newTestRefresher(t, f, cache, time.Hour)
	if loaded, err := refresher.LoadPersisted(); err == nil || loaded || !strings.Contains(err.Error(), "columns") {
		t.Fatalf("persisted columns digest mismatch LoadPersisted = %v, %v", loaded, err)
	}

	// Corrupt the persisted CSV bytes: LoadPersisted must refuse and leave the
	// embedded catalog active.
	if err := os.WriteFile(filepath.Join(cache, persistedCSVName), []byte("provider,id\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	refresher = newTestRefresher(t, f, cache, time.Hour)
	loaded, err := refresher.LoadPersisted()
	if err == nil || loaded {
		t.Fatalf("corrupt copy LoadPersisted = %v, %v", loaded, err)
	}
	if modelcfg.ActiveCSVCatalog().CSVSHA256() != modelcfg.EmbeddedCSVCatalog().CSVSHA256() {
		t.Fatal("corrupt persisted copy replaced the embedded catalog")
	}

	// Remove meta.json while data files remain: an incomplete copy is reported,
	// not treated as an empty cache.
	if err := os.Remove(filepath.Join(cache, persistedMetaName)); err != nil {
		t.Fatal(err)
	}
	if loaded, err := refresher.LoadPersisted(); err == nil || loaded || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("incomplete copy LoadPersisted = %v, %v", loaded, err)
	}

	// An empty directory means no persisted copy, not an error.
	empty := newTestRefresher(t, f, t.TempDir(), time.Hour)
	if loaded, err := empty.LoadPersisted(); err != nil || loaded {
		t.Fatalf("empty cache LoadPersisted = %v, %v", loaded, err)
	}
	// A missing cache directory is also absence.
	missing := newTestRefresher(t, f, filepath.Join(t.TempDir(), "missing"), time.Hour)
	if loaded, err := missing.LoadPersisted(); err != nil || loaded {
		t.Fatalf("missing cache LoadPersisted = %v, %v", loaded, err)
	}
}

// TestNewReportsEmbeddedProvenance pins the P2-6 status fix: the initial
// embedded status carries the pinned manifest release and commit (not empty),
// so GET /v1/models/catalog/status reports full provenance before any refresh.
func TestNewReportsEmbeddedProvenance(t *testing.T) {
	refresher, err := New(Options{BaseURL: "https://github.com/jixoai/models-json"})
	if err != nil {
		t.Fatal(err)
	}
	status := refresher.Status()
	if status.Source != "embedded" || status.Release != "v2026.12.27.2" ||
		status.Commit != "df47dbd9e3fc16cab2e09978bb608f3fa9aac996" ||
		status.SHA256 != modelcfg.EmbeddedCSVCatalog().CSVSHA256() || status.EmbeddedSHA256 != status.SHA256 ||
		status.Rows != 700 || status.Columns != 41 || status.Providers != 42 {
		t.Fatalf("initial embedded status = %+v", status)
	}
}

func TestNewRefusesUnsafeBaseURLs(t *testing.T) {
	cases := []string{
		"http://models-json.example.com",
		"ftp://github.com/jixoai/models-json",
		"https://user:pass@github.com/jixoai/models-json",
		"https://github.com/jixoai/models-json?x=1",
		"://bad",
	}
	for _, raw := range cases {
		if _, err := New(Options{BaseURL: raw}); err == nil {
			t.Errorf("New accepted unsafe base URL %q", raw)
		}
	}
	if _, err := New(Options{BaseURL: "http://127.0.0.1:1"}); err != nil {
		t.Errorf("loopback http base URL rejected: %v", err)
	}
	if _, err := New(Options{Interval: -time.Second}); err == nil {
		t.Error("negative interval accepted")
	}
}

func TestParseSHA256SUMS(t *testing.T) {
	a := strings.Repeat("a", 64)
	b := strings.Repeat("b", 64)
	sums, err := parseSHA256SUMS([]byte(a + "  models.csv\n" + b + " *models.csv.columns.json\n\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if sums["models.csv"] != a || sums["models.csv.columns.json"] != b {
		t.Fatalf("sums = %v", sums)
	}
	for _, bad := range []string{
		a + " models.csv\n", // no models.csv.columns.json entry
		a + "  models.csv\n" + b + "  models.csv.columns.json\n" + a + "  models.csv\n", // duplicate
		"nothex  models.csv\n" + b + "  models.csv.columns.json\n",
		a + "  ../models.csv\n" + b + "  models.csv.columns.json\n",
		a + "  models.csv extra\n" + b + "  models.csv.columns.json\n",
	} {
		if _, err := parseSHA256SUMS([]byte(bad)); err == nil {
			t.Errorf("bad SHA256SUMS accepted: %q", bad)
		}
	}
}

func TestRefresherJitterBoundsAndDefaults(t *testing.T) {
	refresher, err := New(Options{BaseURL: "https://github.com/jixoai/models-json"})
	if err != nil {
		t.Fatal(err)
	}
	if got := refresher.Status().RefreshInterval; got != "8h0m0s" {
		t.Fatalf("default interval = %q", got)
	}
	for i := 0; i < 20; i++ {
		delay := refresher.nextDelay()
		if delay < DefaultInterval || delay > DefaultInterval+DefaultInterval/10 {
			t.Fatalf("default jittered delay %v out of [8h, 8h+10%%]", delay)
		}
	}
}
