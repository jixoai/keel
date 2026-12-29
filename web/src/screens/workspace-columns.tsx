// The workspace's content columns (S2-C #528) — the fill page under NativeShell.
//
// NativeShell owns the global chrome (primary navigation, toolbar, phone bottom
// bar). This module is content only: the WorkNavigation column, the main column
// and the optional SessionStatusPane column side by side, each owning its own
// scrolling. The split behaviour (drag, keyboard steps, double-click reset,
// persisted widths) is the kept `resizable.tsx` content utility; no Solid Glass
// component is styled here and the deleted WorkspaceShell/Sidebar chrome is not
// reintroduced.
//
// The three columns are the workspace content split, not the shell's secondary
// navigation: NativeShell's sidebar is the global primary nav. At ≤767px the
// page is one column (the phone list/chat switch is App.tsx's `screen`), so no
// split is mounted and the right status pane does not exist.
//
// kit-imports: allow-layout-primitive — S2-C deleted the WorkspaceShell kit
// block; this content page owns the split through the kept `resizable.tsx`
// content utility (no Solid Glass component is styled here).
import { cleanup, effect, signal, Storage, untracked, View, windowSize, type JSX } from "nsh";
import {
  autoCollapseDecision,
  clampPaneWidth,
  color,
  CONVERSATION_AUTO_COLLAPSE_RESIZE_IDLE_MS,
  defaultPaneWidth,
  handleDragJustEnded,
  PANE_HANDLE_LABELS,
  PANE_SEPARATOR_LAYOUT_PX,
  PANE_WIDTH_STORAGE_KEYS,
  ResizableFocusedHandle,
  ResizablePanel,
  ResizablePanelGroup,
  ResizeHandleKeyBindings,
  ResizePaneGrip,
  type ResizeHandleCommand,
  paneMaxRatio,
  paneRange,
  paneWidth,
  sidePaneFitWidthPx,
  sidePaneFitsWidth,
  sidePaneRangeWithinConversationFloor,
  stepPaneWidth,
  WORKSPACE_SHELL_MAIN_MIN_WIDTH_PX,
  WORKSPACE_SHELL_SINGLE_COLUMN_MAX_PX,
} from "../ui/kit";
import { createWeightController } from "../weights/runtime";
import {
  machine as columnsMachine,
  workspaceColumnsStateOf,
  type WorkspaceColumnsFacts,
  type WorkspaceColumnsState,
} from "../weights/workspace-nav/workspace-columns.machine";
import type { WeightPort } from "../weights/types";

const SIDE_PANE_MIN_WIDTH_PX = paneWidth.extensionRail.min;
const SIDE_PANE_MAX_RATIO = paneMaxRatio.extensionRail;

/** The workspace content page: list column + main (+ optional status pane). */
export interface WorkspaceColumnsProps {
  /** The WorkNavigation column; absent in the single-column layout. */
  sidebar?: JSX.Element;
  /** The main column: the conversation, draft, employee detail or list. */
  main: JSX.Element;
  /** The right status pane's content. The panel exists while this is provided;
   * `sidePaneOpen` decides whether it is a visible column. */
  sidePane?: JSX.Element;
  /** The reader's right-pane choice (the stored/toggled intent). */
  sidePaneOpen: boolean;
  /** Reports the card-content fit decision (measured content width + resolved
   * list width) to the shell's header toggle. */
  onSidePaneFitsChange?: (fits: boolean) => void;
  /** Reports a policy close (the content auto-collapse or a card-content fit
   * trip) back to the owner. */
  onSidePaneOpenChange: (open: boolean) => void;
  testID?: string;
}

