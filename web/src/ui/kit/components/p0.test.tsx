// P0 kit coverage (#441) — TUI gate for Toggle/ToggleGroup, Link and
// NavStack/NavPage/PageHeader extracted from shadcn-nsh v0.20.0.
import { expect, open, test } from "nsh/test";

test("TUI: Toggle standalone/controlled/group presses and disabled rejection", async () => {
  const app = await open("./harness-p0.tsx", { platform: "macos", reducedMotion: true });
  expect(app.texts()).toContain("standalone=0 controlled=false");
  expect(String(app.accessibility("id:toggle-bold")?.pressed)).toBe("false");
  await app.press("id:toggle-bold");
  await app.waitFor("text:standalone=1 controlled=false");
  expect(String(app.accessibility("id:toggle-bold")?.pressed)).toBe("true");

  await app.press("id:toggle-controlled");
  await app.waitFor("text:standalone=1 controlled=true");
  expect(String(app.accessibility("id:toggle-controlled")?.pressed)).toBe("true");

  await expect(app.press("id:toggle-disabled")).rejects.toMatchObject({ code: "ERR_NSH_TEST_DISABLED" });

  expect(app.texts()).toContain("group=bold");
  expect(String(app.accessibility("id:ug-bold")?.pressed)).toBe("true");
  expect(String(app.accessibility("id:ug-italic")?.pressed)).toBe("false");
  await app.press("label:组斜体");
  await app.waitFor("text:group=bold,italic");
  await app.press("label:组加粗");
  await app.waitFor("text:group=italic");
});

test("TUI: Link reports app open and press; disabled link rejects presses", async () => {
  const app = await open("./harness-p0.tsx", { platform: "macos", reducedMotion: true });
  expect(app.texts()).toContain("link=未打开 未按下");
  await app.press("label:文档");
  await app.waitFor("text:link=已打开 已按下");
  await expect(app.press("label:禁用链接")).rejects.toMatchObject({ code: "ERR_NSH_TEST_DISABLED" });
});

test("TUI: NavStack pushes, pops via header back, honors popOnBack and custom header slot", async () => {
  const app = await open("./harness-p0.tsx", { platform: "macos", reducedMotion: true });
  expect(app.texts()).toContain("routes=首页");
  expect(app.texts()).toContain("backs=0");
  expect(app.shows("id:nav-page-home >> label:返回")).toBe(false);

  await app.press("id:nav-push-detail");
  await app.waitFor("text:routes=首页,详情");
  expect(app.shows("id:nav-page-detail >> label:返回")).toBe(true);
  await app.press("id:nav-page-detail >> label:返回");
  await app.waitFor("text:routes=首页");
  await app.waitFor("text:backs=1");

  await app.press("id:nav-push-detail");
  await app.waitFor("text:routes=首页,详情");
  await app.press("id:nav-push-guard");
  await app.waitFor("text:routes=首页,详情,拦截");
  await app.press("id:nav-page-guard >> label:返回");
  await app.waitFor("text:backs=2");
  // popOnBack={false} reported the press but kept the page in place.
  expect(app.texts()).toContain("routes=首页,详情,拦截");
  await app.press("id:nav-pop-manual");
  await app.waitFor("text:routes=首页,详情");

  await app.press("id:nav-page-detail >> label:返回");
  await app.waitFor("text:routes=首页");
  await app.press("id:nav-push-custom");
  await app.waitFor("text:routes=首页,自定义");
  expect(app.shows("id:nav-page-custom >> text:自定义页头内容")).toBe(true);
  await app.press("label:自定义返回");
  await app.waitFor("text:routes=首页");
});
