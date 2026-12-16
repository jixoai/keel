# Keel 交付编排（workflow.md）

> 事实基准：2026-12-16 晚，`origin/main = f2409a57`（v0.20.0–v0.21.0 已发；v0.22.0 发布准备 PR 在跑，未打 tag；0.21.0 之后 39 个 PR 已合（#365 起）；已关闭 #106/#107/#113/#137/#139/#168/#212/#309/#311/#312/#313/#349/#368/#376/#386/#387/#389/#400/#404/#408/#418；open issues 26）。
> 这是编排视图，不替代 issue / OpenSpec / PR 档案；具体行为变化以各 issue 和 change 为准。
> 自明性规则：每个“在跑”的项必须有 **owner、branch/worktree、下一道门、证据位置**；缺一项就标“未开始”，不写“推进中”。

---

## 1. 现在到底在跑什么

| # | 事项 | 类型 | owner / 工作目录 | 当前事实 | 下一道门 |
|---|---|---|---|---|---|
| — | v0.22.0 发布准备 | 发版 | `task/keel-v0.22.0` · `.worktrees/keel-v0.22.0` | 版本 0.22.0 / build 30；`docs/releases/v0.22.0.md` 覆盖 0.21.0 以来全部已合 PR；未打 tag、未发 release | PR 独立复核 → 合并；tag 由后续发版批次执行 |
| — | ComponentsPreview（协作者，非本编排） | 写（协作者在跑） | 协作者 · issue #316/#361 · `task/feat-components-preview-shell` · `keel/.worktrees/keel-components-preview` | 分支 head `89d71825`；#361 更新 2026-12-16T10:17Z（no-iframe 双 NSH player）；worktree 有未提交改动；无 PR | 由协作者自收 canonical report/PR；本编排只监控不抢写 |
| 424 | CI 再加速 / runner 排队 / 外部 PR 审批 | 文档（决策） | `task/keel-ci-speed` · `keel/.worktrees/keel-ci-speed` | 量测（15:44Z 前）：`test-windows` 因 `WIN_POOL` 指向 public repo 不可达的 runner 组排队 1h16m–3h27m；Owner 已删 `WIN_POOL`/`MACOS_POOL`，Release 改 hosted；web shard a 串行附加门占 5.4–11.8m；nightly 跑全量 job；无原生 queued-fallback | PR 合并；旧 queued runs cancel/rerun；重新启用 self-hosted 需 approval + workflow-diff review + ephemeral/JIT；nsh 0.10 已合 `e510867e`，实现分单随后 |

**上表是本编排的活跃面**：我们自己的写线只有 v0.22.0 发布准备；ComponentsPreview 是协作者独立 lane，不计入本编排；未列出的 issue 都在下面的批次里排队，不把未开始的事写成“推进中”。#421 archive 等下一批事项见 §5。

### 1.1 本批已合入 main（v0.22.0 范围，`origin/main = f2409a57`）

