package kernel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// kindSpec is the kernel's contract for one event kind.
type kindSpec struct {
	// class is the default commit category: owner-scoped kinds carry the fence,
	// edge-scoped kinds are client input, external-scoped kinds are the
	// gateway's compatibility log, and system-scoped kinds are harness-driven
	// facts with no lease.
	class CommitClass
	// key is the idempotency space the kind carries ("" = none).
	key KeyKind
	// system marks an owner-scoped kind that may also be committed through the
	// system lane without a lease: task events for the initial card, and
	// fs.capture for a harness-owned background job that outlives the run
	// attempt that started it (payload carries jobId). It is irrelevant for pure
	// ClassSystem kinds, which always require that lane.
	system bool
}

// kindRegistry is the registered event kinds. A kind absent here cannot enter
// the log. The string values are pinned against internal/store by a test, and
// the edge whitelist (EdgeKinds) is exactly the ClassEdge entries — an edge
// endpoint must accept nothing else.
//
// run.started / run.failed are *reserved*: the vocabulary and their fences are
// implemented, but no runtime emits them today (the run row already records
// start/attempts/outcome, and emitting them would change the client-visible
// event stream, which the R1 parity gate pins). Do not treat their presence
// here as "the loop emits lifecycle events".
//
// run.finished is different: the worker DOES emit it once per settled attempt
// (the attempt-level summary), because a client needs turns/tokens/stop reason
// without reconstructing them from the transcript. It is bookkeeping, not a
// message: the transcript decoder skips it. Each attempt carries its own run id
// in the "run:" namespace, so a retried attempt is a new fact while a commit
// retry of the same attempt dedupes.
var kindRegistry = map[EventKind]kindSpec{
	KindUserMessage:        {class: ClassEdge, key: KeyRequest},
	KindAssistantMessage:   {class: ClassOwner, key: KeyGeneration},
	KindToolStarted:        {class: ClassOwner, key: KeyToolStarted},
	KindToolResult:         {class: ClassOwner, key: KeyToolCall},
	KindCompaction:         {class: ClassOwner},
	KindRunStarted:         {class: ClassOwner},
	KindRunFailed:          {class: ClassOwner},
	KindRunFinished:        {class: ClassOwner, key: KeyRun},
	KindRunCancelRequested: {class: ClassSystem},
	KindRunCanceled:        {class: ClassSystem},
	KindRunAdmissionFailed: {class: ClassSystem},
	KindExternalEvent:      {class: ClassExternal, key: KeyRequest},

	// Team/A2A edges (jixoai/keel#525): the team start seam and the sub-agent
	// runner commit them on the system lane. They are parent-side bookkeeping
	// and may be written while another run owns the session.
	KindTeamStarted:   {class: ClassSystem, key: KeyTeamStart},
	KindAgentDispatch: {class: ClassSystem, key: KeyAgentDispatch},
	KindAgentMessage:  {class: ClassSystem, key: KeyAgentMessage},

	// Task cards are owner-scoped during a run; the initial card is created
	// before any run exists and therefore may use the system lane.
	KindTaskCreated:  {class: ClassOwner, key: KeyTask, system: true},
	KindTaskUpdated:  {class: ClassOwner, key: KeyTask, system: true},
	KindTaskAttached: {class: ClassOwner, key: KeyTask, system: true},
	KindTaskDetached: {class: ClassOwner, key: KeyTask, system: true},
	KindTaskClosed:   {class: ClassOwner, key: KeyTask, system: true},
	KindTaskNote:     {class: ClassOwner, key: KeyTask, system: true},

	// fs.capture is dual-lane like the task kinds. A run's per-tool-call
	// settlement is owner-scoped and carries the run fence; a harness-owned
	// background job outlives the run attempt that started it, so its settlement
	// is a system fact (System: true, payload jobId) and must not present a
	// fabricated owner token.
	KindFSWrite:         {class: ClassOwner, key: KeyFSWrite},
	KindFSCapture:       {class: ClassOwner, key: KeyFSCapture, system: true},
	KindFSCaptureFailed: {class: ClassSystem, key: KeyFSCaptureFailed},

	KindConfigRotated: {class: ClassSystem, key: KeyConfig},

	KindPlacementJoined: {class: ClassSystem, key: KeyPlacement},
	KindPlacementLeft:   {class: ClassSystem, key: KeyPlacement},

	KindSupervisionEscalated: {class: ClassSystem, key: KeySupervision},
	KindGuardrailTripped:     {class: ClassSystem, key: KeyGuardrail},
	KindResumeAttempt:        {class: ClassSystem, key: KeyResume},

	KindNotificationAck:      {class: ClassSystem, key: KeyNotificationAck},
	KindNotificationPushSent: {class: ClassSystem, key: KeyNotificationPush},

	// Pending-input facts (change keel-message-cards). They are server-side
	// bookkeeping the product edge commits after it has decided the mutation
	// against the ledger (a consumed input is refused there): no client writes
	// them through the generic event edge, and they carry no run fence because
	// editing a queued card is legal while a run executes.
	//
	// They carry NO idempotency key on purpose: the natural key would be the
	// card's requestId, which is exactly the user.message's "req:" namespace —
	// a kernel-lane commit would collide with the submission's dedupe row. The
	// mutation's idempotency is the store's (a patch that changes nothing appends
	// nothing), and the fold is order-insensitive, so a repeated fact is harmless.
	KindInputEdit:     {class: ClassSystem},
	KindInputWithdraw: {class: ClassSystem},

	// Freeze/unfreeze are metadata facts written by the product edge, not by
	// the model's run. They stay off the transcript and never wake a run.
	KindSessionFrozen:   {class: ClassSystem},
	KindSessionUnfrozen: {class: ClassSystem},
}

