# Tasks: keel-project-board-embedding

## A. Data and contract

- [x] A.1 Read #228/#195, `design/work-ia/DESIGN.md` §5.4 and the existing
      Project/Board models; confirm there is no `boards.project_id`, no
      Project↔channel relation and no new dependency graph to add.
- [x] A.2 Define the read-only derivation: Project Bots (explicit members plus
      linked-session Bots) → Board actors by `handle == botId`; task
      attribution by `by` / `owner` / `for`.
- [x] A.3 Add `web/src/data/project-board.ts` pure helpers:
      `projectWorkBotIds`, `projectBoardActorIds`, `projectTaskMatches`,
      `projectBoardWorkOf`.
- [x] A.4 Extend `BoardQuery` with `project` (URL round-trip) and the queue's
      filter predicate with a project actor set; keep the server query
      unchanged.

## B. Project surface

- [x] B.1 Project → expanded row renders a Board work section (read-only):
      linked channels, task/thread rows, `在 Board 中查看` link.
- [x] B.2 Five states: loading / empty / error / permission / success; hidden
      when the board deployment capability is off (`can("board")`).
- [x] B.3 Requires `project.read` + `board.read`; a missing `board.read` shows
      the permission face, not an empty list.
- [x] B.4 Uses the existing board data layer and SSE; no polling, no manual
      refresh-only path.
- [x] B.5 i18n keys only (zh-CN + en), kit/shadcn components and tokens; 390
      and 1280 layouts without horizontal overflow.

## C. Board surface

- [x] C.1 Project select in the filter bar (and the mobile filter sheet) when
      `project.read` + `board.read` hold; options come from the Work API.
- [x] C.2 Filter tasks by the Project's Bot actors; active chip and
      `返回项目` link-back; `project=<id>` in the URL survives task open/back.
- [x] C.3 Permission / resolving / not-found / error / empty states; the empty
      copy distinguishes "no project work in the loaded window" from "no work".
- [x] C.4 Preserve #197 P1 behavior: five primary tabs + five sub-chips, quiet
      403, sync switch, read/write copy.

## D. Tests

- [x] D.1 `web/src/data/project-board.test.ts`: actor mapping, attribution,
      grouping, empty set.
- [x] D.2 `web/src/data/board.test.ts`: project filter matches `by`/`owner`/
      `for`, rejects other actors, round-trips the URL.
- [x] D.3 Board TUI: project filter success, empty, permission, error; link back
      to Projects; task open keeps the filter.
- [x] D.4 Work TUI: project section success, empty, permission; `在 Board 中查看`
      opens `/board?project=…`.
- [x] D.5 Mutation checks: force the project predicate to `true` and remove the
      `project.read`/`board.read` gate; the targeted tests must fail.

## E. Evidence and gates

- [x] E.1 Script-generated 1280/390 × dark/light screenshots for the Project
      section and the Board project filter, with an HTML index.
- [x] E.2 `nsh check`, focused TUI/web tests, shard check, kit lints, Go tests
      (no backend change: `go test ./...` for the touched packages is the
      regression proof).
- [x] E.3 OpenSpec validate --strict; PR with `Refs #228`, independent A/B/C
      review explicitly not claimed.
