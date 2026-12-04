#!/usr/bin/env bash
# Run the unmodified SQLite adapter/store/pluginstorage tests against liustack
# through the modernc API shim. The production module is not edited: a git
# archive of HEAD is tested in a temporary directory with a go.work replace.
#
# Outputs are go test -json so pass/fail/skip counts are reproducible with
# count.py. The shim is deliberately weakened (no authorizer, primary Code);
# see modernc-shim/README.md.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo="$(git -C "$here" rev-parse --show-toplevel)"
shim="$here/modernc-shim"
results="$here/../results"
mkdir -p "$results"
rm -f "$results"/swap-*.json "$results"/swap-*.txt
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

git -C "$repo" archive HEAD | tar -x -C "$tmp"
cat > "$tmp/go.work" <<EOF
go 1.27.3

use .

replace modernc.org/sqlite => $shim
EOF

{
  echo "date: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
  echo "git: $(git -C "$repo" rev-parse HEAD)"
  echo "go: $(go version)"
  echo "modernc: $(cd "$here/../modernc" && go list -m modernc.org/sqlite)"
  echo "liustack: $(cd "$here/../liustack" && go list -m github.com/liustack/sqlite)"
  echo "shim: bench/swap/modernc-shim (authorizer no-op, Error.Code primary)"
  echo "code: adapter/store/pluginstorage unchanged from main; later spec/report commits do not affect it"
} > "$results/swap-meta.txt"

cd "$tmp"
go test -json -count=1 ./internal/store/sqliteadapter/ > "$results/swap-adapter.json" 2>&1 || true
go test -json -count=1 -tags sqlite ./internal/store/... > "$results/swap-store.json" 2>&1 || true
go test -json -count=1 -tags sqlite ./internal/pluginstorage/ > "$results/swap-pluginstorage.json" 2>&1 || true

python3 "$here/count.py" \
  "$results/swap-adapter.json" \
  "$results/swap-store.json" \
  "$results/swap-pluginstorage.json" > "$results/swap-counts.txt"
echo "wrote $results/swap-counts.txt"
