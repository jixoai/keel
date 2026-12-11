# device-sandbox

## ADDED Requirements

### Requirement: Device is the top-level sandbox

Device management MUST use a built-in SSH client; credentials and known_hosts MUST live only in device management and MUST NOT be stored in Sandbox. A Device MUST itself be represented as the top-level Sandbox (`device://<device-id>`), and OwnerBot MUST have full read/write/delete capability on the current device. Adding a Device MUST create its root Sandbox; removing a Device MUST be rejected while it still has Sandboxes.

#### Scenario: device add creates root sandbox
- **WHEN** OwnerBot runs `keel device add --name prod-1 --address ssh://deploy@10.0.4.21:22` after a successful probe
- **THEN** a Device record and a `device://prod-1` root Sandbox MUST exist
- **AND** `keel sandbox list --device prod-1` MUST show the root Sandbox
- **AND** Sandbox records MUST NOT contain any key, passphrase, or known_hosts content

#### Scenario: device remove is blocked
- **WHEN** a Device still has one or more Sandboxes
- **THEN** `keel device remove <device>` MUST fail with `device_has_sandboxes`
- **AND** the current Device MUST fail with `device_current_immutable`

### Requirement: Sandbox is configuration with one device and a parent address

A Sandbox MUST be pure configuration: exactly one `device_id`, one `parent_address` (a Device address for top-level Sandboxes, or another Sandbox address), an owning Bot, and path/command allow/deny policy plus access. A Sandbox MUST NOT be associated with more than one Device. The parent chain MUST be acyclic and the top-level parent MUST resolve to a Device. Creating or updating a Sandbox MUST reject a missing parent, a cross-device parent, a non-device top-level parent, and a parent cycle.

#### Scenario: child sandbox inherits the same device
- **WHEN** OwnerBot runs `keel sandbox create --parent device://local --name support --owner bot-owner --allow-path /srv/keel/support`
- **THEN** `sandbox://local/support` MUST be created with `device_id = local`
- **AND** its parent MUST be `device://local`

#### Scenario: cross-device parent is rejected
- **WHEN** a create/update uses a parent Sandbox on a different Device
- **THEN** the command MUST fail with `sandbox_device_mismatch`

#### Scenario: parent cycle is rejected
- **WHEN** a Sandbox update sets its parent to itself or one of its descendants
- **THEN** the command MUST fail with `sandbox_parent_cycle`

#### Scenario: top-level parent must be a device
- **WHEN** a Sandbox is created with a top-level parent that is not a Device address
- **THEN** the command MUST fail with `sandbox_parent_not_device`

### Requirement: Project, Bot and Session associations are independent tables

The system MUST store three independent association tables: `project_sandboxes(project_id, sandbox_id, access)`, `bot_sandboxes(bot_id, sandbox_id, access)`, and `session_sandboxes(session_id, sandbox_id)`. Project association MUST be an authorization group for member Bots, not ownership; a Bot MAY receive extra Sandboxes outside any Project; a Session MUST explicitly select the Sandboxes Bash may use. Removing a Project association MUST NOT delete the Sandbox, and MUST NOT remove a Bot's extra grant or a Session's explicit row unless that operation is separately requested.

#### Scenario: project association does not derive bot or session rows
- **WHEN** `keel project sandbox add prj-release sbx-local-release --access write` succeeds
- **THEN** `project_sandboxes` MUST contain the row
- **AND** `bot_sandboxes` and `session_sandboxes` MUST NOT be modified
- **AND** the effective access of a project member Bot MUST include the Sandbox through the project group

#### Scenario: removing project association keeps extra grant
- **WHEN** a Bot has both a project grant and a `bot_sandboxes` extra grant for the same Sandbox
- **AND** the project association is removed
- **THEN** the Sandbox MUST remain in the Bot's effective set through the extra grant

#### Scenario: session set must be a subset
- **WHEN** `keel session sandbox set <session> <sandbox...>` includes a Sandbox outside the Bot's effective authorization
- **THEN** the command MUST fail with `sandbox_not_authorized`
- **AND** selecting a subset MUST persist explicit `session_sandboxes` rows

### Requirement: Sandbox deletion and permissions are explicit

Access MUST be expressed as read/write/delete; the default MUST NOT grant delete. Granting access to another Bot MUST be a separate action. Deleting a Sandbox MUST be rejected while it has children or is used by any Session; deleting the device root Sandbox MUST be rejected.

#### Scenario: delete in-use sandbox is rejected
- **WHEN** a Sandbox has child Sandboxes or a Session references it
- **THEN** `keel sandbox delete <sandbox>` MUST fail with `sandbox_has_children` or `sandbox_in_use`
- **AND** the Sandbox and its associations MUST remain intact

#### Scenario: grant delete is explicit
- **WHEN** a Bot is granted read/write
- **THEN** it MUST NOT be able to delete the Sandbox
- **AND** only a grant including `delete` or the owner/OwnerBot permission MUST allow deletion

### Requirement: CLI-first acceptance

Every Device/Sandbox operation exposed in the UI MUST have a CLI equivalent with stable exit codes and `--json` output. The required commands are `keel device list|add|remove|probe`, `keel sandbox list|create|update|delete|grant`, `keel project sandbox add|remove`, `keel bot sandbox add|remove`, and `keel session sandbox set|list`. The acceptance stories in `design/work-ia/DESIGN.md §5.6` MUST pass before UI implementation.

#### Scenario: CLI acceptance story
- **WHEN** the seven-step story in DESIGN §5.6 is executed on a fresh tenant
- **THEN** each step MUST produce the documented state change or stable error code
- **AND** `device list`, `sandbox list`, `session sandbox list` MUST show the resulting state
- **AND** no command may silently ignore an invalid device, parent, owner, permission, or association

### Requirement: Device and Sandbox management surfaces five states

The Device/Sandbox management surface MUST provide loading, empty, error, permission-denied, and success states. Empty MUST offer the next action; error MUST keep loaded rows and offer retry; permission MUST be read-only with reasons; success MUST show probe status and counts without fake metrics.

#### Scenario: probe failure keeps the list
- **WHEN** `keel device probe <device>` fails
- **THEN** the device row MUST show an inline error with retry
- **AND** other devices and Sandboxes MUST remain visible

#### Scenario: read-only device management
- **WHEN** the account lacks `device.manage` or `sandbox.manage`
- **THEN** the sheet MUST show a read-only notice
- **AND** add/probe/remove/create/grant actions MUST be disabled with a reason, not silently hidden when context requires them
