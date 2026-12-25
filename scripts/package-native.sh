#!/usr/bin/env bash
# Package the NSH macOS native client and embed it as the Go asset.
#
# The native app is the same TSX/design system as the web build; NSH compiles
# it against the AppKit host. NSH 0.11 builds its release runner with Rust, so
# the toolchain is pinned here. The release profile's `strip=debuginfo`
# produces a malformed proc-macro dylib on this toolchain, so `strip=none` is
# part of the build contract, not an optimization knob.
#
# Usage: scripts/package-native.sh [out-dir]
# Env:   NSH_NATIVE_ARCH=arm64|x86_64|universal (default arm64)
#        NSH_RUST_TOOLCHAIN=1.100.1-aarch64-apple-darwin
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
out="${1:-$root/web/.nsh/out-native}"
arch="${NSH_NATIVE_ARCH:-arm64}"
host="$(rustup run stable rustc -vV 2>/dev/null | sed -n 's/^host: //p')"
toolchain="${NSH_RUST_TOOLCHAIN:-1.100.1-${host:-aarch64-apple-darwin}}"

if ! command -v nsh >/dev/null 2>&1; then
  echo "package-native: nsh 0.11.x is required" >&2
  exit 1
fi
nsh_version="$(nsh --version 2>/dev/null | awk '{print $2}')"
case "$nsh_version" in
  0.11.*) ;;
  *)
    echo "package-native: nsh 0.11.x is required (found ${nsh_version:-unknown})" >&2
    exit 1
    ;;
esac

if ! command -v rustup >/dev/null 2>&1; then
  echo "package-native: rustup is required (NSH builds its Rust runner)" >&2
  exit 1
fi
if ! rustup toolchain list | grep -q "^${toolchain}"; then
  rustup toolchain install "$toolchain" --profile minimal
fi
# Both macOS targets are installed regardless of the build host, so the same
# job can produce arm64, x86_64 or universal on either runner architecture.
rustup target add aarch64-apple-darwin x86_64-apple-darwin --toolchain "$toolchain" >/dev/null

# A developer machine may have a custom `cargo` fork first on PATH; the NSH
# runner must go through rustup so the pinned toolchain and
# CARGO_TARGET_DIR/RUSTFLAGS are honored. Shimming both cargo and rustc also
# keeps NSH's own `rustc -vV` probes on the same toolchain.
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
# nsh comes from PATH (the official setup action in CI, the user's install
# locally); only the shimmed rustup toolchain is prepended here.
export PATH="$shim:$HOME/.cargo/bin:$PATH"
export RUSTUP_TOOLCHAIN="$toolchain"

export CARGO_TARGET_DIR="${CARGO_TARGET_DIR:-$root/web/.nsh/target-native}"
# The NSH runner's release profile sets strip=debuginfo, which produces a
# malformed proc-macro dylib on this toolchain; override the profile.
export CARGO_PROFILE_RELEASE_STRIP=none

(cd "$root/web" && nsh package --target macos --arch "$arch" --sign - -o "$out")
test -x "$out/Keel.app/Contents/MacOS/Keel" || {
  echo "package-native: no Keel.app runner at $out" >&2
  exit 1
}
mkdir -p "$root/cmd/keel/assets"
COPYFILE_DISABLE=1 tar -czf "$root/cmd/keel/assets/client.tar.gz" -C "$out" Keel.app
echo "native client ($arch): $root/cmd/keel/assets/client.tar.gz ($(du -h "$root/cmd/keel/assets/client.tar.gz" | cut -f1))"
