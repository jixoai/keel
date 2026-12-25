# provider-add-flow delta (keel-provider-file-import)

<!--
The parent capability (provider-add-flow) still lives in the active
keel-provider-add-ux change, so it is not in openspec/specs yet: a MODIFIED
requirement cannot resolve against a base spec and archive would refuse it.
This delta therefore adds the file-import requirements. The parent's 8.2 task
is split and its "file import is follow-up" wording is updated in the same
commit, so the two changes no longer contradict each other when they archive.
-->

## Purpose

Defines the dedicated Add Provider surface and its step flow: browse a
searchable preset catalog or start a custom provider, choose a region and
endpoint, enter a credential without echoing it, probe the upstream through the
existing server contract, choose models, save, and recover cleanly when the
reader leaves. It also defines duplicate validation, copy/add-another, the five
states and accessibility. The stored document and wire contracts are unchanged.

## ADDED Requirements

### Requirement: Provider JSON files enter the same import pipeline

On a host with a file chooser, the 导入… step MUST offer a file action backed by
the platform's picker (NSH `Picker.pickFiles`: one file, a JSON filter, a
bounded read). It MUST NOT implement its own file input and MUST NOT read an
arbitrary path. The file MUST accept the same shapes as a paste, and a
successful read MUST replace only the textarea's text and MUST run the existing
parse/preview/duplicate/save pipeline unchanged. A web file drop MUST enter the
same intake.

#### Scenario: pick a provider file

- **WHEN** the reader picks a JSON file containing one provider object, an array, or a
  document with `providers`
- **THEN** the step shows the file name
- **AND** the preview lists the valid rows exactly as a paste would
- **AND** one save appends the valid rows to the document

#### Scenario: duplicate id from a file

- **WHEN** a picked file carries an id already used by another provider
- **THEN** the step lists the duplicate error
- **AND** the save action stays disabled

### Requirement: Native drops name the file action

A native desktop drop carries only file URIs in NSH 0.8.1: the step MUST NOT
offer a drag promise there, and if such a drop arrives it MUST show a visible
reason naming the file action instead of ignoring it. Importing another
application's configuration and a partner directory remain follow-up, not a
working action.

#### Scenario: native drop with paths only

- **WHEN** a native desktop drop arrives with file URIs but no file bytes
- **THEN** the step shows a visible reason naming the file action
- **AND** the current text is unchanged

### Requirement: File intake failures and cancels are visible and non-destructive

A cancelled pick MUST be a normal state: no error is shown and the current text is kept.
A file that is too large (including one the host marked `read`), an empty file, a picked
file whose text is not provider JSON, and a picker denied by the build's capabilities MUST
each produce a visible error while leaving the paste path usable. A file the host hands
over but whose bytes cannot then be read MUST also produce a visible error.

#### Scenario: cancelled pick

- **WHEN** the reader closes the system picker without choosing a file
- **THEN** the step keeps the current text
- **AND** no error is shown

#### Scenario: picker denied

- **WHEN** the build does not grant the `picker` capability
- **THEN** the step shows that file selection has no permission
- **AND** the reader can still paste provider JSON and continue

#### Scenario: too large or empty file

- **WHEN** the chosen file is over the read cap or empty
- **THEN** the step names the file and the reason
- **AND** no parse result or document write is produced

### Requirement: Native and terminal hosts handle unreadable files and unavailable pickers

A native picker that cannot read the chosen file reports no file at all (NSH omits it),
so that case is indistinguishable from a cancel at this layer: the step MUST keep its
content and show no error. The terminal host MUST NOT render the file action and MUST
state that system file selection is unavailable, while keeping the paste path.

#### Scenario: native picker cannot read the chosen file

- **WHEN** the native picker cannot read the file the reader chose
- **THEN** it reports no file (as a cancel)
- **AND** the step keeps its content and shows no error

#### Scenario: terminal host

- **WHEN** the add sheet runs in a terminal
- **THEN** the import step shows no file action
- **AND** states that system file selection is unavailable
- **AND** the textarea paste path remains usable
