# Design: keel-model-taxonomy

> 字段矩阵、逐 kind 字段表、参考来源与取舍的唯一正文在
> [`design/model-taxonomy.md`](../../../design/model-taxonomy.md)。
> 本文只记四个实现决策与它们的边界。

## 1. 为什么新增 `internal/modelkind` 而不是改 `internal/modelcfg`

`internal/modelcfg` 是 v1 文档的解析器（`modelRules`/`modelApiRules`/`siteRules`/
`providerModelRules` + `ProviderConfig.ModelIDs`），它的解析顺序、baseline 判定、
`Resolution`/`ModelView` 投影被设置页、探针、CLI 和运行时同时读取。把 kind 塞进
它的 `Properties` 会要求所有下游在同一提交里改读法，否则 kind 只是个装饰字段。

因此：

- `internal/modelkind` 是**新文档的纯数据契约**：只做 decode/validate/匹配，不做 IO、
  不依赖 store/HTTP/plugin；
- 它不导入 `internal/modelcfg`，也不被 `modelcfg` 导入，两个包可以并行存在一整个切片；
- 后续切片把运行时读取面切到 `modelkind.Document` 时，`modelcfg` 的 v1 路径整体退役
  （alpha 零兼容），而不是长期双写。

## 2. Provider 与 Model 的字段边界

| 事实 | 落在 | 理由 |
|---|---|---|
| wire 协议、baseUrl、静态 headers | `providers[].wire[kind]` | 同一 provider 可同时服务 text/image/video；协议由接入决定，不由模型决定 |
| 视频 job 模式（async/sync） | `providers[].wire.video.job` | #133 的 A6API 异步 job 是端点行为；同一模型家族可能被同步端点服务 |
| 鉴权引用 | `providers[].access` | 凭据是 provider 资产，永不出现在模型条目 |
| 内置联网 | `providers[].capabilities.nativeWebSearch` | 搜索工具是账号/端点集成，不是某个模型的能力 |
| decision 适配器/协议版本 | `providers[].capabilities.decision` | System One 后端是 provider 侧选择 |
| 输入模态、上下文/输出、工具、结构化输出、思考档 | `models[].capabilities`（text） | 逐模型事实 |
| 分辨率/宽高比/参考图/首尾帧/时长/帧率/音轨 | `models[].capabilities`（image/video） | 逐模型参数面 |
| 采样率/声道/编码/VAD/双向/打断/文本回退 | `models[].capabilities`（realtime） | 逐模型能力 |
| 音色/格式/采样率/语言/流式 | `models[].capabilities`（tts/asr） | 逐模型能力 |
| 请求补丁（厂商方言） | `models[].parameters` | 不透明的每模型旋钮，禁止携带凭据 |

校验把这两组绑在一起：每个模型的 `providerId` 必须存在，且该 provider 的 `wire`
必须覆盖该模型的 kind（`modelkind.Document.Validate`）。这样「provider 是终点」
的旧错误不会以另一种形式回来。

## 3. 参考表的匹配与「不伪造」

匹配顺序 exact → alias → family 前缀（分隔符边界、最长 family 优先）→
token overlap（**Jaccard 交集/并集 ≥0.6**、共享 ≥2 词且至少 1 个非纯数字词）。
未命中是 `{matched:false}`，`reference` 为 nil，响应里没有任何能力值。

度量是 Jaccard 而不是 query 覆盖率：后者在条目的 id/family/aliases 词表更大时高估
相似度。`TestReferenceTokenOverlapIsJaccard` 用同一查询分别固定两种度量的结论。

相似匹配还要求 kind 一致：`gpt-4o`、`gemini-3-pro` 曾按 token overlap 命中 asr /
image 条目，借用别 kind 的能力表。现在 family/token overlap 只在条目 kind 与声明
kind 相同时命中；没有声明 kind 时 token overlap 不命中。exact/alias 是身份答案，
跨 kind 时仍返回条目但标 `kindMatched:false`。纯数字重叠（`kling-2.1` ↔ `gpt-5`
的 `2`、`1`）不再算匹配，`TestReferenceLookupRefusesCrossKindCandidates` 逐条钉住。
种子表里不同 SKU 各有条目（`text-embedding-3-small` 不借用 large 的 3072 维等），
身份事实不互相借用。

参考条目与配置共用同一套逐 kind 校验（`ReferenceEntry.Validate` 调
`decodeCapabilities`），所以表里写一个 text 条目带 `resolutions` 会像配置一样被拒绝。
条目 `confidence` 只允许 `confirmed|reference`；种子表全部 `reference`，
且 `TestReferenceValuesAreMarked` 钉住这一点，避免参考值被当成确认事实。

## 4. HTTP 面与权限

`GET /v1/models/reference?modelId=…&kind=…` 是只读、租户门控、`model.read`。它不是
新权限：`GET /v1/models`、`GET /v1/providers`、`GET /v1/settings/models` 已经都是
`model.read`，参考表只是同一读权限下的另一份数据。写面（Provider/模型文档）仍是
`PUT/DELETE /v1/settings/models` 的 `model.configure`，本 PR 不动。

`kind` 是整批生效的可选参数：未知 token 返回 400。400 体带稳定 `code`
（`invalid_request`），`query` 回显与结果同为 trim 后的 id。

OwnerBot 本 PR **没有**读参考表的 `keel.model.*` 子命令：manifest 与
`cmd/keel/model.go` 是「声明即实现」的一对，新增命令应作为独立切片带自己的 CLI
与 manifest 变更（tasks 6.2）。在它落地前，OwnerBot 只能用自己的 HTTP 客户端调用
同一端点；文档不得声称 `keel.model.*` 已可达参考表。

## 5. 失败模式

| 输入 | 结果 |
|---|---|
| 真实 v1 文档（`providers[].modelIds` + `modelRules`） | 拒绝：`schemaVersion 1 is not supported … no migration shim`（版本先读，不报 `unknown field "modelRules"`） |
| 缺 `providers`/`models` 数组 | 拒绝：`providers is required` / `models is required` |
| `Document.Validate()` 手搓 v1/空版本文档 | 拒绝：`schemaVersion N is not supported` |
| 缺 kind / 未知 kind | 拒绝：`kind is required` / `kind "x" is not a model kind` |
| 能力对象带别的 kind 字段 | 拒绝：`unknown field "resolutions"` |
| provider 缺该 kind 的 wire | 拒绝：`kind "image" has no wire on provider "a6api"` |
| `channels: 0` | 拒绝：`channels 0 must be between 1 and 2`（`*int` 区分未声明与 0） |
| 参考表未知模型 / 跨 kind 名称相似 / 纯数字重叠 | 200 + `matched:false`（不是错误，不带事实） |
| 参考表条目能力与 schema 漂移 | 载入期 panic（内嵌表是构建错误，不是运行期降级） |
| schema 与解码器不一致 | 测试失败：结构规则双向走 `TestSchemaAndDecoderAgree` / `TestSchemaNeverRejectsADecoderAcceptedDocument`，解码器独有七条规则在 `TestSchemaAgreementGaps` 逐条登记方向，文档缺口由 `TestDocContractEnumeratesTheGaps` 钉住 |
