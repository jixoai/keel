// Advisory repeat-tool-call detector (issue #600).
//
// Modeled on dsh's repeat-tool-reminder: it watches consecutive model-direct
// tool calls with the same tool name and canonically identical arguments and,
// at configured thresholds, queues a reminder that the loop injects as a
// synthetic user-role message after the repeated call's result. It never
// blocks or rewrites a call; each reminder also commits a `guardrail.tripped`
// advisory fact (outcome "advisory", source "repeat-tool-reminder") so the
// nudge is durable and attributable without a new kernel event kind. Chains
// live in memory for one attempt (a resumed session starts fresh).
package agent

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/supervisor"
)

// Reminder texts copied from dsh's repeat-tool-reminder (behaviour contract).
const (
	repeatToolGentleReminder = "You are repeating the exact same tool call with identical arguments. " +
		"Carefully analyze the previous result before calling again: if the task is " +
		"not complete, try a different approach or different arguments instead of " +
		"repeating the call."
	repeatToolSource = "repeat-tool-reminder"
)

func repeatToolDetailedReminder(toolName string, count int, canonicalArguments string) string {
	return "Repeated tool call detected:\n" +
		fmt.Sprintf("- tool: %s\n", toolName) +
		fmt.Sprintf("- consecutive_calls: %d\n", count) +
		fmt.Sprintf("- arguments: %s\n", canonicalArguments) +
		"The repeated calls are not making progress. Do not call this tool with " +
		"these exact arguments again. Inspect the latest result and choose a " +
		"different action, different arguments, or finish the task if enough " +
		"evidence has been gathered."
}

// repeatToolDetector is one attempt's chain and reminder queue.
type repeatToolDetector struct {
	guard *runGuard

	thresholds   []int
	thresholdSet map[int]bool
	include      []*regexp.Regexp
	exclude      []*regexp.Regexp
	restartAfter []*regexp.Regexp
	previewChars int

	mu        sync.Mutex
	lastKey   string
	count     int
	pending   []agentcore.AgentMessage
	reminders int
}

// newRepeatToolDetector builds the attempt's detector from the captured policy.
// nil when the feature is off. Invalid values fail loud (the policy was already
// validated by newRunGuard; this repeats the validation so a direct caller
// cannot bypass it).
func newRepeatToolDetector(policy supervisor.GuardrailPolicy, guard *runGuard) (*repeatToolDetector, error) {
	if !policy.RepeatToolReminder {
		return nil, nil
	}
	if err := supervisor.ValidateRepeatToolPolicy(policy); err != nil {
		return nil, fmt.Errorf("agent: repeat-tool detector: %w", err)
	}
	thresholds := policy.RepeatToolThresholds
	if thresholds == nil {
		thresholds = supervisor.DefaultRepeatToolThresholds()
	}
	thresholds = append([]int(nil), thresholds...)
	sort.Ints(thresholds)
	thresholdSet := make(map[int]bool, len(thresholds))
	for _, value := range thresholds {
		thresholdSet[value] = true
	}
	preview := supervisor.DefaultRepeatToolArgumentsPreviewChars
	if policy.RepeatToolArgumentsPreviewChars != nil {
		preview = *policy.RepeatToolArgumentsPreviewChars
	}
	compile := func(patterns []string) ([]*regexp.Regexp, error) {
		out := make([]*regexp.Regexp, 0, len(patterns))
		for _, pattern := range patterns {
			re, err := wildcardPattern(pattern)
			if err != nil {
				return nil, err
			}
			out = append(out, re)
		}
		return out, nil
	}
	include, err := compile(policy.RepeatToolInclude)
	if err != nil {
		return nil, fmt.Errorf("agent: repeat-tool include: %w", err)
	}
	exclude, err := compile(policy.RepeatToolExclude)
	if err != nil {
		return nil, fmt.Errorf("agent: repeat-tool exclude: %w", err)
	}
	restart, err := compile(policy.RepeatToolRestartAfter)
	if err != nil {
		return nil, fmt.Errorf("agent: repeat-tool restartCountAfter: %w", err)
	}
	return &repeatToolDetector{
		guard:        guard,
		thresholds:   thresholds,
		thresholdSet: thresholdSet,
		include:      include,
		exclude:      exclude,
		restartAfter: restart,
		previewChars: preview,
	}, nil
}

// wildcardPattern compiles one `*`-wildcard pattern to an anchored regexp;
// every other regexp metacharacter is matched literally.
func wildcardPattern(pattern string) (*regexp.Regexp, error) {
	escaped := regexp.QuoteMeta(pattern)
	escaped = strings.ReplaceAll(escaped, `\*`, `.*`)
	return regexp.Compile("^" + escaped + "$")
}

func anyPattern(patterns []*regexp.Regexp, name string) bool {
	for _, pattern := range patterns {
		if pattern.MatchString(name) {
			return true
		}
	}
	return false
}

// tracked reports whether a tool participates in the chain (untracked calls
// are transparent: they neither count nor reset).
func (d *repeatToolDetector) tracked(toolName string) bool {
	if len(d.include) > 0 && !anyPattern(d.include, toolName) {
		return false
	}
	return !anyPattern(d.exclude, toolName)
}

