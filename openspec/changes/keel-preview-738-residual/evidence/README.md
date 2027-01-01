# keel-preview-738-residual evidence

- **Before**: clean `origin/main` `0707e65c7` (`beforeCommit`
  `0707e65c79135a1ce42399d3f56efd92e0700f7b`, the branch's rebased base
  including sg-v2.14.0 pin bump) packaged `web/preview-app.tsx`
  (`cd web && nsh package --target web preview-app.tsx -o /private/tmp/keel-738-before2`).
  Served bundle: `app.817a57ba10.js`.
- **After**: PR #776 code commit `92abd792c` (`codeCommit`
  `92abd792c7a6103c935452ac42201df28673cd72`, includes the Escape→fit gate)
  packaged the same way to `/private/tmp/keel-738-after2`. Served bundle:
  `app.4cc9e6e8cc.js`. Later commits on this PR touch only
  `openspec/changes/` evidence/docs, never `web/`, so the packaged code is
  identical to the final head.
- **Runner**: `capture.mjs` (Playwright `chromium-1259` headless, loopback
  HTTP servers closed after capture), 22 PNGs + `report.json` (23/23 checks).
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
| P2-1 `Escape` while Dialog open | 100% | 100% (held; the delta-review bug: ungated key-up fit 100% → 4%) |
| P2-1 `ArrowDown` while Dialog open | no move | no move |
| P2-1 `=` after closing Dialog | 100% (dead keys) | 120% (re-armed) |
| P2-1 `0` after closing Dialog | 100% | 75% (re-armed) |
| P2-1 `Escape` after closing Dialog | no fit (dead keys) | fit overview (`3%`) |

Note: the before column for P2-1 `=`/`Escape` while Dialog open reads 100%
only because the base build has no app-level camera keymap at all (keys do
nothing without a click). The round-1 PR head `2a5996c26` (which introduced the
app-level keymap but not the layer hold) zooms 100% → 120% under the same
forced overlay and 120% → 144% after close; and before the delta fix
(`92abd792c`) Escape's key-up `onKeyUp` bypassed the gate, fitting 100% → 4%
and dropping the focused Dialog card (verified in `escape-probe` on the
pre-fix build and by `preview-canvas-overlay-keys.test.tsx` failing with
`expected "4%" to be "100%"`). The current head keeps 100% while open and
re-arms `=` 120%, `0` 75%, Escape→fit after close.
