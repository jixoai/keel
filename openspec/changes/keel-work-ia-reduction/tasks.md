# Tasks: keel-work-ia-reduction

> Issue #371 / #530. This change now carries the implementation of slices 1a–1e
> (2026-12-19). `[x]` means shipped in this branch with its gate and evidence;
> `[ ]` marks the one review gate and the archive step that are not claimed here.
> Owner amendments: no 已归档 surface; expanded group footer = 详情 · 新会话 ·
> 加载更多 (+5); a row click only expands/collapses. Owner 2026-12-26 (issue
> #371): the first level is stable (opening a Bot never moves it) and is grouped
> teams → Bots; slice 1a's ordering and data shape were revised below.

## 0. Freeze (this change)

- [x] 0.1 Read #371, `keel-work-ia` (proposal/tasks/spec), #293, #366 and the
      shipped code: Work's Bots tab (`work-navigation.tsx:1065-1105`), the
      employee chapter (`books/bots.tsx:246-805`), the rail
      (`books/shell.tsx:CHARPTERS`), the route family (`data/route.ts:103`),
      eager create (`data/session-create.ts`).
- [x] 0.2 Write the target IA: roster first level = every employee, second
      level = that employee's Sessions, five top tabs for detail, panel modes,
      deleted surfaces. `design/IA.md`.
- [x] 0.3 Design board: desktop 1280 and mobile 390, dark and light, six scenes
      (roster + sessions, draft, detail × 5 tabs, five states, deleted surfaces,
      before/after). Archived employees have no roster scene: they never enter
      the list. `design/index.html`.
- [x] 0.4 Screenshots bound to the design commit; machine-readable report.
      `design/evidence/report.json` + `report.html`.
- [ ] 0.5 Independent A/B/C design review (P0/P1 to zero) before slice 1 lands.
      Not claimed here.

## 1. Roster data and Work's Bots tab (slice 1a)

- [x] 1.1 `work-navigation.ts`: `rosterSections(bots, sessions, teams, opts)`
      returns the unteamed/flat section plus team sections; every visible
      employee with its session rows, zero-session employees included; the
      activity helper (`botActivityAt`) and activity ordering are gone.
      Name comparison is host-independent (`cmpText`: UTF-16 code-unit order;
      `localeCompare` removed). Evidence: `web/src/data/work-navigation.test.ts`
      roster tests incl. the CJK code-unit cases;
      `web/src/data/work-navigation.ts`.
- [x] 1.2 Ordering (Owner 2026-12-26, supersedes the old rule): unteamed
      section first, then teams by host-independent name (UTF-16 code units,
      `teamBotId` tie), Bots by name inside a section, Sessions `updated_at`
      desc. Selection, expansion and every activity timestamp MUST NOT affect
      the first level. Evidence: `web/src/data/work-navigation.test.ts`
      "opening a Bot or a Session reply never reorders the first level" + the
      CJK input-order-reversed test; TUI
      `web/src/screens/work-navigation.test.tsx` "roster is unteamed → team →
      Bots…".
- [x] 1.2a Team level (Owner 2026-12-26): first level = unteamed section +
      teams; second = that team's roster Bots; third = that Bot's Sessions.
      Data from `botAccess.teams()` (`TeamBotView.roster[].botId`). An active
      team with no remaining Bots renders no empty section.
      Evidence: data tests + CJK multi-team test; TUI roster test; `/` fixture
      (`?fixture=1`) evidence at 1280/390 (`evidence/slice-1a/`).
- [x] 1.2b Multi-team rule + archived teams + team degradation: a Bot in
      several teams is listed once under the first team by host-independent
      name; archived teams do not group (their only Bots count as unteamed);
      missing `team_bot.read`, a failed team read, or a team read still pending
      after a ~4 s grace window renders one flat list with the reason and no
      invented team names. A truncated team index (`hasMore`) says so and
      offers 加载更多团队. Evidence: data tests "several teams"/"without
      team_bot.read"/"archived team"; TUI
      `web/src/screens/work-navigation.test.tsx` scenarios
      `roster-no-team-read`, `roster-team-error`, `roster-teams-pending`,
      `roster-teams-paging`.
- [x] 1.3 `work-navigation.tsx` Bots tab: render section headers
      (`work-team-<teamId>`, `work-roster-unassigned`, `work-roster-flat`) +
      roster rows (BotMark, name, title, `N 条会话` or 「还没有会话」) + the
      expandable session group reading the same filtered `SessionSummary[]`;
      keep the row ContextMenu; no `bots-kind-filter` / `bots-status-filter`
      and no `在任 | 已归档` switch. Evidence: TUI roster test; screenshots
      `openspec/changes/keel-work-ia-reduction/evidence/slice-1a/`.
- [x] 1.4 Load `botAccess.ensureBots()` **and** `botAccess.ensureTeams()` from
      the tab itself (not only from the shell effect) so a deep link to `/`
      with a cold index does not render an empty/mislabeled roster while the
      read is in flight. Evidence: `work-navigation.tsx` mount effect; roster
      TUI scenario.
- [x] 1.5 Five states + permission faces: `bot.read` gates the roster,
      `session.read` gates only the sessions level, missing `team_bot.read`,
      team read failure / pending degrades to the flat list with its reason.
      Evidence: `web/src/screens/books/bots-teams.tui.test.tsx` 员工五态 (roster
      loading/empty/error/bot.read); the four degradation TUI tests in
      `web/src/screens/work-navigation.test.tsx`; `evidence/slice-1a/`.

## 2. Draft conversation (slice 1b)

- [x] 2.1 `work-navigation.ts` (or a new `work-draft.ts`): account-scoped draft
      `{ botId, text, attachments }`, one per Bot, cleared by the registered
      session clearers.
- [x] 2.2 Draft page in the main pane: Bot mark + name, 「会话会在你发出第一条
      消息时创建；草稿不会入库」, `EmptyConversation` welcome + prefill-only
      suggestions, real `ComposerDock`, 员工详情 link.
- [x] 2.3 First send: `POST /v1/sessions {botId}` → `POST /v1/sessions/{id}/events`
      with the `user.message`; on create failure, keep the draft and show the
      reason above the composer; on send failure, the created Session stays and
      the retry reuses it. One in-flight guard.
- [x] 2.4 Delete `resolveWorkspaceBot` + `createSessionFromWorkspace`'s eager
      path and their tests (`session-create.test.ts:38-43`), and delete the
      header `新建` button (`work-navigation.tsx:1019`). Retarget the
      "no/many bots" notice: zero employees → roster empty state; no "go to the
      employee page" hop.
- [x] 2.5 Gates: `session.write` + `bot.invoke`; archived employee → no draft;
      write-denied face names the key.

## 3. Employee detail in the main pane (slice 1c)

- [x] 3.1 Panel mode: `conversation | employee`; `/bots/:id` → employee;
      everything else → conversation. 收起 returns to the conversation the
      reader came from.
- [x] 3.2 Top tabs `身份 | 行为 | 能力 | 密钥 | 会话`, default 身份; the five
      existing section bodies re-hosted; `bot-segment` (390) keeps the same five
      ids so existing TUI assertions survive. The bodies keep their fields and
      validation, with one addition: 行为 gains a 默认思考档 select bound to the
      existing `DefaultReasoning` (`internal/botteam/botteam.go:371`; validated
      at `internal/harnessapi/bots.go:1009`). UI only — no new field, schema or
      route. 身份 keeps being the fact list + avatar editor (`bots.tsx:970`): no
      inline name/title/persona inputs (`setBotField` at `web/src/data/bots.ts:811`
      admits only `modelKind|instruction`; persona is create-only per
      `internal/harnessapi/bots.go:948`).
- [x] 3.3 Facts strip (owner, persona, last activity, shared, status) + header
      actions (试跑 / 共享 / ⋯) + bottom save band; delete `ObjectSpine` from
      this page (`bots.tsx:612-676`).
- [x] 3.4 Sessions tab: real list (open / pin, `updated_at` desc, 新建会话
      creating a draft for that Bot), replacing `BotSessionsSection`'s
      placeholder (`bots.tsx:1682-1706`).
- [x] 3.5 Entries: roster row menu 查看员工详情, draft page 员工详情 link,
      records `打开 Bot`, `/bots/:id`, chat surface `navigate({kind:"bot"})`
      with a botId.
- [x] 3.7 Facts strip is the same five at 1280, 1440 and 390 (390 uses two
      columns; it MUST NOT drop 共享 to fit). Assert the fact count, not only the
      presence of the strip.
- [x] 3.6 Five states incl. not-found (deleted or foreign) and stale band.

## 4. Rail and chapter deletion (slice 1d)

- [x] 4.1 `books/shell.tsx`: remove ` bots` from `CHAPTERS`; rail and bottom
      bar read the same shortened table; 工作 / 任务 / 团队 (+ 设置).
- [x] 4.2 `route.ts`: `/bots` → `workspace` (roster), `/bots/:id` →
      `workspace` + employee id; `routePath` for both; delete `bots` from
      `Route` and `store.openChapter`'s union; `openBot`/`closeBot` retarget.
- [x] 4.3 Delete `BotsChapter`, `BotsIndex`, `BotsTable`, `BotsCards`,
      `BotSummary`'s index path and the `bots` case in `chapters.tsx`.
- [x] 4.4 「新建精灵账号」 (`bots.tsx:299-311`, `bots-create-sprite`) deleted
      (it duplicates 身份 · 账号 → 新建账号 → 类型 精灵). The surviving
      account form's fixed-sprite note no longer says "from the Bot page".
      Keep 新建 Bot.
- [x] 4.5 Retarget every `store.openChapter("bots")`: `settings.tsx:994`
      (`settings-open-bots`), `books/accounts.tsx:895,914,1178`,
      `books/teams.tsx:280`, `data/session-create.ts:48`.
- [x] 4.6 Retagged tests + locale: `books.tui.test.tsx` (chapter assertions,
      sprite cases), `bots-teams.tui.test.tsx` (sprite gating cases at 658-681),
      `i18n-english.tui.test.tsx`, `share.tui.test.tsx`,
      `table-geometry.tui.test.tsx`, `route.test.ts`, and the evidence scripts
      that open `/bots` (`web/scripts/identity-evidence.mjs:431,576,1016`,
      `web/scripts/table-column-geometry.mjs:127,267`).

## 5. Evidence and cutover (slice 1e)

- [x] 5.1 E2E: changed visual files mapped to before/after shots across
      1440/1280/768/390 and zh-CN/en (1280/390 light+dark); every non-visual
      file registered in the three-class exemption table of `report.html`;
      HTML report generated by a script; `UNCOVERED=0`.
- [x] 5.2 Retire the `/bots` chapter evidence shots and name the replacements
      (see `migration.md` §3).
- [ ] 5.3 Archive `keel-work-ia` first, then this change (`migration.md` §5).
- [ ] 5.6 Follow-up: the session projection reads one server page (max 200);
      a tenant with more sessions needs the server's `after` cursor surfaced
      in the store so roster counts and group paging stay complete.
- [ ] 5.5 Retire the historical browser-evidence scripts that still name the
      removed `/bots` index and filters (`scripts/ui-polish-e2e.mjs`,
      `scripts/provider-logos-evidence.mjs`, `scripts/system-bar-shell-e2e.mjs`,
      `scripts/keel-identity-e2e/e2e.mjs`, `web/scripts/identity-evidence.mjs`).
      They are not in CI; the current evidence entry is
      `web/scripts/work-ia-evidence.mjs`.
- [x] 5.4 Create-entry contract: the group foot and the employee Sessions tab
      both open the same `WorkDraftPanel` draft page; `work-draft.test.ts`
      proves opening/typing creates nothing and only `submit` posts once. A
      row click only expands (Owner 2026-12-19), so the row body is not a create
      entry.

## 6. Out of scope (recorded so nobody re-adds it)

- No `?bot=` / `?panel=` URL parameters (§5 of the proposal).
- No second search box in the employee Sessions tab.
- No model-kind / status filters on the roster.
- No compat layer for `/bots`, no alias testIDs, no dual rendering.
- No draft persistence (no localStorage draft, no server draft row).
- No change to Projects, Pin, Project × Board, `SessionSummary`, `/v1/sessions`.
