# keel.computer-use

官方 **computer-use 桥插件**（`kind: sidecar`、`layer: provider`）。侧车是一个零依赖 Node
进程，按 Keel 外部 provider 协议（`internal/gateway`，stdio 行 JSON-RPC 2.0）暴露
**1 个执行工具 + 3 个只读探针**，把一次命令对象原样交给本机 CU CLI（参考实现
`fde2e-cu`，协议 `computer-adapter/0.1`）执行，并把它打印的 `ActionReply` JSON 原样交回。

一句边界：**本插件是搬运工，不是裁判，也不是执行核**。它不判 `ok`、不判 `verified`、
不判 `effect`/`escalation`、不改错误码、不重排重试语义——这些判断的唯一归属是本地 CU
执行核。执行核（`fde2e-cu`）**不进本仓、不是依赖、不由本插件安装**。

## 装了这个插件，模型能用什么

| 侧车工具名（协议面） | 宿主发布名（模型/桥调用） | 作用 |
|---|---|---|
| `computer_use` | `keel_computer-use_computer_use` | 下发一条 CU 命令，回执行核的 `ActionReply` |
| `computer_capabilities` | `keel_computer-use_computer_capabilities` | 内部执行 `meta.capabilities`，回同样信封 |
| `computer_status` | `keel_computer-use_computer_status` | 内部执行 `status --json`，回绑定/授权/停机/版本四域 |
| `computer_grant` | `keel_computer-use_computer_grant` | 内部执行 `grant show\|requests\|apps --json`（封闭集），回授权事实/申请台账/应用目录 |

> 命名规则（`internal/pluginpkg/manifest.go` 的 `PublishedTools` /
> `NormalizePublishedToolName`）：宿主把 sidecar 的本地工具名发布为 `<插件 id>.<本地名>`，
> 再把 `.` 归一成 `_`、保留 `-`。所以 `keel.computer-use` + `computer_use` →
> **`keel_computer-use_computer_use`**。本地名保留 `computer_` 域前缀，避免在宿主的
> 名字空间里与通用词（`status`/`grant`）相撞；这是本插件唯一与「短本地名」惯例的偏离，
> 设计理由见 change `keel-computer-use` 的 design.md §2。

### `computer_use`

| 参数 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `command` | object | 是 | 一个 CU 命令对象；整条作为**一份** JSON 写到 CLI 的 stdin |
| `timeoutMs` | integer | 否 | 本次 CU 进程的墙钟预算；缺省 60000，上限 300000（超出被钳到 300000 并记 stderr） |

`command` 的字段形状**属于执行核**：本插件不复制、不校验、不改写。`name` 取值来自执行核的
封闭集（参考实现：`observe.*` / `act.ax.*` / `act.vision.*` / `meta.*` / `batch_run` /
`intent_run`，外加它自带的扩展命名空间 `fde2e.*`），未知命令由执行核自己回 `E_EXECUTION`，
本插件不抢先拒绝（只有 `command` 不是对象、或出现 `command`/`timeoutMs` 之外的参数时才回
JSON-RPC `-32602`）。

回执处理：

- 执行核成功（`ok:true`）：`content[0].text` 是可读投影，`structuredContent` 是**原样信封**；
- 执行核结构化失败（`ok:false`，CLI 退出码 1）：同上，另加 `isError:true`；**信封一字不改**；
  退出码不会被翻译成 `ok`——`exec` 对 `ok:false` 就是退 1、对解析错误退 2，而这两类都带完整回执，
  回执才是权威；
- 截图只留路径：执行核回执里的 `capture.image.path` 原样保留，本插件绝不内联图像字节。

### `computer_capabilities`

无参工具，内部执行 `{ "name": "meta.capabilities" }`（只读、零 TCC）。用于「这台机器到底能
做什么」的自发现；带任何参数都会回 `-32602`。

