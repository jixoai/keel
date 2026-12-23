// The active board view's options — change keel-embeddable-board-view, slice B0.
//
// NSH components run once and read their props through getters. The board
// pipeline is made of several components (the header, queue, task thread,
// dialogs); this module is the one seam they all read embedding options and
// navigation from, so the shared surface stays the app's existing tree instead
// of growing a parallel prop path.
//
// Scope: one BoardView per NSH engine. An embedded NSH view is its own engine,
// so this module-level slot is per host view. The slot is separate from
// `chatViewRuntime` (./runtime.ts): one ChatView plus one BoardView in the same
// engine is supported and neither clears the other. Two BoardViews mounted in
// the same engine would share the store and the options; the change documents
// that as unsupported rather than pretending to isolate them.
//
// The readers below fall back to the app's own behavior when no runtime is
// installed (the app adapter and tests that never mount a view), and mirror
// what the app's explicit runtime (screens/board/runtime.ts, slice B1) maps
// intents to.
import { signal, windowSize, type JSX } from "nsh";
import { workshop } from "../ui/kit";
import { boardSearchOf, boardQueryFromSearch, boardStore } from "../data/board";
import type { BoardView } from "../data/route";
import { store } from "../data/store";
import type {
  BoardViewDensity,
  BoardViewLayout,
  BoardViewNavigationIntent,
  BoardViewSlots,
  BoardViewVisibility,
  KeelHarnessBoardViewProps,
} from "./board-contract";

/** The two-pane task breakpoint (formerly `task.tsx:111`). */
export const BOARD_VIEW_TWO_PANE_MIN_PX = 1180;

export interface BoardViewRuntime {
  /** Presentation. */
  readOnly: () => boolean;
  visibility: (key: keyof BoardViewVisibility) => boolean;
  slot: (key: keyof BoardViewSlots) => JSX.Element | undefined;
  density: () => BoardViewDensity;
  layout: () => BoardViewLayout;
  /** Navigation and query notifications (never route writes). */
  openTask: (taskId: string) => void;
  back: () => void;
  navigate: (intent: BoardViewNavigationIntent) => void;
  view: () => BoardView;
  queryChange: (search: string) => void;
  workspace: () => void;
  /** Scope and geometry. */
  channel: () => string;
  projectFilter: () => boolean;
  measuresView: () => boolean;
  width: () => number;
  mobile: () => boolean;
  twoPane: () => boolean;
  compact: () => boolean;
}

/** The view's own measured width, fed by `BoardSurface`'s root `onLayout`
 * (when `measuresView()` is true). A floating pane is often narrower than the
 * window; before the first layout the window stands in. */
const measuredWidth = signal(0);

export function boardViewSetMeasuredWidth(px: number): void {
  if (!Number.isFinite(px)) return;
  measuredWidth.set(Math.max(0, px));
}

export function boardViewResetMeasuredWidth(): void {
  measuredWidth.set(0);
}

const guard = (call: (() => void) | undefined): void => {
  if (!call) return;
  try {
    call();
  } catch {
    /* a host handler must never break the board */
  }
};

/**
 * Build the runtime for one BoardView mount. Every getter reads the props at
 * call time, so a host that changes a prop sees it without rebuilding the
 * tree. Navigation runs both the alias handler and `onNavigate` when both are
 * supplied; a missing handler is a no-op and a throw is swallowed.
 */
export function createBoardViewRuntime(props: KeelHarnessBoardViewProps): BoardViewRuntime {
  const width = () => (measuredWidth() > 0 ? measuredWidth() : windowSize().width);
  const layout = (): BoardViewLayout => props.layout ?? "auto";
  const mobile = (): boolean => {
    if (layout() === "compact") return true;
    if (layout() === "wide") return false;
    return width() <= workshop.mobileMaxWidth;
  };
  const twoPane = (): boolean => {
    if (layout() === "compact") return false;
    if (layout() === "wide") return true;
    return width() >= BOARD_VIEW_TWO_PANE_MIN_PX;
  };
  const navigate = (intent: BoardViewNavigationIntent): void => {
    guard(props.onNavigate ? () => props.onNavigate!(intent) : undefined);
  };
  return {
    // The embed's first slice is a read-only canvas; `readOnly: false` is the
    // explicit opt-in for task writes through the injected transport.
    readOnly: () => props.readOnly !== false,
    // Header and filters default on; management faces default off and never
    // render in the embed runtime regardless of the host's value.
    visibility: (key) => {
      if (key === "header" || key === "filters") return props.visibility?.[key] !== false;
      return false;
    },
    slot: (key) => props.slots?.[key],
    density: () => props.density ?? "comfortable",
    layout,
    openTask: (taskId) => {
      guard(props.onOpenTask ? () => props.onOpenTask!(taskId) : undefined);
      navigate({ kind: "task", taskId });
    },
    back: () => {
      guard(props.onBack ? () => props.onBack!() : undefined);
      navigate({ kind: "back" });
    },
    navigate,
    view: () => "queue",
    // Notification only: the embed writes no URL and no route.
    queryChange: (search) => {
      guard(props.onQueryChange ? () => props.onQueryChange!(boardQueryFromSearch(search)) : undefined);
    },
    workspace: () => navigate({ kind: "workspace" }),
    channel: () => props.channel ?? "",
    // Embeds keep the app-only Project filter out: `project` stays "".
    projectFilter: () => false,
    measuresView: () => true,
    width,
    mobile,
    twoPane,
    compact: () => mobile(),
  };
}

