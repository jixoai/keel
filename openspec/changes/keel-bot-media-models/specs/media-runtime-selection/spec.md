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
- **GIVEN** host 已接线 image family（存在 image route map），且 Bot 的 `media.image`
  指向一个 `providerType: video` 的模型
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

### Requirement: 媒体工具的存在性由 host 默认与 attempt selection 共同决定

host 的 Build MUST 保持 PR2 之前的存在性规则：只有该 family 存在可执行的默认模型
（tenant selection 命中或第一个 enabled family 模型）时才接线该 family 工具。没有
Bot 媒体选择的 attempt MUST NOT 因为「该 family 声明了 disabled/不可执行模型」而多出
一个工具；文档中该 family 完全没有模型时 MUST 保持 absent-family 语义（不接线）。

当 attempt 的 Bot 媒体选择对该 family 非零（完整引用或半引用）、且 Bot 的 Harness
授予该工具名时，该 attempt MUST 仍然暴露该 family 的媒体工具，即使 host 没有接线它：
provider/model 被删除、整个 family 不存在、只剩 disabled 模型、demo-only，或存量
半引用都 MUST 得到一个 typed `config` 失败，MUST NOT 以“工具不存在”静默消失，
MUST NOT 发起 provider 请求。

#### Scenario: 只有 disabled 模型且没有 Bot 选择
- **GIVEN** tenant 文档只声明一个 disabled 的图片模型，且 Bot 没有 `media.image`
- **WHEN** Build 组装 host 工具面
- **THEN** image_generate 不存在，行为与 PR2 之前一致

#### Scenario: 唯一模型被删除但 Bot 仍选择它
- **GIVEN** Bot 的 `media.image` 指向 `img/img-1`，settings 删除后该 provider 仍存活但
  目录中已没有该模型（或整个 family 没有模型）
- **WHEN** 该 attempt 调用图片工具
- **THEN** attempt 的工具面仍有 image_generate，返回 `error_type: "config"`，
  wire 请求数为 0

#### Scenario: family 完全不存在
- **GIVEN** 租户文档没有任何 image provider，但 Bot 仍声明 `media.image`
- **WHEN** 该 attempt 调用图片工具
- **THEN** attempt 注入 fail-closed 的 image_generate，返回 `error_type: "config"`，
  wire 请求数为 0

#### Scenario: demo-only family
- **GIVEN** 唯一的 image 模型属于 demo provider，Bot 的 `media.image` 指向它
- **WHEN** 该 attempt 调用图片工具
- **THEN** 返回 `error_type: "config"`，wire 请求数为 0（demo provider 不执行 Bot 选择）

#### Scenario: 半引用历史行
- **GIVEN** 存储的 Bot 文档含
  `media: {"image": {"providerId": "img-bot"}}`（历史/非 HTTP 写入）
- **WHEN** 该 attempt 调用图片工具
- **THEN** 工具存在且返回 `error_type: "config"`，错误指出引用不完整（incomplete），
  wire 请求数为 0；attempt 本身仍可运行文本工具

### Requirement: 运行期只校验 wire 必需事实

运行期对 Bot 引用的门槛 MUST 只覆盖 wire 实际需要的事实：provider 可见/`executable`、
非 demo、模型存在、family 匹配、模型 `enabled`、provider 凭据可解析。运行期 MUST NOT
重复写面的 provider `selectable` 或模型 `executable`（properties/options 完整性）
门槛：写面写入的引用 MUST 更严格，存量引用 MAY 指向这两个标志已不成立但 wire 仍可执行
的模型。这是接受的边界，不是静默回退。

#### Scenario: 存量引用越过写面标志仍执行
- **GIVEN** 一个存量 Bot 的 `media.image` 指向 enabled 但未声明 properties/options 的
  媒体模型（写面今天会拒绝）
- **WHEN** 该 attempt 调用图片工具
- **THEN** 该模型仍被执行（provider 请求使用它的 model id），不因写面标志失败

### Requirement: 坏媒体文档的边界

effective Bot 的 `media` 文档为 JSON `null` 或非对象时 MUST 作为 attempt 级 binding
错误拒绝：它无法被解释成任何选择，MUST NOT 被当作“未设置”并回退 family 默认。
team roster member 的媒体文档 MUST NOT 参与 team binding 解码：一个成员的坏行
MUST NOT 拖垮整个 team attempt；effective Bot（captain 或输入选中的 Bot）仍按上述
规则处理。

#### Scenario: effective Bot 的坏文档阻断 attempt
- **GIVEN** session 所属 Bot 的 `media` 存储为 JSON `null`
- **WHEN** attempt 解析执行绑定
- **THEN** binding 返回错误，不启动模型调用

#### Scenario: 成员的坏文档不拖垮 team
- **GIVEN** 一个 TeamBot 的 roster member 存储了坏 `media` 文档，captain 的文档合法
- **WHEN** 该 team attempt 解析执行绑定
- **THEN** binding 成功，captain 的媒体选择按规则生效
