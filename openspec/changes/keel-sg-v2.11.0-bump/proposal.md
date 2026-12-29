# Proposal: keel-sg-v2.11.0-bump

## Why

Upstream `jixoai/nsh-solid-glass` released `sg-v2.11.0` (PR #186
`fix-sg-collapsible-bare`, jixoai/keel#713 Q7): an additive minor bump on top
of the currently pinned `sg-v2.10.0`. `Collapsible` gains an optional
`variant?: "framed" | "bare"` (type `CollapsibleVariant`, barrel-exported via
the existing `export * from "./kit/navigation"`; `src/sg/index.ts` diff empty).
`framed` (default) draws one `panel()` face with the trigger row inset 6 pt at
`concentric(R.card, 6)` = 8 (icon tile 7); `bare` draws no root panel, padding
or ring and the row takes `R.control` = 11, for embedding inside a caller
`Card` or dialog so a disclosure does not paint a second frame over the outer
card (#713 Q7). Props, a11y, content mount and motion are unchanged; there is
no breaking change, no theme/motion/runtime change, and no nsh pin change.

Keel's pinned gitlink is still `sg-v2.10.0` (`33a7d74c…`), and the four
Card-hosted disclosures in `web/src/screens/settings.tsx` render `framed`
inside a `Card`, producing the doubled frame upstream fixed.

## What Changes

- Bump `third_party/nsh-solid-glass` gitlink `33a7d74c…` (`sg-v2.10.0`) →
  `84603cc74ee7eaf14e57a190e3c4c388d7f6b813` (`sg-v2.11.0`, annotated tag
  object `d1cde3be…`), upstream delta 11 commits / 53 files +884/−154.
- Migrate the 4 Card-hosted `Collapsible` call sites in
  `web/src/screens/settings.tsx` to `variant="bare"` (`settings-advanced`,
  `settings-models-diagnostics`, `settings-plugin-diagnostics`,
  `settings-update-advanced`), keeping each outer `Card` unchanged; keep
  `ModelMetadataDialog`'s `model-advanced` (FieldGroup, no outer Card) on the
  default `framed` with a comment. Other `Collapsible` sites are evaluated
  and recorded, not changed.
- Update current-pin wording to `sg-v2.11.0`: `NOTICE`, `design/PRODUCT-DESIGN.md`,
  `web/README.md`, `web/src/ui/solid-glass.smoke.test.tsx`, `scripts/kit-disposition.mjs`,
  kit component comment headers, `openspec/changes/keel-sg-component-migration/**`
  current-pin text, `openspec/specs/app-shell/spec.md` (1 line),
  `openspec/changes/keel-native-header-actions/design.md`. Historical release
  notes (`docs/releases/*`) and archived changes are left untouched.
- Smoke test: `SG_VERSION`/`sgVersion` → `2.11.0`, new non-vacuous Collapsible
  face test rendering `framed` and `variant="bare"` through Keel's barrel via
  `web/src/ui/solid-glass.collapsible.harness.tsx` (root/row corner radii,
  shadow, host Card face, expanded state), and a `Collapsible` function
  assertion. `CollapsibleVariant` re-exported by
  `web/src/ui/kit/components/collapsible.tsx`.
- Documentation: `keel-sg-component-migration` design §9.9.19, tasks X.29,
  proposal/register/s3-b0 current-pin updates.

## Non-goals

No component disposition change (consumed=46/migrating=1/retained=0/waiting=0),
no theme edit, no nsh pin/lock change, no app version bump, no release-notes
change, no other screen's `Collapsible` restyle, no macOS/wasm packaging.

## Impact

- Affected specs: `ui-kit` (Collapsible face contract).
- Affected code: `third_party/nsh-solid-glass` gitlink,
  `web/src/screens/settings.tsx`, `web/src/ui/solid-glass.smoke.test.tsx`,
  `web/src/ui/solid-glass.collapsible.harness.tsx` (new),
  `web/src/ui/kit/components/collapsible.tsx`, `scripts/kit-disposition.mjs`,
  doc/pin text listed above.
- No backend/API/CLI change.
