package selfupdate

// Tests for release discovery on a mirror or self-hosted release server:
// manifest-first, 200-inline transition fallback, and the preserved 302 path.
// Every case runs against an httptest server; nothing reaches the network.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

const (
	discoveryRepo    = "jixoai/keel"
	discoveryTag     = "v9.9.9"
	discoveryVersion = "9.9.9"
)

// inlinePage is the shape a prefix mirror returns for /releases/latest: a 200
// with no redirect, whose canonical link or og:url names the tag page.
func inlinePage(tag string, extra string) string {
	return `<!DOCTYPE html><html><head>` +
		`<link rel="canonical" href="/` + discoveryRepo + `/releases/tag/` + tag + `">` +
		`<meta property="og:url" content="/` + discoveryRepo + `/releases/tag/` + tag + `">` +
		extra +
		`</head><body><a href="/jixoai/keel/releases/download/` + tag + `/keel-1.0.0-linux-amd64.tar.gz">asset</a></body></html>`
}

// strictManifest is the manifest a mirror may publish beside the release page.
func strictManifest(tag, asset, assetURL, digest string) []byte {
	m := releaseManifest{
		Tag:   tag,
		Notes: "manifest notes",
		Assets: []manifestAsset{
			{Name: asset, URL: assetURL, Size: 1234, SHA256: digest},
		},
		SHA256: map[string]string{asset: digest},
	}
	body, err := json.Marshal(m)
	if err != nil {
		panic(err)
	}
	return body
}

func fakeDigest() string { return strings.Repeat("ab", 32) }

