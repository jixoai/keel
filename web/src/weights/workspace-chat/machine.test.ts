// Table-driven tests for the workspace-chat Weight state machines (issue #717).
//
// Every transition declared in machine.ts is driven directly, including the
// error / denied / queue / stream / decision-answered paths. A negative control
// proves the assertions can actually fail (a flipped expectation is rejected).
import { expect, test } from "nsh/test";
import {
  APPROVAL_STATES,
  ATTACHMENT_STATES,
  BATCH_QUESTION_STATES,
  COMMAND_FORM_STATES,
  COMMAND_MENU_STATES,
  COMPLETION_STATES,
  COMPOSER_STATES,
  CONVERSATION_DOCK_STATES,
  CONVERSATION_STATES,
  FOLD_STATES,
  GUIDE_STATES,
  MESSAGE_RESPONSE_STATES,
  MESSAGES_STATES,
  MODEL_CHIP_STATES,
  MODEL_PICKER_STATES,
  OFFLINE_BANNER_STATES,
  QUEUE_STATES,
  REASONING_STATES,
  TOOL_STATES,
  TURN_ERROR_BANNER_STATES,
  TURN_STATES,
  WELCOME_STATES,
  approvalLocked,
  approvalMachine,
  approvalStateOf,
  attachmentMachine,
  attachmentStateOf,
  batchQuestionStateOf,
  commandFormMachine,
  commandFormStateOf,
  commandMenuMachine,
  commandMenuStateOf,
  completionMachine,
  completionStateOf,
  composerCanSend,
  composerMachine,
  composerStateOf,
  conversationDockStateOf,
  conversationStateOf,
  foldOpen,
  foldSet,
  foldStateOf,
  foldToggle,
  guideStateOf,
  messageResponseStateOf,
  messagesMachine,
  messagesStateOf,
  modelChipMachine,
  modelChipStateOf,
  modelPickerMachine,
  modelPickerStateOf,
  queueStateOf,
  reasoningMachine,
  reasoningStateOf,
  runConversationEvent,
  runEffects,
  sentinelLoadDecision,
  toolStateOf,
  turnErrorBannerStateOf,
  turnFactsOf,
  turnStateOf,
  welcomeMachine,
  welcomeStateOf,
  type ApprovalEvent,
  type AttachmentEvent,
  type CommandMenuEvent,
  type ComposerEvent,
  type ConnectionBannerFacts,
  type ConnectionBannerState,
  type ConversationDockFacts,
  type ConversationDockState,
  type ConversationEvent,
  type ConversationFacts,
  type ConversationState,
  type ModelPickerEvent,
  type MessagesFacts,
  type MessagesState,
  type MessagesEvent,
  type OfflineBannerFacts,
  type OfflineBannerState,
  type QueueFacts,
  type QueueState,
  type TurnErrorBannerFacts,
} from "./machine";
import { connectionBannerStateOf, offlineBannerStateOf, readonlyBannerStateOf } from "./machine";

test("negative control: a flipped state expectation is rejected", () => {
  const actual = guideStateOf({ item: { delivery: "guide", text: "x" }, stopping: false });
  expect(actual).toBe("waiting");
  let threw = false;
  try {
    expect(actual as string).toBe("stopping");
  } catch {
    threw = true;
  }
  expect(threw).toBe(true);
});

