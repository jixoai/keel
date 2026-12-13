# 2026-12-13 视觉切片（历史口径）

本目录是 #228 合并时生成的 before / after 视觉切片，`capture.mjs` 固定配对
`12aa23c9` → `98ec1aa6`。其中的 PNG、`steps.json`、`pairs.json`、
`collection.json` 与 `report.html` 均按当时源码生成，**保持原文，不回写**。

## 为什么是历史口径

- 报告与 JSON 中的队列文案是 `本地乐观队列；服务端真值待 pendingInputs[] 接入`。
  这是 #238 语义合并前的文案；当前 HEAD 已改为 `当前任务结束后按顺序发送`。
- 审批选项当时还是 radio 语义（`[role=radio]`）；当前 UI 已换成 kit Buttons
  （`approval-option-*` testID），同级 `../after-browser.json` 与 `../shots/`
  也生成于同一时期，同样早于按钮改版。

因此本目录不能作为当前 UI 的可复现证据，也不应据其中的旧文案判定现状。

需要当前 UI 的证据时，生成新的 `visual-slice-<date>/`（例如
`visual-slice-2026-12-14/`），不要覆盖本目录的 PNG。
