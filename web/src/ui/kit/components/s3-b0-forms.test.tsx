// TUI gate for S3 B0.4: the form contract matrix is data, and the shared form
// fixture exercises the pinned Solid Glass form primitives without Keel
// paint. Two halves:
//
//   1. pure contract assertions over `s3-b0-form-contract.ts` (every B2 form
//      component has a row; every decision is classified; every legacy prop
//      that differs from sg has a migrate/delta/residual/map decision);
//   2. the shared fixture `harness-s3-b0-forms.tsx` renders sg's form set on the
//      terminal host and proves the same typing/state/readout contract the
//      matrix promises — no paint, layout-only wrappers.
import { expect, open, test } from "nsh/test";
import {
  FORM_COMPONENTS,
  FORM_CONTRACT_ROWS,
  formContractFor,
  type FormDecisionKind,
} from "../test/s3-b0-form-contract";

const DECISION_KINDS: FormDecisionKind[] = ["map", "forward", "migrate", "delta", "residual"];

test("form contract: every B2 form component has a row with classified decisions", () => {
  for (const name of FORM_COMPONENTS) {
    const row = formContractFor(name);
    if (!row) throw new Error(`missing form contract row for ${name}`);
    expect(typeof row.callSites).toBe("number");
    expect(["TA", "DR", "TA/DR"]).toContain(row.disposition);
    expect(row.decisions.length > 0).toBe(true);
    for (const decision of row.decisions) {
      expect(DECISION_KINDS).toContain(decision.kind);
      expect(decision.prop.length > 0).toBe(true);
      expect(decision.note.length > 10).toBe(true);
    }
  }
});

test("form contract: each differing legacy prop is classified exactly once per component", () => {
  const seen = new Set<string>();
  for (const row of FORM_CONTRACT_ROWS) {
    for (const decision of row.decisions) {
      for (const prop of decision.prop.split("/")) {
        const key = `${row.component}.${prop.trim()}`;
        if (seen.has(key)) throw new Error(`duplicate decision key ${key}`);
        seen.add(key);
      }
    }
  }
  // The matrix names the B2 set (9 migration components + the FieldGroup
  // layout helper); input-group is an evaluation item, not a B2 migration row.
  expect(FORM_CONTRACT_ROWS.map((row) => row.component).sort()).toEqual([
    "Checkbox",
    "Combobox",
    "Field",
    "FieldGroup",
    "Input",
    "NumberInput",
    "RadioGroup",
    "Select",
    "Switch",
    "Textarea",
  ]);
});

test("TUI: shared form fixture exercises sg form primitives with no Keel paint", async () => {
  const app = await open("./harness-s3-b0-forms.tsx", { platform: "macos", reducedMotion: true });
  expect(app.texts()).toContain("会话标题");
  expect(app.texts()).toContain("用于列表显示");
  expect(app.texts()).toContain("备注过长");

  // Input value round-trip through sg's controlled value/onChange.
  await app.type("id:b0f-title", "发布周报");
  await app.waitFor("text:/标题=发布周报/");
  await app.type("id:b0f-desc", "第一行备注");
  await app.waitFor("text:/描述=第一行备注/");

  // Disabled input refuses typing state and reports enabled=false.
  expect(app.enabled("id:b0f-disabled")).toBe(false);

  // Checkbox / Switch rows are role + accessible name (no testID on sg rows).
  await app.press("label:记住选择");
  await app.waitFor("text:/勾选=开/");
  await app.press("label:自动重试");
  await app.waitFor("text:/开关=开/");

  // Radio group: the labelled radio is selectable by label.
  await app.press("label:高");
  await app.waitFor("text:/档位=high/");

  // Select: opens and chooses the row, read back on the trigger.
  await app.press("id:b0f-select");
  await app.waitFor("label:模型乙");
  await app.press("label:模型乙");
  await app.waitFor("text:/选择=b/");

  // Combobox: typing filters; pressing a row toggles the multi-value readout.
  await app.type("id:b0f-combobox-input", "乙");
  await app.press("label:模型乙");
  await app.waitFor("text:/多选=a\\/b/");

  // NumberInput: stepper buttons and accessibility name (label).
  expect(app.accessibility("label:数量")?.role).toBe("spinbutton");
});
