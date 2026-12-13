# open-intelligent-components Delta

## MODIFIED Requirements

### Requirement: The plugin is default enabled and client-builtin

`keel.open-intelligent` MUST be registered by the client's plugin runtime before
the first render, as a built-in `keel.ui.route` chunk contribution available on
`web`, `native` and `tui`. The route MUST NOT require an inventory enable step,
and the Plugins page MUST show a default-visible entry for it that is
independent of the server inventory's loading, error or permission state.

The same plugin MAY additionally declare a builtin in-process model tool and a
`keel.ui.tool-renderer` contribution; that server-side tool is part of the
plugin, not a prerequisite for opening the catalog.

#### Scenario: fresh boot
- **WHEN** the app boots against an inventory that never mentions
  `keel.open-intelligent`
- **THEN** the Plugins page shows the built-in catalog entry
- **AND** opening it renders the catalog without a network request

#### Scenario: inventory unavailable
- **WHEN** `GET /v1/plugins` fails or is forbidden
- **THEN** the built-in entry stays visible
- **AND** the server inventory keeps its own error/permission face

## ADDED Requirements

### Requirement: One model-facing tool returns an Open Intelligent UI description

The builtin plugin MUST publish exactly one model-facing tool,
`open_intelligent_render`, in both `provides.tools` and `permissions.tools`.
Arguments are `{component, props}`. Success returns the same document in
`details` and `structuredContent`, with a model-readable `content` text. This
slice supports `Stat` only. An unknown component or invalid props returns an
error result whose `details.error` names the failure.

#### Scenario: tool is visible to the model
- **WHEN** a caller reads `GET /v1/plugins` on a deployment with the builtin
  plugin enabled
- **THEN** the response's `tools` array contains `open_intelligent_render`
- **AND** the plugin manifest's `provides.tools` and `permissions.tools` both
  contain the same name

#### Scenario: successful Stat call
- **WHEN** the model calls `open_intelligent_render` with
  `{"component":"Stat","props":{"label":"Deploys","value":"128"}}`
- **THEN** the tool result's `details.component` is `Stat`
- **AND** `details.props` is the same JSON object
- **AND** the result is not an error

#### Scenario: unsupported component
- **WHEN** the tool is called with `component: "Nope"` and otherwise valid
  props
- **THEN** the result is an error
- **AND** its text names `Nope` and the supported component `Stat`
- **AND** `details.error.code` is `unknown_component`

### Requirement: The tool renderer draws Stat and degrades readably

The client MUST register a `keel.ui.tool-renderer` contribution bound to
`open_intelligent_render` for `web`/`native`, rendering Open Intelligent `Stat`
from the tool's `{component, props}`. It MUST NOT go blank, throw, or
substitute another component; unknown components and invalid props show a
readable in-row placeholder. `tui` keeps the host's text row.

#### Scenario: bound renderer draws the returned Stat
- **WHEN** a session contains a successful `open_intelligent_render` tool result
  with `{component: "Stat", props: {label, value, …}}`
- **THEN** the conversation's tool row renders the Open Intelligent Stat card
  with those values
- **AND** the tool row is expanded by default while a ready renderer claims the
  tool

#### Scenario: unknown component negative control
- **WHEN** a tool result names a component other than `Stat`
- **THEN** the tool row shows a readable placeholder naming the unknown
  component and the supported `Stat`
- **AND** no Stat card is rendered

#### Scenario: invalid props negative control
- **WHEN** a tool result names `Stat` but `props` is missing `label` or has a
  non-string `value`
- **THEN** the tool row shows a readable invalid-props placeholder
- **AND** no Stat card is rendered