// Package browserport defines Keel's provider-neutral browser contract
// (change keel-browser-port).
//
// The package is a contract, not a browser engine. It defines:
//
//   - one closed page-command set (open, read, snapshot, click, fill, press,
//     scroll, waitFor, upload, download, screenshot, getState) plus the control
//     operations resume, release and close; heartbeat is a separate
//     Port.Heartbeat control, not a page command;
//   - identity that comes only from a trusted Invocation (tenant, Bot, account,
//     session and tool-call id); accountRef and profileRef are opaque strings
//     the calling plugin derives from that trusted principal and its own domain
//     store, never from model arguments;
//   - one active lease per profile, keyed by tenant/account/profile, with a
//     bounded TTL, a bounded total lifetime, typed profile_busy/lease_lost and
//     idempotent release/close;
//   - human-in-the-loop through needs_human and resume, with no credential or
//     cookie capture;
//   - typed outcomes (ok, needs_human, timeout, cancelled, unknown_outcome,
//     failed) that distinguish a timeout phase, an attempted side effect and a
//     terminal unknown outcome from an ordinary failure;
//   - evidence with URL, title, capture time, bounded HTML/text, flat screenshot
//     and download fields, and SHA-256 hashes; credential-shaped values are
//     redacted, and a redaction failure fails the command instead of returning
//     the secret;
//   - a host-side unknown-outcome journal (journal.go) that stores only
//     unknown_outcome/reconciliation rows with evidence hashes and trusted
//     caller/operator reads. It is not a model-facing tool;
//   - identifier-only audit rows (audit.go) for every command, lease transition
//     and journal operation, written through the host's existing auth_events
//     ledger rather than a parallel table; the wire withholds a result when its
//     terminal row cannot be written.
//
// Keel ships the in-process mock adapter (Mock) as the conformance reference.
// The BU adapter is a follow-up: it must implement the same Port and pass the
// conformance suite in internal/browserport/browserporttest without changing
// this contract or exposing Omni command names.
//
// This package deliberately has no dependency on harnessext, the product tool
// assembly or any external module. Wire verifies the plugincontext envelope and
// maps its Principal onto Invocation; the host mounts the route and generates
// the per-process secret, while injecting it into the one sidecar whose
// manifest declares the env names is task 1.6. The conditional `browser`
// product tool is a separate change.
package browserport
