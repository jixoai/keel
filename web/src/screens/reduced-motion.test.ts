// The session list's reorder animation is the one App-level layout animation;
// prefers-reduced-motion removes it instead of merely shortening it. The pure
// rule is pinned here; the effect calls the same function.
import { expect, test } from "nsh/test";
import { sessionListAnimation } from "./work-navigation";

test("reduced motion: the session list reorder has no animation", () => {
  expect(sessionListAnimation(true)).toBeNull();
});

test("normal motion: the session list reorder keeps its 220ms transition", () => {
  const animation = sessionListAnimation(false);
  expect(animation).not.toBeNull();
  expect(animation?.duration).toBe(220);
  expect(animation?.create.property).toBe("opacity");
  expect(animation?.update.type).toBe("easeInEaseOut");
});
