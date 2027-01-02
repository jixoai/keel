// Table-driven tests for ALL 26 workspace-chat Weight machines (issue #717,
// doctrine contract from PR #720). Each test imports the SAME `*.machine` module
// the components and manifest use; every event is driven through
// `machine.transition` (or `stepWeight`/`foldWeight` from the doctrine runtime)
// with the nested `{ type: "facts", facts }` shape and asserted on both the
// next state and the emitted effect / rejection code.
//
// A negative control proves the assertions can fail (a flipped expectation is
// rejected), and a coverage table proves every manifest machine is exercised.
import { expect, test } from "nsh/test";
import { foldWeight, runWeightEffects, stepWeight } from "../runtime";
import type { WeightMachine } from "../types";
import { domainWeights } from "./manifest";

import { machine as conversation, conversationStateOf, sentinelLoadDecision, applySentinelDecision, type ConversationFacts } from "./conversation.machine";
import { machine as conversationDock, conversationDockStateOf } from "./conversation-dock.machine";
import { machine as messages, messagesStateOf, ordinalDetail, segmentHintKind } from "./messages.machine";
import { machine as turnRow, turnRowStateOf, turnFactsOf, turnStreamPosition, turnStreamPreview } from "./turn-row.machine";
import type { TurnStatus } from "../../data/contract";
import { machine as reasoning, reasoningStateOf } from "./reasoning-block.machine";
import { machine as toolRow, toolRowStateOf } from "./tool-row.machine";
import { machine as guideWaitingRow, guideWaitingRowStateOf } from "./guide-waiting-row.machine";
import { machine as emptyConversation, emptyConversationStateOf } from "./empty-conversation.machine";
import { machine as approvalCard, approvalStateOf, approvalIsTerminal, approvalIsOpen, approvalLocked, approvalWaiting, typingResumeRetry } from "./approval-card.machine";
import { machine as batchQuestion, batchQuestionStateOf } from "./batch-question.machine";
import { machine as composer, composerStateOf, composerCanSend, composerEffectiveMode, composerPlaceholderKey, composerHintKey, type ComposerFacts } from "./composer.machine";
import { machine as queuePreview, queueStateOf } from "./queue-preview.machine";
import { machine as composerCommands, commandMenuStateOf } from "./composer-commands.machine";
import { machine as commandForm, commandFormStateOf } from "./command-form.machine";
import { machine as composerCompletion, completionStateOf } from "./composer-completion.machine";
import { machine as modelPicker, modelPickerStateOf } from "./model-picker.machine";
import { machine as modelChip, modelChipStateOf } from "./model-chip.machine";
import { machine as attachmentRow, attachmentStateOf } from "./attachment-row.machine";
import { machine as messageMarkdown, messageResponseStateOf } from "./message-markdown.machine";
import { messageMarkdownTypography } from "./message-markdown-typography";
import { machine as turnErrorBanner, turnErrorBannerStateOf } from "./turn-error-banner.machine";
import { machine as offlineBanner, offlineBannerStateOf } from "./offline-banner.machine";
import { machine as connectionBanner, connectionBannerStateOf } from "./connection-banner.machine";
import { machine as readonlyBanner, readonlyBannerStateOf } from "./readonly-banner.machine";
import { machine as fold, foldStateOf, foldOpen, foldToggle, foldSet } from "./fold.machine";
import { machine as composerContext, composerContextStateOf, composerContextMeter, composerContextUsedTokens } from "./composer-context.machine";
import { machine as composerAccessMode, composerAccessModeStateOf, ACCESS_MODE_OPTIONS } from "./composer-access-mode.machine";

interface AnyMachine {
  readonly id: string;
  readonly initial: string;
  readonly states: readonly string[];
  readonly transition: (state: string, event: never) => { readonly state: string; readonly error?: string };
}
const ALL_MACHINES: AnyMachine[] = ([
  conversation,
  conversationDock,
  messages,
  turnRow,
  reasoning,
  toolRow,
  guideWaitingRow,
  emptyConversation,
  approvalCard,
  batchQuestion,
  composer,
  queuePreview,
  composerCommands,
  commandForm,
  composerCompletion,
  modelPicker,
  modelChip,
  attachmentRow,
  messageMarkdown,
  turnErrorBanner,
  offlineBanner,
  connectionBanner,
  readonlyBanner,
  fold,
  composerContext,
  composerAccessMode,
] as unknown) as AnyMachine[];

test("negative control: a flipped transition expectation is rejected", () => {
  const step = commandForm.transition("editing", { type: "execute" });
  expect(step.state).toBe("editing");
  let threw = false;
  try {
    expect(step.state as string).toBe("closed");
  } catch {
    threw = true;
  }
  expect(threw).toBe(true);
});

test("coverage: every manifest machine is exercised and every manifest entry has a machine", () => {
  expect(ALL_MACHINES.length).toBe(26);
  expect(ALL_MACHINES.length).toBe(domainWeights.length);
  const machineIds = new Set(ALL_MACHINES.map((m) => m.id));
  expect(machineIds.size).toBe(26);
  for (const meta of domainWeights) {
    expect(machineIds.has(meta.id)).toBe(true);
  }
  for (const machine of ALL_MACHINES) {
    expect(machine.states.includes(machine.initial)).toBe(true);
    expect(machine.transition(machine.initial, { type: "definitely-not-an-event" } as never).error).toBe("unknown-event");
  }
});

test("doctrine runtime: stepWeight / foldWeight / runWeightEffects hand off effects to the port", () => {
  const seen: string[] = [];
  const port = { "scroll-end": (effect: { detail?: string }) => seen.push(`scroll-end:${effect.detail ?? ""}`) };
  const step = stepWeight(conversation, "ready", { type: "jump-end" });
  expect(step.effects).toEqual([{ type: "scroll-end" }]);
  expect(runWeightEffects(step.effects, port)).toEqual([]);
  expect(seen).toEqual(["scroll-end:"]);
  expect(runWeightEffects(step.effects)).toEqual(["scroll-end"]);
  const folded = foldWeight(commandForm, [
    { type: "facts", facts: { open: true, fieldErrors: 0, error: "", executing: false } },
    { type: "execute" },
    { type: "facts", facts: { open: true, fieldErrors: 0, error: "", executing: true } },
    { type: "execute" },
  ]);
  expect(folded.state).toBe("executing");
  expect(folded.rejected).toEqual([{ state: "executing", error: "not-editing" }]);
});

