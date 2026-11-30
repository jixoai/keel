#!/usr/bin/env bash
# Temporary compatibility wrapper for the pre-layered serve topology flags.
#
# The layered-config change removed --dsn/--tenant/--auth/--config-file/--mcp
# from `keel serve`; topology now comes from
# <project>/keel.toml over the global config. Older scripts can keep their
# command lines for one release by routing them through this wrapper:
#
#   scripts/lib/keel-serve-compat.sh <keel-bin> serve <old flags...>
#
# It writes a throw-away project keel.toml + global config and then execs the
# real serve command. Do not add new callers; migrate to --project/--config.
set -euo pipefail

if [[ $# -lt 2 ]]; then
  echo "usage: $0 <keel-bin> serve [flags...]" >&2
  exit 2
fi
BIN="$1"; shift
if [[ "${1:-}" == "serve" ]]; then shift; fi

addr="${KEEL_SERVE_ADDR:-}"
auth="${KEEL_AUTH:-}"
tenant="${KEEL_SERVE_TENANT:-}"
insecure="${KEEL_INSECURE:-}"
dsn="${KEEL_DSN:-}"
disable_rls="${KEEL_RLS:-}"
config_file=""
mcp_config=""
mcp_project=""
pass=()

abspath() {
  case "$1" in
    /*) printf '%s' "$1" ;;
    *) printf '%s/%s' "$PWD" "$1" ;;
  esac
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --addr=*) addr="${1#*=}"; shift ;;
    --tenant=*) tenant="${1#*=}"; shift ;;
    --auth=*) auth="${1#*=}"; shift ;;
    --dsn=*) dsn="${1#*=}"; shift ;;
    --config-file=*) config_file="${1#*=}"; shift ;;
    --mcp=*) mcp_config="${1#*=}"; shift ;;
    --mcp-project=*) mcp_project="${1#*=}"; shift ;;
    --addr) addr="${2:-}"; shift 2 ;;
    --tenant) tenant="${2:-}"; shift 2 ;;
    --auth) auth="${2:-}"; shift 2 ;;
    --insecure) insecure=1; shift ;;
    --dsn) dsn="${2:-}"; shift 2 ;;
    --config-file) config_file="${2:-}"; shift 2 ;;
    --mcp) mcp_config="${2:-}"; shift 2 ;;
    --mcp-project) mcp_project="${2:-}"; shift 2 ;;
    --no-auto-db) shift ;; # layered config has no auto-DB path
    *) pass+=("$1"); shift ;;
  esac
done

tmp="$(mktemp -d "${TMPDIR:-/tmp}/keel-serve-compat.XXXXXX")"
trap 'rm -rf "$tmp"' EXIT
project="$tmp/project"
mkdir -p "$project"

dsn_env="KEEL_SERVE_COMPAT_DSN"
if [[ -n "$dsn" ]]; then
  export "$dsn_env=$dsn"
fi

{
  echo "version = 1"
  echo
  echo "[storage]"
  echo "backend = \"postgres\""
  echo "dsn_env = \"$dsn_env\""
  case "$disable_rls" in
    off|0|false|no) echo "disable_rls = true" ;;
  esac
  if [[ -n "$config_file" ]]; then
    echo
    echo "[assembly]"
    printf 'file = "%s"\n' "$(abspath "$config_file")"
  fi
  if [[ -n "$mcp_config" || -n "$mcp_project" ]]; then
    echo
    echo "[mcp]"
    [[ -n "$mcp_config" ]] && printf 'config = "%s"\n' "$(abspath "$mcp_config")"
    [[ -n "$mcp_project" ]] && printf 'project = "%s"\n' "$(abspath "$mcp_project")"
  fi
} >"$tmp/config.toml"

{
  echo "version = 1"
  echo
  echo "[server]"
  [[ -n "$addr" ]] && printf 'addr = "%s"\n' "$addr"
  [[ -n "$auth" ]] && printf 'auth = "%s"\n' "$auth"
  [[ -n "$tenant" ]] && printf 'tenant = "%s"\n' "$tenant"
  if [[ -n "$insecure" && "$insecure" != "0" && "$insecure" != "false" ]]; then
    echo "insecure = true"
  fi
} >"$project/keel.toml"

while IFS='=' read -r name _; do
  case "$name" in
    KEEL_BOARD_*|KEEL_SUPERAGENT_*|KEEL_PLACEMENT_*) unset "$name" ;;
  esac
done < <(env)

"$BIN" serve --project "$project" --config "$tmp/config.toml" ${pass[@]+"${pass[@]}"} &
child=$!
forward() {
  kill -TERM "$child" 2>/dev/null || true
}
trap forward TERM INT
wait "$child"
status=$?
trap - TERM INT
exit "$status"
