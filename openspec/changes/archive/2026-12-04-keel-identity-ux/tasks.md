# Tasks: keel-identity-ux

## 1. Store and API

- [x] 1.1 `internal/access/builtin.go`: add `Description` to `BuiltinGroup` and
      one line per preset; keep the five stable tokens.
      Evidence: `super-admin`, `tenant-admin`, `bot-operator`, `viewer`,
      `auditor` unchanged; SelfCheck now refuses an empty description.
      `bot-operator`'s description now says it operates existing Bots and does
      not create identities; `TestBotOperatorDoesNotCreateIdentities` pins that
      it keeps `bot.create` but not `account.manage`/`role.manage`/
      `profile.manage`.
- [x] 1.2 `internal/store`: add `CreateBotWithAccountProfile` (PostgreSQL) and
      the SQLite implementation; one transaction for account + role + profile +
      bot + owner relation + `account.created`; add it to the sqlite dispatch
      interface.
      Evidence: `go test -tags sqlite ./internal/store -run
      TestSQLiteCreateBotWithAccountProfileIsAtomic` (success + duplicate
      rollback).
- [x] 1.3 `internal/harnessapi/bots.go`: accept inline `account` + `persona` on
      `POST /v1/bots`; refuse ambiguous profile/inline requests; map a
      username conflict to `fields[].field=username` and a Bot-handle conflict
      to `fields[].field=botId`; reject `account`/`persona` on PATCH.
      Evidence: `TestInlineBotCreateWritesIdentityAndRollsBackConflict`
      asserts 201, the stored account/role/profile/bot/owner relation, the
      `account.created` event, the username 409 (`code=username_taken`) field,
      the botId 409 (`code=bot_id_taken`) field, the PATCH 400 and a denied-key
      loop proving `account.manage`/`role.manage`/`profile.manage` are each
      required with their own `requiredKey`, plus identity-only (those three
      without `bot.create`) answering 403 `requiredKey=bot.create`.
- [x] 1.4 `internal/harnessapi/permission_groups.go`: include the built-in
      description in the group view.
      Evidence: `permissionGroupView.description` from `access.LookupBuiltinGroup`.
- [x] 1.5 Go tests: inline create success, duplicate username rollback,
      validation rollback, account 409 fields, preset description.
      Evidence: `TestSQLiteCreateBotWithAccountProfileIsAtomic` (store success
      + duplicate rollback); `TestInlineBotCreateWritesIdentityAndRollsBackConflict`
      (HTTP success/owner relation/account.created/username+botId 409/PATCH 400/
      document-key 403s/400 leaves no account, role, profile or bot);
      `TestAccountCreateConflictNamesUsername` (account create 409 carries
      `code=username_taken` and `fields[].field=username`);
      `TestBuiltinGroupDescriptionsInAPI` (every built-in group's API
      description equals its code-defined preset);
      `go test -tags sqlite ./internal/store ./internal/access ./internal/harnessapi`
      green.

## 2. Bot creation UI

- [x] 2.1 Extend `CreateBotInput` / `IdentityApi.createBot` / `KeelHttp` with
      optional `account` and `persona`.
- [x] 2.2 `bots.tsx`: replace the profile Select with a Markdown persona
      editor (`RichEditor` on web, `Textarea` elsewhere); add optional username
      with a name-derived default; gate the inline create on
      `bot.create` + `account.manage` + `role.manage` + `profile.manage`, and
      recheck the four keys in `canSubmit`; disable submit until name/persona/
      model are present (the username is generated when blank).
      Evidence: new `persona-editor.tsx`; TUI create test types the persona and
      creates the Bot.
- [x] 2.3 `bots.ts`: pass the inline identity; refresh the account index after
      create so the new account appears beside the Bot.
      Evidence: TUI test searches `sprite-acceptance` in the identity index.
- [x] 2.4 Fixture transport: create account + role + profile + bot in memory;
      keep duplicate checks.

## 3. Account dialog

- [x] 3.1 `accounts.tsx`: rebuild `CreateAccountDialog` around 用户 / 精灵 /
      服务 tabs on one form; password only for 用户, persona only for 精灵.
      Evidence: `account-create-kind-*` tabs; TUI switches kinds and checks the
      fields.
- [x] 3.2 Support `fixedKind` (tabs hidden) and expose an opener that the Bot
      chapter uses in 精灵 mode. A 精灵 is a real Bot and `POST /v1/bots`
      requires `bot.create` first, so the entry uses
      `canCreateSpriteAccount` = `bot.create` + `account.manage` +
      `role.manage` + `profile.manage`; the account page's 精灵 tab uses the
      same predicate, and the form explains a missing key and disables the tab.
      Evidence: `openCreateAccount("bot")`; `bots-create-sprite` and inline
      `bots-create` both use the four-key gate; the account page's 精灵 tab
      shares it; TUI fixed-mode test; harness `bot-operator` (bot.create only)
      hides both, `identity-only` (account documents without bot.create) hides
      新建精灵 and disables the account tab, `identity-bot-create` (documents +
      bot.create) shows both; `no-profile-manage` disables the 精灵 tab and
      shows the reason.
