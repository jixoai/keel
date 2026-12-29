# Proposal: keel-session-ownership-visibility

## Why

Issue #715 (P1): a Bot session started by a human is owned by the Bot's Profile
Account (`sessions.account_id`), while the human is recorded only as
`created_by_account_id`. `CreateOwnedSession` wrote only the Bot Account's
`owner` relation, so:

- the human creator had no relation to the session: a non-super-admin creator
  could not list it, and single-session routes answered 403;
- the local-only super-admin saw the row through the super-admin visibility
  short-circuit, but `GET /v1/sessions` marked it `sharedWithMe=true` because
  `ownerAccountId != principal.AccountID`;
- the Work sidebar grouped by `sharedWithMe`, so the row was dropped from the
  「会话 N」 count and the Owner Bot roster (owner screenshot: 「会话 0」 while
  the main pane already had the session).


## What changes

- `CreateOwnedSession` (PostgreSQL and SQLite) writes a direct `editor`
  relation for a non-owner human creator in the same transaction; the Bot
  Account keeps the `owner` relation and `created_by` on the creator tuple
  equals the creator's subject id, marking it as an ownership-derived
  self-grant rather than a share. The creator editor tuple is granted ONLY
  when the session row is newly inserted, idempotently repeated by the same
  creator, or freshly claimed; a repeat naming another `created_by` is a
  conflict (never a silent success), and the claim branch refuses when the
  legacy account-owned session already has an owner relation for another
  account (a claim by that owner converts the legacy owner tuple to the
  creator editor self-grant so the Bot Account is the sole owner).
- A caller-supplied existing `sessionId` on the bot-invoke / team-start /
  `POST /v1/sessions` paths requires `session.write` on that session before
  the turn or ownership write is accepted; a fresh id proceeds to create. This
  closes the privilege escalation where a bot viewer holding only
  `bot.invoke` could append to or claim someone else's session by supplying
  its id.
- The session "shared" predicates (session list `shared`, `view=bots|projects`
  filters, latest/src activity, project chips/activity) exclude account
  subject tuples whose `subject_id == created_by`, so creator self-grants are
  not counted as shares. `GET /v1/sessions/{id}/shares` omits the self-grant.
- `GET /v1/sessions` computes `sharedWithMe` only when both `ownerAccountId`
  and `createdByAccountId` differ from the caller. True shared sessions keep
  `shared=true` and `sharedWithMe=true` for the grantee.
- Regression tests on SQLite (real store + bridge + HTTP) and PostgreSQL (via
  `KEEL_TEST_DSN`, skipping when unset), plus a `work-navigation` pure-function
  test pinning the Work count / roster / Sessions non-duplication behavior.
- The session list's 「我的」 filter (`web/src/screens/session-list.tsx`)
  treats a row as the caller's own when the caller is its owner OR its
  creator, matching the server's creator-editor visibility; the Work roster
  and counts need no change once the server projects `sharedWithMe=false`.

## Non-goals

No schemas, no backfill migration, no UI redesign, no change to real sharing
semantics (viewer/editor grants between accounts), no change to the Bot
Account's owner relation. Existing pre-fix rows are not rewritten; the
local-only super-admin sees them again through the `sharedWithMe` fix and the
creator relation applies to sessions created after this change.

## Owner acceptance

A human-created Bot session appears for its creator in `GET /v1/sessions`
without `sharedWithMe`, in the Work 「会话 N」 count and the Owner Bot roster,
and is readable/writable by the creator; an unrelated account stays denied and
a real share to another account still marks `sharedWithMe=true` for that
account and stays out of the Work Bots/Projects projections.
