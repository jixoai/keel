# media-task-jobs Specification

## Purpose
TBD - created by archiving change keel-media-aspect-ratio. Update Purpose after archive.

## Requirements

### Requirement: 图像 aspect_ratio 按 wire 归一与成形

图像 `aspect_ratio` MUST 同时接受 Hermes 静态值 `landscape|portrait|square` 与
provider ratio token `1:1|16:9|9:16|4:3|3:4|3:2|2:3`（大小写不敏感），并 MUST 先
归一为 ratio token：`landscape→16:9`、`portrait→9:16`、`square→1:1`。非法值 MUST
fail-closed，错误 MUST 列出全部合法拼写。

同步 OpenAI-images wire MUST 发送 `size`（`WIDTHxHEIGHT`）且 MUST NOT 发送
`aspect_ratio`；`landscape|portrait|square` 的既有像素映射 MUST 保持不变。显式
`size` MUST 覆盖 ratio 映射。

task-job 图像 wire MUST 发送 `aspect_ratio` ratio token 且 MUST NOT 发送 `size`。
该 wire 上的显式像素 `size` MUST 在 journal reserve 与 submit 之前以
`invalid_request` 拒绝，错误 MUST 说明该 wire 使用 `aspect_ratio` 而不是像素尺寸。

#### Scenario: task-job 发送 ratio token

- **WHEN** `image_generate` 以 `aspect_ratio: "landscape"` 走 task-job 图像 wire
- **THEN** submit body 含 `"aspect_ratio":"16:9"` 且不含 `size`

#### Scenario: 两种拼写同一份 body

- **WHEN** 同一请求分别传 `aspect_ratio: "landscape"` 与 `aspect_ratio: "16:9"`
- **THEN** 两次 submit body 相同

#### Scenario: 旧 wire 保持像素尺寸

- **WHEN** 同步 OpenAI-images wire 收到 `aspect_ratio: "landscape"`
- **THEN** body 含 `"size":"1536x1024"` 且不含 `aspect_ratio`

#### Scenario: 显式 size 在旧 wire 覆盖

- **WHEN** 同步 wire 收到 `aspect_ratio: "portrait"` 与 `size: "512x512"`
- **THEN** body 的 `size` 为 `"512x512"`

#### Scenario: task-job 拒绝显式像素尺寸

- **WHEN** task-job 图像 wire 收到显式 `size: "1536x1024"`
- **THEN** 返回 `invalid_request`（字段 `size`），submit 与 poll 计数保持 0，
  journal 无记录

#### Scenario: 非法值列出合法集合

- **WHEN** `aspect_ratio` 为 `"wide"`
- **THEN** 返回 `invalid_request`（字段 `aspect_ratio`），消息列出
  `landscape`、`portrait`、`square`、`1:1`、`16:9`、`9:16`、`4:3`、`3:4`、
  `3:2`、`2:3`