- [x] 3.3 Per-kind validation and the success face. Submit captures the
      submitted kind/username/password/persona before any await; the form is
      disabled while busy; password length counts runes.
      Evidence: 用户 shows the temporary password; TUI `create-pending` test
      asserts the tabs/inputs/regenerate/cancel are disabled while busy, then
      lets the pending request settle and asserts the success face carries the
      submitted username; wrong one-time credentials cannot be shown from a
      late signal read. Cancel and close are refused while busy, so a pending
      create cannot be closed and reopened into a double submit.
      **Blocked:** the deployment has no account-level key issuance route
      (`bot_api_keys` binds to a Bot), so 服务 cannot print a one-time key at
      creation; the dialog says so instead of inventing one. Depends on
      `keel-account-api-keys` and MUST merge before release; the spec MUST is
      not downgraded here.
- [x] 3.4 Fixture: account creation returns the view; Bot account creation
      does not need a password.

## 4. Permission groups

- [x] 4.1 `groups.tsx`: members editable for built-in groups only when the
      caller's own scopes cover every grant in the group (`grant ⊆ own`); keep
      grants read-only; refresh after add/remove.
      Evidence: TUI shows 超级管理员 has no add control (tenant admin cannot
      grant `all`), then adds/removes 陈墨 on 租户管理员 (tenant-scoped grants).
      The fixture mirrors the server's `checkGroupGrantable`.
      `TestRemoveBuiltinMembershipRequiresGrantable` covers both the account
      route and the group route: each answers 403 `grant_exceeds_own` before
      the write, leaves membership intact, then succeeds once grantable.
- [x] 4.2 `accounts.tsx`: allow removing a built-in membership from the account
      page under the same `grant ⊆ own` check as the group page.
      Evidence: account removal uses `canGrantGroupMembership`; the TUI
      consistency test shows 租户管理员 removable and 超级管理员 not removable.
- [x] 4.3 Fixture: allow built-in membership writes while mirroring the
      server's `grant ⊆ own` check (a super-admin membership is refused for a
      tenant-scoped caller); the SQLite HTTP test proves remove answers 403
      `grant_exceeds_own` before the store write and 200 after.
- [x] 4.4 `groups.tsx`: preset picker in 新建权限组 with name, description and
      grant count; choosing a preset copies its grants (no members). A preset
      whose detail is unread is not offered, and a stale selection refuses to
      create an empty group.
      Evidence: TUI reads 超级管理员/租户管理员 descriptions and creates a copy
      with 9 grants and 0 members; harness `preset-missing-detail` shows the
      preset row is absent and the blank choice remains.
- [x] 4.5 Show the preset description on the group page/index.
      Evidence: `group-preset-description`; TUI sees 部署级全权.
- [x] 4.6 `identity.ts` / `identity-api.ts` / `http.ts` / fixture: parse and
      carry `description`.

## 5. Localization

- [x] 5.1 Add `web/locales/en.json` and `web/locales/zh-CN.json`; cover the
      touched identity surfaces (`%{name}` parameters included).
      Evidence: `nsh check` generates `translations.d.ts` with both locales and
      all keys.
- [x] 5.2 Add `web/src/ui/locale.ts` (storage key `keel:locale`, system /
      zh-CN / en) and restore it at boot in `App.tsx`.
- [x] 5.3 Settings → 外观: language preference control with immediate
      `setLocale`.
      Evidence: TUI switches English → 中文 and the same page updates.
- [x] 5.4 Replace the delivered identity/account/Bot/permission group and
      Settings → Appearance copy with `t(key)`; update `groupDisplayName`,
      `accountKindLabel`, capability names, risk/scope/domain labels and
      relative dates.
      Evidence: `i18n-english.tui.test.tsx` covers the accounts page, account
      capabilities, permission groups page, Settings → Appearance and the Bot
      index plus identity/work/keys/sessions/try-run; the dump of those English
      pages contains Chinese only in fixture data (person, Bot, custom-group
      and key labels), server/audit prose and the five exact global system-bar
      chrome nodes on TUI (filtered as whole nodes, so a delivered surface is
      still checked). `formatWhen` uses the effective `locale()`, so web rows
      render English months after `setLocale("en")`.
- [x] 5.5 Dead keys removed; `en.json` no longer contains Chinese except the
      language label "中文". `groupDisplayName` treats localized labels as
      aliases only for groups the server marks builtin. This change's identity,
      accounts, Bot index/detail identity+captures, permission groups and
      Settings appearance surfaces are keyed; workspace, board, teams, records,
      plugins, skills and the rest of Settings remain the migration path and
      are not claimed as translated.

## 6. Tests and evidence

