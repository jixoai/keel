// State-seam tests for the misc lane (#717): palette query single-owner
// clear-on-open/close, keyed plugin tickets, per-target sandbox grant faces,
// and per-mount workspace width inputs. These modules import nsh (runtime
// cells), so the file runs on the TUI target.
import { expect, test } from "nsh/test";
import { closePalette, openPalette, paletteOpen, paletteQuery } from "./palette-state";
import { openId, pageProbe, pluginPageFace, pluginTicketOf, pluginViewState, setOpenId, setPageProbe, setOpenPluginHasRoute, setPluginTicket, setWebviewError } from "./plugins-state";
import { botGrantFaceFor, botGrantState, projectGrantFaceFor, projectGrantState, sessionGrantFaceFor, sessionGrantState, type BotGrantState, type ProjectGrantState, type SessionGrantState } from "./sandbox-grants-state";
import { createWorkspaceWidthsInputs } from "../workspace-nav/widths-state";

test("palette-state: open clears the query, onQueryChange writes the one cell, close clears and reopen starts empty", () => {
  expect(paletteOpen()).toBe(false);
  paletteQuery.set("发布");
  openPalette();
  expect(paletteOpen()).toBe(true);
  expect(paletteQuery()).toBe("");
  paletteQuery.set("发布准备");
  expect(paletteQuery()).toBe("发布准备");
  closePalette();
  expect(paletteOpen()).toBe(false);
  expect(paletteQuery()).toBe("");
  // reopen after a typed query: the visible query is cleared by openPalette
  openPalette();
  paletteQuery.set("stale");
  closePalette();
  openPalette();
  expect(paletteQuery()).toBe("");
  closePalette();
});

test("plugins-state: ticket is keyed per plugin; the page face follows the open id and host facts", () => {
  setOpenId("plugin-a");
  setOpenPluginHasRoute(false);
  setPageProbe({ state: "checking", detail: "" });
  setWebviewError(null);
  // On the terminal host (this test target) the hosted page is not served:
  // the face is the native surface and the page body has no face.
  expect(pluginViewState()).toBe("native");
  expect(pluginPageFace()).toBe("none");
  // A native in-app route wins over the page faces.
  setOpenPluginHasRoute(true);
  expect(pluginViewState()).toBe("route");
  expect(pluginPageFace()).toBe("none");
  setOpenPluginHasRoute(false);

  setPluginTicket("plugin-a", "ticket-a");
  setPluginTicket("plugin-b", "ticket-b");
  expect(pluginTicketOf("plugin-a")).toBe("ticket-a");
  expect(pluginTicketOf("plugin-b")).toBe("ticket-b");
  // Distinct plugins never share a ticket (opening B never shows A's).
  expect(pluginTicketOf("plugin-b") === pluginTicketOf("plugin-a")).toBe(false);
  setOpenId(null);
  expect(pluginViewState()).toBe("inventory");
  expect(pluginPageFace()).toBe("none");
});

test("sandbox-grants-state: faces gate on the current target (no stale other-target face)", () => {
  const project: ProjectGrantState = { projectId: "p1", loading: false, rows: [], candidates: [], notice: "error", candidatesReadable: true, pick: "", access: "read", busy: false, actionError: null };
  projectGrantState.set(project);
  expect(projectGrantFaceFor("p1")).toBe("error");
  expect(projectGrantFaceFor("p2")).toBeNull();
  projectGrantState.set(null);

  const bot: BotGrantState = { botId: "b1", loading: false, rows: [], candidates: [], notice: null, pick: "", access: "read", busy: false, actionError: null };
  botGrantState.set(bot);
  expect(botGrantFaceFor("b1")).toBe("empty");
  expect(botGrantFaceFor("b2")).toBeNull();
  botGrantState.set(null);

  const session: SessionGrantState = { sessionId: "s1", botId: "b1", loading: true, rows: [], candidates: [], notice: null, pick: "", busy: false, actionError: null };
  sessionGrantState.set(session);
  expect(sessionGrantFaceFor("s1")).toBe("loading");
  expect(sessionGrantFaceFor("s2")).toBeNull();
  sessionGrantState.set(null);
});

test("workspace widths: a fresh mount starts unmeasured; the face derives unmeasured/measuring/restored", () => {
  const first = createWorkspaceWidthsInputs();
  expect(first.face()).toBe("unmeasured");
  first.shellWidthPx.set(900);
  expect(first.face()).toBe("measuring");
  first.sidePaneWidthRestored.set(true);
  expect(first.face()).toBe("restored");
  // A second mount (route switch back) is fresh: never inherits the first
  // mount's stale widths/restore flag.
  const second = createWorkspaceWidthsInputs();
  expect(second.face()).toBe("unmeasured");
  expect(second.shellWidthPx()).toBe(0);
  expect(second.sidePaneWidthRestored()).toBe(false);
  expect(second.face()).toBe("unmeasured");
});
