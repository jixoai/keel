# client-shell Specification

## ADDED Requirements

### Requirement: The workspace chat surface is the embeddable component

The Keel workspace MUST render `KeelHarnessChatView` in its conversation slot
instead of a workspace-only conversation screen. The app MUST pass its own
`onNavigate` sink, the layout word derived from its single-column breakpoint,
and MUST leave every opt-in visibility entry, collaboration mode, composer
override and read-only flag at the component's defaults. The app's header,
sidebar, status pane, session list, settings, plugins and chapter routes MUST
remain the shell's own.

#### Scenario: workspace unchanged
- **WHEN** the reader opens the Keel workspace at 1440 or 390
- **THEN** the same header, sidebar/list, conversation, composer, approvals and
  status pane appear as before; no collaboration rail or navigation row is
  added

#### Scenario: one navigation sink
- **WHEN** a chat navigation entry is pressed in the Keel app
- **THEN** the app's sink maps the intent to the existing store route; the
  component itself performs no route read or write
