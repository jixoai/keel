# Design: keel-cu-ownerbot-team

## Context

Keel 已有能力与本 change 的真实落点（复核修正）：

- **Owner Bot 已存在**：`cmd/keel/owner_bot.go` 在 boot 幂等 seed；`openspec/specs/owner-bot/spec.md` 约束 local-only 零配置占位模型与 required-auth 延迟创建；`identity-access` 约束 First boot provisions an Owner Bot 与模型可调用的 `owner` 工具闭合动作集。本 change 不新建第二套 OwnerBot capability，而是扩展它。
- **Bot 思考档已存在**：`internal/botteam/botteam.go` 有 `Bot.DefaultReasoning`；`internal/servicehost/binding.go`/`internal/agent/binding.go` 把它绑定到 attempt；输入 selection 有 `reasoningLevel`；`internal/modelcfg/factory.go` 映射 `off` patch。`ModelRef` 只有 providerId/modelId 是既成事实，不应在本 change 改动。
- **TeamBot/captain 已存在**：`internal/botteam/team_bot.go` 的 roster 是 `BotID + Role(captain|member)`，至少一个 captain；成员按自身 Account ∩ Harness 执行。裸模型没有权限主体，必须包装为 Bot 后进入 roster。
- **CU 工具面已存在**：官方 `keel.computer-use` sidecar 暴露 `computer_use`/`computer_capabilities`/`computer_status`/`computer_grant`，按 `computer-adapter/0.1` 调用本机 CU CLI（参考 `fde2e-cu`）；插件只是搬运工，执行核负责 ok/verified/effect/stop/evidence。本 change 让 Desk 成为该 contract 的执行核，不新建第二条工具桥。
- **Speech 工具已存在**：`internal/mediaadapter/speech_tools.go` 的 `speech_tts`/`speech_stt` 与 `docs/realtime-provider-setup.md` 的 `/v1/media/audio/*` 路由已实现；本 change 增加本地小模型后端，不新增第二套语音工具。
- **Realtime 是独立 surface**：`docs/realtime-provider-setup.md` 明确 `/v1/realtime` 双向语音与普通 agent loop 不同；首期 Captain 必须是文本模型，realtime 只可选。
- 首期 Keel 与 Desk 同机 Windows 11；Desk `jixoai/desk#5` 提供本地 CU API 与 App Profile；Keel `jixoai/keel#483` 为本记录。

## 架构

```text
Owner（用户）
   │ 首次/变更配置
   ▼
Owner Bot（已有 seed；默认 Harness 排除 CU 执行工具；文本模型基线）
   ├─ owner.configure_cu（闭合动作，需 cu.configure 等权限）
   ├─ 自动初始化/更新：Provider、模型工具、TeamBot/Roster/Captain、本地 ASR/TTS
   ├─ 通过 Desk 本地 API 初始化/更新 App Profile 默认项（带版本/幂等/补偿）
   └─ 幂等、审计、可回滚；不打印凭据
   │
   ▼
TeamBot（Mission + Roster：至少 1 个 Captain + 自由 Bot 成员/工具）
   │ start（现有 /v1/team-bots/{id}/start）
   ▼
Captain（首期必须是文本 Bot；默认可用 no-thinking：modelKind=text + defaultReasoning=off）
   ├─ 只做编排：理解任务 → 路由 → 调用工具/成员 → 验证 → 停止/汇总
   ├─ 工具 1：非 Captain Bot 成员（统一工具化；按各自 Account ∩ Harness 权限执行）
   ├─ 工具 2：decision/Jev 端点（给图返回 bbox/分类）
   ├─ 工具 3：现有 keel.computer-use 单一工具面 → Desk 执行核（observe/act/profile）
   ├─ 事件：订阅 Desk user_takeover/stop → 取消 Captain/Team 动作
   └─ 语音可选：本地 ASR 前置（语音→文本）/ 本地 TTS 后置（文本→语音），复用 speech_tts/speech_stt
```

## 决策

### D1. 扩展现有 Owner Bot，不新建双源

- 保留 `owner-bot`/`identity-access` 现有 seed/reconcile/operator-created 不覆盖/无完整模型延迟创建语义；本地零配置 `fake/fake` 占位只证明可见性，**不能用于 CU 自动配置初始化**，需等真实文本模型 reconcile。
- Owner Bot MUST 使用文本模型（`modelKind: text`），可配置 `defaultReasoning=off`；它是 Team/自动配置的基线。
- 新增 `owner` 工具闭合动作 `configure_cu`（加入 `toolsurface.OwnerActions` 与 permission registry，如 `cu.configure`）；范围 = **Keel + Desk 全量**：模型 Provider/工具、TeamBot/Roster/Captain、本地 ASR/TTS、通过 Desk API 初始化/更新 App Profile 默认项。既有 `create_bot/update_bot/create_team/...` 动作与权限规则不变。
- Owner Bot 默认 Harness MUST 排除 CU 执行工具（`computer_use` 等），只做配置；不能因安装 `keel.computer-use` 自动获得执行权。
- 跨服务初始化：每步带幂等键与期望版本（乐观并发）；Desk 不可用时返回可读状态（不伪成功）；失败按补偿顺序回滚（先逐条恢复 Desk Profile 被改动条目到 previous revision 内容（作为新 revision/version 写入，不覆盖并发修改），再回滚 Keel 配置）；审计记录每步 before/after/actor；测试覆盖 Desk 中途不可用、版本冲突、重复执行。

### D2. 自由 Team 且成员 Bot 工具化

