#!/usr/bin/env bash
# Script-level smoke check for the layered serve-config migration.
#
# It does not touch a developer deployment:
#   1. `bash -n` on every migrated shell script and `node --check` on the
#      migrated E2E lanes;
#   2. the compatibility wrapper against a stub keel binary: old flags
#      (--addr=…, -addr …), KEEL_RLS=off, --config-file and --mcp must produce a
#      project keel.toml with [server]/[storage]/[assembly]/[mcp];
#   3. build keel and prove the generated config loads for real:
#      - `keel doctor --project` succeeds on the SQLite-core project;
#      - `keel serve --project … --config …` starts on a free loopback port
#        against the generated SQLite core config, answers /v1/health and
#        stops cleanly (skip with KEEL_CONFIG_SMOKE_SERVE=0);
#   4. with KEEL_CONFIG_SMOKE_PG=1: also start a throwaway PostgreSQL cluster
#      with the system tools and prove the generated SQLite core + NON-CORE
#      external postgres mount config loads and serves.
#
# Usage:
#   scripts/keel-config-smoke.sh
#   KEEL_CONFIG_SMOKE_PG=1 scripts/keel-config-smoke.sh
#   KEEL_CONFIG_SMOKE_SERVE=0 scripts/keel-config-smoke.sh   # syntax/wrapper only
#
# Requires: bash 3.2+, node (syntax step), go (serve step); PostgreSQL 18
# tools only for the optional external-mount PG step.
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/keel-config-smoke.XXXXXX")"
SERVE_PID=""
PG_STARTED=0
TEMP_PG_LIB=""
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
  if [[ "$PG_STARTED" == "1" && -n "$TEMP_PG_LIB" ]]; then
    # shellcheck source=lib/temp-pg.sh
    source "$TEMP_PG_LIB"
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
    'engine = "sqlite"' \
    'name = "external-pg"' \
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
elif grep -q 'no DSN' "$WORK/err.log"; then
  say "ok   wrapper rejects an empty DSN with a clear error"
else
  say "FAIL wrapper empty-DSN error is unclear: $(cat "$WORK/err.log")"
  FAILURES=$((FAILURES + 1))
fi

# A sqlite:<path> DSN is the core mount itself: the wrapper must emit a SQLite
# core with no postgres mount, and the generated config must load.
if STUB_TOML="$WORK/keel-sqlite.toml" STUB_GLOBAL="$WORK/global-sqlite.toml" \
  bash "$ROOT/scripts/lib/keel-serve-compat.sh" "$WORK/stub-keel" serve \
    --addr=127.0.0.1:13601 --auth local-only \
    --dsn="sqlite:$WORK/compat-core.db" >/dev/null 2>"$WORK/sqlite-err.log"; then
  for want in 'core_mount = "local"' 'engine = "sqlite"' "path = \"$WORK/compat-core.db\""; do
    if grep -F -q "$want" "$WORK/keel-sqlite.toml"; then
      say "ok   sqlite wrapper wrote $want"
    else
      say "FAIL sqlite wrapper did not write $want"
      FAILURES=$((FAILURES + 1))
    fi
  done
  if grep -F -q 'engine = "postgres"' "$WORK/keel-sqlite.toml"; then
    say "FAIL sqlite wrapper added a postgres mount for a sqlite DSN"
    FAILURES=$((FAILURES + 1))
  else
    say "ok   sqlite wrapper wrote no postgres mount"
  fi
else
  say "FAIL sqlite wrapper exited non-zero: $(cat "$WORK/sqlite-err.log" 2>/dev/null)"
  FAILURES=$((FAILURES + 1))
fi

say "== config generator (--dsn-env legacy alias => SQLite core + non-core postgres mount)"
# The legacy --dsn-env spelling must never produce a postgres core mount: the
# generator writes a SQLite core (default <dir>/runtime.db) plus a non-core
# external postgres mount for board/superagent.
# shellcheck source=lib/keel-project-config.sh
source "$ROOT/scripts/lib/keel-project-config.sh"
GEN_DIR="$WORK/generator"
GEN_RESULT="$(keel_write_serve_project "$GEN_DIR" \
    --addr 127.0.0.1:13602 --auth local-only --tenant 11111111-2222-3333-4444-555555555555 \
    --dsn-env KEEL_LEGACY_PG 2>"$WORK/gen-err.log")" && GEN_RC=0 || GEN_RC=$?