它是只读探针，但答案仍是 ActionReply，所以走 `exec -`（`expect:"receipt"` 不变）。启动失败
（CLI 未安装/不可执行/启动配置非法）与另外两个探针同码：`E_CU_CLI_UNAVAILABLE`，**不是**
`E_BRIDGE_SPAWN`——「本机没有 CU CLI」和「执行核拒绝了命令」是两件事。CLI 起来后若 stdout
不是 ActionReply，仍按 `computer_use` 的桥失败码（`E_BRIDGE_INVALID_OUTPUT` /
`E_BRIDGE_EXIT`）结算。

`app_scope` 标的两个携带位置（回执原样透传，本插件不搬不改）：

| 位置 | 谁产生 | 语义 |
|---|---|---|
| `detail.mux.app_scope` | 执行核的 mux/serve 路径 | 权威：该 CUA 支持按应用授权，携 `maxEntries` |
| `meta.capabilities.app_scope` | 历史形状 | 兼容读取 |
| 都没有 | 本地 `exec meta.capabilities` 的真实形态 | **不是**「不支持」——只是没有 mux 桥在进程内，回执不带标 |

消费方必须把「都没有」判成 `unverified`，不能判成 `unsupported`。

### `computer_status`

无参工具，内部执行 `status --json`：`{binding, tcc, stopped, version, ts}`。**只读**——不置位/
清除停机标志、不弹 TCC、不起监听。回执是 CLI 自己的 JSON 原文（没有 `ok` 信封），消费方据
「有没有 `ok:false`＋`source`」区分本地事实与桥失败。

**版本探测**：本适配契约不单独调用 `--version`（那是人读文本，解析不可靠）。版本事实由
`status --json` 的 `version` 对象携带（`version.package` + `version.protocol`）；协议族由
执行核回执自己的 `protocol: "computer-adapter/0.1"` 携带。CLI 不认识 `status` 时如实回
`E_CU_CLI_UNSUPPORTED`，而不是猜一个版本。

| code | 触发 |
|---|---|
| `E_CU_CLI_UNAVAILABLE` | 找不到/起不动 CLI |
| `E_CU_CLI_UNSUPPORTED` | CLI 不认识该子命令（结构化 `INVALID_ARGS` / `E_UNKNOWN_COMMAND`） |
| `E_CU_CLI_REFUSED` | CLI 答了 `ok:false` 但不是「不认识」（其余拒绝） |
| `E_CU_CLI_OUTPUT` | stdout 不是 JSON 对象 |
| `E_TIMEOUT` | 超过墙钟预算（同样杀进程组） |

### `computer_grant`

`{resource}` 封闭集 `show` / `requests` / `apps`，映射到 `grant <resource> --json`。任何其它值
都是 `-32602`——**不会**被转发给 CLI，因此这个工具无法变成任意 CU CLI 调用。三个资源全是读：
不决定、不批准、不撤权、不投递。

## 安装 CU 执行核（插件之外）

本插件不装、不升级、不打包 CU——它只调本机已有的、说 `computer-adapter/0.1` 的 CLI。参考
实现是 `fde2e-cu`：

```sh
# 1) 安装（示例：venv 形态；任选一种能让 `fde2e-cu` 起来的装法）
cd /path/to/fde2e-cu-v0
uv sync
.venv/bin/fde2e-cu --version          # 期望 <ver> (protocol computer-adapter/0.1; cli-face v2)

# 2) 确认 exec 面在本机可用（只读命令，无副作用）
.venv/bin/fde2e-cu exec '{"name":"meta.capabilities"}'

# 3) 让插件找到它
export KEEL_CU_BIN=/path/to/fde2e-cu-v0/.venv/bin/fde2e-cu
```

若 `fde2e-cu` 不在 `PATH`，用 `KEEL_CU_BIN` 指绝对路径；若要以「解释器 + 模块」形态起
（未装 console script 时），用 `KEEL_CU_ARGS`：

