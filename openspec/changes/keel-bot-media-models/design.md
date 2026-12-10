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

### SQLite（append-only v20）

`internal/store/sqliteadapter/schema.go`：

```go
{version: 20, statements: tenantSchemaV20}
```

```sql
ALTER TABLE bots ADD COLUMN media_models TEXT NOT NULL DEFAULT '{}'
```

- 不能改写 v11 的 `CREATE TABLE bots`（append-only 规则 + 已发布文件的 checksum 校验）。
- 迁移 `tenantSpec.version` 19 → 20；`sqliteadapter` 的 v19→v20 升级测试按既有
  `schema_v18_test.go` 结构新增。
- `sqlite_identity.go`：`botColumns` 常量加列、`scanBotSQLiteProfile` 多扫一列、
  create/update/RETURNING 六个语句同步；`sqlite_bot_grants.go` 的 UPDATE 同步。

### 记录默认值

`validateBotRecord` 把 nil/空 `MediaModels` 归一为 `{}` 的 `json.RawMessage`，两套后端
写同一字节形状（`{}` 而非 NULL），读回扫描不会因列 NULL 失败；SQLite 的
`NOT NULL DEFAULT '{}'` 与 PG 的 `NOT NULL DEFAULT '{}'::jsonb` 对齐。

## 3. HTTP 写面与校验

- `botWriteRequest` 增加 `Media *botteam.MediaModels`。
- 合并规则写在 `botRecordFrom`：`Media == nil` → 保持 `existing.MediaModels`；否则整体替换
  （`json.Marshal` 后落库）。`null` 在 Go 的指针解码里与缺省同义（`*botteam.MediaModels`
  保持 nil），所以 `media: null` 与缺省同义——与 `defaultModel` 的当前契约一致
  （`DefaultModel *ModelRef` 同样的指针，`null` 早就是 no-op；本次不借机发明第二种语义）。
  「清除单家族」由空引用表达：`ModelRef` 是值类型，某家族给
  `{providerId:"", modelId:""}` 就是 `IsZero()` 的零值 → `Normalized` 后视为未设置，
  `omitzero` 序列化时整家族消失；给半引用则是 `incomplete_model` 400（不是清除）。
- 目录校验新增 `s.cfg.Models`/`s.catalog()` 读取：

```go
// validateBotMediaModels 是媒体引用的目录校验。
// catalog == nil → 只做形状校验（与 validateHarnessTools 同一缺口策略）。
func (s *Server) validateBotMediaModels(media botteam.MediaModels) error
```

规则：每个完整引用 `Find(providerID, modelID)`（或按 `ProviderViews` 精确匹配）必须
存在、`ProviderType` 等于家族、`Enabled && Executable`。错误用
`botteam.ValidationError` + `FieldError{Field: "media.image"|"media.video"}`，HTTP 侧
沿用 `writeValidationError`（400 + `fields`）。POST 与 PATCH 两条路径调用同一个函数，
且都在写库之前。
- 读取：`botView` 增加 `Media botteam.MediaModels \`json:"media,omitzero"\``，`botViewOf`
  解码 `record.MediaModels`（坏 JSON 按空，与 `defaultModel` 的 best-effort 一致）。
- CLI：`botView` 镜像字段；`keel bot update` 在只改一个家族时从 `current` 合并另一个
  （否则整体替换会清掉未提及的家族），与现有 `defaultModel`/`harness` 的合并注释同一
  理由。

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

## 5. 不做的部分（PR2–PR4 的边界）

- 不改 `mediawiring.chooseModel`：`media` 引用**尚未**参与运行时选择；本 PR 后写入一个
  引用不会改变任何一次生成用到的模型。PR2 引入 `MediaSelection` context + route map。
- 不改视频 wire（同步 `POST /videos/generations`）：PR3。
- 不新增 `GET /v1/sessions/{id}/artifacts/{sha256:...}`：PR4。
- 不在本 PR 写 UI（web BFF 是 omni-v2 侧的 `omni-v2-media-generation`）。

## 6. 迁移版本冲突预案

#66（PR #136，开放中）占用 SQLite tenant v20。两侧都 append-only：先合者占 v20，后合者
rebase 后顺延版本号并保持自己的 DDL 原文不变——不允许以「合并后语义等价」为由改写对方
已发布的迁移文本（checksum 会拒绝）。
