# Tasks: keel-model-taxonomy

> Slice 1（本 PR）：数据结构 + 校验 + 参考表 + 查询接口。UI 与 Bot 过滤留给后续切片。

## 1. 数据契约（internal/modelkind）

- [x] 1.1 `Kind` 枚举 `text|image|video|realtime|decision|tts|asr|embedding|rerank`：
      `ParseKind` 拒绝缺失/未知；`Kinds`/`KindTokens` 发布闭集；`SurfaceKind` 把
      decision/embedding/rerank 落到 generic、TTS/ASR 共用 speech。
      Evidence: `internal/modelkind/kind.go`。
- [x] 1.2 逐 kind 能力结构：text（输入模态/上下文/输出/工具/结构化输出/思考档）、
      image（分辨率/宽高比/参考图/输出格式/seed）、video（分辨率/时长/帧率/参考图/
      首尾帧/音轨）、realtime（采样率/声道/编码/VAD/双向/打断/文本回退/工具调用）、
      decision（输入模态/输出约束）、tts（音色/格式/采样率/语言/流式）、
      asr（格式/采样率/语言/流式/时间戳/说话人）、embedding（维度/输入上限）、
      rerank（文档数/查询上限/分数）。每个结构自带 `Validate()`，`decodeCapabilities`
      是唯一构造器。`channels` 用 `*int`：未声明不解释为 0，声明值只能是 1–2。
      数值上限与 schema 同源常量（分辨率/时长/帧率/上下文/维度/文档数）。
      Evidence: `internal/modelkind/capabilities.go`、`modality.go`。
- [x] 1.3 wire 契约：`openai-chat-completions|openai-responses|anthropic-messages|
      openai-images|openai-videos|openai-audio-speech|openai-audio-transcriptions|
      openai-realtime|openai-embeddings|cohere-rerank|demo`；每种 kind 只接受自己的
      wire 子集；`job` 只在 `openai-videos` 上合法且必填；realtime 允许 ws/wss。
      凭据引用词汇与 `internal/modelcfg`/`internal/host` 同形，headers 拒绝凭据、
      允许任意非凭据头（如 repo 自己的 `anthropic-version`）。
      Evidence: `internal/modelkind/wire.go`、`vocabulary_test.go:
      TestSecretRefVocabularyMatchesHost`。
- [x] 1.4 词汇 pin（外部测试包，生产导入图不变）：`ReasoningLevels` ↔ agentcore
      思考档、`AudioEncodings` ↔ `modelprovider.AudioEncodings()`、`secretRefPattern`
      ↔ `internal/host` 租户文档语法、`Kind.SurfaceKind()` ↔ `modelcfg` 的
      `SurfaceKind*` 常量。
      Evidence: `internal/modelkind/vocabulary_test.go`。

## 2. v2 文档（破坏性）

- [x] 2.1 `Document{schemaVersion, providers[], models[]}`；`LoadDocument` 严格解码
      （未知键拒绝、尾随内容拒绝、`UseNumber`）；逐 provider/model 校验后做引用与
      唯一性校验（provider 存在、wire 覆盖 kind、`(providerId,modelId)` 唯一）；
      `providers`/`models` 必填、条目上限与 schema `maxItems` 一致。
      `Document.Validate()` 自身校验 `schemaVersion == 2` 与必填数组（手搓文档也
      不能绕过版本门）。
      Evidence: `internal/modelkind/document.go`、`document_test.go:
      TestDocumentValidateChecksTheVersion`。
- [x] 2.2 v1 文档拒绝并给重建说明（`no migration shim`）；版本先用宽松探针读取，
      再进严格解码，所以**真实 v1 文档**（`providers[].modelIds` + `modelRules`）
      拿到重建说明而不是 `unknown field "modelRules"`；缺 `schemaVersion`、非 2 的
      版本同样拒绝。
      Evidence: `document_test.go: TestLoadDocumentRejectsLegacySchema`、
      `TestLoadDocumentRejectsTheRealLegacyCatalog`（读真实
      `internal/modelcfg/catalog/builtin.json` 并断言完整消息）、
      `TestLoadDocumentRejectsAnUnversionedV1Document`。
- [x] 2.3 `parameters` 是不透明对象；API key/credential/authorization 等键被拒，
      凭据不能借参数落地。schema 用 `propertyNames.not.pattern`（名字不能匹配），
      不是 `not.propertyNames`（那会把 `{}` 判错）。
      Evidence: `document_test.go: TestProviderWireCoherence`、
      `schema_test.go: TestSchemaParametersCredentialRule`。
- [x] 2.4 多 kind fixture：一个文档覆盖全部 9 种 kind 的 provider 与模型。
      Evidence: `internal/modelkind/testdata/models.v2.json`。
- [x] 2.5 机器可读配置 schema `schema/models.v2.schema.json`（JSON Schema 2020-12）：
      形状/枚举/区间/逐 kind 能力/凭据引用形状/参数禁凭据；headers 允许任意非凭据名
      （`additionalProperties: {"type":"string"}`）且凭据名 `maxLength: 0`；`baseUrl`
      必填（demo 除外）、demo 不带 `baseUrl`、`job` 只在 video wire；跨条目引用
      （provider 存在、wire 覆盖 kind、唯一性）由 Go 解码器负责并在 schema description
      写明。`Schema()`/`ValidateSchemaDocument()` 暴露给编辑器与插件；按 kind 选择
      能力结构用 `allOf` + `if/then`。
      Evidence: `internal/modelkind/schema.go`、`schema/models.v2.schema.json`。
