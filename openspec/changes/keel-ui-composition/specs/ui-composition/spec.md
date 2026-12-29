# Spec delta: ui-composition (keel-ui-composition, #717)

## ADDED Requirements

### Requirement: Weight grammar and Page-Content assembly

Every page or layer content MUST be assembled as a **Keel-Weight** or a
**Page-Content** over the grammar:

```
Keel-Weight = NSH-Solid-Glass-Component + NSH-Solid-Glass-Component|Keel-Weight
Keel-Page-Content = Keel-Weight + Keel-Weight|NSH-Solid-Glass-Component
```

A page MUST NOT contain a stray (zero-state, orphan) component or a stray state
machine: a screen that assembles raw sg atoms with ad-hoc local state instead of
a Weight is a violation. Layout (Shell, routing, responsive framework) MUST come
from the NSH-Solid-Glass official shells and layout primitives; Keel MUST NOT
re-invent layout.

#### Scenario: screen composes Weights only
- **WHEN** a screen renders its content
- **THEN** every child is a Keel-Weight (or a documented sg atom used directly in a Page-Content)
- **AND** no stray `signal` state machine lives inside the screen file

#### Scenario: layout from sg
- **WHEN** a route needs shell, sidebar, responsive breakpoints or drawers
- **THEN** it uses the sg official shell/layout contracts (or an upstream sg issue when a capability is missing)
- **AND** Keel does not hand-roll its own layout shell

### Requirement: State machine per Weight

Every Keel-Weight MUST declare its UI state machine in one pure module:
states, events, transitions (and effects/guards), with table-driven unit tests.
The component MUST only consume state and dispatch events; it MUST NOT hold
parallel ad-hoc flags that bypass the machine. Async/IO effects live behind an
injected port so the machine stays pure and testable.

#### Scenario: machine drives the component
- **WHEN** a Weight receives an event (press, load result, error, permission)
- **THEN** the machine transitions deterministically and the rendered state matches the machine's state
- **AND** the test drives the machine directly for every transition, including denied/error paths

#### Scenario: no stray state
- **WHEN** the composition lint scans a screen that holds local ad-hoc flags instead of a Weight machine
- **THEN** the lint reports a violation (or baseline entry), not silent pass

### Requirement: ComponentsPreview shows every Weight state with simulated data

ComponentsPreview MUST list every Keel-Weight (pages + composites + components)
and render every state of its machine with simulated data bound from real
fixtures (never fabricated bitmaps or fake shells). Page/composite coverage MUST
have UNCOVERED=0 or an explicit, enumerated, owner-assigned reason.

#### Scenario: state panel per Weight
- **WHEN** a reviewer opens ComponentsPreview and selects a Weight
- **THEN** every state declared by its machine is selectable and renders real content
- **AND** the simulated data binding comes from the real fixture/store seams

#### Scenario: coverage is honest
- **WHEN** coverage is generated
- **THEN** the report's UNCOVERED list is computed from real data
- **AND** a non-renderable Weight names its reason and owner instead of being faked