test("conversation machine: loading/empty/ready + scroll/paging/sentinel/focus effects", () => {
  const cases: Array<[ConversationFacts, string]> = [
    [{ activeSession: false, snapshotLoaded: false, rowCount: 0 }, "empty"],
    [{ activeSession: true, snapshotLoaded: false, rowCount: 0 }, "loading"],
    [{ activeSession: true, snapshotLoaded: true, rowCount: 0 }, "empty"],
    [{ activeSession: true, snapshotLoaded: true, rowCount: 4 }, "ready"],
  ];
  for (const [facts, expected] of cases) expect(conversationStateOf(facts)).toBe(expected);
  expect(conversation.transition("empty", { type: "facts", facts: { activeSession: true, snapshotLoaded: false, rowCount: 0 } }).state).toBe("loading");
  expect(conversation.transition("loading", { type: "facts", facts: { activeSession: true, snapshotLoaded: true, rowCount: 4 } }).state).toBe("ready");
  expect(conversation.transition("ready", { type: "jump-end" }).effects).toEqual([{ type: "scroll-end" }]);
  expect(conversation.transition("ready", { type: "scroll-start" }).effects).toEqual([{ type: "scroll-top" }]);
  expect(conversation.transition("ready", { type: "page", direction: -1 }).effects).toEqual([{ type: "page-back" }]);
  expect(conversation.transition("ready", { type: "page", direction: 1 }).effects).toEqual([{ type: "page-forward" }]);
  expect(conversation.transition("ready", { type: "sentinel", headVisible: true, tailVisible: false, hasOlder: true, hasNewer: false }).effects).toEqual([{ type: "load-head" }]);
  expect(conversation.transition("ready", { type: "sentinel", headVisible: false, tailVisible: true, hasOlder: false, hasNewer: true }).effects).toEqual([{ type: "load-tail" }]);
  expect(conversation.transition("ready", { type: "sentinel", headVisible: false, tailVisible: false, hasOlder: true, hasNewer: true }).effects).toBe(undefined);
  expect(conversation.transition("ready", { type: "focus", focused: true }).effects).toEqual([{ type: "focus-transcript", detail: "true" }]);
  expect(conversation.transition("ready", { type: "focus", focused: false }).effects).toEqual([{ type: "focus-transcript", detail: "false" }]);
  expect(sentinelLoadDecision({ head: true, tail: true }, { hasOlder: false, hasNewer: true })).toEqual({ direction: "tail", latch: { head: false, tail: true } });
  const loaded: string[] = [];
  expect(applySentinelDecision({ head: false, tail: true }, { hasOlder: false, hasNewer: true }, (d) => loaded.push(d))).toEqual({ head: false, tail: true });
  expect(loaded).toEqual(["tail"]);
});

test("conversation-dock machine: frozen > composer > banners > hidden priority", () => {
  expect(conversationDock.transition("hidden", { type: "facts", facts: { frozen: true, composerShown: true, bannersVisible: true } }).state).toBe("frozen");
  expect(conversationDock.transition("frozen", { type: "facts", facts: { frozen: false, composerShown: true, bannersVisible: true } }).state).toBe("composer");
  expect(conversationDock.transition("composer", { type: "facts", facts: { frozen: false, composerShown: false, bannersVisible: true } }).state).toBe("banners");
  expect(conversationDock.transition("banners", { type: "facts", facts: { frozen: false, composerShown: false, bannersVisible: false } }).state).toBe("hidden");
  expect(conversationDockStateOf({ frozen: false, composerShown: false, bannersVisible: true })).toBe("banners");
});

test("messages machine: empty/loading/streaming/ready + sentinel guards + ordinal detail", () => {
  expect(messagesStateOf({ rowCount: 0, loadingOlder: false, loadingNewer: false, streaming: false })).toBe("empty");
  expect(messages.transition("empty", { type: "facts", facts: { rowCount: 0, loadingOlder: false, loadingNewer: false, streaming: false } }).state).toBe("empty");
  expect(messages.transition("empty", { type: "facts", facts: { rowCount: 2, loadingOlder: true, loadingNewer: false, streaming: false } }).state).toBe("loading-older");
  expect(messages.transition("ready", { type: "facts", facts: { rowCount: 2, loadingOlder: false, loadingNewer: true, streaming: false } }).state).toBe("loading-newer");
  expect(messages.transition("ready", { type: "facts", facts: { rowCount: 2, loadingOlder: false, loadingNewer: false, streaming: true } }).state).toBe("streaming");
  expect(messages.transition("ready", { type: "facts", facts: { rowCount: 2, loadingOlder: false, loadingNewer: false, streaming: false } }).state).toBe("ready");
  expect(messages.transition("ready", { type: "sentinel", headVisible: true, tailVisible: true, hasOlder: true, hasNewer: true }).effects).toEqual([{ type: "load-head" }]);
  expect(messages.transition("ready", { type: "sentinel", headVisible: false, tailVisible: true, hasOlder: false, hasNewer: true }).effects).toEqual([{ type: "load-tail" }]);
  expect(messages.transition("ready", { type: "sentinel", headVisible: true, tailVisible: true, hasOlder: false, hasNewer: false }).effects).toBe(undefined);
  expect(ordinalDetail(3)).toBe("#3");
  expect(ordinalDetail(0)).toBe(undefined);
  // Issue #759: the last segment's answer lives OUTSIDE its fold, so its closed
  // header hints at the evidence (thinking, then tools), never at the text the
  // paragraph below already renders; an earlier segment keeps its text preview.
  const hint = (over: Partial<Parameters<typeof segmentHintKind>[0]>) =>
    segmentHintKind({ open: false, isLast: true, hasText: true, hasThinking: true, toolCount: 1, ...over });
  expect(hint({})).toBe("thinking");
  expect(hint({ hasThinking: false })).toBe("tools");
  expect(hint({ hasThinking: false, toolCount: 0 })).toBe("text");
  expect(hint({ isLast: false })).toBe("text");
  expect(hint({ open: true })).toBe("none");
  expect(hint({ hasText: false })).toBe("thinking");
});

