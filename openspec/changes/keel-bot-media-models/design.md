# Design: keel-bot-media-models（PR1）

> 只记录本 PR 的取舍与实现落点。运行时解析（PR2）、视频 job（PR3）与 artifact 读回
> （PR4）的设计在各自 PR 的提交说明里补，不预先写死本规格之外的形状。

## 1. 领域形状

```go
// internal/botteam
type ModelRef struct { ProviderID string; ModelID string }   // 既有
type MediaModels struct {
    Image ModelRef `json:"image,omitzero"`
    Video ModelRef `json:"video,omitzero"`
}
type Bot struct {
    ...
    MediaModels MediaModels `json:"media,omitzero"`
}
```

- `ModelRef` 已有 `Complete()`；新增 `IsZero()`（两半都空）让 `omitzero` 在序列化与
  解码两侧都成立：未设置时 `media`/`image`/`video` 不出现在 JSON，旧客户端看到的响应
  与今天逐字节一致。
- `Bot.Normalized()` 修剪两组 provider/model 文本（与 `defaultModel` 同一规则）。
- `validateBot` 对每个家族复用 `defaultModel` 的完整性规则：一半引用 = `incomplete_model`，
  字段路径 `media.image` / `media.video`。**形状校验只在领域包**
  （`ModelKind`/`ModelRef` 都这么说）；目录校验在 HTTP 边（见 §3）。

## 2. 存储

### PostgreSQL

`internal/store/schema.sql` 追加幂等 ALTER（与全文件风格一致，boot 时随 advisory lock
重放）：

```sql
ALTER TABLE bots ADD COLUMN IF NOT EXISTS media_models jsonb NOT NULL DEFAULT '{}'::jsonb;
```

`bots.go` 的 4 条 INSERT/RETURNING、2 条 SELECT 列表与 2 条 UPDATE 增加
`media_models`；`BotRecord.MediaModels json.RawMessage`（空值在 `validateBotRecord`
里按 `{}` 默认，未知/非法 JSON 与 `default_model` 同一条拒绝路径）。`bot_grants.go` 的
`updateBotRecordPG` 同步（否则授权替换会丢媒体引用）。

### SQLite（append-only v21）

`internal/store/sqliteadapter/schema.go`：

```go
{version: 21, statements: tenantSchemaV21}
```

```sql
ALTER TABLE bots ADD COLUMN media_models TEXT NOT NULL DEFAULT '{}'
```

- 不能改写 v11 的 `CREATE TABLE bots`（append-only 规则 + 已发布文件的 checksum 校验）。
- v20 已由 #136（`default_reasoning`/`avatar`）占用且不可改写；本 PR 的媒体列追加为 v21。
- 迁移 `tenantSpec.version` 20 → 21；`sqliteadapter` 的 v20→v21 升级测试按既有
  `schema_v18_test.go` 结构新增（`schema_v21_test.go`）。
- `sqlite_identity.go`：`botColumns` 常量加列、`scanBotSQLiteProfile` 多扫一列、
  create/update/RETURNING 六个语句同步；`sqlite_bot_grants.go` 的 UPDATE 同步。

### 记录默认值

`validateBotRecord` 把 nil/空 `MediaModels` 归一为 `{}` 的 `json.RawMessage`，两套后端
写同一字节形状（`{}` 而非 NULL），读回扫描不会因列 NULL 失败；SQLite 的
`NOT NULL DEFAULT '{}'` 与 PG 的 `NOT NULL DEFAULT '{}'::jsonb` 对齐。它同时拒绝非对象
文档：JSON `null` 虽是合法 JSON，却会让 `media_models->'image'` 之类的路径查询返回
SQL NULL，从而绕过 provider 删除保护；数组/标量同理拒绝。

## 3. HTTP 写面与校验

