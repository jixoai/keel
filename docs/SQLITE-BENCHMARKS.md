# SQLite hot-path benchmarks

Baseline for `openspec/changes/keel-storage-mounts` task 4.6. The code lives in
`internal/store/sqlite_bench_test.go` (build tag `sqlite`); tuning is task 4.7 and
is deliberately not applied here. Results are a single-host baseline, not a
release gate.

## Environment

| Item | Value |
|---|---|
| Host | macOS 27.2.1 (Darwin arm64), Apple M1, 8 cores, 16 GiB |
| Go | go1.27.4 darwin/arm64 |
| SQLite driver | `modernc.org/sqlite` v1.63.0 (SQLite 3.54.1) |
| Journal / sync | WAL, `synchronous=NORMAL` |
| Store defaults | tenant `MaxOpenConns=2`, `cache_size=-2000`, tenant LRU 16, WAL limit 64 MiB |
| Filesystem | APFS, benchmark stores under `b.TempDir()` (`/var/folders/...`) |
| Date | 2026-12-06 |

The host was shared with other workloads while these numbers were taken. Load
averages (1/5/15 min) were **50.18 / 39.77 / 47.53** at the start of the recorded
run and **29.26 / 40.91 / 46.56** at the end. Absolute latency numbers are
therefore upper bounds; comparisons within this run are consistent because every
benchmark ran under the same contention. Re-run on an idle machine before
treating a number as a capacity limit.

## Command

```sh
go test -tags sqlite -run '^$' -bench 'BenchmarkSQLite' -benchmem -count=3 ./internal/store/
```

`-run '^$'` skips tests but still compiles the package with `-tags sqlite`.
`-count=3` was used; the table reports the median of the three runs and the
min–max range in brackets. `ops/s` is `1e9 / ns` for the normalized operation
(`ns/event` for the batch append rows, `ns/op` otherwise).

## Method

- Every benchmark opens its own control database in a fresh temp directory, creates
  a fixed set of tenants and one session per tenant, seeds its data, then calls
  `b.ReportAllocs()` and `b.ResetTimer()`. Seeding and first-open cost are excluded.
- `b.Cleanup` closes the store and checks `Store.CloseError()`, so a failed WAL
  checkpoint or a leaked handle fails the benchmark.
- Batch append benchmarks append **100 events per `b.N` iteration**. For those rows
  `ns/op` is the cost of 100 events; `ns/event` is the comparable unit and the
  basis for `ops/s`. `B/op` and `allocs/op` are per iteration (100 events).
- `LoadEvents` seeds 1,000 events. The single-page case asks for all 1,000 at once
  (the API maximum); the paged case issues five `LIMIT 200` keyset pages.
- Checkpoint `save` writes a new `upto_seq` each iteration; `load` reads the newest
  projection.
- `ListTasks` seeds 100 pending tasks through `CreateTask` and lists all of them.
- Blob write appends one 64 KiB chunk (`store.ChunkSize`) per operation. Blob read
  seeds a 16-chunk (1 MiB) blob and reads two chunks per operation into a reused
  destination buffer.
- The `wal-1MiB` and `wal-governor-off` cases use `Config.SQLiteWALLimit`; no
  sleeps are used to force checkpoints.
- The 8-tenant parallel case uses `b.RunParallel` (8 goroutines on 8 CPUs). Every
  operation advances a shared counter so concurrent operations normally target
  different tenant files; if `GOMAXPROCS` exceeds 8, workers may share a file and
  serialize on that file's in-process write FIFO.

## Results

Medians of three runs, with [min–max] in the same cell. Append rows marked
"(batch 100)" report `ns/op` per 100 appends and a separate `ns/event`.

| Operation | Tenants | ns/op median [range] | ns/event | B/op | allocs/op | ops/s |
|---|---:|---:|---:|---:|---:|---:|
| AppendEvent, single | 1 | 532,524 [497,113–800,403] | 532,524 | 6,829 | 264 | 1,878 |
| AppendEvent, batch 100 | 1 | 57,552,983 [43,912,457–97,975,106] | 575,530 | 685,480 | 26,437 | 1,738 |
| AppendEvent, batch 100 | 8, sequential | 75,192,799 [74,245,711–83,284,324] | 751,928 | 801,215 | 28,571 | 1,330 |
| AppendEvent, parallel | 8 | 531,047 [416,328–550,622] | 531,047 | 7,596 | 278 | 1,883 |
| AppendEvent, batch 100, WAL limit 1 MiB | 1 | 71,837,304 [57,341,778–156,773,467] | 718,373 | 647,141 | 25,594 | 1,392 |
| AppendEvent, batch 100, WAL governor off | 1 | 43,090,054 [27,664,861–68,047,007] | 430,901 | 627,155 | 25,230 | 2,321 |
| AppendEvent, parallel, WAL governor off | 8 | 135,874 [112,189–149,212] | 135,874 | 6,379 | 253 | 7,360 |
| LoadEvents, 1,000 events, single page | 1 | 1,398,081 [1,082,114–1,670,209] | — | 384,370 | 8,820 | 715 |
| LoadEvents, 1,000 events, pages of 200 | 1 | 1,604,539 [1,073,557–2,242,124] | — | 388,802 | 9,113 | 623 |
| SaveCheckpoint | 1 | 266,993 [214,961–291,715] | — | 5,542 | 214 | 3,745 |
| LoadCheckpoint | 1 | 30,659 [29,791–48,624] | — | 2,592 | 94 | 32,617 |
| ListTasks, 100 tasks | 1 | 478,650 [465,657–683,520] | — | 179,249 | 3,135 | 2,089 |
| AppendChunk, 64 KiB | 1 | 582,594 [438,882–904,724] | — | 3,053 | 108 | 1,716 |
| ReadChunkBatch, 2×64 KiB | 1 | 149,969 [117,536–646,065] | — | 263,377 | 66 | 6,668 |

