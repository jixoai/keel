# Proposal: keel-work-ia-reduction

> Owner issue: `jixoai/keel#371` (「0.20.* 体验报告」). Predecessor change:
> `keel-work-ia` (#195, #228 Phase 3a/#293, Phase 3c/#366). Baseline
> `origin/main` @ `dc15c0b4`. Branch `task/keel-371-ia-design`.
>
> **Implemented.** This change freezes the target IA, its five states, its
> permission gates and the list of surfaces it deletes, then implements slices
> 1a–1e under `web/` with tests and browser evidence. `specs/work-roster` is the
> behavioral source; `design/IA.md` records the target; `tasks.md` is the
> checklist.

## Implementation status (2026-12-19)

Slices 1a–1e are implemented in this change; `tasks.md` is the checklist.
Owner amendments applied on top of the original IA:

- **No 已归档 surface.** Archived employees do not enter the roster at all: no
  toggle, no count, no row. Their old addresses still render read-only detail.
- **The expanded group's footer is 详情 · 新会话 · 加载更多.** 详情 opens the
  main-pane employee detail, 新会话 opens that Bot's draft, 加载更多 adds five
  more history rows (first five by default; hidden when there are no more).
- **A row click only expands/collapses** that Bot's session group (one open at
  a time); only 新会话 opens the draft. The header's eager 新建 is deleted.
- **`/bots` is Work's roster, `/bots/<id>` is Work's employee detail**; the
  employee chapter, its index/table/cards, `ObjectSpine` and the second
  sprite-account door are deleted.
- **Owner 2026-12-26: the roster is teams → Bots and its order is stable.** The
  first level is the unteamed section + teams; a team lists its roster Bots; a
  Bot's Sessions stay the third level. Ordering is unteamed first, then teams by
  name, then Bots by name (Sessions keep `updated_at` desc). Selection,
  expansion and every activity timestamp are not ordering inputs: opening a Bot
  never moves it. Multi-team Bots appear once, under the first team by name;
  archived teams do not group; missing `team_bot.read` falls back to one flat
  list with the reason and no invented team names.

Evidence: `evidence/report.html` (script-generated), before/after screenshots
at 1440 / 1280 / 768 / 390 (1280/390 also light+dark and zh-CN/en), five states
for roster / sessions / draft / detail, `UNCOVERED=0` and a three-class
exemption registry.

## Why

