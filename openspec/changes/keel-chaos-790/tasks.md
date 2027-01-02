# Tasks: keel-chaos-790

> Issue jixoai/keel#790. Branch `fix/chaos-790`, base `origin/main` @
> `1b6b49b3f`. Only checked items were actually run.

## 1. Evidence and diagnosis

- [x] 1.1 Read `/private/tmp/keel-chaos-issue-final.md` and the failing
      `chaos.log` line
      (`refusing to reset "/tmp/keel-g5-chaos-data-keel_g5_chaos_e2e/runtime.db": the database file name must look dedicated (e2e/test/chaos/smoke)`),
      and confirm the bash line in `scripts/acceptance-g5-chaos.sh`
      (`CHAOS_DSN="sqlite:$DATA_DIR/runtime.db"`).
- [x] 1.2 Confirm `cmd/chaos/main.go` `resetDatabase` checks only
      `filepath.Base(path)` for `e2e/test/chaos/smoke` (introduced by #685
      `a75a3a889`), so the dedicated parent directory name does not help.
- [x] 1.3 Confirm the same broken DSN in `docs/RUNBOOK.md` and in the two
      `site/docs/**/core/extend/testing.md` copies, and that
      `.github/workflows/chaos.yml` invokes the wrapper with default args.

## 2. Wrapper (`scripts/acceptance-g5-chaos.sh`)

- [x] 2.1 Name the SQLite control file `$DATA_DIR/$DB.db` (default
      `keel_g5_chaos_e2e.db`, `<name>/<name>.db` convention of
      `scripts/acceptance-all.sh`) and derive `CHAOS_DSN="sqlite:$DB_FILE"`.
- [x] 2.2 Update the fresh check (`-e "$DB_FILE"` / `-d "$DB_FILE.tenants"`),
      log lines, header comment, and cleanup (control file, `-wal`/`-shm`,
      `.tenants`, then the whole `DATA_DIR`; `cleanup.txt` records
      `database_removed` and `database_file_removed`).
- [x] 2.3 Tighten the `$DB` interlock: reject empty, dots, whitespace and path
      separators, plus names without a dedicated marker
      (`test/chaos/e2e/smoke`); align the marker set with the guard (drop
      `accept`, which `resetDatabase` does not accept).
- [x] 2.4 Add `--print-config` (validates duration/formal gate + database
      interlock, prints `database`/`data_dir`/`control_file`/`dsn`/parameters;
      no build, port check or runtime) so tests can verify the resolved DSN.

## 3. Guard tests (`cmd/chaos/main_test.go`)

- [x] 3.1 `TestResetDatabaseAcceptsDedicatedNames`: accepts
      `keel_g5_chaos_e2e.db`, `*test*`, `*chaos*`, `*e2e*`, `*smoke*`,
      uppercase, `sqlite:///` and padded DSNs; removes control file, sidecars
      and `.tenants`.
- [x] 3.2 `TestResetDatabaseRejectsNonDedicatedNames` /
      `TestResetDatabaseRefusesGenericFileInDedicatedDirectory`: rejects
      `runtime.db` (incl. inside `keel_g5_chaos_e2e`), `keel.db`, `data.db`,
      no-extension and `.db`, naming the file and leaving every seeded file
      untouched.
- [x] 3.3 `TestResetDatabaseRejectsNonSQLiteDSNs`: postgres://, postgresql://,
      empty and bare paths refused.
- [x] 3.4 `TestWrapperDSNPassesResetGuard`: runs
      `scripts/acceptance-g5-chaos.sh --print-config` with a temporary
      `KEEL_G5_CHAOS_DATA_DIR`, asserts `control_file=<dir>/keel_g5_chaos_e2e.db`
      and feeds the printed `dsn` through `resetDatabase` (nil + removed).
