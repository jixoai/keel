# Tasks: keel-trigger-crud

> Keel 侧只做通用能力：鉴权的动态触发器 CRUD + 引擎的原子替换/撤销。omni-v2 BFF 把
> `/api/profiles/:id/schedules*` 映射到 `TriggerSpec` 并在重启后重注册，属产品仓自己的
> change；本仓不新增定义持久化（无 `trigger_definitions` 表）。

## 1. 引擎（internal/harnessext）

- [x] 1.1 拆分 `prepareRuntime` / `insertRuntime`：校验与提交分离，PATCH 能在提交前完整校验；
      `wg.Add(1)` 与 map 写入同处 `e.mu` 临界区，消除 `Close` 的 Add-after-Wait。
- [x] 1.2 `Unregister(id) bool`：停调度器（`stopOnce`）+ 从 map 移除；幂等，缺失 id 返回 false，
      `Close` 之后安全。
- [x] 1.3 `Delete(id, owner, tenant)`：owner 必须是 `api`，否则 `ErrTriggerReadOnly`；跨租户与缺失
      同答 `ErrTriggerNotFound`。
- [x] 1.4 `UpdateContext(ctx,id,owner,tenant,mutate)`：按当前 spec 副本应用字段 → 校验新 spec →
      一个临界区内替换 runtime（停旧、起新）→ 返回新 status；并发冲突有界重试后 `ErrTriggerExists`。
      强制保留 id/tenant/botId/kind/owner，webhook secret 值随定义迁移。
- [x] 1.5 `GetForTenant(id, tenant)`：跨租户与缺失同答 false（不泄露存在性）。
- [x] 1.6 `carryOverStats` + `applyState`（`successor` 链）：更新把 fires/failures/dedupe/throttle/
      reject/skip、audit、lastStatus、lastFireAt、lastScheduledAt 迁到新 runtime；在飞 fire 的审计与
      catch-up 游标落回存活定义，不丢证据。
- [x] 1.7 新 sentinel：`ErrTriggerExists`（重复注册 = 409）、`ErrTriggerReadOnly`、
      `ErrTriggerClosed`（引擎关闭 = 503）；`statusOf` 投影复用于 List/Get/Update。
- [x] 1.8 测试（`triggers_crud_test.go`，全部 `-race` 通过）：unregister 幂等 + 停止调度；
      delete 的 owner/租户规则；update 换 prompt 后 fire 用新 prompt；非法 schedule/prompt/上限/
      Bot 缺失时旧注册原地不动且仍可 fire；identity 不可改写；重复 id 为 `ErrTriggerExists`；
      Close 后写操作安全；并发 CRUD × Close 不阻塞（10s 超时断言）；历史与 cursor 迁移；
      pause/resume 真调度器替换。

## 2. HTTP 面（internal/harnessapi）

- [x] 2.1 `GET /v1/triggers/{id}`：200 `{"trigger": …}` / 404（缺失或跨租户）。
- [x] 2.2 `POST /v1/triggers`：body 为 `TriggerSpec`（`decodeBody` 已 `DisallowUnknownFields`）；
      `tenantId` 覆盖为 `X-Tenant-ID`、`owner` 固定 `TriggerCRUDOwner="api"`、`WebhookSecret` 清空；
      id 形状校验（≤128 字节、字母数字 `._-:`，防路径段注入）；引擎校验；201。
- [x] 2.3 `PATCH /v1/triggers/{id}`：闭集指针请求体（enabled/schedule/prompt/catchUpLimit/
      maxAttempts/maxConcurrent）；未知字段 400、空 body 400、非正上限 400、webhook 上写 schedule 400；
      调用 `UpdateContext`；200。
- [x] 2.4 `DELETE /v1/triggers/{id}`：204；缺失/跨租户 404；非 `api` owner 403 `trigger_read_only`。
- [x] 2.5 `writeTriggerWriteError`：`ErrTriggerExists`→409、`ErrTriggerReadOnly`→403
      `trigger_read_only`、`ErrTriggerClosed`→503、`ErrInvalidTrigger`→400、`ErrTriggerNotFound`→404。
- [x] 2.6 测试（`trigger_crud_test.go`）：创建→读→patch→删完整链路；未知/缺失字段与非法值 400；
      重复 id 409；跨租户读/patch/delete/list 均 404 或空；插件 owner 只读（patch/delete 403 且定义不变）；
      经 `accessgate` 真矩阵的权限拒绝（只持 `trigger.read` 时四条写路由 403，持 `trigger.manage`
      时可删）；PATCH 后 fire 用新 prompt 且 Bot 不变；disabled fire 409、re-enable 后 200；
      列表/详情响应不含 `webhookSecret` 且 `webhookConfigured` 只为布尔。

## 3. 路由权限矩阵（internal/accessgate）

- [x] 3.1 四条新声明，全部 `ModeTenantKey`：`GET /v1/triggers/{id}` → `trigger.read`；
      `POST /v1/triggers`、`PATCH /v1/triggers/{id}`、`DELETE /v1/triggers/{id}` → `trigger.manage`。
- [x] 3.2 `internal/httpapi` 的覆盖/未用声明/优先级测试通过（`TestEveryV1RouteHasPermissionDeclaration`、
      `TestMatchSelectsTheDeclaredRuleForEveryRoute`）。

## 4. OpenSpec 与文档

- [x] 4.1 `openspec/changes/keel-trigger-crud/`（proposal/tasks/specs）落地；
      `openspec validate --strict keel-trigger-crud` 通过。
- [x] 4.2 `docs/HARNESS.md` §3.1 增补 CRUD 契约与「无持久化」边界。
- [x] 4.3 `site/docs/harness/{index,operations}.md` 与 `site/docs/zh/harness/{index,operations}.md`
      的路由表/触发器行补 CRUD。
- [x] 4.4 `site/docs/core/agentapi.md` 与 `site/docs/zh/core/agentapi.md` 的 API 表补 CRUD 行。

## 5. 验证

- [x] 5.1 `go test ./internal/harnessext ./internal/harnessapi ./internal/access ./internal/accessgate ./internal/httpapi`
      通过；`-race` 跑 harnessext + harnessapi 通过。
- [x] 5.2 `go test ./...`（无 `KEEL_TEST_DSN` 时 PG 套件按既有约定 skip）。
- [x] 5.3 `go vet ./...`、`gofmt -l` 无输出。