- `botWriteRequest` 增加 `Media *botteam.MediaModels`。
- 合并规则写在 `botRecordFrom`，采用与 `defaultModel` 一致的对象整体替换：`Media == nil`
  → 保持 `existing.MediaModels`；对象 → `json.Marshal` 后整体替换。`null` 在 Go 的指针
  解码里与缺省同义（`media: null` = 保持不变，与 `defaultModel` 同一契约）。对象中未
  出现的家族随替换被清除；`{}` = 清空整字段（两个家族都回到未设置）。某家族给
  `{providerId:"", modelId:""}` 是显式清除；半引用 = `incomplete_model` 400。要清一个
  家族而保留另一个，请求 MUST 在同一对象中给出另一个家族的完整引用；CLI 的
  `bot update` 从当前文档携带该家族。
- 目录校验新增 `s.cfg.Models`/`s.catalog()` 读取：

```go
// validateBotMediaModels 是媒体引用的目录校验。
// nil = 请求未触碰 media（不校验存量引用）；catalog == nil → 只做形状校验。
func (s *Server) validateBotMediaModels(media *botteam.MediaModels) error
```

规则：引用所在 provider 必须可见、`Executable` 且 `Selectable`（凭据已解析、picker
会展示），模型必须存在、`ProviderType` 等于家族、`Enabled && Executable`。错误用
`botteam.ValidationError` + `FieldError{Field: "media.image"|"media.video"}`，HTTP 侧
沿用 `writeValidationError`（400 + `fields`）。POST 与 PATCH 两条路径调用同一个函数，
且都在写库之前。

- 校验范围是请求实际写入的家族，而不是合并后的完整文档。PATCH 缺省 `media`（或 `null`）
  时不重新校验已存引用：settings 变更可以让一个存量引用失效，运行期 fail-closed 是 PR2
  的事实，但不能因此锁死改名、Harness、`defaultModel` 或归档写入。请求触碰失效家族时
  仍然 400；`{}` 清除后再写合法引用是修复路径。形状校验（`validateBot`）同样只看请求
  触碰的文档：PATCH 缺省 `media`/`null` 时先把合并值里的媒体文档掩成零值再校验，
  存量引用（包括历史半引用行）原样写回，不会被一次改名重新判定。
- 读取：`botView` 增加 `Media botteam.MediaModels \`json:"media,omitzero"\``，`botViewOf`
  解码 `record.MediaModels`（坏 JSON 按空，与 `defaultModel` 的 best-effort 一致）。
- CLI：`botView` 镜像字段并同样使用 `omitzero`（未设置时 `show`/`list --json` 都不出现
  `media`，与 HTTP 响应一致）。`mergeMediaBody` 由 create/update 共用：update 从 `current`
  携带未命名家族和缺失的半引用；create 以零文档调用，无法补全的半引用在本地报
  `incomplete_model` usage error（点名两个 flag，exit 2），绝不静默清除或下发半引用。
  显式清空一半仍清整个家族。

## 4. provider 删除保护

`ProvidersReferencingProvider` 在一条查询里做三次命中并标出字段（PG）：

```sql
SELECT 'bot', bot_id, name, 'defaultModel' FROM bots
 WHERE tenant_id = $1 AND (default_model->>'providerId') = $2
UNION ALL
SELECT 'bot', bot_id, name, 'media.image' FROM bots
 WHERE tenant_id = $1 AND (media_models->'image'->>'providerId') = $2
UNION ALL
SELECT 'bot', bot_id, name, 'media.video' FROM bots
 WHERE tenant_id = $1 AND (media_models->'video'->>'providerId') = $2
ORDER BY 1, 2, 4
```

SQLite 用 `json_extract(media_models, '$.image.providerId')` 等价实现。同一 Bot 命中两次
就返回两条记录（`Field` 不同），`ProviderReference` 的结构与调用方（settings 409）不变。
不新增索引：`bots` 表规模按租户有界，且 settings 写入是低频操作；增加表达式索引在 PG/SQLite
两侧都要维护，本 PR 不做。

引用保护只在 **PUT** `/v1/settings/models` 上运行。**DELETE** `/v1/settings/models` 是
「重置为部署文档」，会清空租户覆盖；回退后的部署文档是否仍包含被引用的 provider 由部署
侧决定，本 PR 不把保护扩展到 reset（它需要先解析回退文档；运行期仍按 PR2 的引用解析
fail-closed）。这一缺口记录在 tasks 的残余风险里，不假装 DELETE 也被保护。

