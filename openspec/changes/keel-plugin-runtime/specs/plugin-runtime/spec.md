# plugin-runtime Specification

## Purpose

Defines how statically declared process plugins are configured, assembled,
supervised and kept routable across a kernel-only restart. Distribution and
code loading are out of scope.

## ADDED Requirements

### Requirement: Plugins are static and declared in configuration

The runtime MUST assemble process plugins only from an explicit `[[plugins]]`
configuration block containing an ID, version, absolute executable path and
declared capabilities. It MUST refuse relative or missing executables, shared
libraries/bundles, duplicate plugin IDs and duplicate capability providers
before starting any child process. It MUST NOT discover plugins on disk or load
code at runtime.

#### Scenario: duplicate plugin ID
- **WHEN** configuration declares the same plugin ID twice
- **THEN** startup fails before any plugin process starts
- **AND** the error identifies the duplicate ID

#### Scenario: shared library path
- **WHEN** an executable path ends in `.so`, `.dylib`, `.dll` or `.bundle`
- **THEN** startup fails with the runtime-code-loading refusal

### Requirement: Only handshaken plugins are routable

A configured process plugin MUST be started by the daemon-owned supervisor and
MUST complete the `pluginhost` handshake with a matching ID, version and
declared capabilities before its capabilities are exposed to the product graph.
A failed or timed-out handshake MUST leave the plugin unroutable and MUST be
reported as an unhealthy plugin.

#### Scenario: version mismatch
- **WHEN** a child advertises a version different from its manifest
- **THEN** the handshake is refused
- **AND** no action is routed to that child

### Requirement: Kernel restart does not stop a healthy plugin

The kernel MUST use a dial-only session to a supervised process plugin. A
kernel-only restart MUST re-dial the existing child without stopping it; a
daemon shutdown MUST drain in-flight work for a bounded period before stopping
the child. The implementation MUST NOT claim process survival on a platform
where the documented transport cannot provide it.

#### Scenario: kernel restart
- **WHEN** the kernel process restarts while a process plugin is healthy
- **THEN** the new kernel dials the same child and completes the handshake
- **AND** the child PID is unchanged

### Requirement: Assembly is observable

The product MUST expose configured plugin readiness, supervisor state and
declared capabilities to the existing plugin surface. A plugin that is stopped,
restarting or handshake-failed MUST be distinguishable from a ready plugin.

#### Scenario: readiness
- **WHEN** an operator lists plugins after one child exits
- **THEN** the exited plugin is not reported ready
- **AND** its capabilities are not advertised as available