`keel-work-ia` made Work a three-way projection of one Session set (`Bots |
Projects | Sessions`). Phase 3a (#293) shipped it, and Phase 3c (#366) added
Project × Board. Two of its shapes now cost more than they give, and the
Owner's report (#371) names them:

1. **The Bots tab is derived from sessions.** Its first level is "the Bots that
   happen to own a visible session", so an employee with no session is invisible
   and an archived employee silently disappears. The Owner's model is a chat
   app's friend list: Work lists **all employees**, and the second level is *that
   Bot's Sessions*. A projection that starts from the session set cannot express
   "a colleague I have not talked to yet".
2. **Creating a Session is eager.** `新建` (and `createSessionFromWorkspace`)
   posts `POST /v1/sessions` before the reader has typed anything, so the list
   collects empty "新会话" rows and the tenant holds sessions nobody used.
   The Owner's model: clicking a Bot opens a conversation **page** immediately;
   the Session is created **when the first message is sent**. A draft is not a
   session.
3. **There are two employee surfaces.** 员工 is both a top-level chapter (`/bots`,
   `BotsChapter` → `BotsIndex` → `BotPage` with a 226px `ObjectSpine`) and a
   tab inside 工作. Two indexes, two detail layouts, two menus, and a
   「新建精灵账号」 button on the chapter's index header that belongs to
   accounts, not to employees. Owner: 取消顶级 Bots 页；Work>Bots 承担员工管理；
   「查看员工详情」 opens the employee **in the right main panel** (the pane that
   renders `ChatView`) with top tabs `Identity | Behavior | Capabilities | Keys |
   Sessions`.

The Owner's framing is 「这是一次做减法」. This proposal is therefore written as
a **deletion list with one addition** (the all-employee roster), not as a new
surface. Everything below that adds a control must first name the control it
replaces.

## What Changes

### 1. Work's Bots tab becomes the employee roster

- The first level is **every visible employee** — `botAccess.bots()` (the same
  index the employee chapter reads today), not the set of `bot.id` values found
  in `SessionSummary[]`. Source of truth stays 「员工」 as a data fact; the Work
  tab is a consumer of it, never a second roster.
- The first level is **the unteamed section + teams**, each team listing its
  roster Bots from `botAccess.teams()`; a Bot with no team appears directly at
  level 1. The level below a Bot is **that employee's Sessions**, ordered by
  `updated_at` desc. It is the same `SessionSummary` projection the Sessions
  tab lists, filtered by `bot.id`; no second copy of rows and no second query
  shape.
- Ordering (Owner 2026-12-26): the unteamed section first, then teams by name,
  then Bots by name inside a section; Sessions keep `updated_at` desc. No
  selected-first pin and no activity key: opening a Bot or a Session, or a Bot
  reply, MUST NOT reorder the first level. An employee with zero sessions stays
  in its section and never vanishes. Archived employees do not enter the roster
  at all (Owner 2026-12-19): no switch and no count.
- Roster controls: search (name / title), the 「按最近活动」 sort label and one
  create action gated by `bot.create` + the three document keys
  (`canCreateBotIdentity`). There is no 在任 | 已归档 switch. The model-kind
  and status **filters** are deleted: two selects for a 296px panel were the
  residue of a management table, and the roster is not a table anymore.
- `last_user_message_at` stops being an ordering key. It only exists to keep the
  old projection stable; a roster does not sort itself by "who I last talked to"
  or the friend list would reshuffle under the cursor.

### 2. A Bot click opens a draft conversation page; the Session is created on send

- `SessionSummary` rows aside, Work gains a **draft** state: `{ botId, text,
  attachments? }`, held in memory (account-scoped), never persisted, never
  listed. Pressing an employee row selects it, expands its Session group and
  puts the draft page in the main pane. Pressing the row again reuses the same
  draft; nothing is created.
- The draft page is the conversation page without a session: the Bot's mark and
  name, one line saying 会话会在你发出第一条消息时创建，草稿不会入库, the
  editorial welcome (`从一件事开始`, unchanged copy), suggestions that only
  prefill (unchanged rule from `app-shell`), and the real composer dock.
- On the first send: create the Session with that `botId`, then append the
  `user.message`. The order is observable: a failed send leaves the Session
  that was created (it is honest — the row says 新会话 and the banner carries
  the reason and a retry); a failed create creates nothing and restores the
  draft text and attachments. One in-flight guard per draft (today's
  double-press guard, kept).
- Deleting the eager path: `createSessionFromWorkspace`'s "resolve the tenant's
  single active Bot and create immediately" and `resolveWorkspaceBot` are
  retired. The header's `新建` button is retired with them — a Bot row **is**
  the new-conversation entry, and a header shortcut would be a fourth
  affordance doing what the three below already do.
- **One creation act, two affordances.** Every create entry opens the *same*
  draft: the `新会话` row at the bottom of that employee's expanded session
  group, and the `新会话` button on the employee's Sessions tab. None of them
  posts a Session; both reuse one per-Bot draft, so a draft opened at one entry
  is the same draft at the next. A row click only expands/collapses its group
  (Owner 2026-12-19); there is no third create entry and no eager create.
- The draft also carries the employee entry: a quiet 「员工详情」 link beside the
  Bot's name. This is the second entry to the detail panel (the first is the
  roster row's menu), and it is the only new control the draft page adds.

### 3. The employee detail moves into Work's main panel, five top tabs

- `查看员工详情` (roster row menu, `⋯` menu, archived rows, `/bots/:id` deep link)
  renders the employee in the **main pane** — the pane that otherwise renders
  `ChatView` — instead of a chapter page next to a 226px spine.
- The five sections keep their bodies (`BotIdentitySection`,
  `BotWorkSection`, `BotCapabilitiesSection`, `BotKeysSection`, and a real
  Sessions tab) and gain one **top tab row**: `身份 | 行为 | 能力 | 密钥 | 会话`
  (en: Identity | Behavior | Capabilities | Keys | Sessions). `行为` replaces the
  section label 工作方式 — the tab row has five items and one vocabulary.
  Default tab is 身份 (the object first, its abilities after), replacing today's
  default `capabilities`.
- **One control is added, and it needs no backend.** 行为 gains a 默认思考档
  select over `DefaultReasoning`, a Bot fact the server already stores and
  validates (`internal/botteam/botteam.go:371`, `internal/harnessapi/bots.go:1009`),
  which the current web `BotWorkSection` (`web/src/screens/books/bots.tsx:1121`)
  simply does not draw. It is a UI gap, not a model change: no new field, no
  schema, no API. Everything else in 行为 keeps its field and its validation.
- **Neither 身份 nor 行为 gains inline editors for 名字 / 头衔 / 人设.** The
  identity section is the existing fact list plus the avatar editor
  (`bots.tsx:970`); `setBotField` accepts only `modelKind` and `instruction`
  (`web/src/data/bots.ts:811`), and persona is create-only — `PATCH` refuses
  `account`/`persona` outright (`internal/harnessapi/bots.go:948`). Persona
  editing stays on the existing `PersonaEditor` (`bots.tsx:2372`) and is out of
  scope, so the design does not draw a folder of inputs that the backend would
  reject.
- The `ObjectSpine` (226px, name + subtitle + five facts + five-item section list
  + actions + save hint) is deleted from this page. Its content is redistributed:
  name/subtitle/model → the panel header; the five facts (owner, persona, last
  activity, shared, status) → one compact facts strip under the tab bar, visible
  on every tab and at both widths (390 lays it out as two columns of five, never
  as four); the actions (试跑 / 共享 / ⋯) → the header's right end; the save
  hint (`BotSignoff`) → a bottom band across the panel width. Nothing is dropped
  except the duplicated navigation.
- The **Sessions tab becomes real.** Today it renders a placeholder
  (`identity.bots.sessions.title` "…将在下一版本上线"). It becomes the Bot's
  Session list — the same rows as the second level, with 新建会话, status and
  time, read-only actions (open / pin). It has no search box: the Work Sessions
  tab is the searchable flat list, and a second search in a 900px panel would be
  a duplicate surface.
- Header ends with 收起 (returns the pane to the conversation the reader came
  from) and, on 390, with a `‹ 工作` back.

### 4. The top-level employee page is deleted

- The rail loses 员工. 日常章节 becomes **工作 / 任务 / 团队** (+ 设置), on the
  desktop rail and the 390 bottom bar — the same口径 in both (one table).
- `/bots` (bare) is no longer a page: it resolves to Work with the roster
  (the roster **is** the index now). `/bots/:id` keeps naming one employee and
  resolves to Work with that employee's detail panel open. This is not a
  compatibility shim: no old page is kept alive, no alias testID, no dual
  rendering — the address family simply now names Work's two states.
- The chapter router's `bots` case, `BotsChapter`, `BotsIndex`, `BotsTable`,
  `BotsCards` and the `/bots` index testIDs (`bots-head`, `bots-index`,
  `bots-table`, `bots-index-empty`, `bots-index-error`, `bots-search`,
  `bots-kind-filter`, `bots-status-filter`) are deleted, not aliased.
- 「新建精灵账号」 (`bots-create-sprite` → `openCreateAccount("bot")`) is deleted
  outright — **it is already a second door to 身份 · 账号 → 新建账号 → 类型 精灵**
  (`accounts.tsx:294`, `openCreateAccount()` with the kind tabs shown). One
  capability keeps one home: the account dialog names all three kinds, the
  employee surface names none. The surviving account dialog's fixed-sprite note
  no longer mentions the retired Bot page; it points at 身份 · 账号 → 新建账号.
  The employee surface keeps only 新建 Bot (the Bot create dialog).
- Everything that navigated to the chapter retargets to Work with the roster:
  settings doors (`settings-open-bots`), account detail 「查看全部 N 位」, the
  teams empty state's secondary action, `session-create`'s "no/many bots"
  notice, the records link `打开 Bot` (→ employee panel), and the chat
  surface's `navigate({kind:"bot"})` sink.

### 5. Routes, panel modes and the one new route fact

- Work is one route (`/`, id `workspace`) with a **main-panel mode**:
  `conversation` (default; the open Session or a draft), `employee` (one employee's
  detail). The mode is derived from the route: `/` → conversation (draft when no
  session is open), `/bots/:id` → employee.
- The selected employee, the open draft and the open Session are view state, not
  URL state (as today: `store.activeId()` is not in the address bar). Adding
  `?bot=`/`?panel=` would be new URL surface for no deep-link requirement. Stated
  as a decision so nobody "fixes" it later by accident.
- 390: Work list → (row press) expand/collapse that employee's sessions;
  (expanded footer 新会话) draft screen / (footer 详情 or menu 查看员工详情)
  employee detail screen; every screen keeps an explicit back. The wide layout
  shows the list and the main pane at once and never reads a screen flag.

## Permission gates (one matrix, no identity enumeration)

| Surface | Gate | Without it |
|---|---|---|
| Roster list / employee detail read | `bot.read` | Work's Bots tab renders the permission face; Projects/Sessions tabs keep working |
| Second-level Sessions, employee Sessions tab | `session.read` | that group shows the permission line, roster still usable |
| Draft page + first send | `session.write` **and** `bot.invoke` (server authorizes `bot.invoke` on a bot-scoped create) | composer absent with the reason; 员工详情 still reachable |
| Create employee | `bot.create` + `account.manage` + `role.manage` + `profile.manage` (`canCreateBotIdentity`) | create action hidden |
| Edit / keys / archive / share | `bot.manage` / `bot.bind` / share relation | read-only note or disabled item with reason |
| Archived employee | `archived` resource | row opens detail, never a draft; server refuses a create anyway |

No `accountType`-style identity enumeration and no new permission key. The only
new *use* of a key is `bot.invoke` at the draft's first send, which the server
already requires.

## Five states (every surface, designed not defaulted)

- Roster: loading (3 skeleton rows, no empty face), empty (no employees at all →
  create), empty-after-search (clear), error (reason + request id + retry),
  permission (`bot.read`), success.
- Second level: loading (2 skeleton rows inside the group), empty (「还没有会话 ·
  发送第一条消息才创建」), error (inline line + retry, the group stays open),
  permission (`session.read`).
- Draft: ready (the draft is the empty state), write-denied (`session.write`
  permission face, no Composer), create/message-failed (banner above the
  Composer, text/attachments preserved, retry). An archived/decision employee
  is redirected to read-only detail and never reaches a draft; a caller without
  `bot.read` sees the roster/detail permission face first (`evidence/report.json`
  `states` records all 18 rows).
- Employee detail: loading, not-found (deleted/foreign id → 这个员工不在你的名单里),
  error, permission, archived (read-only band + every write disabled with reason).
- Stale/duplicate: a second tab archiving the employee while the detail is open →
  reload band, not a silent overwrite.

## What is NOT changing

- Projects tab, Sessions tab, Pin, Project create sheet, Project × Board
  embedding (#366) — untouched. This change touches Work's Bots tab, Work's main
  pane modes, and the rail.
- `SessionSummary`, the Session list contract, `GET /v1/sessions` — untouched.
  No new route, no new field, no schema change.
- The employee section **bodies** (identity form, behavior form, capability
  matrix, key ledger) keep their components and tests; only their container
  (top tabs in the main pane) changes.
- Bot creation dialog, account creation dialog (three kinds), share sheets,
  archive dialog — untouched.
- TUI: the same code renders at `--target tui`; the roster is a list of rows, not
  a table, so the TUI target keeps working with the same testIDs it gets after
  the rename.

## Impact

- Web: `web/src/screens/work-navigation.tsx` (Bots tab → roster; draft page;
  panel mode), `web/src/data/work-navigation.ts` (roster selection/expansion,
  draft state, no `botActivityAt` ordering), `web/src/screens/books/bots.tsx`
  (index deleted; the five section bodies re-hosted in the main panel),
  `web/src/screens/books/chapters.tsx` + `shell.tsx` (rail and route), `route.ts`
  (`/bots` family resolves to Work), `web/src/data/session-create.ts`
  (eager create retired), `web/App.tsx` (main-pane mode, header contract with
  the chat surface lane), locale, tests and the evidence scripts listed in
  `migration.md`.
- Backend: none. `POST /v1/sessions` keeps its shape; the client simply stops
  calling it before a message exists. The one form control this change adds
  (默认思考档) binds a Bot field the server already stores and validates
  (`DefaultReasoning`), so it needs no schema, route or handler change either —
  it closes a UI gap, not a model gap.
- Design: `design/index.html` (this change's board), `design/IA.md`, `migration.md`.

## Risks and how the design answers them

| Risk | Answer |
|---|---|
| A Bot with zero sessions looks broken | its group is open-on-select and says 「还没有会话 · 发送第一条消息才创建」; the row is the entry, not a dead end |
| Roster ordering churn | deterministic static order (unteamed → teams by name → Bots by name); selection/expansion and activity are not keys, so the row under the cursor cannot jump |
| Two entries to the same detail (menu + draft link) | accepted and named: the menu is the list's affordance, the draft link is the object's own affordance; no header chip, no third entry |
| Employee detail owns state the old spine owned | the facts strip + bottom save band absorb it; the design board shows both |
| Deleting the 新建 button breaks muscle memory | expanding the row and pressing 「新会话」 is the one create path; 390 keeps a 44px action in the expanded group |
| The unarchived `keel-work-ia` still says "Bots = sessions' Bots" | this change's `work-roster` requirement supersedes it; archive order is written in `migration.md` (§5) |

## Archive / sequencing

`keel-work-ia` is the record of what shipped in #293. This change is the
reduction of that record. `keel-work-ia` MUST archive **before** this change
(the superseding requirement lands after the shipped one), and neither change
introduces a compatibility layer. See `migration.md` §5.
