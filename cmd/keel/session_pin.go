// `keel session pin|unpin|pins|reorder`: account-scoped Session pins (change
// keel-work-ia, T0 S.2). Pin order is server-authoritative; reorder carries the
// sort_version and a stale token prints the stable pin_version_conflict code.
package main

import (
	"fmt"
	"io"
	"net/http"
	"text/tabwriter"
)

type sessionPinCLIView struct {
	SessionID   string `json:"sessionId"`
	PinnedAt    string `json:"pinnedAt"`
	SortKey     int64  `json:"sortKey"`
	SortVersion int64  `json:"sortVersion"`
}

type sessionPinCLIList struct {
	Pins        []sessionPinCLIView `json:"pins"`
	SortVersion int64               `json:"sortVersion"`
}

func runSessionCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		sessionUsage(stderr)
		return 2
	}
	switch args[0] {
	case "pin":
		return runSessionPin(args[1:], stdout, stderr)
	case "unpin":
		return runSessionUnpin(args[1:], stdout, stderr)
	case "pins":
		return runSessionPins(args[1:], stdout, stderr)
	case "reorder":
		return runSessionReorder(args[1:], stdout, stderr)
	case "sandbox":
		return runSessionSandboxCmd(args[1:], stdout, stderr)
	case "help", "--help", "-h":
		sessionUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "keel session: unknown command %q\n\n", args[0])
		sessionUsage(stderr)
		return 2
	}
}

func sessionUsage(w io.Writer) {
	fmt.Fprint(w, `keel session — account-scoped Session pins over a running keel serve

Usage:
  keel session pin <sessionId> [--json]
  keel session unpin <sessionId> [--json]
  keel session pins [--json]
  keel session reorder <sessionId> <sessionId> ... [--sort-version <n>] [--json]
  keel session sandbox list <sessionId> [--json]

Common flags:
  --server <addr>           keel serve address (default $KEEL_SERVE_ADDR or 127.0.0.1:13750)
  --username <name>         account login name (default $KEEL_ACCOUNT_USERNAME)
  --password-file <path>    read the account password from a file
  --json                    print raw JSON instead of a table
`)
}

func printPinTable(w io.Writer, pins []sessionPinCLIView) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "SESSION\tPINNED\tSORT\tVERSION")
	for _, pin := range pins {
		fmt.Fprintf(tw, "%s\t%s\t%d\t%d\n", pin.SessionID, pin.PinnedAt, pin.SortKey, pin.SortVersion)
	}
	_ = tw.Flush()
}

func runSessionPin(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel session pin", stderr)
	server, asJSON := commonFlags(fs)
	positional, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(positional) != 1 {
		fmt.Fprintln(stderr, "usage: keel session pin <sessionId>")
		return 2
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	var answer struct {
		Pin         sessionPinCLIView `json:"pin"`
		SortVersion int64             `json:"sortVersion"`
	}
	if err := client.do(http.MethodPut, "/v1/session-pins/"+positional[0], nil, &answer); err != nil {
		return reportError(stderr, err)
	}
	if *asJSON {
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	fmt.Fprintf(stdout, "pinned %s\tversion %d\n", answer.Pin.SessionID, answer.SortVersion)
	return 0
}

func runSessionUnpin(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel session unpin", stderr)
	server, asJSON := commonFlags(fs)
	positional, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(positional) != 1 {
		fmt.Fprintln(stderr, "usage: keel session unpin <sessionId>")
		return 2
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	var answer map[string]any
	if err := client.do(http.MethodDelete, "/v1/session-pins/"+positional[0], nil, &answer); err != nil {
		return reportError(stderr, err)
	}
	if *asJSON {
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	fmt.Fprintf(stdout, "unpinned %s\n", positional[0])
	return 0
}

func runSessionPins(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel session pins", stderr)
	server, asJSON := commonFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	var answer sessionPinCLIList
	if err := client.do(http.MethodGet, "/v1/session-pins", nil, &answer); err != nil {
		return reportError(stderr, err)
	}
	if *asJSON {
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	if len(answer.Pins) == 0 {
		fmt.Fprintln(stdout, "no pinned sessions")
		return 0
	}
	printPinTable(stdout, answer.Pins)
	fmt.Fprintf(stdout, "sort version %d\n", answer.SortVersion)
	return 0
}

func runSessionReorder(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("keel session reorder", stderr)
	server, asJSON := commonFlags(fs)
	var version int64 = -1
	fs.Int64Var(&version, "sort-version", -1, "expected pin sort version")
	fs.Int64Var(&version, "version", -1, "alias for --sort-version")
	positional, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(positional) == 0 {
		fmt.Fprintln(stderr, "usage: keel session reorder <sessionId> <sessionId> ... [--sort-version <n>]")
		return 2
	}
	client, err := newCLIClient(*server)
	if err != nil {
		return reportError(stderr, err)
	}
	if version < 0 {
		var current sessionPinCLIList
		if err := client.do(http.MethodGet, "/v1/session-pins", nil, &current); err != nil {
			return reportError(stderr, err)
		}
		version = current.SortVersion
	}
	body := map[string]any{"sessionIds": positional, "sortVersion": version}
	var answer sessionPinCLIList
	if err := client.do(http.MethodPut, "/v1/session-pins/order", body, &answer); err != nil {
		return reportError(stderr, err)
	}
	if *asJSON {
		if err := printJSON(stdout, answer); err != nil {
			return reportError(stderr, err)
		}
		return 0
	}
	printPinTable(stdout, answer.Pins)
	fmt.Fprintf(stdout, "sort version %d\n", answer.SortVersion)
	return 0
}
