package selfupdate

// Tests for the alpha channel (issue #763): tag forms, version comparison,
// channel precedence, Atom feed discovery, prerelease skipping on stable, and
// the full apply path where the binary reports the full alpha version.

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
	"testing"
)

func TestValidAlphaTag(t *testing.T) {
	for _, tc := range []struct {
		tag  string
		want bool
	}{
		{"v0.40.0-alpha.1", true},
		{"v0.40.0-alpha.10", true},
		{"0.40.0-alpha.1", true},
		{"v1.2.3-alpha.99", true},
		{"v0.40.0-alpha.0", false},
		{"v0.40.0-alpha.01", false},
		{"v0.40.0-alpha", false},
		{"v0.40.0-alpha.", false},
		{"v0.40.0-alpha.1.2", false},
		{"v0.40.0-beta.1", false},
		{"v0.40.0-rc.1", false},
		{"v0.40.0", false},
		{"v0.40", false},
		{" v0.40.0-alpha.1", false},
		{"v0.40.0-alpha.1/x", false},
		{"", false},
	} {
		if got := validAlphaTag(tc.tag); got != tc.want {
			t.Errorf("validAlphaTag(%q)=%v want %v", tc.tag, got, tc.want)
		}
	}
	// The stable validator stays stable-only: validReleaseTag accepts no
	// prerelease, so a stable manifest cannot smuggle an alpha tag in.
	if validReleaseTag("v0.40.0-alpha.1") {
		t.Error("validReleaseTag accepted an alpha tag")
	}
	if isPrereleaseTag("0.40.0") || !isPrereleaseTag("0.40.0-alpha.1") || !isPrereleaseTag("v1.2.3-rc1") {
		t.Error("isPrereleaseTag misclassified a version")
	}
}

func TestCompareAlphaVersions(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"0.40.0-alpha.1", "0.40.0-alpha.1", 0},
		{"0.40.0-alpha.2", "0.40.0-alpha.1", 1},
		{"0.40.0-alpha.10", "0.40.0-alpha.9", 1},
		{"0.41.0-alpha.1", "0.40.0-alpha.99", 1},
		// The alpha tag from main's current version constant supersedes the
		// stable release that shares its base (0.40.0 → 0.40.0-alpha.1).
		{"0.40.0-alpha.1", "0.40.0", 1},
		{"0.40.0", "0.40.0-alpha.1", -1},
		// A stable release with a higher base is still newer than an alpha of
		// an older base: alpha does not downgrade a newer stable install.
		{"0.40.0-alpha.1", "0.41.0", -1},
		{"0.41.0", "0.40.0-alpha.1", 1},
	} {
		got, err := compareAlphaVersions(tc.a, tc.b)
		if err != nil {
			t.Fatalf("compareAlphaVersions(%q,%q): %v", tc.a, tc.b, err)
		}
		if got != tc.want {
			t.Errorf("compareAlphaVersions(%q,%q)=%d want %d", tc.a, tc.b, got, tc.want)
		}
	}
	if _, err := compareAlphaVersions("dev", "0.40.0-alpha.1"); err == nil {
		t.Error("accepted a non-numeric version")
	}
}

func TestNormalizeChannel(t *testing.T) {
	for _, tc := range []struct {
		in      string
		want    Channel
		wantErr bool
	}{
		{"", ChannelStable, false},
		{"stable", ChannelStable, false},
		{"Stable", ChannelStable, false},
		{"alpha", ChannelAlpha, false},
		{" ALPHA ", ChannelAlpha, false},
		{"beta", "", true},
		{"nightly", "", true},
	} {
		got, err := NormalizeChannel(tc.in)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Errorf("NormalizeChannel(%q)=(%q,%v) want (%q,err=%v)", tc.in, got, err, tc.want, tc.wantErr)
		}
	}
}

