package main

import (
	"bytes"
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
credentials. Nothing here prints the secret: the raw bearer secret only lives in
the file named by DESK_CU_TOKEN_FILE (or <config>/fde2e-desk/cu/keel-token);
Keel's token id/scopes metadata is a separate file and is never handed to the
adapter.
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

// parseDeskFlags captures the FlagSet's own diagnostics so a --json invocation
// still emits exactly one JSON object on stderr, including parse errors.
func parseDeskFlags(action string, args []string, stderr io.Writer, flags *deskFlags) int {
	fs := flag.NewFlagSet("keel desk "+action, flag.ContinueOnError)
	var buffer bytes.Buffer
	fs.SetOutput(&buffer)
	flags.register(fs)
	if err := fs.Parse(args); err != nil {
		if jsonRequested(args) {
			deskFailure(stderr, true, action, "invalid_arguments",
				strings.TrimSpace(buffer.String()+" "+err.Error()))
		} else {
			fmt.Fprint(stderr, buffer.String())
		}
		return 2
	}
	return 0
}

func jsonRequested(args []string) bool {
	for _, arg := range args {
		switch {
		case arg == "--json" || arg == "-json":
			return true
		case strings.HasPrefix(arg, "--json="):
			return strings.TrimPrefix(arg, "--json=") != "false"
		case strings.HasPrefix(arg, "-json="):
			return strings.TrimPrefix(arg, "-json=") != "false"
		}
	}
	return false
}

func runDeskPair(args []string, stdout, stderr io.Writer) int {
	var flags deskFlags
	if code := parseDeskFlags("pair", args, stderr, &flags); code != 0 {
		return code
	}
	if strings.TrimSpace(flags.code) == "" {
		deskFailure(stderr, flags.json, "pair", "invalid_arguments", "--code is required")
		return 2
	}
	// Resolve the storage path before claiming: a one-time pairing code must not
	// be consumed when Keel already knows it cannot store the result.
	if _, err := deskcu.TokenPath(); err != nil {
		deskFailure(stderr, flags.json, "pair", deskErrorCode(err), err.Error())
		return 1
	}
	baseURL, err := deskEndpoint(flags.endpoint)
	if err != nil {
		deskFailure(stderr, flags.json, "pair", "desk_unavailable", err.Error())
		return 1
	}
	client, err := deskcu.NewPairingClient(deskcu.PairingOptions{BaseURL: baseURL, ClientVersion: version})
	if err != nil {
		deskFailure(stderr, flags.json, "pair", "desk_unavailable", err.Error())
		return 1
	}
	scopes := splitScopes(flags.scopes)
	token, err := client.Claim(context.Background(), flags.code, scopes)
	if err != nil {
		deskFailure(stderr, flags.json, "pair", deskErrorCode(err), err.Error())
		return 1
	}
	path, _ := deskcu.TokenPath()
	if err := deskcu.SaveToken(token); err != nil {
		if errors.Is(err, deskcu.ErrTokenMetadata) {
			deskWarning(stderr, flags.json, "pair", "desk_token_metadata_failed",
				"the token was paired and stored, but Keel metadata could not be written; status will omit id/scopes")
			printDeskToken(stdout, flags.json, "paired", token, path, false, false)
			return 0
		}
		// The secret is already in memory; do not print it while reporting why
		// storage failed.
		deskFailure(stderr, flags.json, "pair", "desk_token_store_failed",
			"token received but could not be stored: "+err.Error())
		return 1
	}
	printDeskToken(stdout, flags.json, "paired", token, path, false, true)
	return 0
}

func runDeskStatus(args []string, stdout, stderr io.Writer) int {
	var flags deskFlags
	if code := parseDeskFlags("status", args, stderr, &flags); code != 0 {
		return code
	}
	token, err := deskcu.LoadStoredToken()
	path, _ := deskcu.TokenPath()
	metadataPath, _ := deskcu.MetadataPath()
	if errors.Is(err, deskcu.ErrAuthMissing) {
		reason := "unpaired"
		switch {
		case errors.Is(err, deskcu.ErrTokenMalformed):
			reason = "token_malformed"
		case errors.Is(err, deskcu.ErrTokenUnreadable):
			reason = "token_unreadable"
		case errors.Is(err, deskcu.ErrRelativeTokenPath):
			reason = "token_path_relative"
		}
		if flags.json {
			writeDeskJSON(stdout, map[string]any{
				"ok": true, "paired": false, "local_only": true, "reason": reason,
				"token_file": path, "metadata_file": metadataPath,
			})
		} else if reason == "unpaired" {
			// This command reads local state only; it never contacts Desk.
			fmt.Fprintf(stdout, "desk: unpaired (local only; token file %s)\n", path)
		} else {
			fmt.Fprintf(stdout, "desk: unpaired (%s; local only; token file %s)\n", reason, path)
		}
		return 0
	}
	if err != nil {
		deskFailure(stderr, flags.json, "status", deskErrorCode(err), err.Error())
		return 1
	}
	printDeskToken(stdout, flags.json, "paired", deskcu.Token{
		ID: token.ID, Scopes: token.Scopes, CreatedAt: token.CreatedAt, BaseURL: token.BaseURL,
	}, path, true, token.MetadataAvailable)
	return 0
}

func runDeskRotate(args []string, stdout, stderr io.Writer) int {
	var flags deskFlags
	if code := parseDeskFlags("rotate", args, stderr, &flags); code != 0 {
		return code
	}
	stored, err := deskcu.LoadStoredToken()
	if deskTokenReadFailed(err) {
		deskFailure(stderr, flags.json, "rotate", deskErrorCode(err), err.Error())
		return 1
	}
	if errors.Is(err, deskcu.ErrAuthMissing) {
		deskFailure(stderr, flags.json, "rotate", "desk_auth_missing",
			"no usable paired token; run `keel desk pair --code <XXXX-XXXX>` first")
		return 1
	}
	if err != nil {
		deskFailure(stderr, flags.json, "rotate", deskErrorCode(err), err.Error())
		return 1
	}
	candidates, err := deskEndpointCandidates(flags.endpoint, stored.BaseURL)
	if err != nil {
		deskFailure(stderr, flags.json, "rotate", "desk_unavailable", err.Error())
		return 1
	}
	var token deskcu.Token
	var identityErr error
	verified := false
	for _, endpoint := range candidates {
		client, err := deskcu.NewPairingClient(deskcu.PairingOptions{BaseURL: endpoint, ClientVersion: version})
		if err != nil {
			identityErr = err
			continue
		}
		// Confirm the target is Desk before sending the current token. A stale
		// port (or another loopback service) must not be credited with a 401.
		if err := client.Identity(context.Background()); err != nil {
			identityErr = err
			continue
		}
		verified = true
		token, err = client.Rotate(context.Background(), stored.Secret)
		if err != nil {
			if deskcu.IsAuthMissing(err) {
				// The stored token is already invalid; keeping it would leave
				// `keel desk status` claiming a pairing that cannot work. The
				// identity check above proves this is the Desk service.
				if clearErr := deskcu.ClearStoredToken(); clearErr != nil {
					deskFailure(stderr, flags.json, "rotate", "desk_token_store_failed",
						"the stored token was rejected but local cleanup failed: "+clearErr.Error())
					return 1
				}
				deskFailure(stderr, flags.json, "rotate", "desk_auth_missing",
					"the stored token was rejected and has been removed; run `keel desk pair --code <XXXX-XXXX>` again")
				return 1
			}
			deskFailure(stderr, flags.json, "rotate", deskErrorCode(err), err.Error())
			return 1
		}
		break
	}
	if !verified {
		code := "desk_identity_mismatch"
		if identityErr != nil {
			code = deskErrorCode(identityErr)
		}
		deskFailure(stderr, flags.json, "rotate", code, "no Desk CU service was found at the configured endpoints")
		return 1
	}
	if err := deskcu.SaveToken(token); err != nil {
		if errors.Is(err, deskcu.ErrTokenMetadata) {
			// The raw secret is stored and usable; only the metadata failed.
			// Surface the warning without discarding the working token.
			deskWarning(stderr, flags.json, "rotate", "desk_token_metadata_failed",
				"the token was rotated and stored, but Keel metadata could not be written; status will omit id/scopes")
			path, _ := deskcu.TokenPath()
			printDeskToken(stdout, flags.json, "rotated", token, path, false, false)
			return 0
		}
		// The server has already invalidated the old token, and the new secret
		// exists only in memory. Do not leave the dead token in place: clear it
		// and tell the operator to pair again.
		message := "the token was rotated but could not be stored; the invalid old token was removed, re-run `keel desk pair`"
		if clearErr := deskcu.ClearStoredToken(); clearErr != nil {
			message = "the token was rotated but could not be stored, and the invalid old token could not be removed: " + clearErr.Error()
		}
		deskFailure(stderr, flags.json, "rotate", "desk_token_store_failed", message)
		return 1
	}
	path, _ := deskcu.TokenPath()
	printDeskToken(stdout, flags.json, "rotated", token, path, false, true)
	return 0
}

func runDeskRevoke(args []string, stdout, stderr io.Writer) int {
	var flags deskFlags
	if code := parseDeskFlags("revoke", args, stderr, &flags); code != 0 {
		return code
	}
	stored, err := deskcu.LoadStoredToken()
	if deskTokenReadFailed(err) {
		deskFailure(stderr, flags.json, "revoke", deskErrorCode(err), err.Error())
		return 1
	}
	if errors.Is(err, deskcu.ErrAuthMissing) {
		deskFailure(stderr, flags.json, "revoke", "desk_auth_missing", "no usable paired token; nothing to revoke")
		return 1
	}
	if err != nil {
		deskFailure(stderr, flags.json, "revoke", deskErrorCode(err), err.Error())
		return 1
	}
	candidates, err := deskEndpointCandidates(flags.endpoint, stored.BaseURL)
	if err != nil {
		deskFailure(stderr, flags.json, "revoke", "desk_unavailable", err.Error())
		return 1
	}
	var identityErr error
	verified := false
	for _, endpoint := range candidates {
		client, err := deskcu.NewPairingClient(deskcu.PairingOptions{BaseURL: endpoint, ClientVersion: version})
		if err != nil {
			identityErr = err
			continue
		}
		// Only a verified Desk service may answer "revoked". A foreign loopback
		// service returning 401 at a stale port must not be mistaken for it.
		if err := client.Identity(context.Background()); err != nil {
			identityErr = err
			continue
		}
		verified = true
		if err := client.Revoke(context.Background(), stored.Secret); err != nil {
			if deskcu.IsAuthMissing(err) {
				// Already revoked or otherwise invalid: the desired end state is
				// reached, so remove the unusable local copy and report success.
				if clearErr := deskcu.ClearStoredToken(); clearErr != nil {
					deskFailure(stderr, flags.json, "revoke", "desk_token_store_failed",
						"token was already invalid but local cleanup failed: "+clearErr.Error())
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
			deskFailure(stderr, flags.json, "revoke", deskErrorCode(err), err.Error())
			return 1
		}
		break
	}
	if !verified {
		code := "desk_identity_mismatch"
		if identityErr != nil {
			code = deskErrorCode(identityErr)
		}
		deskFailure(stderr, flags.json, "revoke", code, "no Desk CU service was found at the configured endpoints")
		return 1
	}
	if err := deskcu.ClearStoredToken(); err != nil {
		deskFailure(stderr, flags.json, "revoke", "desk_token_store_failed",
			"revoked but local token cleanup failed: "+err.Error())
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

// deskEndpointCandidates returns the endpoints rotate/revoke may verify, in
// order: an explicit --endpoint (single, no fallback), the stored token's base
// URL, then the current discovery file. The caller must verify each endpoint's
// Desk identity before sending a token, so a stale port is skipped rather than
// credited with a foreign 401.
func deskEndpointCandidates(override, stored string) ([]string, error) {
	if value := strings.TrimSpace(override); value != "" {
		validated, err := deskcu.ValidateBaseURL(value)
		if err != nil {
			return nil, err
		}
		return []string{validated}, nil
	}
	out := make([]string, 0, 2)
	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		validated, err := deskcu.ValidateBaseURL(raw)
		if err != nil {
			return
		}
		for _, existing := range out {
			if existing == validated {
				return
			}
		}
		out = append(out, validated)
	}
	add(stored)
	discovered, err := deskcu.DiscoverEndpoint()
	if err != nil {
		if len(out) == 0 {
			return nil, err
		}
	} else {
		add(discovered)
	}
	if len(out) == 0 {
		return nil, deskcu.ErrUnavailable
	}
	return out, nil
}

// deskTokenReadFailed reports a specific token-read failure (relative path,
// malformed content, unreadable/non-private file) that must not be collapsed
// into a generic "not paired" message.
func deskTokenReadFailed(err error) bool {
	return errors.Is(err, deskcu.ErrRelativeTokenPath) ||
		errors.Is(err, deskcu.ErrTokenMalformed) ||
		errors.Is(err, deskcu.ErrTokenUnreadable) ||
		errors.Is(err, deskcu.ErrTokenNotPrivate)
}

// deskFailure renders a CLI error consistently: plain text on stderr by
// default, one JSON object on stderr under --json. It never includes a token
// value; callers pass a code plus a message that is safe to show.
func deskFailure(stderr io.Writer, asJSON bool, action, code, message string) {
	if asJSON {
		writeDeskJSON(stderr, map[string]any{
			"ok": false, "command": action, "status": code, "error": message,
		})
		return
	}
	fmt.Fprintf(stderr, "keel desk %s: %s: %s\n", action, code, message)
}

// deskErrorCode maps the typed Desk client errors to a stable CLI status.
func deskErrorCode(err error) string {
	switch {
	case errors.Is(err, deskcu.ErrRelativeTokenPath):
		return "desk_token_path_relative"
	case errors.Is(err, deskcu.ErrTokenMalformed):
		return "desk_token_malformed"
	case errors.Is(err, deskcu.ErrTokenUnreadable):
		return "desk_token_unreadable"
	case deskcu.IsAuthMissing(err):
		return "desk_auth_missing"
	case deskcu.IsPermissionDenied(err):
		return "desk_permission_denied"
	case deskcu.IsUnavailable(err):
		return "desk_unavailable"
	default:
		var apiErr *deskcu.APIError
		if errors.As(err, &apiErr) && apiErr.Code == "desk_identity_mismatch" {
			return "desk_identity_mismatch"
		}
		return "desk_error"
	}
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

func printDeskToken(stdout io.Writer, asJSON bool, action string, token deskcu.Token, path string, localOnly, metadataAvailable bool) {
	metadataPath, _ := deskcu.MetadataPath()
	if asJSON {
		document := map[string]any{
			"ok":                 true,
			"paired":             true,
			"status":             action,
			"token_id":           token.ID,
			"scopes":             token.Scopes,
			"created_at":         token.CreatedAt,
			"endpoint":           token.BaseURL,
			"token_file":         path,
			"metadata_file":      metadataPath,
			"metadata_available": metadataAvailable,
		}
		if localOnly {
			document["local_only"] = true
		}
		writeDeskJSON(stdout, document)
		return
	}
	suffix := ""
	if localOnly {
		suffix += " (local only)"
	}
	if !metadataAvailable {
		suffix += " (metadata missing)"
	}
	fmt.Fprintf(stdout, "desk: %s token %s scopes=%s endpoint=%s stored=%s%s\n",
		action, displayID(token.ID), deskcu.ScopeString(token.Scopes), emptyDash(token.BaseURL), path, suffix)
}

// deskWarning reports a non-fatal condition (the token is stored and usable).
func deskWarning(stderr io.Writer, asJSON bool, action, code, message string) {
	if asJSON {
		writeDeskJSON(stderr, map[string]any{
			"ok": true, "command": action, "warning": code, "message": message,
		})
		return
	}
	fmt.Fprintf(stderr, "keel desk %s: warning: %s: %s\n", action, code, message)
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