func TestLatestManifestURLCandidate(t *testing.T) {
	for _, tc := range []struct {
		in, want string
		ok       bool
	}{
		{"https://github.com/jixoai/keel/releases/latest", "https://github.com/jixoai/keel/releases/latest.json", true},
		{"https://github.com/jixoai/keel/releases/latest/", "https://github.com/jixoai/keel/releases/latest.json", true},
		{"https://github.com/jixoai/keel/releases", "", false},
		{"https://github.com/jixoai/keel/releases/tag/v0.1.0", "", false},
		{"https://example.com/manifest.json", "", false},
		{"", "", false},
	} {
		got, ok := latestManifestURL(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("latestManifestURL(%q)=(%q,%v) want (%q,%v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestValidReleaseTag(t *testing.T) {
	for _, tc := range []struct {
		tag  string
		want bool
	}{
		{"v0.21.0", true},
		{"0.21.0", true},
		{"v0.0.0", true},
		{"v1.2.3-rc1", false},
		{"v1.2", false},
		{"v1.2.3.4", false},
		{"", false},
		{" v1.2.3", false},
		{"v1.2.3/x", false},
		{"vX.Y.Z", false},
		{"vv1.2.3", false},
	} {
		if got := validReleaseTag(tc.tag); got != tc.want {
			t.Errorf("validReleaseTag(%q)=%v want %v", tc.tag, got, tc.want)
		}
	}
}

// TestDiscoveryManifestFirst: the manifest is read before the page, its asset
// url and digest become the canonical facts, and no SHA256SUMS.txt is fetched.
func TestDiscoveryManifestFirst(t *testing.T) {
	var pageHits, sumsHits int32
	asset := "keel-" + discoveryVersion + "-darwin-arm64.tar.gz"
	digest := fakeDigest()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/jixoai/keel/releases/latest.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(strictManifest(discoveryTag, asset, "", digest))
		case "/jixoai/keel/releases/latest":
			atomic.AddInt32(&pageHits, 1)
			_, _ = w.Write([]byte(inlinePage(discoveryTag, "")))
		case "/jixoai/keel/releases/download/" + discoveryTag + "/SHA256SUMS.txt":
			atomic.AddInt32(&sumsHits, 1)
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	u := New(Options{CurrentVersion: "0.1.0", GOOS: "darwin", GOARCH: "arm64", Home: t.TempDir(),
		ManifestURL: srv.URL + "/jixoai/keel/releases/latest"})
	result, err := u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Latest != discoveryVersion || !result.UpdateAvailable || !result.CanInstall {
		t.Fatalf("result=%+v", result)
	}
	if result.AssetName != asset {
		t.Fatalf("asset=%q want %q", result.AssetName, asset)
	}
	want := srv.URL + "/jixoai/keel/releases/download/" + discoveryTag + "/" + asset
	if result.AssetURL != want {
		t.Fatalf("asset URL=%q want %q (from the manifest), not the page", result.AssetURL, want)
	}
	if result.ChecksumSHA256 != digest {
		t.Fatalf("checksum digest=%q want %q", result.ChecksumSHA256, digest)
	}
	if result.ChecksumURL != "" {
		t.Fatalf("manifest check still asked for SHA256SUMS.txt: %q", result.ChecksumURL)
	}
	if got := atomic.LoadInt32(&pageHits); got != 0 {
		t.Fatalf("the release page was fetched %d times, want 0 with a manifest", got)
	}
	if got := atomic.LoadInt32(&sumsHits); got != 0 {
		t.Fatalf("SHA256SUMS.txt was fetched %d times, want 0 with a manifest digest", got)
	}
}

// TestDiscoveryManifestApplyEndToEnd uses the manifest digest to verify and
// install, with no SHA256SUMS.txt on the server at all.
func TestDiscoveryManifestApplyEndToEnd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture binary is a POSIX shell script")
	}
	archive := tarGzWithKeel(t, []byte("#!/bin/sh\necho 'keel 9.9.9'\n"))
	asset := "keel-9.9.9-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
	sum := sha256.Sum256(archive)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/jixoai/keel/releases/latest.json":
			_, _ = w.Write(strictManifest(discoveryTag, asset, "", hex.EncodeToString(sum[:])))
		case "/jixoai/keel/releases/download/" + discoveryTag + "/" + asset:
			_, _ = w.Write(archive)
		case "/jixoai/keel/releases/download/" + discoveryTag + "/SHA256SUMS.txt":
			t.Errorf("SHA256SUMS.txt must not be requested when the manifest carries the digest")
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	target := writeTempBinary(t)
	u := New(Options{
		CurrentVersion: "0.1.0",
		ManifestURL:    srv.URL + "/jixoai/keel/releases/latest",
		Home:           t.TempDir(),
		Executable:     func() (string, error) { return target, nil },
	})
	result, err := u.Apply(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !result.Staged || !result.Installed {
		t.Fatalf("result=%+v", result)
	}
	body, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	got := string(body)
	if !strings.Contains(got, "keel 9.9.9") {
		t.Fatalf("target=%q", got)
	}
}

// TestDiscoveryManifestMalformed: a present manifest is authoritative. Each
// malformed shape must fail the check naming the manifest, never fall back to
// the page with a silent "cannot read a release tag".
func TestDiscoveryManifestMalformed(t *testing.T) {
	asset := "keel-" + discoveryVersion + "-darwin-arm64.tar.gz"
	good := fakeDigest()
	for _, tc := range []struct {
		name   string
		body   string
		expect string
	}{
		{"tag empty", `{"tag":"","assets":[{"name":"` + asset + `"}]}`, "tag is empty"},
		{"tag not semver", `{"tag":"latest","assets":[{"name":"` + asset + `"}]}`, "is not vX.Y.Z"},
		{"tag prerelease", `{"tag":"v9.9.9-rc1","assets":[{"name":"` + asset + `"}]}`, "is not vX.Y.Z"},
		{"no assets", `{"tag":"` + discoveryTag + `"}`, "no assets are declared"},
		{"unknown field", `{"tag":"` + discoveryTag + `","assets":[{"name":"` + asset + `"}],"latest":true}`, "unknown field"},
		{"trailing data", `{"tag":"` + discoveryTag + `","assets":[{"name":"` + asset + `"}]} {"tag":"v1.2.3"}`, "trailing data"},
		{"asset path", `{"tag":"` + discoveryTag + `","assets":[{"name":"../keel"}]}`, "plain file name"},
		{"asset listed twice", `{"tag":"` + discoveryTag + `","assets":[{"name":"` + asset + `"},{"name":"` + asset + `"}]}`, "listed twice"},
		{"digest short", `{"tag":"` + discoveryTag + `","assets":[{"name":"` + asset + `","sha256":"abc"}]}`, "invalid sha256"},
		{"digest map stray name", `{"tag":"` + discoveryTag + `","assets":[{"name":"` + asset + `"}],"sha256":{"other":"` + good + `"}}`, "not a declared asset"},
		{"two digests", `{"tag":"` + discoveryTag + `","assets":[{"name":"` + asset + `","sha256":"` + good + `"}],"sha256":{"` + asset + `":"` + strings.Repeat("cd", 32) + `"}}`, "two different sha256"},
		{"foreign asset host", `{"tag":"` + discoveryTag + `","assets":[{"name":"` + asset + `","url":"https://evil.example/` + asset + `"}]}`, "neither the release host nor a GitHub host"},
		{"http asset", `{"tag":"` + discoveryTag + `","assets":[{"name":"` + asset + `","url":"http://mirror.example/` + asset + `"}]}`, "must use HTTPS"},
		{"negative size", `{"tag":"` + discoveryTag + `","assets":[{"name":"` + asset + `","size":-1}]}`, "negative size"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var pageHits int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/jixoai/keel/releases/latest.json":
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(tc.body))
				case "/jixoai/keel/releases/latest":
					atomic.AddInt32(&pageHits, 1)
					_, _ = w.Write([]byte(inlinePage(discoveryTag, "")))
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			u := New(Options{CurrentVersion: "0.1.0", GOOS: "darwin", GOARCH: "arm64", Home: t.TempDir(),
				ManifestURL: srv.URL + "/jixoai/keel/releases/latest"})
			_, err := u.Check(context.Background())
			if err == nil {
				t.Fatal("a malformed manifest was accepted")
			}
			if !strings.Contains(err.Error(), "release manifest at") {
				t.Fatalf("error does not name the manifest: %v", err)
			}
			if !strings.Contains(err.Error(), tc.expect) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.expect)
			}
			if strings.Contains(err.Error(), "cannot read a release tag") {
				t.Fatalf("a malformed manifest degraded to the page error: %v", err)
			}
			if got := atomic.LoadInt32(&pageHits); got != 0 {
				t.Fatalf("the release page was fetched %d times after a malformed manifest", got)
			}
		})
	}
}

