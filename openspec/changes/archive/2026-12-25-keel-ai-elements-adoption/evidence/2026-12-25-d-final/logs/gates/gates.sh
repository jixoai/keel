#!/bin/zsh
# Gate transcript for keel-ai-elements-adoption Slice D (#604) at the fixed code commit.
# Each row carries commit=<rev-parse --short=10 HEAD> so provenance is per-row.
# The full TUI suite is a separate script (tui-full.sh next to this file; records logs/tui.log + logs/tui.done).
set -u
ROOT="${ROOT:-$(cd "$(dirname "$0")/../../../../../../.." && pwd)}"
OUT="${OUT:-$(cd "$(dirname "$0")" && pwd)}"
COMMIT="$(git -C "$ROOT" rev-parse --short=10 HEAD)"
# CAPTURE-HOST paths (not portability claims): this script reproduces the
# recorded transcript on the capture machine; adjust PATH/NODE_PATH elsewhere.
export PATH="/Users/admin/.local/bin:$HOME/.cargo/bin:$HOME/.rustup/toolchains/1.100.1-aarch64-apple-darwin/lib/rustlib/aarch64-apple-darwin/bin:$PATH"
export NODE_PATH="${NODE_PATH:-/private/tmp/keel-s2b-tools/node_modules}"
cd "$ROOT" || exit 1

run() {
  local name="$1"; shift
  local log="$OUT/$name.log"
  local t0=$(date +%s)
  "$@" >"$log" 2>&1
  local code=$?
  local dt=$(( $(date +%s) - t0 ))
  printf '%s\t%s\t%s\t%s\tcommit=%s\n' "$name" "$code" "$dt" "${(j: :):-${@}}" "$COMMIT" > "$OUT/$name.result"
  echo "[$name] exit=$code ${dt}s"
}

run check-web sh -c 'cd web && nsh check'
run check-kit sh -c 'cd web/kit && nsh check'
run check-apple sh -c 'cd web/kit/preview/canvas/apple && nsh check'
run test-web-extras sh -c 'cd web && env -u KEEL_AGENT_URL nsh test --target web src/screens/conversation.web.test.tsx src/screens/workspace-s2c.web.test.tsx src/screens/settings-nav-floating.web.test.tsx src/screens/board/board.web.test.tsx src/screens/settings-models.web.test.tsx'
run test-web-headless sh -c 'cd web && env -u KEEL_AGENT_URL nsh test src/screens/conversation.mounts.test.tsx src/ui/kit/components/toolbar-followup.test.tsx src/ui/kit/components/b2-forms.test.tsx'
run test-kit sh -c 'cd web/kit && env -u KEEL_AGENT_URL nsh test'
run test-conversation-tui sh -c 'cd web && env -u KEEL_AGENT_URL nsh test --target tui src/screens/conversation.tui.test.tsx'
run solid-glass-imports sh -c 'node scripts/solid-glass-imports.mjs --self-test && node scripts/solid-glass-imports.mjs --web web'
run kit-disposition sh -c 'node scripts/kit-disposition.mjs --self-test && node scripts/kit-disposition.mjs --web web'
run sg-no-style-override sh -c 'node scripts/sg-no-style-override.mjs --self-test && node scripts/sg-no-style-override.mjs --web web'
run gen-registry node web/kit/gen-registry.mjs --check
run pages-coverage node scripts/pages-coverage.mjs --check
run preview-boundary sh -c 'node scripts/preview-boundary.mjs --self-test && node scripts/preview-boundary.mjs --web web --kit web/kit && node scripts/preview-boundary.mjs --web web --kit web/kit --package "${AFTER_BUILD:-$ROOT/../keel-604-d-builds/after/Keel}"'
run web-tests-shards sh -c 'node scripts/web-tests-shards.mjs --check && node scripts/web-tests-shards.test.mjs'
run lint-solid-glass-web node third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs --root web
run lint-solid-glass-kit node third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs --root web/kit
run git-diff-check sh -c 'git diff --check && git diff --cached --check'
run check-citations node site/scripts/check-citations.mjs
run openspec-validate bunx --bun @fission-ai/openspec validate --strict keel-ai-elements-adoption
run ui-alignment sh -c 'node scripts/ui-alignment.mjs --self-test && node scripts/ui-alignment.mjs --web web'
run ui-doctrine-lint sh -c 'node scripts/ui-doctrine-lint.mjs --self-test && node scripts/ui-doctrine-lint.mjs --web web'
run kit-imports sh -c 'node scripts/kit-imports.mjs --self-test && node scripts/kit-imports.mjs --web web && node scripts/kit-imports.test.mjs'
run theme-stock node scripts/theme-stock-equivalence.test.mjs
run inject-web-version-check node scripts/inject-web-version.mjs --check
run parity node site/scripts/parity.mjs
run native-tui-skip sh -c 'cd web && env -u KEEL_AGENT_URL nsh test --target tui src/screens/native-chat.test.tsx'
run native-macos sh -c 'cd web && KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos src/screens/native-chat.test.tsx'
echo "ALL GATES DONE commit=$COMMIT" > "$OUT/all.done"
