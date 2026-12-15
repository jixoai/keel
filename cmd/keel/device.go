// `keel device ...`: the CLI surface of the device plane (change keel-work-ia
// slice C; issue #195 Q1).
//
// It is a thin client of /v1/devices, like `keel project`: the server owns
// validation, the permission check and the probe. The one product decision that
// lives here is the flag name.
//
// Flag name: `--no-probe`.
//
// The default is "probe before accepting a device" (Owner decision, #195 Q1),
// so the opt-out names the probe it turns off. `--no-probe` is the construction
// a programmer already expects from tools that negate a default: git's
// `--no-verify`, `docker build --no-cache`, `npm --no-fund`,
// `rsync --no-perms`. It is also the CLI's own house style — this binary
// already ships `--no-open` and `--no-worker` (`keel start`, `keel install`) —
// so an operator reading `keel device add --help` sees a familiar shape.
//
// The rejected alternatives, and why:
//   - `--skip-doctor` (the name the design first proposed, and the one the Owner
//     called 不规范): it names an internal implementation step. Nothing
//     outside the code knows this repository calls a probe a "doctor".
//   - `--skip-probe`: readable, but `skip` reads as "move past a step" rather
//     than "disable a default"; the CLI has no other `skip-` flag, and git's
//     `--skip-` spellings are exceptions (`--skip-worktree`), not the norm.
//   - `--assume-reachable`: names an outcome, not an action, and is a false
//     claim — the tool does not know the device is reachable, it only declines
//     to find out.
//
// A skipped probe is never silent: the human output says in words that
// reachability was NOT verified and how to verify it later, and the JSON answer
// carries `"probed": false`.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"text/tabwriter"
)

type deviceCLIView struct {
	DeviceID    string `json:"deviceId"`
	Name        string `json:"name"`
	SSHAddress  string `json:"sshAddress"`
	RootAddress string `json:"rootAddress"`
	Probed      bool   `json:"probed"`
	Status      string `json:"status"`
	CreatedAt   string `json:"createdAt"`
}

type deviceCLIAnswer struct {
	Device deviceCLIView `json:"device"`
}

type deviceCLIListAnswer struct {
	Devices []deviceCLIView `json:"devices"`
}

type deviceRemoveCLIAnswer struct {
	DeviceID     string                `json:"deviceId"`
	Removed      bool                  `json:"removed"`
	Dependencies deviceDependenciesCLI `json:"dependencies"`
}

// deviceDependenciesCLI mirrors the server's removal plan. The JSON tags are
// the wire contract from internal/store's dependency records; the CLI keeps its
// own copy so a server field rename is a visible decode change, not a silently
// emptied table.
type deviceDependenciesCLI struct {
	DeviceID      string                            `json:"deviceId"`
	Blocking      bool                              `json:"blocking"`
	Sandboxes     []deviceDependencySandboxCLI      `json:"sandboxes"`
	Sessions      []deviceDependencySessionCLI      `json:"sessions"`
	ProjectGrants []deviceDependencyProjectGrantCLI `json:"projectGrants"`
	BotGrants     []deviceDependencyBotGrantCLI     `json:"botGrants"`
	// PlanHash pins the list; force removal must present it.
	PlanHash string `json:"planHash"`
}

type deviceDependencySandboxCLI struct {
	SandboxID     string `json:"sandboxId"`
	ParentAddress string `json:"parentAddress"`
	OwnerBotID    string `json:"ownerBotId"`
	Access        string `json:"access"`
	Role          string `json:"role"`
	Reason        string `json:"reason"`
}

type deviceDependencySessionCLI struct {
	SessionID string `json:"sessionId"`
	SandboxID string `json:"sandboxId"`
	Reason    string `json:"reason"`
}

type deviceDependencyProjectGrantCLI struct {
	ProjectID string `json:"projectId"`
	SandboxID string `json:"sandboxId"`
	Access    string `json:"access"`
	Reason    string `json:"reason"`
}

type deviceDependencyBotGrantCLI struct {
	BotID     string `json:"botId"`
	SandboxID string `json:"sandboxId"`
	Access    string `json:"access"`
	Reason    string `json:"reason"`
}

type deviceDepsCLIAnswer struct {
	Dependencies deviceDependenciesCLI `json:"dependencies"`
}

func runDeviceCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		deviceUsage(stderr)
		return 2
	}
	switch args[0] {
	case "list":
		return runDeviceList(args[1:], stdout, stderr)
	case "add":
		return runDeviceAdd(args[1:], stdout, stderr)
	case "remove":
		return runDeviceRemove(args[1:], stdout, stderr)
	case "deps":
		return runDeviceDeps(args[1:], stdout, stderr)
	case "probe":
		return runDeviceProbe(args[1:], stdout, stderr)
	case "help", "--help", "-h":
		deviceUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "keel device: unknown command %q\n\n", args[0])
		deviceUsage(stderr)
		return 2
	}
}

func deviceUsage(w io.Writer) {
	fmt.Fprint(w, `keel device — manage SSH devices over a running keel serve

Usage:
  keel device list [--json]
  keel device add --name <text> --address ssh://user@host:port [--no-probe] [--json]
  keel device deps <deviceId> [--json]
  keel device remove <deviceId> [--force [--plan <planHash>]] [--json]
  keel device probe <deviceId> [--json]

Removal is conservative by default: a child sandbox or a Session selection
refuses it, and the refusal lists every derived object and why. --force requires
the plan hash from "device deps" (or fetches that plan first) and never re-plans
silently: if the list changed, the server answers device_dependencies_changed and
nothing is removed. The same list is what the GUI AlertDialog shows and confirms.
"keel device deps" prints it without changing anything.

`+deviceNoProbeHelp+`
Common flags:
  --server <addr>           keel serve address (default $KEEL_SERVE_ADDR or 127.0.0.1:13750)
  --username <name>         account login name (default $KEEL_ACCOUNT_USERNAME)
  --password-file <path>    read the account password from a file
  --json                    print raw JSON instead of a table
`)
}

// deviceNoProbeHelp is the flag's own help text. It states what the default is
// before it states what the flag turns off, so a reader learns the contract and
// the opt-out from one sentence.
const deviceNoProbeHelp = `--no-probe                add the device without checking that it is reachable
                          (default: reachability IS probed before the device is
                          accepted; a skipped probe is recorded as probed=false)`

func runDeviceList(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel device list", stderr)
	server, asJSON := commonFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	var answer deviceCLIListAnswer
	if err := client.do(http.MethodGet, "/v1/devices", nil, &answer); err != nil {
		return reportError(stderr, err)
	}
	if *asJSON {
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	if len(answer.Devices) == 0 {
		fmt.Fprintln(stdout, "no devices")
		return 0
	}
	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "DEVICE\tNAME\tADDRESS\tROOT\tSTATUS\tPROBED")
	for _, device := range answer.Devices {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
			device.DeviceID, device.Name, device.SSHAddress, device.RootAddress,
			device.Status, probedLabel(device.Probed))
	}
	_ = tw.Flush()
	return 0
}