test("conversation: draft/loading/ready table and effect port", () => {
  const cases: Array<[ConversationFacts, ConversationState]> = [
    [{ activeSession: false, snapshotLoaded: false, rowCount: 0 }, "empty"],
    [{ activeSession: true, snapshotLoaded: false, rowCount: 0 }, "loading"],
    [{ activeSession: true, snapshotLoaded: true, rowCount: 0 }, "empty"],
    [{ activeSession: true, snapshotLoaded: true, rowCount: 3 }, "ready"],
  ];
  for (const [facts, expected] of cases) expect(conversationStateOf(facts) as string).toBe(expected);
  expect([...CONVERSATION_STATES]).toEqual(["loading", "empty", "ready"]);
  const effects: string[] = [];
  const port = {
    scrollToEnd: () => effects.push("end"),
    scrollToOffset: (offset: number) => effects.push(`offset:${offset}`),
    load: (direction: "head" | "tail") => effects.push(`load:${direction}`),
    focusTranscript: (focused: boolean) => effects.push(`focus:${focused}`),
  };
  let state: ConversationState = "ready";
  const events: ConversationEvent[] = [
    { type: "jump-end" },
    { type: "scroll-start" },
    { type: "page", direction: 1 },
    { type: "sentinel", visible: { head: true, tail: false }, window: { hasOlder: true, hasNewer: false } },
    { type: "sentinel", visible: { head: false, tail: false }, window: { hasOlder: true, hasNewer: false } },
    { type: "focus", focused: true },
  ];
  for (const event of events) state = runConversationEvent(state, event, port);
  expect(state).toBe("ready");
  expect(effects).toEqual(["end", "offset:0", "offset:400", "load:head", "focus:true"]);
});

test("conversation dock: frozen > composer > banners > hidden", () => {
  const cases: Array<[ConversationDockFacts, ConversationDockState]> = [
    [{ frozen: true, composerShown: true, bannersVisible: true }, "frozen"],
    [{ frozen: false, composerShown: true, bannersVisible: true }, "composer"],
    [{ frozen: false, composerShown: false, bannersVisible: true }, "banners"],
    [{ frozen: false, composerShown: false, bannersVisible: false }, "hidden"],
  ];
  for (const [facts, expected] of cases) expect(conversationDockStateOf(facts) as string).toBe(expected);
  expect([...CONVERSATION_DOCK_STATES]).toEqual(["frozen", "composer", "banners", "hidden"]);
});

test("connection / readonly / offline banners and turn-error banner", () => {
  expect(connectionBannerStateOf({ reconnecting: true } as ConnectionBannerFacts)).toBe("reconnecting" as ConnectionBannerState);
  expect(connectionBannerStateOf({ reconnecting: false })).toBe("hidden" as ConnectionBannerState);
  expect(readonlyBannerStateOf({ readOnly: true })).toBe("readonly");
  expect(readonlyBannerStateOf({ readOnly: false })).toBe("hidden");
  const offline: Array<[OfflineBannerFacts, OfflineBannerState]> = [
    [{ offline: true }, "offline"],
    [{ offline: false }, "online"],
  ];
  for (const [facts, expected] of offline) expect(offlineBannerStateOf(facts) as string).toBe(expected);
  expect([...OFFLINE_BANNER_STATES]).toEqual(["online", "offline"]);
  const errorCases: Array<[TurnErrorBannerFacts, string]> = [
    [{ visible: false, detailOpen: false }, "hidden"],
    [{ visible: true, detailOpen: false }, "shown"],
    [{ visible: true, detailOpen: true }, "detail-open"],
  ];
  for (const [facts, expected] of errorCases) expect(turnErrorBannerStateOf(facts) as string).toBe(expected);
  expect([...TURN_ERROR_BANNER_STATES]).toEqual(["hidden", "shown", "detail-open"]);
});

test("messages: empty / loading-older / loading-newer / streaming / ready", () => {
  const base: MessagesFacts = { rowCount: 2, loadingOlder: false, loadingNewer: false, streaming: false };
  const cases: Array<[MessagesFacts, MessagesState]> = [
    [{ ...base, rowCount: 0 }, "empty"],
    [{ ...base, loadingOlder: true }, "loading-older"],
    [{ ...base, loadingNewer: true }, "loading-newer"],
    [{ ...base, streaming: true }, "streaming"],
    [base, "ready"],
  ];
  for (const [facts, expected] of cases) expect(messagesStateOf(facts) as string).toBe(expected);
  expect([...MESSAGES_STATES]).toEqual(["empty", "loading-older", "loading-newer", "streaming", "ready"]);
  const loaded: string[] = [];
  const event: MessagesEvent = {
    type: "sentinel",
    visible: { head: false, tail: true },
    window: { hasOlder: false, hasNewer: true },
  };
  const next = messagesMachine.transition("ready", event);
  runEffects(next.effects, { run: (effect) => loaded.push(effect.direction) });
  expect(next.state).toBe("ready");
  expect(loaded).toEqual(["tail"]);
});

