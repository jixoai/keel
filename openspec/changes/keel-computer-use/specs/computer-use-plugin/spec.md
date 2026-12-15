# Spec delta: computer-use-plugin (keel-computer-use)

## ADDED Requirements

### Requirement: Official sidecar package

`plugins/keel.computer-use/` SHALL be an official `kind: sidecar`, `layer: provider`
package with `plugin.yaml`, `README.md`, `EXTENSIBILITY.md` and `extensibility.json`.
The manifest MUST declare id `keel.computer-use` and pass the kernel release gate
(`LoadDir` with `RequireExtensibility`). The packaged sidecar MUST complete the gateway
handshake and offer exactly the declared tools.

#### Scenario: Release gate accepts the package
- **WHEN** `go run ./plugins/tools/verifypkg -root plugins` runs
- **THEN** it reports `OK plugins/keel.computer-use`, the handshake negotiates a
  supported protocol, and `tools/list` equals `provides.tools`

#### Scenario: No execution core in the package
- **WHEN** the package contents are inspected
- **THEN** there is no CU CLI, no screenshot/input backend and no third-party
  dependency; the only executable code is the Node sidecar

### Requirement: Package lifecycle

Install SHALL use the host's managed `CopyTree`, list SHALL use `Discover`, and
uninstall SHALL use the root-confined `RemoveTree`. None of the three may require a
host database, a running CU CLI, or new host code.

#### Scenario: Install, list, uninstall
- **WHEN** the package is copied into a plugins root, discovered, then removed
- **THEN** list reports `keel.computer-use@1.0.0` with the source tree hash, and after
  removal list reports no package and no invalid entry

#### Scenario: Uninstall refuses an outside path
- **WHEN** `RemoveTree` is asked to delete a directory outside the plugins root
- **THEN** it refuses and the outside directory is untouched

### Requirement: Tool surface

The sidecar SHALL expose exactly `computer_use`, `computer_capabilities`,
`computer_status` and `computer_grant`. `computer_use` MUST require one `command`
object and accept an optional integer `timeoutMs`. The probes MUST reject extra
arguments. `computer_grant` MUST accept only `resource` in
`show | requests | apps`.

#### Scenario: Published names
- **WHEN** the host publishes the sidecar tools
- **THEN** the model-facing names are `keel_computer-use_computer_use`,
  `keel_computer-use_computer_capabilities`, `keel_computer-use_computer_status` and
  `keel_computer-use_computer_grant`

#### Scenario: Bad arguments never spawn a child
- **WHEN** `computer_grant` gets `resource:"decide"`, or `computer_use` gets an extra
  key such as `shell`
- **THEN** the sidecar returns JSON-RPC `-32602` and no CU child is started

### Requirement: Closed command set and no arbitrary shell

The sidecar MUST spawn the CU CLI with exactly one of these argv shapes:
`[...KEEL_CU_ARGS, exec, -]`, `[...KEEL_CU_ARGS, status, --json]`, or
`[...KEEL_CU_ARGS, grant, show|requests|apps, --json]`. A tool call MUST NOT supply or
influence the binary, argv, cwd, environment names or shell syntax.

#### Scenario: One JSON document on stdin
- **WHEN** `computer_use` is called with a command object
- **THEN** the child receives exactly one JSON document plus a trailing newline, and
  `timeoutMs` does not appear in that document

#### Scenario: No escape hatch
- **WHEN** a caller tries a subcommand, an argv array or a shell string as tool input
- **THEN** validation fails with `-32602`; the only spawned argv remains one of the
  three closed shapes

### Requirement: Transparent ActionReply

The sidecar SHALL return the execution core's JSON unchanged in `structuredContent` for
both `ok:true` and `ok:false`. It MUST NOT rewrite `ok`, `verified`, `effect`,
`escalation`, `retryable`, `disposition` or `code`, and MUST NOT add `source` to a core
receipt. A false `ok` MUST set `isError:true`. Screenshots MUST stay paths.

#### Scenario: Success
- **WHEN** the core prints `ok:true`
- **THEN** `structuredContent` equals the printed receipt and `isError` is absent

#### Scenario: Structured failure
- **WHEN** the core prints an `ok:false` receipt and exits 1
- **THEN** the tool result is an error, the envelope is byte-for-byte the core's, and
  `source` is absent