```sh
export KEEL_CU_BIN=/path/to/venv/bin/python
export KEEL_CU_ARGS='["-m","fde2e_cu.cli.main"]'
# 实际 argv = $KEEL_CU_BIN ["-m","fde2e_cu.cli.main"] exec -
```

Python 侧注意：`fde2e-cu` 是个真终端程序，人读日志走 stderr/rich 的终端面；本插件只读
**stdout 的 JSON**，因此 stdout 上出现的任何非 JSON 前导（profile banner 等）都靠「取最外层
`{…}`」兜底，兜不住就回 `E_BRIDGE_INVALID_OUTPUT`（不猜）。

## Desk 适配器（`computer-adapter/0.1`）

Desk 提供同机回环 CU API 和一个 `computer-adapter/0.1` 兼容 CLI（`desk-cu`）。它接在本插件
后面，因此模型面仍然只有 `computer_use` / `computer_capabilities` / `computer_status` /
`computer_grant` 四个工具，不存在第二条 Desk 专用桥。

```sh
# Desk 侧先配对（用户在本机执行；一次性码 10 分钟、单次使用）
desk cu pair --for keel --scopes cu.observe,cu.act,cu.events,cu.profile.read,cu.profile.write

# Keel 侧领取并把 token 写进用户级安全存储（不打印 secret）
keel desk pair --code 7Q3M-9WKD
keel desk status          # id / scopes / token 文件路径，永远不显示 secret
keel desk rotate          # 原子换新 token 并替换存储
keel desk revoke          # 撤销并删除本地 token

# 指向 Desk 适配器
export KEEL_CU_BIN=desk-cu
# 包装器/解释器形态（例如 node sidecar 脚本）用显式标记：
# export KEEL_CU_ADAPTER=desk
```

- token 只存在用户级文件里：`DESK_CU_TOKEN_FILE`，缺省
  `<configDir>/fde2e-desk/cu/keel-token`。该文件按契约 §11.1 只含**裸 Bearer secret**
  （可 trim 换行），Desk adapter 原样读取；Keel 的 token id/scopes/base_url 元数据写独立文件
  （`<configDir>/fde2e-desk/cu/keel-token.meta.json`），绝不混入裸 secret 文件。文件在 Unix
  是 `0600`、新建目录 `0700`，Windows 用仅当前用户的等价 DACL；Keel 不改既有父目录的权限/
  ACL，`DESK_CU_TOKEN_FILE` 必须是绝对路径（相对路径直接拒绝，防止写到不确定位置）。它
  **独立于** Keel provider key、Desk engine token / `lan.key` / relay 凭据。
- Keel 启动 sidecar 时注入 `DESK_CU_TOKEN_FILE`、可选的 `DESK_CU_TASK_ID`（仅单任务部署）和
  `DESK_CU_REQUEST_TIMEOUT_MS`。`DESK_CU_ENDPOINT` **只在宿主进程显式设置时**注入；正常流程让
  Desk adapter 自己读 `endpoint.json`。因此 `XDG_STATE_HOME`/`XDG_CONFIG_HOME` 会随 sidecar
  传给 CU 子进程（自定义目录时发现才一致）。本插件只把变量名透传给 CU 子进程（值来自宿主），
  绝不把 token **值**写进日志、模型上下文或命令对象。`DESK_CU_TOKEN`（直接给 token）只用于脱离
  Keel 宿主直接启动 sidecar 的测试；Keel 宿主的 sidecar 环境按 manifest `entry.env` 过滤，
  其中没有这个变量，所以 `KEEL_CU_ENV_ALLOW` 在生产部署里也无法把它放行。