- TeamBot 保留至少一个 captain；除 captain 外的 **Bot** 成员可自由增删/替换；Roster 仍只引用 Bot（裸模型先包装成 Bot，保留 Account ∩ Harness 权限与审计）；不引入绕过权限模型的裸模型执行路径。
- 非 captain Bot 成员 MUST 以统一工具形式暴露给 Captain：名称、描述、参数 schema、结构化结果/错误/用量、可停止；成员调用仍按自身 Account ∩ Harness 权限执行。
- Captain 只负责编排（路由、调用、验证、停止、汇总）；重推理可委托 thinking 文本成员/工具。
- 多 captain 语义：保留现有“至少一个 captain”schema，但 Team 启动 MUST 明确活动 captain（多个 captain 时按 roster 顺序选择第一个作为活动 captain，其余 captain 仅作为普通成员工具，并在 session/trace 记录）。

### D3. Captain 文本模型与 no-thinking

- 复用现有 `Bot.DefaultReasoning` 与输入 `reasoningLevel`，**不改 `ModelRef`**；不重复实现已有思考档解析。
- Captain 默认配置为低延迟文本 Bot：`modelKind=text`、`defaultReasoning=off`（若模型声明支持 off）；用户可在 Bot 配置中改模型/档位。
- 启动前 MUST 校验 Captain 默认模型支持 `off`；不支持时返回可读配置错误，不创建半启动会话。
- 首期 Captain 必须是文本模型；默认模板 MUST 配置 no-thinking（`defaultReasoning=off`），用户可显式覆盖；realtime 模型不能担任 Captain，只作为可选语音 surface。若未来要 realtime Captain，另立 change 做 realtime↔agent loop/停止桥。

### D4. Decision/Jev 只做能力工具

- Jev/decision 模型继续走能力端点（`/v1/decisions/ask`、`/v1/media/decision`），作为 Captain 可调用的 box/分类工具；MUST NOT 进入会话 picker、不作为 Captain。
- 工具参数/响应结构化（图像引用/区域、bbox/分类、置信度），不把整图 base64 进内存；沿用 Keel 流式/有界纪律。

### D5. Desk CU 执行核复用现有 `keel.computer-use`

- Desk 提供 `computer-adapter/0.1` 兼容的本地 CLI/适配器（内部调用 Desk 本地 CU API），由现有 `keel.computer-use` sidecar 唯一暴露；Captain 只看到一套 `computer_use` 工具面，不新增第二个 Desk 工具桥。
- 旧参考执行核 `fde2e-cu` 保留迁移/回滚说明：通过 `KEEL_CU_BIN/KEEL_CU_ARGS` 切换；迁移验证失败可切回；插件自身不打包执行核。
- Captain/事件桥订阅 Desk `user_takeover`/`stop`；收到后取消当前 Captain/Team 动作并返回可读停止结果。
- 共享 CU contract（Desk↔Keel）在实现前冻结：端点、JSON schema、配对 token、错误码、事件、版本、幂等键、截图传输。
- Captain/工具层提供视觉 grounding 工具：输入 Desk 帧/图像引用与问题，调用配置的视觉 Provider（视觉大模型/Jev/本地小视觉模型）返回归一化 bbox/动作；输出进入 Desk `act` 做坐标换算与验证。
- Keel 负责配对 token 客户端：同机配对获取/安全存储/轮换/撤销，并在启动 Desk adapter 时注入；兼容 Desk tasks 2.5 `computer-adapter/0.1`。

### D6. 语音复用现有 speech 工具/路由

- 本地 ASR/TTS 基线放在 Keel 语音适配层：在现有 `speech_tts` / `speech_stt` 与 `/v1/media/audio/*` 路由上增加本地小模型后端（部署配置选择 backend/model），不新增第二套语音工具名。
- 文本 Captain 的语音路径：本地 ASR 转文本 → Captain（文本）→ 文本回复 → 本地 TTS；未配置/不可用时返回可读错误并保留文本路径。
- Realtime 模型可选启用，遵守现有独立 `/v1/realtime` surface；不成为语音或 Captain 的强制依赖，Captain 仍为文本模型。

### D7. 首期 Windows 11 联调

- OwnerBot 自动初始化后启动 Team：文本 Captain（可 no-thinking）调用 Desk `computer_use`（经现有插件）与成员 Bot 工具完成真实任务。
- 语音路径（本地 ASR → Captain → 本地 TTS）实机走查；回收进程/端口。
- 证据脚本生成并绑定 commit；覆盖失败/权限/回滚负向断言。

## 风险与开放项

- **OwnerBot 权限与配置面**：新增 `configure_cu` 权限 key、Desk API 配对 token 归属、跨进程回滚；需在 access registry 与安全红队覆盖。
- **Team member toolification**：成员工具化的并发/取消/用量/权限隔离需与现有 BotSession 协作；不绕过 Account ∩ Harness。
- **Desk contract**：依赖 `jixoai/desk#5` 的契约冻结（Desk tasks 0.5）；冻结前不开始 Keel 4.x 实现。
- **realtime**：首期不接 realtime 当 Captain；如启用需遵守同一工具/停止契约或另立 change。
- **实施前待定**：`configure_cu` 请求 schema、本地 ASR/TTS 具体模型与部署方式、OwnerBot 首次初始化交互面（Web/TUI/CLI）。

## 验收

- 规格/测试覆盖 OwnerBot 扩展自动初始化幂等/审计/回滚（含 Desk 不可用/版本冲突）、OwnerBot 排除 CU 工具、现有 Owner Bot seed/reasoningLevel 不回归、Team 自由增删与成员 Bot 工具化、Captain no-thinking/文本约束、本地 ASR/TTS 复用 speech 工具、realtime 可选、decision 工具、Desk 事件消费与联合 E2E。
- 独立子代理三轴复核（A 权限/凭据与工具边界、B 团队/会话/工具调用链路、C Windows 11 + Desk 实机走查）P0/P1 清零后归档。
