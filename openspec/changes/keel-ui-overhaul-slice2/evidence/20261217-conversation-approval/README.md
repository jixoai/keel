# Keel Studio · Slice 2 evidence (2026-12-17)

- change: `keel-ui-overhaul-slice2` · issue #228 · Slice 2 · Conversation, approval board and busy composer
- base: `fbb9dc1a` @ `fbb9dc1a84ae472292e3a35a72b024efe7dd0075` · before build: `fbb9dc1a` · code: `a66aed8b037bd36bb134515d494a2e05c5cc934c` · sourceDirtyAtCapture: `false`
- before package: `2a76b8804ad11713d1d1901ee8ae9ef537d8fa5c6d03e5fb3b578c175980933f` (82 files)
- after package: `7f6e02954576248d1f58c8038fbc5f351e30dc5bc5b6a884e7e4828e828f0206` (82 files)
- checks: **66/66** · shots: **117** · UNCOVERED: **0** · console errors: before 0 / after 0 · overflow: 0
- report: [report.html](./report.html) · machine JSON: [report.json](./report.json)

## Regenerate

```bash
# before = package from origin/main baseline; after = package from this branch
node openspec/changes/keel-ui-overhaul-slice2/evidence/capture.mjs   --before /tmp/keel-slice2/before --after /tmp/keel-slice2/after   --out openspec/changes/keel-ui-overhaul-slice2/evidence/20261217-conversation-approval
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
