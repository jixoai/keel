#!/usr/bin/env bash
# Regression fixture for the binary-size gate's unreachable-base fallback
# (issue #173). A force-push can orphan the push event's `before` commit, so the
# gate must compare against a reachable merge-base and say so, while a valid base
# keeps its exact comparison (the fallback must not weaken pull_request runs).
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
gate="$root/scripts/binary-size.sh"
work="$(mktemp -d "${TMPDIR:-/tmp}/keel-size-resolve.XXXXXX")"
trap 'rm -rf "$work"' EXIT

fail() { echo "binary-size resolve fixture: FAIL: $*" >&2; exit 1; }
expect_eq() { [ "$1" = "$2" ] || fail "$3: got '$1', want '$2'"; }

cd "$work"
git init -q -b main
git config user.email fixture@keel.invalid
git config user.name fixture
printf 'base\n' >base.txt
git add base.txt
git commit -qm 'base'
git checkout -qb feature
printf 'feature\n' >feature.txt
git add feature.txt
git commit -qm 'feature'
git checkout -q main
printf 'main\n' >main.txt
git add main.txt
git commit -qm 'main ahead'
git checkout -q feature

merge_base="$(git merge-base main HEAD)"
orphan="0123456789abcdef0123456789abcdef01234567"
if git cat-file -e "$orphan^{commit}" 2>/dev/null; then
  fail "fixture orphan unexpectedly exists"
fi

# 1. Missing base + fallback: resolves to the merge-base and explains why.
out="$(bash "$gate" --base "$orphan" --fallback-base main --print-base 2>"$work/err1")"
expect_eq "$out" "$merge_base" "missing base fallback"
grep -q "falling back to the merge-base with 'main'" "$work/err1" ||
  fail "fallback warning missing: $(cat "$work/err1")"

# 2. Valid base + fallback: the exact base wins and no fallback warning appears.
base_sha="$(git rev-parse main)"
out="$(bash "$gate" --base main --fallback-base main --print-base 2>"$work/err2")"
expect_eq "$out" "$base_sha" "reachable base"
if grep -q 'falling back' "$work/err2"; then
  fail "valid base took the fallback path"
fi

# 3. Missing base without fallback: still a loud typed failure with the hint.
if bash "$gate" --base "$orphan" --print-base >"$work/out3" 2>"$work/err3"; then
  fail "missing base without fallback should exit 2"
else
  code=$?
  [ "$code" -eq 2 ] || fail "missing base exit code = $code, want 2"
fi
grep -q "not in this clone" "$work/err3" || fail "missing-base error text absent"
grep -q -- "--fallback-base origin/main" "$work/err3" || fail "fallback hint absent"

echo "binary-size resolve fixtures: OK"
