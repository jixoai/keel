// TUI gate · the Plugins inventory's 403 recovery (issue #312).
//
// The permission face already existed; what was untested is the control that
// leaves it: 「重新读取」 must run the real `loadPlugins()` read and land the
// inventory, not merely redraw the same face.
import { expect, open, test } from "nsh/test";

test("TUI: 插件 403 的「重新读取」真的重读并渲染清单", async () => {
  const app = await open("./plugins-403.harness.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] } });
  await app.waitFor("id:plugins-page", { timeout: 30_000 });
  // `plugins-no-permission` is shared by the install/create faces too, so the
  // read-refusal copy is the specific selector for this scenario.
  await app.waitFor("text:/没有权限读取插件/", { timeout: 30_000 });
  const probesBefore = app.texts().find((text) => text.startsWith("probes="));
  await app.host.send("plugins-harness:serve-inventory");
  await app.wait(120);
  expect(app.shows("id:plugin-demo.plugin")).toBe(false);

  await app.press("label:重新读取插件清单");
  await app.waitFor("id:plugin-demo.plugin", { timeout: 10_000 });
  expect(app.texts().join("\n")).not.toContain("没有权限读取插件");
  // The press performed exactly one more real read (no trickle from a timer).
  const probesAfter = app.texts().find((text) => text.startsWith("probes="));
  expect(probesBefore).toBe("probes=1");
  expect(probesAfter).toBe("probes=2");
}, 120_000);
test("TUI: plugins English — permission, reload and inventory labels are English", async () => {
  const app = await open("./plugins-403.harness.tsx", {
    locale: "en",
    localeSettings: { languages: ["en"] },
  });
  await app.waitFor("id:plugins-page", { timeout: 30_000 });
  await app.waitFor("text:/No permission to read plugins/", { timeout: 30_000 });
  const page = app.texts().join("\n");
  expect(page).toContain("Plugins");
  expect(page).toContain("Installed plugins");
  expect(page).toContain("Reload");
  expect(page).not.toContain("没有权限");
  await app.host.send("plugins-harness:serve-inventory");
  await app.wait(120);
  await app.press("label:Reload the plugin inventory");
  await app.waitFor("id:plugin-demo.plugin", { timeout: 10_000 });
  expect(app.texts().join("\n")).not.toContain("No permission to read plugins");
}, 120_000);
