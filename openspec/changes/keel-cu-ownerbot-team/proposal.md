# Keel CU OwnerBot / 自由 Team / 队长编排（keel-cu-ownerbot-team）

## Why

Owner 2026-12-18 明确 CU 协作方向：Desk 作为观测/执行底座，Keel 作为大脑与编排层；Keel 允许完全自由调整 Team，除队长外其他模型都作为工具被队长使用；队长只负责编排；需要一个文本模型作为 OwnerBot，为用户做自动化配置初始化；队长模型不绑死 realtime，no-thinking 文本队长也可通过前置本地 ASR + 后置本地 TTS 获得低延迟语音体验。

当前 Keel 已有 Bot/TeamBot（Mission + Roster，至少一个 captain）、Provider/模型目录、统一 reasoningLevel（含 off）、realtime 语音桥与 decision 模型端点，但还缺：

- OwnerBot 这一定位与自动初始化配置的文本模型基线；
- 非队长成员/模型统一“工具化”给队长调用的契约；
- 队长 no-thinking 级别固定（`ModelRef` 只有 providerId+modelId，无 reasoningLevel）；
- 文本队长的本地 ASR/TTS 语音封装与可选 realtime Provider 的统一关系。

本 change 记录 `jixoai/keel#483`；Desk 侧配套：`jixoai/desk#5`。

## What Changes

- 新增 **OwnerBot**：文本模型驱动的配置初始化者，为用户自动完成模型 Provider/工具、TeamBot/队长/成员、本地 ASR/TTS 与 Desk App Profile 的初始配置与更新；幂等、可审计、不泄漏凭据。
- 明确 **自由 Team + 工具化**：TeamBot 仍要求有且至少一个 captain；除 captain 外的成员/模型自由增删调整，统一作为 captain 可调用的工具；captain 只做编排（路由、调用、验证、停止、汇总）。
- **Captain 模型可配置**：默认采用低延迟 no-thinking 文本模型并固定 `reasoningLevel=off`；文本队长通过本地 ASR 前置 + 本地 TTS 后置获得语音能力；realtime 模型可选，不作为队长或语音的强制依赖。
- **决策模型只作工具**：Jev/decision 模型作为 bbox/分类能力端点被 captain 调用；不作为会话主体或 captain。
- 提供与 Desk 本地 CU API 的工具桥：captain/工具调用 Desk 的 observe/act/profile。

## Capabilities

### New Capabilities

- `ownerbot`：文本模型 OwnerBot 的基线、自动配置初始化、幂等/审计/回滚。
- `captain-orchestration`：自由 Team、成员/模型工具化、队长模型选择与 no-thinking 固定、决策模型工具化。
- `voice-io`：文本队长 + 本地 ASR/TTS 语音输入输出封装；realtime 模型可选且遵守同一队长契约。

### Modified Capabilities

无强制修改既有规格；`realtime-provider` 保持独立 surface，不变为队长必需依赖。

## Impact

- 影响代码：`internal/botteam`（OwnerBot/工具化/队长模型策略）、`internal/modelcfg`（reasoningLevel 固定与兼容）、`internal/harnessapi`/`internal/httpapi`（OwnerBot 配置 API、团队启动）、`cmd/keel`（CLI/Team/配置命令）、`web`（OwnerBot/Team 配置入口）、`docs/`。
- 新接口：OwnerBot 配置初始化 API/工具；团队成员工具描述与调用结果；本地 ASR/TTS 输入输出管线。
- 兼容性：现有 TeamBot roster/captain 与 Bot/Session 模型不破坏；realtime 与 decision 端点保持现有路由语义。
- 依赖：Desk `jixoai/desk#5` 提供本地 CU observe/act/App Profile API；首期目标 Windows 11，由 Desk 执行、Keel 编排。
- 非目标：不强制 realtime 模型；不把 decision 模型当会话/队长；不硬编码固定 Team；不实现 OCR。
