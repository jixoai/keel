// Conversation projection: keel committed events -> ConversationView.
//
// This file is the queue/guide state machine described in
// docs/CHAT-SURFACE.md. It is pure: no timers, no fetch, no DOM, no clock
// except the injectable `now` used for optimistic inputs. The same event
// fixture always produces the same view (byte-identical JSON).

import type {
  CommandInvocationView,
  ConnectionState,
  ConversationView,
  DecisionView,
  Delivery,
  InputView,
  PendingInputView,
  QueueItemView,
  TextCitationView,
  UnknownAttachmentView,
  ToolCallView,
  TurnOrigin,
  TurnStatus,
  TurnView,
  WebSearchView,
  WireEvent,
  WorkSegment,
} from "./types";
import {
  asArray,
  asRecord,
  EARLIEST_PLAUSIBLE_MS,
  outcomeForStopReason,
  parseAssistantMessage,
  parseCommandInvoked,
  parseCompaction,
  parseDecision,
  parseRunFinished,
  parseToolResult,
  parseUserMessage,
  plausibleTimestamp,
  str,
  isTurnBoundaryEvent,
} from "./events";

export const DEFAULT_WINDOW_TURNS = 200;
/** Initial-load / per-page turn count for the windowed streaming mode
 * (jixoai/keel#681): first paint loads one page, and each sentinel-driven
 * load-more fetches another page of this many turn boundaries. */
export const DEFAULT_PAGE_TURNS = 100;
const KNOWN_REQUESTS_LIMIT = 10_000;
const GAP_BUFFER_LIMIT = 4_096;
const NOTE_LIMIT = 500;
/** The newest command rows a view keeps. Commands are idle-only user actions;
 * an old one is history, not the running conversation. */
const COMMAND_LIMIT = 200;

export type ApplyResult = "applied" | "duplicate" | "buffered";

export interface ProjectionOptions {
  sessionId: string;
  /** Retained sliding-window size in turns (0 = unbounded). Default 200.
   * In windowed mode the engine keeps a retained cap of at least two pages so
   * a prepended older page never evicts the page the reader is looking at. */
  windowTurns?: number;
  /** Windowed-mode page size in turns (initial load / load-more step).
   * Default 100 (jixoai/keel#681). */
  pageTurns?: number;
  /** Called when turns leave the retained window (either direction) so a host
   * can release its own per-turn indexes (attachments, MCP tool results). */
  onEvictedTurns?: (turnIds: string[]) => void;
  /** Clock for optimistic createdAt. Default Date.now. */
  now?: () => number;
  /** Diagnostics hook for malformed payloads (never throws out of apply). */
  onError?: (event: WireEvent, error: unknown) => void;
  /**
   * Called for every event that actually lands in the projection, whichever
   * path applied it: a direct `apply`, an `applyMany` page, or the flush of
   * events that were buffered behind a gap. The engine uses it to clear a
   * displayed partial when a committed boundary arrives on any of those paths;
   * the per-call apply result alone misses resync pages and gap flushes.
   */
  onApplied?: (event: WireEvent) => void;
}

export interface WindowHydrateOptions {
  /** 1-based ordinal of the window's first turn (display only). */
  firstOrdinal?: number;
  /** Which side of the cap to keep when the rebuilt window overflows:
   * "newest" (default, live growth / newer pages) or "oldest" (an older page
   * was prepended and the newest closed turns leave the window). */
  keep?: "newest" | "oldest";
  /** Keep the host-owned pending card stack and decision rows across the
   * rebuild (the windowed engine always sets this). Default false: like
   * hydrate(), only optimistic inputs survive. */
  preserveHostState?: boolean;
  /** Absolute 1-based ordinal per turn-boundary event seq, derived from a
   * server page's `firstOrdinal`/`lastOrdinal` metadata (jixoai/keel#687 P2).
   * Retained turns keep their previous ordinal; page turns take the server's
   * exact ordinal instead of replay positions. */
  ordinalsBySeq?: ReadonlyMap<number, number>;
  /** Highest turn ordinal known to exist in the session (server metadata).
   * Turns observed beyond the known set (live frames / resync) number from
   * it, so an open-tail slide or gap refill never duplicates ordinals. */
  knownTurnCount?: number;
}

interface PendingInput {
  view: InputView;
  /** What the client asked for (for downgrade detection). */
  requestedDelivery: Delivery;
  /** Explicit user "send now" reservation (queue head promotion). */
  immediate: boolean;
  /** Submitted while a run was active (origin hint: queue_drain). */
  wasBusyAtSubmit: boolean;
  /** The input's attachment references (raw objects; the UI indexes them). */
  attachments?: unknown[];
  /** `input.edit` marker: the card is being edited and freezes itself and
   * every later pending card. Server truth; never inferred locally. */
  editing?: boolean;
  /** The server projection's own createdAt (`pendingInputs[]`). Published
   * verbatim; a card known only from live events keeps it absent, so the view
   * never presents the local clock (or a seq) as a submission time. */
  serverCreatedAt?: number;
}

interface ToolCallEntry {
  turn: TurnView;
  segment: WorkSegment;
  call: ToolCallView;
}

function isOpen(status: TurnStatus): boolean {
  return status === "running" || status === "settling";
}

function terminalStatus(stopReason: string): TurnStatus {
  const outcome = outcomeForStopReason(stopReason);
  return outcome === "completed" ? "completed" : outcome === "interrupted" ? "interrupted" : "failed";
}

function payloadNote(payload: unknown): string | undefined {
  const p = asRecord(payload);
  const text =
    str(p.note) ??
    str(p.summary) ??
    str(p.status) ??
    str(p.phase) ??
    str(p.type) ??
    str(p.message) ??
    str(p.reason);
  if (text !== undefined) return text.slice(0, NOTE_LIMIT);
  try {
    const json = JSON.stringify(payload);
    return json === undefined ? undefined : json.slice(0, NOTE_LIMIT);
  } catch {
    return undefined;
  }
}

export class ConversationProjection {
  readonly sessionId: string;
  private windowTurns: number;
  readonly pageTurns: number;
  private readonly onEvictedTurns?: (turnIds: string[]) => void;
  private readonly now: () => number;
  private readonly onError?: (event: WireEvent, error: unknown) => void;
  private readonly onApplied?: (event: WireEvent) => void;

  private turns: TurnView[] = [];
  private readonly turnById = new Map<string, TurnView>();
  /** Creation seq of each turn (the event that materialised it); used to cut
   * the retained event window when a turn leaves the window. */
  private readonly turnStartSeqById = new Map<string, number>();
  /** Exclusive seq bound of the retained window when the newest turns were
   * dropped by an older-page slide (0 = the window reaches the session tail). */
  private newestRetainedExclusive = 0;
  private readonly toolCallIndex = new Map<string, ToolCallEntry>();
  private readonly inputsBySeq = new Map<number, InputView>();
  private readonly inputByRequest = new Map<string, InputView>();
  private readonly pending = new Map<string, PendingInput>();
  private pendingOrder: string[] = [];
  private decisions: DecisionView[] = [];
  private readonly decisionById = new Map<string, DecisionView>();
  private readonly optimisticAnswerIds = new Set<string>();
  private commands: CommandInvocationView[] = [];
  /** The server's frozen set (from `pendingInputs[]`), used as a view override
   * until a live edit/withdraw fact makes the local derivation current. */
  private serverFrozen = new Set<string>();
  private readonly commandByRequest = new Map<string, CommandInvocationView>();

  private lastSeqValue = 0;
  private ordinal = 0;
  /** Highest session turn ordinal known from server page metadata (0 = no
   * absolute metadata; the legacy sequential numbering applies). Display-only;
   * never affects projection semantics. */
  private ordinalFloor = 0;
  /** Committed non-guide `user.message` boundary seq -> absolute server turn
   * ordinal (jixoai/keel#687 review). Populated from page metadata at every
   * hydrate and from live boundary arrivals; turns anchored to a boundary use
   * their mapped ordinal, unanchored/synthetic turns never consume one. */
  private readonly boundaryOrdinals = new Map<number, number>();
  /** Next non-session display ordinal for turns that are not session turn
   * boundaries (manual_compact maintenance turns, unanchored turns). Negative
   * and decreasing so it can never collide with a session ordinal. */
  private syntheticOrdinalValue = 0;
  /** Replay-time retained ordinals passed into hydrateWindow. */
  private replayPreviousOrdinals: ReadonlyMap<string, number> | null = null;
  /** Implicit single-segment page (no boundary events) ordinal for the first
   * turn materialized during replay; 0 = none. */
  private replayImplicitOrdinal = 0;

  private stoppingValue = false;
  private stopRequestedByUser = false;
  private pausedAfterStopValue = false;
  private compactionActive = false;
  private goalActive = false;

  private connectionStatus: ConnectionState["status"] = "closed";

  private gapBuffer = new Map<number, WireEvent>();
  private gapDetected = false;
  private replaying = false;

  private readonly knownRequests = new Set<string>();
  private knownRequestOrder: string[] = [];

  constructor(opts: ProjectionOptions) {
    if (!opts.sessionId) throw new Error("chat-surface: sessionId is required");
    this.sessionId = opts.sessionId;
    this.windowTurns = opts.windowTurns ?? DEFAULT_WINDOW_TURNS;
    this.pageTurns = opts.pageTurns && opts.pageTurns > 0 ? Math.floor(opts.pageTurns) : DEFAULT_PAGE_TURNS;
    this.onEvictedTurns = opts.onEvictedTurns;
    this.now = opts.now ?? (() => Date.now());
    this.onError = opts.onError;
    this.onApplied = opts.onApplied;
  }

  get lastSeq(): number {
    return this.lastSeqValue;
  }

  get stopping(): boolean {
    return this.stoppingValue;
  }

