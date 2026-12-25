#!/bin/zsh
# Full TUI suite at the fixed code commit (recorded as logs/tui.log + tui.done).
# Invocation (D.2): cd web && env -u KEEL_AGENT_URL nsh test --target tui
set -u
export PATH="/Users/admin/.local/bin:$HOME/.cargo/bin:$HOME/.rustup/toolchains/1.100.1-aarch64-apple-darwin/lib/rustlib/aarch64-apple-darwin/bin:$PATH"
ROOT="${ROOT:-$(cd "$(dirname "$0")/../../../../../../.." && pwd)}"
EV="${EV:-$ROOT/openspec/changes/keel-ai-elements-adoption/evidence/2026-12-25-d-final}"
COMMIT="${COMMIT:-$(git -C "$ROOT" rev-parse --short=10 HEAD)}"
cd "$ROOT/web" || exit 1
t0=$(date +%s)
env -u KEEL_AGENT_URL nsh test --target tui > "$EV/logs/tui.log" 2>&1
code=$?
elapsed=$(( $(date +%s) - t0 ))
printf 'tui-full\t%s\t%s\t%s\tcommit=%s\n' "$code" "$elapsed" "sh -c cd web && env -u KEEL_AGENT_URL nsh test --target tui" "$COMMIT" > "$EV/logs/gates/tui-full.result"
printf 'exit=%s elapsed=%ss commit=%s\n' "$code" "$elapsed" "$COMMIT" > "$EV/logs/tui.done"
echo "tui-full exit=$code elapsed=${elapsed}s commit=$COMMIT"
