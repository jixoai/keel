# Proposal: keel-lens-domain-keys

> 立项：2026-12-08。基线：`origin/main` @ `9b8a3f05`（release 0.11.0，含 `37373f30`
> `report.read` 与归档）。
> 消费方：Lens（Owner 2026-12-08 已确认 D1=1a / D2=2a / D3=3a）。

## Why

Lens 的数据源、标书与报告交接面目前没有可授权的 Keel 权限键。Lens 的写路由已做过会话与租户
校验（`lens-api-write-session-tenant`），但同租户会话仍可无域权限写入；数据源与标书的读面也
只能借用无关键（如 `session.read`），把「谁能看 Lens 的域数据」与「谁能看会话」绑在一起。
转折点前这条口径在 Lens 仓里被明确标注为「开放决策」，现在 Owner 已定，需要先在 Keel 落地
词表，Lens 才能在自己的 change 里引用。

Owner 的裁决（Lens 侧 D1/D2/D3）：

- **D1=1a**：数据源拆 `source.read` / `source.manage` 两键，而不是复用 `secret.write`，也不
  注册 `lens.source.*` 前缀。
- **D2=2a**：标书拆 `bid.read` / `bid.manage` 两键（不再引入 `bid.write` / `bid.export`
  的第三个键）。
- **D3=3a**：报告交接独立成 `report.handoff`，不并入 `report.publish`。理由：发布是「把结论
  送出组织」，交接是「把报告交给外部/其它系统的记录面」；两者可以分别授予，且交接不应从任何
  既有报告键推导。

## What Changes

- 在 Keel 的 permission-key registry 增加五个键（每个一条 `KeySpec`）：

| key | display name | risk | relation | scopes |
| --- | --- | --- | --- | --- |
| `source.read` | Read data sources | normal | 无（`RelationNone`） | tenant / all |
| `source.manage` | Manage data sources | high | 无（`RelationNone`） | tenant / all |
| `bid.read` | Read bid projects | normal | 无（`RelationNone`） | tenant / all |
| `bid.manage` | Manage bid projects | normal | 无（`RelationNone`） | tenant / all |
| `report.handoff` | Hand off reports | high | 无（`RelationNone`） | tenant / all |

- 五键互不蕴含，也不由 `session.read` / `report.read` / `report.signoff` / `report.publish`
  推导：`source.read` 不等于 `source.manage`，`bid.read` 不等于 `bid.manage`，`report.handoff`
  不从任何报告键推导，反之亦然。
- **`bid.read` 是纯读键**：它覆盖项目、分析、评审、响应与导出的读，MUST NOT 触发写入。Lens 现行
  `GET /api/lens/bid/projects/:id/export` 在分析缺失时会 `analyzeBid` + `putAnalysis`，这是写
  副作用，与本键冲突；消费方 MUST 把该路由改成纯读（未分析项目的导出返回不可用，分析只经
  `bid.manage` 的 `POST /analyze` 产生）。本 change 只在 Keel 侧固化契约，不改 Lens 代码。
- 不新增身份类型、不新增 `is_super_admin` 式键、不改 grant 表与内置组语义：超级管理员继续由
  `Authorize` 短路持有全部键（含新键）；普通账号默认无权限，只能经 `account.permission.grant`
  在 `grant ⊆ own` 内逐项授予。内置 `tenant-admin` 与 Owner Bot Harness 枚举
  `access.Keys()/All()`，自动跟随。
- 权限覆盖率门保持既有设计：五个键没有 Keel 真实路由，因此以 unused-key **警告**出现
  （警告不使 gate 失败）；不伪造路由、不删测试、不放宽既有 unused-key 断言。
- 同步 Web 显示目录（`permission-catalog.ts` + 中英文案 + 两个新 domain 标题）并把目录规模
  断言从 61 更新到 66；这是显示词表，不是第二套授权真值。
- 文档：`docs/HARNESS.md` 新增「Lens 域权限键」小节，记录五键表、风险/scope 理由与互不蕴含。

## Capabilities

### New Capabilities

（无。本次不引入新的行为域，只扩展现有权限目录。）

### Modified Capabilities

- `identity-access`: permission-key registry 新增五个 Lens 域键，并明确它们同为租户级、无资源
  关系、超级管理员短路、普通账号显式授予、逐键不蕴含、覆盖率门只警告不失败。

## Impact

- `internal/access/keys.go`（五个键常量与 `KeySpec` 目录）、
  `internal/access/{keys,authorize,coverage}_test.go`
- `web/src/data/permission-catalog.ts`、`web/locales/{zh-CN,en}.json`、
  `web/src/screens/books/books.tui.test.tsx`（目录规模断言）
- `docs/HARNESS.md`
- 不改：`internal/accessgate` 路由矩阵（无 Keel 对应路由）、`internal/store` schema、
  `internal/accesswire` 种子、Lens 仓库（Lens 侧另立 change 引用这些键）。
