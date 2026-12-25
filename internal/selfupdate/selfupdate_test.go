package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.3.1", "0.3.1", 0},
		{"v0.3.1", "0.3.0", 1},
		{"0.4", "0.3.9", 1},
		{"0.3.1-rc1", "0.3.1", 0},
		{"1.0.0+build", "1.0.0", 0},
	}
	for _, tc := range cases {
		got, err := compareVersions(tc.a, tc.b)
		if err != nil {
			t.Fatalf("compareVersions(%q,%q): %v", tc.a, tc.b, err)
		}
		if got != tc.want {
			t.Errorf("compareVersions(%q,%q)=%d want %d", tc.a, tc.b, got, tc.want)
		}
	}
	if _, err := compareVersions("dev", "0.3.1"); err == nil {
		t.Error("compareVersions accepted a non-numeric version")
	}
}

func TestChecksumFor(t *testing.T) {
	sum := strings.Repeat("a", 64)
	sums := "deadbeef  other.tar.gz\n" + sum + "  keel-0.4.0-darwin-arm64.tar.gz\n"
	got, err := checksumFor(sums, "keel-0.4.0-darwin-arm64.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	if got != sum {
		t.Fatalf("checksum=%q want %q", got, sum)
	}
	if _, err := checksumFor(sums, "missing.tar.gz"); err == nil {
		t.Fatal("checksumFor accepted a missing asset")
	}
	if _, err := checksumFor("abc  file.tar.gz\n", "file.tar.gz"); err == nil {
		t.Fatal("checksumFor accepted a short digest")
	}
}

func TestUpdateAssetName(t *testing.T) {
	for _, tc := range []struct {
		goos, goarch, want, kind string
	}{
		{"darwin", "arm64", "keel-0.4.0-darwin-arm64.tar.gz", "tar.gz"},
		{"linux", "amd64", "keel-0.4.0-linux-amd64.tar.gz", "tar.gz"},
		{"windows", "amd64", "keel-0.4.0-windows-amd64.zip", "zip"},
	} {
		u := New(Options{GOOS: tc.goos, GOARCH: tc.goarch, Home: t.TempDir()})
		name, kind := u.assetName("0.4.0")
		if name != tc.want || kind != tc.kind {
			t.Errorf("%s/%s asset=%q kind=%q want %q/%q", tc.goos, tc.goarch, name, kind, tc.want, tc.kind)
		}
	}
}

func TestUpdateAssetNameSingleStem(t *testing.T) {
	for _, stem := range []string{"", "keel", "thin"} {
		u := New(Options{GOOS: "darwin", GOARCH: "arm64", AssetStem: stem, Home: t.TempDir(),
			Executable: func() (string, error) { return filepath.Join(t.TempDir(), "keel"), nil }})
		name, kind := u.assetName("1.2.3")
		want := "keel-1.2.3-darwin-arm64.tar.gz"
		if name != want || kind != "tar.gz" || u.binaryName() != "keel" {
			t.Errorf("stem %q asset=%q kind=%q binary=%q want %q", stem, name, kind, u.binaryName(), want)
		}
	}
	win := New(Options{GOOS: "windows", GOARCH: "amd64", Home: t.TempDir(),
		Executable: func() (string, error) { return filepath.Join(t.TempDir(), "keel.exe"), nil }})
	if name, kind := win.assetName("1.2.3"); name != "keel-1.2.3-windows-amd64.zip" || kind != "zip" {
		t.Errorf("windows asset=%q kind=%q", name, kind)
	}
	if win.binaryName() != "keel.exe" {
		t.Errorf("windows binary=%q", win.binaryName())
	}
}

