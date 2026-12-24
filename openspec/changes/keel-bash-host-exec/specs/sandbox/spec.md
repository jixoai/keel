# Spec delta: sandbox (keel-bash-host-exec)

## MODIFIED Requirements

### Requirement: Host mapping is a virtual read-only view plus explicit mapped commands

`host` sandboxes MUST expose host directories through gbash's read-only host filesystem. Host paths MUST come from a deployment root allowlist, and every device and alias root MUST be symlink-canonicalized and re-validated at run time. Writable devices MUST be refused. Unsupported platforms MUST answer typed `unsupported`. The separate real-process host-shell decision announced by this requirement is resolved by change `keel-bash-host-exec`: the session `bash` tool runs host executables by default under the permission system (`shell-host-exec` spec), while `host` and `root` sandboxes stay read-only virtual views plus explicit mapped commands. Neither a session host command nor a mapped command grants OS-level syscall containment.

#### Scenario: no host roots configured
- **WHEN** a deployment has no `KEEL_SANDBOX_HOST_ROOTS`
- **THEN** `create` with `kind:"host"` is refused with a typed error and a `virtual` sandbox can still be created

#### Scenario: host root escape
- **WHEN** a host path resolves (including through a symlink) outside every configured host root
- **THEN** the create is refused

#### Scenario: real-process host shell decision is tracked separately
- **WHEN** the session `bash` tool runs a host executable
- **THEN** the behavior is governed by the `shell-host-exec` capability (default-open executable policy), not by this sandbox capability

#### Scenario: sandbox host mapping unchanged by session open
- **GIVEN** a default installation where session `bash` runs host executables by default
- **WHEN** no `host`/`root` sandbox definition exists
- **THEN** no host directory is mapped into any sandbox and `create` with `kind:"host"` still requires `KEEL_SANDBOX_HOST_ROOTS`

## ADDED Requirements

### Requirement: Sandbox and session host execution share one evaluator and catalog

The sandbox `CommandPolicy` and session `shell.host_exec` policy MUST share one
rule engine: same modes, precedence (deny > guardian > allow > default), alias
resolution and rule-shape validation (alias only on `allow`; `default:"deny"`
needs a non-deny rule). Both MUST use the deployment host executable roots and
forbidden roots and launch none outside them. Sandbox keeps its
`DefaultAllowAcknowledged` gate; session has none. Session MUST NOT alter
sandbox definitions, mounts or file rules.

#### Scenario: identical rule semantics
- **GIVEN** the same command rules `{default:"deny", rules:[{mode:"allow", name:"node", alias:"n"}]}`
- **WHEN** the policy is evaluated once by a sandbox definition and once by the session host-exec policy
- **THEN** both evaluators return the same view, alias identity and decisions

#### Scenario: shared executable roots
- **GIVEN** a deployment host executable root R and a forbidden root F inside R
- **WHEN** either a sandbox command rule or a session host policy names an executable under F or outside R
- **THEN** both refuse it with the same typed host-command denial

#### Scenario: session open does not widen a sandbox
- **GIVEN** a sandbox definition with `commands.default:"deny"` and only `ls` allowed
- **WHEN** the tenant's session bash is all-open and the same sandbox `run` executes `node`
- **THEN** the sandbox run still refuses `node` as outside its command view
