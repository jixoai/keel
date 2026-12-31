// Workspace-chat domain runtime seam (issue #717, change keel-ui-composition).
//
// The doctrine contract (`../runtime`) owns `createWeightController` for
// machines whose state moves purely by events. The workspace-chat Weights
// derive their UI state from the store's projected facts (the projection is
// the single source of truth), so this module adds
// `createDerivedController`: the state getter reads the derived state
// while `dispatch` runs the pure transition from it, hands effects to the
// injected port and records the last rejection code. It carries no transition
// logic of its own.
//
// The module is also the domain's single view seam for ephemeral values that
// are *values, not machine states*: the composer input text, attachment chips,
// measured pane widths, fold maps and per-row hover/access probes. They live
// here as module-level signals keyed by row identity so no Weight component
// declares a local `signal` of its own (the composition lint catches any
// `signal(` in a Weight component; this runtime seam is the documented
// exception, matching the settings/board domain runtimes).
import { signal, type Signal } from "nsh";
import type { RichEditorSession } from "nsh/base";
import type { CommandValues } from "../../data/commands";
import type { CommandView, Delivery, ScrollState } from "../../data/contract";
import type { PendingAttachment } from "../../data/store";
import type { AttachmentAccess } from "../../data/attachments";
import type { WeightEffect, WeightMachine, WeightPort, WeightStep } from "../types";
import { runWeightEffects, stepWeight } from "../runtime";

export { createWeightController, foldWeight, runWeightEffects, stepWeight } from "../runtime";

export interface DerivedWeightController<State extends string, Event> {
  readonly state: () => State;
  readonly error: () => string | undefined;
  readonly dispatch: (event: Event) => WeightStep<State>;
}

/** A controller whose state is derived from real facts; dispatch transitions
 * from the derived state and forwards effects to the injected port. */
export function createDerivedController<State extends string, Event>(
  machine: WeightMachine<State, Event>,
  read: () => State,
  port?: WeightPort,
): DerivedWeightController<State, Event> {
  const lastError = signal<string | undefined>(undefined);
  const dispatch = (event: Event): WeightStep<State> => {
    const step = stepWeight(machine, read(), event);
    lastError.set(step.error);
    runWeightEffects(step.effects, port);
    return step;
  };
  return { state: read, error: () => lastError(), dispatch };
}

/** A port that ignores effects (preview/tests that assert render only). */
export const silentPort = (): WeightPort => ({});

// ---------------------------------------------------------------------------
// Composer view-state (one shared composer surface)
// ---------------------------------------------------------------------------

export const composerDraft = signal("");
export const composerMode = signal<Delivery>("queue");
export const composerAttachments = signal<PendingAttachment[]>([]);
export const composerInputHeight = signal(0);
export const composerSending = signal(false);
export const composerPrefillTick = signal(0);
export const composerWidth = signal(0);
export const composerCompletionDismissedAt = signal(0);
export const composerCommandFormCommand = signal<CommandView | null>(null);
export const composerCommandValues = signal<CommandValues>({});
export const composerCommandErrors = signal<Record<string, string>>({});
export const composerCommandFormError = signal<string>("");
export const composerCommandSubmitting = signal(false);
export const composerCommandLaunch = signal<{ name: string; nonce: number } | null>(null);

// ---------------------------------------------------------------------------
// Conversation view-state
// ---------------------------------------------------------------------------

export const conversationSubmitting = signal<Record<string, boolean>>({});
export const conversationNow = signal(Date.now());
export const conversationScroll = signal<ScrollState>({ intent: "following", offset: 0 });
export const conversationSentinelVisible = signal<{ head: boolean; tail: boolean }>({ head: false, tail: false });
export const conversationTranscriptFocused = signal(false);
export const conversationOverflowing = signal(false);
export const conversationScrollRestored = signal<string | null>(null);
export const conversationInitialScrollApplied = signal<string | null>(null);
export const conversationPaneWidth = signal(0);
export const conversationViewportHeight = signal(0);
export const conversationLoadingOlder = signal(false);
export const conversationLoadingNewer = signal(false);
/** Non-reactive infrastructure handles for the conversation panel: measured
 * sentinel row heights (scroll fallback) and the in-flight detached-scroll
 * restore. They are handles, not rendered state; keeping them here leaves the
 * Weight component free of module-level mutable flags. */
export interface ConversationRuntimeState {
  sentinelHeights: { head: number; tail: number };
  pendingRestore: { sessionId: string; offset: number; tries: number } | null;
}
export const conversationRuntime: ConversationRuntimeState = {
  sentinelHeights: { head: 0, tail: 0 },
  pendingRestore: null,
};

/** Non-reactive infrastructure handles for the composer: the account epoch
 * guard, the rich-editor session and its write echo guard, and the menu-open
 * catalog load tracker. These are handles/timers, not rendered state. */
