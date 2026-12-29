// SurfaceEngine: the host-facing facade over ConversationProjection.
//
// What it adds on top of the pure projection:
//   - optimistic `submit` (idempotent by requestId);
//   - `subscribe` notifications (synchronous, re-entrancy safe);
//   - partial-frame storage (never part of ConversationView);
//   - EventSource attach/detach with the reconnect state machine:
//       list(after cursor) -> apply pages -> stream(after cursor)
//     and a gap fill on every transition back to "open".
//
// No fetch, no timers, no DOM.

import type {
  ConnectionState,
  ConversationView,
  DecisionView,
  Delivery,
  EventSource,
  InputView,
  PendingInputView,
  QueueItemView,
  SurfaceEngine,
  WireEvent,
} from "./types";
import {
  ConversationProjection,
  type ApplyResult,
  type ProjectionOptions,
} from "./projection";
import { isTurnBoundaryEvent } from "./events";

export type EngineOptions = ProjectionOptions;

export interface SubmitOptions {
  /** Explicit "send now" (stop barrier + reservation). Ignored while idle. */
  immediate?: boolean;
}

export interface AttachOptions {
  /** Ask for token-level partial frames (omitted/false = committed events only). */
  partials?: boolean;
  /** Snapshot page size for `list()`. Default 500. */
  limit?: number;
}

/** A turn-aligned page returned by a paged event source (jixoai/keel#681). */
export interface EventPage {
  events: WireEvent[];
  /** First event seq in the page (0 when empty): pass as before= for older. */
  nextBeforeSeq: number;
  /** Last event seq in the page (0 when empty): pass as after= for newer. */
  nextAfterSeq: number;
  hasOlder: boolean;
  hasNewer: boolean;
  /** 1-based ordinal of the page's first turn, when the server provides it. */
  firstOrdinal?: number;
  /** 1-based ordinal of the last turn in the page, when provided. */
  lastOrdinal?: number;
  /** Presence: the page holds the session's first turn (no older turns). */
  atStart?: boolean;
}

/** Range request for a paged event source. At most one cursor is set, or
 * neither for the newest tail page. */
export interface EventRangeRequest {
  before?: number;
  after?: number;
  turns?: number;
}

/** Additive paging capability (types.ts is frozen): an EventSource that can
 * serve turn-aligned ranges. Sources without `range` fall back to `list`. */
export interface PagedEventSource extends EventSource {
  range(req: EventRangeRequest): Promise<EventPage>;
}

export function isPagedEventSource(source: EventSource): source is PagedEventSource {
  return typeof (source as Partial<PagedEventSource>).range === "function";
}

/** Windowed mode state exposed to the host (sentinel loading / tests). */
export interface WindowState {
  /** Turns currently retained in the view. */
  loadedTurns: number;
  /** Retained window cap (0 = unbounded). */
  windowTurns: number;
  /** Initial-load / load-more page size in turns (default 100). */
  pageTurns: number;
  /** Older history exists beyond the head sentinel. */
  hasOlder: boolean;
  /** Newer history exists beyond the tail sentinel (loadNewer). */
  hasNewer: boolean;
  /** First event seq in the retained window (0 when empty). */
  oldestSeq: number;
  /** Last event seq belonging to the retained window (the watermark when the
   * window reaches the live tail). */
  newestSeq: number;
  /** Projection watermark (last applied seq). */
  watermarkSeq: number;
  /** 1-based ordinal of the retained window's first turn (0 when empty). */
  firstOrdinal: number;
  /** Event seq where older-page turns end / initial turns begin: the head
   * sentinel row sits at this boundary (0 when every retained turn is on
   * the newer side). Rows loaded by loadOlder have a smaller seq. */
  headBoundarySeq: number;
  /** Event seq where initial turns end / newer-page turns begin: the tail
   * sentinel row sits at this boundary (0 = no newer page loaded). */
  tailBoundarySeq: number;
  /** True while an older or newer page request is in flight. */
  loadingOlder: boolean;
  loadingNewer: boolean;
  /** Number of raw events retained in the engine's window cache: bounded by
   * the retained turns, not the session length (jixoai/keel#687 P1). */
  retainedEventCount?: number;
}

export interface WindowedAttachOptions extends AttachOptions {
  /** Retained window size in turns. Defaults to the engine's windowTurns. */
  windowTurns?: number;
  /** Initial-load / load-more page size in turns. Default 100. */
  pageTurns?: number;
}

export interface LoadPageResult {
  /** Turns added by the page (0 when nothing loaded). */
  loadedTurns: number;
  /** Whether an older/newer page still exists after this load. */
  hasOlder?: boolean;
  hasNewer?: boolean;
  /** True when no request was made (nothing to load or one is in flight). */
  skipped: boolean;
}

export interface PartialFrame {
  text: string;
  turnId?: string;
}

const DEFAULT_PAGE_LIMIT = 500;
const MAX_SNAPSHOT_PAGES = 100_000;

export class ChatSurfaceEngine implements SurfaceEngine {
  private readonly projection: ConversationProjection;
  private readonly listeners = new Set<() => void>();

  private latestPartial: PartialFrame | null = null;
  /** Windowed mode cursors/metadata (jixoai/keel#681). */
  private hasOlder = false;
  private hasNewer = false;
  private loadingOlderValue = false;
  private loadingNewerValue = false;
  private windowedAttached = false;
  private windowedOptions: WindowedAttachOptions = {};
  private headBoundarySeq = 0;
  private tailBoundarySeq = 0;
  /** End seq of the retained contiguous prefix while a tail gap exists
   * (turns evicted by an older-page slide, or a live slide across a gap);
   * 0 when the retained window has no gap (jixoai/keel#687). */
  private gapCursorSeq = 0;

