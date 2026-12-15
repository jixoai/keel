package modulecli

// Board read verbs (change keel-bash-modules, slice 1a, tasks D.1–D.5).
//
// The operator CLI is a client of the board's own HTTP surface
// (/v1/board/*); it adds no board SQL, no second event stream and no second
// query semantics (proposal §5, §9). Every task document is the board's own
// protocol.ThreadSummary passed through unchanged; the CLI wraps it and never
// renames a field.
//
// The five verbs and their authority:
//
//	status    GET /v1/board + GET /v1/board/me (+ sync/status when allowed)
//	channels  GET /v1/board/channels     (the board filters to readable channels)
//	tasks     GET /v1/board/tasks        (same filter; an unreadable filter is
//	                                      an empty page, never a 403)
//	task      GET /v1/board/messages/{id} (unknown id or unreadable channel is
//	                                      the board's 404 message_not_found)
//	messages  GET /v1/board/messages      (the channel-list route: an unknown
//	                                      child under a readable ancestor is a
//	                                      200 with an empty list)
//
// The CLI never adds a board.read pre-check to the list reads: the board's own
// filter is the answer, and relabeling it would hide that fact (§5). The one
// exception is `keel project tasks`, which is a composition and lands with
// slice 2.

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"
)

// BoardDiscovery is the GET /v1/board document: where the board is and whether
// this process serves sync. It carries no channel count and no head.
type BoardDiscovery struct {
	Version        string `json:"version"`
	SyncConfigured bool   `json:"syncConfigured"`
}

// BoardCan is one caller's board keys, as GET /v1/board/me reports them.
type BoardCan struct {
	Read   bool `json:"read"`
	Write  bool `json:"write"`
	Manage bool `json:"manage"`
}

// BoardMe is the GET /v1/board/me document. Only the permission half is read
// here; the channel map is deliberately ignored (it is capped at 500 and
// `keel board channels` is the list authority).
type BoardMe struct {
	Can struct {
		Board BoardCan `json:"board"`
	} `json:"can"`
}

// BoardChannelRequest is the channel list query. Prefix and After are passed
// through unchanged; the board owns their meaning.
type BoardChannelRequest struct {
	Prefix string
	After  string
	Limit  int
}

// BoardTasksRequest is the task list query. Every field is pass-through:
// Channel keeps its trailing slash or does not have one (exact vs subtree),
// State is the board's vocabulary, and the CLI adds nothing.
type BoardTasksRequest struct {
	Channel string
	State   string
	Labels  []string
	Owner   string
	For     string
	By      string
	Needs   string
	Limit   int
	After   string
}

// BoardMessagesRequest is the channel message list query.
type BoardMessagesRequest struct {
	Channel string
	After   string
	Limit   int
}

// BoardThreadRequest is the single-thread read query: the root ref plus an
// optional reply cursor.
type BoardThreadRequest struct {
	Ref   string
	After string
	Limit int
}

// BoardReader is the host transport for the board read verbs. Each list/thread
// method returns the board's JSON document unchanged so the CLI can wrap it
// without a second schema.
type BoardReader interface {
	DiscoverBoard(ctx context.Context) (BoardDiscovery, error)
	BoardMe(ctx context.Context) (BoardMe, error)
	BoardSyncStatus(ctx context.Context) (json.RawMessage, error)
	ListChannels(ctx context.Context, request BoardChannelRequest) (json.RawMessage, error)
	ListTasks(ctx context.Context, request BoardTasksRequest) (json.RawMessage, error)
	ShowThread(ctx context.Context, request BoardThreadRequest) (json.RawMessage, error)
	ListMessages(ctx context.Context, request BoardMessagesRequest) (json.RawMessage, error)
}

func boardStatusCommand() Command {
	return Command{
		Module:   "board",
		Verb:     "status",
		Synopsis: "board status [--json]",
		Run:      runBoardStatus,
	}
}

func boardChannelsCommand() Command {
	return Command{
		Module:   "board",
		Verb:     "channels",
		Synopsis: "board channels [--prefix <path>] [--after <path>] [--limit N] [--json|--ids]",
		Run:      runBoardChannels,
	}
}

func boardTasksCommand() Command {
	return Command{
		Module:   "board",
		Verb:     "tasks",
		Synopsis: "board tasks [--channel <path>] [--state open|all|<state>] [--label k=v] [--owner <actor>] [--for <actor>] [--by <actor>] [--needs <id>] [--limit N] [--after <ref>] [--json|--ids]",
		Run:      runBoardTasks,
	}
}

