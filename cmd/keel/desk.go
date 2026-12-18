package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/jixoai/keel/internal/deskcu"
)

// `keel desk` is the local pairing entrypoint for the Desk CU adapter
// (docs/cu-contract.md section 3). It never prints a token secret: pair/rotate
// print the token id and scope set, and the secret goes straight into Keel's
// user-level token file.
func runDeskCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, deskUsage)
		return 2
	}
	switch args[0] {
	case "pair":
		return runDeskPair(args[1:], stdout, stderr)
	case "status":
		return runDeskStatus(args[1:], stdout, stderr)
	case "rotate":
		return runDeskRotate(args[1:], stdout, stderr)
	case "revoke":
		return runDeskRevoke(args[1:], stdout, stderr)
	case "help", "--help", "-h":
		fmt.Fprint(stdout, deskUsage)
		return 0
	default:
		fmt.Fprintf(stderr, "keel desk: unknown command %q\n\n", args[0])
		fmt.Fprint(stderr, deskUsage)
		return 2
	}
}

const deskUsage = `Usage:
  keel desk pair --code <XXXX-XXXX> [--scopes cu.observe,cu.act,...] [--endpoint <url>] [--json]
      Claim a one-time Desk pairing code and store the token in Keel's user-level token file.
  keel desk status [--json]
      Show the stored token's id, scopes and file location (never the secret).
  keel desk rotate [--endpoint <url>] [--json]
      Rotate the current token and replace the stored one.
  keel desk revoke [--endpoint <url>] [--json]
      Revoke the current token and remove it from local storage.

The token is independent of Keel provider keys, Desk engine/lan tokens and relay
credentials. Nothing here prints the secret: the token value only lives in the
user-level token file (DESK_CU_TOKEN_FILE or <config>/fde2e-desk/cu/keel-token.json).
`

type deskFlags struct {
	code     string
	scopes   string
	endpoint string
	json     bool
}

func (f *deskFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&f.code, "code", "", "one-time pairing code (XXXX-XXXX)")
	fs.StringVar(&f.scopes, "scopes", "", "comma-separated CU scopes (default: all five)")
	fs.StringVar(&f.endpoint, "endpoint", "", "loopback Desk CU endpoint (default: discovery)")
	fs.BoolVar(&f.json, "json", false, "machine-readable output")
}