  get pausedAfterStop(): boolean {
    return this.pausedAfterStopValue;
  }

  // ---------------------------------------------------------------------
  // Apply
  // ---------------------------------------------------------------------

  /**
   * Applies one committed event. Idempotent by (sessionId, seq): the engine is
   * scoped to one session, the watermark is the seq. Events that arrive after a
   * gap are buffered until the gap is filled (see needsResync()).
   */
  apply(event: WireEvent): ApplyResult {
    const seq = event?.seq;
    if (typeof seq !== "number" || !Number.isFinite(seq) || seq <= 0) return "duplicate";
    if (seq <= this.lastSeqValue) return "duplicate";
    if (this.newestRetainedExclusive > 0 && seq >= this.newestRetainedExclusive) {
      // The retained window stops below this seq (a prepended older page
      // dropped newer turns). An event at or beyond the cut belongs to the
      // newer side that loadNewer pages in turn-aligned order; a raw tail
      // frame crossing the cut is ignored here rather than stretched over
      // the missing turns (the host loads the newer page before following
      // live again). It is not a gap: returning "duplicate" leaves the
      // projection's watermark and gap buffer untouched.
      //
      // The one retained turn that may sit beyond the cut is a running/open
      // tail turn kept across the sliding gap (open turns are never evicted):
      // its own live frames must still land on that turn instead of being
      // dropped as beyond-the-cut events. A user.message while a turn is open
      // only queues a pending card (no new turn is spliced in).
      const openTailStart = this.retainedOpenTailStartSeq();
      if (openTailStart === 0 || seq < openTailStart) return "duplicate";
    }
    if (this.lastSeqValue > 0 && seq > this.lastSeqValue + 1) {
      if (this.gapBuffer.size < GAP_BUFFER_LIMIT) this.gapBuffer.set(seq, event);
      this.gapDetected = true;
      return "buffered";
    }
    this.applyOrdered(event);

    // Flush whatever became contiguous.
    for (;;) {
      const next = this.gapBuffer.get(this.lastSeqValue + 1);
      if (!next) break;
      this.gapBuffer.delete(this.lastSeqValue + 1);
      this.applyOrdered(next);
    }
    if (this.gapBuffer.size === 0) this.gapDetected = false;
    return "applied";
  }

  /** Applies a batch in seq order. Returns the number of newly applied events. */
  applyMany(events: readonly WireEvent[]): number {
    if (events.length === 0) return 0;
    const ordered = this.isAscending(events) ? events : [...events].sort((a, b) => a.seq - b.seq);
    let applied = 0;
    for (const event of ordered) {
      if (this.apply(event) === "applied") applied += 1;
    }
    return applied;
  }

  /** Applies one decision event the host synthesized from the durable decision
   * journal. Decisions are product-layer state, not event-log kinds, so their
   * seq is the journal's sequence and must not move the event watermark; the
   * row itself is idempotent by decisionId. */
  applyDecision(event: WireEvent): void {
    this.onDecision(event);
  }

  /**
   * Replaces the pending card stack with the server projection
   * (`GET /v1/sessions/{id}` → `pendingInputs[]`). This is the one entry point
   * for authoritative card state: it clears local guesses and rebuilds the
   * stack from the server's list, so a reconnect/reload cannot leave a phantom
   * card or lose an edited one.
   *
   * The server's `pendingInputs[]` means *unconsumed*, so the input of the
   * currently running turn is still in that list. A card attached to any turn
   * is already a conversation bubble and must never be resurrected into the
   * 待发送 stack (issue #656): skip every requestId whose input a turn owns
   * (`visibleInputs`) or that is already consumed.
   *
   * The input's seq is the server's ledger position; the projection's own
   * event watermark is untouched (a projection row is not an event).
   */
  hydratePending(inputs: readonly PendingInputView[], frozen: readonly string[] = []): void {
    this.pending.clear();
    this.pendingOrder = [];
    // The server's frozen set is kept as an override for the view: it is the
    // authority, and the marker derivation below reproduces it. A live card
    // fact clears the override (the derivation is then current).
    this.serverFrozen = new Set(frozen);
    for (const item of inputs) {
      const requestId = item.requestId;
      if (!requestId) continue;
      // A ledger-known input that a turn already owns (the running turn, or a
      // completed one) is transcript, not a pending card. `inputByRequest`
      // carries the consumed fact even after the turn ages out of the window.
      if (this.inputAttachedToTurn(requestId)) continue;
      const known = this.inputByRequest.get(requestId);
      if (known?.consumed) continue;
      const delivery = item.delivery === "guide" ? "guide" : "queue";
      const seq = item.seq > 0 ? item.seq : undefined;
      // Reuse the ledger's own InputView when one exists (a live user.message
      // already created it), so `inputsBySeq` and the pending card stay the
      // same object and a later consume marks the view the bubble renders.
      const view: InputView = known
        ? Object.assign(known, {
            seq: seq ?? known.seq,
            text: item.text,
            delivery,
            consumed: false,
            createdAt: item.createdAt ?? known.createdAt,
          })
        : {
            seq,
            requestId,
            text: item.text,
            delivery,
            consumed: false,
            createdAt: item.createdAt ?? 0,
          };
      if (seq !== undefined) this.inputsBySeq.set(seq, view);
      this.inputByRequest.set(requestId, view);
      this.pending.set(requestId, {
        view,
        requestedDelivery: view.delivery,
        immediate: item.immediate === true,
        wasBusyAtSubmit: false,
        ...(item.attachments !== undefined ? { attachments: item.attachments } : {}),
        ...(item.createdAt !== undefined ? { serverCreatedAt: item.createdAt } : {}),
        // Only the editing MARKER feeds the derivation. `frozen` is the
        // server's derived set: it says which cards must not be sent, never
        // which card is editing, so it cannot substitute for the marker (doing
        // that would freeze a card that merely sits after the editing one and
        // then wrongly mark it editing too).
        editing: item.editing === true,
      });
      this.pendingOrder.push(requestId);
      this.rememberRequest(requestId);
    }
  }

  /** True when a turn already owns this input (its conversation bubble). */
  private inputAttachedToTurn(requestId: string): boolean {
    for (const turn of this.turns) {
      for (const input of turn.visibleInputs) {
        if (input.requestId === requestId) return true;
      }
    }
    return false;
  }

  /** Applies one card fact the host already committed, without moving the event
   * watermark (the route's answer is not a ledger seq for this projection; the
   * stream lands the committed event separately and idempotently). */
  applyPendingCard(kind: "input.edit" | "input.withdraw", payload: Record<string, unknown>): void {
    const event = { seq: this.lastSeqValue, kind, payload };
    if (kind === "input.edit") this.onInputEdit(event);
    else this.onInputWithdraw(event);
  }

  /** True when a gap was observed and the host should list events after lastSeq. */
  needsResync(): boolean {
    return this.gapDetected;
  }

  // ---------------------------------------------------------------------
  // Optimistic local input
  // ---------------------------------------------------------------------

  // abandon drops an optimistic submission the transport never accepted. The
  // server never saw the requestId, so the card must disappear; leaving it
  // would show a queue item that can never be sent or cancelled.
  abandon(requestId: string): void {
    if (!requestId) return;
    this.removePending(requestId);
  }

  submit(text: string, delivery: Delivery, requestId: string, opts?: { immediate?: boolean }): InputView {
    if (!requestId) throw new Error("chat-surface: requestId is required");
    // A requestId that already reached the log is authoritative even after it
    // was consumed: a late retry must not create a phantom queue item.
    const known = this.inputByRequest.get(requestId);
    if (known) return known;
    const existing = this.pending.get(requestId);
    if (existing) return existing.view;

    const busy = this.isBusy();
    const immediate = opts?.immediate === true && busy;
    // A guide only exists while a stream is in flight. If the session is idle
    // or stopping, the server would degrade it; do the same locally so the UI
    // never shows a phantom "waiting for guide current task".
    const effective: Delivery = delivery === "guide" && (busy && !this.stoppingValue) ? "guide" : "queue";
    this.pausedAfterStopValue = false;

    const view: InputView = {
      requestId,
      text,
      delivery: effective,
      downgraded: delivery === "guide" && effective === "queue" ? true : undefined,
      consumed: false,
      createdAt: this.now(),
    };
    this.addPending({
      view,
      requestedDelivery: delivery,
      immediate,
      wasBusyAtSubmit: busy,
    });
    if (immediate) {
      // A "send now" reservation preempts the queue: it becomes the head so
      // display order and promotion order agree, and no other item can drain
      // while it waits for the stop barrier.
      this.movePendingToFront(requestId);
      this.stoppingValue = true;
      this.stopRequestedByUser = true;
      this.downgradePendingGuides();
    }
    return view;
  }

  // ---------------------------------------------------------------------
  // Stop
  // ---------------------------------------------------------------------

  /** Marks a user stop request; the barrier lifts only on run.finished. */
  requestStop(): boolean {
    if (!this.isBusy()) return false;
    this.stoppingValue = true;
    this.stopRequestedByUser = true;
    // Stop invalidates guide eligibility: pending guides fall back to queue
    // with their identity and order unchanged.
    this.downgradePendingGuides();
    return true;
  }

  /** Clears the post-stop auto-drain pause (explicit user resume). */
  resumeAutoDrain(): void {
    this.pausedAfterStopValue = false;
  }

  // ---------------------------------------------------------------------
  // Decisions
  // ---------------------------------------------------------------------

  /** Optimistically marks a decision answered; first answer wins. Host POSTs separately. */
  answerDecision(decisionId: string, answer: DecisionView["answer"]): boolean {
    const row = this.decisionById.get(decisionId);
    if (!row || row.status !== "open") return false;
    row.status = "answered";
    row.answer = answer;
    this.optimisticAnswerIds.add(decisionId);
    return true;
  }

