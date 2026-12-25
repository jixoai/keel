# Tasks: keel-notify-evidence

> Follow-up of `keel-notify-devices` (#349): the three acceptance tasks that
> needed environment the stage PRs did not have (6.2/6.3/6.4), plus its archival
> (7.2). No production code and no spec delta (`.openspec.yaml` sets
> `skip_specs: true`). Every step below records the real command output and the
> path of the evidence it produced.
>
> Final rerun anchor (Review round 2): commit `e6ffe5dbee6a943e096df9f13e8979589992edb3`,
> tree `7ba3e0f30c64c481df739a0849e732d78d75b38c`; `evidence/receipt.json` and
> `evidence/steps.json` both name them. Evidence paths below are relative to this
> change directory.

## 1. PostgreSQL dual implementation (keel-notify-devices task 6.2)

- [x] 1.1 Start a throwaway PostgreSQL cluster under the project port window
      (13600-13799), register the port in the fde2e `PORT.md` board first, and
      record the cluster's `data` directory, port and PID.
      **证据**：`scripts/keel-notify-e2e/run.sh`（`PGDATA=$RUN_DIR/pgdata`、
      127.0.0.1:13797）起临时集群；`evidence/receipt.json` 记录
      `ports.pg=13797`、`processes.postgres.pid=6491`（`exited=yes`）；
      `.agents/docs/PORT.md` 已登记 13797~13799（`keel-notify-e2e`，local）。
- [x] 1.2 Run the dual-implementation suites against it:
      `KEEL_TEST_DSN=... go test -count=1 -v ./internal/store ./internal/notify
      ./internal/harnessapi` and keep the raw output. The notification-device PG
      wrappers and the notification PG conformance must appear as `PASS` (a
      `SKIP` is a failure for this task, not a pass).
      **证据**：`evidence/pg-dual-implementation.txt` — 临时 PostgreSQL 18.7，
      `go test -p 1 -count=1 -v ./internal/store ./internal/notify
      ./internal/harnessapi`：**987 PASS / 0 FAIL / 0 个 `KEEL_TEST_DSN not
      set`**；7 个 `TestPGNotificationDevice*` 包装全部 `PASS`。
- [x] 1.3 Stop the cluster, drop its data directory, and prove the port is
      released (`lsof` empty) and the process is gone. Record all of it in the
      report.
      **证据**：`evidence/receipt.json` — `processes.postgres.exited=yes`、
      `portsReleased.pg=yes`；`evidence/report.html` §6（Process and port
      cleanup）；`run.sh` 的 cleanup 对 13797/13798/13799 逐个 `lsof` 断言，
      残留即 FAIL。

## 2. End-to-end browser/client evidence (keel-notify-devices task 6.3)

- [x] 2.1 `scripts/keel-notify-e2e/run.sh`: build the pinned `cmd/keel`, package
      the web client (`nsh package --target web`), write a throw-away layered
      serve project (SQLite + `auth=local-only` on a 13600-13799 port), and start
      a real `keel serve`.
      **证据**：`scripts/keel-notify-e2e/run.sh`；`evidence/receipt.json` 记录
      `commit`/`tree` 与 keel/delivery 二进制 sha256；`evidence/steps.json`
      `base=http://127.0.0.1:13798`；web build 为
      `/tmp/keel-notify-web/Keel`，项目为 `$RUN_DIR/serve-project`（SQLite +
      `auth=local-only`，127.0.0.1:13798）。
- [x] 2.2 `scripts/keel-notify-e2e/e2e.mjs`: through the real HTTP surface,
      subscribe two devices (one that keeps a session SSE stream open, one that
      stays offline), read the VAPID key, list the devices and disable one.
      **证据**：`scripts/keel-notify-e2e/e2e.mjs`；`evidence/steps.json` 的
      management list / activeOnly / `GET /v1/notifications/vapid` / SSE
      presence 检查；设备行由 `evidence/delivery/shared-seed.json` 写入、410
      停用由 `evidence/delivery/shared-delivery.json` 产生并被管理面读回。
- [x] 2.3 The push delivery leg: drive the product's real `notify.Service` +
      `webpush.Pusher` with an injected resolver pointed at a fake push service
      (the seam `internal/webpush/transport_test.go` already documents). Assert
      the online device receives no HTTP request (skipped_online) and the
      offline device receives exactly one; a 410 disables the device
      (`disabledReason=push_gone`); `kill -9` + restart produces no second
      push (`push_result_unknown`).
      **证据**：`evidence/delivery/*.json` — 7 个场景、**33 条断言全部 PASS**
      （`one-online-one-offline` 13、`410-disables-the-device` 4、
      `claimed-then-restart` 6、`hold-claim` 2、`after-kill` 4、
      `shared-seed` 1、`shared-delivery` 3）；真实 SIGKILL 对为
      `hold-claim` + `after-kill`；请求日志 `evidence/push-service.jsonl`。
- [x] 2.4 The browser leg: drive the real settings devices page in the packaged
      web client against the real `keel serve` (a screenshot per step) and the
      real session SSE stream. Record the explicit exemption for a browser
      service-worker `push` event (no FCM/VAPID credential, no `nsh` public
      service-worker entry) instead of pretending it ran.
      **证据**：`evidence/steps.json`（**42/42** 检查，含 4 张截图 step）、
      `evidence/shots/01-app-shell.png` … `04-notifications-live.png`
      （03/04 为不同帧，sha256 `05571a8f…` ≠ `74d7e0c3…` 已断言）、
      `evidence/report.html` §5 的 **2 条显式豁免**（service-worker `push`
      事件；设置-设备页渲染推送订阅行）。
- [x] 2.5 Generate `report.html` + `steps.json` from the script (never
      hand-written), with `UNCOVERED=0` or a per-item written exemption, plus a
      `receipt.json` naming the commit, the ports, the PIDs and the cleanup
      assertions.
      **证据**：`evidence/report.html`（`scripts/keel-notify-e2e/report.mjs`
      从 `steps.json`/`delivery/*.json`/`grep.json`/`receipt.json` 生成，
      verdict PASS）、`evidence/steps.json`（`uncovered: []`、42/42、
      `commit`/`tree`）、`evidence/receipt.json`（commit/tree、ports、
      每个进程 pid 与退出状态、SIGKILL holder、`portsReleased`、二进制
      sha256）、`evidence/grep.json`。

## 3. Security negative controls (keel-notify-devices task 6.4)

- [x] 3.1 Over the real HTTP surface: a private-network endpoint, an off-curve
      `p256dh`, a malformed `auth`, and a wrong VAPID key pair must be refused
      (400 at subscribe; 401/403 classification at delivery; the boot refusal for
      a mismatched triple).
      **证据**：`evidence/steps.json` 的 `security negative controls` 组 ——
      回环/RFC1918/链路本地元数据/非 443/http/userinfo endpoint、off-curve
      p256dh、非 base64url p256dh、过短 auth 共 9 条负控全部 400
      `invalid_request` 且回显零密钥材料；VAPID 不配对启动失败（typed
      `the VAPID public key does not match the private key`，退出码非 0、
      不绑端口），并分别断言 `leaksPublicKey=false`、`leaksPrivateKey=false`。
- [x] 3.2 Grep every response body the lane saw and the whole server log for the
      exact values this run generated (`p256dh`, `auth`, the private VAPID key,
      full endpoints). Record zero unexpected hits, with the material identified
      by sha256 (never raw values), the inspected byte counts, and the one
      contractual VAPID public-key response.
      **证据**：`evidence/grep.json` — 36 个真实材料值（8 个 `p256dh`、8 个
      `auth`、8 对 VAPID 公私钥、4 个完整 endpoint；`materialSha256` 只记摘要）
      逐字节搜索 16 份真实响应体 + 整份 `serve.log`（17 个文本目标、28,623
      字节）：`leaks=0`；完整 endpoint 路径 `endpointPathLeaks=0`；仅
      `GET /v1/notifications/vapid` 按契约返回公钥单列为
      `allowedPublicKeyExposure=1`，其余命中都算泄漏。

## 4. Archival (keel-notify-devices task 7.2)

- [x] 4.1 Tick the completed items in `keel-notify-devices/tasks.md`
      (6.2/6.3/6.4/7.1/7.2) and cite this change's evidence paths.
      **证据**：`openspec/changes/archive/2026-12-16-keel-notify-devices/tasks.md`
      （6.2/6.3/6.4/7.1/7.2 已勾并引用 `keel-notify-evidence/evidence/...`）。
- [x] 4.2 `openspec archive keel-notify-devices` into
      `openspec/changes/archive/2026-12-16-keel-notify-devices/` and merge its
      delta into `openspec/specs/harness-core/spec.md`; confirm the merged
      requirements are byte-equal to the deltas.
      **证据**：`openspec/changes/archive/2026-12-16-keel-notify-devices/`
      与 `openspec/specs/harness-core/spec.md`（13 条新增 requirement 合并文本
      与 delta 逐字相等）。
- [x] 4.3 Update `openspec/changes/MAINLINE.md` with the delivered/archived
      entry and this follow-up's anchor.
      **证据**：`openspec/changes/MAINLINE.md` 的 Web Push 通知能力锚点
      （含 6.2/6.3/6.4 证据路径与 4.3/7.2 收口说明）。
