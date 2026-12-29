# Proposal: keel-owner-list-sessions

> Refs `jixoai/keel#716`. Baseline `origin/main` @ `5a416cc54`.
> Branch `feat/owner-list-sessions`, worktree `/private/tmp/keel-716-tools`.

## Why

The Owner Bot cannot answer "how many sessions does bot X have": the builtin
surface is constant 11, `agent list` only lists the current session's
sub-agents, `tasks list` defaults to the current session, and the `owner` tool's
closed action set had no session enumeration entry. Issue #716 records the
OwnerBot transcript and the read-only diagnosis of the same finding.

A session enumeration must not widen what a caller can see: list endpoints
MUST go through the relation-based visibility filter (`session.read` over
`resource_relations`), never scope. An `owner` action is the right home because
it keeps the builtin tool surface at 11 and the action set closed.

## What Changes

- Add a tenth/eleventh closed `owner` action `list_sessions`
  `{botId?, limit?, includeArchived?}`: read-only, returns the caller-visible
  sessions (newest updatedAt first), projected from the session row + first
  user.message title, optionally filtered by bot handle. `includeArchived`
  defaults to false. `limit` is bounded (default 50, max 200) and the result
  marks `truncated` when the bounded window cuts rows.
- Permission: action `list_sessions` maps to `session.read` in the permission
  registry. The backend additionally filters every candidate id through
  `access.Visible(KeySessionRead, "session", ids)`. A caller that lacks
  `session.read` gets a typed `permission_denied`; a caller holding the key but
  no relation on any matching candidate also gets a typed `permission_denied`
  (`missing_relation`), never an empty list, and no invisible session id or
  title is emitted.
- Store: a bounded tenant-scoped `ListSessionBriefs` projection (both
  PostgreSQL and SQLite through the existing project dialect seam).
- Specs: sync the `owner` closed action list (adding `configure_cu` and
  `list_sessions`) and the session visibility requirement in
  `identity-access`; note `list_sessions` in the `tool-surface` owner boundary
  requirement while keeping the builtin count at 11.
- Tests: store projection (bot filter, archive, limit, cross-tenant); owner
  tool action table/schema/description/permission; relation-refusal and
  missing-key refusal; limit bound/truncation; negative control reverting the
  visibility filter.

## Impact

- Code: `internal/store/session_list.go`,
  `internal/toolsurface/{surface,owner,permissions}.go`,
  `cmd/keel/{owner_tool,owner_feedback}.go`.
- No new builtin tool; the permission catalog gains one `(owner, list_sessions)`
  row mapped to the existing `session.read` key.
- No HTTP route, protocol, or client change.
