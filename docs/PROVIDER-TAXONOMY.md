# PROVIDER-TAXONOMY — Provider 七大类与二级分类

> 单源文档（change `keel-provider-taxonomy`，issue #372）。字段与校验的唯一真值在
> `internal/modelcfg/taxonomy.go`；本文只解释词汇、派生表、一级/二级归属、
> first-class 与 deferred 的判据和后续切片，不复制实现。
>
> 与 `docs/MODEL-CATALOG.md`（v1 运行时配置面）、`design/model-taxonomy.md`
> （v2 模型文档 `kind`/能力表）的关系：那张是**单个模型能做什么**，本文是
> **Provider 端点属于哪一类**。两者是两个轴，见 §3 的桥接表。

## 1. 三个词汇为什么需要一张表

本仓历史上出现了四套 provider/model 类型词汇，各自为政：

| 词汇 | 位置 | 形状 | 校验 |
|---|---|---|---|
| family token | `internal/modelcfg`（`ProviderConfig.Type`） | `llm\|realtime\|image\|video\|tts\|stt\|decision\|generic` + 插件家族 | **开放**：只查形状（`providerTypePattern`），未知家族落到 `generic` surface，不是错误 |
| registry type id | `internal/modelprovider`（`BuiltinTypeIDs`） | `llm\|realtime\|image\|video\|decision\|tts\|stt` + 插件声明 | 类型 id 形状 + 插件声明归属 |
| adapter family | `internal/mediaadapter` / `internal/mediawiring`（`Family*`） | `image\|video\|tts\|stt\|decision` | 常量，无独立校验 |
| model kind | `internal/modelkind`（v2 文档 `kind`） | `text\|image\|video\|realtime\|decision\|tts\|asr\|embedding\|rerank` | **闭集**，未知一律拒绝 |
| client dialect | `web/src/surfaces/registry.ts` | `chat\|voice\|t2i\|t2v\|text-to-speech\|…` | 客户端 alias 表 |

后果：`audio` 不是 family（tts 与 stt 是两个互不相关的家族挤在同一 surface）；
`decision` 与 `rerank` 是同一能力家族（SystemOne）的两个 kind 却无共同分类；
**没有任何地方能表达「这是一个做 i2i 的 image provider」**——也就是 #372 要求的
二级分类；settings UI 只能从 family 字符串猜。

本 change 引入**闭集七大类 + 闭集二级分类**作为第二个轴。它不替换 family token：
family 仍是路由事实（开放、插件可声明、未知不降级），taxonomy 是分类事实（闭集、
未知即非法）。

## 2. 七大类与二级分类

| kind | 二级分类（first-class ✓ / deferred ✗） | 传输 / 形态（现状） |
|---|---|---|
| `llm` | `chat` ✓、`reasoning` ✓、`code` ✓、`vision` ✓、`ocr` ✗ | HTTP 同步 + SSE 流 |
| `realtime` | `voice` ✓、`omni` ✗ | WebSocket（`websocket`；`webrtc` 已在词表中声明，但本仓未实现） |
| `image` | `t2i` ✓、`i2i` ✓、`inpaint` ✗、`upscale` ✗ | HTTP 同步（openai-images / task-job 轮询） |
| `audio` | `asr` ✓、`tts` ✓、`voice-clone` ✗、`music` ✗ | HTTP 同步（speech / transcriptions） |
| `embedding` | `text` ✓、`multimodal` ✗ | HTTP 同步（openai-embeddings） |
| `systemone` | `moderation` ✓、`guardrail` ✓、`classification` ✓、`rerank` ✓、`scoring` ✓ | 同步低延迟判别（decision adapter / cohere-rerank） |
| `video` | `t2v` ✓、`i2v` ✓、`v2v` ✗、`lip-sync` ✗ | 异步 job：轮询（openai-videos `job: async`；task-job）或 webhook（无 wire） |

一级/二级全部为闭集：

- 一级：`ProviderKind`，7 个 token，`ParseProviderKind` 拒绝未知／缺失／带空白／大小写不符；
- 二级：`Subcategory`，每个 token **只属于一个 kind**，`DeclaredSubcategory(kind, raw)`
  拒绝「别 kind 的 token」（错误点名 owning kind）与重复项；
- `ParseSubcategory` 保留完整词表（含 deferred）：只有**声明**才拒绝 deferred。

## 3. 与 model kind 的桥接（两个轴不是一回事）

`kind`（v2 文档）回答「这个模型产出什么」，`ProviderKind` 回答「这个 Provider 端点属于
哪一类」。桥接是纯函数 `ProviderKindForModelKind`：

