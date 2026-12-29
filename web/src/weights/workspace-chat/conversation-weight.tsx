// The conversation panel — the column's geometry, the row list, and the
// composer's anchor. Nothing else belongs to this file.
//
// One geometry owner, two consumers. Every number of the column lives in the
// kit's layout blocks (change keel-ui-kit): `ConversationColumn` carries the
// inset (48 / 192 per side), the cap (896 / 1152) and the 168px rail shift, and
// `ComposerDock` carries the same geometry plus the dock's own insets. This
// panel writes no width at all. The two blocks are SIBLINGS inside the panel's
// `position: relative` box: nesting them would apply the insets and the shift
// twice (each block brings its own padding + maxWidth + translate), so the
// composer would sit narrower than the rows it belongs to.
//
// The geometry is keyed on the PANEL's width, not the window's: the sidebar and
// the status rail take their share out of the conversation's budget, so at a
// 1280px window with the 264px sidebar the column is in the 864–1280 band
// (896 cap, 48px insets) rather than the wide one. The panel measures itself
// (`onLayout`) and hands that number to both blocks.
//
// What is deliberately NOT here (change keel-harness-shell; S2-C #528):
//   · the header — title, model chip, run state and the back affordance are
//     NativeShell's toolbar slots (`title`/`subtitle`/`toolbarLeading`/
//     `headerActions`). This panel draws no second header, and the gradient
//     mask that softened content scrolling under it is gone with it;
//   · the delete confirmation — `DeleteDialog` is a root-level `AlertDialog`
//     covering the app; the panel paints no second overlay of its own;
//   · connection state — a kit `Badge` on a status strip, never a hand-mixed
//     alpha bar.
//
// NSH components run once and update through fine-grained bindings: every
// signal/prop is read inside JSX or an `<If>`, never copied into a local at the
// top of a component (that would freeze the value).
import { cleanup, effect, keymap, type JSX, List, type ListRef, platform, Text, untracked, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import type { CommandInvocationView, ConversationView, DecisionView, QueueItemView, ScrollState, TurnView } from "../../data/contract";
import { store } from "../../data/store";
import { can } from "../../data/capabilities";
import { localizeDecision } from "../../data/commands";
import { pageSurface } from "./page-surface";
import {
  machine as conversationMachine,
  applySentinelDecision,
  sentinelLoadDecision,
  conversationStateOf,
  type ConversationFacts,
  type ConversationState,
} from "./conversation.machine";
import {
  machine as messagesMachine,
  messagesStateOf,
  type MessagesState,
} from "./messages.machine";
import {
  machine as conversationDockMachine,
  conversationDockStateOf,
  type ConversationDockFacts,
  type ConversationDockState,
} from "./conversation-dock.machine";
import { machine as connectionBannerMachine, connectionBannerStateOf, type ConnectionBannerState } from "./connection-banner.machine";
import { machine as readonlyBannerMachine, readonlyBannerStateOf, type ReadonlyBannerState } from "./readonly-banner.machine";
import { Badge, color, ComposerDock, ConversationColumn, focusRingInset, radius, row, Skeleton, Spinner, space, typeScale, zIndex,
  box,} from "../../ui/kit";
import { ApprovalCard, EmptyConversation, GuideWaitingRow, OfflineBanner, TurnErrorBanner, TurnRow } from "./messages-weight";
import { CommandInvocationRow } from "./command-invocation-weight";
import { Composer, prefillComposer } from "./composer-weight";
import { canFreezeSession, FrozenBanner, FrozenQueue, openActiveSessionFreeze } from "./session-freeze-weight";
import { chatViewComposer, chatViewDecision, chatViewError, chatViewNavigate, chatViewReadOnly, chatViewRuntime } from "../../embed/runtime";
import type { ChatViewInitialScroll } from "../../embed/contract";
import { ImageSurface } from "../../surfaces/image";
import { RealtimeSurface } from "../../surfaces/realtime";
import { SpeechSurface } from "../../surfaces/speech";
import { UnsupportedSurface } from "../../surfaces/unsupported";
import { resolveSelectionSurface, type SurfaceDescriptor } from "../../surfaces/registry";
import {
  conversationInitialScrollApplied,
  conversationLoadingNewer,
  conversationLoadingOlder,
  conversationNow,
  conversationRuntime,
  conversationOverflowing,
  conversationPaneWidth,
  conversationScroll,
  conversationScrollRestored,
  conversationSentinelVisible,
  conversationSubmitting,
  conversationTranscriptFocused,
  conversationViewportHeight,
  createDerivedController,
} from "./runtime";

interface Row {
  kind: "turn" | "decision" | "guide" | "command" | "sentinel";
  id: string;
  /** Sentinel direction: head loads older history, tail loads newer. */
  sentinel?: "head" | "tail";
  /** The ledger seq the row starts at; turns without one carry their
   * predecessor's (a monotonic fallback), guides have none and stay last. */
  seq?: number;
  turn?: TurnView;
  decision?: DecisionView;
  guide?: QueueItemView;
  command?: CommandInvocationView;
}

/** The event a turn starts at. A turn made from one event has `t_<seq>`; one
 * made from an explicit turnId falls back to its first visible input. */
const turnStartSeq = (turn: TurnView): number => {
  const fromID = /^t_(\d+)$/.exec(turn.turnId);
  if (fromID) return Number(fromID[1]);
  const seqs = turn.visibleInputs
    .map((input) => input.seq)
    .filter((seq): seq is number => typeof seq === "number" && seq > 0);
  return seqs.length ? Math.min(...seqs) : 0;
};

function TranscriptKeyBindings(props: {
  onHome: () => void;
  onEnd: () => void;
  onPageUp: () => void;
  onPageDown: () => void;
}) {
  // This scope is mounted only while the transcript owns focus. Editors keep
  // Home/End and page keys; removing the scope with the region prevents global
  // shortcuts from moving a reader who is writing.
  keymap.bind(
    {
      home: props.onHome,
      end: props.onEnd,
      pageup: props.onPageUp,
      pagedown: props.onPageDown,
    },
    { when: "notEditing", repeat: true },
  );
  return null;
}

const submitting = conversationSubmitting;
const now = conversationNow;

// The reader's scroll intent for the OPEN session (C5). The value is replaced
// from the store's per-session memory whenever a session opens, and every
// scroll writes it back — so the intent and the reading position can never
// leak across sessions.
const scroll = conversationScroll;
/** Sentinel visibility latch (jixoai/keel#681): which sentinel is currently
 * inside the list viewport. A sentinel that stays in the viewport after a
 * page arrives keeps loading; leaving the viewport clears the latch so a
 * later re-entry triggers the next page again. */
const sentinelVisible = conversationSentinelVisible;

/** Pure sentinel decision (jixoai/keel#681, #687 P3), exported for tests:
 * given the current visibility of the head/tail sentinels and whether more
 * pages exist in each direction, which direction should load now and what the
 * new visibility latch is. The latch is a pure function of visibility and
 * existence (no previous state): a sentinel that stays visible across loads
 * returns the same direction (so loading continues until it leaves the
 * viewport); leaving clears the latch, and re-entering returns the direction
 * again. The caller's in-flight guard prevents overlapping requests. */
export { applySentinelDecision, sentinelLoadDecision };

/** Measured sentinel row heights (onLayout). The scroll fallback compares the
 * list's offset/size/contentSize against these bounds: the head sentinel is
 * the first row (visible while offset < its height) and the tail sentinel is
 * the last row (visible while offset + viewport >= contentSize - its height). */
function recordSentinelHeight(direction: "head" | "tail", height: number) {
  conversationRuntime.sentinelHeights = { ...conversationRuntime.sentinelHeights, [direction]: height };
}
/** Whether the keyboard focus is inside the transcript: the top veil hides so
 * the focused control's ring paints at full contrast. */
const transcriptFocused = conversationTranscriptFocused;
/** Whether the content is taller than the viewport: the "回到底部" gate. */
const overflowing = conversationOverflowing;
/** The session whose saved position has already been handed to the list. */
const scrollRestored = conversationScrollRestored;
/** The session an explicit host initial-scroll was applied to (once per
 * session; a later prop change does not yank a reader mid-scroll). */
const initialScrollApplied = conversationInitialScrollApplied;
/** A detached session's restore in flight: while the list lays its rows out it
 * may report offsets of its own; they are not the reader's intent, and the
 * saved offset is applied again until it sticks. */

const rowsOf = (
  view: ConversationView | null,
  windowed?: { hasOlder: boolean; hasNewer: boolean; tailBoundarySeq?: number; newestSeq?: number },
): Row[] => {
  if (!view) return [];
  // Commands are top-level invocation records, never messages. The transcript
  // is read in ledger order: turns, commands and approval cards are merged by
  // their starting seq, then the guides waiting for their boundary stay last.
  let previousTurnSeq = 0;
  const turns: Row[] = view.turns.map((turn) => {
    const seq = turnStartSeq(turn);
    if (seq > 0) previousTurnSeq = seq;
    return { kind: "turn", id: turn.turnId, seq: seq > 0 ? seq : previousTurnSeq, turn };
  });
  const commands: Row[] = (view.commands ?? []).map((command) => ({
    kind: "command",
    id: `command-${command.requestId}`,
    seq: command.seq,
    command,
  }));
  const decisions: Row[] = view.decisions.map((decision) => ({
    kind: "decision",
    id: `decision-${decision.decisionId}`,
    seq: decision.seq > 0 ? decision.seq : Number.MAX_SAFE_INTEGER,
    decision,
  }));
  const ordered = [...turns, ...commands, ...decisions].sort((a, b) => (a.seq ?? 0) - (b.seq ?? 0));
  const guides: Row[] = view.queue
    .filter((item) => item.delivery === "guide")
    .map((item) => ({ kind: "guide", id: `guide-${item.requestId}`, guide: item }));
  // Head/tail sentinels (jixoai/keel#681): mounted only while more history
  // exists in that direction. The head sentinel is the first row (the top of
  // the list), the tail sentinel the last row (the bottom, where newer turns
  // enter). While a sentinel is inside the list viewport it loads its
  // direction's next page; after the page arrives the sentinel is still at
  // the edge, so it keeps loading until the direction is exhausted or the
  // reader scrolls it out of view; re-entering triggers again.
  const windowedState = windowed;
  const head: Row[] = windowedState?.hasOlder ? [{ kind: "sentinel", id: "window-sentinel-head", sentinel: "head" }] : [];
  const tail: Row[] = windowedState?.hasNewer ? [{ kind: "sentinel", id: "window-sentinel-tail", sentinel: "tail" }] : [];
  return [...head, ...ordered, ...guides, ...tail];
};

/** The approval card's countdown source: the store's ledger deadline for this
 * decision first, then the projection's own `deadline` — the second copy of
 * the same server fact. A transport that lands only in the projection still
 * shows the true countdown (never an invented one). Exported so the fallback
 * is pinned by its own test. */
export function decisionTimeoutOf(decision: DecisionView): number | undefined {
  return store.decisionTimeout(decision.decisionId) ?? decision.deadline;
}

/** The sentinel rows (jixoai/keel#681): a detection element at the head and
 * tail of the transcript. While it is inside the list viewport the next
 * 100-turn page loads in its direction; the viewability latch in
 * LlmConversation owns the trigger, this row is only the visual marker and
 * the measured bounds the scroll fallback reads. */
function WindowSentinelRow(props: { direction: () => "head" | "tail" }) {
  const head = () => props.direction() === "head";
  return (
    <View
      testID={head() ? "conversation-sentinel-head" : "conversation-sentinel-tail"}
      onLayout={(event) => {
        // Record the row height so the scroll fallback can decide visibility
        // when the host does not emit viewability reports.
        recordSentinelHeight(props.direction(), event.bounds.size.height);
      }}
      style={[row(), { justifyContent: "center", paddingVertical: space.md, gap: space.sm }]}
    >
      <Spinner size={14} />
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
        {head() ? t("conversation.window.loadingOlder") : t("conversation.window.loadingNewer")}
      </Text>
    </View>
  );
}

/** The rows' cells: content only. Their width, insets and shift are the
 * column's (`ConversationColumn`), never a `maxWidth` of their own. */
function RowCell(props: { row: () => Row }) {
  const isLastRunning = () => {
    const turns = store.conversation()?.turns ?? [];
    const last = turns[turns.length - 1];
    const turn = props.row().turn;
    return !!turn && !!last && turn.turnId === last.turnId && last.status === "running";
  };
  const isLastTurn = () => {
    const turns = store.conversation()?.turns ?? [];
    const last = turns[turns.length - 1];
    const turn = props.row().turn;
    return !!turn && !!last && turn.turnId === last.turnId;
  };
  const isActiveDecision = (decisionId: string) => {
    const decisions = store.conversation()?.decisions ?? [];
    for (let index = decisions.length - 1; index >= 0; index -= 1) {
      if (decisions[index].status === "open") return decisions[index].decisionId === decisionId;
    }
    return false;
  };
  // Captured when the row mounts: a card's cleanup must resume its OWN session
  // even after a switch/close has already cleared the store's active id.
  const cardSessionId = untracked(() => store.conversation()?.sessionId ?? store.activeId() ?? "");
  return (
    <View style={{ width: "100%" }}>
      <If when={props.row().kind === "sentinel"}>
        <WindowSentinelRow direction={() => props.row().sentinel ?? "head"} />
      </If>
      <If when={props.row().kind === "turn"}>
        <TurnRow
          turn={() => props.row().turn!}
          sessionId={() => store.conversation()?.sessionId ?? store.activeId() ?? ""}
          attachmentsFor={(requestId) => store.attachmentsFor(requestId)}
          partialText={() => store.partial()}
          isLastRunning={isLastRunning}
          isLast={isLastTurn}
          waiting={() => store.waiting()}
          now={() => now()}
        />
      </If>
      <If when={props.row().kind === "command"}>
        <View style={{ paddingVertical: space.sm }}>
          <CommandInvocationRow invocation={() => props.row().command!} />
        </View>
      </If>
      <If when={props.row().kind === "decision"}>
        <View style={{ paddingVertical: space.md }}>
          <ApprovalCard
            decision={() => localizeDecision(props.row().decision!)}
            active={() => isActiveDecision(props.row().decision!.decisionId)}
            timeoutAt={() => decisionTimeoutOf(props.row().decision!)}
            submitting={() => !!submitting()[props.row().decision!.decisionId]}
            readOnly={chatViewReadOnly() || store.sessionFreeze().frozen}
            now={() => now()}
            sessionId={cardSessionId}
            adjusting={() => !!store.decisionAdjustingFor(props.row().decision!.decisionId)}
            conflict={() => store.decisionConflict(props.row().decision!.decisionId)}
            canAdjust={() => store.canAdjustDecisionDeadline()}
            canSkip={() => can("decision.skip")}
            canBatch={() => can("decision.batchClarify")}
            onAdjustDeadline={(decisionId, mode, sessionId) => {
              // A card left behind by a session switch must still be able to
              // resume its own session; the current session's freeze/read-only
              // state is only relevant while it is the target.
              const target = sessionId || store.activeId() || "";
              if (
                target === store.activeId() &&
                (chatViewReadOnly() || store.sessionFreeze().frozen)
              ) {
                return Promise.resolve(false);
              }
              return store.adjustDecisionDeadline(decisionId, mode, {
                ...(target ? { sessionId: target } : {}),
              });
            }}
            onAnswer={(decisionId, optionId, text, extra) => {
              if (chatViewReadOnly() || store.sessionFreeze().frozen || submitting()[decisionId]) {
                return Promise.resolve();
              }
              const decision = props.row().decision!;
              const sessionId = store.conversation()?.sessionId ?? store.activeId() ?? "";
              submitting.update((map) => ({ ...map, [decisionId]: true }));
              return (async () => {
                // Change keel-embeddable-chat-view: the host may answer through
                // its own store; only a non-handled answer falls through.
                const handled = sessionId
                  ? await chatViewDecision({
                      sessionId,
                      decisionId,
                      optionId,
                      ...(text ? { text } : {}),
                      ...(extra?.questionId ? { questionId: extra.questionId } : {}),
                      ...(extra?.skip ? { skipped: true } : {}),
                      question: decision.question,
                    })
                  : false;
                if (!handled) {
                  const ok = await store.answerDecision(decisionId, optionId, text, extra);
                  if (!ok) {
                    chatViewError({
                      sessionId,
                      phase: "decision",
                      message: store.notice()?.text ?? t("approval.submitFailed"),
                    });
                  }
                }
              })().finally(() => {
                submitting.update((map) => {
                  const next = { ...map };
                  delete next[decisionId];
                  return next;
                });
              });
            }}
          />
        </View>
      </If>
      <If when={props.row().kind === "guide"}>
        <View style={{ paddingVertical: space.sm }}>
          <GuideWaitingRow item={props.row().guide!} stopping={!!store.conversation()?.stopping} />
        </View>
      </If>
    </View>
  );
}

/** The snapshot has not arrived yet: the shape of the answer, not a claim about
 * it (the kit's `Skeleton`, which announces "加载中" to screen readers and
 * draws muted cells in the terminal). The blocks follow a real turn's rows —
 * an assistant header, prose lines, and a right-aligned user bubble — so the
 * loading face does not jump into an unrelated layout when the snapshot lands. */
function LoadingRows() {
  return (
    <View
      testID="conversation-loading"
      style={{
        flexDirection: "column",
        gap: space["2xl"],
        paddingHorizontal: space.xl,
        paddingVertical: space["3xl"],
      }}
    >
      <View style={{ flexDirection: "column", gap: space.sm }}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
          <Skeleton width={22} height={22} radius={radius.pill} />
          <Skeleton width={72} height={12} />
        </View>
        <Skeleton lines={3} />
        <Skeleton width="64%" lines={1} />
      </View>
      <View style={{ alignItems: "flex-end" }}>
        <Skeleton width="58%" lines={2} />
      </View>
      <View style={{ flexDirection: "column", gap: space.sm }}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
          <Skeleton width={22} height={22} radius={radius.pill} />
          <Skeleton width={88} height={12} />
        </View>
        <Skeleton lines={2} />
      </View>
    </View>
  );
}

/** The viewport's top veil: content that is still above the fold dissolves
 * instead of being cut flat under the header. A cut glyph must be visually
 * indistinguishable from the background, not merely below high contrast: the
 * composite of the brightest glyph (luma 212) under alpha `a` over the dark
 * background (22) is `a*22 + (1-a)*212`, so the strong section — one full
 * tallest line box, see `TRANSCRIPT_MAX_LINE_BOX` — holds alpha ≥ 0.958, which
 * lands every remnant row at ≤ 30 luma (background + 8). The strong section
 * then tapers to 0 over 22px, so the veil reads as a fade, not a bar. All
 * steps are 2px: no gradient support is assumed on any host. The veil is
 * decorative only and takes no hits (`pointerEvents: "none"`); the clip box is
 * the guarantee.
 *
 * While the keyboard focus is inside the transcript, the veil is suspended so
 * the focus ring paints at full contrast; a 0.98 veil would otherwise reduce
 * the ring's top stroke to ~25 luma against a 22 background. The reader is
 * then actively navigating, and the ring's visibility is the stronger rule. */
/** The tallest line box the transcript renders, in px. `MessageResponse`'s
 * `TextView` gives h1 its built-in reading typography — 27px font × 1.25 line
 * height = 33.75, i.e. a 34px line box — measured on the web target
 * (`spanStyle("text:…").lineHeight === 34`). That heading scale is TextView's
 * own, not a `typeScale` token (h2 is 20/27, h3 17/23, h4–6 15/20, and every
 * plain part — paragraph 21, code 20, table cell 20, footer 20 — is shorter),
 * so it is bounded here explicitly. The veil must cover one whole line box of
 * whatever it cuts; a future renderer that exceeds 34px must raise this and the
 * end-to-end bound is re-checked by the web suite (veil height ≥ 34). */
const TRANSCRIPT_MAX_LINE_BOX = 34;
/** The strong section covers a large heading plus one prose line: the header
 * is a hard edge, so a cut paragraph below the first line must not show
 * through the taper either. */
const TOP_VEIL_STRONG_STEPS = Math.ceil((TRANSCRIPT_MAX_LINE_BOX + 48) / 2);
/** 29 steps = 58px at 1.0: the strong section is the theme background, not a
 * translucent scrim. A tall approval card can pull a previous line close to
 * the hard header edge, and alpha alone still let its glyphs read through on
 * the phone; the opaque part makes the cut invisible. */
const TOP_VEIL_STRONG_ALPHAS = Array.from({ length: TOP_VEIL_STRONG_STEPS }, () => 1);
const TOP_VEIL_TAPER_ALPHAS = [0.9, 0.82, 0.72, 0.6, 0.46, 0.3, 0.14, 0.05];
const TOP_VEIL_ALPHAS = [...TOP_VEIL_STRONG_ALPHAS, ...TOP_VEIL_TAPER_ALPHAS];

function ConversationTopCollar() {
  return (
    <View
      testID="conversation-top-collar"
      style={{
        position: "absolute",
        top: 0,
        left: 0,
        right: 0,
        height: TOP_VEIL_ALPHAS.length * box.bar,
        zIndex: zIndex.sticky,
        flexDirection: "column",
        pointerEvents: "none",
      }}
    >
      {TOP_VEIL_ALPHAS.map((value, index) => (
        <View
          testID={index === 0 ? "conversation-top-collar-edge" : undefined}
          // The page face is the floating card's surface (background with the
          // card tint over it), not the opaque window background: a flat
          // `color.background` strip would read as a dark band at the top of
          // the card. `opacity` fades the whole strip so the taper still
          // dissolves into whatever the card paints behind it.
          style={{ height: box.bar, ...pageSurface(), opacity: value }}
        />
      ))}
    </View>
  );
}

// The panel keeps the two callbacks the old in-panel header used (`onBack`,
// `onOpenList`): the signature is shared with the shell, which owns those
// affordances now, and a shell that still hands them down must keep compiling.
export function LlmConversation(props: {
  wide: boolean;
  onOpenList?: () => void;
  onBack?: () => void;
  /** The embed host's starting position; `saved` is the app's own memory. */
  initialScroll?: ChatViewInitialScroll;
  /** Host-owned greeting face; the app's own when absent. */
  empty?: JSX.Element;
  /** Host-owned banner above the composer's own banners. */
  banner?: JSX.Element;
}) {
  let list: ListRef | undefined;
  // The conversation's own width: what the kit's blocks are keyed on. 0 until
  // the first layout lands — the window is the stand-in for that one frame.
  const paneWidthPx = conversationPaneWidth;
  const viewportHeightPx = conversationViewportHeight;
  const paneWidth = () => (paneWidthPx() > 0 ? paneWidthPx() : windowSize().width);
  // The ledger rows, derived once per view: `draft`, `empty`, the list's
  // props and the empty state all ask for them in one render, and a 1000-row
  // session paid the map/sort each time (the full-suite guard's 2000ms JS
  // budget). The projection view is immutable — the engine replaces it — so
  // identity is the cache key.
  let rowsView: ConversationView | null | undefined;
  let rowsWindowKey = "";
  let rowsCache: Row[] = [];
  const rows = () => {
    const view = store.conversation();
    const windowed = store.windowState();
    const key = windowed
      ? `${windowed.hasOlder}:${windowed.hasNewer}:${windowed.loadedTurns}:${windowed.tailBoundarySeq}:${windowed.newestSeq}`
      : "";
    if (view !== rowsView || key !== rowsWindowKey) {
      rowsView = view;
      rowsWindowKey = key;
      rowsCache = rowsOf(
        view,
        windowed
          ? {
              hasOlder: windowed.hasOlder,
              hasNewer: windowed.hasNewer,
              tailBoundarySeq: windowed.tailBoundarySeq,
              newestSeq: windowed.newestSeq,
            }
          : undefined,
      );
    }
    return rowsCache;
  };
  // The centered (draft) layout, defined once and nowhere else: nothing to read
  // yet — no open session, or a session whose snapshot is in and has no rows.
  // The reference's `centeredEmptyLayout = centerEmptyStateWithDock &&
  // renderUnits.length === 0` (ConversationTimeline.tsx:526): a brand-new
  // session gets the 672px column, not the wide one.
  // The Conversation Weight state machine derives the page's one transcript
  // phase (loading / empty / ready) and the dock state from these facts; the
  // panel only reads the derived states.
  const conversationFacts = (): ConversationFacts => ({
    activeSession: !!store.activeId(),
    snapshotLoaded: !!store.conversation(),
    rowCount: rows().length,
  });
  // The Conversation Weight consumes its pure machine through the domain
  // controller: facts derive the rendered state; scroll/focus actions dispatch
  // events whose effects run through the port below.
  const conversationController = createDerivedController(
    conversationMachine,
    () => conversationStateOf(conversationFacts()),
    {
      "scroll-end": () => {
        const id = store.activeId();
        scroll.set({ intent: "following", offset: 0 });
        if (id) store.saveScrollState(id, { intent: "following", offset: 0 });
        list?.scrollToEnd({ animated: false });
      },
      "scroll-top": () => {
        list?.scrollToOffset({ offset: 0, animated: false });
      },
      "page-back": () => {
        const page = Math.max(space["3xl"], viewportHeightPx() - space["3xl"]);
        list?.scrollToOffset({ offset: Math.max(0, scroll().offset - page), animated: false });
      },
      "page-forward": () => {
        const page = Math.max(space["3xl"], viewportHeightPx() - space["3xl"]);
        list?.scrollToOffset({ offset: Math.max(0, scroll().offset + page), animated: false });
      },
      "load-head": () => loadDirection("head"),
      "load-tail": () => loadDirection("tail"),
      "focus-transcript": (effect) => transcriptFocused.set(effect.detail === "true"),
    },
  );
  const messagesController = createDerivedController(
    messagesMachine,
    (): MessagesState =>
      messagesStateOf({
        rowCount: rows().length,
        loadingOlder: conversationLoadingOlder(),
        loadingNewer: conversationLoadingNewer(),
        streaming: !!store.partial(),
      }),
    {
      "load-head": () => loadDirection("head"),
      "load-tail": () => loadDirection("tail"),
    },
  );
  const connectionController = createDerivedController(
    connectionBannerMachine,
    () => connectionBannerStateOf({ reconnecting: store.connection().status === "reconnecting" }),
  );
  const readonlyController = createDerivedController(
    readonlyBannerMachine,
    () => readonlyBannerStateOf({ readOnly: chatViewReadOnly() }),
  );
  const machineState = (): ConversationState => conversationController.state();
  const messagesState = (): MessagesState => messagesController.state();
  const draft = () => machineState() === "empty";
  // A draft has no snapshot to wait for: the greeting is the honest state, not
  // a loading that cannot finish. The transcript list's own state (Messages)
  // distinguishes empty from loaded rows; the page phase (Conversation) keeps
  // loading/draft semantics.
  const loading = () => machineState() === "loading";
  const ready = () => !loading();
  const empty = () => machineState() === "empty" || messagesState() === "empty";
  // The composer is a write surface; the failure/offline faces are not. A
  // read-only host (or one that hides the composer) still needs the reason its
  // history stopped, so the banners get their own dock when the composer is
  // absent instead of disappearing with it.
  const frozen = () => store.sessionFreeze().frozen;
  const composerShown = () => !frozen() && !chatViewReadOnly() && chatViewComposer().enabled;
  const canUnfreeze = () => {
    if (chatViewReadOnly() || !frozen()) return false;
    const id = store.activeId();
    const row = store.sessions().find((candidate) => candidate.sessionId === id);
    return !!row && canFreezeSession(row);
  };
  const bannersVisible = () => {
    if (props.banner) return true;
    if (store.mode() === "offline") return true;
    const row = store.turnError();
    return !!row && row.sessionId === store.activeId();
  };
  const dockFacts = (): ConversationDockFacts => ({
    frozen: frozen(),
    composerShown: composerShown(),
    bannersVisible: bannersVisible(),
  });
  const dockController = createDerivedController(conversationDockMachine, () => conversationDockStateOf(dockFacts()));
  const dockState = (): ConversationDockState => dockController.state();
  const connectionState = (): ConnectionBannerState => connectionController.state();
  const readonlyState = (): ReadonlyBannerState => readonlyController.state();
  const jumpToEnd = () => {
    conversationRuntime.pendingRestore = null;
    // Explicit return-to-latest is an intent to the list's one scroll owner;
    // the scroll/follow effect runs through the machine's port.
    conversationController.dispatch({ type: "jump-end" });
  };
  const scrollToStart = () => {
    conversationRuntime.pendingRestore = null;
    conversationController.dispatch({ type: "scroll-start" });
  };
  const pageTranscript = (direction: -1 | 1) => {
    conversationRuntime.pendingRestore = null;
    conversationController.dispatch({ type: "page", direction });
  };
  /** In-flight guard: one page request per direction at a time. */
  const loadDirection = (direction: "head" | "tail") => {
    const window = store.windowState();
    if (!window || !store.activeId()) return;
    if (direction === "head") {
      if (conversationLoadingOlder() || !window.hasOlder) return;
      conversationLoadingOlder.set(true);
      void store.loadOlder().finally(() => {
        conversationLoadingOlder.set(false);
      });
    } else {
      if (conversationLoadingNewer() || !window.hasNewer) return;
      conversationLoadingNewer.set(true);
      void store.loadNewer().finally(() => {
        conversationLoadingNewer.set(false);
        // A reader following the tail stays at the tail across a newer-page
        // slide: the loaded rows grow the content and the sentinel row moves
        // to the new edge, so re-pin the end (the tail sentinel becomes
        // visible again and keeps loading until the live tail).
        if (scroll().intent === "following") {
          setTimeout(() => list?.scrollToEnd({ animated: false }), 0);
        }
      });
    }
  };
  /** Sentinel viewability latch: called from the List's
   * onViewableItemsChange (primary, NSH-native) and from the onScroll
   * fallback when the host does not report viewability. */
  const observeSentinels = (headVisible: boolean, tailVisible: boolean) => {
    const previous = sentinelVisible();
    const windowed = store.windowState();
    if (!windowed) return;
    const latch = sentinelLoadDecision(
      { head: headVisible, tail: tailVisible },
      { hasOlder: windowed.hasOlder, hasNewer: windowed.hasNewer },
    ).latch;
    messagesController.dispatch({
      type: "sentinel",
      headVisible,
      tailVisible,
      hasOlder: windowed.hasOlder,
      hasNewer: windowed.hasNewer,
    });
    if (previous.head !== latch.head || previous.tail !== latch.tail) {
      sentinelVisible.set(latch);
    }
  };
  /** Deterministic fallback before viewability has reported: uses the list's
   * measured scroll offset / viewport height and the sentinel bounds stored by
   * their onLayout. Runs on scroll. */
  const sentinelInViewportFallback = (offset: number, viewportHeight: number, contentHeight: number) => {
    // Deterministic scroll fallback (used when the host does not report the
    // sentinel through onViewableItemsChange): the head sentinel is the first
    // row (in view while offset < its height) and the tail sentinel is the
    // last row (in view while the viewport reaches the content's end within
    // its height).
    const windowed = store.windowState();
    if (!windowed || viewportHeight <= 0) return;
    const headVisible = windowed.hasOlder && conversationRuntime.sentinelHeights.head > 0 && offset < conversationRuntime.sentinelHeights.head;
    const tailVisible =
      windowed.hasNewer &&
      conversationRuntime.sentinelHeights.tail > 0 &&
      offset + viewportHeight >= contentHeight - conversationRuntime.sentinelHeights.tail;
    const current = sentinelVisible();
    if (current.head !== headVisible || current.tail !== tailVisible) {
      observeSentinels(headVisible, tailVisible);
    }
  };
  // Take the session's remembered scroll intent as soon as its snapshot is on
  // screen; a detached reader keeps their offset, and the list holds it while
  // content grows (maintainVisibleContentPosition). Nothing here is written
  // back to the ledger — this is the reader's place in the panel, not a fact.
  effect(() => {
    const id = store.activeId();
    const view = store.conversation();
    if (!id) {
      if (scrollRestored() !== null) {
        scrollRestored.set(null);
        initialScrollApplied.set(null);
        conversationRuntime.pendingRestore = null;
        scroll.set({ intent: "following", offset: 0 });
        overflowing.set(false);
        sentinelVisible.set({ head: false, tail: false });
        conversationRuntime.sentinelHeights = { head: 0, tail: 0 };
      }
      return;
    }
    // Wait for the snapshot to belong to this session: restoring into the
    // previous session's rows would land on the wrong content.
    if (!view || view.sessionId !== id) return;
    if (untracked(scrollRestored) === id) return;
    scrollRestored.set(id);
    sentinelVisible.set({ head: false, tail: false });
    conversationRuntime.sentinelHeights = { head: 0, tail: 0 };
    const saved = store.scrollState(id) ?? { intent: "following" as const, offset: 0 };
    scroll.set(saved);
    overflowing.set(false);
    conversationRuntime.pendingRestore = null;
    // An embed host may choose the opening position. It wins once for the
    // session (a later prop change never yanks a reader mid-scroll).
    const initial = props.initialScroll;
    if (initial && initial !== "saved" && untracked(initialScrollApplied) !== id) {
      initialScrollApplied.set(id);
      if (initial === "bottom") {
        const following = { intent: "following" as const, offset: 0 };
        scroll.set(following);
        // One opening choice is not the reader's remembered place: do not
        // write it back to the scroll memory. A later real scroll still does.
        const timers = [32, 240].map((delay) =>
          setTimeout(() => list?.scrollToEnd({ animated: false }), delay),
        );
        return () => {
          for (const timer of timers) clearTimeout(timer);
        };
      }
      const offset = initial === "top" ? 0 : initial.offset;
      const detached = { intent: "detached" as const, offset };
      scroll.set(detached);
      conversationRuntime.pendingRestore = { sessionId: id, offset, tries: 0 };
      const timers = [32, 240].map((delay) =>
        setTimeout(() => list?.scrollToOffset({ offset, animated: false }), delay),
      );
      return () => {
        for (const timer of timers) clearTimeout(timer);
      };
    }
    // Put a detached reader back exactly where they were (offset 0 included).
    // The offset is applied here and again by every scroll report until it
    // sticks — a list still measuring its new rows must not be mistaken for a
    // reader who scrolled, nor may it drag them back to the bottom.
    if (saved.intent !== "detached") return;
    conversationRuntime.pendingRestore = { sessionId: id, offset: saved.offset, tries: 0 };
    const timers = [32, 240].map((delay) =>
      setTimeout(() => list?.scrollToOffset({ offset: saved.offset, animated: false }), delay),
    );
    return () => {
      for (const timer of timers) clearTimeout(timer);
    };
  });
  const timer = setInterval(() => {
    // The panel's clock only ticks while something on screen is moving: a run
    // (work-segment timers) or an open, UNPAUSED question (the answer
    // countdown). A server-paused decision shows a frozen remaining time, so
    // ticking it would only re-render the same number.
    if (
      store.busy() ||
      store.conversation()?.decisions.some((decision) => decision.status === "open" && decision.paused !== true)
    ) {
      now.set(Date.now());
    }
  }, 1000);
  cleanup(() => clearInterval(timer));

  return (
    <View
      testID="conversation-panel"
      onLayout={(event) => paneWidthPx.set(event.bounds.size.width)}
      style={{
        flex: 1,
        minWidth: 0,
        // The containing block for the absolute layers a kit block may draw
        // (the status rail, the dock's back-to-bottom button), and the sibling
        // of both columns' geometry. No page fill: the route root is
        // transparent inside the floating card (design §4), so the card's
        // surface and ambient light show behind the column's own cards; an
        // embed host supplies its own surface at its wrapper.
        position: "relative",
      }}
    >
      {/* Connection state is a kit Badge, not a hand-mixed alpha bar: one short
          status token, and the sentence that says what happens next. */}
      <If when={connectionState() === "reconnecting"}>
        <View style={[row(), { gap: space.md, paddingHorizontal: space.xl, paddingVertical: space.sm }]}>
          <Badge variant="warning" icon="alert" label={t("conversation.reconnecting")} />
          <Text style={{ flex: 1, numberOfLines: 1, fontSize: typeScale.sm, color: color.mutedForeground }}>
            {t("conversation.reconnect.body")}
          </Text>
        </View>
      </If>
      {/* Read-only is a property of the session's surface, not a mode of the
          reader's scroll: the history and its clip box behave exactly as they
          do when writable, and the reason the composer is absent is stated
          here instead of silently. */}
      <If when={readonlyState() === "readonly"}>
        <View
          testID="conversation-readonly"
          style={[row(), { gap: space.sm, paddingHorizontal: space.xl, paddingVertical: space.xs }]}
        >
          <Badge variant="outline" label={t("conversation.readonly")} />
          <Text style={{ flex: 1, numberOfLines: 1, fontSize: typeScale.sm, color: color.mutedForeground }}>
            {t("conversation.readonly.body")}
          </Text>
        </View>
      </If>
      <ConversationColumn
        draft={draft()}
        // No inline status rail in this pane: the shell's status surface is its
        // own side pane / a chip, so the column must stay centred instead of
        // shifting 168px for a rail that is not there (the reference keys the
        // offset off the panel's layout, conversationLayout.ts:43-50).
        rail={false}
        windowWidthPx={paneWidth()}
        testID="conversation-column"
        // `flexDirection: "row"`: the height hand-off. The kit's block owns the
        // width, but its inner column is content-sized, so the outer edge is
        // laid out as a row and the inner column stretches (flexbox's default
        // `alignItems: stretch`) to the panel's height — which is what lets the
        // list scroll inside its own viewport instead of growing past it. No
        // width, height or inset is written here.
        style={{ flex: 1, minHeight: 0, flexDirection: "row" }}
      >
        {/* The clip box: the viewport's top edge is the header's bottom edge,
            so no message pixel — including the absolutely positioned rows the
            list recycles — can be painted into the shelf above. The list keeps
            its own scroll view inside this box; the box itself never scrolls. */}
        <View
          testID="conversation-viewport"
          onLayout={(event) => viewportHeightPx.set(event.bounds.size.height)}
          onFocusIn={() => conversationController.dispatch({ type: "focus", focused: true })}
          onFocusOut={() => conversationController.dispatch({ type: "focus", focused: false })}
          style={{
            flex: 1,
            minWidth: 0,
            minHeight: 0,
            position: "relative",
            overflow: "hidden",
            flexDirection: "column",
          }}
        >
          {/* Three states, one surface: the answer is loading, there is nothing
              to show yet (the greeting), or there are rows. The list keeps its
              own `<List>` element (the rows are recycled through it), so it is a
              plain sibling `<If>` rather than a branch of an `else` prop. */}
          <If when={platform.idiom === "terminal" && ready() && !empty()}>
            <View
              testID="transcript-keyboard-hint"
              role="button"
              accessibilityLabel={t("conversation.keyboard.focus")}
              accessibilityHint={t("conversation.history.hint")}
              // The hint is the terminal's focus entry: pressing it puts the
              // keyboard focus on the transcript so the keys it names work
              // without first reaching for a message's copy button.
              onPress={() => list?.focus()}
              style={{ paddingHorizontal: space.xl, paddingVertical: space.xs }}
            >
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                {t("conversation.keyboard.hint")}
              </Text>
            </View>
          </If>
          <If when={loading()}>
            <LoadingRows />
          </If>
          <If when={ready() && empty()}>
            <If when={!!props.empty} else={<EmptyConversation onSuggestion={(text) => prefillComposer(text)} suggestions={composerShown()} />}>
              {props.empty}
            </If>
          </If>
          <If when={ready() && !empty()}>
            <List
              ref={list}
              testID="conversation-list"
              role="region"
              focusable
              accessibilityLabel={t("conversation.history.a11y")}
              accessibilityHint={t("conversation.history.hint")}
              focusStyle={focusRingInset()}
              each={rows()}
              keyExtractor={(row) => row.id}
              estimatedItemSize={160}
              alignment="bottom"
              maintainVisibleContentPosition={{ autoscrollToBottomThreshold: 48 }}
              viewabilityConfig={{ itemVisibleThreshold: 0.01 }}
              onViewableItemsChange={(info) => {
                // Sentinel rows carry their direction in the key: presence in
                // viewableItems is the in-viewport test (jixoai/keel#681).
                let headVisible = false;
                let tailVisible = false;
                for (const token of info.viewableItems) {
                  if (token.key === "window-sentinel-head") headVisible = true;
                  else if (token.key === "window-sentinel-tail") tailVisible = true;
                }
                observeSentinels(headVisible, tailVisible);
              }}
              scrollbar={platform.idiom === "terminal" ? false : undefined}
              style={{ flex: 1, minHeight: 0 }}
              contentStyle={{ paddingTop: space["2xl"], paddingBottom: space.md }}
              onScroll={(event) => {
                const id = store.activeId();
                // A restore in flight is not a reader's intent: re-apply the
                // remembered offset (bounded) instead of recording.
                if (id && conversationRuntime.pendingRestore && conversationRuntime.pendingRestore.sessionId === id) {
                  if (Math.abs(event.offset.y - conversationRuntime.pendingRestore.offset) > 4 && conversationRuntime.pendingRestore.tries < 6) {
                    conversationRuntime.pendingRestore.tries += 1;
                    list?.scrollToOffset({ offset: conversationRuntime.pendingRestore.offset, animated: false });
                    return;
                  }
                  conversationRuntime.pendingRestore = null;
                }
                const atEnd = event.offset.y + event.size.height >= event.contentSize.height - 48;
                const next: ScrollState = { intent: atEnd ? "following" : "detached", offset: event.offset.y };
                scroll.set(next);
                overflowing.set(event.contentSize.height > event.size.height + 8);
                if (id) store.saveScrollState(id, next);
                // Deterministic fallback: when the host has not reported the
                // sentinel through viewability (or on platforms that only emit
                // scroll), the measured row heights + offset/size/contentSize
                // decide visibility.
                sentinelInViewportFallback(event.offset.y, event.size.height, event.contentSize.height);
              }}
            >
              {(row) => <RowCell row={row} />}
            </List>
            <If when={transcriptFocused()}>
              <TranscriptKeyBindings
                onHome={scrollToStart}
                onEnd={jumpToEnd}
                onPageUp={() => pageTranscript(-1)}
                onPageDown={() => pageTranscript(1)}
              />
            </If>
          </If>
          {/* The hint that more content sits above: only a long session that
              has actually left the top shows it, and it never intercepts a
              press (the clip box does the real work). */}
          <If
            when={
              platform.idiom !== "terminal" && overflowing() && scroll().offset > 0
            }
          >
            <ConversationTopCollar />
          </If>
        </View>
      </ConversationColumn>
      <If when={dockState() === "frozen"}>
        <ComposerDock
          draft={draft()}
          rail={false}
          windowWidthPx={paneWidth()}
          testID="frozen-composer-dock"
        >
          <If when={!!props.banner}>{props.banner}</If>
          <FrozenQueue items={store.conversation()?.queue ?? []} />
          <FrozenBanner
            state={store.sessionFreeze()}
            onUnfreeze={canUnfreeze() ? openActiveSessionFreeze : undefined}
          />
        </ComposerDock>
      </If>
      <If when={dockState() === "composer"}>
        <ComposerDock
          draft={draft()}
          rail={false}
          windowWidthPx={paneWidth()}
          backToBottomVisible={scroll().intent === "detached" && overflowing()}
          onBackToBottom={jumpToEnd}
          backToBottomLabel={t("conversation.backToBottom")}
          testID="composer-dock"
        >
          {/* The failure's reason sits directly above the input it belongs to
              (C5): same column, same layer, closable and retryable. The offline
              face rides the same slot — the reader learns the service is gone
              here, before a send can vanish. */}
          <If when={!!props.banner}>{props.banner}</If>
          <OfflineBanner />
          <TurnErrorBanner compact={!props.wide} />
          <Composer view={store.conversation()} compact={!props.wide} />
        </ComposerDock>
      </If>
      <If when={dockState() === "banners"}>
        <ComposerDock
          draft={draft()}
          rail={false}
          windowWidthPx={paneWidth()}
          testID="conversation-banners"
        >
          <If when={!!props.banner}>{props.banner}</If>
          <OfflineBanner />
          <TurnErrorBanner compact={!props.wide} />
        </ComposerDock>
      </If>
    </View>
  );
}

/** The session's surface: the provider kind decides the composer/timeline pair
 * (`keel-session-surfaces-v1`). LLM is the regression baseline; image,
 * realtime and speech mount their own panels. A real selection resolves
 * through the registry, so the standard-mode model chip follows the same rule
 * once the registry projects a provider type.
 *
 * The dispatch is exhaustive on purpose. `video` and `generic` have no shipped
 * panel, and they mount the honest placeholder — falling through to the chat
 * shell (the old behaviour) presented a video or unknown-provider session as a
 * text conversation with an empty history. */
export function Conversation(props: {
  wide: boolean;
  onOpenList?: () => void;
  onBack?: () => void;
  initialScroll?: ChatViewInitialScroll;
  empty?: JSX.Element;
  banner?: JSX.Element;
}) {
  const resolved = () =>
    resolveSelectionSurface(
      store.sessionSelection() ?? store.tenantSelection(),
      store.models(),
      store.providers(),
    );
  const kind = () => resolved().kind;
  const descriptor = () => (kind() === "llm" ? null : resolved().descriptor) as SurfaceDescriptor | null;
  const openSettings = () => {
    // Host-agnostic: a mounted ChatView reports the navigation to its host; a
    // direct mount outside one (a harness) keeps the app's own route.
    if (chatViewRuntime()) {
      chatViewNavigate({ kind: "settings" });
      return;
    }
    store.openSettings();
    if (store.mode() === "http" && !store.settings() && !store.settingsLoading()) void store.loadModelsSettings();
  };
  return (
    <If
      when={kind() === "image"}
      else={
        <If
          when={kind() === "realtime"}
          else={
            <If
              when={kind() === "speech"}
              else={
                <If
                  when={kind() === "video" || kind() === "generic"}
                  else={
                    <LlmConversation
                      wide={props.wide}
                      onOpenList={props.onOpenList}
                      onBack={props.onBack}
                      initialScroll={props.initialScroll}
                      empty={props.empty}
                      banner={props.banner}
                    />
                  }
                >
                  <UnsupportedSurface
                    wide={props.wide}
                    kind={kind()}
                    descriptor={descriptor()!}
                    onOpenSettings={openSettings}
                  />
                </If>
              }
            >
              <SpeechSurface wide={props.wide} mode={descriptor()?.speechMode ?? "stt"} />
            </If>
          }
        >
          <RealtimeSurface wide={props.wide} />
        </If>
      }
    >
      <ImageSurface wide={props.wide} />
    </If>
  );
}