func boardTaskCommand() Command {
	return Command{
		Module:   "board",
		Verb:     "task",
		Synopsis: "board task <id> [--json]",
		Run:      runBoardTask,
	}
}

func boardMessagesCommand() Command {
	return Command{
		Module:   "board",
		Verb:     "messages",
		Synopsis: "board messages --channel <path> [--after <ref>] [--limit N] [--json]",
		Run:      runBoardMessages,
	}
}

func (e Env) boardReader(server string) (BoardReader, *Failure) {
	if e.NewBoard == nil {
		return nil, RefusedFailure(Error{
			Code: "internal_error", Message: "this host does not provide the board reader",
		})
	}
	reader, err := e.NewBoard(server)
	if err != nil {
		return nil, FailureFrom(err)
	}
	return reader, nil
}

// boardStatusDocument is the one document `keel board status` writes. It
// reports only facts its routes carry: no head (that is `board tasks`' cursor)
// and no channel count (`/me.channels` is capped at 500).
type boardStatusDocument struct {
	Enabled        bool     `json:"enabled"`
	Version        string   `json:"version"`
	SyncConfigured bool     `json:"syncConfigured"`
	Can            BoardCan `json:"can"`
	// SyncEnabled is null unless the caller may read the sync status route: it
	// is supplied by the sync augmentation, not by discovery or /me.
	SyncEnabled *bool `json:"syncEnabled"`
	// SyncStatus is "ok", "not_authorized" or "not_configured".
	SyncStatus string `json:"syncStatus"`
}

// Board sync status vocabulary.
const (
	boardSyncStatusOK            = "ok"
	boardSyncStatusNotAuthorized = "not_authorized"
	boardSyncStatusNotConfigured = "not_configured"
)

func runBoardStatus(ctx context.Context, args []string, env Env, out IO) *Failure {
	const synopsis = "board status [--json]"
	out = env.safeIO(out)
	fs := flag.NewFlagSet("keel board status", flag.ContinueOnError)
	server := fs.String("server", env.DefaultServer, "keel serve address")
	asJSON := fs.Bool("json", false, "print one JSON document")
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
	reader, failure := env.boardReader(*server)
	if failure != nil {
		return failure
	}
	discovery, err := reader.DiscoverBoard(ctx)
	if err != nil {
		return FailureFrom(err)
	}
	me, err := reader.BoardMe(ctx)
	if err != nil {
		return FailureFrom(err)
	}
	document := boardStatusDocument{
		// Reaching this point means the board surface answered: the module is
		// enabled for this tenant. A disabled module never reaches here; its
		// 404 board_disabled is the failure document.
		Enabled:        true,
		Version:        discovery.Version,
		SyncConfigured: discovery.SyncConfigured,
		Can:            me.Can.Board,
		SyncStatus:     boardSyncStatusNotConfigured,
	}
	if discovery.SyncConfigured {
		document.SyncStatus = boardSyncStatusNotAuthorized
		// The sync status route is board.manage and exempt from the sync-off
		// gate; it is the only route that carries syncEnabled. Without that key
		// the answer stays null rather than being guessed from a cached switch.
		if me.Can.Board.Manage {
			probe, probeErr := reader.BoardSyncStatus(ctx)
			if probeErr != nil {
				// A probe this caller was allowed to make but the board refused
				// is still "no fact": report the not_authorized state instead of
				// failing a status read whose identity half succeeded.
				document.SyncStatus = boardSyncStatusNotAuthorized
			} else {
				document.SyncStatus = boardSyncStatusOK
				document.SyncEnabled = syncEnabledFrom(probe)
			}
		}
	}
	if *asJSON {
		if err := WriteDocument(out.Stdout, struct {
			Board boardStatusDocument `json:"board"`
		}{Board: document}); err != nil {
			return FailureFrom(err)
		}
		return nil
	}
	syncEnabled := "-"
	if document.SyncEnabled != nil {
		syncEnabled = strconv.FormatBool(*document.SyncEnabled)
	}
	tw := tabwriter.NewWriter(out.Stdout, 0, 4, 2, ' ', 0)
	for _, line := range []struct{ label, value string }{
		{"enabled", yesNo(document.Enabled)},
		{"version", valueOrDash(document.Version)},
		{"sync configured", yesNo(document.SyncConfigured)},
		{"sync status", document.SyncStatus},
		{"sync enabled", syncEnabled},
		{"can", canLine(document.Can)},
	} {
		if _, err := fmt.Fprintf(tw, "%s\t%s\n", line.label, line.value); err != nil {
			return FailureFrom(err)
		}
	}
	if err := tw.Flush(); err != nil {
		return FailureFrom(err)
	}
	return nil
}

