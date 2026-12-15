# Proposal: keel-project-board-embedding

## Why

`keel-work-ia` left Project × Board as task E (二阶段). The Owner model is
explicit: Board is a keel-board tenant channel path; Project only records a
channel path/prefix mapping, and `boards.project_id` does not exist (#195
correction). The full model therefore needs a new persisted relation
(`project_board_channels`), which is a v27 schema change and is **not**
implemented here.

This slice delivers the smallest truthful embedding that can exist before that
relation: Project surfaces the Board work of its own Bots, and Board can filter
by Project and link back. Both sides use only the existing models:

- Project: `project_members` and `project_sessions` (with the session's Bot).
- Board: `GET /v1/board/actors` (a Bot actor's `handle` is the Bot ID) and
  `GET /v1/board/tasks` (a task's `owner`/`by`/`for` are actor IDs).
- Identity: the board actor derivation already lives in
  `internal/boardintegration` (`BotActorID`), so no second actor model is
  invented.

No new public API route or field is added. No schema migration, no board sync
switch change, no identity/decision change.

## What Changes

1. **Project page — Board work section (read-only).** Inside an expanded
   Project, render the Board work authored by that Project's Bots: explicit
   members plus the Bots of the Project's linked Sessions. Attribution is the
   existing task facts (`by` / `owner` / `for`), resolved through the Board
   actor list by `handle == botId`. The section groups by channel, lists
   tasks/threads, opens `/board/<taskId>`, and links to the Board queue with
   `?project=<id>`.
2. **Board — Project filter and link-back.** The filter bar gains a Project
   select (only when both `board.read` and `project.read` hold and the Work API
   is present). Selecting a Project narrows the loaded queue to tasks whose
   `by` / `owner` / `for` is one of the Project's Bot actors. The active filter
   renders as a chip; a `返回项目` action switches to Work → Projects → that
   Project. The URL carries `project=<id>`, so task threads and back
   navigation preserve the filter.
3. **Five states and permissions.**
   - Project section: loading / empty / error / permission / success; hidden
     when the board module is unavailable.
   - Board filter: resolving / empty / error / permission / success.
   - Both surfaces require `project.read` + `board.read`; a denial renders a
     permission face instead of an unfiltered queue.
4. **Honest read-only semantics.** The derived relation is labelled as
   "Project member Bots' Board work", not "the Project owns these Boards".
   The Board queue is paged; the filter applies to the loaded window, and the
   empty copy says so instead of claiming there is no work.
5. **Live updates.** The Project section and the Board filter share the existing
   board data layer (`boardStore`), so the Board SSE stream is the single live
   channel; no polling and no second stream.

## Proposed follow-up (not implemented here)

A v27 change should add the explicit relation the design names:

```sql
CREATE TABLE project_board_channels (
    tenant_id    uuid NOT NULL,
    project_id   uuid NOT NULL,
    channel_path text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, project_id, channel_path)
);
```

- Reads: a Project's channels by `project_id`, including prefix matches.
- Writes: `project.manage` + `board.manage`; duplicate/invalid path errors.
- Project archive/delete never deletes a channel or its Board rows.
- Per-Bot/team Board grants remain a separate subscription/permission layer
  (the current relation subjects are `account | group | team_bot`, not Bot).

Until that lands this embedding is deliberately read-only and derived; no
migration flap or dual-write shim is introduced.

## Non-goals

- No `boards.project_id`, no Board row inside the Project tree.
- No per-Bot Board grant or distribution flow.
- No new backend endpoint, projection or schema version.
- No change to the board sync switch endpoint, identity/decision code,
  sandbox files, settings files or `web/kit/**`.

## Risks

- The derivation is authorship-based: a Bot's Board work in an unrelated
  channel appears under every Project that includes the Bot. The copy says so;
  the explicit relation is the follow-up fix.
- The actor list is bounded by the channels the caller can read; a Project Bot
  with no visible Board content simply maps to no actor and no rows.
- The queue filter is client-side; older matching tasks may lie beyond the
  loaded page, so the empty state offers load-more and the Board link.
