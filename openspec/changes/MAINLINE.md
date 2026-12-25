# MAINLINE — Keel 程序板

> Owner 2026-11-22 裁决。本文件是唯一程序板（canonical board）；任务真值仍是各 change 的
> `tasks.md` + 证据。勾选数只表示板面状态，不表示本文件重新验收过实现。
> 更新：2026-12-16（keel-notify-devices 归档，Web Push 验收补齐）· 分支：`main` · 基线：`f0798098`
>
> **2026-12 计划书**：`openspec/changes/WORKPLAN-2026-12.md`（v0.8.0 后的残留、优先级与编排）。
> 当前活动 change：`keel-distribution-updater`（文档合并后归档）、`keel-plugin-runtime`
> （Phase 3：静态进程插件装配 + durable action tasks）；`keel-storage-dialects` 已归档
> 2026-12-01（4.1 转移到 `keel-plugin-runtime`）；`runtime-foundation`、
> `plugin-product-contracts` 已归档；`keel-ecosystem` 继续冻结。

## 当前状态（板面快照）

| Change | 勾选 | 状态 | 处置 |
|---|---:|---|---|
| `keel-harness-v2` | 133/174 | **已归档 2026-11-24（v0.2.0 已发布）** | 收口门与 G11 证据在 `archive/2026-11-24-keel-harness-v2/`；不再推进 |
| `runtime-foundation` | 39/47 | 已折叠（8 残余由 W11 关闭） | 见 `FOLDED.md` 2026-11-24 收口记录；不单开线 |
| `keel-ecosystem` | 4/72 | 冻结参考/backlog | Owner 2026-11-22；解冻前先做 PI parity 审计（多数能力已由 v2 以不同形态交付） |
| `keel-agent-team-v1` | 61/62 | 已被取代 | 归档；最后 1 条设计任务不做 |

已交付/已归档的锚点（只作事实引用，不重复验收）：

- **Web Push 通知能力（#349，2026-12-16）**：`keel-notify-devices` 四阶段
  （PR #364/#380/#394/#397，stage 4 = `f0798098`）全部合入后，follow-up
  `keel-notify-evidence` 补齐验收并使 change 38/38 完成，`openspec archive`
  归档到 `archive/2026-12-16-keel-notify-devices/`（13 条新增 requirement 全部
  合入 `specs/harness-core/spec.md`，逐字相等）。证据
  （follow-up change 目录 `keel-notify-evidence/evidence/`）：
  - 6.2 PG 双实现：临时 PostgreSQL 18.7 + `KEEL_TEST_DSN`，
    `go test -p 1 -count=1 -v ./internal/store ./internal/notify ./internal/harnessapi`
    = **987 PASS / 0 FAIL / 0 个 DSN 门控 SKIP**（rebase 到 `2878dc0e` 后的重跑；
    首次 981，main 在同包新增用例，两次的失败与 DSN 跳过均为 0；7 个 `TestPGNotificationDevice*`
    包装全部真实执行）；集群随后停止删除，13797 释放有 `receipt.json` 断言。
  - 6.3 E2E：脚本生成的 `report.html`（`scripts/keel-notify-e2e/`），
    33 条投递断言 + 42/42 浏览器/HTTP 断言 + 4 张真实截图（03/04 为不同帧，
    sha256 已断言不等）。投递腿用真实
    `notify.Service` + 真实 `webpush.Pusher`（只替换 resolver 与 sender 两个
    公开接缝）：在线设备 `skipped_online` 零 HTTP、离线设备恰好一次 `sent`、
    410 → `gone` + `disabledReason=push_gone` 且被运行中的 `keel serve`
    管理面读回、claim 后无记录 → 后继进程零 pusher 调用并记
    `push_result_unknown`。浏览器腿打真实 `keel serve` + 真实打包 web 客户端
    （设置-设备页、通知面板、真实会话 SSE `X-Keel-Device-ID` 引用计数）。
    显式豁免（报告内逐条写理由，2 条去重）：浏览器 service-worker `push` 事件
    （`nsh package --target web` 无自定义 SW 入口、无 FCM 凭据）、设备页渲染
    推送订阅行（该页是 SSH 设备面，推送设备管理面是 HTTP API）。
  - 6.4 安全负控：回环/RFC1918/链路本地/非 443/http/userinfo endpoint、
    off-curve p256dh、非 base64url p256dh、过短 auth 全部 400 且零密钥回显；
    VAPID 公私钥不配对启动失败（typed sentinel、不绑端口，`leaksPublicKey`/
    `leaksPrivateKey` 分别断言为 false）；用本次运行真实生成的材料值（设备
    `p256dh`/`auth`、VAPID 公私钥、完整 endpoint，只记 sha256 不落原值）逐字节
    搜索 16 份响应体 + 整份 `serve.log`（17 个文本目标、28,623 字节）：
    `leaks=0`、`endpointPathLeaks=0`（仅 `GET /v1/notifications/vapid` 按契约
    返回公钥单列为 `allowedPublicKeyExposure=1`）。
  - 4.3 补齐勾选（实现属 stage 1/2）：`go test -v ./internal/notify -run
    'Device'` 13/13 PASS；账号边界由 `internal/harnessapi` 三个
    `TestNotificationDevice*CrossAccount*` 覆盖。

