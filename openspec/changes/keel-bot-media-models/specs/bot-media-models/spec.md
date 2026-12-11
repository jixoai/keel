# bot-media-models Specification

## Purpose

Bot 文档的媒体模型引用：一个 Bot 可以声明自己的图片模型与视频模型（各自
`providerId + modelId`），与文本默认模型并列但不互相替代。本规格只覆盖**事实写面**：
HTTP 写/读投影、持久化、形状与目录校验、清除语义，以及 provider 删除保护的字段报告。
运行时如何选中这些引用见 `media-runtime-selection` 规格；视频 wire 与 artifact 读回
仍属于后续 PR。

## ADDED Requirements

### Requirement: Bot 可声明图片与视频模型引用

Bot 文档 MUST 支持可选的 `media` 字段，形状为
`{image?: ModelRef, video?: ModelRef}`，其中 `ModelRef` 与 `defaultModel` 同构：
`{providerId: string, modelId: string}`。两个家族 MUST 各自独立：一个可以设置而另一个
不设置。存储的文档中没有任何完整引用时 MUST 视为「未设置」：GET/列表投影 MUST NOT
发明引用，序列化 MUST 保持旧响应形状（`media` 不出现），客户端把 `media` 缺失与空对象
都按未设置处理。该字段 MUST NOT 改变 `defaultModel` 或任何既有 Bot 语义。

#### Scenario: 设置一个家族而另一个不设置
- **WHEN** `PATCH /v1/bots/{id}` 携带 `media: {"image": {"providerId":"demo","modelId":"demo-image"}}`
- **THEN** 该 Bot 的 `image` 引用被持久化，`video` 保持未设置，`defaultModel` 不变

#### Scenario: 未声明的 Bot 保持旧形状
- **WHEN** 读取一个从未写过 `media` 的既有 Bot
- **THEN** 响应中没有任何媒体引用，`defaultModel` 与 Harness 与写入前完全一致

### Requirement: 写面接受并持久化媒体引用

`POST /v1/bots` 与 `PATCH /v1/bots/{id}` MUST 接受 `media`。`media` 缺省或 `null` MUST
保持不变；对象 MUST 整体替换媒体文档，未出现的家族 MUST 被清除，`{}` MUST 清空整字段。
对象内某家族两半同时为 `""`/`null` MUST 清除该家族；半引用 MUST 返回 400
（`incomplete_model`）。清除一个家族而保留另一个 MUST 在同一对象中给出另一个家族的
完整引用。校验失败 MUST 以 `media.image`/`media.video` 出现在 400 的 `fields` 中。

#### Scenario: 缺省不改变
- **WHEN** `PATCH` 只携带 `name`，不带 `media`
- **THEN** 已存的媒体引用保持逐字节不变

#### Scenario: null 与缺省一致
- **WHEN** `PATCH` 携带 `media: null`
- **THEN** 与字段缺省完全相同：已存的媒体引用保持逐字节不变；整字段清除靠 `{}`，
  不靠 `null`

#### Scenario: 对象整体替换清除未出现的家族
- **WHEN** 一个同时存有 `image` 与 `video` 的 Bot 收到
  `media: {"image": {"providerId":"demo","modelId":"demo-image"}}`
- **THEN** `image` 为新引用，`video` MUST 被清除（未出现在替换对象中的家族不保留）

#### Scenario: 显式空引用清除家族
- **WHEN** `PATCH` 携带
  `media: {"image": {"providerId":"","modelId":""}, "video": {"providerId":"demo","modelId":"demo-video"}}`
- **THEN** `image` 被清除，`video` 保持给定引用

#### Scenario: 空对象清除整字段
- **WHEN** `PATCH` 携带 `media: {}`
- **THEN** 两个家族都被清除，后续 GET 的响应不含 `media`

#### Scenario: 半引用被拒
- **WHEN** `media: {"video": {"providerId":"demo"}}`（缺 `modelId`）
- **THEN** 返回 400，`fields` 含 `media.video`，且没有任何 Bot 行被写入

