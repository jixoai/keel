// TUI gate for Settings → 关于: the version and build label are build facts,
// not placeholders.
//
// The product version is the bundle's own `appInfo().version` (`web/nsh.json`);
// the build label is the nsh toolchain version the packaging step injects
// (`scripts/inject-web-version.mjs`). The TUI host has no index.html, so this
// test supplies the injected toolchain fact through the fixture launch
// parameters (`NSH` below mirrors the pinned nsh toolchain, not the host's
// runtime `nsh --version`). It pins:
//   ① the version row is the packaged build version, never 0.1.0;
//   ② the build badge renders the injected nsh toolchain value, never "nightly";
//   ③ the badge draws at its content width (the P1-5 stretched-pill bug), at
//      both the 1280 desktop and the 390 single column.
import { expect, open, test } from "nsh/test";
import { bundleVersion } from "../data/build-info";

const VERSION = bundleVersion();
// Pinned nsh toolchain (`web/nsh.lock`, CI/release `setup-nsh`); this is the
// fixture value standing in for the packaged page's injected build fact.
const NSH = "0.10.1";

const openAbout = async (width: number, injectNsh = true) => {
  const app = await open("../../App.tsx", {
    width,
    // The TUI host has no index.html, so the packaged page's injected
    // toolchain version rides the development launch (the fixture transport).
    host: { params: { fixture: true, ...(injectNsh ? { build: { nsh: NSH } } : {}) } },
  });
  // A phone's settings door is the 更多 sheet's overflow entry (issue #381).
  if (width <= 767) {
    if (app.shows("id:books-tab-settings")) {
      await app.press("id:books-tab-settings");
    } else {
      await app.press("id:books-more");
      await app.waitFor("id:books-mobile-settings");
      await app.press("id:books-mobile-settings");
    }
  } else {
    await app.press("id:books-settings");
  }
  await app.waitFor("id:settings-page");
  if (app.shows("id:settings-back-section")) await app.press("id:settings-back-section");
  await app.press("id:settings-group-deployment");
  await app.press("id:settings-section-about");
  await app.waitFor("id:settings-about");
  return app;
};

test("TUI: 关于——版本是打包时的 appInfo 版本，构建徽标是实际 nsh 版本", async () => {
  expect(VERSION).not.toBe("");
  const app = await openAbout(1280);
  const texts = app.texts();
  // The version row's own value, not a number from elsewhere on the page.
  const versionLabel = texts.indexOf("版本");
  expect(versionLabel).toBeGreaterThanOrEqual(0);
  expect(texts.slice(versionLabel, versionLabel + 3)).toContain(VERSION);
  expect(texts).toContain(`NSH ${NSH}`);
  expect(texts.join("\n")).not.toContain("0.1.0");
  expect(texts.join("\n")).not.toContain("nightly");
});

test("TUI: 关于——未注入构建标签时明说，版本仍来自 appInfo", async () => {
  const app = await openAbout(1280, false);
  const texts = app.texts();
  const versionLabel = texts.indexOf("版本");
  expect(versionLabel).toBeGreaterThanOrEqual(0);
  expect(texts.slice(versionLabel, versionLabel + 3)).toContain(VERSION);
  expect(texts).toContain("构建信息未注入");
  expect(texts.join("\n")).not.toContain("nightly");
  expect(texts.join("\n")).not.toContain("0.1.0");
});

test("TUI: 关于——构建徽标按内容宽绘制（1280/390 都 < 200px）", async () => {
  for (const width of [1280, 390]) {
    const app = await openAbout(width);
    const badge = app.layout("id:settings-about-build");
    expect(badge).not.toBeNull();
    expect(badge?.width ?? Number.POSITIVE_INFINITY).toBeLessThan(200);
  }
});
