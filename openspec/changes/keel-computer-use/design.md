# Design: keel-computer-use

Status: delivered by this change as a bridge package. The execution core is explicitly
out of scope and out of repo. Sections marked (future) are recorded contracts, not
implemented claims.

## 1. Position in Keel

`keel.computer-use` is a `kind: sidecar`, `layer: provider` plugin. It carries no kernel
seam and no product UI. The host's existing `internal/gateway` sidecar loader spawns
`node sidecar.mjs`, negotiates protocol `2026-11-07`, publishes the local tool names as
`<plugin id>.<local>` and enforces the manifest's `provides.tools`.

The bridge sits between the model and a **locally installed computer-adapter CLI**:

```text
model ── tool call ──> keel.computer-use sidecar ── closed argv ──> CU CLI ──> execution core
         structuredContent <── verbatim JSON ───────────────────────┘
```

The sidecar is a transport. It never decides whether an action succeeded, never re-types
a command, and never synthesizes a CU verdict. The execution core remains the authority
for `ok`/`verified`/`effect`/`escalation`/`retryable`, stopgate, ownership, TCC and
evidence paths.

## 2. Names and published tool names

Decisions:

- Plugin id: `keel.computer-use` (coverage row already reserves it).
- Local tool names: `computer_use`, `computer_capabilities`, `computer_status`,
  `computer_grant`.
- Published names (host rule `NamespacedPublishedToolName`): `keel_computer-use_*`;
  e.g. `keel_computer-use_computer_use`.

Why keep the `computer_` prefix on local names instead of the shorter Keel style
(`search`, `memory`)? The local catalogue is only four tools and the domain is the whole
point of the plugin; bare `use`/`grant`/`status` are ambiguous inside a generic host
tool list, while `computer_grant` is self-describing. The prefix is a domain prefix, not
a product prefix: it does not repeat the plugin id, and it keeps the two words that make
the names stable across hosts. The published names stay within the wire grammar
(`^[A-Za-z0-9_-]{1,64}$`; the longest is 44 characters).

Config names are namespaced `KEEL_CU_*` (computer-use), not `KEEL_COMPUTER_USE_*`, to
stay readable in a deployment env file; the manifest, README and `extensibility.json`
spell all five names once.

## 3. CLI adapter contract

The adapter contract is deliberately small and JSON-only. Any executable that satisfies
it can replace the reference `fde2e-cu`.

### 3.1 Launch shape

The final argv is exactly one of:

| Purpose | argv tail | stdin | stdout |
|---|---|---|---|
| execute one command | `exec -` | one JSON command object + `\n` | one `ActionReply` JSON |
| read status | `status --json` | closed | one JSON document |
| read one grant ledger | `grant show\|requests\|apps --json` | closed | one JSON document |

`KEEL_CU_ARGS` is a JSON array of strings appended **after** `KEEL_CU_BIN` and **before**
the tail (`["-m","fde2e_cu.cli.main"]`). It is configuration, not caller input: a tool
call cannot add argv, a subcommand, a shell fragment, an env name, a cwd or a binary.

### 3.2 stdout / stderr

- stdout is the contract: one JSON document. A launcher banner is tolerated by extracting
  the outermost `{…}`; ANSI escapes are stripped. Anything else is a structured failure,
  never a guessed value.
- stderr is diagnostics only: the sidecar retains the last 4 KiB internally, but the slice
  exposed in `detail.stderr` (which is model-visible through `structuredContent`) is the
  last 1 KiB with `Authorization:` / `Bearer …` / `token=…` / `api_key=…` values replaced
  by `[redacted]`. This is hygiene, not a secrecy guarantee.
- The bridge never writes protocol frames to stderr and never writes logs to stdout.

### 3.3 Exit codes

The exit code is **not** the verdict:

- `exec` exits 1 for a structured `ok:false` receipt and 2 for a structured parse/args
  receipt. Both carry a complete envelope, and that envelope is authoritative.
- A non-zero exit **without** a receipt is `E_BRIDGE_EXIT` (exec) or
  `E_CU_CLI_REFUSED` (read-only probe).
- A clean exit with a non-receipt JSON object is `E_BRIDGE_INVALID_OUTPUT`; a clean exit
  with valid JSON non-receipt is also rejected instead of being rewritten.

### 3.4 Version probe

Version detection is `status --json`'s `version` object
(`version.package` + `version.protocol`), carried verbatim. The bridge does **not** parse
`--version` text: human-facing version strings are not a stable machine contract, and a
text parser would become a second, drifting adapter. A CLI that does not implement
`status` yields `E_CU_CLI_UNSUPPORTED` (never a guessed version).

## 4. Tool surface

| Tool | Arguments | Semantics |
|---|---|---|
| `computer_use` | `{command: object, timeoutMs?: integer}` | one command object; `command.name` chooses from the core's own closed set. Unknown core commands are the core's `E_EXECUTION`, not the bridge's refusal. |
| `computer_capabilities` | `{}` | `{name:"meta.capabilities"}` through the same transport; read-only, no TCC. |
| `computer_status` | `{}` | `status --json`; binding/TCC/stop/version. |
| `computer_grant` | `{resource: "show"\|"requests"\|"apps"}` | closed enum → `grant <resource> --json`; any other value is `-32602` and is never forwarded. |

