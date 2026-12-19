// The icon mapping is exhaustive; this test keeps the runtime table in step
// with the type-level Record and pins the remaining fallback count.
import { expect, test } from "nsh/test";
import type { IconName } from "../../icons";
import { glassIconName } from "./icon-alias";

const NAMES: IconName[] = [
  "plus", "search", "filter", "trash", "chevron-left", "chevron-down", "chevron-up", "chevron-right",
  "arrow-up", "arrow-down", "stop", "paperclip", "x", "refresh", "check", "alert", "clock", "tool",
  "brain", "file", "image", "dots", "wifi", "wifi-off", "sun", "moon", "volume", "volume-off", "bell",
  "command", "minus", "square", "message", "panel", "spark", "terminal", "external", "layers", "users",
  "settings", "key", "keyboard", "info", "play", "pause", "copy", "shield", "bot", "activity", "download",
  "lock", "eye", "eye-off", "inbox", "user-plus", "database",
];

test("icon-alias: every Keel name is mapped or explicitly falls back", () => {
  // The `Record<IconName, …>` table is the exhaustive compile-time gate; this
  // list is the runtime cross-check and must stay complete and duplicate-free.
  expect(NAMES.length).toBe(56);
  expect(new Set(NAMES).size).toBe(NAMES.length);
  for (const name of NAMES) expect(glassIconName(name)).not.toBe(undefined);
  expect(glassIconName("dots")).toBe("dots");
  expect(glassIconName("external")).toBe("external");
  const fallbacks = NAMES.filter((name) => glassIconName(name) === null);
  expect(fallbacks).toEqual(["filter", "eye", "eye-off"]);
});