- [x] 3.5 `TestWrapperRejectsNonDedicatedDatabaseName` +
      `TestWrapperConfigRefusesSubscaleWithoutOptIn`: non-dedicated/path-like
      `KEEL_G5_CHAOS_DB` fails closed with the FATAL line and creates no data
      directory; formal 600s/30s gate still applies without subscale opt-in.
- [x] 3.5a `TestRunbookChaosExampleUsesDedicatedControlFile`: the `-dsn` in
      the `docs/RUNBOOK.md` chaos example is a `sqlite:<path>` whose base name
      is not `runtime.db` and passes `resetDatabase` (same base, temp copy).
- [x] 3.6 Negative control: temporarily forcing `dedicated := true` in
      `resetDatabase` failed all rejection subtests; temporarily removing the
      wrapper's dedicated-name fatal failed the wrapper subtests; both files
      restored and `go test ./cmd/chaos/...` green again.

## 4. Docs

- [x] 4.1 `docs/RUNBOOK.md` chaos example DSN →
      `sqlite:/tmp/keel_chaos_e2e/keel_chaos_e2e.db`.
- [x] 4.2 `site/docs/core/extend/testing.md` and
      `site/docs/zh/core/extend/testing.md` same-line chaos DSN update (no line
      shift; citation lock unchanged), `check-citations.mjs` and `parity.mjs`
      green.

## 5. Gates and local proof

- [x] 5.1 `go test ./cmd/chaos/...`, `go vet ./cmd/chaos/...`,
      `gofmt -l cmd/chaos` (empty), `bash -n scripts/acceptance-g5-chaos.sh`,
      `git diff --check`; shellcheck not installed on this host.
- [x] 5.2 `openspec validate keel-chaos-790 --strict` valid.
- [x] 5.3 Subscale real soak (`KEEL_G5_ALLOW_SUBSCALE=1
      KEEL_G5_CHAOS_DURATION=60s KEEL_G5_CHAOS_KILL_EVERY=15s
      KEEL_G5_CHAOS_SESSIONS=4 KEEL_G5_CHAOS_PORT=13760
      KEEL_G5_CHAOS_OUT=/private/tmp/keel-790-chaos-evidence
      scripts/acceptance-g5-chaos.sh /private/tmp/keel-790-chaos-evidence`):
      PASS — `faults=4`, `restarts=4`, `sessionsChecked=4`,
      `eventCount=1680`, all invariant counters 0, `killIntervalMeanSec`
      15.001, `convergeWaitMs=2025`, `verdict=PASS`, exit 0; `cleanup.txt`:
      `database_removed`, `database_file_removed`, both ports free, no
      runtime processes; no leftovers.
- [x] 5.4 Formal 600s / 30s soak (`scripts/acceptance-g5-chaos.sh
      /private/tmp/keel-790-chaos-formal-evidence`): PASS — `faults=20`,
      `restarts=20`, `durationSec=625.66`, `sessions=16`,
      `sessionsChecked=16`, `eventCount=69760`, all invariant counters 0
      (`seqGaps`/`duplicateRequestIDs`/`duplicateFinalReplies`/
      `unansweredNewest`/`orphanToolResults`/`unreadAfterSettle`/`stuckRuns`/
      `runStatusErrors`/`eventLoadErrors`), `killIntervalMeanSec=30.0`
      (min 29.991 / max 30.016), `convergeWaitMs=2053`, `verdict=PASS`,
      exit 0; `cleanup.txt` ports 13760/13761 free, `runtime_processes=none`,
      DB removed; runtime log compressed (15.7MB -> runtime.log.gz).
- [x] 5.5 Host state after both runs: `lsof` on 13760/13761 empty, `pgrep
      -f keel-g5-chaos` empty, data dir `/tmp/keel-g5-chaos-data-keel_g5_chaos_e2e`
      absent; temp evidence dirs removed after recording the summaries.

## 6. Delivery

- [ ] 6.1 Commit explicit paths with trailer `🤖jixoai/keel@strawberry789⌨️`
      and push `fix/chaos-790`.