test("sentinel paging triggers only existing directions and clears exhausted latches", () => {
  expect(sentinelLoadDecision({ head: true, tail: true }, { hasOlder: true, hasNewer: true }).direction).toBe("head");
  expect(sentinelLoadDecision({ head: false, tail: true }, { hasOlder: true, hasNewer: true }).direction).toBe("tail");
  expect(sentinelLoadDecision({ head: true, tail: false }, { hasOlder: false, hasNewer: true }).direction).toBeNull();
  expect(sentinelLoadDecision({ head: true, tail: false }, { hasOlder: false, hasNewer: true }).latch).toEqual({ head: false, tail: false });
});

test("turn row: synthetic/waiting/streaming/running/interrupted/failed/completed", () => {
  const base = { status: "running" as const, visibleInputCount: 1, maintenanceOnly: false, isLastRunning: true, waiting: false, hasPartial: true };
  const cases: Array<[Parameters<typeof turnStateOf>[0], string]> = [
    [{ ...base, visibleInputCount: 0, maintenanceOnly: true }, "synthetic"],
    [{ ...base, waiting: true }, "waiting"],
    [base, "streaming"],
    [{ ...base, hasPartial: false }, "running"],
    [{ ...base, status: "interrupted" }, "interrupted"],
    [{ ...base, status: "failed" }, "failed"],
    [{ ...base, status: "completed" }, "completed"],
  ];
  for (const [facts, expected] of cases) expect(turnStateOf(facts) as string).toBe(expected);
  expect([...TURN_STATES]).toEqual(["synthetic", "waiting", "streaming", "running", "interrupted", "failed", "completed"]);
  const turn = {
    turnId: "t",
    ordinal: 1,
    origin: "user_prompt" as const,
    status: "running" as const,
    visibleInputs: [],
    workSegments: [{ segmentId: "s", toolCalls: [] }],
    postTurnEvents: [],
  };
  expect(turnStateOf(turnFactsOf(turn, { isLastRunning: true, waiting: false, partialText: undefined })) as string).toBe("synthetic");
  const prompted = { ...turn, visibleInputs: [{ seq: 1, requestId: "r", text: "hi", delivery: "queue" as const, consumed: false, createdAt: 1 }] };
  expect(turnStateOf(turnFactsOf(prompted, { isLastRunning: true, waiting: false, partialText: "live" })) as string).toBe("streaming");
  expect(turnStateOf(turnFactsOf(prompted, { isLastRunning: true, waiting: false, partialText: undefined })) as string).toBe("running");
});

test("fold and reasoning: toggle / set / streaming-settled x collapsed-expanded", () => {
  expect(foldStateOf({}, "k", false)).toBe("collapsed");
  expect(foldStateOf({ k: true }, "k", false)).toBe("expanded");
  expect(foldToggle({}, "k")).toEqual({ k: true });
  expect(foldToggle({ k: true }, "k")).toEqual({ k: false });
  expect(foldSet({}, "k", true)).toEqual({ k: true });
  expect(foldSet({ k: true }, "k", false)).toEqual({ k: false });
  expect(foldOpen("expanded")).toBe(true);
  expect([...FOLD_STATES]).toEqual(["collapsed", "expanded"]);
  expect(reasoningStateOf({ running: true, open: false })).toBe("streaming-collapsed");
  expect(reasoningStateOf({ running: true, open: true })).toBe("streaming-expanded");
  expect(reasoningStateOf({ running: false, open: false })).toBe("settled-collapsed");
  expect(reasoningStateOf({ running: false, open: true })).toBe("settled-expanded");
  expect([...REASONING_STATES]).toHaveLength(4);
  expect(reasoningMachine.transition("settled-collapsed", { type: "open", open: true }).state).toBe("settled-expanded");
  expect(reasoningMachine.transition("streaming-collapsed", { type: "toggle" }).state).toBe("streaming-expanded");
  expect(reasoningMachine.transition("streaming-expanded", { type: "running", running: false }).state).toBe("settled-expanded");
});

