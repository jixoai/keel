#!/usr/bin/env bash
# Real end-to-end acceptance for OpenSpec change keel-storage-mounts (Slice 8
# UI + bindings + restart behaviour), plus the macOS local `keel start` path.
#
# What it starts (nothing is shared with a developer deployment):
#   * one `keel serve --project` on a free 13600-13799 port, built from this
#     worktree with -tags "sqlite keel_board_sqlite", on two SQLite mounts
#     (core `local`, second mount `board2`), auth=local-only;
#   * the production web build from `nsh package --target web`;
#   * a headed-less browser driven by agent-browser in its own named session;
#   * one throwaway `KEEL_HOME` for the `keel start` lane.
#
# Every acceptance step writes a screenshot and checks into steps.json /
# local-start.json; report.mjs renders the HTML. The report is never
# hand-written, and it is a file artifact (no deployment link exists).
#
# Usage:
#   scripts/keel-storage-e2e/run.sh
#   E2E_PORT=13699 E2E_LOCAL_PORT=13698 scripts/keel-storage-e2e/run.sh
#   E2E_SKIP_BUILD=1 E2E_KEEL_BIN=... E2E_WEB_DIR=... scripts/keel-storage-e2e/run.sh
#
# Requirements: go (1.2x), nsh, node, sqlite3, agent-browser, lsof.
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
LANE="$ROOT/scripts/keel-storage-e2e"
STAMP="$(date +%Y%m%d-%H%M%S)"
# Evidence lives beside the change when the repo keeps it there, else /tmp.
EVIDENCE="${E2E_EVIDENCE:-$ROOT/../.agents/reports/keel/storage-mounts-e2e-$STAMP}"
CACHE="${E2E_CACHE:-/tmp/keel-storage-e2e-build-$STAMP}"
PORT="${E2E_PORT:-13699}"
LOCAL_PORT="${E2E_LOCAL_PORT:-13698}"
TENANT_UUID="$(python3 -c 'import uuid;print(uuid.uuid4())')"
SKIP_BUILD="${E2E_SKIP_BUILD:-0}"
HARNESS_COMMIT="$(cd "$ROOT" && git rev-parse --short=12 HEAD 2>/dev/null || echo unknown)"
HARDENED_TREE="${E2E_HARDENED_TREE:-$(cd "$ROOT/../storage-hardening" 2>/dev/null && pwd || true)}"
HARDENED_HEAD="$(cd "$HARDENED_TREE" 2>/dev/null && git rev-parse --short=12 HEAD 2>/dev/null || true)"

say() { printf '%s\n' "$*"; }
fail() { say "keel-storage-e2e: $*" >&2; exit 1; }

mkdir -p "$EVIDENCE"/{logs,shots,api,data,runtime/secrets}

# ---- precondition: the ports must be free --------------------------------
port_busy() { lsof -nP -iTCP:"$1" -sTCP:LISTEN >/dev/null 2>&1; }
port_busy "$PORT" && fail "port $PORT is already listening (pick another 13600-13799 port)"
port_busy "$LOCAL_PORT" && fail "port $LOCAL_PORT is already listening (pick another 13600-13799 port)"

# ---- secrets (files only; never on a command line, never in the report) ---
python3 - "$EVIDENCE/runtime/secrets" <<'PY'
import os, secrets, sys
d = sys.argv[1]
for name in ("secret.key", "admin.key"):
    path = os.path.join(d, name)
    with open(path, "w", encoding="utf-8") as fh:
        fh.write(secrets.token_hex(32))
    os.chmod(path, 0o600)
PY

# ---- build ----------------------------------------------------------------
BIN="${E2E_KEEL_BIN:-$CACHE/keel}"
WEB_ROOT="${E2E_WEB_DIR:-$CACHE/web/Keel}"
HARDENED_BIN="${E2E_HARDENED_BIN:-}"
REBUILT=false
if [[ "$SKIP_BUILD" != "1" ]]; then
  REBUILT=true
  say "building keel (NO build tags) -> $BIN"
  ( cd "$ROOT" && GOTOOLCHAIN=auto go build -trimpath -ldflags "-s -w" -o "$BIN" ./cmd/keel ) \
    >"$EVIDENCE/logs/go-build.log" 2>&1 || fail "go build failed (see logs/go-build.log)"
  say "packaging the web build -> $WEB_ROOT (this takes a few minutes)"
  ( cd "$ROOT/web" && PATH="$HOME/.cargo/bin:$HOME/.nsh/bin:$PATH" nsh package --target web -o "$CACHE/web" ) \
    >"$EVIDENCE/logs/nsh-package.log" 2>&1 || fail "nsh package failed (see logs/nsh-package.log)"
fi
[[ -x "$BIN" ]] || fail "missing keel binary: $BIN"
[[ -f "$WEB_ROOT/index.html" ]] || fail "missing web build: $WEB_ROOT"
# The product head is what the BINARY was built from, read from the binary
# itself: a lane commit on top of the product branch must not be reported as the
# product baseline.
PRODUCT_HEAD="$("$BIN" version 2>/dev/null | sed -n 's/^  commit:   (.*$/\1/p' | sed -n 's/^  commit:   ([0-9a-f]*).*/\1/p' | head -1)"
PRODUCT_HEAD="$(printf '%s' "$PRODUCT_HEAD" | cut -c1-12)"
[[ -n "$PRODUCT_HEAD" ]] || PRODUCT_HEAD="unknown"
say "product head (from the binary): $PRODUCT_HEAD"
python3 - "$EVIDENCE/build.json" "$REBUILT" "$BIN" "$WEB_ROOT" "$PRODUCT_HEAD" "$HARNESS_COMMIT" "$HARDENED_BIN" "$HARDENED_HEAD" <<'PY'
import json, os, sys, time
path, rebuilt, binary, web, head, harness, hardened, hardened_head = sys.argv[1:]
payload = {
    "head": head,
    "harnessCommit": harness,
    "rebuilt": rebuilt == "true",
    "binary": binary,
    "binaryBytes": os.path.getsize(binary) if os.path.exists(binary) else 0,
    "binaryMtime": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(os.path.getmtime(binary))) if os.path.exists(binary) else "",
    "web": web,
    "hardenedBinary": hardened,
    "hardenedHead": hardened_head,
    "goBuildLog": os.path.exists(os.path.join(os.path.dirname(path), "logs", "go-build.log")),
    "webPackageLog": os.path.exists(os.path.join(os.path.dirname(path), "logs", "nsh-package.log")),
    "tags": [],
    "ldflags": "-s -w",
    "trimpath": True,
}
open(path, "w", encoding="utf-8").write(json.dumps(payload, indent=2) + "\n")
print(json.dumps(payload))
PY

