// Package sandbox is Keel's capability-mapping model (issue #159): a sandbox is
// a named, tenant-scoped device view (host directories virtualized read-only,
// a command view, ENV, quota and an owner), not a second shell and not a
// workspace.
//
// The package owns the definition model, the rule language (allow / deny /
// guardian, aliases), the process-local definition registry, the guardian
// interception seam and the quota envelope. Actual execution goes through
// internal/bashbridge: the only package allowed to import gbash. Nothing here
// imports gbash, so the rule language is testable without a shell.
//
// The boundary this package enforces (change keel-sandbox, design §2):
//
//   - the Bot workspace (internal/layerfs, session-scoped) is private; a
//     sandbox run never mounts it;
//   - a sandbox device is a read-only host directory view; it is never mounted
//     at "/" or "/workspace";
//   - content crosses the boundary only through the explicit transfer
//     primitive (slice 1b), never by remounting one plane as the other;
//   - gbash is virtual: there are no host processes and no network. A host
//     sandbox in this package is a virtualized file view, not a real OS
//     sandbox. A real-process host sandbox is a separate, higher-risk decision
//     and is not implemented here.
package sandbox
