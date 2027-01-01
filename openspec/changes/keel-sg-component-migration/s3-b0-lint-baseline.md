# S3 B0.1 — as-is consumer lint baseline and advisory record

Executed in the B0 worktree on `origin/main` `82616bbc` (2026-12-20), with the
then-pinned `third_party/nsh-solid-glass` at **`sg-v1.8.1`** (`312ad02`). The
upstream script is `third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs`
(unchanged between `sg-v1.7.0` and `sg-v1.8.1`; also unchanged through pinned
`sg-v1.10.0`/`sg-v1.10.1`/`sg-v1.11.1`/`sg-v2.0.0`/`sg-v2.1.0`/`sg-v2.1.1`/
`sg-v2.2.0`/`sg-v2.3.0`/`sg-v2.4.0`/`sg-v2.4.1`/`sg-v2.4.2`/`sg-v2.9.1`/`sg-v2.9.3`/`sg-v2.9.5`, verified `git diff sg-v2.1.0 sg-v2.1.1 -- scripts/lint-solid-glass.mjs`,
`git diff sg-v2.1.1 sg-v2.2.0 -- scripts/lint-solid-glass.mjs`,
`git diff sg-v2.2.0 sg-v2.3.0 -- scripts/lint-solid-glass.mjs`,
`git diff sg-v2.3.0 sg-v2.4.0 -- scripts/lint-solid-glass.mjs`,
`git diff sg-v2.4.0 sg-v2.4.1 -- scripts/lint-solid-glass.mjs` and
`git diff sg-v2.4.1 sg-v2.4.2 -- scripts/lint-solid-glass.mjs`,
`git diff sg-v2.4.2 sg-v2.9.1 -- scripts/lint-solid-glass.mjs` and
`git diff sg-v2.9.1 sg-v2.9.3 -- scripts/lint-solid-glass.mjs` and
`git diff sg-v2.9.3 sg-v2.9.5 -- scripts/lint-solid-glass.mjs` are all
empty). The current pin `sg-v2.14.1` (`443d92c46…`, annotated tag object
`6edba2a9…`; patch on `sg-v2.14.0`, 12 commits / 54 files +1859/−419: PR #217
NativeShell top-bar brand in the main toolbar on every mode / Windows adaptive
sidebar band / capsule all-pill radius, PR #216 `PreviewPanel
syncStateToVariant`) keeps the same lint script (verified `git diff sg-v2.14.0
sg-v2.14.1 -- scripts/lint-solid-glass.mjs` empty); prior `sg-v2.14.0`
(`b28e1663…`, annotated tag `04fd3130…`; additive minor on `sg-v2.13.2` + 35
commits / 118 files: PR #207 unified shell header / `brandMode`, PR #210
`edgeFade`, PR #211 Liquid Glass nsh#9376 tuning, PR #208/#209 consumer docs +
icons) had the same script (verified `git diff sg-v2.13.1 sg-v2.14.0 --
scripts/lint-solid-glass.mjs` empty); prior `sg-v2.13.1` (`989bed52…`,
annotated tag `df0bbca7…`, PR #197 consumer test-practice gate) had the same
script (verified `git diff sg-v2.13.0 sg-v2.13.1 -- scripts/lint-solid-glass.mjs`
empty); prior `sg-v2.13.0` (`379cf1c6…`, annotated tag `6562936b…`, PR #199
Windows left-sidebar nav + PR #195 NavPage back contract) had the same script
(verified `git diff sg-v2.12.0 sg-v2.13.0 -- scripts/lint-solid-glass.mjs`
empty); prior `sg-v2.12.0` (`fd32d9d7…`, annotated tag `88ed0b9c…`, PR #191
PreviewPanel bay scroll + container-layer modals, PR #192 `ChartStatCard`) had
the same script (verified `git diff sg-v2.11.0 sg-v2.12.0 -- scripts/lint-solid-glass.mjs`
empty); prior `sg-v2.11.0` (`84603cc7…`, annotated tag `d1cde3be…`,
`Collapsible` framed/bare faces) had the same script (verified `git diff
sg-v2.10.0 sg-v2.11.0 -- scripts/lint-solid-glass.mjs` empty); the script was also
identical at `sg-v2.10.0` (`33a7d74c…`, annotated tag `f751dba6…`, 1 tag on
`sg-v2.9.13`: progressive-blur regression fix (breaking `rampBaseStyle`
removal) + SmallWindow material/drag + Android blur-less/`onBack` + demo
GitHub link, minor; verified `git diff sg-v2.9.13 sg-v2.10.0 --
scripts/lint-solid-glass.mjs` empty); the script was also identical at
`sg-v2.9.13` (`9de0132c…`, annotated tag `e5c99ee1…`, 1 tag on
`sg-v2.9.12`: SearchField accessible-name fallback — `fieldLabel()` trim
chain, patch; verified `git diff sg-v2.9.12 sg-v2.9.13 --
scripts/lint-solid-glass.mjs` empty); the script was also identical at
`sg-v2.9.12` (`b3fcc6c1…`, annotated tag `093b77a6…`, 1 tag on `sg-v2.9.11`:
SearchField + progressive-blur ramps — band masks, scroll-driven reveal,
opaque bases, patch; verified `git diff sg-v2.9.11 sg-v2.9.12 --
scripts/lint-solid-glass.mjs` empty) and at `sg-v2.9.11` (`62da1213…`, annotated
tag `8a8f6d24…`, 1 tag on `sg-v2.9.10`: nsh 0.11.1 runtime pin bump in the sg
tree — docs/CI/chips-only patch; verified `git diff sg-v2.9.10 sg-v2.9.11 --
scripts/lint-solid-glass.mjs` empty) and at `sg-v2.9.10` (`f4893915…`, annotated
tag `5964a959…`, 1 tag on `sg-v2.9.9`: BubbleReactions in-flow pill row +
Sheet on the native Dialog layer — fix patch; verified `git diff sg-v2.9.9
sg-v2.9.10 -- scripts/lint-solid-glass.mjs` empty) and at `sg-v2.9.9`
(`b12d4e02…`, annotated tag `5fd1eec9…`, 1 tag on `sg-v2.9.8`: NativeShell
Windows-strip and phone-bottom-bar intent tests — test/docs-only patch;
verified `git diff
sg-v2.9.8 sg-v2.9.9 -- scripts/lint-solid-glass.mjs` empty) and at `sg-v2.9.8`
(verified `git diff
sg-v2.9.7 sg-v2.9.8 -- scripts/lint-solid-glass.mjs` empty; `sg-v2.9.8`
one tag on `sg-v2.9.7`: lazy page/specimen loading, preload-on-intent and
Solid Glass boot spinner — additive minor); the script was
**not** identical at `sg-v2.9.6`: `sg-v2.9.6` (`b5a73e6f…`, annotated tag
`d5a15211…`, 1 tag on `sg-v2.9.5`) hardens the consumer lint `standard-select`
rule (`scripts/lint-solid-glass.mjs` +200/−14: type-only imports/re-exports
skipped; namespace imports/uses flagged; named/aliased/multiline and wildcard
re-exports flagged; ignore comment still opts out the file; manual-review
boundary documented; self-tests 7 → 28 checks; no new barrel export, no
`src/sg` source change beyond `src/sg/version.ts`; docs-only otherwise; no
public API prop; theme sha unchanged; runtime nsh 0.11.0). Prior pins:
`sg-v2.9.12` (`b3fcc6c1…`, 1 tag on `sg-v2.9.11`), `sg-v2.9.11` (`62da1213…`, 1 tag on `sg-v2.9.10`), `sg-v2.9.10` (`f4893915…`, 1 tag on `sg-v2.9.9`), `sg-v2.9.9` (`b12d4e02…`, 1 tag on `sg-v2.9.8`), `sg-v2.9.8` (`05583e6f…`, 1 tag on `sg-v2.9.7`: lazy page/specimen loading,
preload-on-intent and Solid Glass boot spinner — additive minor),
`sg-v2.9.7` (`94b693a3…`, 1 tag on `sg-v2.9.6`: public `PreviewPanel`),
`sg-v2.9.5` (`0fcff310…`, 2 tags on `sg-v2.9.3`: `sg-v2.9.4` Segmented radio
semantics behaviour-only inside `Segmented` and `sg-v2.9.5` recorded
sg-v1.7.0 P3 test gaps closed test/contract/docs-only + SpotlightCard
`-light` derived testID; script unchanged), `sg-v2.9.3` (`4ae05404…`);
the baseline numbers below remain the B0 snapshot. On the sg-v2.1.0 tree the
counts were `clean — 81 consumer files` under `web/src/ui/kit` and `clean —
433 consumer files` under `web`; the `sg-v2.1.1` bump worktree already
reported `434` under `web` (the extra file is
`web/src/screens/command-palette-states.harness.tsx`, added in B4 `889b6321`,
not an sg change), and on the current `sg-v2.14.0` bump tree the hardened
script reports `clean — 78 consumer files` (kit) and `clean — 656 consumer
files` (web; the tree grew on main since B0), with `--self-test`
at **28 checks passed**.

## Commands and observed results

| Command | Observed | Meaning |
|---|---|---|
| `node third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs --self-test` | PASS — 7 checks passed (`raw Select flagged`, `raw Combobox flagged`, `raw Select in multi-line import flagged`, Solid Glass Select fine, nsh/base non-select fine, opt-out honoured, commented import ignored) | the rule fires and honours the documented opt-out |
| `node third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs --root web/src/ui/kit` | exit 0 — at B0 start (base `82616bbc`): `clean — 79 consumer files`; on the B0 branch head: `clean — 83 consumer files` (the 4 added B0 files counted by the walker: 2 harnesses, 1 test helper, 1 contract data module; test files are skipped) | **not a true clean**: the 2 expected hits are suppressed by S2-A's file-level opt-out comments (see below) |
| `node third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs --root web` | exit 0 — base `82616bbc`: `clean — 425 consumer files`; B0 branch head: `clean — 429 consumer files` | **not a true clean**: same 2 kit opt-outs + the open-intelligent `menus.tsx` opt-out |

`--root` takes one root, so the three invocations are separate commands.
`--root web` includes the kit, `web/src/open-intelligent/**` and the product
screens.

## Raw hits without the S2-A opt-outs

S2-A (`f41775ca`, `feat(sg): S2-A NativeShell chrome and window`) added a
whole-file opt-out comment to the three files that import raw `nsh/base`
`Select` / `Combobox`:

- `web/src/ui/kit/components/select.tsx:1` —
  `// solid-glass-lint-ignore standard-select — the UI Kit wrapper owns the trigger, ...`
  → raw import at `select.tsx:32` (`Select as NativeSelect`)
- `web/src/ui/kit/components/combobox.tsx:1` — same comment shape →
  raw import at `combobox.tsx:33` (`Combobox as NativeCombobox`)
- `web/src/open-intelligent/ui/menus.tsx:1` — same comment shape →
  raw import block starts at `menus.tsx:8` with both `Select` and `Combobox`
  (2 hits)

`lintSource` skips a whole file when `/solid-glass-lint-ignore\s+standard-select/`
matches anywhere in the text, so the script has no line-scoped opt-out and the
three files scan clean as a unit. Removing those comment blocks (mentally) yields
exactly **4 raw hits**: `select.tsx:32`, `combobox.tsx:33`, `menus.tsx:8` ×2.
The planning text's `select.tsx:30` / `combobox.tsx:31` were the pre-S2-A lines;
the two comment lines S2-A added shift the imports by 2.

## B0 disposition: advisory / allowlisted until B2

- **B0 (this PR):** the consumer lint is **advisory** and records the raw
  baseline above. It is **not** a green gate in B0: the current green output
  rests on S2-A's file-level opt-outs, not on the hits being gone.
- **B2 (forms) exit gate:** after `select` and `combobox` migrate to pinned sg
  exports, **remove the two kit opt-out comments** (`select.tsx`,
  `combobox.tsx`) and make
  `node third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs --root web/src/ui/kit`
  pass with no file-level opt-out (the first mandatory clean, kit-scoped run).
  `--root web` then shows only the 2 recorded `open-intelligent/ui/menus.tsx`
  hits (2 import names in one file).
- **open-intelligent follow-up (X.4):** `web/src/open-intelligent/**` is the
  separately vendored `open-intelligent-nsh` layer, not S3 kit scope; its 2
  raw hits stay recorded until that follow-up decides re-vendor vs replace.
  Never claim full `--root web` clean before then.
- **B1/B3/B4** do not add raw Select/Combobox imports; their batches keep the
  same baseline (kit opt-out comments remain until B2 removes them).

## Gate-command note for `scripts/kit-gate.sh` / CI

The consumer lint is not wired into `scripts/kit-gate.sh` or `ci.yml`; it is a
documented per-batch command (design §7.4). B0 records this baseline and the
B2 exit-gate requirement; wiring the kit-scoped clean into CI is a B2/owner
follow-up (the script lives in the pinned submodule and is invoked at explicit
batch check time). The two B0 guards (`kit-disposition`, `sg-no-style-override`)
are wired into `kit-gate.sh` and CI (review fix); this consumer lint remains
the separately scoped advisory baseline above.

## B2 outcome (2026-12-21)

- `select.tsx` opt-out removed and migrated; `combobox.tsx` opt-out remains as
  the single WAITING exception on upstream `jixoai/nsh-solid-glass#115`. The
  kit-root command (`--root web/src/ui/kit`) reports `clean — 83 consumer
  files` because only `combobox.tsx` still carries a whole-file opt-out (the
  single waiting exception); `--root web` reports `clean — 431 consumer files`
  because its only remaining opt-out is the recorded open-intelligent
  `menus.tsx` (2 raw hits). Neither command claims the masked hits are gone;
  only `select.tsx` actually removed its opt-out.