test("tool row: waiting / running / done / failed, denied path maps to failed", () => {
  expect(toolStateOf({ tone: "running", settled: false })).toBe("waiting");
  expect(toolStateOf({ tone: "running", settled: true })).toBe("running");
  expect(toolStateOf({ tone: "done", settled: true })).toBe("done");
  expect(toolStateOf({ tone: "failed", settled: false })).toBe("failed");
  expect([...TOOL_STATES]).toEqual(["waiting", "running", "done", "failed"]);
});

test("guide waiting row and welcome: waiting/stopping, greeting/prefilled/no-suggestions", () => {
  const item = { delivery: "guide" as const, text: "guide me" };
  expect(guideStateOf({ item, stopping: false })).toBe("waiting");
  expect(guideStateOf({ item, stopping: true })).toBe("stopping");
  expect([...GUIDE_STATES]).toEqual(["waiting", "stopping"]);
  expect(welcomeStateOf({ suggestions: true, prefilled: false })).toBe("greeting");
  expect(welcomeStateOf({ suggestions: false, prefilled: false })).toBe("no-suggestions");
  expect(welcomeStateOf({ suggestions: true, prefilled: true })).toBe("prefilled");
  expect([...WELCOME_STATES]).toEqual(["greeting", "prefilled", "no-suggestions"]);
  const picked = welcomeMachine.transition("greeting", { type: "pick", text: "hello" });
  expect(picked.state).toBe("prefilled");
  expect(picked.effects).toEqual([{ type: "prefill-composer", text: "hello" }]);
  expect(welcomeMachine.transition("prefilled", { type: "reset" }).state).toBe("greeting");
});

test("approval: every decision status and open sub-state", () => {
  const base = { status: "open" as const, paused: false, expired: false, submitting: false, readOnly: false, conflict: false };
  const cases: Array<[Parameters<typeof approvalStateOf>[0], string]> = [
    [{ ...base, status: "answered" }, "answered"],
    [{ ...base, status: "timeout" }, "timeout"],
    [{ ...base, status: "cancelled" }, "cancelled"],
    [{ ...base, readOnly: true }, "readonly"],
    [{ ...base, expired: true }, "expired"],
    [{ ...base, submitting: true }, "submitting"],
    [{ ...base, conflict: true }, "conflict"],
    [{ ...base, paused: true }, "paused"],
    [base, "open"],
  ];
  for (const [facts, expected] of cases) expect(approvalStateOf(facts) as string).toBe(expected);
  expect([...APPROVAL_STATES]).toEqual([
    "open", "paused", "expired", "submitting", "readonly", "conflict", "answered", "timeout", "cancelled",
  ]);
  expect(approvalStateOf({ ...base, status: "answered", conflict: true, readOnly: true })).toBe("answered");
});

test("approval: locked states refuse answers; open/paused/conflict accept", () => {
  expect(approvalLocked("open")).toBe(false);
  expect(approvalLocked("paused")).toBe(false);
  expect(approvalLocked("conflict")).toBe(false);
  for (const state of ["expired", "submitting", "readonly", "answered", "timeout", "cancelled"] as const) {
    expect(approvalLocked(state)).toBe(true);
  }
});