- 任务/幂等身份：Desk adapter 要求 `observe.*` / `act.*` 携带稳定 `task_id`（任务 + 应用/
  阶段），`act.*` 还要求每个逻辑动作稳定的 `idempotency_key`（8..128）。Keel 工具层在
  `command.task_id` 缺失时依次取执行上下文 / `DESK_CU_TASK_ID`，并为每个逻辑动作按
  `(task_id, 工具调用 id)` 生成确定性 UUIDv5 key。**只有**同一工具调用 id 的自动重试（工具执行
  器仅对 Go error 自动重试）复用该 key；sidecar 返回的 `E_TIMEOUT`/`ACTION_OUTCOME_UNKNOWN`
  等是结构化回执，不是 Go error，会变成一次新的工具调用并生成新 key，因此模型重放同一逻辑动作
  时必须显式带上原来的 `command.idempotency_key`。key **不**按命令内容哈希生成，也**不**用
  `session_id`/`run_id`/`request_id` 冒充 task。没有身份时不伪造：adapter 会 fail-closed 回
  可读的 `INVALID_ARGS/task_id_required`（缺 key 时 `idempotency_key_required`），不要把失败
  当成成功或盲重放。
- 生产 task_id 边界（未完成）：当前 Keel 的工具执行上下文只有 tenant/session（以及工具调用
  id），没有可用的“任务 + 应用段”稳定身份；按契约不能用 session/run/request 顶替，因此本
  change 不伪造 `task_id`。真实路径是 Captain 在 `command.task_id` 显式提供，或单任务部署设置
  `DESK_CU_TASK_ID`；`deskcu.WithTaskID` 已作为未来 Captain/任务层的注入缝。`tasks.md` 的
  4.3 不应因此勾选，PR 描述保留该边界。
- 回滚到旧参考核：`KEEL_CU_ADAPTER` 只控制“是否注入 Desk 扩展字段”，不决定用哪个二进制。
  - 真正回滚到 `fde2e-cu`：设置 `KEEL_CU_ADAPTER=fde2e` 且 `KEEL_CU_BIN=fde2e-cu`；
  - 继续用 `desk-cu` 但暂时关闭扩展字段（对照/排障）：只设 `KEEL_CU_ADAPTER=fde2e`；
    注意 Desk adapter 本身要求这两个字段，此时 `act.*` 会按契约 fail-closed
    （`INVALID_ARGS/idempotency_key_required` 或 `task_id_required`），所以这不是可用的生产
    组合，只用于验证“旧核路径不传扩展字段”；真正回滚要同时换回 `fde2e-cu` 二进制；
  - 自动识别只认精确的可执行文件名 `KEEL_CU_BIN=desk-cu`（可带 `.exe`）；路径里只是“包含
    desk-cu”的旧核/备份目录、或 `KEEL_CU_ARGS` 里恰好出现 desk-cu（数据参数）都不会被误判。
    包装器/解释器形态请显式设 `KEEL_CU_ADAPTER=desk`。
  非 Desk 配置下，Keel 会在进入 sidecar 前剥离模型可能带上的 `task_id`/`idempotency_key`，
  旧核的封闭命令 union 不会因扩展字段而失败。
- 未配对/服务不可达：`keel desk status` 只读本地存储（输出标 `local only`），报
  `unpaired`/`token_unreadable`/`token_malformed`；`configure_cu` 侧的 Desk 客户端返回
  `desk_auth_missing` / `desk_unavailable`。运行时经过 adapter 时按共享契约映射为可读的
  `E_PERMISSION_MISSING` / `E_OFFLINE`，不会伪成功。
- Alpha 零兼容：早先版本写的 `keel-token.json`/JSON token 文件不再读取（adapter 会把 JSON
  当 Bearer secret）。升级到本版本时先撤销/删除旧 token（旧 CLI `keel desk revoke` 或手工删除
  旧文件），再重新 `keel desk pair`；不要保留旧 JSON 文件。

## 安装 / 卸载 / 列举本插件

官方插件随仓库 `plugins/` 分发，由宿主的插件管理面安装（同一 durable 审批路径）：

