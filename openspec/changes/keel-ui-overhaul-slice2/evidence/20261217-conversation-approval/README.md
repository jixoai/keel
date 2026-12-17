# Keel Studio · Slice 2 evidence (2026-12-17)

- change: `keel-ui-overhaul-slice2` · issue #228 · Slice 2 · Conversation, approval board and busy composer
- base: `origin/main` @ `fbb9dc1a84ae472292e3a35a72b024efe7dd0075` · before build: `d37550e5` · code: `0699d966a3587454c21d21db41839ff120ebd3db` · sourceDirtyAtCapture: `true`
- before package: `8664c2612432b99af018da3a317924bb1fbd37782a5a6e7197f6122294548a99` (82 files)
- after package: `96b537646c7d06723ed1fb87600381cc5a7e07e566b6617a55a4576b3ccc142e` (82 files)
- checks: **58/58** · shots: **109** · UNCOVERED: **12** · console errors: before 0 / after 0 · overflow: 0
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
