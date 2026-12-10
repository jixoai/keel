# 模型类型分类与能力参考表（issue #141）

> T0 地基。本文先定数据结构，界面跟随数据；本 PR 只落 schema、校验、参考表与
> 查询接口，Provider 编辑器 / 模型编辑器 / Bot 选择器是后续切片。
>
> 字段与校验的唯一真值在 `internal/modelkind/`；本文只记录字段矩阵、分层规则
> 与取舍，不复制实现。旧 `internal/modelcfg`（schemaVersion 1）仍是当前服务形态，
> 但**不是**新文档的兼容目标：新文档没有 v1 兼容垫片，v1 文档在 v2 载入器里
> 直接拒绝（alpha 零兼容）。

## 1. 三类事实的分层

| 层 | 含义 | 例子 | 写在哪 |
|---|---|---|---|
| **provider-level** | 接入事实：协议、鉴权、端点、跨模型共享的集成能力 | `wire.{kind}.type/baseUrl/headers`、`access`、`nativeWebSearch`、视频异步 job | `providers[]` |
| **model-level** | 该模型能做什么、参数面、请求约束 | `kind`、输入模态、上下文/输出上限、工具/结构化输出、分辨率、时长、音色 | `models[]` |
| **reference-only** | 仓库维护的通用参考值，不是本部署的确认事实 | 常见上下文/输出、默认分辨率/时长/帧率、音色清单 | `internal/modelkind/reference/models.json` |

硬规则：

1. **内置联网是 provider 级事实**，不是模型级能力。Provider 的搜索工具集成由
   `providers[].capabilities.nativeWebSearch` 声明；模型条目没有这个字段。
2. Provider 定义 wire/auth/endpoints；模型条目定义 kind/capabilities/params。
   一个模型只能引用一个 provider，且该 provider 必须为这个 `kind` 声明 wire。
3. Bot 只按 `kind` 过滤/选择，不在 UI 里按模型名或 provider 名特判。
4. 参考表的值必须带 `confidence: reference`；消费者显示「参考值」，不得把它
   当成本地确认事实或直接写回配置。未命中的模型返回 `matched:false`，不编造
   任何能力值。

## 2. ModelKind

`kind` 是模型的唯一分类入口；缺少或未知一律拒绝。扩展方式是新增常量、能力
结构与 wire 协议，而不是在 UI 里加分支。

| kind | session surface | 典型 wire | 说明 |
|---|---|---|---|
| `text` | `llm` | `openai-chat-completions` / `openai-responses` / `anthropic-messages` | 文本对话，可声明图片/音频/视频/PDF 输入 |
| `image` | `image` | `openai-images` | 图片生成/编辑，可吃参考图 |
| `video` | `video` | `openai-videos` | 视频生成；异步 job 是 provider 级 wire 事实 |
| `realtime` | `realtime` | `openai-realtime` | 双向音频/文本，含 VAD 与打断 |
| `decision` | `generic` | `openai-chat-completions`（System One 适配器另有协议） | 决策端点：输入模态 + 输出约束，不是会话 |
| `tts` | `speech` | `openai-audio-speech` | 文本转语音：音色/格式/采样率/语言/流式 |
| `asr` | `speech` | `openai-audio-transcriptions` | 语音转文本：格式/采样率/语言/流式/时间戳 |
| `embedding` | `generic` | `openai-embeddings` | 向量化：维度、输入上限 |
| `rerank` | `generic` | `cohere-rerank` | 重排：文档数/查询上限/分数输出 |

`embedding` 与 `rerank` 由字段矩阵（OpenRouter 的 embeddings / rerank 目录与
`modelprovider` 的开放 family 词汇）证成，因此纳入同一机制；Qwen Token Plan
不提供它们，不影响 kind 的通用性。

## 3. 字段矩阵

图例：**P** = provider-level，**M** = model-level，**R** = 参考表默认值
（reference-only），**—** = 不适用。

