# Tasks: keel-alpha-release-channel

> Issue `jixoai/keel#763`. Base: `origin/main` @ `d91fefb2a`.

## 1. OpenSpec

- [x] 1.1 Create `openspec/changes/keel-alpha-release-channel/` (proposal,
      tasks, `release-distribution` + `app-updater` + `distribution` deltas).
- [x] 1.2 `openspec validate keel-alpha-release-channel --strict` passes
      (`Change 'keel-alpha-release-channel' is valid`).

## 2. Release plan and workflow alpha mode

- [x] 2.1 `scripts/release-plan.sh --tag <tag>`: classifies stable
      `vX.Y.Z` (5 targets) vs alpha `vX.Y.Z-alpha.N` (darwin/arm64 +
      windows/amd64), derives `version`/`base`/`alpha`/`targets`, rejects
      invalid tag shapes.
- [x] 2.2 `release.yml` `plan` job; `native-macos` skips the x86_64 package +
      upload for alpha; `go-build` matrix reads `needs.plan.outputs.targets`;
      `release` depends on `plan` and fails closed.
- [x] 2.3 Build stamps `main.version = base` for alpha and archive names use
      the full `version`; native client version checks use `base`.
- [x] 2.4 Alpha `version-gate`: tag commit on main (`identical`/`behind` via
      compare API) and `keel version == base`; stable rule unchanged.
- [x] 2.5 Alpha `release`: no `keel-web` zip, `--prerelease`, title
      `keel <version> (alpha)`, notes from `scripts/release-alpha-notes.sh`
      (commit list since previous release, fail-closed); stable notes file
      requirement unchanged.
- [x] 2.6 `scripts/release-alpha.sh [N] [--dry-run]`: computes next serial
      from origin/main's version constant, tags origin/main and pushes.
- [x] 2.7 `scripts/release-plan.test.sh` fixture and
      `scripts/native-client-package/release_alpha_test.go` static checks.
- [x] 2.8 (#771) `scripts/release-alpha-notes.sh` picks the newest published
      release tag that points at a different commit (`compare` `ahead_by > 0`),
      skipping same-commit stable tags (`identical`) and newer tags (`behind`);
      fails closed with no body when no candidate has commits.
      `scripts/release-alpha-notes.test.sh` fixture (fake `gh` + `jq`) covers
      same-commit fallback, direct selection, all-empty fail-closed and
      markdown escaping; wired into CI gates (`release-alpha-notes fixture`).

## 3. Update channel

- [x] 3.1 `internal/selfupdate`: `Channel` (`stable`/`alpha`), tag parse,
      alpha version comparison, `channel` in `Settings`/`Options`/`Result`/
      `Status`, precedence flag > settings > `KEEL_UPDATE_CHANNEL` > stable.
- [x] 3.2 Alpha discovery from `releases.atom` (no API token, no 60/h limit);
      tag + notes only, download URLs from the configured release prefix;
      stable channel refuses prereleases and never fetches the feed.
- [x] 3.3 `Apply` verifies the alpha binary reports the full `vX.Y.Z-alpha.N` version.
- [x] 3.4 `cmd/keel/update.go`: `--channel`, `--json` on `--check`, channel and
      prerelease in text/JSON output; invalid channel exits 2.
- [x] 3.5 `PUT /v1/settings/update/settings` accepts `channel`; Settings → About
      channel selector + prerelease badge; web data model (`update.ts`,
      `http.ts`, `contract.ts`) and tests.

## 4. Docs

- [x] 4.1 `docs/RELEASE.md`: alpha channel section (tag form, one-command
      alpha, manual dispatch recipe, expected duration vs. measured stable
      v0.40.0, no release-prep/notes, installer stability).
- [x] 4.2 `cmd/keel/main.go` usage documents `KEEL_UPDATE_CHANNEL`.

## 5. Gates

- [x] 5.1 `go test ./internal/selfupdate/... -count=1`,
      `go test ./cmd/keel -run 'Update|Selfupdate' -count=1`,
      `go test ./internal/harnessapi -run Update -count=1`,
      `go test ./scripts/native-client-package/... -count=1`,
      `bash scripts/release-plan.test.sh`, `node --test site/scripts/` (46 pass,
      1 windows-only skip).
- [x] 5.2 `gofmt`/`go vet`, workflow YAML parse.
- [x] 5.3 Evidence recorded in the PR body (no live alpha tag was pushed; the
      workflow was validated by static/YAML tests and the plan script).