#### Scenario: Screenshot path only
- **WHEN** the receipt carries a capture
- **THEN** only `capture.image.path` (and metadata) is returned; no image bytes appear

### Requirement: Read-only probes

`computer_capabilities` MUST run `{name:"meta.capabilities"}` through the same
transport. `computer_status` MUST run `status --json`. `computer_grant` MUST run one of
the closed `grant <resource> --json` commands. The probes MUST NOT mutate state, start
listeners, request TCC, or decide/approve/revoke anything.

#### Scenario: Status document
- **WHEN** `computer_status` runs against a CLI that prints a status document
- **THEN** the document is returned verbatim with no synthesized `ok` or `source`

#### Scenario: Closed grant set
- **WHEN** `computer_grant` is called with `show`, `requests` or `apps`
- **THEN** exactly the matching `grant <resource> --json` argv is spawned

### Requirement: Version probe

Version detection SHALL use `computer_status`'s `version` pair (`version.package`,
`version.protocol`), carried verbatim. The sidecar MUST NOT parse `--version` text.

#### Scenario: Version visible
- **WHEN** the status document carries `version`
- **THEN** the tool result exposes it unchanged

#### Scenario: Version unavailable
- **WHEN** the CLI does not implement `status`
- **THEN** the probe returns `E_CU_CLI_UNSUPPORTED` (never a guessed version)

### Requirement: Timeout budget

Each call SHALL have a wall-clock budget: default 60000 ms, hard ceiling 300000 ms; a
larger `timeoutMs` MUST be clamped. On expiry the whole process group MUST be killed and
the call MUST return `E_TIMEOUT` with `retryable:false` and
`disposition:{delivery:"delivery_uncertain",retry:"unsafe"}`.

#### Scenario: Timeout is not retryable
- **WHEN** the CLI does not finish within the budget
- **THEN** the tool returns `E_TIMEOUT`, `retryable:false`, `delivery_uncertain`, and the
  call settles without waiting for the child

#### Scenario: Ceiling is clamped
- **WHEN** a caller passes `timeoutMs` above 300000
- **THEN** the bridge clamps to 300000 and logs the clamp

### Requirement: Output bounds

Stdout SHALL be capped at `KEEL_CU_MAX_OUTPUT_BYTES` (default 2097152). Exceeding it
MUST kill the process group and return `E_BRIDGE_OUTPUT_LIMIT` without reading a
receipt. `stderr` retention SHALL be bounded to the last 4096 bytes.

#### Scenario: Output ceiling
- **WHEN** the CLI writes more than the configured stdout ceiling
- **THEN** the process group is killed and the tool returns `E_BRIDGE_OUTPUT_LIMIT` with
  the observed byte count and the configured ceiling

#### Scenario: stderr tail
- **WHEN** the CLI writes 20 KiB to stderr and exits non-zero without a receipt
- **THEN** the error detail retains at most the last 4096 bytes

### Requirement: Stable bridge failure mapping

`computer_use` SHALL use this closed bridge vocabulary, each carrying
`source:"keel.computer-use-bridge"`: `E_BRIDGE_SPAWN`, `E_TIMEOUT`,
`E_BRIDGE_OUTPUT_LIMIT`, `E_BRIDGE_INVALID_OUTPUT`, `E_BRIDGE_EXIT` and
`E_BRIDGE_CANCELED`. A non-zero exit with a complete receipt MUST NOT be mapped to a
bridge failure.

#### Scenario: Non-zero without receipt
- **WHEN** the CLI exits 3 and prints no JSON
- **THEN** the bridge returns `E_BRIDGE_EXIT` with the exit code and a tail-bounded stderr

#### Scenario: Non-JSON stdout
- **WHEN** the CLI prints a traceback on stdout
- **THEN** the bridge returns `E_BRIDGE_INVALID_OUTPUT` with a `stdoutHead` diagnostic

### Requirement: Read-only probe failure mapping

Read-only probes SHALL use `E_CU_CLI_UNAVAILABLE`, `E_CU_CLI_UNSUPPORTED`,
`E_CU_CLI_REFUSED` and `E_CU_CLI_OUTPUT`. A missing CLI MUST produce
`E_CU_CLI_UNAVAILABLE` with the attempted argv in `detail`; a CLI that answers
`ok:false` with `INVALID_ARGS` or `E_UNKNOWN_COMMAND` MUST produce
`E_CU_CLI_UNSUPPORTED`.

