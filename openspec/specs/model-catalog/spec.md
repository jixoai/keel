# model-catalog Specification

## Purpose
Keel 的模型目录与逐模型配置：用精确 (providerId, modelId) 规则和 RFC 7386 merge patch 表达能力、模态、价格等事实，未知键一律拒绝；设置视图与可执行注册表边界清晰，参数编辑器只写读者真正改动的字段。

## Requirements

### Requirement: 逐模型事实词汇与合并语义

逐模型配置 MUST 通过 `providerModelRules` 的精确 `(providerId, modelId)` 规则表达，规则
`config` MUST 是 RFC 7386 JSON Merge Patch：缺省继承下层、`null` 清除、数组替换、对象逐键
合并。词汇 MUST 为 `providerType`、`properties.contextWindow`、五个输入模态键
`text/image/video/audio/pdf`、四个输出模态键 `text/image/video/audio`、三个
`properties.supports*`、`options.reasoningLevel`、`options.maxOutputTokens` 与 `pricing`。
未知键 MUST 被拒绝。

#### Scenario: 逐键合并
- **WHEN** 一条精确规则只声明 `properties.inputFormat.image:true`
- **THEN** 其它模态键继承下层规则的声明，只有 `image` 被覆盖

#### Scenario: null 清除一个字段
- **WHEN** 精确规则声明 `properties.contextWindow:null`
- **THEN** 该模型不再继承下层的上下文窗口（视图按未声明/不完整处理），兄弟字段不受影响

#### Scenario: 未知键被拒
- **WHEN** 文档写入 `pricing.inputPrice`
- **THEN** 服务端拒绝并指出未知字段 `inputPrice`

### Requirement: 价格语义与备注上限

`pricing` MUST 只用于展示与估算：MUST NOT 参与可执行性判定，也 MUST NOT 进入请求补丁。
`pricing.notes` MUST 最多 200 个字符（按码点计数）且 MUST NOT 含换行；该上限 MUST 由服务端
校验（客户端 `maxLength` 只是提前反馈）。

#### Scenario: 价格块往返
- **WHEN** 文档声明 `pricing{currency:"USD", input:0.27, output:1.1, cacheRead:0.07, free:false}`
- **THEN** 解析视图逐字段返回同一组值，模型可执行性不变，请求补丁不含任何价格字段

#### Scenario: 超长备注被拒
- **WHEN** 一份文档写入 201 个字符的 `pricing.notes`
- **THEN** 服务端拒绝并给出「notes must be at most 200 characters」，文档不被保存

### Requirement: 能力事实的强制执行

`GET /v1/models` MUST 发布 `enforcement{toolCall, media}`，说明服务端实际执行的声明事实。
工具门 MUST 拒绝向声明 `supportsToolCall=false` 的模型发送工具；媒体门 MUST 按
`properties.inputFormat` 分发附件（未声明任何输入模态的模型按纯文本处理）。客户端 MUST
读取 `enforcement`，MUST NOT 仅凭模型声明的能力就向用户承诺行为。

#### Scenario: 未声明模态只收到文本
- **WHEN** 一个模型没有声明任何 `inputFormat` 键，用户发送一张图片
- **THEN** 附件以文本块进入请求，不发送原生 image part

#### Scenario: 工具门
- **WHEN** 一个模型声明 `supportsToolCall=false`
- **THEN** 该模型的请求不带工具定义

### Requirement: 设置视图与可执行注册表的边界

`GET /v1/providers`（设置视图）MUST 返回每个可见 Provider 及其**全部**成员模型，包括不完整、
停用或凭据无法解析的模型，并 MUST 在对应层携带 issues；隐藏 Provider MUST 不出现。
`GET /v1/models`（可执行注册表）MUST 只返回可见 Provider 中凭据可解析、完整且启用的模型；
选择器再按 `selectable !== false` 收窄。

因此参数编辑器与 Provider 卡片的事实展示 MUST 以设置视图为种子；只有设置视图未携带该模型时
才可退回可执行注册表。设置视图也没有该模型时，界面 MUST 显示明确的「尚不可用/缺少凭据」
状态，并 MUST 说明未修改的字段不会被写回。

#### Scenario: 凭据不可解析的模型仍可读
- **WHEN** Provider 的 env 凭据在本进程未设置
- **THEN** `/v1/providers` 仍返回该 Provider 与其模型（含解析出的上下文/价格）及凭据 issue，
  `/v1/models` 不返回其模型

#### Scenario: 停用的模型仍在设置视图
- **WHEN** 一个模型被规则声明 `enabled:false`
- **THEN** `/v1/providers` 返回它（`enabled=false` 与 issue），`/v1/models` 不返回它

### Requirement: 参数编辑器只写读者改动的字段

参数编辑器 MUST 以打开时展示的解析事实为基线；保存 MUST 只写与基线不同的段与键：未编辑的
模态/能力/思考档/价格 MUST NOT 出现在写入的规则里；被展示过又被清空的字段 MUST 写 `null`；
从未展示的字段 MUST NOT 被写成 clear。未改动任何字段的保存 MUST 是 no-op（不写文档、不新增
规则）。因此一次空白保存 MUST NOT 产生 `inputFormat/outputFormat` 的全 `false`、MUST NOT 写
`reasoningLevel:null`，也 MUST NOT 让模型因能力被写空而变成不可执行。

#### Scenario: 缺凭据模型原样保存
- **WHEN** 用户打开一个凭据不可解析的模型的「参数」对话框，直接保存
- **THEN** 文档不新增该模型的规则，模型的能力声明与思考档保持不变

#### Scenario: 只改一个字段
- **WHEN** 用户在已有解析事实的模型上只修改上下文窗口并保存
- **THEN** 写入的精确规则只含 `properties.contextWindow`，其它能力、思考档与价格不出现在规则里

### Requirement: Provider probe reports per-model capability facts with their source

`POST /v1/providers/{id}/test` MUST answer, in addition to the existing
`ok`/`status`/`latencyMs`/`modelCount`/`models` fields, a per-model capability
list carrying at least the context window, the maximum output tokens, reasoning
support (a boolean plus the runtime level vocabulary when known), image-input
support, tool-calling support, and a `source` value naming where the facts came
from. `models` MUST stay a plain id array so callers that only need ids keep
working.

`source` MUST be one of `user` | `upstream` | `catalog` | `heuristic` and MUST
name the strongest layer that contributed a fact to the row. A row nobody
described MUST be reported with the conservative default and `heuristic`.

