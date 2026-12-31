// Alpha channel discovery.
//
// The stable channel reads GitHub's /releases/latest, which never returns a
// prerelease. The alpha channel instead reads the repository's Atom release
// feed (`<repo>/releases.atom`): GitHub serves it without a token and without
// the API's 60-requests-per-IP-per-hour limit, and its entries include
// prereleases (verified against pnpm/electron feeds). Only tags of the form
// vX.Y.Z-alpha.N inside the configured repository are considered; the highest
// serial wins.
//
// The feed supplies the tag (and, for that entry, the release body as notes).
// Asset and checksum URLs are constructed from the configured release prefix
// (`<prefix>/releases/download/<tag>/<asset>`), the same way the 302 discovery
// path builds them, so a mirror is applied exactly once and no URL from the
// feed is ever downloaded.
package selfupdate

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"net/url"
	"strings"
)

type atomFeed struct {
	Entries []atomEntry `xml:"entry"`
}

type atomEntry struct {
	ID      string     `xml:"id"`
	Title   string     `xml:"title"`
	Updated string     `xml:"updated"`
	Content string     `xml:"content"`
	Links   []atomLink `xml:"link"`
}

type atomLink struct {
	Rel  string `xml:"rel,attr"`
	Href string `xml:"href,attr"`
	Type string `xml:"type,attr"`
}

// alphaFeed describes where the alpha channel discovers tags.
type alphaFeed struct {
	// FeedURL is the Atom feed (before mirror rewriting).
	FeedURL string
	// Repo is "owner/repo"; every accepted tag must be in this repository.
	Repo string
	// DownloadBase is the canonical `<prefix>/releases/download` base (before
	// the tag is appended) used for asset and checksum URLs.
	DownloadBase string
}

// alphaFeedFromManifest derives the alpha feed from the configured manifest.
// It accepts a GitHub release page (the default), a mirror that keeps the
// `/owner/repo/releases/` path, or the GitHub API releases endpoint. Anything
// without a repository and release prefix is refused: the alpha channel will
// not guess a feed from an unrelated host.
func alphaFeedFromManifest(manifest string) (alphaFeed, bool) {
	raw := strings.TrimSpace(manifest)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return alphaFeed{}, false
	}
	path := strings.TrimSuffix(u.Path, "/")
	// GitHub API form: https://api.github.com/repos/<owner>/<repo>/releases...
	if strings.EqualFold(u.Hostname(), "api.github.com") {
		const apiMarker = "/repos/"
		if i := strings.Index(path, apiMarker); i >= 0 {
			rest := strings.Trim(path[i+len(apiMarker):], "/")
			parts := strings.Split(rest, "/")
			if len(parts) >= 3 && parts[2] == "releases" {
				repo := parts[0] + "/" + parts[1]
				return alphaFeed{
					FeedURL:      "https://github.com/" + repo + "/releases.atom",
					Repo:         repo,
					DownloadBase: "https://github.com/" + repo + "/releases/download",
				}, true
			}
		}
		return alphaFeed{}, false
	}
	const marker = "/releases/"
	i := strings.Index(path, marker)
	if i < 0 {
		return alphaFeed{}, false
	}
	prefix := strings.TrimSuffix(path[:i], "/")
	// prefix must be /owner/repo (two segments).
	segments := strings.Split(strings.Trim(prefix, "/"), "/")
	if len(segments) < 2 {
		return alphaFeed{}, false
	}
	repo := segments[len(segments)-2] + "/" + segments[len(segments)-1]
	base := u.Scheme + "://" + u.Host + prefix
	return alphaFeed{
		FeedURL:      base + "/releases.atom",
		Repo:         repo,
		DownloadBase: base + "/releases/download",
	}, true
}