// TestDiscoveryInlinePage: a mirror that inlines the page (200, no redirect)
// resolves the tag from the canonical link and downloads from the manifest
// base, exactly like the 302 path.
func TestDiscoveryInlinePage(t *testing.T) {
	var tagHits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/jixoai/keel/releases/latest.json":
			http.NotFound(w, r)
		case "/jixoai/keel/releases/latest":
			// No redirect: the mirror returns the page inline.
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(inlinePage(discoveryTag, "")))
		case "/jixoai/keel/releases/tag/" + discoveryTag:
			atomic.AddInt32(&tagHits, 1)
			_, _ = w.Write([]byte("<html>tag</html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	u := New(Options{CurrentVersion: "0.1.0", GOOS: "darwin", GOARCH: "arm64", Home: t.TempDir(),
		ManifestURL: srv.URL + "/jixoai/keel/releases/latest"})
	result, err := u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	asset, _ := u.assetName(discoveryVersion)
	if result.Latest != discoveryVersion || !result.CanInstall || result.AssetName != asset {
		t.Fatalf("result=%+v", result)
	}
	want := srv.URL + "/jixoai/keel/releases/download/" + discoveryTag + "/" + asset
	if result.AssetURL != want {
		t.Fatalf("asset URL=%q want %q", result.AssetURL, want)
	}
	if got := atomic.LoadInt32(&tagHits); got != 0 {
		t.Fatalf("the inline path constructed %d extra tag-page requests; it must not fetch a URL from the page", got)
	}
}

