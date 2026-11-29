# FDE2E BU / CU 插件（keel.browser-use / keel.computer-use）

> 状态：2026-11-29，change `keel-fde2e-bu-cu-plugins`。两个官方 sidecar 插件
> 把 FDE2E Browser Use（BU）与 Computer Use（CU）接进 Keel 模型工具面。本文是
> 跨插件协议/配置/凭据/运维单页；包内细节见各自 `plugins/keel.*/README.md`。
>
> **前置条件**：运行 `keel serve` 的宿主必须有 Node.js >= 20；Keel 与 Omni
> 必须共享回环（Omni 内部令牌认证只在 loopback 生效，反代会剥离
> `x-omni-internal`）。Dockerfile / `cmd/runtime`（distroless）不含 Node，
> 不支持这两个插件。

## 1. 为什么是 Omni HTTP

Omni 的执行器协议是**执行器出站**：BU 扩展与 CUA 桥主动 WSS 连 Omni，Omni 对
调用方提供文档化服务面。Keel 是命令消费方，不是执行器宿主：

```
Keel model → approved plugin tool (stdio JSON-RPC)
  → Omni HTTP: POST /api/cmd | GET /api/bridge/status
               POST /api/freeze|unfreeze | GET /api/cu/scope
  ← executor outbound WSS (BU extension / CUA bridge)
```

因此 Keel 不监听执行器端口、不维护第二套执行器注册表、不代理 WSS。Omni 侧
的单活路由、归属、审批、证据与浏览器冻结闸门继续是唯一权威。

参考实现：`fde2e-omni-v1/docs/executor-contract.md`、
`docs/cu-executor-contract.md`、Hermes
`hermes-agent-plugins/plugins/fde2e_omni/client.py`（`bridge_cmd` 同通道）。

## 2. 工具与动作

| 插件 | 发布工具 | action |
|---|---|---|
| `keel.browser-use` | `keel_browser-use_browser` | `bind` `status` `targets` `run` `stop` `resume` |
| `keel.computer-use` | `keel_computer-use_computer` | `bind` `status` `targets` `run` `stop` |

- `bind` = 验证宿主配置 + `GET /api/bridge/status`，**不**创建绑定。绑定链接由
  BU/CU 执行器兑换。
- `targets` = BU 的 `windowList`；CU 的 `meta.capabilities` + CU scope 只读投影。
- `run` = 命令名白名单校验后原样转发；参数 schema 单源在 Omni/执行器。
  BU `targetTabId` 的 schema 是非负整数；sidecar 也接受十进制字符串。
- `stop` = BU 走 `POST /api/freeze`（窗口归属冻结）；CU 走**本地** stopctl
  包装器。Omni 没有远程急停端点。CU 的 `STOPPED_UNCONFIRMED` 是错误
  （`E_STOP_UNCONFIRMED`），不是 `ok:true`；stopctl 的 exit 1 带有效
  `STOPPED_UNCONFIRMED` 回执被接受为回执，非零且无回执才是 `E_STOP_FAILED`。
- `resume` = 仅 BU（`POST /api/unfreeze`）；CU 恢复是受控机人工
  `stopctl resume`。

### 2.1 命令白名单

BU（24 条）：`open read snapshot click fill paste insertText press scroll upload
waitFor screenshot getState batch windowList windowCreate windowClose
readNotifications waitNotifications getNotifications handleDialog watchDom
unwatchDom listWatches`。

CU（19 条）：`observe.capture observe.ax_read observe.ax_poll observe.ax_query
observe.diff_start observe.diff_stop act.ax.click act.ax.set_text
act.ax.perform act.vision.click act.vision.type act.vision.key
act.vision.drag act.vision.scroll fde2e.request_control
fde2e.release_control meta.wait meta.capabilities batch_run`。

拒绝：7 条 BU 保留命令（`windowFocus/windowBounds/windowUpdateMeta/mailbox*`）、
CU `intent_run`、跨域命令（BU 工具发 CU 命令或反向）。拒绝发生在本地，零网络
请求。

## 3. 配置