  private attachToken = 0;
  private attachedSource: EventSource | null = null;
  private attachedOptions: AttachOptions = {};
  private cancelStream: (() => void) | null = null;
  private sawDisconnect = false;
  private resyncChain: Promise<void> = Promise.resolve();
  /** Events the projection applied during the current single-event apply
   * call, including gap-buffer flushes (jixoai/keel#695). Null outside that
   * call (and during hydrateWindow replay, which rebuilds the cache itself). */
  private appliedDuringCall: WireEvent[] | null = null;

  constructor(options: EngineOptions | string) {
    const opts = typeof options === "string" ? { sessionId: options } : options;
    this.projection = new ConversationProjection({
      ...opts,
      // A committed boundary can land on paths the per-call apply result does
      // not describe: a resync page (applyMany) whose stream copy is later a
      // "duplicate", or an event flushed from the gap buffer. The projection
      // reports every applied event, so the preview is cleared on all of them
      // and the windowed engine retains every gap-buffer flushed event
      // (jixoai/keel#695).
      onApplied: (event) => {
        if (this.endsPartial(event.kind)) this.latestPartial = null;
        this.appliedDuringCall?.push(event);
      },
    });
  }

  // ---------------------------------------------------------------------
  // SurfaceEngine
  // ---------------------------------------------------------------------

  view(): ConversationView {
    return this.projection.view();
  }

  submit(text: string, delivery: Delivery, requestId: string, opts: SubmitOptions = {}): InputView {
    const input = this.projection.submit(text, delivery, requestId, opts);
    this.notify();
    return input;
  }

  /** Drop an optimistic submission the transport never accepted. */
  abandon(requestId: string): void {
    this.projection.abandon(requestId);
    this.notify();
  }

  /** Convenience for the explicit "send now" path. */
  submitNow(text: string, requestId: string): InputView {
    return this.submit(text, "queue", requestId, { immediate: true });
  }

  apply(event: WireEvent): ApplyResult {
    const result = this.applyEvent(event, true);
    return result;
  }

  /**
   * Windowed-aware single-event apply. While a prepended older page has pushed
   * the retained window off the live tail (a cut exists and the event is not
   * already landing on a retained open tail turn), a committed live event at
   * the tail slides the retained window to the newest side (the oldest turns
   * leave) so live tail growth always lands and every send keeps its running
   * turn visible. The gap this creates is NOT hidden: the engine keeps the gap
   * cursor and reports hasNewer, so the tail sentinel/loadNewer can fill the
   * missing turns (jixoai/keel#687 P1-2).
   */
  private applyEvent(event: WireEvent, notify: boolean): ApplyResult {
    const seq = event?.seq;
    if (this.windowedAttached) {
      const cut = this.projection.retainedCutExclusive();
      if (
        cut > 0 &&
        typeof seq === "number" &&
        Number.isFinite(seq) &&
        seq > this.projection.lastSeq &&
        !this.projection.allowsBeyondRetainedCut(seq)
      ) {
        const gapCursor = cut - 1;
        const merged = dedupeBySeq([...this.retainedEvents(), event]);
        const firstOrdinal = this.projection.firstOrdinal();
        this.projection.resetRetainedTailBound();
        this.projection.hydrateWindow(merged, {
          firstOrdinal,
          preserveHostState: true,
          keep: "newest",
        });
        this.retainedEventCache = [];
        this.rememberEvents(merged);
        this.gapCursorSeq = gapCursor;
        this.hasNewer = true;
        this.tailBoundarySeq = cut;
        if (notify) this.notify();
        return "applied";
      }
    }
    const collected: WireEvent[] = [];
    const previousCollected = this.appliedDuringCall;
    if (this.windowedAttached) this.appliedDuringCall = collected;
    let result: ApplyResult;
    try {
      result = this.projection.apply(event);
    } finally {
      this.appliedDuringCall = previousCollected;
    }
    if (result === "applied" && this.windowedAttached) {
      // `collected` covers the trigger event plus every event the projection
      // flushed out of its gap buffer in seq order (jixoai/keel#695);
      // rememberEvents dedupes by increasing seq, so the in-order path keeps
      // the same result. Flushed events passed the projection's insert-time
      // cut/open-tail guards and stay bounded by truncateRetainedCache.
      this.rememberEvents(collected.length > 0 ? collected : [event]);
    }
    // The projection's onApplied hook clears the partial for every applied
    // boundary, including the gap-buffer events this call flushes.
    if (notify && (result === "applied" || result === "buffered")) this.notify();
    if (result === "buffered") this.scheduleResync();
    return result;
  }

  /**
   * The committed events that end a partial's validity. `assistant.message`
   * commits the text the partial was previewing; `run.finished` and
   * `run.failed` end the run — a run that ends without a message (an error,
   * an interrupt, a cancel) must not leave its partial on screen as the next
   * run's preview.
   */
  private endsPartial(kind: string): boolean {
    return kind === "assistant.message" || kind === "run.finished" || kind === "run.failed";
  }

