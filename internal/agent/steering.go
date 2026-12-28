package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/kernel"
)

// guideFeed supplies the loop's steering messages from the durable log: user
// inputs committed with payload.delivery="guide" after this attempt loaded its
// transcript. The loop polls it at PI's three drain points, so a guide input
// reaches the model inside the running turn — after every sibling tool result
// of the turn has been committed — instead of waiting for the next run.
//
// The feed is deliberately stateless about who else might drain it: the log is
// the queue, and consumption is recorded where all other consumption is
// recorded — in the assistant message's inputSeqs. An input this feed hands out
// is marked locally so the same attempt cannot inject it twice; if the attempt
// dies before committing an answer, the input stays unanswered in the log and
// the next attempt presents it as a normal prompt (at-least-once delivery, the
// same rule at-least-once tools follow).
type guideFeed struct {
	runner *Runner
	lease  kernel.Lease
	// repeat, when set, supplies advisory repeat-tool reminders queued during
	// the completed turn; they are drawn before any guide input and delivered
	// as synthetic user-role messages (in-attempt context only, not ledger
	// user.message events), matching dsh's additional-context delivery.
	repeat *repeatToolDetector
	// after is the load watermark of this attempt: everything at or below it is
	// already in the transcript, so steering must not inject it again (an input
	// committed while no attempt was live is consumed at the run boundary —
	// that is the queue behaviour, by construction).
	after int64
	// mu guards handed/seqs and the request snapshots: the loop polls from its
	// own goroutine (and may run ahead of the runner through the event buffer),
	// while the runner records the consumption fact when it commits an answer.
	mu     sync.Mutex
	handed map[int64]bool
	// seqs is handed in order, so inputSeqs can record exactly what the model
	// saw without re-scanning the log.
	seqs []int64
	// requests holds one immutable snapshot per provider request, taken at the
	// PrepareRequest boundary (after the loop appended the pending steering
	// messages). The runner pops them in order: the k-th snapshot belongs to the
	// k-th assistant message, whatever the two goroutines' relative speed.
	requests [][]int64
}

func newGuideFeed(r *Runner, lease kernel.Lease, after int64) *guideFeed {
	return &guideFeed{runner: r, lease: lease, after: after, handed: make(map[int64]bool)}
}

// poll returns at most one guide message: PI's per-turn semantics inject one
// steering message per drain point, and one-at-a-time keeps the model's view of
// the turn stable. A poll error is not fatal — the run continues on the
// transcript it has (the input will be answered by the next attempt; the
// watermark forces the re-queue).
func (f *guideFeed) poll(ctx context.Context) []agentcore.AgentMessage {
	if ctx.Err() != nil {
		// A stop/cancel request is in flight: steering must not extend the run.
		return nil
	}
	// Advisory repeat-tool reminders queued during the completed turn ride the
	// steering poll: the loop injects them after all sibling tool results and
	// before the next provider request, so the tool result stays intact.
	reminders := f.repeat.drain()
	guide, err := f.load(ctx)
	if err != nil {
		f.runner.Logger.Warn("steering poll", "session_id", f.lease.Scope.SessionID, "err", err)
		return reminders
	}
	if guide == nil {
		return reminders
	}
	f.mu.Lock()
	if f.handed[guide.seq] {
		f.mu.Unlock()
		return reminders
	}
	f.handed[guide.seq] = true
	f.seqs = append(f.seqs, guide.seq)
	f.mu.Unlock()
	// A new user message changes the context: repetition across it is not a
	// loop, so the repeat chain resets (dsh agent/pre-step semantics).
	f.repeat.reset()
	msg := agentcore.AgentMessage(agentcore.UserMessage{
		RoleField: agentcore.RoleUser,
		Content:   agentcore.ContentList{agentcore.NewTextContent(guide.text)},
	})
	return append(reminders, msg)
}

// beginRequest snapshots the hand-outs for the provider request the loop is
// about to issue. Called from the loop's PrepareRequest hook, i.e. after the
// pending steering messages were appended to the context and before the request
// leaves — the exact set that request presents.
func (f *guideFeed) beginRequest() {
	f.mu.Lock()
	defer f.mu.Unlock()
	snapshot := make([]int64, len(f.seqs))
	copy(snapshot, f.seqs)
	f.requests = append(f.requests, snapshot)
}

