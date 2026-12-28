package main

// The models.csv catalog serve integration (issue #669): a real lite serve
// reads the persisted refresh copy from KEEL_HOME/model-catalog at startup
// (disk only, no network), publishes the catalog lookup/status endpoints, and
// keeps serving with the embedded catalog when the persisted copy is corrupt.
//
// The starting point is the embedded CSV; the refresh flow itself (network,
// validation, persistence, atomic swap) is pinned with local httptest releases
// in internal/modelcatalog/refresher_test.go so no test reaches the network.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/modelcfg"
)

// writePersistedCatalog writes a valid last-good copy under
// $KEEL_HOME/model-catalog with one observably changed display name, exactly
// as the refresher's persistence layer would after a successful fetch.
func writePersistedCatalog(t *testing.T, home string) string {
	t.Helper()
	raw := modelcfg.EmbeddedCSVRawCSV()
	const (
		from = "openai,gpt-5.2,GPT-5.2,gpt,"
		to   = "openai,gpt-5.2,GPT-5.2 Persisted,gpt,"
	)
	if bytes.Count(raw, []byte(from)) != 1 {
		t.Fatalf("fixture anchor found %d times", bytes.Count(raw, []byte(from)))
	}
	refreshed := bytes.Replace(raw, []byte(from), []byte(to), 1)
	columns := modelcfg.EmbeddedCSVColumnsContractJSON()
	catalog, err := modelcfg.LoadRefreshedCSVCatalog(refreshed, columns, modelcfg.EmbeddedIconManifestJSON(), "v2026.12.28.9", strings.Repeat("c", 40))
	if err != nil {
		t.Fatalf("LoadRefreshedCSVCatalog: %v", err)
	}
	rows, providers := catalog.Counts()
	dir := filepath.Join(home, "model-catalog")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	sha := catalog.CSVSHA256()
	meta := map[string]any{
		"schemaVersion": 1,
		"source":        "refreshed",
		"release":       "v2026.12.28.9",
		"commit":        strings.Repeat("c", 40),
		"sha256":        sha,
		"bytes":         len(refreshed),
		"columnsSha256": sha256HexForTest(columns),
		"columnsBytes":  len(columns),
		"rows":          rows,
		"columns":       41,
		"providers":     providers,
		"fetchedAt":     "2026-12-28T09:00:00Z",
	}
	metaRaw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "models.csv"), refreshed, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "models.csv.columns.json"), columns, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), append(metaRaw, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	return sha
}

