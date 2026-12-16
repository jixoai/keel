// Release discovery: manifest, redirect, inline page.
//
// A check learns the latest tag from the first source that answers:
//
//  1. a JSON release manifest beside the release page
//     (`.../releases/latest.json`), which a mirror or a self-hosted release
//     server can serve as the canonical fact. Its shape is releaseManifest:
//     `tag` (required, `v?X.Y.Z`), optional `name`/`notes`/`body`/`html_url`,
//     `assets` (required, at least one `name` plus an optional `url`, `size`
//     and `sha256`), and an optional top-level `sha256` map from asset name to
//     digest. An asset `url` may be absolute or relative to the manifest; it
//     must pass ValidateDownloadURL and land on a GitHub host or the manifest's
//     own host.
//  2. the release page's redirect (`/releases/latest` → `/releases/tag/<tag>`),
//     which GitHub serves and proxy mirrors sometimes preserve;
//  3. the release page itself when a proxy inlines it (200, no redirect): the
//     canonical `<link rel="canonical">` or `og:url` under
//     `/owner/repo/releases/tag/<tag>`.
//
// The third source is transitional and strictly bounded. It yields a tag, never
// a URL to fetch: the repository in the canonical path MUST equal the configured
// manifest's repository, an absolute canonical URL MUST be on a GitHub host, and
// the tag MUST be `v?X.Y.Z`. Every asset URL is still built from the configured
// manifest and passes ValidateDownloadURL, so a page cannot redirect a download
// to another host. A manifest that is present but invalid fails the check; it
// never silently degrades to "cannot read a release tag".
package selfupdate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// releaseManifest is the canonical release document. Unknown fields are
// refused: the manifest is a contract, and a typo must fail a check instead of
// silently changing what the updater downloads.
type releaseManifest struct {
	Tag     string            `json:"tag"`
	Name    string            `json:"name,omitempty"`
	Notes   string            `json:"notes,omitempty"`
	Body    string            `json:"body,omitempty"`
	HTMLURL string            `json:"html_url,omitempty"`
	Assets  []manifestAsset   `json:"assets"`
	SHA256  map[string]string `json:"sha256,omitempty"`
}

