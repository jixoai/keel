# Evidence: keel-open-intelligent-plugin

Real renders of the **packaged** web build (`nsh package --target web`), driven
with the fixture transport. The 17 PNGs in `screens/` were inspected one by one
with vision; the defects found were fixed and the images regenerated.

## Commands

```bash
cd web
nsh check
nsh test --target tui src/screens/open-intelligent.tui.test.tsx   # 3/3
nsh test src/open-intelligent/components.test.ts                  # 2/2
nsh test src/plugins/registry.test.ts                             # 24/24
nsh test src/plugins/bridge.test.ts                               # 4/4
nsh test src/plugins/mime.test.ts                                 # 4/4
nsh test src/screens/plugins-page.test.ts                         # 1/1
nsh test --target tui src/plugins/slots.tui.test.tsx              # 3/3
nsh test --target tui App.tui.test.tsx --filter "模型分区两层结构"  # 1/1 (existing plugin page flow)
nsh package --target web -o dist/web

# serve dist/web/Keel, then:
PLAYWRIGHT_CORE=<playwright-core/index.mjs> node scripts/open-intelligent-evidence.mjs
```

`report.json` (next to this file) records 0 console errors, 0 page errors,
0 failed requests and no horizontal overflow at 390 px.

## Screens and what they prove

| Screenshot | Proof |
|---|---|
| `screens/01-plugins-entry.png` | The built-in card is visible on the Plugins page before/next to the server inventory; no enable step. |
| `screens/02-catalog-foundations.png` | The route opens in-app; rail, search, provenance badges and Foundations cards render. |
| `screens/03-catalog-forms.png` | Input default/filled/invalid/disabled and the glass field group. |
| `screens/04-catalog-overlays.png` | Dialog, alert dialog, drawer, hover card, popover, tooltip and toasts at rest. |
| `screens/05-catalog-dialog-open.png` | Dialog open with the native modal layer, blurred backdrop and centered card. |
| `screens/06-catalog-tabs.png` | Tabs (line and pill variants) plus accordion/collapsible/pagination/tree. |
| `screens/07-catalog-data.png` | Stats, virtualized DataTable, chart and data cards. |
| `screens/08-catalog-data-lower.png` | Data display lower half: chart, timeline, waterfall, code block and progress. |
| `screens/09-catalog-state-permission.png` | Five faces: permission denied (no dead action). |
| `screens/10-catalog-state-error.png` | Five faces: error with a real retry. |
| `screens/11-catalog-state-empty.png` | Five faces: empty. |
| `screens/12-catalog-state-loading.png` | Five faces: loading (spinner + skeleton). |
| `screens/13-catalog-state-success.png` | Five faces: success (52 ported / 3 blocked). |
| `screens/14-catalog-blocked.png` | All three blocked entries with the exact limitation and NSH-native alternative, wrapped and readable. |
| `screens/15-catalog-search-empty.png` | Real search with no match → the page's own empty state and a clear action. |
| `screens/16-catalog-narrow-forms.png` | 390 px: rail becomes a category Select, cards stack, no horizontal overflow. |
| `screens/17-plugins-entry-narrow.png` | 390 px Plugins page: the built-in card remains first and usable. |

## Vision findings and fixes

1. **Blocked entries clipped at the card's right edge.** The upstream
   `BlockedEntry` text used a percentage width; NSH wraps `Text` at a numeric
   max-width, so long reasons ran past the rounded border (the upstream
   `21-blocked.png` shows the same clip). Fixed in the vendored component with
   a window-aware numeric measure (760 px on desktop, narrower on phones).
2. **Section counts disagreed.** The rail counted export names (e.g.
   Foundations 20) while each section header counted upstream entries (18).
   The rail now uses the upstream entry count and the terminal inventory says
   "export names" explicitly.
3. **MediaImage showed nothing.** Passing `ImageAsset.url` (a string) skipped
   the packager's asset copy; the card requested a missing path. `MediaImage`
   now accepts `string | ImageAsset` and the catalog passes the imported asset,
   which the packager copies and the host resolves.
4. **Dialog trigger click was ambiguous in the harness.** The full-screen
   dialog layer intercepts pointer retries after the first press; the evidence
   script uses one pointer click and then waits for the dialog title. This is a
   harness detail, not a product defect.

## TUI evidence

The terminal route is native (chunk), not a browser hand-off. The TUI test
opens Plugins → Open Intelligent 组件库 and asserts:

- the built-in card is present without an inventory enable step;
- the catalog shows the terminal view, the complete inventory and all three
  `(blocked)` entries;
- Button, Input, Tabs and DataTable render natively (including a real tab
  switch to `Activity panel`);
- all five state names and the existing server inventory cards remain.

No terminal blanking, no webview and no canvas-dependent surface is required.
