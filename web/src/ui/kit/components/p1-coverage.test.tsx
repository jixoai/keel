// P1 kit coverage (#433) — TUI gate for NumberInput, PasswordInput and Status
// extracted from shadcn-nsh v0.20.0. The tests drive the native spin button,
// the native text field and the real eye toggle; Status is read through the
// accessibility tree and the rendered texts.
import { expect, open, test } from "nsh/test";

test("TUI: NumberInput types, steps within min/max and keeps the framed pair layout", async () => {
  const app = await open("./harness-p1-coverage.tsx", { platform: "macos", reducedMotion: true });
  expect(app.texts()).toContain("number=2");
  expect(app.accessibility("label:数量")?.role).toBe("spinbutton");
  expect(app.accessibility("label:数量")?.value).toBe("2");

  await app.clear("label:数量");
  await app.type("label:数量", "3");
  await app.waitFor("text:number=3");
  // The stepper's keys step the controlled value.
  await app.keyboard.press("ArrowUp");
  await app.waitFor("text:number=4");
  // At max, the increment does nothing.
  await app.keyboard.press("ArrowUp");
  await app.waitFor("text:number=4");
  await app.keyboard.press("ArrowDown");
  await app.waitFor("text:number=3");

  // The second sg number input is a real native field too; typing over its
  // value reports through onChange and its keys step it.
  await app.clear("label:拆分数量");
  await app.type("label:拆分数量", "9");
  await app.waitFor("text:split=9");
  await app.keyboard.press("ArrowDown");
  await app.waitFor("text:split=8");
  // A typed value above max is held to it when the field is submitted.
  await app.type("label:拆分数量", "9");
  await app.submit("label:拆分数量");
  await app.waitFor("text:split=10");

  // A disabled number is disabled to AT and is not enabled for input.
  expect(app.accessibility("label:禁用数量")?.disabled).toBe(true);
  expect(app.enabled("label:禁用数量")).toBe(false);
});

test("TUI: PasswordInput types, toggles the eye and honors controlled visibility", async () => {
  const app = await open("./harness-p1-coverage.tsx", { platform: "macos", reducedMotion: true });
  expect(app.texts()).toContain("password=");
  expect(app.accessibility("id:password")?.disabled).toBe(false);
  expect(app.accessibility("id:password-toggle")?.label).toBe("显示密码");

  await app.type("id:password-field", "hunter2");
  await app.waitFor("text:password=hunter2");
  expect(app.value("id:password-field")).toBe("hunter2");

  await app.press("id:password-toggle");
  expect(app.accessibility("id:password-toggle")?.label).toBe("隐藏密码");
  expect(app.value("id:password-field")).toBe("hunter2");

  // Controlled visibility: the press reports the next value and waits for the
  // app to pass it back before the eye's label flips.
  expect(app.texts()).toContain("visible=false changes=0");
  await app.press("id:password-visible-toggle");
  await app.waitFor("text:visible=true changes=1");
  expect(app.accessibility("id:password-visible-toggle")?.label).toBe("隐藏密码");
  await app.press("id:password-visible-toggle");
  await app.waitFor("text:visible=false changes=2");
  expect(app.accessibility("id:password-visible-toggle")?.label).toBe("显示密码");

  // A disabled password disables its eye; an invalid one stays usable.
  await expect(app.press("id:password-disabled-toggle")).rejects.toMatchObject({ code: "ERR_NSH_TEST_DISABLED" });
  expect(app.enabled("id:password-invalid")).toBe(true);
  await app.type("id:password-invalid-field", "!");
  expect(app.value("id:password-invalid-field")).toBe("bad!");
});

test("TUI: Status renders a decorative dot + label + detail through the status role (sg tones)", async () => {
  const app = await open("./harness-p1-coverage.tsx", { platform: "macos", reducedMotion: true });
  for (const [testID, label] of [
    ["status-ok", "在线"],
    ["status-busy", "同步中"],
    ["status-warn", "降级"],
    ["status-bad", "失败"],
    ["status-muted", "空闲"],
  ]) {
    const node = app.accessibility(`id:${testID}`);
    expect(node?.role).toBe("status");
    expect(node?.label).toBe(label);
    expect(app.shows(`id:${testID}`)).toBe(true);
  }
  // sg details are a second quieter text beside the label; busy reports the
  // live-region busy state to assistive technology.
  expect(app.texts()).toContain("刚刚检查");
  expect(app.accessibility("id:status-ok")?.busy).toBe(false);
  expect(app.accessibility("id:status-busy")?.busy).toBe(true);
  // The tone dot is decorative and hidden from assistive technology (it still
  // lays out under the status testID as `${testID}-dot`).
  expect(app.accessibility("id:status-ok-dot")).toBeNull();
  expect(app.shows("id:status-ok-dot")).toBe(true);
  // The empty state keeps the sg role/label contract (label is the name; no
  // Keel "状态" fallback remains — alpha zero-compat).
  expect(app.accessibility("id:status-empty")?.role).toBe("status");
  expect(app.accessibility("id:status-empty")?.label ?? "").toBe("");
});
