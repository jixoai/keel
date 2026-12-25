# Tasks: keel-ui-alignment

## 1. Kit controls

- [x] 1.1 Move the books `Segmented` into
      `web/src/ui/kit/components/segmented.tsx`; keep the `items` / `onSelect`
      API, add `size?: ControlSize` and `height?: number`. The tray height is
      `controlFieldHeight(size, height)`; the edge is an inset shadow, and
      options stretch with no inner height literal.
      Evidence: kit file + `styles.test.ts` (`controlFieldHeight("field")` 34,
      `height: 44` override); no 26/22/30 literals remain.
- [x] 1.2 Add `fullWidth?: boolean`: default content width; with `fullWidth`
      the tray stretches and every option is `flexGrow: 1, flexBasis: 0`.
      Evidence: credential and books call sites pass `fullWidth`; 1280 shot has
      two equal halves and no dead tail.
- [x] 1.3 `Combobox`: add `size?: ControlSize` and `height?: number`; derive the
      outer shell and the inner input from `controlFieldHeight`/
      `controlRadius`/`controlPadding`; the input is transparent (no second
      shell). Evidence: 1280 DOM: shell 34, input 32, input background
      transparent, border 0; 390: 44/42.
- [x] 1.4 `Select`: add `variant?: "default" | "ghost"`; ghost removes fill,
      border, radius and shadow, and stretches to its parent. Its own focus
      ring is omitted; the composite shell's `focusWithinStyle` owns it.
      Evidence: 1280 DOM: ghost bg transparent, border 0, radius 0; prefix
      focus draws the 2px ring on the Combobox shell, not on the prefix.
- [x] 1.5 Update the kit barrel, the gallery manifest and the public props
      tables. Evidence: `index.ts` exports `./segmented`; `KIT_MANIFEST` has a
      Segmented entry; `kit-registry.generated.tsx` regenerated (missing=0);
      props tables updated.
- [x] 1.6 `InputGroup` accepts `height?: number` (resolved through
      `controlFieldHeight`; the inner control is the frame minus 2); the
      service-key branch passes `height={fieldHeightProp()}`. Evidence: 390
      service-key frame 44 / input 42 with the same center Y; screenshot
      `after-credential-service-key-390.png`.

## 2. Credential field and call sites

- [x] 2.1 `settings-credential.tsx`: import `Segmented` from the kit; pass
      `size="field"`, `fullWidth`, `height={fieldHeight()}`; Combobox
      `size="field" height={fieldHeightProp()}`; prefix Select
      `size="field" variant="ghost"`.
      Evidence: screenshot/DOM `before-credential-1280.png` vs
      `after-credential-1280.png`; geometry.json.
- [x] 2.2 Remove the local `Segmented` from `books/common.tsx`; import the kit
      one there and in `books/{bots,run,records,teams,task-panel}.tsx`.
      Evidence: `rg` shows only kit imports; task-panel's hand-rolled tray is
      migrated too.
- [x] 2.3 Every books Segmented passes `size="field"` and
      `height={fieldHeight()}` (unchanged 34 desktop / 44 touch).
      Evidence: 6 call sites; 390 shot equal-height check 44/44/42/42.
- [x] 2.4 Delete the old primitive's only consumer; no screen imports
      `../ui/primitives` for `Segmented`.
      Evidence: `kit-imports` no longer reports `settings-credential.tsx`;
      `Segmented` removed from `primitives.tsx`.

## 3. Lint

- [x] 3.1 `scripts/ui-alignment.mjs`: JSX-aware scan of `web/src/screens`,
      `web/App.tsx` and (rules 1/6 only) `web/src/ui/kit/components/**` with
      `--self-test` fixtures for every rule.
      Evidence: `--self-test` PASS, 7 rules / 11 fixture violations.
- [x] 3.2 Rules: `no-raw-field-height`, `segmented-size`, `combobox-size`,
      `field-control-size`, `field-manual-offset`, `no-nested-field-chrome`,
      `input-group-composition`; `InputGroupText` is in the group vocabulary;
      `position: absolute|fixed|sticky` exempts `top`.
- [x] 3.3 Exemption syntax: `ui-alignment: allow-<rule> <reason>` on the same
      line or the line above; an exemption without a reason is a violation.
      Evidence: self-test's reasonless fixture fails.
- [x] 3.4 Wire `node scripts/ui-alignment.mjs --self-test` and
      `node scripts/ui-alignment.mjs --web web` into the CI `test` job and
      `scripts/kit-gate.sh`.
- [x] 3.5 Clean all real-code hits; prove a regressed control fails the lint.
      Evidence: repo scan clean; a temporary screen with
      `Combobox size="sm"`, `Input height={44}`, size-less `Segmented`,
      `Select size="sm"` produced 4 violations (exit 1), then was removed and
      the scan returned to clean.
      The board's inline `height={isMobile() ? 44 : undefined}` was migrated to
      `height={fieldHeightProp()}`.

## 4. Tests and evidence

- [x] 4.1 Kit alignment harness + TUI test: one shell and one center axis for
      Segmented / Combobox / ghost prefix Select; browser evidence supplies the
      equal-height pixel assertion (34/34 outer, 32/32 inner).
      Evidence: `alignment.test.tsx` passes; geometry.json.
- [x] 4.2 `nsh check` 0 errors; relevant `nsh test --target tui` green;
      `node scripts/ui-alignment.mjs --self-test` green; repo scan clean.
      Evidence: `nsh check` exit 0; alignment 1/1, styles 4/4, input-group 7/7,
      settings-models 18/18, task-panel 9/9; books 32/33 and bots-teams 28/29
      on loaded runs, and the one failing books preset test plus the three
      capability-page tests pass when rerun in isolation (the machine was
      running #55's full suite); lint self-test PASS and repo scan clean.
- [x] 4.3 Before/after screenshots of the same credential control at 1280 into
      `.agents/reports/keel/ui-alignment/`; browser geometry measured.
      Evidence: before 34/30/28/26 with double shell; after 34/34 shell,
      32/32 inner, centers 643, gap 8 unchanged; 390 reference branch
      44/44/42/42 and 390 service-key InputGroup 44/42
      (`after-credential-service-key-390.png`).
- [x] 4.4 Explicitly stop the dev server and browser session; record pid/port.
      Evidence: before server pid 59588/13690 and after server pid 8838/13691
      killed; `lsof` empty and `ps -p 59588,8838` empty; agent-browser sessions
      `ui-align-before` / `ui-align-after` closed (`✓ Browser closed`).
- [x] 4.5 `openspec validate keel-ui-alignment` passes before archiving;
      `openspec validate --archived` passes after. Completed; the change is
      archived.
