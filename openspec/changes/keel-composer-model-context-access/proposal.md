# Proposal: keel-composer-model-context-access (#745)

> Owner 2026-12-29（issue #745 原文）：「模型的切换不应该在顶部，而应该在对话框内。
> 还有会话的上下文容量也要提供在对话框内，还有访问的模式：就是智能体和人类要进行确认，
> 是要走完全访问还是走自动还是走询问。」

Baseline `origin/main` `ba7283af6`; branch `task/owner-745-composer`.

## Why

Three composer-dock gaps on main:

- **Model switching sits in the top header.** `web/App.tsx:355-370`
  `WorkspaceHeaderActions` mounts `SessionModelChip` in NativeShell's
  `headerActions` slot, and the single-column 390 layout renders it icon-only.
  The composer dock (the "对话框" Owner names) has no model entry.
- **Context capacity is absent from the composer.** `SessionStatusPane`
  (`web/src/screens/session-status-pane.tsx:181-194,552-557`) only sums
  `tokensIn/tokensOut` per run; nothing shows the session's used/window/remaining
  context, and `ModelView.properties.contextWindow` / `ModelCatalogFacts`
  exist but are never joined to real usage.
- **No per-session access mode.** Tool approvals are per-decision
  (`internal/harnessext` decision broker; `approve` tool), the MCP destructive
  gate (`cmd/keel/mcp_approval.go`), the sandbox guardian and the session bash
  host-exec guardian (`internal/hostexecguardian`, `#621`). There is no
  session-level mode choosing between 完全访问 / 自动 / 询问, so the agent has no
  way to tell "ask every time", "auto-approve non-destructive actions", or
  "full access".

## What changes

### 1. Model entry moves into the composer dock

- `WorkspaceHeaderActions` no longer renders `SessionModelChip`; the header
  keeps share and the right-pane toggle only. The single-column subtitle keeps
  the quiet model line (`shellSubtitle`), so the model name stays readable on
  390 without the header chip.
- The composer dock gains a model control
  (`composer-model-chip`) built on the kit `Button`
  (icon + readable name on pointer layouts, icon/truncated both) that calls the
  existing `openModelPicker()` and therefore reuses `SessionModelPicker`'s
  dialog and `model-picker` machine unchanged. The command palette entry
  (`web/src/screens/command-palette.tsx:105-107`) stays.

### 2. Context capacity in the composer dock

- A truthful `context-usage` indicator: **used** = the latest assistant turn's
  context size (`run.finished` `context.tokens`, falling back to the latest
  completed `assistant.message` `usage` context tokens: input + output + cache
  read + cache write, the same sum the server writes into `run.finished`
  `context.tokens` and the compaction calculator uses), **window**
  = the open session's effective model `properties.contextWindow` (session
  selection else tenant selection, resolved through `store.models()`).
- Shows `已用 / 上限 / 剩余` plus a compact percentage meter (kit `Progress`);
  when either fact is unknown (no run yet, or the model declares no window) it
  renders an honest `—` with an accessible explanation — never a fake number.
- The server already emits `context.tokens` / `context.messages` in the
  `run.finished` summary (`internal/agent/runner.go:553-646,1574,1714`); the
  chat-surface projection (`packages/chat-surface`) MUST carry `contextTokens`
  through `parseRunFinished` → `TurnView.runSummary` (additive, optional) so the
  client reads it without inventing it.
- `SessionStatusPane` keeps its summed usage fact; it is not replaced.

### 3. Access mode (完全访问 / 自动 / 询问) — real server contract

New per-session field `accessMode` on the SQLite tenant session row:
`ask` (default) | `auto` | `full`.

