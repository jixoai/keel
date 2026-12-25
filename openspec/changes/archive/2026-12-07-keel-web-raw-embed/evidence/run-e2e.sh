#!/usr/bin/env bash
# E2E evidence for keel-web-raw-embed.
#
# Starts the baseline (full raw+gz+br payload) and raw-only binaries with
# isolated KEEL_HOME directories on free 13610–13799 ports, records HTTP
# headers/bodies, drives the UI with headless Chrome, and stops both servers.
# Writes machine-readable JSON under $OUT; make-report.py turns it into
# report.html.
#
# Usage:
#   bash run-e2e.sh
#
# Environment:
#   E2E_BUILD_DIR   directory with keel-darwin-full-e2e and
#                   keel-darwin-raw-e2e (default: .agents/reports path)
#   E2E_WEBDIST     raw web tree used for byte comparison
#   E2E_OUT         output directory (default: run/)
#   PLAYWRIGHT_CORE playwright-core/index.mjs path
#   E2E_CHROME      Chrome executable
set -uo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$HERE/../../../.." && pwd)"
BUILD="${E2E_BUILD_DIR:-$ROOT/.agents/reports/keel/web-raw-embed/build}"
WEBDIST="${E2E_WEBDIST:-$ROOT/.agents/reports/keel/web-raw-embed/webdist/Keel}"
OUT="${E2E_OUT:-$HERE/run}"
PLAYWRIGHT_CORE="${PLAYWRIGHT_CORE:-/Users/kzf/.npm/_npx/6ddf87659f2ad8a4/node_modules/playwright-core/index.mjs}"
CHROME="${E2E_CHROME:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}"
JS_ASSET="/app.1e3b15fd93.js"
WASM_ASSET="/nsh.1d9dbf9c23.wasm"

rm -rf "$OUT"
mkdir -p "$OUT/home-full" "$OUT/home-raw-only" "$OUT/http" "$OUT/screens"
FAIL=0
SERVER_PID=""
SERVER_PORT=""

say() { printf '%s\n' "$*"; }

stop_server() {
  if [ -n "$SERVER_PID" ]; then
    /bin/kill "$SERVER_PID" 2>/dev/null || true
    for _ in $(seq 1 60); do
      /bin/kill -0 "$SERVER_PID" 2>/dev/null || break
      sleep 0.1
    done
    /bin/kill -9 "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
    say "stopped pid $SERVER_PID (port $SERVER_PORT)"
    SERVER_PID=""
  fi
  if [ -n "$SERVER_PORT" ] && lsof -nP -iTCP:"$SERVER_PORT" -sTCP:LISTEN >/dev/null 2>&1; then
    say "WARNING: port $SERVER_PORT is still listening"
    FAIL=1
  fi
}

free_port() {
  local start="$1"
  for p in $(seq "$start" 13799); do
    if ! lsof -nP -iTCP:"$p" -sTCP:LISTEN >/dev/null 2>&1; then
      printf '%s' "$p"
      return 0
    fi
  done
  return 1
}

start_variant() {
  local variant="$1" binary="$2" port="$3"
  SERVER_PORT="$port"
  KEEL_HOME="$OUT/home-$variant" "$BUILD/$binary" start --addr "127.0.0.1:$port" --no-open \
    > "$OUT/server-$variant.log" 2>&1 &
  SERVER_PID=$!
  say "started $variant pid=$SERVER_PID port=$port binary=$binary"
  for _ in $(seq 1 160); do
    if curl -fsS -o /dev/null "http://127.0.0.1:$port/"; then
      return 0
    fi
    if ! /bin/kill -0 "$SERVER_PID" 2>/dev/null; then
      say "server $variant exited before ready"
      tail -40 "$OUT/server-$variant.log"
      return 1
    fi
    sleep 0.25
  done
  say "server $variant never became ready"
  tail -60 "$OUT/server-$variant.log"
  return 1
}

