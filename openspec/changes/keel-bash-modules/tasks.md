# Tasks: keel-bash-modules

> Design-only change (Owner direction 2026-12-15; refs #228, #159). A task is checked only
> when its evidence exists in the tree and the gates named on it were run. Unchecked tasks
> are not implemented and must not be claimed in a PR, a status report or a demo.

## 0. Contract freeze (this change)

- [x] 0.1 Freeze the command grammar, JSON/human output, exit codes, idempotency and
      permission keys in `proposal.md`.
      Evidence: this file's sibling `proposal.md` §§2–8.
- [x] 0.2 Audit today's surfaces and record gaps with `file:line`.
      Evidence: `proposal.md` "Top risks / gaps".
- [x] 0.3 Record the two-host design (operator HTTP client; in-process `keel` command) and
      the no-duplicate-transport rule.
      Evidence: `proposal.md` §§1, 7, 9.
- [ ] 0.4 Spec delta for `bash-modules`, `tool-surface`, `sandbox`, `work-navigation`,
      `agent-board` and `identity-access`, written with slice 1a.
      Evidence: `openspec/changes/keel-bash-modules/specs/*/spec.md`,
      `openspec validate keel-bash-modules --strict`.
      **Partial.** `bash-modules`, `sandbox`, `tool-surface`, `work-navigation` and
      `agent-board` deltas are present and validate strictly with slice 1a. The
      `identity-access` delta lands with the slice that implements it (5), so this task
      stays open.

## 1. Slice 1a — read-only operator CLI (recommended first implementation)

### A. Dispatcher and envelope

- [x] A.1 `internal/modulecli`: closed command table
      `{sandbox, project, board} × {read verbs}`; unknown verb is a usage error (exit 2);
      no dynamic lookup, no plugin registry.
      **Slice 1a subset:** the table is closed over `sandbox × {list, show}` from the
      first PR; C/D added the `project × {list, show, member, session}` and
      `board × {status, channels, tasks, task, messages}` rows. Later-slice verbs
      (`project tasks`, `board post`, `board task create`, `board batch`, …) are absent
      (not stubbed).
      Evidence: `internal/modulecli/modulecli.go`, `TestDispatchGrammarIsClosed`.
- [x] A.2 Envelope: one JSON document on stdout for success; one
      `{"error":{code,message,requiredKey,reason,fields,retryable}}` document on stderr for
      failure; stdout empty on failure. Human mode tables/key-values; no color when not a
      TTY or `NO_COLOR` is set.
      Evidence: `internal/modulecli/envelope.go`, `TestSuccessGoldens`,
      `TestFailureEnvelopes` (no color code is emitted at all).
- [x] A.3 Exit mapping: 0/1/2/3 for every command; 125/126/127 are reserved for
      `sandbox run` in slice 3 and MUST NOT leak into other verbs.
      Evidence: `internal/modulecli/envelope.go` `normalizeFailure`,
      `TestExitMapping` (a handler returning 126 is normalized to 1).
- [x] A.4 `--ids` / `--addresses` selectors for list commands; mutually exclusive with
      `--json`; one token per line, no header.
      Evidence: `internal/modulecli/sandbox.go`, `TestSelectors`,
      `TestDispatchMalformedArguments`.
- [x] A.5 Tests: grammar table, unknown verb, malformed args, envelope golden files,
      exit mapping, selector exclusivity.
      Evidence: `internal/modulecli/modulecli_test.go`,
      `internal/modulecli/testdata/sandbox_{list,show}.{json,txt}`.

### B. Sandbox reads

- [x] B.0 Row visibility: a store query (not a post-read handler filter) returns only rows
      the caller can see: `sandbox.manage` + `sandbox.read`, owner, Bot grant, project
      grant or session selection. `show` of an invisible address is `404 sandbox_not_found`
      and does not confirm the row exists.
      Evidence: `internal/store/sandboxes.go` `sandboxVisibilityWhere` /
      `GetSandboxVisible`; `internal/harnessapi/device_sandboxes.go`
      `sandboxCaller`; `sandboxes_visibility_test.go`,
      `sandboxes_visibility_pg_test.go`, `device_sandboxes_read_test.go`.
      Mutation check: removing the visibility predicate makes
      `sandbox://alpha/foreign` appear in the viewer's list (recorded in the PR).
- [x] B.1 `keel sandbox list [--device] [--parent] [--json|--addresses]` over
      `GET /v1/device-sandboxes?device=<d>&parent=<address>`; add the `parent` query
      parameter to the route and the store read so the filter is server-side. Human table
      `ADDRESS DEVICE PARENT OWNER ACCESS`.
      Evidence: `internal/store/sandboxes.go` `ListSandboxes` (`device_id`/`parent_address`
      in the query); `internal/harnessapi/device_sandboxes.go`; `modulecli` list;
      `TestDeviceSandboxListIsRowVisibleAndServerFiltered`, `TestSandboxCLIListShowReads`.
- [x] B.2 `GET /v1/device-sandboxes/{address}` (new read route) and
      `keel sandbox show <address>`; address is `url.PathEscape`d (the address contains
      `/`, and the server wildcard decodes one segment).
      Evidence: `internal/harnessapi/device_sandboxes.go` `showDeviceSandbox`;
      `internal/accessgate/matrix.go` route row;
      `internal/accessgate/device_sandbox_escape_test.go` (real Gate + ServeMux:
      GET and DELETE of `sandbox://local/support`, handler reached, PathValue
      decoded); `TestDeviceSandboxShowEscapedAddressAndInvisible404`.
- [ ] B.3 Show projection: address row + profile summary + grants + caller effective
      access; never an absolute host path and never an ENV value. `sandbox.read` plus row
      visibility; invisible address is `404 sandbox_not_found`, not a 403 that reveals
      existence.
      **Unchecked gap:** there is no durable address→profile binding yet (slice 3,
      task 4.1). The show document carries the row identity fields, the three grant
      groups and the caller's effective access, and emits `"profile": null`; it does
      not publish the row's allow/deny rule arrays (policy input, not a read
      representation) or derive a profile from them. The task stays open until 4.1
      lands, then `profile` gains the redacted summary.
      Evidence for the implemented half: `TestDeviceSandboxShowPublishesNoHostSecrets`,
      `TestSuccessGoldens` (`sandbox_show.json`).
