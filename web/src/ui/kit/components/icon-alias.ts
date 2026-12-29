// Keel icon names → Solid Glass icon names (issue #528 S1).
//
// `sg-v1.5.3` carries every Keel name: `filter`, `eye` and `eye-off` joined
// the table in v1.5.1, and #713 added the navigation/disclosure glyphs, so
// all 65 names resolve to an sg glyph directly. The map
// stays exhaustive (`Record<IconName, GlassIconName>`): a new Keel icon is a
// type error until it names an sg glyph.
import type { IconName } from "../../icons";
import type { IconName as GlassIconName } from "../../solid-glass";

const GLASS_ICON: Record<IconName, GlassIconName> = {
  plus: "plus",
  search: "search",
  filter: "filter",
  trash: "trash",
  "chevron-left": "chevron-left",
  "chevron-down": "chevron-down",
  "chevron-up": "chevron-up",
  "chevron-right": "chevron-right",
  "arrow-up": "arrow-up",
  "arrow-down": "arrow-down",
  stop: "stop",
  paperclip: "paperclip",
  x: "x",
  refresh: "refresh",
  check: "check",
  alert: "alert",
  clock: "clock",
  tool: "tool",
  brain: "brain",
  file: "file",
  image: "image",
  dots: "dots",
  wifi: "wifi",
  "wifi-off": "wifi-off",
  sun: "sun",
  moon: "moon",
  volume: "volume",
  "volume-off": "volume-off",
  bell: "bell",
  command: "command",
  minus: "minus",
  square: "square",
  message: "message",
  panel: "panel",
  spark: "spark",
  terminal: "terminal",
  external: "external",
  layers: "layers",
  users: "users",
  settings: "settings",
  key: "key",
  keyboard: "keyboard",
  info: "info",
  play: "play",
  pause: "pause",
  copy: "copy",
  shield: "shield",
  bot: "bot",
  activity: "activity",
  download: "download",
  lock: "lock",
  eye: "eye",
  "eye-off": "eye-off",
  inbox: "inbox",
  "user-plus": "user-plus",
  database: "database",
  "at-sign": "at-sign",
  blocks: "blocks",
  palette: "palette",
  monitor: "monitor",
  sparkles: "sparkles",
  "file-text": "file-text",
  "sliders-horizontal": "sliders-horizontal",
  globe: "globe",
  "list-todo": "list-todo",
};

/** The Solid Glass name to draw. Every `IconName` resolves directly; there is
 * no Keel glyph fallback left. */
export const glassIconName = (name: IconName): GlassIconName => GLASS_ICON[name];