func TestChannelPrecedence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	t.Setenv("KEEL_UPDATE_CHANNEL", "alpha")
	if got := New(Options{CurrentVersion: "0.40.0"}).EffectiveChannel(); got != ChannelAlpha {
		t.Fatalf("env channel=%q want alpha", got)
	}
	if err := SaveSettings(home, Settings{Channel: "stable"}); err != nil {
		t.Fatal(err)
	}
	// Persisted settings beat the env alias.
	if got := New(Options{CurrentVersion: "0.40.0"}).EffectiveChannel(); got != ChannelStable {
		t.Fatalf("settings channel=%q want stable", got)
	}
	// An explicit flag beats persisted settings and env.
	if got := New(Options{CurrentVersion: "0.40.0", Channel: "alpha"}).EffectiveChannel(); got != ChannelAlpha {
		t.Fatalf("flag channel=%q want alpha", got)
	}
	// An invalid channel fails the check instead of silently staying stable.
	bad := New(Options{CurrentVersion: "0.40.0", Channel: "nightly", Home: t.TempDir(),
		ManifestURL: "https://example.com/jixoai/keel/releases/latest"})
	if _, err := bad.Check(context.Background()); err == nil || !strings.Contains(err.Error(), "invalid update channel") {
		t.Fatalf("invalid channel check err=%v", err)
	}
}

const alphaRepo = "jixoai/keel"

// alphaAtomFeed builds an Atom release feed with the given tags; every entry
// carries the canonical link GitHub writes.
func alphaAtomFeed(tags ...string) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	b.WriteString(`<feed xmlns="http://www.w3.org/2005/Atom" xmlns:media="http://search.yahoo.com/mrss/">`)
	b.WriteString(`<title>Release notes from keel</title>`)
	for _, tag := range tags {
		b.WriteString(`<entry><id>tag:github.com,2008:Repository/1/` + tag + `</id>`)
		b.WriteString(`<updated>2026-12-31T00:00:00Z</updated>`)
		b.WriteString(`<link rel="alternate" type="text/html" href="https://github.com/jixoai/keel/releases/tag/` + tag + `"/>`)
		b.WriteString(`<title>keel ` + tag + `</title>`)
		b.WriteString(`<content type="html">&lt;p&gt;notes for ` + tag + `&lt;/p&gt;</content>`)
		b.WriteString(`</entry>`)
	}
	b.WriteString(`</feed>`)
	return []byte(b.String())
}

func testAlphaServer(t *testing.T, feed []byte, assets map[string][]byte) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/jixoai/keel/releases.atom":
			w.Header().Set("Content-Type", "application/atom+xml")
			_, _ = w.Write(feed)
		default:
			if data, ok := assets[r.URL.Path]; ok {
				_, _ = w.Write(data)
				return
			}
			http.NotFound(w, r)
		}
	}))
}

func TestSelectAlphaTag(t *testing.T) {
	feed := alphaAtomFeed("v0.40.0", "v0.41.0-alpha.2", "v0.41.0-alpha.10", "v0.41.0-alpha.1", "v0.41.0-beta.1", "v0.42.0", "v0.41.0-rc.1")
	got, notes, err := selectAlphaTag(feed, alphaRepo)
	if err != nil {
		t.Fatal(err)
	}
	if got != "v0.41.0-alpha.10" {
		t.Fatalf("selected %q want v0.41.0-alpha.10 (highest alpha serial)", got)
	}
	if !strings.Contains(notes, "notes for v0.41.0-alpha.10") {
		t.Fatalf("notes=%q", notes)
	}
	// Stable and other prerelease names are ignored; an entry from another
	// repository is ignored too.
	foreign := []byte(`<feed xmlns="http://www.w3.org/2005/Atom">` +
		`<entry><link rel="alternate" href="https://github.com/other/repo/releases/tag/v0.41.0-alpha.1"/></entry>` +
		`</feed>`)
	if _, _, err := selectAlphaTag(foreign, alphaRepo); err == nil {
		t.Fatal("selected an alpha tag from another repository")
	}
	if _, _, err := selectAlphaTag(alphaAtomFeed("v0.40.0"), alphaRepo); err == nil {
		t.Fatal("found an alpha tag in a stable-only feed")
	}
	if _, _, err := selectAlphaTag([]byte("<not-xml"), alphaRepo); err == nil {
		t.Fatal("accepted an unparseable feed")
	}
}