func runDeskPair(args []string, stdout, stderr io.Writer) int {
	var flags deskFlags
	fs := flag.NewFlagSet("keel desk pair", flag.ContinueOnError)
	fs.SetOutput(stderr)
	flags.register(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(flags.code) == "" {
		fmt.Fprintln(stderr, "keel desk pair: --code is required")
		return 2
	}
	baseURL, err := deskEndpoint(flags.endpoint)
	if err != nil {
		fmt.Fprintf(stderr, "keel desk pair: %v\n", err)
		return 1
	}
	client, err := deskcu.NewPairingClient(deskcu.PairingOptions{BaseURL: baseURL, ClientVersion: version})
	if err != nil {
		fmt.Fprintf(stderr, "keel desk pair: %v\n", err)
		return 1
	}
	scopes := splitScopes(flags.scopes)
	token, err := client.Claim(context.Background(), flags.code, scopes)
	if err != nil {
		fmt.Fprintf(stderr, "keel desk pair: %v\n", err)
		return 1
	}
	if err := deskcu.SaveToken(token); err != nil {
		// The secret is already in memory; do not print it while reporting why
		// storage failed.
		fmt.Fprintf(stderr, "keel desk pair: token received but could not be stored: %v\n", err)
		return 1
	}
	path, _ := deskcu.TokenPath()
	printDeskToken(stdout, flags.json, "paired", token, path)
	return 0
}

func runDeskStatus(args []string, stdout, stderr io.Writer) int {
	var flags deskFlags
	fs := flag.NewFlagSet("keel desk status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	flags.register(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	token, err := deskcu.LoadStoredToken()
	path, _ := deskcu.TokenPath()
	if errors.Is(err, deskcu.ErrAuthMissing) {
		if flags.json {
			writeDeskJSON(stdout, map[string]any{"ok": true, "paired": false, "token_file": path})
		} else {
			fmt.Fprintf(stdout, "desk: unpaired (token file %s)\n", path)
		}
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "keel desk status: %v\n", err)
		return 1
	}
	printDeskToken(stdout, flags.json, "paired", deskcu.Token{
		ID: token.ID, Scopes: token.Scopes, CreatedAt: token.CreatedAt, BaseURL: token.BaseURL,
	}, path)
	return 0
}

func runDeskRotate(args []string, stdout, stderr io.Writer) int {
	var flags deskFlags
	fs := flag.NewFlagSet("keel desk rotate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	flags.register(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	stored, err := deskcu.LoadStoredToken()
	if errors.Is(err, deskcu.ErrAuthMissing) {
		fmt.Fprintln(stderr, "keel desk rotate: desk_auth_missing: no paired token; run `keel desk pair --code <XXXX-XXXX>` first")
		return 1
	}
	if err != nil {
		fmt.Fprintf(stderr, "keel desk rotate: %v\n", err)
		return 1
	}
	baseURL, err := deskEndpointForToken(flags.endpoint, stored.BaseURL)
	if err != nil {
		fmt.Fprintf(stderr, "keel desk rotate: %v\n", err)
		return 1
	}
	client, err := deskcu.NewPairingClient(deskcu.PairingOptions{BaseURL: baseURL, ClientVersion: version})
	if err != nil {
		fmt.Fprintf(stderr, "keel desk rotate: %v\n", err)
		return 1
	}
	token, err := client.Rotate(context.Background(), stored.Secret)
	if err != nil {
		if deskcu.IsAuthMissing(err) {
			// The stored token is already invalid; keeping it would leave
			// `keel desk status` claiming a pairing that cannot work.
			_ = deskcu.ClearStoredToken()
			fmt.Fprintln(stderr, "keel desk rotate: desk_auth_missing: the stored token was rejected and has been removed; run `keel desk pair --code <XXXX-XXXX>` again")
			return 1
		}
		fmt.Fprintf(stderr, "keel desk rotate: %v\n", err)
		return 1
	}
	if err := deskcu.SaveToken(token); err != nil {
		fmt.Fprintf(stderr, "keel desk rotate: rotated token could not be stored: %v\n", err)
		return 1
	}
	path, _ := deskcu.TokenPath()
	printDeskToken(stdout, flags.json, "rotated", token, path)
	return 0
}

func runDeskRevoke(args []string, stdout, stderr io.Writer) int {
	var flags deskFlags
	fs := flag.NewFlagSet("keel desk revoke", flag.ContinueOnError)
	fs.SetOutput(stderr)
	flags.register(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	stored, err := deskcu.LoadStoredToken()
	if errors.Is(err, deskcu.ErrAuthMissing) {
		fmt.Fprintln(stderr, "keel desk revoke: desk_auth_missing: no paired token; nothing to revoke")
		return 1
	}
	if err != nil {
		fmt.Fprintf(stderr, "keel desk revoke: %v\n", err)
		return 1
	}
	baseURL, err := deskEndpointForToken(flags.endpoint, stored.BaseURL)
	if err != nil {
		fmt.Fprintf(stderr, "keel desk revoke: %v\n", err)
		return 1
	}
	client, err := deskcu.NewPairingClient(deskcu.PairingOptions{BaseURL: baseURL, ClientVersion: version})
	if err != nil {
		fmt.Fprintf(stderr, "keel desk revoke: %v\n", err)
		return 1
	}
	if err := client.Revoke(context.Background(), stored.Secret); err != nil {
		if deskcu.IsAuthMissing(err) {
			// Already revoked or otherwise invalid: the desired end state is
			// reached, so remove the unusable local copy and report success.
			if clearErr := deskcu.ClearStoredToken(); clearErr != nil {
				fmt.Fprintf(stderr, "keel desk revoke: token was already invalid but local cleanup failed: %v\n", clearErr)
				return 1
			}
			path, _ := deskcu.TokenPath()
			if flags.json {
				writeDeskJSON(stdout, map[string]any{"ok": true, "revoked": true, "already_invalid": true, "token_id": stored.ID, "pairing": "unpaired", "token_file": path})
			} else {
				fmt.Fprintf(stdout, "desk: token %s was already invalid; removed %s\n", displayID(stored.ID), path)
			}
			return 0
		}
		fmt.Fprintf(stderr, "keel desk revoke: %v\n", err)
		return 1
	}
	if err := deskcu.ClearStoredToken(); err != nil {
		fmt.Fprintf(stderr, "keel desk revoke: revoked but local token cleanup failed: %v\n", err)
		return 1
	}
	path, _ := deskcu.TokenPath()
	if flags.json {
		writeDeskJSON(stdout, map[string]any{"ok": true, "revoked": true, "token_id": stored.ID, "pairing": "revoked", "token_file": path})
	} else {
		fmt.Fprintf(stdout, "desk: revoked token %s; removed %s\n", displayID(stored.ID), path)
	}
	return 0
}

func deskEndpoint(override string) (string, error) {
	if value := strings.TrimSpace(override); value != "" {
		return deskcu.ValidateBaseURL(value)
	}
	return deskcu.DiscoverEndpoint()
}

func deskEndpointForToken(override, stored string) (string, error) {
	if value := strings.TrimSpace(override); value != "" {
		return deskcu.ValidateBaseURL(value)
	}
	if value := strings.TrimSpace(stored); value != "" {
		return deskcu.ValidateBaseURL(value)
	}
	return deskcu.DiscoverEndpoint()
}

func splitScopes(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if scope := strings.TrimSpace(part); scope != "" {
			out = append(out, scope)
		}
	}
	return out
}

func printDeskToken(stdout io.Writer, asJSON bool, action string, token deskcu.Token, path string) {
	if asJSON {
		writeDeskJSON(stdout, map[string]any{
			"ok":         true,
			"paired":     true,
			"status":     action,
			"token_id":   token.ID,
			"scopes":     token.Scopes,
			"created_at": token.CreatedAt,
			"endpoint":   token.BaseURL,
			"token_file": path,
		})
		return
	}
	fmt.Fprintf(stdout, "desk: %s token %s scopes=%s endpoint=%s stored=%s\n",
		action, displayID(token.ID), deskcu.ScopeString(token.Scopes), emptyDash(token.BaseURL), path)
}

func writeDeskJSON(stdout io.Writer, document map[string]any) {
	raw, err := json.Marshal(document)
	if err != nil {
		return
	}
	fmt.Fprintln(stdout, string(raw))
}

func displayID(id string) string {
	if strings.TrimSpace(id) == "" {
		return "(unknown id)"
	}
	return id
}

func emptyDash(value string) string {
	if strings.TrimSpace(value) == "" {
		return "-"
	}
	return value
}
