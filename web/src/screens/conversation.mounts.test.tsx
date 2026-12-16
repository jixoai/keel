// Issue #303: the full App shell's first frame for a 1,000-message session.
//
// The regressed build re-patched the session index (and the header's derived
// texts) once per historical message while the snapshot hydrated: opening the
// session mounted 142,783 items (13–20s locally, 36.9s on CI) though the
// native transcript list itself only ever holds a window of rows.
//
// The budget here is a count, not a clock: `app.workCounts()` reports the work
// the app's own code decided (ops, commits, mount items, layout and text
// measurements), the same on every machine and run. The TUI suite carries the
// same 1,000-message scenario with a window count and a CI wall-clock budget;
// `workCounts()` is headless-only in nsh 0.10.0, so this file's count assertions
// self-skip under `--target tui` (the same honest-skip pattern as the web-only
// cases) and the step still proves the transcript is interactive.
import { expect, open, test } from "nsh/test";

const FOOTER = "id:conversation-list >> text:/压测消息 500/";

test("mounts: full shell opens the 1,000-message session with a bounded item count", async () => {
  const app = await open("../../App.tsx", {
    width: 1200,
    host: { params: { fixture: true, stress: 1000 } },
  });
  await app.waitFor("id:work-mode-sessions", { timeout: 30_000 });
  await app.press("id:work-mode-sessions");
  await app.waitFor("id:session-list", { timeout: 30_000 });
  await app.waitFor("id:session-row-stress-1000", { timeout: 30_000 });

  let before;
  try {
    before = app.workCounts();
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") {
      // A target host (the CI suite runs --target tui): the count cannot be
      // read there. The same opening is still exercised below, and the TUI
      // file owns the window count and its own budget.
      await app.press("id:session-row-stress-1000", { position: { x: 20, y: 16 } });
      await app.waitFor("id:conversation-list", { timeout: 30_000 });
      await app.waitFor(FOOTER, { timeout: 30_000 });
      return;
    }
    throw error;
  }

  const started = Date.now();
  await app.press("id:session-row-stress-1000", { position: { x: 20, y: 16 } });
  await app.waitFor("id:conversation-list", { timeout: 30_000 });
  await app.waitFor(FOOTER, { timeout: 30_000 });
  const elapsed = Date.now() - started;
  const after = app.workCounts();
  const opened = {
    commits: after.commits - before.commits,
    mountItems: after.mountItems - before.mountItems,
    textMeasures: after.textMeasures - before.textMeasures,
  };
  console.log(`#303 opening work: ${JSON.stringify({ ...opened, elapsed })}`);

  // Counts, not a clock. The fixed opening is ~6k items / ~16 commits / ~70
  // measures; the regressed one forwarded every historical message through the
  // store (500 run-finished patches), re-rendering the session index and the
  // header's derived texts per message (~50k items in the TUI trace, and the
  // headless engine's 200k-node guard here). The ceilings leave ~2x headroom
  // for legitimate rendering changes while a per-message first frame cannot
  // pass.
  expect(opened.mountItems).toBeLessThanOrEqual(12_000);
  expect(opened.commits).toBeLessThanOrEqual(200);
  expect(opened.textMeasures).toBeLessThanOrEqual(800);

  // The 1,000-message scenario stays: the tail is rendered, and the mounted
  // transcript is a window around the viewport (the session-list row repeats
  // the same tail text, so it is excluded).
  const stressRows = app
    .texts()
    .filter((text) => /^压测消息 \d+：/.test(text) && !text.startsWith("压测消息 500"));
  expect(stressRows.length).toBeGreaterThan(0);
  expect(stressRows.length).toBeLessThanOrEqual(64);

  // Evidence only; the count assertions above are the gate.
  expect(elapsed).toBeLessThan(15_000);
}, 60_000);
