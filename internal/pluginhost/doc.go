// Package pluginhost supervises process plugins and implements the narrow
// local protocol the kernel and a plugin process speak.
//
// A process plugin is a statically declared executable (internal/pluginregistry,
// runtime "process"). It listens on a local endpoint, the kernel dials it, and
// both sides perform a handshake before any plugin work:
//
//	client -> hello {protocol, request id, token}
//	server -> hello {plugin id, version, capabilities, pid}
//
// The kernel refuses a mismatch; it never upgrades a version or accepts an
// undeclared capability silently. Because the plugin owns the listener, a new
// kernel can attach to a surviving plugin process after a kernel-only restart:
// the new Supervisor.Attach reads the endpoint rendezvous file written by the
// plugin and dials it again. The plugin process is not restarted.
//
// Transport is a Unix domain socket on Unix and a loopback (127.0.0.1) TCP
// listener on Windows. The actual endpoint is published in a 0600 rendezvous
// file under the plugin's state directory; the socket itself is 0600 (Unix) and
// the state directory is 0700. Every handshake carries a per-supervisor random
// token, compared in constant time. The token is defense in depth, not an OS
// peer-credential check: a same-UID process that can read the state directory
// can read it.
//
// The protocol is newline-delimited JSON, one in-flight request per connection.
// Every call carries a client-generated request id and an idempotency key. The
// plugin owns durable idempotency (an IdempotencyStore, usually backed by its
// own storage namespace). The host never provides a database handle and never
// shares memory with the plugin. If a connection is lost after a request was
// sent, the host returns ErrOutcomeUnknown instead of success;
// Client.Resolve/Resolve lets the caller ask the plugin whether that key
// completed. A retry uses the same key, so the plugin can replay the stored
// outcome instead of executing twice.
//
// Process supervision restarts a crashed plugin according to RestartPolicy with
// a bounded backoff. An attached Supervisor cannot restart the process it did
// not start; it can reconnect, health-check and ask it to stop.
//
// A kernel-only restart must abandon the old Supervisor without calling Stop:
// Stop means "stop the plugin", not "detach this kernel". The plugin process
// keeps listening on the same endpoint; the new kernel calls Attach with the
// same StateDir and manifest. (The supervisor does not set a parent-death
// signal, so the child survives its launching kernel; a daemon that wants the
// opposite must implement it itself.)
//
// This package deliberately does not implement listener FD handoff or daemon
// project wiring. Supervisor.Endpoint, Attach and Reconnect are the hot-restart
// seam for that integration.
//
// Known boundaries: the local endpoint authenticates with a per-supervisor
// token compared in constant time; it is not an OS peer-credential check, so a
// same-UID process that can read the state directory or the child environment
// can also call the plugin. On Windows the socket permissions become a
// loopback-TCP listener plus the token (chmod is not an ACL). On Unix the
// socket is 0600 and the state directory 0700. Stop kills the direct child
// process, not a whole process group.
package pluginhost
