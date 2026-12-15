# Proposal: keel-197-board-p1

## Why

Issue #197 carries six Board visual/interaction P1 items from the independent
design-conformance audit of `keel-board-v1` (`openspec/changes/archive/2026-11-28-keel-board-v1/ui/DESIGN.md`).
The 2026-12-15 read-only re-audit against `origin/main` `622e5116` measured
0/6 closed (3 PARTIAL, 3 MISSING): the queue still had nine flat state tabs,
the sync/automation 403 kept the full page header, the new-task sheet was
346–380px wide and not full-screen on a phone, `claimed`/`blocked` used the
wrong tone/icon pairs, the tenant sync switch had no mutation, and read
failures reused the write-uncertainty copy.

## What changes

1. **State tabs** — five primary tabs (打开 / 完成 / 失败 / 已取消 / 全部) and
   five sub-chips while 打开 is selected (全部打开 / 等待依赖 / 可认领 /
   已认领 / 待回复). The URL keeps the existing single `state` parameter, so
   `?state=claimed` still selects 打开 + 已认领; `[`/`]` cycle the primary tabs
   and `1`–`5` pick a sub-chip.
2. **Quiet 403** — a sync/automation `board.manage` denial (client key or
   server 403) renders only the permission card: no header, live badge,
   refresh, view tabs or queue filters, matching the top-level `board.read`
   face.
3. **New-task sheet** — a 480px right panel on pointer layouts; a phone
   renders it full-screen (`100vh`, radius 0) with the fixed footer visible.
   The kit `Sheet` gains opt-in `width`/`fullscreen` props; other callers keep
   the existing 380px / 92% behavior.
4. **Status tokens** — `ready` = default (solid) + inbox, `claimed` = info +
   play, `blocked` = warning + message; the other states already matched
   DESIGN §3.3. A data-layer test pins every tone/icon pair.
5. **Sync switch** — `POST /v1/board/sync/enabled` writes the tenant
   `board.sync.enabled` document value behind `board.manage` (SQLite and
   PostgreSQL through `store.SetTenantConfig`), is idempotent, and drops the
   flag cache. The sync page shows a real switch; disabling confirms first,
   and a refused write restores the previous face. The `sync_disabled` face
   keeps the switch so a tenant can turn sync back on.
6. **Read-error copy** — `boardFailureCopy(failure, "read")` separates a read
   that never arrived (“没能读到这一页 … 没有写入任何内容”) from the write
   network copy (“可能已经写入”). Sync, automation and channel-management
   reads use the read branch; both branches are tested.

## Non-goals

No route or deep-link changes, no RLS/permission-model changes, no polling,
no P2 items (row height, paper width, filter semantics, task-card facts), no
changes to `web/kit/**`, decision/identity icon files, or fixtures beyond the
sync switch scenario.

## Owner acceptance

At 1280×900 and 390×844 in dark and light: the queue shows 5 primary tabs + 5
sub-chips with the same filtered rows as before; sync/automation 403 shows
only the permission card; the new-task sheet measures 480px on desktop and
fills a 390×844 phone with radius 0; claimed/blocked badges use the spec's
tone/icon pairs; the sync switch toggles with confirmation and rolls back on a
refused write; sync/automation read errors never claim a write may have
landed. Evidence is generated from the packaged harness with package SHA-256
and source head recorded; UNCOVERED=0.

## Residual risks

- **Tenant document read-modify-write has no CAS.** `POST /v1/board/sync/enabled`
  reads the tenant document, edits only `board.sync.enabled`, and writes the
  whole document through `store.SetTenantConfig`. The store exposes
  `GetTenantRevision` but no conditional write or revision parameter on
  `SetTenantConfig`, so a concurrent admin `PUT /v1/tenants/{id}/config` can
  lose the other writer's keys (last write wins). The switch route is
  `board.manage`-only and the existing admin API has the same limitation; a
  CAS/`If-Revision` write is a follow-up if config writes become frequent.
  This residual is explicit, not hidden by retries.
