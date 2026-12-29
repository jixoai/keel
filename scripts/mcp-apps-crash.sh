#!/usr/bin/env bash
# mcp-apps-crash.sh — reproducible G1/G2/G3 acceptance for feat-mcp-apps-events.
#
# Runs cmd/e2e -scenario mcp-apps twice against a real `keel serve --project`
# binary on the SQLite-only kernel and a real stdio MCP server (the e2e binary's
# fake-mcp-server subcommand). The scenario SIGKILLs the server process group
# at three provable points, restarts it, and asserts the ledger, app catalogue,
# metrics and audit trail (mcp_app_audit in the SQLite control file, control
# schema v5) of the new process.
#
# Requirements:
#   SQLite DSN     The e2e harness runs against a DEDICATED SQLite control file.
#                  Its database name must carry e2e or test (the same guard
#                  cmd/e2e enforces for -reset); this script removes that file,
#                  its -wal/-shm and its .tenants directory before each run and
#                  refuses anything else.
#                  Override the default (<work>/keel-mcp-apps-e2e.db) with
#                  KEEL_TEST_DSN=sqlite:<path>.
#   port 13686     free (override with KEEL_MCP_APPS_PORT).
#
# Usage:
#   scripts/mcp-apps-crash.sh
#   KEEL_TEST_DSN=sqlite:/tmp/keel-mcp-apps-e2e.db KEEL_MCP_APPS_PORT=13686 \
#     KEEL_EVIDENCE_DIR=/tmp/p6 scripts/mcp-apps-crash.sh
#
# The DSN is never printed; the evidence records only the database name.
set -euo pipefail
cd "$(dirname "$0")/.."
ROOT=$PWD

EVID_DIR="${KEEL_EVIDENCE_DIR:-openspec/changes/keel-mcp-apps-sqlite/evidence/crash}"
PORT="${KEEL_MCP_APPS_PORT:-13686}"

say() { printf '%s\n' "$*"; }
fail() { say "FAIL: $*"; exit 1; }

# --- port guard -------------------------------------------------------------
if lsof -nP -iTCP:"$PORT" -sTCP:LISTEN >/dev/null 2>&1; then
  fail "port $PORT is already in use: $(lsof -nP -iTCP:"$PORT" -sTCP:LISTEN | tail -1)"
fi

WORK="$(mktemp -d "${TMPDIR:-/tmp}/keel-mcp-apps-crash.XXXXXX")"
cleanup() {
  local status=$?
  # The scenario kills its own process group; this is the last-resort sweep for
  # an interrupted run (exact binary paths under this run's temp dir only).
  pkill -f "$WORK/keel" >/dev/null 2>&1 || true
  pkill -f "$WORK/e2e fake-mcp-server" >/dev/null 2>&1 || true
  sleep 1
  local port_free=true
  if lsof -nP -iTCP:"$PORT" -sTCP:LISTEN >/dev/null 2>&1; then
    port_free=false
    status=1
  fi
  # A JSON record (not the git-ignored *.log name) so the cleanup custody fact
  # is committable alongside the run evidence.
  printf '{"port": %s, "portFree": %s, "at": "%s"}\n' "$PORT" "$port_free" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" >"$EVID_DIR/cleanup.json" 2>/dev/null || true
  rm -rf "$WORK"
  exit "$status"
}
trap cleanup EXIT

# --- DSN + dedicated-file guard ---------------------------------------------
DSN="${KEEL_TEST_DSN:-sqlite:$WORK/keel-mcp-apps-e2e.db}"
case "$DSN" in
  sqlite:*) ;;
  *) fail "KEEL_TEST_DSN must be a sqlite:<path> DSN for this lane (got a non-SQLite DSN)" ;;
esac
# The control file (plus its sqlite sidecars and per-tenant directory) is wiped
# by `cmd/e2e -reset` before every run; the default lives in the run work dir so
# cleanup removes it too, while an explicit KEEL_TEST_DSN keeps its own location.
if [ -z "${KEEL_TEST_DSN:-}" ]; then
  DB_PATH="$WORK/keel-mcp-apps-e2e.db"
  DSN="sqlite:$DB_PATH"
