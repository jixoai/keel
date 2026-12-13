# native-shell Specification

## Purpose
Defines the macOS `~/Applications/Keel.app` bundle, its plist/binary/resource
layout, launch contract and lifecycle. The outer app is the Go kernel launcher;
the visible window is the NSH native client.

## Requirements

### Requirement: The installed app is a standard macOS bundle

`keel install` MUST create `~/Applications/Keel.app` with
`Contents/Info.plist`, `Contents/MacOS/keel` (the Go kernel binary),
`Contents/Resources/client` (the native client payload) and the icon. The
bundle MUST be staged and atomically replaced; a failed install MUST leave the
previous bundle usable.

#### Scenario: fresh install
- **WHEN** `keel install` runs on macOS
- **THEN** `~/Applications/Keel.app` contains the plist, kernel and client
- **AND** the old bundle is not deleted before the new one is ready

#### Scenario: forced reinstall from the running app
- **WHEN** the reader runs `keel install --force` from the installed app
- **THEN** the replacement is staged before the running bundle is moved
- **AND** the installed app remains launchable

### Requirement: Launch starts the kernel and the native window

Opening the app MUST start/attach the local kernel, wait for readiness, then
launch the native client with a resolved API origin. It MUST NOT open a browser
when the native client is present.

#### Scenario: double-click
- **WHEN** the reader opens `~/Applications/Keel.app`
- **THEN** the kernel reaches `/v1/ready`
- **AND** the NSH native window opens against the local origin

### Requirement: The launch origin is explicit

The native client MUST receive the kernel API origin through a documented
contract (`--api-base`, `KEEL_AGENT_URL`, or an equivalent launch parameter),
with `http://127.0.0.1:13750` as the documented local fallback. It MUST NOT
depend on browser `window`/`location` or `web/host.js`.

#### Scenario: custom port
- **WHEN** the kernel listens on a non-default local port
- **THEN** the client receives that origin and its requests reach it

### Requirement: Uninstall is user-data safe

`keel uninstall` MUST remove the app bundle and keep user data; `--purge`
MUST remove both. Uninstall MUST NOT remove a client extracted outside the app
without the data flag.

#### Scenario: uninstall
- **WHEN** the reader runs `keel uninstall`
- **THEN** `~/Applications/Keel.app` is gone
- **AND** `$KEEL_HOME` data remains until `--purge`

### Requirement: Human API auth is a bearer header

A human login MUST return a signed `keel_sess_...` bearer in the response body.
Every authenticated `/v1` request MUST present it as
`Authorization: Bearer <token>`. The server MUST re-check the session row named
by the token on every request, and MUST NOT require a CSRF token for any API
write. Login, bootstrap and the anonymous session probe MUST be callable
without a prior token exchange.

#### Scenario: new session from a native window
- **WHEN** a signed-in native window sends `POST /v1/sessions`
- **THEN** the request carries `Authorization: Bearer keel_sess_...`
- **AND** the server answers 201, not `401` or `403 csrf_failed`

#### Scenario: expired or cleared bearer
- **WHEN** the session expires, is revoked, or the client logs out
- **THEN** later requests answer 401 and the client clears its stored bearer.

### Requirement: Plugin WebView assets use a scoped cookie

The signed `keel_plugin_session` cookie MAY be set only for `/plugins/<id>/`
asset requests, because a WebView module graph cannot attach an Authorization
header. It MUST be HttpOnly, MUST use `Path=/plugins/`, and MUST NOT
authenticate any `/v1` request. The retired `keel_session` cookie MUST be
expired on login/logout and MUST never be accepted. API requests with only a
plugin cookie MUST answer 401.

#### Scenario: plugin asset after login
- **WHEN** a WebView requests `/plugins/vendor.panel/ui/panel.js`
- **THEN** the scoped `keel_plugin_session` cookie authenticates the asset request
- **AND** the same cookie on `/v1/sessions` is rejected.

