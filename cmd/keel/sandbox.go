// `keel sandbox ...`: CLI surface of the device-bound Sandbox tree (change
// keel-work-ia, C.3b).
//
// It is a thin client of /v1/device-sandboxes and the existing project-grant
// routes (/v1/projects/{id}/sandboxes) from the C.1/C.2/B.4 data layer. The
// server owns validation and the store owns every constraint, so this file
// contains no policy of its own.
//
// Deliberately absent: `sandbox update` (the data layer exposes no general
// update), and the Bot/Session association commands (their tables exist but
// their endpoints are a later slice). Adding a command for a store method that
// does not exist yet would be a CLI that cannot work.
//
// Addresses contain "://" and "/", so every sandbox id placed in a path segment
// is url.PathEscape'd; the server's {sandboxId} wildcard matches one segment and
// decodes it back to the address.
package main

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"text/tabwriter"
)

type sandboxCLIView struct {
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

type sandboxCLIAnswer struct {
	Sandbox sandboxCLIView `json:"sandbox"`
}

type sandboxCLIListAnswer struct {
	Sandboxes []sandboxCLIView `json:"sandboxes"`
}

type sandboxDeleteCLIAnswer struct {
	SandboxID string `json:"sandboxId"`
	Removed   bool   `json:"removed"`
}

type sandboxGrantCLIAnswer struct {
	ProjectID string `json:"projectId"`
	SandboxID string `json:"sandboxId"`
	Access    string `json:"access"`
	Created   bool   `json:"created"`
}

type sandboxRevokeCLIAnswer struct {
	ProjectID string `json:"projectId"`
	SandboxID string `json:"sandboxId"`
	Removed   bool   `json:"removed"`
}

func runSandboxCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		sandboxUsage(stderr)
		return 2
	}
	switch args[0] {
	case "list":
		return runSandboxList(args[1:], stdout, stderr)
	case "create":
		return runSandboxCreate(args[1:], stdout, stderr)
	case "delete":
		return runSandboxDelete(args[1:], stdout, stderr)
	case "grant":
		return runSandboxGrant(args[1:], stdout, stderr)
	case "revoke":
		return runSandboxRevoke(args[1:], stdout, stderr)
	case "help", "--help", "-h":
		sandboxUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "keel sandbox: unknown command %q\n\n", args[0])
		sandboxUsage(stderr)
		return 2
	}
}

func sandboxUsage(w io.Writer) {
	fmt.Fprint(w, `keel sandbox — manage device-bound Sandboxes over a running keel serve

Usage:
  keel sandbox list [--device <deviceId>] [--json]
  keel sandbox create --device <deviceId> --address <address> [--parent <address>]
                      [--owner <botId>] [--access read,write] [--json]
  keel sandbox delete <sandboxId> [--json]
  keel sandbox grant --project <projectId> --sandbox <sandboxId> [--access read,write] [--json]
  keel sandbox revoke --project <projectId> --sandbox <sandboxId> [--json]

A device is its own root Sandbox: create it with --address device://<deviceId>
and no --parent. Every other Sandbox is sandbox://<deviceId>/<name> with a
parent on the same device, and the parent chain must reach the device root.
--access defaults to read,write; delete is never implicit. --owner defaults to
the OwnerBot handle "owner".

Deletion is refused while the Sandbox has children (sandbox_has_children), a
Session references it (sandbox_in_use), or it is the device root
(sandbox_device_root). Grant and revoke change the project authorization group
only; they never modify the Sandbox.

Common flags:
  --server <addr>           keel serve address (default $KEEL_SERVE_ADDR or 127.0.0.1:13750)
  --username <name>         account login name (default $KEEL_ACCOUNT_USERNAME)
  --password-file <path>    read the account password from a file
  --json                    print raw JSON instead of a table
`)
}

func printSandboxTable(w io.Writer, sandboxes []sandboxCLIView) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "SANDBOX\tDEVICE\tPARENT\tOWNER\tACCESS")
	for _, sandbox := range sandboxes {
		parent := sandbox.ParentAddress
		if parent == "" {
			parent = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
			sandbox.SandboxID, sandbox.DeviceID, parent, sandbox.OwnerBotID, sandbox.Access)
	}
	_ = tw.Flush()
}