// RegisteredKind reports whether the kind may be committed.
func RegisteredKind(kind EventKind) bool {
	_, ok := kindRegistry[kind]
	return ok
}

// KindClass reports the commit class of a registered kind.
func KindClass(kind EventKind) (CommitClass, bool) {
	spec, ok := kindRegistry[kind]
	if !ok {
		return "", false
	}
	return spec.class, true
}

// EdgeKinds returns the client-writable whitelist: exactly the kinds an edge
// endpoint may accept from a client. Everything else is 400 there, and the
// kernel rejects it without a fence anyway.
func EdgeKinds() []EventKind {
	var out []EventKind
	for _, kind := range Kinds() {
		if kindRegistry[kind].class == ClassEdge {
			out = append(out, kind)
		}
	}
	return out
}

// Kinds returns the registered kinds in stable order.
func Kinds() []EventKind {
	return []EventKind{
		KindUserMessage,
		KindAssistantMessage,
		KindToolStarted,
		KindToolResult,
		KindCompaction,
		KindRunStarted,
		KindRunFailed,
		KindRunFinished,
		KindRunCancelRequested,
		KindRunCanceled,
		KindRunAdmissionFailed,
		KindExternalEvent,
		KindTeamStarted,
		KindAgentDispatch,
		KindAgentMessage,
		KindTaskCreated,
		KindTaskUpdated,
		KindTaskAttached,
		KindTaskDetached,
		KindTaskClosed,
		KindTaskNote,
		KindFSWrite,
		KindFSCapture,
		KindFSCaptureFailed,
		KindConfigRotated,
		KindPlacementJoined,
		KindPlacementLeft,
		KindSupervisionEscalated,
		KindGuardrailTripped,
		KindResumeAttempt,
		KindNotificationAck,
		KindNotificationPushSent,
		KindInputEdit,
		KindInputWithdraw,
		KindSessionFrozen,
		KindSessionUnfrozen,
	}
}

// keyOrder is the stable order used for validation and diagnostics.
var keyOrder = []KeyKind{
	KeyRequest,
	KeyGeneration,
	KeyToolCall,
	KeyToolStarted,
	KeyTask,
	KeyFSWrite,
	KeyFSCapture,
	KeyFSCaptureFailed,
	KeyConfig,
	KeyPlacement,
	KeySupervision,
	KeyGuardrail,
	KeyResume,
	KeyNotificationAck,
	KeyNotificationPush,
	KeyRun,
	KeyTeamStart,
	KeyAgentDispatch,
	KeyAgentMessage,
}

