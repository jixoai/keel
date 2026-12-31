# Tasks: keel-board-create-path-fix (#747)

基线与实测见 `proposal.md`；证据在 `evidence/`。

## 1. 真实复现（BEFORE）
- [x] 1.1 隔离项目 `keel.toml` + `keel serve --project`（SQLite，`auth=local-only`，端口 13633）
- [x] 1.2 构建并挂载真实 web 包（`nsh package --target web` → `KEEL_SERVE_WEB_DIR`）
- [x] 1.3 Chromium 驱动 `/board`：新建任务 → 创建首个频道 → 键入任务说明 → 提交
- [x] 1.4 记录 BEFORE 证据：sheet 首键后节点被销毁/重建、焦点掉到 `board-page`、文本丢失；
      频道创建后队列仍显示「还没有任务频道」；claim-on-create 400 token 43 字符；
      `evidence/before/`（截图 + 请求/响应日志 + DOM 事件轨迹）

## 2. 修复
- [x] 2.1 `surface-weight.tsx`：`NewTaskSheet` 的 `open={newTaskSheet.open()}`（不再经 draft 派生的 `state()`）
- [x] 2.2 `ui/kit/components/sheet.tsx`：`Sheet` 的 `open` 包进 `computed`（值相等 memo），屏蔽同类抖动
- [x] 2.3 `queue-weight.tsx`：`QueueEmpty` 全部改 `<If>` 响应式分支（去掉 body-level early return）
- [x] 2.4 `data/board.ts`：`newClaimToken()` 改为标准 32 字节 unpadded base64url（43 字符）
- [x] 2.5 `surface-weight.tsx` + locales：禁用提交显示原因（no-channel/channel-missing/invalid；label-invalid 由字段级错误唯一显示；error 由失败 StateNote 承载，无死分支/死 key）

## 3. 测试（负对照已验证）
- [x] 3.1 `board.web.test.tsx`（`--target web`）：「Sheet 键入首字符不重挂」；
      回退修复后失败 `expected "R" to be "Rep"`
- [x] 3.2 `board.web.test.tsx`：「禁用时说明原因」；`board.tui.test.tsx`：「新建任务禁用原因覆盖无频道/未选频道/缺说明/label 非法（文案不重复）」
- [x] 3.3 `board.tui.test.tsx`：`no-channels` 增加「队列离开 zero-channel 空态」断言；
      回退 `QueueEmpty` 后失败（timed out）；「归档 + Project 同时筛选的空队列只显示归档空态」
      负对照：回退 `!props.archived` 后两空态同时出现
- [x] 3.4 `board.test.ts`：claim token 形状回归（43 字符 / 解码 32 字节），两条生成路径
- [x] 3.5 `cmd/keel/serve_lite_board_fresh_install_test.go`：
      `TestLiteBoardFreshInstallCreatePath`（真实 `keel serve` + SQLite：fresh 0 频道 →
      建频道 → 建任务 → 32 字符 token 400 → 43 字符 claim-on-create 201 → claim → complete）

## 4. 审计与文档
- [x] 4.1 `evidence/board-test-matrix.md`：Board 测试充分性矩阵（12 维度 × 现有测试 × 缺口）
- [x] 4.2 `pnpm exec openspec validate keel-board-create-path-fix --strict`
- [x] 4.3 门禁：`nsh check`、目标 TUI/web 测试、Go `gofmt`/`go vet`/目标测试、
      node lints（composition/doctrine/kit/alignment/table-columns/i18n/gen-*），`git diff --check`
- [x] 4.4 证据整理进 `openspec/changes/keel-board-create-path-fix/evidence/{before,after}/`

## 5. 收尾
- [x] 5.1 回收真实 server / Chromium / 预览进程，确认端口空闲
- [x] 5.2 提交（trailer）、推送、开 PR（Refs #747），PR 正文含复现/根因/修复/矩阵/门禁/证据/本地运行
