# agent-lifecycle-events

## Purpose

Durable, replayable tool and team/A2A lifecycle facts that let a live grid
animate start/progress/result and captain↔member edges without polling or
inferring them from unrelated messages.

## ADDED Requirements

### Requirement: Tool start is a durable ledger fact

One model tool invocation MUST commit exactly one `tool.started` event
(owner-scoped, `toolCallId` idempotency in its own space) before the tool
prepares or executes. Its payload MUST carry `toolCallId`, `toolName`,
`startedAt`, `argsSha256` (a digest; raw arguments MUST NOT be copied) and,
when the worker supplies it, `attemptId` (the run id). An aggregate MCP call
MUST also carry `server` and `tool` when it names them.

The start commit is synchronous: a failed commit MUST abort that invocation
with an error result rather than execute an unrecorded tool. A recovery replay
of the same call MUST dedupe to the existing start row. The transcript decoder
MUST ignore `tool.started`, so it never enters model context.

`tool.result` keeps its current shape and remains the completion fact; the
two events share `toolCallId`.

#### Scenario: started then result
- **WHEN** a model calls one tool
- **THEN** the ledger contains one `tool.started` followed by one
  `tool.result` with the same `toolCallId`
- **AND** a crash between them leaves the start row for the successor to pair
- **AND** the start payload carries `argsSha256`, not the arguments

#### Scenario: reconnect after the start
- **WHEN** a client reconnects after `tool.started` committed
- **THEN** replay shows the start and the eventual result, so the client can
  prove the call ever started

#### Scenario: progress never grows the ledger
- **WHEN** an MCP server emits N progress notifications for one call
- **THEN** the ledger still has one start and one result
- **AND** progress appears only as id-less transient frames

### Requirement: Tool progress is an explicit transient frame

An MCP `notifications/progress` (and equivalent plugin callback) MUST produce
an id-less SSE frame `event: tool.progress` with
`{"toolCallId","progress","total","message","at"}` (`at` in epoch ms). The
existing `event: partial` frame MUST remain unchanged and precede the additive
`tool.progress` frame for the same notification. Neither frame moves a client
cursor, is replayed, or may block the producer under backpressure.

#### Scenario: progress frame shape
- **WHEN** a server reports progress 3 of 4
- **THEN** the stream carries the historical `partial` frame unchanged and a
  `tool.progress` frame with the same `toolCallId`, counters and message

### Requirement: Team and A2A edges are durable parent/child facts

The ledger MUST carry three system-scoped bookkeeping facts that never enter
model context:

1. `team.started` in the captain session when a team session starts, carrying
   `teamId`, `teamRevision`, `teamHash`, `captainSessionId`, `captainBotId`,
   `missionSha256` (digest only) and `at`. It is keyed by the start requestId,
   so a replayed start dedupes.
2. `agent.dispatch` in the parent session after a spawn/fork child input is
   durable, carrying `parentSessionId`, `childSessionId`, `depth`, `modeId`,
   `at`, the optional `teamId`, a `taskSha256` digest and the model
   `toolCallId` when the dispatch came from the `agent` tool. A refused spawn
   MUST write no dispatch.
3. `agent.message` in the sender (child) session when a terminal child result
   is delivered to the parent, carrying `fromSessionId`, `toSessionId`,
   `direction:"response"`, `at`, the optional `teamId` and `toolCallId`.
   It MUST NOT duplicate the child's first `user.message`, which remains the
   delivery truth.

The reply/dispatch facts are observability edges: a failure to commit one MUST
be logged and MUST NOT turn an already durable spawn/delivery into an error.

#### Scenario: team start plus three spawns
- **WHEN** a captain session starts a team and dispatches three members
- **THEN** the captain ledger has one `team.started` and three
  `agent.dispatch` rows whose `toolCallId`s match the captain's tool blocks
- **AND** replay from seq 0 shows the same edges

#### Scenario: refused spawn writes no edge
- **WHEN** a spawn is refused (depth/width/permission) before the child input
  commits
- **THEN** the parent ledger has no `agent.dispatch` row

#### Scenario: reply edge
- **WHEN** a child result is delivered to its parent
- **THEN** the child ledger has one `agent.message` with
  `direction:"response"` naming the parent
- **AND** the child `user.message` content is not duplicated
