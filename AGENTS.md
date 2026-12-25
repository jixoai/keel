# Keel（keel）项目指令

> 本文件是项目级指令，补充（不覆盖）`~/.agents/AGENTS.md` 与 `~/.zcode/AGENTS.md` 的全局规则。
> 本仓＝**Keel（龙骨）· 通用 Agent 无状态运行时底座**，不绑定任何具体产品。

## 原则：PI 是接口与生态的唯一参照（项目裁决 2026-11-06）

Keel 是 **PI 的 Go 重构**，不是另起一套标准。事件名与顺序、`AgentTool` 形状、SKILL.md
（Agent Skills 规范）、MCP 配置/命名/传输、压缩 entry/checkpoint、telemetry span/metric
必须与 PI 对齐；只允许替换运行时（PostgreSQL / SSE / 多租户 / 2GB）。新增能力先判断
能否用 PI 的扩展点（配置 → 扩展 → 工具 → hook → 宿主）表达。基线 pin 与矩阵见
`docs/PI-PARITY.md`。

## 原则：一切任务用 OpenSpec 履行

任何任务/需求，都必须以 openspec change 履行：先建 change（proposal + tasks +
specs 增量），再实现，再按 change 验收。change 全部任务完成且验证通过后立即归档。

**豁免**：纯文档/治理变更（`AGENTS.md`、`docs/**`、`chore(release)` 的版本号与 changelog）不要求 issue
与 OpenSpec change，但发布节奏与发版门槛照常。

## 原则：交付节奏是 issue → OpenSpec → PR → 复核 → 合并 → 发版（Owner 2026-12-11）

每一个功能或修复都必须走完整链路，允许异步并行但**不得积压**：

1. **Issue 先行**：先建 GitHub issue（现象、证据、验收口径）。待 Owner 拍板的事项在 issue 里留选项与证据；
   聊天只用于澄清意图（全局：Chat 针对人），结论必须回写 issue。
2. **OpenSpec change**：proposal + tasks + specs 增量。
3. **PR**：分支开发，PR 正文写清行为变化、file:line、测试输出、证据路径。
4. **复核结论先于合并**：CI 绿 ≠ 可合并。必须拿到独立子代理的 MERGE 结论（P0＝核心任务无法完成、数据看似成功实则丢失或跨模块断链；
   P1＝一致性破损且用户可见）后才合并；争议项先补证据再合。
5. **按批次发版**：一个发布批次（默认一天内已合并的一批工作，或一次 minor 主题）合并后立即发版；
   批次之间 main 允许有未发版提交，但不得超过 1 天。minor bump，纯修复可 patch；
   版本号与 `web/nsh.json` 的 `version`/`build` 同步。
6. **Release 必须带 changelog**：`docs/releases/v<version>.md` 是 GitHub Release 正文初始内容的唯一来源；
   缺文件 workflow 硬失败（`release.yml` 已强制），不允许通用模板发布；正文必须先给「产品变更清单」（`⒈`–`⒛` + Emoji，一条一个可肉眼验收的产品级变化），技术段引用编号。规则详见 `docs/releases/README.md`。
7. **端到端自证**：发版前用同一 tag 的构建产物自证（构建 → SHA-256 → 启动 → `/v1/health`、`/v1/ready`、
   关键接口冒烟）；发版后下载已发布资产，用其 `SHA256SUMS.txt` 校验（本机构建字节不承诺可复现），
   结果追加到 release 页面正文（不改 notes 文件）或后续 issue。不得把 Owner 当作唯一测试工具。
8. **发布只走 CI**：tag（或 manual dispatch）触发 `.github/workflows/release.yml`；已成功发布并公布 SHA 的
   tag 不重跑构建；只有失败/部分发布的运行可用 `gh release upload` 补齐（见 `site/docs/harness/release.md`）。

## 原则：无状态是宪法（Owner 2026-11-05）

- 应用进程**不持有会话状态**：事件日志是唯一真值，checkpoint 是投影，进程只是执行壳。
- 每个 await 点可重入；每个外部效果有幂等键；每个未答问句有 qid；断线用 `Last-Event-ID`/offset 续传。
- 验收必须包含 `kill -9` → 重启 → 会话继续、不丢不重；不允许只测 happy path。

## 原则：流式与内存纪律

- **绝不允许整图进内存**：`base64.NewEncoder` + `io.Copy` + 32KB `bufio`；禁止 `EncodeToString`。
- 图片流每流缓冲 ≤64KB；1000 流预算 ≤100MB。
- `GOMEMLIMIT=1.6GiB`、`GOGC=50–100`；RSS 曲线必须进验收报告。

## 原则：网络反压优先于磁盘/内存

- 全局带宽预算（1GbE 的 70–80%）；按请求尺寸分池（小请求快车道、大请求慢车道）；
- 有界 worker：网络饱和时**停止从存储拉取**，不得继续开新读；
- 慢客户端：写超时/进度超时 → cancel → 保留 offset 以便续传；
- 重试预算 + 指数退避 + 抖动，禁止 1000 个请求同时重试。

## 原则：多租户是逻辑隔离

- 单库 + `tenant_id` + 复合索引；RLS 可选（FORCE + 非 owner 角色）；
- 不做 schema-per-tenant、database-per-tenant；不做每用户进程（2GB 不可行）；
- 每租户配额（并发、带宽、存储）在应用层与 PG 层双保险。

## 原则：上游代码搬运纪律

- pigo 代码按模块搬运，保留 MIT 版权头与来源注释；记录 pin commit（`docs/UPSTREAM.md`）。
- 搬运后按本仓风格改造；不跟随上游升级，不引入上游 CLI/TUI/session/trust 依赖。

## 原则：Go 版本与安全

- 固定 **Go 1.27.3**（最新稳定）；`go.mod` 写 `go 1.27.3`；CI 使用同一版本。
- 依赖最小化；新增依赖须说明内存/安全影响。
