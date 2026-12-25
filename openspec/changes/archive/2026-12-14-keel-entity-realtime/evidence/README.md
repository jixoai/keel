# Evidence index (keel-entity-realtime, #118)

Two-process topology: one SQLite home, two `keel serve` processes
(A = UI/SSE reader, B = writer). Timestamps: `perl -MTime::HiRes=time`.

## Timing (the authoritative cross-process proof)

- `two-process.txt` — after: identity `all` at **0.142s**, board `task.created`
  at **0.055s**; before: identity **missing** for 3s, board 0.050s.
- `after/` and `before/` — raw `identity.sse`, `board.sse`, both servers' logs,
  and the regression test output for each tree.

## UI screenshots

`after/*.png` (1280 and 390 widths): the board surface before/after an external
write (live, no refresh), plus the teams surface. These prove the board path
pixel-for-pixel.

**The identity surface's visual proof is the SSE trace, not a screenshot.**
The web bundle build for this branch competed with other agents' Rust builds and
was not produced; the identity screenshots (`after-1280-teams-before.png`,
`after-390-teams.png`) show the teams surface as loaded, but the live
`all`-driven redraw is evidenced by `two-process.txt` (0.142s frame) and by
`TestEntityRealtimeCrossProcessSSE` (identity subtest), which share the exact
client module (`web/src/data/identity-stream.ts`) with the native and web
shells. This gap is explicit, not implied coverage.

## Gates

- `regression-test.txt` — `TestEntityRealtimeCrossProcessSSE` passes after the
  fix; the before tree has no `all` frame in the identity subtest.
- Draft preservation, dead-probe recovery, and the `all` session-fetch guard
  are pinned by `web/src/data/identity-stream.test.ts` and
  `internal/store/identity_bus_test.go`.
