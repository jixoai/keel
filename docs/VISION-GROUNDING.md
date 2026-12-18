# 视觉 grounding（vision_ground）

> change `keel-cu-ownerbot-team` task 4.2a；Desk 侧契约见 `fde2e-desk/docs/cu-contract.md`（curve/bbox/frame/act）。
> 本文只描述 Keel 的视觉 grounding 工具；不新增第二套 CU 工具桥，也不实现 OCR。

## 1. 工具与权限

模型可调用工具名：`vision_ground`（media extra，不属于 11 个 builtin，也不是新的聚合工具）。
权限 key：`vision.ground`（session 资源、`viewer` 关系；见 `internal/access/keys.go`）。
它不在 `media.invoke` / `model.invoke` 之下：读一帧屏幕并消耗视觉 Provider 凭据是独立能力。

## 2. 输入

```json
{
  "image_ref": {"snapshot_id": "snap_01J9Z2Y8V3"},
  "question": "发送按钮在哪？",
  "frame": {"width": 1280, "height": 832}
}
```

`image_ref` 接受两种形态：

1. **Desk observe 帧（首选）**：`{"snapshot_id":"snap_...","mime":"image/jpeg","bytes":184320,"width":1280,"height":832,"sha256":"..."}`。
   `mime`/`bytes`/尺寸可从 observe 的 `frame` 字段带入，但它们只是**断言**：工具始终通过 Desk
   loopback token 客户端读取 `GET /cu/v1/snapshots/{id}?frame=file` 的可信元数据并核对，
   不一致即拒绝。帧字节由 `GET /cu/v1/frames/{id}` 流式读取。
2. **字符串引用**：`"sha256:<hex>"`（layerfs，推荐）、`"data:image/...;base64,..."`、`"https://..."`。
   与 `image_generate` / `video_generate` 使用同一个 `ReferenceResolver` 策略；data URL 按资产上限
   （base64 展开后约 43.7 MiB）校验，普通 URL 仍限 2 KiB。

**拒绝**：任意本地路径（`path`）、任意远程 `http://` URL、对象里的 `url` 字段。Desk 帧只能走
`snapshot_id` 的 loopback token 路径；Provider 侧 https 仍是既有策略（由 Provider 拉取）。

`question` 必填，最长 4096 字节。`frame` 仅用于结果元数据，bbox 始终归一化。

## 3. 输出

```json
{
  "success": true,
  "provider": "decision",
  "model": "jev-1.14",
  "frame": {"width": 1280, "height": 832, "normalized_space": "capture_bounds"},
  "bbox": {"space": "normalized_0_1", "x": 0.83, "y": 0.88, "w": 0.07, "h": 0.05},
  "target": {"kind": "bbox", "space": "normalized_0_1", "x": 0.83, "y": 0.88, "w": 0.07, "h": 0.05},
  "action": {"type": "click", "button": "left", "click_count": 1},
  "confidence": 0.9,
  "labels": ["send"],
  "image": {"source": "desk_frame", "mime": "image/jpeg", "bytes": 184320, "snapshot_id": "snap_..."}
}
```

- `bbox` 与 Desk `act.target` 的 `normalized_0_1` 完全一致：`x/y` 是左上角，`w/h` 是尺寸，均为帧的 0..1 分数。
- `target` 只在输入来自 Desk `snapshot_id` 时输出，可直接作为 `act` 的 `action.target`；layerfs/data/https
  引用没有 `snapshot_id`，`target` 省略并带 warning，避免把不可执行的坐标交给 Desk。
- `action.type` 只会是 `click`、`type_text`、`none`。`none` 可没有 bbox；其他动作必须有 bbox。
  decision box 路径只提供位置，不推断动作，返回 `none` 并带 warning。
- `confidence` 缺失时不伪造 0；Provider 明确给出时必须在 0..1。
- `image` 只含来源/mime/字节数/sha256/snapshot_id，不含 base64、图像字节、URL 查询串、凭据或价格。

Provider 返回的框可以写成 `x/y/w/h`、`x/y/width/height` 或 `left/top/right/bottom`；三者都归一化成
`x/y/w/h`。缺边、倒置、零面积、越界、非 normalized space、未知动作都会被拒绝，不会补成默认框。

## 4. Provider 选择（tenant 配置，不是模型参数）

`internal/mediawiring` 的优先级：

1. 租户默认 selection 指向的可用视觉目标；
2. 第一个 TypeSafe/Jev decision 模型（`box` 原生支持）；
3. 第一个 `llm` 模型，声明 `properties.inputFormat.image=true` 且走 `openai-chat-completions`。

只有租户文档 `providers[].modelIds` **显式声明**的模型才会被选中；嵌入 catalog 的 baseline 事实
不会自动开启 `vision_ground`。Provider/model 是部署配置，工具 schema 没有 `model`/`provider` 参数。

- decision 路径：`POST {base}/v1/systemone`，一个 `box` 问题，`state.image_url` 流式传入；
  `TypeSafe-Danger-Zone-Images: true` 头；只返回框和置信度，不伪造点击动作。
- chat 路径：`POST {base}/chat/completions`，一条 `image_url` data URL；本地小视觉模型只要实现
  OpenAI 兼容 chat completions 即可复用该路径。
- 无凭据：工具仍存在，调用返回 typed `missing_credentials`，不发生请求。
- 无 base URL / 不支持的 wire：不装配该候选；若还有下一个候选则继续尝试，最后记录 issue。
- decision 路径在发送前检查 adapter 的 media/body 上限，超限不打开图像流。

## 5. 内存与边界

- layerfs `sha256:` 与 Desk 帧都通过 `writeMediaInputJSON` / `base64.NewEncoder` 直接流入 Provider
  请求体；**不调用 `io.ReadAll`、不构造整图 base64 字符串**。
- 请求体估算走同一 writer 的计数 sink：blob/stream 只按声明大小计入 base64 展开长度，不打开对象。
- Desk 帧大小上限 = min(`MaxAssetBytes`, Desk 单帧 8 MiB)；chunked 响应也由 8 MiB 限流器读取，
  超限返回 `frame_too_large`。调用方传入的 `bytes` 不能放宽上限。
- HTTP 客户端有界、响应体有界（vision chat 默认 256 KiB）；取消/超时映射为 typed
  `cancelled`/`timeout` 且标记不可重试；Desk 的取消/超时 cause 会透传。
- Provider panic 在 adapter 边界恢复为 `provider_unavailable`；工具边界再兜底一次。
- 结果、日志、错误和 audit 不包含图像字节、base64、Bearer token 或 Provider key。

## 6. 验收状态（task 4.2a）

已覆盖（确定性 fake / mock Provider）：

- layerfs sha256 流式图片进入请求体，且请求体不含原始字节；
- Desk snapshot 可信元数据 + 帧流式读取、Bearer 注入、大小/无效 id/点段/401/404/410/取消/超时负向；
- decision box 与 vision chat 两条 Provider 路径的 bbox 归一化与非法答案拒绝；
- 缺凭据 typed `missing_credentials`、无 Provider 不装配、权限 key `vision.ground`；
- 超时/取消（不可重试）、响应上限、chunked 帧 8 MiB 上限、结果与上游错误脱敏；
- 仅 Desk snapshot 输出 `target`，非 Desk 引用带 warning；decision 路径不伪造动作；
- Owner Bot（tenant-admin 持有 `vision.ground`）仍不暴露/不可自授权 `vision_ground`。

**未实机验证**：真实视觉 Provider/真实 Desk 帧框选需要同机 Desk CU 与真实 key，留给 task 4.5/6.1；
本任务不声称已通过实机框选。