// syncEnabledFrom reads the switch out of the sync status document. The board
// sends it as a boolean; a document without it leaves the fact unknown (nil),
// never false.
func syncEnabledFrom(document json.RawMessage) *bool {
	var status struct {
		SyncEnabled *bool `json:"syncEnabled"`
	}
	if err := json.Unmarshal(document, &status); err != nil {
		return nil
	}
	return status.SyncEnabled
}

func canLine(can BoardCan) string {
	held := make([]string, 0, 3)
	for _, entry := range []struct {
		name string
		ok   bool
	}{{"read", can.Read}, {"write", can.Write}, {"manage", can.Manage}} {
		if entry.ok {
			held = append(held, entry.name)
		}
	}
	if len(held) == 0 {
		return "none"
	}
	return strings.Join(held, ",")
}

func runBoardChannels(ctx context.Context, args []string, env Env, out IO) *Failure {
	const synopsis = "board channels [--prefix <path>] [--after <path>] [--limit N] [--json|--ids]"
	out = env.safeIO(out)
	fs := flag.NewFlagSet("keel board channels", flag.ContinueOnError)
	server := fs.String("server", env.DefaultServer, "keel serve address")
	asJSON := fs.Bool("json", false, "print one JSON document")
	ids := fs.Bool("ids", false, "print one channel path per line")
	prefix := fs.String("prefix", "", "only list channels whose path starts with this prefix")
	after := fs.String("after", "", "start after this channel path")
	limitRaw := fs.String("limit", "", "page size (the board's own default when omitted)")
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
	limit, failure := positiveLimit(limitRaw)
	if failure != nil {
		return failure
	}
	reader, failure := env.boardReader(*server)
	if failure != nil {
		return failure
	}
	document, err := reader.ListChannels(ctx, BoardChannelRequest{
		Prefix: strings.TrimSpace(*prefix), After: strings.TrimSpace(*after), Limit: limit,
	})
	if err != nil {
		return FailureFrom(err)
	}
	document, err = ensurePlural(document, "channels")
	if err != nil {
		return FailureFrom(err)
	}
	if *asJSON {
		return writeRaw(out.Stdout, document)
	}
	rows, err := decodeChannelRows(document)
	if err != nil {
		return FailureFrom(err)
	}
	if *ids {
		for _, row := range rows {
			if _, err := fmt.Fprintln(out.Stdout, row.Path); err != nil {
				return FailureFrom(err)
			}
		}
		return nil
	}
	if len(rows) == 0 {
		_, _ = fmt.Fprintln(out.Stdout, "no channels")
		return nil
	}
	tw := tabwriter.NewWriter(out.Stdout, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "CHANNEL\tLAST_INDEX\tMESSAGES\tTHREADS"); err != nil {
		return FailureFrom(err)
	}
	for _, row := range rows {
		if _, err := fmt.Fprintf(tw, "%s\t%d\t%d\t%d\n", row.Path, row.LastIndex, row.Messages, row.Threads); err != nil {
			return FailureFrom(err)
		}
	}
	if err := tw.Flush(); err != nil {
		return FailureFrom(err)
	}
	return nil
}

// channelRow is the board's protocol.ChannelView as a human table row. It has
// path/lastIndex/messages/threads: there is no owner or task field to show.
type channelRow struct {
	Path      string `json:"path"`
	LastIndex uint64 `json:"lastIndex"`
	Messages  int    `json:"messages"`
	Threads   int    `json:"threads"`
}

type channelDocument struct {
	Channels []channelRow `json:"channels"`
	Cursor   string       `json:"cursor"`
	Next     *string      `json:"next"`
}

func decodeChannelRows(document json.RawMessage) ([]channelRow, error) {
	var decoded channelDocument
	if err := json.Unmarshal(document, &decoded); err != nil {
		return nil, fmt.Errorf("decode the board channels document: %w", err)
	}
	if decoded.Channels == nil {
		decoded.Channels = []channelRow{}
	}
	return decoded.Channels, nil
}