if [[ "$GEN_RC" == "0" ]]; then
  if grep -F -q 'core_mount = "local"' "$GEN_DIR/keel.toml" &&
     grep -F -q 'engine = "sqlite"' "$GEN_DIR/keel.toml" &&
     grep -F -q "path = \"$GEN_DIR/runtime.db\"" "$GEN_DIR/keel.toml" &&
     grep -F -q 'name = "external-pg"' "$GEN_DIR/keel.toml" &&
     grep -F -q 'engine = "postgres"' "$GEN_DIR/keel.toml" &&
     grep -F -q 'dsn_env = "KEEL_LEGACY_PG"' "$GEN_DIR/keel.toml" &&
     ! grep -F -q 'core_mount = "external-pg"' "$GEN_DIR/keel.toml"; then
    say "ok   --dsn-env generator writes SQLite core + non-core external postgres mount"
  else
    say "FAIL --dsn-env generator shape is wrong"
    cat "$GEN_DIR/keel.toml" >&2
    FAILURES=$((FAILURES + 1))
  fi
else
  say "FAIL --dsn-env generator exited non-zero: $(cat "$WORK/gen-err.log" 2>/dev/null)"
  FAILURES=$((FAILURES + 1))
fi
# The JS generator uses the same shape (sqlitePath default when only dsnEnv is given).
if command -v node >/dev/null 2>&1; then
  if node -e '
    const { writeServeProject } = require(process.argv[1]);
    writeServeProject(process.argv[2], { addr: "127.0.0.1:13603", auth: "local-only", tenant: "11111111-2222-3333-4444-555555555555", dsnEnv: "KEEL_LEGACY_PG" });
  ' "$ROOT/scripts/lib/keel-project-config.mjs" "$WORK/gen-js" 2>"$WORK/gen-js-err.log"; then
    if grep -F -q 'engine = "sqlite"' "$WORK/gen-js/keel.toml" &&
       grep -F -q 'engine = "postgres"' "$WORK/gen-js/keel.toml" &&
       grep -F -q 'dsn_env = "KEEL_LEGACY_PG"' "$WORK/gen-js/keel.toml" &&
       ! grep -F -q 'core_mount = "external-pg"' "$WORK/gen-js/keel.toml"; then
      say "ok   JS --dsnEnv generator writes SQLite core + non-core external postgres mount"
    else
      say "FAIL JS --dsnEnv generator shape is wrong"
      cat "$WORK/gen-js/keel.toml" >&2
      FAILURES=$((FAILURES + 1))
    fi
  else
    say "FAIL JS --dsnEnv generator failed: $(cat "$WORK/gen-js-err.log" 2>/dev/null)"
    FAILURES=$((FAILURES + 1))
  fi
fi

say "== real serve (generated SQLite core config)"
if [[ "${KEEL_CONFIG_SMOKE_SERVE:-1}" != "1" ]]; then
  say "skip (set KEEL_CONFIG_SMOKE_SERVE=1 to build keel and start serve)"
elif ! command -v go >/dev/null 2>&1; then
  say "skip real serve (go not found)"
else
  say "building keel"
  if ! ( cd "$ROOT" && GOTOOLCHAIN=auto go build -o "$WORK/keel" ./cmd/keel ); then
    fail "go build ./cmd/keel"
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
      CORE_DB="$WORK/core/keel.db"
      mkdir -p "$WORK/core" "$WORK/web" "$WORK/home"
      if ! keel_write_serve_project "$PROJECT" \
          --addr "127.0.0.1:$PORT" --auth local-only \
          --tenant 11111111-2222-3333-4444-555555555555 \
          --sqlite-path "$CORE_DB" >/dev/null; then
        fail "could not write the smoke project config"
      elif ! grep -F -q 'engine = "sqlite"' "$PROJECT/keel.toml" || ! grep -F -q "path = \"$CORE_DB\"" "$PROJECT/keel.toml"; then
        fail "generated smoke config is not SQLite-core: $(cat "$PROJECT/keel.toml")"
      else
        cp "$PROJECT/global.toml" "$WORK/home/config.toml"
        if KEEL_HOME="$WORK/home" KEEL_AUTH=local-only \
            KEEL_SERVE_TENANT=11111111-2222-3333-4444-555555555555 \
            "$WORK/keel" doctor --project "$PROJECT" >"$WORK/doctor.out" 2>&1; then
          if grep -F -q 'core_mount=local engine=sqlite' "$WORK/doctor.out"; then
            say "ok   keel doctor loaded the generated SQLite-core config"
          else
            fail "keel doctor did not report the SQLite core mount"
            cat "$WORK/doctor.out" >&2
          fi
        else
          fail "keel doctor rejected the generated config"
          cat "$WORK/doctor.out" >&2
        fi
        KEEL_HOME="$WORK/home" \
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
          say "ok   real serve healthy on 127.0.0.1:$PORT (generated SQLite core config)"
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
fi

