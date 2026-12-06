# Proposal: keel-trigger-crud

## Why

Keel 的动态触发器目前只有「进程内注册 + 只读清单 + 手动 fire」：`GET /v1/triggers` 与
`POST /v1/triggers/{id}/fire` 是唯一入口，创建/修改/删除只能由插件激活或宿主启动代码完成。
产品侧（omni-v2 BFF）的 `/api/profiles/:id/schedules*` 面需要把「每份 schedule 文档」映射到
一个 `TriggerSpec`：没有写入口，BFF 只能自己 fork 一套调度，或把用户改动偷偷塞进插件包。

这是一个**通用 Keel 能力**，不是 Omni 专属分支：任何产品只要持有自己的 schedule 文档，都应
能通过鉴权的 HTTP CRUD 把文档投影成 Keel 触发器，并继续复用既有的幂等 fire、Bot 归属、审计、
初始任务卡与 catch-up 语义。

## What Changes

- **新增写面**：`POST /v1/triggers`（创建，201）、`PATCH /v1/triggers/{id}`（部分字段更新，200）、
  `DELETE /v1/triggers/{id}`（204）；`GET /v1/triggers/{id}` 补单个读（200/404）。
  `GET /v1/triggers`（租户切片）与 `POST /v1/triggers/{id}/fire` 保持不变。
- **请求形状是 `TriggerSpec`**：创建必须带 `id`/`kind`/`prompt`/`botId`，`schedule` 按 kind 校验
  （interval 为 Go duration 且 ≥1s，cron 为 5 段表达式，webhook 可空且 PATCH 不得写）；未知
  JSON 字段一律 400。
- **租户与 owner 由服务端决定**：`tenantId` 恒为调用者 `X-Tenant-ID`，`owner` 恒为 `api`；
  body 里的同名字段被覆盖而不是拒绝（越权值永远不会落地）。只有 `owner=api` 的触发器可被
  PATCH/DELETE；插件/builtin 注册只读（403 `trigger_read_only`）。
- **权限键沿用既有矩阵**：读 `trigger.read`，写（create/patch/delete/fire）`trigger.manage`，
  模式为 `tenant_key`（触发器是租户全局资源，没有 relation tuple，必须持有 tenant/all 作用域）。
- **原子替换语义**：PATCH 先按当前 spec 副本应用字段，再在**提交前**用
  `TriggerEngine.prepareRuntime` 完整校验（Bot 解析、schedule、上下界）；校验失败旧注册原地不动，
  因此不需要「先删后建再回滚」的不可用窗口。提交时在一个临界区内替换 runtime 并停旧调度器、
  起新调度器；并发改写有界重试后以 409 报告。
- **引擎新增**：`TriggerEngine.Unregister(id) bool`（幂等停调度 + 移除）、
  `UpdateContext(ctx,id,owner,tenant,mutate)`、`Delete(id,owner,tenant)`、
  `GetForTenant(id,tenant)`，以及 `ErrTriggerExists`/`ErrTriggerReadOnly`/`ErrTriggerClosed`
  三个 typed sentinel。更新时观测历史（fires/failures/audit/cursor/lastStatus）随定义迁移；
  已提交但未发布的新 runtime 用 `successor` 链把在飞 fire 的审计落回存活定义。
- **Kеel 不持久化定义**：BFF 拥有自己的 schedule 文档；重启后由 BFF 重新注册。Keel 只在
  `trigger_state` 保留 catch-up 游标（既有行为）。本文档在 spec 与站点文档里写死。
- **密钥不外泄**：`TriggerSpec.WebhookSecret` 保持 `json:"-"`；CRUD 创建把 body 里的值清空，
  只认 `webhookSecretEnv` 指向的环境变量；任何响应（GET 列表/详情、create、patch）都不含值，
  `webhookConfigured` 只报告布尔。

## Capabilities

### New Capabilities

- `trigger-crud`：动态触发器的鉴权 CRUD 契约（形状、状态码、租户/owner 规则、权限键、
  原子替换与失败回滚、无持久化边界、密钥不可见）。

### Modified Capabilities

None。`TriggerSpec`、fire 语义、审计、catch-up 游标、插件注册路径都不变；新面只是在既有引擎上
补写入口。`keel-durable-triggers-embedding` 里规划的 DB 定义表属于另一个 change，不在本 change
的范围（本 change 明确不持久化）。

## Impact

- `internal/harnessext/triggers.go`：拆分 `prepareRuntime`/`insertRuntime`，新增
  `Unregister`/`UpdateContext`/`Delete`/`GetForTenant`、`swapRuntime`、`carryOverStats`、
  `applyState`（successor 链）、`statusOf` 投影复用、三个 sentinel。`wg.Add` 与 map 写入放在
  同一个 `e.mu` 临界区，消除 Close 的 Add-after-Wait。
- `internal/harnessapi/ext.go` + `api.go`：四个新 handler、`TriggerCRUDOwner`、`validTriggerID`、
  PATCH 闭集请求体与错误映射；路由注册。
- `internal/accessgate/matrix.go`：四条新声明（读 `trigger.read`、三条写 `trigger.manage`，
  均为 `ModeTenantKey`）。
- 测试：`internal/harnessext/triggers_crud_test.go`（引擎：删除/更新/重复 id/非法 Bot/租户不匹配/
  历史迁移/恢复调度/与 Close 并发死锁检查，均跑 `-race`）；
  `internal/harnessapi/trigger_crud_test.go`（HTTP：201/200/204/400/403/404/409、未知字段、
  空 body、租户隔离、插件只读、经 accessgate 的权限拒绝、PATCH 后 fire 用新 prompt/同 Bot、
  disabled fire 409、响应无密钥）。
- 文档：`docs/HARNESS.md`、`site/docs/harness/`（en/zh）、`site/docs/core/agentapi.md`（en/zh）
  的路由表与触发章节补 CRUD 契约与「无持久化」边界。