test("approval: answer / skip / prompt / pause / resume transitions and effects", () => {
  const answer = approvalMachine.transition("open", { type: "answer", decisionId: "d", optionId: "approve" });
  expect(answer.state).toBe("submitting");
  expect(answer.effects).toEqual([{ type: "answer", decisionId: "d", optionId: "approve" }]);
  expect(approvalMachine.transition("open", { type: "skip", decisionId: "d" }).effects).toEqual([
    { type: "answer", decisionId: "d", optionId: "", skip: true },
  ]);
  const prompt = approvalMachine.transition("open", { type: "submit-prompt", decisionId: "d", text: "  yes  " });
  expect(prompt.state).toBe("submitting");
  expect(prompt.effects[0]).toEqual({ type: "submit-prompt", decisionId: "d", text: "  yes  " });
  expect(approvalMachine.transition("open", { type: "submit-prompt", decisionId: "d", text: "   " }).effects).toEqual([]);
  for (const state of ["answered", "timeout", "cancelled", "readonly", "expired", "submitting"] as const) {
    expect(approvalMachine.transition(state, { type: "answer", decisionId: "d", optionId: "approve" }).effects).toEqual([]);
  }
  const pause = approvalMachine.transition("open", { type: "pause", decisionId: "d", sessionId: "s" });
  expect(pause.state).toBe("paused");
  expect(pause.effects[0]).toEqual({ type: "adjust-deadline", decisionId: "d", mode: "pause", sessionId: "s" });
  expect(approvalMachine.transition("paused", { type: "resume", decisionId: "d", sessionId: "s" }).effects[0]).toEqual({
    type: "adjust-deadline", decisionId: "d", mode: "resume", sessionId: "s",
  });
  expect(approvalMachine.transition("conflict", { type: "answer", decisionId: "d", optionId: "approve" }).state).toBe("submitting");
  const events: ApprovalEvent[] = [
    { type: "answer", decisionId: "d", optionId: "approve" },
    { type: "pause", decisionId: "d", sessionId: "s" },
    { type: "resume", decisionId: "d", sessionId: "s" },
    { type: "skip", decisionId: "d" },
    { type: "submit-prompt", decisionId: "d", text: "x" },
    { type: "facts", facts: { status: "open", paused: false, expired: false, submitting: false, readOnly: false, conflict: false } },
  ];
  expect(events.map((event) => event.type).sort()).toEqual([...approvalMachine.events].sort());
});

test("batch question: answerable / locked / disabled", () => {
  const base = { open: true, answered: false, submitting: false, readOnly: false };
  expect(batchQuestionStateOf(base)).toBe("answerable");
  expect(batchQuestionStateOf({ ...base, answered: true })).toBe("locked");
  expect(batchQuestionStateOf({ ...base, open: false })).toBe("disabled");
  expect(batchQuestionStateOf({ ...base, submitting: true })).toBe("disabled");
  expect(batchQuestionStateOf({ ...base, readOnly: true })).toBe("disabled");
  expect([...BATCH_QUESTION_STATES]).toEqual(["answerable", "locked", "disabled"]);
});

test("composer: disabled/stopping/sending/busy/idle-ready/idle-empty", () => {
  type ComposerFacts = Parameters<typeof composerStateOf>[0];
  const base: ComposerFacts = {
    enabled: true, send: true, readOnly: false, busy: false, stopping: false, sending: false,
    commandSubmitting: false, hasContent: false, guide: true, mode: "queue",
  };
  const cases: Array<[Partial<ComposerFacts>, string]> = [
    [{ enabled: false }, "disabled"],
    [{ send: false }, "disabled"],
    [{ readOnly: true }, "disabled"],
    [{ stopping: true }, "stopping"],
    [{ sending: true, busy: true }, "sending"],
    [{ commandSubmitting: true }, "sending"],
    [{ busy: true, mode: "queue" }, "busy-queue"],
    [{ busy: true, mode: "guide" }, "busy-guide"],
    [{ busy: true, mode: "guide", guide: false }, "busy-queue"],
    [{ hasContent: true }, "idle-ready"],
    [{}, "idle-empty"],
  ];
  for (const [overrides, expected] of cases) expect(composerStateOf({ ...base, ...overrides }) as string).toBe(expected);
  expect([...COMPOSER_STATES]).toEqual([
    "disabled", "stopping", "sending", "busy-guide", "busy-queue", "idle-ready", "idle-empty",
  ]);
});

