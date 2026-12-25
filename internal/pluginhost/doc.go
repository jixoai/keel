// Package pluginhost supervises process plugins and implements the narrow
// local protocol the kernel and a plugin process speak.
//
// A process plugin is a statically declared executable (internal/pluginregistry,
// runtime "process"). It listens on a local endpoint and the caller dials it.
// Both sides perform a handshake before any plugin work:
//
//	client -> hello {protocol, request id, token}
//	server -> hello {plugin id, version, capabilities, pid, run id}
//
// The client refuses a mismatch; it never upgrades a version or accepts an
// undeclared capability silently.
//
// Ownership is split. A daemon-owned Supervisor starts/locks/supervises the
// process, restarts it according to RestartPolicy, and is the only side allowed
// to Stop it. A kernel process uses a distinct dial-only Session
// (DialSession/DialPlugin); a kernel shutdown closes its sessions and never
// calls Stop. On a kernel-only restart the plugin process keeps listening, the
// new kernel dials again, and the daemon Supervisor is untouched.
// Supervisor.Detach exists for an owner that must hand the process to a new
// owner: it disarms monitor/restart and releases the ownership lock without
// stopping or deleting the plugin. Stop after Detach returns ErrDetached.
//
// An attached Stop succeeds only when both the endpoint disappears and the
// handshake PID is dead. A draining or hung handler can keep the PID alive
// after the listener closes; Stop then returns ErrProcessAlive, retains
// Status().PID/Endpoint, and releases the lock so the daemon can Attach or call
// KillProcess(pid) and wait for ProcessAlive to become false.
//
// Transport is a Unix domain socket on Unix and a loopback (127.0.0.1) TCP
// listener on Windows. The endpoint is published in a 0600 rendezvous file that
// also carries a per-launch run id; the Unix socket is 0600, the state
// directory 0700 and owned by the current user (symlinks and group/world bits
// are refused). An exclusive flock/LockFileEx on the state directory is held by
// the Supervisor for the plugin's owned lifetime, so concurrent Starts or
// Attaches have one winner and cleanup can verify it still owns the files. The
// lock fd is O_CLOEXEC: a plugin child never inherits ownership, so a kernel
// crash without Detach still leaves the plugin Attach-able.
//
// Every handshake carries a per-launch random token and run id, compared in
// constant time; the token is rotated on every restart. The token is defense in
// depth, not an OS peer-credential check: a same-UID process that can read the
// state directory or the child environment can also call the plugin. A
// daemon-owned Supervisor may pass a durable regular *os.File for plugin logs;
// arbitrary io.Writers and pipes are refused so a kernel exit cannot deliver
// EPIPE to a surviving plugin. The file is reopened by path for each launch, so
// closing the kernel-side handle does not break a restart.
//
// The protocol is newline-delimited JSON, one in-flight request per connection.
// Every call carries a client-generated request id and an idempotency key. The
// plugin owns durable idempotency (an IdempotencyStore, usually backed by its
// own storage namespace; FileIdempotencyStore is a simple durable reference).
// A process plugin must report Durable() true unless the caller explicitly opts
// into an ephemeral store for tests.
// A stored record binds the key to the method and a params fingerprint, so
// reusing a key for a different call is ErrIdempotencyConflict, never a
// replayed success. The host never provides a database handle and never shares
// memory with the plugin. If a connection is lost after a request was sent, the
// host returns ErrOutcomeUnknown instead of success; Resolve(method, key) lets
// the caller ask the plugin whether that call completed. A retry uses the same
// method/key/params, so the plugin replays the stored outcome instead of
// executing twice.
//
// This package deliberately does not implement listener FD handoff or daemon
// project wiring. Supervisor.Endpoint, Detach, Session and DialPlugin are the
// hot-restart seam for that integration.
//
// Known boundaries: the local endpoint authenticates by token possession, not
// SO_PEERCRED/getpeereid; Windows has a loopback-TCP listener plus token and
// leaves ACL/security-descriptor enforcement to the installer (chmod is not an
// ACL); Unix Stop kills the plugin's process group, Windows kills the direct
// child; there is no autonomous keepalive ping (idle connections close and the
// next call reconnects); fd-leak coverage is Unix-side only.
package pluginhost
