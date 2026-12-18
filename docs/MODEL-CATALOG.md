# MODEL-CATALOG — 模型目录：凭据、发现、逐模型事实与价格

> 本文是 provider/model 配置层的单源说明（change `keel-model-catalog`）。
> 字段与代码的唯一真值仍是 `internal/modelcfg`（解析/校验）与
> `web/src/data/model-catalog.ts`（界面派生）；本文只解释词汇、默认值、
> 边界与取舍，不复制实现。
>
> 产品参照：Pi（`docs.pi.dev/latest/models-configuration`）、Magpie
> （yetone/magpie，逐模型上下文/输出与预设、分层与闲时价格、免费标记、
> provider 编辑器）、ZCode（zai-org/ZCode，OpenAI/Anthropic provider 接入、
> 大上下文与 input/cached/output 价格）。三者只作**产品参照**，不是可从之
> 直接抄的代码约定。
>
> **v2 模型类型层**（change `keel-model-taxonomy`，issue #141）另立
> `internal/modelkind` 与 `design/model-taxonomy.md`：模型**类型**（text/image/
> video/realtime/decision/tts/asr/embedding/rerank）成为一等数据，每类型有自己的
> 能力面，provider 与 model 分离（wire/auth vs kind/capabilities），并带一张
> 参考模型表与 `GET /v1/models/reference` 查询。v2 文档是破坏性的
> （`schemaVersion: 2`），v1 文档不迁移；本文件仍描述 v1 运行时读取面。

## 1. 字段词汇

模型配置的文档层是 `modelcfg` 的稀疏补丁（JSON Merge Patch：缺省继承、
`null` 清除、具体值替换、数组整体替换）。层级固定为
`modelRules → modelApiRules → siteRules → providerModelRules`，同层内后者
覆盖前者；`providerModelRules` 以精确 `(providerId, modelId)` 命中，是"逐模型"
编辑（界面「参数」对话框）写入的那一层。

| 字段 | 类型 | 含义 | 默认 / 未声明 | 空值语义 |
|---|---|---|---|---|
| `enabled` | bool | 该模型是否可执行/可选 | `true` | `false` 保留并给出 issue |
| `providerType` | token | 模型家族（覆盖 provider 家族） | 继承 provider（缺省 `llm`） | 只能缺省，不能 `""` |
| `properties.contextWindow` | int | 上下文 / 最大输入（tokens） | 无 → 不完整（`>0` 才可执行） | `0` 视为不完整 |
| `properties.inputFormat.{text,image,video,audio,pdf}` | bool | 可接受的输入模态 | 全 `false` | 逐键布尔 |
| `properties.outputFormat.{text,image,video,audio}` | bool | 产出模态（无 `pdf`） | 全 `false`（llm/realtime 必须 `text`） | 逐键布尔 |
| `properties.supportsToolCall` | bool | 工具调用（运行时工具门已强制） | `false` | — |
| `properties.supportsJsonSchemaOutput` | bool | JSON Schema 输出 | `false` | — |
| `properties.supportsNativeWebSearch` | bool | 原生联网搜索 | `false` | — |
| `options.reasoningLevel` | `{values[], map}` | 思考档位与请求补丁 | 无 → 不完整 | — |
| `options.maxOutputTokens` | `{max, map}` | 单次输出上限 | 无 → 不完整 | — |
| `pricing.currency` | ISO-4217（3 位大写） | 币种 | 无 → 界面只显示数字 | 不发明符号 |
| `pricing.input` / `output` / `cacheRead` / `cacheWrite` | number ≥0 | 每 **1M tokens** 的价格 | `undefined` = 未声明 | `0` 是真实价格，不是未声明 |
| `pricing.free` | bool | 免费/零价标记 | `false` | 只用于展示与徽章 |
| `pricing.notes` | string ≤200 字符、无换行 | 备注（闲时折扣、来源） | 无 | 只用于展示 |

`pricing` 与 Pi 的 `cost{input,output,cacheRead,cacheWrite}`、Magpie 的
tiered/off-peak 价格、ZCode 的 input/cached/output 三档对位：四档是
input/output/cacheRead/cacheWrite，单位统一为 **每 1M tokens**（各厂商价目表
的通用单位）。`pricing` 属于**契约侧**的产品事实：它不进
`modelprovider.ModelDescriptor`（该契约明确"计费属于契约侧"），不进运行时
请求补丁，不参与可执行性判定。免费模型用 `free: true` 表达；`input=0 且
output=0` 也按免费展示，但文档里保留声明的数字。

**未知键一律拒绝**（`unknown field "inputPrice"`），包括 `cost` 这种别名：
Alpha 零兼容，旧方言不保留垫片。

### 1.1 provider 的 `api.wire`：媒体族传输选择器