test("composer: submit/stop/mode events and can-send gate", () => {
  type ComposerFacts = Parameters<typeof composerStateOf>[0];
  const base: ComposerFacts = {
    enabled: true, send: true, readOnly: false, busy: false, stopping: false, sending: false,
    commandSubmitting: false, hasContent: true, guide: true, mode: "queue",
  };
  expect(composerCanSend(base)).toBe(true);
  expect(composerCanSend({ ...base, hasContent: false })).toBe(false);
  expect(composerCanSend({ ...base, readOnly: true })).toBe(false);
  expect(composerCanSend({ ...base, sending: true })).toBe(false);
  expect(composerMachine.transition("idle-ready", { type: "submit" }).effects).toEqual([{ type: "submit" }]);
  expect(composerMachine.transition("disabled", { type: "submit" }).effects).toEqual([]);
  expect(composerMachine.transition("sending", { type: "submit" }).effects).toEqual([]);
  expect(composerMachine.transition("busy-queue", { type: "stop" }).effects).toEqual([{ type: "stop" }]);
  expect(composerMachine.transition("idle-empty", { type: "stop" }).effects).toEqual([]);
  expect(composerMachine.transition("busy-queue", { type: "mode", mode: "guide" }).effects).toEqual([{ type: "set-mode", mode: "guide" }]);
  const events: ComposerEvent[] = [
    { type: "facts", facts: base }, { type: "mode", mode: "guide" }, { type: "submit" }, { type: "stop" },
  ];
  expect(events.map((event) => event.type)).toEqual([...composerMachine.events]);
});

test("queue preview: hidden / queued / frozen", () => {
  const cases: Array<[QueueFacts, QueueState]> = [
    [{ items: [] }, "hidden"],
    [{ items: [{ requestId: "a", text: "x", delivery: "guide" }] }, "hidden"],
    [{ items: [{ requestId: "a", text: "x", delivery: "queue" }] }, "queued"],
    [{ items: [{ requestId: "a", text: "x", delivery: "queue", frozen: true }] }, "frozen"],
  ];
  for (const [facts, expected] of cases) expect(queueStateOf(facts) as string).toBe(expected);
  expect([...QUEUE_STATES]).toEqual(["hidden", "queued", "frozen"]);
});

test("command menu: loading / error / empty / nomatch / ready and pick guards", () => {
  expect(commandMenuStateOf({ loading: true, error: null, hasCatalog: false, catalogCount: 0, matchCount: 0 })).toBe("loading");
  expect(commandMenuStateOf({ loading: false, error: "boom", hasCatalog: false, catalogCount: 0, matchCount: 0 })).toBe("error");
  expect(commandMenuStateOf({ loading: false, error: null, hasCatalog: true, catalogCount: 0, matchCount: 0 })).toBe("empty");
  expect(commandMenuStateOf({ loading: false, error: null, hasCatalog: true, catalogCount: 2, matchCount: 0 })).toBe("nomatch");
  expect(commandMenuStateOf({ loading: false, error: null, hasCatalog: true, catalogCount: 2, matchCount: 1 })).toBe("ready");
  expect(commandMenuStateOf({ loading: true, error: null, hasCatalog: true, catalogCount: 2, matchCount: 1 })).toBe("ready");
  expect([...COMMAND_MENU_STATES]).toEqual(["loading", "error", "empty", "nomatch", "ready"]);
  expect(commandMenuMachine.transition("ready", { type: "pick", name: "compact", available: true, busy: false }).effects).toEqual([
    { type: "pick", name: "compact" },
  ]);
  expect(commandMenuMachine.transition("ready", { type: "pick", name: "compact", available: false, busy: false }).effects).toEqual([]);
  expect(commandMenuMachine.transition("ready", { type: "pick", name: "compact", available: true, busy: true }).effects).toEqual([]);
  expect(commandMenuMachine.transition("error", { type: "retry" }).effects).toEqual([{ type: "retry" }]);
  const events: CommandMenuEvent[] = [
    { type: "facts", facts: { loading: false, error: null, hasCatalog: true, catalogCount: 1, matchCount: 1 } },
    { type: "pick", name: "x", available: true, busy: false },
    { type: "retry" },
  ];
  expect(events.map((event) => event.type)).toEqual([...commandMenuMachine.events]);
});

