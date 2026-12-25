// `keel project ...`: CLI surface of the Work IA Project container (change
// keel-work-ia, T0 S.2). It is a thin client of /v1/projects; the server owns
// validation, permission checks and the tenant boundary.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"text/tabwriter"
)

type projectCLIView struct {
	ProjectID   string          `json:"projectId"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Logo        json.RawMessage `json:"logo"`
	ArchivedAt  *string         `json:"archivedAt"`
	CreatedAt   string          `json:"createdAt"`
	UpdatedAt   string          `json:"updatedAt"`
}

type projectCLIAnswer struct {
	Project projectCLIView `json:"project"`
}

type projectCLIListAnswer struct {
	Projects []projectCLIView `json:"projects"`
}

func runProjectCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		projectUsage(stderr)
		return 2
	}
	switch args[0] {
	case "list", "show":
		// Read verbs run on the closed module table (change keel-bash-modules,
		// slice 1a). Write verbs keep their own client paths below until their
		// slices migrate them.
		return runProjectReads(args, stdout, stderr)
	case "create":
		return runProjectCreate(args[1:], stdout, stderr)
	case "update":
		return runProjectUpdate(args[1:], stdout, stderr)
	case "archive":
		return runProjectArchive(args[1:], stdout, stderr)
	case "member":
		if len(args) > 1 && args[1] == "list" {
			return runProjectReads(args, stdout, stderr)
		}
		return runProjectMemberCmd(args[1:], stdout, stderr)
	case "session":
		if len(args) > 1 && args[1] == "list" {
			return runProjectReads(args, stdout, stderr)
		}
		return runProjectSessionCmd(args[1:], stdout, stderr)
	case "help", "--help", "-h":
		projectUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "keel project: unknown command %q\n\n", args[0])
		projectUsage(stderr)
		return 2
	}
}

func projectUsage(w io.Writer) {
	fmt.Fprint(w, `keel project — manage Project containers over a running keel serve

Usage:
  keel project list [--include-archived] [--json|--ids]
  keel project show <projectId> [--json]
  keel project member list <projectId> [--json|--ids]
  keel project session list <projectId> [--json|--ids]
  keel project create --name <text> [--description <text>] [--logo <json>]
                      [--member <botId> ...] [--session <sessionId>] [--json]
  keel project update <projectId> [--name ...] [--description ...] [--logo <json>] [--json]
  keel project archive <projectId> [--json]
  keel project member add <projectId> <botId> [--json]
  keel project member remove <projectId> <botId> [--json]
  keel project session add <projectId> <sessionId> [--add-member] [--json]
  keel project session remove <projectId> <sessionId> [--json]

project show reads one document: the project, its members, its visible
sessions, its sandbox grants and the board section. The board section is a
state, not a failure: board_disabled when the module is off for this tenant,
unmapped when no channel prefix is stored (slice 2 stores one). A section the
server refused fails the whole command with that section's own code.

Common flags:
  --server <addr>           keel serve address (default $KEEL_SERVE_ADDR or 127.0.0.1:13750)
  --username <name>         account login name (default $KEEL_ACCOUNT_USERNAME)
  --password-file <path>    read the account password from a file
  --json                    print raw JSON instead of a table
  --ids                     print one id per line (lists only)
`)
}

func printProjectTable(w io.Writer, projects []projectCLIView) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "PROJECT\tNAME\tARCHIVED\tUPDATED")
	for _, project := range projects {
		archived := ""
		if project.ArchivedAt != nil && *project.ArchivedAt != "" {
			archived = "yes"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", project.ProjectID, project.Name, archived, project.UpdatedAt)
	}
	_ = tw.Flush()
}

func runProjectCreate(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel project create", stderr)
	server, asJSON := commonFlags(fs)
	name := fs.String("name", "", "project name")
	description := fs.String("description", "", "project description")
	logo := fs.String("logo", "", "composite logo JSON")
	sessionID := fs.String("session", "", "source session to link")
	var members stringList
	fs.Var(&members, "member", "member bot id (repeatable or comma-separated)")
	if _, err := parseInterleaved(fs, args); err != nil {
		return 2
	}
	if strings.TrimSpace(*name) == "" {
		fmt.Fprintln(stderr, "keel project create: --name is required")
		return 2
	}
	body := map[string]any{
		"name":         *name,
		"description":  *description,
		"memberBotIds": []string(members),
	}
	if strings.TrimSpace(*logo) != "" {
		body["logo"] = json.RawMessage(*logo)
	}
	if strings.TrimSpace(*sessionID) != "" {
		body["sessionId"] = strings.TrimSpace(*sessionID)
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	var answer projectCLIAnswer
	if err := client.do(http.MethodPost, "/v1/projects", body, &answer); err != nil {
		return reportError(stderr, err)
	}
	if *asJSON {
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	fmt.Fprintf(stdout, "created %s\t%s\n", answer.Project.ProjectID, answer.Project.Name)
	return 0
}

func runProjectUpdate(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel project update", stderr)
	server, asJSON := commonFlags(fs)
	name := fs.String("name", "", "project name")
	description := fs.String("description", "", "project description")
	logo := fs.String("logo", "", "composite logo JSON")
	positional, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(positional) != 1 {
		fmt.Fprintln(stderr, "usage: keel project update <projectId> [--name ...] [--description ...] [--logo <json>]")
		return 2
	}
	set := visitSet(fs)
	body := map[string]any{}
	if set["name"] {
		body["name"] = *name
	}
	if set["description"] {
		body["description"] = *description
	}
	if set["logo"] {
		body["logo"] = json.RawMessage(*logo)
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	var answer projectCLIAnswer
	if err := client.do(http.MethodPatch, "/v1/projects/"+positional[0], body, &answer); err != nil {
		return reportError(stderr, err)
	}
	if *asJSON {
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	fmt.Fprintf(stdout, "updated %s\t%s\n", answer.Project.ProjectID, answer.Project.Name)
	return 0
}

func runProjectArchive(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel project archive", stderr)
	server, asJSON := commonFlags(fs)
	positional, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(positional) != 1 {
		fmt.Fprintln(stderr, "usage: keel project archive <projectId>")
		return 2
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	var answer map[string]any
	if err := client.do(http.MethodPost, "/v1/projects/"+positional[0]+"/archive", nil, &answer); err != nil {
		return reportError(stderr, err)
	}
	if *asJSON {
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	fmt.Fprintf(stdout, "archived %s\n", positional[0])
	return 0
}

func runProjectMemberCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: keel project member add|remove <projectId> <botId>")
		return 2
	}
	switch args[0] {
	case "add":
		return runProjectMemberAdd(args[1:], stdout, stderr)
	case "remove":
		return runProjectMemberRemove(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "keel project member: unknown command %q\n", args[0])
		return 2
	}
}

func runProjectMemberAdd(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel project member add", stderr)
	server, asJSON := commonFlags(fs)
	positional, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(positional) != 2 {
		fmt.Fprintln(stderr, "usage: keel project member add <projectId> <botId>")
		return 2
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	var answer map[string]any
	if err := client.do(http.MethodPost, "/v1/projects/"+positional[0]+"/members",
		map[string]any{"botId": positional[1]}, &answer); err != nil {
		return reportError(stderr, err)
	}
	if *asJSON {
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	fmt.Fprintf(stdout, "member added %s\t%s\n", positional[0], positional[1])
	return 0
}

func runProjectMemberRemove(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel project member remove", stderr)
	server, asJSON := commonFlags(fs)
	positional, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(positional) != 2 {
		fmt.Fprintln(stderr, "usage: keel project member remove <projectId> <botId>")
		return 2
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	var answer map[string]any
	if err := client.do(http.MethodDelete, "/v1/projects/"+positional[0]+"/members/"+positional[1], nil, &answer); err != nil {
		return reportError(stderr, err)
	}
	if *asJSON {
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	fmt.Fprintf(stdout, "member removed %s\t%s\n", positional[0], positional[1])
	return 0
}

func runProjectSessionCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: keel project session add|remove <projectId> <sessionId>")
		return 2
	}
	switch args[0] {
	case "add":
		return runProjectSessionAdd(args[1:], stdout, stderr)
	case "remove":
		return runProjectSessionRemove(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "keel project session: unknown command %q\n", args[0])
		return 2
	}
}

func runProjectSessionAdd(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel project session add", stderr)
	server, asJSON := commonFlags(fs)
	addMember := fs.Bool("add-member", false, "also add the session's bot as a project member")
	positional, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(positional) != 2 {
		fmt.Fprintln(stderr, "usage: keel project session add <projectId> <sessionId> [--add-member]")
		return 2
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	var answer map[string]any
	if err := client.do(http.MethodPost, "/v1/projects/"+positional[0]+"/sessions",
		map[string]any{"sessionId": positional[1], "addMember": *addMember}, &answer); err != nil {
		return reportError(stderr, err)
	}
	if *asJSON {
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	fmt.Fprintf(stdout, "session linked %s\t%s\n", positional[0], positional[1])
	return 0
}

func runProjectSessionRemove(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel project session remove", stderr)
	server, asJSON := commonFlags(fs)
	positional, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(positional) != 2 {
		fmt.Fprintln(stderr, "usage: keel project session remove <projectId> <sessionId>")
		return 2
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	var answer map[string]any
	if err := client.do(http.MethodDelete, "/v1/projects/"+positional[0]+"/sessions/"+positional[1], nil, &answer); err != nil {
		return reportError(stderr, err)
	}
	if *asJSON {
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	fmt.Fprintf(stdout, "session unlinked %s\t%s\n", positional[0], positional[1])
	return 0
}
