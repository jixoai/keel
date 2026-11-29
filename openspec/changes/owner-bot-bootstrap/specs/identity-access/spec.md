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

Provisioning MUST be idempotent and MUST NOT overwrite an existing Bot with the
handle `owner`. A deployment without a complete default model MUST leave the
Owner Bot unprovisioned, report why, and retry on a later boot after model
configuration.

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

#### Scenario: existing owner Bot
- **WHEN** a Bot with handle `owner` already exists
- **THEN** provisioning leaves that Bot and its account/profile unchanged