  applyMany(events: readonly WireEvent[]): number {
    if (events.length === 0) return 0;
    if (this.windowedAttached) {
      // Windowed resync pages go through the same per-event path so the
      // retained cache, cut/gap state and live-slide semantics stay exact
      // (jixoai/keel#687 P1-3).
      const ordered = [...events].sort((a, b) => a.seq - b.seq);
      let applied = 0;
      let changed = false;
      for (const event of ordered) {
        const result = this.applyEvent(event, false);
        if (result === "applied") applied += 1;
        if (result === "applied" || result === "buffered") changed = true;
      }
      if (changed) this.notify();
      if (this.projection.needsResync()) this.scheduleResync();
      return applied;
    }
    const applied = this.projection.applyMany(events);
    if (applied > 0) this.notify();
    if (this.projection.needsResync()) this.scheduleResync();
    return applied;
  }

  /** Host-synthesized decision event (from the durable decision journal). It
   * never advances the event watermark; the projection keys decisions by id. */
  applyDecision(event: WireEvent): void {
    this.projection.applyDecision(event);
    this.notify();
  }

  applyPartial(partial: PartialFrame): void {
    this.latestPartial = { text: partial.text, turnId: partial.turnId };
    // Partials never enter ConversationView; subscribers read engine.partial().
    this.notify();
  }

  hydrate(events: readonly WireEvent[]): void {
    this.projection.hydrate(events);
    this.latestPartial = null;
    this.notify();
  }

  requestStop(): void {
    if (this.projection.requestStop()) this.notify();
  }

  subscribe(listener: () => void): () => void {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  }

  // ---------------------------------------------------------------------
  // Extensions beyond the frozen SurfaceEngine surface
  // ---------------------------------------------------------------------

  /** Latest non-durable token partial (or null). */
  partial(): PartialFrame | null {
    return this.latestPartial;
  }

  canAutoDrain(): boolean {
    return this.projection.canAutoDrain();
  }

  /** A "send now" reservation ready to promote; host sends it with the same requestId. */
  promotionReady(): QueueItemView | null {
    return this.projection.promotionReady();
  }

  /** Explicit user resume: lifts the post-stop auto-drain pause. */
  resumeAutoDrain(): void {
    this.projection.resumeAutoDrain();
    this.notify();
  }

  answerDecision(decisionId: string, answer: DecisionView["answer"]): boolean {
    const changed = this.projection.answerDecision(decisionId, answer);
    if (changed) this.notify();
    return changed;
  }

  /** Replace the pending card stack with the server projection. */
  hydratePending(inputs: readonly PendingInputView[], frozen: readonly string[] = []): void {
    this.projection.hydratePending(inputs, frozen);
    this.notify();
  }

  /** Apply one already-committed card fact (the host's own answer). */
  applyPendingCard(kind: "input.edit" | "input.withdraw", payload: Record<string, unknown>): void {
    this.projection.applyPendingCard(kind, payload);
    this.notify();
  }

  setConnection(status: ConnectionState["status"]): void {
    this.projection.setConnection(status);
    this.notify();
  }

  needsResync(): boolean {
    return this.projection.needsResync();
  }

  lastSeq(): number {
    return this.projection.lastSeq;
  }

  /** Snapshot-then-subscribe. Returns a detach function. */
  async attach(source: EventSource, options: AttachOptions = {}): Promise<() => void> {
    this.detachInternal(false);
    const token = (this.attachToken += 1);
    this.attachedSource = source;
    this.attachedOptions = options;
    this.sawDisconnect = false;
    this.projection.setConnection("connecting");
    this.notify();

    try {
      await this.fillFromSource(source, options, token);
    } catch (error) {
      if (token === this.attachToken) {
        this.projection.setConnection("reconnecting");
        this.notify();
      }
      throw error;
    }
    if (token !== this.attachToken) return () => {};

    this.projection.setConnection("open");
    this.notify();

    const cancel = source.stream({
      after: this.projection.lastSeq,
      partials: options.partials === true,
      onEvent: (event) => {
        this.apply(event);
      },
      onPartial: (partial) => {
        this.applyPartial(partial);
      },
      onState: (status) => {
        this.onSourceState(status, token);
      },
    });
    let stopped = false;
    const stop = () => {
      if (stopped) return;
      stopped = true;
      try {
        cancel();
      } catch {
        // A host source that already closed must not break detach.
      }
    };
    this.cancelStream = stop;
    return () => {
      if (this.cancelStream === stop) {
        this.detachInternal(true);
      } else {
        stop();
      }
    };
  }

  /** Stops the stream and marks the connection closed. */
  disconnect(): void {
    this.detachInternal(true);
  }

  // ---------------------------------------------------------------------
  // Windowed streaming mode (jixoai/keel#681)
  // ---------------------------------------------------------------------

  /** Read-only gap state for tests/observability (jixoai/keel#687): the end
   * seq of the retained contiguous prefix while a tail gap exists (0 = none). */
  gapCursor(): number {
    return this.gapCursorSeq;
  }

  /** Inclusive seq ranges of the retained turns (jixoai/keel#687 P1/P2):
   * the core's cache and the web adaptor's per-turn indexes are bounded by
   * these ranges rather than by the watermark (an open tail kept across a
   * sliding gap leaves evicted turns outside every range). */
  retainedSeqRanges(): Array<{ start: number; end: number }> {
    return this.projection.retainedEventRanges();
  }

  /** Retained raw event cache size (test/evidence hook for the bounded window:
   * an open tail must not grow the cache with evicted turns). */
  retainedEventCount(): number {
    return this.retainedEventCache.length;
  }

