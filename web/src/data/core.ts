// Adapter: the landed `@keel/chat-surface` core behind the UI's `UiEngine`.
//
// The core (packages/chat-surface/src) owns the projection and the
// snapshot→stream→resync state machine. This adapter adds only what the frozen
// contract leaves to the host: attachment indexing (the contract's
// `InputView`/`send` do not carry files), the UI's partial accessor, and the
// windowed mode wiring (jixoai/keel#681): a sliding window of turns whose
// initial load and load-more pages are turn-aligned range reads, with
// per-window index eviction so retained memory scales with the window rather
// than the session length. `types.ts` is not modified.
import {
  createSurfaceEngine,
  isPagedEventSource,
  type EventRangeRequest,
  type LoadPageResult,
  type PagedEventSource,
  type WindowState,
} from "../../../packages/chat-surface/src/index";
import type {
  AttachmentRef,
  ConnectionState,
  Delivery,
  EventSource,
  McpAppToolResult,
  UiEngine,
  WireEvent,
} from "./contract";
import { asString, attachmentsOf, payloadOf } from "./wire";

/** Windowed streaming defaults (jixoai/keel#681): first paint loads 100
 * turns, every sentinel-driven load-more loads the next 100-turn page, and
 * the retained sliding window keeps 100 turns. */
export const DEFAULT_WINDOW_TURNS = 300;
export const DEFAULT_PAGE_TURNS = 100;

export interface CoreEngineOptions {
  /** Retained window size in turns (default 300 = three pages so a prepended
   * page keeps the reader's anchor and the newest side stays reachable). */
  windowTurns?: number;
  /** Initial/page size in turns (default 100). */
  pageTurns?: number;
}

/** Where a tapped event came from:
 * - `"snapshot"`: the newest tail page read during the initial attach (and a
 *   reconnect/gap catch-up on the `list` fallback) — its control facts are the
 *   session's current state and apply locally;
 * - `"live"`: a committed frame on the live stream — applies locally and
 *   schedules the background list refresh a new commit deserves;
 * - `"history"`: an older/newer page read while scrolling (`loadOlder`/
 *   `loadNewer`) — controls are NOT applied: an older page's `session.frozen`
 *   is history superseded by the tail's newer `session.unfrozen`, and replaying
 *   it as current state would freeze an unfrozen session until the next
 *   reload. */
export type TapOrigin = "snapshot" | "live" | "history";

export interface CoreEngine extends UiEngine {
  /** Snapshot then subscribe; the core resyncs after every reconnect.
   * In windowed mode the snapshot is one tail page (default 100 turns). */
  attach(
    source: EventSource,
    partials: boolean,
    onEvent?: (event: WireEvent, origin: TapOrigin) => void,
  ): Promise<() => void>;
  detach(): void;
  /** Apply a host-synthesized decision journal row; never moves the event seq. */
  applyDecision(event: WireEvent): void;
  answerDecisionLocal(decisionId: string, answer: string | { optionId?: string; text?: string }): boolean;
  resumeAutoDrain(): void;
  /** Windowed mode controls (present when the source supports range paging). */
  loadOlder(): Promise<LoadPageResult>;
  loadNewer(): Promise<LoadPageResult>;
  windowState(): WindowState;
  /** Sizes of the adapter's per-turn indexes (test/evidence hook): retained
   * entries are bounded by the window, not the session. */
  indexSizes(): { attachments: number; toolResults: number };
}