  // ---------------------------------------------------------------------
  // Connection
  // ---------------------------------------------------------------------

  setConnection(status: ConnectionState["status"]): void {
    this.connectionStatus = status;
  }

  // ---------------------------------------------------------------------
  // Hydrate
  // ---------------------------------------------------------------------

  /**
   * Rebuilds the projection from a complete snapshot (events from seq 1, or at
   * least a self-consistent window). Optimistic inputs survive when the
   * snapshot does not already contain their requestId. The seq watermark never
   * moves backwards.
   */
  hydrate(events: readonly WireEvent[]): void {
    const optimistic: PendingInput[] = [];
    const previousLast = this.lastSeqValue;
    for (const requestId of this.pendingOrder) {
      const pending = this.pending.get(requestId);
      if (pending && pending.view.seq === undefined) {
        optimistic.push({
          view: { ...pending.view },
          requestedDelivery: pending.requestedDelivery,
          immediate: pending.immediate,
          wasBusyAtSubmit: pending.wasBusyAtSubmit,
        });
      }
    }

    this.resetProjection();
    const ordered = [...events].sort((a, b) => a.seq - b.seq);
    this.replaying = true;
    try {
      for (const event of ordered) {
        // Duplicate seqs in a snapshot are ignored, exactly like apply().
        if (event.seq <= this.lastSeqValue) continue;
        this.applyOrdered(event);
      }
    } finally {
      this.replaying = false;
    }
    this.lastSeqValue = Math.max(previousLast, this.lastSeqValue);

    for (const entry of optimistic) {
      if (!this.knownRequests.has(entry.view.requestId) && !this.pending.has(entry.view.requestId)) {
        this.pending.set(entry.view.requestId, entry);
        this.pendingOrder.push(entry.view.requestId);
      }
    }
  }

  /** Sets the retained window size (turns). 0 keeps everything. */
  setWindowTurns(turns: number): void {
    this.windowTurns = turns;
  }

  /** Current retained window size (0 = unbounded). */
  get windowSize(): number {
    return this.windowTurns;
  }

  /** Number of turns currently held. */
  get turnCount(): number {
    return this.turns.length;
  }

  /**
   * Windowed rebuild (jixoai/keel#681): rebuilds the turn projection from a
   * retained event window WITHOUT clearing host-owned state that is not
   * derived from these events (the pending card stack, the decision journal
   * rows, the known-request idempotency ledger, the frozen set). Used by the
   * windowed engine when a page loads in either direction: a prepend adds
   * older events and renumbers the start ordinal, a newer/live append extends
   * the window. The seq watermark never moves backwards.
   *
   * `firstOrdinal` is the 1-based ordinal of the window's first turn (the
   * server's firstTurnOrdinal); ordinal stays display-only.
   */
  hydrateWindow(events: readonly WireEvent[], options: WindowHydrateOptions = {}): void {
    const previousLast = this.lastSeqValue;
    const preserve = options.preserveHostState === true;
    const keepOldest = options.keep === "oldest";
    // A retained turn that survives the rebuild keeps its display ordinal
    // (the window can hold a gap when an open tail turn is kept across a
    // sliding prepend, so replay positions alone would renumber it).
    const previousOrdinals = preserve ? new Map<string, number>() : null;
    if (previousOrdinals) {
      for (const turn of this.turns) previousOrdinals.set(turn.turnId, turn.ordinal);
    }
    // Server metadata establishes the absolute turn ordinals: a non-preserving
    // rebuild starts a fresh window (previous metadata dropped), then page
    // metadata is merged. Live boundaries beyond the known floor get the next
    // ordinal when they arrive (jixoai/keel#687 review).
    if (!preserve) {
      this.ordinalFloor = 0;
      this.boundaryOrdinals.clear();
      this.syntheticOrdinalValue = 0;
    }
    if (typeof options.knownTurnCount === "number" && options.knownTurnCount > 0) {
      this.ordinalFloor = Math.max(this.ordinalFloor, options.knownTurnCount);
    }
    if (options.ordinalsBySeq) {
      for (const [seq, ordinal] of options.ordinalsBySeq) {
        if (seq > 0 && ordinal > 0) this.boundaryOrdinals.set(seq, ordinal);
      }
    }
    this.replayPreviousOrdinals = previousOrdinals;
    this.replayImplicitOrdinal = 0;
    if (!preserve) {
      const optimistic: PendingInput[] = [];
      for (const requestId of this.pendingOrder) {
        const pending = this.pending.get(requestId);
        if (pending && pending.view.seq === undefined) {
          optimistic.push({
            view: { ...pending.view },
            requestedDelivery: pending.requestedDelivery,
            immediate: pending.immediate,
            wasBusyAtSubmit: pending.wasBusyAtSubmit,
          });
        }
      }
      this.pending.clear();
      this.pendingOrder = [];
      this.decisions = [];
      this.decisionById.clear();
      this.optimisticAnswerIds.clear();
      this.optimisticRestore = optimistic;
    }
    this.resetTurns();
    const ordered = [...events].sort((a, b) => a.seq - b.seq);
    this.ordinal = Math.max(0, (options.firstOrdinal ?? 1) - 1);
    // A page with no committed turn boundary is one implicit segment: the
    // first turn it materializes takes the page's implicit ordinal (1).
    if (
      typeof options.firstOrdinal === "number" &&
      options.firstOrdinal > 0 &&
      !ordered.some((event) => isTurnBoundaryEvent(event))
    ) {
      this.replayImplicitOrdinal = options.firstOrdinal;
    }
    this.keepOldestWindow = keepOldest;
    this.replaying = true;
    try {
      let last = 0;
      for (const event of ordered) {
        if (event.seq <= last) continue;
        last = event.seq;
        this.applyOrdered(event);
      }
    } finally {
      this.replaying = false;
      this.keepOldestWindow = false;
      this.replayPreviousOrdinals = null;
      this.replayImplicitOrdinal = 0;
    }
    if (keepOldest && this.windowTurns > 0) {
      // Keep the oldest page(s) the caller asked for: drop the newest closed
      // turns beyond the window cap, and reset the legacy ordinal counter so a
      // later live turn continues from the retained tail's ordinal.
      this.dropNewestTurns(this.windowTurns);
      const keptLast = this.turns[this.turns.length - 1];
      if (this.ordinalFloor === 0 && keptLast && keptLast.ordinal > 0) this.ordinal = keptLast.ordinal;
    }
    if (previousOrdinals) {
      let maxOrdinal = 0;
      for (const turn of this.turns) {
        const previous = previousOrdinals.get(turn.turnId);
        if (previous !== undefined) turn.ordinal = previous;
        if (turn.ordinal > maxOrdinal) maxOrdinal = turn.ordinal;
      }
      if (this.ordinalFloor === 0 && maxOrdinal > 0) this.ordinal = maxOrdinal;
    }
    if (this.ordinalFloor > 0) this.ordinal = Math.max(this.ordinal, this.ordinalFloor);
    this.lastSeqValue = Math.max(previousLast, this.lastSeqValue);
    if (!preserve && this.optimisticRestore) {
      for (const entry of this.optimisticRestore) {
        if (!this.knownRequests.has(entry.view.requestId) && !this.pending.has(entry.view.requestId)) {
          this.pending.set(entry.view.requestId, entry);
          this.pendingOrder.push(entry.view.requestId);
        }
      }
      this.optimisticRestore = null;
    }
  }

  private optimisticRestore: PendingInput[] | null = null;

  /** Clears only the turn-derived state; host-owned pending cards, decisions,
   * known requests and the frozen set are kept for a windowed rebuild. */
  private resetTurns(): void {
    this.turns = [];
    this.turnById.clear();
    this.turnStartSeqById.clear();
    this.newestRetainedExclusive = 0;
    this.toolCallIndex.clear();
    this.inputsBySeq.clear();
    this.inputByRequest.clear();
    this.commands = [];
    this.commandByRequest.clear();
    this.lastSeqValue = 0;
    this.ordinal = 0;
    this.compactionActive = false;
    this.goalActive = false;
    this.gapBuffer.clear();
    this.gapDetected = false;
  }

  private resetProjection(): void {
    this.turns = [];
    this.turnById.clear();
    this.turnStartSeqById.clear();
    this.newestRetainedExclusive = 0;
    this.toolCallIndex.clear();
    this.inputsBySeq.clear();
    this.inputByRequest.clear();
    this.pending.clear();
    this.pendingOrder = [];
    this.decisions = [];
    this.decisionById.clear();
    this.optimisticAnswerIds.clear();
    this.commands = [];
    this.commandByRequest.clear();
    this.serverFrozen.clear();
    this.lastSeqValue = 0;
    this.ordinal = 0;
    this.ordinalFloor = 0;
    this.boundaryOrdinals.clear();
    this.syntheticOrdinalValue = 0;
    this.replayPreviousOrdinals = null;
    this.replayImplicitOrdinal = 0;
    this.compactionActive = false;
    this.goalActive = false;
    this.gapBuffer.clear();
    this.gapDetected = false;
    // stopping / pausedAfterStop / connection are client intents: preserved.
  }

  // ---------------------------------------------------------------------
  // View
  // ---------------------------------------------------------------------