| PR | 事项 | 事实 |
|---|---|---|
| #421 | Bot 头像/项目 Logo 资源引用（#139） | `resource_blobs` + tenant schema v30；PG/SQLite 回填；`409 blob_not_found`；sweeper 排除；`f2409a57` |
| #417 | Board 证据可复现 + 浏览器门 + 390 44px（#309） | 72/72 cells；11 例浏览器门进 CI shard a；390 tab 39→44px；`5936b19b` |
| #420 | MCP stdio 有界关闭（#418） | Send 可中断；unblock-before-join；2s 预算 0.55s 返回；`eaac3cdf` |
| #419 | Trigger 游标排水（#168） | `CloseContext` 先 drain 后 cancel；5s 默认；`AbandonedJoins`；`36ec7373` |
| #416 | Sandbox 宿主能力映射 + run（#159） | `POST /v1/sandboxes/{ref}/runs`；默认 root `browser,git`；syscalls 不隔离；`ccb5bf68` |
| #415 | Bot 安全删除（#66 写面） | `DELETE /v1/bots/{id}`；403/409；历史保留；`328a8499` |
| #414 | 项目成员 bot.read 收口（#311） | `authorizeProjectMemberBots`；不可读/不存在同 403；原子拒绝；`102c55c0` |
| #413 | Desktop exit P2 收口（#108） | 6 项 bounded join/abandon；handler join；`9ee112df` |
| #412 | models-json 快照 + 分层定价（#386） | 332 providers/10,381 models/7 kinds；离线 `--check`；`catalogPatch`；`b1babd1a` |
| #411 | Tasklog 投影修复（#137） | 账本重建 + 原子投影；kill -9 覆盖；tenant v29；`7d9cac63` |
| #410 | updater 镜像 manifest（#113） | manifest → 302 → 200 内联页；坏 manifest fail closed；`c304d33f` |
| #409 | 英文页 purity 门进 PR CI（#408） | source+rendered 双扫；修复 #398 泄漏；`7f5b6900` |
| #407 | workflow 2026-12-16 批次事实 | `5c962bec` |
| #406 | #349 验收证据 + 归档 notify | 33/33 delivery、42/42 browser/HTTP、987 PG、leaks=0；`75216b2b` |
| #405 | files/fetch 稳定 code + 抓取预算（#404） | `{error,code}`；`/v1/capabilities` `urlFetch`；`2878dc0e` |
| #403 | shard 未声明项自动落组（#400） | 纯函数 placement；79,600 pairs 0 moves；`740ab91c` |
| #402 | board/harnessext 测试去赌注（#92/#168） | locked buffer、注入 `Now`；`80f655d3` |
| #401 | modelcfg 声明零值/嵌套 null（#106） | operative key、declared zero、clear；`8a9fe6a3` |
| #399 | Windows 打包去 POSIX shell（#245） | Go driver 替代 bash；tag-run 证明仍待下一次 tag；`0b18d537` |
| #398 | 决策多问题 + skip（#387） | `questions[]`/逐题锁/skip 限制/能力门；`cadd96b3` |
| #397 | Web Push stage 4 | delivery 摘要、5s sweep drain、panic containment；`f0798098` |
| #396 | shell 版本参数 + 证据收口（#381） | `version` 必填；32 checks；`b3481f53` |
| #394 | 账号 PATCH + Bot 凭证审计（#389） | `PATCH /v1/accounts/{id}`；吊销审计同事务；`02e0d784` |
| #393 | 服务端 URL 抓取核心（#391） | SSRF 栈、`file.fetch`、magic sniff；`a666ea39` |
| #392 | CI 提速（#376） | 35.5–45.2m → 23.1m；race 三组；`09e6fa78` |
| #388 | shell 材质 + macOS 导航（#381） | Liquid Glass/Vibrancy/Mica/渐变；208px 导航；`e51ea5c1` |
| #385 | Work IA 精简设计（#371） | 设计 + OpenSpec 定稿，无产品代码；`4c47e8ea` |
| #384 | OpenSpec 归档 7 个 change | `fa32f4e1` |
| #383 | workflow 更新到 v0.21.0 | `02a84101` |
| #382 | Provider 七类 taxonomy（#372） | 七类 + subcategory；`GET /v1/models` 发布；`781efebe` |
| #380 | Web Push stage 3 | VAPID sender、targets、410 停用；`a8c9457d` |
| #379 | Settings principal 守卫（#368） | sessionGeneration + 页面级门；`9dfdf1ca` |
| #378 | bash 项目/Board 只读 CLI（#360/#159） | `keel project/board`；include 词表；`213a8939` |
| #377 | Settings 设备/沙盒读面（#228/#159） | 108/108、56 shots；`fdb99532` |
| #375 | commands.tui 等待解析命令（#352） | 测试修复；`48ee5a5b` |
| #374 | Windows 时序测试去赌注（#292） | 测试修复；`207cd429` |
| #373 | work-navigation/storage/deadline（#306/#312/#313） | P2-3/P2-4/P3-1；`2f3af8ac` |
| #369 | Web Push stage 2 | SSE presence、online 派生；`7b1891fc` |
| #365 | workflow 更新到 v0.20.5/v0.21 | `5359248b` |

**models-json 发布单列**：#412 只把 `jixoai/models-json` 的 pinned v1 快照嵌入 keel；模型库本身在独立仓发布，keel 的 `--check` 只防漂移，不随 keel tag 发布。

## 1.2 工作台 #228 进度（Owner 问的那条）

