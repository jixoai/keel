#!/usr/bin/env bash
# Release plan: classify a tag, derive the version facts and the go-build
# target matrix for the release workflow (issue #763).
#
#   stable: vX.Y.Z            -> all five targets, version == binary version
#   alpha:  vX.Y.Z-alpha.N    -> darwin/arm64 + windows/amd64 only; source
#                                constant stays base X.Y.Z (no bump, no prep PR)
#                                and the release build stamps full version
#
# Usage: scripts/release-plan.sh --tag <tag> [--github-output]
# Prints key=value lines (tag, version, base, alpha, targets) to stdout.
# --github-output appends them to $GITHUB_OUTPUT for the workflow.
set -euo pipefail

tag=""
github_output=0
while [ "$#" -gt 0 ]; do
  case "$1" in
    --tag)
      [ "$#" -ge 2 ] || { echo "release-plan: --tag needs a value" >&2; exit 2; }
      tag=$2
      shift 2
      ;;
    --github-output)
      github_output=1
      shift
      ;;
    *)
      echo "release-plan: unexpected argument: $1" >&2
      exit 2
      ;;
  esac
done

[ -n "$tag" ] || { echo "release-plan: --tag is required" >&2; exit 2; }

fail() { echo "release-plan: $*" >&2; exit 1; }

stable_re='^v[0-9]+\.[0-9]+\.[0-9]+$'
alpha_re='^v([0-9]+\.[0-9]+\.[0-9]+)-alpha\.([1-9][0-9]*)$'

alpha=false
version=""
base=""
targets=""

if [[ "$tag" =~ $stable_re ]]; then
  version="${tag#v}"
  base="$version"
  targets='[{"goos":"linux","goarch":"amd64"},{"goos":"linux","goarch":"arm64"},{"goos":"darwin","goarch":"arm64"},{"goos":"darwin","goarch":"amd64"},{"goos":"windows","goarch":"amd64"}]'
elif [[ "$tag" =~ $alpha_re ]]; then
  alpha=true
  base="${BASH_REMATCH[1]}"
  version="${base}-alpha.${BASH_REMATCH[2]}"
  # Alpha channel: macOS arm64 + Windows amd64 only.
  targets='[{"goos":"darwin","goarch":"arm64"},{"goos":"windows","goarch":"amd64"}]'
else
  fail "tag $tag is neither a stable vX.Y.Z release nor an alpha vX.Y.Z-alpha.N release"
fi

if [ "$github_output" = 1 ] && [ -z "${GITHUB_OUTPUT:-}" ]; then
  fail "--github-output needs GITHUB_OUTPUT"
fi
out=$(printf 'tag=%s\nversion=%s\nbase=%s\nalpha=%s\ntargets=%s\n' "$tag" "$version" "$base" "$alpha" "$targets")
printf '%s\n' "$out"
if [ "$github_output" = 1 ]; then
  printf '%s\n' "$out" >> "$GITHUB_OUTPUT"
fi
