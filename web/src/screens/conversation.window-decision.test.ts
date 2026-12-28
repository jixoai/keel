// Sentinel trigger latch unit cases (jixoai/keel#681): in-viewport triggers,
// staying in view keeps triggering, leaving stops, re-entering triggers again.
import { expect, test } from "nsh/test";
import { applySentinelDecision, sentinelLoadDecision } from "./conversation";

test("sentinel decision: visible head triggers, leaving stops, re-entering triggers", () => {
  const window = { hasOlder: true, hasNewer: false };
  let latch = { head: false, tail: false };
  // Entering the viewport triggers head.
  let decision = sentinelLoadDecision(latch, { head: true, tail: false }, window);
  expect(decision.direction).toBe("head");
  latch = decision.latch;
  // Staying in the viewport keeps loading the next page (sentinel still visible).
  decision = sentinelLoadDecision(latch, { head: true, tail: false }, window);
  expect(decision.direction).toBe("head");
  latch = decision.latch;
  // Leaving the viewport stops.
  decision = sentinelLoadDecision(latch, { head: false, tail: false }, window);
  expect(decision.direction).toBeNull();
  latch = decision.latch;
  // Re-entering triggers again.
  decision = sentinelLoadDecision(latch, { head: true, tail: false }, window);
  expect(decision.direction).toBe("head");
});

test("sentinel decision: no trigger when no older/newer page exists", () => {
  const none = { hasOlder: false, hasNewer: false };
  expect(sentinelLoadDecision({ head: false, tail: false }, { head: true, tail: true }, none).direction).toBeNull();
  // Tail direction triggers only when hasNewer.
  expect(
    sentinelLoadDecision({ head: false, tail: false }, { head: false, tail: true }, { hasOlder: true, hasNewer: true }).direction,
  ).toBe("tail");
  expect(
    sentinelLoadDecision({ head: false, tail: false }, { head: false, tail: true }, { hasOlder: true, hasNewer: false }).direction,
  ).toBeNull();
});

test("applySentinelDecision invokes the loader only for the decided direction", () => {
  const loads: Array<"head" | "tail"> = [];
  const load = (direction: "head" | "tail") => loads.push(direction);
  // Visible head with no older page: no load runs and the latch stays off
  // (there is no page to reload while the sentinel row is gone).
  const latch1 = applySentinelDecision(
    { head: false, tail: false },
    { head: true, tail: false },
    { hasOlder: false, hasNewer: false },
    load,
  );
  expect(latch1).toEqual({ head: false, tail: false });
  expect(loads).toEqual([]);
  // Visible tail with hasNewer triggers the tail loader once per report.
  const latch2 = applySentinelDecision(
    latch1,
    { head: false, tail: true },
    { hasOlder: true, hasNewer: true },
    load,
  );
  expect(latch2).toEqual({ head: false, tail: true });
  expect(loads).toEqual(["tail"]);
  // Head visible with hasOlder triggers head even while tail is also visible;
  // the pure decision picks head first.
  applySentinelDecision(
    latch2,
    { head: true, tail: true },
    { hasOlder: true, hasNewer: true },
    load,
  );
  expect(loads).toEqual(["tail", "head"]);
});

test("sentinel decision: exhausted direction clears its latch", () => {
  // Head visible while exhausted: latch clears, tail still loads.
  const decision = sentinelLoadDecision(
    { head: true, tail: false },
    { head: true, tail: true },
    { hasOlder: false, hasNewer: true },
  );
  expect(decision.latch).toEqual({ head: false, tail: true });
  expect(decision.direction).toBe("tail");
  // After a load exhausts the head, the next report with the row gone has
  // no transition to reset (latch already cleared).
  expect(sentinelLoadDecision(decision.latch, { head: false, tail: true }, { hasOlder: false, hasNewer: true }).latch).toEqual({
    head: false,
    tail: true,
  });
});
