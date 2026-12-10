# Size inventory — after the sweep

Total: **0** violations in `web/src/screens` and `web/App.tsx`.

Every numeric size at a call site became a named read or a named shell
constant; `0`/`1` and string values are structural, and `Skeleton` is the one
documented content-stand-in exception. The gate has no value allowlist, so this
file cannot go stale with line numbers: the authoritative count is
`node scripts/kit-size-lint.mjs --web web`, which prints `clean`.

| surface | before | after |
|---|---:|---:|
| screens + App.tsx | 390 | 0 |
