#!/usr/bin/env bash
# Real-service acceptance lane for change keel-notify-devices (#349), tasks
# 6.2-6.4, run by the follow-up change keel-notify-evidence.
#
# What this starts (nothing here is shared with a developer deployment):
#   * a throw-away SQLite store under the run directory (the desktop shape the
#     product ships, so the settings page is the real page);
#   * one fresh `keel serve` on a free port in the project's 13600-13799 window,
#     auth=local-only so the loopback browser is the built-in administrator;
#   * the production web build (`nsh package --target web`);
#   * the local fake push service this lane's delivery program sends real HTTP
#     POSTs to (no network, no third-party service, no back door in the product);
#   * a VAPID triple generated for this run (it never leaves the run directory and
#     is never printed).
#
# It then runs three lanes and generates one script-written HTML report:
#
#   pg            the PostgreSQL dual-implementation suites against a throw-away
#                 cluster (task 1.x / 6.2). Skipped when PostgreSQL is absent;
#                 a skip is reported as a skip, never as a pass.
#   delivery      the product's real notify.Service + webpush.Pusher in one
#                 process (task 2.3), including the 410 disable and the
#                 claim-without-record boundary.
#   browser+http  the real `keel serve` + the real packaged web client: the
#                 settings devices page, a real session SSE stream with
#                 X-Keel-Device-ID, the management list, the security negative
#                 controls, and the secret grep over every response and the log
#                 (tasks 2.2, 2.4, 3.x).
#
# Usage:
#   bash scripts/keel-notify-e2e/run.sh                # full run + report
#   KEEL_NOTIFY_SKIP_BUILD=1 bash scripts/keel-notify-e2e/run.sh
#   KEEL_NOTIFY_SKIP_PG=1  ...                         # browser lane only
#   KEEL_NOTIFY_KEEP=1 ...                             # keep the stack for debug
#
# Requirements: go 1.27.3, node, nsh, python3, lsof, curl. PostgreSQL is
# optional (Homebrew `initdb`/`pg_ctl`); the lane reports it skipped otherwise.
#
# Every process this script starts is killed here and its port release is
# asserted; `receipt.json` records the facts. A leftover listener fails the run.
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
MAIN="$(cd "$ROOT/../.." && pwd)"
STAMP="$(date +%Y%m%d-%H%M%S)"
RUN_DIR="${KEEL_NOTIFY_RUN_DIR:-$MAIN/.agents/reports/keel/2026-12-16/notify/run-$STAMP}"
SECRETS="$RUN_DIR/secrets"
LOG="$RUN_DIR/serve.log"
WEB_BUILD="${KEEL_NOTIFY_WEB_DIR:-/tmp/keel-notify-web/Keel}"
SKIP_BUILD="${KEEL_NOTIFY_SKIP_BUILD:-0}"
SKIP_PG="${KEEL_NOTIFY_SKIP_PG:-0}"
KEEP="${KEEL_NOTIFY_KEEP:-0}"

PG_PORT=13797
SERVE_PORT=13798
PUSH_PORT=13799

# The PostgreSQL Unix-socket directory has a 103-byte path limit, and a report
# directory below the main repo's .agents/reports/... already exceeds it. The
# socket lives in a short fixed location instead; the data directory (no such
# limit) stays beside the report. Go connects over TCP, so the socket is only a
# local convenience.
PGDATA="$RUN_DIR/pgdata"
PG_SOCK="/tmp/keel-notify-pgsock-$$"
PG_LOG="$RUN_DIR/pg.log"
PG_PID=""
POSTGRES_OK=0
PUSH_PID=""
SERVE_PID=""
NEXT_PID=""      # the restart half of the claim-without-record boundary
SERVE_TENANT="00000000-0000-0000-0000-00000000a001"
SERVE_ACCOUNT="00000000-0000-0000-0000-00000000a002"
SERVE_SESSION=""
DELIVERY_BIN="$RUN_DIR/keel-notify-evidence-delivery"
KEEL_BIN="$RUN_DIR/keel"
FAILURES=0
STARTED_AT="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
# The code this run executes on, captured before any build so the receipt and
# steps.json name the same commit/tree.
START_COMMIT="$(cd "$ROOT" && git rev-parse HEAD 2>/dev/null || true)"
START_TREE="$(cd "$ROOT" && git rev-parse 'HEAD^{tree}' 2>/dev/null || true)"
KILLED_PID=""