// keyValues collects every idempotency key the request supplies. A kind takes
// exactly one; an extra key is a caller bug, not a second dedupe dimension.
func keyValues(req CommitRequest) map[KeyKind]string {
	return map[KeyKind]string{
		KeyRequest:          req.RequestID,
		KeyGeneration:       req.GenerationID,
		KeyToolCall:         req.ToolCallID,
		KeyTask:             req.TaskEventKey,
		KeyFSWrite:          req.FSWriteKey,
		KeyFSCapture:        req.FSCaptureKey,
		KeyFSCaptureFailed:  req.FSCaptureFailedKey,
		KeyConfig:           req.ConfigKey,
		KeyPlacement:        req.PlacementKey,
		KeySupervision:      req.SupervisionKey,
		KeyGuardrail:        req.GuardrailKey,
		KeyResume:           req.ResumeKey,
		KeyNotificationAck:  req.NotificationAckKey,
		KeyNotificationPush: req.NotificationPushKey,
		KeyRun:              req.RunID,
		KeyToolStarted:      req.ToolStartedID,
		KeyTeamStart:        req.TeamStartKey,
		KeyAgentDispatch:    req.AgentDispatchKey,
		KeyAgentMessage:     req.AgentMessageKey,
	}
}

// keyFor validates the idempotency key shape of a request against its kind.
func (s kindSpec) keyFor(req CommitRequest) (KeyRef, error) {
	values := keyValues(req)
	present := make(map[KeyKind]string, 1)
	for _, kind := range keyOrder {
		if values[kind] != "" {
			present[kind] = values[kind]
		}
	}
	if s.key == "" {
		if len(present) > 0 {
			return KeyRef{}, fmt.Errorf("kind %q carries no idempotency key, got %s", req.Kind, keyList(present))
		}
		return KeyRef{}, nil
	}
	if len(present) != 1 {
		if len(present) == 0 {
			return KeyRef{}, fmt.Errorf("kind %q requires a %s", req.Kind, s.key)
		}
		return KeyRef{}, fmt.Errorf("kind %q takes exactly one idempotency key (%s), got %s", req.Kind, s.key, keyList(present))
	}
	if _, ok := present[s.key]; !ok {
		return KeyRef{}, fmt.Errorf("kind %q takes %s, got %s", req.Kind, s.key, keyList(present))
	}
	return KeyRef{Kind: s.key, Value: present[s.key]}, nil
}

func keyList(present map[KeyKind]string) string {
	out := ""
	for _, k := range keyOrder {
		if _, ok := present[k]; !ok {
			continue
		}
		if out != "" {
			out += ", "
		}
		out += string(k)
	}
	return out
}

// contentBlock is the minimal shape the kernel reads out of a message payload:
// only the fields the pairing contract depends on.
type contentBlock struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// toolCallBlocks decodes the toolCall blocks of an assistant payload. A payload
// that is not a message document is a defect the kernel refuses to store.
func toolCallBlocks(payload json.RawMessage) ([]contentBlock, error) {
	if len(payload) == 0 {
		return nil, errors.New("payload is empty")
	}
	var msg struct {
		Content []contentBlock `json:"content"`
	}
	if err := json.Unmarshal(payload, &msg); err != nil {
		return nil, fmt.Errorf("payload is not a message document: %w", err)
	}
	var calls []contentBlock
	for _, c := range msg.Content {
		if c.Type == "toolCall" {
			calls = append(calls, c)
		}
	}
	return calls, nil
}

// validateAssistantPayload checks the tool-call contract of an assistant
// message: every call has an id and a name, and no id is repeated inside the
// same message (a result could no longer be attached to a unique call).
func validateAssistantPayload(payload json.RawMessage) error {
	calls, err := toolCallBlocks(payload)
	if err != nil {
		return err
	}
	seen := make(map[string]bool, len(calls))
	for _, c := range calls {
		if c.ID == "" {
			return errors.New("assistant tool call without an id cannot be paired with a result")
		}
		if c.Name == "" {
			return fmt.Errorf("assistant tool call %q has no name", c.ID)
		}
		if seen[c.ID] {
			return fmt.Errorf("%w: %q", ErrDuplicateToolCall, c.ID)
		}
		seen[c.ID] = true
	}
	return nil
}

