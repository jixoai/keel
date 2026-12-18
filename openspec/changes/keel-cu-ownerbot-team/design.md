# Design: keel-cu-ownerbot-team

## Context

- `internal/botteam/botteam.go`：Bot = Profile + ModelKind（`text|image|decision|realtime`）+ DefaultModel（`providerId + modelId`）+ Harness。`ModelRef` 不含 reasoningLevel。
- `internal/botteam/team_bot.go`：TeamBot = Mission + Roster，roster 至少一个 `captain`；其余为 `member`。
- `internal/modelcfg/types.go`：统一 reasoningLevel 词汇 `off|minimal|low|medium|high|xhigh|max`；`internal/modelcfg/factory.go` 按模型 patch 映射。
- `docs/realtime-provider-setup.md`：realtime 是独立 `/v1/realtime` 双向语音 surface；不是普通 chat turn，也不是队长或文本对话的必要条件。
- `internal/modelcfg/resolver.go`：decision 模型是能力端点（`/v1/decisions/ask`、`/v1/media/decision`），不是会话模型。
- Desk 侧：`jixoai/desk#5`，提供本地 CU observe/act/App Profile API；Desk 执行，Keel 编排。

## 架构

```text
Owner（用户）
   │ 首次/变更配置
   ▼
OwnerBot（文本模型基线）
   ├─ 自动初始化/更新：Provider、模型工具、本地 ASR/TTS、TeamBot/Roster/Captain、Desk App Profile
   └─ 幂等、审计、可回滚；不打印凭据
   │
   ▼
TeamBot（Mission + Roster：1 个 Captain + 自由成员/模型）
   │ start（现有 /v1/team-bots/{id}/start）
   ▼
Captain（模型可配置；默认 no-thinking 文本，固定 reasoningLevel=off）
   ├─ 只做编排：理解任务 → 路由 → 调用工具/成员 → 验证 → 停止/汇总
   ├─ 工具 1：成员 Bot/模型（自由编队，统一工具调用结果）
   ├─ 工具 2：decision/Jev 端点（给图返回 bbox/分类）
   ├─ 工具 3：Desk 本地 CU API（observe/act/profile；像素+语义视觉）
   └─ 语音可选：ASR 前置（语音 → 文本） / TTS 后置（文本 → 语音）；realtime 模型可选
```

## 决策

### D1. OwnerBot 是文本模型基线

- OwnerBot MUST 由文本模型（可 no-thinking 或低 reasoning）驱动，是 Team 运行前的基础能力。
- Owner 2026-12-18 确认自动初始化范围为 **Keel + Desk 全量**：模型 Provider/API key 引用与模型工具、本地 ASR/TTS、TeamBot/Roster/Captain，以及通过 Desk API 初始化/更新 Desk App Profile 默认项。
- 初始化必须幂等、可重复执行、有版本/差异/审计，可回滚；凭据只引用安全存储，不落日志/响应明文。
- OwnerBot 自身不执行 CU 动作，只配置、校验并把配置结果交给 Team/Captain。

### D2. 自由 Team，除 Captain 外全部工具化

- TeamBot 保留“至少一个 captain”约束；其余成员/模型可由用户自由增删、替换。
- 除 captain 外的所有成员/模型 MUST 以统一工具形式暴露给 captain（名称、描述、参数 schema、调用结果/错误/用量）；成员 Bot 仍按自身 Account ∩ Harness 权限执行。
- Captain 只负责编排；不要求它承担全部推理，复杂任务可调用 thinking 文本成员/工具。
- 工具调用与成员会话均可追踪、可停止；失败返回结构化错误而不是静默吞掉。

### D3. Captain 模型可配置，语音形态无差异

- Captain 默认采用低延迟 **no-thinking 文本模型**（`reasoningLevel=off`），作为快速调度/编排；用户可改配置换模型。
- 为固定 no-thinking，Bot/Team/Turn 配置 MUST 能绑定 `reasoningLevel`（补齐 `ModelRef` 只有 provider/model 的缺口）；解析后为模型请求 patch `thinking/off` 等能力，不支持 off 的模型给出可读配置错误。
- 文本队长的语音体验由本地小模型封装：前置本地 ASR（音频→文本）与后置本地 TTS（文本→音频）；Owner 2026-12-18 确认该基线放在 **Keel 语音适配层**，无需 realtime 模型即可获得低延迟语音。
- Realtime 模型作为可选 Provider；如启用，仍遵守同一 Captain 工具/编排契约，不成为语音或队长的强依赖。

### D4. Decision 模型只做能力工具

- Jev/decision 模型（`/v1/decisions/ask`、`/v1/media/decision`）作为 captain 可调用的 box/分类工具，不进入会话模型列表、不作为 captain。
- 工具调用参数/响应结构化（图像引用/区域、bbox/分类、置信度），不把图片整块 base64 进内存；沿用 Keel 流式/有界纪律。

### D5. Desk 工具桥

- Captain/工具层通过 Desk 本地 AI-native API 调用 observe/act/profile；Desk 负责屏幕像素/视觉、坐标换算、键鼠/宏、UIA/CDP 与动作验证。
- Keel 不重新实现屏幕采集/输入；App Profile 具体内容由 Desk 拥有，OwnerBot 只做初始化/更新调用。

## 风险与开放项

- **Realtime 桥**：现有 `/v1/realtime` 是独立语音 surface，不是 agent loop；如果后续让 realtime 模型直接当队长，需要另立 change 补 realtime↔工具/会话桥，本期不阻塞。
- **reasoningLevel 绑定**：需在不破坏既有 `ModelRef`/API 的前提下增加可选字段或策略；保持旧数据可读。
- **工具化边界**：成员会话权限与工具权限隔离（Account ∩ Harness）不得因工具化绕过。
- **OwnerBot 自动配置**：必须只操作被授权配置，不能读取/回显凭据；初始化冲突需可回滚。
- **实施前待定**：本地 ASR/TTS 具体模型与部署方式、OwnerBot 首次初始化交互面（Web/TUI/CLI）、成员工具统一 schema 的最终形状。

## 验收

- 规格/测试覆盖 OwnerBot 自动初始化幂等与审计、Team 自由增删与工具化、Captain no-thinking 固定、本地 ASR/TTS 管线、realtime 可选、decision 工具调用、Desk 工具桥。
- 独立子代理三轴复核（A 权限/凭据与工具边界、B 团队/会话/工具调用链路、C Windows 11 + Desk 实机走查）P0/P1 清零后归档。