| 阶段 | 内容 | 状态 | 证据 |
|---|---|---|---|
| Phase 1 | Quiet Workshop：shell / 导航 / 令牌 / 组件 / 明暗 / 390·1280 | 已合 `9044fa53`（#230），v0.18.0 已发 | v0.18.0 产品清单 ⒈ |
| Phase 2 | working conversation：会话列、Composer 卡、审批按钮、工具组、面包屑 i18n | 已合 `478783f2`（#267），v0.19.0 已发 | v0.19.0 产品清单 ⒈–⒎ |
| Phase 3a | work-navigation：Bots/Projects/Sessions 三模式、Project 创建、Pin | 已合 `219153a1`（#293），随 v0.20.0 发布 | PR #293；#306 |
| Phase 3b | Sandbox 授权组 UI、Device/Sandbox 页 | 后端 guardian 决策链已合 `983b27d5`；只读 sandbox CLI（#367/A+B）已合；设备/沙盒读面 UI 已合 `fdb99532`（PR #377） | PR #362；#367；#377；#396（shell 材质/导航） |
| Phase 3c | Project×Board、复合 Logo 编辑器 | Project×Board 只读嵌入已合 `4d730f3e`（PR #366）；复合 Logo 编辑器未开始 | PR #366；issue #228 评论 |
| 修正项 | board 布局 #296、approval/字号/轮询 #299、decision 流/图标 P2 | 全部随 v0.20.0–v0.20.5 交付；敏感输入 #307、图标遗留 #325/#327/#329、TUI 性能 #357 均已合 | #296 / #299 / #317 / #322 / #337 / #356 / #357 |

一句话：工作台 Phase 1/2/3a 已随 v0.18.0 / v0.19.0 / v0.20.0 上线；3b 后端与读面 UI 已合（`983b27d5`/`fdb99532`）；3c 的只读 Project×Board 已随 main `4d730f3e` 上线（Refs #228）。shell 材质与一级导航已合（`e51ea5c1` + `b3481f53` 修 P1）；Work IA 精简设计已合（`4c47e8ea`），实现待开。

## 2. 为什么不是所有 issue 一起开

1. **单机重构建是互斥的。** 一次 NSH TUI/web 构建约 10–14 分钟；并行会互相拖慢，还会把正常的 30s 步预算拖成假超时。任何时刻只允许一个 `nsh test|package` 重构建；轻量的读/写代码可以并行。
2. **重 UI 写线最多 3 条，独立后端/文案 lane 可并行。** 本编排当前只有 v0.22.0 发布准备（版本 + 发布说明 + workflow 事实，无产品代码）；协作者 ComponentsPreview（#316/#361）是独立 lane，不占本编排写线预算；#137（tasklog）、#113（updater）已随本版交付，#108 的 P2 1–6 已由 #413 收口，items 7/8 未开。任何 `nsh test|package` 重构建串行，重 UI 不同时开第四条。
3. **读线最多 2 条。** 当前无读线；需要量测/审计时单开只读代理，不写产品代码。
4. **实现与复核分离。** 每个 PR 必须有独立 A/B/C 复核（安全/链路/视觉），实现方不得自审；CI 绿不等于可合并。
5. **真决策不猜。** 当前无 `await-owner`；#386（models-json 边界）已由 #412 交付并关闭，#235 已由 Owner 用常驻组织级 runner 解决，#252 已按 device→sandbox 落地。另 3 条 stale 标签在 `fde2e-omni-v2`（非本仓，不越界）。
6. **关闭要证据。** “看起来旧”不是关闭理由；先验证已完成/已吸收，再关。

---

## 3. 状态机（每个 issue 只能处在一个状态）

```
triage
  → issue / OpenSpec change
  → build（branch + worktree）
  → 机器门（测试、lint、截图、量测）
  → 独立复核（A 安全 / B 链路 / C 视觉）
  → merge（rebase/squash）
  → release（CI 唯一出口）
  → archive（OpenSpec + 关闭 issue）
```

退出条件：

- **triage → issue/change**：现象、证据、验收口径写清；待 Owner 拍板的加 `await-owner` 并同时发一条自明问题。
- **build → 机器门**：分支从 `origin/main` 起，禁止脏工作区；重构建串行。
- **机器门 → 复核**：UI 必须有 1280/390 × dark/light 的真实截图/量测；后端必须 SQLite + PG、RLS、race；没有“代码看起来对”这种证据。
- **复核 → merge**：P0/P1 清零；争议项补证据；`Closes #N` 不写限定词（会误关整个 issue）。
- **merge → release**：按批次；纯修复可 patch，UI/功能批次 minor；已公布 SHA 不重跑。
- **release → archive**：change 归档、issue 关闭、父仓指针跟上。

---

## 4. 当前批次（按顺序，不按编号）

### Batch 1 — P0 Owner 反馈（已交付 v0.20.0）

1. **#299 approval**：自由文本输入与服务端 deadline 倒计时已随 #301/v0.20.0 交付；暂停/停止倒计时与删 1s poll 是下一片（先接 decision stream）。
2. **#299 字号**：SheetHead 40/48 → 28/34 在 PR #317，windows 重跑后做 A/B/C。
3. **#299 轮询**：刷新入口/文案已清（#302）；decision poll 保留到客户端流覆盖后。
4. **#320 图标**：文字/emoji 图标保存前渲染成图片并上传，持久化只存图片引用（Owner 2026-12-14）。
5. 出口：独立复核 + 真实截图；approval 已发，不等 board/nav。

