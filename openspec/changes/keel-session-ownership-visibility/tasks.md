# Tasks

- [x] Give a non-owner human creator a direct `editor` relation in
  `CreateOwnedSession` on PostgreSQL (`internal/store/session_ownership.go`)
  and SQLite (`internal/store/sqlite_identity.go`), keeping the Bot Account's
  `owner` relation and writing `created_by = subject_id` on the self-grant.
- [x] Exclude creator self-grants from the shared-session predicates in the
  PostgreSQL and SQLite session listers (`internal/harnessapi/sessions_pg.go`,
  `internal/harnessapi/sessions_sqlite.go`) and project predicates
  (`internal/store/projects.go`).
- [x] Compute `sharedWithMe` in `GET /v1/sessions`
  (`internal/harnessapi/sessions.go`) only when owner and creator both differ
  from the caller; omit creator self-grants from the session share listing
  (`internal/harnessapi/shares.go`).
- [x] Add SQLite and PostgreSQL regressions covering
  「Bot Account ≠ 创建者 human」create → list (`sharedWithMe=false`) →
  single-session read/continue write, cross-account 403/absence, true share
  still `sharedWithMe=true`, and share-list exclusion
  (`internal/store/session_ownership_test.go`,
  `internal/harnessapi/session_creator_visibility_sqlite_test.go`,
  `internal/harnessapi/session_creator_visibility_pg_test.go`).
- [x] Make the session list 「我的」 filter include rows the caller created
  (`web/src/screens/session-list.tsx`), and add a `work-navigation`
  pure-function test pinning Work count, roster inclusion and Sessions/Work
  non-duplication for a creator's own Bot session
  (`web/src/data/work-navigation.test.ts`).
- [x] Record the negative control: reverting the server fix makes the SQLite
  regression fail; re-applying it passes.
- [x] Harden the creator relation against privilege escalation: write it only
  for newly inserted, same-creator idempotent, or freshly claimed sessions;
  refuse cross-creator repeats and claims of a session already owned by another
  account (PostgreSQL and SQLite); require `session.write` for a caller-supplied
  existing `sessionId` on bot invoke, team start and session create; scope the
  share-list self-grant filter to sessions. Add store and HTTP negative-control
  tests plus the `isMine` creator-branch web test.
- [x] Validate this change with strict OpenSpec validation and run the
  focused Go/web gates.
