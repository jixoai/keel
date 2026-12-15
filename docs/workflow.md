# Keel 交付编排（workflow.md）

> 事实基准：2026-12-16，`origin/main = 48ee5a5b`（v0.20.0–v0.21.0 已发；#322/#323/#328/#333–#337/#356/#357/#360/#362/#363/#366/#367/#374/#375 已合；#145/#161/#235/#303/#305/#307/#308/#318/#324/#326 已闭；open issues 39）。
> 这是编排视图，不替代 issue / OpenSpec / PR 档案；具体行为变化以各 issue 和 change 为准。
> 自明性规则：每个“在跑”的项必须有 **owner、branch/worktree、下一道门、证据位置**；缺一项就标“未开始”，不写“推进中”。

---

## 1. 现在到底在跑什么

| # | 事项 | 类型 | owner / 工作目录 | 当前事实 | 下一道门 |
|---|---|---|---|---|---|
| 299 | approval prompt 输入 + 倒计时 | 写（P0，已发） | PR #301 · main `34ca856e` · tag `v0.20.0` | A/B/C MERGE；自由文本 `{text}` 回显、deadline 别名归一化；证据 20 组/56 检查/UNCOVERED=0；CI 全绿（shard c 排序 flake 重跑通过） | 已交付 |
| 299 | 全应用字号 | 写（已发） | PR #317 · main `8d6ffb23` | SheetHead 40/48 → 28/34；A/B/C 均 MERGE；已随 v0.20.1 发布 | 已交付 |
| 299 | 轮询台账 | 读（完成） | 独立代理 · 只读 | 结论见 §5.3.1：Poll A/B 不能先删，必须先接 decision stream | 已交给下面的写线 |
| 299 | decision SSE 后端 | 写（已发） | PR #300 · main `cfe7d758` | 服务端 snapshot + opened/answered/timed_out/cancelled/paused/resumed/extended；journal/ring 有界 | 已随 v0.20.0 发布 |
| 299 | 客户端 decision 流 + 暂停/停止 + 删 poll | 写（已发） | PR #322 · main `609b83b3` | 实时流/snapshot/重连/503 兜底；输入暂停自愈；Poll A 保留；A/B/C MERGE；已随 v0.20.1 发布 | 残余 P2 在 #324 |
| 320 | 文字图标渲染成图片存储 | 写（已发） | PR #323 · main `36efd8a6` · tag `v0.20.2` | 渲染→上传→只存 fileId；raster-only；行高 48→64 命中修复；A/B/C MERGE；已随 v0.20.2 发布 | follow-up #325/#326/#327/#329 |
| 299 | 刷新入口/文案清理 | 写（已发） | PR #302 · main `82ad7c26` | 去页面刷新、storage 四态、390 长 badge 独立行 | 已随 v0.20.0 发布 |
| 293 | Bots/Projects/Sessions 导航 Phase 3a | 写（已发） | main `219153a1` | A/B/C MERGE；四档 viewport+滚动断言 26/26；P2/P3 归档 #306 | 已随 v0.20.0 发布 |
| 296 | board 3/4 被不可收纳内容占据 | 写（已发） | PR #304 · main `cfc52577` | A/B/C MERGE；可展开频道上下文、标题 28/34、五态证据 | 已随 v0.20.0 发布 |
| 305 | Project 侧关联 Session 越权 | 写（已发） | PR #310 · main `03ce1387` | 三处写入口在 store 前 `session.read` fail-closed；P2 归档 #311 | 已随 v0.20.0 发布 |
| — | v0.20.0–v0.21.0 发布 | 发版（已完成） | tags `42d4c5b9` / `ef62179c` / `525f109c` / `a696aa8e` / `622e5116` / `0734cc58` / `dc15c0b4` | 七版 release 全绿；每版 6/6 资产 digest 对表通过；父仓指针 `6487b100` / `07190726` / `32e5f9d6` / fde2e#89 `5ae5e426` / #90 `f76af3f8` / #91 `3043ef7d` / #92 `175bf392`；预览 alpha-v0200…v0210 | 已交付 |
| 235 | self-hosted macOS runner | 发版基础设施（已决） | issue #235 · fde2e `.github/workflows` | Owner 提供常驻组织级 runner（`self-hosted/macOS/ARM64`，`gaubee-m6-local-01/02`），v0.20.5 起 Release 不再临时注册；NSH 工具缓存需预置 | 已关闭；回退方案见 release notes |
| 356 | decision 残余 P2（#308） | 写（已发） | PR #356 · main `22a52e32` | 插件生命周期 decision kind 收紧；citations 锚点复位；A/B/C MERGE | 已随 v0.21.0 发布 |
| 357 | 1000 会话 TUI 首帧性能（#303） | 写（已合） | PR #357 · main `3f87dbbf` | snapshot 批量 hydration（一次 notify）；mount-count 预算进 CI；A/B/C MERGE | 已交付；残余 P2 归 #306 类 |
| 360 | bash 面模块契约 | 文档（已合） | PR #360 · main `f3789dee` | `openspec validate --strict` 通过；A/B/C MERGE（5 个文档 P2 已修） | 已交付 |
| 367 | bash slice 1a：sandbox 只读 CLI + 行可见性 | 写（已合） | PR #367 · main `95151b9a` | `internal/modulecli` 闭表/信封/退出码；`sandbox list/show`、`session sandbox list`；行可见性在 store 查询内 fail-closed；accessgate 编码路径越权已修（真实 Gate+ServeMux 回归）；A/B/C MERGE | 已交付；B.3 profile 绑定留 slice 3 |
| 362 | sandbox guardian 决策链（#159 切片） | 写（已合） | PR #362 · main `983b27d5` | alias 回归 + HTTP owner 授权 + deadline/answer/cancel 线性化（`Expire` 落盘 + answered-row 消费）；A/B/C 五轮后 MERGE（976 pass/0 fail）；3 个 P2 记 #159 | 已交付；宿主能力/`run` 为下一刀 |
| 363 | Settings IA + provider logo + 三栏（#145/#161） | 写（已合） | PR #363 · main `344a5abf` | P0 provider logo 真运行时已修；五态补齐；books 测试跟新导航（shard c 410/412）；A/B/C MERGE；已关闭 #145/#161 | 已交付；P2 在 #368 |
| 228 | Project×Board 只读嵌入（Phase 3c 前置） | 写（已合） | PR #366 · main `4d730f3e` | 只读推导（project_members + linked sessions），无 schema；冷 `/board`/`?project=` 五态有真实测试；16 张证据 60/60；A/B/C MERGE | 已交付；`project_board_channels` v27 为后续 |
| — | ComponentsPreview Phase 1（协作者） | 写（进行中） | issue #316 · `task/feat-components-preview-shell` · Vision | preview 28/28 通过；marker transport 与 InputGroup 响应式 bug 修复中；1.1c NOT GREEN；不触碰生产路由 | 修复后重采 canonical report |
| — | #301 OpenSpec archive | 文档（已合） | PR #319 · main `27448863` | MODIFIED→ADDED 修正；spec 已生成；20 张证据随 change 归档 | 已交付 |
| 318 | fixture createdAt 同毫秒排序 flake | 测试（已修） | PR #334 · main `171cba71` | seed `createdAt` 改为最早事件时间戳派生；`Project chip` 20/20、完整 TUI 25/25；mutation 5ms tick 复现旧失败；issue 已闭 | 已交付 |
| 324 | decision 流 P2（connecting 窗口/重试/Retry-After） | 写（已发） | PR #335 · main `aa8e9529` | replacement connecting 窗口 arm Poll B；清理重试每 tick 复查；瞬时 resume 同 requestId 重试一次；Retry-After 数值测试；A/B/C MERGE | 已随 v0.20.3 发布 |
| 326 | 身份图标 blob 生命周期 + 去 oracle | 写（已发） | PR #336 · main `d32e12c1` | retain/release 走既有 reaper；共享 blob 保留到最后一引用；PG 按 UUID 排序行锁；统一拒绝 body；A/B/C MERGE（含 PG mutation） | 已随 v0.20.3 发布 |
| 307 | decision 敏感标记 + 掩码输入 | 写（已发） | PR #337 · main `19ea89ae` | 服务端 `sensitive` 贯通 SQLite/PG/HTTP/SSE/chat-surface；TUI 掩码截图级证据；浏览器 password field UNCOVERED；A/B/C MERGE | 已随 v0.20.3 发布 |
| 292 | Windows 时序测试去赌注（#374） | 测试（已合） | PR #374 · main `207cd429` | mediaadapter/harnessapi/harnessext/mcphost 事件等待与时钟 seam；A/B/C MERGE；`Refs #292` 不关 issue | 残余（#292 仍开） |
| 352 | commands.tui flake（#375） | 测试（已合） | PR #375 · main `48ee5a5b` | 按解析后的工作流名等待、`waitUntil` 断言草稿、未解析前缀守卫；20/20 稳定；`Refs #352` 不关 issue | 残余 dropped-keys 机制仍开 |
| 306/312/313 | test-debt 批（#373） | 测试（在跑） | PR #373 · `task/keel-test-debt` | 前 head `a5326aa8` 的 test-windows 红是 #374 已修的 ring 测试；已要求 rebase 到 `48ee5a5b` 重跑 | rebase 后 CI 全绿 → 独立复核 → 合并（`Refs #306`） |
| 159 | bash slice 1a C+D：project/board 只读 CLI（#378） | 写（在跑） | PR #378 · `task/keel-bash-slice1cd` | 前 head `e8445bf2` 的 shard a 红是 #352 flake（#375 已修）；已要求 rebase 到 `48ee5a5b` | rebase 后 CI 全绿 → A/B/C 复核 → 合并 |
| 368 | settings principal 切换读取守卫 | 写（在跑） | PR #379 · `task/keel-368-settings-p2` | mounted-page 切换 P1 修复中（generation 先 bump、再用旧权限标新代际 → 假空态）；补 mounted-switch 测试 | 修复推送 → CI 绿 → 独立复核 |
| — | Settings 设备/设备沙盒只读面（#377） | 写（在跑） | PR #377 · `task/keel-sandbox-ui` | 9/9 CI 绿；独立复核在跑 | 复核 MERGE 即合 |
| 372 | Provider 七类 taxonomy（#382） | 写（在跑） | PR #382 · `task/keel-372-provider-taxonomy` | family 仍是路由事实，taxonomy 是闭集分类；缺失=从 family 派生；冲突只报 issue 不清 Executable；`--strict` 通过 | 独立 A/B/C 复核 → 合并（`Refs #372`） |
| 371 | Work IA 精简（design-first） | 设计（在跑） | `task/keel-371-ia-design` · Vision | 先出设计/信息架构，不动产品代码 | 设计稿 → 独立 C 轴 → 再开写线 |
| 376 | CI/CD 耗时优化（Owner 计划 P0→P2） | 写（在跑） | PR #392 · `task/keel-376-ci-speed` · worktree `.worktrees/keel-376-ci-speed` | 实测 6 轮 35.5–45.2m；race 30.0–36.2m 是主路径。已改：缓存单身份且只有 main 写（P0-1/P0-2，去掉 `-<shard>`，3×132MB→1）；Release tag 只读不写（P0-3，tag 专属缓存占 6.90GB/10.41GB 配额）；race 按包分三组（P2，146 包 a=48/b=49/c=49，权重 575.8/575.8/574.8s，36 个 DSN 包等价性 0 差异）；`image` 不再等 race；新增 `scripts/ci-timings.mjs`（P3）。P1-4 宿主二进制缓存已实测但判据不可引用 → 暂不分发 | 下一道门：CI 全绿（05ad827e）→ B 轴数字复核 → 合并 |