test("command form: closed / editing / invalid / executing / error and execute guards", () => {
  expect(commandFormStateOf({ open: false, fieldErrors: 0, error: "", executing: false })).toBe("closed");
  expect(commandFormStateOf({ open: true, fieldErrors: 0, error: "", executing: false })).toBe("editing");
  expect(commandFormStateOf({ open: true, fieldErrors: 1, error: "", executing: false })).toBe("invalid");
  expect(commandFormStateOf({ open: true, fieldErrors: 0, error: "", executing: true })).toBe("executing");
  expect(commandFormStateOf({ open: true, fieldErrors: 0, error: "denied", executing: false })).toBe("error");
  expect([...COMMAND_FORM_STATES]).toEqual(["closed", "editing", "invalid", "executing", "error"]);
  expect(commandFormMachine.transition("editing", { type: "execute" }).effects).toEqual([{ type: "execute" }]);
  expect(commandFormMachine.transition("closed", { type: "execute" }).effects).toEqual([]);
  expect(commandFormMachine.transition("executing", { type: "execute" }).effects).toEqual([]);
  expect(commandFormMachine.transition("editing", { type: "cancel" }).effects).toEqual([{ type: "cancel" }]);
  expect(commandFormMachine.transition("executing", { type: "cancel" }).effects).toEqual([]);
});

test("completion menu: closed / loading / empty / error / ready and pick effects", () => {
  const base = { active: true, current: true, loading: false, error: null, total: 2 };
  expect(completionStateOf({ ...base, active: false })).toBe("closed");
  expect(completionStateOf({ ...base, loading: true, total: 0 })).toBe("loading");
  expect(completionStateOf({ ...base, error: "failed" })).toBe("error");
  expect(completionStateOf({ ...base, current: false })).toBe("closed");
  expect(completionStateOf({ ...base, total: 0 })).toBe("empty");
  expect(completionStateOf(base)).toBe("ready");
  expect([...COMPLETION_STATES]).toEqual(["closed", "loading", "empty", "error", "ready"]);
  const picked: string[] = [];
  const next = completionMachine.transition("ready", { type: "pick", insert: "deploy-flow" });
  runEffects(next.effects, { run: (effect) => picked.push(effect.insert) });
  expect(picked).toEqual(["deploy-flow"]);
});

test("model picker: closed/open/loading/empty/error/surface-confirm/switching and guards", () => {
  const base = { open: true, switching: false, pendingConfirm: false, registryLoaded: true, registryError: "", selectableCount: 2 };
  expect(modelPickerStateOf({ ...base, open: false })).toBe("closed");
  expect(modelPickerStateOf({ ...base, registryLoaded: false })).toBe("loading");
  expect(modelPickerStateOf({ ...base, registryError: "down", selectableCount: 0 })).toBe("error");
  expect(modelPickerStateOf({ ...base, selectableCount: 0 })).toBe("empty");
  expect(modelPickerStateOf({ ...base, pendingConfirm: true })).toBe("surface-confirm");
  expect(modelPickerStateOf({ ...base, switching: true })).toBe("switching");
  expect(modelPickerStateOf({ ...base, registryError: "down", selectableCount: 2 })).toBe("open");
  expect([...MODEL_PICKER_STATES]).toEqual(["closed", "open", "loading", "empty", "error", "surface-confirm", "switching"]);
  expect(modelChipStateOf({ hasSessionSelection: true })).toBe("session-selection");
  expect(modelChipStateOf({ hasSessionSelection: false })).toBe("tenant-default");
  expect(modelChipMachine.transition("tenant-default", { type: "press" }).effects).toEqual([{ type: "open-picker" }]);
  expect([...MODEL_CHIP_STATES]).toEqual(["tenant-default", "session-selection"]);
  expect(modelPickerMachine.transition("closed", { type: "open" }).effects).toEqual([{ type: "load-registry" }]);
  expect(modelPickerMachine.transition("loading", { type: "select", modelId: "m", providerId: "p" }).effects).toEqual([]);
  expect(modelPickerMachine.transition("open", { type: "select", modelId: "m", providerId: "p" }).effects).toEqual([
    { type: "select", modelId: "m", providerId: "p" },
  ]);
  expect(modelPickerMachine.transition("open", { type: "confirm-switch" }).effects).toEqual([]);
  expect(modelPickerMachine.transition("surface-confirm", { type: "confirm-switch" })).toEqual({
    state: "switching",
    effects: [{ type: "confirm-switch" }],
  });
  expect(modelPickerMachine.transition("surface-confirm", { type: "cancel-switch" })).toEqual({
    state: "open",
    effects: [{ type: "cancel-switch" }],
  });
  const events: ModelPickerEvent[] = [
    { type: "facts", facts: { ...base, selectableCount: 1 } },
    { type: "open" }, { type: "close" }, { type: "select", modelId: "m", providerId: "p" },
    { type: "confirm-switch" }, { type: "cancel-switch" }, { type: "reset" },
  ];
  expect(events.map((event) => event.type)).toEqual([...modelPickerMachine.events]);
});

