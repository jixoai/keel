# Proposal: keel-board-owner-inheritance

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
  exactly as it does in `Authorizer.channelRelation`.
- **Management API.** owner rows carry `subjectType`, `subjectId`,
  `accountId` (accounts), best-effort display names, `inheritedFrom` for
  inherited rows and `canRemove` for the server's guard decision. Group and
  team-bot rows are read-only system/shared grants.
- **Last-owner guard.** `action:"remove"` evaluates the effective set after
  removing the target's direct tuple, not the current row count. Removing the
  last direct owner succeeds when an inherited, group or team-bot owner
  remains; a direct grant duplicated by an inherited one is removable; a
  channel whose post-removal effective set is empty returns 400 `last_owner`.
  Disabled accounts are not effective (they cannot authenticate), so they are
  omitted from the view/guard while their direct grant remains cleanup-able.
  The per-request owner directory memoizes account/group/team-bot lookups, so
  the channel list is O(unique owners), not O(channels × owners).
- **Web management sheet.** Inherited rows render 「继承自 <path>」; group rows
  render 「群组 <name>（系统授权）」 and team-bot rows 「Team Bot <name>（共享授权）」.
  Remove is offered only for account rows and follows `canRemove`, which fixes
  both group-owned channels and the duplicate direct+inherited case. The
  fixture transport models the same resolution for screenshots and tests.
- **Tests/evidence.** Go integration coverage for parent/child/grandchild
  resolution, group-owned superagent, group-member writes, disabled owners,
  duplicate direct+inherited removal, post-removal guard and tenant isolation;
  the lite HTTP acceptance drives the account journey over SQLite; web data/TUI
  tests cover subject parsing, group labels and `canRemove`; 1440/390
  screenshots (inherited and group-owned) and an API transcript live under
  `evidence/`.

Out of scope: changing the authorizer's inheritance rule, granting group/team
bot owners through the HTTP owner route, or the board module's immutable path
model.

## Impact

- Spec: `agent-board` (new requirement: 频道所有者管理使用有效继承集合).
- Code: `internal/boardintegration/{channel_owners,channel_admin}.go`,
  `web/src/data/{board-wire,fixture-board}.ts`,
  `web/src/screens/board/{page.tsx,board.tui.test.tsx,harness scripts}`.
- Tests: `internal/boardintegration/channel_owner_inheritance_pg_test.go`,
  `cmd/keel/serve_lite_board_actions_e2e_test.go`,
  `web/src/data/board.test.ts`, `web/src/screens/board/board.tui.test.tsx`.