test("turn-row machine: synthetic/waiting/streaming/running/interrupted/failed/completed + fact mapping", () => {
  const base = { status: "running" as TurnStatus, visibleInputCount: 1, maintenanceOnly: false, isLastRunning: true, waiting: false, hasPartial: true };
  const facts = (over: Partial<typeof base>) => ({ ...base, ...over });
  expect(turnRowStateOf(facts({ visibleInputCount: 0, maintenanceOnly: true }))).toBe("synthetic");
  expect(turnRow.transition("completed", { type: "facts", facts: facts({ visibleInputCount: 0, maintenanceOnly: true }) }).state).toBe("synthetic");
  expect(turnRow.transition("running", { type: "facts", facts: facts({ waiting: true }) }).state).toBe("waiting");
  expect(turnRow.transition("running", { type: "facts", facts: facts({}) }).state).toBe("streaming");
  expect(turnRow.transition("streaming", { type: "facts", facts: facts({ hasPartial: false }) }).state).toBe("running");
  expect(turnRow.transition("running", { type: "facts", facts: facts({ isLastRunning: false }) }).state).toBe("running");
  expect(turnRow.transition("running", { type: "facts", facts: facts({ status: "settling" }) }).state).toBe("running");
  expect(turnRow.transition("running", { type: "facts", facts: facts({ status: "interrupted" }) }).state).toBe("interrupted");
  expect(turnRow.transition("running", { type: "facts", facts: facts({ status: "failed" }) }).state).toBe("failed");
  expect(turnRow.transition("running", { type: "facts", facts: facts({ status: "completed" }) }).state).toBe("completed");
  expect(turnStreamPosition("streaming", { hasSegments: true })).toBe("segment");
  expect(turnStreamPosition("streaming", { hasSegments: false })).toBe("float");
  expect(turnStreamPosition("running", { hasSegments: true })).toBe("none");
  // Issue #759: the live preview is an overlay, never a second copy of the
  // committed body. Equal text is a duplicate (render once); a continuation
  // extends the committed text (streaming preview only); a new step's text is
  // a fresh preview after the committed steps; no partial renders nothing.
  expect(turnStreamPreview(undefined, "答案")).toBe("none");
  expect(turnStreamPreview("   ", "答案")).toBe("none");
  expect(turnStreamPreview("答案", "答案")).toBe("duplicate");
  expect(turnStreamPreview(" 答案 ", "答案")).toBe("duplicate");
  expect(turnStreamPreview("答案继续", "答案")).toBe("extend");
  // A partial that is only a STRICT PREFIX of the committed text is not an
  // extension of it: the committed body is more complete and must stay
  // visible (Owner #759 review P1-1). It classifies as duplicate (partial
  // adds nothing), never extend; only `partial.startsWith(committed)` is an
  // extension.
  expect(turnStreamPreview("答案", "答案继续")).toBe("duplicate");
  expect(turnStreamPreview("答", "答案继续")).toBe("duplicate");
  expect(turnStreamPreview("下一步回答", "已完成的第一步")).toBe("preview");
  expect(turnStreamPreview("草稿", undefined)).toBe("preview");
  const mapped = turnFactsOf(
    { turnId: "t", ordinal: 1, origin: "user_prompt", status: "running", visibleInputs: [{ seq: 1, requestId: "r", text: "x", delivery: "queue", consumed: true, createdAt: 1 }], workSegments: [], postTurnEvents: [] },
    { isLastRunning: true, waiting: false, partialText: "part" },
  );
  expect(mapped).toEqual({ status: "running", visibleInputCount: 1, maintenanceOnly: true, isLastRunning: true, waiting: false, hasPartial: true });
  // Issue #777 point 3: a segment that only carries search activity or
  // citations is real assistant work, never a synthetic maintenance turn.
  const searchOnly = turnFactsOf(
    {
      turnId: "t",
      ordinal: 1,
      origin: "user_prompt",
      status: "completed",
      visibleInputs: [],
      workSegments: [{ segmentId: "s0", toolCalls: [], webSearches: [{ queries: ["q"], results: [] }] }],
      postTurnEvents: [],
    },
    { isLastRunning: false, waiting: false, partialText: undefined },
  );
  expect(searchOnly.maintenanceOnly).toBe(false);
  const citationOnly = turnFactsOf(
    {
      turnId: "t",
      ordinal: 1,
      origin: "user_prompt",
      status: "completed",
      visibleInputs: [],
      workSegments: [{ segmentId: "s0", toolCalls: [], citations: [{ url: "https://example.test/a" }] }],
      postTurnEvents: [],
    },
    { isLastRunning: false, waiting: false, partialText: undefined },
  );
  expect(citationOnly.maintenanceOnly).toBe(false);
});

test("reasoning-block machine: streaming/settled x collapsed/expanded, toggle/open/running", () => {
  expect(reasoningStateOf({ running: true, open: false })).toBe("streaming-collapsed");
  expect(reasoning.transition("settled-collapsed", { type: "facts", facts: { running: true, open: false } }).state).toBe("streaming-collapsed");
  expect(reasoning.transition("settled-collapsed", { type: "facts", facts: { running: false, open: true } }).state).toBe("settled-expanded");
  expect(reasoning.transition("streaming-collapsed", { type: "toggle" }).state).toBe("streaming-expanded");
  expect(reasoning.transition("streaming-expanded", { type: "toggle" }).state).toBe("streaming-collapsed");
  expect(reasoning.transition("settled-expanded", { type: "open", open: false }).state).toBe("settled-collapsed");
  expect(reasoning.transition("streaming-collapsed", { type: "running", running: false }).state).toBe("settled-collapsed");
  expect(reasoning.transition("settled-collapsed", { type: "running", running: true }).state).toBe("streaming-collapsed");
});

