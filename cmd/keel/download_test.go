package main

import (
	"net/url"
	"strings"
	"testing"
)

func TestRewriteDownloadURL(t *testing.T) {
	t.Setenv("KEEL_UPDATE_MIRROR", "")
	t.Setenv("KEEL_DOWNLOAD_MIRROR", "")
	t.Setenv("KEEL_GH_PROXY", "")
	canonical := "https://github.com/jixoai/keel/releases/download/v0.7.1/keel-pg-18.7.0-darwin-arm64.txz"
	if got := rewriteDownloadURL(canonical); got != canonical {
		t.Fatalf("no mirror changed %q to %q", canonical, got)
	}

	t.Setenv("KEEL_DOWNLOAD_MIRROR", "https://ghproxy.example/")
	want := "https://ghproxy.example/" + canonical
	if got := rewriteDownloadURL(canonical); got != want {
		t.Fatalf("prefix mirror = %q; want %q", got, want)
	}
	if got := rewriteDownloadURL("https://example.com/asset"); got != "https://example.com/asset" {
		t.Fatalf("non-GitHub URL rewritten to %q", got)
	}

	t.Setenv("KEEL_DOWNLOAD_MIRROR", "https://mirror.example/fetch?url={url}")
	want = "https://mirror.example/fetch?url=" + url.QueryEscape(canonical)
	if got := rewriteDownloadURL(canonical); got != want {
		t.Fatalf("template mirror = %q; want %q", got, want)
	}

	t.Setenv("KEEL_DOWNLOAD_MIRROR", "")
	t.Setenv("KEEL_GH_PROXY", "https://proxy.example")
	want = "https://proxy.example/" + canonical
	if got := rewriteDownloadURL(canonical); got != want {
		t.Fatalf("KEEL_GH_PROXY = %q; want %q", got, want)
	}
}

func TestReleaseAssetURLFor(t *testing.T) {
	got := releaseAssetURLFor("v1.2.3", "SHA256SUMS.txt")
	want := "https://github.com/jixoai/keel/releases/download/v1.2.3/SHA256SUMS.txt"
	if got != want {
		t.Fatalf("url=%q want %q", got, want)
	}
	if !strings.HasPrefix(releaseDownloadBase("v1.2.3"), "https://github.com/jixoai/keel/releases/download/") {
		t.Fatal("unexpected release download base")
	}
}

func TestChecksumForRejectsShortHash(t *testing.T) {
	if _, err := checksumFor("deadbeef  keel.tar.gz\n", "keel.tar.gz"); err == nil {
		t.Fatal("accepted a non-SHA256 checksum")
	}
}
