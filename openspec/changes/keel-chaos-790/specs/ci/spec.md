# ci delta: keel-chaos-790

## ADDED Requirements

### Requirement: Nightly chaos soak uses a dedicated SQLite control file

`scripts/acceptance-g5-chaos.sh` MUST pass `cmd/chaos` a control file named
`$DATA_DIR/$DB.db` (default `keel_g5_chaos_e2e.db`), never `runtime.db`, MUST
fail closed on a non-dedicated `$DB`, and MUST remove the file, its sidecars,
its `.tenants` directory and its data directory on exit. `cmd/chaos`
`resetDatabase` MUST keep refusing non-dedicated file names without deleting
anything.

#### Scenario: nightly soak starts instead of exiting at the guard

- **WHEN** the nightly `Chaos` workflow runs
  `scripts/acceptance-g5-chaos.sh evidence/chaos`
- **THEN** the wrapper resolves
  `CHAOS_DSN=sqlite:/tmp/keel-g5-chaos-data-keel_g5_chaos_e2e/keel_g5_chaos_e2e.db`,
  `resetDatabase` accepts it, and the harness proceeds to the soak instead of
  exiting 1 in the first seconds with `refusing to reset ... runtime.db`

#### Scenario: generic or path-like database names fail closed

- **WHEN** `KEEL_G5_CHAOS_DB` is `runtime`, `runtime.db`, `../chaos`,
  `nested/chaos`, whitespace, or contains a dot
- **THEN** the wrapper prints `G5 CHAOS FATAL: refusing database ...` and exits
  non-zero before any `go build` or harness launch, creating no data directory

#### Scenario: wrapper interlock matches the guard's marker set

- **WHEN** `KEEL_G5_CHAOS_DB` is `keel_g5_accept` (a marker only the wrapper
  used to accept, not the guard)
- **THEN** the wrapper refuses it with the dedicated-name FATAL line, so a
  wrapper-accepted name can never reach `resetDatabase` and be refused there

#### Scenario: direct harness call with a generic file name is refused

- **WHEN** `cmd/chaos` is given `-dsn sqlite:<some-dir>/runtime.db` (or a
  plain `keel.db`), including when the parent directory name contains `chaos`
  or `e2e`
- **THEN** `resetDatabase` returns
  `refusing to reset ...: the database file name must look dedicated
  (e2e/test/chaos/smoke)` naming the file, and leaves the existing control
  file, sidecars and tenant directory untouched

#### Scenario: dedicated names are accepted and reset

- **WHEN** `resetDatabase` is given `keel_g5_chaos_e2e.db`, `*test*`, `*chaos*`,
  `*e2e*` or `*smoke*` file names
- **THEN** it removes the control file, its `-wal`/`-shm` sidecars and its
  `.tenants` directory and returns nil; the unit tests fail if the dedicated
  condition is removed

#### Scenario: wrapper DSN and guard agree

- **WHEN** `scripts/acceptance-g5-chaos.sh --print-config` runs with a
  temporary `KEEL_G5_CHAOS_DATA_DIR`
- **THEN** its printed `control_file` ends in `keel_g5_chaos_e2e.db`, and
  passing its printed `dsn` to `resetDatabase` returns nil

#### Scenario: cleanup removes the control file and data directory

- **WHEN** the chaos wrapper exits after a PASS or FAIL run
- **THEN** `cleanup.txt` records `database_removed=<data-dir>`,
  `database_file_removed=<data-dir>/<db>.db`, `port_<p>=free` for both ports
  and `runtime_processes=none`, and neither the control file nor `.tenants`
  remains

#### Scenario: documented manual command passes the guard

- **WHEN** the chaos example in `docs/RUNBOOK.md` is run with
  `-dsn 'sqlite:/tmp/keel_chaos_e2e/keel_chaos_e2e.db'`
- **THEN** `resetDatabase` accepts the dedicated file name