test("tool-row machine: waiting/running/done/failed from tone and started facts", () => {
  expect(toolRowStateOf({ tone: "running", started: false })).toBe("waiting");
  expect(toolRow.transition("waiting", { type: "facts", facts: { tone: "running", started: true } }).state).toBe("running");
  expect(toolRow.transition("running", { type: "facts", facts: { tone: "done", started: true } }).state).toBe("done");
  expect(toolRow.transition("done", { type: "facts", facts: { tone: "failed", started: true } }).state).toBe("failed");
  expect(toolRow.transition("waiting", { type: "facts", facts: { tone: "running", started: false } }).state).toBe("waiting");
});

test("guide-waiting-row machine: waiting vs stopping", () => {
  expect(guideWaitingRowStateOf({ stopping: false })).toBe("waiting");
  expect(guideWaitingRow.transition("waiting", { type: "facts", facts: { stopping: true } }).state).toBe("stopping");
  expect(guideWaitingRow.transition("stopping", { type: "facts", facts: { stopping: false } }).state).toBe("waiting");
});

test("empty-conversation machine: greeting/prefilled/no-suggestions, pick effect and reset", () => {
  expect(emptyConversationStateOf({ suggestions: true, prefilled: false })).toBe("greeting");
  expect(emptyConversationStateOf({ suggestions: false, prefilled: false })).toBe("no-suggestions");
  expect(emptyConversationStateOf({ suggestions: true, prefilled: true })).toBe("prefilled");
  expect(emptyConversation.transition("greeting", { type: "facts", facts: { suggestions: false, prefilled: false } }).state).toBe("no-suggestions");
  expect(emptyConversation.transition("greeting", { type: "pick", text: "hello" })).toEqual({
    state: "prefilled",
    effects: [{ type: "prefill-composer", detail: "hello" }],
  });
  expect(emptyConversation.transition("prefilled", { type: "reset" }).state).toBe("greeting");
});

test("approval-card machine: all nine states + denied paths + pause/resume + helpers", () => {
  const facts: { status: "open" | "answered" | "timeout" | "cancelled"; paused: boolean; expired: boolean; submitting: boolean; readOnly: boolean; conflict: boolean } = { status: "open", paused: false, expired: false, submitting: false, readOnly: false, conflict: false };
  const f = (over: Partial<typeof facts>) => ({ ...facts, ...over });
  for (const [over, expected] of [
    [{ status: "answered" as const }, "answered"],
    [{ status: "timeout" as const }, "timeout"],
    [{ status: "cancelled" as const }, "cancelled"],
    [{ readOnly: true }, "readonly"],
    [{ expired: true }, "expired"],
    [{ submitting: true }, "submitting"],
    [{ conflict: true }, "conflict"],
    [{ paused: true }, "paused"],
  ] as const) {
    expect(approvalStateOf(f(over))).toBe(expected);
    expect(approvalCard.transition("open", { type: "facts", facts: f(over) }).state).toBe(expected);
  }
  expect(approvalCard.transition("open", { type: "facts", facts: f({}) }).state).toBe("open");
  expect(approvalCard.transition("open", { type: "answer", decisionId: "d", optionId: "approve" })).toEqual({
    state: "submitting",
    effects: [{ type: "answer", detail: "approve" }],
  });
  expect(approvalCard.transition("paused", { type: "answer", decisionId: "d", optionId: "approve" }).state).toBe("submitting");
  expect(approvalCard.transition("conflict", { type: "skip", decisionId: "d" })).toEqual({
    state: "submitting",
    effects: [{ type: "answer", detail: "skip" }],
  });
  for (const locked of ["answered", "timeout", "cancelled", "readonly", "expired", "submitting"] as const) {
    const step = approvalCard.transition(locked, { type: "answer", decisionId: "d", optionId: "approve" });
    expect(step.state).toBe(locked);
    expect(step.error).toBe("locked");
    expect(approvalCard.transition(locked, { type: "skip", decisionId: "d" }).error).toBe("locked");
    expect(approvalCard.transition(locked, { type: "submit-prompt", decisionId: "d", text: "x" }).error).toBe("locked");
  }
  expect(approvalCard.transition("open", { type: "submit-prompt", decisionId: "d", text: "  " }).error).toBe("empty-prompt");
  expect(approvalCard.transition("open", { type: "submit-prompt", decisionId: "d", text: "note" })).toEqual({
    state: "submitting",
    effects: [{ type: "submit-prompt" }],
  });
  expect(approvalCard.transition("open", { type: "pause", decisionId: "d", sessionId: "s" })).toEqual({
    state: "paused",
    effects: [{ type: "adjust-deadline", detail: "pause" }],
  });
  expect(approvalCard.transition("open", { type: "resume", decisionId: "d", sessionId: "s" }).error).toBe("not-paused");
  expect(approvalCard.transition("paused", { type: "pause", decisionId: "d", sessionId: "s" }).error).toBe("not-open");
  expect(approvalCard.transition("paused", { type: "resume", decisionId: "d", sessionId: "s" }).effects).toEqual([
    { type: "adjust-deadline", detail: "resume" },
  ]);
  expect(approvalIsTerminal("answered")).toBe(true);
  expect(approvalIsTerminal("open")).toBe(false);
  expect(approvalIsOpen("timeout")).toBe(false);
  expect(approvalIsOpen("paused")).toBe(true);
  expect(approvalLocked("open")).toBe(false);
  expect(approvalLocked("paused")).toBe(false);
  expect(approvalLocked("conflict")).toBe(false);
  expect(approvalLocked("readonly")).toBe(true);
  expect(approvalWaiting("submitting")).toBe(true);
  expect(approvalWaiting("expired")).toBe(false);
  expect(approvalWaiting("answered")).toBe(false);
  expect(typingResumeRetry({ pausedByTyping: false, open: true, adjusting: false })).toBe("stop");
  expect(typingResumeRetry({ pausedByTyping: true, open: false, adjusting: false })).toBe("stop");
  expect(typingResumeRetry({ pausedByTyping: true, open: true, adjusting: true })).toBe("wait");
  expect(typingResumeRetry({ pausedByTyping: true, open: true, adjusting: false })).toBe("resume");
});