```sh
# 安装（宿主 API；202 → 答 allow → 带同一 requestId 的 decisionId 重发 → 201）
curl -sS -X POST "$KEEL/v1/plugins/install" -d '{"path":"<repo>/plugins/keel.computer-use"}'

# 列举（宿主会把 sidecar 的 tools/list 与清单核对后发布）
curl -sS "$KEEL/v1/plugins"

# 卸载（宿主删除托管副本；本插件不写任何宿主状态）
curl -sS -X POST "$KEEL/v1/plugins/keel.computer-use/uninstall"
```

不装宿主也能做包级校验（内核真校验器 + 真握手 + 真 `tools/list`）：

```sh
go run ./plugins/tools/verifypkg -root plugins   # 期望 OK plugins/keel.computer-use
```

## 权限（TCC）

CU 执行核自身要的授权由 CU 负责，本插件**不申请也不代理**：

| 能力 | 谁要 | 缺了会怎样 |
|---|---|---|
| 屏幕录制（Screenshot） | CU 的宿主进程 | `observe.capture` 回 `E_PERMISSION_MISSING` 或 `degraded` |
| 辅助功能（AXPress/AXValue） | 同上 | `act.ax.*` 回 `INPUT_REFUSED` + `escalation.recommended=px` |
| 输入监控（合成输入） | 同上 | `act.vision.*` 回 `INPUT_REFUSED` / 前台接管要求 |

关键事实（CU 侧实测口径）：**TCC 归属跟着启动链的 `.app`/`open` 腿走；直接 spawn 内层二进制
不继承 `.app` 的授权**。所以「谁来 spawn CU CLI」决定授权落在哪个 app 上：

- 宿主（Keel）直接 spawn → 授权落宿主进程；
- 想复用 CUA 自己的授权 → 让 `KEEL_CU_BIN` 指向一个经 LaunchServices 起的包装（代价是
  stdin/stdout 面要自己保证）。

**权限拒绝的回执**：授权缺失/被拒不是桥失败，而是执行核自己的 `ok:false`
（`E_PERMISSION_MISSING` / `E_OWNERSHIP_DENIED` / …）。本插件原样返回，`isError:true`，
`source` 不出现；**禁止**把它改成可重试，也**禁止**在未授权时重试硬闯。

## stopgate / 所有权 / 审批：三道闸都在 CU 侧

本插件**不旁路**任何闸门，也不提供「跳过审批」的开关。以下语义全部由执行核结算：

| 场景 | 执行核行为 | 模型该怎么做 |
|---|---|---|
| 全局 STOPPED | 副作用命令回 `E_STOPPED`（零注入） | 停手，别重试；观察类仍可读 |
| 前台接管 | `act.vision.*` 走 `delivery=foreground` 需先拿 Grant | 先协商；无 Grant 回 `FOREGROUND_TAKEOVER_REQUIRED` |
| 人类拒绝 | `E_OWNERSHIP_DENIED` | 停手或换路；**禁止重试硬闯** |
| MUX 宿主在场 | 副作用命令回 `E_MUX_ACTIVE` | 计划改走 mux 唯一 host |
| 预算触顶 | `E_BUDGET_EXCEEDED` | 收尾，不要靠小步重试绕过 |

**审批边界（诚实声明）**：本插件**没有**审批 UI、没有 consent 通道、也没有「本机终端 y/N」的
转发。CU 的审批决议链（`confirm_fn → CU_OWNERSHIP_CONFIRM(env) → approval_provider → 终端 y/N`）
归执行核；本插件的部署形态（非交互 stdio 子进程）里终端 y/N 不可达，缺 `approval_provider`
时前台动作按默认拒绝（fail-closed）——这是正确行为，不是 bug。

**证据链**：审计/截图/AX 工件落 CU 自己的 `runs/`。本插件不写文件、不复制证据；回执里的路径
就是真源路径。

## 安全边界：只转发闭合命令集，不开放任意 shell

本插件**不是**一个 shell，也**不是**一个通用子进程工具：

- 它只会用三种 argv 形态起 CU CLI：`[...KEEL_CU_ARGS, exec, -]`、`[...KEEL_CU_ARGS, status,
  --json]`、`[...KEEL_CU_ARGS, grant, show|requests|apps, --json]`。调用方**无法**传入额外
  argv、子命令、shell 片段或环境变量名。
