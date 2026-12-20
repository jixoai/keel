// S2-A #528: the Keel system-bar chrome (TitleBar, breadcrumb, custom window
// controls, theme button, bar insets) is deleted and NativeShell owns the
// window chrome. The pure connection-notice projection and the root overlays
// remain in `system-bar.tsx`; this file pins both facts without a native window.
import { expect, test } from "nsh/test";
import { systemBarConnectionNotice } from "./system-bar";
import systemBarSourceUrl from "./system-bar.tsx?url";

test("system-bar connection notice only appears for a live workspace session that is not open", () => {
  expect(systemBarConnectionNotice("workspace", true, "open")).toBeNull();
  expect(systemBarConnectionNotice("workspace", false, "closed")).toBeNull();
  expect(systemBarConnectionNotice("settings", true, "closed")).toBeNull();
  expect(systemBarConnectionNotice("workspace", true, "closed")).toEqual({
    label: "连接已断开",
    variant: "destructive",
    icon: "wifi-off",
  });
  expect(systemBarConnectionNotice("workspace", true, "reconnecting")?.label).toBe("正在重连");
  expect(systemBarConnectionNotice("workspace", true, "connecting")?.label).toBe("连接中");
});

test("system-bar module keeps only overlays and the connection projection", async () => {
  const response = await fetch(systemBarSourceUrl);
  const source = await response.text();
  expect(source).toContain("export function SystemBarOverlays");
  expect(source).toContain("export function systemBarConnectionNotice");
  expect(source).not.toContain('from "nsh/base"');
  expect(source).not.toContain("windowControl:");
  expect(source).not.toContain("controlsOffset");
  expect(source).not.toContain("export function SystemBar(");
});
