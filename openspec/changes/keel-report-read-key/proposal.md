# Proposal: keel-report-read-key

> 立项：2026-12-08。基线：`origin/main` @ `f67ea1cd`（含 `e001a9b0` 归档）。
> 消费方：Lens（Lens#4 选中方案 1：新增 `report.read`）。

## Why

Lens 报告面的查看动作目前没有可授权的 Keel 权限键。`report.signoff` / `report.publish`
只覆盖审批与发布，读取只能借用无关的键（如 `session.read`）或干脆不可达；后者会让「谁能看报告」
无法被管理员表达，前者会把报告可见性与会话可见性绑定，两者都不成立。

Owner 在 Lens#4 已选定方案 1：新增 `report.read`，与既有两个报告键并列、互相独立。

## What Changes

- 在 Keel 的 permission-key registry 增加 `report.read`：
  - display name `Read reports`，risk `normal`（读动作）
  - `RelationNone`（报告属于消费方产品，Keel 无其 relation tuple）
  - scope 闭集 `tenant | all`
- 不新增身份类型、不新增 `is_super_admin` 式键、不改 grant 表与内置组语义：超级管理员继续由
  `Authorize` 短路持有全部键（含新键）；普通账号默认无权限，只能经 `account.permission.grant`
  逐项授予。三个报告键互不蕴含：授予 `report.read` 不连带 `report.signoff` / `report.publish`。
- 权限覆盖率门保持既有设计：`report.read` 没有 Keel 真实路由，因此以 unused-key **警告**
  出现（警告不使 gate 失败）；不伪造路由、不删测试。
- 同步 Web 显示目录（`permission-catalog.ts` + 中英文案）并把目录规模断言从 60 更新到 61；
  这是显示词表，不是第二套授权真值。
- 文档：`docs/HARNESS.md` 的报告键小节从「两个键」扩为「三个键」，记录 read 的语义与三键独立性。

## Capabilities

### New Capabilities

（无。本次不引入新的行为域，只扩展现有权限目录。）

### Modified Capabilities

- `identity-access`: permission-key registry 新增 `report.read`，并明确三个报告键同为租户级、
  无资源关系、超级管理员短路、普通账号需显式授予、彼此不蕴含、覆盖率门只警告不失败。

## Impact

- `internal/access/keys.go`（键常量与 `KeySpec` 目录）、`internal/access/{keys,authorize,coverage}_test.go`
- `web/src/data/permission-catalog.ts`、`web/locales/{zh-CN,en}.json`、
  `web/src/screens/books/books.tui.test.tsx`（目录规模断言）
- `docs/HARNESS.md`
- 不改：`internal/accessgate` 路由矩阵（无 Keel 报告路由）、`internal/store` schema、
  `internal/accesswire` 种子、Lens 仓库。
