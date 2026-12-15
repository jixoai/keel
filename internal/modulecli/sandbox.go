package modulecli

// Sandbox read verbs (change keel-bash-modules, slice 1a, tasks A/B).
//
// The table exposes only `sandbox list` and `sandbox show`. Both are reads:
// they never open the database and never decide a permission themselves. The
// host's SandboxReader is the transport (operator HTTP now, in-process in
// slice 1b), and the reader returns typed Errors so the server's own code
// survives unchanged.

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
)

// SandboxRow is one device-bound sandbox address row. The field names are the
// product JSON names; the same type is the list element and the base of the
// show document.
type SandboxRow struct {
	SandboxID     string   `json:"sandboxId"`
	DeviceID      string   `json:"deviceId"`
	ParentAddress string   `json:"parentAddress"`
	OwnerBotID    string   `json:"ownerBotId"`
	Access        string   `json:"access"`
	AllowPaths    []string `json:"allowPaths"`
	DenyPaths     []string `json:"denyPaths"`
	AllowCommands []string `json:"allowCommands"`
	DenyCommands  []string `json:"denyCommands"`
	CreatedAt     string   `json:"createdAt"`
	UpdatedAt     string   `json:"updatedAt"`
}

// SandboxProfile is the redacted profile summary a show document may carry.
// Slice 1a has no address→profile binding (task 4.1), so the field is null;
// the type pins the safe projection: no absolute host path and no ENV value.
type SandboxProfile struct {
	Kind              string         `json:"kind"`
	MountPoints       []string       `json:"mountPoints"`
	FileDefault       string         `json:"fileDefault"`
	FileRules         int            `json:"fileRules"`
	CommandDefault    string         `json:"commandDefault"`
	Commands          []string       `json:"commands"`
	EnvKeys           []string       `json:"envKeys"`
	Quota             map[string]any `json:"quota"`
	GuardianTimeoutMs int64          `json:"guardianTimeoutMs"`
	Revision          int64          `json:"revision"`
}

// SandboxProjectGrant, SandboxBotGrant and SandboxSessionGrant are the three
// independent authorization groups on one address.
type SandboxProjectGrant struct {
	ProjectID string `json:"projectId"`
	Access    string `json:"access"`
}

type SandboxBotGrant struct {
	BotID  string `json:"botId"`
	Access string `json:"access"`
}

type SandboxSessionGrant struct {
	SessionID string `json:"sessionId"`
}

// SandboxGrants groups the grants so a consumer cannot confuse a project
// grant with a Bot grant.
type SandboxGrants struct {
	Projects []SandboxProjectGrant `json:"projects"`
	Bots     []SandboxBotGrant     `json:"bots"`
	Sessions []SandboxSessionGrant `json:"sessions"`
}

// SandboxDetail is the show document: the address row, a profile summary when
// one is bound, every grant, and the caller's effective access.
type SandboxDetail struct {
	SandboxRow
	Profile         *SandboxProfile `json:"profile"`
	Grants          SandboxGrants   `json:"grants"`
	EffectiveAccess string          `json:"effectiveAccess"`
}

// SandboxListRequest is the server-side filter a list command sends. Both
// filters are applied by the store query, never by a post-read client filter.
type SandboxListRequest struct {
	DeviceID      string
	ParentAddress string
}

// SandboxReader is the host transport for the sandbox read verbs.
type SandboxReader interface {
	ListSandboxes(ctx context.Context, request SandboxListRequest) ([]SandboxRow, error)
	ShowSandbox(ctx context.Context, address string) (SandboxDetail, error)
}

func sandboxListCommand() Command {
	return Command{
		Module:   "sandbox",
		Verb:     "list",
		Synopsis: "sandbox list [--device <id>] [--parent <address>] [--json|--ids|--addresses]",
		Run:      runSandboxList,
	}
}

func sandboxShowCommand() Command {
	return Command{
		Module:   "sandbox",
		Verb:     "show",
		Synopsis: "sandbox show <address> [--json]",
		Run:      runSandboxShow,
	}
}

