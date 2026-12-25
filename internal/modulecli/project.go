package modulecli

// Project read verbs (change keel-bash-modules, slice 1a, tasks C.1–C.3).
//
// The verbs are reads: `list`, `show`, `member list`, `session list`. They never
// open the database and never decide a permission themselves. The host's
// ProjectReader is the transport (operator HTTP now, in-process in a later
// slice), and it returns the server's own document so the CLI adds no second
// project schema (proposal §4).
//
// `show` is deliberately pass-through: the server builds one document that
// includes the requested sections, and a failing section fails the whole
// response. The command therefore renders exactly what arrived — a section the
// server did not send is reported as "not included", never as an empty one that
// would look complete (task C.3).

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

// ProjectListRequest is the server-side filter a list command sends.
type ProjectListRequest struct {
	IncludeArchived bool
}

// ProjectShowRequest names the project and the sections to include. Include
// is an ordered, closed list (`members,sessions,sandboxes,board`); the server
// refuses any other token before it reads a section.
type ProjectShowRequest struct {
	ProjectID string
	Include   []string
}

// ProjectShowSections is the one include set `keel project show` asks for: the
// four sections that let a shell answer one question with one request.
var ProjectShowSections = []string{"members", "sessions", "sandboxes", "board"}

// ProjectReader is the host transport for the project read verbs. Each method
// returns the server's JSON document unchanged.
type ProjectReader interface {
	ListProjects(ctx context.Context, request ProjectListRequest) (json.RawMessage, error)
	ShowProject(ctx context.Context, request ProjectShowRequest) (json.RawMessage, error)
	ListProjectMembers(ctx context.Context, projectID string) (json.RawMessage, error)
	ListProjectSessions(ctx context.Context, projectID string) (json.RawMessage, error)
}

func projectListCommand() Command {
	return Command{
		Module:   "project",
		Verb:     "list",
		Synopsis: "project list [--include-archived] [--json|--ids]",
		Run:      runProjectList,
	}
}

func projectShowCommand() Command {
	return Command{
		Module:   "project",
		Verb:     "show",
		Synopsis: "project show <projectId> [--json]",
		Run:      runProjectShow,
	}
}

// projectMemberListCommand is the two-token verb `project member list`; the
// dispatcher passes "member" as the verb and "<id>" as one positional. The
// grammar is closed: `member` is a group whose only registered child is `list`.
func projectMemberListCommand() Command {
	return Command{
		Module:   "project",
		Verb:     "member",
		Synopsis: "project member list <projectId> [--json|--ids]",
		Run:      runProjectMemberList,
	}
}

func projectSessionListCommand() Command {
	return Command{
		Module:   "project",
		Verb:     "session",
		Synopsis: "project session list <projectId> [--json|--ids]",
		Run:      runProjectSessionList,
	}
}

func (e Env) projectReader(server string) (ProjectReader, *Failure) {
	if e.NewProject == nil {
		return nil, RefusedFailure(Error{
			Code: "internal_error", Message: "this host does not provide the project reader",
		})
	}
	reader, err := e.NewProject(server)
	if err != nil {
		return nil, FailureFrom(err)
	}
	return reader, nil
}

func runProjectList(ctx context.Context, args []string, env Env, out IO) *Failure {
	const synopsis = "project list [--include-archived] [--json|--ids]"
	out = env.safeIO(out)
	fs := flag.NewFlagSet("keel project list", flag.ContinueOnError)
	server := fs.String("server", env.DefaultServer, "keel serve address")
	asJSON := fs.Bool("json", false, "print one JSON document")
	ids := fs.Bool("ids", false, "print one project id per line")
	includeArchived := fs.Bool("include-archived", false, "include archived projects")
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
	if *asJSON && *ids {
		return UsageFailure("--json cannot be combined with --ids")
	}
	reader, failure := env.projectReader(*server)
	if failure != nil {
		return failure
	}
	document, err := reader.ListProjects(ctx, ProjectListRequest{IncludeArchived: *includeArchived})
	if err != nil {
		return FailureFrom(err)
	}
	document, err = ensurePlural(document, "projects")
	if err != nil {
		return FailureFrom(err)
	}
	if *asJSON {
		return writeRaw(out.Stdout, document)
	}
	rows, err := decodeProjectRows(document)
	if err != nil {
		return FailureFrom(err)
	}
	if *ids {
		for _, row := range rows {
			if _, err := fmt.Fprintln(out.Stdout, row.ProjectID); err != nil {
				return FailureFrom(err)
			}
		}
		return nil
	}
	if len(rows) == 0 {
		_, _ = fmt.Fprintln(out.Stdout, "no projects")
		return nil
	}
	return printProjectRows(out.Stdout, rows)
}

