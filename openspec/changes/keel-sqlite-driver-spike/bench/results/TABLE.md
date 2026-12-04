| shape | driver | runs | inserts/s median (min-max) | tx/s median | p50 us/op | p95 us/op | p99 us/op | peak RSS MiB | failures (3-run sum) | busy (3-run sum) |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| tx batch=1, 2 conns, 500/worker | modernc | 3 | 11,125 (8,446-11,857) | 11,125 | 57 | 155 | 355 | 13 | 0 | 0 |
| tx batch=1, 2 conns, 500/worker | liustack | 3 | 11,823 (10,502-11,979) | 11,823 | 118 | 310 | 758 | 13 | 0 | 0 |
| tx batch=1, 2 conns, 2000/worker | modernc | 3 | 12,803 (8,232-15,269) | 12,803 | 51 | 109 | 244 | 18 | 0 | 0 |
| tx batch=1, 2 conns, 2000/worker | liustack | 3 | 14,534 (11,195-14,974) | 14,534 | 109 | 178 | 424 | 16 | 0 | 0 |
| tx batch=1, 64 conns (stress) | modernc | 3 | 7,112 (6,196-8,395) | 7,112 | 48 | 98 | 269 | 56 | 2 | 2 |
| tx batch=1, 64 conns (stress) | liustack | 3 | 11,137 (9,982-11,416) | 11,137 | 4,831 | 10,559 | 14,481 | 42 | 0 | 0 |
| tx batch=10, 64 conns (stress) | modernc | 3 | 6,272 (6,138-6,290) | 627 | 176 | 708 | 2,263,955 | 55 | 5 | 5 |
| tx batch=10, 64 conns (stress) | liustack | 3 | 53,714 (45,549-54,702) | 5,371 | 11,366 | 18,600 | 20,918 | 41 | 0 | 0 |
| autocommit, 64 conns (stress) | modernc | 3 | 15,079 (12,664-15,974) | 15,080 | 44 | 109 | 4,484 | 42 | 11 | 11 |
| autocommit, 64 conns (stress) | liustack | 3 | 21,405 (20,725-22,248) | 21,405 | 1,814 | 9,816 | 12,360 | 96 | 0 | 0 |

Notes: p50/p95/p99 are per operation. For `tx batch=10` one operation is
a 10-row transaction, so its latency is not comparable to a single
insert. failures/busy are sums over the three runs, not per-run rates.
The 2-conn shapes match the store's tenant pool clamp
(`internal/store/sqlite_tenant_pool.go`); the 64-conn shapes are
contention stress only.

busy_timeout=0 probe (one run per driver, tx batch=1, 64 conns):

| driver | inserts/s | successes | failures | SQLITE_BUSY | SQLITE_LOCKED |
|---|---:|---:|---:|---:|---:|
| modernc | 2,887 | 56 | 6,344 | 6,344 | 0 |
| liustack | 8,054 | 58 | 6,342 | 6,342 | 0 |