  view(): ConversationView {
    const queue: QueueItemView[] = [];
    // Frozen derives in seq order from the editing markers: the first editing
    // card freezes itself and every later pending card. The server publishes
    // the same set; the projection reproduces it so a client that has not yet
    // read `pendingInputs[]` still refuses the right sends, and the two can
    // never disagree because both come from the same ledger facts.
    let locked = false;
    for (const requestId of this.pendingOrder) {
      const pending = this.pending.get(requestId);
      if (!pending) continue;
      if (pending.editing) locked = true;
      const frozenHere = locked || this.serverFrozen.has(requestId);
      const item: QueueItemView = {
        requestId,
        text: pending.view.text,
        delivery: pending.view.delivery,
      };
      if (pending.immediate) item.immediate = true;
      if (pending.attachments !== undefined) item.attachments = pending.attachments as UnknownAttachmentView[];
      if (pending.editing) item.editing = true;
      if (frozenHere) item.frozen = true;
      // Only the server projection's createdAt is published: an optimistic
      // card's createdAt is the local clock (and a live event's fallback is its
      // seq), neither of which is a submission time the view may present.
      if (pending.serverCreatedAt !== undefined) item.createdAt = pending.serverCreatedAt;
      queue.push(item);
    }
    return {
      sessionId: this.sessionId,
      turns: this.turns,
      decisions: this.decisions,
      queue,
      commands: this.commands,
      busy: this.isBusy(),
      stopping: this.stoppingValue,
      connection: { status: this.connectionStatus, lastSeq: this.lastSeqValue },
    };
  }

  isBusy(): boolean {
    if (this.stoppingValue || this.compactionActive || this.goalActive) return true;
    for (let i = this.turns.length - 1; i >= 0; i -= 1) {
      const turn = this.turns[i];
      if (turn && isOpen(turn.status)) return true;
    }
    return false;
  }

  /** True when the runtime may automatically consume the queue head. */
  canAutoDrain(): boolean {
    if (this.stoppingValue || this.pausedAfterStopValue) return false;
    if (this.compactionActive || this.goalActive) return false;
    if (this.hasOpenTurn()) return false;
    // An immediate reservation preempts every normal queue item.
    if (this.hasImmediateReservation()) return false;
    const headId = this.pendingOrder[0];
    if (!headId) return false;
    const head = this.pending.get(headId);
    if (!head) return false;
    return head.view.delivery === "queue";
  }

  /** The explicit "send now" reservation, ready to promote after the barrier lifts. */
  promotionReady(): QueueItemView | null {
    if (this.stoppingValue || this.hasOpenTurn() || this.compactionActive || this.goalActive) return null;
    for (const requestId of this.pendingOrder) {
      const pending = this.pending.get(requestId);
      if (!pending || !pending.immediate) continue;
      return { requestId, text: pending.view.text, delivery: pending.view.delivery, immediate: true };
    }
    return null;
  }

  // ---------------------------------------------------------------------
  // Ordered apply
  // ---------------------------------------------------------------------

  private applyOrdered(event: WireEvent): void {
    this.lastSeqValue = event.seq;
    try {
      // Every path that lands an event goes through here (direct apply, a
      // resync page, or the gap-buffer flush), so this is the one place a
      // consumer can observe the full applied range.
      this.onApplied?.(event);
      switch (event.kind) {
        case "user.message":
          this.onUserMessage(event);
          return;
        case "assistant.message":
          this.onAssistantMessage(event);
          return;
        case "tool.result":
          this.onToolResult(event);
          return;
        case "compaction":
          this.onCompaction(event);
          return;
        case "run.started":
          this.onRunStarted(event);
          return;
        case "run.finished":
          this.onRunFinished(event);
          return;
        case "decision":
        case "decision.opened":
        case "decision.question_answered":
        case "decision.answered":
        case "decision.timeout":
        case "decision.cancelled":
          this.onDecision(event);
          return;
        case "external.event":
          this.onExternal(event);
          return;
        case "command.invoked":
          this.onCommandInvoked(event);
          return;
        case "input.edit":
          this.onInputEdit(event);
          return;
        case "input.withdraw":
          this.onInputWithdraw(event);
          return;
        default:
          if (event.kind.startsWith("goal")) this.onGoal(event);
          else if (event.kind.startsWith("decision")) this.onDecision(event);
          else this.onUnknown(event);
      }
    } catch (error) {
      this.onError?.(event, error);
    }
  }

  // ---------------------------------------------------------------------
  // user.message
  // ---------------------------------------------------------------------

  private onUserMessage(event: WireEvent): void {
    const parsed = parseUserMessage(event.payload);
    const requestId = parsed.requestId ?? `req_${event.seq}`;
    const timestamp = parsed.timestamp ?? event.seq;
    const pending = this.pending.get(requestId);
    const requested = pending?.requestedDelivery ?? parsed.delivery;

    let delivery: Delivery = parsed.delivery;
    if (delivery === "guide" && (!this.hasOpenTurn() || this.stoppingValue)) {
      // The server only admits a guide into an in-flight turn; a guide seen
      // while idle/stopping is a queue input for projection purposes.
      delivery = "queue";
    }
    const downgraded = requested === "guide" && delivery === "queue";

    let view = pending?.view;
    if (view) {
      view.seq = event.seq;
      view.text = parsed.text;
      view.delivery = delivery;
      if (downgraded) view.downgraded = true;
      view.createdAt = timestamp;
    } else {
      view = {
        seq: event.seq,
        requestId,
        text: parsed.text,
        delivery,
        downgraded: downgraded ? true : undefined,
        consumed: false,
        createdAt: timestamp,
      };
      this.pending.set(requestId, {
        view,
        requestedDelivery: requested,
        immediate: false,
        wasBusyAtSubmit: false,
      });
      this.pendingOrder.push(requestId);
    }
    this.inputsBySeq.set(event.seq, view);
    this.inputByRequest.set(requestId, view);
    this.rememberRequest(requestId);
    if (!this.replaying) this.pausedAfterStopValue = false;

    // A committed non-guide user.message is a session turn boundary on the
    // server (LoadTurnBoundaries/CountTurnBoundaries skip guide inputs). A
    // boundary beyond the page metadata gets the next absolute ordinal here so
    // both an immediate turn and a later queue-drain turn read the same value
    // (jixoai/keel#687 review). Guide inputs merge into the open turn and never
    // consume a session ordinal.
    if (parsed.delivery !== "guide" && !this.boundaryOrdinals.has(event.seq) && this.ordinalFloor > 0) {
      this.ordinalFloor += 1;
      this.boundaryOrdinals.set(event.seq, this.ordinalFloor);
    }

    // A user prompt admitted while the session is ready starts its turn
    // immediately; while a run is active it stays in the queue/pending panel
    // until an assistant `inputSeqs` consumes it.
    if (!this.hasOpenTurn() && !this.compactionActive && !this.goalActive && delivery === "queue") {
      const origin: TurnOrigin = parsed.origin ?? (pending?.wasBusyAtSubmit ? "queue_drain" : "user_prompt");
      const turnId = parsed.turnId ?? `t_${event.seq}`;
      this.createTurn(turnId, origin, [view]);
      this.removePending(requestId);
    }
  }

  // ---------------------------------------------------------------------
  // assistant.message
  // ---------------------------------------------------------------------

  private onAssistantMessage(event: WireEvent): void {
    const parsed = parseAssistantMessage(event.payload);
    const inputs: InputView[] = [];
    for (const seq of parsed.inputSeqs) {
      const input = this.inputsBySeq.get(seq);
      if (input) inputs.push(input);
    }
    const busyHints = inputs.map((input) => this.pending.get(input.requestId)?.wasBusyAtSubmit === true);

    const turn = this.resolveAssistantTurn(event.seq, parsed, inputs, busyHints);

    for (const input of inputs) {
      if (!input.consumed) {
        input.consumed = true;
        this.removePending(input.requestId);
        if (!turn.visibleInputs.includes(input)) {
          const opensSegment = input.delivery === "guide" && turn.workSegments.length > 0;
          turn.visibleInputs.push(input);
          if (opensSegment) this.addSegment(turn, input);
          else if (turn.workSegments.length === 0) this.addSegment(turn, input);
        }
      } else {
        // A tool-loop assistant repeats the input seqs; keep the queue clean.
        this.removePending(input.requestId);
      }
    }

    const segment =
      turn.workSegments[turn.workSegments.length - 1] ??
      this.addSegment(turn, inputs[0]);

    if (parsed.text !== "") {
      segment.assistantText = segment.assistantText
        ? `${segment.assistantText}\n\n${parsed.text}`
        : parsed.text;
    }
    if (parsed.thinking !== "") {
      segment.assistantThinking = segment.assistantThinking
        ? `${segment.assistantThinking}\n\n${parsed.thinking}`
        : parsed.thinking;
    }
    this.touchSegment(segment, parsed.timestamp);
    if (parsed.contextTokens !== undefined) segment.contextTokens = parsed.contextTokens;
    // Provider-native web search activity and citations are additive display
    // facts of the segment (issue #777 point 3). A turn without them leaves
    // both fields absent, so its projected shape stays byte-identical.
    // Content dedupe is scoped to ONE event (the provider sometimes emits the
    // same block twice in one content list). Cross-event replay idempotence is
    // the seq watermark's job: apply(), hydrate() and hydrateWindow() all skip
    // an already-applied seq before applyOrdered(), so the same event applied
    // twice lists once, while two DISTINCT events carrying the same search are
    // two recorded steps and both list.
    if (parsed.webSearches && parsed.webSearches.length > 0) {
      segment.webSearches ??= [];
      segment.webSearches.push(...dedupeWebSearches(parsed.webSearches));
    }
    if (parsed.citations && parsed.citations.length > 0) {
      segment.citations ??= [];
      segment.citations.push(...dedupeCitations(parsed.citations));
    }
    if (parsed.errorMessage !== undefined) turn.error = parsed.errorMessage;
    turn.assistantOutput = recomputeAssistantOutput(turn);

    for (const call of parsed.toolCalls) {
      if (this.toolCallIndex.has(call.toolCallId)) continue;
      const view: ToolCallView = {
        toolCallId: call.toolCallId,
        name: call.name,
      };
      if (parsed.timestamp !== undefined) view.startedAt = parsed.timestamp;
      if (call.args !== undefined) view.args = call.args;
      segment.toolCalls.push(view);
      this.toolCallIndex.set(call.toolCallId, { turn, segment, call: view });
    }

    if (isOpen(turn.status)) {
      if (parsed.stopReason === "error") turn.status = "failed";
      else if (parsed.stopReason === "aborted") turn.status = "interrupted";
    }
  }

