# keel.computer-use — 扩展面

`keel.computer-use` 是一个 `kind: sidecar`、`layer: provider` 插件。它提供四个模型工具
`computer_use` / `computer_capabilities` / `computer_status` / `computer_grant`（宿主发布名
`keel_computer-use_computer_use` 等），不声明槽位、不投 UI 贡献、不订阅 hook。

它是**协议搬运层**：一次调用下发一条 CU 命令对象，回执行核的 `ActionReply` 原样信封；三个只读
探针回 CLI 自己的 JSON 文档。它不实现执行核，也不安装执行核。

## 我能被怎么扩展

| 扩展点 | 形式 | 说明 |
|---|---|---|
| CLI 位置 | `KEEL_CU_BIN` | 可执行名或绝对路径；缺省 `fde2e-cu` 只是参考实现（本插件不安装），未配置时失败信息会明说 |
| CLI argv 前缀 | `KEEL_CU_ARGS` | JSON 字符串数组，插在 `exec -` 之前（如 `["-m","fde2e_cu.cli.main"]`） |
| 单次预算 | `KEEL_CU_TIMEOUT_MS` / 调用参数 `timeoutMs` | 缺省 60s，硬上限 300s（超出钳制） |
| 回执体量 | `KEEL_CU_MAX_OUTPUT_BYTES` | stdout 上限，缺省 2 MiB；超出杀进程组 |
| 子进程环境 | `KEEL_CU_ENV_ALLOW` | 逗号分隔的变量**名**清单，只传名不传值 |
| Desk 身份 | `KEEL_CU_ADAPTER` + `DESK_CU_ENDPOINT` / `DESK_CU_TOKEN_FILE` / `DESK_CU_TASK_ID` | `KEEL_CU_ADAPTER=desk` 显式启用（包装器必须显式；只按 `KEEL_CU_BIN` 精确 basename 自动判定）；token 文件路径由 Keel 注入子进程，token 值从不经过这里 |
| 发现目录 | `XDG_STATE_HOME` / `XDG_CONFIG_HOME` | 随 sidecar 传给 CU 子进程，自定义目录时 `endpoint.json`/token 发现保持一致 |
| 执行后端 | `providers[].port: computer.execute` | 同端口可换实现（例如换成一个常驻 mux 客户端），工具名与信封不变 |

槽位与贡献：

```json
"slots": [],
"contributes": []
```

`plugin.yaml` 的 `entry.env` 声明五个 `KEEL_CU_*` 名字、四个 `DESK_CU_*` 合同名字与两个 XDG
发现目录（宿主按名字透传、值来自宿主环境）；不声明 `ELECTRON_RUN_AS_NODE` 等宿主不生成的运行时
变量——Node 运行时/桌面启动壳属于宿主部署面。`DESK_CU_TOKEN`（直接 token 值）也不声明：Keel
宿主按清单过滤 sidecar 环境，生产部署无法经 `KEEL_CU_ENV_ALLOW` 放行它；该变量仅用于脱离宿主
的直接测试。

## 调用示例

```json
{ "command": { "name": "observe.capture", "mode": "vision" } }
{ "command": { "name": "act.ax.click", "element": { "snapshot_id": "snap-1", "index": 3, "token": "t-abc" } }, "timeoutMs": 120000 }
{ "command": { "name": "meta.capabilities" } }
```

`computer_capabilities` 等价于 `{"command":{"name":"meta.capabilities"}}`，只是省掉参数。
`computer_status` 无参；`computer_grant` 只接受 `{"resource":"show"|"requests"|"apps"}`。

## 边界与限制

- 权限：`permissions.fs: ["plugin-data"]` 只是声明插件自己的数据目录；本插件**不写文件、不读
  宿主文件、不出网、不持密钥**。运行时不代理 sidecar 的子进程，隔离靠闭合 argv 与环境白名单。
  CU 的审计/截图落执行核自己的 `runs/`。
- 只转发闭合命令集：`exec -`、`status --json`、`grant show|requests|apps --json` 三种 argv
  形态；调用方不能传 argv、子命令、shell 片段或环境变量名。它不是通用 shell，也不是任意
  子进程工具。
- 不复制 CU 命令参数 schema：`command` 在 inputSchema 里是 `type: object`，形状归执行核。
- 不代判 `ok`/`verified`/`effect`/`escalation`/`retryable`；唯一的「判决」是桥自身失败码，带
  `source: "keel.computer-use-bridge"`。
- 宿主保留键会先被剔除：`request_id` / `run_id` / `session_id` / `tool_call_id` /
  `principal_id` / `tenant_id` / `bot_id` / `account_id`（及 `caller_*` 两码）在工具参数**任意
  深度**都会被宿主删除（忽略大小写与 `_`/`-`/`.` 分隔符；`_meta` / `keel.invocation` 会被宿主
  直接拒绝）。本插件**不做**二次清洗：透传下来的 `command` 原样写入 CLI 的 stdin，也不会补回
  被宿主删掉的字段——命令对象不要复用这些键名。
- 子进程 stderr 会进入**模型可见**回执：`detail.stderr` 只保留最后 1 KiB，并对
  `Authorization:` / `Bearer …` / `token=…` / `api_key=…` 等明显凭据形态脱敏；内部诊断缓冲为
  4 KiB。CU CLI 不应把秘密写到 stderr。
- 并发：进程内串行（1），与执行核的机器级写锁同向；不做队列持久化，重启即丢排队。stdin EOF
  与 `close` 都会先杀掉在途 CU 进程组再退出（detached 子进程不在宿主的兜底进程组里）。
- 桥失败码封闭七条：`E_BRIDGE_SPAWN` / `E_TIMEOUT` / `E_BRIDGE_OUTPUT_LIMIT` /
  `E_BRIDGE_INVALID_OUTPUT` / `E_BRIDGE_EXIT` / `E_BRIDGE_CANCELED` / `E_BRIDGE_INTERNAL`
  （最后一条是桥自身未分类异常，message 以 `bridge internal error:` 开头）；只读探针另有四条
  `E_CU_CLI_*`，其中 `computer_capabilities` 的启动失败用 `E_CU_CLI_UNAVAILABLE`。
- 版本探测走 `status --json` 的 `version` 对象，不解析 `--version` 的人读文本。
- 不提供审批 UI 或 consent 通道；前台动作的人类批准仍由执行核的 `approval_provider` 链路
  负责，缺该通道时按默认拒绝（fail-closed）。