#### Scenario: capable upstream is read

- **WHEN** an OpenAI-compatible upstream answers `/models` with `context_window`,
  `max_output_tokens`, `supports_reasoning` and a capability object naming
  vision and tools
- **THEN** the probe answers one row for that model with those facts and
  `source: upstream`
- **AND** `models` still carries the plain id list for existing callers

#### Scenario: unknown model is not fabricated

- **WHEN** an upstream answers a model id that publishes no capability field and
  the built-in catalog does not name it
- **THEN** the probe answers the conservative default (128000 context, 4096
  output, no reasoning, no image, no tools) with `source: heuristic`
- **AND** the settings surface MUST present that row as unrecognized/editable

#### Scenario: an exact declaration is what would execute

- **WHEN** the models document already carries an exact capability rule for that
  model that states a context window and reasoning levels
- **THEN** the probe reports those declared values with `source: user`
- **AND** the groups the rule does not state still fall through to the stronger
  lower layers rather than being reported as declared

### Requirement: Discovery reads the three mainstream catalog shapes and ignores the rest

Discovery MUST read recognized capability fields from OpenAI-compatible
`/models` extensions, Anthropic `/v1/models` official fields, and Ollama
`details`/`model_info`. An unrecognized field or entry MUST be ignored without
failing discovery. A response with no model array MUST be an error rather than
an empty success.

The OpenAI-compatible context window MUST also be read from OpenRouter's
`context_length` spelling (the entry-level key and its provider-scoped twin
`top_provider.context_length`), as a fallback only: an explicit
`context_window` / `max_input_tokens` key wins wherever it appears.

Anthropic's `/v1/models` publishes a fixed capability set — `batch`,
`citations`, `code_execution`, `context_management`, `effort`, `image_input`,
`pdf_input`, `server_tools`, `structured_outputs`, `thinking`. It carries NO
client-tool capability key: `tool_use` is not official (a third-party alias MAY
still be read). For an official Anthropic answer tool support MUST stay
unpublished and be supplied by the catalog or the conservative default.

Discovery reads one page per provider: it does not follow Anthropic's
`after_id`/`before_id` cursor and does not call Ollama's `/api/show`; both are
documented follow-ups, not supported shapes. The response's `has_more` MUST be
carried out of discovery. When `has_more` is true the answered list is known to
be incomplete: an unseen `modelIds` entry MUST NOT be reported as "not served";
the probe MUST say it is "not in the discovered page" and name the pagination
boundary instead.

The OpenAI-compatible input-modality declaration MUST be read in both shapes in
circulation: a flat array (`modalities: ["text","image"]`, `input_modalities`,
`supported_modalities`) and the gateway object
`modalities: {input: […], output: […]}`. The object's `input` key is the
declared input set; `output` and unknown keys are ignored (output modalities are
not a probe field). A declaration that is present but names an empty input list
MUST NOT become a fabricated text-only set.

For an OpenAI-compatible answer, tool support MUST be read from the boolean
`tool_call` key as well as the `supports_tool_*` spellings, nested
`{supported: …}` objects and `supported_parameters`. A `tool_call: false` and an
explicit `supports_tool_calling: false` are published facts; the narrower
spelling wins over `tool_call` even when the narrower key lives in a different
capability scope than the broader one (`capabilities.supports_tool_calling`
beats an entry-level `tool_call`).

`display_name` MUST be read as the entry's human label beside its id, never
merged into the id: `models` stays the plain id array and capability rows stay
keyed by id. The parser MUST NOT treat `name` as a second label (it is an id
spelling).

#### Scenario: anthropic official fields

- **WHEN** `/v1/models` answers `max_input_tokens`, `max_tokens` and the
  official capability object (`image_input`, `pdf_input`, `thinking`,
  `structured_outputs`, `effort`, …)
- **THEN** the row reports those limits and input modalities with
  `source: upstream`
- **AND** an explicit `supported: false` is a reported fact, not an absent one
- **AND** client tool support stays unpublished (the official set has no
  `tool_use` key), so the catalog or the conservative default supplies it

#### Scenario: openrouter catalog entry

- **WHEN** an entry answers `context_length`, `top_provider.context_length`,
  `top_provider.max_completion_tokens` and `architecture.input_modalities`
- **THEN** the row reports that window, output cap and modality set with
  `source: upstream`
- **AND** an entry that also publishes `context_window` or `max_input_tokens`
  keeps that explicit value over `context_length`

#### Scenario: ollama local gateway

- **WHEN** a local gateway answers `details.context_length` or
  `model_info.<arch>.context_length`
- **THEN** the row reports that context window with `source: upstream`
- **AND** the facts Ollama does not publish are filled from the catalog or the
  conservative default, not invented as published ones

#### Scenario: unrecognized fields do not fail discovery

- **WHEN** an upstream entry carries only vendor-specific keys and no recognized
  capability field
- **THEN** discovery succeeds and that row reports no upstream facts

#### Scenario: object modalities declare image input

- **WHEN** an entry answers `modalities: {input: ["text","image"], output: ["text"]}`
- **THEN** the row reports the input set `text,image` (not text-only)
- **AND** the ignored `output` key does not fail or alter discovery

#### Scenario: tool_call alone declares tools

- **WHEN** an entry answers only `tool_call: true` (no `supported_parameters`)
- **THEN** the row reports tool support
- **AND** `tool_call: false` is a published false, not an absent fact

#### Scenario: id and label differ

- **WHEN** an entry answers `id: "group/free"` with `display_name: "free"`
- **THEN** the row carries modelId `group/free` and displayName `free`
- **AND** the id list still carries `group/free`

#### Scenario: pagination makes an unseen id uncertain, not absent

- **WHEN** an Anthropic-compatible answer carries `has_more: true` and a
  document `modelIds` entry is absent from that page
- **THEN** the probe reports `hasMore: true`
- **AND** the issue says the entry is "not in the discovered page" instead of
  claiming the upstream does not serve it

### Requirement: Fallback chain is deterministic and conservative

The facts of a row MUST be merged group by group in this order: an exact
capability declaration already in the document (`user`), the upstream's
published fields (`upstream`), the built-in catalog's facts for a model it
names (`catalog`), and the conservative default (`heuristic`). The catalog
match MUST be by provider id first, then by a catalog provider of the same wire
protocol that lists the same model id.

#### Scenario: catalog fills upstream gaps

- **WHEN** the upstream publishes only a context window for a catalog-named
  model
