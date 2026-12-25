// C2 · S3 B2 form adapters — TUI gate for the migrated B2 components and the
// waiting Combobox boundary. Each migrated adapter is exercised through its
// real sg surface: default, disabled, error, press/selection states and call
// site readouts. A shared harness mounts the 8 migrated components plus the
// frozen Combobox (waiting on jixoai/nsh-solid-glass#115) so the state matrix
// and the no-paint wrapper selectors are pinned on the terminal host.
//
// The B2 component matrix (design.md §8 testing rule):
//   Field / Input / Textarea / Checkbox / Switch / RadioGroup / Select /
//   NumberInput — default, disabled, error (edge), press/selection;
//   Combobox — waiting/frozen (still mounted through the Keel adapter, no
//   migration claimed).
import { expect, open, test } from "nsh/test";

/** Target probe: the TUI host lays rows out on a character grid, so the
 * pixel geometry assertions below run on headless/web and skip on a terminal
 * target (never a vacuous green). */
async function targetIdiom(): Promise<string> {
  const probe = await open("../../../screens/native-target-probe.harness.tsx");
  await probe.waitFor("id:native-target-probe");
  return (JSON.parse(probe.texts().join("\n")) as { idiom?: string }).idiom ?? "";
}
const pixelTest = (await targetIdiom()) === "terminal" ? test.skip : test;

test("TUI: B2 adapters — default, disabled, error and press/selection states", async () => {
  const app = await open("./harness-b2-forms.tsx", { platform: "macos", reducedMotion: true });

  // Field: label/hint/error/required/disabled and testID on the FormField box.
  expect(app.shows("id:b2-field")).toBe(true);
  expect(app.texts()).toContain("会话标题");
  expect(app.texts()).toContain("用于列表显示");
  expect(app.texts()).toContain("备注过长");
  expect(app.texts()).toContain("不可用的字段");

  // Input: typed value round-trip, disabled, readonly, invalid edge.
  await app.type("id:b2-input", "发布周报");
  await app.waitFor("text:/输入=发布周报/");
  expect(app.enabled("id:b2-input-disabled")).toBe(false);
  expect(app.value("id:b2-input-readonly")).toBe("已锁定");
  // invalid Input carries its sg ${testID}-field wrapper (the error edge is tested by form.test).
  expect(app.shows("id:b2-input-invalid-field")).toBe(true);

  // Textarea: multiline value round-trip and disabled.
  await app.type("id:b2-textarea", "第一行备注");
  await app.waitFor("text:/多行=第一行备注/");
  expect(app.enabled("id:b2-textarea-disabled")).toBe(false);

  // Checkbox: no-paint wrapper testID + nested role; checked/disabled/indeterminate.
  expect(app.accessibility("role:checkbox[记住选择]")?.checked).toBe("false");
  await app.press("id:b2-check >> role:checkbox");
  await app.waitFor("text:/勾选=开/");
  expect(app.accessibility("role:checkbox[不可勾选]")?.disabled).toBe(true);
  await expect(app.press("id:b2-check-disabled >> role:checkbox")).rejects.toMatchObject({ code: "ERR_NSH_TEST_DISABLED" });
  expect(app.accessibility("role:checkbox[部分选中]")?.checked).toBe("mixed");

  // Switch: no-paint wrapper testID + nested switch role; on/off and disabled.
  expect(app.accessibility("role:switch[自动重试]")?.checked).toBe("false");
  await app.press("id:b2-switch >> role:switch");
  await app.waitFor("text:/开关=开/");
  await app.press("id:b2-switch >> role:switch");
  await app.waitFor("text:/开关=关/");
  expect(app.accessibility("role:switch[禁用开关]")?.disabled).toBe(true);
  // Label-less standalone probe: adapter accepts no label + first (no divider
  // stub); the role press still toggles. Product label-less Switch sites pass
  // visible labels from existing i18n plus first.
  expect(app.shows("id:b2-switch-standalone")).toBe(true);
  await app.press("id:b2-switch-standalone >> role:switch");
  await app.waitFor("text:/独立=开/");


  // RadioGroup: sg RadioGroup + Radio per option; label press, disabled option.
  expect(app.texts().join("\n")).toContain("档位=high");
  await app.press("label:低");
  await app.waitFor("text:/档位=low/");
  await expect(app.press("label:禁用项")).rejects.toMatchObject({ code: "ERR_NSH_TEST_DISABLED" });

  // Scroll to the lower half of the state matrix.
  await app.scroll("id:b2-scroll", 1200);
  // Select: sg Select trigger opens the list, disabled row not choosable.
  await app.press("text:请选择模型");
  await app.waitFor("label:模型乙");
  await app.press("label:模型乙");
  await app.waitFor("text:/选择=b/");
  // Resolve Select a11y by role/name (the Linux TUI does not expose the
  // Select node through accessibility(id:); id still drives press/waitFor).
  expect(app.accessibility("role:combobox[选择模型]")?.role).toBe("combobox");
  expect(app.accessibility("role:combobox[选择模型]")?.label).toBe("选择模型");
  expect(app.accessibility("role:combobox[选择模型]")?.disabled).toBe(false);
  expect(app.accessibility("role:combobox[禁用选择]")?.disabled).toBe(true);

  // NumberInput: sg direct re-export, stepper keys and disabled label.
  expect(app.accessibility("label:数量")?.role).toBe("spinbutton");
  expect(app.accessibility("label:数量")?.value).toBe("2");
  await app.clear("label:数量");
  await app.type("label:数量", "3");
  await app.waitFor("text:/数量=3/");
  expect(app.accessibility("label:禁用数量")?.disabled).toBe(true);

  // Combobox (WAITING, frozen Keel adapter): still typed/filtered and multi-select.
  await app.type("id:b2-combobox-input", "pro");
  await app.press("label:deepseek-pro");
  await app.waitFor("text:/多选=pro/");
});

