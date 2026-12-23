// P1 kit coverage (#433) — TUI gate for NumberInput, PasswordInput and Status
// extracted from shadcn-nsh v0.20.0. The tests drive the native spin button,
// the native text field and the real eye toggle; Status is read through the
// accessibility tree and the rendered texts.
import { expect, open, test } from "nsh/test";

/** Target probe (same pattern as b2-forms.test.tsx): the TUI host renders no
 * node for a decorative view with no text cell (the Status dot, the empty
 * Status), while headless/web lays them out; the packaged web evidence asserts
 * both. */
async function targetTerminal(): Promise<boolean> {
  const probe = await open("../../../screens/native-target-probe.harness.tsx");
  await probe.waitFor("id:native-target-probe");
  return (JSON.parse(probe.texts().join("\n")) as { idiom?: string }).idiom === "terminal";
}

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

test("TUI: PasswordInput types, toggles the eye (uncontrolled reveal) and honors disabled/invalid/error", async () => {
  const app = await open("./harness-p1-coverage.tsx", { platform: "macos", reducedMotion: true });
  expect(app.texts()).toContain("password=");
  expect(app.accessibility("id:password")?.disabled).toBe(false);
  // sg names the reveal control through its `labels` prop; masked first.
  expect(app.accessibility("id:password-reveal")?.label).toBe("显示密码");
  expect(app.accessibility("id:password-reveal")?.selected).toBe(false);

  await app.type("id:password", "hunter2");
  await app.waitFor("text:password=hunter2");
  expect(app.value("id:password")).toBe("hunter2");

  // The reveal toggle is sg's own uncontrolled state: pressing flips its label
  // and selected state without any caller visibility prop.
  await app.press("id:password-reveal");
  expect(app.accessibility("id:password-reveal")?.label).toBe("隐藏密码");
  expect(app.accessibility("id:password-reveal")?.selected).toBe(true);
  expect(app.value("id:password")).toBe("hunter2");
  await app.type("id:password", "!");
  await app.waitFor("text:password=hunter2!");
  await app.press("id:password-reveal");
  expect(app.accessibility("id:password-reveal")?.label).toBe("显示密码");
  expect(app.accessibility("id:password-reveal")?.selected).toBe(false);

  // A disabled password disables its eye; an invalid one stays usable and
  // shows the sg error line under the field.
  await expect(app.press("id:password-disabled-reveal")).rejects.toMatchObject({ code: "ERR_NSH_TEST_DISABLED" });
  expect(app.enabled("id:password-disabled")).toBe(false);
  expect(app.enabled("id:password-invalid")).toBe(true);
  expect(app.texts()).toContain("密码太短");
  await app.type("id:password-invalid", "!");
  expect(app.value("id:password-invalid")).toBe("bad!");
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
  // The tone dot is decorative and hidden from assistive technology. On the
  // terminal grid a dot view with no text cell renders no node (shows=false);
  // headless/web lays it out under `${testID}-dot` (shows=true; the packaged
  // web evidence asserts the dot). The a11y contract holds on every target:
  // the dot is never in the accessibility tree.
  const terminal = await targetTerminal();
  expect(app.accessibility("id:status-ok-dot")).toBeNull();
  expect(app.shows("id:status-ok-dot")).toBe(terminal ? false : true);
  // The empty state keeps the sg role/label contract on a pixel target (label
  // is the name; no Keel "状态" fallback remains — alpha zero-compat). On the
  // terminal grid an empty label with only the decorative dot renders no node
  // (accessibility() is null, shows() false); headless/web reports
  // role=status with the empty name and the packaged web evidence asserts it.
  const empty = app.accessibility("id:status-empty");
  if (terminal) {
    expect(empty).toBeNull();
    expect(app.shows("id:status-empty")).toBe(false);
  } else {
    expect(empty?.role).toBe("status");
    expect(empty?.label ?? "").toBe("");
    expect(app.shows("id:status-empty")).toBe(true);
  }
  expect(app.texts()).not.toContain("状态");
});