| kind | 输入模态 | 输出 | 上下文/输出上限 | 工具/结构化输出 | 思考档 | 分辨率/宽高比 | 时长/帧率 | 参考图/首尾帧 | 音频轨 | 采样率/编码/声道 | VAD/双向/打断/文本回退 | 音色/语言 | 格式/流式 | 维度/文档数 | provider 级事实 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `text` | M | M（文本） | M（R 常见值） | M | M | — | — | — | — | — | — | — | — | — | **P** `nativeWebSearch` |
| `image` | M | M（图片） | — | — | — | M（R 常见档） | — | M `referenceImage` | — | — | — | — | M 输出格式 | — | **P** images wire |
| `video` | M | M（视频） | — | — | — | M（R 常见档） | M（R 常见档） | M `referenceImage` / `firstFrame` / `lastFrame` | M `audioTrack` | — | — | — | M 输出格式 | — | **P** videos wire；`job: async` |
| `realtime` | M | M（文本+音频） | — | M（工具调用，可选） | — | — | — | — | M | M | M | — | — | — | **P** transport（websocket/webrtc） |
| `decision` | M | M（约束 JSON） | — | M（输出约束） | — | — | — | — | — | — | — | — | — | — | **P** adapter/protocolVersion |
| `tts` | M（文本） | M（音频） | — | — | — | — | — | — | — | M | — | M | M | — | **P** speech wire |
| `asr` | M（音频） | M（文本） | — | — | — | — | — | — | — | M | — | M | M（含时间戳/说话人） | — | **P** transcription wire |
| `embedding` | M | M（向量） | M（输入上限） | — | — | — | — | — | — | — | — | — | — | M（维度） | **P** embeddings wire |
| `rerank` | M | M（分数） | — | — | — | — | — | — | — | — | — | — | — | M（文档数/查询上限） | **P** rerank wire |

逐 kind 的字段（与 `internal/modelkind/capabilities.go` 一一对应）：

| kind | model-level 字段 |
|---|---|
| `text` | `input[]`（text/image/audio/video/pdf）、`contextWindow`、`maxOutputTokens`、`toolCall`、`structuredOutput`、`reasoning{levels,default}` |
| `image` | `input[]`、`resolutions[{width,height}]`、`aspectRatios[]`、`maxImages`、`referenceImage`、`outputFormats[]`、`seed` |
| `video` | `input[]`、`resolutions[{width,height}]`、`durationsSeconds{min,max}`、`fps[]`、`referenceImage`、`firstFrame`、`lastFrame`、`audioTrack`、`outputFormats[]` |
| `realtime` | `input[]`、`output[]`、`sampleRatesHz[]`、`channels`（`1..2`，未声明 ≠ 0）、`encodings[]`、`vad`、`duplex`、`interruption`、`textFallback`、`toolCall` |
| `decision` | `input[]`、`maxQuestions`、`maxOptions`、`allowScores`、`maxOutputTokens` |
| `tts` | `voices[]`、`formats[]`、`sampleRatesHz[]`、`languages[]`、`streaming` |
| `asr` | `formats[]`、`sampleRatesHz[]`、`languages[]`、`streaming`、`diarization`、`timestamps` |
| `embedding` | `input[]`、`dimensions`、`maxInputTokens` |
| `rerank` | `input[]`、`maxDocuments`、`maxQueryTokens`、`scores` |

参考来源：

- OpenRouter `/api/v1/models`：`architecture.input_modalities` /
  `output_modalities`、`context_length`、`top_provider.max_completion_tokens`、
  `supported_parameters[]`、`pricing`、`supported_voices`、`reasoning.supported_efforts`。
  字段密度高，但不照抄：OpenRouter 是目录事实，Keel 需要 provider/model 分离与
  按 kind 的强类型校验。
- Qwen Token Plan：文本 1M 上下文、图片/视频/TTS/ASR 独立端点、视频 480P/720P/
  1080P、3–15 秒、带音轨；说明「类型决定端点与参数面」。
- Magpie / omni-v1：图片 `gpt-image-2.5`、视频 `MiniMax-H3-Max` 等路由 id；
  媒体模型清单是镜像常量，说明需要仓库内参考表而不是运行时猜测。
