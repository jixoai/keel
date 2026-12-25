# Windows 11 real-machine acceptance — keel 0.6.0 → 0.6.1 → 0.6.2

> Machine: Windows 11 家庭版中文版 10.0.26300, AMD64 (Ryzen 7 8845HS)
> Date: 2026-11-29 (Asia/Shanghai)
> Scope: Keel only; v0.6.0 failed, v0.6.1 fixed the normal path but failed on a Chinese
> `KEEL_HOME`, v0.6.2 fixes the runtime path.

## v0.6.0 (published asset) — FAIL

| Check | Result | Evidence |
|---|---|---|
| zip size/SHA-256 | 59,275,550 B / `44d377…6274`; `SHA256SUMS.txt` OK | `commands/01-assets.txt` |
| `keel version` | `keel 0.6.0`, windows/amd64 | `commands/03-version-signature.txt` |
| no-arg first start | FAIL: PG ready, 13750 never listens, 180s timeout | `commands/04a-start-hang-diagnosis.txt` |
| `keel db start` | FAIL: exit 124 after 20s, PG already listening | `commands/04c-db-start-repro.txt` |
| `/v1/ready` after the PG fix | FAIL: 503 `missing tables: runtime_instances, handoffs` | `../../2026-11-29-fix-serve-ready-schema/evidence/repro-ready-503.txt` |

v0.6.0 is **not** Windows-verified; its tag/assets were not modified.

## v0.6.1 preview build (non-embedded test binary) — PASS

| Check | Result | Evidence |
|---|---|---|
| `keel db start`, fresh `KEEL_HOME` | PASS, 3s | `../../2026-11-29-fix-windows-pg-start/evidence/before-after.txt` |
| no-arg start | PASS, health 1.6s / ready 0.1s | `../../2026-11-29-fix-serve-ready-schema/evidence/fixed-ready.txt` |
| capabilities/web/static | PASS | `../../2026-11-29-fix-serve-ready-schema/evidence/fixed-ready.txt` |
| session + message | PASS (201/201; no-bot run fails with a readable error) | `commands/07-session-message.txt` |
| full stop (keel + PG) / restart | PASS, session and user.message survive | `commands/09-restart-persistence.txt` |
| board task + restart | PASS (deployment + tenant switches) | `commands/13-board-create.txt`, `commands/15-board-persistence.txt` |
| spaces/Chinese path | PASS only with an external ASCII runtime (`KEEL_PG_DIR`/`KEEL_SERVE_WEB_DIR`); this did not exercise embedded extraction | `commands/16-chinese-path-start.txt` |
| UI screenshots | PASS | `screenshots/01-browser-home.png`, `02-session-detail.png` |
| Linux/Windows regression tests | PASS | `commands/19-linux-tests.txt`, `../../2026-11-29-fix-windows-pg-start/evidence/regression-test-windows.txt` |

## v0.6.1 published asset — normal path PASS, Chinese path FAIL

| Check | Result | Evidence |
|---|---|---|
| zip size/SHA-256 | 59,279,413 B / `fc8607…f20ca`; GitHub digest and `SHA256SUMS.txt` match | `release-v0.6.1/21-assets.txt` |
| `keel version` | `keel 0.6.1`, windows/amd64 | `release-v0.6.1/22-version-signature.txt` |
| no-arg first start (ASCII home) | PASS, health 5.1s / ready 0.1s | `release-v0.6.1/20-release-start.txt` |
| capabilities/web/static | PASS, 200 | `release-v0.6.1/20-release-start.txt` |
| session + message | PASS 201/201 | `release-v0.6.1/23-session-message.txt` |
| full stop/restart | PASS, session and message survive | `release-v0.6.1/24-restart-persistence.txt` |
| board task + restart | PASS | `release-v0.6.1/25-board-create.txt`, `26-board-persistence.txt` |
| Chinese `KEEL_HOME` + embedded runtime | **FAIL**: `initdb` exit 1, `invalid byte sequence for encoding "UTF8": 0xd6 0xd0` | `release-v0.6.1/27-chinese-path.txt`, `27b-ascii-exe-cn-home.txt` |
| UI screenshots | NOT CAPTURED for v0.6.1 (preview screenshots only) | `screenshots/01-browser-home.png`, `02-session-detail.png` |

Isolation: Chinese exe + ASCII home PASS; Chinese home + ASCII external runtime PASS.
The failing factor is the runtime path, not the data path.