let active: BoardViewRuntime | null = null;

/** The mounted BoardView's runtime; `null` outside a BoardView (the app's own
 * screens and tests keep their old defaults). Never touches the chat slot. */
export const boardViewRuntime = (): BoardViewRuntime | null => active;

export function setBoardViewRuntime(runtime: BoardViewRuntime | null): void {
  active = runtime;
}

// ---- convenience readers ---------------------------------------------------
// Every one has the app's pre-embedding behavior as its default

export const boardViewReadOnly = (): boolean => active?.readOnly() ?? false;
export const boardViewVisibility = (key: keyof BoardViewVisibility): boolean =>
  active?.visibility(key) ?? true;
export const boardViewSlot = (key: keyof BoardViewSlots): JSX.Element | undefined =>
  active?.slot(key);
export const boardViewDensity = (): BoardViewDensity => active?.density() ?? "comfortable";
export const boardViewLayout = (): BoardViewLayout => active?.layout() ?? "auto";
export const boardViewChannel = (): string => active?.channel() ?? "";
export const boardViewProjectFilter = (): boolean => active?.projectFilter() ?? true;
export const boardViewMeasuresView = (): boolean => active?.measuresView() ?? false;
export const boardViewView = (): BoardView => active?.view() ?? store.routeBoardView();
export const boardViewWidth = (): number => active?.width() ?? windowSize().width;
export const boardViewMobile = (): boolean =>
  active?.mobile() ?? windowSize().width <= workshop.mobileMaxWidth;
export const boardViewTwoPane = (): boolean =>
  active?.twoPane() ?? windowSize().width >= BOARD_VIEW_TWO_PANE_MIN_PX;
/** The app never uses wechat-like compact chrome; only an embed's layout (or
 * measured narrow width) does. */
export const boardViewCompact = (): boolean => active?.compact() ?? false;

const openAppView = (view: BoardView): void => {
  store.openBoard(view, null, view === "queue" ? boardSearchOf(boardStore.query()) : "");
};

/** Open one task's thread. App default: `store.openBoardTask`. */
export const boardViewOpenTask = (taskId: string): void => {
  if (active) {
    active.openTask(taskId);
    return;
  }
  store.openBoardTask(taskId);
};

/** Back from a task. App default: `store.closeBoardTask`. */
export const boardViewBack = (): void => {
  if (active) {
    active.back();
    return;
  }
  store.closeBoardTask();
};

/** Emit a navigation intent. App default maps every intent to the store. */
export const boardViewNavigate = (intent: BoardViewNavigationIntent): void => {
  if (active) {
    active.navigate(intent);
    return;
  }
  switch (intent.kind) {
    case "task":
      store.openBoardTask(intent.taskId);
      return;
    case "back":
      store.closeBoardTask();
      return;
    case "workspace":
      store.openChapter("workspace");
      return;
    case "queue":
      openAppView("queue");
      return;
    case "view":
      openAppView(intent.view);
      return;
  }
};

/** The queue query changed. App default: write the URL only when the
 * serialized search actually differs; an embed runtime only notifies. */
export const boardViewQueryChange = (search: string): void => {
  if (active) {
    active.queryChange(search);
    return;
  }
  const normalized = search.replace(/^\?/, "");
  if (normalized === store.routeSearch()) return;
  store.setBoardSearch(normalized);
};

/** Back to the workspace. App default: `store.openChapter("workspace")`. */
export const boardViewWorkspace = (): void => {
  if (active) {
    active.workspace();
    return;
  }
  store.openChapter("workspace");
};
