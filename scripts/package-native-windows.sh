#!/usr/bin/env bash
# Cross-package the NSH Windows native client and embed it as the Go asset.
#
# NSH 0.9 builds the Windows runner with Rust/MSVC. cargo-xwin supplies the
# Windows SDK/CRT and lld-link; the rustup shim below keeps a custom cargo fork
# off PATH, exactly like scripts/package-native.sh does for macOS. The runner is
# x86_64 because the Go Windows release target is windows/amd64.
#
# Usage: scripts/package-native-windows.sh [out-dir] [zip-path]
# Env:   NSH_RUST_TOOLCHAIN=1.100.1-aarch64-apple-darwin
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
out="${1:-$root/web/.nsh/out-native-windows}"
archive="${2:-$root/cmd/keel/assets/client.zip}"
host="$(rustup run stable rustc -vV 2>/dev/null | sed -n 's/^host: //p')"
toolchain="${NSH_RUST_TOOLCHAIN:-1.100.1-${host:-aarch64-apple-darwin}}"

if ! command -v nsh >/dev/null 2>&1; then
  echo "package-native-windows: nsh 0.9.x is required" >&2
  exit 1
fi
nsh_version="$(nsh --version 2>/dev/null | awk '{print $2}')"
case "$nsh_version" in
  0.9.*) ;;
  *)
    echo "package-native-windows: nsh 0.9.x is required (found ${nsh_version:-unknown})" >&2
    exit 1
    ;;
esac

if ! command -v rustup >/dev/null 2>&1; then
  echo "package-native-windows: rustup is required (NSH builds its Rust runner)" >&2
  exit 1
fi
if ! rustup toolchain list | grep -q "^${toolchain}"; then
  rustup toolchain install "$toolchain" --profile minimal
fi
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
# NSH writes <out>/<AppName>/ (runner + nsh bundle) plus its own zip and an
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

# Zip the app directory without a wrapping folder, so extraction yields
# client/Keel.exe and its sibling nsh/ bundle directly.
entries=()
while IFS= read -r entry; do
  entries+=("$entry")
done < <(cd "$app" && find . -mindepth 1 -maxdepth 1 -print | sed 's|^\./||')
if [ "${#entries[@]}" -eq 0 ]; then
  echo "package-native-windows: no files to package at $app" >&2
  exit 1
fi
mkdir -p "$(dirname "$archive")"
rm -f "$archive"
(cd "$app" && zip -q -r "$archive" "${entries[@]}")
unzip -Z1 "$archive" | grep -qx 'Keel.exe' || {
  echo "package-native-windows: $archive has no top-level Keel.exe" >&2
  exit 1
}
unzip -Z1 "$archive" | grep -qx 'nsh/bundle.nshc' || {
  echo "package-native-windows: $archive has no nsh/bundle.nshc" >&2
  exit 1
}
echo "native client (windows-amd64): $archive ($(du -h "$archive" | cut -f1))"