#### Scenario: Missing probe CLI
- **WHEN** `KEEL_CU_BIN` names a non-existent executable and `computer_status` runs
- **THEN** the probe returns `E_CU_CLI_UNAVAILABLE` and names the attempted binary

#### Scenario: Unsupported subcommand
- **WHEN** the CLI answers a structured `INVALID_ARGS` refusal
- **THEN** the probe returns `E_CU_CLI_UNSUPPORTED`, never an empty object

### Requirement: Permission refusal is the core's verdict

A TCC/ownership/stopgate refusal (`E_PERMISSION_MISSING`, `E_OWNERSHIP_DENIED`,
`E_STOPPED`, `FOREGROUND_TAKEOVER_REQUIRED`, `E_MUX_ACTIVE`, `E_BUDGET_EXCEEDED`) SHALL
be returned verbatim, MUST set `isError:true`, and MUST NOT be re-labelled as a bridge
failure or made retryable. The bridge MUST NOT retry it.

#### Scenario: Permission missing
- **WHEN** the core answers `ok:false` with `E_PERMISSION_MISSING`
- **THEN** `structuredContent.code == "E_PERMISSION_MISSING"`, `source` is absent,
  `retryable` is the core's value and no second child is spawned

#### Scenario: Stop gate
- **WHEN** the core answers `ok:false` with `E_STOPPED`
- **THEN** the bridge returns it unchanged and does not attempt an observation retry

### Requirement: Child environment allowlist

The CU child SHALL receive only `PATH`, `HOME`, `TMPDIR`, `LANG`, `LC_ALL`, `LC_CTYPE`,
`TZ`, `USER`, `LOGNAME`, `SHELL`, plus the names listed in `KEEL_CU_ENV_ALLOW`. Values
MUST come from the host environment. Host secrets and host plugin identity MUST NOT
reach the child. A malformed `KEEL_CU_ARGS`/`KEEL_CU_ENV_ALLOW` SHALL NOT crash the
sidecar.

#### Scenario: Host secret stays out
- **WHEN** the host exports `DATABASE_URL` and a secret and the plugin calls the CLI
- **THEN** neither name appears in the child environment

#### Scenario: Bad configuration
- **WHEN** `KEEL_CU_ARGS` is not a JSON string array
- **THEN** `initialize` still answers and the tool call returns `E_BRIDGE_SPAWN` with
  `detail.configurationError`

### Requirement: Process hygiene and cancellation

Calls SHALL be serialized in-process onto one CU execution core. On
`notifications/cancelled` the matching child's process group MUST be killed and the call
MUST answer `E_BRIDGE_CANCELED`. On stdin EOF the sidecar SHALL give in-flight calls a
bounded drain, kill remaining children and exit 0. On `close` it MUST exit 0 promptly.
stdout SHALL carry protocol frames only; diagnostics go to stderr.

#### Scenario: Cancellation
- **WHEN** the host cancels an in-flight call
- **THEN** the child group is killed, the call returns `E_BRIDGE_CANCELED`, and the
  sidecar keeps serving other frames

#### Scenario: EOF exit
- **WHEN** stdin closes with no in-flight call
- **THEN** the sidecar exits 0 and leaves no child process

#### Scenario: Serialized calls
- **WHEN** two calls arrive at once
- **THEN** the second child starts only after the first one settles

### Requirement: Documentation and honest boundaries

The README SHALL document installation (CLI and plugin), the five configuration keys,
the permission/TCC model, the version probe, the closed command set, the error taxonomy
and approval fail-closed behaviour. It MUST state that `permissions.fs:
["plugin-data"]` is declarative and that the plugin is a transport, not a judge or an
execution core.

#### Scenario: Install without a CU CLI
- **WHEN** the plugin is installed on a machine with no CU CLI
- **THEN** the plugin still loads and lists its tools, and calls return structured
  `E_BRIDGE_SPAWN` / `E_CU_CLI_UNAVAILABLE` instead of disappearing

#### Scenario: Docs match the surface
- **WHEN** the README is compared with `sidecar.mjs`
- **THEN** the four tool names, the five environment variables and the ten failure codes
  match exactly
