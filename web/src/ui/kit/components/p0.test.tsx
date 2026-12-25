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
  await app.press("label:组斜体");
  await app.waitFor("text:group=italic");
  await app.press("label:组加粗");
  await app.waitFor("text:group=bold");
});

test("TUI: Link reports its press; disabled link rejects presses", async () => {
  const app = await open("./harness-p0.tsx", { platform: "macos", reducedMotion: true });
  expect(app.texts()).toContain("link=未按下");
  await app.press("label:文档");
  await app.waitFor("text:link=已按下");
  await expect(app.press("label:禁用链接")).rejects.toMatchObject({ code: "ERR_NSH_TEST_DISABLED" });
});

test("TUI: sg NavStack routes/onChange, explicit NavPage headers and PageHeader leading/back", async () => {
  const app = await open("./harness-p0.tsx", { platform: "macos", reducedMotion: true });
  expect(app.texts()).toContain("routes=首页");
  expect(app.texts()).toContain("headerBacks=0");
  expect(app.shows("id:nav-home-content")).toBe(true);
  // The root page builds its header explicitly and has no leading back control.
  expect(app.shows("id:nav-page-home-back")).toBe(false);
  expect(app.shows("id:nav-page-home >> text:首页")).toBe(true);

  await app.press("id:nav-external-push-detail");
  await app.waitFor("text:routes=首页,详情");
  await app.waitFor("text:onChange=首页,详情");
  expect(app.shows("id:nav-detail-content")).toBe(true);
  // The detail page's header carries the title and a leading back IconButton
  // whose press pops the native stack.
  expect(app.shows("id:nav-page-detail >> text:详情")).toBe(true);
  expect(app.shows("id:nav-page-detail-back")).toBe(true);

  await app.press("id:nav-external-push-guard");
  await app.waitFor("text:routes=首页,详情,拦截");
  expect(app.shows("id:nav-guard-content")).toBe(true);
  await app.press("id:nav-external-pop");
  await app.waitFor("text:routes=首页,详情");
  expect(app.shows("id:nav-detail-content")).toBe(true);

  await app.press("id:nav-external-push-custom");
  await app.waitFor("text:routes=首页,详情,自定义");
  expect(app.shows("id:nav-custom-content")).toBe(true);
  // Custom header actions/depth ride in the PageHeader leading/actions slots.
  expect(app.texts()).toContain("depth=3");
  expect(app.texts()).toContain("自定义页头");

  await app.press("id:nav-external-pop");
  await app.waitFor("text:routes=首页,详情");
  await app.press("id:nav-external-pop");
  await app.waitFor("text:routes=首页");

  // sg PageHeader: title is a role=header level 1 named by its text, the
  // eyebrow/description render, and the caller's leading back button works.
  const title = app.accessibility("id:standalone-header-title");
  expect(title?.role).toBe("header");
  expect(app.texts()).toContain("独立页头");
  expect(app.shows("id:standalone-header-title")).toBe(true);
  expect(app.texts()).toContain("sg PageHeader：标题/说明/eyebrow/leading/actions");
  expect(app.texts()).toContain("概览");
  await app.press("id:standalone-header-back");
  await app.waitFor("text:headerBacks=1");
});