export interface ComposerRuntimeState {
  epoch: number;
  applyingRichDraft: boolean;
  richSession: RichEditorSession | null;
  lastMenuOpen: boolean;
  menuLoadSession: string | null;
  menuLoadTimer: number | undefined;
}
export const composerRuntime: ComposerRuntimeState = {
  epoch: 0,
  applyingRichDraft: false,
  richSession: null,
  lastMenuOpen: false,
  menuLoadSession: null,
  menuLoadTimer: undefined,
};

/** The command-menu open tracker (module-level in the composer before the
 * Weight split: one catalog read per menu opening, not per keystroke). */
export const composerMenuRuntime: { lastOpen: boolean; loadSession: string | null; loadTimer: number | undefined } = {
  lastOpen: false,
  loadSession: null,
  loadTimer: undefined,
};

/** The rich editor instance is made once, lazily, and only for drawn hosts. */
export const composerEditorRuntime: { session: RichEditorSession | null } = { session: null };

/** The copy-confirmation timer handle (one shared confirmation at a time). */
export const copyRuntime: { timer: number | undefined } = { timer: undefined };

// ---------------------------------------------------------------------------
// Messages / approval view-state
// ---------------------------------------------------------------------------

export const expandedTools = signal<Record<string, boolean>>({});
export const expandedThinking = signal<Record<string, boolean>>({});
export const expandedToolsDetails = signal<Record<string, boolean>>({});
export const expandedFamilies = signal<Record<string, boolean>>({});
export const expandedSegments = signal<Record<string, boolean>>({});
export const expandedTurnErrors = signal<Record<string, boolean>>({});
export const approvalCursor = signal<Record<string, number>>({});
export const copiedKey = signal<string | null>(null);
export const hoveredTurn = signal<string | null>(null);
export const localRunStart = signal<{ key: string; at: number } | null>(null);
/** Approval card prompt drafts, keyed by decision id (orame row). */
export const approvalPromptDrafts = signal<Record<string, string>>({});
export const approvalRevealed = signal<Record<string, boolean>>({});
export const approvalPausedByTyping = signal<Record<string, boolean>>({});
export const approvalResumeWhenIdle = signal<Record<string, boolean>>({});
export const approvalCardNarrow = signal<Record<string, boolean>>({});
/** Batch question text drafts, keyed by `${decisionId}:${questionId}`. */
export const batchQuestionDrafts = signal<Record<string, string>>({});

// ---------------------------------------------------------------------------
// Attachment row view-state (keyed by projection cache key)
// ---------------------------------------------------------------------------

export const attachmentThumbTickets = signal<Record<string, string>>({});
export const attachmentThumbLoadedFor = signal<Record<string, string | null>>({});
export const attachmentThumbErrors = signal<Record<string, { src: string; code?: string } | null>>({});
export const attachmentOpenNotes = signal<Record<string, string | null>>({});
export const attachmentAccess = signal<Record<string, AttachmentAccess>>({});
export const attachmentAccessProbeFor = signal<Record<string, string | null>>({});
export const attachmentThumbPolls = signal<Record<string, number>>({});
export const attachmentThumbExhausted = signal<Record<string, boolean>>({});

// ---------------------------------------------------------------------------
// Model picker view-state
// ---------------------------------------------------------------------------

export const modelPickerOpen = signal(false);
export const modelPickerErrorDetailOpen = signal(false);
/** The composer access-mode control's last refused write message (change
 * keel-composer-model-context-access, #745); cleared on the next accepted
 * write or session open. A value, not a machine state. */
export const composerAccessModeError = signal<string | undefined>(undefined);
export const modelPickerPendingSwitch = signal<{
  modelId: string;
  providerId: string;
  level?: string;
  reason: string;
  surface: string;
} | null>(null);

// ---------------------------------------------------------------------------
// Command invocation view-state (keyed by request id)
// ---------------------------------------------------------------------------

export const commandInvocationExpanded = signal<Record<string, boolean>>({});
export const commandInvocationCopied = signal<string | null>(null);

// ---------------------------------------------------------------------------
// Session freeze dialog view-state (one dialog surface)
// ---------------------------------------------------------------------------

export interface FreezeRequest {
  sessionId: string;
  title: string;
  /** True when the session is frozen now, so the action is unfreeze. */
  frozen: boolean;
}
export const sessionFreezeRequest = signal<FreezeRequest | null>(null);
export const sessionFreezeReason = signal("");
export const sessionFreezeError = signal<string | null>(null);
export const sessionFreezeBusy = signal(false);

/** Map helper: set/remember one keyed record entry. */
export function updateRecord<T>(cell: Signal<Record<string, T>>, key: string, value: T): void {
  cell.update((map) => ({ ...map, [key]: value }));
}

export type { WeightEffect, WeightMachine, WeightPort, WeightStep };
