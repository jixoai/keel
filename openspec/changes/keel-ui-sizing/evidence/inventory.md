# Inventory — issue #142

`scripts/kit-size-lint.mjs` on `origin/main` reports **488** violations in
**66** files; on this branch it reports **0**. The per-file distribution is in
`size-inventory-before.md`; the verbatim runs are in `lint-proof.txt`.

The gate scans the whole file, not lines: comments/strings are blanked with
offsets preserved, computed keys are normalised, a size property's entire value
expression is read, and every numeric literal in it fails unless it is 0 or 1.
The property vocabulary is derived from NSH's own ViewStyle/LayoutStyle/
TextStyle typings (`scripts/kit-size-vocabulary.mjs`), so a new or renamed
length property is guarded without editing the gate; unknown members classify
as a box (fail closed).