- **v0.8.0 插件产品面 + 瘦分发 + 应用内升级（2026-12-01）**：tag `v0.8.0` @ `c83a15cc`，
  Release run `46636179513` 成功，22 个资产。默认 thin `keel`（macOS arm64 33.3 MB /
  Windows 34.3 MB）首用下载 PostgreSQL 运行时；`keel-full` 105.0 MB 内嵌 PG；`keel-lite`
  35.3 MB 纯 SQLite；web 载荷压缩到 18.7 MB；PG 运行时 71.2 MB（macOS）/ 15.1 MB（Linux）。
  同版交付插件产品元数据、local/layerfs/remote 项目文件根、SQLite 插件清单/审计与模型设置/
  密钥/MCP OAuth 平价、应用内更新（gh-proxy/自定义 mirror、SHA-256、`.app` 重签重启）
  与 Settings → About UI。归档：`plugin-product-contracts`、`runtime-foundation`、
  `keel-release-slim`。

- **v0.3.0 自包含发布（2026-11-25）**：tag `v0.3.0`；五平台单体二进制内嵌 PostgreSQL 18 +
  web 客户端；macOS `keel install` 生成 ad-hoc 签名 `.app`（不公证），`keel start` 零配置；
  发布资产与 SHA256SUMS 已出，下载页/首页/README 已切一键路径。v0.3.1 修复 Windows 内嵌 PG 的 `.exe` 查找与双击无参注册/启动（Windows 实机待 Owner 复验）。

- 身份/Bot/TeamBot/共享/审计：`keel-bot-identity-access` 2026-11-22 归档，A6 10/10 步、
  304/304 断言、P0/P1/P2=0；见 `.agents/docs/E2E-REPORTS.md` 2026-11-22 条目。
- `keel-harness-v2` 2026-11-24 归档：W11 收口门 E0/G0–G11 的证据、G11 活实例报告
  （10 步/10 断言/212 文件审计，复核 8.5/10）与 41 项未勾任务的逐条处置见
  `archive/2026-11-24-keel-harness-v2/DISPOSITION.md`；v0.2.0 于同日发布
  （tag `38a0713`，六资产 + SHA256SUMS 全量校验，keel.jixoai.com 已切版）。
- 任务→bash→capture→任务面板：W3/W4 主体已勾（面板已交付）。
- Web + TUI：W7/TUI 证据在；W10 触发器已勾；W12 UI 槽位已交付（`evidence/w12-ui-slots.md`）。
- 恢复：W8 子代理 resume 已交付；W11 G2 的 kill -9/容器重启端到端证据由 W2/W12 recovery
  切片的真实 SIGKILL 测试补强；G1 覆盖表 30 台机器 0 gap。

v0.2.0 发布后仍开的口子（归档板 41 项，按去向分组）：