  /** Current windowed-mode state (see WindowState). */
  windowState(): WindowState {
    const view = this.projection.view();
    const oldestSeq = this.projection.oldestRetainedSeq();
    return {
      loadedTurns: view.turns.length,
      windowTurns: this.projection.windowSize,
      pageTurns: this.windowedOptions.pageTurns ?? this.projection.pageTurns,
      hasOlder: this.hasOlder,
      hasNewer: this.hasNewer,
      oldestSeq,
      newestSeq: this.projection.retainedEndSeq(),
      watermarkSeq: this.projection.lastSeq,
      firstOrdinal: this.projection.firstOrdinal(),
      headBoundarySeq: this.retainedHeadBoundary(),
      tailBoundarySeq: this.retainedTailBoundary(),
      loadingOlder: this.loadingOlderValue,
      loadingNewer: this.loadingNewerValue,
      retainedEventCount: this.retainedEventCache.length,
    };
  }

  /**
   * Windowed snapshot-then-subscribe: the initial snapshot is ONE turn-aligned
   * page from the paged source (default 100 turns) instead of the whole log;
   * older/newer pages load on demand through `loadOlder`/`loadNewer`. The live
   * stream, reconnect/resync and gap semantics are the same as `attach`.
   */
  async attachWindowed(source: EventSource, options: WindowedAttachOptions = {}): Promise<() => void> {
    const pageTurns = options.pageTurns && options.pageTurns > 0 ? Math.floor(options.pageTurns) : this.projection.pageTurns;
    const windowTurns = options.windowTurns ?? this.projection.windowSize;
    this.windowedOptions = { ...options, pageTurns };
    this.windowedAttached = true;
    this.hasOlder = false;
    this.hasNewer = false;
    this.gapCursorSeq = 0;
    this.detachInternal(false);
    const token = (this.attachToken += 1);
    this.attachedSource = source;
    this.attachedOptions = { ...options, limit: options.limit ?? pageTurns };
    this.sawDisconnect = false;
    this.projection.setWindowTurns(windowTurns);
    this.projection.setConnection("connecting");
    this.notify();

    try {
      await this.fillWindowFromSource(source, token, { initial: true });
    } catch (error) {
      if (token === this.attachToken) {
        this.projection.setConnection("reconnecting");
        this.notify();
      }
      throw error;
    }
    if (token !== this.attachToken) return () => {};

    this.projection.setConnection("open");
    this.notify();

    const cancel = source.stream({
      after: this.projection.lastSeq,
      partials: options.partials === true,
      onEvent: (event) => {
        this.apply(event);
      },
      onPartial: (partial) => {
        this.applyPartial(partial);
      },
      onState: (status) => {
        this.onSourceState(status, token);
      },
    });
    let stopped = false;
    const stop = () => {
      if (stopped) return;
      stopped = true;
      try {
        cancel();
      } catch {
        // A host source that already closed must not break detach.
      }
    };
    this.cancelStream = stop;
    return () => {
      if (this.cancelStream === stop) {
        this.detachInternal(true);
      } else {
        stop();
      }
    };
  }

  /** Loads the next older page (head sentinel direction). One request at a
   * time; returns skipped when nothing older exists or a load is in flight. */
  async loadOlder(): Promise<LoadPageResult> {
    const source = this.attachedSource;
    if (!this.windowedAttached || !source || this.loadingOlderValue || !this.hasOlder) {
      return { loadedTurns: 0, hasOlder: this.hasOlder, hasNewer: this.hasNewer, skipped: true };
    }
    const token = this.attachToken;
    const pageTurns = this.windowedOptions.pageTurns ?? this.projection.pageTurns;
    const before = this.projection.oldestRetainedSeq();
    if (before <= 0) {
      this.hasOlder = false;
      this.notify();
      return { loadedTurns: 0, hasOlder: false, hasNewer: this.hasNewer, skipped: true };
    }
    this.loadingOlderValue = true;
    this.notify();
    try {
      const page = await this.fetchRange(source, { before, turns: pageTurns });
      if (token !== this.attachToken) return { loadedTurns: 0, skipped: true };
      const added = this.applyOlderPage(page);
      this.hasOlder = page.hasOlder;
      this.hasNewer = page.hasNewer || this.hasNewer;
      return { loadedTurns: added, hasOlder: this.hasOlder, hasNewer: this.hasNewer, skipped: false };
    } finally {
      if (token === this.attachToken) {
        this.loadingOlderValue = false;
        this.notify();
      }
    }
  }

