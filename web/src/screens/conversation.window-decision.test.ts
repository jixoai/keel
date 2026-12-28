// Sentinel trigger latch unit cases (jixoai/keel#681): in-viewport triggers,
// staying in view keeps triggering, leaving stops, re-entering triggers again.
import { expect, test } from "nsh/test";
import { sentinelLoadDecision } from "./conversation";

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