- [x] B.4 Tests: list filtering by visibility, show golden JSON, escaped address,
      unbound/profile-missing shape, `sandbox.read`-only denial.
      Evidence: `internal/store/sandboxes_visibility_test.go`,
      `internal/store/sandboxes_visibility_pg_test.go` (skipped without `KEEL_TEST_DSN`),
      `internal/harnessapi/device_sandboxes_read_test.go`,
      `cmd/keel/sandbox_read_cli_test.go`, `internal/modulecli/testdata/sandbox_show.json`.
- [x] B.5 `keel session sandbox list <session>` over
      `GET /v1/sessions/{id}/sandboxes`; `sandbox.read`; table/JSON shows the explicit
      selection and each row's source. This is the read half of the writer `sandbox run`
      needs.
      Evidence: `cmd/keel/session_sandbox.go`, `TestSessionSandboxListCLI`.

### C. Project reads

- [x] C.1 `GET /v1/projects/{id}?include=members,sessions,sandboxes,board` (query extension of the
      existing route) returning one document: `project`, `members`, `sessions`,
      `sandboxes`, `board` (mapping absent is `mapped:false`).
      Evidence: `internal/harnessapi/projects.go` (`projectIncludes`,
      `projectBoardView`, `projectBoardSection`); `projects_include_sqlite_test.go`
      (bare document vs include-all, closed vocabulary 400s, archived project,
      board states). A bare request keeps `project`/`members`/`sessions`/`bots`
      and gains no new section.
- [x] C.2 `keel project list`, `keel project show`, `keel project member list`,
      `keel project session list`; human sections and stable column order.
      Evidence: `internal/modulecli/project.go`, `cmd/keel/project_cli.go`,
      `cmd/keel/project.go`; `TestProjectListFlagsAndSelectors`,
      `TestProjectMemberAndSessionLists`, `TestProjectCLIReads`,
      `internal/modulecli/testdata/project_list_empty.json`.
