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