**上表即全部在跑的工作**：未列出的 issue 都在下面的批次里排队；不存在“其实有人在改但没写在这里”的隐藏工作。

---

## 1.1 工作台 #228 进度（Owner 问的那条）

| 阶段 | 内容 | 状态 | 证据 |
|---|---|---|---|
| Phase 1 | Quiet Workshop：shell / 导航 / 令牌 / 组件 / 明暗 / 390·1280 | 已合 `9044fa53`（#230），v0.18.0 已发 | v0.18.0 产品清单 ⒈ |
| Phase 2 | working conversation：会话列、Composer 卡、审批按钮、工具组、面包屑 i18n | 已合 `478783f2`（#267），v0.19.0 已发 | v0.19.0 产品清单 ⒈–⒎ |
| Phase 3a | work-navigation：Bots/Projects/Sessions 三模式、Project 创建、Pin | 已合 `219153a1`（#293），随 v0.20.0 发布 | PR #293；#306 |
| Phase 3b | Sandbox 授权组 UI、Device/Sandbox 页 | 后端 guardian 决策链已合 `983b27d5`；只读 sandbox CLI（#367/A+B）已合；设备页 UI 在 PR #377（复核中） | PR #362；#367；#377 |
| Phase 3c | Project×Board、复合 Logo 编辑器 | Project×Board 只读嵌入已合 `4d730f3e`（PR #366）；复合 Logo 编辑器未开始 | PR #366；issue #228 评论 |
| 修正项 | board 布局 #296、approval/字号/轮询 #299、decision 流/图标 P2 | 全部随 v0.20.0–v0.20.5 交付；敏感输入 #307、图标遗留 #325/#327/#329、TUI 性能 #357 均已合 | #296 / #299 / #317 / #322 / #337 / #356 / #357 |

