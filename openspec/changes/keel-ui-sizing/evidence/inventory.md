# Inventory — issue #142

`scripts/kit-size-lint.mjs` on `origin/main` reports **488** violations in
**66** files; on this branch it reports **0**. The per-file distribution is in
`size-inventory-before.md`; the verbatim runs are in `lint-proof.txt`.

The gate scans the whole file, not lines: comments/strings are blanked with
offsets preserved; identifier escapes (`\uXXXX` / `\u{…}`) are decoded first,
then computed/quoted/bare property names fold to `name:`; every numeric literal
in a size value fails unless it is 0 or 1. The property vocabulary is derived
from NSH's typings, fail-closed for unknown members.
