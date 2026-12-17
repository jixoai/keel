# Keel Studio · Slice 2 evidence (2026-12-17)

- change: `keel-ui-overhaul-slice2` · issue #228 · Slice 2 · Conversation, approval board and busy composer
- base: `fbb9dc1a` @ `fbb9dc1a84ae472292e3a35a72b024efe7dd0075` · before build: `fbb9dc1a84ae472292e3a35a72b024efe7dd0075` · code: `55b7177178eb6159a2ac83da95c35302a278dfa0` · sourceDirtyAtCapture: `false`
- before package: `2a76b8804ad11713d1d1901ee8ae9ef537d8fa5c6d03e5fb3b578c175980933f` (82 files)
- after package: `5ee5801c8d34ede811b73b6aa28f3932fbda7969d8958fc5973e51b9b1c01dc2` (82 files)
- checks: **94/94** · shots: **125** · UNCOVERED: **0** · console errors: before 0 / after 0 · overflow: 0
- report: [report.html](./report.html) · machine JSON: [report.json](./report.json)
- **head vs code**: `code` above (`55b71771`) is the source snapshot both packages were
  built from. This report is committed in a following docs-only commit; any later commit
  on the branch is test/docs-only. The final head, its CI run and shard results are in the
  PR body, not in this file.

## Regenerate

```bash
# before = package from origin/main baseline; after = package from this branch
node openspec/changes/keel-ui-overhaul-slice2/evidence/capture.mjs   --before /tmp/keel-slice2-r2/before --after /tmp/keel-slice2-r2/after   --out openspec/changes/keel-ui-overhaul-slice2/evidence/20261217-review-r2
```

The script starts its own loopback static servers, drives headless Chrome over CDP for
1280×900 / 390×844 × dark/light, the five workspace states, and the zh-CN launch, and fails
when any check fails, any console/page error or horizontal overflow is seen, or a changed
production file is unmapped (UNCOVERED ≠ 0). Fixture user content stays verbatim; no live
backend, native window or device is claimed.

English coherence verified in this slice covers the conversation transcript, approval
board, failure banner, model picker and count plurals. The approval five states are open,
submitting, success, plus read-only/timeout covered by the TUI/visibility suites and the
new Conversation-path English tests. The conversation-area five faces map to shots as:
empty `conversation-state-empty-390-*`, error `conversation-failed-*`, permission
`state-permission-390-*`, success `conversation-approval-*`, loading the row-shaped
`state-loading-*` / conversation.web skeleton assertion. Deferred later-slice copy and
layouts (Projects deep list/Project form, Board/Bots/Teams/Settings content) are listed in
`tasks.md`.

**Permission evidence**: the accepted permission face is the 390 capture
(`state-permission-390-*`): one navigation, the human reason, the admin next step and no
raw permission key. At 1280 the baseline still renders WorkNavigation twice without
`session.read` (issue #458; pre-exists `fbb9dc1a`); that frame is kept only as
`diagnostic-permission-1280-*`, is excluded from the state pairs and from every check, and
is not acceptance evidence. Neither side claims the duplicate fixed.

The changed-test-file list above is only this PR's touched tests; full test and CI-run
results live in the PR body and tasks.md. Static alpha hosting has no SPA deep-link
fallback: start from the root and navigate.
