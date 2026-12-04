#!/usr/bin/env bash
# Run the unmodified SQLite adapter/store tests against liustack through the
# modernc API shim. The production module is not edited: a git archive of HEAD
# is tested in a temporary directory with a go.work replace.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo="$(git -C "$here" rev-parse --show-toplevel)"
shim="$here/modernc-shim"
results="$here/../results"
mkdir -p "$results"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

git -C "$repo" archive HEAD | tar -x -C "$tmp"
cat > "$tmp/go.work" <<EOF
go 1.27.3

use .

replace modernc.org/sqlite => $shim
EOF

cd "$tmp"
{
  echo "# adapter tests against liustack shim"
  echo "# $(date -u +%Y-%m-%dT%H:%M:%SZ) $(go version)"
  go test -count=1 ./internal/store/sqliteadapter/ 2>&1 || true
} | tee "$results/swap-adapter.txt"

{
  echo "# store tests against liustack shim"
  echo "# $(date -u +%Y-%m-%dT%H:%M:%SZ) $(go version)"
  go test -count=1 -tags sqlite ./internal/store/... 2>&1 || true
} | tee "$results/swap-store.txt"