| 变量 | 默认 | 必填 | 机密 | 适用 |
|---|---|---|---|---|
| `KEEL_FDE2E_OMNI_URL` | `http://127.0.0.1:8788` | 否 | 否 | 两者；只允许 loopback |
| `KEEL_FDE2E_PROFILE_ID` | — | 是 | 否 | 两者 |
| `KEEL_FDE2E_BOUND_PROFILE_ID` | profile id | 否 | 否 | 两者 |
| `KEEL_FDE2E_INTERNAL_TOKEN` | — | 是 | **是** | 两者 |
| `KEEL_FDE2E_SESSION_KEY` | — | 否 | **是** | 两者（BU stop/resume 缺省目标） |
| `KEEL_FDE2E_TIMEOUT_MS` | `30000` | 否 | 否 | 两者；最大 305000（宿主 tools/call 320s） |
| `KEEL_FDE2E_CU_STOPCTL` | — | CU `stop` 必填 | 否 | CU |
| `KEEL_FDE2E_CU_STOP_TIMEOUT_MS` | `35000` | 否 | 否 | CU |

`KEEL_FDE2E_TIMEOUT_MS` 会被钳到 **305000ms**：宿主 `tools/call` 预算是
320s（`harnessext.DefaultSidecarRequestTimeout`），留 15s 余量，防止插件自己
的 HTTP 预算先被宿主截断。`entry.env` 只声明名字；值来自宿主环境。**不要把 token 或会话 key 写进插件包、README、
change 或命令历史**；放在 `.env.team` / `.env.personal` / 部署 secret。

### 3.1 凭据与 host 边界

- 内部 token 只作为 `x-omni-internal` 发送；`x-omni-bound-profile` 与
  `x-omni-session` 同源。会话 key 按机密处理（不入库、不回显）。
- host 只允许 **IPv4 loopback**（`127.0.0.1` / `localhost`；字面量 `::1`/`[::1]` 不接受）。其它 host → `E_POLICY`，
  **不发送 token**。Omni 的内部认证只在回环来源生效，反向代理会剥离
  `x-omni-internal`，所以 **Keel 与 Omni 必须共享回环**。
- 远程 Omni 需要真正的 service-auth 模式（本 change 未实现）；实现时必须同时
  要求 HTTPS，并重新引入 host 策略。
- token 不进入工具参数、工具结果、日志或错误消息；stopctl 子进程环境会剔除
  `KEEL_FDE2E_INTERNAL_TOKEN` 与 `KEEL_FDE2E_SESSION_KEY`。

## 4. 权限

两个工具各需**两个**租户键：

```
plugin.invoke        （安装审批边界）
browser.use    或    computer.use   （真实设备控制）
```

`internal/toolsurface` 对每个 `(tool, action)` 显式声明 `browser.use` /
`computer.use`；`internal/toolauth` 对这两个工具额外要求 `plugin.invoke`。缺任一
键在授权层拒绝并写 `permission.denied`，sidecar 不会收到调用。

- `bot-operator` 预设：持有 `plugin.invoke` + `browser.use` + `computer.use`。
- `tenant-admin` / `super-admin`：all-keys 预设自动持有。
- 自定义权限组：必须显式授予设备键；只给 `plugin.invoke` 会在调用时被拒。

## 5. 运维 Runbook

1. **安装**：把 `plugins/keel.browser-use` / `plugins/keel.computer-use` 作为本地
   或受管包安装；启用后 `GET /v1/plugins` 应列出对应 published tool。
2. **绑执行器**：Omni 侧生成绑定链接 → BU 扩展或 CU 桥兑换并保持 WSS 在线。
   `GET /api/bridge/status` 的 `executor.online=true` 且 `kind` 正确
   （BU 缺省 / `bu`；CU 为 `cu`）。
3. **配宿主**：设置 URL/profile/token（+ CU 的 stopctl 路径）；重启 Keel 让
   sidecar 环境生效。
4. **授权**：给执行会话的 Bot 授予设备键（或使用 `bot-operator` 预设）。
5. **验活**：`{"action":"bind"}`；`executor.responsive=false` 表示在线但命令泵
   不回执，先不要 `run`。
6. **急停**：
   - BU：`{"action":"stop","reason":"…","windowIds":["…"]}`（无 session key 时
     必须给 windowIds）；返回 `freeze`/`snapshot`；`resume` 同目标解冻。
   - CU：`{"action":"stop","reason":"…"}`；插件执行
     `<KEEL_FDE2E_CU_STOPCTL> stop --reason=… --wait=0`，回执
     `STOPPED_CONFIRMED` / `STOPPED_UNCONFIRMED`。无包装器 → `E_NOT_CONFIGURED`，
     不会假装已停。
