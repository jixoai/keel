# captain-orchestration

## ADDED Requirements

### Requirement: 自由 Team 且成员/模型对 Captain 工具化

TeamBot MUST 保留至少一个 captain；除 captain 外的成员/模型 MUST 可自由增加、移除、替换，并 MUST 以统一工具形式暴露给 captain（名称、描述、参数 schema、结构化结果/错误/用量）。成员仍 MUST 按自身 Account ∩ Harness 权限执行。Captain MUST 只负责编排：理解目标、路由、调用工具/成员、验证、停止与汇总。

#### Scenario: 自由增删成员

- **GIVEN** 一个已有 captain 与两个成员的 TeamBot
- **WHEN** 用户移除一个成员并加入一个新模型工具
- **THEN** 新 Team 版本保留 captain 且工具清单更新
- **AND** Captain 可直接调用新工具，无需改变 Captain 模型

#### Scenario: Captain 委派推理

- **GIVEN** Captain 为 no-thinking 文本模型，Team 中有一个 thinking 文本成员
- **WHEN** 任务需要复杂拆解
- **THEN** Captain 调用该成员工具并把结果用于编排
- **AND** 成员调用受其自身权限约束

### Requirement: Captain 模型可配置且支持 no-thinking 文本

Captain 的模型 MUST 可配置；MUST 支持绑定 `reasoningLevel=off` 的 no-thinking 文本模型并固定到请求。模型不支持 off 时 MUST 在启动前返回可读配置错误。语音能力 MUST NOT 要求 Captain 必须是 realtime 模型。

#### Scenario: no-thinking 文本 Captain

- **GIVEN** Captain Bot 配置文本模型与 `reasoningLevel=off`
- **WHEN** 启动 Team 任务
- **THEN** 模型请求不启用 thinking 推理
- **AND** Captain 通过工具调用完成编排

#### Scenario: 不支持的模型

- **WHEN** Captain 配置的模型不支持 off reasoningLevel
- **THEN** 启动前返回明确配置错误
- **AND** 不创建半启动的会话

### Requirement: Decision/Jev 仅作能力工具

Decision 模型 MUST 通过 decision 能力端点作为工具被 Captain 调用（如图像框选/分类）；MUST NOT 将 decision 模型列为会话模型、Captain 或 Team 会话主体。工具调用 MUST 返回结构化 bbox/分类结果并在不可用时给出可读错误。

#### Scenario: Jev 返回目标框

- **GIVEN** Captain 调用 Jev/decision 工具并传入图像引用
- **WHEN** 模型返回目标框
- **THEN** 工具返回结构化 bbox/分类与置信度
- **AND** decision 模型不出现在会话模型选择器
