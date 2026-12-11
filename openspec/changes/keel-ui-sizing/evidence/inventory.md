# Inventory — issue #142

`scripts/kit-size-lint.mjs` on `origin/main` reports **459** violations in
**66** files; on this branch it reports **0**. The per-file distribution is in
`size-inventory-before.md`; the verbatim runs are in `lint-proof.txt`.

The gate's rule: a page writes no numeric size at a call site, anywhere in the
value expression. A value that exists as a token still fails as a literal,
because the same number can be a copied debt; only a name
(`column.prosePanel`, `overlay.form`, `rowHeight.task`) distinguishes the two.
