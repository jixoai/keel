#!/usr/bin/env bash
# Shared writer for the layered serve config used by local scripts and E2E
# lanes.
#
# `keel serve` no longer accepts --addr/--dsn/--tenant/--auth/--config-file or
# their KEEL_* topology environment. Deployment topology comes from the layered
# document global < <project>/keel.toml < <project>/keel.local.toml. This helper
# writes a throw-away project layer plus an empty global layer so a shell lane
# keeps its own port/tenant/DSN intent:
#
#   source "$ROOT/scripts/lib/keel-project-config.sh"
#   project="$(keel_write_serve_project "$RUN_DIR/serve-project" \
#     --addr "127.0.0.1:$PORT" --auth local-only --tenant "$TENANT" \
#     --dsn-env KEEL_DSN)"
#   "$BIN" serve --project "$project" --config "$project/global.toml" ...
#
# The generated keel.toml never contains a DSN or a secret: a postgres mount's
# dsn_env names the environment variable the process must already carry. The
# core mount is ALWAYS SQLite (the kernel binds only github.com/liustack/sqlite;
# a postgres core is refused at config load). Pass --sqlite-path PATH (with
# optional --sqlite-tenants DIR) for the core location. A postgres mount is
# non-core only: --external-pg-env NAME (or the legacy alias --dsn-env NAME)
# declares an external mount for board/superagent, with the core still SQLite
# (default <dir>/runtime.db when only the legacy alias is given). --assembly
# FILE keeps the tenant assembly document role (the old --config-file /
# KEEL_CONFIG_FILE) and --mcp FILE the old --mcp flag.
#
# This is a migration surface for the layered-config change; new callers
# should write their own keel.toml instead of growing this helper.

# keel_toml_quote VALUE: print VALUE as a TOML basic string. Values written by
# this helper are addresses, UUIDs, enum names and paths; control characters
# and quotes are rejected rather than escaped so a typo cannot produce an
# unreadable config.
keel_toml_quote() {
  local value="$1"
  case "$value" in
    *'"'*|*'\'*|*$'\n'*|*$'\r'*|*$'\t'*)
      echo "keel-project-config: value cannot be written as a TOML string: $value" >&2
      return 2
      ;;
  esac
  printf '"%s"' "$value"
}

