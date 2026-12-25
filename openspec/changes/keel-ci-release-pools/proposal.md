# Proposal: keel-ci-release-pools

> Issue: jixoai/keel#212 (P1, `track:infra`). The release-chain slice: runner
> variables instead of fixed labels, `native-windows` split out of
> `native-macos`, and the Go targets built in parallel with a hash-verified
> handoff. Split from the test-time work (`task/keel-ci-212`) so the publish
> path can be reviewed on its own.

## Why

v0.17.0 run `48964530790` measured `native-macos` at 33m34s: 0.1m for arm64,
14.9m for x86_64 and 15.7m for the Windows cross-build, all sequential in one
macOS job. The Windows client has nothing to do with macOS; it only waited for
the queue slot. The five Go targets then built one after another inside the
`release` job (2.87m), and that job also did the aggregation.

Two further facts drive the runner half of this change:

- The repository has no self-hosted runners and no repository variables today
  (`gh api repos/jixoai/keel/actions/runners` → `total_count: 0`, likewise
  `/actions/variables`). Hosted-only is the current reality, so any change
  must keep working with no variables set.
- A self-hosted job whose labels match no runner is **not** bounded by
  `timeout-minutes` (the clock starts at pickup) and is only cancelled after 24
  hours in queue. A hardcoded self-hosted label is therefore a hang, not a
  slower run. Selection must be fail-open.

The Owner's direction (#212 comment) is: generic approach, no fixed labels,
exploit stateful self-hosted runners when they exist.

## What Changes

- `.github/workflows/ci.yml` `test-windows` and `.github/workflows/release.yml`
  `native-macos` / `native-windows`: `runs-on` becomes
  `${{ fromJSON(vars.WIN_POOL || '["windows-latest"]') }}` and
  `${{ fromJSON(vars.MACOS_POOL || '["macos-15"]') }}`. Unset means hosted.
  `WIN_POOL`'s documented default is `["self-hosted","Windows","X64"]`,
  `MACOS_POOL`'s is `["self-hosted","macOS"]`; setting the variable is the
  Owner's switch.
- `clean: ${{ runner.environment != 'self-hosted' }}` on checkout, so a
  stateful pool keeps its working tree and a hosted job still starts clean.
  `actions/cache` stays for hosted runners; on self-hosted the fixed
  `~/.cache/keel/nsh-target-*` dirs are reused in place. Cache keys include the
  NSH version, the Rust toolchain, the runner architecture and `web/nsh.lock`;
  no secrets are cached.
- `native-windows` is its own job (`WIN_POOL`); `native-macos` builds arm64 and
  x86_64 only.
- `scripts/native-client-package` (new, pure Go): packs and verifies the Windows
  client archive (PE32+ x86-64, bundle, tray icon, capability grants, tagged
  version) so the job needs neither zip/unzip/grep nor a working bash/PowerShell
  on the pool. `scripts/package-native-windows.sh` calls the same tool.
- `release.yml`: `version-gate` runs first; `go-build` is a five-leg matrix
  (linux amd64/arm64, darwin amd64/arm64, windows amd64) where each leg builds
  one target and prints a SHA-256 sidecar; `release` only aggregates,
  re-verifies every handed-off hash, applies the size guardrails, writes
  `SHA256SUMS.txt` and publishes.
- `docs/RELEASE.md` documents the split, the pool variables and the fallbacks.

## Capabilities

### New Capabilities

(none)

### Modified Capabilities

- `ci`: a runner-pool requirement (variables with hosted fallbacks).
- `release-distribution`: a parallel-native-and-Go-build requirement with a
  hash-verified handoff.

## Impact

- Release wall clock: `native-macos` drops the 15.7m Windows cross-build
  (measured), and the Go targets (~2.9m serial) become one parallel step
  bounded by the slowest leg. On hosted runners the release is then bounded by
  the macOS job (~18m expected) instead of 33m34s.
- With self-hosted pools configured, the native jobs skip the archive
  download/upload of the ~1.4GB cargo target dir (measured cache size) and
  reuse the previous objects; the macOS x86_64 build is the best candidate for
  its biggest drop.
- Risk: a wrong `WIN_POOL`/`MACOS_POOL` value fails at job evaluation, not
  silently; an unset value runs hosted.
- No product code and no test content changes. Release remains tag-only and a
  published SHA is never rebuilt.