- [x] C.3 `project show` partial failure: if one included section fails, the command fails
      with the failing code; it must not render a half document that looks complete. A
      disabled board is a state (`board.enabled=false`), not a section failure.
      Evidence: `TestProjectShowNeverRendersAHalfDocument` (modulecli) and
      `TestProjectCLIShowPartialFailure` (real HTTP: a session-denying edge fails the
      whole command with `forbidden`/`session.read`); `TestProjectShowDisabledBoardIsAState`.
- [x] C.4 Tests: include combinations, project not found, archived project, empty members,
      no session, no sandbox, permission denial. Evidence:
      `internal/harnessapi/projects_include_sqlite_test.go`,
      `internal/modulecli/bash_modules_test.go`, `cmd/keel/bash_modules_cli_test.go`.
      (The planned `projects_test.go` / `project_cli_test.go` names were not used; the
      coverage lives in the three files above.)

### D. Board reads

- [x] D.1 `keel board status` over `GET /v1/board` discovery plus `GET /v1/board/me`;
      report `enabled`, discovery `version`/`syncConfigured`, and the caller's `can.board`.
      `syncEnabled`/sync lag come from `GET /v1/board/sync/status` only when
      `can.board.manage` and `syncConfigured`; otherwise `syncEnabled:null` and
      `syncStatus:"not_authorized"` (or `"not_configured"` when `syncConfigured` is false).
      Do not report a head or a channel count: the head is
      `keel board tasks`'s cursor, and `/me.channels` is capped at 500.
      Evidence: `internal/modulecli/board.go` (`boardStatusDocument`),
      `TestBoardStatusSyncStates`, `TestBoardCLIStatus`,
      `internal/modulecli/testdata/board_status_read_only.json`.
- [x] D.2 `keel board channels` over `GET /v1/board/channels`; human table
      `CHANNEL LAST_INDEX MESSAGES THREADS` (the board `ChannelView` has path/lastIndex/
      messages/threads; it has no owner or task field).
      Evidence: `TestBoardChannelsTable`, `TestBoardCLIChannelsAndTasks`,
      `testdata/board_channels.{txt,json}`.
- [x] D.3 `keel board tasks` over `GET /v1/board/tasks` with `--channel`, `--state`,
      `--label`, `--owner`, `--for`, `--by`, `--needs`, `--limit`, `--after`; pass the
      board's `ThreadSummary` through unchanged, wrap in
      `{"tasks":[...],"cursor":"..."}`. `--channel` is pass-through: a bare path is exact,
      a trailing `/` selects the subtree; the CLI does not add a slash.
      Evidence: `TestBoardTasksQueryTranslation` (every flag, repeated labels),
      `TestBoardTasksPassesTheBoardDocumentThrough`,
      `TestBoardCLIChannelsAndTasks` (wire query, cursor, `--ids`, bare vs encoded
      `acme%2F`), `testdata/board_tasks.txt`.
- [x] D.4 `keel board task <id>` over `GET /v1/board/messages/{id}` (thread root + replies)
      and `keel board messages --channel` over `GET /v1/board/messages`.
      Evidence: `TestBoardTaskThread`, `TestBoardCLITaskThreadAndMessages`.
- [x] D.5 Disabled/degraded states: `board_disabled` (404), `sync_disabled` does not affect
      core reads; list reads filter unreadable channels (empty page, not a 403);
      `keel board task` never returns 403: an unknown id OR an unreadable channel is the
      board's `404 message_not_found` (a readable ancestor does not make an unknown thread
      id a 200); `keel board messages` is the list route: an unknown child under a readable
      ancestor is `200` with `messages:[]`, no readable ancestor is `404 not_found`, and
      `403 forbidden` appears only when the key is absent but a relation is held.
      Evidence: `TestBoardTaskUnknownAndUnreadableAreTheBoards404`,
      `TestBoardMessagesStates` (200 empty / 404 not_found / 403 forbidden),
      `TestBoardCLIDisabled` (every verb), `TestBoardCLIStatus` (no sync call without
      the role), `TestBoardCLITaskThreadAndMessages`. `sync_disabled` passes through
      unchanged.
- [x] D.6 Tests: query translation, cursor pass-through, empty board, disabled board,
      `keel board task` 404 for unknown/unreadable, `keel board messages` 200 empty for an
      unknown child of a readable ancestor and 404 without one, `--ids` output.
      Evidence: `cmd/keel/bash_modules_cli_test.go` (the CLI half runs against a
      wire-contract fake board mount, so it measures translation and envelopes);
      `internal/modulecli/bash_modules_test.go` (goldens); the board module's own
      SQLite/PG semantics remain covered by `internal/boardintegration` (SQLite tests
      run here, PG tests skip without `KEEL_TEST_DSN`). The planned
      `cmd/keel/board_cli_test.go` name was not used.