keel_abs_path() {
  case "$1" in
    /*) printf '%s' "$1" ;;
    *) printf '%s/%s' "$PWD" "$1" ;;
  esac
}

# keel_write_serve_project DIR --addr ADDR --auth MODE
#   --sqlite-path PATH [--sqlite-tenants DIR]
#   [--external-pg-env NAME [--external-pg-name NAME] [--external-pg-schema SCHEMA]]
#   [--dsn-env NAME]
#   [--tenant UUID] [--assembly FILE] [--mcp FILE] [--insecure] [--disable-rls]
#
# The core mount is always a SQLite mount named "local" selected as
# storage.core_mount. --dsn-env is the legacy alias for --external-pg-env
# (postgres is non-core only) and defaults the SQLite core path to
# <dir>/runtime.db when no --sqlite-path is given.
#
# Prints DIR on success. Fails before writing anything when a required value is
# missing or the auth mode is outside the closed set.
keel_write_serve_project() {
  local dir=""
  if [[ $# -gt 0 && "$1" != --* ]]; then
    dir="$1"
    shift
  fi
  if [[ -z "$dir" ]]; then
    echo "usage: keel_write_serve_project <dir> --addr ADDR --auth required|local-only|off --sqlite-path PATH [--sqlite-tenants DIR] [--external-pg-env NAME [--external-pg-name NAME] [--external-pg-schema SCHEMA]] [--tenant UUID] [--assembly FILE] [--mcp FILE] [--insecure] [--disable-rls]" >&2
    return 2
  fi

  local addr="" auth="" tenant="" dsn_env="" sqlite_path="" sqlite_tenants="" assembly="" mcp=""
  local pg_env="" pg_name="external-pg" pg_schema=""
  local insecure=0 disable_rls=0
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --addr|--auth|--tenant|--dsn-env|--sqlite-path|--sqlite-tenants|--external-pg-env|--external-pg-name|--external-pg-schema|--assembly|--mcp)
        if [[ $# -lt 2 ]]; then
          echo "keel_write_serve_project: $1 needs a value" >&2
          return 2
        fi
        case "$1" in
          --addr) addr="$2" ;;
          --auth) auth="$2" ;;
          --tenant) tenant="$2" ;;
          --dsn-env) dsn_env="$2" ;;
          --sqlite-path) sqlite_path="$2" ;;
          --sqlite-tenants) sqlite_tenants="$2" ;;
          --external-pg-env) pg_env="$2" ;;
          --external-pg-name) pg_name="$2" ;;
          --external-pg-schema) pg_schema="$2" ;;
          --assembly) assembly="$2" ;;
          --mcp) mcp="$2" ;;
        esac
        shift 2
        ;;
      --addr=*) addr="${1#*=}"; shift ;;
      --auth=*) auth="${1#*=}"; shift ;;
      --tenant=*) tenant="${1#*=}"; shift ;;
      --dsn-env=*) dsn_env="${1#*=}"; shift ;;
      --sqlite-path=*) sqlite_path="${1#*=}"; shift ;;
      --sqlite-tenants=*) sqlite_tenants="${1#*=}"; shift ;;
      --external-pg-env=*) pg_env="${1#*=}"; shift ;;
      --external-pg-name=*) pg_name="${1#*=}"; shift ;;
      --external-pg-schema=*) pg_schema="${1#*=}"; shift ;;
      --assembly=*) assembly="${1#*=}"; shift ;;
      --mcp=*) mcp="${1#*=}"; shift ;;
      --insecure) insecure=1; shift ;;
      --disable-rls) disable_rls=1; shift ;;
      *)
        echo "keel_write_serve_project: unknown argument: $1" >&2
        return 2
        ;;
    esac
  done

  [[ -n "$addr" ]] || { echo "keel_write_serve_project: --addr is required" >&2; return 2; }
  case "$auth" in
    required|local-only|off) ;;
    "") echo "keel_write_serve_project: --auth is required" >&2; return 2 ;;
    *) echo "keel_write_serve_project: --auth must be required|local-only|off (got $auth)" >&2; return 2 ;;
  esac
  # --dsn-env is the legacy alias for --external-pg-env: PostgreSQL is a
  # non-core mount only, and the core mount is always SQLite.
  if [[ -n "$dsn_env" && -z "$pg_env" ]]; then
    pg_env="$dsn_env"
  fi
  if [[ -z "$sqlite_path" ]]; then
    if [[ -n "$pg_env" ]]; then
      sqlite_path="$dir/runtime.db"
    else
      echo "keel_write_serve_project: --sqlite-path is required (the core mount is SQLite-only; --external-pg-env declares a non-core PostgreSQL mount)" >&2
      return 2
    fi
  fi
  if [[ -n "$sqlite_tenants" && -z "$sqlite_path" ]]; then
    echo "keel_write_serve_project: --sqlite-tenants requires --sqlite-path" >&2
    return 2
  fi
  if [[ -n "$pg_env" ]]; then
    case "$pg_env" in
      [A-Za-z_]*)
        case "$pg_env" in
          *[!A-Za-z0-9_]*) echo "keel_write_serve_project: --external-pg-env is not an environment variable name: $pg_env" >&2; return 2 ;;
        esac
        ;;
      *) echo "keel_write_serve_project: --external-pg-env is not an environment variable name: $pg_env" >&2; return 2 ;;
    esac
  fi
  if [[ "$auth" == "off" && "$insecure" != "1" ]]; then
    echo "keel_write_serve_project: auth=off requires --insecure" >&2
    return 2
  fi
  [[ -n "$assembly" ]] && assembly="$(keel_abs_path "$assembly")"
  [[ -n "$mcp" ]] && mcp="$(keel_abs_path "$mcp")"
  [[ -n "$sqlite_path" ]] && sqlite_path="$(keel_abs_path "$sqlite_path")"
  [[ -n "$sqlite_tenants" ]] && sqlite_tenants="$(keel_abs_path "$sqlite_tenants")"

  local addr_q auth_q tenant_q dsn_q pg_name_q pg_schema_q sqlite_path_q sqlite_tenants_q assembly_q mcp_q
  addr_q="$(keel_toml_quote "$addr")" || return 2
  auth_q="$(keel_toml_quote "$auth")" || return 2
  dsn_q=""
  if [[ -n "$pg_env" ]]; then
    dsn_q="$(keel_toml_quote "$pg_env")" || return 2
  fi
  pg_name_q="$(keel_toml_quote "$pg_name")" || return 2
  pg_schema_q=""
  if [[ -n "$pg_schema" ]]; then
    pg_schema_q="$(keel_toml_quote "$pg_schema")" || return 2
  fi
  sqlite_path_q=""
  if [[ -n "$sqlite_path" ]]; then
    sqlite_path_q="$(keel_toml_quote "$sqlite_path")" || return 2
  fi
  sqlite_tenants_q=""
  if [[ -n "$sqlite_tenants" ]]; then
    sqlite_tenants_q="$(keel_toml_quote "$sqlite_tenants")" || return 2
  fi
  tenant_q=""
  if [[ -n "$tenant" ]]; then
    tenant_q="$(keel_toml_quote "$tenant")" || return 2
  fi
  assembly_q=""
  if [[ -n "$assembly" ]]; then
    assembly_q="$(keel_toml_quote "$assembly")" || return 2
  fi
  mcp_q=""
  if [[ -n "$mcp" ]]; then
    mcp_q="$(keel_toml_quote "$mcp")" || return 2
  fi

  mkdir -p "$dir" || return 1
  {
    printf 'version = 1\n'
    printf '\n[server]\n'
    printf 'addr = %s\n' "$addr_q"
    printf 'auth = %s\n' "$auth_q"
    if [[ -n "$tenant_q" ]]; then
      printf 'tenant = %s\n' "$tenant_q"
    fi
    if [[ "$insecure" == "1" ]]; then
      printf 'insecure = true\n'
    fi
    printf '\n[storage]\n'
    printf 'core_mount = "local"\n'
    printf '\n[[storage.mounts]]\n'
    printf 'name = "local"\n'
    printf 'engine = "sqlite"\n'
    printf 'path = %s\n' "$sqlite_path_q"
    if [[ -n "$sqlite_tenants_q" ]]; then
      printf 'tenants = %s\n' "$sqlite_tenants_q"
    fi
    if [[ -n "$dsn_q" ]]; then
      printf '\n[[storage.mounts]]\n'
      printf 'name = %s\n' "$pg_name_q"
      printf 'engine = "postgres"\n'
      printf 'dsn_env = %s\n' "$dsn_q"
      if [[ -n "$pg_schema_q" ]]; then
        printf 'schema = %s\n' "$pg_schema_q"
      fi
      if [[ "$disable_rls" == "1" ]]; then
        printf 'disable_rls = true\n'
      fi
    fi
    if [[ -n "$assembly_q" ]]; then
      printf '\n[assembly]\n'
      printf 'file = %s\n' "$assembly_q"
    fi
    if [[ -n "$mcp_q" ]]; then
      printf '\n[mcp]\n'
      printf 'config = %s\n' "$mcp_q"
    fi
  } >"$dir/keel.toml" || return 1
  # An explicit empty global layer keeps a lane independent of the developer's
  # ~/.keel/config.toml (which would otherwise supply defaults or modules).
  printf 'version = 1\n' >"$dir/global.toml" || return 1
  printf '%s' "$dir"
}