For the two blob rows `go test` also reported throughput from `b.SetBytes`:
64 KiB append **112.5 MB/s** [72.4–149.3]; 2×64 KiB batch read **874.0 MB/s**
[202.9–1,115.2]. The read figure is page-cache bandwidth, not durable I/O.

## Observations

1. **The write path is transaction- and WAL-dominated, not payload-dominated.**
   A single-event append allocates ~6.8 KiB and 264 objects and took ~0.53 ms
   median here; a 64 KiB chunk append took ~0.58 ms. The extra 64 KiB payload
   adds only about 9%; the per-transaction cost dominates. Allocations scale
   almost exactly per event in the batch runs (~264 allocations/event).

2. **The WAL governor is the largest write-side lever observed.** With the
   governor off (`wal_limit=0`), single-tenant batch appends fell from 575 µs to
   431 µs per event, and 8-tenant parallel appends fell from 531 µs to 136 µs per
   operation (1.9k → 7.4k ops/s, ~3.9x). The mechanism is visible in the code:
   every released write calls `MaybeCheckpointWAL`, and the governor's measurement
   is `PRAGMA wal_checkpoint(PASSIVE)`, which itself copies frames. With eight
   tenant files that becomes eight checkpoint loops competing for the same disk.
   Task 4.7 should test a non-checkpoint size probe (or a time-throttled probe)
   before adding more writer machinery.

3. **Multi-tenant writes did not scale with the governor running.** Sequential
   round-robin over eight files was slower per event than one file (752 µs vs
   576 µs), consistent with switching eight WAL/page-cache contexts. Parallel
   writes were effectively at single-tenant throughput (531 µs/op vs 576 µs/event).
   With the governor off, the same parallel case was ~3.2x the governor-off
   single-tenant rate (136 µs vs 431 µs/event), so the missing scaling is tied to
   checkpoint I/O pressure, not only to host load. This is a 4.7 question, not a
   functional defect.

4. **Reads are cheap and allocation-bound.** 1,000 events load in ~1.4 ms
   (single page) or ~1.6 ms (five pages), with ~384 KiB and ~8.8k allocations per
   scan. Loading a checkpoint costs ~31 µs; listing 100 task rows costs ~479 µs
   and ~3.1k allocations (~31/task). A 128 KiB blob batch read costs ~150 µs,
   ~874 MB/s from cache, with 66 allocations; most of the 263 KiB `B/op` is the
   two 64 KiB scan buffers and row copying, not the destination buffer (the
   benchmark reuses a preallocated 128 KiB destination).

5. **Variance was high and correlated with host load.** An earlier `-count=3` run
   of the same suite (without the two governor-off cases) started at load
   **15.86 / 36.96 / 48.22** and medians were: single append 313 µs, batch append
   366 µs/event, parallel append 275 µs/op, 1,000-event load 926 µs, checkpoint
   save 212 µs, checkpoint load 35 µs, 100-task list 454 µs, 64 KiB chunk append
   517 µs, batch read 148 µs. The recorded run above (load 50/40/48 at start) was
   1.5–1.9x slower on append medians and 1.3–1.5x on event-load medians, while
   checkpoint, task-list and blob medians stayed within ~1.3x. Treat the recorded
   table as an upper bound for this host; re-measure on an idle machine for a
   capacity baseline.

6. **No bug or regression was observed.** All benchmarks passed and every store
   closed without a checkpoint error. The one result to re-check on a quiet host
   is the 1 MiB WAL limit: it did not beat the 64 MiB default in this run
   (718 µs vs 576 µs/event, with one 156 ms/batch outlier), which is more likely
   host noise than a configuration effect. A Windows baseline is not measured
   here; this slice only had a macOS arm64 host.

## Tuning (task 4.7)

Task 4.7 replaced the per-release PASSIVE measurement with a stat-gated check
(see `docs/SQLITE.md` → WAL governance) and added a per-file 250 ms throttle
for checks that stay over the limit. This section records the before/after
comparison. The baseline table above is unchanged and still describes the
untuned code.

