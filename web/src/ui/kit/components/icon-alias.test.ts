// The icon mapping is exhaustive and total: all 65 Keel names map to an sg
// glyph, with no Keel fallback left.
import { expect, test } from "nsh/test";
import type { IconName } from "../../icons";
import { glassIconName } from "./icon-alias";

const NAMES = [
  "plus", "search", "filter", "trash", "chevron-left", "chevron-down", "chevron-up", "chevron-right",
  "arrow-up", "arrow-down", "stop", "paperclip", "x", "refresh", "check", "alert", "clock", "tool",
  "brain", "file", "image", "dots", "wifi", "wifi-off", "sun", "moon", "volume", "volume-off", "bell",
  "command", "minus", "square", "message", "panel", "spark", "terminal", "external", "layers", "users",
  "settings", "key", "keyboard", "info", "play", "pause", "copy", "shield", "bot", "activity", "download",
  "lock", "eye", "eye-off", "inbox", "user-plus", "database",
  "at-sign", "blocks", "palette", "monitor", "sparkles", "file-text", "sliders-horizontal", "globe", "list-todo",
] as const satisfies readonly IconName[];

// Type-level exhaustiveness: the test list and IconName must be the same set.
// Adding an IconName without adding it here (or a stale name here) fails the
// `never` assignment at compile time, so the runtime list cannot silently fall
// behind the type union.
type TestedName = (typeof NAMES)[number];
type MissingFromTest = Exclude<IconName, TestedName>;
type ExtraInTest = Exclude<TestedName, IconName>;
const exhaustive: [MissingFromTest, ExtraInTest] extends [never, never] ? true : never = true;

test("icon-alias: all 65 Keel names map directly to an sg glyph", () => {
  // The `Record<IconName, GlassIconName>` table is the exhaustive compile-time
  // gate; this list is the runtime cross-check and must stay complete and
  // duplicate-free.
  expect(exhaustive).toBe(true);
  expect(NAMES.length).toBe(65);
  expect(new Set(NAMES).size).toBe(NAMES.length);
  expect(NAMES.filter((name) => glassIconName(name) === null)).toEqual([]);
  for (const name of NAMES) expect(typeof glassIconName(name)).toBe("string");
  expect(glassIconName("dots")).toBe("dots");
  expect(glassIconName("external")).toBe("external");
  expect(glassIconName("filter")).toBe("filter");
  expect(glassIconName("eye")).toBe("eye");
  expect(glassIconName("eye-off")).toBe("eye-off");
});
