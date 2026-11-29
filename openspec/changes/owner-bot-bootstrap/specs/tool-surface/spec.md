# tool-surface delta

## ADDED Requirements

### Requirement: Product extras are separate from the builtin surface

The model-visible **builtin** tool set MUST remain exactly the eleven tools in
the builtin contract. The product layer MAY additionally register aggregate
tools that are neither builtin tools nor plugin-published `provides.tools`
(the media family, the super-agent worker tools, and the owner administration
tool). Each product extra MUST:
- have exactly one permission declaration per action in the runtime tool
  permission catalog;
- reach a model only through the Bot's Harness whitelist (the registry alone
  does not widen a session);
- fail closed with a typed refusal when its backend or configuration is absent.

The owner extra MUST expose only `create_bot`, `create_team`, `list_bots` and
`list_teams`; it MUST NOT be added to the eleven builtin names, and its
`create_bot` gate MUST be `account.permission.grant` because it mints a new
permission subject.

#### Scenario: builtin count is unchanged
- **WHEN** the product layer registers the media, super-agent and owner extras
- **THEN** the builtin tool list still contains exactly eleven names

#### Scenario: owner extra needs its permission and Harness entry
- **WHEN** a Bot whose Harness does not list `owner` tries to call it
- **THEN** the tool is not on that Bot's model surface
- **AND** if the direct tool seam is reached, toolauth refuses it before the
  action runs