| model kind | provider kind |
|---|---|
| `text` | `llm` |
| `image` | `image` |
| `video` | `video` |
| `realtime` | `realtime` |
| `decision` | `systemone` |
| `rerank` | `systemone` |
| `tts` | `audio` |
| `asr` | `audio` |
| `embedding` | `embedding` |

`internal/modelkind` 的外部测试 `TestProviderKindCoversEveryModelKind` 钉住两个方向：
每个 model kind 都有 provider kind，且每个 provider kind 都有模型 kind 可达。新增一个
model kind 而不加映射会直接失败。

## 4. first-class 与 deferred 的判据

判据是**本仓有没有承载它的形状**（wire、能力字段或请求结构），不是厂商是否支持：

| deferred | 缺什么 |
|---|---|
| `ocr` | 无 OCR wire／模式（附件分发明确不做 OCR 抽页） |
| `omni` | `RealtimeCapabilities` 只接受 `text\|audio` 输入输出 |
| `inpaint` | `ImageRequest` 与 `ImageCapabilities` 没有 mask 字段 |
| `upscale` | 无 scale／超分参数或 wire |
| `voice-clone` | `TTSCapabilities` 只有预置音色清单，无克隆端点 |
| `music` | 无非实时音乐／音效 wire |
| `multimodal` | embeddings wire 只有文本输入 |
| `v2v` | 视频 wire 只接受一个 image 输入参考，不接受视频 |
| `lip-sync` | 无 lip-sync 参数或 wire |

其余全部 first-class：至少一个 wire + 一个能力／请求形状能表达它。

规则：**词表发布 deferred，但文档不得声明 deferred**。声明一个 deferred 二级分类会被
拒绝并列出该 kind 的可声明集合——声明不能声称一个没有任何东西服务的能力。

## 5. 文档形状与派生

Provider 条目与 model rule 的 `config` 可带可选块：

```json
"taxonomy": {"kind": "image", "subcategories": ["t2i", "i2i"]}
```

- 严格解码：`source`、`tier` 之类成员是 `unknown field`；缺 `kind` 拒绝；
  `subcategories` 必须为数组。
- 缺省 = **从 family 派生**，所有历史文档语义不变。
- 租户 provider patch 走同一套校验（稀疏 patch 不能存下运行时会拒绝的声明）。

派生表 `ClassifyFamily`（只收本仓已经在用的 token）：

| family token | kind | 派生的二级分类 |
|---|---|---|
| 缺省（空） | `llm` | —（legacy 默认） |
| `llm` / `text` | `llm` | — |
| `realtime` | `realtime` | — |
| `image` | `image` | — |
| `video` | `video` | — |
| `audio` | `audio` | — |
| `tts` | `audio` | `tts` |
| `stt` / `asr` | `audio` | `asr` |
| `embedding` | `embedding` | — |
| `decision` / `systemone` | `systemone` | — |
| `rerank` | `systemone` | `rerank` |
| `generic`、插件家族、未知 token | —（`kind:""`，`source:"unclassified"`） | — |

**客户端方言不是服务端 token**：`chat`、`voice`、`t2i`、`t2v`、`text-to-speech` 等
只存在于 `web/src/surfaces/registry.ts`。这张服务端表故意不含它们（§6 的后续切片是让
客户端改为读服务端发布的词表）。

派生只填 token 自己点名的二级分类；`image`、`video`、`llm`、`systemone` 这类一个家族
服务多种二级分类的，派生只给 kind，不给二级分类（那是指定，不是从名字能推出来的事实）。

## 6. 运行时视图与冲突处理

`ProviderView.Taxonomy` 与 `ModelView.Taxonomy` 都发布：

```json
{"kind":"audio","subcategories":["tts"],"source":"derived"}
```

- `source`：`declared`（文档声明）／`derived`（从 family 推出）／`unclassified`（家族在
  七大类之外）；
- 模型继承：模型什么都不声明 → 继承 provider 的已解析 taxonomy；模型声明自己的 family
  （`providerType`）→ 从该 family 重推；模型声明 `taxonomy` → 用它。

**冲突不降级**：声明的 kind 与已分类家族矛盾时，保留 family 推导结果，在 settings 视图
`taxonomy.kind` 上记一条 issue，**不清除** `Executable` / `Selectable`——执行的是 wire
家族。`TestTaxonomyConflictKeepsTheEntryExecutable` 钉住这一点。

**开放家族不降级**：`generic` 与插件家族照旧可执行，只是发布 `kind:""` 与
`source:"unclassified"`，绝不猜一个 kind。`TestUnclassifiedFamilyKeepsEveryProviderExecutable`
与 `TestBuiltinAndDemoCatalogsStayExecutable` 钉住内置目录与 demo provider 全部仍可执行。