func runSandboxList(ctx context.Context, args []string, env Env, out IO) *Failure {
	const synopsis = "sandbox list [--device <id>] [--parent <address>] [--json|--ids|--addresses]"
	out = env.safeIO(out)
	fs := flag.NewFlagSet("keel sandbox list", flag.ContinueOnError)
	server := fs.String("server", env.DefaultServer, "keel serve address")
	asJSON := fs.Bool("json", false, "print one JSON document")
	ids := fs.Bool("ids", false, "print one sandbox id per line")
	addresses := fs.Bool("addresses", false, "print one sandbox address per line")
	device := fs.String("device", "", "only list sandboxes on this device")
	parent := fs.String("parent", "", "only list direct children of this address")
	positionals, help, failure := parseFlags(fs, args, out, synopsis)
	if failure != nil {
		return failure
	}
	if help {
		return nil
	}
	if len(positionals) != 0 {
		return UsageFailure("usage: keel %s", synopsis)
	}
	if *asJSON && (*ids || *addresses) {
		return UsageFailure("--json cannot be combined with --ids or --addresses")
	}
	if *ids && *addresses {
		return UsageFailure("--ids and --addresses are mutually exclusive")
	}
	reader, failure := env.sandboxReader(*server)
	if failure != nil {
		return failure
	}
	rows, err := reader.ListSandboxes(ctx, SandboxListRequest{
		DeviceID:      strings.TrimSpace(*device),
		ParentAddress: strings.TrimSpace(*parent),
	})
	if err != nil {
		return FailureFrom(err)
	}
	if *asJSON {
		if err := WriteDocument(out.Stdout, struct {
			Sandboxes []SandboxRow `json:"sandboxes"`
		}{Sandboxes: normalizeSandboxRows(rows)}); err != nil {
			return FailureFrom(err)
		}
		return nil
	}
	if *ids || *addresses {
		for _, row := range rows {
			if _, err := fmt.Fprintln(out.Stdout, row.SandboxID); err != nil {
				return FailureFrom(err)
			}
		}
		return nil
	}
	if len(rows) == 0 {
		_, _ = fmt.Fprintln(out.Stdout, "no sandboxes")
		return nil
	}
	if err := printSandboxList(out.Stdout, rows); err != nil {
		return FailureFrom(err)
	}
	return nil
}

func runSandboxShow(ctx context.Context, args []string, env Env, out IO) *Failure {
	const synopsis = "sandbox show <address> [--json]"
	out = env.safeIO(out)
	fs := flag.NewFlagSet("keel sandbox show", flag.ContinueOnError)
	server := fs.String("server", env.DefaultServer, "keel serve address")
	asJSON := fs.Bool("json", false, "print one JSON document")
	positionals, help, failure := parseFlags(fs, args, out, synopsis)
	if failure != nil {
		return failure
	}
	if help {
		return nil
	}
	if len(positionals) != 1 || strings.TrimSpace(positionals[0]) == "" {
		return UsageFailure("usage: keel %s", synopsis)
	}
	address := strings.TrimSpace(positionals[0])
	reader, failure := env.sandboxReader(*server)
	if failure != nil {
		return failure
	}
	detail, err := reader.ShowSandbox(ctx, address)
	if err != nil {
		return FailureFrom(err)
	}
	if *asJSON {
		if err := WriteDocument(out.Stdout, struct {
			Sandbox SandboxDetail `json:"sandbox"`
		}{Sandbox: normalizeSandboxDetail(detail)}); err != nil {
			return FailureFrom(err)
		}
		return nil
	}
	if err := printSandboxDetail(out.Stdout, detail); err != nil {
		return FailureFrom(err)
	}
	return nil
}

// safeIO keeps a zero-value Env from handing a nil writer to flag; the
// dispatcher always passes real streams, but a nil writer would panic inside
// PrintDefaults on --help.
func (e Env) safeIO(out IO) IO {
	if out.Stdout == nil {
		out.Stdout = io.Discard
	}
	if out.Stderr == nil {
		out.Stderr = io.Discard
	}
	return out
}

func (e Env) sandboxReader(server string) (SandboxReader, *Failure) {
	if e.NewSandbox == nil {
		return nil, RefusedFailure(Error{
			Code: "internal_error", Message: "this host does not provide the sandbox reader",
		})
	}
	reader, err := e.NewSandbox(server)
	if err != nil {
		return nil, FailureFrom(err)
	}
	return reader, nil
}

