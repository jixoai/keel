# keel-preview-738-residual evidence

- **Before**: clean `origin/main` `308ad37c6` packaged `web/preview-app.tsx`
  (`cd web && nsh package --target web preview-app.tsx -o /tmp/keel-738-residual-before`).
- **After**: this branch's working tree packaged the same way to
  `/tmp/keel-738-residual-after`.
- **Runner**: `capture.mjs` (Playwright `chromium-1259` headless, loopback
  HTTP servers closed after capture), 18 PNGs + `report.json` (16/16 checks).
  No page errors on either side.
- Screenshots: 1280×800 dark for P1-5/P1-6, 390×844 dark for P2-10, each with
  before/after pairs (`before-*` / `after-*`).

## Check summary (before → after)

| Check | before | after |
|---|---|---|
| P1-5 settings.about variant `loading → loading` | bay `online → default` (stale), picker `loading → loading` | bay `状态机状态 loading · PreviewPanel 态 loading · 映射 loading` |
| P1-5 example.status-card variant `submitting → loading` | bay `ready` (stale) | bay `submitting` |
| P1-5 example.status-card variant `failed → error` | bay `ready` (stale) | bay `failed` |
| P1-5 State pick `loading` after failed variant | `submitting` | `submitting` (tab priority kept) |
| P1-5 URL `?variant=submitting&state=loading` | `submitting` | `submitting` |
| P1-6 initial `activeElement` | `board-page` (card stole focus) | `canvas-camera-surface` |
| P1-6 `+` with no click | 75% (no change) | 75% → 90% |
| P1-6 ArrowRight / ArrowDown with no click | no move | camera tx/ty move |
| P1-6 click card center, then `+` | activeElement `board-page`, no zoom | activeElement `canvas-camera-surface`, 75% → 90% |
| P1-6 focused search input typing `=` | no zoom | camera scale unchanged, input gets `=` |
| P2-10 390 anchor∩bay box overlap | 168px | 0px |
| P2-10 390 anchor visible height on first screen | 168px | 0px |
| P2-10 390 host first-screen height | 527px | 695px |
| P2-10 390 horizontal overflow | docW=winW=390 | docW=winW=390 |
