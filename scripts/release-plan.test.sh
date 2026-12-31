#!/usr/bin/env bash
# Regression fixture for scripts/release-plan.sh (issue #763): the release
# workflow classifies a tag before any build, so a misclassification (an alpha
# tag that builds five targets, or a prerelease accepted as stable) must fail
# here instead of at publish time.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
plan="$root/scripts/release-plan.sh"
fail() { echo "release-plan fixture: FAIL: $*" >&2; exit 1; }
expect_eq() { [ "$1" = "$2" ] || fail "$3: got '$1', want '$2'"; }

# 1. Stable tag: five targets, base == version, alpha=false.
out="$(bash "$plan" --tag v0.41.0)"
expect_eq "$(printf '%s\n' "$out" | sed -n 's/^alpha=//p')" "false" "stable alpha flag"
expect_eq "$(printf '%s\n' "$out" | sed -n 's/^version=//p')" "0.41.0" "stable version"
expect_eq "$(printf '%s\n' "$out" | sed -n 's/^base=//p')" "0.41.0" "stable base"
targets="$(printf '%s\n' "$out" | sed -n 's/^targets=//p')"
expect_eq "$(printf '%s' "$targets" | grep -o '"goos"' | wc -l | tr -d ' ')" "5" "stable target count"
for want in linux darwin windows; do
  printf '%s' "$targets" | grep -q "\"goos\":\"$want\"" || fail "stable targets missing $want"
done

# 2. Alpha tag: exactly darwin/arm64 + windows/amd64, base != version.
out="$(bash "$plan" --tag v0.41.0-alpha.1)"
expect_eq "$(printf '%s\n' "$out" | sed -n 's/^alpha=//p')" "true" "alpha flag"
expect_eq "$(printf '%s\n' "$out" | sed -n 's/^version=//p')" "0.41.0-alpha.1" "alpha version"
expect_eq "$(printf '%s\n' "$out" | sed -n 's/^base=//p')" "0.41.0" "alpha base"
targets="$(printf '%s\n' "$out" | sed -n 's/^targets=//p')"
expect_eq "$(printf '%s' "$targets" | grep -o '\"goos\"' | wc -l | tr -d ' ')" "2" "alpha target count"
expect_eq "$targets" '[{"goos":"darwin","goarch":"arm64"},{"goos":"windows","goarch":"amd64"}]' "alpha targets"

# 3. Invalid tags fail closed and name the tag.
for bad in v0.41.0-alpha.0 v0.41.0-alpha.01 v0.41.0-rc.1 v0.41.0-beta.1 0.41.0-alpha.1 v0.41.0-alpha 0.41.0-alpha.1.2; do
  if bash "$plan" --tag "$bad" >/dev/null 2>&1; then
    fail "accepted invalid tag $bad"
  fi
done

# 4. --github-output appends key=value lines to GITHUB_OUTPUT.
tmp="$(mktemp "${TMPDIR:-/tmp}/release-plan-out.XXXXXX")"
trap 'rm -f "$tmp"' EXIT
GITHUB_OUTPUT="$tmp" bash "$plan" --tag v0.41.0-alpha.2 --github-output >/dev/null
grep -qx 'alpha=true' "$tmp" || fail "GITHUB_OUTPUT missing alpha=true"
grep -qx 'version=0.41.0-alpha.2' "$tmp" || fail "GITHUB_OUTPUT missing version"

# 5. release-alpha.sh argument guards run before any network/git fetch:
# --help prints only comments, and a leading-zero serial is refused.
alpha="$root/scripts/release-alpha.sh"
help_out="$(bash "$alpha" --help)"
printf '%s\n' "$help_out" | grep -q '^Usage: scripts/release-alpha.sh' || fail "--help lost the usage line"
if printf '%s\n' "$help_out" | grep -q '^set -euo pipefail\|^die()'; then
  fail "--help leaked non-comment lines: $help_out"
fi
if bash "$alpha" 08 --dry-run >/dev/null 2>"$root/.release-alpha-err.$$"; then
  rm -f "$root/.release-alpha-err.$$"
  fail "accepted leading-zero serial 08"
else
  grep -q 'leading zeros' "$root/.release-alpha-err.$$" || fail "leading-zero error missing: $(cat "$root/.release-alpha-err.$$")"
  rm -f "$root/.release-alpha-err.$$"
fi

echo "release-plan fixture: OK"
