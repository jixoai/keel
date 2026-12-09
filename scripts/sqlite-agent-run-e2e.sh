#!/usr/bin/env bash
# End-to-end check for jixoai/keel#70: a zero-config SQLite desktop run must
# reach the provider and commit assistant.message + run.finished status=done.
#
# What it does:
#   1. builds cmd/keel into a throwaway directory (or uses KEEL_BIN);
#   2. starts `keel start --no-open` with an isolated KEEL_HOME/HOME/TMPDIR and
#      a kernel-picked loopback port, so no ambient KEEL_*/provider config or
#      PostgreSQL DSN is visible to the process;
#   3. creates a bot-owned session, posts one input and polls the event ledger
#      until run.finished, asserting assistant.message and status=done;
#   4. exercises the checkpoint-policy API (no override / override / missing);
#   5. fails if the server log still contains a fail-closed fork/policy read.
#
# Usage:
#   scripts/sqlite-agent-run-e2e.sh
#   KEEL_BIN=/path/to/keel scripts/sqlite-agent-run-e2e.sh
#   KEEP_EVIDENCE=1 scripts/sqlite-agent-run-e2e.sh   # keep logs on exit
#
# Requires: bash 3.2+, curl, python3, go (when KEEL_BIN is unset).
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/keel-sqlite-agent-run.XXXXXX")"
HOME_DIR="$WORK/home"
TMP_DIR="$WORK/tmp"
BIN="${KEEL_BIN:-$WORK/keel}"
LOG="$WORK/server.log"
EVENTS="$WORK/events.json"
PID=""
PORT=""
FAILURES=0

say() { printf '%s\n' "$*"; }
fail() {
  say "FAIL: $*" >&2
  FAILURES=$((FAILURES + 1))
}

cleanup() {
  local code=$?
  trap - EXIT INT TERM
  if [[ -n "$PID" ]] && kill -0 "$PID" 2>/dev/null; then
    kill -TERM "$PID" 2>/dev/null || true
    for _ in $(seq 1 100); do
      kill -0 "$PID" 2>/dev/null || break
      sleep 0.1
    done
    kill -KILL "$PID" 2>/dev/null || true
    wait "$PID" 2>/dev/null || true
  fi
  if [[ "${KEEP_EVIDENCE:-0}" == "1" ]]; then
    say "evidence kept: $WORK"
  else
    rm -rf "$WORK"
  fi
  exit "$code"
}
trap cleanup EXIT INT TERM

for tool in curl python3; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    say "missing required tool: $tool" >&2
    exit 2
  fi
done

mkdir -p "$HOME_DIR" "$TMP_DIR"
if [[ -z "${KEEL_BIN:-}" ]]; then
  if ! command -v go >/dev/null 2>&1; then
    say "missing required tool: go (or set KEEL_BIN)" >&2
    exit 2
  fi
  say "== build"
  if ! (cd "$ROOT" && go build -o "$BIN" ./cmd/keel); then
    say "FAIL: go build ./cmd/keel" >&2
    exit 1
  fi
fi

PORT="$(python3 - <<'PY'
import socket
s = socket.socket()
s.bind(("127.0.0.1", 0))
print(s.getsockname()[1])
s.close()
PY
)"
if [[ -z "$PORT" ]]; then
  say "FAIL: could not pick a loopback port" >&2
  exit 1
fi
BASE="http://127.0.0.1:$PORT"

say "== start keel (sqlite, isolated home, fake provider) on $BASE"
# env -i strips ambient KEEL_*/provider credentials so the fake provider path is
# guaranteed; HOME/TMPDIR stay inside the throwaway work dir.
env -i \
  PATH="$PATH" \
  HOME="$HOME_DIR" \
  TMPDIR="$TMP_DIR" \
  KEEL_HOME="$HOME_DIR" \
  KEEL_SERVE_ADDR="127.0.0.1:$PORT" \
  "$BIN" start --addr "127.0.0.1:$PORT" --no-open >"$LOG" 2>&1 &
PID=$!

ready=0
for _ in $(seq 1 300); do
  if curl -fsS "$BASE/v1/bots" >/dev/null 2>&1; then
    ready=1
    break
  fi
  if ! kill -0 "$PID" 2>/dev/null; then
    say "FAIL: keel exited before readiness" >&2
    tail -80 "$LOG" >&2 || true
    exit 1
  fi
  sleep 0.1
done
if [[ "$ready" != "1" ]]; then
  say "FAIL: keel did not become ready within 30s" >&2
  tail -80 "$LOG" >&2 || true
  exit 1
fi

say "== create bot-owned session"
CREATE="$(curl -fsS -X POST "$BASE/v1/sessions" \
  -H 'content-type: application/json' -d '{"botId":"owner"}')" || {
  fail "POST /v1/sessions"
  CREATE=""
}
SID="$(printf '%s' "$CREATE" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("sessionId",""))' 2>/dev/null)"
if [[ -z "$SID" ]]; then
  say "FAIL: no sessionId in response: $CREATE" >&2
  exit 1