### Requirement: 目录校验拒绝不可执行的引用

当部署接入了模型目录（`ModelCatalog` 非 nil）时，请求写入的每个完整媒体引用 MUST 满足：
所在 provider 可见、`executable` 且 `selectable`（凭据已解析、picker 会展示）；
`(providerId, modelId)` 存在于当前 tenant 的已解析目录；模型 family（`providerType`）与
引用家族一致；模型 `enabled` 且 `executable`。否则 MUST 返回 400 且不落库。
`catalog == nil` 时 MUST 只做形状校验，与 `validateHarnessTools` 在 `ToolExists == nil`
时的缺口策略一致。

#### Scenario: 错误 family 被拒
- **WHEN** `media.image` 指向一个 `providerType: "llm"` 的模型
- **THEN** 返回 400，字段错误指出 `media.image` 与期望 family，Bot 行不变

#### Scenario: 不存在的模型被拒
- **WHEN** `media.video` 指向当前目录中不存在的 `(providerId, modelId)`
- **THEN** 返回 400，Bot 行不变

#### Scenario: 禁用模型被拒
- **WHEN** 引用目标模型 `enabled: false`
- **THEN** 返回 400，Bot 行不变

#### Scenario: provider 不可执行被拒
- **WHEN** 引用目标的 provider 缺少 baseUrl/凭据（`executable: false`/`selectable: false`），
  即使模型自身 `enabled`/`executable` 为 true
- **THEN** 返回 400，字段错误为 `model_not_executable`，Bot 行不变

#### Scenario: 未接目录只校验形状
- **WHEN** 部署没有模型目录 seam，`PATCH` 写入一个形状合法但目录中不存在的引用
- **THEN** 写入成功；运行期按该引用 fail-closed（PR2 的运行时规则，不在本规格内）

### Requirement: 目录校验只覆盖请求写入的家族

`PATCH` 缺省 `media`（或 `null`）时 MUST NOT 重新校验已存引用：settings 变更后的存量
引用由运行期 fail-closed 处理，MUST NOT 阻塞与该引用无关的改名、Harness、`defaultModel`
或归档写入。请求触碰的家族仍 MUST 按目录规则校验；`{}` 清除后写入合法引用 MUST 成功。

#### Scenario: 存量引用不阻塞无关写入
- **WHEN** settings 把一个已存引用指向的模型改为禁用，随后 `PATCH` 只改 `name`
- **THEN** 写入成功，已存引用逐字节不变；引用仍会在运行期 fail-closed

#### Scenario: 触碰失效家族仍被拒
- **WHEN** 同一 Bot 的 `PATCH` 再次写入该已失效家族
- **THEN** 返回 400；`media: {}` 清除后再写入合法引用 MUST 成功

### Requirement: 存储双实现一致

媒体引用 MUST 以文档列持久化：PostgreSQL `bots.media_models jsonb NOT NULL DEFAULT '{}'::jsonb`；
SQLite 租户 schema MUST 以 append-only 新版本（v21，v20 为 #136 的身份列）增加同名列
（TEXT，默认 `{}`）。Bot 的
create/update/returning/scanner MUST 在 PostgreSQL 与 SQLite 两套实现上逐字段一致：
写入后读回 MUST 得到同一组引用；v20 及更早的 SQLite 文件升级 MUST 保留全部既有行
（包括 v20 的 `default_reasoning`/`avatar`）并使新列读为空文档（未设置）。旧行不得因
升级获得任何媒体引用或丢失身份事实。

#### Scenario: PG 与 SQLite 往返一致
- **WHEN** 同一组引用先后写入两个后端并读回
- **THEN** 两个后端返回同一组 `providerId`/`modelId`

#### Scenario: 旧租户文件升级
- **WHEN** 一个 v20 SQLite 租户文件（含 #136 的 reasoning/avatar 行）被本二进制打开
- **THEN** 迁移追加到 v21，既有 Bot 行与身份事实全部保留，`media_models` 读为 `{}`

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