## 5. 不做的部分（PR2–PR4 的边界）

- 不改 `mediawiring.chooseModel`：`media` 引用**尚未**参与运行时选择；本 PR 后写入一个
  引用不会改变任何一次生成用到的模型。PR2 引入 `MediaSelection` context + route map。
- 不改视频 wire（同步 `POST /videos/generations`）：PR3。
- 不新增 `GET /v1/sessions/{id}/artifacts/{sha256:...}`：PR4。
- 不在本 PR 写 UI（web BFF 是 omni-v2 侧的 `omni-v2-media-generation`）。

## 6. 迁移版本顺序（已落地）

#136（`keel-bot-reasoning-avatar`）已合入 main，占用 SQLite tenant v20
（`default_reasoning`/`avatar`）。本 PR merge 该 main，把媒体列追加为
`tenantSchemaV21` + `tenantSpec.version = 21`，测试为 `schema_v21_test.go` 的
v20 → v21 升级（种子 `tenantSpec.migrations[:20]`、`PRAGMA user_version = 20`、
checksum 取 `migrations[20]`），断言 v20 行的 `default_reasoning`/`avatar` 原样保留、
`media_models` 读为 `{}`。v20 的 DDL 与 checksum 未改。`schema_v20_test.go` 仍是
#136 的 v19 → v20 测试，两文件/函数不同名。`schema.sql` 行号因两侧追加而漂移，citations
lock 用 `check-citations.mjs --update` 重算，禁止手改。

## 7. PR2：运行时选择（已落地）

### 7.1 `MediaSelection` 与注入点

Bot 的 `media` 是文档事实，attempt 需要的是该 attempt 的**选择**，因此新增
`agentcore.MediaSelection{Image, Video MediaModelRef}`：零值 = Bot 未声明该家族，非零 =
Bot 当时的引用（可能已失效/半引用）。`MediaModelRef` 是 plain `providerId + modelId`
（投影自 `botteam.ModelRef`）：`internal/architecture` 的
`TestKernelDoesNotImportProductLayers` 禁止 kernel（含 `internal/agent`）依赖
`internal/botteam`，所以运行时承载类型必须是无产品依赖的 plain data；servicehost 是唯一
做 domain → runtime 投影的位置。它是 transient context 值，不落库、不进模型参数。

注入链有四处：

1. `servicehost.loadBot` 解码 `BotRecord.MediaModels`。**媒体不参与
   `bot.Validate()`**：存量半引用、settings 变更后的失效引用不能导致整次文本运行失败；
   媒体是独立能力，由工具边界 fail-closed。effective Bot 的 `media` 文档为 JSON
   `null`/非对象时按 attempt 级 binding 错误拒绝（无法解释成选择，不能静默回退）；
   team roster member 不参与媒体解码（`loadBotIgnoringMedia`），成员坏行不拖垮 team。
2. `bindingResolver.ResolveBinding` 把 `binding.Bot.MediaModels` 投影到
   `agent.RunSurface.Media`（与 `DefaultModel` 同一层，team 模式取 captain 的 Bot）。
3. runner 在 attempt 的 tool context 上 `agentcore.WithMediaSelection(...)`；**每次
   attempt 都写**，零值也写，清除父 context 可能遗留的 selection。工具从 context
   读取，模型 schema 没有 provider/model 参数。
4. 当 host 没有接线该 family 工具而 selection 非零时，runner 在 Harness 授予该工具名
   时从 `mediawiring.FailClosedMediaTools` 追加一个 fail-closed 工具；零选择不追加。

### 7.2 route map 形状

`internal/mediawiring/routes.go` 为 image/video 各建一个 route map：

```go
type mediaRouteTarget struct { provider modelcfg.ProviderView; model modelcfg.ModelView; reason string }
type mediaRouteMap[P any] struct {
    family  string
    target  *mediaRouteTarget              // tenant family default（既有 chooseModel）
    targets map[mediaModelKey]mediaRouteTarget
    catalog map[mediaModelKey]string       // image/video 全量，用于 wrong-family 诊断
    opts    Options
    build   func(provider, model, apiKey) (P, error)
    missing func(reason string) P          // default 路径的 typed missing_credentials
}
```