// TestDiscoveryOgdURL: og:url alone (no canonical link) is enough; the
// absolute GitHub form is accepted and the relative form is too.
func TestDiscoveryOgdURL(t *testing.T) {
	for _, tc := range []struct {
		name string
		page string
	}{
		{"relative og:url", `<meta property="og:url" content="/` + discoveryRepo + `/releases/tag/` + discoveryTag + `">`},
		{"absolute og:url", `<meta property="og:url" content="https://github.com/` + discoveryRepo + `/releases/tag/` + discoveryTag + `">`},
		{"canonical absolute with query", `<link rel="canonical" href="https://github.com/` + discoveryRepo + `/releases/tag/` + discoveryTag + `?expand=1">`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/jixoai/keel/releases/latest.json":
					http.NotFound(w, r)
				case "/jixoai/keel/releases/latest":
					w.Header().Set("Content-Type", "text/html")
					_, _ = w.Write([]byte(`<html><head>` + tc.page + `</head><body></body></html>`))
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			u := New(Options{CurrentVersion: "0.1.0", GOOS: "darwin", GOARCH: "arm64", Home: t.TempDir(),
				ManifestURL: srv.URL + "/jixoai/keel/releases/latest"})
			result, err := u.Check(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if result.Latest != discoveryVersion {
				t.Fatalf("latest=%q", result.Latest)
			}
		})
	}
}

// TestDiscoveryInlinePageRejected: another repository, another host, another
// tag shape or an ambiguous page must not yield a tag.
func TestDiscoveryInlinePageRejected(t *testing.T) {
	for _, tc := range []struct {
		name string
		page string
		why  string
	}{
		{"other repository", `<link rel="canonical" href="/other/keel/releases/tag/v9.9.9">`, "not the configured"},
		{"other host", `<meta property="og:url" content="https://evil.example/jixoai/keel/releases/tag/v9.9.9">`, "not a GitHub host"},
		{"prerelease tag", `<link rel="canonical" href="/jixoai/keel/releases/tag/v9.9.9-rc1">`, "is not vX.Y.Z"},
		{"no tag segment", `<link rel="canonical" href="/jixoai/keel/releases/latest">`, "no single /releases/tag"},
		{"two tags", `<link rel="canonical" href="/jixoai/keel/releases/tag/v9.9.9"><meta property="og:url" content="/jixoai/keel/releases/tag/v9.9.10">`, "more than one release tag"},
		{"protocol relative", `<meta property="og:url" content="//github.com/jixoai/keel/releases/tag/v9.9.9">`, "neither an absolute GitHub URL nor an absolute path"},
		{"no tags at all", `<html><head><title>release</title></head></html>`, "no /releases/tag"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/jixoai/keel/releases/latest.json":
					http.NotFound(w, r)
				case "/jixoai/keel/releases/latest":
					_, _ = w.Write([]byte(`<html><head>` + tc.page + `</head></html>`))
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			u := New(Options{CurrentVersion: "0.1.0", GOOS: "darwin", GOARCH: "arm64", Home: t.TempDir(),
				ManifestURL: srv.URL + "/jixoai/keel/releases/latest"})
			_, err := u.Check(context.Background())
			if err == nil {
				t.Fatal("the page was accepted")
			}
			if !strings.Contains(err.Error(), "cannot read a release tag") {
				t.Fatalf("error=%v", err)
			}
			if !strings.Contains(err.Error(), tc.why) {
				t.Fatalf("error %q does not explain %q", err.Error(), tc.why)
			}
		})
	}
}

