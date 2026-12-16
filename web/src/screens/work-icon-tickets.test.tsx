// Issue #329: a live stored icon needs an async `file:<id>` ticket, so a row
// that mounts first with the fallback can receive one late image render and
// lose a press in that window. The list resolves the tickets before a row is
// interactive; these cases pin that order, the first-frame source, and one mint
// per file id across sibling icons.
//
// nsh 0.10.0 fixed the `nsh-testing` wasm defect that blocked the web test
// target in 0.9.0 (`web/README.md`), but this case stays on the TUI host: that
// host reports platform.idiom "terminal" and draws no image bytes, so the
// harness flips the product's test seam to mount the desktop <Image> path. The
// browser paint of the image itself stays uncovered here.
import { expect, open, test } from "nsh/test";

const openList = (defer: boolean) =>
  open("./work-icon-tickets.harness.tsx", {
    width: 1200,
    platform: "macos",
    host: { params: defer ? { defer: "1" } : {} },
  });

const audiencesOf = (app: { texts(): string[] }): string[] => {
  const line = app.texts().find((text) => text.startsWith("audiences="));
  if (!line) throw new Error("ticket audiences are not on screen");
  return JSON.parse(line.slice("audiences=".length)) as string[];
};

const selectedOf = (app: { texts(): string[] }): string => {
  const line = app.texts().find((text) => text.startsWith("selected="));
  if (!line) throw new Error("selected session is not on screen");
  return line.slice("selected=".length);
};

async function waitUntil(predicate: () => boolean, what: string, timeoutMs = 5000): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (predicate()) return;
    await new Promise((resolve) => setTimeout(resolve, 25));
  }
  throw new Error(`timed out waiting for ${what}`);
}

test("TUI: live icon tickets settle without hiding or replacing the work rows", async () => {
  const app = await openList(true);
  await app.waitFor("id:ticket-audiences");
  // The list starts the prefetch while the rows are already mounted.
  await waitUntil(() => audiencesOf(app).length === 2, "both live file tickets to be requested");
  expect(app.shows("id:session-row-s-icon-a")).toBe(true);
  expect(app.shows("id:work-navigation-loading")).toBe(false);
  // The row takes a press while its icon is still on the fallback.
  expect(app.shows("id:project-logo-fallback")).toBe(true);
  await app.press("id:session-row-s-icon-a");
  await app.waitFor("text:selected=s-icon-a");

  // Releasing the tickets swaps in the image without a list skeleton or a
  // replaced row; the pressed row stays selected.
  await app.host.send("tickets:release");
  await app.waitFor("id:bot-stored-avatar");
  expect(app.shows("id:project-stored-logo")).toBe(true);
  expect(app.shows("id:project-logo-fallback")).toBe(false);
  expect(selectedOf(app)).toBe("s-icon-a");
  await app.press("id:session-row-s-icon-b");
  await app.waitFor("text:selected=s-icon-b");
});

test("TUI: sibling rows with one stored icon share one ticket mint", async () => {
  const app = await openList(false);
  await app.waitFor("id:session-row-s-icon-a");
  await app.waitFor("id:session-row-s-icon-b");
  expect(app.shows("id:project-stored-logo")).toBe(true);
  const audiences = audiencesOf(app);
  // Sixteen rows carry the same Bot avatar and project mark: two file ids.
  expect(audiences).toHaveLength(2);
  expect(audiences.filter((audience) => audience === "file:file-bot-shared")).toHaveLength(1);
  expect(audiences.filter((audience) => audience === "file:file-project-shared")).toHaveLength(1);

  // Both rows remain openable when their icons mount on the first frame.
  await app.press("id:session-row-s-icon-a");
  await app.waitFor("text:selected=s-icon-a");
  await app.press("id:session-row-s-icon-b");
  await app.waitFor("text:selected=s-icon-b");
});

test("TUI: a hanging ticket never blocks or replaces the work list", async () => {
  // The ticket answer is held forever; the list must still open and stay
  // interactive. Session updates keep rerunning the prefetch effect, which only
  // touches the plain unavailable set and the ticket cache, never the rows.
  const app = await openList(true);
  await app.waitFor("id:ticket-audiences");
  await waitUntil(() => audiencesOf(app).length === 2, "the ticket prefetch to start");
  expect(app.shows("id:session-row-s-icon-a")).toBe(true);
  expect(app.shows("id:work-navigation-loading")).toBe(false);
  await app.press("id:session-row-s-icon-a");
  await app.waitFor("text:selected=s-icon-a");

  // Scroll, activate another row, then let live updates land: rows stay mounted
  // and the scroll offset plus the activated row survive.
  await app.scroll("id:work-navigation-scroll", 260);
  const target = "id:session-row-s-icon-c05";
  const before = app.layout(target);
  expect(before).not.toBeNull();
  await app.press(target);
  await app.waitFor("text:selected=s-icon-c05");
  for (let index = 0; index < 3; index += 1) {
    await app.host.send("session:tick");
    await new Promise((resolve) => setTimeout(resolve, 120));
  }
  const after = app.layout(target);
  expect(after).not.toBeNull();
  expect(after!.y).toBe(before!.y);
  expect(app.shows("id:work-navigation-loading")).toBe(false);
  expect(selectedOf(app)).toBe("s-icon-c05");
});
