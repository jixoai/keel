# Proposal: keel-media-aspect-ratio

> 立项：jixoai/keel#294（2026-12-14）。基线：`main` @ `cb56f577`。
> 定位：图像 `aspect_ratio` 的 wire 形态修正。只改 `internal/mediaadapter` 的图像
> 参数归一与 task-job 图像 submit body；不改 schema、版本号、视频行为与配置词汇。

## Why

task-job（Muse）图像线在真实网关上必然失败（issue #294）。adapter 把
`aspect_ratio` 全局映射成像素尺寸（`landscape → 1536x1024`），而 Muse 明确拒绝
像素尺寸并要求 ratio token：

```
image.submit: Invalid request format: Muse does not support size/aspect_ratio "1536x1024";
use aspect_ratio: 1:1, 16:9, 9:16, 4:3, 3:4, 3:2, or 2:3 (pixel sizes are not supported)
```

同时 adapter 只接受 `landscape|portrait|square`，调用方即使知道 provider 要什么也
传不进 `16:9`。同一 key/base 直连不带 `aspect_ratio`/`size` 可拿到 `task_id`，
所以不是凭据或连通性问题。

## What Changes

1. **先归一成 ratio token**：`aspect_ratio` 同时接受
   `landscape|portrait|square` 与 `1:1|16:9|9:16|4:3|3:4|3:2|2:3`；别名
   `landscape→16:9`、`portrait→9:16`、`square→1:1`。非法值 fail-closed，错误
   消息列出全部合法拼写。
2. **按 wire 决定形态**：
   - 同步 OpenAI-images wire：继续发 `size`（`WIDTHxHEIGHT`），不发
     `aspect_ratio`；`landscape/portrait/square` 的既有像素映射不变。
   - task-job 图像 wire：发 `aspect_ratio` ratio token，不发 `size`。
3. **显式 `size` 语义**：同步 wire 上显式 `size` 仍覆盖 ratio 映射；task-job 图像
   wire 不支持像素尺寸，显式 `size` 在 journal reserve 与 submit 之前以
   `invalid_request` 拒绝，错误直接说明该 wire 要 ratio token。
4. **工具 schema**：`image_generate.aspect_ratio` 的 enum 扩展为两种词汇，模型可
   直接传 ratio token。
5. **测试**：task-job body 含 `aspect_ratio:"16:9"` 且不含 `size`；旧 wire 仍发
   像素尺寸；`"16:9"` 与 `"landscape"` 产出同一份 body；非法值列出全部合法值；
   task-job 显式 `size` 在 submit 前被拒。

## Impact

- 修改：`internal/mediaadapter/image.go`（归一与同步 wire 尺寸映射）、
  `internal/mediaadapter/task_job.go`（task-job 图像 body 与显式 size 拒绝）、
  `internal/mediaadapter/tools.go`（schema/描述）。
- 测试：`internal/mediaadapter/{image,hardening,task_job}_test.go`、
  `internal/mediawiring/task_job_test.go`；`scripts/media-task-job-e2e/main.go`
  的 e2e 请求改用 `aspect_ratio`。
- 行为不变：同步 wire 的既有三种 ratio 像素映射、视频 task wire、配置词汇、
  journal/计费语义。

## Non-goals

- 不改 OpenSpec schema、产品版本号或存储 schema。
- 不新增 provider 能力探测字段；task-job 图像 wire 按 provider 文档（ratio token
  可接受、像素尺寸被拒）固定形态。
- 不处理视频 `aspect_ratio`（视频 wire 原本就传 token）。