  /** Loads the next newer page (tail sentinel direction). */
  async loadNewer(): Promise<LoadPageResult> {
    const source = this.attachedSource;
    if (!this.windowedAttached || !source || this.loadingNewerValue || !this.hasNewer) {
      return { loadedTurns: 0, hasOlder: this.hasOlder, hasNewer: this.hasNewer, skipped: true };
    }
    const token = this.attachToken;
    const pageTurns = this.windowedOptions.pageTurns ?? this.projection.pageTurns;
    // A prepended (older) window may have dropped the newest turns: page
    // newer from the retained end, not from the watermark (events beyond it
    // were already applied and must not be re-applied as a gap). When a tail
    // gap exists (older prepends evicted turns, or a live slide crossed a
    // gap), page from the end of the retained contiguous prefix so the missing
    // turns are filled in order (jixoai/keel#687).
    const cut = this.projection.retainedCutExclusive();
    const gapCursor = this.gapCursorSeq > 0 ? this.gapCursorSeq : cut > 0 ? cut - 1 : 0;
    const inGap = gapCursor > 0;
    const after = this.projection.retainedEndSeq();
    const newestTurnStart = this.projection.newestTurnStartSeq();
    const tailCursor = after < this.projection.lastSeq ? after : newestTurnStart - 1;
    const cursor = inGap ? gapCursor : tailCursor;
    this.loadingNewerValue = true;
    this.notify();
    try {
      const page = await this.fetchRange(source, { after: cursor > 0 ? cursor : after, turns: pageTurns });
      if (token !== this.attachToken) return { loadedTurns: 0, skipped: true };
      const boundaryBefore = page.events.length ? firstTurnBoundarySeq(page.events) : 0;
      // A cursor placed at the newest retained turn's start re-delivers that
      // turn (deduped); the tail sentinel belongs before the first NEW turn.
      const boundarySeq =
        !inGap && cursor > 0 && cursor === newestTurnStart - 1
          ? secondTurnBoundarySeq(page.events) || boundaryBefore
          : boundaryBefore;
      const added = this.applyNewerPage(page);
      if (inGap) {
        if (page.hasNewer) {
          // The page filled part of the gap; the rest stays reachable from the
          // page's last emitted seq.
          this.gapCursorSeq = page.nextAfterSeq > 0 ? page.nextAfterSeq : cursor;
          this.hasNewer = true;
          if (boundarySeq > 0) this.tailBoundarySeq = boundarySeq;
        } else {
          // The gap is closed: the retained window now reaches the live tail
          // (reset the cut so live frames apply directly again).
          this.gapCursorSeq = 0;
          this.projection.resetRetainedTailBound();
          this.tailBoundarySeq = 0;
          this.hasNewer = false;
        }
      } else {
        if (boundarySeq > 0) {
          // The tail sentinel sits before the turns this page added (they
          // appear after it in ledger order, pushing it out of view when the
          // reader follows the bottom).
          this.tailBoundarySeq = boundarySeq;
        }
        if (!page.hasNewer) {
          // Reaching the live tail: the retained window now covers the newest
          // committed events, so live frames apply directly again and there is
          // no tail sentinel row to place.
          this.projection.resetRetainedTailBound();
          this.tailBoundarySeq = 0;
        }
        this.hasNewer = page.hasNewer;
      }
      this.hasOlder = page.hasOlder || this.hasOlder || added > 0;
      return { loadedTurns: added, hasOlder: this.hasOlder, hasNewer: this.hasNewer, skipped: false };
    } finally {
      if (token === this.attachToken) {
        this.loadingNewerValue = false;
        this.notify();
      }
    }
  }

  /** Whether windowed mode is active on this engine. */
  windowed(): boolean {
    return this.windowedAttached;
  }

  /** Re-subscribes the live stream of the SAME source without rebuilding the
   * retained window (a partials toggle / stream restart). The loaded older
   * pages stay; a fresh reconnect gap is filled from the watermark. */
  async reattachStream(source: EventSource, options: { partials?: boolean } = {}): Promise<() => void> {
    if (!this.windowedAttached) {
      return this.attachWindowed(source, { ...this.windowedOptions, ...options });
    }
    if (
      this.attachedSource !== source &&
      sourceIdentity(this.attachedSource) !== sourceIdentity(source)
    ) {
      // A different session source cannot reuse this window: rebuild it.
      return this.attachWindowed(source, { ...this.windowedOptions, ...options });
    }
    this.attachedSource = source;
    const token = (this.attachToken += 1);
    if (this.cancelStream) {
      const cancel = this.cancelStream;
      this.cancelStream = null;
      try {
        cancel();
      } catch {
        // ignore
      }
    }
    this.attachedOptions = { ...this.attachedOptions, partials: options.partials === true };
    this.projection.setConnection("connecting");
    this.notify();
    try {
      await this.fillWindowFromSource(source, token, { initial: false });
    } catch (error) {
      if (token === this.attachToken) {
        this.projection.setConnection("reconnecting");
        this.notify();
      }
      throw error;
    }
    if (token !== this.attachToken) return () => {};
    this.projection.setConnection("open");
    this.notify();
    const cancel = source.stream({
      after: this.projection.lastSeq,
      partials: options.partials === true,
      onEvent: (event) => {
        this.apply(event);
      },
      onPartial: (partial) => {
        this.applyPartial(partial);
      },
      onState: (status) => {
        this.onSourceState(status, token);
      },
    });
    let stopped = false;
    const stop = () => {
      if (stopped) return;
      stopped = true;
      try {
        cancel();
      } catch {
        // ignore
      }
    };
    this.cancelStream = stop;
    return () => {
      if (this.cancelStream === stop) this.detachInternal(true);
      else stop();
    };
  }

  /** Whether the sentinel is still within the retained window (its boundary
   * keeps it between the older-loaded and initial turns). */
  sentinelWindow(): { hasOlder: boolean; hasNewer: boolean; headBoundarySeq: number; tailBoundarySeq: number; oldestSeq: number; newestSeq: number } {
    const state = this.windowState();
    return {
      hasOlder: state.hasOlder,
      hasNewer: state.hasNewer,
      headBoundarySeq: state.headBoundarySeq,
      tailBoundarySeq: state.tailBoundarySeq,
      oldestSeq: state.oldestSeq,
      newestSeq: state.newestSeq,
    };
  }

  private retainedHeadBoundary(): number {
    if (!this.windowedAttached || this.headBoundarySeq <= 0) return 0;
    const oldest = this.projection.oldestRetainedSeq();
    // The boundary still has turns on its newer side when a retained turn
    // starts at or beyond it; otherwise the boundary row sits at the tail.
    return oldest > 0 && this.headBoundarySeq > oldest ? this.headBoundarySeq : 0;
  }