### Batch 2 — UI 交付（已交付 v0.20.0）

1. **#296 board**：已合 `cfc52577`；可展开频道上下文、标题 28/34、五态证据。
2. **#293 nav**：已合 `219153a1`；四档 viewport+滚动断言 26/26。
3. 出口：各自 A/B/C 独立复核；P0/P1 清零后合并。

### Batch 3 — v0.20.4/v0.20.5/v0.21.0（已交付）与 v0.22.0（发布准备中）

1. **v0.20.4 已交付**：tag `622e5116`；#327 主题中性图标、#329 live-ticket 预取、#339 journal clock 测试原语、#340 workflow 更新；资产 6/6，父仓指针 fde2e#90。
2. **v0.20.5 已交付**：tag `0734cc58`；#197 board P1 六项、#252 设备→沙盒级联、#325 board actor 头像、#342 video twin；资产 6/6，父仓指针 fde2e#91；Release 首次跑在常驻组织级 runner 上。
3. **v0.21.0 已交付**：tag `dc15c0b4`（Release run 49552130709）；Settings IA（#145/#161）+ sandbox guardian（#362）+ bash 只读切片 A+B（#360/#367）+ Project×Board 只读（#366）+ 协作者通知设备 stage 1（schema v27→v28）+ accessgate 编码路径修复；资产 6/6，父仓指针 fde2e#92 `175bf392`，预览 alpha-v0210（200，0 console errors）；发版中修了宿主 `rustup` 缺失（`~/.cargo/bin/rustup` 被独立 cargo 替换）。
4. **v0.22.0 已全部合入 main `f2409a57`**：#410（updater manifest）、#411（tasklog 投影）、#412（models-json 快照 + 分层定价）、#413（desktop-exit P2）、#414（项目成员 bot.read）、#415（Bot 安全删除）、#416（sandbox 宿主命令 + run）、#417（Board 证据/浏览器门/390 44px）、#419（trigger 游标排水）、#420（MCP stdio 有界关闭）、#421（Bot 头像/项目 Logo 资源引用，tenant v30）；以及 0.21.0 后已合的 #365/#369/#373–#409。发布准备 PR 只改 `cmd/keel/main.go`（0.22.0）、`web/nsh.json`（0.22.0/build 30）、`docs/releases/v0.22.0.md`、本文件。
5. **现在能不能发**：v0.21.0 已发；v0.22.0 的版本/notes/workflow 已就绪，但本 PR **不打 tag、不发 release**；合并后由发版批次执行 tag，tag 前不称“已发布”。main `f2409a57` 的 Site run 已成功，CI run 仍在跑且 `test-windows` 排队（不以“CI 全绿”作为发布依据，按 tag-run 结果验收）。
6. **发版步骤**：升 `cmd/keel/main.go` 与 `web/nsh.json`；写 `docs/releases/vX.md`；tag 触发 `release.yml`；资产 SHA 核验；父仓指针更新；alpha 预览重建；已公布 SHA 不重跑。
7. **不在本版**：Phase 3c 的写入面、无关 P2 长尾。

### Batch 4 — 后端/基础设施

1. #159 sandbox 宿主能力映射：guardian 决策链 #362、只读 CLI #367/#378、run/宿主命令 #416 已合；剩余 device-bound `keel sandbox run`、`sandbox cp`、durable definitions、#179、settings UI。
2. #292/#245 Windows 时序/打包：测试去赌注 #374、Windows 去 POSIX shell #399 已合；#292 残余与 #245 的下一次 tag-run/真实 Windows 验收仍开。#212 已由 #392 交付并关闭。
3. #87/#85 realtime 身份失效与跨进程变更流，直接服务 #299 的“去轮询”。

### Batch 5 — P2 长尾

按“影响真实用户路径 > 维护成本低 > 可独立验证”排序，一次只开一条写线；不为了清库存并行。

---

## 5. 全量积压编排（26 个 open issue，2026-12-16）

### 5.1 正在写/读

见 §1。我们当前只有 v0.22.0 发布准备（版本/notes/workflow），没有产品写线；协作者 ComponentsPreview（#316/#361，`task/feat-components-preview-shell`）是独立 lane，不计入本编排；#137/#113 已交付并关闭，#108 的 P2 1–6 已由 #413 收口，items 7/8 未开。同仓其他会话的 lane（#390 bash skills 设计、#391 files fetch 后续等）不在本编排表内，各自开 PR、互不抢写。

### 5.2 下一批（P1 / P0 后端）