say() { printf '%s\n' "$*"; }
fail() { say "FAIL: $*" >&2; FAILURES=$((FAILURES + 1)); }

port_free() { ! lsof -nP -iTCP:"$1" -sTCP:LISTEN >/dev/null 2>&1; }

cleanup() {
  local code=$?
  trap - EXIT INT TERM
  local serve_gone="not-started" push_gone="not-started" pg_gone="not-started"
  local serve_port="not-checked" push_port="not-checked" pg_port="not-checked"

  if [[ -n "${HOLD_PID:-}" ]] && kill -0 "$HOLD_PID" 2>/dev/null; then
    kill -9 "$HOLD_PID" 2>/dev/null || true
  fi
  if [[ -n "$NEXT_PID" ]] && kill -0 "$NEXT_PID" 2>/dev/null; then
    kill "$NEXT_PID" 2>/dev/null || true
    for _ in $(seq 1 40); do kill -0 "$NEXT_PID" 2>/dev/null || break; sleep 0.1; done
    kill -9 "$NEXT_PID" 2>/dev/null || true
  fi
  if [[ -n "$SERVE_PID" ]] && kill -0 "$SERVE_PID" 2>/dev/null; then
    kill "$SERVE_PID" 2>/dev/null || true
    for _ in $(seq 1 60); do kill -0 "$SERVE_PID" 2>/dev/null || break; sleep 0.1; done
    kill -9 "$SERVE_PID" 2>/dev/null || true
  fi
  if [[ -n "$SERVE_PID" ]]; then
    kill -0 "$SERVE_PID" 2>/dev/null && serve_gone="no" || serve_gone="yes"
  fi
  if [[ -n "$PUSH_PID" ]] && kill -0 "$PUSH_PID" 2>/dev/null; then
    kill "$PUSH_PID" 2>/dev/null || true
    for _ in $(seq 1 40); do kill -0 "$PUSH_PID" 2>/dev/null || break; sleep 0.1; done
    kill -9 "$PUSH_PID" 2>/dev/null || true
  fi
  if [[ -n "$PUSH_PID" ]]; then
    kill -0 "$PUSH_PID" 2>/dev/null && push_gone="no" || push_gone="yes"
  fi
  if [[ -n "$PG_PID" ]] && kill -0 "$PG_PID" 2>/dev/null; then
    pg_ctl -D "$PGDATA" -m fast stop >/dev/null 2>&1 || true
    for _ in $(seq 1 60); do kill -0 "$PG_PID" 2>/dev/null || break; sleep 0.1; done
    kill -9 "$PG_PID" 2>/dev/null || true
  fi
  if [[ -n "$PG_PID" ]]; then
    kill -0 "$PG_PID" 2>/dev/null && pg_gone="no" || pg_gone="yes"
  fi

  port_free "$SERVE_PORT" && serve_port="yes" || serve_port="no"
  port_free "$PUSH_PORT" && push_port="yes" || push_port="no"
  port_free "$PG_PORT" && pg_port="yes" || pg_port="no"

  # Capability material files are secrets: they stay in the 0700 secrets
  # directory, are never copied into the evidence tree, and are removed here
  # even when the stack itself is kept for debugging.
  rm -f "$SECRETS"/*.material.json 2>/dev/null || true
  [[ "$KEEP" == "1" ]] || rm -rf "$SECRETS" "$PGDATA" "$PG_SOCK"

  # The receipt records the run itself: the commit AND tree the lane executed on
  # (an evidence file that cannot name its own code is not evidence), every
  # process it started with its pid and exit state, every port and whether it
  # was released, the pid of the SIGKILLed holder, and the harness build hashes.
  python3 - "$RUN_DIR" "$SERVE_PORT" "$PUSH_PORT" "$PG_PORT" "$SERVE_TENANT" \
    "$SERVE_SESSION" "$serve_gone" "$push_gone" "$pg_gone" \
    "$serve_port" "$push_port" "$pg_port" "$STARTED_AT" "$code" "$FAILURES" \
    "${START_COMMIT:-}" "${START_TREE:-}" \
    "${SERVE_PID:-}" "${PUSH_PID:-}" "${PG_PID:-}" "${HOLD_PID:-}" "${KILLED_PID:-}" \
    "${KEEL_BIN:-}" "${DELIVERY_BIN:-}" <<'PY'
import hashlib, json, os, sys, datetime
(run_dir, serve_port, push_port, pg_port, tenant, session, serve_gone, push_gone,
 pg_gone, serve_port_free, push_port_free, pg_port_free, started, code, failures,
 commit, tree, serve_pid, push_pid, pg_pid, hold_pid, killed_pid,
 keel_bin, delivery_bin) = sys.argv[1:]

def sha256_of(path):
    if not path or not os.path.exists(path):
        return None
    digest = hashlib.sha256()
    with open(path, "rb") as handle:
        for chunk in iter(lambda: handle.read(1 << 20), b""):
            digest.update(chunk)
    return digest.hexdigest()

payload = {
    "commit": commit or None,
    "tree": tree or None,
    "repo": "jixoai/keel",
    "change": "keel-notify-evidence (follow-up of keel-notify-devices, #349)",
    "ports": {"serve": int(serve_port), "push": int(push_port), "pg": int(pg_port)},
    "tenant": tenant,
    "session": session or None,
    "processes": {
        "keelServe": {"pid": serve_pid or None, "exited": serve_gone},
        "fakePushService": {"pid": push_pid or None, "exited": push_gone},
        "postgres": {"pid": pg_pid or None, "exited": pg_gone},
        "sigkilledHolder": {"pid": killed_pid or hold_pid or None,
                            "killedBy": "SIGKILL" if killed_pid else None},
    },
    "portsReleased": {
        "serve": serve_port_free,
        "push": push_port_free,
        "pg": pg_port_free,
    },
    "binaries": {
        "keel": {"path": "", "sha256": sha256_of(keel_bin)},
        "delivery": {"path": "", "sha256": sha256_of(delivery_bin)},
    },
    "failures": int(failures),
    "startedAt": started,
    "finishedAt": datetime.datetime.now(datetime.timezone.utc).isoformat(),
    "exitCode": int(code),
}
with open(run_dir + "/receipt.json", "w", encoding="utf-8") as fh:
    json.dump(payload, fh, indent=2, ensure_ascii=False)
    fh.write("\n")
PY

  local leftover=""
  [[ "$serve_port" == "yes" ]] || leftover="$leftover $SERVE_PORT"
  [[ "$push_port" == "yes" ]] || leftover="$leftover $PUSH_PORT"
  [[ "$pg_port" == "yes" ]] || leftover="$leftover $PG_PORT"
  if [[ -n "$leftover" ]]; then
    say "FAIL: ports still listening after cleanup:$leftover"
    [[ "$code" == "0" ]] && code=1
  fi
  say "run dir: $RUN_DIR"
  if [[ "$KEEP" == "1" ]]; then
    say "kept: $RUN_DIR"
  fi
  exit "$code"
}
trap cleanup EXIT INT TERM

for tool in go node python3 lsof curl; do
  command -v "$tool" >/dev/null 2>&1 || { say "missing required tool: $tool"; exit 2; }
done
mkdir -p "$RUN_DIR" "$SECRETS"
chmod 700 "$RUN_DIR" "$SECRETS"

# ---- 0. port preconditions ------------------------------------------------
for port in "$PG_PORT" "$SERVE_PORT" "$PUSH_PORT"; do
  port_free "$port" || { say "port $port is already listening; refusing to run"; exit 2; }
done

# ---- 1. builds ------------------------------------------------------------
say "== build keel (pinned: $(cd "$ROOT" && git rev-parse --short HEAD))"
if ! ( cd "$ROOT" && go build -o "$KEEL_BIN" ./cmd/keel ); then
  say "FAIL: go build ./cmd/keel"
  exit 1
fi
say "== build the delivery evidence program"
if ! ( cd "$ROOT" && go build -o "$DELIVERY_BIN" ./scripts/keel-notify-e2e/delivery ); then
  say "FAIL: go build ./scripts/keel-notify-e2e/delivery"
  exit 1
fi

if [[ "$SKIP_BUILD" != "1" ]]; then
  if [[ ! -f "$WEB_BUILD/index.html" ]]; then
    say "FAIL: no web build at $WEB_BUILD (run: cd web && nsh package --target web -o /tmp/keel-notify-web, or set KEEL_NOTIFY_SKIP_BUILD=0)"
    exit 1
  fi
  say "== web build: $WEB_BUILD ($(du -sh "$WEB_BUILD" | cut -f1))"
fi

# ---- 2. PostgreSQL dual implementation (task 6.2) -------------------------
if [[ "$SKIP_PG" != "1" ]] && command -v initdb >/dev/null 2>&1 && command -v pg_ctl >/dev/null 2>&1; then
  say "== PostgreSQL: throw-away cluster on 127.0.0.1:$PG_PORT"
  rm -rf "$PGDATA"; mkdir -p "$PGDATA" "$PG_SOCK"
  if initdb -D "$PGDATA" -U postgres --encoding=UTF8 --locale=C -A trust >"$RUN_DIR/pg-initdb.log" 2>&1 &&
     pg_ctl -D "$PGDATA" \
       -o "-p $PG_PORT -c listen_addresses=127.0.0.1 -c unix_socket_directories=$PG_SOCK" \
       -l "$PG_LOG" start >"$RUN_DIR/pg-start.log" 2>&1; then
    for _ in $(seq 1 60); do pg_isready -h 127.0.0.1 -p "$PG_PORT" -U postgres >/dev/null 2>&1 && break; sleep 0.25; done
    PG_PID="$(head -1 "$PGDATA/postmaster.pid" 2>/dev/null)"
    if createdb -h 127.0.0.1 -p "$PG_PORT" -U postgres keel_notify_evidence >"$RUN_DIR/pg-createdb.log" 2>&1; then
      POSTGRES_OK=1
    else
      fail "createdb on the throw-away cluster failed"
      say "    see $RUN_DIR/pg-createdb.log"
    fi
  else
    fail "PostgreSQL did not start"
    say "    see $RUN_DIR/pg-start.log and $PG_LOG"
  fi
  if [[ "$POSTGRES_OK" == "1" ]]; then
    say "== go test -p 1 -count=1 -v ./internal/store ./internal/notify ./internal/harnessapi (KEEL_TEST_DSN)"
    # -p 1: the three packages share one throw-away cluster, and their identity
    # writers deadlock against each other when the packages run concurrently
    # (observed PostgreSQL 40P01 between the sandbox-visibility and bot-avatar
    # fixtures; unrelated to notify). The suites run one package at a time, the
    # same isolation their own cleanup assumes.
    if ( cd "$ROOT" && KEEL_TEST_DSN="postgres://postgres@127.0.0.1:$PG_PORT/keel_notify_evidence?sslmode=disable" \
         go test -p 1 -count=1 -v ./internal/store ./internal/notify ./internal/harnessapi ) \
         >"$RUN_DIR/pg-dual-implementation.txt" 2>&1; then
      local_pass=$(grep -c '^--- PASS' "$RUN_DIR/pg-dual-implementation.txt")
      local_fail=$(grep -c '^--- FAIL' "$RUN_DIR/pg-dual-implementation.txt")
      local_dsn_skips=$(grep -c 'KEEL_TEST_DSN not set' "$RUN_DIR/pg-dual-implementation.txt")
      say "   PASS=$local_pass FAIL=$local_fail dsnSkips=$local_dsn_skips"
      [[ "$local_fail" == "0" ]] || fail "the PostgreSQL suites failed"
      [[ "$local_dsn_skips" == "0" ]] || fail "a suite skipped for a missing DSN despite KEEL_TEST_DSN being set"
      grep -q '^--- PASS: TestPGNotificationDeviceUpsertBranches' "$RUN_DIR/pg-dual-implementation.txt" ||
        fail "the notification-device PostgreSQL wrapper did not run"
    else
      fail "go test against PostgreSQL failed"
      tail -40 "$RUN_DIR/pg-dual-implementation.txt" >&2
    fi
    # Stop and drop the cluster as soon as its lane is done (cleanup re-asserts).
    pg_ctl -D "$PGDATA" -m fast stop >/dev/null 2>&1 || true
    sleep 0.5
    [[ -n "$PG_PID" ]] && kill -9 "$PG_PID" 2>/dev/null || true
    rm -rf "$PGDATA" "$PG_SOCK"
  fi
else
  say "== PostgreSQL skipped (no initdb/pg_ctl, or KEEL_NOTIFY_SKIP_PG=1)"
fi

# ---- 3. delivery lane (task 2.3) ------------------------------------------
say "== delivery: real notify.Service + real webpush.Pusher"
mkdir -p "$RUN_DIR/delivery"
for scenario in one-online-one-offline 410-disables-the-device; do
  if "$DELIVERY_BIN" --scenario "$scenario" --dir "$RUN_DIR/delivery/$scenario" \
      --push-log "$RUN_DIR/delivery/$scenario.push.jsonl" \
      --material-out "$SECRETS/$scenario.material.json" \
      --out "$RUN_DIR/delivery/$scenario.json" 2>"$RUN_DIR/delivery/$scenario.err"; then
    say "   $scenario: PASS"
  else
    fail "$scenario failed; see $RUN_DIR/delivery/$scenario.json"
  fi
done
# The crash boundary with a real SIGKILL: one process claims the push and
# blocks, this script kills it with -9, and a second process reads what the
# killed claim left behind. The in-process variant (kill9-then-restart...)
# stays as the tighter unit shape; this one proves the same fact across a real
# process death.
say "== kill -9 boundary (two processes over one database)"
mkdir -p "$RUN_DIR/delivery/kill9"
HOLD_OUT="$RUN_DIR/delivery/hold-claim.json"
"$DELIVERY_BIN" --scenario hold-claim --dir "$RUN_DIR/delivery/kill9" --hold \
    --push-log "$RUN_DIR/delivery/kill9.push.jsonl" --out "$HOLD_OUT" \
    --material-out "$SECRETS/hold-claim.material.json" \
    >"$RUN_DIR/delivery/hold-claim.log" 2>&1 &
HOLD_PID=$!
HOLD_READY=0
for _ in $(seq 1 300); do
  if [[ -s "$HOLD_OUT" ]]; then HOLD_READY=1; break; fi
  kill -0 "$HOLD_PID" 2>/dev/null || break
  sleep 0.1
done
if [[ "$HOLD_READY" != "1" ]]; then
  fail "the holder process never claimed the push; see $RUN_DIR/delivery/hold-claim.log"
  kill -9 "$HOLD_PID" 2>/dev/null || true
else
  # SIGSTOP first is unnecessary: the holder writes its result file and then
  # blocks in a sleep, so the claim is already durable when the kill lands.
  kill -9 "$HOLD_PID" 2>/dev/null || true
  KILLED_PID="$HOLD_PID"
  wait "$HOLD_PID" 2>/dev/null || true
  if kill -0 "$HOLD_PID" 2>/dev/null; then
    fail "the holder process survived SIGKILL"
  else
    say "   holder killed with SIGKILL (pid $HOLD_PID)"
  fi
  HOLD_IDS="$(python3 -c "import json,sys; d=json.load(open(sys.argv[1]))['extra']; print(d['notificationId'], d['tenant'], d['account'], d['session'])" "$HOLD_OUT" 2>/dev/null)"
  read -r NOTIFICATION_ID HOLD_TENANT HOLD_ACCOUNT HOLD_SESSION <<<"$HOLD_IDS"
  if [[ -z "${NOTIFICATION_ID:-}" || -z "${HOLD_TENANT:-}" ]]; then
    fail "the holder result does not name the notification and its ids"
  elif "$DELIVERY_BIN" --scenario after-kill --dir "$RUN_DIR/delivery/kill9" \
      --notification "$NOTIFICATION_ID" \
      --tenant "$HOLD_TENANT" --account "$HOLD_ACCOUNT" --session "$HOLD_SESSION" \
      --material-out "$SECRETS/after-kill.material.json" \
      --out "$RUN_DIR/delivery/after-kill.json" 2>"$RUN_DIR/delivery/after-kill.err"; then
    say "   after-kill: PASS (successor recorded push_result_unknown, zero pusher calls)"
  else
    fail "after-kill failed; see $RUN_DIR/delivery/after-kill.json"
  fi
fi

# In-process shape of the same boundary (claim without a record, successor
# sweep in the same process image).
mkdir -p "$RUN_DIR/delivery/claim"
if "$DELIVERY_BIN" --scenario kill9-then-restart-does-not-repush \
    --dir "$RUN_DIR/delivery/claim" --push-log "$RUN_DIR/delivery/claim.push.jsonl" \
    --material-out "$SECRETS/claimed-then-restart.material.json" \
    --out "$RUN_DIR/delivery/claimed-then-restart.json" 2>"$RUN_DIR/delivery/claimed-then-restart.err"; then
  say "   claimed-then-restart: PASS"
else
  fail "claimed-then-restart failed; see $RUN_DIR/delivery/claimed-then-restart.json"
fi

# ---- 4. real serve + fake push service ------------------------------------
say "== fake push service on 127.0.0.1:$PUSH_PORT"
node "$ROOT/scripts/keel-notify-e2e/fake-push-service.mjs" --port "$PUSH_PORT" \
  --log "$RUN_DIR/push-service.jsonl" >"$RUN_DIR/push-service.server.log" 2>&1 &
PUSH_PID=$!
for _ in $(seq 1 60); do
  curl -fsS --max-time 1 -o /dev/null "http://127.0.0.1:$PUSH_PORT/healthz" && break
  kill -0 "$PUSH_PID" 2>/dev/null || { say "FAIL: fake push service exited"; exit 1; }
  sleep 0.1
done
curl -fsS --max-time 1 -o /dev/null "http://127.0.0.1:$PUSH_PORT/healthz" ||
  { say "FAIL: fake push service never answered"; exit 1; }

say "== VAPID triple (generated for this run, never printed)"
node -e '
const {generateKeyPairSync} = require("node:crypto");
const pair = generateKeyPairSync("ec", {namedCurve: "prime256v1"});
const pub = pair.publicKey.export({format: "jwk"}), priv = pair.privateKey.export({format: "jwk"});
const point = Buffer.concat([Buffer.from([4]), Buffer.from(pub.x,"base64url"), Buffer.from(pub.y,"base64url")]);
console.log("pub=" + point.toString("base64url"));
console.log("priv=" + priv.d);
' > "$SECRETS/vapid.env"
chmod 600 "$SECRETS/vapid.env"
VAPID_PUBLIC="$(sed -n 's/^pub=//p' "$SECRETS/vapid.env")"
VAPID_PRIVATE="$(sed -n 's/^priv=//p' "$SECRETS/vapid.env")"
[[ -n "$VAPID_PUBLIC" && -n "$VAPID_PRIVATE" ]] || { say "FAIL: VAPID generation failed"; exit 1; }

PROJECT="$RUN_DIR/serve-project"
mkdir -p "$PROJECT" "$RUN_DIR/keel-home/data"
cat > "$PROJECT/keel.toml" <<EOF
version = 1

[server]
addr = "127.0.0.1:$SERVE_PORT"
auth = "local-only"

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "$RUN_DIR/keel-home/data/keel.db"
EOF
printf 'version = 1\n' > "$PROJECT/global.toml"

say "== keel serve on 127.0.0.1:$SERVE_PORT (SQLite, local-only, web=$WEB_BUILD)"
KEEL_HOME="$RUN_DIR/keel-home" \
KEEL_WEBPUSH_VAPID_PUBLIC_KEY="$VAPID_PUBLIC" \
KEEL_WEBPUSH_VAPID_PRIVATE_KEY="$VAPID_PRIVATE" \
KEEL_WEBPUSH_VAPID_SUBJECT="mailto:notify-e2e@example.test" \
  "$KEEL_BIN" serve --project "$PROJECT" --config "$PROJECT/global.toml" --web-dir "$WEB_BUILD" \
  >"$LOG" 2>&1 &
SERVE_PID=$!
READY=0
for _ in $(seq 1 120); do
  curl -fsS --max-time 1 "http://127.0.0.1:$SERVE_PORT/v1/health" >/dev/null 2>&1 && { READY=1; break; }
  kill -0 "$SERVE_PID" 2>/dev/null || { say "FAIL: keel serve exited before readiness"; tail -40 "$LOG" >&2; exit 1; }
  sleep 0.25
done
[[ "$READY" == "1" ]] || { say "FAIL: keel serve never became healthy"; tail -40 "$LOG" >&2; exit 1; }
grep -q "web push sender enabled" "$LOG" || fail "the server did not report the web push sender enabled"
grep -q "route permission matrix verified" "$LOG" || fail "the route permission matrix was not verified"

# The serve DB is the shared substrate: the evidence program writes device rows
# and the management face (HTTP + browser) reads them.
SERVE_DB="$RUN_DIR/keel-home/data/keel.db"
TENANT_ARGS=(--db "$SERVE_DB" --tenant "$SERVE_TENANT" --account "$SERVE_ACCOUNT")

say "== seed the two devices into the serve database"
# A session is needed for the delivery leg (the recipient account comes from the
# session's ownership). Create it through the real API.
SERVE_SESSION="$(curl -fsS -X POST -H "X-Tenant-ID: $SERVE_TENANT" \
  -H 'content-type: application/json' -d '{"botId":"owner"}' \
  "http://127.0.0.1:$SERVE_PORT/v1/sessions" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("sessionId",""))')"
[[ -n "$SERVE_SESSION" ]] || fail "could not create a session through the real API"

if "$DELIVERY_BIN" --scenario shared-seed "${TENANT_ARGS[@]}" --session "$SERVE_SESSION" \
    --material-out "$SECRETS/shared-seed.material.json" \
    --out "$RUN_DIR/delivery/shared-seed.json" 2>"$RUN_DIR/delivery/shared-seed.err"; then
  say "   shared-seed: PASS"
else
  fail "shared-seed failed; see $RUN_DIR/delivery/shared-seed.json"
fi

# The 410 leg writes real HTTP requests to the local fake push service and the
# product disables the device; the serve's own management face then reports it.
if "$DELIVERY_BIN" --scenario shared-delivery "${TENANT_ARGS[@]}" --session "$SERVE_SESSION" \
    --push-url "http://127.0.0.1:$PUSH_PORT" --verbose \
    --material-out "$SECRETS/shared-delivery.material.json" \
    --out "$RUN_DIR/delivery/shared-delivery.json" 2>"$RUN_DIR/delivery/shared-delivery.err"; then
  say "   shared-delivery: PASS"
else
  fail "shared-delivery failed; see $RUN_DIR/delivery/shared-delivery.json"
fi

# The live server's own VAPID pair (generated above) is material too: a leak of
# the deployment's private key would appear in serve.log or a response, so the
# reporter greps for it exactly like the lane-generated pairs.
python3 - "$SECRETS/vapid.env" "$SECRETS/serve-vapid.material.json" <<'PYGEN'
import json, sys
env_file, out = sys.argv[1:]
public = private = ""
for line in open(env_file, encoding="utf-8"):
    if line.startswith("pub="):
        public = line[4:].strip()
    elif line.startswith("priv="):
        private = line[5:].strip()
json.dump({"vapidPublicKey": [public] if public else [],
           "vapidPrivateKey": [private] if private else []},
          open(out, "w", encoding="utf-8"), indent=2)
PYGEN
chmod 600 "$SECRETS/serve-vapid.material.json"

# ---- 5. browser + HTTP lane ----------------------------------------------
say "== browser + HTTP lane (real serve, real web client)"
export E2E_BASE="http://127.0.0.1:$SERVE_PORT"
export E2E_EVIDENCE="$RUN_DIR"
export E2E_REPO_ROOT="$ROOT"
export E2E_HEAD_COMMIT="${START_COMMIT:-$(cd "$ROOT" && git rev-parse HEAD)}"
export E2E_HEAD_TREE="${START_TREE:-$(cd "$ROOT" && git rev-parse HEAD^{tree})}"
export E2E_TENANT="$SERVE_TENANT"
export E2E_ACCOUNT="$SERVE_ACCOUNT"
export E2E_SESSION="$SERVE_SESSION"
export E2E_PUSH_URL="http://127.0.0.1:$PUSH_PORT"
export E2E_PUSH_LOG="$RUN_DIR/push-service.jsonl"
E2E_MATERIAL_FILES="$(ls "$SECRETS"/*.material.json 2>/dev/null | tr '\n' ':' | sed -e 's/:$//')"
export E2E_MATERIAL_FILES
export E2E_SERVE_LOG="$LOG"
export E2E_KEEL_BIN="$KEEL_BIN"
export E2E_PROJECT="$PROJECT"

export E2E_CHROME="${E2E_CHROME:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}"
export PLAYWRIGHT_CORE="${PLAYWRIGHT_CORE:-/Users/kzf/.npm/_npx/e41f203b7505f1fb/node_modules/playwright-core/index.mjs}"
export E2E_HEADLESS="${E2E_HEADLESS:-true}"

set +e
node "$ROOT/scripts/keel-notify-e2e/e2e.mjs"
E2E_CODE=$?
set -e
[[ "$E2E_CODE" == "0" ]] || fail "the browser/HTTP lane exited $E2E_CODE"

# ---- 6. report ------------------------------------------------------------
if [[ -f "$RUN_DIR/steps.json" ]]; then
  node "$ROOT/scripts/keel-notify-e2e/report.mjs" "$RUN_DIR" || fail "report generation failed"
else
  fail "the browser/HTTP lane produced no steps.json"
fi

say "== summary"
python3 - "$RUN_DIR" <<'PY'
import glob, json, os, sys
run_dir = sys.argv[1]
for path in sorted(glob.glob(os.path.join(run_dir, "delivery", "*.json"))):
    try:
        doc = json.load(open(path, encoding="utf-8"))
    except Exception as exc:
        print("  %-42s unreadable: %s" % (os.path.basename(path), exc))
        continue
    assertions = doc.get("assertions", [])
    bad = [a for a in assertions if not a.get("ok")]
    passed = doc.get("passed")
    print("  %-42s passed=%s assertions=%d failed=%d" % (os.path.basename(path), passed, len(assertions), len(bad)))
PY
say "evidence: $RUN_DIR/report.html"
[[ "$FAILURES" == "0" ]] || { say "$FAILURES failure(s)"; exit 1; }
exit 0
