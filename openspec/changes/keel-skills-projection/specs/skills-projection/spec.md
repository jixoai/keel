# Spec delta: skills-projection (keel-skills-projection)

## ADDED Requirements

### Requirement: Projection reads the single tenant skill registry

The bash skill tree MUST be built from the same tenant skill registry the prompt index
resolves: the tenant library `active/` copies plus the tenant's configured discovery
roots, deduplicated by name with first-wins. No second skill index or per-trigger copy
MAY be consulted.

#### Scenario: an installed skill is projected

- **WHEN** a skill is installed in the tenant library and a bash execution starts
- **THEN** `/skills/<name>/SKILL.md` and its support files are readable in that execution

#### Scenario: the registry is the same one the prompt uses

- **WHEN** the same skill is resolved for the prompt index, the projected
  `/skills/<name>/SKILL.md`, and a trigger's `skill.loaded` pin
- **THEN** the projected `SKILL.md` bytes are the host raw `SKILL.md` bytes (not the
  normalized body `skills view` returns, which carries no hash) and their SHA-256 equals
  the resolved `skills.Skill.Hash` (`ContentHash` of the raw file), and the pin's `hash`
  equals the library record's `currentHash` (bundle hash)

#### Scenario: a removed skill disappears from the next execution

- **WHEN** a skill is removed from the tenant library and a new bash execution starts
- **THEN** `/skills/<name>` is absent and the skill is absent from `ls /skills`

### Requirement: Bash reads skills at a fixed read-only sandbox path

Every bash execution MUST expose the projected skills at the sandbox path `/skills`: one
directory per skill holding `SKILL.md` and its support files, with the session environment
variable `KEEL_SKILLS_DIR` set to `/skills`. The path MUST be a sibling of the `/workspace`
mount and MUST NOT overlap or nest inside it.

#### Scenario: SKILL.md is readable in bash

- **WHEN** a command runs `cat /skills/<name>/SKILL.md`
- **THEN** it prints the host raw `SKILL.md` bytes whose SHA-256 equals the resolved
  registry `Skill.Hash` (identical to the host `SKILL.md` file bytes)

#### Scenario: support files are readable

- **WHEN** a skill bundles `references/guide.md` and bash runs `cat
  /skills/<name>/references/guide.md`
- **THEN** the file content is returned

#### Scenario: the env variable cannot be spoofed by the model

- **WHEN** the model passes `KEEL_SKILLS_DIR` in the `bash` tool's `env` argument
- **THEN** the argument is refused by the session env allowlist and the session value
  stays `/skills`

#### Scenario: the projection is not inside the workspace

- **WHEN** the bridge validates the projection mount against the workspace mount
- **THEN** the mount is accepted as a non-overlapping sibling and `/workspace` content is
  unchanged

### Requirement: The projected skills are read-only from bash

The projection MUST be read-only from bash: writes, appends, renames, removes, mkdir,
chmod, chown, link, symlink and chtimes under `/skills` MUST be refused with a permission
error, leaving the host library bytes and its recorded hash unchanged. No writable or
per-skill writable projected view MAY exist in v1.

#### Scenario: appending to a projected skill fails

- **WHEN** bash runs `echo x >> /skills/<name>/SKILL.md`
- **THEN** the command exits non-zero with a permission error and the host
  `active/<name>/SKILL.md` hash is unchanged

#### Scenario: mutating the projection tree fails

- **WHEN** bash runs `rm -rf /skills/<name>`, `mkdir /skills/x` or `ln -s /skills/a /skills/b`
- **THEN** each command fails with a permission error and the projection remains intact

#### Scenario: the library records no drift

- **WHEN** the skill library is read after a failed write attempt
- **THEN** the recorded hash matches the active copy and no `modified` conflict is reported

#### Scenario: workspace capture is unaffected

- **WHEN** a bash execution writes to `/workspace` and then settles `fs.capture`
- **THEN** the captured snapshot contains the workspace write and no `/skills` path

### Requirement: The projection is tenant- and execution-isolated

Projection MUST be isolated per tenant and per execution: the tenant is read from the
session identity only, never from model arguments; another tenant's library is never
walked; each execution gets its own read-only filesystem instance and no host path
appears in the projected tree or its listing.

#### Scenario: another tenant's skill is invisible

- **WHEN** tenant B's session runs `ls /skills`
- **THEN** tenant A's library skills are absent and the listing contains only tenant B's
  resolved skills

#### Scenario: no host path in the projected tree

- **WHEN** bash prints `/skills` entries or `$KEEL_SKILLS_DIR`
- **THEN** only sandbox paths appear in the projected tree and no host path is present
  there (host-file reachability through host executables is governed separately by
  #621's host-exec policy, not by this projection)

### Requirement: The projection follows the skill library lifecycle on the next exec

Install, update, pin and removal through the skill library MUST take effect in the next
bash execution without a restart; an execution already in flight keeps the snapshot it
started with.

#### Scenario: install is visible on the next execution

- **WHEN** a skill is installed while the process runs and a new bash execution starts
- **THEN** `/skills/<name>/SKILL.md` is readable in that execution

#### Scenario: a background job keeps its snapshot

- **WHEN** a background job starts before an install and the install completes while
  the job runs
- **THEN** the running job still sees the skill set resolved at its start

### Requirement: The projection requires the skill read grant

A session whose principal does not hold `skill.read` at tenant scope MUST NOT receive a
projection: `/skills` is absent and `KEEL_SKILLS_DIR` is unset. The `bash` tool's own
permission key stays `shell.exec`.

#### Scenario: revoking skill.read removes the projection

- **WHEN** the session principal no longer holds `skill.read` and a bash execution starts
- **THEN** `/skills` does not exist and `KEEL_SKILLS_DIR` is unset

### Requirement: A skill outside the session's visible set is not projected

A skill that is not in the session's visible skill set MUST NOT be projected; a skill
declaring `disable-model-invocation: true` is projected only when explicitly pinned for
the run (`/skill:<name>` or a trigger declaration), through the additive explicit-pin
channel defined as a slice-1b seam (`design.md` §3.4).

#### Scenario: an uninstalled skill is absent

- **WHEN** bash runs `ls /skills/<never-installed>`
- **THEN** the path is not found

#### Scenario: a hidden skill is absent unless pinned

- **WHEN** a skill declares `disable-model-invocation: true` and the run did not pin it
- **THEN** it is absent from `/skills`; when the run pins it, its directory is present

### Requirement: The CLI surface is optional and never the only view

A `keel skill` CLI MUST NOT be required: the directory projection is the contract. If a
CLI is added later over the injected `keel` command, it MUST read the same registry and
projection, check `skill.read`, and provide no write path.

#### Scenario: acceptance does not depend on a CLI

- **WHEN** the acceptance scenarios run in a shell that has no `keel` command
- **THEN** the directory projection satisfies every scenario

### Requirement: Sandbox runs are not projected

A `sandbox run` MUST NOT project skills: a sandbox sees only its declared device mounts.

#### Scenario: sandbox run has no skills tree

- **WHEN** a sandbox execution runs `ls /skills`
- **THEN** the path does not exist
