# Evidence for #400 (shard auto-placement)

Commands run at the PR head `ec6e4d92` on this machine (Node 26.15.0,
go1.27.5, darwin/arm64). Every line below is command output, not an estimate;
the gate block was captured at `34f1ac96` (same code plus the rebase's extra
web test file, so the two manifest checks read 165 files / 1506 citations at
the final head — both numbers appear verbatim in "Live drift" below).

### Rule
sha256(path) hex, new entries in ascending digest order each to the least-loaded group, ties broken by digest mod the tied group count (names sorted)

### Fixture digests (sha256, UTF-8 path)
github.com/jixoai/keel/internal/webpush  ac84da92d8ac4608820db95a06429d177b070dd4cd53f120ab1dbc3b1ca057c7  mod3=2
github.com/jixoai/keel/internal/fetchurl  c9efdbf8baef9c3c6173f8f724d0bdf64b31c3d16612c49678a7b21fdb7d0563  mod3=0
github.com/jixoai/keel/internal/delta  741c165f7d71f724fff805b3f4c8c56c4a58553707473bf4fc8cec7232f2e3b5  mod3=2

### Real regression: the manifest that predates the two packages
internal/webpush -> b (sha256 ac84da92d8ac4608820db95a06429d177b070dd4cd53f120ab1dbc3b1ca057c7)
internal/fetchurl -> c (sha256 c9efdbf8baef9c3c6173f8f724d0bdf64b31c3d16612c49678a7b21fdb7d0563)
errors: 0  reversed input identical: true  counts: a=48 b=49 c=50

### Gates
$ node scripts/shard-autogroup.test.mjs
shard-autogroup fixtures: ok
(exit 0)
$ node scripts/race-shards.test.mjs
race-shards fixtures: ok
(exit 0)
$ node scripts/web-tests-shards.test.mjs
web-tests shards fixtures: ok
(exit 0)
$ node scripts/race-shards.mjs --check
race-shards: 147 packages (a=48, b=49, c=50); union equals go list ./... and no package is duplicated
(exit 0)
$ node scripts/web-tests-shards.mjs --check
web-tests shards: 165 files (a=58, b=55, c=52); union matches git ls-files and the tree; no duplicates
(exit 0)
$ node scripts/race-shards.mjs --diff
## diff: effective split minus go list (must be empty)

race-shards: union equals go list ./... exactly (0 missing, 0 extra; 0 auto-assigned)
(exit 0)
$ /Users/admin/go/bin/actionlint .github/workflows/ci.yml

(exit 0)
$ bunx openspec validate keel-ci-parallel --strict
Change 'keel-ci-parallel' is valid
(exit 0)
$ go build ./...

(exit 0)
$ node site/scripts/check-citations.mjs
citations checked: 1506
CITATIONS OK (1506)
(exit 0)

### Missing toolchain (review P0, run 49691978231)

The first head failed all three race jobs on my own fixture
(`a missing go binary fails the check: 0 !== 1`). A fixture that trimmed `PATH`
passed on this laptop (`go` lives at `/Users/admin/sdk/go/bin`) and exited 0 on
the runner, which still resolved `go` through its own GOROOT/absolute link. The
fixture premise was wrong, not the check: a PATH scrub cannot make a tool
unavailable on a machine that has it linked absolutely.

Reproduced locally, then fixed with a seam the script honours:

```
$ PATH=/tmp/keel400-sim:/usr/bin:/bin node scripts/race-shards.mjs --check
(exit 0)   # a reachable `go` makes the PATH-only premise vacuously true
$ KEEL_GO_BIN=/nonexistent/keel-400-no-go PATH=/tmp/keel400-sim:/usr/bin:/bin node scripts/race-shards.mjs --check
race-shards: could not run the check: could not run `/nonexistent/keel-400-no-go list ./...` (KEEL_GO_BIN or PATH): spawnSync /nonexistent/keel-400-no-go ENOENT
race-shards: fix: node scripts/race-shards.mjs --generate && node scripts/web-tests-shards.mjs --generate
(exit 1)
```

`KEEL_GO_BIN` is unset in CI and on a developer machine, so the default path is
unchanged; it is honoured by both `go list ./...` and `go test` in `run
<group>`. The fixture now also has a positive control (`KEEL_GO_BIN=go` and no
seam both exit 0 with the real proof), so exit 1 is attributable to the bogus
binary. The assertion stayed at exit 1 — the failure mode was made real, not
weakened.

### The auto-placed package is actually executed

The point is not only that `--check` passes: `run <group>` must include the
auto-placed package in the command it executes. With the manifest that omits
`internal/fetchurl`, `--print c` (the same effective split `run c` executes)
contains it:

```
$ ... manifest without internal/fetchurl ...
$ node scripts/race-shards.mjs --print c | tr ' ' '\n' | grep -c fetchurl
1
$ node scripts/race-shards.mjs --print c | tr ' ' '\n' | grep fetchurl
github.com/jixoai/keel/internal/fetchurl
```

### Coverage: the two failure modes the issue names

- `internal/webpush` (from #380) red PR #392: with the manifest that
  predates it, `--check` auto-assigns it to b and exits 0; #392 was red
  only because the old code errored instead of placing.
- `internal/fetchurl` (from #393) red PR #399 (run 153009915853,
  `race-shards: not assigned to any group: github.com/jixoai/keel/internal/fetchurl`):
  same input, `--check` auto-assigns it to c and exits 0.

### Not lowered

- `go test -race -p 1 -timeout 30m` per group, unchanged (`run` passes
  the effective group list to the same command).
- Each race job still has its own PostgreSQL service and database.
- Every package in `go list ./...` still runs exactly once.
- Web shards still run the full no-path `nsh test --target tui` with
  the other shards moved out; the file-count semantics are unchanged
  (a new file adds one file to one shard, the shard totals still sum to
  the tracked set).
- `--check` still fails on a duplicate, a declared entry outside the
  tree/module, a bad group set, an unfillable empty group, a disk/manifest
  mismatch and a missing tool; each block ends with the exact command.

### Live drift while this PR was open

`origin/main` advanced twice during the work (#402 `80f655d3`, #398 `cadd96b3`),
which is the exact multi-session situation the issue describes. #398 hand-added
`src/screens/approval-batch.tui.test.tsx` to `scripts/web-tests-shards.json`;
#402 did not touch the manifests. This branch was rebased (no merge commit).

Resolving the pre-#398 manifest against the rebased tree (the manifest this
branch carried before the rebase) placed that file itself:

```
auto: src/screens/approval-batch.tui.test.tsx -> c (sha256 2cc0949ec6be286d…, mod3=2)
counts: a=58 b=55 c=52
reversed input identical: true
errors: []
```

The hand edit and the hash rule agree on the shard (c), so a regeneration is
not needed for this file and no declared member moved. `--check` on the merged
tree is green without a regeneration:

```
$ node scripts/race-shards.mjs --check
race-shards: 147 packages (a=48, b=49, c=50); union equals go list ./... and no package is duplicated
$ node scripts/web-tests-shards.mjs --check
web-tests shards: 165 files (a=58, b=55, c=52); union matches git ls-files and the tree; no duplicates
```
