#!/usr/bin/env bash
# Regression fixture for scripts/release-alpha-notes.sh (issue #771): the
# baseline must be the newest published release that points at a DIFFERENT
# commit. A stable tag of the same commit (v0.41.0 right before alpha.1) or a
# newer prerelease (behind) compares with ahead_by 0 and must be skipped, and
# when no candidate has commits the script fails closed without printing a
# placeholder body.
#
# A fake `gh` is placed on PATH; it evaluates the script's --jq filter with the
# real jq against fixture JSON, so a broken filter fails here too.
set -euo pipefail

if ! command -v jq >/dev/null 2>&1; then
  echo "release-alpha-notes fixture: SKIP (jq not installed)" >&2
  exit 0
fi

root="$(cd "$(dirname "$0")/.." && pwd)"
script="$root/scripts/release-alpha-notes.sh"
fail() { echo "release-alpha-notes fixture: FAIL: $*" >&2; exit 1; }
expect_eq() { [ "$1" = "$2" ] || fail "$3: got '$1', want '$2'"; }

tmp="$(mktemp -d "${TMPDIR:-/tmp}/release-alpha-notes-fixture.XXXXXX")"
trap 'rm -rf "$tmp"' EXIT

# Fake gh: release list reads $FAKE_GH_DIR/releases.json; compare reads
# $FAKE_GH_DIR/compare/<candidate>.json (missing file = API error, exit 1).
mkdir -p "$tmp/bin" "$tmp/fixtures"
cat > "$tmp/bin/gh" <<'FAKE'
#!/usr/bin/env bash
set -euo pipefail
dir="${FAKE_GH_DIR:?}"
cmd="${1:-}"; shift || true
jqexpr=''
args=("$@")
for ((i=0; i<${#args[@]}; i++)); do
  if [ "${args[$i]}" = "--jq" ]; then jqexpr="${args[$((i+1))]:-}"; fi
done
case "$cmd" in
  release)
    [ "${1:-}" = "list" ] || { echo "fake gh: unsupported release subcommand $*" >&2; exit 1; }
    jq -r "$jqexpr" "$dir/releases.json"
    ;;
  api)
    endpoint="${1:-}"
    case "$endpoint" in
      repos/*/compare/*)
        rest="${endpoint#repos/*/compare/}"
        candidate="${rest%%...*}"
        # The script must never probe its own tag as a baseline.
        if [ "$candidate" = "${FAKE_GH_SELF_TAG:-}" ]; then
          echo "fake gh: probed self tag $candidate" >&2
          exit 99
        fi
        file="$dir/compare/$candidate.json"
        [ -f "$file" ] || { echo "fake gh: 404 for $endpoint" >&2; exit 1; }
        jq -r "$jqexpr" "$file"
        ;;
      *) echo "fake gh: unsupported api endpoint $endpoint" >&2; exit 1 ;;
    esac
    ;;
  *) echo "fake gh: unsupported command $cmd $*" >&2; exit 1 ;;
esac
FAKE
chmod +x "$tmp/bin/gh"

# Build fixture files for one scenario:
# write_releases <tag>...  (newest first, as GitHub returns them)
write_releases() {
  local json='[]'
  for t in "$@"; do json="$(jq -c --arg t "$t" '. + [{"tagName":$t}]' <<<"$json")"; done
  jq . <<<"$json" > "$tmp/fixtures/releases.json"
}
# write_compare <candidate> <ahead_by> <behind_by> <status> [subject...]
write_compare() {
  local candidate="$1" ahead="$2" behind="$3" status="$4"; shift 4
  local commits='[]' sha=''
  for subject in "$@"; do
    sha="$(printf '%s' "$subject" | shasum -a 256 | cut -c1-40)"
    commits="$(jq -c --arg sha "$sha" --arg msg "$subject
body line" '. + [{"sha":$sha,"commit":{"message":$msg}}]' <<<"$commits")"
  done
  jq -n --argjson ahead "$ahead" --argjson behind "$behind" --arg status "$status" --argjson commits "$commits" \
    '{status: $status, ahead_by: $ahead, behind_by: $behind, commits: $commits}' \
    > "$tmp/fixtures/compare/$candidate.json"
}

run_notes() { # tag version -> captures stdout/rc into files
  local tag="$1" version="$2"
  set +e
  FAKE_GH_DIR="$tmp/fixtures" FAKE_GH_SELF_TAG="$tag" GITHUB_REPOSITORY="jixoai/keel" \
    PATH="$tmp/bin:$PATH" bash "$script" "$tag" "$version" > "$tmp/out" 2> "$tmp/err"
  rc=$?
  set -e
}

