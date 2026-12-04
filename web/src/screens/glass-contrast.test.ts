// The native renderer samples the window material for a backdrop blur, which
// washes glass surfaces toward light grey; the web keeps the blur. These
// headless cases pin the platform split without needing a display.
import { expect, open, test } from "nsh/test";

test("native glass surfaces do not ask for a backdrop blur", async () => {
  const app = await open("./glass-probe.harness.tsx", { platform: "macos" });
  await app.waitFor("id:glass-probe");
  expect(app.texts()).toContain("macos");
  expect(app.texts()).toContain("none");
});

test("the web keeps the glass backdrop blur", async () => {
  const app = await open("./glass-probe.harness.tsx", { platform: "web" });
  await app.waitFor("id:glass-probe");
  expect(app.texts()).toContain("web");
  expect(app.texts()).toContain("blur(26px) saturate(180%)");
});