func runSandboxList(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel sandbox list", stderr)
	server, asJSON := commonFlags(fs)
	deviceID := fs.String("device", "", "only list sandboxes on this device")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	path := "/v1/device-sandboxes"
	if trimmed := strings.TrimSpace(*deviceID); trimmed != "" {
		path += "?device=" + url.QueryEscape(trimmed)
	}
	var answer sandboxCLIListAnswer
	if err := client.do(http.MethodGet, path, nil, &answer); err != nil {
		return reportError(stderr, err)
	}
	if *asJSON {
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	if len(answer.Sandboxes) == 0 {
		fmt.Fprintln(stdout, "no sandboxes")
		return 0
	}
	printSandboxTable(stdout, answer.Sandboxes)
	return 0
}

func runSandboxCreate(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel sandbox create", stderr)
	server, asJSON := commonFlags(fs)
	deviceID := fs.String("device", "", "device the sandbox belongs to")
	address := fs.String("address", "", "sandbox address (device://<id> for the root, sandbox://<id>/<name> otherwise)")
	parent := fs.String("parent", "", "parent sandbox address (empty only for the device root)")
	owner := fs.String("owner", "owner", "owning bot id (default: the OwnerBot handle)")
	access := fs.String("access", "", "access list read,write,delete (default read,write)")
	if _, err := parseInterleaved(fs, args); err != nil {
		return 2
	}
	if strings.TrimSpace(*deviceID) == "" {
		fmt.Fprintln(stderr, "keel sandbox create: --device is required")
		return 2
	}
	if strings.TrimSpace(*address) == "" {
		fmt.Fprintln(stderr, "keel sandbox create: --address is required")
		return 2
	}
	body := map[string]any{
		"deviceId":      strings.TrimSpace(*deviceID),
		"address":       strings.TrimSpace(*address),
		"parentAddress": strings.TrimSpace(*parent),
		"ownerBotId":    strings.TrimSpace(*owner),
		"access":        strings.TrimSpace(*access),
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	var answer sandboxCLIAnswer
	if err := client.do(http.MethodPost, "/v1/device-sandboxes", body, &answer); err != nil {
		return reportError(stderr, err)
	}
	if *asJSON {
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	fmt.Fprintf(stdout, "created %s\t%s\n", answer.Sandbox.SandboxID, answer.Sandbox.DeviceID)
	if answer.Sandbox.ParentAddress != "" {
		fmt.Fprintf(stdout, "parent %s\n", answer.Sandbox.ParentAddress)
	}
	return 0
}

func runSandboxDelete(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel sandbox delete", stderr)
	server, asJSON := commonFlags(fs)
	positional, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(positional) != 1 {
		fmt.Fprintln(stderr, "usage: keel sandbox delete <sandboxId>")
		return 2
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	var answer sandboxDeleteCLIAnswer
	if err := client.do(http.MethodDelete, "/v1/device-sandboxes/"+url.PathEscape(positional[0]), nil, &answer); err != nil {
		return reportError(stderr, err)
	}
	if *asJSON {
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	fmt.Fprintf(stdout, "removed %s\n", answer.SandboxID)
	return 0
}

func runSandboxGrant(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel sandbox grant", stderr)
	server, asJSON := commonFlags(fs)
	projectID := fs.String("project", "", "project receiving the grant")
	sandboxID := fs.String("sandbox", "", "sandbox to grant")
	access := fs.String("access", "", "access list read,write,delete (default read,write)")
	if _, err := parseInterleaved(fs, args); err != nil {
		return 2
	}
	if strings.TrimSpace(*projectID) == "" {
		fmt.Fprintln(stderr, "keel sandbox grant: --project is required")
		return 2
	}
	if strings.TrimSpace(*sandboxID) == "" {
		fmt.Fprintln(stderr, "keel sandbox grant: --sandbox is required")
		return 2
	}
	body := map[string]any{
		"sandboxId": strings.TrimSpace(*sandboxID),
		"access":    strings.TrimSpace(*access),
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	var answer sandboxGrantCLIAnswer
	if err := client.do(http.MethodPost, "/v1/projects/"+url.PathEscape(*projectID)+"/sandboxes", body, &answer); err != nil {
		return reportError(stderr, err)
	}
	if *asJSON {
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	if answer.Created {
		fmt.Fprintf(stdout, "granted %s to %s\t%s\n", answer.SandboxID, answer.ProjectID, answer.Access)
		return 0
	}
	fmt.Fprintf(stdout, "updated grant %s on %s\t%s\n", answer.SandboxID, answer.ProjectID, answer.Access)
	return 0
}

func runSandboxRevoke(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel sandbox revoke", stderr)
	server, asJSON := commonFlags(fs)
	projectID := fs.String("project", "", "project whose grant is removed")
	sandboxID := fs.String("sandbox", "", "sandbox to revoke")
	if _, err := parseInterleaved(fs, args); err != nil {
		return 2
	}
	if strings.TrimSpace(*projectID) == "" {
		fmt.Fprintln(stderr, "keel sandbox revoke: --project is required")
		return 2
	}
	if strings.TrimSpace(*sandboxID) == "" {
		fmt.Fprintln(stderr, "keel sandbox revoke: --sandbox is required")
		return 2
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	var answer sandboxRevokeCLIAnswer
	path := "/v1/projects/" + url.PathEscape(strings.TrimSpace(*projectID)) +
		"/sandboxes/" + url.PathEscape(strings.TrimSpace(*sandboxID))
	if err := client.do(http.MethodDelete, path, nil, &answer); err != nil {
		return reportError(stderr, err)
	}
	if *asJSON {
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	fmt.Fprintf(stdout, "revoked %s from %s\n", answer.SandboxID, answer.ProjectID)
	return 0
}