一句话：工作台 Phase 1/2/3a 已随 v0.18.0 / v0.19.0 / v0.20.0 上线；3b 后端在复核、UI 未开始；3c 的只读 Project×Board 已随 main `4d730f3e` 上线（Refs #228）。

## 2. 为什么不是所有 issue 一起开

1. **单机重构建是互斥的。** 一次 NSH TUI/web 构建约 10–14 分钟；并行会互相拖慢，还会把正常的 30s 步预算拖成假超时。任何时刻只允许一个 `nsh test|package` 重构建；轻量的读/写代码可以并行。
2. **重 UI 写线最多 3 条，独立后端/文案 lane 可并行。** 当前在跑：Settings 设备页 #377（UI）+ bash C+D #378 + settings 守卫 #379 + taxonomy #382 + test-debt #373；任何 `nsh test|package` 重构建串行，重 UI 不同时开第四条。
3. **读线最多 2 条。** 当前无读线；需要量测/审计时单开只读代理，不写产品代码。
4. **实现与复核分离。** 每个 PR 必须有独立 A/B/C 复核（安全/链路/视觉），实现方不得自审；CI 绿不等于可合并。
5. **真决策不猜。** 当前没有等 Owner 的 `await-owner`；#235 已由 Owner 用常驻组织级 runner 解决，#252 已按 device→sandbox 落地。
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

