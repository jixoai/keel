// The Keel app's explicit board runtime and the query/navigation mapping the
// shared surface uses — change keel-embeddable-board-view, slice B2.
//
// Pins the app's side of the runtime seam: navigation intents map to the app
// route store, `queryChange` writes the URL only when the serialized search
// differs, no-runtime readers keep the same app defaults, and an embed runtime
// maps the same calls to pure notifications with no route write. The
// data-layer `setActiveChannel` case (board.test.ts) proves the store no longer
// writes the address itself; its URL write is this runtime's `queryChange`.
import { afterEach, beforeEach, expect, test } from "nsh/test";
import { windowSize } from "nsh";
import {
  boardSearchOf,
  boardStore,
  defaultBoardQuery,
  type BoardQuery,
} from "../../data/board";
import { store } from "../../data/store";
import {
  BOARD_VIEW_TWO_PANE_MIN_PX,
  boardViewBack,
  boardViewChannel,
  boardViewNavigate,
  boardViewOpenTask,
  boardViewProjectFilter,
  boardViewQueryChange,
  boardViewReadOnly,
  boardViewResetMeasuredWidth,
  setBoardViewRuntime,
  boardViewWorkspace,
  createBoardViewRuntime,
} from "../../embed/board-runtime";
import type { BoardViewNavigationIntent } from "../../embed/board-contract";
import {
  appBoardViewNavigate,
  appBoardViewQueryChange,
  createAppBoardViewRuntime,
} from "./runtime";
import { applyBoardQuery } from "./queue";
import {
  boardQueryNotice,
  resetBoardUi,
  setBoardQueryNotice,
} from "./state";

const resetRoute = () => {
  store.skipBootForTest();
  store.openChapter("workspace");
};

beforeEach(() => {
  boardViewResetMeasuredWidth();
  setBoardViewRuntime(null);
  boardStore.reset();
  resetBoardUi();
  resetRoute();
});

afterEach(() => {
  boardViewResetMeasuredWidth();
  setBoardViewRuntime(null);
  boardStore.reset();
  resetBoardUi();
  store.setBoardSearch("");
});

test("app runtime: presentation defaults keep the app's full chrome", () => {
  const runtime = createAppBoardViewRuntime();
  expect(runtime.readOnly()).toBe(false);
  for (const key of ["header", "filters", "newTask", "channelAdmin", "sync", "automation"] as const) {
    expect(runtime.visibility(key)).toBe(true);
  }
  expect(runtime.slot("header")).toBeUndefined();
  expect(runtime.slot("footer")).toBeUndefined();
  expect(runtime.slot("empty")).toBeUndefined();
  expect(runtime.density()).toBe("comfortable");
  expect(runtime.layout()).toBe("auto");
  expect(runtime.channel()).toBe("");
  expect(runtime.projectFilter()).toBe(true);
  expect(runtime.measuresView()).toBe(false);
  expect(runtime.compact()).toBe(false);
  // Window geometry keeps the pre-embedding thresholds: 767 / 1180.
  const win = windowSize().width;
  expect(runtime.width()).toBe(win);
  expect(runtime.mobile()).toBe(win <= 767);
  expect(runtime.twoPane()).toBe(win >= BOARD_VIEW_TWO_PANE_MIN_PX);
});

test("app runtime maps every navigation intent to the app route store", () => {
  const runtime = createAppBoardViewRuntime();
  setBoardViewRuntime(runtime);

  boardViewNavigate({ kind: "task", taskId: "809" });
  expect(store.route()).toBe("board");
  expect(store.routeObjectId()).toBe("809");
  boardViewNavigate({ kind: "back" });
  expect(store.route()).toBe("board");
  expect(store.routeObjectId()).toBe(null);

  boardViewNavigate({ kind: "view", view: "sync" });
  expect(store.routeBoardView()).toBe("sync");
  expect(store.routeSearch()).toBe("");
  boardViewNavigate({ kind: "view", view: "automation" });
  expect(store.routeBoardView()).toBe("automation");

  boardViewNavigate({ kind: "workspace" });
  expect(store.route()).toBe("workspace");

  // The queue and queue-view intents carry the current serialized search.
  boardStore.query.set({ ...defaultBoardQuery(), state: "all", channel: "work" });
  boardViewNavigate({ kind: "queue" });
  expect(store.route()).toBe("board");
  expect(store.routeBoardView()).toBe("queue");
  expect(store.routeSearch()).toBe("state=all&channel=work");
  boardViewNavigate({ kind: "view", view: "queue" });
  expect(store.routeSearch()).toBe("state=all&channel=work");
  boardViewNavigate({ kind: "view", view: "sync" });
  expect(store.routeSearch()).toBe("");

  // The runtime readers delegate through the same slot.
  expect(runtime.view()).toBe(store.routeBoardView());
  expect(boardViewOpenTask("42")).toBeUndefined();
  expect(store.routeObjectId()).toBe("42");
  boardViewBack();
  expect(store.routeObjectId()).toBe(null);
  boardViewWorkspace();
  expect(store.route()).toBe("workspace");
});

