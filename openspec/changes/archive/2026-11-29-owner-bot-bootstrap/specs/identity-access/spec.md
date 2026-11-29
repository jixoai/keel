# identity-access delta

## ADDED Requirements

### Requirement: First boot provisions an Owner Bot

A deployment with no Bots MUST provision one independent `Owner Bot` for the
first admin, so the operator can create further Bots and TeamBots without first
assembling an Account, Role and Profile by hand.

The Owner Bot MUST:
- be owned by its own `kind=bot` Account, not by the human super-admin Account;
- have a Role and Profile, the stable handle `owner`, and the display name
  `Owner Bot`;
- belong to the built-in `tenant-admin` permission group and carry every
  tenant-scope permission in its Harness narrowing;
- carry the deployment's complete default model and the tools its assembly
  serves at provisioning time;
- never receive the super-admin flag or cross-tenant authority.

Provisioning MUST be idempotent and MUST NOT overwrite an operator-created Bot
with the handle `owner`. A Bot this seed created (identified by the
deterministic Account/Profile ids) MAY be reconciled on boot: its tool and
permission snapshots and reserved Role instruction follow the current assembly,
and an incomplete or zero-config fake model is replaced by the complete current
default. A different Profile/Account under the same handle is operator-managed
and stays untouched. Archived Owner Bots stay archived. A deployment without a
complete default model MUST leave the Owner Bot unprovisioned, report why, and
retry on a later boot after model configuration.

#### Scenario: first boot with a default model
- **WHEN** a tenant has a first admin and a complete default model but no `owner` Bot
- **THEN** the next serve/boot creates the Owner Bot account, Role, Profile,
  group membership and Bot, and the Bot is visible through `GET /v1/bots`
- **AND** its account is a Bot account, not the super-admin account
- **AND** its effective permissions are the tenant-admin grants ∩ its Harness

#### Scenario: no default model
- **WHEN** the tenant has no complete default model at boot
- **THEN** the Owner Bot is not created and the boot stays available for admin
  configuration
- **AND** a later boot after a default model is configured retries the same
  idempotent provisioning

#### Scenario: operator-created owner Bot
- **WHEN** a Bot with handle `owner` exists with a Profile other than the
  deterministic seed Profile
- **THEN** provisioning leaves that Bot and its account/profile unchanged

#### Scenario: seeded owner Bot upgrade
- **WHEN** the deterministic seeded Owner Bot exists from an earlier assembly
- **THEN** the next boot reconciles its Harness tools, tenant permissions,
  instruction and (when incomplete) default model
- **AND** the Bot's name, Profile, Account and any complete custom model are
  preserved

### Requirement: Owner Bot has a model-callable roster path

The deployment MUST register a product-extra aggregate tool named `owner` whose
closed actions are `create_bot`, `create_team`, `list_bots` and `list_teams`.
The tool MUST resolve the caller from the session ownership tuple (never from
model-supplied tenant/account fields) and MUST gate every action through the
permission registry.

`create_bot` MUST create an independent `kind=bot` Account, Role, Profile and
Bot, plus the creator's owner relation. All validation and permission checks
MUST happen before the first write. The new Bot's model defaults to the caller
Bot's complete default model; its tool list defaults to the builtin surface the
deployment actually serves; its permission grants default to none. Every
explicitly requested permission key MUST already be held by the caller at its
effective scope, and the new grant MUST use that scope capped at tenant; the
tool MUST refuse an unknown key or a key the caller does not hold. A Bot MUST
never receive cross-tenant (`all`) authority, even when a deployment super
admin calls the tool. The tool MUST also require the account, Role, Profile and
Bot creation keys, so a caller that can only attach an existing Profile cannot
mint a new permission subject.

`create_team` MUST accept only existing, non-archived Bots whose `bot.invoke`
the caller holds, MUST require at least one captain, and MUST seal the TeamBot
content before the write.

#### Scenario: Owner Bot creates a worker Bot
- **WHEN** the Owner Bot calls `owner` with `action=create_bot`, a name and a
  subset of its own permissions
- **THEN** a new independent bot account, Role, Profile and Bot are created
- **AND** the caller becomes an owner of the new Bot
- **AND** the new Bot's Harness permissions equal the requested subset and its
  grants use the caller's effective scopes

#### Scenario: permission escalation is refused
- **WHEN** `create_bot` requests a key the caller does not hold, or an unknown
  key
- **THEN** no account, Role, Profile, Bot or grant is written
- **AND** the model receives a typed `permission_denied` or
  `invalid_arguments` result

#### Scenario: Owner Bot creates a TeamBot
- **WHEN** the Owner Bot calls `owner` with `action=create_team`, a mission and
  a roster of Bots it may invoke
- **THEN** a sealed TeamBot with that roster is created and the caller owns it
- **AND** an archived or non-invocable roster member is refused
