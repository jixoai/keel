#!/usr/bin/env bash
# Generate the alpha release notes: a real commit list since the previous
# release (issue #763). Alpha releases do not require docs/releases/<tag>.md;
# their notes are derived from the repository history and never a placeholder.
#
# The baseline is the newest published release that points at a different
# commit (issue #771): a stable tag of the same commit (for example v0.41.0
# right after alpha.1) or a prerelease of the same commit compares identical
# with zero commits, so candidates are probed newest-to-oldest and the first
# one with ahead_by > 0 wins. When no candidate has commits the script fails
# closed and prints no body.
#
# Usage: GITHUB_REPOSITORY=jixoai/keel scripts/release-alpha-notes.sh <tag> <version>
# Prints the markdown body to stdout; fails when the previous release or the
# compare answer cannot be read (fail closed: no placeholder body is shipped).
set -euo pipefail

tag="${1:-}"
version="${2:-}"
[ -n "$tag" ] || { echo "release-alpha-notes: usage: release-alpha-notes.sh <tag> <version>" >&2; exit 2; }
[ -n "$version" ] || { echo "release-alpha-notes: usage: release-alpha-notes.sh <tag> <version>" >&2; exit 2; }
repo="${GITHUB_REPOSITORY:-}"
[ -n "$repo" ] || { echo "release-alpha-notes: GITHUB_REPOSITORY is required" >&2; exit 2; }

fail() { echo "release-alpha-notes: $*" >&2; exit 1; }

# The baseline is the newest published release, other than this tag, whose
# compare against this tag reports commits (ahead_by > 0). Candidates that are
# the same commit (identical, ahead_by = 0) or newer than the tag (behind,
# ahead_by = 0) are skipped.
published=$(gh release list --repo "$repo" --exclude-drafts --limit 100 --json tagName --jq '.[].tagName' 2>/dev/null) || \
  fail "cannot list releases for $repo"
previous_tag=''
while IFS= read -r candidate; do
  [ -n "$candidate" ] || continue
  [ "$candidate" = "$tag" ] && continue
  ahead=$(gh api "repos/$repo/compare/$candidate...$tag" \
    --jq '.ahead_by // 0' 2>/dev/null) || ahead=''
  case "$ahead" in
    ''|*[!0-9]*) continue ;; # unreadable compare (missing tag / API error): skip
  esac
  if [ "$ahead" -gt 0 ]; then
    previous_tag=$candidate
    break
  fi
done <<EOF
$published
EOF
[ -n "$previous_tag" ] || fail "no previous release on a different commit for $repo; alpha notes need a baseline tag"

# Commit subjects are free text: escape the markdown characters that would
# break the list (code spans, links, emphasis) before they enter the body.
commits=$(gh api "repos/$repo/compare/$previous_tag...$tag" \
  --jq '.commits[] | "- " + ((.commit.message | split("\n")[0]) | gsub("[`\\[\\]*|]"; "")) + " (`" + .sha[0:7] + "`)"') || \
  fail "cannot compare $previous_tag...$tag"
[ -n "$commits" ] || fail "compare $previous_tag...$tag returned no commits"

cat <<EOF
keel $version (alpha)

> Alpha channel prerelease — macOS arm64 and Windows x64 only. It is not the stable release; installers and the stable update channel ignore it.
> Try it with \`keel update --channel alpha\` (or \`KEEL_UPDATE_CHANNEL=alpha\`).

## Commits since $previous_tag

$commits
EOF
