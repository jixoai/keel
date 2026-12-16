# Approvals and questions

An agent that cannot ask is an agent that guesses. The Harness therefore has a
first-class primitive — a **decision** — for everything that needs a human
answer: tool approvals, clarifying questions, choices between options.

The design rule is the same as everywhere else: the primitive lives in the
product layer, and the ledger's vocabulary does not grow. A decision is **not**
a kernel event kind (`internal/kernel/validate.go:46`); it is a durable row
projected onto the existing tasks bookkeeping table with an answer journal
(`internal/harnessext/doc.go`).

## 1. The primitive

```
open ──▶ (waiting) ──┬─▶ answered      (option and/or free text; the answer is final)
                     ├─▶ timed_out     (bounded; default 5m, max 24h)
                     └─▶ cancelled     (the session was cancelled)
```

- Statuses: `open`, `answered`, `timed_out`, `cancelled`
  (`internal/harnessext/decisions.go:34`).
- An answer is an option id, a free-text string, both when the decision
  declared `allowFreeText`, or a deliberate skip (`skip: true`, recorded as
  `skipped: true` with empty `optionId`/`text`). Approval-class decisions
  (kind `approval`, `approval.*`, `sandbox.guardian`) and server-owned action
  gates refuse skip with `ErrDecisionSkipNotAllowed` (HTTP 400); they use the
  deny option (`internal/harnessext/decisions.go:892`,
  `internal/harnessext/decisions.go:913`).
- A decision may carry `questions[]` (`questionId`, `prompt`, `options`,
  `allowFreeText`, `skipAllowed`). Each question of a multi-question decision
  locks independently; the decision stays `open` with `remaining` unanswered
  until every question has an answer (including skip), and only the last
  answer settles it to `answered` (`DecisionQuestion`,
  `internal/harnessext/decisions.go:87`).
- Timeouts are bounded per decision: `timeoutMs` on open, default 5 minutes,
  capped at 24 hours (`internal/harnessext/decisions.go:406`,
  `internal/harnessext/decisions.go:406`).
- Per session there is a bound on in-process bookkeeping (512 decisions); the
  durable rows themselves are unbounded but a session opening thousands of
  decisions is a bug (`internal/harnessext/decisions.go:412`).
- The primitive is **single-writer per session**: waiters, timeout timers and
  per-question locks live in this process, and the durable row exists for
  crash-restart recovery of the same process. A multi-replica deployment routes
  a session to one replica (PostgreSQL single primary + lease); concurrent
  answering of one decision from two replicas is out of scope (see the
  decisions (approvals and questions) operational constraints in
  `docs/RUNBOOK.md` and `docs/MATURITY.md`).
- An MCP elicitation (`mcp.elicitation`) that is skipped records
  `skipped: true`, and the server answers the MCP `input_required` round with
  `{"action":"cancel"}`: for elicitation a skip **is** a cancel, never an
  implicit accept.

## 2. Identity and idempotency

Two keys, both durable, both at different levels:

