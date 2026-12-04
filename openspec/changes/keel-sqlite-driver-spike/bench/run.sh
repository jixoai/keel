#!/usr/bin/env bash
# Run the modernc vs liustack concurrent-write benchmark into results/.
#
# Each driver is a separate module because both register the "sqlite" driver
# name. Do not merge them into one binary: the second init panics.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
results="$here/results"
mkdir -p "$results"
# Remove only benchmark outputs; probe JSONs and TABLE.md are regenerated
# separately. A stale run with different flags must never enter the medians.
rm -f "$results"/modernc-*.json "$results"/liustack-*.json
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

(
  cd "$here/modernc"
  go build -o "$tmp/bench-modernc" .
)
(
  cd "$here/liustack"
  go build -o "$tmp/bench-liustack" .
)

{
  echo "date: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
  echo "git: $(git -C "$here" rev-parse HEAD)"
  echo "go: $(go version)"
  echo "modernc: $(cd "$here/modernc" && go list -m modernc.org/sqlite)"
  echo "liustack: $(cd "$here/liustack" && go list -m github.com/liustack/sqlite)"
  echo "platform: $(uname -srm)"
  echo "loadavg_at_start: $(sysctl -n vm.loadavg 2>/dev/null || true)"
  if command -v sysctl >/dev/null 2>&1; then
    echo "cpu: $(sysctl -n machdep.cpu.brand_string 2>/dev/null || true)"
    echo "memory_bytes: $(sysctl -n hw.memsize 2>/dev/null || true)"
  fi
} > "$results/environment.txt"

run() {
  local driver="$1" label="$2"
  shift 2
  "$tmp/bench-$driver" -out "$results/$driver-$label.json" "$@" >/dev/null
  echo "ran $driver $label"
}

# Production tenant pool: the store clamps a tenant handle to 2 connections
# (internal/store/sqlite_tenant_pool.go). This is the shape a decision should
# weight; the 64-connection runs below are contention stress only.
for r in 1 2 3; do
  run modernc "prod2-r$r" -mode tx -batch 1 -workers 2 -inserts 500 -warmup 100 -busy 5s -payload 256
  run liustack "prod2-r$r" -mode tx -batch 1 -workers 2 -inserts 500 -warmup 100 -busy 5s -payload 256
done
for r in 1 2 3; do
  run modernc "prod2k-r$r" -mode tx -batch 1 -workers 2 -inserts 2000 -warmup 100 -busy 5s -payload 256
  run liustack "prod2k-r$r" -mode tx -batch 1 -workers 2 -inserts 2000 -warmup 100 -busy 5s -payload 256
done

# 64-connection contention stress: upper bound on concurrent-writer behavior,
# not the production tenant pool.
for r in 1 2 3; do
  run modernc "tx1-r$r" -mode tx -batch 1 -workers 64 -inserts 500 -warmup 100 -busy 5s -payload 256
  run liustack "tx1-r$r" -mode tx -batch 1 -workers 64 -inserts 500 -warmup 100 -busy 5s -payload 256
done

# Batched explicit transactions: 10 inserts per BEGIN IMMEDIATE.
for r in 1 2 3; do
  run modernc "tx10-r$r" -mode tx -batch 10 -workers 64 -inserts 500 -warmup 100 -busy 5s -payload 256
  run liustack "tx10-r$r" -mode tx -batch 10 -workers 64 -inserts 500 -warmup 100 -busy 5s -payload 256
done

# Autocommit: the only shape liustack's group commit merges.
for r in 1 2 3; do
  run modernc "auto-r$r" -mode autocommit -workers 64 -inserts 2000 -warmup 100 -busy 5s -payload 256
  run liustack "auto-r$r" -mode autocommit -workers 64 -inserts 2000 -warmup 100 -busy 5s -payload 256
done

# Lock-error probe: zero busy timeout makes contention visible instead of
# waiting. Reported separately; not part of the median table.
for driver in modernc liustack; do
  run "$driver" "busy0" -mode tx -batch 1 -workers 64 -inserts 100 -warmup 10 -busy 0s -payload 256
done

python3 "$here/summarize.py" "$results" > "$here/results/TABLE.md"
echo "wrote $results/TABLE.md"
