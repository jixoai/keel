# Tasks: keel-session-freeze

## 1. Permission and route contract

- [x] 1.1 `internal/access/keys.go`: add `KeySessionFreeze = "session.freeze"`, risk
      `high`, relation `owner`, resource scopes; export it in the catalog.
- [x] 1.2 `internal/access/builtin.go` + `internal/access/*_test.go`: pin preset
      behavior. A tenant-scoped grant without the session owner relation MUST NOT
      freeze; `session.write` MUST NOT imply `session.freeze`.
- [x] 1.3 `internal/accessgate/matrix.go`: declare `POST /v1/sessions/{id}/freeze`
      and `/unfreeze` with `session.freeze`; mark every session write route that
      the freeze guard covers (including `task.write` and external writes).
- [x] 1.4 `internal/accessgate/*_test.go`: add coverage so a new session write
      route without a freeze-guard declaration fails the test/startup gate.

## 2. Durable freeze record and events

- [x] 2.1 `internal/store/schema.sql`: add `sessions.frozen_at`,
      `frozen_by_account_id`, `frozen_by_scope`, `freeze_reason`.
- [x] 2.2 `internal/store/sqliteadapter/schema.go`: append tenant migration v25
      with the same four columns; do not edit earlier migrations. (Tree drift
      corrected during implementation: this checkout is already at tenant v24,
      so freeze columns land in v25, not the originally drafted v23.)
- [x] 2.3 `internal/store/session_freeze.go` (new): atomic freeze/unfreeze,
      idempotent current-state read, scope/actor/reason persistence, and the
      ledger event append in the same tenant transaction.
- [x] 2.4 `internal/kernel/kernel.go` + `internal/kernel/validate.go`: register
      `session.frozen` / `session.unfrozen` as system-scoped kinds; they MUST NOT
      enter model context and MUST NOT enqueue a run.
- [x] 2.5 `internal/store/session_freeze_test.go`: restart persistence, idempotent
      repeated freeze/unfreeze, actor/scope/reason round-trip, and no partial
      row/event on failure.
- [x] 2.6 `internal/harnessapi/audit.go` or the existing audit seam: write one
      audit row per freeze/unfreeze with actor, scope and reason (never message
      bodies); verify it is queryable through `GET /v1/audit/events`.

## 3. The single write guard

- [x] 3.1 `internal/sessionstate/guard.go` (new): one `RequireWritable` returning
      typed `ErrSessionNotFound` / `ErrSessionArchived` / `ErrSessionFrozen`;
      archived precedence; no HTTP or handler logic inside.
- [x] 3.2 `internal/httpapi/input_commit.go`: `requireWritableSession` and
      `CommitClientInput` delegate to `sessionstate`; map `ErrSessionFrozen` to
      409 `session_frozen` in `writeInputError`.
- [x] 3.3 `internal/httpapi/pending_inputs.go` (from `keel-message-cards`):
      `pendingInputTarget` uses the same guard for PATCH/DELETE inputs.
- [x] 3.4 `internal/harnessapi`: add one write-guard helper and route every write
      handler through it: `cancelSession`, `compactSession`,
      `putCheckpointPolicy`, `openDecision`, `answerDecision`,
      `executeSessionCommand`, `spawnSubagent`, `forkSubagent`,
      `resumeSubagent`, `cancelSubagent`, and `taskWriteTarget`.
- [x] 3.5 `internal/harnessapi/mcp_app_actions.go` + `mcp_app_context.go`:
      `authorizeMCPAppSession` applies the same guard for session-scoped
      `tools/call`, `ui/message`, `ui/open-link` and `ui/update-model-context`;
      reads and audit-only writes stay available.
- [x] 3.6 `internal/harnessapi/sessions.go` + `internal/harnessapi/api.go`:
      freeze/unfreeze handlers use `session.freeze` + owner, record the grant
      scope, and never pass through the content-write guard.