- ZCode `~/.zcode/v2/config.json`：`limit{context,output}`、
  `modalities{input,output}`、`reasoning{enabled,variants,defaultVariant}`。

## 4. 参考模型匹配

`ModelReference(modelID)` 的优先级：

1. **exact**：归一化后的 model id 与条目 `modelId` 精确相等；
2. **alias**：与条目 `aliases[]` 精确相等；
3. **family**：归一化后的 model id 以 `family` 为前缀（分隔符边界），
   例如 `deepseek-chat-0324` → `deepseek-chat`；
4. **token-overlap**：按 `[a-z0-9]` 切词后的**交集/并集（Jaccard）≥ 0.6**、
   至少共享 2 个词，且至少 1 个共享词不是纯数字，例如
   `anthropic-claude-sonnet-4-5-latest` → `claude-sonnet-4-5`。
   度量是 Jaccard，不是 query 覆盖率：条目的 id/family/aliases 词表更大时，
   query 覆盖率会高估相似度（这条漂移由 `TestReferenceTokenOverlapIsJaccard` 钉住）。
   纯数字重叠（`kling-2.1` 与 `gpt-5` 只共享 `2`、`1`）不是身份，不得命中。

**kind 一致是相似匹配的前提**：family 与 token-overlap 只在「声明的 kind 与条目
kind 相同」时命中；跨 kind 的名称相似（`gpt-4o` ↔ `gpt-4o-transcribe` 的 asr 条目、
`gemini-3-pro` ↔ `gemini-nano-banana-3` 的 image 条目）不得借用别 kind 的能力表。
没有声明 kind 时 token-overlap 一律不命中（名字相似不陈述类型）。exact/alias 是
身份答案：跨 kind 的同一个 id 仍返回该条目，但响应带 `kindMatched:false`，让消费者
自己裁决，不会静默当作已核对的事实。

归一化：小写、去 vendor 前缀（`vendor/`）、`.`/`_` 归为 `-`、折叠连续分隔符。
未命中返回 `matched:false`，`reference` 字段缺省；**不返回 0/false 伪造值**。
命中条目的 `confidence` 只有 `confirmed`（厂商精确发布）与 `reference`
（近似/家族级）两种；种子表全部标 `reference`。不同 SKU 各有自己的条目
（`text-embedding-3-small` 不借用 large 的 3072 维，`gpt-4.1-mini`/`nano` 不借用
`gpt-4.1` 的条目），身份事实不互相借用。

参考表是仓库维护的 JSON（`internal/modelkind/reference/models.json`），内嵌进
二进制；条目按 kind 复用同一套能力校验，避免参考表与配置 schema 漂移。

## 5. 破坏性 v2 文档

新文档 `schemaVersion: 2`，只有三个顶层键：`schemaVersion`、`providers`、
`models`。v1 文档（没有 `kind`、用 `modelRules`/`modelIds` 表达模型）由
`LoadDocument` 直接拒绝：

```
schemaVersion 1 is not supported: rebuild the configuration in the schemaVersion 2
model document (providers[].wire + models[].kind/capabilities); no migration shim
```

新示例（完整可载入版本见 `internal/modelkind/testdata/models.v2.json`）：

```json
{
  "schemaVersion": 2,
  "providers": [
    {
      "id": "a6api",
      "name": "A6API",
      "access": {"type": "api-key", "env": "A6API_KEY"},
      "wire": {
        "text": {"type": "openai-chat-completions", "baseUrl": "https://api.a6api.com/v1"},
        "image": {"type": "openai-images", "baseUrl": "https://api.a6api.com/v1"},
        "video": {"type": "openai-videos", "baseUrl": "https://api.a6api.com/v1", "job": "async"}
      },
      "capabilities": {"nativeWebSearch": true}
    }
  ],
  "models": [
    {
      "id": "deepseek-v4.1-flash",
      "providerId": "a6api",
      "kind": "text",
      "capabilities": {
        "input": ["text", "image"],
        "contextWindow": 1000000,
        "maxOutputTokens": 128000,
        "toolCall": true,
        "structuredOutput": true,
        "reasoning": {"levels": ["low", "medium", "high"], "default": "medium"}
      }
    }
  ]
}
```

