#!/usr/bin/env bash
# Issue #203 evidence: a real `keel serve` (SQLite project) driven over HTTP.
# Builds parent/frontdesk -> child/frontdesk/night -> grandchild/audit, then
# records the effective owner view, direct/inherited labels and guard replies.
# No secrets are involved (auth=off on a loopback-only fixture). The server is
# stopped and the temp project removed on exit.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="$ROOT/openspec/changes/keel-board-owner-inheritance/evidence/api"
PORT="${KEEL_OWNER_EVIDENCE_PORT:-13697}"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/keel-owner-evidence.XXXXXX")"
TRANSCRIPT="$OUT/transcript.txt"
SERVER_PID=""

cleanup() {
  if [[ -n "$SERVER_PID" ]] && kill -0 "$SERVER_PID" 2>/dev/null; then
    kill "$SERVER_PID" 2>/dev/null || true
    for _ in $(seq 1 50); do
      kill -0 "$SERVER_PID" 2>/dev/null || break
      sleep 0.1
    done
    kill -9 "$SERVER_PID" 2>/dev/null || true
  fi
  rm -rf "$WORK"
}
trap cleanup EXIT INT TERM

mkdir -p "$OUT" "$WORK/project/data" "$WORK/project/web" "$WORK/project/cas"
mkdir -p "$WORK/project/data/tenants"

cat >"$WORK/project/keel.toml" <<EOF
version = 1

[project]
name = "owner-inheritance-evidence"

[server]
addr = "127.0.0.1:$PORT"
auth = "off"
insecure = true

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/control.db"
tenants = "./data/tenants"

[modules]
identity = true
placement = true
EOF

echo "building keel" >&2
(cd "$ROOT" && go build -o "$WORK/keel" ./cmd/keel)
"$WORK/keel" serve --project "$WORK/project" >"$WORK/server.log" 2>&1 &
SERVER_PID=$!

BASE="http://127.0.0.1:$PORT"
for _ in $(seq 1 150); do
  if curl -fsS "$BASE/v1/health" >/dev/null 2>&1; then
    break
  fi
  if ! kill -0 "$SERVER_PID" 2>/dev/null; then
    echo "server exited before ready; log:" >&2
    cat "$WORK/server.log" >&2
    exit 1
  fi
  sleep 0.1
done
curl -fsS "$BASE/v1/health" >/dev/null

: >"$TRANSCRIPT"
printf '# Issue #203 owner inheritance API transcript\n' >>"$TRANSCRIPT"
printf '# fixture: keel serve --project (SQLite, auth=off), %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" >>"$TRANSCRIPT"
printf '# accounts and ids below are throwaway fixture values; no secrets\n' >>"$TRANSCRIPT"

# request METHOD PATH BODY EXPECTED_STATUS
request() {
  local method="$1" path="$2" body="${3:-}" expected="$4"
  local status response
  {
    printf '\n$ curl -sS -X %s %s' "$method" "$path"
    if [[ -n "$body" ]]; then printf ' -H content-type:application/json -d %s' "$body"; fi
    printf '\n'
  } >>"$TRANSCRIPT"
  if [[ -n "$body" ]]; then
    status="$(curl -sS -o "$WORK/response.json" -w '%{http_code}' -X "$method" \
      -H 'content-type: application/json' -d "$body" "$BASE$path")"
  else
    status="$(curl -sS -o "$WORK/response.json" -w '%{http_code}' -X "$method" "$BASE$path")"
  fi
  {
    printf 'HTTP %s\n' "$status"
    jq . "$WORK/response.json" 2>/dev/null || cat "$WORK/response.json"
  } >>"$TRANSCRIPT"
  if [[ "$status" != "$expected" ]]; then
    echo "unexpected status for $method $path: $status (want $expected)" >&2
    cat "$WORK/response.json" >&2
    exit 1
  fi
  cp "$WORK/response.json" "$WORK/last.json"
}

request GET /v1/board/me "" 200
ACCOUNT_A="$(jq -r '.account.id' "$WORK/last.json")"
TENANT="$(jq -r '.tenant' "$WORK/last.json")"
[[ -n "$ACCOUNT_A" && "$ACCOUNT_A" != "null" ]]

