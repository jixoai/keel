// TUI gate · floating canvas page-surface audit for the provider surfaces
// (#602 slice 1, design §4).
//
// The three provider surface roots sit directly under the conversation page
// inside the floating card. They must not paint an opaque page background, or
// the card's `floatingSurface()` face and ambient light are hidden; the inner
// composer surfaces keep their own fills. Before this slice each root set
// `backgroundColor: color.background`, so these assertions are non-vacuous.
import { expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";

test("TUI: image/realtime/speech surface roots are transparent so the floating card face shows", async () => {
  setLocale("zh-CN");
  const app = await open("./roots.harness.tsx", { width: 1280, locale: "zh-CN", localeSettings: { languages: ["zh-CN"] } });
  await app.waitFor("id:image-surface", { timeout: 10_000 });
  await app.waitFor("id:speech-surface", { timeout: 10_000 });
  // The roots paint no page fill.
  expect(app.viewStyle("id:image-surface")?.backgroundColor ?? null).toBe(null);
  expect(app.viewStyle("id:realtime-surface")?.backgroundColor ?? null).toBe(null);
  expect(app.viewStyle("id:speech-surface")?.backgroundColor ?? null).toBe(null);
  // Inner controls keep their own surface (the composer pane is still filled).
  expect(app.viewStyle("id:image-composer")?.backgroundColor ?? null).not.toBe(null);
  expect(app.viewStyle("id:realtime-composer")?.backgroundColor ?? null).not.toBe(null);
  setLocale(null);
});