test("batch-question machine: answerable / locked / disabled", () => {
  expect(batchQuestionStateOf({ open: true, answered: false, submitting: false, readOnly: false })).toBe("answerable");
  expect(batchQuestion.transition("answerable", { type: "facts", facts: { open: true, answered: true, submitting: false, readOnly: false } }).state).toBe("locked");
  expect(batchQuestion.transition("answerable", { type: "facts", facts: { open: true, answered: false, submitting: true, readOnly: false } }).state).toBe("disabled");
  expect(batchQuestion.transition("answerable", { type: "facts", facts: { open: true, answered: false, submitting: false, readOnly: true } }).state).toBe("disabled");
  expect(batchQuestion.transition("disabled", { type: "facts", facts: { open: false, answered: false, submitting: false, readOnly: false } }).state).toBe("disabled");
});

test("composer machine: all seven states + denied submit/stop + mode/placeholder/hint helpers", () => {
  const base: ComposerFacts = { enabled: true, send: true, readOnly: false, busy: false, stopping: false, sending: false, commandSubmitting: false, hasContent: false, guide: true, mode: "queue" };
  const f = (over: Partial<ComposerFacts>) => ({ ...base, ...over });
  for (const [over, expected] of [
    [{ enabled: false }, "disabled"],
    [{ send: false }, "disabled"],
    [{ readOnly: true }, "disabled"],
    [{ stopping: true }, "stopping"],
    [{ sending: true }, "sending"],
    [{ commandSubmitting: true }, "sending"],
    [{ busy: true, mode: "queue" }, "busy-queue"],
    [{ busy: true, mode: "guide" }, "busy-guide"],
    [{ busy: true, mode: "guide", guide: false }, "busy-queue"],
    [{ hasContent: true }, "idle-ready"],
    [{}, "idle-empty"],
  ] as const) {
    expect(composerStateOf(f(over))).toBe(expected);
    expect(composer.transition("idle-empty", { type: "facts", facts: f(over) }).state).toBe(expected);
  }
  expect(composer.transition("idle-ready", { type: "submit" })).toEqual({ state: "idle-ready", effects: [{ type: "submit" }] });
  expect(composer.transition("busy-queue", { type: "submit" }).effects).toEqual([{ type: "submit" }]);
  expect(composer.transition("busy-guide", { type: "submit" }).effects).toEqual([{ type: "submit" }]);
  expect(composer.transition("disabled", { type: "submit" }).error).toBe("cannot-submit");
  expect(composer.transition("sending", { type: "submit" }).error).toBe("cannot-submit");
  expect(composer.transition("stopping", { type: "submit" }).error).toBe("cannot-submit");
  expect(composer.transition("idle-empty", { type: "submit" }).error).toBe("cannot-submit");
  // Stop from stopping is denied: a stop already in flight is not re-dispatched.
  expect(composer.transition("busy-queue", { type: "stop" }).effects).toEqual([{ type: "stop" }]);
  expect(composer.transition("busy-guide", { type: "stop" }).effects).toEqual([{ type: "stop" }]);
  expect(composer.transition("stopping", { type: "stop" }).error).toBe("cannot-stop");
  expect(composer.transition("sending", { type: "stop" }).error).toBe("cannot-stop");
  expect(composer.transition("idle-empty", { type: "stop" }).error).toBe("cannot-stop");
  expect(composer.transition("idle-empty", { type: "mode", mode: "guide" }).effects).toEqual([{ type: "set-mode", detail: "guide" }]);
  expect(composerEffectiveMode({ busy: false, guide: true, mode: "guide" })).toBe("queue");
  expect(composerEffectiveMode({ busy: true, guide: true, mode: "guide" })).toBe("guide");
  expect(composerEffectiveMode({ busy: true, guide: false, mode: "guide" })).toBe("queue");
  expect(composerCanSend(f({ hasContent: true }))).toBe(true);
  expect(composerCanSend(f({ hasContent: false }))).toBe(false);
  expect(composerCanSend(f({ hasContent: true, sending: true }))).toBe(false);
  expect(composerCanSend(f({ hasContent: true, stopping: true }))).toBe(false);
  expect(composerCanSend(f({ hasContent: true, readOnly: true }))).toBe(false);
  expect(composerPlaceholderKey("stopping", true, undefined)).toBe("stoppingNarrow");
  expect(composerPlaceholderKey("busy-guide", false, undefined)).toBe("guide");
  expect(composerPlaceholderKey("busy-queue", true, undefined)).toBe("queueNarrow");
  expect(composerPlaceholderKey("idle-empty", false, undefined)).toBe("idle");
  expect(composerPlaceholderKey("idle-empty", false, "custom")).toBe("custom");
  expect(composerHintKey("stopping")).toBe("stopping");
  expect(composerHintKey("busy-guide")).toBe("guide");
  expect(composerHintKey("busy-queue")).toBe("queue");
  expect(composerHintKey("idle-ready")).toBe("idle");
});

test("queue-preview machine: hidden / queued / frozen; guide deliveries excluded", () => {
  const item = { requestId: "q1", text: "x", delivery: "queue" as const, frozen: false };
  expect(queueStateOf({ items: [] })).toBe("hidden");
  expect(queuePreview.transition("hidden", { type: "facts", facts: { items: [] } }).state).toBe("hidden");
  expect(queuePreview.transition("hidden", { type: "facts", facts: { items: [{ ...item, delivery: "guide" }] } }).state).toBe("hidden");
  expect(queuePreview.transition("hidden", { type: "facts", facts: { items: [item] } }).state).toBe("queued");
  expect(queuePreview.transition("queued", { type: "facts", facts: { items: [{ ...item, frozen: true }] } }).state).toBe("frozen");
});

