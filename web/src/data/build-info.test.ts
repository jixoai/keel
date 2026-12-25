// The About readout's fallback chain: a release value always wins, and a build
// with no fact says "—"/"not injected" instead of inventing 0.1.0 or nightly.
import { expect, test } from "nsh/test";
import { buildLabel, versionLabel } from "./build-info";

test("versionLabel: host 值优先，其次 bundle，再注入值", () => {
  expect(versionLabel("1.2.3", "0.11.0", "0.11.0")).toBe("1.2.3");
  expect(versionLabel(undefined, "0.11.0", "0.11.0")).toBe("0.11.0");
  expect(versionLabel("", "", "0.11.0")).toBe("0.11.0");
  expect(versionLabel("  0.11.0  ", "", "")).toBe("0.11.0");
});

test("versionLabel: 三处都没有时显示「—」，不回退 0.1.0", () => {
  expect(versionLabel(undefined, "", "")).toBe("—");
  expect(versionLabel(null, "", "")).toBe("—");
  expect(versionLabel(42, "", "")).toBe("—");
});

test("buildLabel: 实际 nsh 版本，未注入时明说", () => {
  expect(buildLabel("0.8.1")).toBe("NSH 0.8.1");
  expect(buildLabel(" 0.8.1 ")).toBe("NSH 0.8.1");
  expect(buildLabel("")).toBe("构建信息未注入");
  expect(buildLabel(undefined)).toBe("构建信息未注入");
});