  private resolveAssistantTurn(
    seq: number,
    parsed: ReturnType<typeof parseAssistantMessage>,
    inputs: InputView[],
    busyHints: boolean[],
  ): TurnView {
    const explicit = parsed.turnId;
    // A new turn only owns the inputs that are not already part of an older
    // turn. inputSeqs is the whole model transcript, so a queue-drain turn
    // repeats the previous turn's input seqs; starting from those would attach
    // the new answer to the completed turn.
    const fresh: InputView[] = [];
    const freshBusy: boolean[] = [];
    for (let i = 0; i < inputs.length; i += 1) {
      if (inputs[i]!.consumed) continue;
      fresh.push(inputs[i]!);
      freshBusy.push(busyHints[i] === true);
    }

    if (explicit) {
      const existing = this.turnById.get(explicit);
      if (existing) return existing;
      const newest = this.newestOpenTurn();
      if (newest && inputs.length > 0 && inputs.every((input) => this.belongsToTurn(newest, input))) {
        // First identity wins: an explicit turnId that arrives inside an open
        // turn for the same inputs is an alias, not a second turn.
        this.turnById.set(explicit, newest);
        return newest;
      }
      return this.createTurn(explicit, parsed.origin ?? this.inferOrigin(fresh, freshBusy), fresh);
    }

    const newest = this.newestOpenTurn();
    if (newest) return newest;
    if (fresh.length > 0) {
      const first = fresh[0]!;
      const turnId = first.seq !== undefined ? `t_${first.seq}` : `t_${seq}`;
      const existing = this.turnById.get(turnId);
      if (existing && isOpen(existing.status)) return existing;
      return this.createTurn(turnId, parsed.origin ?? this.inferOrigin(fresh, freshBusy), fresh);
    }
    return this.createTurn(
      `t_${seq}`,
      parsed.origin ?? (this.turns.length > 0 ? "goal_continuation" : "user_prompt"),
      [],
    );
  }

  private belongsToTurn(turn: TurnView, input: InputView): boolean {
    if (turn.visibleInputs.includes(input)) return true;
    return input.delivery === "guide" && !input.consumed;
  }

  private inferOrigin(inputs: InputView[], busyHints: boolean[]): TurnOrigin {
    if (inputs.some((input) => input.delivery === "guide")) return "turn_steer";
    if (busyHints.some(Boolean)) return "queue_drain";
    return "user_prompt";
  }

  // ---------------------------------------------------------------------
  // tool.result
  // ---------------------------------------------------------------------

  private onToolResult(event: WireEvent): void {
    const parsed = parseToolResult(event.payload);
    if (!parsed.toolCallId) return;
    const timestamp = parsed.timestamp;
    const entry = this.toolCallIndex.get(parsed.toolCallId);
    if (entry) {
      if (parsed.result !== undefined) entry.call.result = parsed.result;
      if (parsed.error !== undefined) entry.call.error = parsed.error;
      if (timestamp !== undefined) {
        entry.call.finishedAt = timestamp;
        if (parsed.durationMs !== undefined) {
          // The execution timing is the measured start; the assistant message's
          // commit time is when the model finished, before execution began.
          entry.call.startedAt = timestamp - parsed.durationMs;
        }
      }
      this.touchSegment(entry.segment, timestamp);
      return;
    }
    // Missing call (truncated window / foreign log): keep the result visible.
    const turn = this.newestOpenTurn() ?? this.turns[this.turns.length - 1];
    if (!turn) return;
    const segment = turn.workSegments[turn.workSegments.length - 1] ?? this.addSegment(turn, undefined);
    const view: ToolCallView = {
      toolCallId: parsed.toolCallId,
      name: parsed.toolName ?? "tool",
    };
    if (timestamp !== undefined) {
      view.finishedAt = timestamp;
      if (parsed.durationMs !== undefined) view.startedAt = timestamp - parsed.durationMs;
    }
    if (parsed.result !== undefined) view.result = parsed.result;
    if (parsed.error !== undefined) view.error = parsed.error;
    segment.toolCalls.push(view);
    this.touchSegment(segment, timestamp);
    this.toolCallIndex.set(parsed.toolCallId, { turn, segment, call: view });
  }

  // ---------------------------------------------------------------------
  // compaction
  // ---------------------------------------------------------------------

  private onCompaction(event: WireEvent): void {
    const parsed = parseCompaction(event.payload);
    this.compactionActive = parsed.active;

    let turn = this.newestOpenTurn();
    if (!turn && parsed.manual) {
      turn = this.createTurn(`t_${event.seq}`, "manual_compact", []);
      turn.status = parsed.active ? "running" : "completed";
    }
    if (turn) {
      this.pushPostTurn(turn, "compaction", event.seq, parsed.summary || parsed.status);
      if (turn.origin === "manual_compact" && !parsed.active) turn.status = "completed";
    }
    if (!parsed.active) this.confirmMaintenanceStopIfIdle();
  }

  // ---------------------------------------------------------------------
  // goal.* (post-turn verifier / continuation lifecycle)
  // ---------------------------------------------------------------------

  private onGoal(event: WireEvent): void {
    const p = asRecord(event.payload);
    const raw = (str(p.status) ?? str(p.phase) ?? "").toLowerCase();
    let active: boolean;
    if (raw !== "") {
      active = raw === "started" || raw === "running" || raw === "retrying";
    } else if (/(completed|failed|cancelled|canceled|passed)$/.test(event.kind)) {
      active = false;
    } else {
      active = true;
    }
    this.goalActive = active;

    const turn = this.newestOpenTurn() ?? this.turns[this.turns.length - 1];
    if (!turn) return;
    const note = payloadNote(event.payload);
    this.pushPostTurn(turn, event.kind, event.seq, note);
    if (active && turn.status === "running" && turn.assistantOutput !== undefined) {
      turn.status = "settling";
    }
    if (!active) this.confirmMaintenanceStopIfIdle();
  }

  /** A stop aimed at a maintenance activity (compaction/verifier) has no run.finished. */
  private confirmMaintenanceStopIfIdle(): void {
    if (this.replaying) return;
    if (!this.stoppingValue || this.hasOpenTurn() || this.compactionActive || this.goalActive) return;
    const userStop = this.stopRequestedByUser;
    this.stoppingValue = false;
    this.stopRequestedByUser = false;
    if (userStop) this.pausedAfterStopValue = true;
    this.downgradePendingGuides();
  }

  // ---------------------------------------------------------------------
  // run lifecycle
  // ---------------------------------------------------------------------

  private onRunStarted(event: WireEvent): void {
    const p = asRecord(event.payload);
    const turnId = str(p.turnId);
    if (turnId) {
      const existing = this.turnById.get(turnId);
      if (!existing) return; // the assistant message will materialize the turn
      if (existing.status === "interrupted" || existing.status === "failed") return;
      existing.status = "running";
      return;
    }
    const newest = this.newestOpenTurn();
    if (newest && newest.status === "settling") newest.status = "running";
  }

  private onRunFinished(event: WireEvent): void {
    const parsed = parseRunFinished(event.payload);
    const status = terminalStatus(parsed.stopReason);

    let target: TurnView | undefined;
    if (parsed.turnId) target = this.turnById.get(parsed.turnId);
    target ??= this.newestOpenTurn();
    target ??= this.turns[this.turns.length - 1];

    let openCount = 0;
    for (const turn of this.turns) {
      if (isOpen(turn.status)) {
        turn.status = status;
        openCount += 1;
      }
    }

    if (target) {
      target.runSummary = {
        turns: parsed.turns ?? Math.max(openCount, 1),
        tokensIn: parsed.tokensIn,
        tokensOut: parsed.tokensOut,
        stopReason: parsed.stopReason,
        durationMs: parsed.durationMs,
        ...(parsed.contextTokens !== undefined ? { contextTokens: parsed.contextTokens } : {}),
        ...(parsed.provider ? { provider: parsed.provider } : {}),
        ...(parsed.model ? { model: parsed.model } : {}),
      };
      // A run-level failure carries its reason here when no assistant message
      // did (the last segment ends with the run itself).
      if (parsed.errorMessage !== undefined) {
        target.error = parsed.errorMessage;
        const last = target.workSegments[target.workSegments.length - 1];
        if (last) this.touchSegment(last, parsed.timestamp);
      }
    }

    const hadImmediateReservation = this.pendingOrder.some((requestId) => this.pending.get(requestId)?.immediate === true);
    if (!this.replaying) {
      const userStop = this.stopRequestedByUser;
      this.stoppingValue = false;
      this.stopRequestedByUser = false;
      // A user stop keeps the queue parked until an explicit send/resume; an
      // "immediate" reservation is itself the explicit follow-up.
      if (userStop && !hadImmediateReservation) this.pausedAfterStopValue = true;
    } else {
      void hadImmediateReservation;
    }

    // A turn that ends without consuming a pending guide falls back to queue
    // (same item, same order, same requestId).
    this.downgradePendingGuides();
  }

  // ---------------------------------------------------------------------
  // decision
  // ---------------------------------------------------------------------

