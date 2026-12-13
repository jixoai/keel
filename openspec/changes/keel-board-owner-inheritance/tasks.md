# Tasks: keel-board-owner-inheritance

> **Superseded by `keel-channel-owner-direct`**（issue #231 第 5 条）：owner 继承已回退；
> 以下任务与证据仅作历史保留，不再代表当前 contract。

## 1. Reproduction (issue #203)

- [x] 1.1 Resolve parent `frontdesk` + child `frontdesk/night` through the real
      board surface and prove the old management view returned no child owners.
- [x] 1.2 Pin the old last-owner guard against the direct row count.
- [x] 1.3 Reproduce the review P1: group-owned `superagent` showed zero owners
      while group members could write.

## 2. Backend

- [x] 2.1 `ChannelOwners.LoadOwnerSet` reads the channel + ancestors once and
      resolves account, group and team-bot owner subjects with the authorizer's
      most-specific-wins rule; `WithoutDirect` resolves the post-removal set.
- [x] 2.2 Management rows carry `subjectType`, `subjectId`, `accountId`,
      `inheritedFrom` and `canRemove`; group/team-bot rows are read-only.
- [x] 2.3 `action:"remove"` evaluates the post-removal effective set, so a
      duplicate direct+inherited grant is removable and group owners count.
- [x] 2.4 Effective owner means active principal: disabled accounts are omitted
      from the view/guard and their direct grant is cleanup-removable.
- [x] 2.5 A per-request owner directory memoizes account/group/team-bot reads;
      the channel list no longer re-reads one owner per channel. Relation reads
      remain one bounded read per channel (documented).
- [x] 2.6 Owner removal is atomic in the store: PostgreSQL advisory xact lock
      per (tenant, channel), SQLite `BEGIN IMMEDIATE`; delete + re-read +
      rollback with 400 `last_owner` (#204).
- [x] 2.7 The guarded transaction re-reads active principal state through the
      same transaction (account disabled, group enabled member, team roster);
      the pre-read active map is not used for the decision.
- [x] 2.8 Effective group/team-bot owners require an enabled group member /
      non-empty roster; empty/disabled-only groups and empty rosters are omitted
      and cannot hold the guard.
- [x] 2.9 The post-remove response view uses a fresh owner directory, not the
      pre-operation snapshot.

## 3. Web

- [x] 3.1 `BoardChannelOwnerView` subject fields, `inheritedFrom`, `canRemove`
      plus parser passthrough.
- [x] 3.2 Owner sheet labels 「继承自 <path>」, 「群组 <name>（系统授权）」 and
      「Team Bot <name>（共享授权）」; remove follows `canRemove`.
- [x] 3.3 Fixture transport resolves inherited owners and duplicate grants so
      TUI/evidence screens exercise the same shape.

## 4. Tests

- [x] 4.1 Go integration: parent/child inherited view, add/remove direct child
      owner, sole effective owner `last_owner`, grandchild nearest-ancestor
      resolution, explicit viewer narrowing, cross-tenant isolation.
- [x] 4.2 Group-owned `superagent`: two group rows, group member writes,
      removing the sole account owner beside groups succeeds, 404 for a
      non-owner member, tenant isolation; a staffed team-bot owner is listed
      read-only and an empty roster is not effective.
- [x] 4.3 Disabled owner: omitted from the effective view, does not hold the
      guard, direct cleanup removable, re-enable restores effectiveness.
- [x] 4.4 Duplicate direct+inherited grant: `canRemove` true and removal keeps
      the inherited row.
- [x] 4.5 Empty and disabled-only groups: omitted from the view and cannot hold
      the guard; adding an enabled member makes the group effective.
- [x] 4.6 Concurrent removals: 50 iterations in PG and 20 in the SQLite lite
      server, each exactly one 200 + one 400 `last_owner` and one owner left.
- [x] 4.7 Identity-state races: a disable or group-membership removal after the
      pre-read must reject the removal with 400 and keep the target relation.
- [x] 4.8 Lite HTTP acceptance (`TestLiteBoardActionsHTTP`, SQLite) covers the
      child inheritance, guard and concurrent-removal journey; PG create
      helpers wait for the post-response owner grant.
- [x] 4.9 Web data tests: inherited fixture rows, direct add/remove while
      inherited remains, duplicate removal, group row parser.
- [x] 4.10 TUI: inherited `work/production` and group-owned `superagent` sheets.

## 5. Evidence and gates

- [x] 5.1 API transcript for parent/child/grandchild with `inheritedFrom`,
      guard responses, no secrets (`evidence/api/transcript.txt`).
- [x] 5.2 UI owner sheets at 1440 and 390 for inherited and group-owned
      channels (`evidence/ui/shots/`, generated `evidence/ui/index.html`);
      group shots use the fixture transport, group behavior is covered against
      the real PG store/ACL (split stated in the report).
- [x] 5.3 `go test ./internal/boardintegration -count=1`,
      `go test ./cmd/keel -run TestLiteBoardActionsHTTP -count=1`,
      targeted web data/TUI tests, `nsh check`, kit lints,
      `openspec validate ... --strict`.
