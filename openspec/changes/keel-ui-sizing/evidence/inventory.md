# Inventory — issue #142

`scripts/kit-size-lint.mjs` on `origin/main` reports **390** violations in
**65** files; on this branch it reports **0**. The per-file distribution is in
`size-inventory-before.md`; the verbatim runs are in `lint-proof.txt`.

The old gate's value allowlist is gone. A value that exists as a token still
fails as a literal, because the same number can be a copied debt; only a name
(`column.prosePanel`, `overlay.form`) distinguishes the two. Adding a named role
to `tokens.ts` is the only way a value enters the vocabulary, and a new screen
that copies today's numbers fails all eight times.