  private onDecision(event: WireEvent): void {
    const fallback = event.kind === "decision.answered"
      ? "answered"
      : event.kind === "decision.timeout"
        ? "timeout"
        : event.kind === "decision.cancelled"
          ? "cancelled"
          : "open";
    const parsed = parseDecision(event.payload, fallback);
    if (!parsed.decisionId) return;
    // The event kind is the named wire transition (`decision.question_answered`
    // included). It is carried into the row so a client can tell a per-question
    // lock (still open) from an ordinary open refresh.
    const transition = event.kind.startsWith("decision.") ? event.kind.slice("decision.".length) : undefined;
    const existing = this.decisionById.get(parsed.decisionId);
    if (!existing) {
      const row: DecisionView = {
        decisionId: parsed.decisionId,
        seq: event.seq,
        ...(parsed.kind ? { kind: parsed.kind } : {}),
        ...(parsed.allowFreeText !== undefined ? { allowFreeText: parsed.allowFreeText } : {}),
        ...(parsed.sensitive === true ? { sensitive: true } : {}),
        ...(parsed.deadline !== undefined ? { deadline: parsed.deadline } : {}),
        question: parsed.question,
        options: parsed.options,
        ...(parsed.questions !== undefined ? { questions: parsed.questions } : {}),
        ...(parsed.answers !== undefined ? { answers: parsed.answers } : {}),
        ...(parsed.remaining !== undefined ? { remaining: parsed.remaining } : {}),
        ...(parsed.skipAllowed !== undefined ? { skipAllowed: parsed.skipAllowed } : {}),
        status: parsed.status,
        answer: parsed.answer,
        ...(parsed.paused !== undefined ? { paused: parsed.paused } : {}),
        ...(parsed.pausedAt !== undefined ? { pausedAt: parsed.pausedAt } : {}),
        ...(transition !== undefined ? { transition } : {}),
        ...(parsed.lockedQuestionId !== undefined ? { lockedQuestionId: parsed.lockedQuestionId } : {}),
      };
      if (parsed.recommendation !== undefined) row.recommendation = parsed.recommendation;
      this.decisions.push(row);
      this.decisionById.set(row.decisionId, row);
      return;
    }

    // Same decisionId => same row. Terminal statuses always win; the first
    // answer wins over a second answer.
    if (parsed.status === "answered") {
      if (existing.status === "open" || this.optimisticAnswerIds.has(parsed.decisionId)) {
        existing.status = "answered";
        if (parsed.answer !== undefined) existing.answer = parsed.answer;
        if (parsed.answers !== undefined) existing.answers = parsed.answers;
        if (parsed.remaining !== undefined) existing.remaining = parsed.remaining;
        existing.paused = false;
        delete existing.pausedAt;
        this.optimisticAnswerIds.delete(parsed.decisionId);
      }
    } else if (parsed.status !== "open") {
      existing.status = parsed.status;
      if (parsed.answer !== undefined) existing.answer = parsed.answer;
      if (parsed.answers !== undefined) existing.answers = parsed.answers;
      if (parsed.remaining !== undefined) existing.remaining = parsed.remaining;
      existing.paused = false;
      delete existing.pausedAt;
    } else if (existing.status === "open") {
      if (parsed.kind !== undefined) existing.kind = parsed.kind;
      if (parsed.allowFreeText !== undefined) existing.allowFreeText = parsed.allowFreeText;
      // Sensitivity is immutable for one question's lifetime: an explicit
      // true always wins, and a later frame cannot turn masking off.
      if (parsed.sensitive === true) existing.sensitive = true;
      if (parsed.deadline !== undefined) existing.deadline = parsed.deadline;
      if (parsed.questions !== undefined) existing.questions = parsed.questions;
      if (parsed.answers !== undefined) existing.answers = parsed.answers;
      if (parsed.remaining !== undefined) existing.remaining = parsed.remaining;
      if (parsed.skipAllowed !== undefined) existing.skipAllowed = parsed.skipAllowed;
      // A paused row keeps the durable deadline; `pausedAt` is what freezes the
      // visible countdown. A resumed row clears both the flag and the instant.
      if (parsed.paused !== undefined) {
        existing.paused = parsed.paused;
        if (parsed.paused) {
          if (parsed.pausedAt !== undefined) existing.pausedAt = parsed.pausedAt;
        } else {
          delete existing.pausedAt;
        }
      }
      if (parsed.question !== "") existing.question = parsed.question;
      if (parsed.options.length > 0) existing.options = parsed.options;
      if (parsed.recommendation !== undefined) existing.recommendation = parsed.recommendation;
    }
    if (transition !== undefined) existing.transition = transition;
    if (parsed.lockedQuestionId !== undefined) existing.lockedQuestionId = parsed.lockedQuestionId;
  }

  // ---------------------------------------------------------------------
  // input.edit / input.withdraw
  // ---------------------------------------------------------------------

  /**
   * One edit fact: the card's text/attachments/delivery and its editing marker
   * are the server's facts. An edit that names a requestId this projection does
   * not hold (a truncated window) is ignored: the next `pendingInputs[]` read
   * restores it.
   */
  private onInputEdit(event: WireEvent): void {
    const p = asRecord(event.payload);
    const requestId = str(p.requestId);
    if (!requestId) return;
    const pending = this.pending.get(requestId);
    if (!pending) return;
    const text = str(p.text);
    if (text !== undefined) pending.view.text = text;
    const delivery = p.delivery === "guide" || p.delivery === "queue" ? p.delivery : undefined;
    if (delivery) pending.view.delivery = delivery;
    if (p.attachments !== undefined) pending.attachments = asArray(p.attachments);
    if (typeof p.editing === "boolean") pending.editing = p.editing;
    if (p.editing === false) {
      // The server-derived freeze was anchored on this card's edit; cancelling
      // it supersedes the whole overlay (a later card's derived state must
      // follow the markers from here on, not a stale read).
      this.serverFrozen.clear();
    }
  }

  /**
   * One withdraw fact: the card leaves the stack for every reader. It is
   * terminal — a late user.message for the same requestId is already below the
   * watermark, and the projection never re-adds a requestId it has seen.
   */
  private onInputWithdraw(event: WireEvent): void {
    const requestId = str(asRecord(event.payload).requestId);
    if (!requestId) return;
    this.removePending(requestId);
    this.serverFrozen.delete(requestId);
  }

  // ---------------------------------------------------------------------
  // external / unknown
  // ---------------------------------------------------------------------

  private onExternal(event: WireEvent): void {
    const turn = this.newestOpenTurn() ?? this.turns[this.turns.length - 1];
    if (!turn) return;
    this.pushPostTurn(turn, event.kind, event.seq, payloadNote(event.payload));
  }

  // ---------------------------------------------------------------------
  // command.invoked
  // ---------------------------------------------------------------------

  /**
   * One command invocation row. Keyed by requestId: a destructive command's
   * `pending_decision` row is replaced by its terminal event in place, so one
   * call never renders twice. A command is not a prompt: nothing is added to a
   * turn's inputs/assistant text, and no user/assistant event is synthesized.
   */
  private onCommandInvoked(event: WireEvent): void {
    const parsed = parseCommandInvoked(event.payload);
    if (!parsed.requestId || !parsed.command) return;
    const row: CommandInvocationView = {
      requestId: parsed.requestId,
      command: parsed.command,
      source: parsed.source,
      status: parsed.status,
      seq: event.seq,
      ...(parsed.actor !== undefined ? { actor: parsed.actor } : {}),
      ...(parsed.decisionId !== undefined ? { decisionId: parsed.decisionId } : {}),
      ...(parsed.argsHash !== undefined ? { argsHash: parsed.argsHash } : {}),
      ...(parsed.argsBytes !== undefined ? { argsBytes: parsed.argsBytes } : {}),
      ...(parsed.durationMs !== undefined ? { durationMs: parsed.durationMs } : {}),
      ...(parsed.data !== undefined ? { data: parsed.data } : {}),
      ...(parsed.truncated ? { truncated: true } : {}),
      ...(parsed.errorCode !== undefined ? { errorCode: parsed.errorCode } : {}),
      ...(parsed.error !== undefined ? { error: parsed.error } : {}),
    };
    const existing = this.commandByRequest.get(parsed.requestId);
    if (existing) {
      // Keep the row's place: the terminal phase answers the pending one.
      Object.assign(existing, row);
      return;
    }
    this.commandByRequest.set(parsed.requestId, row);
    this.commands.push(row);
    if (this.commands.length > COMMAND_LIMIT) {
      const dropped = this.commands.splice(0, this.commands.length - COMMAND_LIMIT);
      for (const row of dropped) this.commandByRequest.delete(row.requestId);
    }
  }

  private onUnknown(event: WireEvent): void {
    const turn = this.newestOpenTurn() ?? this.turns[this.turns.length - 1];
    if (!turn) return;
    const p = asRecord(event.payload);
    if (p.state !== undefined) {
      this.pushPostTurn(turn, event.kind, event.seq, "state");
      return;
    }
    this.pushPostTurn(turn, event.kind, event.seq, payloadNote(event.payload));
  }

  // ---------------------------------------------------------------------
  // Helpers
  // ---------------------------------------------------------------------

