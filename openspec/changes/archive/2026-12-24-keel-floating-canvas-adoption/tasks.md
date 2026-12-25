# Tasks: keel-floating-canvas-adoption (#602)

> Design-only change (Owner 2026-12-23, issue #602). A task is checked only
> when its evidence exists in the tree and the gates named on it were run.
> Unchecked tasks are not implemented and MUST NOT be claimed in a PR, status
> report or demo. Slices are independent PRs; each carries the changed-file
> coverage manifest and its own evidence directory under
> `openspec/changes/archive/2026-12-24-keel-floating-canvas-adoption/evidence/<date>-<slice>/`.

## 0. Planning and contract freeze (this change)

- [x] 0.1 Read issue #602 and its acceptance口径; record baseline
      `origin/main` `4b2d5efc`, pin `sg-v2.2.0`
      (`731782b05e6abdec38ca6fd8d95dec727470655e`), `INTEGRATION.md:414-482`
      floating canvas contract, and the Owner 2026-12-23 as-is direction.
      Evidence: `proposal.md` header, `design.md` §1.
- [x] 0.2 Audit current shell consumers and geometry at 1440/1280/1024/768/390:
      `web/App.tsx:683-726`, `web/kit/KitGallery.tsx:434-474`,
      `web/kit/ComponentsPreview.tsx:123-146`,
      `web/src/screens/workspace-columns.tsx:63-335`,
      `web/src/screens/settings-frame.tsx:81-426`,
      `web/src/screens/session-status-pane.tsx:368-549`,
      `web/theme.solid-glass.json` tokens, `web/nsh.json:8-14`.
      Evidence: `design.md` §§2–4.
- [x] 0.3 Record decisions and rejected alternatives: product `NativeShell`
      + both `AppShell` hosts opt in; settings keeps `secondaryNav`; right pane
      stays in fill columns (not `floatingPanels.right`); no Mica; page-root
      surface audit; #603 not assumed.
      Evidence: `proposal.md` §§1–7, `design.md` §5.
- [x] 0.4 Spec delta written as ADDED requirements with scenarios in
      `specs/app-shell/spec.md` and `specs/client-shell/spec.md` (floatingCanvas
      adoption, settings secondaryNav in card, right pane kept in fill columns,
      page-root surfaces, opaque fallback, slice/evidence gate, fill/geometry)
      and validated with `openspec validate keel-floating-canvas-adoption
      --strict` (exit 0). Archive only after all slices are delivered.
- [x] 0.5 Planning docs committed on branch `docs/plan-floating-ai` and PR
      opened docs-only with `Refs #602 #603` and no product code, no sg pin
      change, no merge.
      Evidence: this PR.

## 1. Slice 1 — product `NativeShell` floating flip + page surface audit

### A. Flip and shell structure

- [x] 1.1 `web/App.tsx` `ProductShell`: add `floatingCanvas` to the single
      `NativeShell`; keep every existing prop unchanged (`contentMode="fill"`,
      `secondaryNav` for settings, `nativeGlass={false}`, `mobileNav`,
      `mobileNavMax`, `forceMobile`, `defaultCollapsed`, `appearanceToggle`,
      `onAppearanceChange`, `headerMeta`, `headerActions`, `toolbarLeading`,
      `brand`, `title`, `subtitle`, `labels`); no Keel style override on sg
      components; no `windowBackdrop`. Acceptance: product routes
      (workspace/settings/plugins/board/teams/records/identity) and `/kit`
      bypass/AuthGate boundaries unchanged.
      Evidence: PR #617; static audit `floatingFlip` (one `<NativeShell`, own `floatingCanvas` prop line, every prop kept); `app-shell-s2a.tui.test.tsx` `/kit` bypass/AuthGate cases.
- [x] 1.2 Page surface audit per `design.md` §4 and the app-shell spec
      requirement: every route root painted directly under `FilledContent`
      (`workspace-columns.tsx:214`; `conversation.tsx:558`;
      `books/common.tsx:488`; `plugins.tsx:1324`; plus each file inspected)
      MUST drop its opaque `color.background` so the floating card's
      `floatingSurface()` face and ambient light show through. Inner
      bars/cards/composers/columns and embed-host wrappers keep their own
      surfaces; record the per-file disposition table (changed `file:line` +
      before/after) in the slice evidence. MUST NOT restyle sg components or
      pass style overrides to sg.
      Evidence: per-file disposition table in PR #617 / `evidence/2026-12-23-s1-floating-shell/report.json` changedFiles; static audit `pageSurfaceAudit`; `surfaces/roots.tui.test.tsx` (image/realtime/speech roots), `open-intelligent.tui.test.tsx` (plugins root), `bots-teams.tui.test.tsx` (spines/inspector/mobile bar), `workspace-s2c.web.test.tsx` (route roots).
- [x] 1.3 Confirm `workspace-columns.tsx` root/column surfaces under the card
      (design §3.4): the page root (`:214`) MUST be transparent; the
      `color.sidebar`/`color.panel` column fills (`:240,290`) stay only if the
      card rim/corners clip cleanly and contrast remains AA, otherwise drop
      them to the card surface with the existing hairlines (record which in
      the slice evidence); verify the card's 18 pt corners are not squared
      off by an inner fill. Evidence: light/dark screenshots at 1440/1280 and
      390.
      Evidence: PR #617 disposition table: list `color.sidebar` / pane `color.panel` fills kept (hairlines kept); card 18 pt corners clip cleanly and light/dark matrix shots at 1440/1280/390 (`shots/*/matrix/workspace-*`) confirm; `workspace-s2c.web.test.tsx` 1280/768/390 and `app-shell-s2a.tui.test.tsx` theme case.
- [x] 1.4 Verify card geometry at 1440/1280/1024/768/390: `native-chrome` and
      `native-canvas` present, `native-content` present, no
      `native-shell-scroll`; `native-canvas` x≈204/w≈1224 (1440), ≈204/1064
      (1280), ≈204/808 (1024), ≈200/560 (768), 8/374 (390); corners 18; card
      `overflow: hidden`; no horizontal overflow at 390; inner columns keep
      their own scroll (`work-navigation-scroll`, `conversation-list`,
      settings content scroll).
      Evidence: `workspace-s2c.web.test.tsx` card geometry literals at 1440/1280/1024/768/390 (x/w/inset/corners/overflow/no outer scroll/inner scrollers); `app-shell-s2a.tui.test.tsx` floating structure; `report.json` matrix assertions (x=204/1224 etc., 18 pt, `overflow: clip`/hidden, 0 horizontal overflow, 0 doc scroll).
- [x] 1.5 Window drag and #603 boundary: confirm the two `TitleBar` panes still
      render in floating and the chrome layer is pointer-inert; do not fix
      #603; run headerMeta/headerActions press checks in native floating if
      #603 has landed, else record the known #603 blocker in the slice report.
      Evidence: slice report + test ids; no claim of a #603 fix.

      Evidence: `report.json` specials `window-drag-*` (measured pane testIDs per viewport) + static audit `windowDrag` (tightened: exact `topRow` bars, `FloatingChromeLayer` pointer-inert, mounted with `floating`); #603 is closed and fixed in base sg-v2.3.0; native header press re-check is deferred to the native/release pass (not captured in this slice, no AppKit target in CI) — recorded, not claimed.
### B. Tests

- [x] 1.6 TUI: update/extend `app-shell-s2a.tui.test.tsx` and
      `workspace-s2c.web.test.tsx` assertions from classic fills to floating
      structure (chrome/card/inset); keep `/kit` bypass, AuthGate, 768 desktop
      vs 390 phone, fill-only/no-outer-scroll, opaque fallback tests green.
      Evidence: `app-shell-s2a.tui.test.tsx` floating structure/theme/opaque-fallback cases; `workspace-s2c.web.test.tsx` card geometry + 768/1280/390; full TUI suite 1503 tests / 0 failed (32m39s).
- [x] 1.7 Web: update 390 literal assertions in
      `conversation.web.test.tsx:286-289` to card-relative alignment (header x
      == card content x, header width == card content width) and verify gutter
      assertions `:529-540`; update `workspace-s2c.web.test.tsx:62-77` 768
      content width (560 px card page at 8 pt inset; list ≈238, main 320); add card geometry
      assertions for 1440/1280/1024/768/390.
      Evidence: `conversation.web.test.tsx` 390 card-relative viewport/gutter + approval bleed guard; `workspace-s2c.web.test.tsx` 1440/1280/1024/768/390 literals; web geometry suites 17 passed / 0 failed.
- [x] 1.8 Accept `nsh check` in `web`, `web/kit`, `web/kit/preview/canvas/apple`;
      `nsh test --target tui`; `nsh test --target web` for geometry-bearing
      suites (`workspace-s2c.web.test.tsx`, `conversation.web.test.tsx`);
      `solid-glass-imports`, `sg-no-style-override`, `kit-disposition`,
      `gen-registry --check`, `pages-coverage --check`, `preview-boundary`,
      `web-tests-shards --check`, `lint-solid-glass --root web`/`web/kit`,
      `git diff --check`, `check-citations` (1506).
      Evidence: all gates green on head (nsh check ×3; TUI 1491 passed / 0 failed / 12 skipped; web suites 17/17; solid-glass-imports, sg-no-style-override, kit-disposition, gen-registry, pages-coverage, preview-boundary, web-tests-shards, lint-solid-glass ×2, ui-doctrine (0 new), ui-alignment, git diff --check, check-citations 1508 = base, openspec validate --strict).

> **Slice 1 status (delivered in PR #617; head `24de5b3e6` + review fixes).**
> 1.1–1.8 are ticked because their evidence exists in the tree
> (`evidence/2026-12-23-s1-floating-shell/` — 248 matrix captures, 34 specials,
> 0 failed assertions, UNCOVERED=0, `s3-evidence-template --check` PASS; TUI
> suite 1503 tests / 0 failed; web geometry suites 17/17) and the gates named
> on each task ran green. Slices 2–5 remain unchecked and are separate PRs;
> #603 is closed with its fix in base sg-v2.3.0 and the native
> header-press re-check is deferred to the native/release pass (not claimed).

## 2. Slice 2 — settings secondary nav inside the card

- [x] 2.1 Verify `settings-secondary-nav.ts` six groups mount in
      `native-secondary-nav` inside `native-canvas` at 1440/1280/1024/768 and
      stay selectable (press changes the settings content), labels/selected
      state intact, no `floatingPanels`; phone ≤767 hides the column and keeps
      the in-content group home. Update `settings-ia.tui.test.tsx` geometry if
      card widths change the content assertions (≤392.5 at phone remains
      card-content-relative; record the measured value).
      Evidence: `settings-ia.tui.test.tsx` (`native-secondary-nav` inside
      `native-canvas`, six rows + selected state, appearance press changes the
      content, phone 390/640/759 band hides the column and keeps the in-content
      group home, measured 390 content width 376 ≤ 392.5; 13/13);
      `settings-nav-floating.web.test.tsx` (browser: secondary 200 px inside
      card, six rows, press moves selected state + content, 767/390 hide column;
      13/13); `capture.mjs` static audit + evidence/2026-12-24-s2-settings-nav
      (no `floatingPanels`, no `UnifiedShell`).
- [x] 2.2 Verify settings route still uses `contentMode="fill"` with one inner
      scroll and `SettingsFrame` breadcrumb/tabs/reading column fit inside the
      card at 1440/1280/1024/768/390; no clip/overflow; light/dark contrast.
      Evidence: `settings-nav-floating.web.test.tsx` (fill + no outer
      `native-shell-scroll`, settings-content is the single inner scroller,
      content/reading column/children inside card at 1440/1280/1024/768/767/390,
      card spills 0, light/dark AA ink on card face); TUI contrast case in
      `settings-ia.tui.test.tsx`; evidence/2026-12-24-s2-settings-nav measured
      geometry (card 1224/1064/808/560/374, content 1024/864/608/360/374,
      secondary 200) and AA ratios ≥ 5.0.
- [x] 2.3 Evidence: settings home + one section at 1440/1280/1024/768/390 ×
      light/dark with secondary-nav press interaction; assertions non-vacuous
      (content text before/after differs, selected row state).
      Evidence: `evidence/2026-12-24-s2-settings-nav/` (script-generated
      capture.mjs + coverage.json/report.json/report.html + shots; verification-
      only slice: before base `5a7cf9c15` and after head packages are
      byte-identical and the bundle asserts before==after; press specials assert
      the content text changes and selected row moves; UNCOVERED=0;
      s3-evidence-template --check PASS).

> **Slice 2 status (this PR; verification-only, no product code change at
> `base 5a7cf9c15`).** 2.1–2.3 are ticked because the measurements and the
> evidence bundle exist in the tree and the named gates ran green: no product
> defect was found (settings secondary nav already mounts in
> `FloatingCard.leading` at 1440/1280/1024/768, the phone ≤767 band hides it and
> keeps the content group home, `contentMode="fill"` has one inner scroll,
> SettingsFrame fits the card at every width, light/dark ink clears WCAG AA).
> Changes are tests, CI harness, shard declaration and this evidence only.
> Slices 3–5 remain unchecked and are separate PRs.

## 3. Slice 3 — right pane (`SessionStatusPane`) geometry and policy under card

- [x] 3.1 Pick and implement the `design.md` §3.1 policy: keep the 480 px
      conversation reading floor; make `sidePaneFits()` / the header toggle
      depend on the card's measured content width (from `WorkspaceColumns`
      `shellWidthPx`, not `windowSize().width`) so the pane opens only when
      the content page can hold the resolved list column + the 480 px
      conversation floor + pane floor 240 + 2 separators; keep stored width
      clamp/persistence and auto-collapse policy (`resizable-pane.tsx:64-71`,
      `workspace-columns.tsx:170-201`). Record the exact threshold and the
      rejected alternatives (lowering 480; window-width-only gate) in the
      slice evidence.
      Evidence: `resizable-pane.tsx` `sidePaneFitWidthPx`/`sidePaneFitsWidth`
      (1018 px at the 296 px default list, 986 px at the 264 px floor) and
      `sidePaneRangeWithinConversationFloor` (display clamp, stored key
      untouched); `workspace-columns.tsx` `cardFitsPx`/`onSidePaneFitsChange`
      + fit-close through `onSidePaneOpenChange(false)`; `App.tsx`
      `workspaceSidePaneFits` (no window-width gate); `resizable-pane.test.tsx`
      new pure cases; evidence `evidence/2026-12-24-s3-pane-policy/`
      `residuals.policy` (gate/clamp/rejected alternatives) + static audit
      `policy` group + non-vacuous 1100/1025 before/after row.
- [x] 3.2 Verify stored width restore (`keel:pane:extension-rail-width-px`),
      drag/keyboard/double-click reset, policy close below the floor, pane
      open/close toggle reachability and focus order inside the card; verify
      `SessionStatusPane` remains a bounded column with its own sections and
      no second outer scroll.
      Evidence: `workspace-s2c.web.test.tsx` 1440 exact 300 restore + 1280
      clamp 286 (stored 300 preserved) + pane tree (one inner Scroll,
      deliverables/status/composer sections, no outer shell scroll);
      1440 grip case (named adjustable after the list grip, Left/Shift/Alt/
      Right/End/Home steps 16/64/4 clamped at 446, drag clamp, double-click
      reset to 446, close clears the keyboard scope and arrows do not
      rewrite storage); evidence `pane-metrics` specials at 1280 light/dark
      and `pane-interact-*` specials at 1440.
- [x] 3.3 Tests: update `workspace-s2c.web.test.tsx:80-108`
      (stored 300 px restore + policy close at 1100) and
      `app-shell-s2a.tui.test.tsx:215-232` to the card-aware numbers; add web
      cases at 1280/1100/1024/1025 for open/close/fit; ensure 390 has no
      toggle and no pane.
      Evidence: `workspace-s2c.web.test.tsx` (1280 clamp + 1100 close; 1440
      exact restore + pane tree; gate visible 1440/1280 and hidden
      1100/1025/1024; 1440 grip interactions; 390 no toggle/no pane);
      `app-shell-s2a.tui.test.tsx` (1280 toggle + new card-content gate case
      at 1280/1100/1025/1024); `conversation.tui.test.tsx` pane cases moved
      to 1440 (the 1200 TUI card 992 px no longer holds the 1018 px gate,
      matching the new policy); `resizable-pane.test.tsx` +2 pure cases.
- [x] 3.4 Evidence: workspace conversation with right pane closed and open
      (where the policy allows) at 1440/1280/1024/768/390 × light/dark; pane
      layout metrics and auto-collapse assertion; non-vacuous policy check.
      Evidence: `evidence/2026-12-24-s3-pane-policy/` (`capture.mjs`,
      `coverage.json`, `report.json`, `report.html`, `shots/`, `tui.txt`,
      `web.txt`): matrix `workspace-sessions`/`workspace-chat`/
      `workspace-chat-pane` (1440/1280)/`workspace-chat-request` (stored open
      intent at every viewport) × light/dark × zh/en; specials pane-gate
      (1440/1280/1100/1025/1024 × light/dark), pane-restore (1440/1280),
      pane-autocollapse (1280→1100), pane-interact (keyboard/double-click),
      pane-metrics (1280); non-vacuous 1100/1025: before build shows the
      toggle/pane (old window gate), after hides them.

> **Slice 3 status (this PR).** 3.1–3.4 are ticked because the policy,
> tests and evidence exist in the tree and the named gates ran green: card-
> content gate (1018 px at the 296 px default list / 986 px at the 264 px
> floor) replacing the window-width gate; display-only clamp keeps the
> 480 px conversation floor (1280 pane 286, stored 300 preserved; 1440 exact
> 300); 480 px auto-collapse, drag/keyboard/double-click reset and persistence
> kept; 390 no toggle/no pane. Delta spec scenario wording updated (1280
> clamps to 286; exact 300 restore asserted at 1440); design §3.1/§8 record
> the resolved policy and rejected alternatives. Slices 4–5 remain unchecked
> and are separate PRs.

## 4. Slice 4 — gallery and preview `AppShell` floating

- [x] 4.1 `web/kit/KitGallery.tsx:434-474`: add `floatingCanvas` to the single
      `AppShell`, keeping `contentMode="fill"`, `nativeGlass={false}`,
      `appearanceToggle`/`onAppearanceChange`, `headerActions` (`kit-exit`),
      `statusLeft`/`statusRight`, labels, inner `Scroll`; no
      `floatingPanels`; `?mode=kit` still returns `KitGallery` once.
      Evidence: `web/kit/KitGallery.tsx` (`floatingCanvas` on the one
      `<AppShell>`); static audit `galleryShell` in
      `evidence/2026-12-24-s4-gallery-preview/capture.mjs` (one AppShell, own
      `floatingCanvas` line, every prop kept, no `floatingPanels`, `?mode=kit`
      returns KitGallery once); `KitGallery.test.tsx` (one chrome + one card,
      fill, no outer scroll, no panels, 18 pt corners, inner
      `kit-gallery-scroll`); the return action `kit-exit` is asserted by
      `web/src/screens/app-shell-s2a.tui.test.tsx:27-34` (the `/kit` bypass
      case presses `kit-exit` back to NativeShell) and by the capture facts
      `hasKitExit=true` for `product-kit` at every viewport/theme/locale.
- [x] 4.2 `web/kit/ComponentsPreview.tsx:123-146` `ReviewShell`: add
      `floatingCanvas`, keeping `contentMode="fill"`, `nativeGlass={false}`,
      `appearanceToggle={false}`, status slots, rail section navigation, and
      `?mode=shell` preview-only untouched; `?mode=canvas` shares the shell.
      Evidence: `web/kit/ComponentsPreview.tsx` (`floatingCanvas` on
      `ReviewShell`); static audit `previewShell` (one AppShell, every prop
      kept, rail nav, default review root transparent, `?mode=shell`
      ShellCanvasApp untouched, `?mode=canvas` shares ReviewShell);
      `ComponentsPreviewShell.test.tsx` (default and `?mode=canvas`: one
      chrome/card/fill, no outer scroll, no panels, rail press changes
      section/entry or canvas groups).
- [x] 4.3 Verify dock-inside-card geometry: `kit-gallery-scroll` and
      `preview-review-scroll` bottom clearance against the in-card
      `sg-shell-dock` (last row not hidden at 1440/1280/1024/768/390); card
      corners not squared by `ComponentsPreview.tsx:157` / canvas fills
      (surface audit per §4; canvas is its own surface, verify edge).
      Evidence: `evidence/2026-12-24-s4-gallery-preview/report.json` measured
      numbers: AppShell card at 1440/1280/1024 x=244 y=56 w=1184/1024/768
      h=832 (bottom 888, inset 12), 768 x=72 y=52 w=688 h=840 (bottom 892,
      inset 8), 390 x=8 y=52 w=374 h=784 (bottom 836, inset 8); gallery Scroll
      content reserves 74 pt (pad 24 + dock 34 + ramp 16), scrolled to end the
      last block bottom is 814 (1440/1280/1024), 818 (768), 762 (390) — 20+ pt
      above the ramp top (838/842/786) and 30+ pt above the dock top
      (854/858/802); preview Scroll reserves 66 pt (pad 16 + 34 + 16), last
      line 676/693/689/723 above the ramp top; default review root transparent
      (computed rgba(0,0,0,0)), controls band/entry card keep fills; canvas
      root+viewport keep their tool-surface fill clipped by the 18 pt card
      corners (corner hit behind the card, corner pixel matches the chrome,
      straight-edge pixels brighter page content; no unclipped spills). See
      also `KitGallery.test.tsx` / `ComponentsPreviewShell.test.tsx` dock
      clearance + geometry cases.
- [x] 4.4 Tests/evidence: update `KitGallery.test.tsx` and
      `ComponentsPreviewShell.test.tsx` to assert `sg-shell-chrome`/
      `sg-shell-canvas` and card geometry; run kit `nsh check`/`nsh test`,
      `gen-registry --check`, `pages-coverage --check`, `preview-boundary`,
      `kit-disposition` (unchanged); capture `/kit`, `?mode=kit`, default
      preview and `?mode=canvas` at 1440/1280/1024/768/390 × light/dark
      before/after with non-vacuous assertions (rail press changes content,
      inventory counts present and single-sourced, theme differs).
      Evidence: `evidence/2026-12-24-s4-gallery-preview/` (`capture.mjs`,
      `coverage.json`, `report.json`, `report.html`, `shots/`, `tui.txt`,
      `web.txt`): 100 matrix captures (5 viewports × light/dark × 4 screens:
      product-kit zh+en, kit-preview/preview-default/preview-canvas zh), 80
      rail-press specials (4 screens × 5 viewports × 2 themes × before/after),
      2311 assertions / 0 failed, UNCOVERED=0, sourceDirtyAtCapture=[]; before
      = base `bccd2aff3` classic AppShell (no chrome/canvas, classic content
      column), after = head; every after card/chrome/geometry/dock assertion
      fails on the before build; rail press moves selection + content
      (gallery C1→L scroll, preview 全部→Pages / Button→Conversation, canvas
      base→pages); inventory counts read from the generators' single source
      (manifest 61, runtime 220, detected 232, unlisted 147, typeOnly 71,
      coverage 9/32/41) and print once in the in-card dock while the summary
      card repeats none; light≠dark on every pair and before≠after on every
      pair; `s3-evidence-template --check` PASS; `tui.txt`/`web.txt` 11/11
      each.

> **Slice 4 status (this PR).** 4.1–4.4 are ticked because
> `floatingCanvas` is on both AppShell hosts, the dock-inside-card geometry
> and surface audit were measured on real packaged builds, the tests and the
> evidence bundle exist in the tree, and the named gates ran green: `nsh check`
> (`web`, `web/kit`), `nsh test` (kit suite 75/75 + TUI/web targeted 11/11
> each), `gen-registry --check`, `pages-coverage --check`, `preview-boundary
> --self-test` + source gate, `kit-disposition`, `solid-glass-imports`,
> `sg-no-style-override`, `kit-imports`, `ui-doctrine-lint` (0 new, baseline
> 587), `lint-solid-glass`, `check-citations` (1508),
> `node site/scripts/parity.mjs` (bilingual site-docs parity: EN/ZH page sets
> match; NOT sg shell-parity coverage — `third_party/nsh-solid-glass/src/sg/shell-parity.test.tsx`
> and any `check-ai-parity` script were not run by this slice),
> `openspec validate --strict`, `git diff --check`. No product route screens,
> `web/App.tsx`, `web/src/screens/**` or `board/*` were touched. Slices 5.x
> remain unchecked and are separate PRs.

## 5. Slice 5 — evidence, gates and review

- [x] 5.1 Script-generated evidence bundle per slice with coverage.json,
      report.json, report.html, shots: matrix 1440/1280/1024/768/390 ×
      light/dark across workspace (list/conversation/pane), settings,
      `/kit`, preview default + `?mode=canvas`; coverage bound to the real
      diff (`git diff base..head`), `UNCOVERED=0`, `sourceDirtyAtCapture=[]`,
      `codeCommit`/`base` recorded; `node scripts/s3-evidence-template.mjs
      --check` PASS on each final slice head; evidence excluded from changed
      files per its own definition. The evidence matrix MUST also carry a
      window-drag row (#602): the two `TitleBar` panes stay `window_drag`
      across 1440/1280/1024/768/390 and a press on a header control resolves
      as `has_press` (never swallowed as window drag), via native run or
      static capture audit; if #603 blocks the native press check, record the
      known blocker instead of claiming pass.
      Evidence: `evidence/2026-12-24-s5-final/` (`capture.mjs`, `coverage.json`,
      `report.json`, `report.html`, `shots/`, `tui.txt`, `web.txt`, `native.txt`):
      end-to-end final-state matrix 1440/1280/1024/768/390 × light/dark across
      workspace-sessions/workspace-chat/workspace-chat-pane (1440/1280)/
      workspace-chat-request/settings-home/settings-models (zh+en) and
      product-kit/kit-preview/preview-default/preview-canvas; before = baseline
      `4b2d5efc` (sg-v2.2.0 + nsh 0.10.1 classic package) and after = final head
      (sg-v2.4.2 + nsh 0.11.0 floating package); window-drag row: TitleBar panes
      (sidebar+toolbar at ≥768, toolbar at 390) measured in every matrix/special
      viewport, header-control press special at 768/1024/1280/1440 (notifications
      panel opens, card rect unchanged) and native macOS double-press zoom/restore
      per pane at all 5 viewports; #603 is closed-fixed (sg-v2.3.0, main
      `6f21411c1`, base now sg-v2.4.2) and re-checked live natively; static audit
      `windowDrag` (twoTitleBarPanesInFloating, barFrameBuildsTitleBar,
      chromePointerInert, chromeLayerMountedWithFloating,
      noKeelWindowDragOverride, headerControlsArePressable). Defect table records
      P2-s5-01 (slice-1 390 card narrowing left a fixed 40 pt scroll 7 px short in
      `board.web.test.tsx`; test-only bounded scroll fix, verified base 4b2d5efc
      passes with nsh 0.10.1 and 0.11.0; slice 1 `5a7cf9c15` and pre-rebase head `41e55b8ae`
      failed on macOS; CI Linux passed by font metrics; rebased onto `75ffd9a49`
      (the PR base) with #630's board runtime and the web suites stay 59/59); no product code change.
      `s3-evidence-template --check --base 75ffd9a49 --head <head>` PASS;
      `UNCOVERED=0`, `sourceDirtyAtCapture=[]`.
- [x] 5.2 Gate transcript in the slice report: `nsh check` (`web`, `web/kit`,
      `apple`), `nsh test --target tui`, `nsh test --target web` suites,
      `solid-glass-imports`, `sg-no-style-override`, `kit-disposition`,
      `gen-registry --check`, `pages-coverage --check`, `preview-boundary`,
      `web-tests-shards --check`, `lint-solid-glass`, `git diff --check`,
      `node site/scripts/check-citations.mjs` (1506 unchanged or updated with
      proof).
      Evidence: `report.json` `gates` + `tui`/`web` + `report.html`: nsh
      check web/kit/apple = 0; `nsh test --target tui` 1579 tests: 1564 passed,
      0 failed, 15 skipped (36m 04s; includes new `native-floating.test.tsx` 3
      skipped on TUI); `nsh test --target web` (conversation.web, workspace-s2c.web,
      settings-nav-floating.web, board.web, settings-models.web) all 0 failed —
      board.web 15/15 after the test-only P2-s5-01 fix (previously 1 failed on
      macOS head); kit `nsh test` 75/75; solid-glass-imports, sg-no-style-override,
      kit-disposition, gen-registry --check, pages-coverage --check,
      preview-boundary (self-test + source + package = PASS), web-tests-shards
      --check (206 files a=68/b=68/c=70) + test, lint-solid-glass web (440) + kit
      (43), git diff --check, check-citations 1508; openspec validate --strict.
      No product code change in slice 5 (only test-only fix + new native test +
      shard manifest + docs + evidence).
- [x] 5.3 Native check (if target available): packaged macOS build launch,
      floating window drag, headerMeta/headerActions presses, settings
      secondary nav, theme switch; if #603 is open, record the known blocker
      without claiming a fix; no Windows Mica claim.
      Evidence: macOS target available and captured on this machine (nsh 0.11.0
      `02c8f4f`, `KEEL_AGENT_URL=http://127.0.0.1:13750`):
      `web/src/screens/native-floating.test.tsx` (registered in shard b) 3/3
      passed (47.4s–1m16s) — real AppKit floating card 1440/1280/1024/768/390 =
      204,56,1224,832 / 204,56,1064,832 / 204,56,808,832 / 200,52,560,840 /
      8,52,374,784, 18 pt corners, no outer scroll; window-drag row at all 5
      viewports: both TitleBar panes double-press zoom 1440×900→2560×1317 and
      restore (toolbar pane at 390; sidebar pane at ≥768), non-drag content does
      not zoom; header controls notifications and command pressed twice each
      (4 panel opens, `panels.length === 4`), sound pressed once (menu opens),
      model picker, share, status pane pressed once each; `mode:normal` asserted
      after the notifications/command/sound presses in the window-drag test
      (headerActions presses not followed by a zoom assertion), at 390 only
      notifications-hidden asserted (#603 re-check live, closure note at
      `6f21411c1`); settings secondary nav 6 rows
      at x=204 w=200 moves selected + content; theme dark↔light chrome/card
      `#0d0d0dff`↔`#e4e6ebff`, corners stay 18, header press works after switch.
      TUI target skips all 3 (not evidence). Packaged `Keel.app` (arm64, adhoc,
      `scripts/package-native.sh`) built and launched/terminated cleanly (no
      leftover process or listener). Shots under `shots/native/` hash-bound in
      `report.json` `native`; Windows native/Mica NOT captured and not claimed
      (`DOCUMENTED_NOT_CAPTURED`).
- [x] 5.4 Independent A/B/C review gates (implementation team MUST NOT
      self-review): A security/red-team (no sg style override, no extra import
      door, no permission/route regression, no secret/leak in config); B
      functional/link (each button/row/route press → real state change → UI
      reflects; five states; settings group nav; pane toggle; theme toggle);
      C visual/device (390/768/1024/1280/1440 light/dark before/after,
      contrast AA, card corners/inset, no overflow, dock clearance). P0/P1
      zero, P2s in backlog with destination; defect table filled.
      Evidence: independent A/B/C reviewer subagent on head `d90879141`
      returned MERGE (P0 0 · P1 0 · P2 4 = P2-s5-01 closed test-literal + 3
      review-package accuracy findings P2-s5-02/03/04 + P3 8), all fixed in
      `2fbf99821` (docs/evidence only) and delta-confirmed CONFIRM. Defect
      table: P0 0 · P1 0 · P2 4 (P2-s5-01 fixed test-only `26858eaef`;
      P2-s5-02 PR body closing-reference reworded; P2-s5-03 native press
      wording aligned to test; P2-s5-04 settings-press assertion named
      content-change + pointers) · P3 8 (all fixed in `2fbf99821`). C
      contrast AA pointer: slice 2 settings 36 clears-AA assertions
      (ratios 5.44–18.62) + identical workspace surface colours before/after;
      dock clearance pointer: slice 4 `dockClearance` facts + S5 `scrollEnd`;
      corner clip: S5 radius/clip facts + slice 4 pixel/hit test. Report:
      `report.json` `review` (status MERGE, verdicts + reviewDelta).
- [x] 5.5 PR cites Owner 2026-12-23 as-is direction, the pinned `sg-v2.2.0`,
      baseline `4b2d5efc`, `Refs #602` (and #603 dependency note), evidence
      paths, validation output; no merge until review verdict; after merge
      archive this change (with the slice-1 spec delta applied) and close
      #602 only when all slices are delivered.
      Evidence: PR #632 body cites the Owner direction, pinned sg (current
      `sg-v2.4.2`, baseline `sg-v2.2.0`), baseline `4b2d5efc`, `Refs #602`,
      the #603 note (closed/fixed) and the evidence paths; merged as
      `4291294cb..` squash after the independent review (MERGE + delta
      CONFIRM) + CI 10/10; this change archived with both spec deltas applied
      (`app-shell` + `client-shell`); #602 closed with the disposition
      comment.

## 审查门禁（交付前必须全勾；缺一不得声称「完成」）

- [x] **A 安全红队**（独立子代理）：无 sg 样式覆盖/第二导入门；无路由、权限门、能力门变更；无敏感信息/配置泄漏；`solid-glass-imports` + `sg-no-style-override` 绿。
  - 证据：`openspec/changes/archive/2026-12-24-keel-floating-canvas-adoption/evidence/2026-12-24-s5-final/report.json`（A 轴段；独立复核 `d90879141` MERGE P0/P1=0 + `2fbf99821` CONFIRM；diff 0 产品代码，仅测试/文档/证据）
- [x] **B 功能与链路红队**（独立子代理）：产品壳 workspace/settings/plugins/board/teams/records/identity 与 `/kit`、preview 逐项「点击/导航 → 数据真实变化 → UI 反映 → 失败可读」；设置二级导航选组切内容；右栏开关/拖拽/恢复/策略；五态齐备；无横向溢出。
  - 证据：`openspec/changes/archive/2026-12-24-keel-floating-canvas-adoption/evidence/2026-12-24-s5-final/report.html`（B 轴段）+ 各 slice 证据（settings-navpress 内容变化、pane gate 1100/1025、restore 1440/1280、header press、rail press、appearance toggle；S5 矩阵覆盖 workspace/settings/kit/preview，plugins/board/teams/records/identity 由各 slice 测试与 roots 测试覆盖——见 `report.json` `knownLimitations`）
- [x] **C 视觉与设备红队**（独立子代理）：390×844 / 768×1024 / 1024×900 / 1280×900 / 1440×900 明暗截图；卡片存在/内嵌 12/8、18pt 圆角、无外层滚动、内部列各自滚动；对比度与圆角裁剪；before/after 审计 UNCOVERED=0。
  - 证据：`openspec/changes/archive/2026-12-24-keel-floating-canvas-adoption/evidence/2026-12-24-s5-final/report.html`（C 轴段）+ shots/（308 matrix captures + 108 specials + 8 native shots；对比度指针 slice 2 36 clears-AA 断言 ratios 5.44–18.62 + workspace 表面色 before/after 相同；dock clearance 指针 slice 4 `dockClearance` + S5 `scrollEnd`；18pt 圆角 clipping：S5 radius/clip facts + slice 4 像素/命中测试）
- [x] **P0/P1 清零**；P2 已进 backlog 并标注去向（P2-s5-01 已修；P2-s5-02/03/04 均为评审包/证据措辞，已在 `2fbf99821` 修正；无遗留 P2 产品项）
- [x] 缺陷分级表已回填（P0/P1/P2 数量、修复提交、豁免理由）：P0 0 · P1 0 · P2 4（全部修复/关闭：P2-s5-01 `26858eaef`；P2-s5-02/03/04 `2fbf99821`）· P3 8（`2fbf99821`）
