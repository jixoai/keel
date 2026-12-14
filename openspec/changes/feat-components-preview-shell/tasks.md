# Tasks

## 0. 规格、基线与切片边界

- [ ] 0.0 在 issue #316 中维护验收口径，并在 PR 中引用该 issue；验证 issue 链接、OpenSpec 名称与工作分支一致。
- [ ] 0.1 由独立非实现子代理复核 proposal、design、specs 与任务边界；使用 `/Users/admin/Development/GitHub/jixoai/fde2e/node_modules/.bin/openspec validate feat-components-preview-shell --strict` 验证 exit 0，并记录复核报告路径。
- [ ] 0.2 记录基线 `origin/main=42d4c5b9`、现有 manifest/registry/gallery/gate 文件所有权和 Keel 会话任务冲突矩阵；验证 task worktree clean（除 change 草稿）且不修改保留 worktree。
- [ ] 0.3 固定 `/Users/admin/Development/GitHub/jixoai/openspecui` 参考 commit `7f841158`，记录参考仓 before/after `git status --porcelain` 与 `git rev-parse HEAD`；验证没有复制代码、测试、资产、品牌或业务实体。
- [ ] 0.4 将本 change 文档以显式路径提交，作为实现冻结基线；验证 main/task 两处 change 文档一致、strict validate 仍 exit 0。

## 1. ComponentsPreview 基础审查面（先于 Shell；单独 checkpoint）

- [ ] 1.1a 建立 standalone ComponentsPreview 入口与 preview-local theme 控制；验证不改 `web/App.tsx`、生产导航或 `keel:appearance`。
- [ ] 1.1b 扩展 manifest 类型（保留 `name/aliases/group/base/compose/wide/states/note` 与 `press` 覆盖），增加 `source: kit | preview`、category、variants（允许 `no-variants`）、scenarios、containerSensitivity，以及 `excludedExports: Record<string, string>`；验证类型/manifest 单测覆盖支持、unsupported 元数据和具名排除理由。
- [ ] 1.1c 扩展 `gen-registry.mjs` 生成 kit-only registry 与 preview registry；验证每个 public renderable export 均作为 entry/alias/composite child 覆盖，非 renderable export 有显式理由，unclassified export 使 gate 非零。
- [ ] 1.1d 实现独立 `KitGallery`（产品 `/kit` 只传 kit registry）与 standalone `ComponentsPreview` host（传 kit+preview registry）的 entry/variant/state selector；验证 unsupported 场景渲染 `ui-preview-support-unsupported` semantic class 与 explanation，且不渲染假组件。
- [ ] 1.1e 建立 preview-only `web/kit/preview/` import boundary；验证 `web/src/**`、`web/App.tsx` 与 `KitGallery.tsx` 的 import graph 及产品 bundle 均不含 preview 模块，且 production storage keys 不被预览改写。
- [ ] 1.2 实现固定 viewport 内 320px/720px 的 preview-only container-sensitive composite；验证 window.innerWidth 不变时一列→两列、child rect 和 container rect 均发生可测变化；container-insensitive 条目显式排除。
- [ ] 1.3 保留 standalone `web/kit` gallery 既有 390/768/1280 default/disabled/error contract；验证 `scripts/kit-gate.sh` 使用 `/?mode=kit`（含 gallery screenshot）仍绿，新 ComponentsPreview 矩阵单独报告。
- [ ] 1.3a 对产品应用 `/kit` 做独立 packaged-build 回归：从 `/?fixture=1` 启动后直接打开 `/kit?fixture=1`，另以无 fixture 的生产模式打开 `/kit`；验证 dev fixture 在 390/768/1280 dark/light 解析到 kit，生产模式回退 workspace，产品 bundle 不含 preview modules。
- [ ] 1.4 运行 ComponentsPreview 单测/TUI 结构测试并生成 browser evidence；验证 standalone app 在 375×667、390×844、768×1024、1440×900 dark/light 的 required scenarios 产出报告。
- [ ] 1.5 运行 `scripts/kit-gate.sh`、preview-specific import-graph/size/icon/alignment/marker/z-index lint（扫描 `web/kit/preview/**`，排除 tests/generated evidence）、类型检查和相关 kit 测试；切片绿后 owner 通过显式路径立即提交并记录 commit。
- [ ] 1.6 **ComponentsPreview checkpoint**：冻结提交，独立复核 A/B/C 受影响项并由 Owner 接受预览 surface；验证未通过前 2.x 不得开始，回滚 Shell 提交后 1.x 仍绿。

## 2. Shell/MultiLayers 预览组件（依赖 1.6 checkpoint）