func TestAlphaFeedFromManifest(t *testing.T) {
	feed, ok := alphaFeedFromManifest("https://github.com/jixoai/keel/releases/latest")
	if !ok || feed.FeedURL != "https://github.com/jixoai/keel/releases.atom" ||
		feed.Repo != "jixoai/keel" || feed.DownloadBase != "https://github.com/jixoai/keel/releases/download" {
		t.Fatalf("github feed=%+v ok=%v", feed, ok)
	}
	feed, ok = alphaFeedFromManifest("https://api.github.com/repos/jixoai/keel/releases/latest")
	if !ok || feed.FeedURL != "https://github.com/jixoai/keel/releases.atom" || feed.Repo != "jixoai/keel" {
		t.Fatalf("api feed=%+v ok=%v", feed, ok)
	}
	feed, ok = alphaFeedFromManifest("https://mirror.example/jixoai/keel/releases/latest")
	if !ok || feed.FeedURL != "https://mirror.example/jixoai/keel/releases.atom" || feed.DownloadBase != "https://mirror.example/jixoai/keel/releases/download" {
		t.Fatalf("mirror feed=%+v ok=%v", feed, ok)
	}
	for _, bad := range []string{"", "https://example.com/latest.json", "https://example.com/keel"} {
		if _, ok := alphaFeedFromManifest(bad); ok {
			t.Errorf("alphaFeedFromManifest(%q) accepted", bad)
		}
	}
}

func TestAlphaCheckDiscovery(t *testing.T) {
	asset := "keel-0.41.0-alpha.2-darwin-arm64.tar.gz"
	srv := testAlphaServer(t, alphaAtomFeed("v0.40.0", "v0.41.0-alpha.1", "v0.41.0-alpha.2"), map[string][]byte{
		"/jixoai/keel/releases/download/v0.41.0-alpha.2/SHA256SUMS.txt": []byte(strings.Repeat("a", 64) + "  " + asset + "\n"),
	})
	defer srv.Close()
	u := New(Options{CurrentVersion: "0.40.0", Channel: "alpha", GOOS: "darwin", GOARCH: "arm64",
		Home: t.TempDir(), ManifestURL: srv.URL + "/jixoai/keel/releases/latest"})
	result, err := u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Channel != "alpha" || !result.Prerelease {
		t.Fatalf("result=%+v", result)
	}
	if result.Latest != "0.41.0-alpha.2" || !result.UpdateAvailable || !result.CanInstall {
		t.Fatalf("result=%+v", result)
	}
	if result.AssetName != asset {
		t.Fatalf("asset=%q want %q", result.AssetName, asset)
	}
	wantURL := srv.URL + "/jixoai/keel/releases/download/v0.41.0-alpha.2/" + asset
	if result.AssetURL != wantURL {
		t.Fatalf("asset URL=%q want %q", result.AssetURL, wantURL)
	}
	if result.ChecksumURL != srv.URL+"/jixoai/keel/releases/download/v0.41.0-alpha.2/SHA256SUMS.txt" {
		t.Fatalf("checksum URL=%q", result.ChecksumURL)
	}
	if !strings.Contains(result.Notes, "notes for v0.41.0-alpha.2") {
		t.Fatalf("notes=%q", result.Notes)
	}
}