  private retainedTailBoundary(): number {
    if (!this.windowedAttached || this.tailBoundarySeq <= 0) return 0;
    const end = this.projection.retainedEndSeq();
    if (this.tailBoundarySeq <= end) return this.tailBoundarySeq;
    // A gap boundary sits right after the retained contiguous prefix.
    if (this.hasNewer && this.tailBoundarySeq === end + 1) return this.tailBoundarySeq;
    return 0;
  }

  // ---------------------------------------------------------------------
  // Internals
  // ---------------------------------------------------------------------

  private onSourceState(status: ConnectionState["status"], token: number): void {
    if (token !== this.attachToken) return;
    this.projection.setConnection(status);
    this.notify();
    if (status === "reconnecting" || status === "closed") {
      this.sawDisconnect = true;
      return;
    }
    if (status === "open" && (this.sawDisconnect || this.projection.needsResync())) {
      this.sawDisconnect = false;
      // Re-list before trusting the resumed stream: this is the spec's
      // "snapshot first, then subscribe" rule applied to every reconnect.
      this.scheduleResync();
    }
  }

  private scheduleResync(): void {
    const source = this.attachedSource;
    if (!source) return;
    const token = this.attachToken;
    this.resyncChain = this.resyncChain
      .then(async () => {
        if (token !== this.attachToken) return;
        if (this.windowedAttached) {
          await this.fillWindowFromSource(source, token, { initial: false });
        } else {
          await this.fillFromSource(source, this.attachedOptions, token);
        }
      })
      .catch(() => {
        // The next "open" transition (or an explicit attach) retries.
      });
  }

  private async fillFromSource(source: EventSource, options: AttachOptions, token: number): Promise<void> {
    const limit = options.limit && options.limit > 0 ? options.limit : DEFAULT_PAGE_LIMIT;
    let appliedTotal = 0;
    for (let page = 0; page < MAX_SNAPSHOT_PAGES; page += 1) {
      if (token !== this.attachToken) return;
      const events = await source.list(this.projection.lastSeq, limit);
      if (token !== this.attachToken) return;
      if (!Array.isArray(events) || events.length === 0) break;
      const before = this.projection.lastSeq;
      const applied = this.windowedAttached ? this.applyMany(events) : this.projection.applyMany(events);
      appliedTotal += applied;
      if (applied === 0 && this.projection.lastSeq === before) break;
      if (events.length < limit) break;
    }
    if (appliedTotal > 0) this.notify();
    // If the server itself returns a non-contiguous page there is nothing more
    // to fetch right now; a later "open" transition or explicit attach retries.
    // (Retrying in a tight loop would only re-fetch the same page.)
  }

  /** Reads one turn-aligned page from the source (range if available, else
   * the legacy list fallback). */
  private async fetchRange(source: EventSource, req: EventRangeRequest): Promise<EventPage> {
    if (isPagedEventSource(source)) {
      const page = await source.range(req);
      const events = (page.events ?? []).filter((event) => typeof event.seq === "number" && event.seq > 0);
      return {
        ...page,
        events,
        nextBeforeSeq: page.nextBeforeSeq || (events.length ? events[0]!.seq : 0),
        nextAfterSeq: page.nextAfterSeq || (events.length ? events[events.length - 1]!.seq : 0),
      };
    }
    // Legacy source: one forward list page; no older/newer metadata.
    const limit = req.turns ?? this.windowedOptions.pageTurns ?? this.projection.pageTurns;
    const events = await source.list(req.after ?? 0, limit);
    const sorted = [...events].filter((e) => e.seq > 0).sort((a, b) => a.seq - b.seq);
    return {
      events: sorted,
      nextBeforeSeq: sorted.length ? sorted[0]!.seq : 0,
      nextAfterSeq: sorted.length ? sorted[sorted.length - 1]!.seq : 0,
      hasOlder: (req.after ?? 0) > 0,
      hasNewer: false,
    };
  }

  /** First-turn ordinal of a page: the server's `firstOrdinal` when present,
   * else derived from the server's `lastOrdinal` and the page's own turn
   * boundaries (jixoai/keel#687 P2-4). */
  private pageFirstOrdinal(page: EventPage, fallback?: number): number | undefined {
    if (typeof page.firstOrdinal === "number" && page.firstOrdinal > 0) return page.firstOrdinal;
    if (typeof page.lastOrdinal === "number" && page.lastOrdinal > 0) {
      return Math.max(1, page.lastOrdinal - countTurnBoundaries(page.events) + 1);
    }
    return fallback;
  }

  /** Absolute ordinal metadata for one page (jixoai/keel#687 P2): maps each
   * turn-boundary seq in the page to its server ordinal and reports the highest
   * ordinal known to exist in the session. Empty when the source carries no
   * ordinal metadata (legacy/plain sources keep sequential numbering). */
  private pageOrdinalInfo(page: EventPage): {
    ordinalsBySeq: Map<number, number>;
    knownTurnCount: number;
  } {
    const ordinalsBySeq = new Map<number, number>();
    const first = this.pageFirstOrdinal(page);
    if (first === undefined) {
      const last = typeof page.lastOrdinal === "number" && page.lastOrdinal > 0 ? page.lastOrdinal : 0;
      return { ordinalsBySeq, knownTurnCount: last };
    }
    let index = 0;
    for (const event of page.events) {
      if (!isTurnBoundaryEvent(event)) continue;
      ordinalsBySeq.set(event.seq, first + index);
      index += 1;
    }
    const fromPage = typeof page.lastOrdinal === "number" && page.lastOrdinal > 0 ? page.lastOrdinal : first + index - 1;
    return { ordinalsBySeq, knownTurnCount: Math.max(fromPage, first + index - 1) };
  }

