# Composer dock controls Specification

## Purpose

The composer dock ("对话框") carries the three conversation controls the Owner
asked for in #745: the session's model entry (moved out of the top header),
the session's context capacity readout, and the per-session access mode
(完全访问 / 自动 / 询问). Each is an honest, state-machine-driven control: it
reads real server facts, writes through the real contract, and shows an
unknown / unsupported / error face instead of inventing a value.

## ADDED Requirements

### Requirement: Model switching lives in the composer dock

`SessionModelChip` MUST NOT render in the shell header (`WorkspaceHeaderActions`
in `web/App.tsx`). The composer dock MUST provide a model control
(`composer-model-chip`, `composer-model-button`) that opens the existing
`SessionModelPicker` dialog through `openModelPicker()`. The picker dialog,
its `model-picker` machine and its settings action MUST stay unchanged; the
command palette entry MAY stay.

#### Scenario: header has no model chip

- **WHEN** a session is open at 1280 or 390
- **THEN** `workspace-header-actions` renders no `session-model-chip`
- **AND** the single-column shell subtitle still shows the effective model name

#### Scenario: composer opens the picker

- **WHEN** the user presses the composer model control
- **THEN** `session-model-picker` opens with the existing session/tenant
  comparison, reset and surface-switch states
- **AND** choosing a model marks the session current and the composer chip
  shows the new name

### Requirement: Context capacity is shown truthfully

The composer dock MUST show `composer-context` from real data: used = the open
session's latest turn `runSummary.contextTokens` (else the latest completed
assistant answer's usage context tokens); window = the effective model's
`properties.contextWindow`. Known facts render used, window, remaining and a
kit `Progress` percentage. Unknown facts MUST render `—` and no meter.

#### Scenario: known usage

- **WHEN** the latest run reported `context.tokens = 1640` and the effective
  model declares `contextWindow = 128000`
- **THEN** the readout shows used 1.6k, window 128k, remaining ~126.4k and 1%
- **AND** the accessible label names all three facts

#### Scenario: unknown usage or window

- **WHEN** no run reported context tokens or the effective model declares no
  context window
- **THEN** the readout shows `—`, renders no meter and explains why

### Requirement: Access mode control is wired to the server contract

The composer dock MUST provide `composer-access-mode` with options
`composer-access-mode-full`, `composer-access-mode-auto`,
`composer-access-mode-ask` labelled 完全访问 / 自动 / 询问. It MUST read the
session's `accessMode` from `GET /v1/sessions/{id}` and write it via
`PATCH /v1/sessions/{id}/access-mode`.

#### Scenario: change is persisted

- **WHEN** the user picks 完全访问
- **THEN** the client sends `PATCH {"accessMode":"full"}`, the server persists
  `full` and answers it, and reopening the session reads `full` back

### Requirement: Access mode control shows honest failure faces

A failed write MUST keep the previous value and surface the server message.
Loading and unsupported transports MUST render disabled honest faces, never
an editable no-op control.

#### Scenario: rejected write keeps the old value

- **WHEN** the write fails (403, 400 or 5xx)
- **THEN** the control shows the previous mode and the server's error message

#### Scenario: unsupported deployment is honest

- **WHEN** the transport has no access-mode route
- **THEN** the control is disabled and says this deployment does not support
  access mode

### Requirement: Composer dock controls follow the Weight doctrine

Each access-mode and context-capacity control MUST derive its rendered state
from a pure Weight machine (`web/src/weights/workspace-chat/`) consumed through
the domain runtime controller; no screen or Weight component declares a local
`signal`. New machines MUST be declared in the workspace-chat manifest with
every state mapped to a solid-glass `PreviewStateId` and have TUI coverage.

#### Scenario: manifest and machine agree

- **WHEN** `node scripts/gen-weight-registry.mjs --check` and the composition
  lint run
- **THEN** every new Weight machine state is mapped in the manifest and no
  Weight declares a local signal

### Requirement: Control geometry stays inside the composer shell

The composer dock controls MUST fit inside `composer-surface` at 1280, 768 and
390 without clipping or growing the single-row narrow composer shell beyond its
existing budget.

#### Scenario: 390 and 768 fit

- **WHEN** the composer renders at 390×844 and 768×900
- **THEN** every dock control stays within the composer shell and is not
  clipped; the 768 busy toolbar keeps its single-row height budget