### E. CLI wiring

- [x] E.1 `cmd/keel/main.go`: add `board` to the client-auth flag extraction and the
      dispatch switch; keep `cmd/keel/board.go` as mount wiring and put the CLI in
      `cmd/keel/board_cli.go`.
      Evidence: `cmd/keel/main.go` (flag-extraction case list, `case "board"`,
      `keel board` usage); `cmd/keel/board.go` unchanged as mount wiring;
      `cmd/keel/board_cli.go` holds the verbs and HTTP reader.
- [x] E.2 `cmd/keel/cli_client.go`: add the shared envelope/exit mapper used by all module
      commands; decode both the flat accessgate error
      `{"error":"forbidden","code":"forbidden","reason","requiredKey","scope"}` and the
      nested board error `{"error":{"code","message","hint"}}` without relabeling either;
      keep `reportError` human behavior for non-JSON callers.
      Evidence: `cmd/keel/cli_client.go` (`readAPIError` tries the nested envelope then
      the flat one; `apiError.Hint`), `moduleCLIError` in `cmd/keel/project_cli.go`
      (shared by project and board); `TestProjectCLIAccessgateDenial`,
      `TestBoardCLIStatus`, `TestBoardCLIUsage` plus the modulecli
      `TestProjectAccessgateDenialKeepsItsCode` / `TestBoardJSONFailureEnvelope`.
- [x] E.3 Every new command accepts `--server`, `--username`, `--password-file`, `--json`;
      a password flag remains refused (`cmd/keel/cli_client.go:88`).
      Evidence: `cmd/keel/main.go` extracts the auth flags for `project` and `board`;
      every modulecli command declares `--server` and `--json`; the `--password` refusal
      is unchanged.
- [ ] E.4 Tests: a fake HTTP server for each module; missing server, 401, 403 with
      `requiredKey`, 404, 400 field errors, 409 conflict, 503 unwired.
      **Unchecked gap:** the new suites cover a fake server per module, 403 with
      `requiredKey`, 404 (`project_not_found`, `message_not_found`, `not_found`), the
      nested board envelope and the 400 `invalid_include` field error at the handler.
      Missing: a CLI-level missing-server case, 401, a 409, and a 503 unwired case; the
      planned `cmd/keel/module_cli_test.go` does not exist.
      Evidence for the covered half: `cmd/keel/bash_modules_cli_test.go`,
      `internal/modulecli/bash_modules_test.go`.

### F. Slice 1a gates

- [x] F.1 `gofmt -l` empty; `go vet ./...` passes.
      Evidence: both gates run from the worktree root (empty gofmt output; vet clean).
- [x] F.2 `go test -race -p 1 ./internal/modulecli ./internal/harnessapi ./cmd/keel` passes.
      Evidence: modulecli 1.3s, harnessapi 117.1s, cmd/keel 114.1s, exit 0; harnessapi
      was re-run under `-race` after the final tree edit (118.3s, exit 0).
- [x] F.3 `openspec validate keel-bash-modules --strict` passes (with the 0.4 delta).
      Evidence: `openspec validate keel-bash-modules --strict` → valid (the
      `work-navigation` delta is ADDED because no baseline exists; `agent-board` is
      ADDED).
- [ ] F.4 Evidence: command transcripts (human and `--json`) for every read command, plus
      golden JSON fixtures. No UI screenshots: slice 1a changes no UI.
      **Unchecked gap:** golden fixtures exist (`internal/modulecli/testdata/`), but no
      command-transcript artifact was written under
      `openspec/changes/keel-bash-modules/evidence/`.
- [x] F.5 No new table, no write route, no model-tool change in slice 1a.
      Evidence: the diff touches no migration/table file, adds no write route (the
      project route remains a GET; board routes are the existing board mounts), and
      registers no model tool; `specs/tool-surface/spec.md` keeps the eleven builtins.

## 2. Slice 1b — read-only `keel` inside agent `bash`