func runDeviceAdd(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel device add", stderr)
	server, asJSON := commonFlags(fs)
	name := fs.String("name", "", "device display name (its id is derived from it)")
	address := fs.String("address", "", "SSH address, ssh://user@host:port")
	noProbe := fs.Bool("no-probe", false,
		"skip the reachability probe (the device is then stored as probed=false, unverified)")
	if _, err := parseInterleaved(fs, args); err != nil {
		return 2
	}
	if strings.TrimSpace(*name) == "" {
		fmt.Fprintln(stderr, "keel device add: --name is required")
		return 2
	}
	if strings.TrimSpace(*address) == "" {
		fmt.Fprintln(stderr, "keel device add: --address is required (ssh://user@host:port)")
		return 2
	}
	body := map[string]any{
		"name":       *name,
		"sshAddress": *address,
	}
	// The wire spelling is skipProbe: the API names the probe's absence, the
	// flag names the probe's negation. Both mean the same one thing.
	if *noProbe {
		body["skipProbe"] = true
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	var answer deviceCLIAnswer
	if err := client.do(http.MethodPost, "/v1/devices", body, &answer); err != nil {
		return reportError(stderr, err)
	}
	if *asJSON {
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	fmt.Fprintf(stdout, "added %s\t%s\n", answer.Device.DeviceID, answer.Device.SSHAddress)
	fmt.Fprintf(stdout, "root sandbox %s\n", answer.Device.RootAddress)
	// The skip is stated in words, never implied by silence. A human who runs
	// with --no-probe must be able to see that nothing was checked.
	if !answer.Device.Probed {
		fmt.Fprintf(stdout, "reachability NOT verified (--no-probe); run `keel device probe %s` before relying on this device\n",
			answer.Device.DeviceID)
	}
	return 0
}

func runDeviceProbe(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel device probe", stderr)
	server, asJSON := commonFlags(fs)
	positional, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(positional) != 1 {
		fmt.Fprintln(stderr, "usage: keel device probe <deviceId>")
		return 2
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	var answer deviceCLIAnswer
	if err := client.do(http.MethodPost, "/v1/devices/"+positional[0]+"/probe", nil, &answer); err != nil {
		return reportError(stderr, err)
	}
	if *asJSON {
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	fmt.Fprintf(stdout, "probed %s\t%s\n", answer.Device.DeviceID, answer.Device.Status)
	return 0
}

// runDeviceRemove deletes a device. Default: conservative. The server answers
// 409 device_has_dependencies with the same plan the GUI dialog reads; the CLI
// prints that plan on stderr (or stdout under --json) and exits 1.
//
// --force never re-plans silently. The caller may pass --plan <planHash> (the
// hash `device deps` printed); without it the command reads the plan, prints it
// for the operator, and sends that hash. If the list changed between the read
// and the delete, the server answers 409 device_dependencies_changed with the
// fresh plan; nothing is removed and the operator re-runs with the new hash.
func runDeviceRemove(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel device remove", stderr)
	server, asJSON := commonFlags(fs)
	force := fs.Bool("force", false,
		"remove the device, every Sandbox on it and the association rows listed by `device deps`")
	planHash := fs.String("plan", "", "plan hash from `device deps`; required with --force (fetched when omitted)")
	positional, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(positional) != 1 {
		fmt.Fprintln(stderr, "usage: keel device remove <deviceId> [--force [--plan <planHash>]]")
		return 2
	}
	if strings.TrimSpace(*planHash) != "" && !*force {
		fmt.Fprintln(stderr, "keel device remove: --plan is only meaningful with --force")
		return 2
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	plan := *planHash
	if *force && plan == "" {
		// Read the exact list this command is about to act on. Under --json the
		// plan is not printed separately; the delete answer echoes it.
		var deps deviceDepsCLIAnswer
		if err := client.do(http.MethodGet, "/v1/devices/"+url.PathEscape(positional[0])+"/dependencies", nil, &deps); err != nil {
			return reportError(stderr, err)
		}
		plan = deps.Dependencies.PlanHash
		if plan == "" {
			fmt.Fprintln(stderr, "keel device remove: the server did not return a plan hash; refusing to force a list this command cannot prove")
			return 1
		}
		if !*asJSON {
			fmt.Fprintln(stdout, "forcing removal of the server's current dependency list:")
			printDependencyTable(stdout, deps.Dependencies)
		}
	}
	path := "/v1/devices/" + url.PathEscape(positional[0])
	if *force {
		path += "?force=true&planHash=" + url.QueryEscape(plan)
	}
	var answer deviceRemoveCLIAnswer
	if err := client.do(http.MethodDelete, path, nil, &answer); err != nil {
		var refusal *apiError
		if errors.As(err, &refusal) && (refusal.Code == "device_has_dependencies" || refusal.Code == "device_dependencies_changed") {
			return reportDeviceDependencies(stdout, stderr, *asJSON, refusal)
		}
		return reportError(stderr, err)
	}
	if *asJSON {
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	fmt.Fprintf(stdout, "removed %s\n", answer.DeviceID)
	root, child := sandboxDependencyCounts(answer.Dependencies)
	fmt.Fprintf(stdout, "cascaded %d sandbox(es) (%d root, %d child), %d session selection(s), %d project grant(s), %d bot grant(s)\n",
		len(answer.Dependencies.Sandboxes), root, child, len(answer.Dependencies.Sessions),
		len(answer.Dependencies.ProjectGrants), len(answer.Dependencies.BotGrants))
	return 0
}

// runDeviceDeps prints the removal plan without changing anything. It is the
// CLI projection of GET /v1/devices/{id}/dependencies: the same endpoint the
// GUI dialog calls, so a script can inspect exactly what --force would delete.
func runDeviceDeps(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel device deps", stderr)
	server, asJSON := commonFlags(fs)
	positional, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(positional) != 1 {
		fmt.Fprintln(stderr, "usage: keel device deps <deviceId>")
		return 2
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	var answer deviceDepsCLIAnswer
	if err := client.do(http.MethodGet, "/v1/devices/"+url.PathEscape(positional[0])+"/dependencies", nil, &answer); err != nil {
		return reportError(stderr, err)
	}
	if *asJSON {
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	printDependencyTable(stdout, answer.Dependencies)
	return 0
}

// reportDeviceDependencies renders the conservative refusal. Under --json the
// plan is printed as data (code + dependencies) on stdout and the exit code
// stays 1: a refused removal is not a success, but a script must not have to
// parse prose to learn what depends on the device.
func reportDeviceDependencies(stdout, stderr io.Writer, asJSON bool, refusal *apiError) int {
	if len(refusal.Dependencies) == 0 {
		// A bare 409 without a plan is still a refusal; the server's message is
		// the only detail, so do not print an empty table as if that were it.
		return reportError(stderr, refusal)
	}
	if asJSON {
		payload := map[string]any{
			"code":         refusal.Code,
			"dependencies": json.RawMessage(refusal.Dependencies),
		}
		if err := printJSON(stdout, payload); err != nil {
			return reportError(stderr, err)
		}
		return 1
	}
	var dependencies deviceDependenciesCLI
	if err := json.Unmarshal(refusal.Dependencies, &dependencies); err != nil {
		return reportError(stderr, err)
	}
	fmt.Fprintf(stderr, "%s: device %s still has dependencies\n", refusal.Code, dependencies.DeviceID)
	printDependencyTable(stderr, dependencies)
	if refusal.Code == "device_dependencies_changed" {
		fmt.Fprintf(stderr, "nothing was changed; the list moved after it was read. Re-run with --plan %s\n", dependencies.PlanHash)
	} else {
		fmt.Fprintln(stderr, "nothing was changed; pass --force to remove the device and every listed object in one transaction")
	}
	return 1
}

// printDependencyTable is the one human projection of the plan, shared by the
// refusal and `device deps`.
func printDependencyTable(w io.Writer, dependencies deviceDependenciesCLI) {
	blocking := "removal can proceed"
	if dependencies.Blocking {
		blocking = "removal is refused by default"
	}
	root, child := sandboxDependencyCounts(dependencies)
	fmt.Fprintf(w, "device %s: %d sandbox(es) (%d root, %d child), %d session selection(s), %d project grant(s), %d bot grant(s) — %s\n",
		dependencies.DeviceID, len(dependencies.Sandboxes), root, child, len(dependencies.Sessions),
		len(dependencies.ProjectGrants), len(dependencies.BotGrants), blocking)
	fmt.Fprintf(w, "plan hash: %s\n", dependencies.PlanHash)
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "OBJECT\tID\tWHY")
	for _, sandbox := range dependencies.Sandboxes {
		fmt.Fprintf(tw, "sandbox\t%s\t%s\n", sandbox.SandboxID, dependencyReasonText(sandbox.Reason))
	}
	for _, session := range dependencies.Sessions {
		fmt.Fprintf(tw, "session\t%s\t%s (%s)\n", session.SessionID,
			dependencyReasonText(session.Reason), session.SandboxID)
	}
	for _, grant := range dependencies.ProjectGrants {
		fmt.Fprintf(tw, "project grant\t%s\t%s (%s)\n", grant.ProjectID,
			dependencyReasonText(grant.Reason), grant.SandboxID)
	}
	for _, grant := range dependencies.BotGrants {
		fmt.Fprintf(tw, "bot grant\t%s\t%s (%s)\n", grant.BotID,
			dependencyReasonText(grant.Reason), grant.SandboxID)
	}
	_ = tw.Flush()
}

// sandboxDependencyCounts splits the plan's sandboxes into root and child.
func sandboxDependencyCounts(dependencies deviceDependenciesCLI) (root, child int) {
	for _, sandbox := range dependencies.Sandboxes {
		if sandbox.Role == "root" {
			root++
		} else {
			child++
		}
	}
	return root, child
}

// dependencyReasonText maps the server's stable reason token to one English
// sentence. The token is the contract; an unknown token is printed raw rather
// than guessed at.
func dependencyReasonText(reason string) string {
	switch reason {
	case "device_root":
		return "root sandbox removed with the device"
	case "child_sandbox":
		return "child sandbox lives on the device"
	case "session_uses_sandbox":
		return "session selected this sandbox"
	case "project_grant":
		return "project authorizes this sandbox"
	case "bot_grant":
		return "bot has an extra grant on this sandbox"
	default:
		return reason
	}
}

// probedLabel renders the machine fact for a table cell. "verified" is the
// positive spelling on purpose: the absence is what a reader must notice.
func probedLabel(probed bool) string {
	if probed {
		return "verified"
	}
	return "NOT verified"
}