| Key | Scope | Meaning |
| --- | --- | --- |
| `requestId` (opener's key) | the question | opening twice with the same key returns the same decision (`DecisionIDFor`, `internal/harnessext/decisions.go:606`) |
| `decisionId` (deterministic UUID) | the answer | an answer is idempotent: the same answer replays as a no-op; a *different* answer is a conflict, never an overwrite |

Answer semantics, exactly as implemented
(`internal/harnessext/decisions.go:823`):

- same answer (including the same skip) replayed → returns the row with
  `duplicate: true` and no new journal/hook/stream fact;
- already answered/locked **differently** → `ErrDecisionConflict` (HTTP 409);
- already `timed_out`/`cancelled` → `ErrDecisionClosed` (HTTP 409);
- unknown option id, free text when not allowed, unknown/missing `questionId`,
  `skip` combined with an answer, or skip where it is not allowed
  (`ErrDecisionSkipNotAllowed`) → `ErrInvalidDecision` (HTTP 400).

For a multi-question decision, answering one question locks only that question:
other questions remain answerable, the decision remains `open`, and the
intermediate journal/stream entry is `question_answered`. A replay of the same
question answer is idempotent; a different answer is a 409 conflict. Durable
rows keep the per-question answers in the task document, so a restart or
`kill -9` resumes the same locked set on SQLite and PostgreSQL alike.

Because the decision id is deterministic, a client that resends an answer after
a network failure converges instead of forking the conversation.

## 3. The lifecycle of a question

```
run (model or tool policy wants a human decision)
  │  DecisionBroker.Open {requestId, kind, prompt, options, questions?, skipAllowed, timeoutMs}
  │    ├─ durable row saved (tasks bookkeeping)               decisions.go:746
  │    ├─ hook emitted: decision.opened                       hooks.go:25
  │    └─ timeout scheduled (bounded, cancellable)            decisions.go:749
  ▼
client sees the question
  │  GET  /v1/sessions/{id}/decisions            (list)
  │  GET  /v1/sessions/{id}/decisions/{decisionId}
  │  POST /v1/sessions/{id}/decisions/{decisionId}  {optionId?|text?|skip?|questionId?}
  │    └─ first answer wins; hook: decision.answered          decisions.go:925
  ▼
the waiter resumes
  │  DecisionBroker.Wait returns the terminal decision        decisions.go:932
  ▼
the run continues (or settles) — the answer is a fact again
```

Cancelling a session cancels its open decisions in one pass — `CancelSession`
(`internal/harnessext/decisions.go:1036`) — so a stopped run never leaves
questions that nobody can answer.

The broker is also the only place where the answer journal lives: rows carry
their own ordered events (`DecisionEvent`, `internal/harnessext/decisions.go:242`),
which is how an operator can reconstruct "asked at T1, answered at T2" without
touching the ledger.

## 4. Reaching the client

Decisions are exposed to clients in two equivalent ways:

1. **HTTP** — the `/v1/sessions/{id}/decisions` routes, mounted by the product
   API next to every other `/v1` route (`internal/harnessapi/api.go:628`). The
   wire type is the `Decision` document (id, kind, prompt, options, questions,
   answers, remaining, skipAllowed, recommendation, status, answer, timestamps).
2. **Projection** — the UI consumes `decision` events. A host either feeds them
   from the decisions API or synthesizes the same shape from a SSE-adjacent
   channel; the projection only knows the event shape, never the API
   (`docs/CHAT-SURFACE.md` §3).

The projection treats an unanswered decision as an **interrupt**: a run that
finishes with an open decision is not "done", and AG-UI clients receive
`RUN_FINISHED {outcome: {type: "interrupt", interrupts: [...]}}` with
`interrupt.id = decisionId` (`docs/CHAT-SURFACE.md` §7). The human answer then
opens a new run — the question never blocks a worker thread.

If the deployment has no decision broker wired, the routes answer 503 and
`GET /v1/capabilities` reports `"decisions": false`, so a client hides the
section instead of guessing (`internal/harnessapi/api.go:852`). The same
document advertises `decision.batchClarify` and `decision.skip`; a deployment
that does not declare them refuses `questions[]` and `skip` requests
(fail-closed), and clients hide those affordances rather than guessing.

## 5. What a decision is not

- **Not a kernel event.** The kernel never learns what an approval means; it
  only ever sees the next committed `user.message`/`assistant.message`
  (`internal/harnessext/doc.go`).
- **Not a hook.** Hooks observe; decisions ask and block. The hook bus carries
  `decision.opened`/`decision.answered` as *notifications* of the primitive
  (`internal/harnessext/hooks.go:25`), never as the mechanism itself.
- **Not a UI state.** The UI may render optimistically, but the durable row is
  the answer of record; a refresh re-reads it from the API.

## 6. Plugin-facing approvals (implemented)

The plugin standard adds two more consumers, and both are shipped on top of the
same primitive:

1. **Lifecycle writes.** `install`, `enable` and `update` are durable approvals,
   not defaults — installing a plugin means adopting code the operator did not
   write (`internal/harnessapi/plugin_approval.go:430`):

   ```
   POST /v1/plugins/install {"path": "..."}                       → 202 {"approvalRequired": true, "decision": …}
   POST /v1/plugin-approvals/{decisionId} {"optionId": "allow"}    (the human answers)
   POST /v1/plugins/install {"path": "...", "decisionId": "..."}   → 201 (or 409 refused)
   ```

   The decision id is derived from `(tenant, action, requestId-or-target)`, so
   a question opened for one action or one package cannot authorize another.
   Deny and timeout never reach the manager and are audited with result
   `refused`. Because plugin writes arrive from a settings page rather than
   from inside a chat turn, their decision rows live in a tenant-scoped session
   namespace instead of a run's session.

2. **Plugin UI requests.** A plugin page can open its own question through the
   bridge — `POST /v1/plugins/{id}/bridge/approve`, then the
   `/v1/plugins/{id}/bridge/approvals/{decisionId}` pair to read or answer
   (`internal/harnessapi/plugin_bridge.go:75`). The question is marked with a
   `plugin-bridge:` prefix so it is distinguishable from other questions, and
   the whole bridge requires the plugin to be enabled.

Neither path introduces a second question mechanism: both are the `Decision`
row, the answer journal and the bounded timeout described above
([Permissions](/harness/plugins/permissions), [Lifecycle](/harness/plugins/lifecycle)).
