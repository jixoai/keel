# Design: keel-media-task-job

## 1. wire 事实（Owner 实测，jixoai/keel#133，2026-12-12）

| 步骤 | 请求 | 响应 |
|---|---|---|
| 图片 submit | `POST {base}/v1/images/generations`，`{model,prompt,size}` | `200 {"code":200,"data":[{"status":"submitted","task_id":"task_..."}]}` |
| 视频 submit | `POST {base}/v1/videos/generations`，`{model:duration:5, aspect_ratio:"16:9"}`（`model:kling-v2-6`） | `200 {"status":"submitted","task_id":"task_..."}` |
| 共用 poll | `GET {base}/v1/tasks/{task_id}` | `processing`（progress 50→99）→ `completed`；失败 `data.error.message`；`expires_at` |
| 图片结果 | poll 完成 | `data.result.images[0].url[0]` = 真实 PNG（1024×1024，852,835 B） |
| 视频结果 | poll 完成 | `data.result.videos[0].url[0]` = 真实 MP4（2,144,339 B，`ISO Media, MP4 Base Media v1`，sha256 `d3e1c3ed7c6f35f4e8108970e5c57108f444275832d5e7176498ecf981310874`） |
| 参考图 | submit body `image_urls` | 文档：最多 9 张，https URL / Data URI / raw base64 |

`base` 形如 `https://apib.ai/v1`（任务路径是 base 下的 `/tasks/{id}`）。

## 2. 生命周期与计费规则

```text
submit (POST, 恰好一次, 不重试)
  └─ 无 task id 且非 2xx        -> upstream error (不可重试, 无 task id)
  └─ 有 task id                -> poll
poll (GET, 幂等, 总超时 15min, 间隔 5s)
  ├─ processing/pending/未知非终态 -> 继续
  ├─ completed                  -> 取 family result 的 url[0]；expires_at 过期拒绝
  ├─ failed                     -> 终态 upstream error（原样报 data.error.message）
  ├─ cancelled                  -> 终态 cancelled（不可重试）
  ├─ 401/404 等非瞬时            -> upstream error（带 status，不重试）
  └─ 429/5xx/传输错误            -> 按轮询节奏重试（不重新 submit）
总超时/调用取消 -> timeout/cancelled，**保留 task id**，不重新 submit
```

- 总超时后 task 可能仍在服务端完成并计费，所以 adapter 只保留句柄，绝不自动重提。
- 视频提交是长任务且可计费，复用 PR3 的 `VideoJobJournal`：
  reserve(session, toolCallId) → 唯一 winner submit → 写 task id → poll；
  重放只 resume，不 POST；缺 journal/call id 立即 fail closed。
- 图片 submit 同样可计费，也走同一 journal：先完成输入校验，再
  reserve → 唯一 winner submit → 写 task id → poll；顺序/并发重放只 resume。
  校验失败不占用 journal，修正后同一 tool call 仍可提交。
- 并发等待预算：journal 默认使用调用方 job context 的 deadline（无 deadline 时
  15 分钟），覆盖 winner 的 reserve/submit/Put；winner 在 **reservation 成功即**
  写 `VideoJobSubmitLease`（早于 reservation 的 fsync，避免 Windows
  FlushFileBuffers 数秒窗口），`BeginSubmit` 再刷新到 submit 预算。等待方即使
  配置了更短的 `ReserveWait`，只要租约有效就继续等 task id；租约缺失/过期才按
  预算报 unknown outcome，绝不二次 submit。

## 3. 内存与 SSRF 边界

- 状态文档：`wireClient` 有界读取（默认 8 MiB，wiring 收紧为 1 MiB）。
- 产物：adapter 只拿到 `ProviderAsset{URL}`，由 `HTTPFetcher`（非公开地址拒绝、
  无凭据、重定向上限、32 MiB 上限）下载后写 layerfs；provider 的 URL 不上行。
  生产路径为 `HTTPFetcher.FetchTo` → `LayerFSStore.PutStream`：SSRF 校验、限流与
  SHA/落盘都在有界缓冲下完成，32 MiB 级 `TotalAlloc` 回归证明结果不整文件入内存；
  自定义非流式 fetcher/store 才回退到旧的 `Fetch`/`Put`。`PutStream` 与 `Put`
  一样拒绝零字节产物，fake 200 + 空 body 不会变成成功 artifact。
- 参考图：`sha256:` → `BlobReference` → `writeMediaInputJSON` 流式
  `base64.NewEncoder`；`data:` URL 只做有界长度校验后透传；`https:` 透传。
- submit 前 `checkTaskJobInputs`：参考图超过工具上限（8 张）或 layerfs 引用无可流式 store
  时在**预留 journal 与提交前**拒绝，避免污染 journal 或产生一个带截断请求的计费任务。
- provider 控制的错误字段（含 `error.code` 与 `message`）与 submit 错误信封必须
  使用本 provider 的 API key 做 `sanitize`，日志、事件、模型上下文均不得回显密钥。

## 4. 配置面

```json
{"id": "apib-image", "type": "image",
 "api": {"type": "openai-chat-completions", "baseUrl": "https://apib.ai/v1", "wire": "task-job"},
 "access": {"type": "api-key", "env": "KEEL_AITEST_MEDIA_API_KEY"},
 "modelIds": ["muse-image-ext"]}
```

- `api.type` 仍是传输协议词汇（这里沿用 `openai-chat-completions`，即 OpenAI-shaped
  submit 路径）；`api.wire` 才是媒体族选择器。两者正交，未知 wire 拒绝。
- 缺省 wire → `HTTPImageProvider` / `OpenAIVideoProvider`（现有行为，逐字节不变）；
  `task-job` → `TaskJob*Provider`。
- 工具 schema 不含 `wire`/`model`：模型不能选 wire，选择来自部署配置。
- `mediawiring.Options.TaskJobPollInterval` 只用于测试驱动真实 provider，零值保持
  文档的 5s。

## 5. 失败语义与工具信封

`mediaadapter.Error` 增加 `TaskID`，`ToolFailure` 增加 `task_id`：任务超时/失败时
操作者能带同一个 task id 续查或人工恢复，不需要重新提交（不重复计费）。
