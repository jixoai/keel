#!/usr/bin/env bash
# Throwaway PostgreSQL cluster for the isolated E2E stacks.
#
# `keel db` was removed with the embedded runtime; these scripts only need a
# disposable external PostgreSQL to exercise mounts. This helper uses the
# system PostgreSQL tools directly (the scripts already require them).
#
# Usage:
#   source "$ROOT/scripts/lib/temp-pg.sh"
#   dsn="$(temp_pg_start "$WORK/pg" 13741 keel_e2e)" || fail "postgres"
#   temp_pg_stop "$WORK/pg"
#
# Requires: initdb, pg_ctl, createdb on PATH.

temp_pg_start() {
  local dir="$1" port="$2" database="$3"
  mkdir -p "$dir"
  if ! initdb -D "$dir" -U keel --auth=trust --no-locale --encoding=UTF8 \
    >"$dir/initdb.log" 2>&1; then
    return 1
  fi
  if ! pg_ctl -D "$dir" -l "$dir/postgres.log" -w \
    -o "-p $port -h 127.0.0.1 -k $dir" start >/dev/null 2>&1; then
    return 1
  fi
  if ! createdb -h 127.0.0.1 -p "$port" -U keel "$database" >/dev/null 2>&1; then
    pg_ctl -D "$dir" -m fast stop >/dev/null 2>&1 || true
    return 1
  fi
  printf 'postgres://keel@127.0.0.1:%s/%s?sslmode=disable\n' "$port" "$database"
}

temp_pg_stop() {
  local dir="$1"
  [ -d "$dir" ] || return 0
  pg_ctl -D "$dir" -m fast stop >/dev/null 2>&1 || true
}
