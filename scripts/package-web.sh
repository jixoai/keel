#!/usr/bin/env bash
# Package the web client and complete the publishable web root.
#
# `nsh package --target web` emits the static site (…/Keel/) but not the host
# theme token document. `keel serve` hands that document (published as
# theme.json next to the web build) to plugin UIs through the bridge — see
# loadHostTheme in cmd/keel/plugins_bridge.go — so a site that skips this copy
# runs without plugin theme tokens. The source is web/theme.solid-glass.json,
# the same file web/nsh.json loads, so plugins and the app cannot disagree;
# the destination name stays theme.json for the bridge's published contract.
#
# Usage: scripts/package-web.sh [out-dir]   (default: web/dist/web/keel)
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
out="${1:-$root/web/dist/web/keel}"
case "$out" in
  /*) ;;
  *) out="$root/$out" ;;
esac

# nsh 0.11 builds the official nsh-extra module (speech) from Rust/wasm: use the
# rustup toolchain and its llvm-ar, and fail early with the install commands when
# wasm-bindgen is missing.
if [ -x "$HOME/.cargo/bin/cargo" ]; then PATH="$HOME/.cargo/bin:$PATH"; fi
if ! command -v nsh >/dev/null 2>&1; then
  echo "package-web: nsh 0.11.x is required" >&2
  exit 1
fi
nsh_version="$(nsh --version 2>/dev/null | awk '{print $2}')"
case "$nsh_version" in
  0.11.*) ;;
  *)
    echo "package-web: nsh 0.11.x is required (found ${nsh_version:-unknown})" >&2
    exit 1
    ;;
esac
if command -v rustc >/dev/null 2>&1; then
  rustbin="$(rustc --print sysroot)/lib/rustlib/$(rustc -vV | sed -n 's/^host: //p')/bin"
  [ -d "$rustbin" ] && PATH="$rustbin:$PATH"
fi
if ! command -v wasm-bindgen >/dev/null 2>&1; then
  echo "package-web: wasm-bindgen is required (nsh-extra web runtime):" >&2
  echo "  rustup target add wasm32-unknown-unknown && rustup component add llvm-tools" >&2
  echo "  cargo install wasm-bindgen-cli --version 0.2.130 --locked" >&2
  exit 1
fi
(cd "$root/web" && nsh package --target web -o "$out")
# The page cannot know the product version at runtime: write the binary's
# version (`cmd/keel/main.go`) and the real nsh toolchain version into the
# page so Settings → About reports facts. Fails on `web/nsh.json` drift.
node "$root/scripts/inject-web-version.mjs" "$out"
cp "$root/web/theme.solid-glass.json" "$out/Keel/theme.json"
echo "web root: $out/Keel (theme.json + injected build versions included)"
