# Proposal: keel-decision-sensitive

## Why

Issue #307: free-text decision prompts cannot be reliably masked. The decision
contract (`harnessext.Decision`, `OpenDecisionRequest`, `DecisionRow`, the
HTTP/SSE projection and `packages/chat-surface`'s `DecisionView`) carries only
`kind`, `prompt` and `allowFreeText`. The real kinds are `approval.prompt`
(`internal/harnessext/approve_plugin.go`) and `mcp.elicitation`
(`internal/mcphost/mrtr.go`); neither word means "password" or "secret", so a
client that regexes the kind is only pretending to mask. PR #301 removed that
fake masking and disclosed the limitation; this change supplies the missing
contract fact instead of guessing.

## What changes

### 1. A server-provided boolean, default false

`harnessext.OpenDecisionRequest`, `Decision`, and `DecisionRow` gain
`Sensitive bool` (wire field `sensitive`). `decisionDoc` (the task row's Input
document) persists it, so a restart and every read path see the same fact. The
default is false everywhere: an opener that does not declare it gets a plain
decision.

The HTTP opener (`POST /v1/sessions/{id}/decisions`) accepts `sensitive`, and
`Decision`'s own JSON tags carry it through list/get/open, the deadline
response and the decision stream. The stream frame also repeats it top-level
next to `allowFreeText`. There is no database migration: the field lives in the
existing task-document JSON.

### 2. Sources that may declare it

- `approve` (`internal/harnessext/approve_plugin.go`, schema in
  `internal/toolsurface/approve.go`) accepts an optional `sensitive: true`. It
  sets the marker on the decision it opens; it does not change the mode or
  `allowFreeText` semantics.
- MCP elicitation (`internal/mcphost/mrtr.go`) derives the marker ONLY from the
  projected free-text property's schema: `format: "password"` or
  `writeOnly: true`. Kind, property name and prompt text are never consulted.
  A schema that does not declare one of those stays plain.

`Open` includes the marker in the question's identity: re-opening the same
`requestId` with a different `sensitive` value is a conflict, like a changed
kind or prompt.

### 3. Client masking driven only by the marker

`packages/chat-surface` adds `sensitive?: boolean` to `DecisionView` and
`ParsedDecision`, projects it on the open row (true only; absent means false),
and `web/src/data/http.ts` / `web/src/data/store.ts` carry it from the HTTP row
and the SSE frame into the same projection.

`web/src/screens/messages.tsx`'s `ApprovalCard` renders a masked input (the kit
`Input`'s native `masked` field) with an accessible show/hide toggle when and
only when `sensitive === true`. The typed value is never rendered as text: the
answered chip omits a sensitive answer body, and no notice, log or storage write
includes it. A missing or false marker keeps today's plain input, and no code
path infers sensitivity from `kind` or prompt words.

## Non-goals

- No change to `allowFreeText`: a sensitive decision still declares whether it
  accepts free text exactly as before.
- No encryption or redaction of the durable answer: the approving model must
  receive the answer text, and the audit row is the record of what was asked
  and answered. The change is about the input surface, not storage crypto.
- No compatibility shims for old shapes or dialects (alpha stage): the wire
  field is additive and omitted means false.
- No change to decision pause/resume/deadline, idempotent answers, or the
  existing stream cursor semantics.

## Tests and evidence

- SQLite and PostgreSQL: a sensitive prompt survives a broker restart through
  the task-document round-trip; a default open stays false.
- HTTP: open/get/list carry the marker; the default is false.
- SSE: snapshot and `decision.*` frames carry the marker top-level and in the
  embedded decision.
- TUI: a `sensitive: true` decision renders a masked input with a show/hide
  toggle; the value never appears in the rendered text; a `sensitive: false`
  decision whose kind contains `password` renders plain and offers no toggle.
  The masking assertion reads the TUI screenshot cell dump (bullets vs the
  value), not `texts()`, which excludes input values.
- Browser password field: **UNCOVERED**. `nsh test --target web` is blocked by
  the nsh-testing 0.9.0 defect documented in `web/README.md`, so the TUI
  screenshot is the desktop-style evidence and the browser field remains
  unverified until the upstream fix. This gap is named here and in the spec,
  never counted as a pass.
- Unit: `approve`'s `sensitive` argument lands on the opened decision; MCP
  elicitation derives it only from `format: password` / `writeOnly: true` and
  not from property names; chat-surface projection carries it.

## Owner acceptance

A model calls `approve` with `sensitive: true` (or an MCP server declares
`format: "password"`): the TUI card asks for the value in a masked field
with a show/hide toggle, submitting records the durable decision, and the
answered card never echoes the value. The browser password field is UNCOVERED
until `nsh test --target web` is unblocked (nsh-testing 0.9.0 defect). A
decision without the marker looks and behaves exactly as before, even if its
kind says "password".