provider 的 `api` 块除 `type`/`baseUrl`/`headers` 外可声明可选的 `wire`。它只在
`type: image` / `type: video` 上有意义，唯一接受值是 `"task-job"`（异步任务式媒体
wire：submit → `GET {base}/tasks/{id}` → `result` URL）。缺省/空值 = 现有行为：
图片走同步 OpenAI-images wire、视频走 openai-videos 异步 job wire。未知 token 与
「在非媒体 family 上声明 wire」都在解析时拒绝，不会被当成缺省值静默接受；工具
schema 不新增 `wire`/`model` 参数（wire 是部署配置，不是模型选择）。

模态声明是**执行事实**：附件分发按 `properties.inputFormat` 决定原生 part
还是文本块；未声明任何输入模态的模型按纯文本处理。`GET /v1/models` 的
`enforcement.media` 因此为 `true`（与 modality-input 车道对齐），客户端不再
把它当"仅记录"。

### 1.2 `decision` 族：能力端点，不是会话模型

`type: decision`（System One 0.2.0：`state` + 类型化 `questions` → `answers`）是
**能力端点**，不是对话模型：

- 配置后模型是 executable 的，但 `selectable` 恒为 `false`：模型选择器不提供它
  （`internal/modelcfg` 的 `sessionSelectableFamily`）。
- 它不能担任 Captain：Captain gate 要求文本模型（`Bot.ModelKind=text` 且默认模型
  family=`llm`），decision 家族与 `modelKind=decision` 都被拒绝。decision Bot 也
  不能成为任何会话的主体：generic session create、trigger fire、sub-agent spawn
  与继承子会话共用所有权 seam，在写 session 行前按大小写不敏感比较（兼容历史
  `"Decision"`/`"DECISION"` 行）拒绝，返回 typed
  `decision_model_not_session_subject`；`POST /v1/bots/{id}/invoke` 另在入口提前
  返回同一 typed 400。
- Captain/worker 通过 `decision_ask` 工具调用：问题类型 `noul|choice|score`
  （TypeSafe 额外支持 `box`）。`box` 要求 `top`/`bottom`/`left`/`right` 四个边
  全部显式出现且为非退化矩形（`top < bottom`、`left < right`），并显式携带
  `0..1` 的 `confidence`；缺边、越界、零面积/倒置或缺失 confidence 都是契约
  错误，不会被补成默认框。策略（`mode`/`failPolicy`/`threshold`）来自绑定，
  模型不能改写。`/v1/decisions/ask`（mediagw 归一化端点）只接受
  `choice|predicate|score`；bbox 能力仅存在于 `decision_ask` 的 TypeSafe
  System One 路径，该端点对 `box` 返回可读 400。
- 该工具需要权限 `decision.ask`；无凭据 fail-closed（typed
  `missing_credentials`）。远程 http(s) 图像 URL 在保存/调用前拒绝；`state`
  里的 data URL 原样进入请求内存（不在此解码），工具结果只保留 provider 的
  typed answers，不写回图像或凭据。
- 4.1 不含 Desk 帧/layerfs 引用解析，也不提供有界流式图像读取：这些由 4.2a
  的 `vision_ground` 工具提供，见 `docs/VISION-GROUNDING.md`。本节只描述
  `decision_ask` 当前的引用/内存边界。

## 2. 默认值与"未声明"

- 字段缺失 = 继承（规则层）或未声明（最终视图）。界面把后者显示为
  **未声明**，不显示 0：`上下文未声明 · 输出未声明`、
  `价格未声明`（带 `notes` 时是 `价格未声明（notes）`）。`contextWindow=0`
  与 `maxOutputTokens.max=0` 是 resolver 的"不完整"默认值，界面同样按未声明
  显示，绝不把 0 当成事实。
- 编辑器的空白字段 = 清除：表单打开时按 `/v1/providers` 的解析事实回填，
  所以清空后保存写入 `null`（上下文、输出上限、思考档），或对价格字段逐项写
  `null`。未改动的字段不写；**未改动任何字段的保存是 no-op**（不写文档），
  避免空白对话框把能力写成全 `false` 或把思考档写成 `null`。
- `modelprovider.ModelDescriptor` 的 128k/16k 是 **discovery 契约**的默认
  （Pi 同样如此），不属于本文的文档词汇；`modelcfg` 的可执行性仍要求
  `contextWindow > 0` 与 `maxOutputTokens.max > 0`。
- 视图里 `pricing` 缺失以 `omitempty` 省略；客户端据"字段不存在"渲染未声明，
  与 `free`/零价区分。

## 3. 凭据：引用词汇 + 直接录入 + 掩码预览

### 3.1 引用词汇（严格、闭合）

模型文档的 `access.ref` 只接受引用，**永远不接受字面量**：

- `${NAME}` / `env:NAME` → 环境变量名（`modelcfg` 与 `internal/host` 同一正则，
  由 `TestSecretRefVocabularyMatchesHost` 钉住）；
