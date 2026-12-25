# Proposal: keel-bot-media-models

> 立项：jixoai/keel#133（Owner 在 `jixoai/fde2e-omni-v2#48` 裁决图片/视频都要支持；
> v1 通过插件、omni-v2 通过 Bot）。本 change 分四个 PR 递进；PR1（Bot 级媒体模型写面 +
> 存储 + 迁移 + 校验 + provider 删除保护）、PR2（运行时
> `MediaSelection`/`mediawiring` route map + 负向测试）与 PR3（`openai-videos`
> 异步 job + 引用解析）已合入 `main`；PR4（session artifact 读回 + Range）由当前 PR
> 交付，真实 provider E2E 仍需部署侧配置 OpenAI videos 通道（见 PR3 探测）。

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
- 视频 wire（PR3）：视频 generation 改为 OpenAI videos 异步 job
  （`POST /videos` → `GET /videos/{id}` → `GET /videos/{id}/content`）；创建一次、总超时
  内轮询、超时不重试（避免二次计费），终态 failed/cancelled 有稳定错误分类；创建形状
  用 `resolution` 与字符串 `seconds`（不发送 A6API 会 400 的 `size`）；没有 job 端点的
  provider（404/405）在创建前回退既有同步 wire。媒体工具的 `image_url`/
  `reference_image_urls` 支持 `sha256:` layerfs 引用（i2i/i2v）、`https:`/`data:`
  透传，拒绝本地路径与 `http:`，统一 32 MiB 与图片类型校验。
- 复核修复（PR3）：视频 job 以 durable `session + toolCallId` journal 防崩溃重放重复
  计费（create 前查、create 后先落 jobId、重放只 poll；`Idempotency-Key` 仅第二道
  防线）；图片引用只保留 layerfs 句柄，四条 wire 用 `io.Pipe` + `base64.NewEncoder`
  流式写请求体，禁止整图 `ReadAll`/`EncodeToString`/`json.Marshal`；job 的
  `error.code` 与 `error.message` 都脱敏。
- 会话产物读回（PR4）：`GET/HEAD /v1/sessions/{id}/artifacts/{sha256:<64hex>}` 以
  `session.read` 关系服务该 session 产生/引用的 layerfs 对象；`Content-Type` 来自写入时
  持久化的 artifact 元数据（按 (tenant, session) 归属，同字节跨租户/session
  互不覆盖；缺失/非法即拒绝，不嗅探；不可服务或与 kind 不匹配的 MIME 写入即失败），
  支持单段 `Range`
  （`start-end`/`start-`/`-suffix`）的 206/`Content-Range` 与非法/越界 416；响应流式
  读 layerfs，禁止整文件入内存；响应使用表示级强 ETag（owner + blob + canonical MIME
  + size）与 `Cache-Control: private, no-cache`，条件请求只在表示未变时 304。错误
  session/租户/未授权按既有语义 404/403，不泄露存在性。
- **不**做 UI/BFF（omni-v2 `omni-v2-media-generation` 另行交付）、per-input 模型覆盖与
  TTS/STT/decision 的模型选择/wire 改造；真实图片/视频 provider E2E 受部署通道阻塞，
  如实记录为前置条件（PR3 探测：Magpie 无 video 模型；A6API 反爬/TLS；S2API videos
  404）。

## Capabilities

### New Capabilities

- `bot-media-models`: Bot 文档的媒体模型引用（写面、持久化、读取投影、形状与目录校验、
  清除语义、provider 删除保护字段）。
- `media-runtime-selection`: 一次 attempt 的图片/视频模型选择（Bot 引用优先、family
  默认回落、运行期不可执行引用的 typed `config` fail-closed）。
- `media-video-jobs`: 视频 OpenAI videos 异步 job 生命周期（创建/轮询/下载、超时与
  不重试、终态错误分类、无 job 端点的同步回退）与媒体输入引用解析
  （`sha256:`→data URL、`https:`/`data:` 透传、拒绝本地路径/`http:`、32 MiB 与图片类型）。
- `session-artifacts`: 生成媒体产物的会话作用域 HTTP 读回（严格
  `sha256:` ref、`session.read`、session/租户归属、元数据驱动 `Content-Type`、单段
  Range 的 206/416、HEAD、流式读回不整文件入内存）。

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
- 代码（PR3）：`internal/mediaadapter`（`video_job.go` 的 OpenAI videos job provider、
  `references.go` 的引用解析、`wire.go` 的 GET/bounded response、image/video adapter
  的引用接入）与 `internal/mediawiring`（video route 构造 job wire、image/video
  adapter 注入 `ReferenceResolver`）。
- 代码（PR4）：`internal/artifactstore`（owner 作用域 artifact 元数据记录 +
  tenant+session owner marker + 严格 ref 解析 + 流式打开）、`internal/mediaadapter`（`LayerFSStore.Put`
  写 owner 元数据与 owner marker）、
  `internal/harnessapi`（`session_artifacts.go` 的 GET/HEAD handler 与 capability）、
  `internal/accessgate`（route matrix 的 session.read/HEAD 声明）、`cmd/keel`（把
  process-wide layerfs store 接到 harnessapi）。
- API：`botView` 增加 `media`（未设置时不出现）；写请求 `media` 为可选对象。
- 数据：PG 幂等 ALTER；SQLite 追加 v21 迁移（v20 文件升级保留全部行，包括 #136 的
  `default_reasoning`/`avatar`，新列默认 `{}`）。
- 兼容：Alpha 零兼容；未设置媒体引用的既有 Bot 文档、CLI 脚本与响应形状不变。
- 迁移顺序：#136（`keel-bot-reasoning-avatar`）已合入 main 并占用 SQLite tenant v20；
  本 PR merge 该 main，把媒体列追加为 v21（append-only；v20 的 DDL 与 checksum 未改）。