7. **轮换 token**：Omni 更新 → 更新 Keel 部署 secret → 重启 Keel。轮换期间
   `bind` 返回上游 401/403，不自动重试。

### 5.1 CU stopctl 包装器

必须是绝对路径、可直接执行、无 shell。插件只传固定参数：

```
<wrapper> stop --reason=<≤300 chars> --wait=0
<wrapper> status
```

最小 POSIX 示例：

```sh
#!/bin/sh
exec /path/to/fde2e-cu-v0/.venv/bin/python -m fde2e_cu.safety.stopctl "$@"
```

包装器必须与 CUA 同用户/同环境（stopgate 的 SQLite 标志在同一用户目录）。
Keel 必须与受控机同机，或包装器自己安全地触达受控机（SSH 等）；`computer.use`
不等于远程机器访问权。

## 6. 错误与输出边界

- 配置缺失：`E_NOT_CONFIGURED` + `missing[]`，零网络/零进程。
- host 越界：`E_POLICY`，token 不发送。
- 命令越界：`E_INVALID_COMMAND`，零请求。
- Omni 不可达：只读动作 `E_OFFLINE`（可重试）；`run`/`stop`/`resume` 等已
  发出的写动作 `E_OFFLINE`（`retryable:false`，结果未知）；等待超时同样不自动
  重试。
- 重定向被拒绝（`E_POLICY`），避免把令牌带到另一个 origin。
- 上游 `^E_[A-Z0-9_]+$` 与 CUA 非 E 封闭码（`STALE_TARGET`、
  `GEOMETRY_CHANGED`、`INPUT_REFUSED`、`FOREGROUND_TAKEOVER_REQUIRED`、
  `ACTION_OUTCOME_UNKNOWN`、`UNSUPPORTED_CAPABILITY`）原样返回；
  `ACTION_OUTCOME_UNKNOWN` 永远不可重试；其它上游错误折为 `E_PROTOCOL`。
- Node < 20：`E_RUNTIME_UNSUPPORTED`；CU stop 未确认：`E_STOP_UNCONFIRMED`。
- 图片/base64 > 4 KiB 省略（保留字节数/URL）；单字符串 > 32 KiB 截断；整体
  回执 > 256 KiB 只给预览；Omni 响应体 > 8 MiB 直接拒绝（`E_PROTOCOL`）。
- 所有失败 `ok:false` + `isError:true`，绝不空成功。

## 7. 验证命令

```bash
node --test plugins/keel.browser-use/browser.test.mjs
node --test plugins/keel.computer-use/computer.test.mjs

go test ./internal/pluginpkg ./internal/toolsurface ./internal/toolauth ./internal/access
go test ./internal/harnessext -run TestFDE2EBrowserUsePluginAgainstFakeOmni

node scripts/plugin-catalog.mjs --check
openspec validate keel-fde2e-bu-cu-plugins --strict
openspec validate --specs --strict
```

## 8. 剩余风险与后续

- **MVP 命令面**：BU 24 条 / CU 19 条（无 `intent_run`）。完整 BrowserAdapter
  schema 镜像、`download`/`film_inject` 等扩展面按后续 change 增量。
- **CU 急停依赖本地包装器**：包装器不存在或不可执行时急停不可用；这是 Omni
  协议边界，不是可绕过的实现缺口。
- **单机/单用户假设**：stopctl 与 CUA 同用户；多用户桌面、MUX principal 仲裁
  不在本 change。
- **无 UI**：状态/冻结时间线没有 Keel 面板；模型工具面已可用。
- **Omni 侧审批**：`run` 的副作用仍由 Omni gate/approval 决定；Keel 的
  `browser.use`/`computer.use` 是额外授权层，不替代 Omni 审批。
- **插件桥路径**：模型工具路径已由 `toolauth` 要求设备键 + `plugin.invoke`；
  内部插件桥 `/v1/plugins/{id}/bridge/call` 仍是既有 `plugin.invoke` +
  `permissions.tools` 模型。显式获准调用本工具的插件可以绕过设备键；桥当前
  没有 session principal，principal-aware 桥授权是后续项。
