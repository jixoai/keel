# Size inventory — after the sweep

Total: **0** violations in `web/src/screens` and `web/App.tsx`.

Every numeric size at a call site became a named read or a named shell
constant — including a number inside a value expression (a ternary branch, a
`??` fallback, a `Math.max(...)` argument, a subtraction). `0`/`1`, a factor
(`depth * step.depth`) and string values are structural; `Skeleton` is the one
documented content-stand-in exception, scoped to its own tag attributes.

The gate has no value allowlist, so this file cannot go stale with line
numbers: the authoritative count is `node scripts/kit-size-lint.mjs --web web`,
which prints `clean`.

| surface | before | after |
|---|---:|---:|
| screens + App.tsx | 456 | 0 |
