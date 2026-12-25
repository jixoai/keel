# Proposal: keel-identity-ux

## Why

The identity surfaces still carry the first-generation shape: creating a Bot
requires a Profile that someone else already built; creating an account and
creating a Bot are two disconnected dialogs; built-in permission groups hide
their membership controls even though membership is the one editable part; the
five presets are bare names; and every identity string is Chinese-only.

That split produces real dead ends. A new deployment has no profiles, so
`新建 Bot` opens a form whose only identity field is an empty Select. The
account dialog can create a `bot` account but cannot attach a persona, and the
Bot dialog cannot create the account it needs. Reading the code shows the
server already considers membership editable on built-in groups
(`internal/harnessapi/permission_groups.go`), while the UI hides the button and
the development fixture returns 403 — the product contradicts its own model.

## What Changes

### 1. Bot creation is one identity flow

- `POST /v1/bots` accepts an inline identity: `account { username,
  displayName }` + `persona { name, instruction }`, in addition to the existing
  `profileId` path. Inline create requires `bot.create` plus `account.manage`,
  `role.manage` and `profile.manage`; the UI gates it on all four. The
  `profileId` compatibility path still requires only `bot.create` but stays
  unexposed in the UI.
- The built-in `bot-operator` preset carries `bot.create` (legacy path) but not
  the three document keys, so its description says it operates existing Bots and
  does not create identities; it is never offered the create flow.
- The store creates Account (kind `bot`), Role (persona Markdown), Profile,
  Bot and the owner relation in one transaction. A duplicate username, a
  duplicate bot handle or any validation failure leaves no row behind.
- The create dialog replaces the profile Select with a Markdown persona editor
  (NSH `RichEditor` on the web target; the native `Textarea` on terminal and
  native hosts, no webview). The Bot name supplies the account display name;
  the username is derived from the name and can be edited.
- A failed create reports the field-level reason (for example the username is
  taken) and the dialog stays open with the draft intact.

### 2. One account dialog, three kinds

- The new-account dialog gets top tabs: 用户 / 精灵 / 服务.
  - 用户: username + password, human login.
  - 精灵: API key (issued after creation) + identity profile (persona).
  - 服务: API key, no profile.
- The dialog keeps one component. A `fixedKind` prop locks the kind (tabs are
  hidden) when it is opened from a surface that already chose it.
- The Bot chapter exposes the same dialog in fixed 精灵 mode as its 新建精灵
  action, so the account and the Bot share one form vocabulary.
- The success face shows credentials once (temporary password for 用户; the
  issued Bot key for 精灵/服务) and never reads them back.

### 3. Localization foundation (en + zh-CN)

- Add `web/locales/en.json` and `web/locales/zh-CN.json`, loaded by NSH's
  `locales/` mechanism (`nsh/i18n`).
- Default display follows the user's preferred language; the app falls back to
  English through NSH's own lookup, and every key ships in both languages.
- Settings → 外观 gains a language preference (system / 中文 / English),
  persisted under `keel:locale` and restored at boot with `setLocale`.
- The identity, account, bot, permission and settings strings touched by this
  change move to keys. Remaining untranslated screens are documented as the
  migration path, not silently mixed into new code.

### 4. Built-in groups keep read-only grants, editable membership

- The group page shows 添加成员 / 移除 only for a group whose every grant the
  caller's own effective set covers (`grant ⊆ own`), built-in included; a
  tenant admin therefore cannot edit the super-admin group. Grants remain
  read-only; 另存为副本 stays the customization path.
- The fixture mirrors the server's `grant ⊆ own` refusal instead of accepting
  every built-in membership write.
- The account page's membership remove action applies the same condition; add
  and remove are equally checked because both confer the whole group.
- After add/remove the group detail and index are re-read (the existing store
  path already does this).

### Known gap: account-level keys

`bot_api_keys` binds every issued credential to `(account_id, bot_id)`, and
there is no generic account-key route. The 用户 kind prints its temporary
password once; the 精灵/服务 kinds can create the account (精灵 also its
Role/Profile) but cannot print a one-time API key in this change. The dialog
states that instead of inventing a credential. A generic account-key surface is
a separate change; the Bot key path is unchanged.

### 5. Presets explain themselves

- `access.BuiltinGroup` gains a one-line `Description`; the permission-group
  API returns it for built-in groups without changing names or IDs.
- `PermissionGroupSummary.description` is parsed by the web transport.
- The preset picker (新建权限组) lists each preset with its human-readable name,
  description and grant count, plus a blank starting point. Selecting a preset
  copies its grants through the existing create + grant writes.
- The five presets keep their stable tokens (`super-admin`, `tenant-admin`,
  `bot-operator`, `viewer`, `auditor`); display names and descriptions are
  localized.

## Capabilities

### New Capabilities

- `identity-ux`: one-flow Bot identity creation, the three-kind account
  dialog, built-in membership editing and explained presets.
- `localization`: locale files, language preference, fallback and the
  translation contract for touched identity surfaces.

### Modified Capabilities

- `identity-access`: the Bot create transaction now includes an optional
  inline account/role/profile; the permission-group view carries a preset
  description. Authorization semantics are unchanged (Account remains the
  permission subject; Role never grants).

## Impact

- `internal/access/builtin.go` (descriptions)
- `internal/store/{bots,accounts,identity_sqlite_dispatch,sqlite_identity}.go`
  (atomic bot identity create)
- `internal/harnessapi/{bots,permission_groups}.go` (inline create, preset
  description)
- `web/src/data/{identity,identity-api,http,fixture-identity,bots,identity-access}.ts`
- `web/src/screens/books/{accounts,bots,groups,common}.tsx`
- `web/src/screens/settings.tsx`, `web/App.tsx`, new `web/src/ui/locale.ts`
- new `web/locales/en.json`, `web/locales/zh-CN.json`
- TUI tests: `books.tui.test.tsx`, `bots-teams.tui.test.tsx`
- Go tests for the new store/API path