Argument validation is the bridge's own (`-32602`): non-object arguments, missing
`command`, a non-object `command`, `timeoutMs` that is not a positive integer, or any
extra key are refused before a child is spawned. `timeoutMs` above the 300s ceiling is
clamped and logged, not honored.

`computer_capabilities` is a read-only probe whose answer is still an `ActionReply`, so it
keeps the `exec -` transport (`expect:"receipt"`) but overrides only its launch-phase
failure code to `E_CU_CLI_UNAVAILABLE`. A missing CLI is a probe fact, not a core refusal;
a launched CLI that prints a non-receipt is still `E_BRIDGE_INVALID_OUTPUT`/`E_BRIDGE_EXIT`.

## 5. Transparent receipts

For `ok:true` and `ok:false`:

- `structuredContent` is the core's JSON byte-for-byte, including `id`, `protocol`,
  `action`, `code`, `message`, `verified`, `effect`, `escalation`, `retryable` and
  `disposition`.
- `isError:true` only when the receipt's own `ok` is false; the bridge does not add
  `source` and does not rewrite `code`/`retryable`/`disposition`.
- `content[0].text` is a readable projection of the same envelope; long strings and long
  arrays are elided **in the text only**, with a pointer to `structuredContent`.
- A screenshot is a path (`capture.image.path`); image bytes are never inlined.

The only envelopes the bridge synthesizes are bridge failures, and they always carry
`source: "keel.computer-use-bridge"`. A consumer can therefore distinguish "the execution
core refused/denied" from "the bridge could not obtain an answer" with one marker.

## 6. Safety boundary (non-negotiable)

1. **Closed command set.** Only `exec -`, `status --json`, `grant show|requests|apps
   --json` are ever spawned. There is no generic "run argv" path and no shell.
2. **Closed payload.** `computer_use` writes exactly one command object, JSON-encoded,
   to stdin. No string interpolation, no shell quoting, no second document.
3. **No caller-controlled process shape.** `bin`, `args`, `cwd`, `env`, `shell` are not
   tool parameters; unknown parameters are `-32602`.
4. **No host environment leak.** The child receives `PATH`, `HOME`, `TMPDIR`, `LANG`,
   `LC_ALL`, `LC_CTYPE`, `TZ`, `USER`, `LOGNAME`, `SHELL`, plus only the variable **names**
   listed in `KEEL_CU_ENV_ALLOW`. Host secrets (`DATABASE_URL`, model keys, tunnel tokens,
   `KEEL_PLUGIN_ID`) never reach the child.
5. **Bounded resources.** stdout ceiling (default 2 MiB) kills the process group and
   returns `E_BRIDGE_OUTPUT_LIMIT` without reading a receipt; the stderr diagnosis exposed
   to the model is tail-bounded (1 KiB) and credential-scrubbed, while 4 KiB is kept
   internally; each call has a wall-clock deadline (default 60s, hard ceiling 300s) that
   kills the process group and returns a non-retryable `E_TIMEOUT`.
6. **No execution core.** The package contains no desktop automation, no input synthesis,
   no accessibility bridge, no screenshot capture and no approval logic. It cannot act on
   a machine by itself; it can only ask an installed core to.
7. **Argument surface = the host's post-sanitization view.** The host removes caller
   identity keys (`request_id`, `run_id`, `session_id`, `tool_call_id`, `principal_id`,
   `tenant_id`, `bot_id`, `account_id`, `caller_account_id`, `caller_bot_id`) at every
   object depth, case-insensitively and ignoring `_`/`-`/`.` separators, and refuses
   `_meta` / `keel.invocation`. The bridge does not re-add them and does not sanitize a
   second time: a command object that names a colliding field loses it before the bridge
   ever sees it. README/EXTENSIBILITY document the list so command schemas avoid it.

Honest limit: this is not a sandbox for the CU CLI. A CLI configured as
`KEEL_CU_BIN` runs with the host process user's privileges; the plugin's guarantee is the
narrow argv/payload surface and the environment allowlist, not OS containment. The user
installs the core deliberately; see README.

## 7. Permission refusal and human gates

TCC, ownership and stopgate refusals are the execution core's `ok:false` receipts
(`E_PERMISSION_MISSING`, `E_OWNERSHIP_DENIED`, `E_STOPPED`, `FOREGROUND_TAKEOVER_REQUIRED`,
`E_MUX_ACTIVE`, `E_BUDGET_EXCEEDED`). The bridge returns them verbatim, marks the tool
result as an error, and never retries, never re-classifies them as retryable, and never
offers a bypass switch.

The plugin has no approval UI or consent channel. The core's approval ladder ends in a
terminal `y/N` that is unreachable in a non-interactive stdio child; with no
`approval_provider` wired, foreground actions fail closed. This is documented as correct
behaviour, not a missing feature.

