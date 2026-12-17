// P1 kit coverage (#433) — TUI gate for NumberInput, PasswordInput and Status
// extracted from shadcn-nsh v0.20.0. The tests drive the native spin button,
// the native text field and the real eye toggle; Status is read through the
// accessibility tree and the rendered texts.
import { expect, open, test } from "nsh/test";

test("TUI: NumberInput types, steps within min/max and keeps its layouts", async () => {
  const app = await open("./harness-p1-coverage.tsx", { platform: "macos", reducedMotion: true });
  expect(app.texts()).toContain("number=2");
  expect(app.accessibility("label:数量")?.role).toBe("spinbutton");
  expect(app.accessibility("label:数量")?.value).toBe("2");

  await app.clear("id:number-pair");
  await app.type("id:number-pair", "3");
  await app.waitFor("text:number=3");
  // The native spin button's keys step the controlled value.
  await app.keyboard.press("ArrowUp");
  await app.waitFor("text:number=4");
  // At max, the increment does nothing.
  await app.keyboard.press("ArrowUp");
  await app.waitFor("text:number=4");
  await app.keyboard.press("ArrowDown");
  await app.waitFor("text:number=3");

  // The split layout is a real native field too; typing over its value
  // reports through onValueChange and its native spin keys step it.
  await app.clear("id:number-split");
  await app.type("id:number-split", "9");
  await app.waitFor("text:split=9");
  await app.keyboard.press("ArrowDown");
  await app.waitFor("text:split=8");
  // A typed value above max is held to it when the field is submitted.
  await app.type("id:number-split", "9");
  await app.submit("id:number-split");
  await app.waitFor("text:split=10");

  // A disabled number rejects the keys; an invalid one stays usable.
  expect(app.enabled("id:number-disabled")).toBe(false);
  expect(app.enabled("id:number-invalid")).toBe(true);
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

test("TUI: Status renders a dot + word per tone through the status role", async () => {
  const app = await open("./harness-p1-coverage.tsx", { platform: "macos", reducedMotion: true });
  for (const [testID, label] of [
    ["status-success", "在线"],
    ["status-primary", "同步中"],
    ["status-warning", "降级"],
    ["status-destructive", "失败"],
    ["status-info", "说明"],
    ["status-neutral", "空闲"],
  ]) {
    const node = app.accessibility(`id:${testID}`);
    expect(node?.role).toBe("status");
    expect(node?.label).toBe(label);
    expect(app.shows(`id:${testID}`)).toBe(true);
  }
  expect(app.texts().join(",")).toContain("在线");
  expect(app.texts().join(",")).toContain("空闲");
  // The empty state is a dot-only mark: the TUI host renders no layout or
  // accessibility node for a row with no text cell. Its "状态" accessible name
  // is asserted by the packaged web evidence; the six labels above are the TUI
  // proof for the tone set.
});