export function createCoreEngine(sessionId: string, options: CoreEngineOptions = {}): CoreEngine {
  const windowTurns =
    options.windowTurns && options.windowTurns > 0 ? Math.floor(options.windowTurns) : DEFAULT_WINDOW_TURNS;
  const pageTurns = options.pageTurns && options.pageTurns > 0 ? Math.floor(options.pageTurns) : DEFAULT_PAGE_TURNS;
  const core = createSurfaceEngine({ sessionId, windowTurns, pageTurns });
  /** Attachment refs by requestId, with the ledger seq that indexed them: an
   * entry whose seq left the retained window is evicted with its turn. */
  const attachmentsByRequest = new Map<string, { value: AttachmentRef[]; seq: number }>();
  /** The complete tool.result payload per call: the core's frozen
   * `ToolCallView` keeps one `result` value, and the MCP Apps host needs the
   * whole `CallToolResult` plus the server's `details` object. Bounded to the
   * retained window like the attachment index. */
  const toolResultsByCall = new Map<string, { value: McpAppToolResult; seq: number }>();
  let detach: (() => void) | null = null;

  const asRecord = (value: unknown): Record<string, unknown> =>
    value && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : {};

  const index = (event: WireEvent) => {
    const payload = payloadOf(event);
    if (event.kind === "user.message") {
      const requestId = asString(payload.requestId);
      const attachments = attachmentsOf(payload);
      if (requestId && attachments.length) {
        attachmentsByRequest.set(requestId, { value: attachments, seq: event.seq });
      }
      return;
    }
    if (event.kind !== "tool.result") return;
    const toolCallId =
      asString(payload.toolCallId) ?? asString(payload.tool_call_id) ?? asString(payload.id);
    if (!toolCallId) return;
    const details = payload.details;
    const structured = payload.structuredContent;
    toolResultsByCall.set(toolCallId, {
      seq: event.seq,
      value: {
        content: payload.content,
        // A ledger written by the MCP tool carries structuredContent inside
        // `details`; a server-shaped payload may carry it at the top level.
        structuredContent: structured !== undefined ? structured : asRecord(details).structuredContent,
        isError: payload.isError === true || payload.error !== undefined,
        details,
      },
    });
  };

  /** Evicts adapter index entries whose ledger seq left the retained window
   * (jixoai/keel#681, #687 P1): membership is tested against the engine's
   * retained turn seq ranges, not the watermark, so an open tail kept across a
   * sliding gap does not retain evicted turns' indexes. Optimistic entries
   * (seq 0, a pending submission not yet committed) stay until their
   * user.message event lands or the submission is dropped. */
  const pruneIndexes = () => {
    if (!core.windowed()) return;
    const ranges = core.retainedSeqRanges();
    if (ranges.length === 0) return;
    const inWindow = (seq: number) => {
      if (seq <= 0) return true;
      for (const range of ranges) {
        if (seq < range.start) return false;
        if (seq <= range.end) return true;
      }
      return false;
    };
    for (const [requestId, entry] of attachmentsByRequest) {
      if (!inWindow(entry.seq)) attachmentsByRequest.delete(requestId);
    }
    for (const [toolCallId, entry] of toolResultsByCall) {
      if (!inWindow(entry.seq)) toolResultsByCall.delete(toolCallId);
    }
  };

  // Snapshot pages are not live frames. The core applies a page as one
  // projection (`applyMany`) and notifies once, so a per-event tap here would
  // re-patch the session index once per historical message: the full app shell
  // mounted 142,783 items on the first frame of a 1,000-message session (#303),
  // and the TUI steps that hold it to a 30s budget timed out on CI. The store
  // still needs the control facts a hydrated projection does not carry (freeze
  // flips and the decision journal); it derives every chat fact from the
  // notification and the journal read after attach. Live stream frames keep the
  // per-event tap below.
  const SNAPSHOT_CONTROL_KINDS = new Set(["decision", "session.frozen", "session.unfrozen"]);
  const tapped = (source: EventSource, onEvent?: (event: WireEvent, origin: TapOrigin) => void): EventSource => {
    const tapList = async (after: number, limit?: number) => {
      const events = await source.list(after, limit);
      for (const event of events) {
        index(event);
        // A legacy non-paged full-list snapshot is the session's current
        // state (the first full read), so it keeps applying control facts.
        if (SNAPSHOT_CONTROL_KINDS.has(event.kind)) onEvent?.(event, "snapshot");
      }
      return events;
    };
    if (isPagedEventSource(source)) {
      // The engine's in-place reattach matches the same logical session
      // source despite a fresh wrapper object (jixoai/keel#687 P2-6).
      const paged: PagedEventSource & { sessionId?: string } = {
        sessionId: sessionId,
        list: async (after: number, limit?: number) => {
          const events = await source.list(after, limit);
          for (const event of events) {
            index(event);
            // The paged source's list path is the reconnect/gap catch-up (the
            // events after the watermark, ascending): they are the tail state,
            // so their control facts apply locally without a refresh schedule.
            if (SNAPSHOT_CONTROL_KINDS.has(event.kind)) onEvent?.(event, "snapshot");
          }
          return events;
        },
        range: async (req: EventRangeRequest) => {
          // A page with no cursor is the newest tail page (the initial attach
          // and a reconnect catch-up): its control facts are the session's
          // current state. A page with a cursor (loadOlder/loadNewer) is
          // history and must not re-apply a superseded freeze or an
          // already-resolved decision.
          const origin: TapOrigin = req.before === undefined && req.after === undefined ? "snapshot" : "history";
          const page = await source.range(req);
          for (const event of page.events) {
            index(event);
            if (origin !== "history" && SNAPSHOT_CONTROL_KINDS.has(event.kind)) onEvent?.(event, origin);
          }
          return page;
        },
        stream: (opts) =>
          source.stream({
            ...opts,
            onEvent: (event) => {
              index(event);
              onEvent?.(event, "live");
              opts.onEvent(event);
            },
          }),
      };
      return paged as EventSource;
    }
    const plain: EventSource & { sessionId?: string } = {
      sessionId,
      list: tapList,
      stream: (opts) =>
        source.stream({
          ...opts,
          onEvent: (event) => {
            index(event);
            onEvent?.(event, "live");
            opts.onEvent(event);
          },
        }),
    };
    return plain;
  };

  const engine: CoreEngine = {
    view: () => core.view(),
    submit(text, delivery: Delivery, requestId, attachments) {
      if (attachments?.length) attachmentsByRequest.set(requestId, { value: attachments, seq: 0 });
      core.submit(text, delivery, requestId);
    },
    apply(event, attachments) {
      if (attachments?.length) {
        const requestId = asString(payloadOf(event).requestId);
        if (requestId) attachmentsByRequest.set(requestId, { value: attachments, seq: event.seq });
      }
      index(event);
      core.apply(event);
    },
    applyPartial(partial) {
      core.applyPartial(partial);
    },
    applyDecision(event) {
      core.applyDecision(event);
    },
    hydratePending(inputs, frozen) {
      core.hydratePending(inputs, frozen);
    },
    applyPendingCard(kind, payload) {
      core.applyPendingCard(kind, payload);
    },
    hydrate(events, attachmentIndex) {
      if (attachmentIndex) {
        for (const [key, value] of attachmentIndex) attachmentsByRequest.set(key, { value, seq: 0 });
      }
      for (const event of events) index(event);
      core.hydrate(events);
    },
    requestStop() {
      core.requestStop();
    },
    subscribe(fn) {
      return core.subscribe(() => {
        pruneIndexes();
        fn();
      });
    },
    setConnection(status: ConnectionState["status"], _lastSeq: number) {
      core.setConnection(status);
    },
    setSessionId(_sessionId: string) {
      /* the core is constructed with its session id */
    },
    attachmentsFor(requestId) {
      return attachmentsByRequest.get(requestId)?.value;
    },
    toolResultFor(toolCallId) {
      return toolResultsByCall.get(toolCallId)?.value;
    },
    decisionTimeout(_decisionId) {
      /* timeouts are indexed by the store from the raw decision events */
      return undefined;
    },
    removeOptimistic(requestId) {
      // The transport rejected the submission before the server accepted it, so
      // the optimistic card must leave the queue: leaving it would show an item
      // that can never be sent, cancelled or reconciled with a server answer.
      core.abandon(requestId);
      // The attachment index was written at submit; the request never reached
      // the server, so the entry must not outlive it.
      attachmentsByRequest.delete(requestId);
    },
    resetStopping() {
      /* stopping is the core's intent; a failed cancel keeps the barrier */
    },
    partialText() {
      return core.partial()?.text;
    },
    partialTurnId() {
      return core.partial()?.turnId;
    },
    async attach(source, partials, onEvent) {
      // A re-attach (the partials toggle restarts the stream) on a windowed
      // core reuses the existing window: this core is bound to one session,
      // so a new source object for that session is the same logical source
      // (jixoai/keel#687 P2-6). The tapped wrapper is rebuilt so live frames
      // keep the session index/onEvent taps; the engine cancels the old
      // stream itself without clearing the retained window.
      const tappedSource = tapped(source, onEvent);
      if (core.windowed()) {
        const stop = await core.reattachStream(tappedSource, { partials });
        detach = stop;
        pruneIndexes();
        return () => {
          stop();
          if (detach === stop) detach = null;
        };
      }
      detach?.();
      // Windowed mode when the source can serve turn-aligned ranges
      // (jixoai/keel#681): initial load is one page of `pageTurns` turns and
      // older/newer pages load on demand. Sources without `range` keep the
      // legacy full-snapshot attach path.
      const stop = isPagedEventSource(source)
        ? await core.attachWindowed(tappedSource, { partials, pageTurns, windowTurns })
        : await core.attach(tappedSource, { partials, limit: 2000 });
      detach = stop;
      pruneIndexes();
      return () => {
        stop();
        if (detach === stop) detach = null;
      };
    },
    detach() {
      detach?.();
      detach = null;
      core.disconnect();
    },
    answerDecisionLocal(decisionId, answer) {
      return core.answerDecision(decisionId, answer);
    },
    resumeAutoDrain() {
      core.resumeAutoDrain();
    },
    async loadOlder() {
      const result = await core.loadOlder();
      pruneIndexes();
      return result;
    },
    async loadNewer() {
      const result = await core.loadNewer();
      pruneIndexes();
      return result;
    },
    windowState() {
      return core.windowState();
    },
    indexSizes() {
      return { attachments: attachmentsByRequest.size, toolResults: toolResultsByCall.size };
    },
  };

  return engine;
}