  /** Initial windowed snapshot: the newest tail page (one range request of
   * `turns=pageTurns`), applied as one rebuild. */
  private async fillWindowFromSource(
    source: EventSource,
    token: number,
    opts: { initial?: boolean; afterSeq?: number } = {},
  ): Promise<void> {
    if (token !== this.attachToken) return;
    const pageTurns = this.windowedOptions.pageTurns ?? this.projection.pageTurns;
    if (opts.initial) {
      const page = await this.fetchRange(source, { turns: pageTurns });
      if (token !== this.attachToken) return;
      this.retainedEventCache = [];
      const ordinalInfo = this.pageOrdinalInfo(page);
      this.projection.hydrateWindow(page.events, {
        firstOrdinal: this.pageFirstOrdinal(page),
        ordinalsBySeq: ordinalInfo.ordinalsBySeq,
        knownTurnCount: ordinalInfo.knownTurnCount,
        preserveHostState: false,
      });
      this.rememberEvents(page.events);
      this.hasOlder = page.hasOlder;
      this.hasNewer = page.hasNewer;
      this.gapCursorSeq = 0;
      this.headBoundarySeq = this.projection.oldestRetainedSeq();
      this.tailBoundarySeq = 0;
      if (this.hasOlder && !isPagedEventSource(source) && page.events.length > 0) {
        // A legacy non-paged source cannot page older history.
        this.hasOlder = false;
      }
      this.notify();
      return;
    }
    // Reconnect/gap resync: fetch only the missing tail events after the
    // watermark in bounded pages (never the whole log), applying them live.
    const limit = this.attachedOptions.limit && this.attachedOptions.limit > 0 ? this.attachedOptions.limit : pageTurns;
    let appliedTotal = 0;
    for (let page = 0; page < MAX_SNAPSHOT_PAGES; page += 1) {
      if (token !== this.attachToken) return;
      const events = await source.list(opts.afterSeq ?? this.projection.lastSeq, limit);
      if (token !== this.attachToken) return;
      if (!Array.isArray(events) || events.length === 0) break;
      const before = this.projection.lastSeq;
      const applied = this.applyMany(events);
      appliedTotal += applied;
      if (applied === 0 && this.projection.lastSeq === before) break;
      if (events.length < limit) break;
    }
    if (appliedTotal > 0) {
      if (this.projection.retainedCutExclusive() === 0 && this.gapCursorSeq === 0) {
        this.hasNewer = false;
        this.tailBoundarySeq = 0;
      }
      this.notify();
    }
  }

  /** Builds the prepended window: the loaded older events + the events that
   * materialise the retained turns (from the projection's own retained
   * events), rebuilds with keep="oldest" and drops the newest overflow. */
  private applyOlderPage(page: EventPage): number {
    if (page.events.length === 0) return 0;
    const beforeFirstOrdinal = this.projection.firstOrdinal();
    const pageTurnCount = countTurnBoundaries(page.events);
    // Ordinal of the page's first turn: prefer the server value, else derive
    // from the current window (page ends right before the current oldest).
    const pageFirstOrdinal =
      this.pageFirstOrdinal(page) ?? Math.max(1, beforeFirstOrdinal - Math.max(pageTurnCount, 0));
    const merged = [...page.events, ...this.retainedEvents()];
    const ordinalInfo = this.pageOrdinalInfo(page);
    this.projection.hydrateWindow(merged, {
      firstOrdinal: pageFirstOrdinal,
      ordinalsBySeq: ordinalInfo.ordinalsBySeq,
      knownTurnCount: ordinalInfo.knownTurnCount,
      preserveHostState: true,
      keep: "oldest",
    });
    this.retainedEventCache = [];
    this.rememberEvents(merged);
    // When the prepend overflowed the cap, newer turns were dropped from the
    // retained window: a tail gap exists at the cut (jixoai/keel#687). The
    // gap cursor is the end of the retained contiguous prefix; loadNewer pages
    // from it so the missing turns come back in turn-aligned order.
    const cut = this.projection.retainedCutExclusive();
    if (cut > 0) {
      this.gapCursorSeq = cut - 1;
      this.tailBoundarySeq = cut;
      this.hasNewer = true;
    } else if (this.gapCursorSeq > 0) {
      this.hasNewer = true;
    }
    return pageTurnCount;
  }

