import { expect, open, test } from "nsh/test";

/** Target probe (same pattern as src/ui/kit/components/b2-forms.test.tsx):
 * the terminal grid reports the inner control as one 16px text cell, so the
 * sg inline 34pt pixel height is asserted on headless/web only. */
async function targetTerminal(): Promise<boolean> {
  const probe = await open("../src/screens/native-target-probe.harness.tsx");
  await probe.waitFor("id:native-target-probe");
  return (JSON.parse(probe.texts().join("\n")) as { idiom?: string }).idiom === "terminal";
}

test("TUI: shared EntryScenario InputGroup renders provider-owned sg parts and preserves empty state", async () => {
  const terminal = await targetTerminal();
  const app = await open("./InputGroupPreviewHarness.tsx");
  const assertDefault = () => {
    const page = app.texts().join("\n");
    for (const text of ["InputGroup · composite · kit", "scenario=InputGroup:default:rendered · renderer=InputGroup", "https://"]) expect(page).toContain(text);
    expect(app.count("id:canvas-inputgroup-input")).toBe(1);
    expect(app.count("id:canvas-inputgroup-textarea")).toBe(1);
    expect(app.count("id:canvas-inputgroup-button")).toBe(1);
    // sg InputGroupInput/Textarea are controlled and labelled; the
    // InputGroupButton is an icon-only control named by its label.
    expect(app.accessibility("id:canvas-inputgroup-input")?.label).toBe("api.example.test");
    expect(app.accessibility("id:canvas-inputgroup-textarea")?.label).toBe("输入说明…");
    expect(app.accessibility("id:canvas-inputgroup-button")?.label).toBe("检查");
    // The inline frame is one 36pt row; the placeholder text is the input's.
    // On the terminal grid the control is one 16px text cell.
    expect(app.layout("id:canvas-inputgroup-input")?.height).toBe(terminal ? 16 : 34);
  };
  assertDefault();
  await app.press("label:状态");
  await app.press("text:empty");
  await app.waitFor("text:scenario=InputGroup:empty:rendered · renderer=InputGroup");
  expect(app.count("id:canvas-inputgroup-input")).toBe(0);
  expect(app.count("id:canvas-inputgroup-textarea")).toBe(0);
  expect(app.count("id:canvas-inputgroup-button")).toBe(0);
  await app.press("label:状态");
  await app.press("text:default");
  await app.waitFor("text:scenario=InputGroup:default:rendered · renderer=InputGroup");
  assertDefault();
});
