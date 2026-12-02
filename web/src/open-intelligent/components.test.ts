// The IUI name map (change keel-open-intelligent-plugin, task 4.3).
//
// The map is a name projection; this test proves the five high-frequency names
// resolve to callable NSH components and that blocked entries are not silently
// mapped to a fake control.
import { expect, test } from "nsh/test";
import {
  blockedComponentNames,
  blockedComponents,
  intelligentComponentNames,
  intelligentComponents,
} from "../open-intelligent/components";

test("components map: the five high-frequency IUI names resolve to components", () => {
  for (const name of ["Button", "Input", "Dialog", "Tabs", "DataTable"] as const) {
    expect(typeof intelligentComponents[name]).toBe("function");
  }
});

test("components map: every ported name is exported and no blocked name is mapped", () => {
  expect(intelligentComponentNames.length).toBeGreaterThan(60);
  for (const name of blockedComponentNames) {
    expect(intelligentComponentNames.includes(name as never)).toBe(false);
  }
  expect(blockedComponents).toHaveLength(3);
  for (const entry of blockedComponents) {
    expect(entry.reason.length).toBeGreaterThan(20);
    expect(entry.alternative.length).toBeGreaterThan(20);
  }
});
