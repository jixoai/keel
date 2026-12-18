# captain-orchestration

## ADDED Requirements

### Requirement: 自由 Team 中成员 Bot 对 Captain 工具化

TeamBot MUST 保留至少一个 captain；除 captain 外的成员 MUST 可自由增加、移除、替换，且 MUST 以统一工具形式暴露给 captain（名称、描述、参数 schema、结构化结果/错误/用量、可停止）。Roster MUST 仍只引用 Bot：裸模型必须先包装为 Bot 才能进入 roster，以保留 Account ∩ Harness 权限、审计与取消语义；MUST NOT 存在绕过 Account ∩ Harness 的裸模型执行路径。Captain MUST 只负责编排：理解目标、路由、调用工具/成员、验证、停止与汇总。

若 TeamBot 有多个 captain，启动 MUST 按 roster 顺序选择第一个作为活动 captain，其余 captain 作为普通成员工具服务，并在 session/trace 记录活动 captain。

#### Scenario: 自由增删成员

- **GIVEN** 一个已有 captain 与两个成员 Bot 的 TeamBot
- **WHEN** 用户移除一个成员并加入另一个模型包装的 Bot
- **THEN** 新 Team 版本保留 captain 且工具清单更新
- **AND** Captain 可直接调用新工具，无需改变 Captain 模型

#### Scenario: Captain 委派推理

- **GIVEN** Captain 为 no-thinking 文本 Bot，Team 中有一个 thinking 文本成员 Bot
- **WHEN** 任务需要复杂拆解
- **THEN** Captain 调用该成员工具并把结果用于编排
- **AND** 成员调用受其自身 Account ∩ Harness 权限约束

#### Scenario: 裸模型不入 roster

- **WHEN** 试图把未包装为 Bot 的裸模型加入 TeamBot roster
- **THEN** 请求被拒绝并提示先创建/包装 Bot
- **AND** 不产生绕过权限模型的执行路径

### Requirement: Captain 必须为文本 Bot 并复用既有 no-thinking 能力

首期 Captain MUST 为文本模型 Bot（`modelKind=text`），不得为 realtime 模型；MUST 复用现有 `Bot.DefaultReasoning` 与输入 `reasoningLevel`（不改 `ModelRef`）。Captain 默认模板 MUST 配置 no-thinking（`defaultReasoning=off`），用户可显式覆盖；若配置了 `off` 而默认模型不支持该档位，启动前 MUST 返回可读配置错误且不创建半启动会话。realtime 模型仅作为可选语音 surface，不担任 Captain。

#### Scenario: no-thinking 文本 Captain

- **GIVEN** Captain Bot 配置 `modelKind=text` 与 `defaultReasoning=off`
- **WHEN** 启动 Team 任务
- **THEN** 模型请求不启用 thinking 推理，且 run summary 记录 `reasoningLevel=off`
- **AND** Captain 通过工具调用完成编排

#### Scenario: 不支持 off 的模型

- **WHEN** Captain 配置的默认模型不支持 off reasoningLevel
- **THEN** 启动前返回明确配置错误
- **AND** 不创建半启动的会话

#### Scenario: realtime 不作 Captain

- **WHEN** 配置 realtime 模型为 Captain
- **THEN** 启动前被拒绝并提示 Captain 必须为文本模型
- **AND** realtime 仍可作为可选独立语音 surface

### Requirement: Decision/Jev 仅作能力工具

Decision 模型 MUST 通过 decision 能力端点作为工具被 Captain 调用（如图像框选/分类）；MUST NOT 将 decision 模型列为会话模型、Captain 或 Team 会话主体。工具调用 MUST 返回结构化 bbox/分类结果并在不可用时给出可读错误。

#### Scenario: Jev 返回目标框

- **GIVEN** Captain 调用 Jev/decision 工具并传入图像引用
- **WHEN** 模型返回目标框
- **THEN** 工具返回结构化 bbox/分类与置信度
- **AND** decision 模型不出现在会话模型选择器

### Requirement: Keel 提供视觉 grounding 工具

Keel SHOULD 提供模型可调用的视觉 grounding 工具：输入 Desk `observe` 返回的帧/图像引用与问题，调用配置的视觉 Provider（视觉大模型/Jev decision/后续本地小视觉模型），返回结构化归一化 bbox/动作；Desk 只接收该结果做坐标换算、执行与验证。Provider 调用 MUST 不把整图 base64 进内存，MUST 走有界引用/流式路径。

#### Scenario: 视觉 Provider 返回 bbox 后 Desk 执行

- **GIVEN** Captain 已从 Desk observe 获取当前帧引用
- **WHEN** Captain 调用视觉 grounding 工具询问“发送按钮在哪”
- **THEN** 工具调用配置的视觉 Provider 并返回归一化 bbox/动作
- **AND** Captain 可将结果传给 Desk act，由 Desk 换算坐标、执行并验证

### Requirement: Captain 消费 Desk 接管/停止事件

Captain/Team 集成 MUST 订阅 Desk 本地 CU API 的 `user_takeover` 与 `stop` 事件。收到事件后 MUST 立即取消当前 Captain/Team 动作与后续重试，标记任务为已停止，并返回可读结果；MUST NOT 在用户接管后继续规划或注入输入。

#### Scenario: 用户接管当前应用

- **GIVEN** Captain 正在通过 Desk 执行任务
- **WHEN** 用户接管当前应用
- **THEN** Keel 取消当前动作/成员调用并返回已停止结果
- **AND** 不继续调用 Desk act