| # | 事项 | 处置 | 触发/退出 |
|---|---|---|---|
| 159 | sandbox 宿主能力映射（p0） | guardian #362、只读 CLI #367/#378、设备读面 UI #377、run/宿主命令 #416 已合；剩 device-bound run、`sandbox cp`、durable definitions、#179、settings UI | 下一刀开实现；SQLite+PG+权限门 |
| 145 | Settings 信息架构二级导航 | 已由 #363 交付（`344a5abf`），#145 已闭 | — |
| 161 | Settings Provider logo + 二级导航 + 三栏 resize | 已由 #363 交付，#161 已闭 | — |
| 133 | Bot 级图片/视频模型 + 会话产物读回 | 核验 #232/#225/#226 后剩余项 | 有剩余才开；否则验证后关 |
| 212 | CI 耗时 | 已由 #392 交付（`09e6fa78`，23.1m），#212 作为 #376 重复单关闭 | — |
| — | #421 OpenSpec archive | `keel-bot-avatar-refs` 已 strict valid；本批其余 change 也不随发布 PR 归档 | editorial 批次单独开，不并入 v0.22.0 |

### 5.3 决策 / 已答复

| # | 事项 | 处置 |
|---|---|---|
| 235 | self-hosted runner 去留 | 组织级 runner 已注册（`self-hosted/macOS/ARM64`）；#424 复核发现 public repo 的 runner group 访问未配置（`Default` 禁止 public，`Pub` 未选 keel）。Owner 已于 15:44Z 删除 `WIN_POOL`/`MACOS_POOL`，CI/Release 回到 hosted；重新启用需 Pub membership + `all_external_contributors` + workflow-diff review + ephemeral/JIT；见 `docs/ci-speed.md` §3.1/§5 |
| 252 | Table1/Table2 推导语义 | 已按 device→sandbox 的保守/`--force`/AlertDialog 交付（#347）；issue 已闭 |

### 5.3.1 轮询台账结论（2026-12-14）

- **可先清**：plugins 两处 header 刷新、settings-storage header 刷新与「轮询」Badge、`board.queue.refreshFailed`「刷新失败」、attachment「已停止刷新」。
- **不能直接删**：`store.ts` 的两个 1s decision journal poll。decision 不是 kernel SSE 的 event kind；现有推送只有 opened/answered，`timed_out`/`cancelled` 没有 emit。先补 session-level decision SSE（连接 snapshot + opened/answered/timed_out/cancelled），再删 poll；`store.ts` 的 deadline replay 保留。
- **storage 10s fallback**：`storage.events=false` 的部署需要 gated fallback，不能无条件删；目标部署是否总是 true 未核实。
- **不是页面轮询**：`update.ts` 800ms 进度、缩略图 bounded retry 是操作级；session list 是 SSE 事件后的 600ms debounce，没有定时器。都不要误删。
- **顺序**：refresh-copy（已发 #302）→ decision SSE 后端（已发 #300）→ 客户端接 `epoch:seq` 流、暂停/停止 UI、按覆盖删 poll（#322/#335 已发）；Poll A 还负责非活跃会话的 pending-command replay，未证明被流覆盖前必须保留。

### 5.4 基础设施 / 债务

| # | 事项 | 处置 |
|---|---|---|
| 292 | Windows 三个时序测试连续超时 | #374 已合（`207cd429`），`Refs #292` 保留残余；剩余按“时钟 seam/预算”继续 Batch 4 |
| 352 | commands.tui「单 text 属性」shard a 偶发 5s 超时 | #375 已合（`48ee5a5b`），`Refs #352` 保留 dropped-keys 机制未复现项 |
| 245 | Windows 打包仍依赖 POSIX shell | #399 已合（`0b18d537`）：Go 驱动替代 bash，`rustup which` + 版本对照；tag-run 真实证明与 Windows 验收仍开 |
| 168 | trigger catch-up 重放窗口 flaky | #402 测试 seam（`80f655d3`）+ #419 产品侧 `CloseContext` 先排水后 cancel（`36ec7373`）；#168 已关 |
| 92 | boardintegration 同步日志共享 buffer race | #402 已合（`80f655d3`）：裸 buffer → 锁 buffer（变异 6 次 DATA RACE vs 0） |
| 90 | SQLite 内核深度绑定/拆分 | 架构项，Batch 5；不阻塞产品 |
| 87 | 身份失效事件跨进程化 | 与 #299 去轮询同向，Batch 4 |
| 85 | SQLite 跨进程实时变更流 | 同上；先给缺口清单，不先造引擎 |

### 5.5 P2 长尾（未开始，按需插队）

