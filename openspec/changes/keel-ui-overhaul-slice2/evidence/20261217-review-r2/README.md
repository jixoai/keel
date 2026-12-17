# Keel Studio · Slice 2 evidence (2026-12-17)

- change: `keel-ui-overhaul-slice2` · issue #228 · Slice 2 · Conversation, approval board and busy composer
- base: `fbb9dc1a` @ `fbb9dc1a84ae472292e3a35a72b024efe7dd0075` · before build: `fbb9dc1a84ae472292e3a35a72b024efe7dd0075` · code: `477a95fcf12af95c764704730c765661865544b8` · sourceDirtyAtCapture: `false`
- before package: `2a76b8804ad11713d1d1901ee8ae9ef537d8fa5c6d03e5fb3b578c175980933f` (82 files)
- after package: `c3e20c07c42c7ccdfd78442b9451d8089bdcd680b340306d157842eb14593841` (82 files)
- checks: **82/94** · shots: **125** · UNCOVERED: **1** · console errors: before 0 / after 0 · overflow: 0
- report: [report.html](./report.html) · machine JSON: [report.json](./report.json)

## Regenerate

```bash
# before = package from origin/main baseline; after = package from this branch
node openspec/changes/keel-ui-overhaul-slice2/evidence/capture.mjs   --before /tmp/keel-slice2/before --after /tmp/keel-slice2/after   --out openspec/changes/keel-ui-overhaul-slice2/evidence/20261217-review-r2
```

The script starts its own loopback static servers, drives headless Chrome over CDP for
1280×900 / 390×844 × dark/light, the five workspace states, and the zh-CN launch, and fails
when any check fails, any console/page error or horizontal overflow is seen, or a changed
production file is unmapped (UNCOVERED ≠ 0). Fixture user content stays verbatim; no live
backend, native window or device is claimed.

English coherence verified in this slice covers the conversation transcript, approval
board, failure banner, model picker and count plurals. The approval five states are open,
submitting, success, plus read-only/timeout covered by the TUI/visibility suites. Deferred
later-slice copy and layouts (Projects deep list/Project form, Board/Bots/Teams/Settings
content) are listed in `tasks.md`. Known baseline issue out of scope: 1280 permission
state renders the work navigation twice without session.read (pre-exists baseline; not
claimed fixed). The changed-test-file list above is only this PR's touched tests; full test
and CI-run results live in the PR body / tasks.md. Static alpha hosting has no SPA deep-link
fallback: start from the root and navigate.