- **THEN** the row reports that context window as `upstream` and the remaining
  groups from the catalog

#### Scenario: heuristic boundary

- **WHEN** neither the upstream nor the catalog describes the model
- **THEN** the row is the conservative default and `source: heuristic`, and the
  library MUST NOT report a reasoning level vocabulary or tool support for it

### Requirement: Add Provider's model step shows and edits the facts without inventing any

The Add Provider flow's model step MUST display each discovered model's facts
and its source in the reader's words, and MUST offer an editor for those facts.
A model with no discovered row MUST show an explicit empty state; the editor
MUST NOT pre-fill a fabricated capability.

A save MUST write only the capability groups the reader changed, as one exact
`providerModelRules` entry per changed model. An untouched form MUST write
nothing at all.

The step MUST show the upstream's published display name beside the wire id (the
id remains visible as the identity), and its search MUST match both the id and
the label. A reference the reader typed into the seed field MUST be resolved
against the probed lineup before it becomes a selection: a unique display name
resolves to its wire id (and the save carries the id), while a label several
entries share is refused with the id requested. A resolved id MUST be selected
whenever it is in the live set, including an exact id, a case-insensitive id
(`GROUP/FREE`) and a display name; the confirmation is shown when the resolved
id differs from the typed reference or matched by display name.

The probe MUST report a `providers[<id>].modelIds` issue when a saved entry is
the upstream's display name (naming the wire id) or an id absent from a complete
catalog. When the catalog declares `has_more: true`, an absent entry MUST NOT be
called "not served"; the issue MUST say it is not in the discovered page.

#### Scenario: source is visible

- **WHEN** a probe answers a catalog-derived row and a heuristic row
- **THEN** the model step marks the first as a catalog source and the second as
  unrecognized
- **AND** the unrecognized row carries the explicit "not discovered" explanation

#### Scenario: an edited limit is written, nothing else is

- **WHEN** the reader raises one model's context window and leaves the other
  groups untouched
- **THEN** the saved document carries one exact rule whose properties restate
  only that context window

#### Scenario: an untouched form writes nothing

- **WHEN** the reader finishes the flow without editing any parameter
- **THEN** the saved document gains no capability rule for the new provider

#### Scenario: the label resolves to the id that will execute

- **WHEN** the reader types the display name `free` and the probe answers
  `group/free` with that label
- **THEN** the model step selects `group/free`
- **AND** the saved document, the selection fact and the request carry
  `group/free`, never `free`

#### Scenario: a case-insensitive id is normalized and selected

- **WHEN** the reader types `GROUP/FREE` and the probe answers the id
  `group/free`
- **THEN** the model step selects `group/free`
- **AND** the saved document carries `group/free`

#### Scenario: a saved label is reported before it runs

- **WHEN** a document `modelIds` entry is the upstream's display name
- **THEN** the probe reports a `providers[<id>].modelIds` issue naming the wire
  id the entry should carry

#### Scenario: a complete-catalog miss is not served

- **WHEN** the probe read a complete catalog (`has_more` absent/false) and a
  `modelIds` entry is absent
- **THEN** the issue says the upstream does not serve it and names the run
  failure (unknown model)

#### Scenario: an ambiguous label is not guessed

- **WHEN** two discovered entries share the typed display name
- **THEN** the flow asks for the wire id instead of picking one

### Requirement: The probe's user layer is the rule set that would execute

For a probed `(providerId, modelId)`, the probe's `user` layer MUST be exactly
the capability groups the models document's rules state for that model, computed
by the same merge the resolver executes: `modelRules`, `modelApiRules`,
`siteRules`, `providerModelRules`, in that order, later matches patching over
earlier ones. An entry whose `match` contains a glob names a family, not the
model, and MUST NOT be treated as an exact declaration at any layer. A
`siteRules` entry without a glob is exact only for the model it names and only
when its `baseUrl` equals the provider's normalized base URL.

The merge itself MUST include glob entries, and the declaration MUST be the
groups an exact rule addresses intersected with the merged config: a group an
exact rule addresses and the merge states is declared (the row reports the
executed value); a group it addresses but the merge no longer states is cleared
(even when a later glob rule clears it); a group only glob rules mention is
neither.

A matching exact rule MUST also clear the resolver's baseline flag, so the model
is not baseline-derived and an attempt uses the context window the rule states.
A model matched only by glob rules remains baseline-derived, and the probe MUST
NOT label it `user`.

A `null` value is a JSON Merge Patch clear, not a declaration of a fact. A
cleared group MUST NOT make a row `user` on its own and MUST NOT borrow a lower
layer's guess when the row is `user` because another group is declared: it MUST
report the executed value (context/output `0`, capability `false`). A document
whose only statement for the model is a clear declares no group; the whole row
MUST fall through to the lower layers. A clear exists only where the fact key is
explicitly `null`: a rule that touches nothing but a group's request-patch map or
level map addresses neither the fact nor a clear, so that group falls through to
the lower layers and the row reports the executed value those layers supply.

A nested option group states its fact only through its operative key, and the
merged config MUST be read at that key: `options.maxOutputTokens` states the
output limit only when `max` carries a value, and `options.reasoningLevel` states
the level set only when `values` is present. The same operative key MUST decide
whether the group is addressed: `max` or `values` present (with a value or with
`null`) addresses the group, while a container carrying only the request-patch
map (`maxOutputTokens.map`, `reasoningLevel.map`) neither states nor clears it.
A `values: []` array is a stated "no level vocabulary" and MUST NOT be read as a
clear; an absent or `null` `values` is a clear. The same reading applies to the
`null` a clear leaves behind: a rule whose only statement for a nested group is
`max: null` or `values: null` clears that group and MUST NOT credit it to the
`user` layer.

A stated value of `0` is a declaration, not a gap. A `user`-sourced row MUST
report the declared zero of a group the declaration states (`contextWindow: 0`,
`max: 0`) instead of a lower layer's number. The group still falls through for
the layers that publish no such claim: upstream, catalog and heuristic answer a
group only when they carry a positive fact. The zero-is-a-fact reading applies
to the groups whose fact is the number itself; a claimed group the caller
supplies no fact for (a pointer- or slice-shaped group such as the reasoning
vocabulary) MUST keep falling through rather than be blanked by the user layer's
zero.

#### Scenario: a site rule names the model

- **WHEN** the document has a `siteRules` entry whose `match` is the exact model
  id and whose `baseUrl` normalizes to the provider's base URL
