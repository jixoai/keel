# model-catalog Specification

## ADDED Requirements

### Requirement: 媒体 wire 选择器 api.wire

provider 的 `api` MAY 声明可选的 `wire` 字段作为媒体族传输选择器；唯一接受值为
`"task-job"`。缺省或空值 MUST 表示现有行为：image 用同步 OpenAI-images wire、
video 用 openai-videos 异步 job wire。未知 token MUST 被拒绝（不猜测、不别名）；
`wire` 出现在非 image/video family（chat 等）MUST 在解析时作为配置错误拒绝。该字段
MUST 随解析后的 provider 视图（`ProviderView.API`）传递，媒体接线 MUST 只读这一个
事实。

工具 schema MUST NOT 新增 `wire` 或 `model` 参数：wire 是部署配置，不是模型选择。

#### Scenario: 缺省保持旧行为
- **WHEN** 一份既有 provider 文档没有 `api.wire`
- **THEN** 解析与接入行为与引入本字段前一致；图片仍走同步 wire，视频仍走
  openai-videos job wire

#### Scenario: 显式 task-job
- **WHEN** 一个 image/video provider 声明 `"wire":"task-job"`
- **THEN** 媒体接线构造 task-job provider，路由表与 fail-closed 语义不变

#### Scenario: 未知值被拒
- **WHEN** 文档写入 `"wire":"magic"`，或在一个 `type:"llm"` provider 上写
  `"wire":"task-job"`
- **THEN** 文档被拒绝并给出字段级错误；不会被当成缺省值静默接受
