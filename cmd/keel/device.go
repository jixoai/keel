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
	"fmt"
	"io"
	"net/http"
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
	DeviceID string `json:"deviceId"`
	Removed  bool   `json:"removed"`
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
  keel device remove <deviceId> [--json]
  keel device probe <deviceId> [--json]

Removal is refused while the device has a child sandbox or a Session uses one
of its sandboxes; the refusal names the dependency. There is no --force.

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

// runDeviceRemove deletes a device and its root sandbox. The store guards the
// operation (child sandbox or session reference refuses it), and the CLI does
// not offer an override: the refusal is the answer, and it names the dependency.
func runDeviceRemove(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel device remove", stderr)
	server, asJSON := commonFlags(fs)
	positional, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(positional) != 1 {
		fmt.Fprintln(stderr, "usage: keel device remove <deviceId>")
		return 2
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	var answer deviceRemoveCLIAnswer
	if err := client.do(http.MethodDelete, "/v1/devices/"+positional[0], nil, &answer); err != nil {
		return reportError(stderr, err)
	}
	if *asJSON {
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	fmt.Fprintf(stdout, "removed %s\n", answer.DeviceID)
	return 0
}

// probedLabel renders the machine fact for a table cell. "verified" is the
// positive spelling on purpose: the absence is what a reader must notice.
func probedLabel(probed bool) string {
	if probed {
		return "verified"
	}
	return "NOT verified"
}

var _ = json.Marshal