- **THEN** the probe row carries the stated groups with `source: user`
- **AND** an attempt resolves the same context window, because the model is not
  baseline-derived

#### Scenario: a glob site rule names a family

- **WHEN** the only matching `siteRules` entry has a glob `match` (for example
  `*` or `deepseek-*`)
- **THEN** the probe row is not labeled `user`
- **AND** the model stays baseline-derived, so an attempt withholds the
  family-derived context window from the compaction path

#### Scenario: a cleared group on a user-sourced row

- **WHEN** one exact rule states `properties.supportsToolCall` and a later exact
  rule clears `properties.contextWindow` with `null`
- **THEN** the row is `source: user` with the stated tool-calling fact
- **AND** its context window is the executed `0`, never the catalog's `128000`

#### Scenario: a family rule clears an exact group

- **WHEN** an exact `modelRules` entry states `properties.contextWindow` and a
  later glob-`match` `siteRules` entry clears it with `null`
- **THEN** the declared group set does not include the context window
- **AND** the surviving declared group keeps the row `user`, reporting the
  executed `0` rather than the exact rule's stale value

#### Scenario: a clear-only document is not a declaration

- **WHEN** the document's only statement for the model is a `providerModelRules`
  entry clearing `properties.contextWindow`
- **THEN** the row is not `user` and falls through the normal chain (`catalog`
  for a catalog-named model, otherwise `heuristic`)

#### Scenario: a nested null clear is a clear

