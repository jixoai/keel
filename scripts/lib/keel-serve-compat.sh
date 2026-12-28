#!/usr/bin/env bash
# Temporary compatibility wrapper for the pre-layered serve topology flags.
#
# The layered-config change removed --addr/--dsn/--tenant/--auth/--insecure/
# --config-file/--mcp/--mcp-project from `keel serve`; topology now comes from
# <project>/keel.toml over the global config. Older scripts can keep their
# command lines for one release by routing them through this wrapper:
#
#   scripts/lib/keel-serve-compat.sh <keel-bin> serve <old flags...>
#
# It writes a throw-away project keel.toml + empty global config, then runs the
# real serve command. It deliberately does NOT `exec`: an EXIT trap cannot run
# after exec, so the temporary directory would leak. The wrapper stays alive as
# the parent, forwards TERM/INT/HUP and removes the directory when serve exits.
# Do not add new callers; migrate to --project/--config.
set -euo pipefail

if [[ $# -lt 2 ]]; then
  echo "usage: $0 <keel-bin> serve [flags...]" >&2
  exit 2
fi
BIN="$1"; shift
case "${1:-}" in
  serve) shift ;;
  --project|--project=*|--config|--config=*)
    echo "keel-serve-compat: this wrapper is only for the removed legacy flags; run '$BIN serve $*' directly for layered config" >&2
    exit 2
    ;;
esac

addr="${KEEL_SERVE_ADDR:-}"
auth="${KEEL_AUTH:-required}"
tenant="${KEEL_SERVE_TENANT:-}"
insecure_raw="${KEEL_INSECURE:-}"
dsn="${KEEL_DSN:-}"
config_file="${KEEL_CONFIG_FILE:-}"
mcp_config="${KEEL_MCP_CONFIG:-}"
mcp_project="${KEEL_MCP_PROJECT:-}"
disable_rls=0
case "$(printf '%s' "${KEEL_RLS:-}" | tr '[:upper:]' '[:lower:]')" in
  off) disable_rls=1 ;;
esac
pass=()