- [x] 2.6 schema 与解码器同源测试：`TestSchemaAcceptsTheFixture`、
      `TestSchemaAndDecoderAgree`（结构变异两边都拒，含 `{}`/混合键 `parameters`、
      良性 `anthropic-version` header、`channels: 0`、数值上限、`baseUrl`/demo/`job`、
      缺失顶层数组）、`TestSchemaAgreementGaps`（解码器独有规则逐条登记方向）、
      `TestSchemaHeadersRule`、`TestSchemaLeavesReferentialIntegrityToTheDecoder`、
      `TestSchemaVersionGate`、`TestSchemaCoversEveryKind`。
      方向是「schema 是解码器接受文档的严格超集」。
      Evidence: `internal/modelkind/schema_test.go`。

## 3. 参考表

- [x] 3.1 `reference/models.json` 内嵌表：DeepSeek/Qwen/OpenAI/Anthropic/Gemini 文本，
      加 qwen-image/gpt-image/nano-banana/wan、MiniMax/Veo/happyhorse、realtime/TTS/ASR、
      embedding/rerank、decision 种子；每条带 `confidence` 与 `source`。不同 SKU 各有
      条目（`text-embedding-3-small/large`、`gpt-4.1-mini/nano`、
      `claude-opus-5-5`/`haiku-5-5`、`gpt-image-1.5`/`2`、`nano-banana-pro`/`3`），
      身份事实不互相借用。
      Evidence: `internal/modelkind/reference/models.json`。
- [x] 3.2 匹配 exact → alias → family 前缀（最长优先）→ token overlap
      （**Jaccard ≥0.6**、共享 ≥2 词、≥1 非纯数字词、kind 一致）；未命中
      `matched:false` 且不带能力值。纯数字重叠、跨 kind 名称相似都不得命中。
      Evidence: `reference.go`、`reference_test.go:
      TestReferenceTokenOverlapIsJaccard`、`TestReferenceLookupRefusesCrossKindCandidates`、
      `TestReferenceNumericOnlyOverlapIsNotAMatch`、`TestReferenceKindMatchedFlag`。
- [x] 3.3 参考条目与配置共用逐 kind 校验；`confidence` 只允许 confirmed|reference，
      种子表全 reference；重复 modelId/family 拒绝。
      Evidence: `reference_test.go: TestReferenceValuesAreMarked`、
      `TestLoadReferenceRejectsInvalidEntries`。
- [x] 3.4 `ModelReference(modelID)`（无 kind）与 `ModelReferenceForKind(modelID, kind)`
      是服务形式；`ReferenceMatch` 带 kind/matchedBy/kindMatched/confidence/source。
      `kindMatched` 无条件序列化（不是 omitempty），消费者不必把缺省当已核对。
      Evidence: `reference.go`。

## 4. HTTP 面

- [x] 4.1 `GET /v1/models/reference?modelId=…[&kind=…]`（批量 ≤64，按请求顺序返回）：
      命中 200 带 `matched/matchedBy/kindMatched/reference`，未命中 200 `matched:false`；
      缺参/空参/超批/未知 kind 400 且带稳定 `code: "invalid_request"`；无租户 401。
      响应带 `kinds` 闭集供客户端渲染类型选择器；`query` 回显与结果为同一 trim 后的 id。
      Evidence: `internal/harnessapi/model_reference.go`、`model_reference_test.go`。
- [x] 4.2 权限矩阵 `model.read`（与 `GET /v1/models` 同键），路由覆盖检查通过。
      Evidence: `internal/accessgate/matrix.go`、`internal/httpapi/route_matrix_test.go`。

## 5. 门禁

- [x] 5.1 `gofmt -l` 空、`go vet ./...`。
- [x] 5.2 `go test -race -p 1` 覆盖 `internal/modelkind`、`internal/harnessapi`、
      `internal/accessgate`、`internal/httpapi`。
- [x] 5.3 `openspec validate keel-model-taxonomy --strict`。
- [x] 5.4 证据目录 `evidence/`：测试输出摘要与字段矩阵指针。

## 6. Follow-up（不在本 PR）

- [ ] 6.1 Provider 编辑器/模型编辑器改用 v2 文档（按 kind 渲染参数面）。
- [ ] 6.2 Bot 模型选择器按 `kind` 过滤；OwnerBot 增 `keel.model.*` 查询子命令
      （manifest + `cmd/keel/model.go`），本 PR 的端点已带 `kind` 参数可直接消费，
      但子命令本身未实现。
- [ ] 6.3 #133：Bot 媒体模型写面、`MediaSelection`、`openai-videos` 异步 job、
      artifact 读回（消费本 change 的 `kind` 与 `wire.video.job`）。
- [ ] 6.4 v1 → v2 重建向导与 release notes 的升级说明。
- [ ] 6.5 逐 kind 端到端路由测试（text/image/video/realtime/speech/embedding/rerank
      各一条真实调用链）。
- [ ] 6.6 UI 分类与 Bot 按 kind 过滤的首屏验收（依赖 6.1/6.2）。