### Requirement: Browser subresources use audience-bound tickets

Loads that cannot attach `Authorization` MUST authenticate with a short-lived
`keel_wvt_...` ticket minted by `POST /v1/auth/webticket` from a human session.
The ticket MUST name the session, one audience and an expiry, and the edge MUST
derive the same audience from the request. The closed audience list is
`plugin:<id>` (`/v1/plugins/<id>/bridge/...`), `mcpapp:<id>`
(`GET /v1/mcp/apps/<id>/view`), `file:<uuid>`
(`GET /v1/files/<uuid>[/thumbnail|/meta]` and
`GET /v1/sessions/<sid>/attachments/<fileId>/part`) and `realtime:<uuid>`
(`GET /v1/realtime?session_id=<uuid>`). A ticket MUST NOT authenticate any
other route, MUST fail after expiry, and MUST resolve through the same session
row so revocation applies. The client MUST mint tickets for the MCP App
document, attachment thumbnail/download, plugin page URL and realtime
handshake, and append them to the URL (or `X-Keel-Ticket`) before the load.

#### Scenario: MCP App document without a header
- **WHEN** the host mounts an app iframe with `?ticket=` for `mcpapp:<id>`
- **THEN** the document GET answers 200 with the session's tenant
- **AND** the same ticket on another app, a file or `/v1/sessions` answers 401.

#### Scenario: attachment thumbnail and download
- **WHEN** an image row loads `/v1/files/<id>/thumbnail` and the reader clicks
  download
- **THEN** both URLs carry a fresh `file:<id>` ticket and return the bytes
- **AND** a local-only deployment without a session still works anonymously.

### Requirement: The client persists and attaches the bearer

The web/native client MUST store the bearer across launches on non-terminal
hosts, attach it to API, media, attachment and SSE requests, and clear it on
logout or a 401. The CLI MUST log in and use the same header. No client may
send `X-Keel-CSRF` or depend on `csrfToken`.

#### Scenario: app relaunch
- **WHEN** a native or web client relaunches with a stored bearer
- **THEN** its first session probe carries `Authorization: Bearer`
- **AND** a valid session skips the login gate.

#### Scenario: logout
- **WHEN** the reader logs out or a request answers 401
- **THEN** the stored bearer is removed and later requests carry no
  Authorization header.

### Requirement: 原生窗口以本机管理员进入且不显示 Web 认证控件

原生壳 MUST 从启动契约判定自己（无 host、平台非 `web`、launcher 授予
`KEEL_AGENT_URL`），并 MUST 在本地入口可用时自动取得本机管理员会话进入；它 MUST NOT
渲染 Web 登录门、用户名/密码表单、"退出登录"或"退出 / 切换账号"。该判定 MUST NOT
依赖查询参数、`host.params` 或请求头。原生壳连接的部署没有本地入口时 MUST 显示
本机入口不可用的重试面，而不是凭证表单。

#### Scenario: 原生启动首屏
- **WHEN** 原生窗口打开且本机服务 `auth=local-only`
- **THEN** 窗口直接进入主界面，设置页身份为"本机管理员"
- **AND** 页面上没有"退出登录"或"退出 / 切换账号"

#### Scenario: 同一 bundle 的 Web 页面
- **WHEN** 同一构建由浏览器页面的 host 加载
- **THEN** 登录门与退出控件按 Web 规则保留
- **AND** 原生分支不生效

### Requirement: Native suites follow the test target, not only the launcher env

A native-only test file MUST decide its native registration from the test target, not
from `isNativeShell()` alone. `nsh/test` 0.9.0 does not expose `--target` to the test
file, so the file MUST probe the app it opens (`platform.os`, `platform.idiom`,
`app.windowIds()`). The macOS native target (`macos` + `desktop`) runs the native suite;
TUI (`terminal`) and headless MUST skip it even when `KEEL_AGENT_URL` is exported.

#### Scenario: TUI exports the launcher variable

