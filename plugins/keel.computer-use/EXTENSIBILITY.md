# keel.computer-use — 可扩展面

> 官方插件（`kind: sidecar`, `layer: provider`）。机读契约见
> [`extensibility.json`](extensibility.json)；本文件是同一事实的人读版本。
> 变更走 OpenSpec change，不得只改实现。

## 贡献

| 面 | 内容 |
|---|---|
| 模型工具 | `computer`（发布名 `keel_computer-use_computer`） |
| action 闭集 | `bind` / `status` / `targets` / `run` / `stop` |
| 槽位 | 无 |
| hook | 无 |
| provider port | 无（这是工具桥，不是模型/搜索 provider） |

## 配置

全部来自宿主环境；工具参数不能设置 URL、token 或 profile（防注入）。

| 变量 | 默认 | 必填 | 机密 | 说明 |
|---|---|---|---|---|
| `KEEL_FDE2E_OMNI_URL` | `http://127.0.0.1:8788` | 否 | 否 | Omni 基地址；host 必须是 loopback、`fde2e.com` 或其子域，除非显式 `KEEL_FDE2E_ALLOW_ANY_HOST=1` |
| `KEEL_FDE2E_PROFILE_ID` | — | 是 | 否 | CU 执行器绑定的 Omni profile |
| `KEEL_FDE2E_BOUND_PROFILE_ID` | `KEEL_FDE2E_PROFILE_ID` | 否 | 否 | 会话绑定头；必须与 profile 相同 |
| `KEEL_FDE2E_INTERNAL_TOKEN` | — | 是 | **是** | 只经 `x-omni-internal` 发送到允许的 host |
| `KEEL_FDE2E_SESSION_KEY` | — | 否 | 否 | `x-omni-session` |
| `KEEL_FDE2E_TIMEOUT_MS` | `30000` | 否 | 否 | 普通命令预算 |
| `KEEL_FDE2E_ALLOW_ANY_HOST` | `0` | 否 | 否 | 自定义 Omni host 的显式放行 |
| `KEEL_FDE2E_CU_STOPCTL` | — | `stop` 必填 | 否 | 受控机上的 stopctl 包装器绝对路径 |
| `KEEL_FDE2E_CU_STOP_TIMEOUT_MS` | `35000` | 否 | 否 | stopctl 超时 |

## 权限

- `permissions.net`：`127.0.0.1`、`localhost`、`fde2e.com`、`*.fde2e.com`。
- `permissions.secrets`：`KEEL_FDE2E_INTERNAL_TOKEN`。
- 无 `permissions.fs`：sidecar 自己不打开文件；stopctl 包装器是宿主配置的本地
  执行面，宿主不中介 sidecar 的子进程（诚实边界）。
- 工具调用另需租户权限 `computer.use` + `plugin.invoke`（见 README §权限）。

## 限制

- `run` 只接受 CU 19 命令封闭集；`intent_run` 不在本 change 的面内；浏览器
  命令在本地就被拒绝（`E_INVALID_COMMAND`）。
- `stop` 是**本地**操作：调用操作者提供的 `stopctl` 包装器；Omni 没有远程
  急停，插件不会假装有。
- 单条图片/base64 超过 4 KiB 被省略；单字符串超过 32 KiB 截断；整体回执
  超过 256 KiB 只返回预览；stopctl 输出上限 128 KiB。

## 示例

```json
{"action":"bind"}
{"action":"status"}
{"action":"targets"}
{"action":"run","command":{"cmd":"observe.capture","mode":"ax"}}
{"action":"stop","reason":"unexpected foreground window"}
```

## 不做

- 不建立 Omni 绑定（绑定向导/一次性链接在 Omni 与 CUA 执行器侧完成）。
- 不远程 resume（恢复是受控机本地的人工动作）。
- 不代理 MUX/principal 仲裁，不提供执行器 WebSocket 接入。
