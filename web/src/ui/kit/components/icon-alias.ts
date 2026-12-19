// Keel icon names → Solid Glass icon names, for the Button/Badge/IconButton
// facades (issue #519, change keel-ui-sg-migration-slice2, batch 2B-1).
//
// Solid Glass's `IconName` is generated from its own Lucide table. Keel's
// hand-drawn set is a subset plus 29 names that table does not carry yet
// (upstream jixoai/nsh-solid-glass#43 is not merged). Two of those names have
// the same Solid Glass glyph under another spelling; the other 27 have no
// equivalent and the facade falls back to Keel's own `Icon` so every existing
// name still renders with the shape it shipped with.
//
// The table is exhaustive on purpose: `Record<IconName, …>` makes a new Keel
// icon a type error until it names either its sg glyph or `null` (Keel's own
// drawing). `icon-alias.test.ts` keeps the runtime count honest.
import type { IconName } from "../../icons";
import type { IconName as GlassIconName } from "../../solid-glass";

const GLASS_ICON: Record<IconName, GlassIconName | null> = {
  plus: "plus",
  search: "search",
  filter: null,
  trash: "trash",
  "chevron-left": "chevron-left",
  "chevron-down": null,
  "chevron-up": null,
  "chevron-right": "chevron-right",
  "arrow-up": "arrow-up",
  "arrow-down": "arrow-down",
  stop: null,
  paperclip: null,
  x: "x",
  refresh: null,
  check: "check",
  alert: null,
  clock: "clock",
  tool: null,
  brain: null,
  file: null,
  image: "image",
  dots: "ellipsis",
  wifi: null,
  "wifi-off": null,
  sun: "sun",
  moon: "moon",
  volume: null,
  "volume-off": null,
  bell: "bell",
  command: null,
  minus: "minus",
  square: null,
  message: null,
  panel: null,
  spark: null,
  terminal: null,
  external: "external-link",
  layers: "layers",
  users: null,
  settings: "settings",
  key: null,
  keyboard: null,
  info: "info",
  play: "play",
  pause: "pause",
  copy: "copy",
  shield: null,
  bot: null,
  activity: "activity",
  download: "download",
  lock: "lock",
  eye: null,
  "eye-off": null,
  inbox: "inbox",
  "user-plus": "user-plus",
  database: "database",
};

/** The Solid Glass name to draw, or `null` when Keel must draw the glyph.
 * Every `IconName` resolves one way or the other. */
export const glassIconName = (name: IconName): GlassIconName | null => GLASS_ICON[name];