| # | 事项 | 处置 |
|---|---|---|
| 179 | sandbox 保护按 name 而非 host device | #416 的已知边界；Batch 5 |
| 149 | 组件级共享元素动画 | 每版一小批；Batch 5 |
| 139 | Bot avatar blobs 不在 blob_refs | #421 已合（`f2409a57`）；#139 已关 |
| 137 | tasklog commit→projection 崩溃窗口 | #411 已合（`7d9cac63`）；#137 已关 |
| 113 | `keel update` 自建镜像 tag 解析 | #410 已合（`c304d33f`）；#113 已关 |
| 108 | desktop-exit 预算复核 | P2 1–6 已由 #413 收口（`9ee112df`）；items 7（Windows 真机）/8（非 ctx closer 审计）仍开 |
| 107 | pluginhost 250ms TTL 在 Windows 偶发 | 审计确认 #279 已改时钟 seam；已关闭 |
| 106 | modelcfg declared zero/nested null 回落 | #401 已合（`8a9fe6a3`）；#106 已关 |
| 67 | executor 会话原语 | Batch 5；omni-v2 CU 缺口 |
| 66 | Bot 级思考档/头像事实 | #415 已交付写面 parts 1–3（思考档/头像回归 + 删除）；Profile/Role 独立头像仍 deferred；issue 保留 |
| 39 | Provider 导入/合伙人目录 | Batch 5 |
| 38 | AI Elements 后续组件 | Batch 5 |
| 241 | open-intelligent-nsh 维护/对接 | P3 `open_intelligent_render` 已合；剩余维护排 Batch 5 |
| 306 | work-navigation Phase 3a 残余 P2/P3 | #373 完成 P2-3/P2-4/P3-1；P3-2–P3-5 仍开，Batch 5 |
| 309 | board #304 证据可复现 + task/browser 覆盖 | #417 已合（`5936b19b`）；#309 已关 |
| 311 | projects 授权测试收紧 + bot.read follow-up | #414 已合（`102c55c0`）；#311 已关 |
| 368 | settings: principal-switch 读取守卫 + 页面级权限证据 | #379 已合（`9dfdf1ca`），#368 已关；残余 P2 在评论 |
| 312 | storage #302 移动端/no-events/retry 覆盖 | #373 已合（`2f3af8ac`），#312 已关 |
| 313 | decisions deadline 别名与 fallback 覆盖 | #373 已合（`2f3af8ac`），#313 已关 |
| 400 | shard 清单漂移（新包未归组） | #403 已合（`740ab91c`），#400 已关 |
| 371 | 0.20.* 体验报告 | #385 设计已合（`4c47e8ea`）；实现六个 slice 未开始，backlog |
| 372 | 定调 Provider 7 大种类 | 核心 #382 已合（`781efebe`）；Settings UI 消费与 deferred subcategory shapes 未开始 |
| 381 | 0.21.0 体验报告 | shell 材质/导航 #388/#396 已合；剩余体验项 backlog |
| 390 | [T1][skills] bash 侧 skills 文件投影 | 未开始；backlog |
| 359 | 提升界面品味 | 并入 #228 视觉方向，随 Vision 迭代 |
| 361 | ComponentsPreview 全组件平移缩放画布 | 协作者 #316 的 tracking；不并入产品路由 |

### 5.6 本轮已关闭 / 吸收（2026-12-15）

| # | 结论 |
|---|---|
| 197 | board P1 六项已由 PR #346 交付并随 v0.20.5 发布 |
| 231 / 195 | 0.17/0.15 体验 umbrella：剩余项已进 #299/#296/#293，证据齐后关闭 |
| 162 / 253 | 已被本文件取代，更新链接后关闭 |
| 303 / 325 / 326 / 327 / 329 / 339 / 342 | 已由 #346/#347/#351–#357 系列交付或修复 |
| 235 | Owner 提供常驻组织级 runner 后关闭 |
| 106 | #401 已合（`8a9fe6a3`）：零值/嵌套 null clear + map-only 回归修 |
| 107 | 只读审计确认 #279 已改时钟 seam；关闭 |
| 212 | 与 #376 重复；#392 交付后关闭 |
| 312 / 313 | #373 交付（`2f3af8ac`）；已关 |
| 368 | #379 交付（`9dfdf1ca`）；已关，残余 P2 记评论 |
| 376 | #392 交付（`09e6fa78`，墙钟 23.1m）；已关 |
| 400 | #403 交付（`740ab91c`，纯函数自动落组）；已关 |
| 137 | #411 交付（`7d9cac63`，账本重建 + 原子投影）；已关 |
| 139 | #421 交付（`f2409a57`，`resource_blobs` + tenant v30）；已关 |
| 113 | #410 交付（`c304d33f`，manifest 优先 + 200 内联页回退）；已关 |
| 168 | #402 + #419 交付（`80f655d3`/`36ec7373`）；已关 |
| 309 | #417 交付（`5936b19b`）；已关 |
| 311 | #414 交付（`102c55c0`）；已关 |
| 349 | stage 1–4 + 验收证据 #364/#369/#380/#397/#406；已关 |
| 386 | #412 交付（`b1babd1a`）；已关 |
| 387 | #398 交付（`cadd96b3`）；已关 |
| 389 | #394 交付（`02e0d784`）；已关 |
| 404 | #405 交付（`2878dc0e`）；已关 |
| 408 | #409 交付（`7f5b6900`）；已关 |
| 418 | #420 交付（`eaac3cdf`）；已关 |