### Batch 3 — v0.20.4/v0.20.5/v0.21.0（已交付）与 v0.22.0 计划

1. **v0.20.4 已交付**：tag `622e5116`；#327 主题中性图标、#329 live-ticket 预取、#339 journal clock 测试原语、#340 workflow 更新；资产 6/6，父仓指针 fde2e#90。
2. **v0.20.5 已交付**：tag `0734cc58`；#197 board P1 六项、#252 设备→沙盒级联、#325 board actor 头像、#342 video twin；资产 6/6，父仓指针 fde2e#91；Release 首次跑在常驻组织级 runner 上。
3. **v0.21.0 已交付**：tag `dc15c0b4`（Release run 49552130709）；Settings IA（#145/#161）+ sandbox guardian（#362）+ bash 只读切片 A+B（#360/#367）+ Project×Board 只读（#366）+ 协作者通知设备 stage 1（schema v27→v28）+ accessgate 编码路径修复；资产 6/6，父仓指针 fde2e#92 `175bf392`，预览 alpha-v0210（200，0 console errors）；发版中修了宿主 `rustup` 缺失（`~/.cargo/bin/rustup` 被独立 cargo 替换）。
4. **v0.22.0 候选**：bash slice 1a C+D（#378）、#368 settings 守卫（#379）、test-debt #306/#312/#313（#373）、Settings 设备页（#377）、#372 provider taxonomy（#382）、#371 IA 设计落地；#228 Phase 3b/3c 剩余项（复合 Logo 编辑器、写入面）。
5. **现在能不能发**：v0.21.0 已发；v0.22.0 还在写线阶段，未到发布准备；以上候选合并且独立复核通过后再评估 minor/patch。
6. **发版步骤**：升 `cmd/keel/main.go` 与 `web/nsh.json`；写 `docs/releases/vX.md`；tag 触发 `release.yml`；资产 SHA 核验；父仓指针更新；alpha 预览重建；已公布 SHA 不重跑。
7. **不在本版**：Phase 3c 的写入面、无关 P2 长尾。