// TestDiscoveryManifestTakesPrecedenceOverPage: when the base serves a
// manifest and its page names a different tag, the manifest wins.
func TestDiscoveryManifestTakesPrecedenceOverPage(t *testing.T) {
	var pageHits int32
	asset := "keel-" + discoveryVersion + "-darwin-arm64.tar.gz"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/jixoai/keel/releases/latest.json":
			_, _ = w.Write(strictManifest(discoveryTag, asset, "", fakeDigest()))
		case "/jixoai/keel/releases/latest":
			atomic.AddInt32(&pageHits, 1)
			_, _ = w.Write([]byte(inlinePage("v8.8.8", "")))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	u := New(Options{CurrentVersion: "0.1.0", GOOS: "darwin", GOARCH: "arm64", Home: t.TempDir(),
		ManifestURL: srv.URL + "/jixoai/keel/releases/latest"})
	result, err := u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Latest != discoveryVersion {
		t.Fatalf("latest=%q, the page tag won over the manifest", result.Latest)
	}
	if got := atomic.LoadInt32(&pageHits); got != 0 {
		t.Fatalf("the page was fetched %d times", got)
	}
}

// TestDiscoveryInlinePageBehindMirror is the issue's scenario: a prefix mirror
// returns a 200 inline page for the GitHub latest URL, and the check resolves
// the tag without any redirect.
func TestDiscoveryInlinePageBehindMirror(t *testing.T) {
	asset := "keel-" + discoveryVersion + "-linux-amd64.tar.gz"
	githubBase := "https://github.com/" + discoveryRepo + "/releases"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/https://github.com/" + discoveryRepo + "/releases/latest.json":
			http.NotFound(w, r)
		case "/https://github.com/" + discoveryRepo + "/releases/latest":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(inlinePage(discoveryTag, "")))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	u := New(Options{CurrentVersion: "0.1.0", GOOS: "linux", GOARCH: "amd64", Home: t.TempDir(),
		ManifestURL: githubBase + "/latest", MirrorURL: srv.URL})
	result, err := u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Latest != discoveryVersion || !result.CanInstall {
		t.Fatalf("result=%+v", result)
	}
	want := githubBase + "/download/" + discoveryTag + "/" + asset
	if result.AssetURL != want {
		t.Fatalf("asset URL=%q want %q (the canonical URL; the mirror rewrites it at download time)", result.AssetURL, want)
	}
}

func writeTempBinary(t *testing.T) string {
	t.Helper()
	target := t.TempDir() + "/keel"
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	return target
}

// TestDiscoveryManifestAssetURLPrecedence: a manifest asset URL is used verbatim
// when it passes the host check, and a relative one resolves against the
// configured manifest rather than the mirrored request URL.
func TestDiscoveryManifestAssetURLPrecedence(t *testing.T) {
	asset := "keel-" + discoveryVersion + "-darwin-arm64.tar.gz"
	sums := "SHA256SUMS.txt"
	body, err := json.Marshal(releaseManifest{
		Tag: discoveryTag,
		Assets: []manifestAsset{
			{Name: asset, URL: "/jixoai/keel/releases/download/" + discoveryTag + "/" + asset},
			{Name: sums, URL: "/jixoai/keel/releases/download/" + discoveryTag + "/" + sums},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/jixoai/keel/releases/latest.json" {
			_, _ = w.Write(body)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	u := New(Options{CurrentVersion: "0.1.0", GOOS: "darwin", GOARCH: "arm64", Home: t.TempDir(),
		ManifestURL: srv.URL + "/jixoai/keel/releases/latest"})
	result, err := u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.AssetURL != srv.URL+"/jixoai/keel/releases/download/"+discoveryTag+"/"+asset {
		t.Fatalf("asset URL=%q", result.AssetURL)
	}
	if result.ChecksumURL != srv.URL+"/jixoai/keel/releases/download/"+discoveryTag+"/"+sums {
		t.Fatalf("checksum URL=%q", result.ChecksumURL)
	}
	if result.ChecksumSHA256 != "" {
		t.Fatalf("a manifest without digests must fall back to SHA256SUMS.txt, got digest %q", result.ChecksumSHA256)
	}
}

// TestDiscoveryManifestUnavailableFallsBack: a candidate that is not a manifest
// (404, HTML, 302, or a broken connection) leaves discovery to the page.
func TestDiscoveryManifestUnavailableFallsBack(t *testing.T) {
	for _, tc := range []struct {
		name  string
		candi func(w http.ResponseWriter, r *http.Request)
	}{
		{"404", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }},
		{"html 200", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("<html>no</html>")) }},
		{"302", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
		}},
		{"500", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "boom", http.StatusInternalServerError) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/jixoai/keel/releases/latest.json":
					tc.candi(w, r)
				case "/jixoai/keel/releases/latest":
					w.Header().Set("Content-Type", "text/html")
					_, _ = w.Write([]byte(inlinePage(discoveryTag, "")))
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			u := New(Options{CurrentVersion: "0.1.0", GOOS: "darwin", GOARCH: "arm64", Home: t.TempDir(),
				ManifestURL: srv.URL + "/jixoai/keel/releases/latest"})
			result, err := u.Check(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if result.Latest != discoveryVersion {
				t.Fatalf("latest=%q", result.Latest)
			}
		})
	}
}