// validateToolResultPayload reads the tool.result contract: the payload must
// carry the same toolCallId as the request, and the tool name it reports is
// used to detect a result hung on the wrong call.
// validateToolStartedPayload pins the minimal shape of the durable start fact:
// the correlation key must match the request and name the tool. Optional
// provenance (server/tool/app) is not validated here; it is bounded data the
// client renders.
func validateToolStartedPayload(req CommitRequest) error {
	if len(req.Payload) == 0 {
		return errors.New("payload is empty")
	}
	var p struct {
		ToolCallID string `json:"toolCallId"`
		ToolName   string `json:"toolName"`
	}
	if err := json.Unmarshal(req.Payload, &p); err != nil {
		return fmt.Errorf("payload is not a tool start document: %w", err)
	}
	if p.ToolCallID == "" {
		return errors.New("payload carries no toolCallId")
	}
	if p.ToolCallID != req.ToolStartedID {
		return fmt.Errorf("payload toolCallId %q does not match request toolCallId %q", p.ToolCallID, req.ToolStartedID)
	}
	if p.ToolName == "" {
		return errors.New("payload carries no toolName")
	}
	return nil
}

func validateToolResultPayload(req CommitRequest) (ToolCallRef, error) {
	if len(req.Payload) == 0 {
		return ToolCallRef{}, errors.New("payload is empty")
	}
	var p struct {
		ToolCallID string `json:"toolCallId"`
		ToolName   string `json:"toolName"`
	}
	if err := json.Unmarshal(req.Payload, &p); err != nil {
		return ToolCallRef{}, fmt.Errorf("payload is not a tool result document: %w", err)
	}
	if p.ToolCallID == "" {
		return ToolCallRef{}, errors.New("payload carries no toolCallId")
	}
	if p.ToolCallID != req.ToolCallID {
		return ToolCallRef{}, fmt.Errorf("payload toolCallId %q does not match request toolCallId %q", p.ToolCallID, req.ToolCallID)
	}
	return ToolCallRef{ToolCallID: p.ToolCallID, ToolName: p.ToolName}, nil
}

// findToolCall locates the committed assistant tool call with this id. The
// implementation is the store's (indexed lookup in PostgreSQL, bounded reverse
// scan in MemStore); see SessionTxn.FindToolCall for the cost contract.
func findToolCall(ctx context.Context, txn SessionTxn, callID string) (ToolCallRef, bool, error) {
	return txn.FindToolCall(ctx, callID)
}

// finishStatus mirrors store.FinishRun's outcome policy: a failed run goes back
// to pending unless the attempt budget is spent; a successful run goes back to
// pending when newer input arrived while it ran, otherwise it is done.
func finishStatus(runErr error, attempts, maxAttempts int, moreInput, cancelled bool) string {
	switch {
	case cancelled:
		// A cancelled attempt is terminal: the operator asked for it to stop, so
		// re-queueing the same input would make the cancel a no-op. The input
		// remains unanswered in the log and the next run (started by later
		// input) answers it.
		return RunStatusFailed
	case runErr != nil:
		if maxAttempts > 0 && attempts >= maxAttempts {
			return RunStatusFailed
		}
		return RunStatusPending
	case moreInput:
		return RunStatusPending
	default:
		return RunStatusDone
	}
}

// Delivery values of user.message.payload.delivery. They are the durable
// contract between the edge (which writes the intent) and the loop (which
// consumes it): queue input waits for the next run, guide input is injected
// into the running turn at a tool boundary. The names follow PI's
// followUp/steer and zcode's queue/guide wording.
const (
	DeliveryQueue = "queue"
	DeliveryGuide = "guide"
)

// Summary status values of a run.finished payload: the attempt-level outcome.
// "cancelled" is a deliberate stop, distinct from a failure.
const (
	RunSummaryDone      = "done"
	RunSummaryFailed    = "failed"
	RunSummaryCancelled = "cancelled"
)

