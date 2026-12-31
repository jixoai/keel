#!/usr/bin/env bash
# Tag and publish the next alpha release from origin/main (issue #763).
#
# Alpha tags look like v<base>-alpha.<N>, where <base> is the `version`
# constant on origin/main (cmd/keel/main.go). No release-prep PR, no version
# bump, no hand-written notes: the tag points straight at origin/main and
# release.yml builds darwin/arm64 + windows/amd64 only, marked prerelease.
#
# Usage: scripts/release-alpha.sh [N] [--dry-run]
#   N            explicit alpha serial (must be greater than every existing
#                v<base>-alpha.* tag); omitted means next = max + 1
#   --dry-run    print the tag and command that would run; change nothing
set -euo pipefail

die() { echo "release-alpha: $*" >&2; exit 1; }

serial=""
dry_run=0
while [ "$#" -gt 0 ]; do
  case "$1" in
    --dry-run) dry_run=1; shift ;;
    -h|--help)
      sed -n '2,12p' "$0" | sed 's/^# \{0,1\}//'
      exit 0
      ;;
    ''|*[!0-9]*) die "unexpected argument: $1" ;;
    *)
      [ -z "$serial" ] || die "only one alpha serial may be given"
      case "$1" in
        0|0[0-9]*) die "alpha serial must not have leading zeros (got '$1')" ;;
      esac
      serial=$1
      shift
      ;;
  esac
done

# Always compute from the remote main, never a local branch: the alpha tag
# points at origin/main.
git fetch --quiet origin main --tags
base=$(git show origin/main:cmd/keel/main.go | sed -n 's/^var version = "\([0-9][0-9]*\.[0-9][0-9]*\.[0-9][0-9]*\)"$/\1/p' | head -1)
[ -n "$base" ] || die "cannot read the version constant from origin/main:cmd/keel/main.go"

max=0
remote_tags=$(git ls-remote --tags origin "refs/tags/v${base}-alpha.*" | sed 's#.*refs/tags/##; s#\^{}$##' | sort -u)
while IFS= read -r t; do
  [ -n "$t" ] || continue
  n=${t#v${base}-alpha.}
  case "$n" in
    ''|*[!0-9]*) continue ;;
  esac
  [ "$n" -gt "$max" ] && max=$n
done <<EOF
$remote_tags
EOF

if [ -z "$serial" ]; then
  serial=$((max + 1))
else
  [ "$serial" -gt "$max" ] || die "alpha serial $serial is not greater than the latest existing $max (v${base}-alpha.${max})"
fi
tag="v${base}-alpha.${serial}"

# Validate the final tag with the same classifier the release workflow runs,
# so an invalid shape can never be pushed.
bash "$(dirname "$0")/release-plan.sh" --tag "$tag" >/dev/null || die "tag $tag is not a valid alpha release tag"

if git rev-parse -q --verify "refs/tags/$tag" >/dev/null || printf '%s\n' "$remote_tags" | grep -qx "$tag"; then
  die "tag $tag already exists"
fi
commit=$(git rev-parse origin/main)

if [ "$dry_run" = 1 ]; then
  echo "dry-run: would tag origin/main ($commit) as $tag and push it"
  echo "dry-run: git tag -a $tag $commit -m 'keel $base alpha $serial' && git push origin refs/tags/$tag"
  exit 0
fi

git tag -a "$tag" "$commit" -m "keel $base alpha $serial"
git push origin "refs/tags/$tag"
echo "pushed $tag → release.yml alpha mode (darwin/arm64 + windows/amd64, prerelease)"
echo "watch: gh run list --repo ${GITHUB_REPOSITORY:-jixoai/keel} --workflow release.yml --limit 1"
