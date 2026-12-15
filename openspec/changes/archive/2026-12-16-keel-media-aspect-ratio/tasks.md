# Tasks: keel-media-aspect-ratio

## 1. 归一化
- [x] 1.1 `aspect_ratio` 接受 `landscape|portrait|square` 与
  `1:1|16:9|9:16|4:3|3:4|3:2|2:3`，统一归一为 ratio token
- [x] 1.2 非法值 fail-closed，错误消息列出全部合法拼写
- [x] 1.3 显式 `size` 不再被 adapter 覆盖成解析后的像素尺寸，保持显式语义

## 2. 按 wire 决定形态
- [x] 2.1 同步 OpenAI-images wire 继续发 `size`，三种 Hermes ratio 的像素映射不变，
  body 不含 `aspect_ratio`
- [x] 2.2 task-job 图像 submit body 发 `aspect_ratio` token，不含 `size`
- [x] 2.3 task-job 图像 wire 显式 `size` 在 journal reserve/submit 之前以
  `invalid_request` 拒绝，理由说明该 wire 要 ratio token

## 3. 工具面与调用方
- [x] 3.1 `image_generate.aspect_ratio` enum/描述扩展为两种词汇
- [x] 3.2 `internal/mediawiring` task-job 测试改用 `aspect_ratio`
- [x] 3.3 `scripts/media-task-job-e2e/main.go` 改用 `aspect_ratio`

## 4. 验证
- [x] 4.1 task-job body 含 `aspect_ratio:"16:9"` 且不含 `size`
- [x] 4.2 旧 wire 仍发像素尺寸（回归）
- [x] 4.3 `"16:9"` 与 `"landscape"` 产出同一份 body
- [x] 4.4 非法值被拒且错误列出全部合法 token
- [x] 4.5 `go build ./...`、`go vet ./...`、`gofmt -l .`、
  `go test ./internal/mediaadapter/... ./internal/mediawiring/...` 全绿