## v0.6.2 published asset — PASS (ASCII and Chinese KEEL_HOME)

| Check | Result | Evidence |
|---|---|---|
| zip size/SHA-256 | 59,279,594 B / `67ef92…6ceb`; GitHub digest and `SHA256SUMS.txt` agree; `sha256sum -c` OK | `release-v0.6.2/21-assets.txt` |
| `keel version` | `keel 0.6.2`; commit `009b38f8` (Go marks the release-staging worktree dirty) | `release-v0.6.2/22-version-signature.txt` |
| Chinese exe path + Chinese `KEEL_HOME`, fresh cache | PASS: runtime extracted to `C:/Users/gaube/AppData/Local/Keel/runtime/0.6.2`, initdb under the Chinese home, health 5.1s / ready 0.1s | `release-v0.6.2/20-cn-start.txt` |
| runtime/data layout | cache holds `pg/`, `web/`, `.ready` (`0.6.2 25539188`); `$KEEL_HOME/runtime` absent; `dev-pg`/tenant stay under `KEEL_HOME` | `release-v0.6.2/23-cn-runtime-layout.txt` |
| capabilities/web/static | PASS, 200 | `release-v0.6.2/20-cn-start.txt` |
| session + message | PASS, 201/201; UI renders the message | `release-v0.6.2/23-session-message.txt`, `screenshots/` |
| full stop/restart (session) | PASS, session present, one user message survives | `release-v0.6.2/24-stop.txt`, `24-restart-start.txt`, `24-restart-persistence.txt` |
| board task + restart | PASS, task text and id survive | `release-v0.6.2/25-board-create.txt`, `26-board-persistence.txt` |
| normal ASCII `KEEL_HOME` | PASS, health 5.1s / ready 0.1s; runtime stays under `$KEEL_HOME/runtime/0.6.2` | `release-v0.6.2/20b-normal-start.txt` |
| default no-env home (installed target) | PASS, health 5.1s; no `KEEL_DSN`/`KEEL_HOME`/`KEEL_PG_DIR`; runtime under default `.keel` | `release-v0.6.2/20d-default-home-start.txt` |
| `keel db stop/start` | PASS, start returned in 0.5s, PG listened on 13741 | `release-v0.6.2/20c-db-start.txt` |
| `keel update --check` | PASS: `keel 0.6.2 is up to date (latest 0.6.2)` | `release-v0.6.2/27-update-check.txt` |
| `keel install --no-open --force` | PASS: installed target 0.6.2, scheme + Start Menu shortcut present | `release-v0.6.2/28-install.txt` |
| installed target + Chinese `KEEL_HOME` | PASS, health 1.6s / ready 0.1s, data under the Chinese home | `release-v0.6.2/29-installed-cn-start.txt` |
| system integration | unsigned; no Mark-of-the-Web on the gh-downloaded copy; no keel firewall rule; listeners loopback only; `CloseMainWindow` returned true but the process stayed alive and was force-stopped | `release-v0.6.2/29-system-integration.txt` |
| UI screenshots | PASS: home and session detail (run ends `failed` because the local smoke has no configured bot/provider; the shell renders the failure state instead of crashing) | `release-v0.6.2/screenshots/01-browser-home.png`, `02-session-detail.png` |

### Known limits

- The ASCII fallback needs `%LOCALAPPDATA%` itself to be ASCII. A Windows profile path
  containing Chinese still needs an ASCII `KEEL_HOME` (documented in `docs/RUNBOOK.md`).
- The binary is unsigned; SmartScreen was not exercised because the asset was fetched with
  `gh` and carries no Mark-of-the-Web. Defender real-time protection was off on this machine,
  so there is no Defender-scan result to report.
- `CloseMainWindow` is not the same as clicking the console's close button; it did not stop
  the process, so the check force-stopped it. There is no tray in this version.
- Session runs fail in this local smoke because no bot/provider is configured; session/message
  creation and persistence are what this acceptance verifies.

## Evidence

- Full narrative: `handoff-to-macos.md`
- Release facts: `release-v0.6.1.md`, `release-v0.6.2.md`
- Defects: `defects.md`
- Raw commands: `commands/` (preview), `release-v0.6.1/`, `release-v0.6.2/` (published assets)
- Screenshots: `screenshots/`, `release-v0.6.2/screenshots/`