test("composer-commands machine: loading / error / empty / nomatch / ready + pick/retry effects", () => {
  const base = { loading: false, error: null as string | null, hasCatalog: true, catalogCount: 2, matchCount: 1 };
  const f = (over: Partial<typeof base>) => ({ ...base, ...over });
  for (const [over, expected] of [
    [{ loading: true, hasCatalog: false, catalogCount: 0, matchCount: 0 }, "loading"],
    [{ error: "boom" }, "error"],
    [{ catalogCount: 0, matchCount: 0 }, "empty"],
    [{ matchCount: 0 }, "nomatch"],
    [{}, "ready"],
    [{ hasCatalog: false }, "empty"],
  ] as const) {
    expect(commandMenuStateOf(f(over))).toBe(expected);
    expect(composerCommands.transition("empty", { type: "facts", facts: f(over) }).state).toBe(expected);
  }
  expect(composerCommands.transition("ready", { type: "pick", name: "compact", available: true, busy: false })).toEqual({
    state: "ready",
    effects: [{ type: "pick", detail: "compact" }],
  });
  expect(composerCommands.transition("ready", { type: "pick", name: "compact", available: false, busy: false }).error).toBe("unavailable");
  expect(composerCommands.transition("ready", { type: "pick", name: "compact", available: true, busy: true }).error).toBe("unavailable");
  expect(composerCommands.transition("error", { type: "retry" }).effects).toEqual([{ type: "retry" }]);
});

test("command-form machine: closed / editing / invalid / executing / error + execute/cancel guards", () => {
  const base = { open: true, fieldErrors: 0, error: "", executing: false };
  const f = (over: Partial<typeof base>) => ({ ...base, ...over });
  for (const [over, expected] of [
    [{ open: false }, "closed"],
    [{ executing: true }, "executing"],
    [{ error: "denied" }, "error"],
    [{ fieldErrors: 1 }, "invalid"],
    [{}, "editing"],
  ] as const) {
    expect(commandFormStateOf(f(over))).toBe(expected);
    expect(commandForm.transition("closed", { type: "facts", facts: f(over) }).state).toBe(expected);
  }
  expect(commandForm.transition("editing", { type: "execute" }).effects).toEqual([{ type: "execute" }]);
  expect(commandForm.transition("invalid", { type: "execute" }).effects).toEqual([{ type: "execute" }]);
  expect(commandForm.transition("editing", { type: "cancel" }).effects).toEqual([{ type: "cancel" }]);
  expect(commandForm.transition("closed", { type: "execute" }).error).toBe("not-editing");
  expect(commandForm.transition("closed", { type: "cancel" }).error).toBe("not-editing");
  expect(commandForm.transition("executing", { type: "execute" }).error).toBe("not-editing");
  expect(commandForm.transition("executing", { type: "cancel" }).error).toBe("not-editing");
});

test("composer-completion machine: closed / loading / empty / error / ready + pick effect", () => {
  const base = { active: true, current: true, loading: false, error: null as string | null, total: 1 };
  const f = (over: Partial<typeof base>) => ({ ...base, ...over });
  for (const [over, expected] of [
    [{ active: false }, "closed"],
    [{ error: "down" }, "error"],
    [{ loading: true, total: 0 }, "loading"],
    [{ current: false }, "closed"],
    [{ total: 0 }, "empty"],
    [{}, "ready"],
  ] as const) {
    expect(completionStateOf(f(over))).toBe(expected);
    expect(composerCompletion.transition("closed", { type: "facts", facts: f(over) }).state).toBe(expected);
  }
  expect(composerCompletion.transition("ready", { type: "pick", insert: "deploy-flow" })).toEqual({
    state: "ready",
    effects: [{ type: "pick", detail: "deploy-flow" }],
  });
});

test("model-picker machine: closed/open/loading/empty/error/surface-confirm/switching + effects", () => {
  const base = { open: true, switching: false, pendingConfirm: false, registryLoaded: true, registryError: "", selectableCount: 2 };
  const f = (over: Partial<typeof base>) => ({ ...base, ...over });
  for (const [over, expected] of [
    [{ open: false }, "closed"],
    [{ switching: true }, "switching"],
    [{ pendingConfirm: true }, "surface-confirm"],
    [{ registryError: "down", selectableCount: 0 }, "error"],
    [{ registryLoaded: false }, "loading"],
    [{ selectableCount: 0 }, "empty"],
    [{}, "open"],
  ] as const) {
    expect(modelPickerStateOf(f(over))).toBe(expected);
    expect(modelPicker.transition("closed", { type: "facts", facts: f(over) }).state).toBe(expected);
  }
  expect(modelPicker.transition("closed", { type: "open" })).toEqual({ state: "open", effects: [{ type: "load-registry" }] });
  expect(modelPicker.transition("open", { type: "close" }).state).toBe("closed");
  expect(modelPicker.transition("open", { type: "select", modelId: "m", providerId: "p" })).toEqual({
    state: "open",
    effects: [{ type: "select", detail: "p/m" }],
  });
  for (const denied of ["closed", "loading", "empty", "error", "switching"] as const) {
    expect(modelPicker.transition(denied, { type: "select", modelId: "m", providerId: "p" }).error).toBe("not-selectable");
  }
  expect(modelPicker.transition("open", { type: "confirm-switch" }).error).toBe("no-pending-switch");
  expect(modelPicker.transition("open", { type: "cancel-switch" }).error).toBe("no-pending-switch");
  expect(modelPicker.transition("surface-confirm", { type: "confirm-switch" })).toEqual({
    state: "switching",
    effects: [{ type: "confirm-switch" }],
  });
  expect(modelPicker.transition("surface-confirm", { type: "cancel-switch" })).toEqual({
    state: "open",
    effects: [{ type: "cancel-switch" }],
  });
  expect(modelPicker.transition("open", { type: "reset" })).toEqual({ state: "open", effects: [{ type: "reset" }] });
  expect(modelPicker.transition("closed", { type: "reset" }).error).toBe("closed");
});