test("app runtime queryChange writes the URL only when the serialized search differs", () => {
  const runtime = createAppBoardViewRuntime();
  setBoardViewRuntime(runtime);
  expect(store.routeSearch()).toBe("");
  const original = store.setBoardSearch;
  const writes: string[] = [];
  store.setBoardSearch = (search: string) => {
    writes.push(search);
    original.call(store, search);
  };
  try {
    boardViewQueryChange("state=all");
    expect(writes).toEqual(["state=all"]);
    expect(store.routeSearch()).toBe("state=all");
    // The leading `?` is normalized and an unchanged search is a no-op.
    boardViewQueryChange("?state=all");
    expect(writes).toEqual(["state=all"]);
    boardViewQueryChange("state=all");
    expect(writes).toEqual(["state=all"]);
    boardViewQueryChange("state=open");
    expect(writes).toEqual(["state=all", "state=open"]);
    expect(store.routeSearch()).toBe("state=open");

    // A channel switch in state (no URL write from the data layer, slice B2)
    // lands in the address through the runtime's guarded notification.
    boardStore.query.set({ ...boardStore.query(), state: "all", channel: "work/production" });
    expect(store.routeSearch()).toBe("state=open");
    appBoardViewQueryChange(boardSearchOf(boardStore.query()));
    expect(store.routeSearch()).toBe("state=all&channel=work%2Fproduction");
  } finally {
    store.setBoardSearch = original;
  }
});

test("appBoardViewNavigate maps every intent (no-runtime default shares the mapping)", () => {
  const intents: BoardViewNavigationIntent[] = [
    { kind: "queue" },
    { kind: "workspace" },
  ];
  for (const intent of intents) {
    store.openChapter("workspace");
    appBoardViewNavigate(intent);
    expect(store.route()).toBe(intent.kind === "workspace" ? "workspace" : "board");
    expect(store.routeBoardView()).toBe("queue");
  }
  // A no-runtime reader falls back to the same intents.
  expect(boardViewProjectFilter()).toBe(true);
  expect(boardViewChannel()).toBe("");
  expect(boardViewReadOnly()).toBe(false);
  boardViewNavigate({ kind: "workspace" });
  expect(store.route()).toBe("workspace");
});

test("pinned channel: applyBoardQuery forces the pin through clear-all and reset", () => {
  const seen: BoardQuery[] = [];
  setBoardViewRuntime(createBoardViewRuntime({ channel: "tasks/777", onQueryChange: (query) => seen.push(query) }));
  boardStore.query.set({ ...defaultBoardQuery(), channel: "tasks/777", state: "open" });

  applyBoardQuery({ state: "all", labelKey: "bug", labelValue: "yes" });
  expect(boardStore.query().channel).toBe("tasks/777");
  expect(boardStore.query().state).toBe("all");

  // Filter clear-all and the sheet reset both carry `channel: ""`; the pin wins.
  applyBoardQuery({ channel: "", labelKey: "", labelValue: "", owner: "", for: "all", archived: false, project: "" });
  expect(boardStore.query().channel).toBe("tasks/777");

  // Clearing a project cannot appear in the embed either.
  applyBoardQuery({ project: "project-1" });
  expect(boardStore.query().project).toBe("");

  // Every change is delivered as a parsed query notification.
  expect(seen.length).toBeGreaterThan(0);
  expect(seen[seen.length - 1]?.channel).toBe("tasks/777");
});

test("resetBoardUi keeps the delivered query notice so an observation cannot rewrite a route-applied search", () => {
  // The Work→Board Project link regression (work-navigation.test.tsx): the
  // Board route effect calls `resetBoardUi()` on entering the route and then
  // applies the query parsed from the URL. Clearing the notice inside that
  // reset made BoardSurface's query observation fire for the unchanged query
  // and the app runtime rewrite the URL search without `project`. Only a new
  // mount (or a real query change) may move the notice.
  setBoardQueryNotice("state=all&project=project-1");
  resetBoardUi();
  expect(boardQueryNotice()).toBe("state=all&project=project-1");
});

test("embed runtime queryChange writes no route and no route search", () => {
  const seen: BoardQuery[] = [];
  setBoardViewRuntime(createBoardViewRuntime({ channel: "tasks/777", onQueryChange: (query) => seen.push(query) }));
  const routeBefore = store.route();
  const viewBefore = store.routeBoardView();
  const objectBefore = store.routeObjectId();
  const searchBefore = store.routeSearch();

  applyBoardQuery({ state: "all" });
  applyBoardQuery({ channel: "" });
  applyBoardQuery({ channel: "", labelKey: "", labelValue: "", owner: "", for: "all", archived: false, project: "" });
  expect(boardStore.query().channel).toBe("tasks/777");
  expect(seen.length).toBeGreaterThan(0);
  expect(store.route()).toBe(routeBefore);
  expect(store.routeBoardView()).toBe(viewBefore);
  expect(store.routeObjectId()).toBe(objectBefore);
  expect(store.routeSearch()).toBe(searchBefore);
});
