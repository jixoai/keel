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
import * as UI from "./ui";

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
  // Every map value is the same function object the library exports; an alias
  // (Number -> NumberValue, Radio -> Radio) must still point at real code.
  const uiExports = new Set<unknown>(Object.values(UI));
  for (const name of intelligentComponentNames) {
    const value = intelligentComponents[name];
    expect(typeof value).toBe("function");
    expect(uiExports.has(value)).toBe(true);
  }
  expect(blockedComponents).toHaveLength(3);
  for (const entry of blockedComponents) {
    expect(entry.reason.length).toBeGreaterThan(20);
    expect(entry.alternative.length).toBeGreaterThan(20);
  }
});