  /** Applies a newer page (the tail direction). While the retained window
   * stops below the live tail (a prepended older page dropped newer turns),
   * the page rebuilds the window with keep="newest"; at the live tail the
   * normal incremental applyMany path (same as a live frame) runs. */
  private applyNewerPage(page: EventPage): number {
    if (page.events.length === 0) return 0;
    const cutActive = this.projection.retainedCutExclusive() > 0 || this.gapCursorSeq > 0;
    if (cutActive) {
      const oldFirstOrdinal = this.projection.firstOrdinal();
      const oldOldestSeq = this.projection.oldestRetainedSeq();
      const pageFirstSeq = page.events.length ? page.events[0]!.seq : 0;
      const pageTurnCount = countTurnBoundaries(page.events);
      const pageFirstOrdinal = this.pageFirstOrdinal(page) ?? Math.max(1, oldFirstOrdinal - pageTurnCount);
      // If the page starts before every retained turn (the whole prefix was
      // evicted), the page's first turn is the merged window's first turn.
      const firstOrdinal =
        pageFirstSeq > 0 && (oldOldestSeq === 0 || pageFirstSeq <= oldOldestSeq) ? pageFirstOrdinal : oldFirstOrdinal;
      const merged = dedupeBySeq([...this.retainedEvents(), ...page.events]);
      const ordinalInfo = this.pageOrdinalInfo(page);
      this.projection.resetRetainedTailBound();
      this.projection.hydrateWindow(merged, {
        firstOrdinal,
        ordinalsBySeq: ordinalInfo.ordinalsBySeq,
        knownTurnCount: ordinalInfo.knownTurnCount,
        preserveHostState: true,
        keep: "newest",
      });
      this.retainedEventCache = [];
      this.rememberEvents(merged);
      this.notify();
      return pageTurnCount;
    }
    // At the live tail the page goes through the engine's windowed applyMany
    // path (the same per-event path a resync page and a live frame take), so
    // events flushed out of the projection's gap buffer while applying the
    // page are retained alongside the page events (jixoai/keel#695).
    this.applyMany(page.events);
    return countTurnBoundaries(page.events);
  }

  /** The events that materialise the retained turns, rebuilt on demand from a
   * side cache kept by the projection? The projection does not retain raw
   * events; the engine keeps the initial/loaded event window in order. */
  private retainedEventCache: WireEvent[] = [];

  private retainedEvents(): WireEvent[] {
    return this.retainedEventCache;
  }

  /** Records applied window events for later prepend rebuilds (initial page,
   * older pages, and live tail frames). */
  private rememberEvents(events: readonly WireEvent[]): void {
    for (const event of events) {
      const last = this.retainedEventCache[this.retainedEventCache.length - 1];
      if (last && event.seq <= last.seq) continue;
      this.retainedEventCache.push(event);
    }
    this.truncateRetainedCache();
  }

  /** Drops events that belong to turns evicted from the retained window. The
   * retained turns are seq ranges (jixoai/keel#687 P1): a window with an open
   * tail kept across a sliding gap keeps the prefix and the open tail while
   * the evicted middle turns are dropped, so cache memory stays proportional
   * to the window, not to the session length. */
  private truncateRetainedCache(): void {
    const ranges = this.projection.retainedEventRanges();
    if (ranges.length === 0) {
      this.retainedEventCache = [];
      return;
    }
    const kept: WireEvent[] = [];
    let rangeIndex = 0;
    for (const event of this.retainedEventCache) {
      while (rangeIndex < ranges.length && event.seq > ranges[rangeIndex]!.end) rangeIndex += 1;
      if (rangeIndex >= ranges.length) break;
      const range = ranges[rangeIndex]!;
      if (event.seq >= range.start) kept.push(event);
    }
    this.retainedEventCache = kept;
  }

  private detachInternal(markClosed: boolean): void {
    this.attachToken += 1;
    if (this.cancelStream) {
      const cancel = this.cancelStream;
      this.cancelStream = null;
      try {
        cancel();
      } catch {
        // ignore
      }
    }
    this.attachedSource = null;
    this.sawDisconnect = false;
    if (markClosed) {
      this.retainedEventCache = [];
      this.windowedAttached = false;
      this.headBoundarySeq = 0;
      this.tailBoundarySeq = 0;
      this.gapCursorSeq = 0;
      this.projection.setConnection("closed");
      this.notify();
    }
  }

  private notify(): void {
    if (this.listeners.size === 0) return;
    for (const listener of [...this.listeners]) {
      try {
        listener();
      } catch {
        // A renderer throwing must not break the event loop for the others.
      }
    }
  }
}

/** Second user.message seq in a page (0 when the page has fewer than two):
 * the first NEW turn when the cursor re-delivered the newest retained turn. */
function secondTurnBoundarySeq(events: readonly WireEvent[]): number {
  let seen = 0;
  for (const event of events) {
    if (!isTurnBoundaryEvent(event)) continue;
    seen += 1;
    if (seen === 2) return event.seq;
  }
  return 0;
}

/** First non-guide user.message seq in a page (fallback: first event seq): the
 * start of the first newer turn the page adds. */
function firstTurnBoundarySeq(events: readonly WireEvent[]): number {
  for (const event of events) {
    if (isTurnBoundaryEvent(event)) return event.seq;
  }
  return events.length ? events[0]!.seq : 0;
}

/** Stable identity of an EventSource across re-creations: its sessionId when
 * it exposes one (HTTP/fixture sources do), else the object identity. */
function sourceIdentity(source: EventSource | null): string | EventSource | null {
  if (!source) return null;
  const sid = (source as { sessionId?: unknown }).sessionId;
  return typeof sid === "string" && sid ? `session:${sid}` : source;
}

function dedupeBySeq(events: readonly WireEvent[]): WireEvent[] {
  const bySeq = new Map<number, WireEvent>();
  for (const event of events) bySeq.set(event.seq, event);
  return [...bySeq.values()].sort((a, b) => a.seq - b.seq);
}

function countTurnBoundaries(events: readonly WireEvent[]): number {
  let count = 0;
  for (const event of events) {
    if (isTurnBoundaryEvent(event)) count += 1;
  }
  return count;
}

export function createSurfaceEngine(options: EngineOptions | string): ChatSurfaceEngine {
  return new ChatSurfaceEngine(options);
}