1. **Alpha 残余（已关闭并归档 2026-11-24）**：OAR 专用渲染器 + 宿主任务图闭环由 `keel-oar-renderer` 交付
   （投影读取 API `GET /v1/sessions/{id}/external/projection`、外部运行卡经
   `keel.ui.tool-renderer`、任务图前后计数不变；reviewer 9/10）。
   R1 v2 已绿（pin e7361f8 / scenario r1-basic-v2 / 77 allow rules；152 leaf paths、
   103 allowed、0 unexpected；负控证明 allowlist 不能吞掉全部差异），仅 E0 的容器电池
   平台受限；G4 300MB 目标/组 OOM 同属平台受限（468MB ≤500MB 已记 PARTIAL）。
2. **官网 v2 刷新（已交付并归档 2026-11-24）**：`keel-site-architecture-refresh` 把 37 对中英文页面按
   harness v2 重写（插件标准 implemented/partly/deferred、事件 25 kind、API 路由补齐、
   新增 assembly/placement/tenancy/files/session-query/release/slots），四道门与部署全绿。
3. **自包含分发（P0 体验，已交付并归档 2026-11-25）**：`keel-self-contained` 把 PostgreSQL 18 +
   web 客户端内嵌进单二进制；`keel start` 零配置起服务，macOS `keel install` 生成 ad-hoc 签名
   的 `.app`（不公证）；release 矩阵按平台产出单体二进制。macOS 已实测，Linux/Windows 同机制待跑。
4. **客户端壳（P2，已交付并归档 2026-11-24）**：`keel-client-shell` 声明 `singleInstance` +
   `keel://` scheme；session/decision/settings 深链、托盘、`mod+shift+k` 唤回；桌面 host 生效，
   web/TUI no-op。macOS 包/单实例/深链分发已实测，托盘/快捷键视觉未验（截图受限）。
5. **客户端编辑器（P2，已交付并归档 2026-11-24）**：`keel-client-editor` 把 web Composer 换成
   `RichEditor`（Markdown 快捷输入、HTML 粘贴、Enter 发送/Shift+Enter 换行、5 行封顶），
   用户气泡按 Markdown 渲染、会话预览剥标记；TUI/原生保留纯文本。
6. **本机 PG 零配置（已交付并归档 2026-11-24）**：`keel-dev-pg` 先以脚本补洞，随后由
   `keel-db-cli` 收进产品 CLI：`keel db start|stop|status|dsn|env|reset`（默认
   `$KEEL_HOME/dev-pg`，仅回环、随机 0600 密码、PG18 门、reset 防护）；`keel serve`/`keel admin`
   在无 `KEEL_DSN` 时自动初始化/启动本地库（`--no-auto-db`/`KEEL_NO_AUTO_DB=1` 可关闭）；
   README/RUNBOOK/官网已改为自动初始化优先，`scripts/dev-pg.sh` 删除。
7. **客户端产品化（P2，updater 已交付并归档 2026-11-25）**：壳/编辑器/通知/1000 条长会话
   均已归档；`keel-client-updater` 提供无签名依赖的 `keel update [--check|--force|--manifest]`
   （公开 Release 页解析、同版本 SHA256SUMS 校验、替换前跑 `version`、同盘暂存原子替换；
   macOS `.app` 重 ad-hoc 签名，Windows 用退出后 helper 等锁释放再替换重启）；`keel install`
   另写带标记的 `~/.local/bin/keel` shim。Windows 运行期待实机验证。已发布 `v0.4.0`（Release 成功，五平台 + web zip + SHA256SUMS；官网已上线）。
8. **冻结 backlog（未开始/部分）**：插件生态（checkpoint、super-agent、creation 聚合、
   attachment/commands/permission/feedback、subprocess/terminal、bundles/presets、
   telemetry OTLP、testkit、credentials/storage/identity、keel.oar、ui-* 槽位内容、
   gbash mcp CLI、fileplugin 锁回收）；多租户插件面；macOS 原生 target；Rust+gRPC layerfs。
9. **运维/测试债**：keel 只发本仓 GitHub Release（2026-11-28 起删除聚合仓镜像与
   `FDE2E_RELEASES_TOKEN` 分支，`jixoai/fde2e-releases` 不再接收 keel 发布）；父仓 8 个子模块检出
   待同步（browser 有他人 WIP）。TUI 设置页 raw JSON 1 例与 headless 模式 4 个布局差异已
   于 2026-11-25 修复（keel `f120e70`；headless 409/409、TUI 409/409；Go CI run
   `45604850921` 全绿）。