// takeRequestSeqs pops the snapshot of the next request. The k-th call belongs
// to the k-th assistant message: both sequences come from the loop, so the
// alignment is structural and cannot race with the loop running ahead.
func (f *guideFeed) takeRequestSeqs() []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		// Defensive: an assistant without a prepared request (a provider failure
		// before the first request) presented only the transcript inputs.
		return nil
	}
	snapshot := f.requests[0]
	f.requests = f.requests[1:]
	return snapshot
}

// handedAny reports whether this attempt injected at least one guide message.
// The loop appends those messages after the transcript it loaded, in injection
// order, while the log orders them by commit seq; a checkpoint cut may therefore
// sit at an index whose log-order seq is not the message's seq. The runner uses
// this as a fail-safe signal for checkpoint anchoring (write kept_from_seq=NULL
// and replay the full log instead of guessing).
func (f *guideFeed) handedAny() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.seqs) > 0
}

// load reads the committed events above the attempt's load watermark in
// bounded pages and returns the first deliverable guide message (if any).
//
// Guide inputs are handed out one at a time: the loop injects one steering
// message per drain point, so once the first deliverable guide input is found
// the scan stops. Events are scanned page by page; no slice of the whole tail
// is accumulated (issue #680). A guide input with attachments or a selection
// downgrades to the next attempt (the scan stops there so a later plain guide
// cannot jump ahead of it), matching the pre-streaming behaviour.
func (f *guideFeed) load(ctx context.Context) (returned *guideInput, err error) {
	var (
		after = f.after
		page  = 200
	)
	for {
		events, err := f.runner.Events.LoadEvents(ctx, f.lease.Scope, after, page)
		if err != nil {
			return nil, fmt.Errorf("steering: load events: %w", err)
		}
		if len(events) == 0 {
			return nil, nil
		}
		for _, ev := range events {
			if kernel.EventKind(ev.Kind) != kernel.KindUserMessage {
				continue
			}
			f.mu.Lock()
			alreadyHanded := f.handed[ev.Seq]
			f.mu.Unlock()
			if alreadyHanded {
				continue
			}
			var payload struct {
				Text        string            `json:"text"`
				Delivery    string            `json:"delivery"`
				Attachments []json.RawMessage `json:"attachments"`
				Selection   json.RawMessage   `json:"selection"`
			}
			if err := json.Unmarshal(ev.Payload, &payload); err != nil {
				continue
			}
			if payload.Delivery != kernel.DeliveryGuide {
				continue
			}
			if len(payload.Attachments) > 0 {
				// Downgrade: an input with attachments belongs to the queue path
				// (the attachment pipeline runs at a run boundary, not mid-turn).
				// Leaving it untouched means the next attempt presents it.
				continue
			}
			if len(bytes.TrimSpace(payload.Selection)) > 0 && !bytes.Equal(bytes.TrimSpace(payload.Selection), []byte("null")) {
				// Downgrade: a selection names the model its answer must come from,
				// and the attempt's execution identity is fixed at load. Injecting it
				// mid-turn would answer it with the running model while the log says
				// it asked for another one. It waits for the next attempt, which
				// resolves what it carries — and the scan stops here so a later plain
				// guide cannot jump ahead of it (the answer order follows the
				// submission order).
				return nil, nil
			}
			return &guideInput{seq: ev.Seq, text: payload.Text}, nil
		}
		after = events[len(events)-1].Seq
		if len(events) < page {
			return nil, nil
		}
	}
}

// guideInput is one deliverable guide message selected from the ledger.
type guideInput struct {
	seq  int64
	text string
}

// mergeInputSeqs unions the attempt's transcript inputs with the guide seqs it
// consumed, ascending and deduplicated, so the assistant message records one
// consumption fact rather than two.
func mergeInputSeqs(base, extra []int64) []int64 {
	if len(extra) == 0 {
		return base
	}
	seen := make(map[int64]bool, len(base)+len(extra))
	out := make([]int64, 0, len(base)+len(extra))
	for _, seq := range append(append([]int64{}, base...), extra...) {
		if seen[seq] {
			continue
		}
		seen[seq] = true
		out = append(out, seq)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
