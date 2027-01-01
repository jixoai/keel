# keel-preview-738-residual evidence

- **Before**: clean `origin/main` `308ad37c6` (`beforeCommit`
  `308ad37c655c5332ab278627961ce47c306144cf`) packaged `web/preview-app.tsx`
  (`cd web && nsh package --target web preview-app.tsx -o /tmp/keel-738-residual-before`).
  Served bundle: `app.e0aba4a331.js`.
- **After**: PR #776 code commit `60f41b518` (`codeCommit`
  `60f41b518156edac07e92bd58d9dbd051b2fa85f`) packaged the same way to
  `/private/tmp/keel-738-residual-after`. Served bundle: `app.9c73fe19d8.js`.
  Later commits on this PR touch only `openspec/changes/` evidence/docs, never
  `web/`, so the packaged code is identical to the final head.
- **Runner**: `capture.mjs` (Playwright `chromium-1259` headless, loopback
  HTTP servers closed after capture), 22 PNGs + `report.json` (21/21 checks).
  No page errors on either side.
- Screenshots: 1280×800 dark for P1-5/P1-6/P2-1, 390×844 dark for P2-10, each
  with before/after pairs (`before-*` / `after-*`).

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
| P2-1 forced `overlay=Dialog:open` dialog count | 1 → 0 | 1 → 0 |
| P2-1 `=` while Dialog open | 100% | 100% (held) |
| P2-1 `ArrowDown` while Dialog open | no move | no move |
| P2-1 `=` after closing Dialog | 100% (dead keys) | 120% (re-armed) |
| P2-1 `0` after closing Dialog | 100% | 75% (re-armed) |

Note: the before column for P2-1 `=` while Dialog open reads 100% only because
the base build has no app-level camera keymap at all (keys do nothing without
a click). The round-1 PR head `2a5996c26` (which introduced the app-level
keymap but not the layer hold) zooms 100% → 120% under the same forced overlay
and 120% → 144% after close; the current head keeps 100% while open and
re-arms to 120% / 75% after close.
