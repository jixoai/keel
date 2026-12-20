# sandbox

## ADDED Requirements

### Requirement: Workspace kind has one guarded writable host mount

Sandbox definitions MUST support a `workspace` kind with exactly one host mount
at `/host` and `readOnly:false`. It MUST reject extra mounts, `/`, `/workspace`,
`/bin`, `/usr/bin` or `/tmp` as mount points, host file aliases, mapped host
executables and network access. Every other kind MUST keep host mounts read-only
and MUST NOT expose a writable host mount.

#### Scenario: workspace directory becomes writable mount

- **WHEN** an operator creates a workspace definition bound to a canonical allowed host directory
- **THEN** the definition has exactly one mount at `/host` with `readOnly:false`
- **AND** `/workspace` remains the sandbox's ephemeral scratch
- **AND** non-workspace definitions with a writable host mount remain refused

#### Scenario: extra or reserved mount is refused

- **WHEN** a workspace definition adds a second mount or uses `/`, `/workspace`, `/bin`, `/usr/bin` or `/tmp` as its mount point
- **THEN** creation is refused with a typed invalid-definition error
- **AND** nothing is stored

#### Scenario: host executable mapping is refused

- **WHEN** a workspace definition maps a host executable or exposes a host file alias outside `/host`
- **THEN** creation is refused
- **AND** the refusal does not open the host path

### Requirement: Host workspace admission is canonical and revalidated

Workspace `hostPath` MUST be absolute, existing and symlink-canonical, inside one
`KEEL_SANDBOX_HOST_ROOTS` entry and outside every forbidden root; it MUST NOT be
`/` or an overlapping root. A regular file MUST bind its canonical parent and
allow only `/host/<basename>`. Admission MUST run before any write and again
before every open or run, refusing a retargeted path.

#### Scenario: path outside host roots is refused

- **WHEN** `hostPath` is outside all configured roots or resolves into a forbidden root
- **THEN** creation fails with `sandbox_host_root_denied`
- **AND** the path is not stored

#### Scenario: symlink cannot escape the bound root

- **WHEN** a path component is replaced by a symlink pointing outside the bound root after creation
- **THEN** the next open or run is refused before the host filesystem is written
- **AND** the existing workspace binding is not silently retargeted

#### Scenario: single file binds only that file

- **WHEN** `hostPath` names a regular file
- **THEN** the stored root is its canonical parent and the profile allows only `/host/<basename>`
- **AND** reads and writes to sibling files are denied

### Requirement: Writes are deny-over-allow inside the workspace

For the workspace's `/host` mount, writes MUST be evaluated deny, guardian,
allow, then profile default before the host backend opens the path. Writes MUST
stay inside `/host`; `..`, absolute host paths and escaping symlinks MUST be
denied. `denyPaths` MUST win over `allowPaths`, and guard paths outside `/host`
MUST be rejected. Read-only mounts MUST keep `read_only_mount`, and non-workspace
kinds MUST NOT gain writable paths.

#### Scenario: allow inside and deny outside

- **WHEN** a workspace profile defaults to allow and receives a write under `/host/src`
- **THEN** the write reaches the bound host directory
- **AND** a write to `/etc/passwd` or `../outside` is denied with a typed sandbox denial

#### Scenario: deny path wins over allow

- **WHEN** a path under `/host` is both matched by `denyPaths` and `allowPaths`
- **THEN** the write is denied
- **AND** no host file changes

#### Scenario: read-only mount stays read-only

- **WHEN** any sandbox kind writes to a mount declared `readOnly:true`
- **THEN** the operation is denied with `read_only_mount`
- **AND** the existing read-only default for non-workspace kinds is unchanged

### Requirement: Workspace scratch is ephemeral, not the bound folder

`/workspace` and `/tmp` MUST remain ephemeral scratch for every sandbox kind and
MUST NOT be a host mount. A `workspace` kind MUST expose the bound folder only at
`/host`; a write to `/workspace` MUST NOT reach the host folder, and a
scratch-root shortcut MUST NOT bypass the `/host` deny/guardian/allow rules.

#### Scenario: scratch write does not touch host

- **WHEN** a workspace run writes `/workspace/scratch.txt`
- **THEN** the write succeeds as ephemeral scratch
- **AND** no file is created in the bound host directory

#### Scenario: scratch path cannot be a guard path

- **WHEN** a workspace create supplies a deny or allow path under `/workspace` instead of `/host`
- **THEN** creation is refused as invalid
- **AND** the host mount rules remain the only rules for `/host`

### Requirement: Workspace policy is an explicit operator opt-in

A workspace MUST be creatable and runnable only when
`KEEL_SANDBOX_WORKSPACES_ENABLED=1` is set with valid
`KEEL_SANDBOX_HOST_ROOTS`. Without it, workspace create/run MUST fail with
`sandbox_host_workspace_disabled`, while read-only host sandboxes MUST still
work. `GET /v1/sandboxes` MUST report writable host capability only when the gate
is on. The contract MUST state gbash is not a hardened OS sandbox.

#### Scenario: gate off blocks only workspaces

- **WHEN** host roots are configured but the workspace opt-in is absent
- **THEN** workspace create/run fails with `sandbox_host_workspace_disabled`
- **AND** a read-only host sandbox still creates and runs

#### Scenario: capability reflects the gate

- **WHEN** a caller reads the sandbox policy
- **THEN** `policy.writableDevices` is true only when the workspace gate is enabled

#### Scenario: unsupported platform is typed

- **WHEN** a workspace is created or run on a platform without root-confined read-write support
- **THEN** the operation fails with `sandbox_unsupported`
- **AND** no host path is opened for writing
