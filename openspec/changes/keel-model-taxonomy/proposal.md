# Proposal: keel-model-taxonomy

> 立项：issue #141（Owner 的 T0）。坐标 issue #133 的 Bot 媒体路由。
> 字段矩阵与取舍见 [design/model-taxonomy.md](../../../design/model-taxonomy.md)。

## Why

Provider 层现在只识别文本模型：`internal/modelcfg` 的 v1 文档用 `modelIds` 列名字，
能力是文本中心的 `properties{contextWindow,inputFormat,outputFormat,supportsToolCall,…}`，
`decision` 是唯一有专属配置的家族，图片/视频/TTS/ASR 只能借 `providerType` 字符串挤在
同一张能力表上。后果：

- 类型不是一等数据：Bot 过滤、UI 分类、调用协议都只能按 provider 名或模型名猜；
- 图片/视频没有分辨率、时长、帧率、参考帧、音轨这些自己的参数面，只能塞进请求补丁；
- 音频模型没有音色/格式/语言/采样率，realtime 没有 VAD/双向/打断；
- 未知模型要么被当成纯文本，要么被 UI 硬编码成特例。

#133 已经证明这条路走不通：Bot 没有媒体模型字段、`mediawiring` 只能取 family 第一个
enabled 模型、视频 wire 是同步的。要让媒体路由、Bot 过滤和 UI 分类都成立，先得把
**模型类型 + 能力表 + 参考表**变成数据。

## What Changes

- **新增 `internal/modelkind`**：`Kind` 枚举（`text|image|video|realtime|decision|tts|asr|embedding|rerank`），
  每种 kind 一套能力结构（`TextCapabilities`、`ImageCapabilities`、`VideoCapabilities`、
  `RealtimeCapabilities`、`DecisionCapabilities`、`TTSCapabilities`、`ASRCapabilities`、
  `EmbeddingCapabilities`、`RerankCapabilities`），逐 kind 强类型校验。
  未知 kind / 缺失 kind 一律拒绝，不做默认。
- **破坏性 v2 文档**：`{schemaVersion:2, providers[], models[]}`。Provider 只声明
  `access` + 每 kind 的 `wire{type,baseUrl,headers,job}` + `capabilities.nativeWebSearch`；
  模型声明 `kind` + 该 kind 的 `capabilities` + 不透明的 `parameters`。
  v1 文档（`modelIds`/`modelRules`）被 `LoadDocument` 拒绝并给出重建说明，**无迁移垫片**。
- **内置联网是 provider 级事实**：`providers[].capabilities.nativeWebSearch`，
  模型条目没有这个字段。
- **视频异步 job 是 provider 级 wire 事实**：`wire.video = {type:"openai-videos", job:"async"}`；
  模型只声明分辨率/时长/帧率/参考帧/音轨。与 #133 的 `openai-videos` 异步 job 对齐，
  避免同一事实在模型与 provider 各存一份。
- **参考模型表**：`internal/modelkind/reference/models.json`（仓库维护、内嵌二进制），
  按归一化 model id 匹配：exact → alias → family 前缀 → token overlap
  （**Jaccard 交集/并集 ≥0.6**、≥2 共享词、≥1 非纯数字词）。相似匹配要求 kind 一致；
  未声明 kind 时 token overlap 不命中，跨 kind 的 exact/alias 标 `kindMatched:false`。
  纯数字重叠与跨 kind 名称相似不得命中。每条带 `confidence`（`confirmed|reference`）
  与 `source`；种子表全部 `reference`；不同 SKU 各有条目，身份事实不互相借用。
  未命中返回 `matched:false` 且不带任何能力值，**不伪造 0/false**。
- **查询接口**：`GET /v1/models/reference?modelId=…[&kind=…]`（可批量，≤64），权限
  `model.read`（与 `GET /v1/models`/`GET /v1/providers` 同键）。响应同时发布 kind 词汇，
  客户端据此渲染类型选择器，不在页面里硬编码。400 体带稳定 `code`。
- **不等价于旧文档的并发存在**：本 PR 是地基切片，`internal/modelcfg`（v1）仍是运行时
  实际读取的配置；v2 文档载入器、自定义 kind 的 wire 契约与参考表先落地，Provider
  UI / 模型编辑器 / Bot 过滤 / OwnerBot 子命令 / #133 媒体路由在后续切片切换读取面。

## Impact

- 新增能力：`model-taxonomy`（类型分类、能力表、参考表、查询接口）。
- 新增代码：`internal/modelkind/`（kind、modality、capabilities、wire、document、
  reference、`reference/models.json`、`testdata/models.v2.json`），
  `internal/harnessapi/model_reference.go`。
- 修改：`internal/harnessapi/settings.go`（注册路由）、`internal/accessgate/matrix.go`
  （权限矩阵）。
- 不改：`internal/modelcfg` 的运行时解析、任何前端、Bot 选择器、媒体路由。
- 兼容：alpha 零兼容。v1 文档被明确拒绝；release notes 写「重建配置」。
- 证据：`openspec/changes/keel-model-taxonomy/evidence/`（测试输出、字段矩阵链接）。

## Follow-up slices（不在本 PR）

1. Provider 编辑器与模型编辑器改用 v2 文档（读 `wire`/`kind`，按 kind 渲染参数面）。
2. Bot 模型选择器按 `kind` 过滤；`bot.imageModel`/`bot.videoModel` 落到 #133。
3. OwnerBot `keel.model.*` 查询子命令（manifest + CLI）；本 PR 只提供端点，命令行入口
   未实现，文档不得声称已可达。
4. #133：Bot 媒体模型写面、运行时 `MediaSelection`、`openai-videos` 异步 job、
   artifact 读回；本 change 只提供 `kind` + wire `job` 的 schema 锚点。
5. v1 → v2 的一次性重建向导（明确是重建，不是迁移）。
6. 逐 kind 端到端路由测试与 UI 分类验收（依赖 1/2）。