# (a) v0.41.0 at the head of the list is the same commit (identical, 0 commits):
# skip it and fall back to v0.40.0, listing its commits.
rm -rf "$tmp/fixtures/compare"; mkdir -p "$tmp/fixtures/compare"
write_releases v0.41.0-alpha.1 v0.41.0 v0.40.0
write_compare v0.41.0 0 0 identical
write_compare v0.40.0 3 0 ahead "feat: one" "fix: two" "docs: three"
run_notes v0.41.0-alpha.1 0.41.0-alpha.1
[ "$rc" -eq 0 ] || fail "(a) exited $rc: $(cat "$tmp/err")"
grep -qx '## Commits since v0.40.0' "$tmp/out" || fail "(a) wrong heading: $(cat "$tmp/out")"
expect_eq "$(grep -c '^- ' "$tmp/out")" "3" "(a) commit count"
grep -q '^- feat: one (`[0-9a-f]\{7\}`)$' "$tmp/out" || fail "(a) missing commit line: $(cat "$tmp/out")"
grep -q '^keel 0.41.0-alpha.1 (alpha)$' "$tmp/out" || fail "(a) missing title"

# (b) normal case: a newer prerelease on the same commit (identical) is skipped,
# a newer tag on another commit (behind, ahead_by 0) is skipped, and the first
# candidate with commits is chosen directly.
rm -rf "$tmp/fixtures/compare"; mkdir -p "$tmp/fixtures/compare"
write_releases v0.41.0-alpha.1 v0.42.0-alpha.1 v0.41.0-alpha.0 v0.41.0
write_compare v0.42.0-alpha.1 0 2 behind
write_compare v0.41.0-alpha.0 2 0 ahead "feat: alpha work" "fix: alpha fix"
run_notes v0.41.0-alpha.1 0.41.0-alpha.1
[ "$rc" -eq 0 ] || fail "(b) exited $rc: $(cat "$tmp/err")"
grep -qx '## Commits since v0.41.0-alpha.0' "$tmp/out" || fail "(b) wrong heading: $(cat "$tmp/out")"
expect_eq "$(grep -c '^- ' "$tmp/out")" "2" "(b) commit count"
grep -q 'v0.41.0' "$tmp/out" && grep -q '## Commits since v0.41.0$' "$tmp/out" && fail "(b) fell through to older v0.41.0"

# (c) all candidates have zero commits (identical/behind) or fail to compare:
# fail closed, non-zero exit, empty stdout, no placeholder body, error names
# the missing baseline.
rm -rf "$tmp/fixtures/compare"; mkdir -p "$tmp/fixtures/compare"
write_releases v0.41.0-alpha.1 v0.41.0 v0.42.0 v0.39.0
write_compare v0.41.0 0 0 identical "irrelevant"
write_compare v0.42.0 0 1 behind "irrelevant"
# v0.39.0 has no compare file -> API error
run_notes v0.41.0-alpha.1 0.41.0-alpha.1
[ "$rc" -ne 0 ] || fail "(c) succeeded with no commits: $(cat "$tmp/out")"
[ -s "$tmp/out" ] && fail "(c) printed a body on failure: $(cat "$tmp/out")"
grep -q 'no previous release on a different commit' "$tmp/err" || fail "(c) missing baseline error: $(cat "$tmp/err")"
grep -q 'Alpha channel prerelease' "$tmp/out" 2>/dev/null && fail "(c) leaked placeholder header"

# (c2) empty release list also fails closed.
rm -rf "$tmp/fixtures/compare"; mkdir -p "$tmp/fixtures/compare"
write_releases
run_notes v0.41.0-alpha.1 0.41.0-alpha.1
[ "$rc" -ne 0 ] || fail "(c2) succeeded on empty release list"
[ -s "$tmp/out" ] && fail "(c2) printed a body on empty release list"

# (d) markdown special characters in commit subjects are escaped, only the
# first message line is used, and the short sha is 7 chars.
rm -rf "$tmp/fixtures/compare"; mkdir -p "$tmp/fixtures/compare"
write_releases v0.41.0-alpha.1 v0.40.0
write_compare v0.40.0 2 0 ahead 'fix: `code` [link](x) *em* | pipe' 'plain subject'
run_notes v0.41.0-alpha.1 0.41.0-alpha.1
[ "$rc" -eq 0 ] || fail "(d) exited $rc: $(cat "$tmp/err")"
grep -qx -- '- fix: code link(x) em  pipe (`[0-9a-f]\{7\}`)' "$tmp/out" || fail "(d) escaping wrong: $(cat "$tmp/out")"
grep -q 'body line' "$tmp/out" && fail "(d) multiline message not reduced to first line"
grep -qx -- '- plain subject (`[0-9a-f]\{7\}`)' "$tmp/out" || fail "(d) plain subject lost"

echo "release-alpha-notes fixture: OK"