## 8. Concurrency and statelessness

- Calls are serialized through one in-process promise chain, matching the execution core's
  machine-level write lock. Two model calls cannot interleave their stdin payloads.
- No queue is persisted: a restart loses queued work, and the core/`runs/` evidence is the
  only durable state.
- Peak memory per call is bounded by the stdout ceiling plus the 4 KiB stderr tail; the
  bridge does not cache receipts.
- On stdin EOF the sidecar gives in-flight calls a bounded drain (30s), kills remaining
  process groups and exits 0. `close` kills the in-flight CU process groups first and then
  exits 0: the children are spawned detached, so the host's CloseNoticeGrace ladder cannot
  see them once the sidecar is gone. `notifications/cancelled` kills the matching child and
  answers the call with `E_BRIDGE_CANCELED`.

## 9. Failure taxonomy and dispositions

| code | source | meaning | delivery | retry |
|---|---|---|---|---|
| `E_BRIDGE_SPAWN` | bridge | `computer_use`: CLI missing/not executable/bad launch config (`computer_capabilities` reports the probe code below) | `not_delivered` | safe |
| `E_TIMEOUT` | bridge | deadline fired; process group killed | `delivery_uncertain` | **unsafe** |
| `E_BRIDGE_OUTPUT_LIMIT` | bridge | stdout over the ceiling; group killed | `delivery_uncertain` | unsafe |
| `E_BRIDGE_INVALID_OUTPUT` | bridge | stdout is not an `ActionReply` | `delivery_uncertain` | unsafe |
| `E_BRIDGE_EXIT` | bridge | non-zero exit with no receipt | `delivery_uncertain` | unsafe |
| `E_BRIDGE_CANCELED` | bridge | host cancelled; group killed | `delivery_uncertain` | unsafe |
| `E_BRIDGE_INTERNAL` | bridge | unclassified bridge exception (`bridge internal error:`); says nothing about the core | `delivery_uncertain` | unsafe |
| `E_CU_CLI_UNAVAILABLE` | bridge (probe) | probe CLI missing/not executable/bad launch config (including `computer_capabilities`) | `not_delivered` | safe |
| `E_CU_CLI_UNSUPPORTED` | bridge (probe) | CLI does not implement the read-only command | `not_delivered` | safe |
| `E_CU_CLI_REFUSED` | bridge (probe) | CLI answered `ok:false` for another reason | `not_delivered` | safe |
| `E_CU_CLI_OUTPUT` | bridge (probe) | stdout is not a JSON object | `not_delivered` | safe |

`E_TIMEOUT` is non-retryable at the bridge even if the core itself lists a timeout as
retryable: the bridge cannot know how far the core got, so `delivery_uncertain` +
`unsafe` is the only honest settlement.

## 10. Package lifecycle

The package is a plain official package; no host code is added:

- release gate: `pluginpkg.LoadDir(..., RequireExtensibility: true)` must be usable and
  the manifest's tools must match `tools/list` (`go run ./plugins/tools/verifypkg`);
- install/list/uninstall: host install is the existing content-addressed `CopyTree`;
  list is `Discover`; uninstall is `RemoveTree` with the root-containment guard. The
  lifecycle test next to the package pins all three against this package;
- enable/disable is the host's normal plugin state; the sidecar does not touch it.

## 11. Failure handling in the sidecar itself

- A broken `KEEL_CU_ARGS` or `KEEL_CU_ENV_ALLOW` must not take the protocol down: the
  sidecar stays answerable and every call returns a structured launch failure with
  `detail.configurationError`.
- A non-JSON frame on stdin is discarded with a stderr log; protocol stdout stays clean.
- `uncaughtException` kills children and exits 1; `unhandledRejection` is logged.
- Unknown methods are `-32601`; unknown tools and bad arguments are `-32602`.

## 12. Alternatives considered and rejected

| Alternative | Why rejected |
|---|---|
| Register in-process Go tools that exec the CLI | violates the "provider sidecar" layer and would need `internal/**` production changes; also makes the bridge part of the kernel's shutdown/state surface. |
| Expose a generic `run` tool | turns the plugin into an arbitrary shell, which the issue and Keel's boundary both forbid. |
| Bundle the execution core / a screenshot backend | the core is a platform app with TCC, ownership and evidence responsibilities; it is not a library and must not ride a plugin update. |
| Parse `--version` for the version probe | human text, unstable; `status --json` already carries the version pair. |
| Open the `grant` resource as a free string | would become an arbitrary CLI invocation; the closed enum is the security property. |
| Retry on timeout inside the bridge | blind replay of desktop actions is unsafe; retry belongs to the observation plane, not the action plane. |

## 13. Future (recorded, not claimed)

- A host approval/consent surface for foreground actions (the core's
  `approval_provider` seam) is a separate contract.
- A durable operation/audit ledger in Keel is not needed for the bridge; the core's
  `runs/` evidence remains the source of truth.
- A bundled screenshot/streaming UI is out of scope; receipts carry paths.
