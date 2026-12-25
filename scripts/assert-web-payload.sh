#!/usr/bin/env bash
# Assert that an embedded web payload is raw-only.
#
# Usage: scripts/assert-web-payload.sh <web.tar.gz> [source-web-root]
#
# The release contract (Owner decision, jixoai/keel#59): web.tar.gz carries the
# raw web tree only, with no .gz/.br sidecars, and always contains index.html.
# The standalone keel-web-<version>.zip is a different artifact and keeps all
# three encodings, so this script never inspects it.
#
# When source-web-root is given, the number of raw files in that tree (all
# files except .gz/.br) must equal the number of file entries in the archive.
# The web-client job passes the packaged site; the release job has only the
# downloaded archive and relies on the structural checks.
#
# Follow-up hardening (not this change): the comparison is a count, not a
# filename diff; sidecar matching is lowercase-only; and find does not follow
# symlinks, so a symlinked raw source file would not be counted.
set -euo pipefail

archive="${1:-}"
source_root="${2:-}"
if [ -z "$archive" ]; then
  echo "usage: $0 <web.tar.gz> [source-web-root]" >&2
  exit 2
fi
if [ ! -f "$archive" ]; then
  echo "::error::web payload not found: $archive"
  exit 1
fi

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
entries="$tmp/entries"
tar -tzf "$archive" > "$entries"

if grep -Eq '\.(gz|br)$' "$entries"; then
  echo "::error::$archive contains .gz/.br sidecars; the embedded web payload must be raw-only"
  grep -E '\.(gz|br)$' "$entries" | sed -n '1,10p'
  exit 1
fi
if ! grep -Eq '(^|/)index\.html$' "$entries"; then
  echo "::error::$archive has no index.html"
  exit 1
fi

files="$(awk '!/\/$/' "$entries" | wc -l | tr -d ' ')"
if [ -n "$source_root" ]; then
  if [ ! -d "$source_root" ]; then
    echo "::error::source web root not found: $source_root"
    exit 1
  fi
  raw="$(find "$source_root" -type f ! -name '*.gz' ! -name '*.br' | wc -l | tr -d ' ')"
  if [ "$files" != "$raw" ]; then
    echo "::error::$archive has $files files but $source_root has $raw raw files (excluding .gz/.br)"
    exit 1
  fi
  echo "✓ raw-only web payload: $files files, 0 sidecars, index.html present, source raw count $raw"
else
  echo "✓ raw-only web payload: $files files, 0 sidecars, index.html present"
fi
