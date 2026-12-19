// Keel icon names → Solid Glass icon names (issue #528 S1).
//
// `sg-v1.4.0` carries the 26 navigation/status names from
// jixoai/nsh-solid-glass#43, so almost every Keel name now resolves to an sg
// glyph directly. The map stays exhaustive (`Record<IconName, …>`): a new Keel
// icon is a type error until it names an sg glyph or `null`.
//
// Three names still have no sg table entry: `filter` (sg has `list-filter`,
// a different drawing), `eye` and `eye-off`. They keep Keel's own `Icon` so the
// existing controls render, and the gap is recorded as
// `upstream:nsh-solid-glass` follow-up (not a visual override of an sg face).
import type { IconName } from "../../icons";
import type { IconName as GlassIconName } from "../../solid-glass";

const GLASS_ICON: Record<IconName, GlassIconName | null> = {
  plus: "plus",
  search: "search",
  filter: null,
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
  eye: null,
  "eye-off": null,
  inbox: "inbox",
  "user-plus": "user-plus",
  database: "database",
};

/** The Solid Glass name to draw, or `null` when Keel's own glyph is still the
 * only drawing (three names today). Every `IconName` resolves one way or the
 * other. */
export const glassIconName = (name: IconName): GlassIconName | null => GLASS_ICON[name];
