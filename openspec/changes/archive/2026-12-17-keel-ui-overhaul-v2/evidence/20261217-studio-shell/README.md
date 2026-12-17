# Keel Studio · Slice 1 evidence (2026-12-17)

- change: `keel-ui-overhaul-v2` · issue #228 · Slice 1 · Studio shell & workspace
- base: `origin/main` @ `ff10101406004bb40b4c7c77b604ecbb3964bfda` · code: `c64d2f57c310c9861a364bd975afac2c19d87772` · sourceDirtyAtCapture: `false`
- before package: `c2db5ababd0993562e705a6b760144753abe2f26415d72592c21810f5a262d53` (81 files)
- after package: `678310bd82ad914d0365ae9e178a7a7e58e320d9a01ebb85aa8385f0a039cbbb` (81 files)
- checks: **42/42** · shots: **87** · UNCOVERED: **0** · console errors: before 0 / after 0 · overflow: 0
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

English coherence verified in this slice covers shell, welcome/work-list routes, right
status-pane facts, header reasoning label and error faces. Deferred Slice 2/4 copy and
layouts (model picker dialog, conversation body, Projects deep list/Project form,
Board/Bots/Teams/Settings content) are listed in `tasks.md`. Owner ruling 2026-12-17:
settings home is unchanged in Slice 1. Known baseline issue out of scope: 1280 permission
state renders the work navigation twice without session.read (pre-exists baseline; not
claimed fixed). The changed-test-file list above is only this PR's touched tests; full test
and CI-run results live in the PR body / tasks.md. Static alpha hosting has no SPA deep-link
fallback: start from the root and navigate.