func runBoardTasks(ctx context.Context, args []string, env Env, out IO) *Failure {
	const synopsis = "board tasks [--channel <path>] [--state open|all|<state>] [--label k=v] [--owner <actor>] [--for <actor>] [--by <actor>] [--needs <id>] [--limit N] [--after <ref>] [--json|--ids]"
	out = env.safeIO(out)
	fs := flag.NewFlagSet("keel board tasks", flag.ContinueOnError)
	server := fs.String("server", env.DefaultServer, "keel serve address")
	asJSON := fs.Bool("json", false, "print one JSON document")
	ids := fs.Bool("ids", false, "print one task id per line")
	channel := fs.String("channel", "", "channel path; a trailing / selects the subtree (passed through)")
	state := fs.String("state", "", "open, all, or one task state (the board's default when omitted)")
	owner := fs.String("owner", "", "only tasks owned by this actor")
	forName := fs.String("for", "", "only tasks for this actor")
	by := fs.String("by", "", "only tasks created by this actor")
	needs := fs.String("needs", "", "only tasks that need this task id")
	after := fs.String("after", "", "start after this task id (the previous cursor)")
	limitRaw := fs.String("limit", "", "page size (the board's own default when omitted)")
	var labels repeatedFlag
	fs.Var(&labels, "label", "label filter `key` or `key=value` (repeatable)")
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
	for _, label := range labels {
		if strings.TrimSpace(label) == "" {
			return UsageFailure("--label needs a key")
		}
	}
	limit, failure := positiveLimit(limitRaw)
	if failure != nil {
		return failure
	}
	reader, failure := env.boardReader(*server)
	if failure != nil {
		return failure
	}
	document, err := reader.ListTasks(ctx, BoardTasksRequest{
		// Every filter is passed through unchanged: the channel keeps its
		// trailing slash or does not have one, and the CLI never adds one.
		Channel: strings.TrimSpace(*channel),
		State:   strings.TrimSpace(*state),
		Labels:  append([]string(nil), labels...),
		Owner:   strings.TrimSpace(*owner),
		For:     strings.TrimSpace(*forName),
		By:      strings.TrimSpace(*by),
		Needs:   strings.TrimSpace(*needs),
		Limit:   limit,
		After:   strings.TrimSpace(*after),
	})
	if err != nil {
		return FailureFrom(err)
	}
	document, err = ensurePlural(document, "tasks")
	if err != nil {
		return FailureFrom(err)
	}
	if *asJSON {
		return writeRaw(out.Stdout, document)
	}
	rows, err := decodeTaskRows(document)
	if err != nil {
		return FailureFrom(err)
	}
	if *ids {
		for _, row := range rows {
			if _, err := fmt.Fprintln(out.Stdout, row.Message.ID); err != nil {
				return FailureFrom(err)
			}
		}
		return nil
	}
	if len(rows) == 0 {
		_, _ = fmt.Fprintln(out.Stdout, "no tasks")
		return nil
	}
	tw := tabwriter.NewWriter(out.Stdout, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "ID\tSTATE\tCHANNEL\tOWNER\tTITLE"); err != nil {
		return FailureFrom(err)
	}
	for _, row := range rows {
		owner := row.Task.Owner
		if strings.TrimSpace(owner) == "" {
			owner = "-"
		}
		title := oneLine(row.Message.Text)
		if title == "" {
			title = "-"
		}
		if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
			row.Message.ID, row.Task.State, row.Message.Channel, owner, title); err != nil {
			return FailureFrom(err)
		}
	}
	if err := tw.Flush(); err != nil {
		return FailureFrom(err)
	}
	return nil
}

// taskBody is the board's protocol.TaskView subset a table row needs.
type taskBody struct {
	State string `json:"state"`
	Owner string `json:"owner"`
}

// taskMessage is the board's protocol.MessageView subset a table row needs.
type taskMessage struct {
	ID      string `json:"id"`
	Channel string `json:"channel"`
	Text    string `json:"text"`
}

// taskViewRow is one protocol.ThreadSummary reduced to its table fields: the
// root message, its live reply count and the task attached to its root.
type taskViewRow struct {
	Message taskMessage
	Replies int
	Task    taskBody
}