// validateUserMessagePayload pins the shape the transcript rebuild depends on.
// user.message is the only kind a client can write; a payload the runner cannot
// decode would poison the session permanently, because the event is already in
// the log and every later rebuild of the transcript fails the same way. Unknown
// fields stay allowed so the edge can carry metadata without a kernel change.
func validateUserMessagePayload(raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(raw, &payload); err != nil {
		return errors.New("user.message payload must be a JSON object")
	}
	// A field that is present must have the declared type: null is not a
	// string, and "close enough" shapes are how a session gets poisoned.
	if v, ok := payload["text"]; ok && !isJSONString(v) {
		return errors.New(`user.message payload "text" must be a string`)
	}
	if v, ok := payload["requestId"]; ok && !isJSONString(v) {
		return errors.New(`user.message payload "requestId" must be a string`)
	}
	// delivery selects how the loop consumes this input (PI steer/followUp,
	// zcode guide/queue). It is persisted in the payload because a successor
	// process must see the intent from the log alone. An absent field means
	// "queue" (the pre-existing behaviour), so old clients and old dumps keep
	// working.
	if v, ok := payload["delivery"]; ok {
		var delivery string
		if !isJSONString(v) || json.Unmarshal(v, &delivery) != nil {
			return errors.New(`user.message payload "delivery" must be a string`)
		}
		if delivery != DeliveryQueue && delivery != DeliveryGuide {
			return fmt.Errorf(`user.message payload "delivery" must be "queue" or "guide", got %q`, delivery)
		}
	}
	// selection names the provider/model this input asks its answer from. The
	// kernel persists the fact without interpreting it (the product layer owns
	// the vocabulary), but it must be an object: a half-typed value would be
	// replayed to every successor exactly as it was written.
	if v, ok := payload["selection"]; ok {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(v, &obj); err != nil || obj == nil {
			return errors.New(`user.message payload "selection" must be a JSON object`)
		}
	}
	// retryOf names the earlier user input this input re-asks (the retry
	// endpoint's ledger mark). It is shape-checked only, like selection: the
	// kernel stores the fact, and a successor reads "this asks again what seq N
	// asked" from the log alone.
	if v, ok := payload["retryOf"]; ok && !isJSONCount(v) {
		return errors.New(`user.message payload "retryOf" must be a non-negative integer`)
	}
	return nil
}

// maxRunSnapshotHashLen bounds the digest strings a run.finished snapshot may
// carry. A hash is a fixed-size digest (a sha256 label is 71 bytes); anything
// larger is not a hash and would only inflate the ledger.
const maxRunSnapshotHashLen = 128

