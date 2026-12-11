# Proposal: keel-bot-media-models

> 立项：jixoai/keel#133（Owner 在 `jixoai/fde2e-omni-v2#48` 裁决图片/视频都要支持；
> v1 通过插件、omni-v2 通过 Bot）。本 change 分四个 PR 递进；PR1（Bot 级媒体模型写面 +
> 存储 + 迁移 + 校验 + provider 删除保护）已合入 `main`；PR2（运行时
> `MediaSelection`/`mediawiring` route map + 负向测试）由当前 PR 交付；PR3
> （`openai-videos` 异步 job + 引用解析）、PR4（session artifact 读回）在同一 change
> 下继续勾选。

## Why

omni-v2 的 `/media-models` 恒 `supported:false`、`image_model`/`video_model` 恒 501，
根因之一在 Keel：**Bot 没有媒体模型字段**。`PATCH /v1/bots` 只能写一个 `defaultModel`
（文本执行身份），媒体家族（`image`/`video`）只能靠 `mediawiring` 取该 family 第一个
enabled 模型，无法表达「这个 Bot 的图片用 A、视频用 B」。

缺这一层时，下游只能在 BFF 侧 advisory 地记录 picker 选择（v1 的实况），真实模型永远
来自 provider 默认值——「选了但不生效」。PR1 先把**事实写面**补齐：Bot 文档能声明图片/
视频模型（`providerId + modelId`），经同一 domain 校验、同一存储（PG/SQLite 双实现）、
同一读取投影，并且被 provider 删除保护识别。运行时的选择与 fail-closed 由 PR2 交付；
PR1 不改 `mediawiring`、不改视频 wire、不加 artifact 路由。

## What Changes

- `botteam.Bot` 增加 `media` 文档：`image` 与 `video` 各一个 `ModelRef`
  （`providerId + modelId`），与现有 `defaultModel` 同构。空文档 = 未设置；JSON 以
  `omitzero` 保持旧响应形状（未设置时字段不出现），向后兼容。
- `POST /v1/bots` 与 `PATCH /v1/bots/{id}` 接受 `media`；GET 详情与列表投影回同一形状。
- 清除语义与既有 PATCH 一致：字段缺省或 `null` = 保持不变；`media` 为对象即整体替换
  整个文档（未出现的家族被清除，`{}` = 清空整字段）；引用内 `""`/`null` = 清除该家族；
  只写一半（providerId 或 modelId 缺一）= 400。要清一个家族而保留另一个，请求需在同一
  对象中给出另一个家族的完整引用（CLI 会携带）。
- 校验：请求写入的完整引用必须满足 provider 可见且 executable、模型存在于当前 tenant
  模型目录、family 正确（`image`/`video`）、enabled 且 executable，否则 400 并给出字段级
  错误（`media.image`/`media.video`）。校验只覆盖请求实际写入的家族，settings 变更后的
  存量引用不阻塞无关 PATCH（运行期 fail-closed 在 PR2）。`catalog == nil`（未接线模型
  目录的部署）只做形状校验，与 `validateHarnessTools` 一致。
- 存储：PG `bots.media_models jsonb NOT NULL DEFAULT '{}'`（`schema.sql` 幂等 ALTER）；
  SQLite 租户 schema **append-only v21**（`ALTER TABLE bots ADD COLUMN media_models`；
  #136 已合入并占用 v20）。Bot CRUD/RETURNING/scanner 双实现同步；`BotRecord` 增加
  `MediaModels`，空值按 `{}` 落库。
- `ProvidersReferencingProvider` 扩展：`media.image` / `media.video` 引用同样阻止 provider
  删除，字段报告与 `defaultModel` 同一形状（PG/SQLite 都在一条 UNION 查询内完成）。
- CLI `keel bot show/update` 读取并合并新字段（薄客户端，与 HTTP 同一校验路径）；
  create 的半引用在本地拒绝，`show --json` 未设置时不出现 `media`。
- 运行时（PR2）：Bot 的 `media` 经执行绑定投影到 `agent.RunSurface.Media`，runner 把
  `MediaSelection` 写到 attempt 的 tool context；`mediawiring` 改为 image/video route
  map（Bot 引用 > tenant family 默认），引用不存在/被禁用/wrong family/provider 不可执行/
  凭据缺失/半引用时返回 typed `config`，不回退、不发 provider 请求。host 只接线可执行
  默认模型；Bot selection 非零但 host 未接线时，attempt 追加 fail-closed 媒体工具，
  所以「唯一模型被删/整个 family absent」也得到 typed config 而不是 unknown tool。
- **不**改视频 wire；**不**新增 artifact 读回路由；**不**改 TTS/STT/decision 的模型
  选择（分别属于 PR3/PR4 与既有路径）。

## Capabilities

### New Capabilities

- `bot-media-models`: Bot 文档的媒体模型引用（写面、持久化、读取投影、形状与目录校验、
  清除语义、provider 删除保护字段）。
- `media-runtime-selection`: 一次 attempt 的图片/视频模型选择（Bot 引用优先、family
  默认回落、运行期不可执行引用的 typed `config` fail-closed）。

### Modified Capabilities

- `identity-access`: Bot 的组成事实增加「可选的图片/视频模型引用」；Bot 的默认文本模型
  语义不变，媒体引用为空时行为与今天完全一致。

## Impact

- 代码：`internal/botteam`（`MediaModels`/`ModelRef.IsZero`/normalize/validate）、
  `internal/store`（PG `bots.go`/`bot_grants.go`/`schema.sql`；SQLite
  `sqlite_identity.go`/`sqlite_bot_grants.go`/`sqliteadapter/schema.go` v21）、
  `internal/harnessapi`（`bots.go` 请求/视图/目录校验）、`cmd/keel/bot.go`（CLI 字段）、
  `internal/agentcore`（运行时选择 context）、`internal/agent`（RunSurface/runner
  注入）、`internal/servicehost`（Bot 记录解码与绑定投影）、
  `internal/mediawiring`（route map 与 fail-closed）。
- API：`botView` 增加 `media`（未设置时不出现）；写请求 `media` 为可选对象。
- 数据：PG 幂等 ALTER；SQLite 追加 v21 迁移（v20 文件升级保留全部行，包括 #136 的
  `default_reasoning`/`avatar`，新列默认 `{}`）。
- 兼容：Alpha 零兼容；未设置媒体引用的既有 Bot 文档、CLI 脚本与响应形状不变。
- 迁移顺序：#136（`keel-bot-reasoning-avatar`）已合入 main 并占用 SQLite tenant v20；
  本 PR merge 该 main，把媒体列追加为 v21（append-only；v20 的 DDL 与 checksum 未改）。