- [x] 3.7 `internal/httpapi/server.go` + `internal/harnessapi/*_test.go`: prove
      input/retry/run/events/cancel/compact/checkpoint/commands/decisions/
      tasks/subagents/external writes all return 409 `session_frozen` with no
      state change; archive/share/freeze/unfreeze remain reachable.

## 4. Projection and realtime

- [x] 4.1 `internal/harnessapi/sessions.go` + `sessions_pg.go` +
      `sessions_sqlite.go`: project `frozen`, `frozenAt`,
      `frozenByAccountId`, `frozenByDisplayName`, `freezeReason`; frozen sessions
      stay in the list, archived filtering is unchanged.
- [x] 4.2 `internal/httpapi/pending_inputs.go` (session view) and
      `internal/harnessapi/session_query*.go`: include the same freeze metadata
      in open/search/export projections without filtering frozen sessions.
- [x] 4.3 `internal/store/event_bus.go` + freeze commit path: publish
      `PublishSessionEvent` after commit on both backends so the existing
      `/v1/sessions/{id}/events/stream` delivers `session.frozen` /
      `session.unfrozen` cross-process.
- [x] 4.4 `internal/harnessapi/identity_events.go` call site: emit
      `IdentityEventSessions` after freeze/unfreeze so `/v1/identity/events`
      makes other clients re-read the list within seconds.
- [x] 4.5 `internal/httpapi/realtime_test.go` + `internal/harnessapi/*_test.go`:
      a second open client receives the freeze event and the list invalidation
      without reload; freeze events are not rendered as chat messages.

## 5. Run settlement and retained work

- [x] 5.1 `internal/agentloop/loop.go` + `internal/agent/worker.go`: freeze does
      not cancel the in-flight provider call; after its terminal result commits
      once, settle the run and stop further provider/tool steps while frozen.
- [x] 5.2 `internal/agentloop/*_test.go`: pending inputs and open approvals are
      not consumed, cancelled, expired or answered by freeze; unfreeze restores
      normal actionability without replay.
- [x] 5.3 `internal/harnessext` decision/approval paths: freeze does not fire
      timeout/cancel paths; answer/edit/withdraw attempts return
      `session_frozen`.

## 6. Client data and UI

- [x] 6.1 `web/src/data/contract.ts` + `web/src/data/store.ts`: parse freeze
      metadata and `session.frozen` / `session.unfrozen`; expose freeze/unfreeze
      actions and a frozen selector; flip state from realtime without reload.
- [x] 6.2 `web/src/screens/session-list.tsx`: frozen sessions stay visible with a
      read-only/lock affordance; archived sessions remain absent.
- [x] 6.3 `web/src/screens/conversation.tsx` + `web/src/screens/composer.tsx`:
      frozen success/empty variants hide the composer card input, keep history
      scrollable/copyable, render pending cards/approvals read-only, and show
      actor + reason; copy/export stay available.
- [x] 6.4 `web/src/embed`: reuse the same read-only rendering; `readOnly` and
      server-frozen state must not diverge, and approvals stay locked.
- [x] 6.5 `web/src/**/*.test.ts(x)`: cover loading/empty/error/
      permission-insufficient/success plus the frozen variant; 409
      `session_frozen` must not render the permission-insufficient state, and a
      lower-authority unfreeze 403 stays inline.
- [x] 6.6 `internal/producte2e` + `web/evidence`: capture before/after at
      390/1280, dark/light, for freeze, frozen read-only, denied write, unfreeze
      and the five states; generate the HTML report with the existing script.

## 7. Gates

- [x] 7.1 `gofmt -l .`, `go build ./...`, `go vet ./...`, and focused
      `go test -race` for `internal/sessionstate`, `internal/httpapi`,
      `internal/harnessapi`, `internal/store`, `internal/accessgate`,
      `internal/agentloop`.
- [x] 7.2 `cd web && nsh check` plus the conversation/composer/session-list
      suites; `pnpm exec openspec validate keel-session-freeze --strict`.
- [x] 7.3 Independent A/B/C review: no write path bypasses the guard, no
      read/export regression, no cross-tenant freeze, no forged actor/scope;
      P0/P1 = 0 before archive.