// TestLegacyVariantIsRejected pins the no-compatibility rule: a keel-full or
// keel-lite installation is told to reinstall, never mapped onto the new asset.
func TestLegacyVariantIsRejected(t *testing.T) {
	for _, stem := range []string{"keel-full", "full", "keel-lite", "lite"} {
		u := New(Options{GOOS: "darwin", GOARCH: "arm64", AssetStem: stem, Home: t.TempDir(),
			Executable: func() (string, error) { return filepath.Join(t.TempDir(), "keel"), nil }})
		if _, err := u.Check(context.Background()); !errors.Is(err, ErrLegacyVariant) {
			t.Errorf("stem %q Check error = %v, want ErrLegacyVariant", stem, err)
		}
	}
}

func TestLegacyVariantFromExecutable(t *testing.T) {
	u := New(Options{Executable: func() (string, error) { return "/tmp/keel-full", nil }, Home: t.TempDir()})
	if u.legacyVariant != "keel-full" {
		t.Fatalf("legacy variant = %q, want keel-full", u.legacyVariant)
	}
	if u.assetStem != "keel" {
		t.Fatalf("asset stem = %q, want the single keel asset", u.assetStem)
	}
}

func TestExtractUpdateBinaryUsesRequestedName(t *testing.T) {
	body := []byte("#!/bin/sh\necho 'keel 9.9.9'\n")
	archive := tarGzWithKeelNamed(t, "keel", body)
	dst := filepath.Join(t.TempDir(), "keel")
	if err := extractUpdateBinaryBytes(archive, "tar.gz", dst, "keel"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(body) {
		t.Fatalf("binary=%q", got)
	}
	if err := extractUpdateBinaryBytes(archive, "tar.gz", filepath.Join(t.TempDir(), "other"), "other"); err == nil {
		t.Fatal("accepted an archive without the requested binary")
	}
}

func tarGzWithKeel(t *testing.T, body []byte) []byte {
	return tarGzWithKeelNamed(t, "keel", body)
}

func tarGzWithKeelNamed(t *testing.T, name string, body []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "./" + name, Mode: 0o755, Size: int64(len(body))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractUpdateBinaryTar(t *testing.T) {
	body := []byte("new-keel")
	dst := filepath.Join(t.TempDir(), "keel")
	if err := extractUpdateBinaryBytes(tarGzWithKeel(t, body), "tar.gz", dst, "keel"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(body) {
		t.Fatalf("binary=%q want %q", got, body)
	}
}

func TestExtractUpdateBinaryZip(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, err := zw.Create("keel.exe")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("windows-keel")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "keel.exe")
	if err := extractUpdateBinaryBytes(buf.Bytes(), "zip", dst, "keel.exe"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "windows-keel" {
		t.Fatalf("binary=%q", got)
	}
}

func TestReleaseFromURL(t *testing.T) {
	u, _ := url.Parse("https://github.com/jixoai/keel/releases/tag/v0.4.0")
	tag, base, ok := releaseFromURL(u)
	if !ok || tag != "v0.4.0" {
		t.Fatalf("tag=%q ok=%v", tag, ok)
	}
	if base != "https://github.com/jixoai/keel/releases/download/v0.4.0" {
		t.Fatalf("base=%q", base)
	}
	if _, _, ok := releaseFromURL(&url.URL{Path: "/jixoai/keel"}); ok {
		t.Fatal("accepted a URL without a tag")
	}
}

func TestReleaseBaseFromManifest(t *testing.T) {
	base, ok := releaseBaseFromManifest("https://github.com/jixoai/keel/releases/latest", "v9.9.9")
	if !ok || base != "https://github.com/jixoai/keel/releases/download/v9.9.9" {
		t.Fatalf("base=%q ok=%v", base, ok)
	}
	if _, ok := releaseBaseFromManifest("https://example.com/latest.json", "v9.9.9"); ok {
		t.Fatal("derived a download base from a non-release manifest")
	}
}

func TestCheckJSONManifest(t *testing.T) {
	u := New(Options{CurrentVersion: "0.1.0", GOOS: "darwin", GOARCH: "arm64", Home: t.TempDir()})
	asset, _ := u.assetName("9.9.9")
	archive := tarGzWithKeel(t, []byte("new"))
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest.json":
			_ = json.NewEncoder(w).Encode(releaseDoc{
				TagName: "v9.9.9",
				Body:    "release notes",
				Assets: []releaseAsset{
					{Name: asset, BrowserDownloadURL: srv.URL + "/" + asset, Size: int64(len(archive))},
					{Name: "SHA256SUMS.txt", BrowserDownloadURL: srv.URL + "/SHA256SUMS.txt"},
				},
			})
		case "/SHA256SUMS.txt":
			sum := sha256.Sum256(archive)
			_, _ = w.Write([]byte(hex.EncodeToString(sum[:]) + "  " + asset + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	u = New(Options{CurrentVersion: "0.1.0", GOOS: "darwin", GOARCH: "arm64", Home: t.TempDir(), ManifestURL: srv.URL + "/manifest.json"})
	result, err := u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !result.UpdateAvailable || !result.CanInstall {
		t.Fatalf("result=%+v", result)
	}
	if result.Current != "0.1.0" || result.Latest != "9.9.9" || result.Notes != "release notes" {
		t.Fatalf("result=%+v", result)
	}
	if result.AssetName != asset || result.AssetSize != int64(len(archive)) {
		t.Fatalf("asset=%q size=%d want %q/%d", result.AssetName, result.AssetSize, asset, len(archive))
	}
	if result.Comparison != 1 {
		t.Fatalf("comparison=%d", result.Comparison)
	}
	if result.AssetStem != "keel" {
		t.Fatalf("asset stem=%q", result.AssetStem)
	}
}

func TestCheckReleasePage(t *testing.T) {
	u := New(Options{CurrentVersion: "0.1.0", GOOS: "darwin", GOARCH: "arm64", Home: t.TempDir()})
	asset, _ := u.assetName("9.9.9")
	var tagHits, manifestHits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/jixoai/keel/releases/latest.json" {
			// A 302-capable source publishes no manifest; the probe must not
			// turn into a second page fetch.
			manifestHits++
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/jixoai/keel/releases/latest" {
			http.Redirect(w, r, "/jixoai/keel/releases/tag/v9.9.9", http.StatusFound)
			return
		}
		tagHits++
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html>release</html>"))
	}))
	defer srv.Close()
	u = New(Options{CurrentVersion: "0.1.0", GOOS: "darwin", GOARCH: "arm64", Home: t.TempDir(), ManifestURL: srv.URL + "/jixoai/keel/releases/latest"})
	result, err := u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if manifestHits != 1 {
		t.Fatalf("the manifest probe ran %d times, want exactly 1", manifestHits)
	}
	if result.Latest != "9.9.9" || !result.CanInstall || result.AssetName != asset {
		t.Fatalf("result=%+v", result)
	}
	want := srv.URL + "/jixoai/keel/releases/download/v9.9.9/" + asset
	if result.AssetURL != want {
		t.Fatalf("asset URL=%q want %q", result.AssetURL, want)
	}
	if tagHits != 1 {
		t.Fatalf("tag page hits=%d want 1", tagHits)
	}
}

func TestApplyEndToEnd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture binary is a POSIX shell script")
	}
	archive := tarGzWithKeel(t, []byte("#!/bin/sh\necho 'keel 9.9.9'\n"))
	asset := "keel-9.9.9-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest.json":
			_ = json.NewEncoder(w).Encode(releaseDoc{
				TagName: "v9.9.9",
				Assets: []releaseAsset{
					{Name: asset, BrowserDownloadURL: srv.URL + "/" + asset, Size: int64(len(archive))},
					{Name: "SHA256SUMS.txt", BrowserDownloadURL: srv.URL + "/SHA256SUMS.txt"},
				},
			})
		case "/SHA256SUMS.txt":
			sum := sha256.Sum256(archive)
			_, _ = w.Write([]byte(hex.EncodeToString(sum[:]) + " *" + asset + "\n"))
		case "/" + asset:
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	target := filepath.Join(t.TempDir(), "keel")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	var progress []Progress
	u := New(Options{
		CurrentVersion: "0.1.0",
		ManifestURL:    srv.URL + "/manifest.json",
		Home:           t.TempDir(),
		Executable:     func() (string, error) { return target, nil },
		Progress:       func(p Progress) { progress = append(progress, p) },
	})
	result, err := u.Apply(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !result.Staged || !result.Installed || !result.RestartRequired {
		t.Fatalf("result=%+v", result)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "keel 9.9.9") {
		t.Fatalf("target=%q", got)
	}
	if len(progress) == 0 {
		t.Fatal("no download progress was reported")
	}
	last := progress[len(progress)-1]
	if last.Received != int64(len(archive)) || last.Total != int64(len(archive)) || last.Percent != 100 {
		t.Fatalf("last progress=%+v", last)
	}
	if _, err := os.Stat(target + ".new"); !os.IsNotExist(err) {
		t.Fatal("staged file survived the atomic rename")
	}
}

func TestApplyChecksumMismatchLeavesTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture binary is a POSIX shell script")
	}
	archive := tarGzWithKeel(t, []byte("#!/bin/sh\necho 'keel 9.9.9'\n"))
	asset := "keel-9.9.9-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest.json":
			_ = json.NewEncoder(w).Encode(releaseDoc{TagName: "v9.9.9", Assets: []releaseAsset{
				{Name: asset, BrowserDownloadURL: srv.URL + "/" + asset},
				{Name: "SHA256SUMS.txt", BrowserDownloadURL: srv.URL + "/SHA256SUMS.txt"},
			}})
		case "/SHA256SUMS.txt":
			_, _ = w.Write([]byte(strings.Repeat("0", 64) + "  " + asset + "\n"))
		case "/" + asset:
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	target := filepath.Join(t.TempDir(), "keel")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	u := New(Options{
		CurrentVersion: "0.1.0",
		ManifestURL:    srv.URL + "/manifest.json",
		Home:           t.TempDir(),
		Executable:     func() (string, error) { return target, nil },
	})
	result, err := u.Apply(context.Background())
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("err=%v result=%+v", err, result)
	}
	got, readErr := os.ReadFile(target)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != "old" {
		t.Fatalf("target was modified on checksum failure: %q", got)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testResponse(req *http.Request, body []byte) *http.Response {
	return &http.Response{
		StatusCode:    http.StatusOK,
		Status:        "200 OK",
		Header:        make(http.Header),
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)),
		Request:       req,
	}
}