abspath() {
  case "$1" in
    /*) printf '%s' "$1" ;;
    *) printf '%s/%s' "$PWD" "$1" ;;
  esac
}

# parse_bool VALUE NAME: print 1/0, or fail with a clear message.
parse_bool() {
  case "$(printf '%s' "$1" | tr '[:upper:]' '[:lower:]')" in
    1|true|yes|on) printf '1' ;;
    0|false|no|off) printf '0' ;;
    *) echo "keel-serve-compat: $2 must be 1/0/true/false (got $1)" >&2; return 2 ;;
  esac
}

need_value() { # NAME REMAINING_ARGC
  if [[ "$2" -lt 2 ]]; then
    echo "keel-serve-compat: $1 needs a value" >&2
    exit 2
  fi
}

while [[ $# -gt 0 ]]; do
  arg="$1"
  case "$arg" in
    --) shift; while [[ $# -gt 0 ]]; do pass+=("$1"); shift; done; break ;;
    --*|-*)
      rest="${arg#--}"
      rest="${rest#-}"
      name="${rest%%=*}"
      has_value=0
      value=""
      case "$rest" in
        *=*) has_value=1; value="${rest#*=}" ;;
      esac
      case "$name" in
        addr)
          if [[ "$has_value" == "1" ]]; then addr="$value"; shift
          else need_value "$arg" "$#"; addr="$2"; shift 2; fi
          ;;
        tenant)
          if [[ "$has_value" == "1" ]]; then tenant="$value"; shift
          else need_value "$arg" "$#"; tenant="$2"; shift 2; fi
          ;;
        auth)
          if [[ "$has_value" == "1" ]]; then auth="$value"; shift
          else need_value "$arg" "$#"; auth="$2"; shift 2; fi
          ;;
        dsn)
          if [[ "$has_value" == "1" ]]; then dsn="$value"; shift
          else need_value "$arg" "$#"; dsn="$2"; shift 2; fi
          ;;
        config-file)
          if [[ "$has_value" == "1" ]]; then config_file="$value"; shift
          else need_value "$arg" "$#"; config_file="$2"; shift 2; fi
          ;;
        mcp)
          if [[ "$has_value" == "1" ]]; then mcp_config="$value"; shift
          else need_value "$arg" "$#"; mcp_config="$2"; shift 2; fi
          ;;
        mcp-project)
          if [[ "$has_value" == "1" ]]; then mcp_project="$value"; shift
          else need_value "$arg" "$#"; mcp_project="$2"; shift 2; fi
          ;;
        insecure|no-auto-db)
          if [[ "$has_value" == "1" ]]; then
            parsed="$(parse_bool "$value" "--$name")"
            [[ "$name" == "insecure" ]] && insecure_raw="$parsed"
          else
            [[ "$name" == "insecure" ]] && insecure_raw=1
          fi
          shift
          ;;
        disable-rls)
          if [[ "$has_value" == "1" ]]; then
            parsed="$(parse_bool "$value" "--$name")"
            disable_rls="$parsed"
          else
            disable_rls=1
          fi
          shift
          ;;
        store|store-backend|sqlite|sqlite-control|sqlite-tenants|auto-db)
          echo "keel-serve-compat: --$name is not a legacy serve flag; use [[storage.mounts]] in <project>/keel.toml" >&2
          exit 2
          ;;
        project|config)
          echo "keel-serve-compat: --$name is already layered config; run '$BIN serve $arg' directly" >&2
          exit 2
          ;;
        *)
          # Operational flags that the layered serve still accepts
          # (--web-dir/--plugins-root/--models-config/--runs/...). Pass the
          # original spelling through so both --flag and --flag=value work.
          pass+=("$arg")
          shift
          ;;
      esac
      ;;
    *)
      pass+=("$arg")
      shift
      ;;
  esac
done

case "$auth" in
  required|local-only|off) ;;
  *) echo "keel-serve-compat: --auth must be required|local-only|off (got $auth)" >&2; exit 2 ;;
esac
if [[ -z "$dsn" ]]; then
  echo "keel-serve-compat: no DSN; pass --dsn or set KEEL_DSN (the wrapper writes a SQLite core mount; a postgres:// DSN is only a non-core external mount)" >&2
  exit 2
fi
insecure=0
if [[ -n "$insecure_raw" ]]; then
  insecure="$(parse_bool "$insecure_raw" "KEEL_INSECURE/--insecure")"
fi
if [[ "$auth" == "off" && "$insecure" != "1" ]]; then
  echo "keel-serve-compat: auth=off requires --insecure (or KEEL_INSECURE=1)" >&2
  exit 2
fi
if [[ "$auth" == "required" && -z "$tenant" ]]; then
  echo "keel-serve-compat: auth=required needs --tenant or KEEL_SERVE_TENANT" >&2
  exit 2
fi

# Values written into the TOML document must be plain: a quote, backslash or
# control character would produce a config the server cannot parse.
reject_unsafe() { # NAME VALUE
  case "$2" in
    *'"'*|*'\'*|*$'\n'*|*$'\r'*|*$'\t'*)
      echo "keel-serve-compat: $1 contains a quote, backslash or control character; cannot write TOML" >&2
      exit 2
      ;;
  esac
}
[[ -n "$addr" ]] && reject_unsafe addr "$addr"
[[ -n "$tenant" ]] && reject_unsafe tenant "$tenant"
[[ -n "$config_file" ]] && reject_unsafe --config-file "$config_file"
[[ -n "$mcp_config" ]] && reject_unsafe --mcp "$mcp_config"
[[ -n "$mcp_project" ]] && reject_unsafe --mcp-project "$mcp_project"

tmp="$(mktemp -d "${TMPDIR:-/tmp}/keel-serve-compat.XXXXXX")"
child=""
cleanup() {
  local code=$?
  trap - EXIT INT TERM HUP
  if [[ -n "$child" ]] && kill -0 "$child" 2>/dev/null; then
    kill -TERM "$child" 2>/dev/null || true
    wait "$child" 2>/dev/null || true
  fi
  rm -rf "$tmp"
  exit "$code"
}
trap cleanup EXIT
trap 'exit 143' INT TERM HUP
project="$tmp/project"
mkdir -p "$project"

# The core mount is ALWAYS SQLite (the kernel binds only
# github.com/liustack/sqlite; a postgres core is refused at config load).
# A legacy postgres:// DSN passed to the wrapper becomes a NON-CORE external
# mount (board/superagent) whose dsn_env names the variable the environment
# carries; a sqlite:<path> DSN is the SQLite core itself.
core_path=""
pg_mount=0
case "$dsn" in
  sqlite:*)
    core_path="${dsn#sqlite:}"
    case "$core_path" in
      ///*) core_path="${core_path:2}" ;;
      //*) core_path="${core_path#//}" ;;
    esac
    ;;
  postgres://*|postgresql://*)
    core_path="$project/runtime.db"
    pg_mount=1
    ;;
  *)
    echo "keel-serve-compat: --dsn/KEEL_DSN must be a sqlite:<path> DSN or a postgres:// external-mount DSN (got a non-sqlite/non-postgres value)" >&2
    exit 2
    ;;
esac
reject_unsafe core "$core_path"
dsn_env="KEEL_SERVE_COMPAT_DSN"
export "$dsn_env=$dsn"

{
  printf 'version = 1\n'
  printf '\n[server]\n'
  [[ -n "$addr" ]] && printf 'addr = "%s"\n' "$addr"
  printf 'auth = "%s"\n' "$auth"
  [[ -n "$tenant" ]] && printf 'tenant = "%s"\n' "$tenant"
  if [[ "$insecure" == "1" ]]; then
    printf 'insecure = true\n'
  fi
  printf '\n[storage]\n'
  printf 'core_mount = "local"\n'
  printf '\n[[storage.mounts]]\n'
  printf 'name = "local"\n'
  printf 'engine = "sqlite"\n'
  printf 'path = "%s"\n' "$core_path"
  if [[ "$pg_mount" == "1" ]]; then
    printf '\n[[storage.mounts]]\n'
    printf 'name = "external-pg"\n'
    printf 'engine = "postgres"\n'
    printf 'dsn_env = "%s"\n' "$dsn_env"
    if [[ "$disable_rls" == "1" ]]; then
      printf 'disable_rls = true\n'
    fi
  fi
  if [[ -n "$config_file" ]]; then
    printf '\n[assembly]\n'
    printf 'file = "%s"\n' "$(abspath "$config_file")"
  fi
  if [[ -n "$mcp_config" || -n "$mcp_project" ]]; then
    printf '\n[mcp]\n'
    [[ -n "$mcp_config" ]] && printf 'config = "%s"\n' "$(abspath "$mcp_config")"
    [[ -n "$mcp_project" ]] && printf 'project = "%s"\n' "$(abspath "$mcp_project")"
  fi
} >"$project/keel.toml"
printf 'version = 1\n' >"$tmp/global.toml"

# Legacy module topology environment is rejected by the new CLI; drop it here
# because the old serve accepted it from the environment.
while IFS='=' read -r name _; do
  case "$name" in
    KEEL_BOARD_*|KEEL_SUPERAGENT_*|KEEL_PLACEMENT_*) unset "$name" ;;
  esac
done < <(env)

if [[ ${#pass[@]} -gt 0 ]]; then
  "$BIN" serve --project "$project" --config "$tmp/global.toml" "${pass[@]}" &
else
  "$BIN" serve --project "$project" --config "$tmp/global.toml" &
fi
child=$!
set +e
wait "$child"
status=$?
set -e
exit "$status"
