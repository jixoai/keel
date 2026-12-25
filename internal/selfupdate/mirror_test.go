package selfupdate

import (
	"net/url"
	"strings"
	"testing"
)

func TestRewriteURLPrefix(t *testing.T) {
	raw := "https://github.com/jixoai/keel/releases/download/v1.0.0/keel-1.0.0-darwin-arm64.tar.gz"
	cases := []struct {
		mirror string
		want   string
	}{
		{"", raw},
		{"https://gh-proxy.com", "https://gh-proxy.com/" + raw},
		{"https://gh-proxy.com/", "https://gh-proxy.com/" + raw},
		// Idempotent: an already mirrored URL is not prefixed twice.
		{"https://gh-proxy.com", "https://gh-proxy.com/" + raw},
	}
	for _, tc := range cases {
		got, err := RewriteURL(raw, tc.mirror)
		if err != nil {
			t.Fatalf("RewriteURL(%q): %v", tc.mirror, err)
		}
		if got != tc.want {
			t.Errorf("RewriteURL(%q)=%q want %q", tc.mirror, got, tc.want)
		}
	}
	again, err := RewriteURL("https://gh-proxy.com/"+raw, "https://gh-proxy.com")
	if err != nil {
		t.Fatal(err)
	}
	if again != "https://gh-proxy.com/"+raw {
		t.Fatalf("prefix applied twice: %q", again)
	}
	// A self-hosted URL is not a GitHub asset: a mirror leaves it alone.
	custom := "https://releases.example.com/keel/latest"
	if got, err := RewriteURL(custom, "https://gh-proxy.com"); err != nil || got != custom {
		t.Fatalf("custom host rewritten: %q err=%v", got, err)
	}
}

func TestRewriteURLTemplate(t *testing.T) {
	raw := "https://github.com/jixoai/keel/releases/latest"
	got, err := RewriteURL(raw, "https://mirror.example/fetch?url={url}")
	if err != nil {
		t.Fatal(err)
	}
	want := "https://mirror.example/fetch?url=" + url.QueryEscape(raw)
	if got != want {
		t.Fatalf("template=%q want %q", got, want)
	}
	if !strings.Contains(got, "https%3A%2F%2Fgithub.com") {
		t.Fatalf("template target was not URL-escaped: %q", got)
	}
}

func TestValidateUpdateURLs(t *testing.T) {
	for _, tc := range []struct {
		name     string
		manifest string
		mirror   string
		ok       bool
	}{
		{"empty defaults", "", "", true},
		{"https manifest", "https://example.com/releases/latest", "", true},
		{"loopback http manifest", "http://127.0.0.1:9000/releases", "", true},
		{"plain http manifest", "http://example.com/releases", "", false},
		{"https prefix mirror", "https://example.com/releases", "https://gh-proxy.com", true},
		{"loopback prefix mirror", "https://example.com/releases", "http://localhost:9000/", true},
		{"plain http prefix mirror", "https://example.com/releases", "http://proxy.example", false},
		{"https template mirror", "https://example.com/releases", "https://proxy.example/?url={url}", true},
		{"plain http template mirror", "https://example.com/releases", "http://proxy.example/?url={url}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateManifestURL(tc.manifest)
			if err == nil {
				err = ValidateMirrorURL(tc.mirror)
			}
			if tc.ok && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("expected a validation error")
			}
		})
	}
	if err := ValidateDownloadURL("http://example.com/keel.tar.gz"); err == nil {
		t.Fatal("accepted a non-loopback HTTP download URL")
	}
}

func TestRedactURL(t *testing.T) {
	got := redactURL("https://user:secret@example.com/keel?token=abc#frag")
	for _, secret := range []string{"user", "secret", "abc", "frag"} {
		if strings.Contains(got, secret) {
			t.Fatalf("redacted URL still carries %q: %s", secret, got)
		}
	}
	if !strings.Contains(got, "example.com/keel") {
		t.Fatalf("redacted URL lost the host/path: %s", got)
	}
}