- **Persistence**: `sessions.access_mode` (`text NOT NULL DEFAULT 'ask'`, CHECK
  in `ask|auto|full`); SQLite tenant migration v35
  (`internal/store/sqliteadapter/schema_v35.go`); SQLite is the only engine
  (#749), so there is no PostgreSQL DDL.
  Sub-agent/fork children inherit the parent's mode in the same INSERT as the
  child row (`CreateSessionLikeParent`, `CreateSpawnedSession`).
- **API**:
  - `GET /v1/sessions/{id}` (`internal/httpapi/pending_inputs.go`) returns
    `accessMode` alongside `pendingInputs`.
  - `PATCH /v1/sessions/{id}/access-mode` (`{"accessMode": "ask"|"auto"|"full"}`)
    — new route in the accessgate matrix (`session.write`, session resource,
    declared as a session metadata action like freeze/unfreeze so a frozen
    session does not flip its approval policy; audited to `auth_events` as
    `session.access_mode`), returns `{"sessionId", "accessMode", "changed"}`.
    The write is **human-only**: a bot or service key is refused 403
    `machine_principal_forbidden` even when it holds `session.write`, an
    anonymous caller answers 401, and an unwired authorization surface answers
    503 `access_unwired`. The audit write is fail-closed: when it fails the
    mode change is rolled back and the request answers 500 `audit_failed`.
  - Unknown values are a 400 `invalid_access_mode`; a missing or foreign
    session is a 403 at the gate (no existence leak).
- **Enforcement** (one gate, no fake control):
  - `internal/hostexecguardian.Transport.Decide` (session bash guardian rules)
    reads the mode of the **authority (parent) session** the decision would be
    opened on: `full` auto-allows with `DecidedBy="session:access_mode:full"`
    (the command still respects `deny` rules and hard policy denies, which are
    evaluated before the guardian is ever consulted); `auto` keeps the human
    decision for guardian rules that protect destructive/host actions — only
    non-destructive guardian requests (file `read`/`stat`/`lstat`/`readlink`/
    `readdir`, i.e. `!isWriteAction`) auto-allow; `ask` (default) asks a human
    for every guardian decision exactly as today.
  - `cmd/keel/mcp_approval.go` destructive MCP gate: the MCP approval gate
    consults the session's mode — `full` approves
    without a human question, `auto` keeps asking (the tool is destructive by
    definition), `ask` asks. Non-destructive MCP tools never asked before and
    still do not.
  - The `approve` tool's own questions (the agent explicitly asking a human)
    are never auto-answered: `full`/`auto` do not answer the agent's own
    `approve` calls; that is the agent asking, not a policy confirmation.
  - Every auto-allow is recorded as a completed allow provenance row
    (`approval.Service.RecordAutoAllow`: `Status=answered`, `OptionID=allow`,
    `Actor="access_mode"`, `Channel="mode"`, no open decision row) and is
    listed by `GET /v1/sessions/{id}/approvals` with `autoAllowed:true`
    (and readable singly by decision id), so "who let this through" stays
    answerable through the product API. The auto-allow is fail-closed: a
    missing provenance seam or write error refuses the action instead of
    allowing it unaudited.
- **Default `ask`** preserves today's behaviour byte-for-byte for every
  existing session (the migration backfills `ask`).

### 4. Composer dock access-mode control

- A kit `DropdownMenu` (trigger `composer-access-mode`, items
  `composer-access-mode-full|auto|ask`) with three
  options whose labels are exactly Owner's words: 完全访问 / 自动 / 询问 (en:
  Full access / Auto / Ask), each with an accessible description; `testID`s
  `composer-access-mode`, `composer-access-mode-full|auto|ask`.
- The control reads `store.sessionAccessMode()` (loaded with the session view),
  dispatches `PATCH /v1/sessions/{id}/access-mode`, and reflects the server's
  answer; a failed write keeps the previous value and shows the server message
  (no optimistic claim). While loading it renders a disabled loading face, and
  when the transport has no route (fixture/older server) it renders the honest
  "deployment does not support access mode" disabled state — never a fake
  switch.
- A new pure Weight machine `workspace-chat.composer-access-mode` (and a
  `composer-context` one for capacity) drives the states; the existing
  `workspace-chat.composer` machine keeps delivery modes.

## Capabilities

### New Capabilities

- `composer-dock-controls`: composer-dock model entry, context capacity
  readout, access-mode control and their honest five-state contracts.

### Modified Capabilities

- `client-shell`: header no longer carries the model chip; composer dock does.
- `approval`: session `accessMode` (ask/auto/full) and its enforcement at the
  guardian + destructive MCP gates.
- `harness-core` / `shell-host-exec`: session access-mode read/write,
  persistence, inheritance and audit.
- `chat-surface`: `runSummary.contextTokens` additive field.

## Impact

- Go: `internal/store` (schema, session access mode read/write, inheritance),
  `internal/httpapi` (session view + PATCH route), `internal/accessgate`
  (matrix row + metadata classification), `internal/hostexecguardian`,
  `cmd/keel/mcp_approval.go`, `cmd/keel/serve.go` (wiring).
- Web: `web/App.tsx`, `web/src/weights/workspace-chat/*` (composer weight,
  runtime, manifest, new machines), `web/src/data/*` (contract, store, http,
  fixture), `web/locales/*.json`.
- Chat-surface: `packages/chat-surface/src/types.ts` (+ `events.ts`,
  `projection.ts`) additive `runSummary.contextTokens`.

## Non-goals

- No per-turn access mode; the mode is per session and read at the moment each
  confirmation is decided (a mid-session change applies to the next decision).
- No change to `shell.host_exec` policy documents (`#621`), sandbox guardian
  identity rules, or the decision broker protocol.
- No auto-answer of the agent's own `approve` questions.
- No change to `SessionStatusPane`'s summed usage readout.
- No rework of the command palette's model entry.