// selectAlphaTag parses the Atom feed and returns the newest vX.Y.Z-alpha.N tag
// in the configured repository. Other entries (stable releases, other repos,
// other tag shapes) are ignored; an entry whose canonical link names another
// repository is ignored, not trusted.
func selectAlphaTag(body []byte, repo string) (tag, notes string, err error) {
	var feed atomFeed
	dec := xml.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(&feed); err != nil {
		return "", "", fmt.Errorf("selfupdate: cannot parse the alpha release feed: %v", err)
	}
	best := ""
	bestNotes := ""
	for _, entry := range feed.Entries {
		entryTag, ok := alphaEntryTag(entry, repo)
		if !ok {
			continue
		}
		if best == "" {
			best, bestNotes = entryTag, entry.Content
			continue
		}
		cmp, cmpErr := compareAlphaVersions(entryTag, best)
		if cmpErr != nil {
			continue
		}
		if cmp > 0 {
			best, bestNotes = entryTag, entry.Content
		}
	}
	if best == "" {
		return "", "", errors.New("selfupdate: no vX.Y.Z-alpha.N release found in the alpha release feed")
	}
	return best, bestNotes, nil
}

// alphaEntryTag returns one entry's alpha tag when its alternate link points
// at /<repo>/releases/tag/<vX.Y.Z-alpha.N>.
func alphaEntryTag(entry atomEntry, wantRepo string) (string, bool) {
	for _, link := range entry.Links {
		if link.Rel != "" && link.Rel != "alternate" {
			continue
		}
		parsed, err := url.Parse(strings.TrimSpace(link.Href))
		if err != nil || parsed.Host == "" {
			continue
		}
		tag, _, ok := releaseFromURL(parsed)
		if !ok {
			continue
		}
		if repo := repoFromURL(parsed); repo != "" && repo != wantRepo {
			continue
		}
		if !validAlphaTag(tag) {
			continue
		}
		return tag, true
	}
	return "", false
}

// plainNotes turns the Atom entry's HTML body into bounded plain text: block
// tags become line breaks, inline tags are dropped, and entities are
// unescaped. It is deliberately minimal — notes are display text, not HTML.
func plainNotes(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	s := raw
	for _, block := range []string{"</p>", "</li>", "</h1>", "</h2>", "</h3>", "<br>", "<br/>", "<br />", "</ul>", "</ol>"} {
		s = strings.ReplaceAll(s, block, "\n")
	}
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch r {
		case '<':
			inTag = true
		case '>':
			inTag = false
		default:
			if !inTag {
				b.WriteRune(r)
			}
		}
	}
	lines := strings.Split(html.UnescapeString(b.String()), "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			kept = append(kept, line)
		}
	}
	notes := strings.Join(kept, "\n")
	if len(notes) > maxNotesBytes {
		notes = strings.ToValidUTF8(notes[:maxNotesBytes], "") + "\n…"
	}
	return notes
}

// checkAlpha performs an alpha-channel discovery and fills result.
func (u *Updater) checkAlpha(ctx context.Context, result Result) (Result, error) {
	feed, ok := alphaFeedFromManifest(u.manifestURL)
	if !ok {
		return result, fmt.Errorf("selfupdate: alpha channel needs a release page or manifest under a /<owner>/<repo>/releases/ path: %s", redactURL(u.manifestURL))
	}
	body, err := u.getBytes(ctx, feed.FeedURL, maxManifestBytes)
	if err != nil {
		return result, fmt.Errorf("selfupdate: fetch alpha release feed: %w", err)
	}
	tag, feedNotes, err := selectAlphaTag(body, feed.Repo)
	if err != nil {
		return result, err
	}
	result.Latest = strings.TrimPrefix(tag, "v")
	result.Prerelease = true
	result.Channel = string(ChannelAlpha)

	// The feed contributes the tag and notes only; the download base comes
	// from the configured release prefix, never from feed URLs. The entry
	// content is the release body (HTML); it is rendered to plain text and
	// no release API call is made (no token, no 60/h API limit).
	doc := releaseDoc{TagName: tag, DownloadBase: feed.DownloadBase + "/" + tag, Repo: feed.Repo}
	if notes := plainNotes(feedNotes); notes != "" {
		result.Notes = notes
	} else {
		result.Notes = u.releaseNotes(ctx, doc, mustParseURL(feed.FeedURL))
	}

	comparison, err := compareAlphaVersions(result.Latest, u.opts.CurrentVersion)
	if err != nil {
		return result, err
	}
	result.Comparison = comparison
	if comparison < 0 {
		return result, nil
	}
	result.UpdateAvailable = comparison > 0 || u.opts.Force
	fillReleaseResult(&result, doc, u)
	return result, nil
}