校验边界：

- 顶层/Provider/Model/能力对象均严格解码，未知字段报 `unknown field`（错字不能
  静默变成能力）。
- 版本先读后严格解码：`LoadDocument` 先用宽松探针读 `schemaVersion`（以及 v1 的
  顶层键 `modelRules`/`modelApiRules`/`siteRules`/`providerModelRules`/`selection`），
  再进严格解码。真实 v1 文档因此拿到重建说明，而不是 `unknown field "modelRules"`。
- `providers`/`models` 必填（`[]` 是合法的空集合）；`(providerId, modelId)` 唯一，
  provider id 唯一；条目数上限与 schema 的 `maxItems` 一致（4096 / 8192）。
- `kind` 必填且属于上表；能力对象按 kind 解码，别的 kind 的字段（例如 text 上写
  `resolutions`）是 `unknown field`。
- 每个模型引用的 provider 必须存在，且 provider 的 `wire` 必须覆盖该 kind。
- 模态/分辨率/时长/采样率/声道/思考档等按 kind 校验范围；矛盾值（min > max、
  负数、空模态）拒绝。`channels` 用 `*int` 区分「未声明」与「声明 0」：声明值只能是
  1–2，未声明不解释为任何声道数。
- `parameters` 是不透明 JSON 对象，只做对象校验，不执行表达式。

机器可读配置 schema 在 `internal/modelkind/schema/models.v2.schema.json`
（JSON Schema 2020-12，`modelkind.Schema()` / `ValidateSchemaDocument`）。它与
Go 解码器分工明确，方向是「schema 是解码器接受文档的严格超集」：**解码器接受的
每一个文档，schema 也必须接受**（编辑器才不会拦下服务端会收下的文档）。

第一方向（schema ⊇ decoder，两边都可能拒绝）由 `TestSchemaAndDecoderAgree` 与
`TestSchemaNeverRejectsADecoderAcceptedDocument` 双向钉住：

| 规则 | schema | Go 解码器 |
|---|---|---|
| 形状、枚举、区间、逐 kind 字段、凭据引用形状、未知字段、参数不带凭据 | ✅ | ✅ |
| `providers`/`models` 必填、`baseUrl` 必填（demo 除外）、demo 不带 `baseUrl`、`job` 仅在 video wire | ✅ | ✅ |
| headers 允许任意非凭据名（凭据名只能为空值）、数值上下限、令牌/名称的空白与大小写规则 | ✅ | ✅（同一批常量与模式） |
| 整数拼写（`2.0`/`2e0`/`1e6`）与显式 `null`：schema 接受整数拼写、拒绝成员 `null`；解码器在进入严格解码前做同一规范化与拒绝 | ✅ | ✅（`normalizeJSONForms`） |

第二方向（**decoder ⊃ schema**：schema 表达不了、只能由解码器执行的七条规则）。
这七条不在 schema 里，是因为 JSON Schema 没有 `$data` 引用、也不能在一个对象内比较
兄弟字段。每一条都在 `TestSchemaAgreementGaps` 里逐条登记，并断言方向是「schema
接受、解码器拒绝」：

| # | 解码器独有规则 | 为什么 schema 表达不了 |
|---|---|---|
| 1 | 每个 `models[].providerId` 必须指向存在的 provider | 需要跨条目引用另一条目的 `id` |
| 2 | 该 provider 的 `wire` 必须覆盖该模型的 kind（wire 覆盖该 kind） | 条件依赖模型指向的 provider |
| 3 | `(providerId, modelId)` 必须唯一 | 数组条目的唯一性约束 |
| 4 | provider id 必须唯一 | 同上 |
| 5 | `capabilities.decision` 需要同 provider 上有 decision wire | 条件是 wire map 的兄弟键 |
| 6 | `durationsSeconds.minSeconds ≤ maxSeconds` | 同对象内数值比较 |
| 7 | `reasoning.default` 必须属于 `reasoning.levels` | 成员值属于兄弟数组 |

