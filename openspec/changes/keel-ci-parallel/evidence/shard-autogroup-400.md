# Evidence for #400 (shard auto-placement)

Commands run at the final PR head on this machine (Node 26.15.0, go1.27.5,
darwin/arm64). Every line below is command output, not an estimate. The gate
block at the bottom of this file is the one re-run after the review-P1 fix, so
its numbers are the final head's (165 web files, 1506 citations).

### Rule
x = sha256(path) mod sum(weight), weight = (max declared load + 1) - declared load (integer tenths, gcd-reduced, walked over the sorted group names); equal declared loads reduce to groupNames[digest mod N]; placement is a pure function of the entry and the DECLARED baseline — never of sibling undeclared entries or input order

### Fixture digests (sha256, UTF-8 path)
github.com/jixoai/keel/internal/webpush  ac84da92d8ac4608820db95a06429d177b070dd4cd53f120ab1dbc3b1ca057c7  (equal-load slot = digest mod 3 = 2)
github.com/jixoai/keel/internal/fetchurl  c9efdbf8baef9c3c6173f8f724d0bdf64b31c3d16612c49678a7b21fdb7d0563  (equal-load slot = digest mod 3 = 0)
github.com/jixoai/keel/internal/delta  741c165f7d71f724fff805b3f4c8c56c4a58553707473bf4fc8cec7232f2e3b5  (equal-load slot = digest mod 3 = 2)

### Real regression: the manifest that predates the two packages
The declared baseline at the shipped weights is not exactly equal (loads
575.8 / 573.8 / 574.8 = group a / b / c), so the weights are not the plain
one-unit-each case:

```
loads (a, b, c): 575.8, 573.8, 574.8
weights:         [1, 3, 2]      (cap = 5768 tenths; raw 10/30/20 -> gcd 10)
total:           6              bounds [1, 4, 6]
internal/webpush  ac84da92d8ac4608…  x = digest mod 6 = 5  -> c
internal/fetchurl c9efdbf8baef9c3c…  x = digest mod 6 = 3  -> b
```

errors: 0  reversed input identical: true  counts: a=48 b=49 c=50

### Sibling independence (review P1)
The first rule re-balanced a running load after each placement, so an unknown
entry's group depended on which other unknowns existed (reviewer sweep: 435 of
870 ordered pairs moved; pre-#400 manifest, `fetchurl` alone -> b, with
`webpush` -> c). The fix computes the weights from the DECLARED baseline once
(`cap = max(declared load) + 1`, `weight = cap - load`, tenths and gcd-reduced)
and maps `digest mod sum(weight)` through the cumulative bounds over sorted
group names — no state between entries.

Reviewer's acceptance sweep, re-run at this head over 200 synthetic entries
against an equal-load declared baseline:

```
{"pairs":79600,"moves":0}
together: webpush->c,fetchurl->b
webpush alone: webpush->c
fetchurl alone: fetchurl->b
reversed: webpush->c,fetchurl->b
```

The real pair lands in `c` and `b` alone, together, and with the input reversed;
adding any second unknown never moves the first. The same property is asserted
in `scripts/shard-autogroup.test.mjs` (`assert.equal(moves, 0)` over all
200×199×2 ordered pairs) and pinned for the real packages in
`scripts/race-shards.test.mjs`.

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
$ node scripts/race-shards.mjs --diff | tail -2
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
`internal/fetchurl`, `--print b` (the same effective split `run b` executes)
contains it, and `--check` names the placement:

```
$ node scripts/race-shards.mjs --check
race-shards: auto-assigned github.com/jixoai/keel/internal/fetchurl -> b (sha256 c9efdbf8baef9c3c6173f8f724d0bdf64b31c3d16612c49678a7b21fdb7d0563; x = sha256(path) mod sum(weight), weight = (max declared load + 1) - declared load, walked over the group names in sorted order (a pure function of the entry and the declared manifest))
race-shards: 147 packages (a=48, b=49, c=50); union equals go list ./... and no package is duplicated, 1 auto-assigned
$ node scripts/race-shards.mjs --print b | tr ' ' '\n' | grep fetchurl
github.com/jixoai/keel/internal/fetchurl
```

### Coverage: the two failure modes the issue names

- `internal/webpush` (from #380) red PR #392: with the manifest that
  predates it, `--check` auto-assigns it to c and exits 0; #392 was red
  only because the old code errored instead of placing.
- `internal/fetchurl` (from #393) red PR #399 (run 153009915853,
  `race-shards: not assigned to any group: github.com/jixoai/keel/internal/fetchurl`):
  same input, `--check` auto-assigns it to b and exits 0.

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
auto: src/screens/approval-batch.tui.test.tsx -> c (sha256 2cc0949ec6be286d…, equal-count slot = digest mod 3 = 2)
counts: a=58 b=55 c=51 -> c=52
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