### 6.1 七大类与 family/surface 的对照（迁移参考）

七大类不改变既有 surface 映射（`SurfaceKindForType`）：`llm→llm`、`realtime→realtime`、
`image→image`、`video→video`、`audio` 两个 speech 行→`speech`、
`embedding`/`systemone`→`generic`（其中 systemone 的 decision 模型可执行但不可选，见
`sessionSelectableFamily` 的注释）。taxonomy 只增加一层分类，不搬动面板。

## 7. 发布面

`GET /v1/models`（既有 `model.read`，无新路由、无新权限键）新增 `taxonomy` 块：

- `kinds[]`：七个 kind，按展示序，每个带 `subcategories[]`，每项带 `firstClass`；
- `familyTokens[]`：派生表，按 kind 再按 token 排序（确定性输出）。

客户端必须从这个块渲染 kind 选择器，而不是硬编码列表；deferred 项渲染为「暂不可用」
而不是隐藏。

## 8. 后续切片（不在本 lane）

1. **UI 读取发布词表**（另一个 lane 持有 `web/src/screens/settings*`）：
   settings 从 `/v1/models.taxonomy` 渲染 kind／二级分类选择器，写回落进
   `taxonomy` 块；同时把 `web/src/surfaces/registry.ts` 的 client alias 表退化为
   只读兼容层，最终删除。
2. **deferred 二级分类逐个落地**：各自加 wire／能力字段／请求结构（OCR 模式、inpaint
   mask、upscale 参数、克隆端点、music/SFX wire、embeddings 图像输入、V2V 输入、
   lip-sync 参数），落地后把该 token 从 `deferredSubcategories` 移除并在 §4 表中改记
   first-class。
3. **v2 文档（`internal/modelkind`）是否显式带上 taxonomy 位置**：今天两者是桥接而非
   合并；若 Owner 要求收敛，再单独提案。
4. **webhook 视频形态**：Owner 列表里视频有「异步任务轮询 / Webhook」，本仓只有轮询
   （openai-videos `job: async` 与 task-job）。webhook 回调是一个独立 wire，不在本 lane。

## 9. models.csv 目录的 kind / 二级分类映射

公开模型库 `github.com/jixoai/models-json`（钉住 commit
`df47dbd9e3fc16cab2e09978bb608f3fa9aac996` / release `v2026.12.27.2`；
见 `docs/MODEL-CATALOG.md` §9）通过 `dist/models.csv`（41 列 / 700 行 / 42
providers）直接
使用 Keel 的七大类词表，Keel 内嵌其快照并把每个条目的声明映射进现有
`Taxonomy`：

| models-json `kind` | Keel `ProviderKind` | CSV 目录中出现的 first-class 二级分类 |
|---|---|---|
| `llm` | `llm` | `chat`、`reasoning`、`vision`（`code` 不由上游派生） |
| `realtime` | `realtime` | `voice` |
| `image` | `image` | `t2i`、`i2i` |
| `audio` | `audio` | `asr`、`tts` |
| `embedding` | `embedding` | `text` |
| `systemone` | `systemone` | `rerank`（`decision` 模型不命名二级分类） |
| `video` | `video` | `t2v`、`i2v` |

- 目录的 `kind` 必须恰好是这七个之一；每个 `subcategories[]` token 必须属于
  该 kind 且是 first-class（`DeclaredSubcategory` 校验，deferred token 不允许
  出现在目录行里）。`LoadCSVCatalog`（嵌入与刷新共用）对全部 700 个模型逐一
  校验，目录内容不合法则 fail closed；`manifest.catalog.kinds` 的七类计数必须
  与 CSV 逐行统计一致。
- 解析到 `ModelView.Taxonomy` 时 `Source` 为 `declared`：目录行本身就是逐模型
  声明，而不是从 family token 猜出的 `derived`。目录模型的 `providerType` 也
  由 kind 派生并保持兼容：`llm`/`realtime`/`image`/`video`/`embedding` 同名，
  `audio` 按二级分类落到 `tts`/`stt`（否则 `audio`），`systemone` 含 `rerank`
  用 `rerank`、否则用 `decision`；因此声明 kind 与 family 派生 kind 一致，不会
  产生 `taxonomy.kind` 冲突 issue。
- 内嵌目录的七个 kind 映射与 `ProviderKind`/`Subcategory` 闭集由
  `internal/modelcfg/csv_catalog_test.go`（`TestEmbeddedCSVTaxonomyCountsMatchKinds`
  等，含各 kind 条目计数 429/27/71/118/6/10/39）钉住。
- 客户端仍从 `GET /v1/models` 的 `taxonomy` 块渲染选择器；目录映射不改变
  first-class/deferred 集合或既有文档声明语法。