type manifestAsset struct {
	Name   string `json:"name"`
	URL    string `json:"url,omitempty"`
	Size   int64  `json:"size,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
}

// latestManifestURL derives `.../releases/latest.json` from the configured
// release page. It is deliberately narrow: only the canonical latest page
// gains a candidate, so an arbitrary custom manifest keeps being requested
// exactly once.
func latestManifestURL(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", false
	}
	path := strings.TrimSuffix(u.Path, "/")
	if !strings.HasSuffix(path, "/releases/latest") {
		return "", false
	}
	u.Path = path + ".json"
	return u.String(), true
}

// releaseDocFromResponse reads one response body as, in order, a JSON release
// document, a tag URL (302 or an already-tagged manifest), or an inline GitHub
// release page. ok=false carries a reason for the caller's error message.
func (u *Updater) releaseDocFromResponse(body []byte, finalURL *url.URL) (releaseDoc, bool, string, error) {
	if doc, ok, err := u.releaseDocFromJSON(body, finalURL); err != nil || ok {
		return doc, ok, "", err
	}
	// The public release page redirects to /releases/tag/<tag>. Derive the
	// direct download base from that URL so no API token is needed. A mirror
	// may make the final URL look nothing like GitHub, so the original manifest
	// URL is also considered and is preferred for the download base.
	if tag, base, ok := releaseFromURL(finalURL); ok {
		return u.docFromTag(tag, base, finalURL), true, "", nil
	}
	if original, parseErr := url.Parse(u.manifestURL); parseErr == nil {
		if tag, base, ok := releaseFromURL(original); ok {
			return u.docFromTag(tag, base, original), true, "", nil
		}
	}
	// A proxy may inline the release page instead of redirecting. The page
	// contributes a strictly checked tag only; the download base still comes
	// from the configured manifest.
	tag, ok, reason := u.releaseTagFromPage(body)
	if !ok {
		return releaseDoc{}, false, reason, nil
	}
	return u.docFromTag(tag, "", finalURL), true, "", nil
}

// docFromTag builds a release document from a tag and an optional download
// base. The base derived from the configured manifest wins over one derived
// from a filtered final URL.
func (u *Updater) docFromTag(tag, base string, finalURL *url.URL) releaseDoc {
	if derived, ok := releaseBaseFromManifest(u.manifestURL, tag); ok {
		base = derived
	}
	doc := releaseDoc{TagName: tag, DownloadBase: base}
	doc.Repo = repoFromURL(finalURL)
	if doc.Repo == "" {
		doc.Repo = repoFromURL(mustParseURL(u.manifestURL))
	}
	return doc
}

// releaseDocFromJSON decodes the two JSON forms: a strict release manifest
// (object with a "tag") and the legacy GitHub API document ("tag_name"). A body
// that is not a JSON object, or an object carrying neither key, is not a
// document (ok=false) and falls through to the page checks.
func (u *Updater) releaseDocFromJSON(body []byte, finalURL *url.URL) (releaseDoc, bool, error) {
	var probe struct {
		Tag     json.RawMessage `json:"tag"`
		TagName string          `json:"tag_name"`
	}
	if err := json.Unmarshal(body, &probe); err != nil {
		return releaseDoc{}, false, nil
	}
	hasTag := bytes.TrimSpace(probe.Tag) != nil && !bytes.Equal(bytes.TrimSpace(probe.Tag), []byte("null"))
	if hasTag {
		// A strict release manifest: authoritative, so a validation failure is
		// returned instead of being treated as "not a document".
		doc, err := u.docFromManifest(body, finalURL)
		return doc, true, err
	}
	if strings.TrimSpace(probe.TagName) == "" {
		return releaseDoc{}, false, nil
	}
	// The GitHub API document (tag_name + assets) keeps working unchanged.
	var doc releaseDoc
	if err := json.Unmarshal(body, &doc); err != nil {
		return releaseDoc{}, false, nil
	}
	if doc.Repo == "" {
		doc.Repo = repoFromURL(finalURL)
	}
	return doc, true, nil
}

func (u *Updater) docFromManifest(body []byte, documentURL *url.URL) (releaseDoc, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var m releaseManifest
	if err := dec.Decode(&m); err != nil {
		return releaseDoc{}, fmt.Errorf("selfupdate: release manifest at %s: %w", redactURL(documentURL.String()), err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return releaseDoc{}, fmt.Errorf("selfupdate: release manifest at %s: trailing data after the document", redactURL(documentURL.String()))
	}
	return u.manifestDoc(m, documentURL)
}

// optionalDiscovery asks for a manifest candidate without following redirects.
// Absent is not an error: a 3xx, 404, another content type or a transport
// failure means "this base has no manifest", and the release page answers
// instead. A JSON object at the candidate is an attempted manifest, so it must
// validate; an invalid one fails the check rather than being skipped.
func (u *Updater) optionalDiscovery(ctx context.Context, candidate string) (releaseDoc, *url.URL, bool, error) {
	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	requestURL, err := RewriteURL(candidate, u.mirrorURL)
	if err != nil {
		return releaseDoc{}, nil, false, err
	}
	if err := ValidateDownloadURL(requestURL); err != nil {
		return releaseDoc{}, nil, false, err
	}
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, requestURL, nil)
	if err != nil {
		return releaseDoc{}, nil, false, err
	}
	req.Header.Set("User-Agent", u.userAgent())
	client := *u.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return releaseDoc{}, nil, false, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return releaseDoc{}, nil, false, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestBytes+1))
	if err != nil {
		return releaseDoc{}, nil, false, nil
	}
	if int64(len(body)) > maxManifestBytes {
		return releaseDoc{}, nil, false, fmt.Errorf("selfupdate: release manifest at %s exceeds %d bytes",
			redactURL(requestURL), maxManifestBytes)
	}
	if !jsonObjectBody(body) {
		return releaseDoc{}, nil, false, nil
	}
	// An object without a `tag` key is some other JSON document (a proxy's
	// `{"message":"Not Found"}`, for one), not an attempted manifest. An object
	// that does carry `tag` — or that is shaped like a manifest but does not
	// decode as one JSON value — is authoritative from here on.
	var probe struct {
		Tag json.RawMessage `json:"tag"`
	}
	if json.Unmarshal(body, &probe) != nil {
		// Not one JSON value: still a manifest attempt when it opens an object,
		// so the strict decode reports the malformation instead of the probe.
		return releaseDoc{}, nil, false, u.manifestShapeError(body, resp.Request.URL)
	}
	if bytes.TrimSpace(probe.Tag) == nil || bytes.Equal(bytes.TrimSpace(probe.Tag), []byte("null")) {
		return releaseDoc{}, nil, false, nil
	}
	doc, err := u.docFromManifest(body, resp.Request.URL)
	if err != nil {
		return releaseDoc{}, nil, false, err
	}
	return doc, resp.Request.URL, true, nil
}

// manifestShapeError runs a strict decode only to report why an object-shaped
// candidate is not a manifest, and returns nil when it is not object-shaped at
// all (then the candidate is simply absent).
func (u *Updater) manifestShapeError(body []byte, documentURL *url.URL) error {
	if !jsonObjectBody(body) {
		return nil
	}
	_, err := u.docFromManifest(body, documentURL)
	return err
}

// jsonObjectBody reports whether body's first non-space byte opens a JSON
// object. Anything else at a manifest candidate is another document (an
// inlined HTML page is the common one) and is not an attempted manifest.
func jsonObjectBody(body []byte) bool {
	body = bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))
	for _, b := range body {
		switch b {
		case ' ', '\t', '\r', '\n':
			continue
		}
		return b == '{'
	}
	return false
}

// manifestDoc validates a manifest strictly and converts it into the release
// document the rest of the updater consumes. Every failure names the manifest:
// a present manifest is authoritative, so an invalid one is an error, not a
// reason to guess from HTML.
func (u *Updater) manifestDoc(m releaseManifest, documentURL *url.URL) (releaseDoc, error) {
	fail := func(format string, args ...any) (releaseDoc, error) {
		return releaseDoc{}, fmt.Errorf("selfupdate: release manifest at %s: %s",
			redactURL(documentURL.String()), fmt.Sprintf(format, args...))
	}
	tag := strings.TrimSpace(m.Tag)
	if tag == "" {
		return fail("tag is empty")
	}
	if !validReleaseTag(tag) {
		return fail("tag %q is not vX.Y.Z", tag)
	}
	if len(m.Assets) == 0 {
		return fail("no assets are declared")
	}
	doc := releaseDoc{
		TagName: tag,
		Name:    m.Name,
		Notes:   m.Notes,
		Body:    m.Body,
		HTMLURL: m.HTMLURL,
		Repo:    repoFromURL(documentURL),
		Digests: map[string]string{},
	}
	if doc.Repo == "" {
		doc.Repo = repoFromURL(mustParseURL(u.manifestURL))
	}
	if base, ok := releaseBaseFromManifest(u.manifestURL, tag); ok {
		doc.DownloadBase = base
	} else if base, ok := releaseBaseFromManifest(documentURL.String(), tag); ok {
		doc.DownloadBase = base
	}
	seen := map[string]bool{}
	for _, a := range m.Assets {
		name := strings.TrimSpace(a.Name)
		if !validAssetName(name) {
			return fail("asset name %q is not a plain file name", name)
		}
		if seen[name] {
			return fail("asset %q is listed twice", name)
		}
		seen[name] = true
		if a.Size < 0 {
			return fail("asset %q has a negative size", name)
		}
		var resolved string
		if raw := strings.TrimSpace(a.URL); raw != "" {
			ref, err := url.Parse(raw)
			if err != nil {
				return fail("asset %q has an invalid url", name)
			}
			// A relative url resolves against the configured manifest, not the
			// mirrored request URL: both views must mean the same asset.
			base := mustParseURL(u.manifestURL)
			if !ref.IsAbs() && (base == nil || base.Scheme == "") {
				base = documentURL
			}
			asset := base.ResolveReference(ref)
			if err := ValidateDownloadURL(asset.String()); err != nil {
				return fail("asset %q: %v", name, err)
			}
			if !assetHostAllowed(asset, documentURL, mustParseURL(u.manifestURL)) {
				return fail("asset %q points at %s, which is neither the release host nor a GitHub host",
					name, redactURL(asset.String()))
			}
			resolved = asset.String()
		} else if doc.DownloadBase == "" {
			return fail("asset %q has no url and the manifest does not sit under /releases/", name)
		} else {
			// A manifest beside the release page may leave the download URL
			// implicit; it is then the canonical base plus this asset name.
			resolved = strings.TrimSuffix(doc.DownloadBase, "/") + "/" + name
			if err := ValidateDownloadURL(resolved); err != nil {
				return fail("asset %q: %v", name, err)
			}
		}
		digest := ""
		if a.SHA256 != "" {
			if !validSHA256Hex(a.SHA256) {
				return fail("asset %q has an invalid sha256", name)
			}
			digest = strings.ToLower(a.SHA256)
		}
		if mapped, ok := m.SHA256[name]; ok {
			if !validSHA256Hex(mapped) {
				return fail("sha256 for %q is not a hex digest", name)
			}
			mapped = strings.ToLower(mapped)
			if digest != "" && digest != mapped {
				return fail("asset %q has two different sha256 values", name)
			}
			digest = mapped
		}
		if digest != "" {
			doc.Digests[name] = digest
		}
		doc.Assets = append(doc.Assets, releaseAsset{Name: name, BrowserDownloadURL: resolved, Size: a.Size})
	}
	for name := range m.SHA256 {
		if !seen[name] {
			return fail("sha256 names %q, which is not a declared asset", name)
		}
	}
	return doc, nil
}

// assetHostAllowed bounds a manifest's asset URLs: a GitHub host from the same
// allowlist the mirror rewrite uses, or the host that served the manifest.
// A manifest cannot move a download to an unrelated origin.
func assetHostAllowed(asset, document, manifest *url.URL) bool {
	if isGitHubURL(asset.String()) {
		return true
	}
	host := strings.ToLower(asset.Hostname())
	if host == "" {
		return false
	}
	for _, ref := range []*url.URL{document, manifest} {
		if ref != nil && host == strings.ToLower(ref.Hostname()) {
			return true
		}
	}
	return false
}

// validReleaseTag reports whether tag is the strict release form v?X.Y.Z. The
// tag becomes one path segment of the download base, so a prerelease suffix,
// a slash or an escape is refused.
func validReleaseTag(tag string) bool {
	if tag == "" || strings.TrimSpace(tag) != tag {
		return false
	}
	digits := strings.TrimPrefix(tag, "v")
	parts := strings.Split(digits, ".")
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return true
}

// validAssetName accepts one file name, not a path: an asset is joined onto a
// download base, so a separator or a traversal segment must not survive.
func validAssetName(name string) bool {
	if name == "" || name == "." || name == ".." || len(name) > 255 {
		return false
	}
	return !strings.ContainsAny(name, `/\`) && name == strings.TrimSpace(name)
}

func validSHA256Hex(v string) bool {
	v = strings.TrimSpace(v)
	if len(v) != 64 {
		return false
	}
	for _, r := range v {
		switch {
		case r >= '0' && r <= '9':
		case r >= 'a' && r <= 'f':
		case r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}

// releaseTagFromPage reads only the canonical page identity out of an inlined
// release page, and only when it is unambiguous and inside the configured
// repository.
func (u *Updater) releaseTagFromPage(body []byte) (tag string, ok bool, reason string) {
	wantRepo := repoFromURL(mustParseURL(u.manifestURL))
	tags := map[string]bool{}
	reasons := []string{}
	for _, ref := range pageTagRefs(body) {
		tag, reason := releaseTagRef(ref, wantRepo)
		if tag == "" {
			if reason != "" {
				reasons = append(reasons, reason)
			}
			continue
		}
		tags[tag] = true
	}
	switch len(tags) {
	case 1:
		for tag := range tags {
			return tag, true, ""
		}
	case 0:
		if len(reasons) > 0 {
			return "", false, strings.Join(uniqueStrings(reasons), "; ")
		}
		return "", false, "no /releases/tag/<vX.Y.Z> canonical link or og:url"
	default:
		return "", false, "the page advertises more than one release tag"
	}
	return "", false, ""
}

// releaseTagRef validates one canonical reference. Relative-path references are
// handled as a GitHub page path (no host is taken from the page); absolute
// references must be on a release-page host (github.com or api.github.com), the
// same predicate the notes endpoint uses.
func releaseTagRef(ref, wantRepo string) (tag, reason string) {
	ref = strings.TrimSpace(ref)
	switch {
	case strings.HasPrefix(ref, "/") && !strings.HasPrefix(ref, "//"):
		tag, repo := releasePathTag(ref)
		return checkedPageTag(tag, repo, wantRepo)
	case strings.HasPrefix(ref, "https://"):
		parsed, err := url.Parse(ref)
		if err != nil || parsed.Host == "" {
			return "", "the canonical URL is invalid"
		}
		// The page allowlist is the release-page predicate, not the wider
		// rewrite set: only github.com (and its API) serves a release page.
		if !isGitHubHost(parsed) {
			return "", fmt.Sprintf("canonical URL host %q is not a GitHub host", parsed.Hostname())
		}
		tag, repo := releasePathTag(parsed.Path)
		return checkedPageTag(tag, repo, wantRepo)
	default:
		return "", "the canonical reference is neither an absolute GitHub URL nor an absolute path"
	}
}

func checkedPageTag(tag, repo, wantRepo string) (string, string) {
	if tag == "" {
		return "", "the canonical path carries no single /releases/tag/<tag> segment"
	}
	if !validReleaseTag(tag) {
		return "", fmt.Sprintf("canonical tag %q is not vX.Y.Z", tag)
	}
	if repo == "" {
		return "", "the canonical path does not name a repository"
	}
	if wantRepo != "" && repo != wantRepo {
		return "", fmt.Sprintf("canonical repository %q is not the configured %q", repo, wantRepo)
	}
	if wantRepo == "" {
		return "", "the configured manifest does not name a repository to match"
	}
	return tag, ""
}

// releasePathTag extracts the tag and repository from /owner/repo/releases/tag/<tag>.
func releasePathTag(p string) (tag, repo string) {
	const marker = "/releases/tag/"
	i := strings.Index(p, marker)
	if i < 0 {
		return "", ""
	}
	tag = strings.TrimSuffix(p[i+len(marker):], "/")
	if tag == "" || strings.Contains(tag, "/") {
		return "", ""
	}
	repo = repoFromURL(&url.URL{Path: strings.TrimSuffix(p[:i], "/") + "/releases/latest"})
	return tag, repo
}

// pageTagRefs collects the og:url and <link rel="canonical"> values from the
// page head. The scan is deliberately minimal: it reads start tags only, and
// every value is validated by releaseTagRef before it is used.
func pageTagRefs(body []byte) []string {
	refs := make([]string, 0, 4)
	// Only the head carries these tags; bounding the scan keeps a hostile or
	// oversized body from costing a full parse for values that cannot matter.
	if head := bytes.Index(bytes.ToLower(body), []byte("</head")); head >= 0 {
		body = body[:head]
	}
	for i := 0; i < len(body); i++ {
		if body[i] != '<' {
			continue
		}
		name, attrs, ok := scanStartTag(body[i:])
		if !ok {
			continue
		}
		switch name {
		case "meta":
			if strings.EqualFold(attrs["property"], "og:url") && attrs["content"] != "" {
				refs = append(refs, attrs["content"])
			}
		case "link":
			if hasRelToken(attrs["rel"], "canonical") && attrs["href"] != "" {
				refs = append(refs, attrs["href"])
			}
		}
	}
	return refs
}

func hasRelToken(rel, want string) bool {
	for _, field := range strings.Fields(rel) {
		if strings.EqualFold(field, want) {
			return true
		}
	}
	return false
}

// scanStartTag parses the attributes of one start tag. It is not an HTML
// parser, but it is quote-aware, so a '>' inside an attribute does not split
// the tag.
func scanStartTag(b []byte) (string, map[string]string, bool) {
	if len(b) < 2 || b[0] != '<' {
		return "", nil, false
	}
	i := 1
	for i < len(b) && isHTMLSpace(b[i]) {
		i++
	}
	if i < len(b) && (b[i] == '/' || b[i] == '!' || b[i] == '?') {
		return "", nil, false
	}
	start := i
	for i < len(b) && !isHTMLSpace(b[i]) && b[i] != '>' && b[i] != '/' {
		i++
	}
	name := strings.ToLower(string(b[start:i]))
	attrs := map[string]string{}
	for i < len(b) {
		for i < len(b) && isHTMLSpace(b[i]) {
			i++
		}
		if i >= len(b) {
			return "", nil, false
		}
		if b[i] == '>' {
			return name, attrs, true
		}
		if b[i] == '/' {
			i++
			continue
		}
		attrStart := i
		for i < len(b) && !isHTMLSpace(b[i]) && b[i] != '=' && b[i] != '>' {
			i++
		}
		attrName := strings.ToLower(string(b[attrStart:i]))
		for i < len(b) && isHTMLSpace(b[i]) {
			i++
		}
		if i >= len(b) {
			return "", nil, false
		}
		if b[i] != '=' {
			attrs[attrName] = ""
			continue
		}
		i++
		for i < len(b) && isHTMLSpace(b[i]) {
			i++
		}
		if i >= len(b) {
			return "", nil, false
		}
		var value string
		if b[i] == '"' || b[i] == '\'' {
			quote := b[i]
			i++
			valueStart := i
			for i < len(b) && b[i] != quote {
				i++
			}
			if i >= len(b) {
				return "", nil, false
			}
			value = string(b[valueStart:i])
			i++
		} else {
			valueStart := i
			for i < len(b) && !isHTMLSpace(b[i]) && b[i] != '>' {
				i++
			}
			value = string(b[valueStart:i])
		}
		attrs[attrName] = html.UnescapeString(value)
	}
	return "", nil, false
}

func isHTMLSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
