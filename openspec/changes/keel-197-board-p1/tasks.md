# Tasks — keel-197-board-p1

- [x] Rebuild the queue state tabs as five primary tabs plus five open-state
      sub-chips; keep the `state` query/deep links and keyboard semantics.
- [x] Make sync/automation `board.manage` 403 quiet (permission card only).
- [x] Give the new-task sheet a 480px desktop width and a 390 full-screen
      phone face; keep the kit default for other sheet callers.
- [x] Align every state tone/icon pair with DESIGN §3.3 and pin the pairs in a
      data-layer test.
- [x] Add the authenticated, idempotent tenant sync switch mutation
      (`board.manage`, SQLite + PostgreSQL) and the UI switch with
      confirmation and rollback.
- [x] Split read-failure copy from write-uncertainty copy and move the new
      strings into locale keys.
- [x] Update/add focused TUI, web, data and Go tests; run `nsh check`,
      shard check, kit lints and Go tests.
- [x] Capture 1280/390 × dark/light evidence for all six items from a packaged
      harness build; generate the HTML report with package SHA-256 and source
      head; UNCOVERED=0.
- [x] Commit with the bot alias, push and open the PR (no merge).
- [x] Add `specs/agent-board` and `specs/agent-board-sync` MODIFIED deltas:
      status read and switch answer while sync is off; every other sync/source
      route stays 404; the switch requires `board.manage`, is strict and
      idempotent.
- [x] Invalidate the tenant flag cache on both switch success paths (changed
      and no-op) and cover the no-op-after-admin-PUT cache case.
- [x] Update `docs/RUNBOOK.md` for the status/switch exceptions and the
      no-restart enable path.
- [x] Pin the `[`/`]` primary-tab and `1`–`5` sub-chip keyboard bindings.
- [x] Record the tenant-document read-modify-write/CAS residual explicitly in
      the proposal (no CAS exists on `SetTenantConfig`).
- [x] Rebase on latest main, rerun focused tests + `nsh check` + kit lints +
      shard check + `openspec validate --strict`, push, report the new head.