- **WHEN** an exact rule declares `properties.contextWindow` and writes
  `options.maxOutputTokens: {max: null}` (the editor's clear path)
- **THEN** the output-limit group is reported cleared, not declared
- **AND** the row stays `source: user` through the declared window and reports
  the executed `0` output limit, never the catalog's `8192`

#### Scenario: an empty level array is a statement

- **WHEN** an exact rule writes `options.reasoningLevel: {values: []}` and
  another exact rule writes `{values: null}`
- **THEN** the empty array is a declared group with no level vocabulary
- **AND** the `null` is a cleared group, and only a sibling declared group can
  keep the row `source: user`

#### Scenario: a patch-only container is neither a statement nor a clear

- **WHEN** an exact rule declares `properties.contextWindow` and writes
  `options.maxOutputTokens: {map: …}` — the request-patch map without `max`
- **THEN** the output-limit group is neither declared nor cleared, so the row
  reports the catalog's `8192` and its level vocabulary, exactly what the
  resolved view executes
- **AND** the declared window still keeps the row `source: user`

#### Scenario: a declared zero is reported

- **WHEN** an exact rule states `properties.contextWindow: 0` or
  `options.maxOutputTokens.max: 0` and the catalog names the model
- **THEN** the `user` row reports the declared `0`, not the catalog's `128000`
  or `8192`
- **AND** the groups the rule does not state still fall through to the catalog

#### Scenario: a claimed group without a fact falls through

- **WHEN** the declaration claims a group whose fact the caller supplies nothing
  for (the reasoning vocabulary is pointer-shaped, not a number)
- **THEN** the row reports the catalog's vocabulary for that group instead of
  the user layer's zero fact
- **AND** the row stays `source: user` because another group is declared

#### Scenario: a clear-only nested max falls back

- **WHEN** the document's only statement for the model is
  `options.maxOutputTokens: {max: null}`
- **THEN** the row is not `user` and reports the catalog's `8192` fallback
  (issue #100's second example)
- **AND** the resolved view still executes the cleared `0`

### Requirement: 进入精确有理数比较前数字字面量必有界

任何把插件声明或模型/工具产出的 JSON 交给 `santhosh-tekuri/jsonschema` 的入口，
MUST 在调用该库之前对**待校验实例**与**schema 文档本身**同时施加以下界限：

- 有效十进制指数绝对值 MUST ≤ 400（`numbound.MaxExponent`）；
- 数学展开后的整数位数 MUST ≤ 20 位（`numbound.MaxIntegralDigits`）；
- 上述判断 MUST 只做 O(len) 字符串扫描，MUST NOT 在此之前构造 `big.Int` /
  `big.Rat` 展开。

理由：该库的 `objCompiler.numVal`（编译期）与 `validator.numValidate`（校验期）
对 `const`/`minimum`/`maximum`/`multipleOf` 调用 `big.Rat.SetString`，指数被逐字
展开（`1e999999` 约 330 万位）。schema 文档里的 `const`/`minimum` 与实例里的
`1e999999` 是同一放大的两个方向，只限一侧另一侧仍可达。

超出界限 MUST 以错误拒绝，MUST NOT 以原始拼写透传；错误文本 MUST 有界（不随输入
长度增长），MUST 点名被拒字面量与原因。

#### Scenario: 插件 schema 携带放大字面量

- **WHEN** 一个 213 字节的插件声明 schema 在 `minimum` 写 `1e999999`
- **THEN** `agenttool` 注册、`durable` 参数编译、`modelprovider` 内联/`SchemaSet`
  编译都 MUST 拒绝
- **AND** 拒绝 MUST 分配 <64KB、错误文本 MUST <1KB（修复前实测 3.87–4.29MB）

#### Scenario: 实例值携带放大字面量

- **WHEN** 一个 213 字节的模型参数或工具 `structuredOutput` 含 `1e999999`
- **THEN** `agenttool.Validate`、`durable.validateAgainst`、
  `durable.structuredOutputError` 都 MUST 拒绝
- **AND** 拒绝 MUST 分配 <64KB、错误文本 MUST <1KB（修复前实测 3.18–11.91MB）

#### Scenario: 合法数值不受影响

- **WHEN** schema 或实例使用真实数值约束（`multipleOf: 0.5`、`minimum: 1e-9`、
  `maximum: 1000`）
- **THEN** 四个入口 MUST 接受，且越界值 MUST 仍由 schema 自身规则拒绝
  （MUST NOT 报成数值上界错误）

#### Scenario: 共享界限不扩散不透明豁免

- **WHEN** 工具参数或 provider schema 里出现超限字面量
- **THEN** MUST 拒绝
- **AND** `modelkind` 对 `models[].parameters` 的不透明豁免 MUST NOT 应用于这些
  入口（它们是校验输入，不是不透明值内容）

#### Scenario: modelkind 行为不漂移

- **WHEN** `modelkind` 的内部界限改为委托 `numbound`
- **THEN** 全部既有 modelkind 测试（62 个，含错误文本断言、分配预算与负向对照）
  MUST 原样通过，错误文本 MUST 逐字节不变

### Requirement: 模型执行状态以服务端凭据判定为准

模型行的执行徽标 MUST 由服务端返回的 `enabled`、`executable`、`selectable`
与 `issues` 共同判定，MUST NOT 只读 `executable`：`enabled === false` 或
`executable === false` MUST 判为 `不可执行`；凭据问题（字段为 `access.env`、
`access.ref` 或 `access` 的 issue）MUST 判为 `不可执行`，并向读屏与提示提供原因
`缺少可用凭据：{中文说明}`，即使服务端仍返回 `executable: true`。Provider 自身
`executable === false` 而其模型仍 `executable === true` 时，模型 MUST 判为 `不可执行`，
原因是 `Provider 的配置不完整`；`enabled === true` 且 `executable === true` 且无凭据
issue 时 MUST 判为 `可执行`。服务端未给出该模型或未给出执行事实时 MUST 判为 `未验证`。

#### Scenario: 配置完整但凭据不可解析

- **WHEN** 服务端返回 `executable: true`、`selectable: false` 的模型，
  其 Provider 在 `access.env` 上带
  `access.env (S2API_KEY) is not set in this process …` 的 issue
- **THEN** 模型行渲染 `不可执行`，不渲染 `可执行`
- **AND** 原因包含环境变量名 `S2API_KEY`
- **AND** Provider 徽标渲染 `不可用`

#### Scenario: Provider 不完整而模型完整

- **WHEN** Provider 缺 `api.baseUrl`（`executable: false`），其模型声明完整
  （`executable: true`）且没有 `access.*` issue
- **THEN** Provider 徽标渲染 `不可用`
- **AND** 模型行渲染 `不可执行`，原因提到 `Provider 的配置不完整`
- **AND** 模型参数对话框给出可用的原因，而不是返回 null
- **AND** Provider 徽标 `不可用` 时模型行不渲染 `可执行`

#### Scenario: 识别按字段而不是英文单词

- **WHEN** issue 字段为 `providers.anthropic.access` 或消息里恰好含
  `credential` 但字段不属于 `access` 族
- **THEN** 不按凭据问题处理

### Requirement: Provider 徽标同源判定且 selectable 不是可执行性

`decision` 端点可执行但按设计不可选，因此 `selectable === false` 本身 MUST NOT 判为
`不可执行`。Provider 徽标 MUST 同源判定：带凭据 issue 或 `executable === false` MUST
判为 `不可用`，否则 `已配置`；注册表没有返回该 Provider 行（`/v1/providers` 失败而
设置文档已载入）MUST 判为 `不可用`，MUST NOT 在没有解析事实时声称 `已配置`。

#### Scenario: 注册表缺少 Provider 行

- **WHEN** 设置文档载入成功、Provider 卡片渲染，但 `/v1/providers` 失败且没有
  该 Provider 的解析行
- **THEN** Provider 徽标渲染 `不可用`
- **AND** 不编造凭据原因（`reason` 为空）

#### Scenario: 未知与决策端点

- **WHEN** 页面拿不到模型或执行事实
- **THEN** 徽标渲染 `未验证`
- **WHEN** 模型 `providerType` 为 `decision`、`executable: true`、
  `selectable: false` 且无凭据 issue
- **THEN** 徽标渲染 `可执行`

### Requirement: 服务端问题的主行是中文，原文留在详情

设置页的 `不可用：` 主行 MUST 使用面向读者的中文；凭据 issue MUST 按字段与
已知消息形态给出中文说明。非 `access` 字段的端点问题 MUST 同样给出中文主行：
字段 `api.baseUrl` / 消息 `base URL is required` MUST 显示
`Provider 的接口地址没有通过校验。`，该翻译 MUST NOT 依赖凭据分支（凭据分支只处理
`access.*` 字段）。未识别的消息 MUST 原样呈现，MUST NOT 编造翻译；`access` 字段也只
翻译其唯一已知的服务端句子，其它消息原样透传。服务端原始消息 MUST 保留在次级 mono 行
（`{testID}-raw`），不得丢弃。

#### Scenario: 真实服务端消息

- **WHEN** issue 为 `{field:"access.env", message:"access.env (ANTHROPIC_API_KEY) is not set in this process, no secret named \"ANTHROPIC_API_KEY\" is stored for this tenant, and no API key is configured"}`
- **THEN** 主行包含 `没有找到环境变量 ANTHROPIC_API_KEY`，不含
  `is not set in this process`
- **AND** 原始英文仍出现在次级 mono 行

#### Scenario: 凭据问题的中文说明

- **WHEN** issue 分别为 `access.env` + `is set but empty`、`access.env` + `is not set`、
  `access.ref` + 格式错误、`access.ref` + 无法解析、`access`
- **THEN** 主行分别为环境变量已设置为空值、没有找到环境变量（区分是否启用租户密钥存储）、
  凭据引用格式不对、密钥引用无法解析（区分是否启用租户密钥存储，以及引用是否指向未设置
  的环境变量 `env:NAME` / `${NAME}`）、Provider 没有写凭据引用也没有配置全局 API Key

#### Scenario: 端点问题与未知消息

- **WHEN** issue 为 `{field:"api.baseUrl", message:"base URL is required"}`
- **THEN** `issueCopy` 返回 `Provider 的接口地址没有通过校验。`
- **WHEN** issue 为 `{field:"access", message:"something the server invented"}`
- **THEN** `issueCopy` 原样返回该消息

### Requirement: 触摸宿主上的折叠触发器命中区不小于 44px

触摸宿主（视口宽度 ≤767）上，模型参数对话框的 `高级` 与设置页的 `诊断`
折叠触发器按钮本体 MUST 至少 44×44px；仅给外层包装加 `style` 不算满足。

#### Scenario: 390 打开模型参数

- **WHEN** 视口 390 打开模型参数对话框
- **THEN** `id:model-advanced` 的布局高度 ≥44，且未被裁切
- **AND** 按下后高级字段展开

### Requirement: 设置页模型事实行使用统一词汇且不得被裁切

Settings › 模型接入 MUST 用同一组词汇呈现每个模型的四段事实：`上下文 {X}`、
`输出上限 {Y}`、`输入价 {CUR} {N}`、`输出价 {CUR} {N}` 与 `每 1M tokens`。
默认模型卡、Provider 模型行与模型参数对话框摘要 MUST 共用同一个纯函数产出
（`modelFactsOf` / `modelFactsLines`），MUST NOT 各自拼接字符串。

事实行 MUST NOT 使用 `numberOfLines`、`whiteSpace:"pre"` 或 `flexWrap:"nowrap"`；
390 宽下 MUST 按能力行、价格行、单位行纵向排布，1280/1024/1440 允许单行或换行，
四段字段必须完整可见。事实文本的 computed font-size MUST ≥ 12px；
`typeScale.key/xs/2xs` 只允许承载数字、机器标识与时间戳。未声明与免费 MUST 使用
统一的缺省词，MUST NOT 伪造数字或计价单位。

#### Scenario: 390 首屏四段事实完整

- **WHEN** 视口 390×844、打开 Settings › 模型接入、`scrollTop=0`
- **THEN** 默认模型卡与第一个 Provider 的首个模型都渲染 `上下文`、`输出上限`、
  `输入价`、`输出价`、`每 1M tokens`
- **AND** 每个事实文本叶子的 `getBoundingClientRect().right` ≤ 卡片内容右缘 356
- **AND** `settings-content` 的 `scrollWidth` ≤ `clientWidth + 1`，页面没有横向滚动

#### Scenario: 宽屏允许换行但不裁切

- **WHEN** 视口 1024、1280 或 1440 打开同一页面
- **THEN** 事实行可以换行，但没有任何事实叶子被裁切（`clipped=false`，
  `right` 不超出其卡片内容区）

#### Scenario: 免费与未声明不伪造事实

- **WHEN** 模型声明 `pricing.free:true`
- **THEN** 价格行渲染 `免费`，且不渲染 `USD 0` 或计价单位
- **WHEN** 模型既无价格也无 `free`，但声明 `pricing.notes`
- **THEN** 价格行渲染 `价格未声明（{notes}）`，不渲染 `—`、`null` 或 `0`
- **WHEN** 只有一侧价格为 0（例如 `input:0, output:2`）
- **THEN** 该侧渲染 `输入价免费` / `输出价免费`，不渲染 `USD 0`
- **AND** 另一侧保留其数字，计价单位保留

#### Scenario: 未声明与免费的事实词

- **WHEN** 模型既未声明 `contextWindow` 也未声明 `maxOutputTokens`
- **THEN** 事实行写 `上下文未声明 · 输出上限未声明`
- **WHEN** 模型未声明价格且没有 `free`
- **THEN** 价格行写 `价格未声明`
- **WHEN** 模型声明 `pricing.free:true`
- **THEN** 价格行写 `免费`，不写计价单位

### Requirement: 每个模型行回答可执行性，Provider 徽标只回答配置事实

Provider 卡的 `已配置/未配置/不可用` 徽标 MUST 只表达配置事实；每个模型行 MUST
另有执行状态徽标，取值为 `可执行` / `未验证` / `不可执行`（§10.4 的推荐措辞，
避免 `可用` 的过度承诺）。语义 MUST 为：`enabled === false` 或
`executable === false` → `不可执行`；`executable === true` → `可执行`；
服务端解析视图未返回该模型或未给出执行事实 → `未验证`。徽标 MUST 与名称、
`参数` 同排，390 下名称过长时截断名称而不是挤走徽标/按钮。

#### Scenario: 凭据不可解析的模型

- **WHEN** Provider 的凭据没有解析、其模型 `executable` 为 false
- **THEN** Provider 徽标仍回答配置事实
- **AND** 该模型行显示 `不可执行`，而不是把 Provider 的 `已配置` 当成可执行

#### Scenario: 正常工作模型

- **WHEN** 模型 `executable` 为 true
- **THEN** 模型行显示 `可执行`
- **AND** 未解析的模型显示 `未验证`

### Requirement: Provider 页脚在 390 保持操作簇右对齐且不孤行

390 下 Provider 页脚 MUST 让凭据事实独占一行，`复制` 与 `配置` 组成一个
不换行、右对齐的操作簇；`配置` MUST NOT 掉到第二行左对齐。低于 560px 时
`复制` MUST 是 44×44 图标按钮（§2.5），`配置` 保持带文字按钮且高度 ≥44。
宽屏 MAY 保持凭据左、操作右的单行布局。

#### Scenario: 长 env 名

- **WHEN** 390 下 Provider 的凭据是较长的 `env:ANTHROPIC_API_KEY`
- **THEN** `复制` 与 `配置` 仍同一行、右对齐，命中区均 ≥44
- **AND** 凭据行不与操作簇争抢宽度

### Requirement: 模型参数对话框首屏可见摘要、能力与价格

模型参数对话框 MUST 在打开时（390）让 `摘要` 标签与四段事实、上下文/最大输出、
价格块出现在首屏；模态、思考档、能力标志与模型家族 MUST 收进默认折叠的
`高级` disclosure（§2.6）。摘要的计价单位 MUST NOT 在 `每` 与 `1M tokens`
之间折行。折叠/展开 MUST NOT 丢失已填内容或触发保存。

#### Scenario: 390 打开对话框

- **WHEN** 390 下打开 `模型参数` 对话框、不滚动
- **THEN** 能看到 `摘要`、`上下文窗口`、`最大输出`、`价格` 输入
- **AND** `可接受的输入`/`思考档` 不可见，展开 `高级` 后才出现

### Requirement: 模型行与 Provider 操作在 390 满足 44px 触控且正文不落 danger

390/触摸宿主下，模型行的 `参数` 与 Provider 页脚的 `配置` MUST 具备 ≥44×44 的
命中区（视觉可小于 44，命中区不可）。`参数` 在窄屏 MUST 是图标按钮并以
`编辑模型 {名称} 的参数` 作为无障碍名；宽屏 MAY 使用带文字的 ghost 按钮。
事实行正文 MUST 使用 `color.mutedForeground` 或 `color.foreground`；
`color.danger` MUST NOT 承载正文，只允许用于图标、边框与状态点。

#### Scenario: 390 触控目标

- **WHEN** 视口 390 下测量模型行 `参数` 与 Provider `配置`
- **THEN** 两者的命中区宽高均 ≥ 44px
- **AND** `参数` 的无障碍名包含模型显示名

### Requirement: 无 model.read 权限时显示权限面

当权限集**已读取**（`permissionsLoaded()` 为 true，即 whoami 已返回）且不持有
`model.read` 时，Settings › 模型接入 MUST 渲染权限空态，MUST 点名 `model.read`
并说明「联系租户管理员」的恢复路径，MUST NOT 把服务端的裸 403 原文当作页面错误。
权限集尚未读取时（登录流程先发布账号、再等待 whoami；空权限 map 不等于空授权）
MUST 保持正常内容或加载态，MUST NOT 误判为无权限，MUST NOT 闪出权限面。

#### Scenario: 403 / 缺权限

- **WHEN** `permissionsLoaded()` 为 true 且 `can("model.read")` 为 false，打开模型接入
- **THEN** 页面显示 `没有查看模型配置的权限`
- **AND** 说明文本包含 `model.read` 与 `租户管理员`
- **AND** 不显示通用错误的服务端原文

#### Scenario: whoami 未返回的登录窗口

- **WHEN** `finishSignIn` 已发布账号（identity 非空）但 whoami 尚未返回，权限集未读取
- **THEN** 模型接入照常渲染默认模型卡与 Provider 卡
- **AND** 权限面在整个窗口内一次也不出现

### Requirement: Pricing keeps legacy fields and exposes baseline plus tiers

Pricing MUST preserve `currency`, `input`, `output`, `cacheRead`, `cacheWrite`,
`free` and `notes`, and expose the models-json shape: `unit`, `baseline`,
`tiers[]` keyed by `minContextTokens`, `source` and raw provenance `raw`.
Missing upstream price MUST stay null or absent, never invented as zero. The
CSV catalog supplies these values from `pricing.*` columns; `pricing.raw` is
retained when the CSV cell is present and absent otherwise.

#### Scenario: missing upstream price

- **WHEN** a CSV row has empty baseline price cells and empty `pricing.source`
- **THEN** rates and baseline stay absent, tiers stay empty, no numeric price
  is fabricated

#### Scenario: legacy flat pricing still resolves

- **WHEN** a model declares only the legacy flat price block
- **THEN** the existing fields round-trip unchanged and resolve as baseline

### Requirement: Effective price resolves context tiers at boundaries

A pricing helper MUST return the effective base price line for a context size:
the highest tier whose `minContextTokens` is at or below the size, falling back
field-by-field to lower tiers and finally the baseline.

#### Scenario: threshold boundary

- **WHEN** a model has a tier at `minContextTokens: 100000`
- **THEN** context 99999 resolves to baseline and context 100000 to the tier

#### Scenario: omitted tier fields fall back

- **WHEN** a higher tier sets only input and leaves output absent
- **THEN** output falls back to the previous tier then baseline, while input
  uses the higher tier

### Requirement: Snapshot taxonomy maps to the seven existing kinds

CSV `kind` and `subcategories` MUST map to Keel's `ProviderKind` and closed
first-class `Subcategory` vocabulary with `source: declared`, and every imported
model MUST validate against the taxonomy sets. A kind with an empty
subcategories array (for example systemone or an unclassified audio row) is
valid as a kind-only declaration.

#### Scenario: imported snapshot taxonomy

- **WHEN** the embedded CSV catalog loads
- **THEN** every model's kind/subcategories validate and the resolved model
  taxonomy reports `source: declared` for exact catalog matches

### Requirement: Snapshot facts enrich resolution beneath exact rules

Exact catalog `(provider, model)` facts MUST enrich resolved model views
(capabilities, pricing, taxonomy) as a precise catalog layer. Exact document
rules MUST remain strongest; wildcard and baseline rules sit beneath catalog
facts. The probe MUST use exact catalog matches as catalog facts; approximate
matches MUST NOT be used as resolution facts.

#### Scenario: snapshot model resolves end to end

- **WHEN** a provider resolves a model named by the embedded CSV catalog
- **THEN** the resolved view carries catalog context/modalities/pricing/tiers
  and taxonomy, and servicehost and harnessapi projections expose those values

#### Scenario: exact user rule wins

- **WHEN** an exact provider/model rule overrides a catalog property or price
- **THEN** the resolved view uses the rule value while other groups keep the
  catalog facts

### Requirement: Embedded CSV catalog is pinned, offline and manifest-backed

Keel MUST embed `dist/models.csv` as a deterministic gzip artifact with the
`dist/models.csv.columns.json` column contract and a manifest (repo, commit,
release, source/columns/artifact SHA-256+bytes, row/column/provider/kind
counts). Startup and resolution MUST NOT perform network I/O; the artifact MUST
decompress to the pinned CSV bytes and validate once, failing closed on defect.

#### Scenario: embedded manifest matches artifact

- **WHEN** the embedded CSV artifact, columns contract and manifest are read
- **THEN** the decompressed bytes SHA-256 equals the manifest source sha256
- **AND** the row, column, provider and kind counts match the manifest
- **AND** the parse/validation of all rows succeeds

#### Scenario: tampered embedded data fails closed

- **WHEN** the artifact, columns contract or manifest digest/count differs from
  the pinned values
- **THEN** catalog loading fails closed with an error naming the mismatch
- **AND** no partial catalog resolves

### Requirement: Reproducible CSV sync and offline drift check

`scripts/sync-model-catalog.mjs` MUST pin one models-json commit/release and
fetch `dist/models.csv`, the columns sidecar and the icon manifest, verify their
digests, write the deterministic gzip artifact, exact contract copy, icon
manifest, generated icon mapping module and manifest, and `--check` MUST
validate the whole working tree offline without network access and exit
non-zero naming every stale file.

#### Scenario: deterministic sync

- **WHEN** the sync script runs twice from the same pinned source then `--check`
  runs offline
- **THEN** both runs produce byte-identical artifacts and `--check` exits 0

#### Scenario: stale file fails the gate

- **WHEN** the gzip artifact, columns contract, manifest, icon manifest or the
  generated icon mapping is modified after generation
- **THEN** `--check` exits non-zero and names the stale file

### Requirement: CSV parser enforces the column contract strictly

The parser MUST implement RFC 4180 (CRLF, quoted fields, doubled quotes) and
require the exact 41-column header in contract order, rejecting bad columns,
sidecar version/dialect, required/nullable empties, malformed JSON, invalid
kinds/subcategories/modalities, duplicate `(provider, id)`, negative limits or
prices, unsorted tiers and baseline/source contradictions. Empty means
null/absent; zero stays a real value.

#### Scenario: malformed row rejected

- **WHEN** a row has a missing required cell, a malformed JSON cell, an unknown
  modality/kind/subcategory, a negative context/price or unsorted tiers
- **THEN** parsing fails naming the row/column/field and no catalog is built

#### Scenario: null vs zero stays distinct

- **WHEN** a price baseline output is `0` and another row has empty price cells
- **THEN** the first resolves with a real zero rate and the second resolves with
  no baseline and no invented numeric price

### Requirement: Catalog index keyed by exact and normalized identity

The validated CSV catalog MUST expose immutable model facts indexed by exact
`(provider, id)` and by lookup keys (normalized id, case-folded id, provider
prefix suffix, family prefix, tokens) while preserving CSV row order for
deterministic answers. Provider ids MUST be the CSV creator provider ids and
model ids MUST keep their original spelling (including `nvidia/…` ids).

#### Scenario: exact lookup

- **WHEN** a caller asks for a `(provider, id)` that exists in the CSV
- **THEN** the exact facts are returned (capabilities, limits, modalities,
  reasoning modes/effort/budget, web search/system messages, pricing baseline +
  tiers + source, taxonomy, display name, family, icon name)

#### Scenario: deterministic ordering

- **WHEN** two rows share the same normalized lookup key
- **THEN** row order from the CSV breaks the tie and repeated lookups return the
  same model

### Requirement: Model ID matching is deterministic and labels approximations

The matcher MUST resolve a bare or provider-prefixed id in fixed order: exact,
case-insensitive, normalized (separators folded, provider prefix stripped),
family/id prefix on token boundaries, token-overlap (Jaccard ≥ 0.6, ≥ 2 shared
tokens incl. one non-numeric, same kind only). Every match reports `matchedBy`,
`confidence` (`confirmed` only for exact, `reference` otherwise) and
`approximate`; a miss returns no facts.

#### Scenario: exact and provider-prefixed IDs match

- **WHEN** a caller queries `gpt-5.2` or `openai/gpt-5.2`
- **THEN** the exact model is returned with `matchedBy: exact`,
  `confidence: confirmed`, `approximate: false`

#### Scenario: approximate match is labeled reference

- **WHEN** a caller queries a similar but unknown ID (case/separator variant or
  family prefix)
- **THEN** the closest model is returned with `approximate: true`,
  `confidence: reference` and the matchedBy step that matched
- **AND** the UI labels those values 参考值 rather than confirmed facts

#### Scenario: no candidate is a miss

- **WHEN** a caller queries an ID sharing no tokens with any catalog model
- **THEN** the response reports matched=false and carries no facts

### Requirement: Catalog lookup endpoint and CLI apply parameters as config

`GET /v1/models/catalog?modelId=…[&modelId=…][&providerId=…][&kind=…]` MUST be a
read-only `model.read` endpoint (batch ≤ 64, 400 `invalid_request`, tenant-gated)
returning each query's facts, `iconName`, ready `providerModelRules`-shaped
`config` and source metadata. `keel model lookup <modelId>` MUST call it (exit 0
hit / 1 miss / 2 usage); `GET /v1/models/reference` stays separate.

#### Scenario: query returns ready config

- **WHEN** a reader queries a catalog model through the endpoint or CLI
- **THEN** the answer carries the model facts, the mapped reasoning levels,
  pricing and taxonomy, `iconName`, and a `config` that the models document can
  save as one exact rule

#### Scenario: malformed requests fail closed

- **WHEN** `modelId` is missing/blank/over the cap or `kind` is unknown/repeated
- **THEN** the endpoint answers 400 with code `invalid_request` and a message
  naming the field

### Requirement: UI shows catalog matches and applies defaults explicitly

The model parameter dialog and provider-add / provider model-ID flows MUST query
the lookup, render the match (display name, creator provider, `ProviderLogo`
mark, matchedBy, 参考值 badge when approximate), and let the reader explicitly
apply the parameters into the draft or write the catalog config. Applying MUST
NOT silently write; unchanged saves are no-ops and saves write only changed
fields; new copy uses `t()` in zh-CN and en.

#### Scenario: catalog match card in the dialog

- **WHEN** a model has no exact configured facts and a catalog match exists
- **THEN** the dialog shows the match card with mark, name, provider, matchedBy
  and 参考值 when approximate
- **AND** pressing apply prefills the draft fields without writing the document
  until the reader saves

#### Scenario: provider-add model ID defaults

- **WHEN** the reader types a new model ID in the provider-add flow and a
  catalog match exists
- **THEN** the model row / capability panel shows the catalog match and its
  parameters can be applied as the draft defaults, and the saved document writes
  only the fields actually changed

### Requirement: Background 8-hour refresh with atomic swap and persistence

`keel serve` MUST run a non-blocking 8h-jittered refresher (no startup network
I/O) fetching the latest release checksums, CSV and columns contract over HTTPS,
validating them, atomically swapping the runtime catalog and persisting the
last-good copy under `$KEEL_HOME/model-catalog/`. Startup loads that copy from
disk and falls back to embedded on corruption; failures keep the previous
catalog. `GET /v1/models/catalog/status` (`model.read`) reports source, counts
and last attempt/success/error.

#### Scenario: valid refresh swaps catalog

- **WHEN** the background fetcher validates a newer release
- **THEN** resolution/probe/lookup immediately use the new catalog and the
  persisted copy makes the same catalog active after restart
- **AND** the status endpoint reports the new release/sha/counts

#### Scenario: invalid or unavailable refresh keeps previous copy

- **WHEN** the download fails, a checksum mismatches, the contract/columns are
  invalid or a row fails validation
- **THEN** the previous catalog remains active, the error is recorded and logged,
  boot stays healthy and no partial catalog is swapped in

#### Scenario: concurrent swap is race-free

- **WHEN** resolution/probe/lookup run concurrently with a swap under
  `-race`
- **THEN** every reader sees either the old complete catalog or the new complete
  catalog, never a mix

### Requirement: Creator icon mapping is embedded and offline

The sync script MUST embed the models-json icon manifest and generate the pure
brand `vendorIds` → `iconName` mapping (rejecting duplicate brand vendorIds;
agent marks are not creators). Lookups carry `iconName`; the UI renders it via
`ProviderLogo`. Missing creator marks are bundled under
`web/assets/provider-logos/` with LobeHub MIT provenance and hashes; unknown
vendors render the neutral placeholder. No per-model logo is fabricated and no
runtime fetch of models.jixoai.com is allowed.

#### Scenario: manifest maps creators

- **WHEN** a catalog model of a manifest creator is matched
- **THEN** its lookup result carries the manifest `iconName` and the UI resolves
  the bundled mark via `ProviderLogo`

#### Scenario: unknown vendor falls back

- **WHEN** a provider id has no manifest creator entry or bundled asset
- **THEN** `ProviderLogo` renders the neutral placeholder and no other vendor's
  mark is used
