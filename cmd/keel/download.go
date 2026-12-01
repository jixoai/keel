// Shared release download plumbing for `keel update` and the on-demand
// PostgreSQL runtime. Both follow the same trust model: HTTPS plus a SHA-256
// from the same release's SHA256SUMS.txt. The checksum detects a truncated or
// corrupted download, not a compromised release account; signed manifests can
// be added later without changing either caller.
//
// Every GitHub URL goes through rewriteDownloadURL, so one setting
// (KEEL_DOWNLOAD_MIRROR or KEEL_GH_PROXY) serves both the updater and the
// runtime download instead of two subtly different rewrite paths.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jixoai/keel/internal/selfupdate"
)

const keelRepoURL = "https://github.com/jixoai/keel"

// defaultUpdateManifest is the public release page, not the GitHub API: the
// API allows only 60 unauthenticated requests per IP per hour, which breaks
// updates for users behind shared NAT. The page redirects to the tag page; the
// command reads the tag from that redirect and downloads assets directly.
const defaultUpdateManifest = keelRepoURL + "/releases/latest"

// downloadMirror is an optional prefix or template for GitHub download URLs.
// Accepted forms:
//
//	KEEL_DOWNLOAD_MIRROR=https://ghproxy.example/   -> prefix + canonical URL
//	KEEL_DOWNLOAD_MIRROR=https://mirror.example/{url} -> template
//
// KEEL_GH_PROXY is accepted as an alias for the same value.
func downloadMirror() string {
	for _, name := range []string{"KEEL_UPDATE_MIRROR", "KEEL_DOWNLOAD_MIRROR", "KEEL_GH_PROXY"} {
		if mirror := strings.TrimSpace(os.Getenv(name)); mirror != "" {
			return mirror
		}
	}
	return ""
}

// rewriteDownloadURL applies the configured mirror only to GitHub hosts. Local
// mirrors and httptest servers are left alone, and an unset mirror is a no-op.
func rewriteDownloadURL(raw string) string {
	mirror := downloadMirror()
	if mirror == "" {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || !isGitHubHost(u.Hostname()) {
		return raw
	}
	rewritten, err := selfupdate.RewriteURL(raw, mirror)
	if err != nil {
		return raw
	}
	return rewritten
}

func isGitHubHost(host string) bool {
	switch strings.ToLower(host) {
	case "github.com", "api.github.com", "codeload.github.com",
		"objects.githubusercontent.com", "raw.githubusercontent.com":
		return true
	default:
		return false
	}
}

func releaseDownloadBase(tag string) string {
	return strings.TrimRight(keelRepoURL, "/") + "/releases/download/" + tag
}

func releaseAssetURLFor(tag, name string) string {
	return releaseDownloadBase(tag) + "/" + name
}

type releaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type releaseDoc struct {
	TagName      string         `json:"tag_name"`
	Assets       []releaseAsset `json:"assets"`
	DownloadBase string         `json:"-"`
}

func fetchRelease(manifest string) (releaseDoc, error) {
	resp, body, err := httpGet(manifest)
	if err != nil {
		return releaseDoc{}, fmt.Errorf("fetch release: %w", err)
	}
	var doc releaseDoc
	if json.Unmarshal(body, &doc) == nil && strings.TrimSpace(doc.TagName) != "" {
		return doc, nil
	}
	// The public release page redirects to /releases/tag/<tag>. Derive the
	// direct download base from that URL so no API token is needed.
	tag, base, ok := releaseFromURL(resp.Request.URL)
	if !ok {
		return releaseDoc{}, fmt.Errorf("cannot read a release tag from %s", resp.Request.URL)
	}
	doc.TagName = tag
	doc.DownloadBase = base
	return doc, nil
}

func releaseFromURL(u *url.URL) (tag, base string, ok bool) {
	const marker = "/releases/tag/"
	i := strings.Index(u.Path, marker)
	if i < 0 {
		return "", "", false
	}
	tag = strings.TrimSuffix(strings.TrimPrefix(u.Path[i:], marker), "/")
	if tag == "" {
		return "", "", false
	}
	base = u.Scheme + "://" + u.Host + strings.TrimSuffix(u.Path[:i], "/") + "/releases/download/" + tag
	return tag, base, true
}

func releaseAssetURL(doc releaseDoc, name string) (string, bool) {
	if asset, ok := assetByName(doc, name); ok {
		return asset.BrowserDownloadURL, true
	}
	if doc.DownloadBase != "" {
		return strings.TrimSuffix(doc.DownloadBase, "/") + "/" + name, true
	}
	return "", false
}

func httpGet(rawURL string) (*http.Response, []byte, error) {
	target := rewriteDownloadURL(rawURL)
	if err := selfupdate.ValidateDownloadURL(target); err != nil {
		return nil, nil, err
	}
	client := &http.Client{Timeout: 15 * time.Minute}
	req, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", "keel/"+version)
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, fmt.Errorf("%s: %s", rawURL, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512<<20))
	if err != nil {
		return nil, nil, err
	}
	return resp, body, nil
}

func fetch(url string) ([]byte, error) {
	_, body, err := httpGet(url)
	return body, err
}

// downloadToFile streams a URL to dst and bounds the body. The updater keeps
// its in-memory archive path for now; this is the helper the runtime download
// uses and the one an updater rewrite can adopt without re-reading 100 MiB in
// RAM.
func downloadToFile(rawURL, dst string, maxBytes int64) (int64, error) {
	target := rewriteDownloadURL(rawURL)
	if err := selfupdate.ValidateDownloadURL(target); err != nil {
		return 0, err
	}
	client := &http.Client{Timeout: 30 * time.Minute}
	req, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "keel/"+version)
	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, fmt.Errorf("%s: %s", rawURL, resp.Status)
	}
	if resp.ContentLength > maxBytes {
		return 0, fmt.Errorf("%s: content length %d exceeds the %d-byte limit", rawURL, resp.ContentLength, maxBytes)
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	n, copyErr := io.Copy(out, io.LimitReader(resp.Body, maxBytes+1))
	if copyErr == nil && n > maxBytes {
		copyErr = fmt.Errorf("%s: body exceeds the %d-byte limit", rawURL, maxBytes)
	}
	if copyErr == nil {
		copyErr = out.Sync()
	}
	closeErr := out.Close()
	if copyErr != nil {
		return n, copyErr
	}
	if closeErr != nil {
		return n, closeErr
	}
	return n, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func assetByName(doc releaseDoc, name string) (releaseAsset, bool) {
	for _, asset := range doc.Assets {
		if asset.Name == name {
			return asset, true
		}
	}
	return releaseAsset{}, false
}

func checksumFor(sums, name string) (string, error) {
	for _, line := range strings.Split(sums, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		file := strings.TrimPrefix(fields[1], "*")
		if file == name {
			if len(fields[0]) != sha256.Size*2 {
				return "", fmt.Errorf("invalid checksum for %s", name)
			}
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("SHA256SUMS.txt has no entry for %s", name)
}