### Batch 4 — 后端/基础设施

1. #159 sandbox 宿主能力映射：guardian 决策链在 PR #362；`run`/宿主能力并入 v0.21.0 后的下一刀。
2. #292/#245 Windows 时序/打包、#212 CI 剩余项（#235 已由常驻 runner 解决）。
3. #87/#85 realtime 身份失效与跨进程变更流，直接服务 #299 的“去轮询”。

### Batch 5 — P2 长尾

按“影响真实用户路径 > 维护成本低 > 可独立验证”排序，一次只开一条写线；不为了清库存并行。

---

## 5. 全量积压编排（39 个 open issue，2026-12-16）

### 5.1 正在写/读

见 §1。没有第二条隐藏写线；#364（Web Push 设备订阅 stage 1）是协作者 PR，不在本编排内。

### 5.2 下一批（P1 / P0 后端）

| # | 事项 | 处置 | 触发/退出 |
|---|---|---|---|
| 159 | sandbox 宿主能力映射（p0） | guardian 决策链 PR #362；只读 CLI 并入 bash slice 1a | #362 合并后开 slice 1a；SQLite+PG+权限门 |
| 145 | Settings 信息架构二级导航 | 与 #161 合并，PR #363 | 清冲突 + 独立 A/B/C + 截图矩阵 |
| 161 | Settings Provider logo + 二级导航 + 三栏 resize | 与 #145 同一 PR | 同上 |
| 133 | Bot 级图片/视频模型 + 会话产物读回 | 核验 #232/#225/#226 后剩余项 | 有剩余才开；否则验证后关 |
| 212 | CI 耗时 | #236/#239/#262 已交付；#235 已由常驻 runner 解决 | 剩余看 shard 构建耗时与排队；#376 已接手主路径（race 分三组 + 缓存单身份 + image 独立） |

### 5.3 决策 / 已答复

| # | 事项 | 处置 |
|---|---|---|
| 235 | self-hosted runner 去留 | 已由 Owner 用常驻组织级 runner 解决（`self-hosted/macOS/ARM64`）；issue 已闭，NSH 工具缓存需预置 |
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
| 245 | Windows 打包仍依赖 POSIX shell | Batch 4；与 #250 的既有修复对照 |
| 168 | trigger catch-up 重放窗口 flaky | 先复现，归入 #292 类 |
| 92 | boardintegration 同步日志共享 buffer race | 小修，Batch 4 |
| 90 | SQLite 内核深度绑定/拆分 | 架构项，Batch 5；不阻塞产品 |
| 87 | 身份失效事件跨进程化 | 与 #299 去轮询同向，Batch 4 |
| 85 | SQLite 跨进程实时变更流 | 同上；先给缺口清单，不先造引擎 |

### 5.5 P2 长尾（未开始，按需插队）

| # | 事项 | 处置 |
|---|---|---|
| 179 | sandbox 保护按 name 而非 host device | 切片 1 的已知边界；Batch 5 |
| 149 | 组件级共享元素动画 | 每版一小批；Batch 5 |
| 139 | Bot avatar blobs 不在 blob_refs | Batch 5 |
| 137 | tasklog commit→projection 崩溃窗口 | Batch 5 |
| 113 | `keel update` 自建镜像 tag 解析 | Batch 5；发布相关，优先于普通 P2 |
| 108 | desktop-exit 预算复核 | Batch 5 |
| 107 | pluginhost 250ms TTL 在 Windows 偶发 | #279 已改时钟 seam；验证后关 |
| 106 | modelcfg declared zero/nested null 回落 | 先复现再定；验证后关或修 |
| 67 | executor 会话原语 | Batch 5；omni-v2 CU 缺口 |
| 66 | Bot 级思考档/头像事实 | Batch 5 |
| 39 | Provider 导入/合伙人目录 | Batch 5 |
| 38 | AI Elements 后续组件 | Batch 5 |
| 241 | open-intelligent-nsh 维护/对接 | P3 `open_intelligent_render` 已合；剩余维护排 Batch 5 |
| 306 | work-navigation Phase 3a 残余 P2/P3 | Batch 5，测试/可达性小项 |
| 309 | board #304 证据可复现 + task/browser 覆盖 | Batch 5 |
| 311 | projects 授权测试收紧 + bot.read follow-up | Batch 5 |
| 368 | settings: principal-switch 重置 team-access 读取守卫 + 页面级权限证据 | PR #379（mounted-switch P1 修复中） |
| 312 | storage #302 移动端/no-events/retry 覆盖 | PR #373（test-debt 批，rebase 中） |
| 313 | decisions deadline 别名与 fallback 覆盖 | PR #373（test-debt 批，rebase 中） |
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