- 一次 `computer_use` 只写**一条**命令对象（`command` 字段）作为一份 JSON 到 stdin，永不进行
  shell 拼接；`timeoutMs` 是桥参数，不会进入命令文档。
- 子进程环境**不是**宿主环境的拷贝：只有 `PATH/HOME/TMPDIR/LANG/LC_ALL/LC_CTYPE/TZ/USER/
  LOGNAME/SHELL` 加 `KEEL_CU_ENV_ALLOW` 里点名的变量。宿主的 `DATABASE_URL`、模型 key、隧道
  token、`KEEL_PLUGIN_ID` 等**不会**进 CU 子进程。
- 输出有界：stdout 超过 `KEEL_CU_MAX_OUTPUT_BYTES` 立即杀**进程组**并回
  `E_BRIDGE_OUTPUT_LIMIT`，不读回执。stderr 内部保留最后 4 KiB；但进入 `detail.stderr`
  （随 `structuredContent` 回到模型，**模型可见**）的只有最后 1 KiB，且 `Authorization:`、
  `Bearer …`、`token=…`、`api_key=…` 这类明显凭据形态会被换成 `[redacted]`。失败回执里的
  `detail.stdoutHead`（stdout 头部：先脱敏，再截断到最多 512 字符）也是如此。这是卫生过滤，
  不是保密承诺：CU CLI 不应把秘密写到 stderr 或 stdout。
- 调用方不能通过参数注入 `env`、`cwd`、`bin`、`args`、`shell`；出现未知参数即 `-32602`。
- 本插件不执行任意命令、不读宿主文件、不出网、不持密钥。它唯一的「执行」是让本机已有的
  CU 执行核按自己的封闭命令集动作。

## 桥自身的错误码（不是 CU 的命令面码）

只有下列失败是**本插件**产生的，且都带 `"source": "keel.computer-use-bridge"`：

| code | 含义 | retryable | disposition |
|---|---|---|---|
| `E_BRIDGE_SPAWN` | `computer_use` 的 CLI 起不来（不存在/不可执行/环境配置非法）；三个只读探针（含 `computer_capabilities`）改用 `E_CU_CLI_UNAVAILABLE` | false | `not_delivered` + `safe` |
| `E_TIMEOUT` | 超过 `timeoutMs`，**进程组**被杀 | **false** | `delivery_uncertain` + `unsafe` |
| `E_BRIDGE_OUTPUT_LIMIT` | stdout 超上限，进程组被杀、回执未读 | false | `delivery_uncertain` + `unsafe` |
| `E_BRIDGE_INVALID_OUTPUT` | stdout 不是 `ActionReply`（非法 JSON / 非对象 / 无布尔 `ok`） | false | `delivery_uncertain` + `unsafe` |
| `E_BRIDGE_EXIT` | 非零退出且没打印回执 | false | `delivery_uncertain` + `unsafe` |
| `E_BRIDGE_CANCELED` | 宿主发 `notifications/cancelled`，进程组被杀 | false | `delivery_uncertain` + `unsafe` |
| `E_BRIDGE_INTERNAL` | 桥自身未分类异常（插件缺陷，message 以 `bridge internal error:` 开头；**不要**据此去查 CLI stdout） | false | `delivery_uncertain` + `unsafe` |

只读探针另用 `E_CU_CLI_UNAVAILABLE` / `E_CU_CLI_UNSUPPORTED` / `E_CU_CLI_REFUSED` /
`E_CU_CLI_OUTPUT`（见上；`computer_capabilities` 的启动失败也归第一码），四者都是
`not_delivered` + `safe`：没有拿到本地事实，不代表动作发生过。