curl_check() {
  local variant="$1" name="$2" req_path="$3" want_type="$4" raw_file="$5"
  local dir="$OUT/http" headers="$OUT/http/$variant-$name.headers" body="$OUT/http/$variant-$name.body"
  curl -sS -D "$headers" -o "$body" -H 'Accept-Encoding: br, gzip' \
    "http://127.0.0.1:$SERVER_PORT$req_path"
  local code ce ct cl bytes sha
  code=$(awk 'NR==1 {print $2}' "$headers")
  ce=$(tr -d '\r' < "$headers" | awk 'BEGIN{IGNORECASE=1} /^Content-Encoding:/ {print $2}')
  ct=$(tr -d '\r' < "$headers" | awk 'BEGIN{IGNORECASE=1} /^Content-Type:/ {sub(/^[^:]+: /,""); print}')
  cl=$(tr -d '\r' < "$headers" | awk 'BEGIN{IGNORECASE=1} /^Content-Length:/ {print $2}')
  bytes=$(stat -f %z "$body")
  sha=$(shasum -a 256 "$body" | awk '{print $1}')
  say "$variant $name: status=$code encoding='${ce}' type='$ct' length=$cl bytes=$bytes"
  {
    printf 'status=%s\ncontent_type=%s\ncontent_encoding=%s\ncontent_length=%s\nbody_bytes=%s\nbody_sha256=%s\n' \
      "$code" "$ct" "$ce" "$cl" "$bytes" "$sha"
  } > "$OUT/http/$variant-$name.meta"
  [ "$code" = 200 ] || { say "FAIL $variant $name status $code"; FAIL=1; }
  case "$ct" in
    "$want_type"*) ;;
    *) say "FAIL $variant $name content-type '$ct'"; FAIL=1 ;;
  esac
  if [ "$variant" = "raw-only" ]; then
    [ -z "$ce" ] || { say "FAIL raw-only $name has Content-Encoding '$ce'"; FAIL=1; }
    if [ -n "$raw_file" ] && [ -f "$raw_file" ]; then
      cmp -s "$body" "$raw_file" || { say "FAIL raw-only $name body differs from $raw_file"; FAIL=1; }
    fi
  else
    case "$name" in
      js|wasm)
        [ -n "$ce" ] || { say "FAIL full $name lost the sidecar Content-Encoding"; FAIL=1; }
        ;;
    esac
  fi
}

run_variant() {
  local variant="$1" binary="$2" port="$3"
  if ! start_variant "$variant" "$binary" "$port"; then
    FAIL=1
    stop_server
    return
  fi
  curl_check "$variant" index "/" "text/html" "$WEBDIST/index.html"
  curl_check "$variant" js "$JS_ASSET" "text/javascript" "$WEBDIST/app.1e3b15fd93.js"
  curl_check "$variant" wasm "$WASM_ASSET" "application/wasm" "$WEBDIST/nsh.1d9dbf9c23.wasm"

  local served="$OUT/home-$variant/runtime/0.11.0/web"
  if [ -d "$served" ]; then
    local sidecars
    sidecars=$(find "$served" -type f \( -name '*.gz' -o -name '*.br' \) | wc -l | tr -d ' ')
    say "$variant: extracted sidecars=$sidecars tree=$served"
    printf '%s\n' "$sidecars" > "$OUT/http/$variant-sidecars.txt"
    if [ "$variant" = "raw-only" ] && [ "$sidecars" != 0 ]; then
      say "FAIL raw-only extracted tree contains sidecars"
      FAIL=1
    fi
    if [ "$variant" = "full" ] && [ "$sidecars" = 0 ]; then
      say "FAIL full extracted tree should contain sidecars"
      FAIL=1
    fi
  else
    say "FAIL $variant: no extracted web tree at $served"
    FAIL=1
  fi

  E2E_BASE="http://127.0.0.1:$port" E2E_VARIANT="$variant" E2E_OUT="$OUT/screens" \
    PLAYWRIGHT_CORE="$PLAYWRIGHT_CORE" E2E_CHROME="$CHROME" \
    E2E_JS_ASSET="$JS_ASSET" E2E_WASM_ASSET="$WASM_ASSET" \
    node "$HERE/browser-check.mjs"
  if [ $? -ne 0 ]; then
    say "FAIL browser check for $variant"
    FAIL=1
  fi
  stop_server
}

BASE_PORT=$(free_port 13791) || { say "no free port in 13791..13799"; exit 1; }
RAW_PORT=$(free_port $((BASE_PORT + 1))) || { say "no second free port"; exit 1; }

say "build dir: $BUILD"
say "webdist:   $WEBDIST"
run_variant full keel-darwin-full-e2e "$BASE_PORT"
run_variant raw-only keel-darwin-raw-e2e "$RAW_PORT"

{
  printf 'variant\tbytes\tsha256\n'
  for f in "$BUILD/keel-darwin-full-e2e" "$BUILD/keel-darwin-raw-e2e"; do
    [ -f "$f" ] && printf '%s\t%s\t%s\n' "$(basename "$f")" "$(stat -f %z "$f")" "$(shasum -a 256 "$f" | awk '{print $1}')"
  done
  for z in "$BUILD"/*.zip; do
    [ -f "$z" ] && printf '%s\t%s\t%s\n' "$(basename "$z")" "$(stat -f %z "$z")" "$(shasum -a 256 "$z" | awk '{print $1}')"
  done
} > "$OUT/sizes.tsv"
cat "$OUT/sizes.tsv"

# The isolated homes carry generated secret keys and the response bodies
# include the multi-megabyte wasm; both stay out of the committed evidence.
# The sizes, SHAs, headers and screenshots above are the evidence.
rm -rf "$OUT"/home-full "$OUT"/home-raw-only
rm -f "$OUT"/http/*.body

python3 -I "$HERE/make-report.py" "$OUT"

if [ "$FAIL" -ne 0 ]; then
  say "E2E: FAIL"
  exit 1
fi
say "E2E: PASS — report: $OUT/report.html"