- `secret:NAME` → 租户密钥库条目；
- `access.env` 同类（只放环境变量名）。

解析顺序（`provider-credentials` spec，两处同一判定）：显式 `ref` → 环境变量
已设置 → 租户同名 secret（内置 provider 的 env 名兼作 secret 名）→
进程级 legacy key → 失败（fail closed，不发空凭据）。

### 3.2 直接录入（UI 便利，不产生字面量）

`PUT /v1/settings/providers/{id}/credential`：

1. 校验 provider id 与 body（`{"value": string}`，严格解码）。这里的 id 语法是
   **该路由自己的**窄语法（1–128 个字母/数字/`.`/`_`/`-`，以字母或数字开头），
   比 models 文档的 identifier 语法（`modelcfg.validateIdentifier`：任意非空白
   token）更窄——路由要从 id 派生一个可被文档引用的密钥名；
2. **空值拒绝**：`value is required: a blank field never erases a stored
   credential`——忘掉一个凭据只有显式删除 secret 一种路径；
3. 派生**稳定**名字 `provider_<id>`（`[A-Za-z0-9_]` 以外的字符换成 `_`）。
   清洗不是单射（`a.b` 与 `a-b` 都会变成 `a_b`），所以**发生过清洗或超长截断**
   的 id 追加一个 8 位摘要后缀（`provider_<sanitized>_<digest>`），两个 provider
   永远不共用一行；未改写的 id 仍保持 `provider_<id>`，重复写入同一行、不累积；
4. 交给现有加密租户密钥库（AES-256-GCM `SecretBox`，AAD 绑定 tenant+name）；
5. 只回答 `{providerId, secretName, secretRef: "secret:<name>", preview,
   updatedAt}`。

客户端拿到 `secretRef` 后写进文档的 `access.ref`，再走 `PUT
/v1/settings/models`。因此**字面量从不进入模型文档**，也不进日志、错误、
事件或界面状态：编辑器里的一次性输入框在服务端接受后立即清空，之后只显示
预览。

### 3.3 掩码规则（精确边界）

`store.SecretPreview`：

- 凭据 **rune 数 > 18** → `first6 + "…" + last6`；
- **≤ 18** → 固定掩码 `••••••••`（无前缀、无后缀）；
- 按 **码点** 计数（CJK/emoji 不按字节或 UTF-16 单元）；18 是全掩码、19 是
  第一个可预览长度（`18` 时 6+1+6 的可见部分与全值重合，所以边界取
  `>18`）。

预览在**写入时**计算并贴合到行（`tenant_secrets.preview`，additive、
nullable）。读取路径（列表、PUT 响应）只带预览，**永不**返回明文、长度、
hash 或任何其它可猜事实。旧行（`preview IS NULL`）的列表投影为空字符串，
界面显示 **已保存**，不反推。

## 4. 实时模型发现（B）

**不新增发现栈**：复用已有的 provider 探针
`POST /v1/providers/{id}/test`（`modelcfg.ProviderProbe`，
`servicehost.ProbeProvider` → `provider.FetchRemoteModels`）。

- 请求是各协议最便宜的 `/models`（Anthropic 为 `/v1/models`），凭据在**服务端**
  按与 attempt 相同的顺序解析，客户端从不见到 key；
- 结果是一份测量值：`ok`、`status`（`ready|needs_auth|unreachable|invalid_config`）、
  `latencyMs`、`modelCount`、`models[]`（上游 id，排序去重）、`modelDetails[]`（逐模型
  能力与来源，见 4.1）、`error`（从不含 URL/凭据）；
- 失败的测量仍是 200 `ok:false`；只有"探测根本跑不起来"（未知 provider 404、
  未接线 501）才是错误。

### 4.1 能力回填（issue #76）

`modelDetails[]` 在模型清单之外回答"每个模型能做什么"，每条记录形如
`{modelId, displayName?, contextWindow, maxOutputTokens, supportsReasoning,
reasoningLevels[], supportsImage, supportsTools, source}`。`models` 仍是纯 id 数组，
既有调用方不受影响；新调用方读 `modelDetails`。

**解析优先级**（逐项合并，不覆盖整行）：

| 层 | 来源 | `source` |
|---|---|---|
| 1 | 文档里对该模型已有的精确能力声明：无 glob 的 `modelRules` / `modelApiRules` / `siteRules`（`siteRules` 还须匹配归一化 baseUrl）、`providerModelRules`；按解析器顺序合并后只取它真正声明的组。glob 在任一层都只命名家族，不算精确声明；`null` 是 clear 而非声明 | `user` |
| 2 | 上游 `/models` 条目发布的字段 | `upstream` |
| 3 | 内置目录对该模型的记录（按 provider id，其次按同协议 + 同 model id 匹配） | `catalog` |
| 4 | 保守默认：128K 上下文 / 4K 输出 / 无思考 / 纯文本 / 无工具 | `heuristic` |

