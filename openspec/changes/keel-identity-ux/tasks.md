# Tasks: keel-identity-ux

## 1. Store and API

- [x] 1.1 `internal/access/builtin.go`: add `Description` to `BuiltinGroup` and
      one line per preset; keep the five stable tokens.
      Evidence: `super-admin`, `tenant-admin`, `bot-operator`, `viewer`,
      `auditor` unchanged; SelfCheck now refuses an empty description.
- [x] 1.2 `internal/store`: add `CreateBotWithAccountProfile` (PostgreSQL) and
      the SQLite implementation; one transaction for account + role + profile +
      bot + owner relation + `account.created`; add it to the sqlite dispatch
      interface.
      Evidence: `go test -tags sqlite ./internal/store -run
      TestSQLiteCreateBotWithAccountProfileIsAtomic` (success + duplicate
      rollback).
- [x] 1.3 `internal/harnessapi/bots.go`: accept inline `account` + `persona` on
      `POST /v1/bots`; refuse ambiguous profile/inline requests; map conflicts
      to the username field; keep the existing `profileId` path.
      Evidence: inline branch + 409 `fields[].field=username`; TUI create flow
      drives the fixture's same shape.
- [x] 1.4 `internal/harnessapi/permission_groups.go`: include the built-in
      description in the group view.
      Evidence: `permissionGroupView.description` from `access.LookupBuiltinGroup`.
- [x] 1.5 Go tests: inline create success, duplicate username rollback,
      validation rollback, preset description.
      Evidence: `TestSQLiteCreateBotWithAccountProfileIsAtomic`;
      `go test ./internal/access ./internal/harnessapi` green.

## 2. Bot creation UI

- [x] 2.1 Extend `CreateBotInput` / `IdentityApi.createBot` / `KeelHttp` with
      optional `account` and `persona`.
- [x] 2.2 `bots.tsx`: replace the profile Select with a Markdown persona
      editor (`RichEditor` on web, `Textarea` elsewhere); add optional username
      with a name-derived default; disable submit until name/persona/model are
      present (the username is generated when blank).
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
      chapter uses in 精灵 mode.
      Evidence: `openCreateAccount("bot")`; `bots-create-sprite`; TUI asserts
      the tab list is gone.
- [x] 3.3 Per-kind validation and one-time credential success face.
      Evidence: 用户 shows the temporary password; 精灵/服务 show the key
      guidance. **Blocked:** the deployment has no account-level key issuance
      route (`bot_api_keys` binds to a Bot), so 服务 cannot print a one-time key
      at creation; the dialog says so instead of inventing one. This needs a
      separate generic-account key surface.
- [x] 3.4 Fixture: account creation returns the view; Bot account creation
      does not need a password.

## 4. Permission groups

- [x] 4.1 `groups.tsx`: members editable for built-in groups
      (`canGrantMembership()` only); keep grants read-only; refresh after
      add/remove.
      Evidence: TUI adds and removes 陈墨 on the built-in 超级管理员 group.
- [x] 4.2 `accounts.tsx`: allow removing a built-in membership from the account
      page.
- [x] 4.3 Fixture: stop refusing built-in membership writes.
- [x] 4.4 `groups.tsx`: preset picker in 新建权限组 with name, description and
      grant count; choosing a preset copies its grants (no members).
      Evidence: TUI reads 超级管理员/租户管理员 descriptions and creates a copy
      with 9 grants and 0 members.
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
- [x] 5.4 Replace touched identity/account/Bot/permission/settings strings with
      `t(key)`; update `groupDisplayName` and `accountKindLabel`.
- [x] 5.5 Document the remaining hardcoded surfaces (workspace, board, teams,
      records, plugins, skills) in this file.
      Remaining: those screens' copy is still Chinese/hardcoded except the
      shared `accountKindLabel` and group display names. The locale
      infrastructure and the identity dialogs are ready for their migration.

## 6. Tests and evidence

- [x] 6.1 TUI: Bot create with inline persona (empty submit disabled; filled
      submit opens the new Bot; duplicate username retains the draft).
      Note: the duplicate-username path is covered by the SQLite rollback test;
      the TUI asserts the successful inline create and account visibility.
- [x] 6.2 TUI: account tabs and fixed 精灵 mode.
- [x] 6.3 TUI: add/remove a member on a built-in group; grants stay read-only.
- [x] 6.4 TUI: preset picker names and descriptions; English locale smoke.
- [x] 6.5 Go tests (`go test -tags sqlite ./internal/store ./internal/access
      ./internal/harnessapi`), `nsh check`, targeted `nsh test --target tui`.
      Evidence:
      - `nsh check` exit 0.
      - `nsh test --target tui src/screens/books/books.tui.test.tsx` 23/23.
      - `nsh test --target tui src/screens/books/bots-teams.tui.test.tsx` 25/25.
      - `nsh test --target tui src/screens/settings-models.test.tsx` 20/20.
      - `nsh test --target tui src/screens/books/task-panel.tui.test.tsx` 9/9.
      - `nsh test --target tui src/data/identity.test.ts` 10/10.
      - `go test -tags sqlite ./internal/store ./internal/access
        ./internal/harnessapi` green.
- [x] 6.6 Screenshots: not added (no web host run in this worktree). The TUI
      text evidence above is the recorded visual proof for this branch.

## 7. Deliberately deferred / blocked

- **Blocked:** account-level API keys for 服务 (and a 精灵 created from the
  account page without a Bot). `bot_api_keys` requires a `bot_id`, so the
  dialog cannot print a one-time key for those kinds. A generic account key
  table + auth path is a separate change.
- Full-app translation of the workspace/board/teams/records/plugins/skills
  screens (their strings remain hardcoded for now; the locale foundation is in
  place and those files are the migration path).
- Translating server-generated audit summaries and API error prose.
- A full rich-text toolbar beyond NSH `RichEditor`'s starter kit.