// TestDiscoveryNetworkUnavailableIsSilent: a manifest probe that cannot connect
// must not fail discovery; the page path still runs.
func TestDiscoveryNetworkUnavailableIsSilent(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	closedURL := closed.URL
	closed.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/jixoai/keel/releases/latest":
			_, _ = w.Write([]byte(inlinePage(discoveryTag, "")))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	// The client is pointed at a dead port for the probe only; the page request
	// must be allowed through, so route by host: the dead host is the probe.
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if strings.Contains(req.URL.Path, "latest.json") {
			return nil, fmt.Errorf("dial %s: connection refused", closedURL)
		}
		return http.DefaultClient.Do(req)
	})}
	u := New(Options{CurrentVersion: "0.1.0", GOOS: "darwin", GOARCH: "arm64", Home: t.TempDir(),
		ManifestURL: srv.URL + "/jixoai/keel/releases/latest", Client: client})
	result, err := u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Latest != discoveryVersion {
		t.Fatalf("latest=%q", result.Latest)
	}
}

func TestDiscoveryManifestDigestMismatchFailsClosed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture binary is a POSIX shell script")
	}
	archive := tarGzWithKeel(t, []byte("#!/bin/sh\necho 'keel 9.9.9'\n"))
	asset := "keel-9.9.9-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/jixoai/keel/releases/latest.json":
			_, _ = w.Write(strictManifest(discoveryTag, asset, "", strings.Repeat("00", 32)))
		case "/jixoai/keel/releases/download/" + discoveryTag + "/" + asset:
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	target := writeTempBinary(t)
	u := New(Options{CurrentVersion: "0.1.0", ManifestURL: srv.URL + "/jixoai/keel/releases/latest",
		Home: t.TempDir(), Executable: func() (string, error) { return target, nil }})
	result, err := u.Apply(context.Background())
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("err=%v result=%+v", err, result)
	}
	if body, readErr := os.ReadFile(target); readErr != nil || string(body) != "old" {
		t.Fatalf("target was modified: %q (%v)", body, readErr)
	}
}

func TestPageTagRefs(t *testing.T) {
	page := `<html><head>` +
		`<link rel="canonical" href="/jixoai/keel/releases/tag/v1.2.3">` +
		`<meta property='og:url' content='/jixoai/keel/releases/tag/v1.2.4'>` +
		`<link rel="stylesheet" href="/style.css">` +
		`<meta name="og:url" content="/jixoai/keel/releases/tag/v1.2.5">` +
		`<meta property="og:title" content="a > b">` +
		`</head></html>`
	refs := pageTagRefs([]byte(page))
	if len(refs) != 2 {
		t.Fatalf("refs=%v want the canonical and og:url values only", refs)
	}
	if refs[0] != "/jixoai/keel/releases/tag/v1.2.3" || refs[1] != "/jixoai/keel/releases/tag/v1.2.4" {
		t.Fatalf("refs=%v", refs)
	}
}

