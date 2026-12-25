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
# dsn_env names the environment variable the process must already carry. Pass
# --sqlite-path PATH (with optional --sqlite-tenants DIR) instead of
# --dsn-env for a local SQLite mount. --assembly FILE keeps the tenant assembly
# document role (the old --config-file / KEEL_CONFIG_FILE) and --mcp FILE the
# old --mcp flag.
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
#   (--dsn-env NAME | --sqlite-path PATH [--sqlite-tenants DIR])
#   [--tenant UUID] [--assembly FILE] [--mcp FILE] [--insecure] [--disable-rls]
#
# The mount is always named "local" and selected as storage.core_mount.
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
    echo "usage: keel_write_serve_project <dir> --addr ADDR --auth required|local-only|off (--dsn-env NAME | --sqlite-path PATH [--sqlite-tenants DIR]) [--tenant UUID] [--assembly FILE] [--mcp FILE] [--insecure] [--disable-rls]" >&2
    return 2
  fi

  local addr="" auth="" tenant="" dsn_env="" sqlite_path="" sqlite_tenants="" assembly="" mcp=""
  local insecure=0 disable_rls=0
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --addr|--auth|--tenant|--dsn-env|--sqlite-path|--sqlite-tenants|--assembly|--mcp)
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
  if [[ -n "$dsn_env" && -n "$sqlite_path" ]]; then
    echo "keel_write_serve_project: --dsn-env and --sqlite-path are mutually exclusive" >&2
    return 2
  fi
  if [[ -z "$dsn_env" && -z "$sqlite_path" ]]; then
    echo "keel_write_serve_project: one of --dsn-env or --sqlite-path is required" >&2
    return 2
  fi
  if [[ -n "$sqlite_tenants" && -z "$sqlite_path" ]]; then
    echo "keel_write_serve_project: --sqlite-tenants requires --sqlite-path" >&2
    return 2
  fi
  if [[ -n "$dsn_env" ]]; then
    case "$dsn_env" in
      [A-Za-z_]*)
        case "$dsn_env" in
          *[!A-Za-z0-9_]*) echo "keel_write_serve_project: --dsn-env is not an environment variable name: $dsn_env" >&2; return 2 ;;
        esac
        ;;
      *) echo "keel_write_serve_project: --dsn-env is not an environment variable name: $dsn_env" >&2; return 2 ;;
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

  local addr_q auth_q tenant_q dsn_q sqlite_path_q sqlite_tenants_q assembly_q mcp_q
  addr_q="$(keel_toml_quote "$addr")" || return 2
  auth_q="$(keel_toml_quote "$auth")" || return 2
  dsn_q=""
  if [[ -n "$dsn_env" ]]; then
    dsn_q="$(keel_toml_quote "$dsn_env")" || return 2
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
    if [[ -n "$sqlite_path_q" ]]; then
      printf 'engine = "sqlite"\n'
      printf 'path = %s\n' "$sqlite_path_q"
      if [[ -n "$sqlite_tenants_q" ]]; then
        printf 'tenants = %s\n' "$sqlite_tenants_q"
      fi
    else
      printf 'engine = "postgres"\n'
      printf 'dsn_env = %s\n' "$dsn_q"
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
