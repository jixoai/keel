# Keel CU OwnerBot / 自由 Team / 队长编排（keel-cu-ownerbot-team）

## Why

Owner 2026-12-18 明确 CU 协作方向：Desk 作为观测/执行底座，Keel 作为大脑与编排层；Keel 允许完全自由调整 Team，除队长外其他模型都作为工具被队长使用；队长只负责编排；需要一个文本模型作为 OwnerBot，为用户做自动化配置初始化；队长模型不绑死 realtime，no-thinking 文本队长可通过前置本地 ASR + 后置本地 TTS 获得低延迟语音体验。

复核现有代码与 spec 后确认，Keel **已有**以下基础，本 change 只做扩展而非重造：

- 已 boot 幂等 seed 的 **Owner Bot**（`cmd/keel/owner_bot.go`、`openspec/specs/owner-bot/spec.md`、`identity-access` 的 First boot provisions an Owner Bot / Owner Bot has a model-callable roster path）；
- **Bot `defaultReasoning`** 与输入覆盖（`internal/botteam/botteam.go` 的 `DefaultReasoning`、`identity-access` 的思考档规格、`modelcfg` 的 `reasoningLevel: off` 映射）；
- TeamBot Mission/Roster/captain 与成员按自身 Account ∩ Harness 执行（`internal/botteam/team_bot.go`、`identity-access`）；
- 官方 **`keel.computer-use`** sidecar 工具面（`computer-adapter/0.1` CLI，`computer-use-plugin` spec）；
- 现有 **`speech_tts` / `speech_stt`** 工具与 `/v1/media/audio/*` 路由（`internal/mediaadapter/speech_tools.go`）。

真正缺口是：

- Owner Bot 尚未具备面向 CU 工作区的**自动配置初始化**动作/权限边界（扩展 Keel 模型/工具/Team/本地 ASR-TTS，并通过 Desk API 初始化 App Profile）；
- 除 Captain 外的成员 Bot/模型尚未统一作为 Captain 可调用工具的编排契约；
- Desk 尚未作为 `keel.computer-use` 的 `computer-adapter/0.1` 执行核接入（避免出现第二条 CU 工具桥）；
- 本地 ASR/TTS 尚未作为现有 speech 工具的本地后端接入；realtime 仅是可选 surface，不担任 Captain。

本 change 记录 `jixoai/keel#483`；Desk 侧配套：`jixoai/desk#5`。

## What Changes

- **扩展现有 Owner Bot**：文本模型基线；为 CU 工作区提供自动配置初始化（新增 `owner.configure_cu` 闭合动作并登记 permission registry），范围 = Keel + Desk 全量（Provider/模型工具、TeamBot/Roster/Captain、本地 ASR/TTS、通过 Desk API 初始化/更新 App Profile 默认项）。保留现有 seed/幂等/不覆盖 operator-created Owner Bot/无模型延迟创建语义；Owner Bot 默认 Harness 排除 CU 执行工具。
- **自由 Team + 成员工具化**：TeamBot 保留至少一个 Captain；除 Captain 外成员/模型自由增删，Roster 仍只引用 Bot（裸模型必须先包装为 Bot 以保留 Account ∩ Harness 权限），非 Captain Bot 统一作为 Captain 可调用工具；Captain 只做编排，重推理可调用 thinking 成员/工具。
- **Captain 模型**：复用现有 Bot `defaultReasoning` 与 `reasoningLevel: off`；Captain 默认配置低延迟 no-thinking 文本模型（`modelKind: text` + `defaultReasoning: off`），可在 Bot 层配置；模型不支持 off 时启动前可读拒绝；首期 Captain 必须是文本模型，realtime 仅可选语音 surface，不担任 Captain。
- **复用 `keel.computer-use`**：Desk 作为唯一 CU 执行核，通过 `computer-adapter/0.1` CLI/适配器接入现有 sidecar；Captain 只看到一套 `computer_use` 工具面；不新增第二条 Desk 工具桥；旧 `fde2e-cu` 迁移/回滚策略写清。
- **语音**：在现有 `speech_tts` / `speech_stt` 与音频路由上增加**本地小模型后端**（Keel 语音适配层），为文本 Captain 提供前置 ASR + 后置 TTS；不新增第二套语音工具。
- **事件联动**：Captain 订阅 Desk 的 `user_takeover` / `stop` 事件，收到后取消当前 Captain/Team 动作并返回可读停止结果；对破坏性动作不盲目重试。

## Capabilities

### New Capabilities

- `captain-orchestration`：自由 Team 中非 Captain Bot 的 Captain 工具化、Captain 文本/no-thinking 策略、decision 工具化、Desk 事件消费与多 Captain 明确语义。
- `voice-io`：文本 Captain 的本地 ASR/TTS 语音封装，复用现有 speech 工具/路由；realtime 可选且不作 Captain。

### Modified Capabilities

- `owner-bot`：扩展现有 seeded Owner Bot 为 CU 配置初始化者；保持现有本地桌面/required-auth seed 语义；排除 CU 执行工具。
- `identity-access`：扩展 Owner Bot `owner` 工具闭合动作集（新增 `configure_cu`）及权限；明确 TeamBot 成员 Bot 对 Captain 的工具化契约与权限隔离。
- `tool-surface`：`owner` 工具 action enum/描述包含 `configure_cu`；不新增内建工具名，CU 仍走 `keel.computer-use` 单一工具面。
- `computer-use-plugin`：Desk 作为 `computer-adapter/0.1` 执行核接入现有 sidecar；不建立第二条 CU 工具桥；说明旧参考执行核迁移/回滚。

## Impact

- 影响代码：`cmd/keel/owner_tool.go`（新增 configure_cu 动作）、`cmd/keel/owner_bot.go`（Harness 排除 CU 工具/文本模型基线）、`internal/toolsurface/owner.go`、`internal/botteam`（TeamBot/Roster 校验/工具化）、`internal/modelcfg`（复用 reasoningLevel，不改 ModelRef 既有 API）、`internal/mediaadapter`（本地 ASR/TTS 后端）、`internal/httpapi`/`cmd/keel`（Desk 配置 API 调用/事件订阅）、`plugins/keel.computer-use`（Desk adapter 配置/文档）、`web`/CLI（OwnerBot 入口）、`docs/`。
- 跨仓契约：与 Desk `jixoai/desk#5` 共享 CU contract（端点、schema、配对 token、错误码、事件、版本、幂等键、截图传输）；Keel 与 Desk 首期同机 Windows 11。
- 兼容性：不破坏既有 Owner Bot seed/reconcile、owner 现有动作、Bot defaultReasoning/输入覆盖、TeamBot roster/captain、computer-use sidecar 工具名与 speech 工具名；realtime 路由保持现有独立 surface。
- 依赖：Desk `jixoai/desk#5` 提供本地 CU API 与 App Profile；Keel 侧实现依赖 Desk contract 冻结（Desk tasks 0.5）。
- 非目标：不重造 Owner Bot/reasoningLevel/computer-use sidecar/speech 工具；不强制 realtime 模型；不把 decision 模型当会话/队长；不实现 OCR；首期不提供远程 Keel→Desk 桥。
