// Package execpolicy is the one command-rule evaluator shared by the sandbox
// capability (internal/sandbox CommandPolicy) and the session host-executable
// permission policy (internal/access PermissionPolicy). It owns the rule
// language: rule modes, validation, bounded shell-glob matching, alias
// resolution, precedence (deny > guardian > allow > default) and evaluation
// over a scope chain (session → bot → account → tenant, strictest wins).
//
// It imports only the standard library. Host executable resolution and
// containment live in internal/hostcmd and enter validation through the
// ValidateOptions.ResolveExecutable callback, so this package stays a pure
// rule engine with no filesystem or process access.
package execpolicy