export function WorkspaceColumns(props: WorkspaceColumnsProps) {
  // Measured widths are per-page-instance layout facts (a fresh mount starts
  // unmeasured); the WorkspaceColumnsMachine derives the visible layout
  // (single-column / split / split-with-side-pane) and its pane-intent +
  // width-persistence effects.
  const columnsPort: WeightPort = {
    "pane-intent": (effect) => props.onSidePaneOpenChange(String(effect.detail ?? "") === "open"),
    "persist-width": (effect) => {
      const [key, raw] = String(effect.detail ?? "").split(":");
      const width = Number(raw);
      if (!Number.isFinite(width)) return;
      const storageKey = key === "secondaryNav" ? PANE_WIDTH_STORAGE_KEYS.secondaryNav : PANE_WIDTH_STORAGE_KEYS.extensionRail;
      void Storage.setItem(storageKey, String(width)).catch(() => {
        /* a host without storage just forgets the choice */
      });
    },
  };
  const columnsController = createWeightController<WorkspaceColumnsState, Parameters<typeof columnsMachine.transition>[1]>(columnsMachine, columnsPort);
  const shellWidthPx = signal(0);
  const sidebarWidthPx = signal<number>(paneWidth.secondaryNav.default);
  const sidePaneWidthPx = signal(0);
  const sidePaneWidthRestored = signal(false);

  const singleColumn = () => windowSize().width <= WORKSPACE_SHELL_SINGLE_COLUMN_MAX_PX;
  const splitWidthPx = () => (shellWidthPx() > 0 ? shellWidthPx() : windowSize().width);
  // Card-content fit: the measured page must hold the resolved list column,
  // the 480 px conversation floor, the 240 px pane floor and 2 separators. An
  // unmeasured page is not a fit (the shell reports false until it lays out).
  const cardFitsPx = () => !singleColumn() && sidePaneFitsWidth(shellWidthPx(), resolvedSidebarWidthPx());
  const sidePaneShown = () => props.sidePaneOpen && cardFitsPx();

  // The pane's width as the pane itself resolves it (45% of the content until
  // the user drags it), so the policy reasons about the room the conversation
  // really gets.
  const paneWidthOrZero = () => {
    if (!sidePaneShown()) return 0;
    if (sidePaneWidthPx() > 0) return clampPaneWidth(sidePaneWidthPx(), sidePaneRangePx());
    return defaultPaneWidth("extensionRail", splitWidthPx(), sidePaneRangePx());
  };
  // The conversation column's width: everything the content page shows that is
  // not the session-list column or the right pane.
  const conversationWidthPx = () =>
    Math.max(0, splitWidthPx() - resolvedSidebarWidthPx() - paneWidthOrZero());

  const sidebarRangePx = () =>
    paneRange(
      "secondaryNav",
      splitWidthPx(),
      paneWidthOrZero(),
      WORKSPACE_SHELL_MAIN_MIN_WIDTH_PX,
      2 * PANE_SEPARATOR_LAYOUT_PX,
    );
  // The fill page can be narrower than the window: NativeShell's primary rail
  // takes 192px at 768. Cap the list column so the list floor, the main floor
  // and both splitters fit the page — otherwise the panel group overflows its
  // own fill and clips the conversation at the viewport edge (768 review P1).
  const sidebarFitMaxPx = () =>
    Math.max(200, splitWidthPx() - WORKSPACE_SHELL_MAIN_MIN_WIDTH_PX - 2 * PANE_SEPARATOR_LAYOUT_PX);
  const sidebarVisibleMinPx = () => Math.min(paneWidth.secondaryNav.min, sidebarFitMaxPx());
  const resolvedSidebarWidthPx = () => Math.min(sidebarWidthPx(), sidebarFitMaxPx());
  // The right pane's range keeps the 480 px conversation floor: its display
  // width clamps into the room left after the resolved list column, the floor
  // and both separators (e.g. 286 px at 1280: 1064 - 296 - 480 - 2). The stored
  // preference (keel:pane:extension-rail-width-px) is never rewritten by a
  // clamp; a wider page restores it.
  const sidePaneRangePx = () =>
    sidePaneRangeWithinConversationFloor(
      splitWidthPx(),
      resolvedSidebarWidthPx(),
      2 * PANE_SEPARATOR_LAYOUT_PX,
    );

  const resolvedSidePaneWidthPx = () => {
    if (sidePaneWidthPx() > 0) return clampPaneWidth(sidePaneWidthPx(), sidePaneRangePx());
    return defaultPaneWidth("extensionRail", splitWidthPx(), sidePaneRangePx());
  };
  // The pane is visible only while both the intent and the card-content fit
  // hold: a narrower card keeps the reader's choice in storage but draws no
  // pane column and no splitter.

  // ---- width restore (one keel:pane:* key per content column) --------------
  effect(() => {
    void (async () => {
      const stored = await Storage.getItem(PANE_WIDTH_STORAGE_KEYS.secondaryNav).catch(() => null);
      if (stored !== null) {
        const parsed = Number(stored);
        if (Number.isFinite(parsed) && parsed > 0) {
          sidebarWidthPx.set(untracked(() => clampPaneWidth(parsed, sidebarRangePx())));
        }
      }
    })();
  });
  effect(() => {
    void (async () => {
      const stored = await Storage.getItem(PANE_WIDTH_STORAGE_KEYS.extensionRail).catch(() => null);
      if (stored !== null) {
        const parsed = Number(stored);
        if (Number.isFinite(parsed) && parsed > 0) {
          sidePaneWidthPx.set(
            untracked(() =>
              Math.round(Math.max(SIDE_PANE_MIN_WIDTH_PX, Math.min(parsed, paneWidth.extensionRail.max))),
            ),
          );
        }
      }
      sidePaneWidthRestored.set(true);
    })();
  });

  // ---- commits (drag end, keyboard, reset) ---------------------------------
  const commitSidebarWidth = (nextWidthPx: number) => {
    const next = Math.min(clampPaneWidth(nextWidthPx, sidebarRangePx()), sidebarFitMaxPx());
    sidebarWidthPx.set(next);
    columnsController.dispatch({ type: "width-sidebar", width: next });
  };
  const commitSidePaneWidth = (nextWidthPx: number) => {
    const next = clampPaneWidth(nextWidthPx, sidePaneRangePx());
    sidePaneWidthPx.set(next);
    columnsController.dispatch({ type: "width-side-pane", width: next });
  };

  const stepSidebarWidth = (command: ResizeHandleCommand) =>
    commitSidebarWidth(stepPaneWidth(sidebarWidthPx(), command, sidebarRangePx()));
  const resetSidebarWidth = () =>
    commitSidebarWidth(defaultPaneWidth("secondaryNav", splitWidthPx(), sidebarRangePx()));
  const stepSidePaneWidth = (command: ResizeHandleCommand) => {
    // At the display clamp a step that cannot move the pane is a no-op: it
    // must not rewrite the stored preference (e.g. 300 stored, 286 displayed).
    const range = sidePaneRangePx();
    const next = clampPaneWidth(stepPaneWidth(resolvedSidePaneWidthPx(), command, range), range);
    if (next === resolvedSidePaneWidthPx()) return;
    commitSidePaneWidth(next);
  };
  const resetSidePaneWidth = () => {
    // Like a step, a reset that cannot move the clamped pane is a no-op: at
    // 1280 with stored 300 the display sits at the 286 clamp, and a
    // double-click must not overwrite the stored preference with the clamp.
    const range = sidePaneRangePx();
    const next = clampPaneWidth(defaultPaneWidth("extensionRail", splitWidthPx(), range), range);
    if (next === resolvedSidePaneWidthPx()) return;
    commitSidePaneWidth(next);
  };

  // ---- card-content fit gate (measured page, not window width) -------------
  // The toggle exists only while the card page can hold the resolved list
  // column + the 480 px conversation floor + the 240 px pane floor + 2
  // separators (1018 px with the 296 px default list; 986 px at the 264 px
  // floor). `shellWidthPx` is the card's measured content width. A page that
  // has not laid out yet is not a fit.
  let lastSidePaneFits: boolean | null = null;
  effect(() => {
    const fits = cardFitsPx();
    if (fits !== lastSidePaneFits) {
      lastSidePaneFits = fits;
      props.onSidePaneFitsChange?.(fits);
    }
    // A measured page that cannot hold the pane closes it through the same
    // policy channel as the auto-collapse: the intent clears, the stored
    // choice is not rewritten (a wider page or the next launch re-reads it).
    // Checked independently of the fit transition so a stored "open" restored
    // on a page that never fits still closes once the page measures.
    if (!fits && shellWidthPx() > 0 && props.sidePaneOpen) props.onSidePaneOpenChange(false);
  });
  cleanup(() => props.onSidePaneFitsChange?.(false));

  // ---- the right-pane content auto-collapse (<480 conversation) ------------
  const runAutoCollapse = () => {
    const decision = untracked(() =>
      autoCollapseDecision({
        conversationWidthPx: conversationWidthPx(),
        sidePaneOpen: props.sidePaneOpen,
        singleColumn: singleColumn(),
      }),
    );
    if (decision.closeSidePane) props.onSidePaneOpenChange(false);
  };
  // The mount pass waits on the content's own measurement and the pane's stored
  // width: before them every width is the window's and the conversation's share
  // is a guess.
  let mountPolicyRan = false;
  effect(() => {
    if (mountPolicyRan) return;
    if (!(shellWidthPx() > 0)) return;
    if (!sidePaneWidthRestored()) return;
    mountPolicyRan = true;
    runAutoCollapse();
  });
  // The resize pass tracks the window width alone: a second tracked read (the
  // shell's) would re-run the effect mid-gesture and clear the pending timer.
  let lastViewportWidthPx = -1;
  effect(() => {
    const viewportWidthPx = windowSize().width;
    const previousWidthPx = lastViewportWidthPx;
    lastViewportWidthPx = viewportWidthPx;
    if (previousWidthPx <= 0 || previousWidthPx === viewportWidthPx) return;
    const timer = setTimeout(runAutoCollapse, CONVERSATION_AUTO_COLLAPSE_RESIZE_IDLE_MS);
    return () => clearTimeout(timer);
  });

  // Live layout facts sync into the WorkspaceColumnsMachine; the phase below
  // reads the machine's state.
  effect(() => {
    columnsController.dispatch({
      type: "facts",
      facts: {
        singleColumn: singleColumn(),
        sidePaneOpen: props.sidePaneOpen && cardFitsPx(),
        cardFits: cardFitsPx(),
      },
    });
  });
  const columnsPhase = (): WorkspaceColumnsState =>
    workspaceColumnsStateOf({
      singleColumn: singleColumn(),
      sidePaneOpen: props.sidePaneOpen && cardFitsPx(),
      cardFits: cardFitsPx(),
    });
  const sidePaneHandleIndex = () => (props.sidebar ? 1 : 0);

  return (
    <View
      testID={props.testID ?? "workspace-content"}
      onLayout={(event) => {
        shellWidthPx.set(event.bounds.size.width);
        columnsController.dispatch({
          type: "facts",
          facts: {
            singleColumn: singleColumn(),
            sidePaneOpen: props.sidePaneOpen && cardFitsPx(),
            cardFits: cardFitsPx(),
          },
        });
      }}
      // The route root sits directly under the shell's FilledContent: it is
      // transparent so the floating card's surface and ambient light show
      // through (floating canvas audit, design §4), while the columns keep
      // their own surfaces.
      style={{
        flex: 1,
        minWidth: 0,
        minHeight: 0,
        flexDirection: "row",
      }}
    >
      <If
        when={columnsPhase() === "single-column"}
        else={
          <ResizablePanelGroup
            axis="horizontal"
            testID="workspace-split"
            handleAccessibilityLabel="调整面板尺寸"
          >
            <If when={props.sidebar}>
              <ResizablePanel
                testID="workspace-sidebar"
                fixed
                visible
                size={resolvedSidebarWidthPx()}
                minSize={sidebarVisibleMinPx()}
                maxSize={Math.min(paneWidth.secondaryNav.max, sidebarFitMaxPx())}
                maxRatio={paneMaxRatio.secondaryNav}
                onResize={(event) => {
                  if (!handleDragJustEnded()) return;
                  if (Math.round(event.size) === Math.round(resolvedSidebarWidthPx())) return;
                  commitSidebarWidth(event.size);
                }}
                style={{
                  // The list column keeps its token fill and hairline: the
                  // card clips it at the 18 pt corners and the ink stays AA
                  // (floating canvas audit, design §3.4).
                  backgroundColor: color.sidebar,
                  borderRightWidth: 1,
                  borderColor: color.sidebarBorder,
                }}
              >
                {props.sidebar}
                <ResizePaneGrip
                  handleIndex={0}
                  side="start"
                  label={PANE_HANDLE_LABELS.secondaryNav}
                  value={() => ({
                    min: sidebarVisibleMinPx(),
                    max: Math.min(sidebarRangePx().maxWidthPx, sidebarFitMaxPx()),
                    now: resolvedSidebarWidthPx(),
                  })}
                  onReset={resetSidebarWidth}
                />
                <ResizeHandleKeyBindings handleIndex={0} onCommand={stepSidebarWidth} />
              </ResizablePanel>
            </If>
            <ResizablePanel testID="workspace-main" minSize={WORKSPACE_SHELL_MAIN_MIN_WIDTH_PX}>
              <View
                style={{
                  flex: 1,
                  minWidth: 0,
                  minHeight: 0,
                  flexDirection: "column",
                }}
              >
                {props.main}
              </View>
            </ResizablePanel>
            <If when={props.sidePane}>
              <ResizablePanel
                testID="workspace-side-pane"
                visible={sidePaneShown()}
                size={sidePaneShown() ? resolvedSidePaneWidthPx() : 0}
                minSize={SIDE_PANE_MIN_WIDTH_PX}
                maxSize={sidePaneRangePx().maxWidthPx}
                maxRatio={SIDE_PANE_MAX_RATIO}
                onResize={(event) => {
                  // Only the end of a pointer drag is the reader's choice; a
                  // group resize (a breakpoint trip) is not.
                  if (!handleDragJustEnded()) return;
                  const next = Math.round(event.size);
                  if (next === Math.round(resolvedSidePaneWidthPx())) return;
                  commitSidePaneWidth(next);
                }}
                style={{
                  // The right status column keeps its token pane fill and
                  // hairline (floating canvas audit, design §3.4).
                  backgroundColor: color.panel,
                  borderLeftWidth: 1,
                  borderColor: color.border,
                }}
              >
                <SidePaneFocusReset open={sidePaneShown()} index={sidePaneHandleIndex} />
                {props.sidePane}
                <If when={sidePaneShown()}>
                  <ResizePaneGrip
                    handleIndex={sidePaneHandleIndex}
                    side="end"
                    label={PANE_HANDLE_LABELS.extensionRail}
                    value={() => ({
                      min: sidePaneRangePx().minWidthPx,
                      max: sidePaneRangePx().maxWidthPx,
                      now: resolvedSidePaneWidthPx(),
                    })}
                    onReset={resetSidePaneWidth}
                  />
                  <ResizeHandleKeyBindings
                    invert
                    handleIndex={sidePaneHandleIndex}
                    onCommand={stepSidePaneWidth}
                  />
                </If>
              </ResizablePanel>
            </If>
          </ResizablePanelGroup>
        }
      >
        <View
          testID="workspace-main"
          style={{
            flex: 1,
            minWidth: 0,
            minHeight: 0,
            flexDirection: "column",
          }}
        >
          {props.main}
        </View>
      </If>
    </View>
  );
}

/** A closing rail hides its grip: it must not keep the keyboard scope alive.
 * Rendered inside the split so it can read the group's focused-handle context. */
function SidePaneFocusReset(props: { open: boolean; index: () => number }) {
  const focusedHandle = ResizableFocusedHandle();
  effect(() => {
    if (!props.open && focusedHandle() === props.index()) focusedHandle.set(null);
  });
  return null;
}
