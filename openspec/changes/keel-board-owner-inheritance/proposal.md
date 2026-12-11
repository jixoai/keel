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

- **Effective owner read.** `ChannelOwners.ListEffectiveOwners` walks the
  channel and its ancestors (one bounded `resource_relations` read), applies
  the authorizer's most-specific-wins rule per account, and returns direct plus
  inherited owner rows. An explicit viewer/editor at a more specific path
  narrows an ancestor owner exactly as it does in `Authorizer.channelRelation`.
- **Management API.** `GET/POST /v1/board/channels/manage` and
  `/manage/owners` owner rows may carry `inheritedFrom: <ancestor path>`.
  Direct rows omit it. Effective owner count is the length of `owners`; the UI
  also shows how many are inherited.
- **Last-owner guard.** `action:"remove"` counts the effective owner set, not
  the direct rows. Removing the last direct owner is allowed when an inherited
  owner remains; a channel with exactly one effective owner still returns
  400 `last_owner`.
- **Web management sheet.** Inherited rows render 「继承自 <path>」 and their
  remove button is disabled; only direct grants are removable on the channel.
  Direct/inherited counts appear on the channel row. The fixture transport
  models the same inheritance for screenshots and tests.
- **Tests/evidence.** Go integration coverage for parent/child/grandchild
  resolution, narrowing, last-owner guard and tenant isolation; the lite HTTP
  acceptance drives the same journey over SQLite; web data/TUI tests cover
  `inheritedFrom` parsing, labels and disabled removal; 1440/390 screenshots
  and an API transcript live under `evidence/`.

Out of scope: changing the authorizer's inheritance rule, group/team-bot owner
listing (owner management grants account subjects only), or the board module's
immutable path model.

## Impact

- Spec: `agent-board` (new requirement: 频道所有者管理使用有效继承集合).
- Code: `internal/boardintegration/{channel_owners,channel_admin}.go`,
  `web/src/data/{board-wire,fixture-board}.ts`,
  `web/src/screens/board/{page.tsx,board.tui.test.tsx,harness scripts}`.
- Tests: `internal/boardintegration/channel_owner_inheritance_pg_test.go`,
  `cmd/keel/serve_lite_board_actions_e2e_test.go`,
  `web/src/data/board.test.ts`, `web/src/screens/board/board.tui.test.tsx`.