func normalizeSandboxRows(rows []SandboxRow) []SandboxRow {
	if rows == nil {
		return []SandboxRow{}
	}
	return rows
}

func normalizeSandboxDetail(detail SandboxDetail) SandboxDetail {
	detail.AllowPaths = normalizeStringSlice(detail.AllowPaths)
	detail.DenyPaths = normalizeStringSlice(detail.DenyPaths)
	detail.AllowCommands = normalizeStringSlice(detail.AllowCommands)
	detail.DenyCommands = normalizeStringSlice(detail.DenyCommands)
	detail.Grants.Projects = normalizeProjectGrants(detail.Grants.Projects)
	detail.Grants.Bots = normalizeBotGrants(detail.Grants.Bots)
	detail.Grants.Sessions = normalizeSessionGrants(detail.Grants.Sessions)
	return detail
}

func normalizeStringSlice(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func normalizeProjectGrants(grants []SandboxProjectGrant) []SandboxProjectGrant {
	if grants == nil {
		return []SandboxProjectGrant{}
	}
	return grants
}

func normalizeBotGrants(grants []SandboxBotGrant) []SandboxBotGrant {
	if grants == nil {
		return []SandboxBotGrant{}
	}
	return grants
}

func normalizeSessionGrants(grants []SandboxSessionGrant) []SandboxSessionGrant {
	if grants == nil {
		return []SandboxSessionGrant{}
	}
	return grants
}

// printSandboxList is the one human list table: ADDRESS DEVICE PARENT OWNER
// ACCESS. It is stable across terminals; no color is emitted.
func printSandboxList(w io.Writer, rows []SandboxRow) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "ADDRESS\tDEVICE\tPARENT\tOWNER\tACCESS"); err != nil {
		return err
	}
	for _, row := range rows {
		parent := row.ParentAddress
		if parent == "" {
			parent = "-"
		}
		if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
			row.SandboxID, row.DeviceID, parent, row.OwnerBotID, row.Access); err != nil {
			return err
		}
	}
	return tw.Flush()
}

// printSandboxDetail is key/value lines: one field per row, no JSON required.
func printSandboxDetail(w io.Writer, detail SandboxDetail) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	write := func(label, value string) error {
		_, err := fmt.Fprintf(tw, "%s\t%s\n", label, value)
		return err
	}
	parent := detail.ParentAddress
	if parent == "" {
		parent = "-"
	}
	profile := "unbound"
	if detail.Profile != nil {
		profile = detail.Profile.Kind + " (revision " + strconv.FormatInt(detail.Profile.Revision, 10) + ")"
	}
	for _, line := range []struct{ label, value string }{
		{"address", detail.SandboxID},
		{"device", detail.DeviceID},
		{"parent", parent},
		{"owner", detail.OwnerBotID},
		{"access", detail.Access},
		{"allow paths", joinOrDash(detail.AllowPaths)},
		{"deny paths", joinOrDash(detail.DenyPaths)},
		{"allow commands", joinOrDash(detail.AllowCommands)},
		{"deny commands", joinOrDash(detail.DenyCommands)},
		{"profile", profile},
		{"effective access", valueOrDash(detail.EffectiveAccess)},
	} {
		if err := write(line.label, line.value); err != nil {
			return err
		}
	}
	for _, grant := range detail.Grants.Projects {
		if err := write("project grant", grant.ProjectID+" ("+grant.Access+")"); err != nil {
			return err
		}
	}
	for _, grant := range detail.Grants.Bots {
		if err := write("bot grant", grant.BotID+" ("+grant.Access+")"); err != nil {
			return err
		}
	}
	for _, grant := range detail.Grants.Sessions {
		if err := write("session selection", grant.SessionID); err != nil {
			return err
		}
	}
	if err := write("created", valueOrDash(detail.CreatedAt)); err != nil {
		return err
	}
	if err := write("updated", valueOrDash(detail.UpdatedAt)); err != nil {
		return err
	}
	return tw.Flush()
}

func joinOrDash(values []string) string {
	if len(values) == 0 {
		return "-"
	}
	return strings.Join(values, ", ")
}

func valueOrDash(value string) string {
	if strings.TrimSpace(value) == "" {
		return "-"
	}
	return value
}