- 文档中的每个 image/video 模型都进 `targets`，包括 disabled、provider 不可执行、demo；
  `reason` 是安全的静态配置原因。这样 Bot 引用得到「disabled / not executable /
  wrong family / not found」的精确分类，而不是笼统一句不可用。
- `catalog` 同时收 image 与 video，Bot 把 video 模型写进 image 槽时返回 family 错误。
- 选择解析顺序：Bot reference（完整）→ 精确 target；Bot reference（半引用）→ config；
  Bot reference 零值 → `target`（既有 family 默认）。**没有**任何「Bot target 失败后
  再试 family 默认」的分支。
- target 只存 provider/model 元信息；凭据解析与 wire client 构造发生在
  `materialize`（命中该 route 时）。Build/republish 不访问 secret store。默认 route
  的凭据缺失仍返回 pre-PR2 的 `KindMissingCredentials`；Bot route 的凭据缺失是
  `KindConfig`。
- 运行时门槛只要求 wire 需要的事实：provider 可见/`Executable`、非 demo、模型存在、
  family 匹配、`Enabled`、凭据可解析；不把 PR1 写面的 `Selectable`/模型
  `Executable`（properties/options 完整性，属于 LLM 请求要求）重复成媒体 wire 门槛。
  写面仍按 PR1 更严格校验；存量引用因此 MAY 越过这两个标志执行，这是接受的边界
  （`TestMediaSelectionExecutesStoredModelOutsideWriteSurfaceFlags` 锁定）。

### 7.3 工具存在性与 fail-closed

- **host Build 保持 pre-PR2**：只有该 family 存在可执行默认模型（`chooseModel` 命中，
  且 artifact store/base URL 可用）时接线工具；只有 disabled/不可执行模型的 family
  不会因为声明了模型而多出工具（无 Bot 选择时行为不变）。
- **attempt 补位**：Bot 的 media selection 对该 family 非零（完整或半引用）而 host
  没有接线同名工具时，runner 从 `mediawiring.FailClosedMediaTools` 追加一个
  fail-closed 工具（仅当 Harness 授予该工具名）。provider/model 被删除、family 完全
  不存在、只剩 disabled 模型、demo-only、半引用都得到 `error_type: "config"`，
  不会以“工具不存在”消失。零选择不追加。
- Bot 引用的失败统一是 `mediaadapter.Error{Kind: KindConfig}`（`error_type: "config"`），
  解析发生在 provider 调用之前，因此 wire 计数器为 0。默认路径保持旧行为：凭据缺失
  仍是 `KindMissingCredentials`（`failingImageProvider`/`failingVideoProvider`），
  这是 pre-PR2 的既有分类，不把「无 Bot 引用」的部署行为改掉。
- 坏媒体文档：effective Bot 的非对象/`null` 文档是 attempt 级 binding 错误；
  roster member 不解码媒体文档，成员坏行不拖垮 team（`loadBotIgnoringMedia`）。

### 7.4 不做

- 不读取 input 事实的 per-input 媒体覆盖。
- 不改 video wire（PR3 已改；本节记录 PR2 当时的边界）。
- 不加 artifact HTTP 读回（PR4）。
- 不改 TTS/STT/decision 的 `chooseModel` 路径；`MediaSelection` 只覆盖 image/video。

## 8. PR3：openai-videos 异步 job 与引用解析

### 8.1 为什么是 job，而不是一个更长的 POST

视频 provider（A6API/Magpie 的 OpenAI videos 兼容面）不是一个同步请求：创建返回 job，
状态要轮询，结果从 `/content` 取。把这些塞进一个 HTTP 请求只能把超时拉长到整个生成
时长，失败后也无法判断「是创建没成功，还是任务已计费但响应丢了」。因此 PR3 引入
`mediaadapter.OpenAIVideoProvider`，实现 `VideoProvider` 接口；`mediawiring` 的
video route 构造它，image route 不变。

### 8.2 协议与形状