else
  DB_PATH="$(printf '%s' "$DSN" | sed -E 's#^sqlite:##; s#^///#/#' )"
  [ -n "$DB_PATH" ] || fail "cannot parse the SQLite path from KEEL_TEST_DSN"
  case "$DB_PATH" in
    /*) ;;
    *) fail "KEEL_TEST_DSN SQLite path must be absolute: $DB_PATH" ;;
  esac
fi
DB_NAME="$(basename "$DB_PATH")"
case "$(printf '%s' "$DB_NAME" | tr 'A-Z' 'a-z')" in
  *e2e*|*test*) ;;
  *) fail "refusing to reset SQLite database \"$DB_NAME\": its name must contain e2e or test" ;;
esac

mkdir -p "$EVID_DIR"
: >"$EVID_DIR/SUMMARY.txt"
{
  echo "\$ go build -o <work>/keel ./cmd/keel"
  echo "\$ go build -o <work>/e2e ./cmd/e2e"
  echo "\$ <work>/e2e -scenario mcp-apps -keel-bin <work>/keel -dsn sqlite:<work>/$DB_NAME -reset -reset-confirm $DB_NAME -mcp-apps-port $PORT -out <runN>"
  echo "database: $DB_NAME"
  echo "port: $PORT"
  echo "started: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
} >"$EVID_DIR/command.txt"

say "== building keel and e2e"
go build -o "$WORK/keel" ./cmd/keel
go build -o "$WORK/e2e" ./cmd/e2e

overall=0
for run in 1 2; do
  out="$EVID_DIR/run$run"
  rm -rf "$out"
  mkdir -p "$out"
  say "== run $run"
  set +e
  "$WORK/e2e" -scenario mcp-apps -keel-bin "$WORK/keel" -dsn "$DSN" \
    -reset -reset-confirm "$DB_NAME" -mcp-apps-port "$PORT" -out "$out" \
    >"$out/stdout.json" 2>"$out/stderr.txt"
  status=$?
  set -e
  if [ "$status" -eq 0 ] && ! grep -q '"pass": false' "$out/stdout.json"; then
    printf 'run %d: PASS\n' "$run" | tee -a "$EVID_DIR/SUMMARY.txt"
  else
    printf 'run %d: FAIL (exit %d)\n' "$run" "$status" | tee -a "$EVID_DIR/SUMMARY.txt"
    overall=1
  fi
  # The crash matrix must be exactly three REAL SIGKILLs of the process group.
  if ! kills=$(python3 - "$out/kill-points.json" <<'PY'
import json, sys
rows = json.load(open(sys.argv[1]))
assert len(rows) == 3, f"want 3 kill points, got {len(rows)}"
assert {row["point"] for row in rows} == {"G2a", "G2b", "G2c"}
for row in rows:
    assert row.get("signal") == "SIGKILL", row
    assert row.get("processGroup") is True, row
    assert row.get("killError") in (None, ""), row
print(len(rows))
PY
  ); then
    kills=0
    overall=1
  fi
  if [ "$kills" != "3" ]; then
    overall=1
  fi
  printf 'run %d: kills=%s (SIGKILL)\n' "$run" "$kills" | tee -a "$EVID_DIR/SUMMARY.txt"
done

# Consistency: both runs must report the same set of crash points and passing
# assertions. The app identity/hash are deterministic (fixture bytes and the
# derived appId), so a difference is a real behavioural difference.
if [ "$overall" -eq 0 ]; then
  for run in 1 2; do
    python3 - "$EVID_DIR/run$run/assertions.json" "$EVID_DIR/run$run.signature" <<'PY'
import json, re, sys

def normalize(check):
    # Process ids are run-specific; every other assertion is deterministic.
    return re.sub(r"pid \d+→\d+", "pid <pid>→<pid>", check)

rows = json.load(open(sys.argv[1]))
sig = [
    (row["name"], row["pass"], [normalize(c) for c in (row.get("checks") or ())])
    for row in rows
]
open(sys.argv[2], "w").write(json.dumps(sig, ensure_ascii=False, indent=1))
PY
  done
  if cmp -s "$EVID_DIR/run1.signature" "$EVID_DIR/run2.signature"; then
    say "run1 and run2 assertions are identical" | tee -a "$EVID_DIR/SUMMARY.txt"
  else
    say "run1 and run2 assertions differ" | tee -a "$EVID_DIR/SUMMARY.txt"
    overall=1
  fi
  rm -f "$EVID_DIR/run1.signature" "$EVID_DIR/run2.signature"
fi

if [ "$overall" -ne 0 ]; then
  say "MCP APPS ACCEPTANCE FAILED"
  exit 1
fi
say "MCP APPS ACCEPTANCE PASS (2/2 runs)"
