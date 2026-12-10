# bot-media-models Specification

## Purpose

Bot 文档的媒体模型引用：一个 Bot 可以声明自己的图片模型与视频模型（各自
`providerId + modelId`），与文本默认模型并列但不互相替代。本规格只覆盖**事实写面**：
HTTP 写/读投影、持久化、形状与目录校验、清除语义，以及 provider 删除保护的字段报告。
运行时如何选中这些引用（`mediawiring` 解析链、视频 wire、artifact 读回）不属于本规格。

## ADDED Requirements

### Requirement: Bot 可声明图片与视频模型引用

Bot 文档 MUST 支持可选的 `media` 字段，形状为
`{image?: ModelRef, video?: ModelRef}`，其中 `ModelRef` 与 `defaultModel` 同构：
`{providerId: string, modelId: string}`。两个家族 MUST 各自独立：一个可以设置而另一个
不设置。`media` 缺省、`{}` 或两个家族都不完整时 MUST 表示「未设置」，且 MUST NOT 改变
`defaultModel` 或任何既有 Bot 语义。未设置时 GET/列表投影 MUST NOT 发明引用：序列化
MUST 保持旧响应形状（`media` 不出现），客户端把 `media` 缺失与空对象都按未设置处理。

#### Scenario: 设置一个家族而另一个不设置
- **WHEN** `PATCH /v1/bots/{id}` 携带 `media: {"image": {"providerId":"demo","modelId":"demo-image"}}`
- **THEN** 该 Bot 的 `image` 引用被持久化，`video` 保持未设置，`defaultModel` 不变

#### Scenario: 未声明的 Bot 保持旧形状
- **WHEN** 读取一个从未写过 `media` 的既有 Bot
- **THEN** 响应中没有任何媒体引用，`defaultModel` 与 Harness 与写入前完全一致

### Requirement: 写面接受并持久化媒体引用

`POST /v1/bots` 与 `PATCH /v1/bots/{id}` MUST 接受 `media` 字段，并按既有 PATCH 语义合并：
字段缺省或显式 `null` MUST 表示「保持不变」（与 `defaultModel` 当前契约一致：`null` 不是
清除，清除靠空引用）；`media` 为对象 MUST 表示整体替换该字段；对象内某家族的
`providerId`/`modelId` 同时为 `""` 或 `null` MUST 表示清除该家族；只给一个家族的一半引用
（providerId 或 modelId 缺一）MUST 返回 400（`incomplete_model`）。
`media.image` 与 `media.video` 的校验失败 MUST 以字段路径 `media.image` /
`media.video` 出现在 400 的 `fields` 中。

#### Scenario: 缺省不改变
- **WHEN** `PATCH` 只携带 `name`，不带 `media`
- **THEN** 已存的媒体引用保持逐字节不变

#### Scenario: null 与缺省一致
- **WHEN** `PATCH` 携带 `media: null`
- **THEN** 与字段缺省完全相同：已存的媒体引用保持逐字节不变
  （`defaultModel` 的 `null` 当前也是 no-op；整字段清除不在本次契约内）

#### Scenario: 空字符串清除单个家族
- **WHEN** `PATCH` 携带 `media: {"image": {"providerId":"","modelId":""}}`
- **THEN** 只清除 `image` 引用，`video` 引用保持不变

#### Scenario: 半引用被拒
- **WHEN** `media: {"video": {"providerId":"demo"}}`（缺 `modelId`）
- **THEN** 返回 400，`fields` 含 `media.video`，且没有任何 Bot 行被写入

### Requirement: 目录校验拒绝不可执行的引用

当部署接入了模型目录（`ModelCatalog` 非 nil）时，写入的每个完整媒体引用 MUST 通过
以下检查，否则 MUST 返回 400 且不落库：

- 该 `(providerId, modelId)` MUST 存在于当前 tenant 的已解析模型目录；
- 该模型的 family（`providerType`）MUST 等于引用所在家族（`image` 或 `video`）；
- 该模型 MUST `enabled` 且 `executable`。

`catalog == nil`（该部署未接线模型目录）时 MUST 只做形状校验，与 `validateHarnessTools`
在 `ToolExists == nil` 时的行为一致——写面不因缺少可选 seam 而拒绝任何合法形状。

#### Scenario: 错误 family 被拒
- **WHEN** `media.image` 指向一个 `providerType: "llm"` 的模型
- **THEN** 返回 400，字段错误指出 `media.image` 与期望 family，Bot 行不变

#### Scenario: 不存在的模型被拒
- **WHEN** `media.video` 指向当前目录中不存在的 `(providerId, modelId)`
- **THEN** 返回 400，Bot 行不变

#### Scenario: 禁用模型被拒
- **WHEN** 引用目标模型 `enabled: false`
- **THEN** 返回 400，Bot 行不变

#### Scenario: 未接目录只校验形状
- **WHEN** 部署没有模型目录 seam，`PATCH` 写入一个形状合法但目录中不存在的引用
- **THEN** 写入成功；运行期按该引用 fail-closed（PR2 的运行时规则，不在本规格内）

### Requirement: 存储双实现一致

媒体引用 MUST 以文档列持久化：PostgreSQL `bots.media_models jsonb NOT NULL DEFAULT '{}'::jsonb`；
SQLite 租户 schema MUST 以 append-only 新版本增加同名列（TEXT，默认 `{}`）。Bot 的
create/update/returning/scanner MUST 在 PostgreSQL 与 SQLite 两套实现上逐字段一致：
写入后读回 MUST 得到同一组引用；v19 及更早的 SQLite 文件升级 MUST 保留全部既有行并使
新列读为空文档（未设置）。旧行不得因升级获得任何媒体引用。

#### Scenario: PG 与 SQLite 往返一致
- **WHEN** 同一组引用先后写入两个后端并读回
- **THEN** 两个后端返回同一组 `providerId`/`modelId`

#### Scenario: 旧租户文件升级
- **WHEN** 一个 v19 SQLite 租户文件被本二进制打开
- **THEN** 迁移追加到新版本，既有 Bot 行全部保留，`media_models` 读为 `{}`

### Requirement: provider 删除保护覆盖媒体引用

`ProvidersReferencingProvider` MUST 同时扫描 `bots.media_models` 的 `image` 与 `video`
引用。引用时必须返回该 Bot 的引用记录，`field` MUST 为 `media.image` 或 `media.video`；
同一 Bot 同时引用同一 provider 的文本模型与媒体模型时 MUST 分别报告（一条记录一个字段）。
已归档 Bot 仍计入（与 `defaultModel` 的规则一致：归档可恢复，下一会话仍会解析）。

#### Scenario: 删除被媒体引用阻止
- **WHEN** 一个 Bot 的 `media.image` 指向 provider `P`，settings 写入尝试移除 `P`
- **THEN** 写入返回 409，拒绝详情中的引用 `field` 为 `media.image`

#### Scenario: 同 provider 多字段分别报告
- **WHEN** 一个 Bot 的 `defaultModel` 与 `media.video` 都指向 `P`
- **THEN** 引用列表同时含该 Bot 的 `defaultModel` 与 `media.video` 两条记录

## MODIFIED Requirements

（无：本规格是新增能力；`identity-access` 的 Bot 组成事实见该 delta。）