func runProjectShow(ctx context.Context, args []string, env Env, out IO) *Failure {
	const synopsis = "project show <projectId> [--json]"
	out = env.safeIO(out)
	fs := flag.NewFlagSet("keel project show", flag.ContinueOnError)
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
	projectID := strings.TrimSpace(positionals[0])
	reader, failure := env.projectReader(*server)
	if failure != nil {
		return failure
	}
	document, err := reader.ShowProject(ctx, ProjectShowRequest{
		ProjectID: projectID, Include: append([]string(nil), ProjectShowSections...),
	})
	if err != nil {
		return FailureFrom(err)
	}
	if err := requireProjectSection(document); err != nil {
		// A document without its `project` object is a broken answer, not an
		// empty project: the command refuses in both modes so a caller never
		// receives a document it would have to interpret.
		return RefusedFailure(Error{Code: "request_failed", Message: err.Error()})
	}
	if *asJSON {
		return writeRaw(out.Stdout, document)
	}
	return printProjectShow(out.Stdout, document)
}

// requireProjectSection proves the document carries the `project` object every
// include set carries. An empty body and a document whose project is null are
// both refused.
func requireProjectSection(document json.RawMessage) error {
	if len(strings.TrimSpace(string(document))) == 0 {
		return fmt.Errorf("the server returned no project document")
	}
	var sections struct {
		Project json.RawMessage `json:"project"`
	}
	if err := json.Unmarshal(document, &sections); err != nil {
		return fmt.Errorf("decode the project document: %w", err)
	}
	if !isSectionPresent(sections.Project) {
		return fmt.Errorf("the server's project document has no project section")
	}
	return nil
}

func runProjectMemberList(ctx context.Context, args []string, env Env, out IO) *Failure {
	const synopsis = "project member list <projectId> [--json|--ids]"
	out = env.safeIO(out)
	fs := flag.NewFlagSet("keel project member list", flag.ContinueOnError)
	server := fs.String("server", env.DefaultServer, "keel serve address")
	asJSON := fs.Bool("json", false, "print one JSON document")
	ids := fs.Bool("ids", false, "print one bot id per line")
	positionals, help, failure := parseFlags(fs, args, out, synopsis)
	if failure != nil {
		return failure
	}
	if help {
		return nil
	}
	if !memberListGrammar(positionals) {
		return UsageFailure("usage: keel %s", synopsis)
	}
	if *asJSON && *ids {
		return UsageFailure("--json cannot be combined with --ids")
	}
	projectID := strings.TrimSpace(positionals[1])
	reader, failure := env.projectReader(*server)
	if failure != nil {
		return failure
	}
	document, err := reader.ListProjectMembers(ctx, projectID)
	if err != nil {
		return FailureFrom(err)
	}
	document, err = ensurePlural(document, "members")
	if err != nil {
		return FailureFrom(err)
	}
	if *asJSON {
		return writeRaw(out.Stdout, document)
	}
	rows, err := decodeProjectMembers(document)
	if err != nil {
		return FailureFrom(err)
	}
	if *ids {
		for _, row := range rows {
			if _, err := fmt.Fprintln(out.Stdout, row.BotID); err != nil {
				return FailureFrom(err)
			}
		}
		return nil
	}
	if len(rows) == 0 {
		_, _ = fmt.Fprintln(out.Stdout, "no members")
		return nil
	}
	tw := tabwriter.NewWriter(out.Stdout, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "BOT\tNAME\tTITLE"); err != nil {
		return FailureFrom(err)
	}
	for _, row := range rows {
		name, title := "-", "-"
		if row.Bot != nil {
			if strings.TrimSpace(row.Bot.Name) != "" {
				name = row.Bot.Name
			}
			if strings.TrimSpace(row.Bot.Title) != "" {
				title = row.Bot.Title
			}
		}
		if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\n", row.BotID, name, title); err != nil {
			return FailureFrom(err)
		}
	}
	if err := tw.Flush(); err != nil {
		return FailureFrom(err)
	}
	return nil
}