func TestApplyUsesMirrorForEveryRequest(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture binary is a POSIX shell script")
	}
	archive := tarGzWithKeel(t, []byte("#!/bin/sh\necho 'keel 9.9.9'\n"))
	asset := "keel-9.9.9-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
	manifestURL := "https://github.com/jixoai/keel/releases/latest"
	mirrorURL := "https://mirror.example/fetch?url={url}"
	assetURL := "https://github.com/jixoai/keel/releases/download/v9.9.9/" + asset
	sumsURL := "https://github.com/jixoai/keel/releases/download/v9.9.9/SHA256SUMS.txt"
	sum := sha256.Sum256(archive)

	var mu sync.Mutex
	mirrored := map[string]int{}
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "mirror.example" {
			return nil, fmt.Errorf("unmirrored request: %s", req.URL)
		}
		target, err := url.Parse(req.URL.Query().Get("url"))
		if err != nil {
			return nil, err
		}
		mu.Lock()
		mirrored[target.String()]++
		mu.Unlock()
		switch target.String() {
		case manifestURL:
			body, err := json.Marshal(releaseDoc{TagName: "v9.9.9", Assets: []releaseAsset{
				{Name: asset, BrowserDownloadURL: assetURL, Size: int64(len(archive))},
				{Name: "SHA256SUMS.txt", BrowserDownloadURL: sumsURL},
			}})
			if err != nil {
				return nil, err
			}
			return testResponse(req, body), nil
		case sumsURL:
			return testResponse(req, []byte(hex.EncodeToString(sum[:])+"  "+asset+"\n")), nil
		case assetURL:
			return testResponse(req, archive), nil
		default:
			return nil, fmt.Errorf("unexpected target %s", target)
		}
	})}
	target := filepath.Join(t.TempDir(), "keel")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	u := New(Options{
		CurrentVersion: "0.1.0",
		ManifestURL:    manifestURL,
		MirrorURL:      mirrorURL,
		Home:           t.TempDir(),
		Client:         client,
		Executable:     func() (string, error) { return target, nil },
	})
	if _, err := u.Apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{manifestURL, sumsURL, assetURL} {
		mu.Lock()
		count := mirrored[want]
		mu.Unlock()
		if count == 0 {
			t.Errorf("mirror never saw %s (seen %v)", want, mirrored)
		}
	}
}

