# Keel Studio · Slice 1 evidence (2026-12-17)

- change: `keel-ui-overhaul-v2` · issue #228 · Slice 1 · Studio shell & workspace
- base: `origin/main` @ `f72f4caa0a3be4aa26ffbbd394b5a1461aa92303` · code: `c271b70b73714d84b7dc111f208ed113099e51ab` · sourceDirtyAtCapture: `false`
- before package: `c2db5ababd0993562e705a6b760144753abe2f26415d72592c21810f5a262d53` (81 files)
- after package: `b4920a8d7428924c4705f5999ad1b97b66cb322fd552077d6cb49f578fc1d05f` (81 files)
- checks: **49/49** · shots: **87** · UNCOVERED: **0** · console errors: before 0 / after 0 · overflow: 0
- report: [report.html](./report.html) · machine JSON: [report.json](./report.json)

## Regenerate

```bash
# before = package from origin/main baseline; after = package from this branch
node openspec/changes/keel-ui-overhaul-v2/evidence/capture.mjs   --before /tmp/keel-v2/before --after /tmp/keel-v2/after   --out openspec/changes/keel-ui-overhaul-v2/evidence/20261217-studio-shell
```

The script starts its own loopback static servers, drives headless Chrome over CDP for
1280×900 / 390×844 × dark/light, the five workspace states, and the zh-CN launch, and fails
when any check fails, any console/page error or horizontal overflow is seen, or a changed
production file is unmapped (UNCOVERED ≠ 0). Fixture user content stays verbatim; no live
backend, native window or device is claimed.

English coherence is verified for welcome + work-list routes only. Deferred Slice 2/4 copy
and layouts (status pane facts, reasoningLabel, model picker dialog, conversation body,
Projects deep list/Project form, Board/Bots/Teams/Settings content) are listed in
`tasks.md`. The changed-test-file list above is only this PR's touched tests; full test
and CI-run results live in the PR body / tasks.md. Static alpha hosting has no SPA deep-link
fallback: start from the root and navigate.
