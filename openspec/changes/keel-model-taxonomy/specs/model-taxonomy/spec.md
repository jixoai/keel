# model-taxonomy — 模型类型、逐 kind 能力表与参考模型匹配

> Change keel-model-taxonomy (issue #141)。本 delta 新增 `model-taxonomy` 能力，
> 定义模型类型的一等数据结构、逐 kind 能力面、参考模型表与查询接口。
> 字段矩阵正文在 `design/model-taxonomy.md`。

## ADDED Requirements

### Requirement: 模型类型是一等数据

每个模型条目 MUST 显式声明 `kind`，取值限于
`text|image|video|realtime|decision|tts|asr|embedding|rerank`。缺少 `kind` MUST 被拒绝，
MUST NOT 默认为 `text`；未知 `kind` MUST 被拒绝并列出允许值。

`kind` MUST 决定：

- 该模型使用的能力结构（逐 kind 强类型，别的 kind 的字段是 unknown field）；
- 该模型打开的会话 surface（text→`llm`，image→`image`，video→`video`，
  realtime→`realtime`，tts/asr→`speech`，decision/embedding/rerank→`generic`）；
- Bot 的模型过滤与后续调用路由。

UI MUST 从同一份 kind 词汇渲染类型选择器，MUST NOT 在页面内硬编码类型列表。

#### Scenario: 缺省或未知类型

- **WHEN** 一个模型条目不写 `kind`，或写 `kind: "hologram"`
- **THEN** 文档载入失败，错误信息列出允许的 kind
- **AND** 该模型不会以 `text` 身份被接受

#### Scenario: 多类型共存

- **WHEN** 同一 provider 同时声明 text、image、video、realtime、tts、asr 模型
- **THEN** 每个模型按自己的 kind 解码与校验
- **AND** 一个模型的能力对象里出现别的 kind 的字段（如 text 上写 `resolutions`）时，
  该文档被拒绝为 `unknown field`

### Requirement: 逐 kind 能力表

每种 kind MUST 有独立的能力字段集，且至少覆盖：

- `text`：输入模态（text/image/audio/video/pdf）、上下文窗口、输出上限、工具调用、
  结构化输出、思考档（等级集合与默认值）；
- `image`：输入模态、分辨率列表、宽高比、最大出图数、参考图、输出格式、seed；
- `video`：输入模态、分辨率、时长区间、帧率、参考图、首帧、尾帧、音轨、输出格式；
- `realtime`：输入/输出模态（必须含 audio）、采样率、声道（`1..2`，未声明不等于 0）、
  编码、VAD、双向、打断、文本回退、工具调用；
- `decision`：输入模态、最大问题数、最大选项数、是否允许分数、输出 token 上限；
- `tts`：音色、格式、采样率、语言、流式；
- `asr`：格式、采样率、语言、流式、说话人分离、时间戳；
- `embedding`：输入模态、维度、输入 token 上限；
- `rerank`：输入模态、最大文档数、查询 token 上限、是否输出分数。

数值字段 MUST 校验范围与矛盾（负值、`min > max`、重复项、空模态列表），
且上限 MUST 与发布 schema 的数值边界同源；
思考档 MUST 取自运行时统一词汇 `off|minimal|low|medium|high|xhigh|max`；
采样率 MUST 在 8000–192000 Hz；音频编码 MUST 取自 realtime 编码词汇。

#### Scenario: 视频时长与帧率

- **WHEN** 一个 video 模型的 `durationsSeconds.minSeconds` 大于 `maxSeconds`，
  或 `fps` 含 0
- **THEN** 文档载入失败，错误点名对应字段
- **AND** 不修正为默认值

#### Scenario: 思考档不在运行时词汇

- **WHEN** 一个 text 模型的 `reasoning.levels` 含 `turbo`
- **THEN** 文档载入失败
- **WHEN** `reasoning.default` 不在 `reasoning.levels` 内
- **THEN** 文档载入失败

### Requirement: Provider 与 Model 分离

Provider MUST 只声明接入事实：`access`（凭据引用，永不是字面量）、每 kind 的
`wire{type,baseUrl,headers,job}`、以及 provider 级能力
`capabilities.nativeWebSearch` 与 `capabilities.decision`。

Model MUST 只声明 `kind`、该 kind 的能力与不透明的 `parameters`；
MUST NOT 声明端点、凭据或内置联网。

每个模型的 `providerId` MUST 指向文档内存在的 provider，且该 provider 的 `wire`
MUST 覆盖该模型的 kind。视频异步 job（`job: async`）MUST 是 provider 的 wire 事实，
MUST NOT 由模型条目声明。`parameters` MUST NOT 携带 API key/credential/authorization
一类凭据键。

#### Scenario: 模型指向不服务该 kind 的 provider

- **WHEN** 一个 image 模型的 provider 只声明了 text wire
- **THEN** 文档载入失败，错误指出该 kind 没有 wire

#### Scenario: 内置联网

- **WHEN** 一个 text 模型在自身能力里声明 `nativeWebSearch`
- **THEN** 该文档被拒绝（未知字段）；联网只能由 provider 声明

### Requirement: 破坏性 v2 模型文档

模型文档 MUST 是 `{"schemaVersion": 2, "providers": [...], "models": [...]}`。
v1 文档（`providers[].modelIds` 与 `modelRules`/`modelApiRules`/`siteRules`/
`providerModelRules`）MUST 被拒绝，错误 MUST 说明按 v2 重建配置，且 MUST NOT
提供迁移垫片或兼容读取。

顶层、provider、model、能力对象 MUST 严格解码：未知字段拒绝，尾随内容拒绝。
`(providerId, modelId)` MUST 唯一；provider id MUST 唯一。

整数拼写（`2.0`、`2e0`、`1e6`）MUST 在进入严格解码前规范化为整数字面量，使 schema
接受的整数写法在服务端同样可载入；显式 `null` MUST 被拒绝（`models[].parameters`
内部除外，那是 opaque 值内容）。据此 schema MUST 是解码器接受文档的严格超集：
解码器接受的每个文档，schema 也 MUST 接受。

schema 无法表达、只能由解码器执行的规则 MUST 逐条列明（共七条）：

1. 每个 `models[].providerId` MUST 指向文档内存在的 provider；
2. 该 provider 的 `wire` MUST 覆盖该模型的 kind；
3. `(providerId, modelId)` MUST 唯一；
4. provider id MUST 唯一；
5. `capabilities.decision` MUST 要求同一 provider 上有 decision wire；
6. `durationsSeconds.minSeconds` MUST NOT 大于 `maxSeconds`；
7. `reasoning.default` MUST 属于 `reasoning.levels`。

这七条 MUST 由 `TestSchemaAgreementGaps` 逐条断言方向（schema 接受、解码器拒绝），
且文档 MUST NOT 仅以一句「严格超集」概括而不列明缺口。

#### Scenario: 旧文档

- **WHEN** 载入一个 `schemaVersion: 1` 文档
- **THEN** 失败信息包含 `schemaVersion 1 is not supported`、重建说明与 `no migration shim`

#### Scenario: 未知字段

- **WHEN** 顶层出现 `modelRules`，或模型条目出现 `providerType`
- **THEN** 文档载入失败为 `unknown field`

### Requirement: 参考模型表与按 ID 匹配

仓库 MUST 维护一张内嵌的通用参考模型表，条目键为归一化 model id / family / aliases，
并声明 `kind`、`confidence`（`confirmed|reference`）、`source` 与能力对象。

按模型 ID 查询 MUST 按以下优先级返回最相近条目：归一化精确 → alias 精确 →
family 前缀（分隔符边界、最长优先）→ token overlap（**Jaccard 交集/并集 ≥0.6**、
共享 ≥2 词且至少 1 个非纯数字词）。未命中 MUST 返回 `matched: false` 且不带任何
能力值，MUST NOT 合成 0/false 或猜测。

相似匹配（family 与 token overlap）MUST 要求候选条目的 `kind` 与调用方声明的
`kind` 一致；跨 kind 的名称相似（如 text 查询命中 asr/image 条目）MUST 不返回，
MUST NOT 借用别 kind 的能力表。调用方未声明 `kind` 时 token overlap MUST 不命中，
且任何命中 MUST 标 `kindMatched:false`。exact/alias 是身份答案：跨 kind 的同一 id
MAY 返回该条目，但 MUST 标 `kindMatched:false`，MUST NOT 静默当作已核对事实。

纯数字重叠（如 `kling-2.1` 与 `gpt-5` 共享 `2`、`1`）MUST NOT 构成匹配。
不同 SKU（`text-embedding-3-small` vs `-large`、`gpt-4.1-mini/nano` vs `gpt-4.1`、
`claude-opus-5-5` vs `op-4-5`、`gpt-image-1.5` vs `2`、`nano-banana-pro` vs `3`）
MUST 各有自己的条目或不为 alias，身份事实 MUST NOT 互相借用。

参考条目的能力 MUST 通过与配置相同的逐 kind 校验；`confidence` 为 `reference`
的值 MUST 被消费者标注为参考值，MUST NOT 被写回配置当成确认事实。
种子表 MAY 只含 `reference` 条目。

#### Scenario: 未知模型

- **WHEN** 查询 `totally-unknown-model-zz9`
- **THEN** 结果是成功读取且 `matched:false`，没有任何 `capabilities`/`contextWindow` 字段

#### Scenario: family 匹配

- **WHEN** 查询 `deepseek-chat-0324`
- **THEN** 命中 `deepseek-chat` 条目，`matchedBy` 为 `family`

#### Scenario: 跨 kind 不借用

- **WHEN** 以 `kind=text` 查询 `gpt-4o` 或 `gemini-3-pro`
- **THEN** 不命中 asr 条目 `gpt-4o-transcribe`、也不命中 image 条目
- **AND** 以任意 kind 查询 `kling-2.1` 时因纯数字重叠而 `matched:false`

#### Scenario: 参考值标记

- **WHEN** 参考条目返回给客户端
- **THEN** 响应包含 `confidence: "reference"` 与 `source`，供界面显示「参考值」

### Requirement: 参考表查询接口

服务 MUST 提供 `GET /v1/models/reference?modelId=…[&kind=…]`：

- 支持重复 `modelId` 批量查询（每请求 ≤64），按请求顺序逐项返回；
- 可选 `kind` 参数（闭集 kind token，整批生效）；缺失 `kind` 表示「不声明类型」；
  **存在但非法**的 `kind`（未知/大小写不符/带空白/空白值/重复出现）MUST 返回 400，
  MUST NOT 被静默忽略或当作未声明；
- 命中返回 200 且带 `matched`/`matchedBy`/`kindMatched`/`reference`；
- 未命中返回 200 且 `matched:false`；`kindMatched` MUST 无条件出现在结果里
  （无声明 kind 时为 `false`），客户端不把缺省当「已核对」；
- 未声明 `kind` 时 MUST NOT 做 token-overlap 匹配；命中只可能是 exact/alias，
  并带 `kindMatched:false` 与 `reference`；未命中结果 MUST 不含任何能力字段；
- 缺失、空白或超过批量上限的 `modelId` 返回 400；
- 400 错误体 MUST 带稳定 `code`（`invalid_request`），不得只靠自然语言；
- `query` 回显 MUST 与结果的 modelId 同为裁剪（trim）后的值；
- 响应发布闭集 `kinds`，供客户端渲染类型选择器；
- 权限键 MUST 与 `GET /v1/models` 相同（`model.read`），且必须租户门控。

该接口 MUST 不返回任何凭据、provider 实例或租户文档内容。

#### Scenario: 批量

- **WHEN** 一次请求带 `modelId=gpt-5&modelId=unknown-zz&modelId=MiniMax-H3-Max`
- **THEN** 依次返回 text 命中、未命中、video 命中

#### Scenario: 按 kind 查询

- **WHEN** 请求 `modelId=gpt-4o&kind=text`
- **THEN** 结果 `matched:false`（不落到 asr 条目），响应 `kind:"text"`

#### Scenario: 权限

- **WHEN** 权限矩阵枚举全部 `/v1` 路由
- **THEN** `GET /v1/models/reference` 声明 `model.read`，路由覆盖检查无遗漏

### Requirement: OwnerBot 可配置面

模型/Provider/Bot 配置 MUST 通过权限门控的 HTTP 接口组合可达，OwnerBot MUST 经同一
接口（HTTP 客户端，后续切片提供 `keel.model.*` 查询子命令）读取参考表与模型注册表，
MUST NOT 依赖人类 UI 专属路径。

本切片 MUST NOT 声称 `keel.model.*` 子命令已可达参考表：manifest 与 CLI 是
「声明即实现」的一对，新增子命令是独立切片。在此之前，参考表经同一 HTTP 端点
（`GET /v1/models/reference`）可达，调用方用自己的 HTTP 客户端。

参考表读取 MUST 使用 `model.read`；模型文档写仍使用 `model.configure`；
两者 MUST NOT 混为一个键。

#### Scenario: 无 UI 读取

- **WHEN** 一个持 `model.read` 的调用方请求参考表
- **THEN** 不经过任何前端即可得到命中/未命中结果

#### Scenario: 子命令缺口

- **WHEN** 检查本切片的 `internal/pluginpkg/builtin/keel.model.yaml` 与 `cmd/keel/model.go`
- **THEN** 不存在读参考表的 `keel.model.*` 子命令
- **AND** 该缺口记录在 tasks 6.2 与 design §6，而不是被文档声称已可达
