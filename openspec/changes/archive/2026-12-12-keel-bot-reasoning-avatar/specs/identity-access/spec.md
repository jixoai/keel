# Spec delta: identity-access（keel-bot-reasoning-avatar）

## ADDED Requirements

### Requirement: Bot 的默认思考档是可写的身份事实

Bot MUST 携带可选的 `defaultReasoning`：统一思考档词汇
（`off|minimal|low|medium|high|xhigh|max`）之一；空值表示未设置。
`PATCH /v1/bots/{id}` MUST 接受并持久化该字段：字段缺席或 `null` 表示「不变」，
显式空字符串 `""` 表示清除。
`GET /v1/bots/{id}` 与列表 MUST 投影它。只携带 `defaultModel` 的 `PATCH` MUST NOT 清空
已存思考档。写入 MUST 拒绝词汇外的取值；当 Bot 的默认模型在当前模型目录中可解析时，取值
MUST 同时属于该模型声明的 `options.reasoningLevel.values`，否则 MUST 以字段级错误拒绝。

#### Scenario: Bot 级思考档写入与读回
- **WHEN** `PATCH /v1/bots/{id}` 发送 `{"defaultReasoning":"high"}`
- **THEN** 返回 200，`GET /v1/bots/{id}` 的 `bot.defaultReasoning` 为 `high`
- **AND** 随后只携带 `{"defaultModel":{...}}` 的 `PATCH` 不清空该值

#### Scenario: 非法档位被拒
- **WHEN** `PATCH /v1/bots/{id}` 发送 `{"defaultReasoning":"extreme"}`
- **THEN** 返回 400，字段级错误码为 `invalid_reasoning_level`，存储不变

### Requirement: Bot 默认思考档参与新会话解析，输入永远优先

解析（新会话与每次 attempt）MUST 遵守 `input fact > Bot 默认 > tenant 默认 > 模型默认`。
输入事实未携带 `reasoningLevel` 且使用该 Bot 的默认模型（或未指定模型）时，Bot 的
`defaultReasoning` MUST 成为该次解析的档位。输入事实携带档位时 MUST 胜出；输入指定了另一个
模型且未携带档位时 MUST NOT 把 Bot 的档位强加到该模型。tenant 文档声明的档位同样是字段级
缺省：它 MUST 仅在输入事实命名 tenant 自己的默认模型（或未命名模型）时补位，MUST NOT 强加到
另一个模型（该模型按自身默认解析，未声明即 fail-closed）。解析结果 MUST 写入 run summary
（`run.finished` 的 `reasoningLevel`），使「这一次用了哪个档」可审计。

#### Scenario: 新会话解析到 Bot 默认档
- **GIVEN** Bot 的 `defaultModel` 为 `demo/demo-llm`、`defaultReasoning` 为 `high`
- **WHEN** 为其新建会话，并在输入事实不带 `reasoningLevel` 时运行一次 attempt
- **THEN** 该 attempt 以 `high` 执行，`run.finished.reasoningLevel` 为 `high`

#### Scenario: 输入档位覆盖 Bot 默认
- **WHEN** 输入事实携带 `{"reasoningLevel":"low"}`
- **THEN** 该 attempt 以 `low` 执行，Bot 默认不覆盖输入

#### Scenario: 另一个模型不继承 Bot 档位
- **GIVEN** Bot 的默认模型是 M1、默认档位是 `high`
- **WHEN** 输入事实指定模型 M2 且未携带档位
- **THEN** 该 attempt 使用 M2 自身的默认档位，不把 `high` 强加到 M2

#### Scenario: tenant 档位不跨越模型
- **GIVEN** tenant 文档声明默认模型 T 与档位 `high`
- **WHEN** 输入事实只命名模型 X（不是 T）且未携带档位
- **THEN** 该 attempt 使用 X 自身的默认档位，不因 tenant 的 `high` 被硬性拒绝
- **WHEN** 输入事实只命名 T 且未携带档位
- **THEN** 该 attempt 使用 tenant 声明的 `high`

### Requirement: Bot 的头像是一个随 Bot 生命周期的跨端产品事实

Bot MUST 携带可选的 `avatar` 文档：`{kind:"text"|"image"|"mascot", fileId?, text?,
preset?, nonce?}`。`text` MUST 携带 1–8 个字符的 `text` 与可选的非负 `preset`；
`mascot` MAY 携带非负 `nonce`。不属于该 kind 的字段 MUST 被拒绝，MUST NOT 静默忽略。
`PATCH /v1/bots/{id}` MUST 接受 `avatar`（`null` 清除），`GET /v1/bots/{id}` 与列表 MUST
投影它。头像 MUST 与 Bot 行同生命周期：它由 Bot 行持久化，不依赖任何进程内覆盖层。

#### Scenario: 文字与吉祥物头像
- **WHEN** 发送 `{"avatar":{"kind":"text","text":"K","preset":2}}` 或
  `{"avatar":{"kind":"mascot","nonce":3}}`
- **THEN** 返回 200 并按写入值读回；`preset`/`nonce` 的 0 值 MUST NOT 被省略

#### Scenario: 跨 kind 字段被拒
- **WHEN** 发送 `{"avatar":{"kind":"text","text":"K","fileId":"<uuid>"}}`
- **THEN** 返回 400 的字段级错误，头像不保存

#### Scenario: 清除头像
- **WHEN** 发送 `{"avatar":null}`
- **THEN** 返回 200，后续 `GET` 不再出现 avatar

### Requirement: Bot 图片头像必须引用同租户已完成上传的图片 blob

`image` 头像 MUST 通过 `fileId` 引用本租户一个已完成上传（`complete=true`）的 `image/*`
blob。不存在的、未完成的、非图片的或跨租户的 `fileId` MUST 以字段级 400 拒绝而不是保存。

#### Scenario: 图片头像往返
- **GIVEN** 本租户已完成上传一张 PNG 并取得 `fileId`
- **WHEN** `PATCH /v1/bots/{id}` 发送 `{"avatar":{"kind":"image","fileId":"<id>"}}`
- **THEN** 返回 200，`GET /v1/bots/{id}` 与列表返回同一个 avatar
- **AND** 读回文档不夹带任何未写入的字段

#### Scenario: 不存在的文件被拒
- **WHEN** 发送 `{"avatar":{"kind":"image","fileId":"<unknown-uuid>"}}`
- **THEN** 返回 400 的字段级错误，Bot 的 avatar 保持原值

#### Scenario: 未完成上传被拒
- **WHEN** 发送 `{"avatar":{"kind":"image","fileId":"<metadata-only upload>"}}`
- **THEN** 返回 400 的字段级错误（`avatar.fileId`），不写入

#### Scenario: 跨租户文件被拒
- **GIVEN** 另一个 tenant 已有同一内容的完整图片 blob
- **WHEN** 本 tenant 的 Bot 引用该 `fileId`
- **THEN** 返回与不存在文件相同的 400 字段级错误，不泄露该 blob 的存在性

#### Scenario: 缺 kind 的头像被拒
- **WHEN** 发送 `{"avatar":{}}` 或 `{"avatar":{"kind":"   "}}`（create 或 PATCH）
- **THEN** 返回 400，`fields[0].field="avatar.kind"`、`code="missing_avatar_kind"`
- **AND** PATCH 时已存头像保持原值；create 时不产生 Bot 行