test("model-chip machine: tenant-default vs session-selection + press effect", () => {
  expect(modelChipStateOf({ hasSessionSelection: false })).toBe("tenant-default");
  expect(modelChip.transition("tenant-default", { type: "facts", facts: { hasSessionSelection: true } }).state).toBe("session-selection");
  expect(modelChip.transition("session-selection", { type: "facts", facts: { hasSessionSelection: false } }).state).toBe("tenant-default");
  expect(modelChip.transition("tenant-default", { type: "press" })).toEqual({ state: "tenant-default", effects: [{ type: "open-picker" }] });
});

test("attachment-row machine: nine states, thumbnail paths, denied download, open-result note", () => {
  const base = {
    status: "ready" as "loading" | "ready" | "forbidden" | "error",
    access: "ok" as "checking" | "ok" | "forbidden" | "error",
    isImage: false,
    hasThumbSource: false,
    thumbStatus: undefined as "ready" | "pending" | "failed" | "none" | undefined,
    thumbLoaded: false,
    thumbFailed: false,
  };
  const f = (over: Partial<typeof base>) => ({ ...base, ...over });
  for (const [over, expected] of [
    [{ status: "loading" }, "loading"],
    [{ status: "forbidden" }, "forbidden"],
    [{ status: "error" }, "error"],
    [{ access: "forbidden" }, "file-forbidden"],
    [{ isImage: true, hasThumbSource: true, access: "checking" }, "thumb-pending"],
    [{ isImage: true, hasThumbSource: true, thumbLoaded: true }, "thumb-ready"],
    [{ isImage: true, hasThumbSource: true, thumbFailed: true }, "thumb-failed"],
    [{ isImage: true, thumbStatus: "failed" }, "thumb-failed"],
    [{ isImage: true }, "thumb-none"],
    [{}, "ready"],
  ] as const) {
    expect(attachmentStateOf(f(over))).toBe(expected);
    expect(attachmentRow.transition("ready", { type: "facts", facts: f(over) }).state).toBe(expected);
  }
  expect(attachmentRow.transition("ready", { type: "retry" }).effects).toEqual([{ type: "retry" }]);
  expect(attachmentRow.transition("ready", { type: "download", fileId: "f" }).effects).toEqual([{ type: "download", detail: "f" }]);
  expect(attachmentRow.transition("file-forbidden", { type: "download", fileId: "f" }).error).toBe("denied");
  expect(attachmentRow.transition("forbidden", { type: "download", fileId: "f" }).error).toBe("denied");
  expect(attachmentRow.transition("ready", { type: "open-result", opened: true }).effects).toBe(undefined);
  expect(attachmentRow.transition("ready", { type: "open-result", opened: false, note: "no app" }).effects).toEqual([{ type: "note", detail: "no app" }]);
});

test("message-markdown machine: streaming vs settled from facts", () => {
  expect(messageResponseStateOf({ streaming: true })).toBe("streaming");
  expect(messageMarkdown.transition("settled", { type: "facts", facts: { streaming: true } }).state).toBe("streaming");
  expect(messageMarkdown.transition("streaming", { type: "facts", facts: { streaming: false } }).state).toBe("settled");
});

test("message-markdown typography: conversation body is typeScale.base 15 / 24, compact is caption 13 (#743)", () => {
  // The issue #743 acceptance: the conversation Markdown body is the standard
  // Chinese body scale (15px, rounded lineHeight.normal), not the old 17px
  // prose role.
  expect(messageMarkdownTypography(false)).toEqual({ fontSize: 15, lineHeight: 24 });
  expect(messageMarkdownTypography(false).fontSize).not.toBe(17);
  expect(messageMarkdownTypography(true)).toEqual({ fontSize: 13, lineHeight: 22 });
  // Negative control: a prose revert (17px) fails a literal expectation.
  let threw = false;
  try {
    expect(messageMarkdownTypography(false).fontSize).toBe(17);
  } catch {
    threw = true;
  }
  expect(threw).toBe(true);
});

test("turn-error-banner machine: hidden/shown/detail-open + toggle/dismiss guards", () => {
  expect(turnErrorBannerStateOf({ visible: false, detailOpen: true })).toBe("hidden");
  expect(turnErrorBanner.transition("hidden", { type: "facts", facts: { visible: true, detailOpen: false } }).state).toBe("shown");
  expect(turnErrorBanner.transition("shown", { type: "facts", facts: { visible: true, detailOpen: true } }).state).toBe("detail-open");
  expect(turnErrorBanner.transition("shown", { type: "toggle-detail" }).state).toBe("detail-open");
  expect(turnErrorBanner.transition("detail-open", { type: "toggle-detail" }).state).toBe("shown");
  expect(turnErrorBanner.transition("hidden", { type: "toggle-detail" }).error).toBe("hidden");
  expect(turnErrorBanner.transition("detail-open", { type: "dismiss" }).state).toBe("hidden");
});

test("offline-banner / connection-banner / readonly-banner machines", () => {
  expect(offlineBannerStateOf({ offline: true })).toBe("offline");
  expect(offlineBanner.transition("online", { type: "facts", facts: { offline: true } }).state).toBe("offline");
  expect(offlineBanner.transition("offline", { type: "facts", facts: { offline: false } }).state).toBe("online");
  expect(connectionBannerStateOf({ reconnecting: true })).toBe("reconnecting");
  expect(connectionBanner.transition("hidden", { type: "facts", facts: { reconnecting: true } }).state).toBe("reconnecting");
  expect(connectionBanner.transition("reconnecting", { type: "facts", facts: { reconnecting: false } }).state).toBe("hidden");
  expect(readonlyBannerStateOf({ readOnly: true })).toBe("readonly");
  expect(readonlyBanner.transition("hidden", { type: "facts", facts: { readOnly: true } }).state).toBe("readonly");
  expect(readonlyBanner.transition("readonly", { type: "facts", facts: { readOnly: false } }).state).toBe("hidden");
});