- [ ] 2.1 `internal/jobqueue`: a per-session extra-command seam (for example
      `Options.ExtraCommands func(ctx, tenant, session) []bashbridge.Command`) passed to
      `bridge.NewSessionWithOptions`; the zero value reproduces today's
      `bridge.NewSession` (`internal/jobqueue/manager.go:428`).
- [ ] 2.2 `internal/modulecli` in-process adapter: resolves tenant/session/caller from
      `agentcore.ToolRunScopeFromContext`, calls the same services and the same access
      bridge as the HTTP routes.
- [ ] 2.3 Register the reserved `keel` command in the session command view with the
      sandbox and project read-only verbs only; board verbs are NOT registered. `keel
      --help` lists only the commands the caller can attempt (a UX filter, not authority).
- [ ] 2.3a Board in-process reads are blocked until the board module exposes an exported
      list/thread API, or a conformance suite runs the in-process and HTTP paths over the
      same fixtures. Do not reimplement `channelMatches`/`stateMatches`/label filters in
      `internal/modulecli` (`keel-board@v0.2.1/server/tasks.go:1629`).
- [ ] 2.4 Per-subcommand authority: `shell.exec` alone does not authorize
      `keel sandbox run|show`; a missing key returns `forbidden` with `requiredKey`
      (the accessgate vocabulary, not `permission_denied`); the command never reads tenant
      data before the check.
- [ ] 2.5 A sandbox command view that denies `keel` produces a structural
      `policy.denied` trace event, not a text "command not found"
      (`internal/bashbridge/sandbox.go:388`).
- [ ] 2.6 Output bound: the shell's `MaxStdoutBytes` and the list `--limit` cap bound the
      command; an over-bound list is truncated and non-zero, never a silent partial.
- [ ] 2.7 Tests: a real session with `sandbox.read` only cannot read projects; a session
      with `project.read` can; `keel board` is absent from the agent view (usage/
      not-available, no second board filter); `keel` runs in-process with no network; a
      denied subcommand writes no data; `keel` output is visible to the model as bash
      output. Evidence: `internal/harnessext/shell_test.go`,
      `internal/jobqueue/manager_test.go`, `internal/modulecli/inprocess_test.go`.
- [ ] 2.8 Gates: `go test -race -p 1` on the affected packages; no host binary or network
      dependency in the command closure.

## 3. Slice 2 — project↔board reference

- [ ] 3.1 `project_channels(tenant_id, project_id, channel_prefix, created_at, updated_at)`
      with PK `(tenant_id, project_id)` and UNIQUE `(tenant_id, channel_prefix)`; PG and
      SQLite parity; RLS/tenant guard on both.
- [ ] 3.2 Prefix normalization: lower-case channel path, no leading `#`, no trailing `/`,
      no `*`, no `..`, non-empty segments; reject before write with a field error.
- [ ] 3.3 Store API: get/set/remove one mapping; project delete cascades only
      `project_channels`; archive keeps it; board rows untouched.
- [ ] 3.4 `PUT/DELETE /v1/projects/{id}/board`; `PUT` requires `project.manage` +
      `board.manage` and verifies at least one channel is exactly `<prefix>` or under
      `<prefix>/` (`GET /v1/board/channels` or the board projection) before writing. A
      prefix with no such channel is `board_channel_not_found`; no implicit channel
      creation.
- [ ] 3.5 `keel project board set|remove`; `set` upserts, `remove` is idempotent
      (`removed:false`, exit 0).
- [ ] 3.6 `keel project tasks`: resolve mapping; no mapping = exit 0 with
      `{"tasks":[],"mapped":false}`; board disabled = `board_disabled`; read
      `GET /v1/board/me` once to require `can.board.read` (otherwise `403 forbidden` with
      `requiredKey:"board.read"`; do not let the board filter turn a missing key into an
      empty page). Probe readability with two exact queries, not a `limit=1` boundary
      guess: `GET /v1/board/channels?prefix=<prefix>&limit=1` counts only if the path is
      exactly `<prefix>`; otherwise `GET /v1/board/channels?prefix=<prefix>/&limit=1`
      counts any non-empty page as a readable child (`acme/x`; `acme-b` cannot match
      because the probe ends in `/`). Do not use the `/me` channel map, which caps at 500
      and would false-deny. Both empty = `board_channel_unavailable` (missing or
      unreadable; do not claim which); a readable channel calls
      `GET /v1/board/tasks?channel=<prefix>/` so the trailing `/` selects the subtree.