// validateRunFinishedPayload pins the shape of the attempt summary. The event is
// the durable answer to "what did this attempt do?" — the run row only carries
// the session-level status — so the status must be one of the three terminal
// attempt outcomes and the counters must be numbers when present. Unknown
// fields stay allowed: a newer worker may add a metric without a kernel change.
func validateRunFinishedPayload(raw json.RawMessage) error {
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(raw, &payload); err != nil || payload == nil {
		return errors.New("run.finished payload must be a JSON object")
	}
	status, ok := payload["status"]
	if !ok {
		return errors.New(`run.finished payload requires a "status"`)
	}
	if !isJSONString(status) {
		return errors.New(`run.finished payload "status" must be a string`)
	}
	var s string
	_ = json.Unmarshal(status, &s)
	switch s {
	case RunSummaryDone, RunSummaryFailed, RunSummaryCancelled:
	default:
		return fmt.Errorf(`run.finished payload "status" must be %q, %q or %q, got %q`,
			RunSummaryDone, RunSummaryFailed, RunSummaryCancelled, s)
	}
	for _, field := range []string{"turns", "durationMs"} {
		if v, ok := payload[field]; ok && !isJSONCount(v) {
			return fmt.Errorf(`run.finished payload %q must be a non-negative integer`, field)
		}
	}
	if v, ok := payload["stopReason"]; ok && !isJSONString(v) {
		return errors.New(`run.finished payload "stopReason" must be a string`)
	}
	if v, ok := payload["error"]; ok && !isJSONString(v) {
		return errors.New(`run.finished payload "error" must be a string`)
	}
	// provider, model and reasoningLevel are the execution identity the attempt
	// resolved to. The kernel checks their shape only: which providers/models
	// exist and which levels they declare is product configuration, not kernel
	// vocabulary.
	for _, field := range []string{"provider", "model", "reasoningLevel", "configHashBefore", "configHashAfter"} {
		if v, ok := payload[field]; ok && !isJSONString(v) {
			return fmt.Errorf(`run.finished payload %q must be a string`, field)
		}
	}
	// The run snapshot's digest fields are bounded: they answer "which config /
	// tool manifest did this run see", not free-form metadata.
	for _, field := range []string{"configHashBefore", "configHashAfter", "toolManifestHash"} {
		v, ok := payload[field]
		if !ok {
			continue
		}
		var hash string
		if !isJSONString(v) || json.Unmarshal(v, &hash) != nil {
			return fmt.Errorf(`run.finished payload %q must be a string`, field)
		}
		if hash == "" {
			return fmt.Errorf(`run.finished payload %q must not be empty`, field)
		}
		if len(hash) > maxRunSnapshotHashLen {
			return fmt.Errorf(`run.finished payload %q exceeds %d bytes`, field, maxRunSnapshotHashLen)
		}
	}
	// anchorEventSeq pins where this attempt's configuration snapshot starts: a
	// non-negative event sequence (zero means the log was empty).
	if v, ok := payload["anchorEventSeq"]; ok && !isJSONCount(v) {
		return errors.New(`run.finished payload "anchorEventSeq" must be a non-negative integer`)
	}
	// The execution binding the attempt froze (change keel-agent-team-v1): the
	// Agent/AgentTeam identity, the team's revision and content hash, and the
	// system-prompt digest. Shape-checked only, like provider/model: the
	// vocabulary belongs to the product layer.
	for _, field := range []string{"agentId", "teamId", "teamHash", "promptHash"} {
		if v, ok := payload[field]; ok && !isJSONString(v) {
			return fmt.Errorf(`run.finished payload %q must be a string`, field)
		}
	}
	if v, ok := payload["teamRevision"]; ok && !isJSONCount(v) {
		return errors.New(`run.finished payload "teamRevision" must be a non-negative integer`)
	}
	for _, field := range []string{"tokens", "context"} {
		v, ok := payload[field]
		if !ok {
			continue
		}
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(v, &obj); err != nil || obj == nil {
			return fmt.Errorf(`run.finished payload %q must be a JSON object`, field)
		}
		for name, value := range obj {
			if !isJSONCount(value) {
				return fmt.Errorf(`run.finished payload %q field %q must be a non-negative integer`, field, name)
			}
		}
	}
	if v, ok := payload["toolTimings"]; ok {
		if isJSONNull(v) {
			return errors.New(`run.finished payload "toolTimings" must be an array of objects, not null`)
		}
		var entries []map[string]json.RawMessage
		if err := json.Unmarshal(v, &entries); err != nil {
			return errors.New(`run.finished payload "toolTimings" must be an array of objects`)
		}
		for _, entry := range entries {
			if entry == nil {
				return errors.New(`run.finished payload "toolTimings" entries must be objects`)
			}
			if name, ok := entry["tool"]; ok && !isJSONString(name) {
				return errors.New(`run.finished payload toolTimings "tool" must be a string`)
			}
			if d, ok := entry["durationMs"]; ok && !isJSONCount(d) {
				return errors.New(`run.finished payload toolTimings "durationMs" must be a non-negative integer`)
			}
			if e, ok := entry["isError"]; ok && !isJSONBool(e) {
				return errors.New(`run.finished payload toolTimings "isError" must be a boolean`)
			}
		}
	}
	return nil
}

// isJSONCount reports whether raw is a non-negative JSON integer (null and
// floats are not counters).
func isJSONCount(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return false
	}
	var n int64
	return json.Unmarshal(trimmed, &n) == nil && n >= 0
}

func isJSONBool(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return bytes.Equal(trimmed, []byte("true")) || bytes.Equal(trimmed, []byte("false"))
}