`source` 是该行**最强贡献层**，不是"整行都来自它"的断言；例如一行可为
`upstream` 而输出上限由目录补全。没有任何一层描述过的模型必须标
`heuristic`，界面显示「未识别，可编辑」，绝不把保守默认当成探测事实。

精确层与 baseline 是同一份判断：命中无 glob 的 `modelRules` / `modelApiRules` /
`siteRules` 或 `providerModelRules` 的模型 `Baseline=false`，执行侧不再隐藏它的
上下文窗口（只有 glob 命中的模型仍是 baseline，窗口被隐藏）。glob 本身不算声明，
但它对已声明组的覆盖/清除按合并后的有效配置归类：已声明组被后续家族规则 clear 时
按 clear 处理。用户行（`source: user`）上被显式 clear 的组报告执行值（上下文/输出
`0`、能力 `false`），不能回落成目录的猜测；如果整份文档对该模型只有 clear、没有
任何声明组，这一行不算用户行，整体走下方回落链——issue #100 的第二例（只有
`providerModelRules.contextWindow: null`）因此仍显示 `catalog 128000`，而执行值是
`0`，这是"clear 不是声明"的预期边界，不在 P1-1 的修复范围内。

嵌套容器的"声明"与"clear"都只认它的承载键（issue #106）：`options.maxOutputTokens`
只有 `max` 出现（有数值或显式 `null`）才算"触及"输出上限，`options.reasoningLevel`
只有 `values` 出现才算"触及"思考档；只带请求补丁表（`maxOutputTokens.map` /
`reasoningLevel.map`）的容器**既不声明也不 clear**，该组整体回落到底层（报目录的
`8192` 与档位词表，与执行值一致）——补丁表只决定"怎么发"，不决定"发多少"。
`values: []` 是"声明了没有档位"（仍然算声明），`values: null` 与 `{max: null}` 是
嵌套 clear（计入 `Cleared`，不 credit 给用户层）。反过来，声明
的 `0` 是事实而不是缺口：用户行上 `contextWindow: 0`、`maxOutputTokens.max: 0`
必须报 `0`，不能回落成目录的 `128000` / `8192`；`> 0` 的发布判定只适用于上游、
目录与保守默认这三层。这个"0 即事实"只适用于事实就是数字本身的组：声明组里
指针/切片形状的组（思考档词表、模态集、工具开关）若调用方没有给出事实，仍应
回落，不能被用户层的零值抹成"没有该能力"。只有嵌套 max clear、没有任何声明组的
文档仍按上一条整体回落（报目录 `8192`，执行 `0`）。

**上游字段**（不认识的键一律忽略，不报错）：

- OpenAI 兼容扩展：`context_window` / `contextWindow` / `max_context_window` /
  `max_context_tokens` / `max_input_tokens`、`max_output_tokens` /
  `max_tokens` / `max_completion_tokens`；`capabilities{vision,tools,...}`、
  `supports_vision` / `supports_reasoning` / `supports_tools` 及嵌套的
  `{supported: true}` 形式；`tool_call`（布尔，与 `supports_tool_*` 并列，
  优先级低于后者、高于 `supported_parameters[]` 兜底）。工具键的优先级按
  **跨 scope 的拼写层级**判定，而不是按 scope 顺序：先查所有容器里的
  `supports_tools` / `supports_tool_calling` / `supports_tool_use`，再查
  `tool_calling` / `tool_use` / `function_calling`，最后查
  `tool_call` / `tools`；因此 `capabilities.supports_tool_calling:false` 会压过
  条目级 `tool_call:true`；
  `supported_parameters[]`（OpenRouter 风格）；
  `input_modalities[]` / `modalities[]` **或对象形态**
  `modalities{input:[…],output:[…]}`（只读 `input`；`output` 与未知键忽略；
  存在但 input 为空 = 未发布，不伪造成 text-only）；`reasoning_levels[]` /
  `efforts[]`；
- OpenRouter 目录形状（`GET /api/v1/models`）：窗口是条目级 `context_length`，
  并提供器级副本 `top_provider.context_length`；输出上限是
  `top_provider.max_completion_tokens`；模态在
  `architecture.input_modalities`（`file` 归一为 `pdf`）；工具能力仍由
  `supported_parameters[]` 声明。`context_length` **只是兜底**：显式的
  `context_window` / `max_input_tokens` 在任意容器里出现都优先（实测 1M 上下文
  的条目修复前会落到 128K 保守默认）。
