// Mirror and URL policy for self-update.
//
// A release can be fetched through an acceleration mirror. Two forms are
// supported and both rewrite the manifest request and every asset request the
// same way:
//
//   - a prefix ("https://gh-proxy.com"): the original URL is appended, which is
//     the gh-proxy convention;
//   - a template containing {url}: the original URL is URL-escaped and
//     substituted, for mirrors that take the target as a query parameter.
//
// Plain HTTP is only accepted for loopback hosts (tests and a local release
// server). Everything else must be HTTPS, because the checksum travels with
// the asset and an on-path attacker could replace both.
package selfupdate

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

// RewriteURL applies a configured mirror to one URL. An empty mirror returns
// the URL unchanged, and only GitHub hosts are rewritten: a self-hosted
// manifest or release server passes through unchanged, matching the thin
// runtime downloader (KEEL_DOWNLOAD_MIRROR / KEEL_GH_PROXY). A prefix mirror is
// idempotent: a URL that already starts with the prefix is not prefixed twice.
// A template's {url} is URL-escaped (`url.QueryEscape`).
func RewriteURL(raw, mirror string) (string, error) {
	raw = strings.TrimSpace(raw)
	mirror = strings.TrimSpace(mirror)
	if raw == "" {
		return "", errors.New("selfupdate: empty URL")
	}
	if mirror == "" || !isGitHubURL(raw) {
		return raw, nil
	}
	if strings.Contains(mirror, "{url}") {
		return strings.ReplaceAll(mirror, "{url}", url.QueryEscape(raw)), nil
	}
	prefix := strings.TrimRight(mirror, "/")
	if raw == prefix || strings.HasPrefix(raw, prefix+"/") {
		return raw, nil
	}
	return prefix + "/" + raw, nil
}

// isGitHubURL reports the hosts a GitHub acceleration mirror can proxy. It is
// the same host set the thin PostgreSQL downloader uses, so both surfaces
// treat a mirror identically.
func isGitHubURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "github.com", "api.github.com", "codeload.github.com",
		"objects.githubusercontent.com", "raw.githubusercontent.com":
		return true
	default:
		return false
	}
}

// ValidateManifestURL accepts an empty value (the default manifest) or an
// absolute HTTPS URL. Loopback HTTP is allowed so a local release server and
// tests can work without TLS.
func ValidateManifestURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	return validateBaseURL(raw)
}

// ValidateMirrorURL accepts an empty value or a mirror prefix/template that
// resolves to an absolute HTTPS URL. A template is probed with a harmless
// HTTPS URL; the escaped target is never logged.
func ValidateMirrorURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	probe := raw
	if strings.Contains(raw, "{url}") {
		probe = strings.ReplaceAll(raw, "{url}", url.QueryEscape("https://example.com/keel"))
	}
	return validateBaseURL(probe)
}

// ValidateDownloadURL is the request-time check for a rewritten URL. It
// refuses plain HTTP except loopback.
func ValidateDownloadURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return errors.New("selfupdate: empty URL")
	}
	return validateBaseURL(raw)
}

func validateBaseURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("selfupdate: invalid update URL %s", redactURL(raw))
	}
	if u.Scheme == "" || u.Host == "" {
		return fmt.Errorf("selfupdate: update URL must be absolute: %s", redactURL(raw))
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if isLoopbackHost(u.Hostname()) {
			return nil
		}
	}
	return fmt.Errorf("selfupdate: update URL must use HTTPS except loopback: %s", redactURL(raw))
}

func isLoopbackHost(host string) bool {
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// redactURL keeps enough of a URL for an operator to identify the failing
// request without echoing credentials or query tokens into a log or an API
// error.
func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "<invalid-url>"
	}
	u.User = nil
	if u.RawQuery != "" {
		u.RawQuery = "redacted"
	}
	u.Fragment = ""
	if u.String() == "" {
		return "<empty-url>"
	}
	return u.String()
}