// TestStableChannelSkipsPrerelease: the stable channel never installs a
// prerelease, even when a custom manifest or API document names one: it
// reports up-to-date with Prerelease set and CanInstall false.
func TestStableChannelSkipsPrerelease(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(releaseDoc{TagName: "v0.41.0-alpha.2", Assets: []releaseAsset{
			{Name: "keel-0.41.0-alpha.2-darwin-arm64.tar.gz", BrowserDownloadURL: "https://example.com/a"},
			{Name: "SHA256SUMS.txt", BrowserDownloadURL: "https://example.com/SHA256SUMS.txt"},
		}})
	}))
	defer srv.Close()
	u := New(Options{CurrentVersion: "0.40.0", GOOS: "darwin", GOARCH: "arm64",
		Home: t.TempDir(), ManifestURL: srv.URL})
	res, err := u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.UpdateAvailable || res.CanInstall || !res.Prerelease || res.Comparison != 0 {
		t.Fatalf("stable check offered a prerelease: %+v", res)
	}
}

// TestStableChannelSkipsPrereleaseInFeed: the alpha feed lists prereleases,
// but a stable check still reads the release page (never the feed) and sees
// the stable release.
func TestStableChannelSkipsPrereleaseInFeed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/jixoai/keel/releases/latest":
			http.Redirect(w, r, "/jixoai/keel/releases/tag/v0.40.0", http.StatusFound)
		case "/jixoai/keel/releases.atom":
			t.Error("stable check fetched the alpha feed")
			_, _ = w.Write(alphaAtomFeed("v0.41.0-alpha.1"))
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()
	u := New(Options{CurrentVersion: "0.40.0", GOOS: "darwin", GOARCH: "arm64",
		Home: t.TempDir(), ManifestURL: srv.URL + "/jixoai/keel/releases/latest"})
	result, err := u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Latest != "0.40.0" || result.Prerelease || result.Channel != "stable" {
		t.Fatalf("result=%+v", result)
	}
}

// TestAlphaCheckMirrorRewritesFeedAndBuildsCanonicalURLs: with a prefix mirror
// the feed request goes through the mirror, while the asset URL is built from
// the canonical manifest (rewritten exactly once at download/checksum time).
func TestAlphaCheckMirrorRewritesFeedAndBuildsCanonicalURLs(t *testing.T) {
	asset := "keel-0.41.0-alpha.1-windows-amd64.zip"
	feed := alphaAtomFeed("v0.41.0-alpha.1")
	mirrored := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The prefix mirror receives /https://github.com/jixoai/keel/releases.atom
		mirrored[r.URL.Path]++
		if strings.Contains(r.URL.Path, "releases.atom") {
			_, _ = w.Write(feed)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	// Use the server as the mirror by setting RewriteURL target to the server
	// path: mirror prefix + logical URL becomes the request path.
	u := New(Options{CurrentVersion: "0.40.0", Channel: "alpha", GOOS: "windows", GOARCH: "amd64",
		Home: t.TempDir(), Client: srv.Client(),
		ManifestURL: "https://github.com/jixoai/keel/releases/latest", MirrorURL: srv.URL})
	// Its Host is not github.com, so RewriteURL passes the canonical URL
	// through unchanged unless the manifest host is github.com (it is: the
	// mirrored URL keeps the github.com host). Point the client at srv via a
	// transport so the request lands locally without changing the URL.
	u.client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		req2 := req.Clone(req.Context())
		req2.URL.Scheme = "http"
		req2.URL.Host = srv.Listener.Addr().String()
		return srv.Client().Transport.RoundTrip(req2)
	})}
	result, err := u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Latest != "0.41.0-alpha.1" || !result.Prerelease {
		t.Fatalf("result=%+v", result)
	}
	wantURL := "https://github.com/jixoai/keel/releases/download/v0.41.0-alpha.1/" + asset
	if result.AssetURL != wantURL {
		t.Fatalf("asset URL=%q want %q", result.AssetURL, wantURL)
	}
	if mirrored["/https://github.com/jixoai/keel/releases.atom"] == 0 {
		t.Fatalf("mirror never saw the feed; seen=%v", mirrored)
	}
}

