// Fixture windowed protocol (jixoai/keel#681): the fixture source serves the
// same turn-aligned range pages as GET /events/range, so the web/TUI stress
// session loads its first 100 turns (401..500 of 500) on first paint.
import { expect, test } from "nsh/test";
import { createCoreEngine } from "./core";
import { FixtureClient } from "./fixture";

const fixtureWithStress = () => new FixtureClient(undefined, false, false, 1000) as unknown as {
  source(id: string): import("./contract").EventSource;
};

test("fixture range: initial page is the newest 100 turns of the 500-turn stress session", async () => {
  const client = fixtureWithStress();
  const source = client.source("stress-1000");
  const paged = source as unknown as {
    range(req: { turns?: number; before?: number; after?: number }): Promise<{
      events: Array<{ seq: number; kind: string; payload: unknown }>;
      hasOlder: boolean;
      hasNewer: boolean;
      firstOrdinal?: number;
      nextBeforeSeq: number;
    }>;
  };
  expect(typeof paged.range).toBe("function");
  const page = await paged.range({ turns: 100 });
  const users = page.events.filter((event) => event.kind === "user.message");
  expect(users).toHaveLength(100);
  const firstPayload = users[0]!.payload as { text?: string };
  const lastPayload = users[99]!.payload as { text?: string };
  expect(firstPayload.text?.startsWith("压测消息 401：")).toBe(true);
  expect(lastPayload.text?.startsWith("压测消息 500：")).toBe(true);
  expect(page.hasOlder).toBe(true);
  expect(page.hasNewer).toBe(false);
  expect(page.firstOrdinal).toBe(401);

  const older = await paged.range({ before: page.nextBeforeSeq, turns: 100 });
  const olderUsers = older.events.filter((event) => event.kind === "user.message");
  expect(olderUsers).toHaveLength(100);
  const olderFirst = (olderUsers[0]!.payload as { text?: string }).text ?? "";
  expect(olderFirst.startsWith("压测消息 301：")).toBe(true);
  expect(older.hasOlder).toBe(true);
  expect(older.hasNewer).toBe(true);
});

test("fixture windowed attach loads one 100-turn page; loadOlder reaches older turns", async () => {
  const client = fixtureWithStress();
  const source = client.source("stress-1000");
  const engine = createCoreEngine("stress-1000");
  const detach = await engine.attach(source, false);
  const view = engine.view();
  expect(view.turns).toHaveLength(100);
  expect(view.turns[0]!.visibleInputs[0]!.text.startsWith("压测消息 401：")).toBe(true);
  expect(view.turns[99]!.visibleInputs[0]!.text.startsWith("压测消息 500：")).toBe(true);
  const state = engine.windowState();
  expect(state.hasOlder).toBe(true);
  expect(state.hasNewer).toBe(false);
  // One older page (300..399) prepends; the sliding window stays capped at
  // 300 turns (the oldest page + the initial page).
  const older = await engine.loadOlder();
  expect(older.loadedTurns).toBe(100);
  const after = engine.view();
  expect(after.turns).toHaveLength(200);
  expect(after.turns[0]!.visibleInputs[0]!.text.startsWith("压测消息 301：")).toBe(true);
  detach();
  engine.detach();
});