// decodeTaskRows reads the board's TasksPage. The task view is nested on the
// root message, so each row is decoded with that shape rather than flattened
// into a schema of the CLI's own.
func decodeTaskRows(document json.RawMessage) ([]taskViewRow, error) {
	var decoded struct {
		Tasks  []json.RawMessage `json:"tasks"`
		Cursor string            `json:"cursor"`
	}
	if err := json.Unmarshal(document, &decoded); err != nil {
		return nil, fmt.Errorf("decode the board tasks document: %w", err)
	}
	rows := make([]taskViewRow, 0, len(decoded.Tasks))
	for _, raw := range decoded.Tasks {
		var summary struct {
			Message struct {
				ID      string    `json:"id"`
				Channel string    `json:"channel"`
				Text    string    `json:"text"`
				Task    *taskBody `json:"task"`
			} `json:"message"`
			Replies int `json:"replies"`
		}
		if err := json.Unmarshal(raw, &summary); err != nil {
			return nil, fmt.Errorf("decode one board task: %w", err)
		}
		row := taskViewRow{
			Message: taskMessage{
				ID: summary.Message.ID, Channel: summary.Message.Channel, Text: summary.Message.Text,
			},
			Replies: summary.Replies,
		}
		if summary.Message.Task != nil {
			row.Task = *summary.Message.Task
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func runBoardTask(ctx context.Context, args []string, env Env, out IO) *Failure {
	const synopsis = "board task <id> [--json]"
	out = env.safeIO(out)
	fs := flag.NewFlagSet("keel board task", flag.ContinueOnError)
	server := fs.String("server", env.DefaultServer, "keel serve address")
	asJSON := fs.Bool("json", false, "print one JSON document")
	after := fs.String("after", "", "start after this message id in the thread")
	limitRaw := fs.String("limit", "", "reply page size (the board's own default when omitted)")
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
	limit, failure := positiveLimit(limitRaw)
	if failure != nil {
		return failure
	}
	reader, failure := env.boardReader(*server)
	if failure != nil {
		return failure
	}
	// The ref is one path segment. A board ref is digits, but the route is the
	// board's own and the CLI escapes rather than validates: the board answers
	// an unknown ref, and the CLI never turns its 404 into a keel 403.
	document, err := reader.ShowThread(ctx, BoardThreadRequest{
		Ref: strings.TrimSpace(positionals[0]), After: strings.TrimSpace(*after), Limit: limit,
	})
	if err != nil {
		return FailureFrom(err)
	}
	if len(strings.TrimSpace(string(document))) == 0 {
		return RefusedFailure(Error{
			Code: "request_failed", Message: "the server returned no thread document",
		})
	}
	if *asJSON {
		return writeRaw(out.Stdout, document)
	}
	var thread struct {
		Message struct {
			ID      string `json:"id"`
			Channel string `json:"channel"`
			Text    string `json:"text"`
			Created string `json:"createdAt"`
			By      *struct {
				Handle string `json:"handle"`
				Name   string `json:"name"`
			} `json:"by"`
			Task *struct {
				State string `json:"state"`
				Owner string `json:"owner"`
			} `json:"task"`
		} `json:"message"`
		Replies []struct {
			ID      string `json:"id"`
			Text    string `json:"text"`
			Created string `json:"createdAt"`
			By      *struct {
				Handle string `json:"handle"`
				Name   string `json:"name"`
			} `json:"by"`
		} `json:"replies"`
		Cursor string `json:"cursor"`
	}
	if err := json.Unmarshal(document, &thread); err != nil {
		return FailureFrom(fmt.Errorf("decode the board thread document: %w", err))
	}
	tw := tabwriter.NewWriter(out.Stdout, 0, 4, 2, ' ', 0)
	writer := func(label, value string) *Failure {
		if _, err := fmt.Fprintf(tw, "%s\t%s\n", label, value); err != nil {
			return FailureFrom(err)
		}
		return nil
	}
	state := "-"
	if thread.Message.Task != nil {
		state = valueOrDash(thread.Message.Task.State)
	}
	for _, line := range []struct{ label, value string }{
		{"id", valueOrDash(thread.Message.ID)},
		{"channel", valueOrDash(thread.Message.Channel)},
		{"state", state},
		{"created", valueOrDash(thread.Message.Created)},
		{"by", actorLabel(thread.Message.By)},
		{"replies", strconv.Itoa(len(thread.Replies))},
		{"text", oneLine(thread.Message.Text)},
	} {
		if failure := writer(line.label, line.value); failure != nil {
			return failure
		}
	}
	if len(thread.Replies) > 0 {
		if _, err := fmt.Fprintln(tw); err != nil {
			return FailureFrom(err)
		}
		if _, err := fmt.Fprintln(tw, "ID\tBY\tCREATED\tTEXT"); err != nil {
			return FailureFrom(err)
		}
		for _, reply := range thread.Replies {
			if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n",
				reply.ID, actorLabel(reply.By), valueOrDash(reply.Created), oneLine(reply.Text)); err != nil {
				return FailureFrom(err)
			}
		}
	}
	if err := tw.Flush(); err != nil {
		return FailureFrom(err)
	}
	return nil
}

func runBoardMessages(ctx context.Context, args []string, env Env, out IO) *Failure {
	const synopsis = "board messages --channel <path> [--after <ref>] [--limit N] [--json|--ids]"
	out = env.safeIO(out)
	fs := flag.NewFlagSet("keel board messages", flag.ContinueOnError)
	server := fs.String("server", env.DefaultServer, "keel serve address")
	asJSON := fs.Bool("json", false, "print one JSON document")
	ids := fs.Bool("ids", false, "print one message id per line")
	channel := fs.String("channel", "", "channel path (required; the board's read names one channel)")
	after := fs.String("after", "", "start after this message id")
	limitRaw := fs.String("limit", "", "page size (the board's own default when omitted)")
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
	if strings.TrimSpace(*channel) == "" {
		return UsageFailure("--channel is required: a board read names one channel")
	}
	limit, failure := positiveLimit(limitRaw)
	if failure != nil {
		return failure
	}
	reader, failure := env.boardReader(*server)
	if failure != nil {
		return failure
	}
	document, err := reader.ListMessages(ctx, BoardMessagesRequest{
		Channel: strings.TrimSpace(*channel), After: strings.TrimSpace(*after), Limit: limit,
	})
	if err != nil {
		return FailureFrom(err)
	}
	document, err = ensurePlural(document, "messages")
	if err != nil {
		return FailureFrom(err)
	}
	if *asJSON {
		return writeRaw(out.Stdout, document)
	}
	var decoded struct {
		Messages []struct {
			ID      string `json:"id"`
			Channel string `json:"channel"`
			Text    string `json:"text"`
			Created string `json:"createdAt"`
			By      *struct {
				Handle string `json:"handle"`
				Name   string `json:"name"`
			} `json:"by"`
		} `json:"messages"`
		// The board sends the head as a ref; it is not printed as a fact of its
		// own beyond the cursor line.
		Cursor string `json:"cursor"`
	}
	if err := json.Unmarshal(document, &decoded); err != nil {
		return FailureFrom(fmt.Errorf("decode the board messages document: %w", err))
	}
	if *ids {
		for _, message := range decoded.Messages {
			if _, err := fmt.Fprintln(out.Stdout, message.ID); err != nil {
				return FailureFrom(err)
			}
		}
		return nil
	}
	if len(decoded.Messages) == 0 {
		_, _ = fmt.Fprintln(out.Stdout, "no messages")
		return nil
	}
	tw := tabwriter.NewWriter(out.Stdout, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "ID\tCHANNEL\tBY\tCREATED\tTEXT"); err != nil {
		return FailureFrom(err)
	}
	for _, message := range decoded.Messages {
		if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
			message.ID, message.Channel, actorLabel(message.By), valueOrDash(message.Created), oneLine(message.Text)); err != nil {
			return FailureFrom(err)
		}
	}
	if err := tw.Flush(); err != nil {
		return FailureFrom(err)
	}
	return nil
}

func actorLabel(actor *struct {
	Handle string `json:"handle"`
	Name   string `json:"name"`
}) string {
	if actor == nil {
		return "-"
	}
	if strings.TrimSpace(actor.Handle) != "" {
		return actor.Handle
	}
	if strings.TrimSpace(actor.Name) != "" {
		return actor.Name
	}
	return "-"
}

// oneLine flattens a message body for a table cell: tabs and newlines would
// break the alignment, so they become single spaces.
func oneLine(text string) string {
	fields := strings.Fields(text)
	return strings.Join(fields, " ")
}

// positiveLimit validates an optional --limit. An omitted flag means "the
// board's own default"; a value below 1 is a usage error before any request.
func positiveLimit(raw *string) (int, *Failure) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return 0, nil
	}
	value, err := strconv.Atoi(strings.TrimSpace(*raw))
	if err != nil || value < 1 {
		return 0, UsageFailure("--limit must be a positive integer")
	}
	return value, nil
}

// repeatedFlag is a flag that may be given more than once and is never split:
// a label value may contain commas, so only repetition separates two filters.
type repeatedFlag []string

func (r *repeatedFlag) String() string { return strings.Join(*r, " ") }

func (r *repeatedFlag) Set(value string) error {
	*r = append(*r, value)
	return nil
}
