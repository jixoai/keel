// Package modulecli is the one dispatcher behind the bash-facing module
// surface (change keel-bash-modules, slice 1a).
//
// The table is closed: a command exists only if the host registered exactly
// that (module, verb) pair. Dispatch never guesses, never consults a registry
// at run time beyond the exact key, and never falls back to "the only verb".
// An unknown module or verb is a usage error (exit 2) and performs no request.
//
// Two hosts call the same dispatcher:
//
//   - the operator CLI (`cmd/keel`) supplies an HTTP-backed Reader;
//   - the agent shell (slice 1b) will supply an in-process Reader.
//
// This package owns the grammar, the envelope, the selectors and the exit
// mapping. It does not own transport, permission decisions or hospitality
// toward any single host: readers return typed Errors and the dispatcher
// renders them unchanged.
package modulecli

import (
	"context"
	"flag"
	"io"
	"sort"
	"strconv"
	"strings"
)

// IO is the pair of streams a command writes. Keeping it explicit (instead of
// reaching for os.Stdout) lets the same table run in a test and, later, inside
// the agent shell where output is captured as a tool result.
type IO struct {
	Stdout io.Writer
	Stderr io.Writer
}

// Env is the host-supplied context a command may need. A host that does not
// implement a module simply does not register its commands; a nil factory is
// therefore a programmer error, reported as an internal failure rather than a
// panic in a user-facing binary.
type Env struct {
	// DefaultServer is the host's default operator endpoint. The operator CLI
	// sets it from $KEEL_SERVE_ADDR / its built-in default; the in-process host
	// leaves it empty.
	DefaultServer string
	// NewSandbox builds the sandbox reader for one invocation. The operator CLI
	// resolves auth here; the in-process host resolves the session principal.
	NewSandbox func(server string) (SandboxReader, error)
	// NewProject builds the project reader for one invocation (slice 1a C).
	NewProject func(server string) (ProjectReader, error)
	// NewBoard builds the board reader for one invocation (slice 1a D).
	NewBoard func(server string) (BoardReader, error)
	// NewPermissionPolicy builds the permission policy transport for one
	// invocation (change keel-bash-host-exec, #621; S3).
	NewPermissionPolicy func(server string) (PermissionPolicyWriter, error)
	// Authorize is the host's per-subcommand permission check (the in-process
	// agent host supplies the shared access authorizer; the operator CLI leaves
	// it nil and the HTTP route gate decides). When set, a non-nil Failure is
	// returned before any transport request.
	Authorize func(ctx context.Context, key string) *Failure
}

// Command is one leaf of the closed table.
type Command struct {
	// Module is the top-level verb, e.g. "sandbox". Only sealed identifiers are
	// used; there is no free-form module name.
	Module string
	// Verb is the second token, e.g. "list".
	Verb string
	// Synopsis is the one-line usage a human sees for --help and usage errors.
	Synopsis string
	// Run parses its own args and writes success output. It returns nil on
	// success and a *Failure carrying the exit code and error document
	// otherwise.
	Run func(ctx context.Context, args []string, env Env, out IO) *Failure
}

// Registry is a closed command table. Build it once at host startup and
// dispatch every invocation against it.
type Registry struct {
	commands map[string]Command
}

func commandKey(module, verb string) string { return module + "\x00" + verb }

// New builds a registry from the given commands. A duplicate (module, verb)
// pair or an incomplete command is a programming error in the host's static
// table, so New panics instead of silently dropping a command.
func New(commands ...Command) *Registry {
	registry := &Registry{commands: make(map[string]Command, len(commands))}
	for _, command := range commands {
		if command.Module == "" || command.Verb == "" || command.Run == nil {
			panic("modulecli: command needs a module, a verb and a Run function")
		}
		key := commandKey(command.Module, command.Verb)
		if _, exists := registry.commands[key]; exists {
			panic("modulecli: duplicate command " + command.Module + " " + command.Verb)
		}
		registry.commands[key] = command
	}
	return registry
}

