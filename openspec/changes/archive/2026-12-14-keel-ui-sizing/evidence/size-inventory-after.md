# Size inventory — after the sweep

Total: **0** violations in `web/src/screens` and `web/App.tsx`.

Every numeric size at a call site became a named read or a named shell
constant — including a number anywhere inside a value expression, a value split
across lines, a numeric separator/encoded literal, a computed key
(`["height"]:`) and a logical/positional property (`marginStart`, `start`,
`inset`). `0` and `1` are structural; strings are blanked; `Skeleton` is the one
content-stand-in exception, scoped to its own tag attributes.

The authoritative count is `node scripts/kit-size-lint.mjs --web web`, which
prints `clean`; the property vocabulary is generated from NSH's typings.

| surface | before | after |
|---|---:|---:|
| screens + App.tsx | 488 | 0 |
