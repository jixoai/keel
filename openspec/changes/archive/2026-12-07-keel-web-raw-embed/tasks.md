# Tasks: keel-web-raw-embed

## 1. Embedded payload packaging

- [x] 1.1 `release.yml` `web-client` job: build `web.tar.gz` with
      `--exclude='*.gz' --exclude='*.br'`, keeping every raw file and
      `index.html`; leave `keel-web-$VERSION.zip` (raw + `.gz` + `.br`)
      unchanged. Update the comment to the raw-only decision.
      Evidence: workflow diff; `evidence/run/verification/web-raw-only-summary.txt`
      (65 entries, 60 raw files, 0 sidecars, index.html=1); the standalone
      `keel-web-0.11.0.zip` built from the same tree is 17,090,916 B.
- [x] 1.2 Add release assertions: `tar -tzf web.tar.gz` must contain
      `index.html` and must not contain any `.gz`/`.br` entry; each failure
      prints a specific `::error::` and the offending entries.
      Evidence: `evidence/run/verification/assert-web-payload.txt` (positive
      exit 0; full archive exit 1 with sidecar list; missing-index exit 1;
      source-count mismatch exit 1); `actionlint.txt` and `yaml-parse.txt`.
- [x] 1.3 Verify GNU tar and bsdtar exclusion semantics on a fixture with
      nested sidecars (`app.js.gz`, `sub/deep/x.wasm.br`).
      Evidence: `evidence/run/verification/tar-exclude-bsdtar.txt` and
      `tar-exclude-gnu.txt`; both keep `index.html`, `app.js`, `x.wasm` and
      drop the nested `.gz`/`.br`.

## 2. Runtime static serving

- [x] 2.1 Update `cmd/keel/static.go` comments: the embedded payload is
      raw-only; sidecar serving remains for external builds that contain
      sidecars.
      Evidence: `cmd/keel/static.go` `servePrecompressed` comment.
- [x] 2.2 Add `cmd/keel/static_test.go` raw-only fixture: request a `.js` and a
      `.wasm` with `Accept-Encoding: br, gzip`; assert 200, raw body, original
      MIME, immutable cache header, no `Content-Encoding`. Keep the existing
      brotli/gzip sidecar tests passing.
      Evidence: `TestStaticRawOnlyServesOriginalBytes`;
      `evidence/run/verification/go-test-cmd-keel.txt` (`ok ... 12.386s`).

## 3. Docs and specs

- [x] 3.1 `docs/RELEASE.md`: record the Owner decision (#59), raw-only embedded
      payload, measured sizes, unchanged standalone zip, and the explicit
      non-goals (no P1 client `tar.xz`, no P2 on-demand client, no installer,
      no multi-module, no NSH/web build change).
      Evidence: `docs/RELEASE.md` "Raw-only embedded web payload".
- [x] 3.2 Spec deltas validated; archive the change onto the main specs.
      Evidence: `openspec validate keel-web-raw-embed --strict`; archive commit.

## 4. Verification

- [x] 4.1 `go test ./cmd/keel` (static tests included).
      Evidence: `evidence/run/verification/go-test-cmd-keel.txt`.
- [x] 4.2 `openspec validate keel-web-raw-embed --strict`.
      Evidence: `evidence/run/verification/openspec-validate.txt`.
- [x] 4.3 Build the Windows binary from the current head with the original
      full payload and with the raw-only payload derived from the same
      `9e4796fb` release artifact; record `keel.exe` and final zip sizes.
      Evidence: `evidence/run/verification/sizes.txt`; `keel.exe`
      87,729,152 → 77,062,144 B, release zip 56,742,559 → 46,074,293 B.
- [x] 4.4 E2E: build a darwin binary with the raw-only payload, start it with
      an isolated `KEEL_HOME` on a free 13610–13799 port, and verify `/` (the
      served index.html), a hashed `.js` and a hashed `.wasm`: 200, raw body,
      correct MIME, no `Content-Encoding`. Capture script-generated
      screenshots and an HTML report; clean up the process and port.
      Evidence: `evidence/run/report.html`; baseline vs raw-only screenshots
      are byte-identical (full-1440 == raw-only-1440, full-390 == raw-only-390);
      ports 13791/13792 released; extracted sidecars 90 → 0.
- [x] 4.5 PR: commit only listed paths, push the branch, open a 🤖 PR to
      `main` with decision, implementation, tests, sizes and public evidence
      links. Do not merge, tag or release.
      Evidence: PR URL in the final report.

## 5. Review follow-up (P2)

- [x] 5.1 `release` job (`reuse_run_id` path) runs the shared
      `scripts/assert-web-payload.sh` after staging and before building, so a
      reused artifact cannot bypass the raw-only contract.
      Evidence: `release.yml` step `assert embedded web payload is raw-only`;
      `evidence/run/verification/assert-web-payload.txt`.
- [x] 5.2 Raw-only is documented as an Owner-accepted trade-off (remote first
      load grows: wasm 9,704,022 B raw vs 2,733,975 B br; app JS 1,851,391 B
      raw vs 328,031 B br) instead of "no runtime benefit".
      Evidence: `release.yml` comment; `docs/RELEASE.md` trade-off paragraph.
- [x] 5.3 Stale payload sizes updated: `docs/RUNBOOK.md` ~6.1 MiB raw-only;
      site en/zh ~6.1 MiB raw-only with standalone raw+gz+br; `static.go`
      9.7 MB wasm / 2.7 MB sidecar; `RELEASE.md` saving 10.17 MiB and
      `9e4796fb` marked as a preview-artifact head, not a tag.
      Evidence: doc diffs; site citations/build check.
- [x] 5.4 Raw completeness: `web-client` passes the packaged source tree to
      the script, which compares its raw file count (60) with the tar file
      entries; a dropped raw file fails the release.
      Evidence: `assert-web-payload.txt` positive run and count-mismatch
      negative run.
- [x] 5.5 Evidence/copy corrections from the incremental review:
      `RELEASE.md` distinguishes the structural checks (both jobs) from the
      source-count check (`web-client` only); `yaml-parse.txt` uses a valid
      Ruby command; `assert-web-payload.txt` adds the release-job no-source
      positive. The script comment records the follow-up limits (count only,
      lowercase sidecar match, no symlink traversal).
      Evidence: `docs/RELEASE.md`, `yaml-parse.txt`, `assert-web-payload.txt`,
      `scripts/assert-web-payload.sh` comments.