  private createTurn(turnId: string, origin: TurnOrigin, inputs: InputView[]): TurnView {
    const existing = this.turnById.get(turnId);
    if (existing) {
      for (const input of inputs) {
        if (!existing.visibleInputs.includes(input)) existing.visibleInputs.push(input);
      }
      return existing;
    }
    const startSeq = this.lastSeqValue;
    // Absolute ordinal resolution (jixoai/keel#687 review):
    // 1) a retained turn keeps its previous display ordinal;
    // 2) a manual_compact maintenance turn is not a server turn boundary and
    //    takes a non-session display value;
    // 3) a turn anchored to a committed non-guide user.message boundary (by
    //    start seq or any input seq) takes that boundary's absolute ordinal;
    // 4) an implicit no-boundary page's first turn takes its implicit ordinal;
    // 5) otherwise a metadata-less (legacy) window uses the sequential counter,
    //    and a metadata-bearing window gives unanchored turns a non-session
    //    value so they never consume or shift a session ordinal.
    const ordinal = this.resolveTurnOrdinal(turnId, origin, startSeq, inputs);
    const turn: TurnView = {
      turnId,
      ordinal,
      origin,
      status: "running",
      visibleInputs: [...inputs],
      workSegments: [],
      postTurnEvents: [],
    };
    turn.workSegments.push(this.newSegment(turn, inputs[0], 0));
    this.turns.push(turn);
    this.turnById.set(turnId, turn);
    this.turnStartSeqById.set(turnId, startSeq);
    if (this.keepOldestWindow) {
      // Windowed prepare in the older direction: the caller drops newest
      // turns after the replay (dropNewestTurns) instead of trimming the
      // oldest page that was just prepended.
    } else {
      this.trimTurns();
    }
    return turn;
  }

  /** True while a keep='oldest' windowed hydrate is replaying. */
  private keepOldestWindow = false;

  /** True when absolute turn-ordinal metadata is known for this window
   * (server page metadata or a retained boundary mapping). */
  private hasOrdinalMetadata(): boolean {
    return this.ordinalFloor > 0 || this.boundaryOrdinals.size > 0 || this.replayImplicitOrdinal > 0;
  }

  /** Non-session display ordinal for a turn that is not a session boundary
   * (manual_compact maintenance turns, unanchored turns). Negative and
   * decreasing: never collides with a session ordinal and never advances the
   * session floor. */
  private nextSyntheticOrdinal(): number {
    this.syntheticOrdinalValue -= 1;
    return this.syntheticOrdinalValue;
  }

  /** Resolves the display ordinal of a newly materialized turn. */
  private resolveTurnOrdinal(
    turnId: string,
    origin: TurnOrigin,
    startSeq: number,
    inputs: InputView[],
  ): number {
    const previous = this.replayPreviousOrdinals?.get(turnId);
    if (previous !== undefined) return previous;
    if (origin === "manual_compact") return this.nextSyntheticOrdinal();
    if (!this.hasOrdinalMetadata()) return (this.ordinal += 1);
    for (const input of inputs) {
      if (typeof input.seq !== "number" || input.seq <= 0) continue;
      const mapped = this.boundaryOrdinals.get(input.seq);
      if (mapped !== undefined) return mapped;
    }
    const fromStart = this.boundaryOrdinals.get(startSeq);
    if (fromStart !== undefined) return fromStart;
    if (this.replaying && this.replayImplicitOrdinal > 0) {
      const implicit = this.replayImplicitOrdinal;
      this.replayImplicitOrdinal = 0;
      return implicit;
    }
    return this.nextSyntheticOrdinal();
  }

  /** Start seq of the oldest retained turn (0 when none). */
  oldestRetainedSeq(): number {
    const first = this.turns[0];
    if (!first) return 0;
    return this.turnStartSeqById.get(first.turnId) ?? 0;
  }

  /** Start seq of the newest turn (0 when none). */
  newestTurnStartSeq(): number {
    const last = this.turns[this.turns.length - 1];
    if (!last) return 0;
    return this.turnStartSeqById.get(last.turnId) ?? 0;
  }

  /** Last seq that belongs to the retained window: the watermark when the
   * window reaches the tail (or a retained tail turn sits beyond a sliding
   * gap), otherwise one before the first dropped turn. */
  retainedEndSeq(): number {
    if (this.newestRetainedExclusive > 0) {
      if (this.retainedBeyondCutStartSeq() > 0) return this.lastSeqValue;
      return this.newestRetainedExclusive - 1;
    }
    return this.lastSeqValue;
  }

  /** The exclusive upper cut of the retained window when newer turns were
   * dropped by an older-page slide (0 when the window reaches the live tail).
   * Turn starts at or beyond this seq are not in the retained prefix. */
  retainedCutExclusive(): number {
    return this.newestRetainedExclusive;
  }

  /** Clears the upper bound: the retained window reaches the live tail. */
  resetRetainedTailBound(): void {
    this.newestRetainedExclusive = 0;
  }

  /** Sets the exclusive upper bound of the retained window (a newer page
   * ended before the tail and the events beyond it are not loaded). */
  markRetainedTailBound(exclusiveSeq: number): void {
    this.newestRetainedExclusive = exclusiveSeq > 0 ? exclusiveSeq : 0;
  }

  /** Ordinal of the first retained session turn (0 when empty or when the
   * retained window holds only non-session/synthetic turns). */
  firstOrdinal(): number {
    for (const turn of this.turns) {
      if (turn.ordinal > 0) return turn.ordinal;
    }
    return 0;
  }

  /** Inclusive seq ranges of events that belong to the retained turns.
   * With a sliding cut and a retained tail turn beyond it (open tail kept
   * across a gap), events between the prefix cut and the tail turn belong to
   * evicted turns and are excluded. The engine's retained event cache is
   * pruned against these ranges so memory stays proportional to the window
   * (jixoai/keel#687 P1). Merged into maximal contiguous ranges. */
  retainedEventRanges(): Array<{ start: number; end: number }> {
    if (this.turns.length === 0) return [];
    const starts = this.retainedTurnStarts();
    if (starts.length === 0) return [];
    const cut = this.newestRetainedExclusive;
    const raw: Array<{ start: number; end: number }> = [];
    for (let i = 0; i < starts.length; i += 1) {
      const start = starts[i]!;
      const next = starts[i + 1];
      let end: number;
      if (next !== undefined) {
        end = next - 1;
        if (cut > 0 && start < cut && next >= cut) end = cut - 1;
      } else {
        end = cut > 0 && start < cut ? cut - 1 : this.lastSeqValue;
      }
      if (end >= start) raw.push({ start, end });
    }
    const merged: Array<{ start: number; end: number }> = [];
    for (const range of raw) {
      const last = merged[merged.length - 1];
      if (last && range.start <= last.end + 1) last.end = Math.max(last.end, range.end);
      else merged.push({ ...range });
    }
    return merged;
  }

  /** Retained turn start seqs ordered ascending (display-independent helper
   * for the cache range builder). */
  private retainedTurnStarts(): number[] {
    const starts: number[] = [];
    for (const turn of this.turns) {
      const start = this.turnStartSeqById.get(turn.turnId) ?? 0;
      if (start > 0) starts.push(start);
    }
    starts.sort((a, b) => a - b);
    return starts;
  }

  /** Start seq of a retained tail turn that sits beyond the cut (older-page
   * eviction kept the tail turn across a gap) — 0 when none. */
  retainedBeyondCutStartSeq(): number {
    if (this.newestRetainedExclusive <= 0) return 0;
    const last = this.turns[this.turns.length - 1];
    if (!last) return 0;
    const start = this.turnStartSeqById.get(last.turnId) ?? 0;
    return start >= this.newestRetainedExclusive ? start : 0;
  }

  /** Start seq of a retained open tail turn that sits beyond the cut, or 0.
   * Its live frames are the only events at or beyond `newestRetainedExclusive`
   * that may still apply. */
  retainedOpenTailStartSeq(): number {
    const last = this.turns[this.turns.length - 1];
    if (!last || !isOpen(last.status)) return 0;
    return this.retainedBeyondCutStartSeq();
  }

  /** Whether an event at this seq may be applied while the retained window
   * stops below the tail (it belongs to a retained open tail turn). */
  allowsBeyondRetainedCut(seq: number): boolean {
    if (this.newestRetainedExclusive <= 0) return true;
    if (seq < this.newestRetainedExclusive) return true;
    const openTailStart = this.retainedOpenTailStartSeq();
    return openTailStart > 0 && seq >= openTailStart;
  }

  /** A segment's start is the commit clock of the input that opened it, but
   * only for an idle user prompt: a queued turn starts when the previous
   * settled turn ended (its input may have arrived long before), and a guide
   * segment starts at the boundary where the previous segment's work ended
   * (its input may have arrived mid-tool). Without a plausible boundary stamp
   * the segment stays undated and the renderer uses the local clock. */
  private newSegment(turn: TurnView, trigger: InputView | undefined, index: number): WorkSegment {
    const segment: WorkSegment = {
      segmentId: `${turn.turnId}:s${index}`,
      toolCalls: [],
    };
    if (trigger) {
      segment.triggerInput = trigger;
      const seed = this.segmentSeed(turn, trigger, index);
      if (seed !== undefined) segment.startedAt = seed;
    }
    return segment;
  }

  private segmentSeed(turn: TurnView, trigger: InputView, index: number): number | undefined {
    const arrived = plausibleTimestamp(trigger.createdAt);
    if (index > 0) {
      // A guide/steer segment opens at the boundary where the prior segment's
      // work ended; the guide's arrival may be much earlier (mid-tool). With
      // no plausible prior boundary the segment stays undated.
      const previous = turn.workSegments[index - 1];
      const previousEnd = previous ? plausibleTimestamp(previous.endedAt) : undefined;
      if (previousEnd === undefined) return undefined;
      return arrived !== undefined ? Math.max(previousEnd, arrived) : previousEnd;
    }
    // An idle user_prompt seed is strictly its own input's commit time (or
    // undated for legacy/mixed logs without a plausible stamp): it must never
    // inherit a previous turn's end, which would show the idle gap as elapsed
    // work. A queued/continuation turn starts at the newest prior settled
    // turn's end (its input may have arrived while that turn was still running).
    if (turn.origin === "user_prompt") return arrived;
    const previousEnd = this.previousSettledEnd();
    if (previousEnd === undefined) return undefined;
    return arrived !== undefined ? Math.max(arrived, previousEnd) : previousEnd;
  }

