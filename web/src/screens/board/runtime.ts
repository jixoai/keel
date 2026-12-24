// The Keel app's explicit BoardView runtime — change
// keel-embeddable-board-view, slice B1.
//
// `BoardPage` installs this runtime so the shared `BoardSurface` reads the
// app's own defaults through the same seam an embedded `KeelHarnessBoardView`
// uses (embed/board-runtime.ts). Without a runtime the `boardView*` readers
// already fall back to these same app behaviors; installing it explicitly
// makes the app's navigation mapping one object that tests and the adapter can
// inspect.
//
// The app keeps every capability the embed hides: readOnly false, all
// visibility flags true, the Project filter available, route navigation mapped
// to `store.openBoardTask`/`closeBoardTask`/`openBoard`/`openChapter`, and the
// URL search written only when it actually changed.
import { windowSize } from "nsh";
import { workshop } from "../../ui/kit";
import {
  BOARD_VIEW_TWO_PANE_MIN_PX,
  type BoardViewRuntime,
} from "../../embed/board-runtime";
import type { BoardViewNavigationIntent } from "../../embed/board-contract";
import { boardSearchOf, boardStore } from "../../data/board";
import type { BoardView } from "../../data/route";
import { store } from "../../data/store";

const openAppView = (view: BoardView): void => {
  store.openBoard(view, null, view === "queue" ? boardSearchOf(boardStore.query()) : "");
};

/** Map one navigation intent to the app's route store. This is the app's
 * mapping both the explicit runtime and the no-runtime reader defaults use. */
export function appBoardViewNavigate(intent: BoardViewNavigationIntent): void {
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
}

/** Write the queue search to the URL only when the serialized search differs. */
export function appBoardViewQueryChange(search: string): void {
  const next = search.replace(/^\?/, "");
  if (next === store.routeSearch()) return;
  store.setBoardSearch(next);
}

/** The app's own BoardView runtime: full chrome, route-backed navigation. */
export function createAppBoardViewRuntime(): BoardViewRuntime {
  const width = (): number => windowSize().width;
  return {
    readOnly: () => false,
    visibility: () => true,
    slot: () => undefined,
    density: () => "comfortable",
    layout: () => "auto",
    openTask: (taskId) => store.openBoardTask(taskId),
    back: () => store.closeBoardTask(),
    navigate: (intent) => appBoardViewNavigate(intent),
    view: () => store.routeBoardView(),
    queryChange: (search) => appBoardViewQueryChange(search),
    workspace: () => store.openChapter("workspace"),
    channel: () => "",
    projectFilter: () => true,
    measuresView: () => false,
    width,
    mobile: () => width() <= workshop.mobileMaxWidth,
    twoPane: () => width() >= BOARD_VIEW_TWO_PANE_MIN_PX,
    compact: () => false,
  };
}