say "== external PostgreSQL mount (optional, KEEL_CONFIG_SMOKE_PG=1)"
if [[ "${KEEL_CONFIG_SMOKE_PG:-0}" != "1" ]]; then
  say "skip (set KEEL_CONFIG_SMOKE_PG=1 to prove a SQLite core + external postgres mount config loads)"
elif [[ ! -x "$WORK/keel" ]]; then
  say "skip (real serve build did not run; set KEEL_CONFIG_SMOKE_SERVE=1 too)"
else
  for tool in initdb pg_ctl psql lsof; do
    command -v "$tool" >/dev/null 2>&1 || { fail "missing $tool for KEEL_CONFIG_SMOKE_PG=1"; exit 1; }
  done
  TEMP_PG_LIB="$ROOT/scripts/lib/temp-pg.sh"
  # shellcheck source=lib/temp-pg.sh
  source "$TEMP_PG_LIB"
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
      # shellcheck source=lib/keel-project-config.sh
      source "$ROOT/scripts/lib/keel-project-config.sh"
      PG_PROJECT="$WORK/pg-project"
      if ! keel_write_serve_project "$PG_PROJECT" \
          --addr "127.0.0.1:13641" --auth local-only \
          --tenant 11111111-2222-3333-4444-555555555555 \
          --sqlite-path "$WORK/pg-core/keel.db" \
          --external-pg-env KEEL_DSN --external-pg-name external-pg >/dev/null; then
        fail "could not write the external-mount smoke config"
      else
        if grep -F -q 'core_mount = "local"' "$PG_PROJECT/keel.toml" &&
           grep -F -q 'name = "external-pg"' "$PG_PROJECT/keel.toml" &&
           grep -F -q 'engine = "postgres"' "$PG_PROJECT/keel.toml" &&
           ! grep -F -q 'core_mount = "external-pg"' "$PG_PROJECT/keel.toml"; then
          say "ok   external mount config keeps SQLite core + non-core postgres mount"
        else
          fail "external mount config shape is wrong: $(cat "$PG_PROJECT/keel.toml")"
        fi
        mkdir -p "$WORK/pg-home"
        cp "$PG_PROJECT/global.toml" "$WORK/pg-home/config.toml"
        if KEEL_HOME="$WORK/pg-home" KEEL_DSN="$DSN" KEEL_AUTH=local-only \
            KEEL_SERVE_TENANT=11111111-2222-3333-4444-555555555555 \
            "$WORK/keel" doctor --project "$PG_PROJECT" >"$WORK/pg-doctor.out" 2>&1; then
          if grep -F -q 'core_mount=local engine=sqlite' "$WORK/pg-doctor.out" &&
             grep -F -q 'mount external-pg' "$WORK/pg-doctor.out"; then
            say "ok   keel doctor loaded the SQLite core + external postgres mount config"
          else
            fail "keel doctor output missed the SQLite core or external mount"
            cat "$WORK/pg-doctor.out" >&2
          fi
        else
          fail "keel doctor rejected the SQLite core + external postgres mount config"
          cat "$WORK/pg-doctor.out" >&2
        fi
      fi
    fi
    temp_pg_stop "$WORK/pg"
    PG_STARTED=0
  fi
fi

if [[ "$FAILURES" -ne 0 ]]; then
  say "result: $FAILURES failure(s)"
  exit 1
fi
say "result: ok"