test("fold machine: toggle/set transitions + keyed map helpers + open mapping", () => {
  expect(fold.transition("collapsed", { type: "toggle" }).state).toBe("expanded");
  expect(fold.transition("expanded", { type: "toggle" }).state).toBe("collapsed");
  expect(fold.transition("collapsed", { type: "set", open: true }).state).toBe("expanded");
  expect(fold.transition("expanded", { type: "set", open: false }).state).toBe("collapsed");
  expect(foldStateOf({ a: true }, "a", false)).toBe("expanded");
  expect(foldStateOf({}, "a", true)).toBe("expanded");
  expect(foldStateOf({}, "a", false)).toBe("collapsed");
  expect(foldOpen("expanded")).toBe(true);
  expect(foldOpen("collapsed")).toBe(false);
  expect(foldToggle({ a: false }, "a")).toEqual({ a: true });
  expect(foldToggle({}, "a", true)).toEqual({ a: false });
  expect(foldSet({ a: false }, "a", true)).toEqual({ a: true });
});


test("composer-context machine: known/unknown/loading + meter clamping + latest usage derivation", () => {
  const base = { usedTokens: 1640 as number | undefined, contextWindow: 128000 as number | undefined, loading: false };
  const f = (over: Partial<typeof base>) => ({ ...base, ...over });
  for (const [over, expected] of [
    [{ loading: true }, "loading"],
    [{}, "known"],
    [{ usedTokens: undefined }, "unknown"],
    [{ usedTokens: 0 }, "unknown"],
    [{ contextWindow: undefined }, "unknown"],
    [{ contextWindow: 0 }, "unknown"],
  ] as const) {
    expect(composerContextStateOf(f(over))).toBe(expected);
    expect(composerContext.transition("loading", { type: "facts", facts: f(over) }).state).toBe(expected);
  }
  const meter = composerContextMeter(f({ usedTokens: 1640, contextWindow: 128000 }))!;
  expect(meter.used).toBe(1640);
  expect(meter.window).toBe(128000);
  expect(meter.remaining).toBe(126360);
  expect(meter.percent).toBe(1);
  // Over-window usage clamps the meter: never paints past 100% or negative remaining.
  const full = composerContextMeter(f({ usedTokens: 200000, contextWindow: 128000 }))!;
  expect(full.ratio).toBe(1);
  expect(full.percent).toBe(100);
  expect(full.remaining).toBe(0);
  expect(composerContextMeter(f({ usedTokens: undefined }))).toBeUndefined();
  // Latest turn with usage wins; a turn's run summary beats its segments; a
  // turn without usage falls back to its latest completed answer's usage.
  expect(composerContextUsedTokens({ turns: [{ runSummary: { contextTokens: 100 } }, { runSummary: { contextTokens: 250 } }] })).toBe(250);
  expect(composerContextUsedTokens({ turns: [{ runSummary: { contextTokens: 100 }, workSegments: [{ contextTokens: 900 }] }] })).toBe(100);
  expect(composerContextUsedTokens({ turns: [{ workSegments: [{ contextTokens: 90 }, { contextTokens: 120 }] }] })).toBe(120);
  expect(composerContextUsedTokens({ turns: [{ runSummary: {} }, { runSummary: { contextTokens: 100 } }] })).toBe(100);
  expect(composerContextUsedTokens({ turns: [{ runSummary: {} }] })).toBeUndefined();
  expect(composerContextUsedTokens(null)).toBeUndefined();
});

test("composer-access-mode machine: honest faces + select effect + refusal", () => {
  const base = {
    mode: "ask" as "ask" | "auto" | "full" | null,
    loading: false,
    unsupported: false,
    readOnly: false,
    saving: false,
    error: "",
    loadError: null as string | null,
  };
  const f = (over: Partial<typeof base>) => ({ ...base, ...over });
  for (const [over, expected] of [
    [{ unsupported: true }, "unsupported"],
    [{ readOnly: true }, "readonly"],
    [{ saving: true }, "saving"],
    [{ error: "denied" }, "error"],
    // A failed read wins over the unsupported classification: a transport error
    // is an honest retryable error, not "this deployment does not support".
    [{ mode: null, loadError: "boom" }, "error"],
    [{ loading: true }, "loading"],
    [{ mode: undefined }, "unsupported"],
    [{ mode: undefined, loadError: "boom" }, "error"],
    [{}, "editable"],
  ] as const) {
    expect(composerAccessModeStateOf(f(over) as never)).toBe(expected);
    expect(composerAccessMode.transition("loading", { type: "facts", facts: f(over) as never }).state).toBe(expected);
  }
  // A retry is only offered from the error state.
  expect(composerAccessMode.transition("error", { type: "retry" }).effects).toEqual([{ type: "retry-load" }]);
  for (const other of ["loading", "saving", "unsupported", "readonly", "editable"] as const) {
    expect(composerAccessMode.transition(other, { type: "retry" }).error).toBe("not-error");
  }
  expect(ACCESS_MODE_OPTIONS).toEqual(["full", "auto", "ask"]);
  expect(composerAccessMode.transition("editable", { type: "select", mode: "full" })).toEqual({
    state: "editable",
    effects: [{ type: "save-access-mode", detail: "full" }],
  });
  // A refusal error state still accepts a retry selection.
  expect(composerAccessMode.transition("error", { type: "select", mode: "auto" }).effects).toEqual([
    { type: "save-access-mode", detail: "auto" },
  ]);
  for (const denied of ["loading", "saving", "unsupported", "readonly"] as const) {
    expect(composerAccessMode.transition(denied, { type: "select", mode: "full" }).error).toBe("not-editable");
  }
});
