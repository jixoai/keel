// Issue #329: a live stored icon needs an async `file:<id>` ticket, so a row
// that mounts first with the fallback can receive one late image render and
// lose a press in that window. The list resolves the tickets before a row is
// interactive; these cases pin that order, the first-frame source, and one mint
// per file id across sibling icons.
//
// The web test target is blocked by the documented `nsh-testing` 0.9.0 wasm
// defect (`web/README.md`), so this runs on the TUI host. That host reports
// platform.idiom "terminal" and draws no image bytes, so the harness flips the
// product's test seam to mount the desktop <Image> path. The browser paint of
// the image itself stays uncovered here.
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

test("TUI: live icon tickets are minted before a work row becomes interactive", async () => {
  const app = await openList(true);
  await app.waitFor("id:ticket-audiences");
  // The list starts the prefetch while it is still showing its loading state.
  await waitUntil(() => audiencesOf(app).length === 2, "both live file tickets to be requested");
  expect([...new Set(audiencesOf(app))].sort()).toEqual(["file:file-bot-shared", "file:file-project-shared"]);
  expect(app.shows("id:session-row-s-icon-a")).toBe(false);
  expect(app.shows("id:session-row-s-icon-b")).toBe(false);
  // No row exists to take the press during the window, so no press can be lost
  // by an image that mounts later.
  await expect(app.press("id:session-row-s-icon-a")).rejects.toMatchObject({ code: "ERR_NSH_TEST_NOT_FOUND" });

  await app.host.send("tickets:release");
  await app.waitFor("id:session-row-s-icon-a");
  await app.waitFor("id:session-row-s-icon-b");
  // The row's first frame already carries the ticketed image, not the fallback.
  expect(app.shows("id:bot-stored-avatar")).toBe(true);
  expect(app.shows("id:project-stored-logo")).toBe(true);
  expect(app.shows("id:project-logo-fallback")).toBe(false);
  // The first press after the row appears opens it.
  await app.press("id:session-row-s-icon-a");
  await app.waitFor("text:selected=s-icon-a");
  expect(selectedOf(app)).toBe("s-icon-a");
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

test("TUI: a hanging ticket cannot extend the work-list gate past its deadline", async () => {
  // The ticket answer is held forever. Every 500 ms a normal session update
  // reruns the list's ticket effect; the deadline must stay absolute instead of
  // being re-armed by each rerun.
  const app = await openList(true);
  await app.waitFor("id:ticket-audiences");
  await waitUntil(() => audiencesOf(app).length === 2, "the ticket prefetch to start");
  const started = Date.now();
  let openedAfter = 0;
  while (Date.now() - started < 6000) {
    await app.host.send("session:tick");
    if (app.shows("id:session-row-s-icon-a")) {
      openedAfter = Date.now() - started;
      break;
    }
    await new Promise((resolve) => setTimeout(resolve, 500));
  }
  expect(openedAfter).toBeGreaterThanOrEqual(1500);
  expect(openedAfter).toBeLessThan(4800);
  expect(app.shows("id:work-navigation-loading")).toBe(false);

  // After the deadline the rows stay mounted across later live updates, so the
  // scroll offset and the activated row survive instead of the list unmounting
  // into the skeleton on every refresh.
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
