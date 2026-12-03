# identity-ux Specification

## Purpose

Define the identity-facing product contracts this change introduces: one-flow
Bot creation, one account dialog for the three account kinds, editable
membership on built-in permission groups, and preset choices that explain
themselves.

## ADDED Requirements

### Requirement: Bot creation creates its identity in one flow

Creating a Bot MUST be possible without a pre-existing Profile. The create
request MUST accept an inline account (`username`, optional `displayName`) and
persona (`name`, `instruction` Markdown). The server MUST create the Bot
account, the persona Role, the Profile (account + role), the Bot and the Bot's
owner relation in one transaction. A failure of any part MUST leave none of the
rows behind. The connection MUST also keep accepting an existing `profileId`
for rebinding and compatibility paths; a request naming both MUST be refused.

Inline create writes an Account, Role and Profile, so it MUST require
`bot.create` plus `account.manage`, `role.manage` and `profile.manage`; the UI
MUST gate the inline flow on all four. The built-in `bot-operator` preset
carries `bot.create` but not the three document keys, so it MUST NOT be offered
an identity-create flow (its description states that it does not create
identities). The `profileId` path keeps requiring `bot.create` only for API
compatibility, but the UI MUST NOT expose it.

#### Scenario: first Bot on an empty deployment
- **WHEN** an account holding `bot.create`, `account.manage`, `role.manage` and `profile.manage` posts a Bot with inline account and persona
- **THEN** the response is 201 with the Bot, its account and its profile
- **AND** the Bot appears in the Bot list and the account appears in the account list
- **AND** the persona Markdown is stored as the Role instruction

#### Scenario: an operator without document keys cannot create an identity
- **WHEN** an account holding `bot.create` but missing `account.manage`, `role.manage` or `profile.manage` posts an inline identity
- **THEN** the response is 403 naming the missing document key
- **AND** no Bot, account, role or profile row is created
- **AND** the UI does not offer the inline create action to that account

#### Scenario: duplicate username rolls back
- **WHEN** the inline account username already exists in the tenant
- **THEN** the response is 409 naming the username
- **AND** no Bot, account, role or profile row is created

#### Scenario: partial validation failure creates nothing
- **WHEN** the inline account, persona or Bot fails validation
- **THEN** the response is 400 with field errors
- **AND** the transaction is rolled back

### Requirement: Bot create dialog edits the persona directly

The Bot create dialog MUST replace the profile Select with a Markdown persona
editor. The web target MUST use NSH `RichEditor`; terminal and native hosts MUST
use the native text area. No webview or browser-only editor MAY be required.
The form MUST show name, optional username, persona, model kind and default
model, and MUST require name, username, persona and model.

#### Scenario: persona is part of creation
- **WHEN** the reader fills a Bot name and persona and submits
- **THEN** the created Bot's Role instruction equals the Markdown persona
- **AND** the dialog closes and opens the new Bot

#### Scenario: failure keeps the draft
- **WHEN** creation fails (for example the username is taken)
- **THEN** the dialog stays open with the entered name, username and persona
- **AND** the failure is shown once, in words

### Requirement: New account dialog has three kinds on one form

The new-account dialog MUST present 用户 / 精灵 / 服务 as top tabs and MUST be
one component, not per-kind forks.

- 用户 MUST require username and password (human login).
- 精灵 MUST require username and persona; the account is a Bot account that
  signs in with an issued key, never a password.
- 服务 MUST require username; it has no profile and signs in with an issued key.
- The success face MUST show the one-time credential (temporary password or
  issued key) once.

The dialog MUST accept a fixed kind. When fixed, the type switch MUST be hidden
and the kind MUST not be changeable. Opening the dialog from the Bot chapter
MUST fix it to 精灵.

#### Scenario: tabs switch the fields
- **WHEN** the reader switches 用户 → 精灵 → 服务
- **THEN** password appears only for 用户 and persona appears only for 精灵
- **AND** submitting validates the fields of the selected kind only

#### Scenario: fixed sprite mode
- **WHEN** the Bot chapter opens the account dialog
- **THEN** the kind is 精灵 and the tabs are not shown
- **AND** the form cannot be switched to 用户 or 服务

### Requirement: Built-in group membership is editable

Built-in permission groups MUST keep read-only names and grants. Adding and
removing a membership both confer the whole group, so both MUST require the
caller to hold `account.permission.grant` and to have an effective grant set
that covers every grant in the group (`grant ⊆ own`). A caller below any grant
MUST be refused with `grant_exceeds_own`, and no membership write may happen.
The group page MUST show 添加成员 and 移除 only when that caller can grant the
group's full set; the account page MUST apply the same condition. The fixture
transport MUST mirror the server's refusal. After a mutation the UI MUST
re-read the group and the index.

#### Scenario: add a member to a built-in group
- **WHEN** a reader whose own grants cover every grant in the group adds an account
- **THEN** the member appears in the roster
- **AND** the group's member count refreshes

#### Scenario: remove a member from a built-in group
- **WHEN** a reader whose own grants cover every grant in the group removes a member
- **THEN** the member disappears from the roster
- **AND** the grants section stays read-only

#### Scenario: a tenant admin cannot edit a super-admin membership
- **WHEN** an account holding tenant-scoped grants tries to add or remove a member of the super-admin group
- **THEN** the response is 403 `grant_exceeds_own`
- **AND** the roster is unchanged
- **AND** the group page and the account page show no add or remove affordance for it

#### Scenario: grants remain locked
- **WHEN** the reader presses a scope control on a built-in group
- **THEN** no grant write is offered
- **AND** 另存为副本 remains the customization path

### Requirement: Presets carry a human-readable description

Each built-in preset MUST have a stable token, a localized display name and a
one-line description of what it is for. The permission-group API MUST return
the description for built-in groups. The preset picker MUST show name,
description and grant count for each choice, not just the token.

#### Scenario: picker explains each preset
- **WHEN** the reader opens 新建权限组
- **THEN** every built-in preset is listed with its name and description
- **AND** choosing one creates a custom group carrying its grants
- **AND** the new group starts with no members

#### Scenario: descriptions survive reload
- **WHEN** the permission-group list is re-read
- **THEN** each built-in summary still carries its description
- **AND** custom groups keep their own name and no invented description
