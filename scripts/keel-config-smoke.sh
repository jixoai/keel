#!/usr/bin/env bash
# Script-level smoke check for the layered serve-config migration.
#
# It does not touch a developer deployment:
#   1. `bash -n` on every migrated shell script and `node --check` on the
#      migrated E2E lanes;
#   2. the compatibility wrapper against a stub keel binary: old flags
#      (--addr=…, -addr …), KEEL_RLS=off, --config-file and --mcp must produce a
#      project keel.toml with [server]/[storage]/[assembly]/[mcp];
#   3. with KEEL_CONFIG_SMOKE_PG=1: build keel, start a throwaway PostgreSQL
#      cluster with the system tools, start the real
#      `keel serve --project … --config …` on a free loopback port, wait for
#      /v1/health and stop everything.
#
# Usage:
#   scripts/keel-config-smoke.sh
#   KEEL_CONFIG_SMOKE_PG=1 scripts/keel-config-smoke.sh
#
# Requires: bash 3.2+, node (syntax step), go + PostgreSQL 18 tools (PG step).
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# shellcheck source=lib/temp-pg.sh
source "$ROOT/scripts/lib/temp-pg.sh"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/keel-config-smoke.XXXXXX")"
SERVE_PID=""
PG_STARTED=0
FAILURES=0
PORT=""

say() { printf '%s\n' "$*"; }
fail() { say "FAIL: $*" >&2; FAILURES=$((FAILURES + 1)); }

cleanup() {
  local code=$?
  trap - EXIT INT TERM
  if [[ -n "$SERVE_PID" ]] && kill -0 "$SERVE_PID" 2>/dev/null; then
    kill -TERM "$SERVE_PID" 2>/dev/null || true
    for _ in $(seq 1 50); do kill -0 "$SERVE_PID" 2>/dev/null || break; sleep 0.1; done
    kill -KILL "$SERVE_PID" 2>/dev/null || true
  fi
  if [[ "$PG_STARTED" == "1" ]]; then
    temp_pg_stop "$WORK/pg"
  fi
  rm -rf "$WORK"
  exit "$code"
}
trap cleanup EXIT INT TERM

SHELL_SCRIPTS=(
  scripts/lib/keel-project-config.sh
  scripts/lib/keel-serve-compat.sh
  scripts/keel-config-smoke.sh
  scripts/serve-local.sh
  scripts/keel-identity-e2e/run.sh
  scripts/keel-creation-e2e/run.sh
  scripts/keel-attachment-e2e/run.sh
  scripts/keel-telemetry-e2e/run.sh
  scripts/keel-commands-e2e/run.sh
  scripts/keel-checkpoint-e2e/run.sh
  scripts/model-cli-e2e.sh
  scripts/mcp-apps-e2e.sh
  scripts/mcp-apps-degrade-e2e.sh
  scripts/mcp-apps-perf.sh
  scripts/real-model-e2e.sh
)
JS_SCRIPTS=(
  scripts/lib/keel-project-config.mjs
  scripts/keel-identity-e2e/e2e.mjs
  scripts/keel-creation-e2e/e2e.mjs
  scripts/keel-commands-e2e/e2e.mjs
  scripts/keel-checkpoint-e2e/e2e.mjs
  scripts/keel-telemetry-e2e/e2e.mjs
)

say "== syntax"
for rel in "${SHELL_SCRIPTS[@]}"; do
  if bash -n "$ROOT/$rel" 2>"$WORK/syntax.log"; then
    say "ok   bash -n $rel"
  else
    say "FAIL bash -n $rel"
    cat "$WORK/syntax.log" >&2
    FAILURES=$((FAILURES + 1))
  fi
done
if command -v node >/dev/null 2>&1; then
  for rel in "${JS_SCRIPTS[@]}"; do
    if node --check "$ROOT/$rel" 2>"$WORK/syntax.log"; then
      say "ok   node --check $rel"
    else
      say "FAIL node --check $rel"
      cat "$WORK/syntax.log" >&2
      FAILURES=$((FAILURES + 1))
    fi
  done
else
  say "skip node --check (node not found)"
fi

say "== compatibility wrapper"
cat >"$WORK/stub-keel" <<'STUB'
#!/usr/bin/env bash
set -euo pipefail
project=""
config=""
prev=""
for arg in "$@"; do
  [[ "$prev" == "--project" ]] && project="$arg"
  [[ "$prev" == "--config" ]] && config="$arg"
  prev="$arg"
done
[[ -n "$project" && -f "$project/keel.toml" ]] || { echo "stub: missing project keel.toml" >&2; exit 9; }
[[ -n "$config" && -f "$config" ]] || { echo "stub: missing global config" >&2; exit 9; }
cp "$project/keel.toml" "$STUB_TOML"
cp "$config" "$STUB_GLOBAL"
STUB
chmod +x "$WORK/stub-keel"
printf 'version = 1\n' >"$WORK/assembly.toml"
printf '{"mcpServers":{}}\n' >"$WORK/mcp.json"
if STUB_TOML="$WORK/keel.toml" STUB_GLOBAL="$WORK/global.toml" \
  KEEL_RLS=off KEEL_DSN='postgres://smoke@127.0.0.1/smoke' \
  bash "$ROOT/scripts/lib/keel-serve-compat.sh" "$WORK/stub-keel" serve \
    --addr=127.0.0.1:13600 \
    --tenant=11111111-2222-3333-4444-555555555555 \
    --auth=local-only \
    --config-file="$WORK/assembly.toml" \
    --mcp="$WORK/mcp.json" \
    --web-dir "$WORK/web"; then
  for want in \
    'addr = "127.0.0.1:13600"' \
    'auth = "local-only"' \
    'tenant = "11111111-2222-3333-4444-555555555555"' \
    'core_mount = "local"' \
    '[[storage.mounts]]' \
    'name = "local"' \
    'engine = "postgres"' \
    'dsn_env = "KEEL_SERVE_COMPAT_DSN"' \
    'disable_rls = true' \
    "file = \"$WORK/assembly.toml\"" \
    "config = \"$WORK/mcp.json\""; do
    if grep -F -q "$want" "$WORK/keel.toml"; then
      say "ok   wrapper wrote $want"
    else
      say "FAIL wrapper did not write $want"
      FAILURES=$((FAILURES + 1))
    fi
  done
  if grep -E -q '^(backend|sqlite_control|sqlite_tenants|profile) *=' "$WORK/keel.toml"; then
    say "FAIL wrapper still wrote legacy storage keys"
    FAILURES=$((FAILURES + 1))
  else
    say "ok   wrapper wrote no legacy storage keys"
  fi
  if grep -F -q 'version = 1' "$WORK/global.toml"; then
    say "ok   wrapper wrote the empty global layer"
  else
    say "FAIL wrapper global layer"
    FAILURES=$((FAILURES + 1))
  fi