**下一阶段：协作架构五条并行线（Owner 2026-11-25 立项）**：Bot 只定义角色；协作模式是
可插拔拓扑。`keel-collab-core` 先冻结 Mode/Host 契约；`keel-collab-subagent`（树形委派，
depth 默认 3/-1 不限）与 `keel-collab-superagent`（Source → Ticket → Assignment → Worker
工单/调度，不是更大的 sub-agent）依赖 core；`keel-checkpoint` 与 `keel-creation` 独立并行。
五个 change 的 proposal/design/spec/tasks 均已落地，严格校验通过；具体任务真值在各
`tasks.md`，不得在归档板上继续勾选。

**协作五条线交付快照（2026-11-26，main `5368acd`）**：

- `keel-collab-core` / `keel-collab-subagent`：Host/Mode 契约、深度策略（3/-1/0）、fork
  不耗深度、子代理取消/重试已交付；subagent 树/TUI 报告已出；**两者均已归档 2026-11-26**（core 的拓扑边界见 `docs/HARNESS.md` §3.6）。
- `keel-collab-superagent`：Source → Ticket → Assignment → Worker → Report/Attention →
  Channel 的 durable 闭环、产品 web/TUI 工单看板（`/superagent`，五态 + SSE invalidation +
  answer/resume/stop）与 Worker `report`/`ask` 模型工具已交付；独立复审 P0/P1=0。
  live GitHub 链路（5.2）作为外部凭据阻塞保留在归档任务中（不冒充已跑）；**已归档
  2026-11-26**。
- `keel-creation`：7 步 / 80 断言 / 53 文件覆盖 0 UNCOVERED；模型 read+write 改写 chunk 并
  实际渲染；会话 UI 批准；卸载零残留。独立复审的 P0（伪造 decision kind/派生审批 session）
  与 P1（viewer 误判、update 内容绑定、AI 写入口、证据）已修，复核 PASS；**已归档 2026-11-26**。
- `keel-checkpoint`：12 步 / 66 断言；自动/手动压缩、收窄压回、kill -9 恢复、权限 403、
  重置；锚点必须是消息边界、创建/恢复日志与 tokens/耗时指标已补。复核 P1（证据陈旧）已用
  `9c60445` 新报告关闭；**已归档 2026-11-26**。
- 公网报告：`https://local-kzf-keel-collab-reports.fde2e.com/creation-e2e-2026-11-26/report.html`、
  `.../checkpoint-e2e-2026-11-26/report.html`、`.../subagent-e2e-2026-11-26/report.html`、
  `.../superagent-e2e-2026-11-26/report.html`。

**下一波：插件生态三条（2026-11-26 立项，文档已落 `09bf003`）**：`keel-plugin-attachment`
（附件唯一 blob→模型输入→插件预览生命周期，插件只拿元数据）、`keel-plugin-commands`
（斜杠命令是有权限/审计/幂等的宿主动作，不是 prompt 模板）、`keel-plugin-telemetry`
（PI telemetry 契约插件化，OTLP 默认关、有界导出）。三者 `openspec validate --strict` 通过，
实现按各自 tasks 推进；默认边界：命令首版 idle-only、附件首版不做字节处理、telemetry
bundled 默认关闭。

## Owner 裁决（2026-11-22，记录，不再讨论）

1. `keel-harness-v2` 是唯一活跃主线；其他 change 不得并行推进。
2. `runtime-foundation` 残余折叠进 W11 G4/G10（RLS/quota/RSS/chaos/cleanup），不单开线。
3. `keel-ecosystem` 冻结为参考/backlog；只有 W11 实际需要的条目才可后续取用。
4. `keel-agent-team-v1` 已被交付的 Bot/TeamBot 模型取代；最后一条设计任务不完成。
5. Alpha 范围是垂直切片（见下）；范围外一律 defer，不扩线。
6. Skill 脚本默认允许（Owner override）；不新增 deny-by-default。

## Alpha 垂直切片（只做这些）

- 身份/Bot/TeamBot/共享/审计。
- tasks → bash → capture → task panel。
- 一个 OAR 外部工具（Codex）。
- UI slots + 一个 Native chunk 插件。
- 重启恢复 + memory gate + resource cleanup。
- Web + TUI。

