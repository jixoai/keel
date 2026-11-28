# 0.6.2 embedded preview — Chinese KEEL_HOME

> Pre-release check. This is a local embedded test binary built from the 0.6.2
> working tree with the v0.6.1 runtime/web assets. It proves the extraction path,
> not the released asset; task 3.5/3.6 repeats this on the real v0.6.2 zip.

- date: 2026-11-29 03:17–03:20 (Asia/Shanghai)
- binary: `E:\dev\github\keel-win-acceptance\artifacts\keel-0.6.2-embedded.exe`
- `KEEL_HOME`: `E:\dev\github\keel-win-acceptance\中文 数据 目录\v0.6.2-embedded`
- `KEEL_PG_DIR` / `KEEL_SERVE_WEB_DIR`: unset (embedded runtime only)
- fresh home, no `dev-pg`

## First start

`fixed-preview.txt` (PowerShell, no-argument start):

```
keel: runtime extracted to C:\Users\gaube\AppData\Local\Keel\runtime\0.6.2
initializing a PostgreSQL cluster in E:\...\中文 数据 目录\v0.6.2-embedded\dev-pg
keel serve: no KEEL_DSN, using the local development database at E:\...\中文 数据 目录\v0.6.2-embedded\dev-pg
PASS: health 200 after 6.2s
PASS: ready 200 after 0.1s
```

- runtime cache is ASCII: `C:\Users\gaube\AppData\Local\Keel\runtime\0.6.2`
- database, `tenant`, `.pass`, `.meta`, `.log` stay under the Chinese `KEEL_HOME`
- `$KEEL_HOME\runtime` does **not** exist (`runtime-cache-layout.txt`)
- cache content: `pg/`, `web/`, `icon.png`, `README.md`, `.ready`
  (`0.6.2 31892468`)

## Session + full stop/restart

1. `POST /v1/sessions` → 201, `POST /v1/sessions/{id}/input` → 201
   (`restart/session-create.json`, `restart/session-input.json`).
2. `Stop-Process` the serve pid, then `keel-0.6.2-embedded.exe db stop` with the
   same Chinese `KEEL_HOME` → `stopped (data kept ...)`
   (`db-stop-and-listener.txt`).
3. Start again with the same command; `fixed-preview-restart.txt`:
   health 0.1s, ready 0.1s, **no** `runtime extracted` line (cache reused).
4. `session-test.mjs ... verify`:
   `session_present_after_restart=true`, 17 events, `user_message_count=1`
   (`restart/session-verify-console.txt`, `sessions-after-restart.json`,
   `events-after-restart.json`).

## Limits

- This preview used a locally assembled asset; only the v0.6.2 release asset
  acceptance in `keel-windows-verification` is release evidence.
- The fallback requires `%LOCALAPPDATA%` itself to be ASCII. That holds on this
  machine; a Windows profile path containing Chinese still needs an ASCII user
  cache or an ASCII `KEEL_HOME`. Recorded as a known limitation, not as verified.