func runProjectSessionList(ctx context.Context, args []string, env Env, out IO) *Failure {
	const synopsis = "project session list <projectId> [--json|--ids]"
	out = env.safeIO(out)
	fs := flag.NewFlagSet("keel project session list", flag.ContinueOnError)
	server := fs.String("server", env.DefaultServer, "keel serve address")
	asJSON := fs.Bool("json", false, "print one JSON document")
	ids := fs.Bool("ids", false, "print one session id per line")
	positionals, help, failure := parseFlags(fs, args, out, synopsis)
	if failure != nil {
		return failure
	}
	if help {
		return nil
	}
	if !memberListGrammar(positionals) {
		return UsageFailure("usage: keel %s", synopsis)
	}
	if *asJSON && *ids {
		return UsageFailure("--json cannot be combined with --ids")
	}
	projectID := strings.TrimSpace(positionals[1])
	reader, failure := env.projectReader(*server)
	if failure != nil {
		return failure
	}
	document, err := reader.ListProjectSessions(ctx, projectID)
	if err != nil {
		return FailureFrom(err)
	}
	document, err = ensurePlural(document, "sessions")
	if err != nil {
		return FailureFrom(err)
	}
	if *asJSON {
		return writeRaw(out.Stdout, document)
	}
	rows, err := decodeProjectSessions(document)
	if err != nil {
		return FailureFrom(err)
	}
	if *ids {
		for _, row := range rows {
			if _, err := fmt.Fprintln(out.Stdout, row.SessionID); err != nil {
				return FailureFrom(err)
			}
		}
		return nil
	}
	if len(rows) == 0 {
		_, _ = fmt.Fprintln(out.Stdout, "no sessions")
		return nil
	}
	tw := tabwriter.NewWriter(out.Stdout, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "SESSION\tLINKED"); err != nil {
		return FailureFrom(err)
	}
	for _, row := range rows {
		if _, err := fmt.Fprintf(tw, "%s\t%s\n", row.SessionID, valueOrDash(row.LinkedAt)); err != nil {
			return FailureFrom(err)
		}
	}
	if err := tw.Flush(); err != nil {
		return FailureFrom(err)
	}
	return nil
}

// memberListGrammar is the closed two-token shape `<group> list <projectId>`:
// the group word is already the dispatched verb, so what remains is `list` and
// exactly one project id. `member add` never reaches the module table.
func memberListGrammar(positionals []string) bool {
	return len(positionals) == 2 &&
		strings.TrimSpace(positionals[0]) == "list" &&
		strings.TrimSpace(positionals[1]) != ""
}

// writeRaw writes one server document, newline-terminated, re-indented. The
// bytes are the server's own JSON: the CLI adds no field, renames nothing and
// drops nothing.
func writeRaw(w io.Writer, document json.RawMessage) *Failure {
	if err := WriteDocument(w, document); err != nil {
		return FailureFrom(err)
	}
	return nil
}

// ensurePlural returns the server document unchanged when it is a JSON object,
// and the empty plural document when a 2xx carried no body at all. An empty
// success body means "no rows", not a malformed document.
func ensurePlural(document json.RawMessage, plural string) (json.RawMessage, error) {
	if len(strings.TrimSpace(string(document))) > 0 {
		var object map[string]json.RawMessage
		if err := json.Unmarshal(document, &object); err != nil {
			return nil, fmt.Errorf("the server's %s document is not a JSON object: %w", plural, err)
		}
		return document, nil
	}
	return json.RawMessage(`{"` + plural + `":[]}`), nil
}