- [ ] 3.7 Tests: prefix subtree matching (`acme` stored, `channel=acme/` queries
      `acme`, `acme/support`, `acme/billing`; a bare `channel=acme` would be exact only),
      the probe's `acme-b` false-positive case (a readable `acme-b` sorting before
      `acme/x` must NOT hide `acme/x`), cross-tenant isolation, duplicate prefix
      rejection, project delete leaves the board channel, stale mapping does not repair,
      permission matrix for `project.manage` vs `board.manage` vs `board.read`.
      Evidence: `internal/store/project_channels_*_test.go`,
      `internal/harnessapi/project_board_*_test.go`, `cmd/keel/project_cli_test.go`.

## 4. Slice 3 — sandbox profile binding and run

- [ ] 4.0 `sandbox.grant`: add the key to `internal/access/keys.go`, map the Bot/Session
      association routes and the project-sandbox handlers (the design's
      `project.manage + sandbox.grant` rule is enforced in the handler), and add the
      builtin/preset test coverage. This key lands before the grant/revoke commands.
- [ ] 4.0a `keel sandbox create` per proposal §3: `--parent`/`--name` form, address
      generated from the parent, duplicate `409 sandbox_exists`; retire the
      `--address` form (alpha zero-compat). Extend `createDeviceSandboxRequest` with
      `allowPaths`/`denyPaths`/`allowCommands`/`denyCommands` and map them to
      `SandboxRecord` (the current body has only device/address/parent/owner/access,
      `internal/harnessapi/device_sandboxes.go:96`); tests cover a create with rules.
- [ ] 4.1 Bind the address row to one profile: add a durable profile reference/row
      (PG + SQLite) keyed by `(tenant_id, sandbox_id)`; a restart must not lose it.
      The existing process-local `sandbox.Definitions` (`internal/sandbox/service.go:18`,
      `internal/sandbox/registry.go:16`) stays a cache, not the source of truth.
- [ ] 4.2 One policy evaluator: compile the address row's allow/deny paths and commands
      into the profile at write time; run evaluates the profile only. Two evaluators are a
      security bug, not a migration shim.
- [ ] 4.3 `PUT /v1/device-sandboxes/{address}/profile` and
      `keel sandbox profile set`; owner + `sandbox.manage`; host roots only from the
      deployment allowlist; no ENV values in the read projection.
- [ ] 4.4 `Service.Run` over the address: resolve the row, the Bot principal, effective
      access (`write`), the optional session's explicit `session_sandboxes` selection and
      the bound profile; replace the owner-only check at
      `internal/sandbox/service.go:346`.
- [ ] 4.5 `POST /v1/device-sandboxes/{address}/runs` and `keel sandbox run`; `--session`
      uses the session principal and selection; without a session a guardian rule is
      `guardian_unavailable`; no session -> no implicit selection.
- [ ] 4.6 Run result: exit code, bounded stdout/stderr, `truncated`, `timedOut`,
      `durationMs`, `denials`, `requestId`; `--json` follows the envelope; human mode
      streams raw stdout and writes denials/summary to stderr.
- [ ] 4.7 `sandbox run` exit propagation: child 0–124; 125 internal, 126 refused, 127
      command-not-in-view; a child exit in 125–127 is still reported in `exitCode`.
- [ ] 4.8 Tests: owner, project grant, Bot grant, session selection subset, no selection,
      unbound profile, read-only address (`write` missing), host root denied, quota,
      timeout, output truncation, Windows host-device typed unsupported, full audit rows.
      Evidence: `internal/sandbox/run_address_test.go`,
      `internal/harnessapi/sandbox_runs_test.go`, `cmd/keel/sandbox_cli_test.go`.
- [ ] 4.9 `keel sandbox grant|revoke` over `/v1/bots/{id}/sandboxes`; `sandbox.grant`
      authority; upsert/404 semantics from proposal §3.
- [ ] 4.10 `keel project sandbox add|remove` over the existing
      `/v1/projects/{id}/sandboxes`; `project.manage` + `sandbox.grant`; the old
      `keel sandbox grant --project` form is retired, not aliased.
