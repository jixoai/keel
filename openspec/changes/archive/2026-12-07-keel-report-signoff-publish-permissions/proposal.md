# Proposal: keel-report-signoff-publish-permissions

> 立项：2026-12-07。基线：`origin/main` @ `f67047c5`。
> 消费方：Lens（`apps/lens-web/src/data/capabilities.ts` 目前把 `report.signoff` /
> `report.publish` 映射为「无 Keel 键」，真实会话下签核/发布按钮恒为无能力）。

## Why

Lens 的报告生命周期是 `draft → reviewed → awaiting_signoff → signed → published`，但 Keel
的封闭权限目录里没有对应键，所以「内部签核」和「对外发布」在真实部署里无法授权：界面只能
显示「缺少能力」，管理员也没有可授予的对象。Owner 已确认授权模型：超级管理员自动拥有全部
权限；reviewer 由超级管理员通过 `account.permission.grant` 逐项授予，不新增身份类型、不预设
reviewer 默认权限。

## What Changes

- 在 Keel 的 permission-key registry 增加两个键：
  - `report.signoff`（内部签核，`awaiting_signoff → signed`，risk high）
  - `report.publish`（对外发布，`signed → published`，risk critical）
  两键都声明 `RelationNone` 与 scope 闭集 `tenant | all`：报告属于消费方产品，Keel 没有它的
  relation tuple，因此它们是租户级产品动作，而不是 Keel 资源动作。
- 不新增身份类型、不新增 `is_super_admin` 式键、不改 grant 表与内置组语义：超级管理员继续由
  `Authorize` 短路持有全部键；普通账号（含 reviewer）默认无权限，只能被逐项授予。
- 权限覆盖率门的处理保持仓库既有设计：这两个键没有 Keel 真实路由，因此以 unused-key
  **警告**出现（警告不使 gate 失败）；不伪造路由、不删测试。
- 同步 Web 显示目录（`permission-catalog.ts` + 中英文案），使权限矩阵能渲染并授予这两项；
  这是显示词表，不是第二套授权真值。
- 文档：`docs/HARNESS.md` 记录两键的授权模型、无关系语义与覆盖率门的警告口径。

## Capabilities

### New Capabilities

（无。本次不引入新的行为域，只扩展现有权限目录。）

### Modified Capabilities

- `identity-access`: permission-key registry 新增两个产品动作键，并明确其租户级、无资源关系、
  超级管理员短路、普通账号需显式授予、以及覆盖率门只警告不失败的语义。

## Impact

- `internal/access/keys.go`（键常量与 `KeySpec` 目录）、`internal/access/{keys,authorize,coverage}_test.go`
- `web/src/data/permission-catalog.ts`、`web/locales/{zh-CN,en}.json`
- `docs/HARNESS.md`
- 不改：`internal/accessgate` 路由矩阵（无 Keel 路由）、`internal/store` schema、
  `internal/accesswire` 种子、Lens 仓库。
