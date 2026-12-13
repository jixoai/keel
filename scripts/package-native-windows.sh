#!/usr/bin/env bash
# Cross-package the NSH Windows native client and embed it as the Go asset.
#
# NSH 0.9 builds the Windows runner with Rust/MSVC. cargo-xwin supplies the
# Windows SDK/CRT and lld-link; the rustup shim below keeps a custom cargo fork
# off PATH, exactly like scripts/package-native.sh does for macOS. The runner is
# x86_64 because the Go Windows release target is windows/amd64.
#
# Toolchain probing, the archive and its verification are all pure Go
# (`go run ./scripts/native-client-package`): a Windows self-hosted pool that
# builds this has no guaranteed POSIX archive/search tools and may have no
# usable bash. This script keeps only the environment setup and the NSH call.
#
# Usage: scripts/package-native-windows.sh [out-dir] [archive-path]
# Env:   NSH_RUST_TOOLCHAIN=1.100.1-<host> (default: the host triple)
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
out="${1:-$root/web/.nsh/out-native-windows}"
archive="${2:-$root/cmd/keel/assets/client.zip}"

# probe prints host= and toolchain= as soon as they are resolved, then asserts
# nsh 0.9.x and the toolchain. The first call may therefore fail only because
# the pinned toolchain is not installed yet; install it and re-run below.
probe_output="$(cd "$root" && go run ./scripts/native-client-package probe 2>&1)" || true
host=
toolchain=
while IFS='=' read -r key value; do
  case "$key" in
    host) host="$value" ;;
    toolchain) toolchain="$value" ;;
  esac
done <<EOF
$probe_output
EOF
if [ -z "$host" ] || [ -z "$toolchain" ]; then
  printf '%s\n' "$probe_output" >&2
  echo "package-native-windows: toolchain probe failed" >&2
  exit 1
fi

if ! command -v nsh >/dev/null 2>&1; then
  echo "package-native-windows: nsh 0.9.x is required" >&2
  exit 1
fi
if ! command -v rustup >/dev/null 2>&1; then
  echo "package-native-windows: rustup is required (NSH builds its Rust runner)" >&2
  exit 1
fi

have_toolchain=
while IFS= read -r line; do
  case "$line" in
    "$toolchain"*) have_toolchain=1; break ;;
  esac
done < <(rustup toolchain list)
if [ -z "$have_toolchain" ]; then
  rustup toolchain install "$toolchain" --profile minimal
fi
# The final probe must pass both assertions before the build starts.
probe_output="$(cd "$root" && go run ./scripts/native-client-package probe)" || {
  printf '%s\n' "$probe_output" >&2
  exit 1
}

rustup target add x86_64-pc-windows-msvc --toolchain "$toolchain" >/dev/null
# cc-rs resolves llvm-ar from the rustlib bin directory for the MSVC target.
if ! rustup component add llvm-tools --toolchain "$toolchain" >/dev/null 2>&1; then
  echo "package-native-windows: the $toolchain toolchain has no llvm-tools component" >&2
  exit 1
fi

if ! rustup run "$toolchain" cargo xwin --version >/dev/null 2>&1; then
  echo "package-native-windows: installing cargo-xwin for $toolchain"
  rustup run "$toolchain" cargo install --locked cargo-xwin
fi

# A developer machine may have a custom `cargo` fork first on PATH; NSH and
# cargo-xwin must use the pinned toolchain and its LLVM tools.
shim="$(mktemp -d)"
trap 'rm -rf "$shim"' EXIT
cat >"$shim/cargo" <<EOF
#!/bin/sh
exec rustup run "$toolchain" cargo "\$@"
EOF
cat >"$shim/rustc" <<EOF
#!/bin/sh
exec rustup run "$toolchain" rustc "\$@"
EOF
chmod +x "$shim/cargo" "$shim/rustc"
rustbin="$(rustup run "$toolchain" rustc --print sysroot)/lib/rustlib/$toolchain/bin"
# nsh comes from PATH (the official setup action in CI, the user's install
# locally); only the shimmed rustup toolchain is prepended here.
export PATH="$shim:$rustbin:$HOME/.cargo/bin:$PATH"
export RUSTUP_TOOLCHAIN="$toolchain"

export CARGO_TARGET_DIR="${CARGO_TARGET_DIR:-$root/web/.nsh/target-native-windows}"
# NSH's release profile sets strip=debuginfo, which produces a malformed
# proc-macro dylib on this toolchain; override the profile.
export CARGO_PROFILE_RELEASE_STRIP=none

(cd "$root/web" && nsh package --target windows -o "$out")
# NSH writes <out>/<AppName>/ (runner + nsh bundle) plus its own archive and
# optional Inno Setup script. The payload is the app directory's contents, so
# extraction yields client/Keel.exe and client/nsh/... with no wrapper folder.
app="$out/Keel"
test -f "$app/Keel.exe" || {
  echo "package-native-windows: no Keel.exe runner at $app" >&2
  exit 1
}
test -d "$app/nsh" || {
  echo "package-native-windows: no nsh bundle beside $app/Keel.exe" >&2
  exit 1
}

# Archive the app directory without a wrapping folder, then read the archive
# back and assert the runner, bundle, tray icon and capability grants. The
# helper prints the archive path and size.
(cd "$root" && go run ./scripts/native-client-package archive "$app" "$archive")
(cd "$root" && go run ./scripts/native-client-package verify "$archive")