- [x] 6.1 TUI: Bot create with inline persona (empty submit disabled; filled
      submit opens the new Bot; duplicate name, duplicate username and invalid
      username each keep the dialog and draft with the mapped message).
      Evidence: the success test also finds the new account in the identity
      index; the attribution test covers `bot_name_taken`, `username_taken` and
      a 400 `invalid_username` field and asserts the concrete draft values.
      A 403 test asserts the form names `requiredKey` (`role.manage`). The
      SQLite test covers the server rollback and asserts accounts, roles,
      profiles and bots are unchanged after a 400.
- [x] 6.2 TUI: account tabs and fixed 精灵 mode.
- [x] 6.3 TUI: add/remove a member on a built-in group; grants stay read-only.
- [x] 6.4 TUI: preset picker names and descriptions; English locale smoke with
      `afterEach` restoring the locale and removing `keel:locale` from storage in
      `books`, `bots-teams` and `identity.test.ts`.
- [x] 6.5 Go tests (`go test -tags sqlite ./internal/store ./internal/access
      ./internal/harnessapi`), `nsh check`, targeted `nsh test --target tui`.
      Evidence:
      - `nsh check` exit 0.
      - `nsh test --target tui src/screens/books/books.tui.test.tsx` 33/33.
      - `nsh test --target tui src/screens/books/bots-teams.tui.test.tsx` 29/29.
      - `nsh test --target tui src/screens/books/i18n-english.tui.test.tsx` 7/7.
      - `nsh test --target web src/screens/books/i18n-english.tui.test.tsx` 7/7
        (Bot key dates render English months through `locale()`).
      - `nsh test src/screens/books/i18n-english.tui.test.tsx` 7/7 (headless).
      - `nsh test --target web --filter "新建 Bot 提交中" .../bots-teams.tui.test.tsx`
        1/1 (RichEditor `editable=false` refuses typing while busy).
      - `nsh test --target web --filter "人设直接写在表单里" .../bots-teams.tui.test.tsx`
        1/1 (after create the Dialog is closed and the new Bot detail is shown).
      - `nsh test --target web --filter "新建账号成功" .../books.tui.test.tsx`
        1/1 (View account closes the Dialog and lands on the account page).
      - `nsh test --target tui src/screens/settings-models.test.tsx` 20/20.
      - `nsh test --target tui src/screens/books/task-panel.tui.test.tsx` 9/9.
      - `nsh test --target tui src/data/identity.test.ts` 10/10.
      - `nsh test --target tui src/data/bots.test.ts` 3/3.
      - `go test -tags sqlite ./internal/store ./internal/access
        ./internal/harnessapi` green.
- [x] 6.6 Screenshots: `web/scripts/identity-evidence.mjs` regenerates the full
      identity evidence set from a packaged web build on the fixture transport
      (41 shots / 17 steps, 0 failed checks, 0 errors; report at
      `openspec/changes/keel-identity-ux/evidence/index.html`), including
      `.../screens/id-04-bot-detail-after-create-1440.png` (the new Bot detail
      opens after creation instead of staying on the index),
      `.../id-36-group-super-admin-members-390.png` (full grant⊆own refusal) and
      English locale checks on the identity/accounts/groups surfaces. The 390
      disable-impact wrap remains covered by
      `openspec/changes/archive/2026-12-03-keel-account-api-keys/evidence/screens/ak-09-service-keys-panel-390.png`.
      Remaining P2: the service-key loading/empty/error/permission states cannot
      be injected by the current fixture, so only their implemented code paths
      are reviewed, not screenshotted.

## 7. Deliberately deferred / blocked

- **Blocked (dependency):** account-level API keys for 服务 (and a 精灵
  created from the account page without a Bot). `bot_api_keys` requires a
  `bot_id`, so the dialog cannot print a one-time key for those kinds. This
  depends on `keel-account-api-keys` and MUST merge before release; the spec's
  MUST is not downgraded in this branch.
- Full-app translation of the workspace/board/teams/records/plugins/skills
  screens (their strings remain hardcoded for now; the locale foundation is in
  place and those files are the migration path).
- Translating server-generated audit summaries and API error prose.
- A full rich-text toolbar beyond NSH `RichEditor`'s starter kit.
- Evidence review fixes: Bot creation closes the Dialog and then navigates
  after the modal history entry settles, so `/bots/<id>` is not popped back to
  the index; 查看账号 follows the same order. The sprite create awaits a
  bots/accounts refresh (fixture has no identity event stream). The 390px
  member-refusal and disable-impact sentences wrap. English coverage now spans
  the delivered identity/accounts/Bot/permission/Settings-appearance surfaces.
- Selected P2s fixed in this branch: fixture duplicate-name-before-write and
  case-insensitive username, distinct botId conflict field, memoized default
  username, Bot-create busy guard with every input/cancel disabled, close and
  cancel refused while a create is pending (no close/reopen double submit),
  `create-pending` resolving to a snapshot-built success face, create-only PATCH
  rejection, account 409 username field, rune-length password, narrowed builtin
  label aliases, dead locale keys removed, locale test restore in books,
  bots-teams and identity tests. Other P2s remain follow-ups.