---

## 6. 新消息怎么进入编排

1. **监听**：`ghcd` daemon 常驻；会话侧用 `gh-collab-watch` 有界 watcher + 每轮 `gh-collab-sweep`（open 全集，不只看 `await-owner`）。
2. **triage**：#299 这种 Owner 反馈先读原文、复现、定 P 级；重复提交（#297/#298）合并到一个档案。
3. **插队规则**：
   - P0（核心路径不可用/数据风险）立即插入 Batch 1，不等当前批次；
   - P1（用户可见破损）进当前批次的下一项；
   - 真决策发 `await-owner` + 一条自明问题；不是决策就自己判断，不回问；
   - 纯建议/审美偏好进 Batch 5，不打断 P0。
4. **档案纪律**：issue 只写新信息；comment 记录状态翻转、证据、结论；不用聊天代替 GitHub。
5. **与 Keel-Vision 会话协作**：Owner 另开会话时，用 session 工具直接发任务；它负责视觉方向/独立复核，现有代理保留各自分支，不抢写。

---

## 7. 验收口径（不通过就不叫完成）

- **UI**：加载/空/错/权限不足/成功五态；1280/390 × dark/light；每个改动文件 before/after；主区/次级面板量测；独立 C 轴复核。
- **后端**：SQLite + PG 双实现；RLS；race；幂等；无轮询（realtime/SSE 为主）；迁移测试。
- **发布**：CI tag 唯一出口；资产 SHA 核验；已公布 SHA 不重跑；父仓指针跟上。
- **禁止**：放宽超时、删断言、隔离失败测试、用历史截图冒充当前、用 CI 绿代替产品验收、用 mock 截图冒充真实状态。

---

## 8. 接下来 24 小时的实际顺序

1. **v0.22.0 发布准备**：本 PR 只升 `cmd/keel/main.go`（0.22.0）、`web/nsh.json`（0.22.0/build 30）、写 `docs/releases/v0.22.0.md` 并更新本文件；**不打 tag、不发 release**。
2. **main CI 事实**：`f2409a57` 的 Site run 已 success；CI run `49809950784` 的 Linux job 已绿、`test-windows` 仍排队（`#421` 的 PR CI 同样）。Owner 已于 15:44Z 删除 `WIN_POOL`/`MACOS_POOL`，旧 queued runs 需 cancel/rerun 后才按 hosted 重跑；不以“main CI 全绿”作为发布依据，tag-run 才是发版门。
3. **合并后**：走 `release.yml` 打 tag `v0.22.0`，核验 6/6 资产 SHA，更新父仓指针，重建 alpha 预览；已公布 SHA 不重跑。
4. **#421 archive + editorial**：`keel-bot-avatar-refs` 等本批 change 单独归档，不并入发布 PR；`#371/#372/#149/#179/#133/#85/#87/#90/#67` 等是 backlog，不是“在跑”。
5. **models-json 独立发布**：模型库在 `jixoai/models-json` 独立发布，keel 只嵌入 pinned snapshot；`node scripts/sync-model-catalog.mjs --check` 防漂移。
6. **发布节奏**：一批一版；已公布 SHA 不重跑；本文件在每次合并/发版后跟一行事实，不等累积。
7. **GitHub API 预算**：共享 5,000/hr；大轮询前看 `rate_limit`，限额耗尽就转本地测试/git，恢复后继续；不要 `gh run watch` 循环刷。

---

## 9. 已知风险 / 未决

