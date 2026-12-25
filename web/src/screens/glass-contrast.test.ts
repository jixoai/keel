// The native renderer samples the window material for a backdrop blur, which
// washes glass surfaces toward light grey; the web keeps the blur. The gate is
// a pure function so the split is testable under any `nsh test` target.
import { expect, test } from "nsh/test";
import { GLASS_BLUR, glassBlurFor } from "../ui/kit";

test("native glass surfaces do not ask for a backdrop blur", () => {
  expect(glassBlurFor("macos") ?? null).toBe(null);
  expect(glassBlurFor("windows") ?? null).toBe(null);
  expect(glassBlurFor("ios") ?? null).toBe(null);
});

test("the web keeps the glass backdrop blur", () => {
  expect(glassBlurFor("web")).toBe(GLASS_BLUR);
  expect(glassBlurFor("web", "blur(4px)")).toBe("blur(4px)");
});