fi

say "== post input"
INPUT="$(curl -fsS -X POST "$BASE/v1/sessions/$SID/input" \
  -H 'content-type: application/json' -d '{"text":"hello sqlite agent"}')" || {
  fail "POST /v1/sessions/$SID/input"
  INPUT=""
}
say "session=$SID input=$INPUT"

say "== poll events"
finished=0
for _ in $(seq 1 200); do
  if curl -fsS "$BASE/v1/sessions/$SID/events?after=0&limit=100" >"$EVENTS" 2>/dev/null; then
    if python3 - "$EVENTS" <<'PY'
import json, sys
doc = json.load(open(sys.argv[1]))
events = doc.get("events", [])
sys.exit(0 if any(e.get("kind") == "run.finished" for e in events) else 1)
PY
    then
      finished=1
      break
    fi
  fi
  sleep 0.1
done
if [[ "$finished" != "1" ]]; then
  say "FAIL: run.finished did not appear within 20s" >&2
  cat "$EVENTS" >&2 || true
  exit 1
fi

python3 - "$EVENTS" <<'PY' || exit 1
import json, sys
events = json.load(open(sys.argv[1])).get("events", [])
assistant = [e for e in events if e.get("kind") == "assistant.message"]
finished = [e for e in events if e.get("kind") == "run.finished"]
ok = False
for event in assistant:
    text = "".join(part.get("text", "") for part in event.get("payload", {}).get("content", []) if isinstance(part, dict))
    print(f"  seq={event.get('seq')} assistant.message text={text!r}")
    if "fake provider received: hello sqlite agent" in text:
        ok = True
if not ok:
    print("FAIL: assistant.message did not contain the fake provider reply", file=sys.stderr)
    sys.exit(1)
last = finished[-1].get("payload", {}) if finished else {}
print(f"  seq={finished[-1].get('seq') if finished else '-'} run.finished status={last.get('status')!r} stopReason={last.get('stopReason')!r} turns={last.get('turns')}")
if last.get("status") != "done":
    print(f"FAIL: run.finished status={last.get('status')!r}, want 'done'", file=sys.stderr)
    sys.exit(1)
PY

say "== checkpoint policy API"
policy_get() {
  curl -sS -o "$WORK/policy.json" -w '%{http_code}' "$BASE/v1/sessions/$1/checkpoint-policy"
}
initial_status="$(policy_get "$SID")"
if [[ "$initial_status" != "200" ]] || ! python3 - "$WORK/policy.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d.get("revision") == 0 and d.get("source") == "tenant", d
PY
then
  fail "policy GET without override (status=$initial_status)"
fi
put_status="$(curl -sS -o "$WORK/policy-put.json" -w '%{http_code}' -X PUT \
  "$BASE/v1/sessions/$SID/checkpoint-policy" \
  -H 'content-type: application/json' -d '{"maxCheckpoints":2,"ttlHours":12}')"
if [[ "$put_status" != "200" ]] || ! python3 - "$WORK/policy-put.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d.get("revision") == 1 and d.get("source") == "session", d
assert d.get("override") == {"maxCheckpoints": 2, "ttlHours": 12}, d
PY
then
  fail "policy PUT (status=$put_status)"
fi
after_status="$(policy_get "$SID")"
if [[ "$after_status" != "200" ]] || ! python3 - "$WORK/policy.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d.get("revision") == 1 and d.get("source") == "session", d
PY
then
  fail "policy GET with override (status=$after_status)"
fi
missing_status="$(curl -sS -o "$WORK/policy-missing.json" -w '%{http_code}' \
  "$BASE/v1/sessions/00000000-0000-0000-0000-000000000000/checkpoint-policy")"
if [[ "$missing_status" != "404" ]]; then
  fail "policy GET missing session status=$missing_status, want 404"
fi
say "  policy: none=$initial_status put=$put_status override=$after_status missing=$missing_status"

say "== fail-closed read check"
if grep -Eq 'does not implement QueryRow|resolve fork prefix: store|resolve checkpoint policy' "$LOG"; then
  fail "server log still contains a fail-closed fork/policy read"
  grep -nE 'does not implement QueryRow|resolve fork prefix: store|resolve checkpoint policy' "$LOG" | head -10 >&2 || true
fi

if [[ "$FAILURES" -ne 0 ]]; then
  say "FAILED: $FAILURES check(s)" >&2
  tail -80 "$LOG" >&2 || true
  exit 1
fi

say "PASS: sqlite agent run completed (assistant.message + run.finished status=done)"
say "  provider: fake (no model credentials in the isolated environment)"
say "  log: no fail-closed fork/policy reads; checkpoint policy API 200/200/200/404"
