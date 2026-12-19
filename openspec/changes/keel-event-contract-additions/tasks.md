# Tasks: keel-event-contract-additions

## 1. Tenant-wide multiplexed stream (#523)

- [x] 1.1 Register `GET /v1/events/stream` and declare it in the access matrix
      (`session.read` held key; per-session relation checks in the handler).
- [x] 1.2 Parse the `sessions` list (comma/repeated, de-duplicated, ≤64) and the
      opaque base64url cursor map; omitted `after` is live-only.
- [x] 1.3 Authorize/validate every named session before writing headers (404 for
      a foreign or missing session, 400 for a malformed session/cursor).
- [x] 1.4 Fan out per-session readers into one bounded connection queue; emit
      `event: flow` frames with `id: base64url({sessionId,seq})` and
      `event: lag {sessionId,fromSeq,toSeq}` on overflow.
- [x] 1.5 Forward `?partials=1` frames id-less with `sessionId` added.
- [x] 1.6 Tests: 50 sessions / one connection, cursor replay, live delivery,
      404/400 boundary, deterministic lag announcement, per-session ordering.

## 2. Tool lifecycle (#524)

- [x] 2.1 Register `tool.started` as an owner-scoped kind keyed by a distinct
      `toolStartedId` space; validate `toolCallId`/`toolName`.
- [x] 2.2 Commit `tool.started` synchronously before prepare/execute (sequential
      and parallel batches); a commit failure aborts the call.
- [x] 2.3 Payload: toolCallId, toolName, attemptId (worker run id), startedAt,
      argsSha256 (digest only), and MCP server/tool when the aggregate call
      names them.
- [x] 2.4 Emit the additive `event: tool.progress` frame beside the unchanged
      `partial` frame (id-less, correlation key + ms clock).
- [x] 2.5 Tests: started → result correlation and ordering, no raw arguments,
      transcript decoder ignores started, progress frame shape, existing
      `partial` frame preserved.

## 3. Team / A2A edges (#525)

- [x] 3.1 Register `team.started`, `agent.dispatch`, `agent.message` on the
      system lane with distinct idempotency spaces.
- [x] 3.2 `team.started` is written by the one turn-append seam after the
      captain input commits, keyed by the start requestId (team revision/hash,
      captain ids, mission digest).
- [x] 3.3 `agent.dispatch` is written after a child input commits (spawn and
      fork), keyed by child session, carrying depth/mode/toolCallId/task digest
      and the optional team id from the run scope.
- [x] 3.4 `agent.message` is written in the child session when a terminal result
      is delivered to the parent, keyed by parent, `direction: response`.
- [x] 3.5 Tests: one team.started + three dispatch rows with matching
      toolCallIds, three child reply edges, replay from seq 0, and a refused
      spawn writes no dispatch.

## 4. Verification and docs

- [x] 4.1 `go test ./internal/kernel ./internal/agenttool ./internal/agent
      ./internal/harnessext ./internal/harnessapi ./internal/accessgate
      ./internal/httpapi`.
- [x] 4.2 Update `docs/KERNEL.md` (kind table) and `docs/HARNESS.md` (routes).
- [x] 4.3 `openspec validate keel-event-contract-additions --strict` and
      `go build ./...`.
- [ ] 4.4 Run the release gates after review (`pnpm`/CI gates as applicable).
