# Tasks: keel-project-auth-tests

> 来源 #311。基线 `origin/main` @ `9ee112df`（审计基线 `48ee5a5b` 之后 main
> 前进；两条剩余项在 `9ee112df` 上复现）。

## 1. Verify the two remaining audit items

- [x] 1.1 Confirm on `origin/main` that the restored-visibility test only exercises
      unlink, not link (`projects_sqlite_test.go` restore branch).
- [x] 1.2 Confirm `createProject` (`memberBotIds`) and
      `addProjectMember` call only `requireKey(KeyProjectManage)` and the store
      only checks `SELECT 1 FROM bots`.

## 2. Item 1 — restored link-hidden 201 test

- [x] 2.1 Add the missing restored `POST .../sessions` (hidden Session) -> 201
      assertion with response shape and `project_sessions` row.
- [x] 2.2 Mutation proof: remove `authorizeSessionResource(..., KeySessionRead)`
      from `linkProjectSession` -> the test fails on the 403 assertion.

## 3. Item 2 — bot.read gate on project membership writes

- [x] 3.1 Add `authorizeProjectMemberBots` (`Authorize` on `bot.read` with
      `{tenant, "bot", botID}`) and call it before the store from
      `createProject` (`memberBotIds`) and `addProjectMember` (`botId`).
- [x] 3.2 Add real-authorizer test `TestWorkIAProjectMemberRequiresReadableBot`:
      unreadable/nonexistent same 403 (`bot.read` / `missing_relation`), mixed
      `memberBotIds` atomic refusal, readable create/add 201, deleted grant ->
      `missing_grant`.
- [x] 3.3 Mutation proof: remove the bot.read gate -> the new test fails on the
      refused create/add assertions (receives 201 instead of 403).

## 4. Docs / spec

- [x] 4.1 Update `internal/accessgate/matrix.go` and
      `internal/harnessapi/identity.go` comments.
- [x] 4.2 Add `work-navigation` spec delta and proposal for
      `keel-project-auth-tests`.

## 5. Gates

- [x] 5.1 `go test ./internal/harnessapi/... ./internal/store/... -count=1`
- [x] 5.2 focused `-race` on touched package/tests
- [x] 5.3 `go vet ./internal/harnessapi/... ./internal/store/...` and
      `go build ./...`
- [x] 5.4 `gofmt -l` touched Go files
- [x] 5.5 `openspec validate keel-project-auth-tests --strict` (see PR for CLI
      availability)
- [x] 5.6 `node scripts/race-shards.mjs --check` (no new Go package)
- [x] 5.7 `node site/scripts/check-citations.mjs` if docs/citations move

## Evidence

- Item 1 mutation (remove `authorizeSessionResource(..., KeySessionRead)` from
  `linkProjectSession`): `go test ./internal/harnessapi -run
  TestWorkIAProjectLinkRequiresReadableSession -count=1` -> FAIL
  `projects_sqlite_test.go:867: link unreadable session = 201, want 403`.
- Item 2 mutations:
  - neuter `authorizeProjectMemberBots` -> FAIL at
    `projects_sqlite_test.go:1290: real authorizer add unreadable bot = 201 ... want 403`.
  - remove only `createProject` gate -> FAIL at
    `projects_sqlite_test.go:1318: real authorizer create with hidden member = 201 ... want 403`.
  - remove only `addProjectMember` gate -> FAIL at
    `projects_sqlite_test.go:1290`.
- Test gates:
  - `go test ./internal/harnessapi/... ./internal/store/... -count=1` -> all ok
    (`harnessapi`, `store`, `store/pgadapter`, `store/sqliteadapter`,
    `store/storage`).
  - focused `-race` (`TestWorkIAProjectLinkRequiresReadableSession`,
    `TestWorkIAProjectLinkRealAuthorizerMissingMatchesUnreadable`,
    `TestWorkIAProjectMemberRequiresReadableBot`, and whole `internal/accessgate`)
    -> ok.
  - `go vet ./...` -> VET_OK; `go build ./...` -> clean; `gofmt -l` touched
    files -> empty.
  - `openspec validate keel-project-auth-tests --strict` -> valid.
  - `node scripts/race-shards.mjs --check` -> 147 packages, union=go list.
  - `node site/scripts/check-citations.mjs` -> CITATIONS OK (1506).
- No new Go package; no new Go dependency; no schema or frontend changes.
