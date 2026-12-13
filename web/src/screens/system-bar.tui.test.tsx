// The system bar on a host without native window controls (the terminal
// target). The web band is 52px; TUI checks visibility and its plugin/drag area
// only, never pixel height, and never draws fake window buttons.
import { expect, open, test } from "nsh/test";

const openBar = () =>
  open("./system-bar.harness.tsx", {
    width: 1200,
    height: 400,
    platform: "macos",
  });

test("TUI: 系统栏保留插件/拖动区，不画窗口按钮", async () => {
  const app = await openBar();
  expect(app.shows("id:keel-system-bar")).toBe(true);
  expect(app.shows("id:books-top")).toBe(true);
  expect(app.shows("id:system-bar-brand")).toBe(true);
  expect(app.shows("id:system-bar-window-controls")).toBe(false);
  expect(app.layout("id:keel-system-bar")).not.toBeNull();
});