- **WHEN** `KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target tui
  src/screens/native-shell.test.tsx` runs
- **THEN** the native suite is reported skipped and no native evidence is written
- **AND** the Web-fallback suite reports that the launcher variable must be
  removed with `env -u KEEL_AGENT_URL`, so the misconfigured command is not green

#### Scenario: macOS native run

- **WHEN** `KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos
  src/screens/native-shell.test.tsx` runs
- **THEN** the native suite runs and passes, and the Web-fallback suite is skipped

### Requirement: A macOS native evidence run must execute native cases

A native-only test file run on the macOS target MUST NOT exit successfully when its
native cases did not execute. In particular, `nsh test --target macos` without
`KEEL_AGENT_URL` MUST fail explicitly (non-zero exit) rather than report
`0 passed, 1 skipped`.

#### Scenario: macOS target without the launcher variable

- **WHEN** `env -u KEEL_AGENT_URL nsh test --target macos
  src/screens/native-settings.test.tsx` runs
- **THEN** the native case fails with an instruction to export `KEEL_AGENT_URL`
- **AND** the process exits non-zero; `0 passed` is not accepted as native evidence

### Requirement: Archived native evidence is written only by the native target

The screenshot-writing path for archived native evidence MUST refuse to write unless
the probed target is macOS with a real native window. A TUI run MUST leave the archived
`native-settings-after.png` byte-identical.

#### Scenario: TUI run does not dirty the archive

- **WHEN** `KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target tui
  src/screens/native-settings.test.tsx` runs
- **THEN** the native suite is skipped and the archived PNG's bytes are unchanged

### Requirement: Native-only tests never pass off the native target

A test that asserts native-shell behavior MUST be registered as a native test
only when the test launch is native: `--target macos` with `KEEL_AGENT_URL`
readable. Under any other `nsh test` target (TUI, headless) those tests MUST be
reported with the runner's skipped status — or not be collected at all — and
MUST NOT execute as passing no-ops. Web-fallback assertions MAY remain, but MUST
be named as Web/TUI fallback and MUST NOT claim native coverage.

#### Scenario: TUI run skips native cases

- **WHEN** `nsh test --target tui src/screens/native-shell.test.tsx` runs without
  `KEEL_AGENT_URL`; the file holds native-shell cases (launch-contract detection,
  automatic local-admin claim, absence of logout controls, native settings page)
- **THEN** the native cases are reported skipped and the Web-fallback case runs and passes
- **AND** no native case is reported as passed with an empty 0ms body

#### Scenario: native run executes native cases

- **WHEN** `KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos
  src/screens/native-shell.test.tsx` runs
- **THEN** the native cases run against the AppKit host and pass
- **AND** the Web-fallback case is reported skipped, not falsely passed

### Requirement: A failed native local-admin claim stays native and is retryable

When the native shell's `POST /v1/auth/local-session` fails with a 5xx or a
network error, the store MUST keep `nativeShell` true, MUST clear identity,
local-admin state and permissions, MUST set `auth=required`, and MUST expose the
native retry face with the failure sentence. It MUST NOT fall back to a
username/password form, MUST NOT attempt the claim more than once per
boot, and MUST enter as the local administrator on a later retry after the
server recovers, without a credential exchange.

#### Scenario: claim answers 500

- **WHEN** a native boot probes an anonymous local entry and `POST /v1/auth/local-session`
  answers 500
- **THEN** `auth` is `required`, `nativeShell` remains true, and identity is absent
- **AND** the native retry face shows the error, and the Web login form and `POST
  /v1/auth/login` are not used

#### Scenario: claim fails at the network

- **WHEN** the same boot's claim rejects with a network error instead of an HTTP answer
- **THEN** the store follows the same native retry path, with the claim attempted once
  and no identity invented

#### Scenario: retry after recovery

- **WHEN** the server recovers and the reader retries from the native retry face
- **THEN** the claim runs again and the app enters as the local administrator without a
  credential form