request POST /v1/accounts '{"username":"owner-b-evidence","displayName":"前台二管","kind":"service"}' 201
ACCOUNT_B="$(jq -r '.account.accountId' "$WORK/last.json")"
[[ -n "$ACCOUNT_B" && "$ACCOUNT_B" != "null" ]]

request POST /v1/board/channels '{"path":"frontdesk"}' 201
request POST /v1/board/channels '{"path":"frontdesk/night"}' 201

# Add a second direct child owner, then drop the creator's direct grant: the
# child keeps A through the parent plus B directly.
request POST /v1/board/channels/manage/owners \
  "{\"path\":\"frontdesk/night\",\"accountId\":\"$ACCOUNT_B\",\"action\":\"add\"}" 200
request POST /v1/board/channels/manage/owners \
  "{\"path\":\"frontdesk/night\",\"accountId\":\"$ACCOUNT_A\",\"action\":\"remove\"}" 200
request GET /v1/board/channels/manage "" 200

# Grandchild: create as A, add B, then remove A's direct grant so both owners
# are inherited (A from frontdesk, B from frontdesk/night).
request POST /v1/board/channels '{"path":"frontdesk/night/audit"}' 201
request POST /v1/board/channels/manage/owners \
  "{\"path\":\"frontdesk/night/audit\",\"accountId\":\"$ACCOUNT_B\",\"action\":\"add\"}" 200
request POST /v1/board/channels/manage/owners \
  "{\"path\":\"frontdesk/night/audit\",\"accountId\":\"$ACCOUNT_A\",\"action\":\"remove\"}" 200
request POST /v1/board/channels/manage/owners \
  "{\"path\":\"frontdesk/night/audit\",\"accountId\":\"$ACCOUNT_B\",\"action\":\"remove\"}" 200
request GET /v1/board/channels/manage "" 200

# P2.1: A owns the child directly and through frontdesk. Adding the direct
# duplicate shows one effective row with canRemove:true; removing it keeps the
# inherited row.
request POST /v1/board/channels/manage/owners \
  "{\"path\":\"frontdesk/night\",\"accountId\":\"$ACCOUNT_A\",\"action\":\"add\"}" 200
request GET /v1/board/channels/manage "" 200
request POST /v1/board/channels/manage/owners \
  "{\"path\":\"frontdesk/night\",\"accountId\":\"$ACCOUNT_A\",\"action\":\"remove\"}" 200
request GET /v1/board/channels/manage "" 200

# Remove the only inherited source (B on the child), leaving A as the sole
# effective owner of the grandchild, then prove the guard refuses the removal.
request POST /v1/board/channels/manage/owners \
  "{\"path\":\"frontdesk/night\",\"accountId\":\"$ACCOUNT_B\",\"action\":\"remove\"}" 200
request POST /v1/board/channels/manage/owners \
  "{\"path\":\"frontdesk/night/audit\",\"accountId\":\"$ACCOUNT_A\",\"action\":\"remove\"}" 400
request GET /v1/board/channels/manage "" 200

# P2.2: a disabled account is not an effective owner. It is omitted from the
# view, cannot hold the guard, and its direct grant is cleanup-removable.
request POST /v1/board/channels '{"path":"desk"}' 201
request POST /v1/board/channels/manage/owners \
  "{\"path\":\"desk\",\"accountId\":\"$ACCOUNT_B\",\"action\":\"add\"}" 200
request POST "/v1/accounts/$ACCOUNT_B/disable" '{"disabled":true,"reason":"evidence"}' 200
request GET /v1/board/channels/manage "" 200
request POST /v1/board/channels/manage/owners \
  "{\"path\":\"desk\",\"accountId\":\"$ACCOUNT_A\",\"action\":\"remove\"}" 400
request POST /v1/board/channels/manage/owners \
  "{\"path\":\"desk\",\"accountId\":\"$ACCOUNT_B\",\"action\":\"remove\"}" 200
request GET /v1/board/channels/manage "" 200

jq -n --arg tenant "$TENANT" --arg a "$ACCOUNT_A" --arg b "$ACCOUNT_B" \
  '{tenant:$tenant, accountA:$a, accountB:$b, transcript:"transcript.txt"}' >"$OUT/context.json"
echo "wrote $TRANSCRIPT" >&2