// observe advances the chain for one finalized model-direct call and returns
// the reminder queued at a configured threshold (if any). Called from the tool
// executor's finalize step, so denied/unknown/failed calls are counted too.
func (d *repeatToolDetector) observe(call agentcore.AgentToolCall, isError bool) {
	if d == nil {
		return
	}
	d.mu.Lock()
	// restartCountAfter is checked before include/exclude: a SUCCESSFUL wait or
	// job read clears the chain without counting; a failed call goes through the
	// normal chain.
	if !isError && anyPattern(d.restartAfter, call.Name) {
		d.lastKey = ""
		d.count = 0
		d.mu.Unlock()
		return
	}
	if !d.tracked(call.Name) {
		d.mu.Unlock()
		return
	}
	canonical := canonicalToolArguments(call.Arguments)
	key := call.Name + "\x00" + canonical
	if d.lastKey == key {
		d.count++
	} else {
		d.lastKey = key
		d.count = 1
	}
	count := d.count
	if !d.thresholdSet[count] {
		d.mu.Unlock()
		return
	}
	tier := "detailed"
	text := repeatToolDetailedReminder(call.Name, count, previewArguments(canonical, d.previewChars))
	if count == d.thresholds[0] {
		tier = "gentle"
		text = repeatToolGentleReminder
	}
	d.pending = append(d.pending, agentcore.UserMessage{
		RoleField: agentcore.RoleUser,
		Content:   agentcore.ContentList{agentcore.NewTextContent(text)},
		Timestamp: time.Now().UnixMilli(),
	})
	d.reminders++
	keyTail := fmt.Sprintf("repeat:%d", d.reminders)
	d.mu.Unlock()

	// Durable audit fact. A failed commit is logged by the guard and never
	// stops the reminder: the detector is advisory.
	if d.guard != nil {
		sum := sha256.Sum256([]byte(canonical))
		fields := map[string]any{
			"tool":             call.Name,
			"toolCallId":       call.ID,
			"count":            count,
			"threshold":        count,
			"tier":             tier,
			"argumentsSha256":  hex.EncodeToString(sum[:]),
			"argumentsPreview": previewArguments(canonical, d.previewChars),
			"source":           repeatToolSource,
		}
		detail := fmt.Sprintf("tool %q was called with identical arguments %d times in a row (advisory reminder)", call.Name, count)
		d.guard.tripWithKey(GuardrailRepeatToolCall, "advisory", detail, fields, keyTail)
	}
}

// drain returns the reminders queued since the last drain, in order.
func (d *repeatToolDetector) drain() []agentcore.AgentMessage {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.pending) == 0 {
		return nil
	}
	out := append([]agentcore.AgentMessage(nil), d.pending...)
	d.pending = nil
	return out
}

// reset clears the chain (a new user message makes repetition across it not a
// loop). Queued reminders are kept: they belong to the completed turn.
func (d *repeatToolDetector) reset() {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.lastKey = ""
	d.count = 0
	d.mu.Unlock()
}

// previewArguments head-truncates canonical arguments for the detailed
// reminder, marking how many characters were omitted (dsh suffix contract).
// The chain key always uses the full canonical string.
func previewArguments(canonical string, cap int) string {
	runes := []rune(canonical)
	if len(runes) <= cap {
		return canonical
	}
	return string(runes[:cap]) + fmt.Sprintf("… (+%d more chars)", len(runes)-cap)
}

// canonicalToolArguments is the identity half of the chain key: JSON's value
// domain normalized by a deep key sort then a compact JSON encode (dsh's
// deep key-sort + JSON.stringify). Malformed argument JSON falls back to its
// raw string (the model streamed invalid JSON; there is nothing to sort).
func canonicalToolArguments(raw json.RawMessage) string {
	value, ok := parseJSONValue(raw)
	if !ok {
		return string(raw)
	}
	normalized := normalizeJSONValue(value)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(normalized); err != nil {
		return string(raw)
	}
	return strings.TrimRight(buf.String(), "\n")
}

// parseJSONValue decodes exactly one JSON value preserving number literals.
func parseJSONValue(raw json.RawMessage) (any, bool) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, false
	}
	// Reject trailing non-whitespace tokens, mirroring JSON.parse's whole-input
	// contract.
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, false
	}
	return value, true
}

// normalizeJSONValue deep-sorts object keys and normalizes numbers to the
// JSON.stringify spelling (1.0 → 1, -0 → 0) so the identity is deterministic.
func normalizeJSONValue(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			out[key] = normalizeJSONValue(item)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = normalizeJSONValue(item)
		}
		return out
	case json.Number:
		return normalizeJSONNumber(v.String())
	default:
		return value
	}
}

func normalizeJSONNumber(literal string) any {
	f, err := strconv.ParseFloat(literal, 64)
	if err != nil {
		return literal
	}
	if f == 0 {
		return json.Number("0")
	}
	if f == float64(int64(f)) && f >= -9e15 && f <= 9e15 {
		return json.Number(strconv.FormatInt(int64(f), 10))
	}
	return json.Number(strconv.FormatFloat(f, 'g', -1, 64))
}

// observeRepeatTool returns the executor observation callback for a detector
// (nil when the feature is off).
func observeRepeatTool(d *repeatToolDetector) func(agentcore.AgentToolCall, bool) {
	if d == nil {
		return nil
	}
	return d.observe
}
