# provider-add-flow delta (keel-provider-file-import)

<!--
The parent capability (provider-add-flow) still lives in the active
keel-provider-add-ux change, so it is not in openspec/specs yet: a MODIFIED
requirement cannot resolve against a base spec and archive would refuse it.
This delta therefore adds the file-import requirements. They supersede the
parent's "file import is follow-up" sentence; when the parent archives, that
sentence must not be carried forward as a working constraint.
-->

## ADDED Requirements

### Requirement: Provider JSON files enter the same import pipeline

On a host with a file chooser, the 导入… step MUST offer a file action backed by the
platform's picker (NSH `Picker.pickFiles`: one file, a JSON filter, a bounded read). It
MUST NOT implement its own file input and MUST NOT read an arbitrary path. The file MUST
accept the same shapes as a paste: one provider object, an array of provider objects, or a
document with a `providers` array. A successful read MUST replace only the textarea's text
and MUST run the existing parse/preview/duplicate/save pipeline unchanged. The import step
MUST accept a desktop file drop through the same intake. Importing another application's
configuration and a partner directory remain follow-up, not a working action.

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

### Requirement: File intake failures and cancels are visible and non-destructive

A cancelled pick MUST be a normal state: no error is shown and the current text is kept.
A file that is too large, empty or unreadable, a picked file whose text is not provider
JSON, and a picker denied by the build's capabilities MUST each produce a visible error
while leaving the paste path usable. The terminal host MUST NOT render the file action and
MUST state that system file selection is unavailable, while keeping the paste path.

#### Scenario: cancelled pick

- **WHEN** the reader closes the system picker without choosing a file
- **THEN** the step keeps the current text
- **AND** no error is shown

#### Scenario: picker denied

- **WHEN** the build does not grant the `picker` capability
- **THEN** the step shows that file selection has no permission
- **AND** the reader can still paste provider JSON and continue

#### Scenario: unreadable file

- **WHEN** the chosen file is too large, empty or cannot be read
- **THEN** the step names the file and the reason
- **AND** no parse result or document write is produced

#### Scenario: terminal host

- **WHEN** the add sheet runs in a terminal
- **THEN** the import step shows no file action
- **AND** states that system file selection is unavailable
- **AND** the textarea paste path remains usable