  /** The newest prior settled turn's last segment end, or undefined when that
   * turn has no plausible end (a queued turn must not fall back to the input's
   * arrival time). */
  private previousSettledEnd(): number | undefined {
    for (let i = this.turns.length - 1; i >= 0; i -= 1) {
      const previous = this.turns[i]!;
      if (isOpen(previous.status)) continue;
      const last = previous.workSegments[previous.workSegments.length - 1];
      return last ? plausibleTimestamp(last.endedAt) : undefined;
    }
    return undefined;
  }

  private addSegment(turn: TurnView, trigger: InputView | undefined): WorkSegment {
    const segment = this.newSegment(turn, trigger, turn.workSegments.length);
    turn.workSegments.push(segment);
    return segment;
  }

  /** Widen a segment's ledger-derived time window: the earliest and the latest
   * event timestamp seen in it. No timestamp, no claim — the renderer uses a
   * local clock for what the ledger has not dated yet. Implausible stamps
   * (0 / second-precision) are refused here too: a parser must never plant an
   * epoch-zero window the timer would render as a天文数字. */
  private touchSegment(segment: WorkSegment, timestamp: number | undefined): void {
    if (timestamp === undefined || !Number.isFinite(timestamp) || timestamp < EARLIEST_PLAUSIBLE_MS) return;
    if (segment.startedAt === undefined || timestamp < segment.startedAt) segment.startedAt = timestamp;
    if (segment.endedAt === undefined || timestamp > segment.endedAt) segment.endedAt = timestamp;
  }

  private pushPostTurn(turn: TurnView, kind: string, seq: number, note?: string): void {
    const entry: { kind: string; seq: number; note?: string } = { kind, seq };
    if (note !== undefined) entry.note = note;
    turn.postTurnEvents.push(entry);
  }

  private trimTurns(): void {
    if (this.windowTurns <= 0) return;
    if (this.turns.length <= this.windowTurns) return;
    // Retained turns never exceed the window, and an open turn is never
    // evicted: drop the oldest CLOSED turns until the cap holds. If an open
    // turn is older than the evicted ones, the retained window keeps it with a
    // gap (tail sentinel/loadNewer semantics; jixoai/keel#687 P1-1).
    const removeCount = this.turns.length - this.windowTurns;
    const remove = new Set<TurnView>();
    for (let i = 0; i < this.turns.length && remove.size < removeCount; i += 1) {
      const turn = this.turns[i]!;
      if (isOpen(turn.status)) continue;
      remove.add(turn);
    }
    if (remove.size === 0) return;
    const removed: TurnView[] = [];
    this.turns = this.turns.filter((turn) => {
      if (remove.has(turn)) {
        removed.push(turn);
        return false;
      }
      return true;
    });
    this.evictTurns(removed);
  }

  /** Drops the newest closed turns beyond `keep` (windowed prepend overflow)
   * and returns how many turns were removed. The retained count stays within
   * `keep`: an open turn is never evicted, but it is COUNTED in the window,
   * so closed turns newer than it (or beyond the cap) leave the window; when
   * an open tail turn stays and the evicted closed turns sit before it, the
   * retained window has a gap (the tail sentinel/loadNewer fills it). */
  dropNewestTurns(keep: number): number {
    if (this.turns.length <= keep) return 0;
    const removed: TurnView[] = [];
    const dropped = new Set<TurnView>();
    let remaining = this.turns.length;
    for (let i = this.turns.length - 1; i >= 0 && remaining > keep; i -= 1) {
      const turn = this.turns[i]!;
      if (isOpen(turn.status)) continue;
      removed.push(turn);
      dropped.add(turn);
      remaining -= 1;
    }
    if (removed.length > 0) {
      this.turns = this.turns.filter((turn) => !dropped.has(turn));
      // The oldest popped turn marks where the retained window ends.
      let minStart = 0;
      for (const turn of removed) {
        const start = this.turnStartSeqById.get(turn.turnId) ?? 0;
        if (start > 0 && (minStart === 0 || start < minStart)) minStart = start;
      }
      if (minStart > 0) {
        this.newestRetainedExclusive =
          this.newestRetainedExclusive === 0
            ? minStart
            : Math.min(this.newestRetainedExclusive, minStart);
      }
      this.evictTurns(removed);
      const keptLast = this.turns[this.turns.length - 1];
      if (keptLast && keptLast.ordinal > 0) this.ordinal = keptLast.ordinal;
    }
    return removed.length;
  }

  private evictTurns(removed: TurnView[]): void {
    for (const turn of removed) this.unindexTurn(turn);
    if (removed.length > 0) this.onEvictedTurns?.(removed.map((turn) => turn.turnId));
  }

  private unindexTurn(turn: TurnView): void {
    if (this.turnById.get(turn.turnId) === turn) this.turnById.delete(turn.turnId);
    this.turnStartSeqById.delete(turn.turnId);
    for (const input of turn.visibleInputs) {
      if (input.consumed && input.seq !== undefined && this.inputsBySeq.get(input.seq) === input) {
        this.inputsBySeq.delete(input.seq);
      }
    }
    for (const segment of turn.workSegments) {
      for (const call of segment.toolCalls) {
        const entry = this.toolCallIndex.get(call.toolCallId);
        if (entry && entry.turn === turn) this.toolCallIndex.delete(call.toolCallId);
      }
    }
  }

  private newestOpenTurn(): TurnView | undefined {
    for (let i = this.turns.length - 1; i >= 0; i -= 1) {
      const turn = this.turns[i];
      if (turn && isOpen(turn.status)) return turn;
    }
    return undefined;
  }

  private hasOpenTurn(): boolean {
    return this.newestOpenTurn() !== undefined;
  }

  private addPending(entry: PendingInput): void {
    this.pending.set(entry.view.requestId, entry);
    this.pendingOrder.push(entry.view.requestId);
  }

  private removePending(requestId: string): void {
    if (!this.pending.has(requestId)) return;
    this.pending.delete(requestId);
    const index = this.pendingOrder.indexOf(requestId);
    if (index >= 0) this.pendingOrder.splice(index, 1);
  }

  private movePendingToFront(requestId: string): void {
    const index = this.pendingOrder.indexOf(requestId);
    if (index > 0) {
      this.pendingOrder.splice(index, 1);
      this.pendingOrder.unshift(requestId);
    }
  }

  private hasImmediateReservation(): boolean {
    for (const requestId of this.pendingOrder) {
      if (this.pending.get(requestId)?.immediate) return true;
    }
    return false;
  }

  private downgradePendingGuides(): void {
    for (const requestId of this.pendingOrder) {
      const pending = this.pending.get(requestId);
      if (pending && pending.view.delivery === "guide") {
        pending.view.delivery = "queue";
        pending.view.downgraded = true;
      }
    }
  }

  private rememberRequest(requestId: string): void {
    if (this.knownRequests.has(requestId)) return;
    this.knownRequests.add(requestId);
    this.knownRequestOrder.push(requestId);
    if (this.knownRequestOrder.length > KNOWN_REQUESTS_LIMIT) {
      const evicted = this.knownRequestOrder.shift();
      if (evicted !== undefined) {
        this.knownRequests.delete(evicted);
        this.inputByRequest.delete(evicted);
      }
    }
  }

  private isAscending(events: readonly WireEvent[]): boolean {
    for (let i = 1; i < events.length; i += 1) {
      const prev = events[i - 1];
      const next = events[i];
      if (!prev || !next || next.seq < prev.seq) return false;
    }
    return true;
  }
}

function recomputeAssistantOutput(turn: TurnView): string | undefined {
  let output: string | undefined;
  for (const segment of turn.workSegments) {
    if (!segment.assistantText) continue;
    output = output ? `${output}\n\n${segment.assistantText}` : segment.assistantText;
  }
  return output;
}

/** Two web searches are the same listed fact when their provider, query list,
 * result urls/titles and error agree. Used to collapse a duplicate block inside
 * ONE assistant message only; distinct events (distinct seqs) are distinct
 * recorded steps and separate entries stay, because seq replay idempotence is
 * already guaranteed by the watermark in `apply()` / `hydrate()` /
 * `hydrateWindow()`. */
function sameWebSearch(a: WebSearchView, b: WebSearchView): boolean {
  if ((a.provider ?? "") !== (b.provider ?? "")) return false;
  if ((a.error ?? "") !== (b.error ?? "")) return false;
  if (a.queries.length !== b.queries.length) return false;
  for (let i = 0; i < a.queries.length; i += 1) {
    if (a.queries[i] !== b.queries[i]) return false;
  }
  if (a.results.length !== b.results.length) return false;
  for (let i = 0; i < a.results.length; i += 1) {
    const left = a.results[i]!;
    const right = b.results[i]!;
    if (left.url !== right.url || (left.title ?? "") !== (right.title ?? "")) return false;
  }
  return true;
}

function dedupeWebSearches(incoming: WebSearchView[]): WebSearchView[] {
  const out: WebSearchView[] = [];
  for (const search of incoming) {
    if (out.some((existing) => sameWebSearch(existing, search))) continue;
    out.push(search);
  }
  return out;
}

/** Two citations are the same listed fact when their display fields agree.
 * Per-event dedupe only (see `sameWebSearch`). */
function sameCitation(a: TextCitationView, b: TextCitationView): boolean {
  return (
    a.url === b.url &&
    (a.type ?? "") === (b.type ?? "") &&
    (a.title ?? "") === (b.title ?? "") &&
    (a.citedText ?? "") === (b.citedText ?? "") &&
    a.startIndex === b.startIndex &&
    a.endIndex === b.endIndex
  );
}

function dedupeCitations(incoming: TextCitationView[]): TextCitationView[] {
  const out: TextCitationView[] = [];
  for (const citation of incoming) {
    if (out.some((existing) => sameCitation(existing, citation))) continue;
    out.push(citation);
  }
  return out;
}
