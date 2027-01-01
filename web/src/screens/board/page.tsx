// The board page — keel-board-v1 tasks 14.1/15.6; route adapter since change
// keel-embeddable-board-view, slice B1.
//
// `BoardPage` is the app's route adapter: it maps the store route to the shared
// `BoardSurface` (screens/board/surface.tsx), drives the board store's route
// lifecycle and the Project filter effect, and installs the app's explicit
// board runtime. The retired `/superagent` address (`GonePage`) also stays
// here as the app-only exception; the shared surface and the embeddable
// BoardView never render it.
import { cleanup, effect, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, space } from "../../ui/kit";
import {
  boardQueryFromSearch,
  boardStore,
  type BoardQuery,
} from "../../data/board";
import { can } from "../../data/permissions";
import { projectBoardActorIds, projectWorkBotIds } from "../../data/project-board";
import { store } from "../../data/store";
import { workNavigation } from "../../data/work-navigation";
import { PageUnavailable, touchStyle } from "../books/common";
import {
  boardViewResetMeasuredWidth,
  boardViewRuntime,
  setBoardViewRuntime,
} from "../../embed/board-runtime";
import { createAppBoardViewRuntime } from "./runtime";
import { BoardSurface } from "./surface";
import { projectFilterRetry, resetBoardUi } from "./state";

const sameQuery = (left: BoardQuery, right: BoardQuery): boolean =>
  left.state === right.state &&
  left.channel === right.channel &&
  left.labelKey === right.labelKey &&
  left.labelValue === right.labelValue &&
  left.owner === right.owner &&
  left.for === right.for &&
  left.archived === right.archived &&
  left.project === right.project;

// ---- the retired address --------------------------------------------------

export function GonePage() {
  return (
    <View testID="board-gone" style={{ flex: 1, minHeight: 0, alignItems: "center", justifyContent: "center", padding: space.xl }}>
      <PageUnavailable
        icon="x"
        title={t("board.gone.title")}
        description={t("board.gone.description")}
      >
        <View style={{ flexDirection: "row", gap: space.sm, paddingTop: space.md }}>
          <Button
            testID="board-gone-queue"
            size="field"
            label={t("board.gone.openQueue")}
            accessibilityLabel={t("board.gone.openQueue")}
            onPress={() => store.openBoard("queue")}
            style={touchStyle()}
          />
          <Button
            variant="outline"
            size="field"
            label={t("board.gone.back")}
            accessibilityLabel={t("board.gone.back")}
            onPress={() => store.openChapter("workspace")}
            style={touchStyle()}
          />
        </View>
      </PageUnavailable>
    </View>
  );
}

// ---- the route adapter ----------------------------------------------------

export function BoardPage(props: { focusOnMount?: boolean } = {}) {
  // The app's explicit runtime: full chrome and route-backed navigation. The
  // shared surface reads every option/navigation through this seam; cleared on
  // unmount when this mount still owns it (chat-view.tsx pattern).
  const runtime = createAppBoardViewRuntime();
  setBoardViewRuntime(runtime);
  cleanup(() => {
    if (boardViewRuntime() === runtime) setBoardViewRuntime(null);
    boardViewResetMeasuredWidth();
  });

  let lastView: string | undefined;
  let lastTaskId: string | null | undefined;
  let routeToken = 0;

  effect(() => {
    const route = store.route();
    if (route !== "board") {
      lastView = undefined;
      lastTaskId = undefined;
      boardStore.closeThread();
      boardStore.stopLive();
      return;
    }
    const nextView = store.routeBoardView();
    const nextTask = store.routeObjectId();
    const search = store.routeSearch();
    const reset = nextView !== lastView || (nextTask ?? null) !== (lastTaskId ?? null);
    lastView = nextView;
    lastTaskId = nextTask;
    if (reset) resetBoardUi();
    const parsed = boardQueryFromSearch(search);
    const token = ++routeToken;
    // Read the manager key inside the effect so a late whoami answer reruns
    // the preload; defer the store writes out of the effect body.
    const manage = can("board.manage");
    if (manage) {
      setTimeout(() => {
        if (boardStore.canManageChannels()) void boardStore.ensureChannelAdmin();
      }, 0);
    }
    void boardStore.open().then(() => {
      // A slow first boot must not overwrite a filter the reader set while it
      // was in flight.
      if (token !== routeToken) return;
      if (!sameQuery(parsed, boardStore.query())) void boardStore.setQuery(parsed);
      // Preload the manager metadata once per connection: the header must use
      // aliases and omit archived channels without opening 管理频道.
      if (manage && boardStore.canManageChannels()) void boardStore.ensureChannelAdmin();
      boardStore.resumeLive();
    });
    if (nextView === "queue" && nextTask) void boardStore.openThread(nextTask);
    else boardStore.closeThread();
    if (nextView === "sync") void boardStore.loadSync();
    if (nextView === "automation") void boardStore.loadAutomation();
  });

  // The Project filter has its own effect: its dependencies (Projects, Board
  // actors, sessions, the reader's retry) change without a route change, and
  // folding them into the route effect would restart the Board stream on every
  // resolution. Reads here are synchronous so a late actor/session load
  // re-derives instead of freezing an empty actor set. The Project list is
  // loaded on every Board mount when the key is held, so a cold `/board`
  // offers the filter without visiting Work first.
  effect(() => {
    if (store.route() !== "board") {
      if (boardStore.projectPhase() !== "idle") boardStore.setProjectFilter("idle");
      return;
    }
    const projectId = boardQueryFromSearch(store.routeSearch()).project;
    projectFilterRetry();
    const projectsReadable = can("project.read");
    if (projectsReadable) void workNavigation.ensureProjects();
    const projectsAvailable = workNavigation.projectsAvailable();
    const projectsResolved = workNavigation.projectsResolved();
    const projectDetails = workNavigation.projectDetails();
    const projectsError = workNavigation.projectsError();
    const sessions = store.sessions();
    const actors = boardStore.actors();
    if (!projectId) {
      if (boardStore.projectPhase() !== "idle") boardStore.setProjectFilter("idle");
      return;
    }
    if (!projectsReadable) {
      boardStore.setProjectFilter("permission");
      return;
    }
    if (!projectsAvailable) {
      // No API: the read is still in flight (loading) or this transport cannot
      // list Projects at all (disabled).
      boardStore.setProjectFilter(projectsResolved ? "disabled" : "loading");
      return;
    }
    if (!projectsResolved) {
      // `available` is set as soon as the API exists; `resolved` only after
      // the list + detail request settles. A cold `?project=` must show the
      // loading face, never a generic error for a detail that is still coming.
      boardStore.setProjectFilter("loading");
      return;
    }
    const detail = projectDetails[projectId];
    if (!detail) {
      boardStore.setProjectFilter("error", [], projectsError ?? null);
      return;
    }
    const botIds = projectWorkBotIds(
      { members: detail.members, sessionIds: detail.sessionIds },
      sessions,
    );
    boardStore.setProjectFilter("ready", projectBoardActorIds(actors, botIds));
  });

  return <BoardSurface view={store.routeBoardView()} taskId={store.routeObjectId()} focusOnMount={props.focusOnMount} />;
}
