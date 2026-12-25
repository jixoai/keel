# Proposal: keel-board-owner-inheritance

> **Superseded by `keel-channel-owner-direct`（issue #231 第 5 条，Owner 裁决）。**
> Owner 继承并非 Owner 要求，现已回退：owner 关系只来自精确路径；祖先 owner 仍按
> authorizer 继承读写，但不再出现在子频道 owners 中，也不满足 last-owner guard。
> 本 change 与 `evidence/` 仅作历史证据保留，不得再按此实施。

## Why

Issue #203 (follow-up to #187): board channel owners inherit down the channel
tree with the authorizer's most-specific-wins rule, but channel administration
read only the exact path's `resource_relations` rows.

Reproduced against a real `keel serve`:

1. The local admin owns `frontdesk` and creates `frontdesk/night`.
2. `GET /v1/board/channels/manage` reports `owners: []` for the child even
   though the parent owner can manage it through inheritance.
3. Adding one direct child owner and then removing it is judged against the
   direct row count only; the last-owner guard cannot see that an ancestor
   owner still authorizes the child.

The management view and the guard must evaluate the same effective owner set
the authorizer already resolves.

## What Changes

- **Effective owner read.** `ChannelOwners.LoadOwnerSet` reads the channel and
  its ancestors once, applies the authorizer's most-specific-wins rule per
  subject, and resolves account, group and team-bot owner rows. The product's
  `superagent` channel is group-owned (`tenant-admin`/`bot-operator`), so the
  management view must name those system grants instead of showing zero owners.
  An explicit viewer/editor at a more specific path narrows an ancestor owner
  exactly as it does in `Authorizer.channelRelation`. Effective means
  authorizable: disabled accounts, empty groups (no member) and empty team-bot
  rosters are not effective.
- **Management API.** owner rows carry `subjectType`, `subjectId`,
  `accountId` (accounts), best-effort display names, `inheritedFrom` for
  inherited rows and `canRemove` for the server's guard decision. Group and
  team-bot rows are read-only system/shared grants.
- **Atomic last-owner guard.** `action:"remove"` deletes and re-evaluates in one
  store transaction: PostgreSQL holds a `(tenant, channel)` transaction-scoped
  advisory lock, SQLite uses `BEGIN IMMEDIATE`; the transaction re-reads the
  channel + ancestor relation set and re-evaluates each owner subject's active
  state through the same transaction (account not disabled, group has an enabled
  member, team roster non-empty), rolling back with 400 `last_owner` when the
  effective set is empty. The pre-read cache is not used for that decision.
  Concurrent removals serialize (exactly one 200, one 400), and a concurrent
  disable/membership removal can no longer let the last owner disappear.
  Removing the last direct owner succeeds when an inherited/group/team-bot owner
  remains; a direct grant duplicated by an inherited one is removable. Disabled
  accounts are omitted from the view/guard while their direct grant remains
  cleanup-able. The per-request owner directory memoizes identity lookups
  (O(unique owners)); relation reads remain one bounded read per channel.
- **Web management sheet.** Inherited rows render 「继承自 <path>」; group rows
  render 「群组 <name>（系统授权）」 and team-bot rows 「Team Bot <name>（共享授权）」.
  Remove is offered only for account rows and follows `canRemove`, which fixes
  both group-owned channels and the duplicate direct+inherited case. The
  fixture transport models the same resolution for screenshots and tests; the
  group screenshots are fixture-based while group behavior is covered against
  the real PG store/ACL (stated in the evidence report).
- **Tests/evidence.** Go integration coverage for parent/child/grandchild
  resolution, group-owned superagent, group-member writes, empty
  group/team-bot effectiveness, disabled owners, duplicate direct+inherited
  removal, post-removal guard, a 50-iteration concurrent-removal regression and
  tenant isolation; the lite HTTP acceptance drives the account + SQLite
  concurrent-removal journey; web data/TUI tests cover subject parsing, group
  labels and `canRemove`; 1440/390 screenshots (inherited and group-owned) and
  an API transcript live under `evidence/`.

Out of scope: changing the authorizer's inheritance rule, granting group/team
bot owners through the HTTP owner route, or the board module's immutable path
model. Team-bot owners are recognized when their stored roster is non-empty
JSON; there is no product path that creates a team-bot owner, so that branch is
covered by the integration test and documented as a non-flow rather than a
supported UI journey.

## Impact

- Spec: `agent-board` (new requirement: 频道所有者管理使用有效继承集合).
- Code: `internal/boardintegration/{channel_owners,channel_admin}.go`,
  `web/src/data/{board-wire,fixture-board}.ts`,
  `web/src/screens/board/{page.tsx,board.tui.test.tsx,harness scripts}`.
- Tests: `internal/boardintegration/channel_owner_inheritance_pg_test.go`,
  `cmd/keel/serve_lite_board_actions_e2e_test.go`,
  `web/src/data/board.test.ts`, `web/src/screens/board/board.tui.test.tsx`.
