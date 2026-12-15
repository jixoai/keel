// `keel session sandbox list`: read half of the Session's explicit Bash set
// (change keel-bash-modules, slice 1a, task B.5).
//
// It is a thin client of GET /v1/sessions/{id}/sandboxes. The response is the
// durable selection joined with the effective access that made each row
// selectable; it is not "all sandboxes the Bot can reach". The writer that
// changes the selection is slice 3.
package main

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"text/tabwriter"
)

type sessionSandboxCLIView struct {
	SandboxID     string   `json:"sandboxId"`
	DeviceID      string   `json:"deviceId"`
	ParentAddress string   `json:"parentAddress"`
	OwnerBotID    string   `json:"ownerBotId"`
	Access        string   `json:"access"`
	Sources       []string `json:"sources"`
	CreatedAt     string   `json:"createdAt"`
}

type sessionSandboxCLIList struct {
	Sandboxes []sessionSandboxCLIView `json:"sandboxes"`
}

func runSessionSandboxCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		sessionSandboxUsage(stderr)
		return 2
	}
	switch args[0] {
	case "list":
		return runSessionSandboxList(args[1:], stdout, stderr)
	case "help", "--help", "-h":
		sessionSandboxUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "keel session sandbox: unknown command %q\n\n", args[0])
		sessionSandboxUsage(stderr)
		return 2
	}
}

func sessionSandboxUsage(w io.Writer) {
	fmt.Fprint(w, `keel session sandbox — read a Session's explicit sandbox selection

Usage:
  keel session sandbox list <sessionId> [--json]

The list is the session_sandboxes set, not every sandbox the Bot can reach.
Each row also reports the effective access and the sources that made it
selectable (project, bot, owner_bot).

Common flags:
  --server <addr>           keel serve address (default $KEEL_SERVE_ADDR or 127.0.0.1:13750)
  --username <name>         account login name (default $KEEL_ACCOUNT_USERNAME)
  --password-file <path>    read the account password from a file
  --json                    print raw JSON instead of a table
`)
}

func printSessionSandboxTable(w io.Writer, sandboxes []sessionSandboxCLIView) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ADDRESS\tDEVICE\tPARENT\tOWNER\tACCESS\tSOURCES")
	for _, sandbox := range sandboxes {
		parent := sandbox.ParentAddress
		if parent == "" {
			parent = "-"
		}
		sources := "-"
		if len(sandbox.Sources) > 0 {
			sources = strings.Join(sandbox.Sources, ",")
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
			sandbox.SandboxID, sandbox.DeviceID, parent, sandbox.OwnerBotID, sandbox.Access, sources)
	}
	_ = tw.Flush()
}

func runSessionSandboxList(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel session sandbox list", stderr)
	server, asJSON := commonFlags(fs)
	positional, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(positional) != 1 || strings.TrimSpace(positional[0]) == "" {
		fmt.Fprintln(stderr, "usage: keel session sandbox list <sessionId>")
		return 2
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	var answer sessionSandboxCLIList
	path := "/v1/sessions/" + url.PathEscape(strings.TrimSpace(positional[0])) + "/sandboxes"
	if err := client.do(http.MethodGet, path, nil, &answer); err != nil {
		return reportError(stderr, err)
	}
	if *asJSON {
		if answer.Sandboxes == nil {
			answer.Sandboxes = []sessionSandboxCLIView{}
		}
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	if len(answer.Sandboxes) == 0 {
		fmt.Fprintln(stdout, "no sandboxes selected")
		return 0
	}
	printSessionSandboxTable(stdout, answer.Sandboxes)
	return 0
}