func TestVerifyStagedBinary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fixture")
	}
	dir := t.TempDir()
	good := filepath.Join(dir, "good")
	if err := os.WriteFile(good, []byte("#!/bin/sh\necho 'keel 9.9.9'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := verifyStagedBinary(context.Background(), good, "9.9.9"); err != nil {
		t.Fatalf("good binary: %v", err)
	}
	if err := verifyStagedBinary(context.Background(), good, "1.2.3"); err == nil {
		t.Fatal("accepted a mismatched version")
	}
	bad := filepath.Join(dir, "bad")
	if err := os.WriteFile(bad, []byte("#!/bin/sh\necho nope\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := verifyStagedBinary(context.Background(), bad, "9.9.9"); err == nil {
		t.Fatal("accepted unexpected output")
	}
}

func TestAppBundleFor(t *testing.T) {
	app := filepath.Join(t.TempDir(), "Keel.app")
	exe := filepath.Join(app, "Contents", "MacOS", "keel-bin")
	if got := appBundleFor(exe); got != app {
		t.Fatalf("appBundleFor=%q want %q", got, app)
	}
	if got := appBundleFor("/usr/local/bin/keel"); got != "" {
		t.Fatalf("appBundleFor plain exe=%q want empty", got)
	}
}

func TestWindowsUpdateScript(t *testing.T) {
	script := windowsUpdateScript(`C:\Users\a b\AppData\Local\Keel\keel.exe.new`, `C:\Users\a b\AppData\Local\Keel\keel.exe`, 4242)
	for _, want := range []string{
		`tasklist /FI "PID eq 4242"`,
		`tasklist /FI "IMAGENAME eq keel.exe"`,
		`move /Y "C:\Users\a b\AppData\Local\Keel\keel.exe.new" "C:\Users\a b\AppData\Local\Keel\keel.exe"`,
		`start "" "C:\Users\a b\AppData\Local\Keel\keel.exe" start`,
		`del "%~f0"`,
		`if %tries% geq 12`,
		`if %waits% geq 60`,
		`:image_seen`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script missing %q\n%s", want, script)
		}
	}
	if strings.Contains(script, "%%") {
		t.Errorf("script kept a doubled percent escape:\n%s", script)
	}
}

func TestCheckRejectsInvalidVersion(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(releaseDoc{TagName: "v9.9.9"})
	}))
	defer srv.Close()
	u := New(Options{CurrentVersion: "dev", ManifestURL: srv.URL, Home: t.TempDir()})
	if _, err := u.Check(context.Background()); err == nil {
		t.Fatal("accepted a non-numeric current version")
	}
}

func TestCheckRejectsPlainHTTP(t *testing.T) {
	u := New(Options{CurrentVersion: "0.1.0", ManifestURL: "http://example.com/releases/latest", Home: t.TempDir()})
	if _, err := u.Check(context.Background()); err == nil {
		t.Fatal("accepted a non-loopback HTTP manifest")
	}
}