// TestAlphaApplyVerifiesFullVersion: an alpha binary is built with the full
// vX.Y.Z-alpha.N version (main.version = tag version), so Apply accepts a
// matching binary and rejects one reporting the base or another version.
func TestAlphaApplyVerifiesFullVersion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture binary is a POSIX shell script")
	}
	// Alpha publishes darwin/arm64 and windows/amd64 only (issue #763); the
	// fixture binary is a POSIX shell script, so darwin/arm64 is the alpha
	// platform these tests exercise on every host.
	asset := "keel-0.40.0-alpha.1-darwin-arm64.tar.gz"
	archive := tarGzWithKeel(t, []byte("#!/bin/sh\necho 'keel 0.40.0-alpha.1'\n"))
	sum := sha256.Sum256(archive)
	feed := alphaAtomFeed("v0.40.0-alpha.1")
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/jixoai/keel/releases.atom":
			_, _ = w.Write(feed)
		case "/jixoai/keel/releases/download/v0.40.0-alpha.1/SHA256SUMS.txt":
			_, _ = w.Write([]byte(hex.EncodeToString(sum[:]) + "  " + asset + "\n"))
		case "/jixoai/keel/releases/download/v0.40.0-alpha.1/" + asset:
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	target := writeTempBinary(t)
	u := New(Options{CurrentVersion: "0.40.0", Channel: "alpha", GOOS: "darwin", GOARCH: "arm64",
		ManifestURL: srv.URL + "/jixoai/keel/releases/latest",
		Home:        t.TempDir(), Executable: func() (string, error) { return target, nil }})
	result, err := u.Apply(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !result.Installed || !result.Prerelease || result.Latest != "0.40.0-alpha.1" {
		t.Fatalf("result=%+v", result)
	}
	body, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "keel 0.40.0-alpha.1") {
		t.Fatalf("target=%q", body)
	}

	// A binary reporting only the base version (the old identity) is refused:
	// the release and the binary must carry the same full version.
	baseArchive := tarGzWithKeel(t, []byte("#!/bin/sh\necho 'keel 0.40.0'\n"))
	baseSum := sha256.Sum256(baseArchive)
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/jixoai/keel/releases.atom":
			_, _ = w.Write(feed)
		case "/jixoai/keel/releases/download/v0.40.0-alpha.1/SHA256SUMS.txt":
			_, _ = w.Write([]byte(hex.EncodeToString(baseSum[:]) + "  " + asset + "\n"))
		case "/jixoai/keel/releases/download/v0.40.0-alpha.1/" + asset:
			_, _ = w.Write(baseArchive)
		default:
			http.NotFound(w, r)
		}
	})
	if _, err := u.Apply(context.Background()); err == nil || !strings.Contains(err.Error(), "reports 0.40.0, release is 0.40.0-alpha.1") {
		t.Fatalf("base-version binary error=%v", err)
	}
}

func TestAlphaCheckNeedsReleasePath(t *testing.T) {
	u := New(Options{CurrentVersion: "0.40.0", Channel: "alpha", Home: t.TempDir(),
		ManifestURL: "https://example.com/latest.json"})
	if _, err := u.Check(context.Background()); err == nil || !strings.Contains(err.Error(), "alpha channel") {
		t.Fatalf("err=%v", err)
	}
}

func TestAlphaCheckFeedUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	u := New(Options{CurrentVersion: "0.40.0", Channel: "alpha", Home: t.TempDir(),
		ManifestURL: srv.URL + "/jixoai/keel/releases/latest"})
	if _, err := u.Check(context.Background()); err == nil {
		t.Fatal("missing feed did not fail the check")
	}
}