- `POST {base}/videos`（JSON）：`model`、`prompt`、`seconds`（字符串）、`resolution`
  （字符串）、可选 `input_reference.image_url`。
  - `seconds` 来自工具的整数 `duration`（`strconv.Itoa`）；0 时省略。
  - **不发送 `size`**：A6API 对 `size` 恒 400；`resolution` 是该网关的时长/清晰度提示。
  - 该 wire 只接受一个输入引用；`image_url` 优先于 `reference_image_urls`，多于一个
    完整引用是 `invalid_request`，不静默丢弃。
  - `negative_prompt`/`aspect_ratio`/`seed`/`audio` 不在 OpenAI videos 创建形状里，
    该 wire 不下发；provider 用自己的默认值。工具 schema 仍保留这些字段给同步回退与
    其它 provider。
- `GET {base}/videos/{id}`：状态大小写不敏感；`queued`/`in_progress`/未知非终态继续
  轮询；`completed`/`succeeded`/`success` 进入下载；`failed` 与 `cancelled`/
  `canceled` 是终态错误。
- `GET {base}/videos/{id}/content`：带 provider 凭据请求。3xx 重定向的 Location 交给
  不带凭据的 `AssetFetcher`（复用 `HTTPFetcher` 的 SSRF 边界），**绝不**把 Bearer
  token 发给存储域。2xx 可以是二进制或 JSON（`url`/`b64_json`/`data`），两种都受同一
  字节上限约束。响应中的 `seconds`/`size`（以及 provider 若提供的 duration/dimension）
  回填到 artifact 元数据。

### 8.3 超时与重试策略

- 总超时 `JobTimeout`（默认 10 分钟）覆盖创建、轮询与内容下载；轮询间隔
  `PollInterval`（默认 2 秒）。
- **创建恰好一次**。创建的超时/网络错误/5xx 一律不重试、不回退：请求可能已经创建并
  计费，重试就是第二次计费。错误统一 `retryable:false`。
- 轮询与内容下载是幂等 GET：传输错误、429、5xx 在总超时内按轮询间隔重试；内容下载
  最多 3 次。终态 `failed`（`KindUpstream`）/`cancelled`（`KindCancelled`）立即返回，不重试。
- 总超时耗尽 → `KindTimeout` + `retryable:false`，消息明确说明未重试；调用方取消
  （非 deadline）→ 新增的 `KindCancelled` + `retryable:false`。两者都不会创建第二个 job。
- 唯一回退：`POST /videos` 返回 404/405（provider 没有 job 端点）时，在任何 job 存在
  之前回退到同步 `POST /videos/generations`。400/429/5xx/超时都不回退。

### 8.4 引用解析

工具输入 `image_url` 与 `reference_image_urls` 在 adapter 调 provider 之前统一走
`mediaadapter.ReferenceResolver`（`mediawiring` 用同一个 layerfs store 与
`MaxAssetBytes` 构造）：

- `sha256:<hex>`：`layerfs.ParseHash` → `Store.Open` → stat 校验 ≤ `MaxBytes`（默认
  `DefaultAssetBytes` 32 MiB）→ 只读 512B 前缀做 `http.DetectContentType`（png/jpeg/
  gif/webp）→ 返回 `BlobReference{Hash,Mime,Size}`；wire 再把对象通过
  `base64.NewEncoder` 流式写成 `data:<mime>;base64,...`。对象缺失/非图片/超限都是
  `invalid_request`，字段路径为 `image_url` 或 `reference_image_urls[i]`。
- `https:`：校验绝对 URL、host、无内嵌凭据后原样透传（provider 自行获取）。
- `data:`：校验声明 MIME 是受支持图片、payload 可解码且解码后不超限，然后原样透传。
- 本地路径（绝对/相对/`~`/Windows）、`http:`、`file:`、`ftp:` 及其它 scheme：
  `invalid_request`，不调用 provider。`http:` 不降级成 `https:`，也不尝试本地读取。

### 8.5 测试与证据边界

- fake provider（httptest）覆盖：创建/轮询 `queued→in_progress→completed`、`failed`、
  `cancelled`、内容下载（二进制、redirect、JSON URL）、总超时、创建不重试、404 同步
  回退、500 不回退、`resolution`/`seconds` 形状、无 `size`、i2v 单引用约束。
