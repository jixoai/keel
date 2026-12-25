# hot-restart Specification

## Purpose

Defines the static plugin execution model, process supervision and kernel-only listener handoff that let a kernel restart without rebinding the project port or losing durable work.

## ADDED Requirements

### Requirement: Plugin code is static

Plugin code MUST be linked into the kernel or into a process-plugin binary.
There MUST be no runtime code loading, dynamic library injection or plugin
installation into a running kernel. Adding, removing or replacing a static
plugin MUST require a kernel rebuild/restart.

#### Scenario: install a static plugin
- **WHEN** an operator installs a plugin package
- **THEN** the running kernel is unchanged
- **AND** the plugin becomes active only after the kernel build/restart

### Requirement: Plugins may run in-process or as supervised processes

A plugin MUST declare `runtime = "inproc" | "process"`. In-process plugins run
in the kernel/daemon process. Process plugins run in a supervised OS process and
communicate over a narrow local protocol. A process plugin MUST own its durable
state through its storage namespace, not kernel memory.

#### Scenario: process plugin selection
- **WHEN** a plugin declares `runtime = "process"`
- **THEN** the daemon starts and supervises its process
- **AND** the kernel talks to it through the local protocol, not shared memory

### Requirement: Process plugins survive kernel restart

A kernel-only restart MUST NOT restart process plugins. The new kernel MUST
reconnect and re-handshake plugin id, version and capabilities before serving
plugin traffic. In-process plugins restart with the kernel and MUST recover from
durable state.

#### Scenario: kernel restart with a process plugin
- **WHEN** the kernel restarts while a process plugin is healthy
- **THEN** the plugin process keeps running
- **AND** the new kernel reconnects without restarting it
- **AND** plugin actions continue from durable task state

### Requirement: Listener handoff and drain

The daemon MUST own the project listener. On a kernel-only restart it MUST
start the new kernel, stop admitting new work to the old kernel, drain in-flight
work within a bounded deadline, and transfer the listener to the new kernel.
Where FD passing is unavailable, the implementation MUST use a documented
bounded handoff (for example `SO_REUSEPORT` or a short reconnect window).

#### Scenario: idle restart
- **WHEN** an idle project kernel restarts
- **THEN** the listener is handed to the new kernel within 1 second
- **AND** no second bind fails with an address-in-use error

#### Scenario: in-flight work
- **WHEN** a run is in flight during a kernel restart
- **THEN** the old kernel drains or leaves the run durable for recovery
- **AND** the new kernel resumes it without losing the run

### Requirement: SSE and runs survive restart

SSE clients MUST resume with `Last-Event-ID` after a restart; the event log MUST
be durable. A run MUST NOT be lost because the kernel process restarted; its
durable row and lease semantics MUST drive recovery. A process plugin MUST NOT
be used as an in-memory run store.

#### Scenario: SSE reconnect
- **WHEN** an SSE client reconnects with its last event id after a restart
- **THEN** it receives events after that id from the durable log
- **AND** no event is silently skipped

### Requirement: Restart acceptance is explicit per platform

The kernel-only restart SLO (idle ≤1s) MUST be measured and recorded for each
supported OS. Platform-specific listener handoff limitations MUST be documented
rather than claimed away. The acceptance test MUST cover a process plugin that
survives, an in-process plugin that restarts, an in-flight run and an SSE
reconnect.

#### Scenario: platform caveat
- **WHEN** the platform cannot pass listener FDs
- **THEN** the documented fallback is used and its measured window is recorded
- **AND** the project does not claim Unix-equivalent handoff on that platform

### Requirement: Distribution is separate from loading

A package registry/install flow MAY manage plugin versions, signatures and
artifacts. It MUST NOT load code into a running kernel. Static plugin packages
MUST ship a compatible kernel build or process-plugin artifact; process-plugin
packages MAY be replaced independently but still require the declared kernel
plugin set to include them.

#### Scenario: package install
- **WHEN** a package is installed from the registry
- **THEN** only files/artifacts are placed on disk
- **AND** activation requires the declared kernel build/restart boundary