func TestAlphaFeedEntryWithNonAlphaRepoIgnored(t *testing.T) {
	feed := []byte(fmt.Sprintf(`<feed xmlns="http://www.w3.org/2005/Atom">`+
		`<entry><link rel="alternate" href="https://github.com/other/keel/releases/tag/v9.9.9-alpha.1"/></entry>`+
		`<entry><link rel="alternate" href="https://github.com/%s/releases/tag/v0.41.0-alpha.3"/></entry>`+
		`</feed>`, alphaRepo))
	tag, _, err := selectAlphaTag(feed, alphaRepo)
	if err != nil || tag != "v0.41.0-alpha.3" {
		t.Fatalf("tag=%q err=%v", tag, err)
	}
}

// TestAlphaIdentityUsesFullVersion: an alpha binary carries the full
// vX.Y.Z-alpha.N version (main.version = tag version). After installing
// alpha.1 the same feed must report up-to-date, never an endless reinstall;
// only a newer serial is an update; and a higher installed serial never
// reports a lower feed tag as an update.
func TestAlphaIdentityUsesFullVersion(t *testing.T) {
	feed := alphaAtomFeed("v0.40.0-alpha.1", "v0.40.0-alpha.2")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/jixoai/keel/releases.atom":
			_, _ = w.Write(feed)
		case "/jixoai/keel/releases/download/v0.40.0-alpha.2/SHA256SUMS.txt":
			_, _ = w.Write([]byte(strings.Repeat("a", 64) + "  keel-0.40.0-alpha.2-darwin-arm64.tar.gz\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	check := func(current string) (Result, error) {
		u := New(Options{CurrentVersion: current, Channel: "alpha", GOOS: "darwin", GOARCH: "arm64",
			Home: t.TempDir(), ManifestURL: srv.URL + "/jixoai/keel/releases/latest"})
		return u.Check(context.Background())
	}

	// Running alpha.1 with alpha.2 in the feed: the only upgrade.
	res, err := check("0.40.0-alpha.1")
	if err != nil || !res.UpdateAvailable || res.Latest != "0.40.0-alpha.2" || !res.CanInstall {
		t.Fatalf("alpha.1 current result=%+v err=%v", res, err)
	}
	// Running alpha.2 (the feed's newest): up to date, no reinstall loop.
	res, err = check("0.40.0-alpha.2")
	if err != nil || res.UpdateAvailable || res.CanInstall || res.Latest != "0.40.0-alpha.2" {
		t.Fatalf("alpha.2 current result=%+v err=%v", res, err)
	}
	// Running a newer alpha than the feed names: never a downgrade target.
	res, err = check("0.40.0-alpha.3")
	if err != nil || res.UpdateAvailable || res.Comparison >= 0 {
		t.Fatalf("alpha.3 current result=%+v err=%v", res, err)
	}
	// A newer stable install is not downgraded to an older-base alpha.
	res, err = check("0.41.0")
	if err != nil || res.UpdateAvailable || res.Comparison >= 0 {
		t.Fatalf("0.41.0 current result=%+v err=%v", res, err)
	}
}

// TestStableSwitchFromAlphaOffersStable: switching back to the stable channel
// from an alpha build of the same base offers the stable build; from the
// stable build it is up to date.
func TestStableSwitchFromAlphaOffersStable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/jixoai/keel/releases/tag/v0.40.0" {
			http.Redirect(w, r, "/manifest.json", http.StatusFound)
			return
		}
		_ = json.NewEncoder(w).Encode(releaseDoc{TagName: "v0.40.0", Assets: []releaseAsset{
			{Name: "keel-0.40.0-darwin-arm64.tar.gz", BrowserDownloadURL: "https://example.com/a"},
			{Name: "SHA256SUMS.txt", BrowserDownloadURL: "https://example.com/SHA256SUMS.txt"},
		}})
	}))
	defer srv.Close()
	fromAlpha := New(Options{CurrentVersion: "0.40.0-alpha.1", GOOS: "darwin", GOARCH: "arm64",
		Home: t.TempDir(), ManifestURL: srv.URL + "/jixoai/keel/releases/latest"})
	res, err := fromAlpha.Check(context.Background())
	if err != nil || !res.UpdateAvailable || res.Latest != "0.40.0" || res.Channel != "stable" {
		t.Fatalf("from alpha result=%+v err=%v", res, err)
	}
	fromStable := New(Options{CurrentVersion: "0.40.0", GOOS: "darwin", GOARCH: "arm64",
		Home: t.TempDir(), ManifestURL: srv.URL + "/jixoai/keel/releases/latest"})
	res, err = fromStable.Check(context.Background())
	if err != nil || res.UpdateAvailable || res.Comparison != 0 {
		t.Fatalf("from stable result=%+v err=%v", res, err)
	}
}