超时/取消/超限一律按 `delivery_uncertain` 结算：**动作可能已经投递**，所以「不安全重试」——
这与 CU 自己的红线同向（盲重放禁止、重试属于观察不属于动作）。`E_TIMEOUT` 在桥层**不是**可重试码，
即便 CU 的命令面把 `E_TIMEOUT` 列为可重试：桥层不知道执行核走到了哪一步，只能更保守。

信封形状与 `ActionReply` 对齐（`id/protocol/ok/action/message/code/retryable/disposition/detail`），
所以消费方只需要一个失败解析器；`source` 字段是区分「桥的判决」与「执行核的判决」的唯一标记。

## 宿主会先剔除的保留键（不是本插件的行为）

工具的 `arguments` 在到达本插件之前先经过宿主（`internal/plugincontext/arguments.go`）：
`request_id` / `run_id` / `session_id` / `tool_call_id` / `principal_id` / `tenant_id` /
`bot_id` / `account_id` / `caller_account_id` / `caller_bot_id` 在**任意对象深度**都会被删除。
匹配忽略大小写并抹掉 `_`/`-`/`.` 分隔符，所以 `requestId`、`request-id`、`request.id` 同样命中。
`_meta` 与任何 `keel.invocation` 形态的键会被宿主直接拒绝（调用失败），不会到达本插件。

后果：如果某条 CU 命令对象里恰好有同名字段（尤其嵌套在 `command` 里），它在到达本插件前就已
消失，本插件**不知道**也**不会补回**。本插件自己**不做**第二次清洗——宿主透传下来什么，
`command` 就原样写进 CLI 的 stdin。需要这类语义时请换不冲突的字段名（例如
`target_session_id`）并在执行核侧授权。

## 环境变量

| 变量 | 缺省 | 说明 |
|---|---|---|
| `KEEL_CU_BIN` | `fde2e-cu` | CU CLI 可执行名或绝对路径。缺省值只是**参考实现**（本插件不安装它）；未设置时首次启动失败会明确写出「KEEL_CU_BIN is unset / fde2e-cu is only the reference implementation」。任何说 `computer-adapter/0.1` 的 CLI 都可以 |
| `KEEL_CU_ARGS` | `[]` | JSON 字符串数组，追加在 `KEEL_CU_BIN` 之后、`exec -` 之前 |
| `KEEL_CU_TIMEOUT_MS` | `60000` | 每次调用的缺省预算；>300000 会被钳到 300000 |
| `KEEL_CU_MAX_OUTPUT_BYTES` | `2097152`（2 MiB） | stdout 上限；超出即杀进程组 |
| `KEEL_CU_ENV_ALLOW` | 空 | 逗号分隔的**变量名**清单，追加到 CU 子进程的环境白名单 |
| `KEEL_CU_ADAPTER` | 自动 | `desk` 显式启用 Desk adapter 身份注入；`fde2e` 强制旧核路径。缺省只按 `KEEL_CU_BIN` 的精确 basename `desk-cu` 判定；包装器必须显式设置 |
| `DESK_CU_ENDPOINT` | 由 adapter 发现 | 仅在宿主显式设置时注入；正常流程由 adapter 读 `endpoint.json` |
| `DESK_CU_TOKEN_FILE` | `<config>/fde2e-desk/cu/keel-token` | 绝对路径；文件内容只含裸 Bearer secret（不是 JSON、不是 metadata）；Keel 注入 CU 子进程 |
| `DESK_CU_TASK_ID` | 空 | 仅单任务部署的进程级默认任务身份；`command.task_id` 优先 |
| `DESK_CU_REQUEST_TIMEOUT_MS` | adapter 侧 | Desk adapter 的 HTTP 超时；Keel 原样注入 |
| `XDG_STATE_HOME` / `XDG_CONFIG_HOME` | 系统缺省 | 随 sidecar 传给 adapter，保证自定义目录下的 `endpoint.json`/token 发现一致 |

