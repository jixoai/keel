# Proposal: keel-mirror-release-discovery

> Issue: `jixoai/keel#113` (P2, `track:release`). Base: `origin/main` @ `5c962bec`.
> Supersedes the 0.12.0 note in `site/docs/downloads.md` and
> `site/docs/{,zh/}harness/release.md` that called the self-built mirror
> manual-download only.

## Why

`#112` verified that the self-built mirror `https://gh.fde2e.tweb.xin/` serves
the release bytes correctly — its `SHA256SUMS.txt` is byte-identical to the
origin and every archive answers 200 — but `keel update` fails through it:

```
$ KEEL_DOWNLOAD_MIRROR=https://gh.fde2e.tweb.xin keel update --check
selfupdate: cannot read a release tag from https://gh.fde2e.tweb.xin/https://github.com/jixoai/keel/releases/latest
```

The root cause is discovery, not download. Discovery reads the tag only from
the release page's **302 `Location`** (`/releases/latest` →
`/releases/tag/vX.Y.Z`) or from a tag already present in the configured URL.
GitHub answers with a redirect; a prefix proxy inlines the page and answers
**200** instead, so `releaseFromURL` finds nothing and `fetchRelease` gives up.
Live check on 2026-12-16: `curl -D -` against the mirror returns
`HTTP/2 200 … x-fde2e-proxy: gh.fde2e.tweb.xin`, and the body's
`og:url` is `/jixoai/keel/releases/tag/v0.21.0`.

The issue recommends two fixes in order: a canonical JSON manifest at
`/releases/latest.json` (a fact source that avoids HTML), then a transitional
fallback that reads only the canonical/`og:url` tag from an inlined page under
strict GitHub-domain matching. Neither exists in `internal/selfupdate` today:
`fetchRelease` at `selfupdate.go:475` attempts JSON only as the whole document
(GitHub API `tag_name` shape), and `selfupdate_test.go:282` covers only the 302
case.

Impact: users in China who set the mirror cannot use `keel update` (CLI or
Settings → About) at all and must download by hand, and the docs must keep
telling them so.

## What Changes

- **Manifest-first discovery.** `.../releases/latest` gains a candidate
  `.../releases/latest.json`. When that candidate returns a JSON object with a
  `tag`, it is the canonical fact: the tag, the asset URLs (with sizes) and the
  optional SHA-256 digests come from it, and the release page is not fetched.
  The shape is strictly validated (`tag` must match `v?X.Y.Z`, asset names must
  be plain file names, digests must be 64 hex chars, unknown fields are refused)
  and a malformed manifest **fails the check naming the manifest** — it never
  degrades to the old `cannot read a release tag`.
- **Bounded asset URLs.** A manifest asset URL must pass `ValidateDownloadURL`
  and must land on a GitHub host from the existing rewrite allowlist or on the
  host that served the manifest. A manifest cannot move a download to an
  unrelated origin, and relative URLs resolve against the configured manifest
  (the pre-mirror view), not the mirrored request.
- **Manifest checksum.** When the manifest declares the selected asset's
  digest, that digest is the canonical checksum and `SHA256SUMS.txt` is not
  fetched. A manifest with neither a digest nor a `SHA256SUMS.txt` asset is
  reported as not installable rather than downloading unverified bytes.
- **Transitional 200-inline fallback.** With no manifest and no 302, the page
  body's `<link rel="canonical">` or `<meta property="og:url">` may name
  `/owner/repo/releases/tag/<tag>`. It is accepted only when the repository
  equals the configured manifest's repository, an absolute URL is on
  `github.com`/`api.github.com`, and the tag is `v?X.Y.Z`; two different tags on
  one page are refused. The fallback yields a tag only — every asset URL is
  still built from the configured manifest, so no URL from the page is fetched.
- **Unchanged paths.** The 302 path and the GitHub-hosted source behave exactly
  as before (the existing fixture now also answers 404 for `latest.json`, which
  is what a redirecting source does), and the GitHub API `tag_name` document
  still works as a custom manifest.
- **Docs.** `site/docs/downloads.md`, `site/docs/zh/downloads.md`,
  `site/docs/harness/release.md` and `site/docs/zh/harness/release.md` stop
  calling the self-built mirror manual-download only; they document the
  manifest contract for mirror operators and the inline fallback as
  transitional. `docs/RELEASE.md` gains the same contract.
  `site/docs/playground` is unaffected.

## Capabilities

### New Capabilities

(None. Discovery is part of the existing updater contract.)

### Modified Capabilities

- `app-updater`: discovery gains a manifest-first fact source and a bounded
  inline-page fallback; the mirror requirement's scenarios now include a
  200-inline mirror, and install verification accepts a manifest digest.

## Impact

- `internal/selfupdate/discovery.go` (new), `internal/selfupdate/selfupdate.go`
  (`fetchRelease`, `releaseAssetURL`, `Check`/`Apply` checksum selection,
  `releaseDoc.Digests`, `Result.ChecksumSHA256`)
- `internal/selfupdate/discovery_test.go` (new), `internal/selfupdate/selfupdate_test.go`
  (302 fixture answers 404 for the manifest candidate)
- `site/docs/downloads.md`, `site/docs/zh/downloads.md`,
  `site/docs/harness/release.md`, `site/docs/zh/harness/release.md`,
  `docs/RELEASE.md`
- Not changed: the mirror/policy code (`mirror.go`), the settings surface,
  `cmd/keel/download.go` (its release helpers are dead code today and stay
  untouched), the release workflow and its assets.
