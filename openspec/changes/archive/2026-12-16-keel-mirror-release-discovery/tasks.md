# Tasks: keel-mirror-release-discovery

> Issue: jixoai/keel#113. Base: `origin/main` @ `5c962bec`.
> Gate: `go test ./internal/selfupdate/... -count=1`, `go vet ./...`,
> `gofmt -l`, `go build ./...`, plus the mutation check recorded in 3.

## 1. Manifest-first discovery

- [x] 1.1 `internal/selfupdate/discovery.go`: `releaseManifest` shape (`tag`,
      optional `name`/`notes`/`body`/`html_url`, `assets[]` with
      `name`/`url`/`size`/`sha256`, optional top-level `sha256` map) and
      `latestManifestURL`, which derives only the canonical page's `.json`
      sibling (`/releases/latest` → `/releases/latest.json`).
- [x] 1.2 `optionalDiscovery`: asks the candidate without following redirects;
      404/HTML/3xx/transport failure means "no manifest" and leaves discovery
      to the page; a JSON object carrying `tag` is an attempted manifest and is
      validated, so an invalid one fails the check.
- [x] 1.3 `manifestDoc`: strict validation — `tag` matches `v?X.Y.Z`, at least
      one asset, plain file names only, no duplicate names, 64-hex digests, a
      `sha256` map entry must name a declared asset, one digest per asset,
      unknown fields refused (`DisallowUnknownFields`), trailing data refused.
      Every failure names the manifest (`selfupdate: release manifest at …`).
- [x] 1.4 Asset URLs: absolute or relative (resolved against the configured
      manifest), must pass `ValidateDownloadURL`, and must be on a GitHub host
      from the mirror rewrite allowlist or the manifest's own host
      (`assetHostAllowed`). No URL from a page or an unrelated host is fetched.
- [x] 1.5 Checksums: `releaseDoc.Digests` carries manifest digests;
      `Result.ChecksumSHA256` beats `ChecksumURL`; `Apply` verifies the declared
      digest without fetching `SHA256SUMS.txt`. A manifest with neither is
      reported not installable (`CanInstall=false`), not downloaded unverified.
      `releaseAssetURL` never fabricates a `SHA256SUMS.txt` URL for a strict
      manifest that did not declare one.

## 2. Transitional 200-inline fallback

- [x] 2.1 `releaseTagFromPage` / `pageTagRefs` / `scanStartTag`: read only
      `<link rel="canonical">` and `<meta property="og:url">` from the page head,
      quote-aware, bounded to `</head>`, entities unescaped.
- [x] 2.2 `releaseTagRef` / `checkedPageTag`: relative paths are treated as
      GitHub page paths (no host is taken from the page); absolute values must
      be `https` on `github.com`/`api.github.com` (`isGitHubHost`); the
      repository MUST equal the configured manifest's repository; the tag MUST
      match `v?X.Y.Z`; two different tags on one page are refused; the failure
      names the reason instead of the old bare `cannot read a release tag`.
- [x] 2.3 The fallback yields a tag only; `docFromTag` builds the download base
      from the configured manifest, so the mirror is applied exactly once.

## 3. Tests (fail without the fix)

- [x] 3.1 `discovery_test.go`:
      `TestLatestManifestURLCandidate`, `TestValidReleaseTag`,
      `TestDiscoveryManifestFirst`, `TestDiscoveryManifestApplyEndToEnd`
      (digest verifies, no `SHA256SUMS.txt` request),
      `TestDiscoveryManifestMalformed` (14 shapes, each fails naming the manifest
      and never the page error), `TestDiscoveryManifestTakesPrecedenceOverPage`,
      `TestDiscoveryManifestAssetURLPrecedence`,
      `TestDiscoveryManifestWithoutChecksumFailsClosed`,
      `TestDiscoveryManifestDigestMismatchFailsClosed`,
      `TestDiscoveryManifestUnavailableFallsBack` (404/HTML/302/500),
      `TestDiscoveryNetworkUnavailableIsSilent`.
- [x] 3.2 Inline-page cases: `TestDiscoveryInlinePage`,
      `TestDiscoveryInlinePageRejected` (other repository, other host,
      prerelease tag, no tag segment, two tags, protocol-relative, no tags),
      `TestDiscoveryOgdURL` (relative, absolute, canonical with query),
      `TestDiscoveryInlinePageBehindMirror` (prefix mirror, full-URL path),
      `TestPageTagRefs`, `TestPageTagRefsUnescapesAmpersands`.
- [x] 3.3 302 preserved: `TestCheckReleasePage` now also answers 404 for
      `latest.json` and asserts the probe ran exactly once; the tag page is hit
      once.
- [x] 3.4 Mutation check, each deletion restored before the next run:
      - inline fallback disabled → `TestDiscoveryInlinePage`, `TestDiscoveryOgdURL` red
      - manifest probe disabled → `TestDiscoveryManifestFirst`,
        `TestDiscoveryManifestApplyEndToEnd`, `TestDiscoveryManifestMalformed` red
      - manifest error swallowed → `TestDiscoveryManifestMalformed` red
      - `assetHostAllowed` always true → malformed `foreign asset host` red
      - `validReleaseTag` loose → `TestValidReleaseTag`,
        `TestDiscoveryInlinePageRejected` red
      - repository check disabled → `TestDiscoveryInlinePageRejected/other_repository` red

## 4. Docs

- [x] 4.1 `site/docs/downloads.md` + `site/docs/zh/downloads.md`: the
      self-built mirror is no longer "manual download only"; the manifest
      shape is documented for mirror operators and the inline fallback is
      labelled transitional.
- [x] 4.2 `site/docs/harness/release.md` + `site/docs/zh/harness/release.md`:
      same correction in the mirror section.
- [x] 4.3 `docs/RELEASE.md`: manifest contract beside the mirror notes.
- [x] 4.4 `openspec validate keel-mirror-release-discovery --strict`.

## 5. Verification

- [x] 5.1 `go test ./internal/selfupdate/... -count=1`, `go vet ./...`,
      `gofmt -l .`, `go build ./...`.
- [x] 5.2 Live check through the real mirror on 2026-12-16: pre-fix binary
      `keel update --check --mirror https://gh.fde2e.tweb.xin` failed with the
      issue's error; the fixed binary reports
      `keel 0.21.0 is up to date (latest 0.21.0)` through `--mirror` and
      `KEEL_DOWNLOAD_MIRROR`, and direct access is unchanged.