test("attachment row: loading/forbidden/error/file-forbidden/thumbnail states/ready", () => {
  const base = {
    status: "ready" as "loading" | "ready" | "forbidden" | "error",
    access: "ok" as "checking" | "ok" | "forbidden" | "error",
    isImage: false,
    hasThumbSource: false,
    thumbStatus: undefined as undefined,
    thumbLoaded: false,
    thumbFailed: false,
  };
  const cases: Array<[Parameters<typeof attachmentStateOf>[0], string]> = [
    [{ ...base, status: "loading" }, "loading"],
    [{ ...base, status: "forbidden" }, "forbidden"],
    [{ ...base, status: "error" }, "error"],
    [{ ...base, access: "forbidden" }, "file-forbidden"],
    [{ ...base, isImage: true, hasThumbSource: true, access: "checking" }, "thumb-pending"],
    [{ ...base, isImage: true, hasThumbSource: true, thumbLoaded: true }, "thumb-ready"],
    [{ ...base, isImage: true, hasThumbSource: true, thumbFailed: true }, "thumb-failed"],
    [{ ...base, isImage: true, thumbStatus: "failed" as never }, "thumb-failed"],
    [{ ...base, isImage: true, thumbStatus: "none" as never }, "thumb-none"],
    [base, "ready"],
  ];
  for (const [facts, expected] of cases) expect(attachmentStateOf(facts) as string).toBe(expected);
  expect([...ATTACHMENT_STATES]).toEqual([
    "loading", "forbidden", "error", "file-forbidden", "thumb-pending", "thumb-ready", "thumb-failed", "thumb-none", "ready",
  ]);
  expect(attachmentStateOf({ ...base, access: "forbidden", isImage: true, hasThumbSource: true, thumbLoaded: true })).toBe("file-forbidden");
  const events: AttachmentEvent[] = [
    { type: "facts", facts: base },
    { type: "retry" },
    { type: "download", fileId: "f" },
    { type: "open-result", opened: false, note: "no app" },
  ];
  expect(events.map((event) => event.type)).toEqual([...attachmentMachine.events]);
  expect(attachmentMachine.transition("ready", { type: "download", fileId: "f" }).effects).toEqual([{ type: "download", fileId: "f" }]);
  expect(attachmentMachine.transition("file-forbidden", { type: "download", fileId: "f" }).effects).toEqual([]);
  expect(attachmentMachine.transition("ready", { type: "open-result", opened: false, note: "no app" }).effects).toEqual([
    { type: "note", note: "no app" },
  ]);
});

test("message markdown: streaming / settled", () => {
  expect(messageResponseStateOf({ streaming: true })).toBe("streaming");
  expect(messageResponseStateOf({ streaming: false })).toBe("settled");
  expect([...MESSAGE_RESPONSE_STATES]).toEqual(["streaming", "settled"]);
});