`KEEL_CU_ARGS` / `KEEL_CU_ENV_ALLOW` 解析失败不会让插件崩：协议面照常应答，每次 CU 调用回
`E_BRIDGE_SPAWN`（`computer_use`）或 `E_CU_CLI_UNAVAILABLE`（三个只读探针，含
`computer_capabilities`）并在 `detail.configurationError` 说明原因。

`plugin.yaml` 的 `entry.env` 声明五个 `KEEL_CU_*` 名字、四个 `DESK_CU_*` 合同名字和两个 XDG
发现目录（宿主按名字透传、值一律来自宿主环境）。它**不**声明 `ELECTRON_RUN_AS_NODE`：宿主不生成
该值，其余官方 sidecar 也都不声明；Node 运行时/桌面启动壳属于宿主部署面，不由本插件清单声明。
它也不声明 `DESK_CU_TOKEN`（直接 token 值）：Keel 宿主的 sidecar 环境按此清单过滤，因此生产部署
即使把名字写进 `KEEL_CU_ENV_ALLOW` 也无法把它放进来；该变量只用于脱离宿主直接启动 sidecar 的
测试。

## 手工验证（不装宿主也能跑）

用仓库自带的 fake CLI（零桌面操作）验证协议面：

```sh
cd plugins/keel.computer-use
KEEL_CU_BIN=node \
KEEL_CU_ARGS='["test/fixtures/fake-cu.mjs"]' \
KEEL_CU_ENV_ALLOW=FAKE_CU_MODE \
FAKE_CU_MODE=denied \
node sidecar.mjs <<'EOF'
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2026-11-07"}}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"ping"}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"computer_status","arguments":{}}}
{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"computer_use","arguments":{"command":{"name":"observe.capture","mode":"vision"},"timeoutMs":120000}}}
EOF
```

期望：stdout 只有 5 行 JSON-RPC 帧，stderr 一行 `ready: bin=… timeout=…`，EOF 后退出码 0。
id=4 是 CLI 自己的 status 文档；id=5 的 `structuredContent` 是 `E_PERMISSION_MISSING` 原样信封，
`source` 不出现（权限拒绝是执行核判决，不是桥失败）。

真机验证（需要已安装的 CU CLI 与屏幕录制授权）：

```sh
KEEL_CU_BIN=/path/to/fde2e-cu node sidecar.mjs <<'EOF'
{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"computer_capabilities","arguments":{}}}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"computer_use","arguments":{"command":{"name":"observe.capture","mode":"vision"}}}}
EOF
```

整套单测（全用假 CLI，零真实桌面操作）：

```sh
node --test plugins/keel.computer-use/test/*.test.mjs
```

## 无状态与内存

- 插件进程不存会话/任务状态；杀掉重启即可，执行核与 `runs/` 证据是唯一真源；
- 同时到达的多条调用在**进程内串行**（对齐执行核的机器级写锁），不做并发写；
- 一次调用的峰值内存 ≈ 子进程 stdout（≤ `KEEL_CU_MAX_OUTPUT_BYTES`）+ 4 KiB stderr，
  不整库加载、不缓存历史回执；
- stdin EOF → 给在途调用一个有界宽限 → 杀进程组 → 退出 0；`close` 通知 → 先杀在途 CU 进程组
  → 退出 0（不依赖宿主兜底；detached 子进程不在宿主的进程组里）。

## 已知边界

- 不代管 CU 的安装/升级/授权，不保证版本兼容：版本不一致由执行核自己报回执；
- 不提供 `batch_run` 之外的编排/重试/轮询：一次调用一条命令，批量语义属执行核；
- 不做图像转码/落盘：截图路径由执行核给，本插件原样转述；
- 返回的是「执行核说了什么」，不是「动作真的生效了」——生效判定看 `verified`/`effect`；
- `permissions.fs: ["plugin-data"]` 是声明式边界：只声明插件自己的数据目录（本插件实际不写
  文件、不读宿主文件）；运行时不代理 sidecar 的子进程，隔离靠本插件只起闭合 argv 的 CU CLI
  加上子进程环境白名单。
