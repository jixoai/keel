# Design: keel-ui-sizing

## 1. Only names are legal

A number at a call site cannot be classified: `720` is `overlay.form`'s value
*and* the number a copied screen writes. The gate therefore has **no value
allowlist**: it fails every numeric size literal in a screen, in both forms:

```tsx
<View style={{ width: 720 }} />      // object literal property
<Dialog maxHeight={720} />            // JSX numeric prop
```

Legal values are reads: `column.prosePanel`, `overlay.form`, `space.md`,
`typeScale.lg`, `radius.md`, `rowHeight.compact`, `bandHeight.chapter`,
`controlHeight("default")`, or a named shell constant (`BOOK_*` in
`books/common.tsx`). `0`/`1` and strings (`"100%"`) are structural, not
magnitudes. The one exception is `Skeleton`: a placeholder bar approximates the
text it replaces, so its numbers are content stand-ins (documented in
`docs/UI-ALIGNMENT.md` §8, not a numeric shelf in the gate).

## 2. The 44px floor is a floor

```tsx
<Button style={touchStyle(compact)} />          // { minHeight: 44 }
<IconButton style={touchTargetStyle(compact)} /> // { minWidth: 44, minHeight: 44 }
<Input size="field" height={touchHeightProp(compact)} />
```

`minHeight`/`minWidth` let a taller control keep its content height; a fixed
`height` would cap a two-line label at 44. The first pass used `height`; the
review caught the cap semantics and it is reverted.

## 3. Continuous corners, per surface

`corners()` = `{ borderCurve: "continuous" }`. Every non-pill rounded surface
spreads it in the same style object: kit components, layout blocks and screens.
The lint walks brace-balanced spans, so a comment mentioning `borderCurve` or a
sibling object's curve does not satisfy the rule. Pills (`radius.pill`, 9999)
and zero radii are outside the contract — they are already circular/square.

## 4. Evidence compares geometry, not prose

`ui-hygiene-evidence.mjs` records each surface's measured boxes, its press
targets, its Switch/Radio rows (name, index, x, y, w, h) and horizontal
overflow. `--compare` fails when a box moves more than 2px in **any**
direction, disappears, when a press target shrinks, or when a Switch/Radio row
moves/shrinks/disappears. The review's displacement test (every box +40/+25 and
one box removed) fails with 213 regressions.
