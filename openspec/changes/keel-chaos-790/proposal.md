# Proposal: keel-chaos-790

> Issue: jixoai/keel#790 (nightly Chaos runs `52958852986`, `53135304695`,
> `53287840381` failed within seconds at harness `exit=1`). Branch
> `fix/chaos-790`, base `origin/main` @ `1b6b49b3f`.

## Why

Nightly `Chaos` (`.github/workflows/chaos.yml`) has failed since 2026-12-31
with `faults=0`, no `chaos-kill.json`, and this line in `chaos.log`:

```
refusing to reset "/tmp/keel-g5-chaos-data-keel_g5_chaos_e2e/runtime.db": the database file name must look dedicated (e2e/test/chaos/smoke)
```

`scripts/acceptance-g5-chaos.sh:32` passes
`CHAOS_DSN="sqlite:$DATA_DIR/runtime.db"`. `cmd/chaos/main.go`'s
`resetDatabase` (introduced by #685, `a75a3a889`) checks only
`filepath.Base(path)` for `e2e|test|chaos|smoke`. The wrapper's data directory
name (`keel_g5_chaos_e2e`) is dedicated, but the control file basename
(`runtime.db`) is not, so the guard rejects it before any runtime starts. The
same broken DSN appears in the `docs/RUNBOOK.md` chaos example (and the two
`site/docs/**/core/extend/testing.md` copies).

The last green chaos run was 2026-12-28 (#673, `8a3d063f9`), before #685 added
the SQLite dedicated-name guard. The wrapper already has a `$DB` interlock
(`scripts/acceptance-g5-chaos.sh:57-60`), so the dedicated name is known; only
the control file name did not follow the `<name>/<name>.db` convention used by
`scripts/acceptance-all.sh` (`sqlite_dsn`).

## What Changes

- `scripts/acceptance-g5-chaos.sh`: name the SQLite control file
  `$DATA_DIR/$DB.db` (`keel_g5_chaos_e2e.db` by default, matching
  `scripts/acceptance-all.sh`'s `<name>/<name>.db` convention) and derive
  `CHAOS_DSN` from it; update the fresh check, log lines, comments, cleanup
  (remove the control file, sidecars, tenant directory and the whole
  `DATA_DIR`), and add a `--print-config` mode that prints the resolved
  `database`/`control_file`/`dsn` after the guards so the coupling can be
  tested without building or starting a runtime. Tighten the `$DB` interlock
  to reject empty values, dots, whitespace and path separators (`/`, `..`) as
  well as names without a dedicated marker.
- `cmd/chaos/main_test.go` (new): unit tests for `resetDatabase`'s
  dedicated-name guard — accepts `keel_g5_chaos_e2e.db`, `*test*`, `*chaos*`,
  `*e2e*`, `*smoke*` names (and removes the control file, `-wal`/`-shm` and
  `.tenants` directory on accepted names); rejects `runtime.db`, plain names
  and a generic base inside a dedicated directory without deleting anything;
  rejects non-SQLite/PostgreSQL DSNs. Tests also execute
  `scripts/acceptance-g5-chaos.sh --print-config` (with a temporary
  `KEEL_G5_CHAOS_DATA_DIR`) and feed its DSN through `resetDatabase`, proving
  the wrapper and the guard agree; and confirm the wrapper fails closed on a
  non-dedicated `KEEL_G5_CHAOS_DB`.
- `docs/RUNBOOK.md`: change the chaos example DSN to
  `sqlite:/tmp/keel_chaos_e2e/keel_chaos_e2e.db`; update the matching chaos
  example lines in `site/docs/core/extend/testing.md` and
  `site/docs/zh/core/extend/testing.md` in place (no line-count change, so the
  citation lock is untouched).
- OpenSpec change `keel-chaos-790` (proposal, tasks, `ci` spec delta).

## Capabilities

### New Capabilities

(none)

### Modified Capabilities

- `ci`: the nightly chaos soak passes `cmd/chaos` a dedicated SQLite control
  file (`<db>.db`), the wrapper fails closed on non-dedicated names, and the
  harness's dedicated-name reset guard is covered by unit tests.

## Non-goals

- No change to the chaos soak parameters (600s / 30s / 16 sessions), the
  harness invariants, `-converge-wait`/`-settle`/`-verify-timeout`, or the
  `resetDatabase` guard's accepted-marker set (`e2e/test/chaos/smoke`).
- No change to `cmd/e2e`, `r1diff`, or other wrapper scripts' control-file
  naming; this change only fixes the G5 chaos wrapper and its documented
  command.
- No relaxation of the guard or compatibility layer for generic `runtime.db`
  files.

## Impact

- Nightly chaos starts the soak again instead of exiting 1 in the first
  seconds; `cleanup.txt` now also records `database_file_removed`.
- `go test ./cmd/chaos/...` covers the guard and the wrapper/schema coupling.
- Docs: `docs/RUNBOOK.md`, `site/docs/core/extend/testing.md`,
  `site/docs/zh/core/extend/testing.md` (same-line edit; citations and parity
  stay green).
