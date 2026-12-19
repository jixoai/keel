package store

// Event kinds. The event log is the only truth; these names are the durable
// contract between the HTTP shell, the worker, and any external consumer.
const (
	EventUserMessage      = "user.message"
	EventAssistantMessage = "assistant.message"
	EventToolStarted      = "tool.started"
	EventToolResult       = "tool.result"
	EventCompaction       = "compaction"
	EventRunStarted       = "run.started"
	EventRunFailed        = "run.failed"
	// EventRunFinished is the attempt's own account of what it did (turns,
	// tokens, tool timings, stop reason). It is committed by the worker right
	// before the attempt settles, is ignored by the transcript decoder, and
	// never enters the model context.
	EventRunFinished = "run.finished"
	// EventRunCancelRequested is written once per live-attempt stop target; key
	// stop-run:<stop_id>:<run_id>. EventRunCanceled is written once per Run at
	// terminal canceled; key run-canceled:<run_id>. EventRunAdmissionFailed is
	// the attemptless claim-admission terminal; key run-admission-failed:<run_id>.
	EventRunCancelRequested = "run.cancel_requested"
	EventRunCanceled        = "run.canceled"
	EventRunAdmissionFailed = "run.admission_failed"
	// EventExternalEvent is Keel's compatibility log of an external session:
	// a message handed to an AgentBackend or an event the backend pushed back.
	// It is written only through the kernel's external commit lane and only
	// into sessions marked state_owner=external; the native transcript decoder
	// ignores it.
	EventExternalEvent = "external.event"

	// Team/A2A edges (jixoai/keel#525): durable parent-side bookkeeping facts
	// replayed by SSE and ignored by the transcript decoder.
	EventTeamStarted   = "team.started"
	EventAgentDispatch = "agent.dispatch"
	EventAgentMessage  = "agent.message"

	// v2 contract kinds. They are bookkeeping facts: the transcript decoder
	// skips them, while SSE replays them like any other Keel-recorded event.
	EventTaskCreated  = "task.created"
	EventTaskUpdated  = "task.updated"
	EventTaskAttached = "task.attached"
	EventTaskDetached = "task.detached"
	EventTaskClosed   = "task.closed"
	EventTaskNote     = "task.note"

	EventFSWrite         = "fs.write"
	EventFSCapture       = "fs.capture"
	EventFSCaptureFailed = "fs.capture_failed"

	EventConfigRotated = "config.rotated"

	EventPlacementJoined = "placement.joined"
	EventPlacementLeft   = "placement.left"

	EventSupervisionEscalated = "supervision.escalated"
	EventGuardrailTripped     = "guardrail.tripped"
	EventResumeAttempt        = "resume.attempt"

	EventNotificationAck      = "notification.ack"
	EventNotificationPushSent = "notification.push_sent"

	// Command facts (change keel-plugin-commands). command.invoked is the
	// user-facing projection/audit line of one command call; skill.loaded is the
	// host pin a `/skill:<name>` command writes for the NEXT turn (the runner
	// projects it into the attempt's system prompt, never into user/assistant
	// messages). Both are bookkeeping: the transcript decoder ignores them.
	EventCommandInvoked = "command.invoked"
	EventSkillLoaded    = "skill.loaded"

	// Pending-input facts (change keel-message-cards). They live in the same
	// event ledger as everything else: input.edit marks a submitted input as
	// being edited (and carries the saved text/attachments/delivery),
	// input.withdraw removes it from every client's stack. No new table; the
	// projection is a fold over these rows (internal/pendinginputs).
	EventInputEdit     = "input.edit"
	EventInputWithdraw = "input.withdraw"

	// Session freeze facts (change keel-session-freeze). They are control facts:
	// SSE replays them, the transcript decoder must never render them as chat.
	EventSessionFrozen   = "session.frozen"
	EventSessionUnfrozen = "session.unfrozen"
)
