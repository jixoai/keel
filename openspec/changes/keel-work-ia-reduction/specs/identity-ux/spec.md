
# Spec delta: identity-ux (keel-work-ia-reduction)

## MODIFIED Requirements

### Requirement: New account dialog has three kinds on one form

The new-account dialog MUST present 用户 / 精灵 / 服务 as top tabs and MUST be
one component, not per-kind forks.

- 用户 MUST require username and password (human login).
- 精灵 MUST require username and persona; the account is a Bot account that
  signs in with an issued key, never a password.
- 服务 MUST require username; it has no profile and signs in with an issued key.
- The success face MUST show the one-time credential (temporary password or
  issued key) once.

The dialog MUST keep one entry: 身份 · 账号 → 新建账号 with the kind tabs. The
fixed-kind capability MAY stay in the component, but no product surface MUST
open it with a fixed kind to bypass the tabs; in particular the employee roster
MUST NOT offer a sprite-account action (its own 新建 Bot is the Bot create
dialog, a different flow).

#### Scenario: tabs switch the fields
- **WHEN** the reader switches 用户 → 精灵 → 服务
- **THEN** password appears only for 用户 and persona appears only for 精灵
- **AND** submitting validates the fields of the selected kind only

#### Scenario: fixed sprite mode
- **WHEN** the reader opens 新建账号 from 身份 · 账号
- **THEN** the kind tabs are shown and 精灵 is selectable in place
- **AND** no product surface opens this dialog with a pre-fixed kind