- [ ] 2.1 定义并实现 preview-only Shell/MultiLayers；验证固定 layer union `system|primary|context|action|overlay` 与 typed semantic class constants (`ui-contract-*`) 可由 browser collector 查询，且无 raw numeric z-index。
- [ ] 2.2 用现有 Keel kit layout/tokens 与真实 composite 内容构造 desktop parallel layers、mobile focused layer、context、action、overlay；验证不复制 openspecui 代码/品牌/业务模型，preview imports/lints 全绿。
- [ ] 2.3 实现 `open-context`、in-app `back`、`close`；验证 layer state、context mounted、primary scrollTop ±1px、focus 进入层内并返回 exact invoking action。
- [ ] 2.4 实现 scroll owner、blocking overlay、keyboard focus boundary、background interaction block 和 token/marker safe-area contract；验证 document scrollTop=0、无 document vertical overflow、overlay close 后上下文恢复。
- [ ] 2.5 将 Shell 登记进 ComponentsPreview，覆盖 loading/empty/error/permission-denied/success 与长内容；验证 primary subject/action 在四档 viewport dark/light 可达且无横向溢出。
- [ ] 2.6 运行 Shell browser/TUI tests 和 current-build evidence capture；验证 DOM-only marker/focus/scroll/hit-testing assertions 在 TUI 明确 N/A，不伪造 TUI 浏览器覆盖。

## 3. 集成、冻结与交付证据

- [ ] 3.1 生成 `openspec/changes/feat-components-preview-shell/evidence/preview/report.json`、screenshots 与脚本生成 `report.html`；验证字段含 `schemaVersion/build/route/viewport/theme/container/entry/markers/geometry/screenshots/uncovered`，required scenarios 从磁盘计算。
- [ ] 3.2 运行生产回归 capture：1440×900/390×844 dark/light 的 workspace/settings/plugins/board（当前 fixture 可达范围）；验证 production geometry、route behavior、`keel:appearance`、`zcode-settings-last-section`、pane-width keys 未被 preview 改写。
- [ ] 3.3 冻结同一 commit，分别委托独立 A 安全、B 功能链路、C 视觉设备子代理；每份 verdict 必须含 frozen SHA、reviewer identity、commands/exit codes、P0/P1/P2 table、evidence paths、MERGE/REJECT 与“实现者未兼任”声明；证据落在 `openspec/changes/feat-components-preview-shell/evidence/gates/`。
- [ ] 3.4 汇总 change-scoped E2E 每步截图、HTML report 和新文件 `before: N/A (new)` 覆盖表；验证 required after captures 齐全、UNCOVERED=0、P0/P1=0，P2 有 issue/owner。
- [ ] 3.5 通过 Keel alpha 交付路径发布 Owner-accessible preview 到 `https://alpha-keel-components-preview.fde2e.com/`；主线程为部署 owner，保留 24 小时后清理；按需先登记 `PORT.md`，记录 build identity/URL/清理时间；验证部署后停止自有服务器/浏览器并留 `lsof`/PID evidence。
- [ ] 3.6 PR 引用 issue #316，包含行为变化、file:line、命令/退出码、证据路径、三轴独立 MERGE 结论；合并后按 Keel release/changelog 规则纳入发布批次和 `docs/releases/v<version>.md`。

## 审查门禁

- [ ] **A 安全红队**（独立子代理）：检查 preview 入口、fixture 数据边界、任意输入/链接/overlay 行为与权限状态；证据：`openspec/changes/feat-components-preview-shell/evidence/gates/axis-a-REPORT.md` 与 `axis-a.verdict.json`。
- [ ] **B 功能与链路红队**（独立子代理）：逐条复现 entry/variant/state、容器变化、layer open/back/close、焦点恢复、滚动、blocking overlay、失败恢复与生产回归；证据：`openspec/changes/feat-components-preview-shell/evidence/gates/axis-b-REPORT.md` 与 `axis-b.verdict.json`。
- [ ] **C 视觉与设备红队**（独立子代理）：检查 375×667 / 390×844 / 768×1024 / 1440×900、dark/light、容器宽度、主次层级、溢出、主体可见性、对比度与生产回归；证据：`openspec/changes/feat-components-preview-shell/evidence/gates/axis-c-REPORT.md` 与 `axis-c.verdict.json`。
- [ ] **P0/P1 清零**；P2 已进入 backlog 并有 issue/owner 去向。
- [ ] 缺陷分级表已回填：问题、严重度、修复提交或豁免理由、复验结果。

## 验收

- [ ] 相关 preview/kit lint、类型检查、TUI/browser 测试与 capture 输出已记录命令、退出码和关键行；`scripts/kit-gate.sh` 仍绿。
- [ ] E2E HTML 图文报告由脚本生成，包含每步截图和结构化断言，禁止手写。
- [ ] 预览交付链接不是 localhost/127.0.0.1；临时本地服务器仅用于受控采集并在结束后回收。
- [ ] 规格变更与实现同步；生产 Shell/Board/会话/Settings 路由未在本 change 中迁移。

## Workflow follow-up

- ComponentsPreview checkpoint 未通过前不得启动 Shell 实现。
- 所有 P0/P1 清零、E2E/coverage、部署验证和独立 A/B/C MERGE 完成后，才可归档 `feat-components-preview-shell`。