- Anthropic `/v1/models` 官方字段：`max_input_tokens`、`max_tokens`，以及官方
  `capabilities` 对象——`batch` / `citations` / `code_execution` /
  `context_management` / `effort` / `image_input` / `pdf_input` /
  `server_tools` / `structured_outputs` / `thinking`（本解析器读取
  `image_input`、`pdf_input`、`thinking`；其余键保留未解析，忽略不报错）。
  **官方集合没有 `tool_use`**：Anthropic 的 `/v1/models` 不发布客户端工具能力，
  所以官方响应下 `supportsTools` 保持"未发布"，由内置目录或保守默认补；
  `tool_use` 只作为第三方兼容别名继续读取，不是官方字段。
- Ollama：`details.context_length`、`model_info.<arch>.context_length`、`data`/`models`
  两种数组形状（`/api/tags` 风格）。

真实回归样本：`testdata/provider-fixtures/models/magpie-models.json`（365 条，
对象模态 358 条、`tool_call` 365 条、294 条声明 image、`group/free` 为锚点；
无 key/base URL）。录制与脱敏规则见该目录 README；端到端复跑见
`scripts/provider-real-payload-e2e.sh`。

**已知边界**：目录匹配只认"某个目录 provider 的 `modelIds` 或精确规则点名过这个
id"；`model_info` 里取不到 `context_length` 时不猜。思考档位只保留运行时闭集
（`off|minimal|low|medium|high|xhigh|max`），与请求补丁映射无关（本变更不动发送路径）。

**发现只读单页**：一次探测发一个 `/models` 请求，不跟随游标。Anthropic
`/v1/models` 的分页（请求参数 `after_id` / `before_id`，响应
`has_more`/`first_id`/`last_id`）与 Ollama `/api/show` 的按模型详情都**未实现**，
列为 follow-up；真实可达的形态是本文列出的那些键。`has_more:true` 会原样带出
（探测结果的 `hasMore`）：此时清单只是第一页，文档 `modelIds` 里没出现在这一页的
条目只报「不在已发现的页面里」，**不能**报「上游不提供」；只有完整清单
（`has_more` 缺失/false）才使用 not-served 结论。Anthropic 的
`structured_outputs` / `effort` / `batch` 等官方能力键目前只透传忽略
（不映射到 `supportsTools` 或思考档）。

**id 与 display_name**（issue #82）：`/models` 的 `id` 是**执行身份**——文档
`modelIds`、`selection` 与请求 body 都写它；`display_name` 只是给读者看的标签
（真实上游服务 `group/free` 时标签是 `free`）。解析器把两者分开读，绝不合并。
`provider.ResolveRemoteModel` 按 **id（精确→大小写不敏感）→ display_name
（精确→大小写不敏感）** 归一一个引用；同名标签被多个 id 共享时返回
`ErrRemoteModelAmbiguous`，不猜。**归一只是界面便利**：添加 Provider 的探测步会把
读者键入的标签或大小写不同的 id（如 `GROUP/FREE`）换成精确 wire id（并说明），
只要解析结果在探测清单里就选中它，不会因为 `matchedBy` 是 `id` 而漏选；第 4 步按
标签搜索、勾选框显示标签并把 id 单列一行；探测还会对 `modelIds` 里写成标签或
完整清单里不存在（`has_more:false`）的条目报 `providers[<id>].modelIds` issue，
前者给出 wire id，后者说明运行会失败；分页清单（`has_more:true`）只报「不在已发现
的页面里」。**API/CLI/文档必须写 id**——服务端解析只按 id 匹配（`unknown model "<label>"`
是保存标签后的必然结果），除探测外没有第二个归一调用点。

**UI**：添加 Provider 第 4 步为每个模型显示参数摘要与来源徽章；「参数…」面板可编辑
（上下文、输出上限、工具、图片、思考与档位），空参数模型给出明确的"没有探测到
参数"空态；保存时只写读者实际改动的组，一项不改则不新增规则（`heuristic` 行即使
原样保留也不写）。

界面流程：Provider 编辑器「从服务端拉取模型」→ 探针 → **并入**编辑器列表：

- 去重按 **id 精确相等**（大小写不同是不同身份）；
- 新 id **追加在末尾**，已配置模型**一个不删**（上游清单变了不能静默删掉
  有人配过的东西）；
- 已配置模型不重复；新增数会 toast，清单一致时明确说"没有新增"。

**新 Provider 尚未保存**时服务端没有它的解析结果（不认识这个 id），界面引导
先保存（可带占位模型）再拉取；不发明"草稿探测端点"。

## 5. 逐模型编辑与投影

- `/v1/providers`：设置视图，含**全部**成员模型——不完整/停用/凭据不可解析
  的条目也在，并带 issues。它是编辑器与 provider 卡片事实的单源；
- `/v1/models`：可执行注册表，只含凭据可解析、完整且启用的模型（选择器再按
  `selectable` 收窄）；`pricing` 随 `ModelView` 一起投影（`omitempty`），
  只用于展示与估算，**不参与执行**；