// Dispatch runs one module invocation. args[0] is the verb; the rest belongs
// to the command. The returned int is the process exit code: 0 success, 1
// refused/failed, 2 usage/argument error, 3 pending approval.
func (r *Registry) Dispatch(ctx context.Context, module string, args []string, env Env, out IO) int {
	if r == nil {
		return emitFailure(out, RefusedFailure(Error{
			Code: "internal_error", Message: "the module command table is not configured",
		}), wantsJSON(args))
	}
	if len(args) == 0 {
		return emitFailure(out, UsageFailure(
			"keel %s: a verb is required (available: %s)", module, strings.Join(r.verbsFor(module), ", ")),
			false)
	}
	verb := strings.TrimSpace(args[0])
	command, ok := r.commands[commandKey(module, verb)]
	if !ok {
		available := r.verbsFor(module)
		message := "unknown verb " + strconv.Quote(verb) + " for module " + strconv.Quote(module)
		if len(available) == 0 {
			message += " (the module is not registered on this host)"
		} else {
			message += " (available: " + strings.Join(available, ", ") + ")"
		}
		return emitFailure(out, UsageFailure("%s", message), wantsJSON(args))
	}
	if failure := command.Run(ctx, args[1:], env, out); failure != nil {
		return emitFailure(out, failure, wantsJSON(args))
	}
	return ExitOK
}

// verbsFor lists the registered verbs of one module in stable order, so an
// unknown-verb message is deterministic.
func (r *Registry) verbsFor(module string) []string {
	verbs := make([]string, 0, len(r.commands))
	for key := range r.commands {
		if strings.HasPrefix(key, module+"\x00") {
			verbs = append(verbs, strings.SplitN(key, "\x00", 2)[1])
		}
	}
	sort.Strings(verbs)
	return verbs
}

// ReadOnlyCommands is the closed command table: the sandbox module's two
// read verbs, the four project read verbs, the five board read verbs and the
// permission policy command (list|show|set|delete, change
// keel-bash-host-exec S3). Unknown verbs are deliberately absent and land in
// later slices; adding them registers new rows here, never a plugin or a
// dynamic lookup.
func ReadOnlyCommands() []Command {
	return []Command{
		sandboxListCommand(),
		sandboxShowCommand(),
		projectListCommand(),
		projectShowCommand(),
		projectMemberListCommand(),
		projectSessionListCommand(),
		boardStatusCommand(),
		boardChannelsCommand(),
		boardTasksCommand(),
		boardTaskCommand(),
		boardMessagesCommand(),
		permissionPolicyListCommand(),
	}
}

// parseFlags runs a leaf FlagSet with output captured by the dispatcher. Flags
// and positionals may interleave (`show <address> --json` reads like the help
// text), so it resumes after each positional. On --help it prints the synopsis
// and defaults to stdout and reports help=true (the caller returns success).
// Any parse error becomes a usage Failure whose message is the only thing
// written in human mode, and whose document is the only thing written in
// --json mode.
func parseFlags(fs *flag.FlagSet, args []string, out IO, synopsis string) (positionals []string, help bool, failure *Failure) {
	fs.SetOutput(io.Discard)
	positionals = make([]string, 0, len(args))
	for {
		if err := fs.Parse(args); err != nil {
			if err == flag.ErrHelp {
				fs.SetOutput(out.Stdout)
				fs.Usage = func() {}
				if synopsis != "" {
					_, _ = io.WriteString(out.Stdout, "usage: "+synopsis+"\n")
				}
				fs.PrintDefaults()
				fs.SetOutput(io.Discard)
				return nil, true, nil
			}
			return nil, false, UsageFailure("%s: %v", synopsis, err)
		}
		rest := fs.Args()
		if len(rest) == 0 {
			return positionals, false, nil
		}
		positionals = append(positionals, rest[0])
		args = rest[1:]
	}
}
