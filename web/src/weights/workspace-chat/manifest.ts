// Workspace-chat domain Weight metadata (issue #717, change keel-ui-composition).
//
// The doctrine contract (PR #720): a domain manifest exports `domainWeights:`
// WeightMeta[]. Every entry names its pure machine module (`./<name>.machine`,
// `import type` only) and maps EVERY machine state to one solid-glass
// PreviewStateId (default / hover / focus / disabled / loading / empty / error).
// The preview lane consumes this list; components are resolved separately.
import type { WeightMeta } from "../types";

export const domainWeights: WeightMeta[] = [
  {
    id: "workspace-chat.conversation",
    domain: "workspace-chat",
    title: "ChatConversation",
    states: { "loading": "loading", "empty": "empty", "ready": "default" },
    machine: "./conversation.machine",
  },
  {
    id: "workspace-chat.conversation-dock",
    domain: "workspace-chat",
    title: "ConversationDock",
    states: { "frozen": "disabled", "composer": "default", "banners": "error", "hidden": "empty" },
    machine: "./conversation-dock.machine",
  },
  {
    id: "workspace-chat.messages",
    domain: "workspace-chat",
    title: "ChatMessages",
    states: { "empty": "empty", "loading-older": "loading", "loading-newer": "loading", "streaming": "loading", "ready": "default" },
    machine: "./messages.machine",
  },
  {
    id: "workspace-chat.turn-row",
    domain: "workspace-chat",
    title: "TurnRow",
    states: { "synthetic": "empty", "waiting": "disabled", "streaming": "loading", "running": "loading", "interrupted": "disabled", "failed": "error", "completed": "default" },
    machine: "./turn-row.machine",
  },
  {
    id: "workspace-chat.reasoning-block",
    domain: "workspace-chat",
    title: "ReasoningBlock",
    states: { "streaming-collapsed": "loading", "streaming-expanded": "loading", "settled-collapsed": "default", "settled-expanded": "hover" },
    machine: "./reasoning-block.machine",
  },
  {
    id: "workspace-chat.tool-row",
    domain: "workspace-chat",
    title: "ToolRow",
    states: { "waiting": "loading", "running": "loading", "done": "default", "failed": "error" },
    machine: "./tool-row.machine",
  },
  {
    id: "workspace-chat.guide-waiting-row",
    domain: "workspace-chat",
    title: "GuideWaitingRow",
    states: { "waiting": "loading", "stopping": "disabled" },
    machine: "./guide-waiting-row.machine",
  },
  {
    id: "workspace-chat.empty-conversation",
    domain: "workspace-chat",
    title: "EmptyConversation",
    states: { "greeting": "default", "prefilled": "hover", "no-suggestions": "empty" },
    machine: "./empty-conversation.machine",
  },
  {
    id: "workspace-chat.approval-card",
    domain: "workspace-chat",
    title: "ApprovalCard",
    states: { "open": "default", "paused": "disabled", "expired": "error", "submitting": "loading", "readonly": "disabled", "conflict": "error", "answered": "default", "timeout": "disabled", "cancelled": "empty" },
    machine: "./approval-card.machine",
  },
  {
    id: "workspace-chat.batch-question",
    domain: "workspace-chat",
    title: "BatchQuestionRow",
    states: { "answerable": "default", "locked": "disabled", "disabled": "disabled" },
    machine: "./batch-question.machine",
  },
  {
    id: "workspace-chat.composer",
    domain: "workspace-chat",
    title: "ChatComposer",
    states: { "disabled": "disabled", "stopping": "loading", "sending": "loading", "busy-guide": "default", "busy-queue": "default", "idle-ready": "default", "idle-empty": "empty" },
    machine: "./composer.machine",
  },
  {
    id: "workspace-chat.queue-preview",
    domain: "workspace-chat",
    title: "QueuePreview",
    states: { "hidden": "empty", "queued": "default", "frozen": "disabled" },
    machine: "./queue-preview.machine",
  },
  {
    id: "workspace-chat.composer-commands",
    domain: "workspace-chat",
    title: "CommandMenu",
    states: { "loading": "loading", "error": "error", "empty": "empty", "nomatch": "empty", "ready": "default" },
    machine: "./composer-commands.machine",
  },
  {
    id: "workspace-chat.command-form",
    domain: "workspace-chat",
    title: "CommandForm",
    states: { "closed": "empty", "editing": "default", "invalid": "error", "executing": "loading", "error": "error" },
    machine: "./command-form.machine",
  },
  {
    id: "workspace-chat.composer-completion",
    domain: "workspace-chat",
    title: "CompletionMenu",
    states: { "closed": "empty", "loading": "loading", "empty": "empty", "error": "error", "ready": "default" },
    machine: "./composer-completion.machine",
  },
  {
    id: "workspace-chat.model-picker",
    domain: "workspace-chat",
    title: "SessionModelPicker",
    states: { "closed": "empty", "open": "default", "loading": "loading", "empty": "empty", "error": "error", "surface-confirm": "hover", "switching": "loading" },
    machine: "./model-picker.machine",
  },
  {
    id: "workspace-chat.model-chip",
    domain: "workspace-chat",
    title: "SessionModelChip",
    states: { "tenant-default": "default", "session-selection": "hover" },
    machine: "./model-chip.machine",
  },
  {
    id: "workspace-chat.attachment-row",
    domain: "workspace-chat",
    title: "AttachmentRow",
    states: { "loading": "loading", "forbidden": "disabled", "error": "error", "file-forbidden": "disabled", "thumb-pending": "loading", "thumb-ready": "default", "thumb-failed": "error", "thumb-none": "empty", "ready": "default" },
    machine: "./attachment-row.machine",
  },
  {
    id: "workspace-chat.message-markdown",
    domain: "workspace-chat",
    title: "MessageResponse",
    states: { "streaming": "loading", "settled": "default" },
    machine: "./message-markdown.machine",
  },
  {
    id: "workspace-chat.turn-error-banner",
    domain: "workspace-chat",
    title: "TurnErrorBanner",
    states: { "hidden": "empty", "shown": "error", "detail-open": "error" },
    machine: "./turn-error-banner.machine",
  },
  {
    id: "workspace-chat.offline-banner",
    domain: "workspace-chat",
    title: "OfflineBanner",
    states: { "online": "default", "offline": "error" },
    machine: "./offline-banner.machine",
  },
  {
    id: "workspace-chat.connection-banner",
    domain: "workspace-chat",
    title: "ConnectionBanner",
    states: { "hidden": "default", "reconnecting": "loading" },
    machine: "./connection-banner.machine",
  },
  {
    id: "workspace-chat.readonly-banner",
    domain: "workspace-chat",
    title: "ReadonlyBanner",
    states: { "hidden": "default", "readonly": "disabled" },
    machine: "./readonly-banner.machine",
  },
  {
    id: "workspace-chat.fold",
    domain: "workspace-chat",
    title: "ChatFold",
    states: { "collapsed": "default", "expanded": "hover" },
    machine: "./fold.machine",
  },
];

export default domainWeights;