- 「参数」对话框打开时按 `/v1/providers` 的解析事实回填（模型不在该视图时
  显示「尚不可用/缺少凭据」并说明未修改的字段不会被写回）；保存只写**读者
  实际改动**的段与键：未动的模态/能力/思考档/价格不写，展示过又被清空的字段
  写 `null`，从未展示的字段不凭空写 clear。未改动的保存是 no-op（不写文档、
  不新增规则），因此一次空白保存不会把能力写成全 `false` 或把思考档写成
  `null`。对话框写**一条** `providerModelRules` 精确规则，使用与解析器相同的
  RFC 7386 合并语义：编辑可见的思考档 `values`（运行时词汇、升序）与模型家族
  （`providerType`；「继承」写 `null`），但不编辑各档的请求补丁 `map`；已有
  补丁原样保留，新增档位补一个空补丁；
- 对话框保存到文档的规则本身是"补丁的补丁"：组合时 `null` 必须保留（不能
  当作删除键），否则被清空的字段会在解析时重新继承下层规则；
- 默认模型选择器与 provider 卡片显示 `上下文 · 输出 · 价格` 摘要与 **免费**
  徽章；模型 id 只作为细节行，主标签永远是展示名。

五个界面状态齐备：加载（Spinner/骨架）、空（"还没有模型"）、错（探测/保存
的可读原因）、权限不足（现有 401/403 面）、成功（徽章与摘要随之更新）。

## 6. 安全边界（总结）

| 事实 | 存哪 | 谁能读 |
|---|---|---|
| 凭据明文 | 只进加密租户密钥库（`SecretBox`） | 只有服务端解析路径（内存中） |
| 模型文档 `access` | 只有引用（`env:NAME`/`secret:NAME`/`${NAME}`） | API 读者 |
| 掩码预览 | `tenant_secrets.preview` | 设置列表/编辑器 |
| 长度/hash/前缀 | **不存、不返回** | — |
| 探测结果 | 内存（客户端）与服务端响应 | 设置界面 |

直写凭据的路由与既有 `PUT/DELETE /v1/settings/secrets/{name}` 共用同一份
存储与同一套 503/语法拒绝；删除仍受"被模型文档引用即拒绝"保护。

## 7. 与 Pi / Magpie / ZCode 的对照

| 维度 | Pi | Magpie | ZCode | Keel（本文） |
|---|---|---|---|---|
| 模型字段 | `id/name/api/reasoning/input/contextWindow/maxTokens/cost{input,output,cacheRead,cacheWrite}/compat/samplingParams` | 逐模型 context/output 覆盖 + 预设（128K…1M） | provider 接入（OpenAI/Anthropic），大上下文 + input/cached/output 价 | `properties.contextWindow`、`options.maxOutputTokens`、`pricing{currency,input,output,cacheRead,cacheWrite,free,notes}` |
| 必填 | 只有 `id`；缺省 128k/16k、cost 0 | 预设一键套用 | 由 provider 声明 | `contextWindow>0` + `maxOutputTokens.max>0` 才可执行；价格全可缺省 |
| 实时清单 | `pi.dev/models` 目录 | provider 编辑器 + 本地清单 | provider 连接后拉清单 | 复用 `POST /v1/providers/{id}/test` 探针（只并入不删除） |
| 能力回填 | 内置 model profile 按模型补全，未知显示未识别 | 预设 128K…1M 一键套用 | provider 连接后拉清单 + 内置 profile | 逐模型 `modelDetails`：上游字段 → 内置目录 → 保守默认（128K/4K/无思考），每行标 `source`，`heuristic` 即「未识别，可编辑」 |
| 价格单位 | 每 1M tokens（`cost`） | 分层/闲时价 | 每 1M tokens | 每 **1M tokens**；四档 + 免费标记 + 备注 |
| 免费/零价 | cost 0 即零 | 免费/零标签 | — | `free: true` 或 `input=0且output=0`，界面徽章；未声明单独一态 |
| 凭据 | provider `api` 配置 | provider 编辑器 | provider 连接 | 严格引用词汇；UI 直写→加密库→只回引用；写入时掩码预览 |
| 掩码 | — | — | — | >18 rune 保留前 6/后 6，否则固定掩码；无长度/hash |

## 8. 测试与证据

- `internal/provider/modelfetch_test.go`：OpenAI 扩展字段、Anthropic 官方字段、
  Ollama `details/model_info`、OpenRouter `supported_parameters`、未知字段忽略、
  无模型数组的响应报错（`change keel-provider-probe-capabilities`）。
- `internal/modelcfg/probe_test.go`：目录匹配（按 provider id / 同协议同 id）、
  保守默认行标 `heuristic`、上游覆盖目录、目录补上游缺口、用户声明逐组优先、
  部分声明只吃掉自己声明的组、`ExactModelDeclaration` 的四层组识别（含 glob
  排除与 clear 组）、声明与真实 `Resolution.Find` 的逐组一致性。
