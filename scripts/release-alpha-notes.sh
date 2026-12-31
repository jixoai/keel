#!/usr/bin/env bash
# Generate the alpha release notes: a real commit list since the previous
# release (issue #763). Alpha releases do not require docs/releases/<tag>.md;
# their notes are derived from the repository history and never a placeholder.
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

# The previous release is the newest published release that is not this tag.
previous_tag=''
published=$(gh release list --repo "$repo" --exclude-drafts --limit 100 --json tagName --jq '.[].tagName' 2>/dev/null) || \
  fail "cannot list releases for $repo"
while IFS= read -r candidate; do
  [ -n "$candidate" ] || continue
  [ "$candidate" = "$tag" ] && continue
  previous_tag=$candidate
  break
done <<EOF
$published
EOF
[ -n "$previous_tag" ] || fail "no previous release found for $repo; alpha notes need a baseline tag"

# Commit subjects are free text: escape the markdown characters that would
# break the list (code spans, links, emphasis) before they enter the body.
commits=$(gh api "repos/$repo/compare/$previous_tag...$tag" \
  --jq '.commits[] | "- " + ((.commit.message | split("\n")[0]) | gsub("[`\\[\\]*|]"; "")) + " (`" + .sha[0:7] + "`)"') || \
  fail "cannot compare $previous_tag...$tag"

cat <<EOF
keel $version (alpha)

> Alpha channel prerelease — macOS arm64 and Windows x64 only. It is not the stable release; installers and the stable update channel ignore it.
> Try it with \`keel update --channel alpha\` (or \`KEEL_UPDATE_CHANNEL=alpha\`).

## Commits since $previous_tag

$commits
EOF
