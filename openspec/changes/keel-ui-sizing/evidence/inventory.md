# Inventory — issue #142

`scripts/kit-size-lint.mjs` on `origin/main` reports **464** violations in
**66** files; on this branch it reports **0**. The per-file distribution is in
`size-inventory-before.md`; the verbatim runs are in `lint-proof.txt`.

The gate scans the whole file, not lines: comments/strings are blanked with
offsets preserved, a size property's entire value expression is read, and every
numeric literal in it (decimal, exponent, hex, unary sign) fails unless it is 0
or 1. A value that exists as a token still fails as a literal; only a name
(`column.prosePanel`, `overlay.form`, `rowHeight.board`) distinguishes the two.