## 活动切片与依赖顺序

```text
W0.5 插件全景/扩展面冻结
  -> W9 OAR（Codex；实现前先冻结 OAR 契约，W0-6）
  -> W12 slots + Native chunk
  -> W2/W12 recovery（组恢复、supervisor、配置化 resume）
  -> W11 收口门（E0/G0-G11）
```

- **W0.5**：catalog id/status/wave、layer、四层装配、seam、extensibility 格式冻结；后续
  slots 和 OAR 都依赖它。
- **W9**：OAR 契约冻结 + sidecar + record stream + 外部工具渲染器；只接 Codex 一条真链路。
- **W12 slots**：`keel.ui` 槽位机制 + 基础槽位 + 四形态 + `chunk` 验收；只要求一个 Native
  chunk 插件，不铺 42 个 W12 插件。
- **W2/W12 recovery**：组槽位/排队或 429 口径、组 OOM、supervisor/升级阶梯、resume 配置；
  复用已交付的 W8 subagent resume，不重做。
- **W11**：按 `acceptance.md` 的 E0→G0→G1→…→G11 顺序收口；前置门未绿，后续门不成立。

**插件生态交付快照（2026-11-27）**：`keel-plugin-telemetry` 已归档（真实服务 E2E 8 步 /
104 断言，collector 收到 run span/metric/log，采样与停用均生效）；`keel-board-v1` Phase 0
独立仓库已在 `d5a9e0a` 打 `v0.1.0`，最终独立复审 P0/P1=0，CI test+stress 同一 commit 全绿。
`keel-plugin-attachment` 已归档（UI 切片两轮复审 + E2E 证据绑定最终分支，公网报告
https://local-kzf-keel-live-gh.fde2e.com/attachment/report.html）；`keel-plugin-commands` 已归档（10 步/37 断言/19 图，56 文件 COVERED、UNCOVERED=0，
公网 https://local-kzf-keel-live-gh.fde2e.com/commands/report.html）。三条插件 change 均收口。

## 明确 Defer（Alpha 不做）

- macOS 原生打包/签名/更新器（保留 web/TUI；macOS target 产物后置）。
- layerfs Rust + gRPC（Phase A Go CAS 继续用；ADR 保留为扩展实现）。
- 多租户插件面（`plugin_state(tenant_id,...)`、`/v1/plugins` 租户过滤）。
- super-agent。
- 完整 spill / compaction / checkpoint / prompt-cache。
- bundles / presets。
- 全部 42 个 W12 插件（只做 slots + 一个 Native chunk 验收所需的条目）。

## 规则

- **只有 `keel-harness-v2` 前进**；`runtime-foundation`/`keel-ecosystem`/`keel-agent-team-v1`
  不再勾任务、不再开分支、不再单独验收。
- 任何新需求先判断是否属于 Alpha 垂直切片；不属于则登记到本文件 Defer 或 `FROZEN.md`。
- 本文件不替代 `tasks.md`；勾选/证据变更回各 change，程序级状态只改本文件与
  `.agents/docs/MAINLINE-STATUS.md`。
- 归档不改变历史：`keel-agent-team-v1` 以 `--skip-specs` 归档，不把旧 AgentTeam 规格写进
  `openspec/specs`。

## 链接

- `openspec/changes/archive/2026-11-24-keel-harness-v2/tasks.md`
- `openspec/changes/archive/2026-11-24-keel-harness-v2/DISPOSITION.md`
- `openspec/changes/archive/2026-11-24-keel-harness-v2/acceptance.md`（验收判据）
- `openspec/changes/runtime-foundation/FOLDED.md`
- `openspec/changes/keel-ecosystem/FROZEN.md`
- `openspec/changes/archive/2026-11-22-keel-agent-team-v1/SUPERSEDED.md`
- G11 报告：https://local-kzf-keel.fde2e.com/report.html
- OAR + 官网验收包：https://local-kzf-keel-oar.fde2e.com/report.html
- `openspec/changes/archive/2026-11-24-keel-oar-renderer/`（投影 API + 外部运行卡 + 任务图证明）
- `openspec/changes/archive/2026-11-24-keel-site-architecture-refresh/`（官网 v2 刷新，37 对页面）