- [ ] 4.11 `keel session sandbox set <session> <address...>`: reconcile the explicit set
      over the existing per-address `POST`/`DELETE /v1/sessions/{id}/sandboxes` routes
      (there is no bulk route); report the applied add/remove diff; a partial failure is
      non-zero with the failing address. `sandbox.manage` is the implemented gate; resolve
      the `session.write` design mismatch (`design/work-ia/DESIGN.md:633`) as an explicit
      key decision, not a silent rename. Add the test that a selected address outside the
      Bot's effective access is `sandbox_not_authorized`, and that `sandbox run --session`
      fails `sandbox_not_selected` without this writer's row.

## 5. Slice 4 — approvals and guardians

- [ ] 5.1 `sandbox.Approver` adapter over `harnessext.DecisionBroker`: verify answered,
      bound to caller/address/change/revision, not stale; a refusal/expiry is
      `sandbox_not_approved`. No second approval store.
- [ ] 5.2 Loosening path: `sandbox update/delete` returns `sandbox_not_approved` with
      `decisionId` and `consentRequired:true`; `--no-wait` exits 3; a re-run with
      `--consent <decisionId>` and the same `--request-id` applies exactly once.
- [ ] 5.3 Guardian path: the run opens a `sandbox.guardian` decision for the owner; waits
      up to `guardianTimeoutMs`; timeout denies; `--no-wait` returns `guardian_pending`
      and exits 3; the run's model cannot answer it.
- [ ] 5.4 Session-less approval decision: either extend `DecisionBroker` to a
      tenant/operator scope (session zero) or keep `--session` mandatory for approval
      flows. Decide and document before implementing; do not add a private approval table.
- [ ] 5.5 Tests: allow path executes, deny path has no side effect, timeout denies, late
      answer is stale, replay with the same request id applies once, different caller
      cannot consume the consent, model tool cannot mint a token.
      Evidence: `internal/sandbox/approval_test.go`,
      `internal/harnessext/decisions_operator_test.go` (if 5.4 extends the scope).

## 6. Slice 5 — project and board writes

- [ ] 6.2 Project writes: `create/update/archive/restore/delete`, `member add|remove`,
      `session add|remove`; preserve the session visibility check on project↔session
      writes (`openspec/changes/keel-project-link-auth`). Project sandbox grants are 4.10.
- [ ] 6.3 Board task loop: `post`, `task create`, the task verbs, `batch`, `channel create`;
      client-generated idempotency key when `--id` is omitted; the key is echoed in the
      success document and in a failure's `requestId` so a retry reuses it. `batch` takes
      ONE batch-level `--id` (the board's `CreateTasksRequest.id`); a task's `key` is a
      needs reference, not an idempotency key.
- [ ] 6.4 Tests: every write's idempotent/duplicate behavior; cross-tenant 404; grant
      revocation denies the next run; delete of a protected definition needs consent;
      board task loop with a real SQLite/PG surface.
- [ ] 6.5 Gates: `go test -race -p 1` on all affected packages; Windows cross-compile for
      host-device paths; no `--password` flag; no secrets in output.

## 7. Verification and evidence (all slices)

- [ ] 7.1 `gofmt -l .` empty; `go vet ./...`; `go test -race -p 1` on every touched
      package; `go test ./cmd/keel -run 'Sandbox|Project|Board|Module' -count=1`.
- [ ] 7.2 `openspec validate keel-bash-modules --strict` passes with the spec delta.
- [ ] 7.3 `node site/scripts/check-citations.mjs` passes if line citations move.
- [ ] 7.4 Evidence for each slice under `openspec/changes/keel-bash-modules/evidence/`:
      command transcripts with exit codes, golden JSON, permission-denial transcripts,
      a disabled-board transcript, a stale-mapping transcript, and the test logs. No
      screenshots until a UI change exists.
- [ ] 7.5 A no-duplicate-transport check: the operator CLI path is only HTTP; the agent
      path is only in-process; neither opens the store directly; both hit the same
      access decision and the same board/ sandbox service.
- [ ] 7.6 A zero-compat check: `keel sandbox grant --project` and `create --address` are
      gone, not aliased; the model `sandbox` tool's address is the only reference.