- 引用解析覆盖：sha256→BlobReference+流式 data URL（i2i 与 i2v）、https/data 透传、32 MiB/小上限、
  非图片、缺失对象、本地路径/`http:`/`file:`/`ftp:`/内嵌凭据、列表索引字段。
- 真实 provider：Magpie `/v1/models` 仅有 `group/free`（text/image 输入、text 输出），
  没有 video 模型；A6API 在本机 TLS 被重置且返回反爬 HTML，无法完成 `/v1/models`
  查询。S2API 有 video 模型但 `/v1/videos` 明确 404 “Videos API is not supported for
  this platform”。因此本 PR 不伪造真实生成证据；真实视频 E2E 作为 PR4/部署配置前置
  （需要启用 OpenAI videos 通道并实际计费一次）。

### 8.6 复核修复：崩溃重放、整图内存与错误脱敏（2026-12-12）

**P1-1 崩溃重放不得重复创建计费 job。** runner 对未提交的 tool call 是
at-least-once 重放；只靠 provider 的 `Idempotency-Key` 不够（不是所有网关都实现）。
因此：

- `VideoTool.Execute` 把 durable `callID` 写进 tool context；job provider 以
  `session + "\x00" + callID` 为 key。
- `LayerFSVideoJobJournal`（`<layerfs root>/video-jobs/<sha256(key)>.json`）在 create
  **前原子 reserve**：`O_CREATE|O_EXCL` 写 `creating` 记录，只有一个 winner 可 POST；
  loser 等待并读取 winner 的 jobId 后 resume。create **后先写 jobId** 再轮询；记录带
  provider/model fingerprint，绑定变化时 fail closed。
- 只有 `creating` 无 jobId（上一次创建结果未知）、journal 读坏、reserve/Put 写失败、
  缺 journal/callID/session 都 fail closed（config/artifact，非重试），绝不盲 POST。
  reserve 写失败发生在 create 前，create 计数为 0；jobId Put 失败发生在 create 后，
  错误标记不可重试且不再轮询。
- create 请求同时带 `Idempotency-Key: keel-video-<sha256(key)>` 作为第二道防线。
- 记录不删除：删除会在 tool.result 尚未提交时重新打开 create 窗口。

**P1-2 整图内存红线。** 输入图片不再以完整 `[]byte` 或完整 base64 字符串存在：

- `ReferenceResolver` 对 `sha256:` 只 open + stat + 读 512B 前缀做
  `DetectContentType`，返回 `BlobReference{Hash,Mime,Size}`，不读图片正文。
- `data:` URL 的大小校验用 `base64.NewDecoder` + bounded `io.Copy` 流式完成；非 base64
  只按编码长度做上界拒绝，不整块解码。scheme 判定只对固定前缀做 `EqualFold`，不
  `ToLower` 整条引用；`sha256:` 在 `ParseHash` 前先按 7+64 字节上限拒绝超长引用。
  64MiB data URL 回归断言拒绝路径的 `TotalAlloc` 增量小于 16MiB。
- image/video/sync/job 四条 wire 都改为手写流式 JSON：`io.Pipe` +
  `base64.NewEncoder` 直接把 layerfs 对象写进请求体；没有 `json.Marshal` 整个
  data URL，也没有 `base64.EncodeToString`。`postJSON` 的注释明确 media wire 必须用
  `postStream`。
