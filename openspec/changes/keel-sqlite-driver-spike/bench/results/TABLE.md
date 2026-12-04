| shape | driver | runs | inserts/s median (min-max) | tx/s median | p50 us | p95 us | p99 us | peak RSS MiB | failures | busy |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| tx batch=1 | modernc | 3 | 7,112 (6,196-8,395) | 7,112 | 48 | 98 | 269 | 56 | 2 | 2 |
| tx batch=1 | liustack | 3 | 11,137 (9,982-11,416) | 11,137 | 4,831 | 10,559 | 14,481 | 42 | 0 | 0 |
| tx batch=10 | modernc | 3 | 6,272 (6,138-6,290) | 627 | 176 | 708 | 2,263,955 | 55 | 5 | 5 |
| tx batch=10 | liustack | 3 | 53,714 (45,549-54,702) | 5,371 | 11,366 | 18,600 | 20,918 | 41 | 0 | 0 |
| autocommit | modernc | 3 | 15,079 (12,664-15,974) | 15,080 | 44 | 109 | 4,484 | 42 | 11 | 11 |
| autocommit | liustack | 3 | 21,405 (20,725-22,248) | 21,405 | 1,814 | 9,816 | 12,360 | 96 | 0 | 0 |

busy_timeout=0 probe (one run per driver, tx batch=1):

| driver | inserts/s | successes | failures | SQLITE_BUSY | SQLITE_LOCKED |
|---|---:|---:|---:|---:|---:|
| modernc | 2,887 | 56 | 6,344 | 6,344 | 0 |
| liustack | 8,054 | 58 | 6,342 | 6,342 | 0 |