- `internal/modelcfg/resolver_test.go`：siteRules 无 glob 才清 `Baseline`，
  glob siteRule 命中的模型仍是 baseline。
- `internal/servicehost/probe_test.go`：三种上游形状经真实 `modelsService` 探针的
  参数与来源、未知模型保守默认、已声明模型标 `user`、demo 不带伪造行。
- `internal/servicehost/probe_exact_decl_test.go`：四层规则各出一条 `user` 行并与
  真实 `Resolve` 的 attempt 逐组对表；glob siteRule 不是 `user` 且 `Baseline`
  保持；clear 组在用户行上报告执行值（0/false）；仅 clear 的文档整体回落。
- `web/src/data/probe-capabilities.test.ts`：行查找/来源标签/摘要、只写改动组的
  稀疏补丁、清空写 `null`、原样不新增规则。
- `web/src/screens/settings-provider-add.test.tsx`：第 4 步参数与来源展示、
  面板编辑与预览、保存只写改动组、手动模型的空态。
- `internal/modelcfg/pricing_test.go`：词汇往返、逐字段合并、`null` 清除、
  未知键拒绝、`notes` 200 字符上限（按码点，200 合法/201 拒绝）、免费-only、
  深拷贝、租户规则链路，以及"价格不进请求补丁、无价仍可执行"。
- `internal/store/secrets_preview_test.go`：18/19 边界、CJK/emoji 按码点、
  固定掩码不随值变化、预览不含全值；`secrets_test.go` 钉住写入时计算、覆盖
  轮换、旧行 NULL、跨租户。
- `internal/harnessapi/provider_credential_test.go`：直写路由的成功/短值/
  空值不擦除/租户门/严格 body/503/稳定名字、清洗后名字抗碰撞
  （`a.b` vs `a-b`）与 128 字符 id 的截断+摘要，以及"值不进模型文档、不进
  日志、不进错误"。
- `internal/harnessapi/models_test.go`：`/v1/models` 与 `/v1/providers` 的
  `pricing` 投影（有/无两态）与 `enforcement` 发布。
- `web/src/data/model-catalog.test.ts`：摘要、格式化、合并补丁、只写改动字段、
  空白保存 no-op、思考档升序与请求补丁保留、清除字段写 `null`（且不把下层值
  放回来）、价格逐档写入、设置视图查找、直写名字摘要、实时清单合并、掩码镜像。
- `web/src/screens/settings-models.test.tsx`、`settings-secrets.test.tsx`：
  TUI 的直写/拉取成功与凭据失败/参数编辑（含思考档与清空）/掩码预览；
  缺凭据模型的回填与"原样保存不写空能力"；390 与 1440 两种宽度；
  保存后的文档形状经「高级」原始文档读取验证。停用模型（仍在设置视图、不在
  可执行注册表）的查找与空白保存 no-op 在 `model-catalog.test.ts` 单元层覆盖。
- 浏览器位图（390/1440 两档）见
  `openspec/changes/keel-harness-v2/evidence/model-catalog/`：设置页、
  provider 编辑器与直写凭据、服务端拉取、模型参数（顶部；下半部的思考档与
  价格是同一次滚动后的画面）与会话模型选择器；provider 编辑器与模型参数各有
  390 与 1440 两种宽度。

## 9. 内嵌 models-json 快照、局部覆盖与上下文分档价格

> 变更 `keel-models-json-catalog`（issue #386）。公开仓
> `github.com/jixoai/models-json` 是**构建期数据生产者**，不是运行时服务：
> Keel 内嵌一份钉住 commit 的快照，启动/运行时不发起任何网络请求。

### 9.1 钉住的快照与可复现导入

- 产物：`internal/modelcfg/catalog/models-json.snapshot.json.gz`（精确钉住
  `dist/models.json` 字节的确定性 gzip：固定 header、mtime=0、OS=255、level 9；
  当前 557,624 bytes，sha256 `237164c7…`）与
  `internal/modelcfg/catalog/models-json.manifest.json`（记录 repo、commit
  `738a1da72b0e2793fb9228814681eb6286908b4b`、source path/sha256/bytes、artifact
  sha256/bytes、332 providers / 10,381 models / 7 kinds）。解压后的字节与
  `dist/models.json` 逐字节相同（sha256 `2c4c8c80…`）。
- 运行时：`modelcfg.EmbeddedModelSnapshot()` 只在首次使用时解压并做一次完整
  校验（manifest、digest、counts、schema 语义）；非法内嵌快照视为编程错误
  panic，不静默降级。`LoadModelSnapshot` 是同一校验器的外部入口。