func isJSONString(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	// json.Unmarshal accepts JSON null into a string without error, so the
	// literal has to be rejected explicitly.
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return false
	}
	var s string
	return json.Unmarshal(trimmed, &s) == nil
}

// isJSONNull reports whether raw is the JSON literal null.
func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

// validateExternalEventPayload pins the provenance marks of an external.event:
// the payload must be a JSON object naming the backend and the backend's own
// opaque session ref. Without those marks the log could not tell the record
// apart from a native message, which is exactly what the compatibility
// boundary forbids (external-gateway spec: 兼容模式标记).
func validateExternalEventPayload(raw json.RawMessage) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return errors.New("external.event payload is required")
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(raw, &payload); err != nil || payload == nil {
		return errors.New("external.event payload must be a JSON object")
	}
	requireString := func(field string) error {
		value, ok := payload[field]
		if !ok || !isJSONString(value) {
			return fmt.Errorf(`external.event payload %q must be a non-empty string`, field)
		}
		var s string
		if err := json.Unmarshal(value, &s); err != nil || strings.TrimSpace(s) == "" {
			return fmt.Errorf(`external.event payload %q must be a non-empty string`, field)
		}
		return nil
	}
	if err := requireString("backend"); err != nil {
		return err
	}
	if err := requireString("externalRef"); err != nil {
		return err
	}
	if value, ok := payload["stateOwner"]; ok && !isJSONNull(value) {
		var owner string
		if err := json.Unmarshal(value, &owner); err != nil || owner != StateOwnerExternal {
			return fmt.Errorf(`external.event payload "stateOwner" must be %q`, StateOwnerExternal)
		}
	}
	if value, ok := payload["seq"]; ok && !isJSONNull(value) {
		var seq int64
		if err := json.Unmarshal(value, &seq); err != nil || seq < 0 {
			return errors.New(`external.event payload "seq" must be a non-negative integer`)
		}
	}
	return nil
}

// validateSystemCapturePayload enforces the system-lane capture attribution:
// a background job's fs.capture MUST carry a non-empty jobId so the fact stays
// traceable after the run lease is gone (layerfs spec, "capture 默认实时、按批
// 结算"). The document stays open; only the jobId member is required and
// type-checked, so the existing sessionId/baseSeq/count/treeHash fields are not
// constrained here.
func validateSystemCapturePayload(payload json.RawMessage) error {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(payload, &doc); err != nil {
		return fmt.Errorf("system-lane fs.capture payload is not a JSON object: %w", err)
	}
	raw, ok := doc["jobId"]
	if !ok {
		return errors.New("system-lane fs.capture payload is missing jobId")
	}
	var jobID string
	if err := json.Unmarshal(raw, &jobID); err != nil {
		return errors.New("system-lane fs.capture payload jobId is not a string")
	}
	if strings.TrimSpace(jobID) == "" {
		return errors.New("system-lane fs.capture payload jobId is empty")
	}
	return nil
}

// samePayload compares two JSON payloads by content, not by formatting: the
// same request retried with re-ordered keys or different whitespace is still
// the same request. The top-level "timestamp" field is commit metadata, not
// content: a retried commit is stamped at its own commit time, so comparing
// it would turn every replay into a key conflict. The first committed
// timestamp stays on the event.
func samePayload(a, b json.RawMessage) bool {
	ca, errA := canonicalPayloadContent(a)
	cb, errB := canonicalPayloadContent(b)
	if errA != nil || errB != nil {
		// A payload that cannot be canonicalized (should not happen: the
		// kernel validated it) falls back to a byte comparison.
		return string(a) == string(b)
	}
	return ca == cb
}

// canonicalPayloadContent is canonicalJSON with the commit-clock metadata
// removed from the top level. Only a top-level object field is stripped: a
// content message's own nested fields stay part of the compared content.
func canonicalPayloadContent(raw json.RawMessage) (string, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", err
	}
	if obj, ok := v.(map[string]any); ok {
		delete(obj, "timestamp")
	}
	out, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func canonicalJSON(raw json.RawMessage) (string, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", err
	}
	out, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(out), nil
}