else
  say "FAIL wrapper exited non-zero"
  FAILURES=$((FAILURES + 1))
fi

# A missing DSN must fail before spawn with a readable error.
if KEEL_DSN='' bash "$ROOT/scripts/lib/keel-serve-compat.sh" "$WORK/stub-keel" serve --addr 127.0.0.1:13600 --auth local-only >/dev/null 2>"$WORK/err.log"; then
  say "FAIL wrapper accepted an empty DSN"
  FAILURES=$((FAILURES + 1))
elif grep -q 'no PostgreSQL DSN' "$WORK/err.log"; then
  say "ok   wrapper rejects an empty DSN with a clear error"
else
  say "FAIL wrapper empty-DSN error is unclear: $(cat "$WORK/err.log")"
  FAILURES=$((FAILURES + 1))
fi

say "== real serve (optional)"
if [[ "${KEEL_CONFIG_SMOKE_PG:-0}" != "1" ]]; then
  say "skip (set KEEL_CONFIG_SMOKE_PG=1 to start a throwaway PostgreSQL and serve)"
else
  for tool in go initdb pg_ctl createdb psql lsof; do
    command -v "$tool" >/dev/null 2>&1 || { fail "missing $tool for KEEL_CONFIG_SMOKE_PG=1"; exit 1; }
  done
  say "building keel"
  if ! ( cd "$ROOT" && GOTOOLCHAIN=auto go build -o "$WORK/keel" ./cmd/keel ); then
    fail "go build ./cmd/keel"
  else
    PG_PORT=""
    for candidate in $(seq 13770 13799); do
      if ! lsof -nP -iTCP:"$candidate" -sTCP:LISTEN >/dev/null 2>&1; then PG_PORT="$candidate"; break; fi
    done
    if [[ -z "$PG_PORT" ]]; then
      fail "no free PostgreSQL port in 13770-13799"
    elif ! DSN="$(temp_pg_start "$WORK/pg" "$PG_PORT" keel_smoke)"; then
      fail "initdb/pg_ctl failed; see $WORK/pg/initdb.log"
      cat "$WORK/pg/initdb.log" >&2 2>/dev/null || true
    else
      PG_STARTED=1
      if [[ -z "$DSN" ]]; then
        fail "temp_pg_start returned no DSN"
      else
        for candidate in $(seq 13640 13679); do
          if ! lsof -nP -iTCP:"$candidate" -sTCP:LISTEN >/dev/null 2>&1; then PORT="$candidate"; break; fi
        done
        if [[ -z "$PORT" ]]; then
          fail "no free serve port in 13640-13679"
        else
          # shellcheck source=lib/keel-project-config.sh
          source "$ROOT/scripts/lib/keel-project-config.sh"
          PROJECT="$WORK/serve-project"
          if ! keel_write_serve_project "$PROJECT" \
              --addr "127.0.0.1:$PORT" --auth local-only \
              --tenant 11111111-2222-3333-4444-555555555555 --dsn-env KEEL_DSN >/dev/null; then
            fail "could not write the smoke project config"
          else
            KEEL_HOME="$WORK/home" KEEL_DSN="$DSN" \
              "$WORK/keel" serve --project "$PROJECT" --config "$PROJECT/global.toml" \
              --web-dir "$WORK/web" >"$WORK/serve.log" 2>&1 &
            SERVE_PID=$!
            READY=0
            for _ in $(seq 1 150); do
              if curl -fsS --max-time 1 "http://127.0.0.1:$PORT/v1/health" >/dev/null 2>&1; then READY=1; break; fi
              kill -0 "$SERVE_PID" 2>/dev/null || break
              sleep 0.2
            done
            if [[ "$READY" == "1" ]]; then
              say "ok   real serve healthy on 127.0.0.1:$PORT (layered project config)"
            else
              fail "real serve did not become healthy; see $WORK/serve.log"
              tail -40 "$WORK/serve.log" >&2
            fi
            if [[ -n "$SERVE_PID" ]] && kill -0 "$SERVE_PID" 2>/dev/null; then
              kill -TERM "$SERVE_PID" 2>/dev/null || true
              for _ in $(seq 1 50); do kill -0 "$SERVE_PID" 2>/dev/null || break; sleep 0.1; done
              kill -KILL "$SERVE_PID" 2>/dev/null || true
            fi
            wait "$SERVE_PID" 2>/dev/null || true
            SERVE_PID=""
          fi
        fi
      fi
      temp_pg_stop "$WORK/pg"
      PG_STARTED=0
    fi
  fi
fi

if [[ "$FAILURES" -ne 0 ]]; then
  say "result: $FAILURES failure(s)"
  exit 1
fi
say "result: ok"