func TestPageTagRefsUnescapesAmpersands(t *testing.T) {
	page := `<link rel="canonical" href="https://github.com/jixoai/keel/releases/tag/v1.2.3?x=1&amp;y=2">`
	refs := pageTagRefs([]byte(page))
	if len(refs) != 1 || refs[0] != "https://github.com/jixoai/keel/releases/tag/v1.2.3?x=1&y=2" {
		t.Fatalf("refs=%v", refs)
	}
	if tag, repo := releasePathTag(mustParseURL(refs[0]).Path); tag != "v1.2.3" || repo != "jixoai/keel" {
		t.Fatalf("tag=%q repo=%q", tag, repo)
	}
}

// TestDiscoveryManifestWithoutChecksumFailsClosed: a manifest that declares no
// digest and no SHA256SUMS.txt cannot install. It reports the release and says
// why instead of downloading unverified bytes.
func TestDiscoveryManifestWithoutChecksumFailsClosed(t *testing.T) {
	asset := "keel-" + discoveryVersion + "-darwin-arm64.tar.gz"
	body, err := json.Marshal(releaseManifest{
		Tag:    discoveryTag,
		Assets: []manifestAsset{{Name: asset}},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/jixoai/keel/releases/latest.json":
			_, _ = w.Write(body)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	u := New(Options{CurrentVersion: "0.1.0", GOOS: "darwin", GOARCH: "arm64", Home: t.TempDir(),
		ManifestURL: srv.URL + "/jixoai/keel/releases/latest"})
	result, err := u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Latest != discoveryVersion || !result.UpdateAvailable {
		t.Fatalf("result=%+v", result)
	}
	if result.CanInstall || result.ChecksumURL != "" || result.ChecksumSHA256 != "" {
		t.Fatalf("an unverified manifest claimed installability: %+v", result)
	}
}

// TestDiscoveryInlineMirrorApplyEndToEnd runs the full Apply through a prefix
// mirror that answers 200 inline (no redirect): discovery reads the tag from
// the page's canonical link, then the checksum file and archive both go
// through the mirror prefix.
func TestDiscoveryInlineMirrorApplyEndToEnd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture binary is a POSIX shell script")
	}
	archive := tarGzWithKeel(t, []byte("#!/bin/sh\necho 'keel 9.9.9'\n"))
	asset := "keel-9.9.9-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
	sum := sha256.Sum256(archive)
	mirror := "https://mirror.example"
	prefix := "/https://github.com/" + discoveryRepo + "/releases/"
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "mirror.example" {
			return nil, fmt.Errorf("unmirrored request: %s", req.URL)
		}
		path := req.URL.Path
		switch path {
		case prefix + "latest.json":
			resp := testResponse(req, nil)
			resp.StatusCode = http.StatusNotFound
			resp.Status = "404 Not Found"
			return resp, nil
		case prefix + "latest":
			body := []byte(inlinePage(discoveryTag, ""))
			resp := testResponse(req, body)
			resp.Header.Set("Content-Type", "text/html; charset=utf-8")
			return resp, nil
		case prefix + "download/" + discoveryTag + "/SHA256SUMS.txt":
			return testResponse(req, []byte(hex.EncodeToString(sum[:])+"  "+asset+"\n")), nil
		case prefix + "download/" + discoveryTag + "/" + asset:
			return testResponse(req, archive), nil
		default:
			return nil, fmt.Errorf("unexpected mirrored path %s", path)
		}
	})}
	target := writeTempBinary(t)
	u := New(Options{CurrentVersion: "0.1.0", ManifestURL: "https://github.com/" + discoveryRepo + "/releases/latest",
		MirrorURL: mirror, Home: t.TempDir(), Client: client,
		Executable: func() (string, error) { return target, nil }})
	result, err := u.Apply(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !result.Installed || !result.RestartRequired {
		t.Fatalf("result=%+v", result)
	}
	body, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "keel 9.9.9") {
		t.Fatalf("target=%q", body)
	}
}
