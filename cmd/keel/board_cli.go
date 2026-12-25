package main

// `keel board status|channels|tasks|task|messages`: the board module's read
// verbs (change keel-bash-modules, slice 1a, tasks D.1–D.5).
//
// The board HTTP surface (/v1/board/*, internal/boardintegration) is the only
// board API. This file is a thin client of it: no board SQL, no second event
// stream, no second query semantics. Every list and thread document is the
// board's own JSON, forwarded unchanged; the CLI adds only the envelope a
// command needs and never renames a field.
//
// The board mount itself (route shape, module flags, storage) lives in
// board.go and board_project.go; this file owns the operator CLI only.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/jixoai/keel/internal/modulecli"
)

func runBoardCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		boardUsage(stderr)
		return 2
	}
	switch args[0] {
	case "help", "--help", "-h":
		boardUsage(stdout)
		return 0
	}
	// Every verb goes through the closed table: an unknown verb is a usage
	// error (exit 2) before any request, and the message lists what exists.
	registry := modulecli.New(modulecli.ReadOnlyCommands()...)
	return registry.Dispatch(context.Background(), "board", args, modulecli.Env{
		DefaultServer: envOr("KEEL_SERVE_ADDR", defaultServeAddr),
		NewBoard: func(server string) (modulecli.BoardReader, error) {
			client, err := newCLIClient(server)
			if err != nil {
				return nil, err
			}
			return &boardHTTPReader{client: client}, nil
		},
	}, modulecli.IO{Stdout: stdout, Stderr: stderr})
}

func boardUsage(w io.Writer) {
	fmt.Fprint(w, `keel board — read the task board over a running keel serve

Usage:
  keel board status [--json]
  keel board channels [--prefix <path>] [--after <path>] [--limit N] [--json|--ids]
  keel board tasks [--channel <path>] [--state open|all|<state>] [--label k=v ...]
                   [--owner <actor>] [--for <actor>] [--by <actor>] [--needs <id>]
                   [--limit N] [--after <ref>] [--json|--ids]
  keel board task <id> [--after <ref>] [--limit N] [--json]
  keel board messages --channel <path> [--after <ref>] [--limit N] [--json|--ids]

--channel is passed through unchanged: a bare path is that exact channel, a
trailing / selects its subtree (acme/ covers acme, acme/support, acme/billing).
The CLI never adds or removes the slash.

status reports the deployment's board facts and the caller's keys. It does not
report a head (that is board tasks cursor) nor a channel count (/me.channels
is capped).

Common flags:
  --server <addr>           keel serve address (default $KEEL_SERVE_ADDR or 127.0.0.1:13750)
  --username <name>         account login name (default $KEEL_ACCOUNT_USERNAME)
  --password-file <path>    read the account password from a file
  --json                    print raw JSON instead of a table
`)
}

// boardHTTPReader is the operator host's transport: one HTTP request per verb
// against the running board mount. It never opens a board store.
type boardHTTPReader struct {
	client *cliClient
}

func (r *boardHTTPReader) DiscoverBoard(_ context.Context) (modulecli.BoardDiscovery, error) {
	var answer modulecli.BoardDiscovery
	if err := r.client.do(http.MethodGet, "/v1/board", nil, &answer); err != nil {
		return modulecli.BoardDiscovery{}, moduleCLIError(err)
	}
	return answer, nil
}

func (r *boardHTTPReader) BoardMe(_ context.Context) (modulecli.BoardMe, error) {
	var answer modulecli.BoardMe
	if err := r.client.do(http.MethodGet, "/v1/board/me", nil, &answer); err != nil {
		return modulecli.BoardMe{}, moduleCLIError(err)
	}
	return answer, nil
}

func (r *boardHTTPReader) BoardSyncStatus(_ context.Context) (json.RawMessage, error) {
	return r.getRaw("/v1/board/sync/status")
}

func (r *boardHTTPReader) ListChannels(_ context.Context, request modulecli.BoardChannelRequest) (json.RawMessage, error) {
	query := url.Values{}
	if request.Prefix != "" {
		query.Set("prefix", request.Prefix)
	}
	if request.After != "" {
		query.Set("after", request.After)
	}
	if request.Limit > 0 {
		query.Set("limit", strconv.Itoa(request.Limit))
	}
	return r.getRaw(withQuery("/v1/board/channels", query))
}

func (r *boardHTTPReader) ListTasks(_ context.Context, request modulecli.BoardTasksRequest) (json.RawMessage, error) {
	query := url.Values{}
	// Every filter is forwarded verbatim; the board owns the vocabulary and
	// rejects a bad value itself (state, channel, label key, ref).
	if request.Channel != "" {
		query.Set("channel", request.Channel)
	}
	if request.State != "" {
		query.Set("state", request.State)
	}
	for _, label := range request.Labels {
		query.Add("label", label)
	}
	if request.Owner != "" {
		query.Set("owner", request.Owner)
	}
	if request.For != "" {
		query.Set("for", request.For)
	}
	if request.By != "" {
		query.Set("by", request.By)
	}
	if request.Needs != "" {
		query.Set("needs", request.Needs)
	}
	if request.Limit > 0 {
		query.Set("limit", strconv.Itoa(request.Limit))
	}
	if request.After != "" {
		query.Set("after", request.After)
	}
	return r.getRaw(withQuery("/v1/board/tasks", query))
}

func (r *boardHTTPReader) ShowThread(_ context.Context, request modulecli.BoardThreadRequest) (json.RawMessage, error) {
	query := url.Values{}
	if request.After != "" {
		query.Set("after", request.After)
	}
	if request.Limit > 0 {
		query.Set("limit", strconv.Itoa(request.Limit))
	}
	return r.getRaw(withQuery("/v1/board/messages/"+url.PathEscape(request.Ref), query))
}

func (r *boardHTTPReader) ListMessages(_ context.Context, request modulecli.BoardMessagesRequest) (json.RawMessage, error) {
	query := url.Values{}
	query.Set("channel", request.Channel)
	if request.After != "" {
		query.Set("after", request.After)
	}
	if request.Limit > 0 {
		query.Set("limit", strconv.Itoa(request.Limit))
	}
	return r.getRaw(withQuery("/v1/board/messages", query))
}

func (r *boardHTTPReader) getRaw(path string) (json.RawMessage, error) {
	raw, err := r.client.getJSON(path)
	if err != nil {
		return nil, moduleCLIError(err)
	}
	return raw, nil
}

// withQuery appends an encoded query to a path. An empty query leaves the path
// untouched, so a no-filter read is the bare route.
func withQuery(path string, query url.Values) string {
	if encoded := query.Encode(); encoded != "" {
		return path + "?" + encoded
	}
	return path
}

var _ modulecli.BoardReader = (*boardHTTPReader)(nil)
