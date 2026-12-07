# Proposal: keel-ui-alignment

## Why

The provider credential control showed four control heights in one field
(34 / 30 / 24 / 28 px) and two nested shells:

- the mode `Segmented` was a full-width tray whose two options stayed
  content-sized, so the tray had a large empty tail;
- the reference `Combobox` drew a 30px outer shell and a 28px inner input
  shell, with a 24px `Select` prefix sitting top-aligned inside it;
- the chevron floated between the inner input edge and the outer shell edge.

The left edges and the vertical gaps were already correct. The defect is the
height source, the nested chrome and the vertical center axis — not horizontal
alignment. The repo already has the correct pattern in the books shell
(`web/src/screens/books/common.tsx`: one `fieldHeight()` tray, options stretched
to fill it, the edge painted as an inset shadow). The pre-kit
`web/src/ui/primitives.tsx` `Segmented` is the stale duplicate that the
credential control imported.

## What Changes

1. **One Segmented implementation.** Move the books tray into
   `web/src/ui/kit/components/segmented.tsx` (same `items` / `onSelect` API,
   plus `size?: ControlSize` and an optional `height` for the 44px touch floor).
   The tray derives its height from `controlHeight(size)`; options stretch, with
   no inner height literals. Default width is content-sized; `fullWidth` makes
   every option `flexGrow: 1`. The old primitive is no longer imported by
   screens.
2. **Combobox size and single shell.** `Combobox` accepts `size?: ControlSize`
   (and a touch `height`); its outer view is the only field shell, and the
   native input is transparent inside it. The chevron stays the native trigger
   inside the same shell.
3. **Ghost Select for composite slots.** `Select` gains `variant="ghost"` (no
   fill, no border, no ring) for use inside a composite shell. The credential
   prefix uses `size="field" variant="ghost"` and stretches to the shell.
4. **CredentialField converges.** Segmented, Combobox and prefix Select all use
   the field height and one shell; the prefix and input share one vertical
   center axis.
5. **Books call sites declare size.** Every books `Segmented` passes
   `size="field"` and `height={fieldHeight()}` so desktop stays 34 and the phone
   stays 44 through the existing touch helper.
6. **Lint.** New `scripts/ui-alignment.mjs` with `--self-test` enforces:
   no numeric field height, explicit Segmented/Combobox size, `field` inside
   `Field`, no manual top offsets inside `Field`, no nested composite chrome,
   and the InputGroup child vocabulary. It runs in CI and `kit-gate.sh`.
7. **Documentation.** `docs/UI-ALIGNMENT.md` states the ladder, boundaries,
   dense and touch exceptions, the lint exemption syntax and the new-field
   checklist.

## Capabilities

### New Capabilities

- `ui-alignment`: one height source for field controls, one shell per composite
  field, one center axis, and a machine-checkable lint for deviations.

### Modified Capabilities

None. No API, wire format or stored value changes.

## Impact

- `web/src/ui/kit/components/segmented.tsx` (new)
- `web/src/ui/kit/components/{combobox,select,styles}.tsx` and the kit barrel
- `web/src/ui/kit/components/harness-alignment.tsx` + `alignment.test.tsx` (new)
- `web/src/screens/settings-credential.tsx`
- `web/src/screens/books/{common,bots,run,records,teams}.tsx`
- `web/kit/kit-manifest.tsx` (gallery entry)
- `scripts/ui-alignment.mjs` (new), `scripts/kit-gate.sh`, `.github/workflows/ci.yml`
- `docs/UI-ALIGNMENT.md`, `web/README.md`
- no Go change