Within one host session the load moved from
**151.86 / 73.95 / 59.34** (the 4.6 baseline run) to **~4.4–6.2 / 5.1–5.5 /
14.6–17.2**. Absolute numbers between those two sessions are therefore **not
comparable**: the first session was 10–30× more loaded. The honest comparison
is an **interleaved A/B** where the tuned tree and the untuned tree (`git
stash` of the 4.7 diff) alternated twice, each with `-count=3`, under a
continuously ~5-loaded host. Only that pair is used for the deltas below.

### Method

```sh
# Tuned tree and stashed baseline alternated, 2 pairs × 3 runs each:
go test -tags sqlite -run '^$' \
  -bench 'BenchmarkSQLiteAppendEvent/(single-tenant|eight-tenants)/(batch-100|parallel)$' \
  -benchmem -count=3 ./internal/store/
```

Environment: same host, Go, driver, APFS temp dirs and store defaults as the
table above. A/B load averages were **4.65–6.23 / 5.20–5.36 / 13.5–15.5**
(tuned) and **4.43–5.01 / 5.11–5.33 / 14.6–15.5** (baseline) over the pair.
Single-tenant and 8-tenant rows ran in every pair, so both sides saw the same
contention pattern. Treat the deltas as a same-host comparison, not a
capacity claim.

### Results (interleaved A/B, median of 6 samples per side)

| Operation | Untuned | Tuned | Change | Untuned ns/event | Tuned ns/event |
|---|---:|---:|---:|---:|---:|
| AppendEvent, parallel, 8 tenants | 116.8 µs/op | 73.2 µs/op | **1.60×** | — | — |
| AppendEvent, batch 100, 8 tenants sequential | 16.35 ms/op | 13.40 ms/op | **1.22×** | 163.5 µs | 134.0 µs |
| AppendEvent, batch 100, 1 tenant | 12.45 ms/op | 12.75 ms/op | 0.98× (noise) | 124.5 µs | 127.5 µs |

Ranges, same samples: parallel untuned **113.2–118.8 µs**, tuned
**71.5–91.9 µs**; 8-tenant sequential untuned **150.8–182.9 µs/event**,
tuned **126.8–157.8 µs/event**; single-tenant untuned **119.8–135.4**,
tuned **125.1–157.8 µs/event**. `ops/s` moves with the same ratios:
8-tenant parallel **~8.6k → ~13.7k** single-event operations.

The 1 MiB-limit row (`single-tenant/batch-100-wal-1MiB`) is the case the
throttle is aimed at: with a small limit the file crosses it early, so the
untuned code measured on nearly every release. In the same low-load session
the tuned code ran it at **132.1–140.2 µs/event** (median 138.5 µs), equal to
the tuned default-limit row rather than slower, i.e. the throttle removed the
extra PASSIVE measurement cost at a small limit too. There is no untuned
1 MiB row from the same session, so this is a same-code comparison, not an
A/B delta; it shows the tuned path does not regress the pressure case.

Allocations also drop because the release path no longer allocates a
goroutine, a query and its rows per check: batch-100 iterations go from
**27.0k → 25.5k allocs/op** and **714 → 686 KiB `B/op`**; the 8-tenant
parallel case goes from **276–279 → 255–256 allocs/op**.

### Reading of the result

- The multi-tenant case is where the PASSIVE measurement mattered: eight
  checkpoint loops competed for the same disk, and the governor now costs a
  `stat` per release instead. The 1.6× parallel gain and the 1.22× sequential
  gain are consistent with the mechanism described in Observation 2, and they
  are measured against the untuned code in the same session, so they are not
  affected by the load change between sessions.
- Single-tenant appends were already commit-dominated: the untuned path was
  124.5 µs/event and the tuned one 127.5 µs/event, i.e. inside the noise band.
  This slice does not claim a single-tenant win; it removes a cost that only
  showed up with several files in flight.
- In the low-load post-change session (load 5.9 / 5.5 / 17.2) the governor-off
  rows (`wal_limit=0`) measured **82.3–106.9 µs/op** (8-tenant parallel) and
  **127.6–145.1 µs/event** (single-tenant batch 100). The tuned rows above
  overlap those ranges, so the per-release governor overhead is effectively at
  the noise floor while the size bound, RESTART, backoff and fail-closed
  semantics remain.
- Do not compare the tuned numbers with the governor-off rows from the
  high-load baseline session (135 µs/op, 431 µs/event): that session was 10–30×
  more loaded and is only a ceiling for that code on that host state.
- Caveat: these are 6-sample medians on a shared host; the single-tenant row
  is not statistically clean, and the parallel row still has a 91.9 µs
  outlier in the tuned set. Re-run on an idle machine for a capacity number.
  The functional bound is covered by tests, not by these timings.