`channels ≥ 1` 原先也只在解码器，现在 `*int` + schema `minimum: 1` 两边都拦，
所以不在上表（上表只列仍无法表达的部分）。

`TestSchemaAgreementGaps` 是该缺口清单的机器形式；
`TestSchemaLeavesReferentialIntegrityToTheDecoder` 把跨条目那一半显式钉在解码器，
schema 的 `description` 也写明这一点；`TestSchemaCoversEveryKind` 钉住
「Go 词汇 / schema kind 枚举 / 每 kind 的 wire 槽位」三者不漂移；
`TestDocContractEnumeratesTheGaps` 要求本文列出这七条，文档不能只写一句「严格超集」。

## 6. OwnerBot 与权限面

模型/Provider/Bot 配置本来就是权限门控的 API 组合：

| 面 | 路由 / 工具 | 权限 |
|---|---|---|
| Provider 设置读 | `GET /v1/providers`、`GET /v1/models`、`GET /v1/settings/models` | `model.read` |
| 模型文档写 | `PUT/DELETE /v1/settings/models` | `model.configure` |
| Provider 探针 | `POST /v1/providers/{id}/test` | `model.configure` |
| **参考表查询（新增）** | `GET /v1/models/reference?modelId=...&kind=...` | `model.read` |
| Bot 配置 | `POST/PATCH /v1/bots`（媒体字段见 #133） | `bot.create` / `bot.manage` |
| OwnerBot 工具 | `internal/pluginpkg/builtin/keel.model.yaml` 的 `keel.model.*` | 同上，经 HTTP |

因此参考表不是人类 UI 专属：OwnerBot 用 `model.read` 调同一 HTTP 端点即可。
`kind` 是本 PR 的查询参数（整批生效）；**`keel.model.*` 的查询子命令本 PR 没有新增**
——manifest（`internal/pluginpkg/builtin/keel.model.yaml`）与 `cmd/keel/model.go`
是「声明即实现」的一对，新命令要带自己的 CLI 与 manifest 变更，列为后续切片
（tasks 6.2）。在它落地前，OwnerBot 只能经通用 HTTP 工具读同一端点；本 PR 不声称
`keel.model.*` 已可达参考表。

本 PR 只新增查询端点；Provider 编辑器、模型编辑器、Bot 过滤、OwnerBot 子命令
留给后续切片。

## 7. 与 #133（Bot 媒体路由）的接口

- `kind: image | video` 是 Bot 媒体选择器的唯一过滤依据；
  `bot.imageModel` / `bot.videoModel` 必须指向对应 kind 且 enabled/executable 的模型。
- 视频异步 job 是 **provider-level wire 事实**：`wire.video = {type:
  "openai-videos", job: "async"}`；模型条目只声明分辨率/时长/帧率/参考帧/音轨。
  适配器（A6API 的 `resolution`、`seconds` 字符串等）属 wire 实现，不进 schema。
- #133 的媒体引用解析（`sha256:` / `https:` / `data:`）与 artifact 读回是运行时
  路由，不是模型能力；参考表不声明它们。
- 模型不可用（disabled / 错 family / 无法执行）时 Bot 媒体路由 fail-closed，
  与本 schema 的 `kind` + `executable` 事实一致，不静默换模型。

## 8. 本次交付边界

本 PR（slice 1）：

- `internal/modelkind`：Kind、per-kind 能力结构、严格 v2 文档载入/校验、v1 拒绝；
- `internal/modelkind/reference`：种子参考表 + exact/alias/family/token 匹配
  （Jaccard + kind 一致）；
- `GET /v1/models/reference?modelId=...&kind=...`（`model.read`，稳定 `code`）+ 权限矩阵；
- 测试：round-trip、未知 kind/字段、逐 kind 校验、匹配优先级与度量、kind 一致、
  未知不编造、reference 标记、HTTP 端点、schema/解码器双向一致表、词汇 pin。

后续切片：Provider 编辑器与模型编辑器改用 v2 文档；Bot 按 kind 过滤；#133 的
媒体路由/异步视频/artifact 读回；OwnerBot `keel.model.*` 查询子命令；
v1 → v2 的一次性升级说明进入 release notes。
