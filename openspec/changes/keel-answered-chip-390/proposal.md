# Proposal: keel-answered-chip-390

## Why

Issue #314 (P2, found in the #301 A/B/C review): on a 390px viewport the
answered decision chip in `web/src/screens/messages.tsx` is a single flex row
with `alignSelf: "flex-start"`. A long answer makes the row wider than the
conversation column, so the viewport clips the trailing `· 已记录你的选择` and
the chip's right corner radius; a long enough answer also clips its body. The
decision contract and the #301/#322 free-text/pause behavior are correct —
this is a 390-only layout defect.

Verified against `origin/main` (`609b83b3`):

- `ApprovalCard`'s answered branch renders one `View` (`flexDirection: "row"`,
  `alignSelf: "flex-start"`) containing the check icon and one `Text` that
  joins `answerLabel()` and `· 已记录你的选择`.
- No `maxWidth` bounds the row and the `Text` has no `flexShrink`, so the row's
  intrinsic width wins over the column and the conversation viewport cuts it.
- 1280 leaves the chip shrink-to-fit; the desktop layout must not change.

## What changes

- The answered chip gets `maxWidth: "100%"` so it never exceeds the
  conversation column.
- The status `Text` gets `flexShrink: 1` + `minWidth: 0`, so a long answer
  wraps inside the chip instead of overflowing. The full status line (answer
  body and `· 已记录你的选择`) stays readable; the right corner radius stays
  inside the column.
- Two stable test ids (`approval-answered`, `approval-answered-status`) let the
  headless geometry test and the Playwright evidence selectors address the chip
  without matching prose.
- A headless pixel test answers the existing free-text fixture with a long
  answer and asserts, at 390, that the status leaf and chip are unclipped and
  inside `id:conversation-viewport`, and at 1280 that the chip keeps its
  compact one-line shrink-to-fit geometry.

## Non-goals

No change to the decision contract, answer payloads, keyboard behavior, the
#301/#322 typing pause/resume, or the timeout/reopen behavior. No kit or store
changes. The 1280 chip keeps its current size and appearance.

## Owner acceptance

At 390×844 dark and light, an answered free-text decision with a long answer
shows the complete status text and the chip's right corner, with the body
wrapping instead of clipping. At 1280×900 the answered chip is unchanged
(compact single line). Evidence: packaged `nsh package --target web` build
served with `?fixture=1`, answered and reopened screenshots in both themes at
both widths, generated HTML report, UNCOVERED=0.