- 同步/校验：`node scripts/sync-model-catalog.mjs` 从钉住 commit 拉取（或用
  `--source <path>` 指定本地 `dist/models.json`）→ 校验 sha256 → 写 artifact +
  manifest；两次运行字节一致。`node scripts/sync-model-catalog.mjs --check` 在
  工作区与钉住快照不一致时 fail closed（离线时用已提交 artifact 解压出的精确
  源字节反向验证 digest/manifest）。`--repin --commit <sha>` 显式移动 pin。

### 9.2 解析模型与快照事实的优先级

- 精确匹配 `(providerId, modelId)` 的快照模型作为**精确目录层**注入解析：
  capabilities（上下文、输入/输出模态、maxOutput、工具/结构化输出）、
  pricing（base + tiers）、taxonomy 与 `providerType` 家族。
- 优先级：文档精确规则（无 glob 的 `modelRules`/`modelApiRules`/`siteRules`
  与 `providerModelRules`）> 快照模型事实 >通配/基线规则。快照命中的模型不再
  标 `baseline` 启发式，其上下文窗口可进入压缩路径；未命中快照的模型解析行为
  与之前逐字节一致。探测的目录层 `CatalogModelFacts` 同样优先使用精确快照命中，
  再回落内置手写目录。

### 9.3 局部覆盖放哪：tenant models 文档的 `catalogPatch`

局部 override 是**部署/租户状态**，不写回内嵌快照，也不进 `dist/models.json`：

- 位置：tenant models 文档（`KEEL_MODELS_CONFIG` / 设置页写入的 models 文档）
  顶层可选键 `catalogPatch`，值是一个 models-json patch v1 对象
  （`patchVersion: "1"`, `overrides[]`）。示例文件：
  `internal/modelcfg/catalog/models-json.example.patch.json`（原样来自
  models-json 仓的参考示例）。
- 契约：`overrides[]` 以精确 `provider` + `id` 定位且目标必须存在；`set` 按
  RFC 7386 JSON Merge Patch 合并（对象递归合并、数组整体替换、标量替换、
  `null` 删除可选成员）；结构字段 `provider` / `id` / `sources` 不可改；重复
  目标、未知字段、错误 `patchVersion` 与合并后未通过快照 schema/语义校验的模型
  一律拒绝。校验在 `OverlayFromDocument` 完成，坏 patch 在启动/保存前 fail
  closed；原始快照对象保持不可变。
- 支持的 override 字段：`displayName`、`family`、`kind`、`subcategories`、
  `capabilities`、`pricing`。

### 9.4 基准价格 + 上下文分档（保留既有字段）

`Pricing` 保留既有字段 `currency`、`input`、`output`、`cacheRead`、
`cacheWrite`、`free`、`notes`，并暴露 models-json 形状：

```json
{
  "currency": "USD",
  "unit": "per_1m_tokens",
  "input": 0.1,
  "output": 0.5,
  "cacheRead": 0.01,
  "cacheWrite": 0.125,
  "baseline": {"input": 0.1, "output": 0.5, "cacheRead": 0.01, "cacheWrite": 0.125},
  "tiers": [
    {"minContextTokens": 100000, "baseline": {"input": 0.5, "output": 2.5}, "source": "models.dev"}
  ],
  "source": "models.dev",
  "raw": {"modelsDev": {"...": "unmodified upstream cost"}}
}
```

- 旧字段与 `baseline` 同值镜像；旧文档只写平铺字段仍然有效。缺失上游价格时
  `baseline`/rates 保持 `null`/缺省、`tiers` 为空，不发明 0；`raw` 保留未改写的
  上游价格（per-image/per-request/时间窗等非 token 面）。
- 解析助手：`Pricing.EffectivePrice(contextTokens)`、`ModelView.EffectivePrice`
  与 `EffectivePriceForContext` 返回给定上下文大小生效的基准价行：取
  `minContextTokens <= contextTokens` 的最大分档；分档缺省字段逐项回落到更低
  分档，最后回落到顶层 `baseline`；小于首个阈值（或负值）用 baseline；上下文
  恰好等于 `minContextTokens` 时该分档生效。字段为 nil 表示未声明，不是 0。
- `pricingKeys` 仍拒绝未知键；新增 `unit`、`baseline`、`tiers`、`source`、`raw`
  的严格校验（baseline 非空、价格非负、tiers 按 `minContextTokens` 严格升序、
  source 属 `models.dev|openrouter-models-json`）。

### 9.5 测试锚点

`internal/modelcfg/snapshot_test.go`、`snapshot_pricing_test.go`（校验/补丁/分档
边界/缺失价格/优先级/快照 taxonomy），`internal/servicehost/snapshot_catalog_test.go`
（真实模型服务 + `catalogPatch` 端到端、坏 patch fail closed），
`internal/harnessapi/snapshot_catalog_test.go`（`/v1/models` 与 `/v1/providers`
投影 baseline/tiers/taxonomy/raw）。