// TestAlphaEntryRequiresConfiguredRepo: an entry whose link names no repository
// (unrelated host, path without /releases/) or another repository is refused.
func TestAlphaEntryRequiresConfiguredRepo(t *testing.T) {
	for _, body := range []string{
		`<feed xmlns="http://www.w3.org/2005/Atom"><entry><link rel="alternate" href="https://example.com/jixoai/keel/releases/tag/v9.9.9-alpha.1"/></entry></feed>`,
		`<feed xmlns="http://www.w3.org/2005/Atom"><entry><link rel="alternate" href="https://github.com/other/repo/releases/tag/v9.9.9-alpha.1"/></entry></feed>`,
		`<feed xmlns="http://www.w3.org/2005/Atom"><entry><link rel="alternate" href="/releases/tag/v9.9.9-alpha.1"/></entry></feed>`,
	} {
		if tag, _, err := selectAlphaTag([]byte(body), "jixoai/keel"); err == nil {
			t.Fatalf("selected %q from an entry not in the configured repository: %s", tag, body)
		}
	}
}

// TestAlphaPlatformLimit: only darwin/arm64 and windows/amd64 are installable
// on the alpha lane; other platforms see the tag but never CanInstall or a
// fabricated asset URL.
func TestAlphaPlatformLimit(t *testing.T) {
	srv := testAlphaServer(t, alphaAtomFeed("v0.41.0-alpha.1"), map[string][]byte{
		"/jixoai/keel/releases/download/v0.41.0-alpha.1/SHA256SUMS.txt": []byte("x"),
	})
	defer srv.Close()
	for _, tc := range []struct {
		goos, goarch string
		canInstall   bool
	}{
		{"darwin", "arm64", true},
		{"windows", "amd64", true},
		{"linux", "amd64", false},
		{"darwin", "amd64", false},
		{"windows", "arm64", false},
	} {
		u := New(Options{CurrentVersion: "0.40.0", Channel: "alpha", GOOS: tc.goos, GOARCH: tc.goarch,
			Home: t.TempDir(), ManifestURL: srv.URL + "/jixoai/keel/releases/latest"})
		res, err := u.Check(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if res.CanInstall != tc.canInstall {
			t.Errorf("%s/%s CanInstall=%v want %v", tc.goos, tc.goarch, res.CanInstall, tc.canInstall)
		}
		if !tc.canInstall && res.AssetURL != "" {
			t.Errorf("%s/%s constructed an asset URL %q", tc.goos, tc.goarch, res.AssetURL)
		}
	}
}

// TestCorruptPersistedChannelFailsClosed: an invalid channel in update.json
// fails the check naming the channel instead of silently running as stable.
func TestCorruptPersistedChannelFailsClosed(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(SettingsPath(home), []byte(`{"channel":"nightly"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	u := New(Options{CurrentVersion: "0.40.0", Home: home, ManifestURL: "https://example.com/jixoai/keel/releases/latest"})
	if _, err := u.Check(context.Background()); err == nil || !strings.Contains(err.Error(), "invalid update channel") {
		t.Fatalf("corrupt channel check err=%v", err)
	}
}
