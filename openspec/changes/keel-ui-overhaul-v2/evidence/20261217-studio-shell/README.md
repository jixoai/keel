# Keel Studio · Slice 1 evidence (2026-12-17)

- change: `keel-ui-overhaul-v2` · issue #228 · Slice 1 · Studio shell & workspace
- base: `origin/main` @ `f72f4caa0a3be4aa26ffbbd394b5a1461aa92303` · code: `ce1489f0d993b8daddf7d00329561d11791994f1` · sourceDirtyAtCapture: `false`
- before package: `c2db5ababd0993562e705a6b760144753abe2f26415d72592c21810f5a262d53` (81 files)
- after package: `3123a69363b467de15ab0e0bb41f3d914b6492f5c86043f53cdb3e620cdb934e` (81 files)
- checks: **25/25** · shots: **87** · UNCOVERED: **0** · console errors: before 0 / after 0 · overflow: 0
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
backend, native window or device is claimed. Deferred Slice 2/4 copy and layouts are listed
in `tasks.md`.
