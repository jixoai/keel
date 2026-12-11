# media-runtime-selection Specification

## Purpose

一次 attempt 的图片/视频模型选择：Bot 文档里的 `media.image`/`media.video`
（PR1 的写面事实）如何在运行时变成实际的 provider/model，以及引用不可执行时
的 fail-closed 契约。per-input 覆盖、视频异步 wire 与 artifact 读回不在本规格内。

## ADDED Requirements

### Requirement: 运行时按家族使用 Bot 的媒体选择

每个 attempt MUST 从其执行绑定（session 所属 Bot 或输入选中的 Bot；team 模式取
captain）读取 `media.image` 与 `media.video`。两个家族 MUST 相互独立：一个家族有
完整引用时 MUST 使用该精确 provider/model，另一个家族未声明时 MUST 继续使用
tenant family 默认。Bot 未声明任何媒体模型时 MUST 与 PR1 之前的 family 默认解析
完全一致。

选择 MUST 只来自 Bot 文档与本次 attempt 的绑定，MUST NOT 来自模型参数、请求体
或持久化的 run 事实；它是一次 attempt 的 transient 传输事实。

#### Scenario: Bot 图片引用覆盖 family 默认
- **GIVEN** tenant family 默认图片模型是 `img-default/img-default-1`
- **AND** Bot 的 `media.image` 指向 `img-bot/img-bot-1`
- **WHEN** 该 Bot 的会话调用图片生成工具
- **THEN** provider 请求的 `model` 是 `img-bot-1`，credential 是 `img-bot` 的，
  且 `img-default` MUST NOT 被调用

#### Scenario: 只覆盖一个家族
- **GIVEN** Bot 只声明 `media.image`
- **WHEN** 同一会话调用视频生成工具
- **THEN** 视频仍使用 tenant family 默认，图片的 override 不影响视频

#### Scenario: 未声明媒体模型的 Bot 保持旧行为
- **WHEN** 一个 `media` 为空的 Bot 调用图片或视频工具
- **THEN** 解析与 PR1 之前一致（tenant 选择默认模型，否则第一个 enabled family 模型），
  不新增 provider 请求

### Requirement: 不可执行的 Bot 媒体引用 fail closed

Bot 引用命名了 provider/model 时，运行期 MUST 按当前解析精确校验：provider 可见、
`executable`、非 demo；模型存在、family 与槽位一致、`enabled`；provider 的凭据可解析。
任一条不满足——包括 provider/model 被删除、模型被禁用、family 不符、provider 不可执行、
凭据缺失、存量半引用——MUST 返回 typed `config` 错误（`mediaadapter.KindConfig`），
MUST NOT 发起任何 provider 请求，MUST NOT 回退到 tenant family 默认。

半引用（providerId 或 modelId 缺一）MUST 作为 config 错误处理，而不是当作未设置。
存量半引用/失效引用 MUST NOT 阻止该 Bot 的文本运行：media 工具调用失败，文本路径
继续。

#### Scenario: disabled 模型
- **GIVEN** Bot 的 `media.image` 指向一个 `enabled: false` 的模型
- **WHEN** 调用图片生成工具
- **THEN** 返回 `error_type: "config"`，wire 请求数为 0，family 默认模型未被调用

#### Scenario: 被删除的 provider/model
- **GIVEN** Bot 引用写入后，settings 删除了该 provider（或模型）
- **WHEN** 调用对应媒体工具
- **THEN** 返回 `error_type: "config"`，wire 请求数为 0，不静默换模型

#### Scenario: wrong family
- **GIVEN** Bot 的 `media.image` 指向一个 `providerType: video` 的模型
- **WHEN** 调用图片生成工具
- **THEN** 返回 `error_type: "config"`，错误指出该模型属于 video，wire 请求数为 0

#### Scenario: provider 不可执行或凭据缺失
- **GIVEN** Bot 引用的 provider 缺少 base URL/access，或所需凭据无法解析
- **WHEN** 调用媒体工具
- **THEN** 返回 `error_type: "config"`，wire 请求数为 0

#### Scenario: 半引用历史行
- **GIVEN** 存储的 Bot 文档含
  `media: {"image": {"providerId": "img-bot"}}`（历史/非 HTTP 写入）
- **WHEN** 该 Bot 的图片工具被调用
- **THEN** 返回 `error_type: "config"`；attempt 本身仍可运行文本工具

### Requirement: 家族工具的存在性

tenant 文档声明了某 family 的模型（包括 disabled 或 provider 不可执行的模型）时，
该 family 的工具 MUST 仍然存在，以便 Bot 引用在运行期得到 typed config 错误，而不是
工具静默消失。文档中该 family 完全没有模型时 MAY 不接线该工具（absent family 的
既有语义）；此时不会发生任何静默回退或 provider 请求，但也不提供 typed config。

#### Scenario: 只有 disabled 模型仍暴露工具
- **GIVEN** tenant 文档只声明一个 disabled 的图片模型
- **WHEN** 一个 Bot 引用它并调用图片工具
- **THEN** 工具存在且返回 `error_type: "config"`，wire 请求数为 0