- 8MiB layerfs i2v 用例验证服务端解码后的字节与对象逐字节一致。
- 流式 JSON writer 的 `"`/`\` 转义修复为单反斜线；`json.Unmarshal` round-trip
  覆盖引号、反斜线、换行、控制字符与 Unicode，并用真实 image provider fake server
  断言收到的 prompt 与输入逐字节一致。

**P1-3 job 错误 code 脱敏。** provider 的 `error.code` 与 `error.message` 都经
`sanitize(..., apiKey)`（含长度上限）后再进入错误；回归用例把 code 设成 API key，
断言结果只出现 `[redacted]`。

**P2。** create 500 用例断言 create 计数恰为 1；内容 JSON 下载补齐
`b64_json` / `data` 字符串 / `data.b64_json` 三种形状与 MIME/字节断言。404/405 同步
回退改用 `jobCtx`，回退超 job deadline 返回 `timeout`/`retryable:false`；journal
腐坏、reserve 失败、jobId Put 失败、fingerprint mismatch 都有 create/poll 计数断言。

残余：create 前原子 reserve 已消除并发/重放双 POST；create 成功后、jobId Put 完成前的
崩溃会留下 creating 记录，重放按“结果未知”fail closed（不重复 POST，需人工确认/
清理），reserve 的数据与目录已 fsync（best effort），`Idempotency-Key` 仅第二道防线。
同步回退没有 job id 可恢复，只带独立 namespace 的 `Idempotency-Key`；journal 记录当前
不清理（每次 tool call 一个小 JSON）。chunked / 无 Content-Length 的请求尚未用真实
网关验证；若网关拒绝，后续方案是流式写入有界临时文件并设置已知 `Content-Length`，
本轮不实现。

## 9. PR4：session artifact 读回与 Range

### 9.1 路由与访问边界

```text
GET|HEAD /v1/sessions/{id}/artifacts/{blobRef}
blobRef = "sha256:" + 64 hex        (prefix/hex 大小写不敏感，规范化为小写)
```

- accessgate 在 matrix 里声明为 session 资源上的 `session.read`（GET 与 HEAD 各一条；
  harnessapi mux 也显式注册两个方法，满足 matrix↔mux 的双向 drift 检查；gate 按方法
  匹配，漏掉 HEAD 会默认拒绝）。租户级 `media.read` 不授权该路由。
- handler 先做 `requireSession`（tenant + session 归属），再做 blob 引用/元数据校验；
  错误 session、跨租户与未知 ref 都回答同一个 404，未授权回答 403，避免存在性泄露。
- 归属有两条事实：layerfs 保留引用（`Store.Refs` 的 `Session` 字符串，负责存活/GC）
  与 `Put` 写入的 tenant+session 产生标记
  （`<layerfs root>/artifacts/owners/<hash(tenant,session)>/<sha256>`）。handler 先做
  `requireSession`（tenant + session 行），`Reader` 再同时校验产生标记与保留引用。
  session 表是 `(tenant_id, session_id)` 复合主键，且 `POST /v1/sessions` 允许客户端
  提供 `sessionId`，所以只校验仅含 session 字符串的 layerfs 引用会允许另一租户用相同
  UUID 的 session 行读取；产生标记用规范化后的 (tenant, session) 对做 key 关闭这个
  碰撞（生产是 canonical UUID；测试/嵌入的非 UUID 稳定 id 原样参与哈希）。文件写入
  路径只有层引用、没有产生标记，因此不是可读 artifact。

### 9.2 artifact 元数据（为什么不能嗅探）

layerfs 只存字节与 `(session, seq)` 引用，没有 MIME。读回要求
`Content-Type: image/png|video/mp4|...` 来自 artifact 元数据且「无元数据时拒绝，不猜」，
所以 `mediaadapter.LayerFSStore.Put` 在写 CAS 之后、写保留引用之前，按
`(tenant, session)` owner 落一条
`<layerfs root>/artifacts/owners/<hash(tenant,session)>/<sha256>.json`（与 owner
marker 同目录）：

```json
{"blobId":"sha256:...","kind":"image","mime":"image/png","size":123,"name":"..."}
```

- 元数据按 (tenant, session) 归属，不是全局内容事实：同一字节被多个租户/session 写入时
  各自保留自己的 MIME/kind/name，后写者不能覆盖先写者。reader 只读请求 tenant/session
  的 owner 目录；Alpha 零兼容，全局 `<layerfs root>/artifacts/<sha256>.json` 旧记录不
  读取、不迁移，按缺失 404。
- 只有 `agentcore.ToolRunScopeFromContext(ctx)` 存在时才写 owner 元数据与 owner marker
  （tenant 来自 scope，session 是保留 owner）；没有 scope 的调用不写任何元数据，读回
  路由本来就拒绝这种对象。
- 写入用临时文件 + rename（Windows 上 rename 覆盖失败时 remove + rename，与
  `selfupdate/settings.go` 同一回退）；file sync 后提交。
- 顺序是 CAS →（有 scope 时）metadata → owner marker → retain：崩溃在
  metadata/marker 之前留下未引用对象（GC 可回收），不会留下「会话已保留但永远
  404」的对象；任一写入失败使工具调用失败，不返回一个不可读的引用。
- MIME 在写入时用 `mime.ParseMediaType` 规范化（去掉参数）；不可解析值、非
  `image/`/`video/`/`audio/`/`application/octet-stream` 类型、通配 subtype
  （`image/*` 等与 `*/*`）、以及与 kind 家族不匹配的类型（image kind + `video/mp4`
  等）都直接使写入失败，不再回退 family 默认；`application/octet-stream` 可作为任意
  媒体 kind 的声明值；declared 为空时才按 kind 用 family 默认。`MetadataStore.Put`
  重复同一可服务性校验作为存储层不变量；读取端对既有记录重新执行同一
  `ValidateServableMime`（含 kind/family 与通配 subtype 拒绝），不一致按不可读 404。
- 元数据与归属是同一 owner 目录下的两类记录，但职责不同：元数据回答「这个 owner 声明
  的类型/名字」，产生标记回答「这个 (tenant, session) 是否产生过该对象」；读回同时
  校验产生标记、layerfs 引用与 owner 元数据。

### 9.3 Range、HEAD 与流式

- handler 设置 `Content-Type`（元数据）、`Content-Length`（ServeContent）、
  `X-Content-Type-Options: nosniff`、`Content-Security-Policy: default-src 'none';
  sandbox`、`Cache-Control: private, no-cache` 与表示级强 ETag，然后把打开的
  `*layerfs.Object` 交给 `http.ServeContent`。
- ETag 是 `"repr-"+hex(sha256(ownerKey + blobId + canonical MIME + size))`，不再用
  裸 blobId：同一字节不同 MIME/owner 是不同表示，条件请求只有完全匹配当前 ETag 才
  304；元数据变化后旧 ETag 必须 200 + 新 `Content-Type`。
- 缓存选 `private, no-cache` 而不是 `no-store`：允许私有缓存保存响应，但每次复用必须
  revalidate，保留 304 的带宽收益，同时避免 `max-age` 内元数据变化被旧缓存掩盖；
  ETag 已含 owner/表示维度，不需要额外 `Vary`。
- ServeContent 处理单段 `bytes=start-end`、`bytes=start-`、`bytes=-suffix`：
  206 + `Content-Range: bytes start-end/size`；`end` 超过 EOF 截断；起点 ≥ size 的
  越界范围 416 + `Content-Range: bytes */size`；语法非法/反向范围同样 416（不保证
  携带 unsatisfied-range 形式）。HEAD 在 mux 显式注册，与 GET 共用同一个 handler，
  只回头不回体。
- ServeContent 用 `io.CopyN` 从文件流式写响应（固定大小缓冲），不 `ReadAll`、不
  按文件大小分配；32 MiB fixture 的回归断言读回路径累计分配远小于 32 MiB（实测约
  50 KB）。

### 9.4 不做与前置

- 不做 UI/BFF（omni-v2 `omni-v2-media-generation` 另行交付）、per-input 模型覆盖、
  真实视频生成 E2E。
- 本 PR 之前写入、没有元数据记录的 layerfs 对象不可读回（404）；Alpha 零兼容，不补
  迁移、不嗅探、不回填。真实 provider E2E（图片 + 视频 + i2v）仍需部署侧 OpenAI
  videos 通道与实际计费一次，PR3 的探测证据（Magpie 无 video 模型、A6API 反爬/TLS、
  S2API `/videos` 404）记录为 PR4 的前置，而不是伪造证据。
- `image/svg+xml` 仍按 `image/*` 服务，未显式拒绝、未加 `Content-Disposition`；
  CSP `sandbox` + `nosniff` 已验证可阻断脚本，保留现状，后续如需下载语义再收紧。
- 非 canonical session UUID 的 retention 规范化、并发 last-write-wins 与 symlink
  专项测试列为后续（生产 session UUID 总是 canonical）。
