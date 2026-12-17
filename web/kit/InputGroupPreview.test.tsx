import { expect, open, test } from "nsh/test";

test("TUI: shared EntryScenario InputGroup renders provider-owned parts and preserves empty state", async () => {
  const app = await open("./InputGroupPreviewHarness.tsx");
  const assertDefault = () => {
    const page = app.texts().join("\n");
    for (const text of ["InputGroup · composite · kit", "scenario=InputGroup:default:rendered · renderer=InputGroup", "https://", "检查"]) expect(page).toContain(text);
    expect(app.count("id:canvas-inputgroup-input")).toBe(1);
    expect(app.count("id:canvas-inputgroup-textarea")).toBe(1);
    expect(app.count("id:canvas-inputgroup-button")).toBe(1);
    expect(app.accessibility("id:canvas-inputgroup-input")?.label).toBe("api.example.test");
    expect(app.accessibility("id:canvas-inputgroup-textarea")?.label).toBe("输入说明…");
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