func TestLiteServeLoadsPersistedModelCatalogAtStartup(t *testing.T) {
	home := t.TempDir()
	dir := t.TempDir()
	// newLiteProject clears ambient KEEL_* variables; point KEEL_HOME at the
	// test cache after it so serve reads the persisted copy.
	project := newLiteProject(t, dir)
	t.Setenv("KEEL_HOME", home)
	persistedSHA := writePersistedCatalog(t, home)
	project.opts.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	run := startLiteServe(t, project.opts)
	waitLiteReady(t, run)

	base := "http://" + run.addr
	client := liteClient(t)
	defer modelcfg.InstallCSVCatalog(nil)

	// The persisted copy was loaded synchronously from disk at startup: the
	// status endpoint names it (source persisted / release v2026.12.28.9 /
	// the refreshed digest), not the embedded pin.
	status, body := liteDo(t, client, "GET", base+"/v1/models/catalog/status", nil, "")
	if status != 200 {
		t.Fatalf("catalog status = %d %s", status, body)
	}
	var catalogStatus struct {
		Source         string `json:"source"`
		Release        string `json:"release"`
		Commit         string `json:"commit"`
		SHA256         string `json:"sha256"`
		EmbeddedSHA256 string `json:"embeddedSha256"`
		Rows           int    `json:"rows"`
		Columns        int    `json:"columns"`
		Providers      int    `json:"providers"`
		LastAttemptAt  string `json:"lastAttemptAt"`
		LastError      string `json:"lastError"`
		RefreshTimeout string `json:"refreshInterval"`
	}
	if err := json.Unmarshal(body, &catalogStatus); err != nil {
		t.Fatalf("catalog status body: %v: %s", err, body)
	}
	if catalogStatus.Source != "persisted" || catalogStatus.Release != "v2026.12.28.9" ||
		catalogStatus.SHA256 != persistedSHA || catalogStatus.Rows != 700 || catalogStatus.Providers != 42 ||
		catalogStatus.Columns != 41 || catalogStatus.EmbeddedSHA256 == persistedSHA ||
		catalogStatus.LastError != "" {
		t.Fatalf("startup status = %+v (embedded %s)", catalogStatus, modelcfg.EmbeddedCSVCatalog().CSVSHA256())
	}
	// No background attempt has run yet at startup (non-blocking loop; the
	// first fetch is one interval away).
	if catalogStatus.LastAttemptAt != "" {
		t.Fatalf("refresh ran at startup: %q", catalogStatus.LastAttemptAt)
	}

	// The lookup answers from the persisted catalog: the changed display name
	// and the persisted release provenance appear.
	status, body = liteDo(t, client, "GET", base+"/v1/models/catalog?modelId=gpt-5.2", nil, "")
	if status != 200 {
		t.Fatalf("catalog lookup = %d %s", status, body)
	}
	var lookup struct {
		Results []struct {
			ModelID     string `json:"modelId"`
			DisplayName string `json:"displayName"`
			ProviderID  string `json:"providerId"`
			Matched     bool   `json:"matched"`
			Confidence  string `json:"confidence"`
			IconName    string `json:"iconName"`
			Source      struct {
				Source  string `json:"source"`
				Release string `json:"release"`
				SHA256  string `json:"sha256"`
			} `json:"source"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &lookup); err != nil {
		t.Fatalf("catalog lookup body: %v: %s", err, body)
	}
	if len(lookup.Results) != 1 || !lookup.Results[0].Matched || lookup.Results[0].DisplayName != "GPT-5.2 Persisted" ||
		lookup.Results[0].ProviderID != "openai" || lookup.Results[0].IconName != "openai" ||
		lookup.Results[0].Confidence != "confirmed" ||
		lookup.Results[0].Source.Source != "persisted" || lookup.Results[0].Source.Release != "v2026.12.28.9" ||
		lookup.Results[0].Source.SHA256 != persistedSHA {
		t.Fatalf("persisted lookup = %+v", lookup)
	}
	run.stop(t)
}

func TestLiteServeFallsBackOnCorruptPersistedCatalog(t *testing.T) {
	home := t.TempDir()
	dir := t.TempDir()
	project := newLiteProject(t, dir)
	t.Setenv("KEEL_HOME", home)
	writePersistedCatalog(t, home)
	// Corrupt the persisted CSV after writing a valid meta: boot must not fail
	// and must serve the embedded catalog instead.
	if err := os.WriteFile(filepath.Join(home, "model-catalog", "models.csv"), []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	project.opts.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	run := startLiteServe(t, project.opts)
	waitLiteReady(t, run)
	defer modelcfg.InstallCSVCatalog(nil)

	base := "http://" + run.addr
	client := liteClient(t)
	status, body := liteDo(t, client, "GET", base+"/v1/models/catalog/status", nil, "")
	if status != 200 {
		t.Fatalf("catalog status = %d %s", status, body)
	}
	var catalogStatus struct {
		Source         string `json:"source"`
		Release        string `json:"release"`
		Commit         string `json:"commit"`
		SHA256         string `json:"sha256"`
		EmbeddedSHA256 string `json:"embeddedSha256"`
	}
	if err := json.Unmarshal(body, &catalogStatus); err != nil {
		t.Fatalf("catalog status body: %v: %s", err, body)
	}
	embedded := modelcfg.EmbeddedCSVCatalog()
	embeddedManifest, ok := embedded.Manifest()
	if !ok {
		t.Fatal("embedded catalog manifest missing")
	}
	if catalogStatus.Source != "embedded" || catalogStatus.SHA256 != embedded.CSVSHA256() ||
		catalogStatus.EmbeddedSHA256 != embedded.CSVSHA256() ||
		catalogStatus.Release != embeddedManifest.Source.Release ||
		catalogStatus.Commit != embeddedManifest.Source.Commit {
		t.Fatalf("corrupt-cache status = %+v (want embedded release %s commit %s)", catalogStatus,
			embeddedManifest.Source.Release, embeddedManifest.Source.Commit)
	}
	// The lookup serves the embedded display name, not the corrupt copy.
	status, body = liteDo(t, client, "GET", base+"/v1/models/catalog?modelId=gpt-5.2", nil, "")
	if status != 200 || !strings.Contains(string(body), `"displayName":"GPT-5.2"`) ||
		strings.Contains(string(body), "Persisted") {
		t.Fatalf("embedded lookup = %d %s", status, body)
	}
	run.stop(t)
}

func sha256HexForTest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