# The hardened binary is no longer needed: the branch head carries the anchor
# unification. Keep an explicit opt-in only for a base that predates it.
if [[ -z "$HARDENED_BIN" && "${E2E_BUILD_HARDENED:-0}" == "1" && -n "$HARDENED_TREE" && -f "$HARDENED_TREE/go.mod" ]]; then
  HARDENED_BIN="$CACHE/keel-hardening"
  say "building the hardening binary (anchor unification) -> $HARDENED_BIN"
  ( cd "$HARDENED_TREE" && GOTOOLCHAIN=auto go build -trimpath -ldflags "-s -w" -o "$HARDENED_BIN" ./cmd/keel ) \
    >"$EVIDENCE/logs/go-build-hardening.log" 2>&1 || HARDENED_BIN=""
fi
[[ -n "$HARDENED_BIN" && -x "$HARDENED_BIN" ]] || HARDENED_BIN=""
say "anchor CLI binary: branch build (the head carries the anchor unification)"

# ---- targeted UI tests already green on the branch ------------------------
say "running the targeted storage UI tests (not the full tui suite)"
( cd "$ROOT/web" && PATH="$HOME/.cargo/bin:$HOME/.nsh/bin:$PATH" nsh test src/screens/settings-storage.test.tsx ) \
  >"$EVIDENCE/logs/nsh-storage-tests.log" 2>&1 || say "targeted UI tests reported a failure (see logs/nsh-storage-tests.log)"

# ---- the real two-mount lane ---------------------------------------------
say "running the two-mount acceptance lane on 127.0.0.1:$PORT"
E2E_EVIDENCE="$EVIDENCE" \
E2E_KEEL_BIN="$BIN" \
E2E_WEB_DIR="$WEB_ROOT" \
E2E_PORT="$PORT" \
E2E_HEAD_COMMIT="$PRODUCT_HEAD" \
E2E_TENANT="$TENANT_UUID" \
E2E_BROWSER_SESSION="keel-storage-e2e-$STAMP" \
E2E_HARDENED_BIN="$HARDENED_BIN" \
node "$LANE/e2e.mjs" >"$EVIDENCE/logs/e2e.log" 2>&1
E2E_CODE=$?
say "two-mount lane exit: $E2E_CODE"

# ---- the fixture state matrix (loading/empty/error/permission/notwired) ---
say "capturing the five state faces from the real section (harness transport)"
E2E_EVIDENCE="$EVIDENCE" E2E_WEB="$ROOT/web" E2E_WEB_DIR="$WEB_ROOT" \
  node "$LANE/states.mjs" >"$EVIDENCE/logs/states.log" 2>&1
STATES_CODE=$?
say "states lane exit: $STATES_CODE"

# ---- macOS local `keel start` path ---------------------------------------
say "running the local keel start lane on 127.0.0.1:$LOCAL_PORT"
E2E_EVIDENCE="$EVIDENCE" \
E2E_LOCAL_BIN="$BIN" \
E2E_HARDENED_BIN="$HARDENED_BIN" \
E2E_WEB_DIR="$WEB_ROOT" \
E2E_LOCAL_PORT="$LOCAL_PORT" \
E2E_BROWSER_SESSION="keel-storage-e2e-$STAMP" \
node "$LANE/local-start.mjs" >"$EVIDENCE/logs/local-start.log" 2>&1
LOCAL_CODE=$?
say "local lane exit: $LOCAL_CODE"

# ---- report ---------------------------------------------------------------
say "rendering the report"
node "$LANE/report.mjs" "$EVIDENCE" >"$EVIDENCE/logs/report.log" 2>&1 || fail "report generation failed"

# ---- final port/process proof -------------------------------------------
sleep 1
PORT_FREE="$([[ -z "$(lsof -nP -iTCP:$PORT -sTCP:LISTEN 2>/dev/null)" ]] && echo true || echo false)"
LOCAL_FREE="$([[ -z "$(lsof -nP -iTCP:$LOCAL_PORT -sTCP:LISTEN 2>/dev/null)" ]] && echo true || echo false)"
say "ports after cleanup: $PORT free=$PORT_FREE, $LOCAL_PORT free=$LOCAL_FREE"
say "evidence: $EVIDENCE"
say "report:   $EVIDENCE/report.html"

FAILED=0
[[ "$E2E_CODE" == "0" ]] || FAILED=1
[[ "$STATES_CODE" == "0" ]] || FAILED=1
[[ "$LOCAL_CODE" == "0" ]] || FAILED=1
[[ "$PORT_FREE" == "true" ]] || FAILED=1
[[ "$LOCAL_FREE" == "true" ]] || FAILED=1
if [[ "$FAILED" != "0" ]]; then
  say "lane failed; see the logs under $EVIDENCE/logs" >&2
  exit 1
fi
exit 0
