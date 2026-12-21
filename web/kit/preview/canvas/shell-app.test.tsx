// S2-D #528: `?mode=shell` is the separate preview-only ShellCanvasApp entry
// (web/kit/preview/canvas/shell/App.tsx → ShellCanvasApp → ShellPreview). It is
// not re-skinned and never claims the sg AppShell; this pins that boundary.
import { expect, open, test } from "nsh/test";

test("TUI: ?mode=shell stays the preview-only ShellPreview, never an sg or product shell", async () => {
  const app = await open("./shell/App.tsx", { width: 1440, height: 900 });
  await app.waitFor("id:shell-app-root");
  expect(app.shows("id:shell-preview")).toBe(true);
  expect(app.shows("id:sg-shell")).toBe(false);
  expect(app.shows("id:native-shell")).toBe(false);
});