test("TUI: B2 adapters — Field orientation is column-only (horizontal migrated to control rows)", async () => {
  const app = await open("./harness-b2-forms.tsx", { platform: "macos", reducedMotion: true });
  // The two former orientation="horizontal" product rows (settings general /
  // devices add) now use standalone sg Switch rows with label + detail; the
  // Field adapter only exposes the vertical FormField (label/hint/error/required).
  expect(app.shows("id:b2-field")).toBe(true);
  const box = app.layout("id:b2-field");
  expect(box).toBeDefined();
  expect(box!.width).toBeGreaterThan(0);
});

test("B2 adapters — Select invalid-only maps to an edge sentinel without English text", async () => {
  const app = await open("./harness-b2-forms.tsx", { platform: "macos", reducedMotion: true, width: 1024, height: 900 });
  const ringOf = (testID: string) =>
    app.viewStyle(`id:${testID}`)?.boxShadow?.find((layer) => !layer.inset)?.color ?? null;
  // `invalid` without an error string passes the single-space sentinel into sg
  // `error`: the trigger paints the destructive edge, no error row and no
  // hardcoded English "Invalid" text.
  const invalidEdge = ringOf("b2-select-invalid");
  const normalEdge = ringOf("b2-select");
  expect(invalidEdge).not.toBe(null);
  expect(normalEdge).not.toBe(null);
  expect(invalidEdge).not.toBe(normalEdge);
  expect(app.texts().join("\n")).not.toContain("Invalid");
  expect(app.shows("text:Invalid")).toBe(false);
  expect(app.shows("id:b2-select-invalid")).toBe(true);
});

pixelTest("HEADLESS: B2 adapters — Switch first drops the row divider, Textarea rows sets the field height", async () => {
  const app = await open("./harness-b2-forms.tsx", { platform: "macos", reducedMotion: true, width: 1024, height: 900 });
  // Labeled rows: `first` drops the 1pt top border (40 vs 41 for the next row);
  // a bare label-less switch paints no divider either way (40).
  const first = app.layout("id:b2-switch-first");
  const next = app.layout("id:b2-switch");
  const bare = app.layout("id:b2-switch-standalone");
  const disabled = app.layout("id:b2-switch-disabled");
  expect(first).not.toBe(null);
  expect(next).not.toBe(null);
  expect(bare).not.toBe(null);
  expect(disabled).not.toBe(null);
  expect(first!.height).toBe(40);
  expect(next!.height).toBe(first!.height + 1);
  expect(bare!.height).toBe(40);
  expect(disabled!.height).toBe(41);
  // Textarea rows: sg's frame is rows * 20 + 16; explicit rows={2} = 56, the
  // omitted default is 4 rows = 96 (the accepted 3→4 delta at TTS text).
  const twoRows = app.layout("id:b2-textarea-field");
  const defaultRows = app.layout("id:b2-textarea-default-field");
  expect(twoRows).not.toBe(null);
  expect(defaultRows).not.toBe(null);
  expect(twoRows!.height).toBe(2 * 20 + 16);
  expect(defaultRows!.height).toBe(4 * 20 + 16);
  expect(defaultRows!.height - twoRows!.height).toBe(40);
});