1. **v0.21.0 已收口**（tag `dc15c0b4`、6/6 资产、父仓 fde2e#92、alpha-v0210）；release notes/产品清单一并归档。
2. 合并顺序（各自 rebase 到 `48ee5a5b` 后 CI 全绿 + 独立复核）：#378（bash C+D）→ #373（test-debt）→ #379（settings #368）→ #377（设备页）→ #382（taxonomy）。
3. #371 Work IA 设计线先出稿，经独立 C 轴后再开写线；不与上述写线抢 `web/src/screens`。
4. ComponentsPreview：等 Vision 的 marker transport + InputGroup 响应式修复与 canonical report；1.1c 未绿前不动 Shell。
5. 发布节奏：一批一版；已公布 SHA 不重跑；`docs/workflow.md` 在每次合并/发版后跟一行事实，不等累积。
6. GitHub API 预算：共享 5,000/hr；大轮询前看 `rate_limit`，限额耗尽就转本地测试/git，恢复后继续。

---

## 9. 已知风险 / 未决

- **常驻 runner 仍依赖 Owner 机器**：`gaubee-m6-local-01/02` 在线时 Release 才走得动；离线需回退临时注册或托管池。NSH 工具缓存必须预置，否则 macOS leg 可能卡在下载（v0.20.4 教训）。
- **#305/#307/#326 均已关闭**：#305 由 #310 + #333 回归覆盖；#326 blob 生命周期由 #336 交付；#307 敏感标记由 #337 交付（浏览器 password field 仍 UNCOVERED，见 release notes）。
- **store race flake**：`TestMCPOAuthPendingPruneConcurrent` 在 #362 的 race job 上失败一次（PostgreSQL deadlock），隔离 5/5 通过、最终全量 race 绿；属已知并发 flake，遇到按 flake 重跑并留证，不放宽测试。
- **复核证据新鲜度**：#293 C 轴已因“截图绑定旧 SHA”判 NO-MERGE；任何代码 commit 后必须在新 head 重建/重截，不能复用旧图。
- **子代理额度**：重型 A/B/C 仍可能 429；失败时按“diff + 三问 + 一条命令 + ≤250 字”缩简报重试，不伪造独立复核。
- **预览**：`https://alpha-keel-v0210.fde2e.com/?fixture=1` 是 v0.21.0 tag 树构建（注入 0.21.0/nsh 0.9.0；headless 200、0 errors）；v0200–v0205 保留供对比。13680/13698 本地端口历史上是无监听的缓存页，不作为证据。
- **发版宿主依赖**：v0.21.0 Release 的 macOS leg 曾因 `~/.cargo/bin/rustup` 缺失（被独立 cargo 替换）失败一次；发布前先 `rustup --version` 验证，坏则重装 `rustup-init`，不要改构建脚本绕过。
- **GitHub API 预算**：5,000/hr 由所有会话与子代理共享；大轮询/批量检查前先看 `rate_limit`，耗尽时停 GitHub 读、转本地测试与 git 操作，恢复后继续；不要循环重试。
- **Closing 关键字是字面解析**：squash message 里写 “does NOT close #159” 也会关掉 #159（已发生并重开）。只用 `Refs #N` 表达不关闭；要关闭才写 `Closes #N`。
- **OpenSpec 归档积压 ~45 条 strict**：不阻塞产品，Batch 5 单独 editorial 批次处理；#301 已由 PR #319 归档。
- **单机重构建**：任何新写线启动前先看 `pgrep -fl 'nsh test|nsh package'`；并行只会制造假失败。