- **常驻 runner 已不再被 CI/Release 选中**：`WIN_POOL`/`MACOS_POOL` 已于 2026-12-16T15:44Z 删除，Release 用 `macos-15`/`windows-latest`；若重新启用，见下一条的组访问与隔离要求。NSH 工具缓存必须预置，否则 macOS leg 可能卡在下载（v0.20.4 教训）。
- **self-hosted runner group 可达性（#424）**：15:44Z 前 Windows runner 在 `Default` 组（`allows_public_repositories:false`），`Pub` 组允许 public 但未选 keel，`WIN_POOL` 让 `test-windows` 排队 1h16m–3h27m。Owner 已删 `WIN_POOL`/`MACOS_POOL`，旧 queued runs 需 cancel/rerun；重新启用 self-hosted 不是 ops-only，必须先有 `all_external_contributors` + workflow-diff review + ephemeral/JIT，`runs-on` expression 不是安全边界。见 `docs/ci-speed.md` §3.1/§4.3/§5。
- **#305/#307/#326 均已关闭**：#305 由 #310 + #333 回归覆盖；#326 blob 生命周期由 #336 交付；#307 敏感标记由 #337 交付（浏览器 password field 仍 UNCOVERED，见 release notes）。
- **store race flake**：`TestMCPOAuthPendingPruneConcurrent` 在 #362 的 race job 上失败一次（PostgreSQL deadlock），隔离 5/5 通过、最终全量 race 绿；属已知并发 flake，遇到按 flake 重跑并留证，不放宽测试。
- **复核证据新鲜度**：#293 C 轴已因“截图绑定旧 SHA”判 NO-MERGE；任何代码 commit 后必须在新 head 重建/重截，不能复用旧图。
- **子代理额度**：重型 A/B/C 仍可能 429；失败时按“diff + 三问 + 一条命令 + ≤250 字”缩简报重试，不伪造独立复核。
- **预览**：`https://alpha-keel-v0210.fde2e.com/?fixture=1` 仍是 v0.21.0 tag 树构建；v0.22.0 预览在 tag 后重建。v0200–v0205 保留供对比。13680/13698 本地端口历史上是无监听的缓存页，不作为证据。
- **发版宿主依赖**：v0.21.0 Release 的 macOS leg 曾因 `~/.cargo/bin/rustup` 缺失（被独立 cargo 替换）失败一次；发布前先 `rustup --version` 验证，坏则重装 `rustup-init`，不要改构建脚本绕过。
- **GitHub API 预算**：5,000/hr 由所有会话与子代理共享；大轮询/批量检查前先看 `rate_limit`，耗尽时停 GitHub 读、转本地测试与 git 操作，恢复后继续；不要循环重试。
- **Closing 关键字是字面解析**：squash message 里写 “does NOT close #159” 也会关掉 #159（已发生并重开）。只用 `Refs #N` 表达不关闭；要关闭才写 `Closes #N`。
- **OpenSpec 归档积压**：仓库仍有历史 archive backlog，不阻塞产品；本批相关 12 个 change 均 `--strict` valid，但**不随 v0.22.0 发布 PR 归档**，单独 editorial 批次处理；#384 已归档 7 个已交付 change（`fa32f4e1`），#406 归档 `keel-notify-devices`（`75216b2b`）。
- **单机重构建**：任何新写线启动前先看 `pgrep -fl 'nsh test|nsh package'`；并行只会制造假失败。
- **冲突时没有 CI run**：PR 与 main 冲突时 GitHub 可能不创建任何 workflow run，`gh pr checks` 显示 "no checks reported" 不是绿。合并前必须看 `mergeStateStatus`/`mergeable`，必要时本地 `git merge-tree --write-tree` 确认。
- **shard 清单自动落组**：新增 Go 包 / web 测试文件会按路径哈希落组（纯函数）；`--check` 失败信息带再生命令，仍建议 `--generate` + `--check`。
- **CI 关键路径**：race 拆三组后（10–14m）关键路径在 web shards；#392 的 23.1m 在 run `49783235713` 复现为 21.6m。2026-12-16 复核（`docs/ci-speed.md`）：15:44Z 前可见排队是 `test-windows` 的 `WIN_POOL` 组不可达（Windows job 1h16m–3h27m）；Owner 已删 vars，旧 runs 需 cancel/rerun，web shard a 串行附加门占 5.4–11.8m；nightly 仍跑全量 job。
- **Windows 打包实证缺口**：`native-windows` 只在 tag/workflow_dispatch 跑；#399 后的「无 bash 实际打包」首次证明仍是下一次 tag（任务 6.6），真实 Windows 验收（5.4）未做。旧 run `49809950784` 的 `test-windows` 仍排队；`WIN_POOL` 已于 15:44Z 删除，需 cancel/rerun 后才按 hosted 重跑，不能以 PR 检查的 pending 当作通过。