// projectRow is the human projection of one project list row.
type projectRow struct {
	ProjectID   string  `json:"projectId"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	ArchivedAt  *string `json:"archivedAt"`
	UpdatedAt   string  `json:"updatedAt"`
}

type projectListDocument struct {
	Projects []projectRow `json:"projects"`
}

func decodeProjectRows(document json.RawMessage) ([]projectRow, error) {
	var decoded projectListDocument
	if err := json.Unmarshal(document, &decoded); err != nil {
		return nil, fmt.Errorf("decode the project list document: %w", err)
	}
	if decoded.Projects == nil {
		decoded.Projects = []projectRow{}
	}
	return decoded.Projects, nil
}

func printProjectRows(w io.Writer, rows []projectRow) *Failure {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "PROJECT\tNAME\tARCHIVED\tUPDATED"); err != nil {
		return FailureFrom(err)
	}
	for _, row := range rows {
		archived := "no"
		if row.ArchivedAt != nil && strings.TrimSpace(*row.ArchivedAt) != "" {
			archived = "yes"
		}
		if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", row.ProjectID, row.Name, archived, valueOrDash(row.UpdatedAt)); err != nil {
			return FailureFrom(err)
		}
	}
	if err := tw.Flush(); err != nil {
		return FailureFrom(err)
	}
	return nil
}

type projectMemberRow struct {
	BotID     string `json:"botId"`
	CreatedAt string `json:"createdAt"`
	Bot       *struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Title string `json:"title"`
	} `json:"bot"`
}

type projectMemberDocument struct {
	Members []projectMemberRow `json:"members"`
}

func decodeProjectMembers(document json.RawMessage) ([]projectMemberRow, error) {
	var decoded projectMemberDocument
	if err := json.Unmarshal(document, &decoded); err != nil {
		return nil, fmt.Errorf("decode the project members document: %w", err)
	}
	if decoded.Members == nil {
		decoded.Members = []projectMemberRow{}
	}
	return decoded.Members, nil
}

// decodeMemberSection reads the members array of a project document. The
// standalone /members route wraps it in an object; the composed document
// carries the array itself, so the two shapes need two decoders rather than a
// guessed one.
func decodeMemberSection(section json.RawMessage) ([]projectMemberRow, error) {
	var rows []projectMemberRow
	if err := json.Unmarshal(section, &rows); err != nil {
		return nil, fmt.Errorf("decode the project members section: %w", err)
	}
	if rows == nil {
		rows = []projectMemberRow{}
	}
	return rows, nil
}

type projectSessionRow struct {
	SessionID string `json:"sessionId"`
	LinkedAt  string `json:"linkedAt"`
}

type projectSessionDocument struct {
	Sessions []projectSessionRow `json:"sessions"`
}

func decodeProjectSessions(document json.RawMessage) ([]projectSessionRow, error) {
	var decoded projectSessionDocument
	if err := json.Unmarshal(document, &decoded); err != nil {
		return nil, fmt.Errorf("decode the project sessions document: %w", err)
	}
	if decoded.Sessions == nil {
		decoded.Sessions = []projectSessionRow{}
	}
	return decoded.Sessions, nil
}

// decodeSessionSection is decodeMemberSection's session counterpart: the
// composed document carries the array, the standalone route wraps it.
func decodeSessionSection(section json.RawMessage) ([]projectSessionRow, error) {
	var rows []projectSessionRow
	if err := json.Unmarshal(section, &rows); err != nil {
		return nil, fmt.Errorf("decode the project sessions section: %w", err)
	}
	if rows == nil {
		rows = []projectSessionRow{}
	}
	return rows, nil
}

// printProjectShow renders the one show document as labelled sections. A
// section the server did not send prints "not included" in its own section
// header, so a narrowed document is never mistaken for a complete one (task
// C.3). The order of the sections is fixed: project, members, sessions,
// sandboxes, board.
func printProjectShow(w io.Writer, document json.RawMessage) *Failure {
	var sections struct {
		Project   json.RawMessage `json:"project"`
		Members   json.RawMessage `json:"members"`
		Sessions  json.RawMessage `json:"sessions"`
		Sandboxes json.RawMessage `json:"sandboxes"`
		Board     json.RawMessage `json:"board"`
	}
	if err := json.Unmarshal(document, &sections); err != nil {
		return FailureFrom(fmt.Errorf("decode the project document: %w", err))
	}
	var project projectRow
	if err := json.Unmarshal(sections.Project, &project); err != nil {
		return FailureFrom(fmt.Errorf("decode the project section: %w", err))
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	write := func(label, value string) *Failure {
		if _, err := fmt.Fprintf(tw, "%s\t%s\n", label, value); err != nil {
			return FailureFrom(err)
		}
		return nil
	}
	archived := "no"
	if project.ArchivedAt != nil && strings.TrimSpace(*project.ArchivedAt) != "" {
		archived = "yes"
	}
	description := project.Description
	if strings.TrimSpace(description) == "" {
		description = "-"
	}
	for _, line := range []struct{ label, value string }{
		{"project", project.ProjectID},
		{"name", project.Name},
		{"description", description},
		{"archived", archived},
		{"updated", valueOrDash(project.UpdatedAt)},
	} {
		if failure := write(line.label, line.value); failure != nil {
			return failure
		}
	}

	// members
	if isSectionPresent(sections.Members) {
		members, err := decodeMemberSection(sections.Members)
		if err != nil {
			return FailureFrom(err)
		}
		if failure := write("members", fmt.Sprintf("%d", len(members))); failure != nil {
			return failure
		}
		if len(members) > 0 {
			if _, err := fmt.Fprintln(tw); err != nil {
				return FailureFrom(err)
			}
			if _, err := fmt.Fprintln(tw, "BOT\tNAME\tTITLE"); err != nil {
				return FailureFrom(err)
			}
			for _, row := range members {
				name, title := "-", "-"
				if row.Bot != nil {
					if strings.TrimSpace(row.Bot.Name) != "" {
						name = row.Bot.Name
					}
					if strings.TrimSpace(row.Bot.Title) != "" {
						title = row.Bot.Title
					}
				}
				if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\n", row.BotID, name, title); err != nil {
					return FailureFrom(err)
				}
			}
		}
	} else if failure := write("members", "not included"); failure != nil {
		return failure
	}

	// sessions
	if isSectionPresent(sections.Sessions) {
		sessions, err := decodeSessionSection(sections.Sessions)
		if err != nil {
			return FailureFrom(err)
		}
		if failure := write("sessions", fmt.Sprintf("%d", len(sessions))); failure != nil {
			return failure
		}
		if len(sessions) > 0 {
			if _, err := fmt.Fprintln(tw); err != nil {
				return FailureFrom(err)
			}
			if _, err := fmt.Fprintln(tw, "SESSION\tLINKED"); err != nil {
				return FailureFrom(err)
			}
			for _, row := range sessions {
				if _, err := fmt.Fprintf(tw, "%s\t%s\n", row.SessionID, valueOrDash(row.LinkedAt)); err != nil {
					return FailureFrom(err)
				}
			}
		}
	} else if failure := write("sessions", "not included"); failure != nil {
		return failure
	}

	// sandboxes
	if isSectionPresent(sections.Sandboxes) {
		var rows []struct {
			SandboxID string `json:"sandboxId"`
			Access    string `json:"access"`
			DeviceID  string `json:"deviceId"`
			Parent    string `json:"parentAddress"`
		}
		if err := json.Unmarshal(sections.Sandboxes, &rows); err != nil {
			return FailureFrom(fmt.Errorf("decode the project sandboxes section: %w", err))
		}
		if failure := write("sandboxes", fmt.Sprintf("%d", len(rows))); failure != nil {
			return failure
		}
		if len(rows) > 0 {
			if _, err := fmt.Fprintln(tw); err != nil {
				return FailureFrom(err)
			}
			if _, err := fmt.Fprintln(tw, "ADDRESS\tACCESS\tDEVICE\tPARENT"); err != nil {
				return FailureFrom(err)
			}
			for _, row := range rows {
				if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n",
					row.SandboxID, valueOrDash(row.Access), valueOrDash(row.DeviceID), valueOrDash(row.Parent)); err != nil {
					return FailureFrom(err)
				}
			}
		}
	} else if failure := write("sandboxes", "not included"); failure != nil {
		return failure
	}

	// board
	if isSectionPresent(sections.Board) {
		var board struct {
			Enabled       bool   `json:"enabled"`
			Mapped        bool   `json:"mapped"`
			ChannelPrefix string `json:"channelPrefix"`
			ChannelExists *bool  `json:"channelExists"`
			ChannelStatus string `json:"channelStatus"`
		}
		if err := json.Unmarshal(sections.Board, &board); err != nil {
			return FailureFrom(fmt.Errorf("decode the project board section: %w", err))
		}
		line := fmt.Sprintf("enabled=%s mapped=%s status=%s", yesNo(board.Enabled), yesNo(board.Mapped), valueOrDash(board.ChannelStatus))
		if board.ChannelPrefix != "" {
			line += " prefix=" + board.ChannelPrefix
		}
		if board.ChannelExists != nil {
			line += fmt.Sprintf(" channelExists=%s", yesNo(*board.ChannelExists))
		}
		if failure := write("board", line); failure != nil {
			return failure
		}
	} else if failure := write("board", "not included"); failure != nil {
		return failure
	}
	if err := tw.Flush(); err != nil {
		return FailureFrom(err)
	}
	return nil
}

// isSectionPresent reports whether the server sent a section at all. An absent
// key (`null` RawMessage) and an explicit JSON null are both "not included".
func isSectionPresent(section json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(section))
	return trimmed != "" && trimmed != "null"
}

func yesNo(value bool) string {
	if value {
		return "yes"
	}
	return "no"
}
