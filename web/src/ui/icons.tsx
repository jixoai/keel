// Monochrome line icons on a 24×24 grid, drawn with Canvas paths (lucide's
// visual language: 1.8pt strokes, round caps and joins, no fills except the
// stop square and status dots). The tint is always a theme token, so the app
// never introduces a second icon color language.
import { Canvas, type CanvasRenderingContext2D, Path2D } from "nsh";

export type IconName =
  | "plus"
  | "search"
  | "filter"
  | "trash"
  | "chevron-left"
  | "chevron-down"
  | "chevron-up"
  | "chevron-right"
  | "arrow-up"
  | "arrow-down"
  | "stop"
  | "paperclip"
  | "x"
  | "refresh"
  | "check"
  | "alert"
  | "clock"
  | "tool"
  | "brain"
  | "file"
  | "image"
  | "dots"
  | "wifi"
  | "wifi-off"
  | "sun"
  | "moon"
  | "volume"
  | "volume-off"
  | "bell"
  | "command"
  | "minus"
  | "square"
  | "message"
  | "panel"
  | "spark"
  | "terminal"
  | "external"
  | "layers"
  | "users"
  | "settings"
  | "key"
  | "keyboard"
  | "info"
  | "play"
  | "pause"
  | "copy"
  | "shield"
  | "bot"
  | "activity"
  | "download"
  | "lock"
  | "eye"
  | "eye-off"
  | "inbox"
  | "user-plus"
  | "database"
  | "at-sign"
  | "blocks"
  | "palette"
  | "monitor"
  | "sparkles"
  | "file-text"
  | "sliders-horizontal"
  | "globe"
  | "list-todo";

const paths: Record<Exclude<IconName, "stop" | "dots">, string[]> = {
  plus: ["M5 12h14", "M12 5v14"],
  search: ["M11 19a8 8 0 1 0 0-16 8 8 0 0 0 0 16z", "M21 21l-4.35-4.35"],
  filter: ["M22 3H2l8 9.46V19l4 2v-8.54L22 3z"],
  trash: ["M3 6h18", "M8 6V4h8v2", "M19 6l-1 14H6L5 6", "M10 11v6", "M14 11v6"],
  "chevron-left": ["M15 18l-6-6 6-6"],
  "chevron-down": ["M6 9l6 6 6-6"],
  "chevron-up": ["M18 15l-6-6-6 6"],
  "chevron-right": ["M9 18l6-6-6-6"],
  "arrow-up": ["M12 19V5", "M5 12l7-7 7 7"],
  "arrow-down": ["M12 5v14", "M19 12l-7 7-7-7"],
  paperclip: [
    "M20.5 11.5l-8.6 8.6a6 6 0 0 1-8.5-8.5l8.6-8.6a4 4 0 0 1 5.7 5.7l-8.6 8.6a2 2 0 0 1-2.8-2.8l8.5-8.5",
  ],
  x: ["M18 6L6 18", "M6 6l12 12"],
  refresh: ["M21 12a9 9 0 1 1-3-6.7", "M21 3v6h-6"],
  check: ["M20 6L9 17l-5-5"],
  alert: ["M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18z", "M12 8v4", "M12 16h.01"],
  clock: ["M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18z", "M12 7v5l3 2"],
  tool: ["M14.7 6.3a4 4 0 0 0-5.4 5.4L3 18l3 3 6.3-6.3a4 4 0 0 0 5.4-5.4l-2.8 2.8-2.1-2.1 2.9-2.7z"],
  brain: [
    "M10 4.5C5.5 2.5 2.5 7 4.5 10c-2 3.5 1.5 7 5.5 5.5 4 1.5 7.5-2 5.5-5.5 2-3-1-6.5-5.5-4.5",
    "M10 4.5v11",
  ],
  file: ["M5 3h7l3.5 3.5V21H5V3z", "M12 3v3.5h3.5"],
  image: ["M4 4h16v16H4V4z", "M8.5 10a1.5 1.5 0 1 0 0-3 1.5 1.5 0 0 0 0 3z", "M4 17l5-5 3 3 3-3 5 5"],
  wifi: ["M2.5 9a15 15 0 0 1 19 0", "M6 12.5a10 10 0 0 1 12 0", "M9.5 16a5 5 0 0 1 5 0", "M12 19h.01"],
  "wifi-off": ["M2.5 9a15 15 0 0 1 6.5-3.2", "M15.5 6.2A15 15 0 0 1 21.5 9", "M6 12.5a10 10 0 0 1 3-1.6", "M16 11.5a10 10 0 0 1 2 1", "M9.5 16a5 5 0 0 1 5 0", "M2 2l20 20"],
  sun: ["M12 16a4 4 0 1 0 0-8 4 4 0 0 0 0 8z", "M12 2v2", "M12 20v2", "M4.9 4.9l1.4 1.4", "M17.7 17.7l1.4 1.4", "M2 12h2", "M20 12h2", "M4.9 19.1l1.4-1.4", "M17.7 6.3l1.4-1.4"],
  moon: ["M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8z"],
  // lucide's `volume-2`, `volume-x`, `bell`, `command`, `minus` and
  // `square`: the system bar's sound / notifications / palette and the window
  // controls a host that reserves no native buttons lets the app draw.
  volume: ["M11 5L6 9H2v6h4l5 4V5z", "M15.54 8.46a5 5 0 0 1 0 7.07", "M19.07 4.93a10 10 0 0 1 0 14.14"],
  "volume-off": ["M11 5L6 9H2v6h4l5 4V5z", "M22 9l-6 6", "M16 9l6 6"],
  bell: ["M18 8a6 6 0 0 0-12 0c0 7-3 9-3 9h18s-3-2-3-9", "M13.73 21a2 2 0 0 1-3.46 0"],
  inbox: [
    "M22 12h-6l-2 3h-4l-2-3H2",
    "M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z",
  ],
  command: ["M18 3a3 3 0 0 0-3 3v12a3 3 0 1 0 3-3H6a3 3 0 1 0 3 3V6a3 3 0 1 0-3 3h12a3 3 0 0 0 0-6z"],
  minus: ["M5 12h14"],
  square: ["M5 5h14v14H5z"],
  message: ["M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v10z"],
  panel: ["M3 3h18v18H3V3z", "M9 3v18"],
  spark: ["M12 3l1.8 5.2L19 10l-5.2 1.8L12 17l-1.8-5.2L5 10l5.2-1.8L12 3z", "M19 16l.9 2.1L22 19l-2.1.9L19 22l-.9-2.1L16 19l2.1-.9L19 16z"],
  terminal: ["M4 5h16v14H4V5z", "M8 9l3 3-3 3", "M13 15h4"],
  external: ["M14 3h7v7", "M21 3l-9 9", "M21 14v5a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5"],
  layers: ["M12 3l9 5-9 5-9-5 9-5z", "M3 13l9 5 9-5", "M3 18l9 5 9-5"],
  // lucide's `users`: the group (two heads, two shoulders), used for the
  // roster's people, never for the team-mode chip (which uses `layers`).
  users: [
    "M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2",
    "M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8z",
    "M22 21v-2a4 4 0 0 0-3-3.87",
    "M16 3.13a4 4 0 0 1 0 7.75",
  ],
  // lucide's `settings`, `key` and `play`.
  settings: [
    "M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z",
    "M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6z",
  ],
  key: ["M21 2l-9.6 9.6", "M15.5 7.5l3 3L22 7l-3-3", "M7.5 21a5.5 5.5 0 1 0 0-11 5.5 5.5 0 0 0 0 11z"],
  // lucide's `keyboard` (a key row, the space bar) and `info` (a circled i).
  keyboard: [
    "M4 4h16a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2z",
    "M6 8h.01",
    "M10 8h.01",
    "M14 8h.01",
    "M18 8h.01",
    "M8 12h.01",
    "M12 12h.01",
    "M16 12h.01",
    "M7 16h10",
  ],
  info: ["M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18z", "M12 11v5", "M12 8h.01"],
  play: ["M6 3l14 9-14 9V3z"],
  // lucide's `pause`: two bars, drawn as strokes like every other glyph.
  pause: ["M9 5v14", "M15 5v14"],
  // lucide's `copy`: the sheet copied from (behind) and the copy (in front).
  copy: ["M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2", "M8 8h14v14H8z"],
  // lucide's `shield` (the books shell's 身份 chapter).
  shield: [
    "M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z",
  ],
  // lucide's `bot` (the 员工 chapter): a head, two antennae, two eyes.
  bot: ["M4 8h16v12H4z", "M12 8V4h-3", "M2 14h2", "M20 14h2", "M9 13v2", "M15 13v2"],
  // lucide's `activity` (the 记录 chapter).
  activity: ["M22 12h-4l-3 9L9 3l-3 9H2"],
  // lucide's `download` (export).
  download: ["M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4", "M7 10l5 5 5-5", "M12 15V3"],
  // lucide's `lock` (a narrowed/omitted capability).
  lock: ["M5 11h14v10H5z", "M8 11V7a4 4 0 0 1 8 0v4"],
  // lucide's `eye` and `eye-off` (the password toggle): the open eye, and the
  // eye cut by a slash.
  eye: [
    "M2.062 12.348a1 1 0 0 1 0-.696 10.75 10.75 0 0 1 19.876 0 1 1 0 0 1 0 .696 10.75 10.75 0 0 1-19.876 0",
    "M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6z",
  ],
  "eye-off": [
    "M10.733 5.076a10.744 10.744 0 0 1 11.205 6.575 1 1 0 0 1 0 .696 10.747 10.747 0 0 1-1.444 2.49",
    "M14.084 14.158a3 3 0 0 1-4.242-4.242",
    "M17.479 17.499a10.75 10.75 0 0 1-15.417-5.151 1 1 0 0 1 0-.696 10.75 10.75 0 0 1 4.446-5.143",
    "M2 2l20 20",
  ],
  // lucide's `user-plus` (加入权限组).
  "user-plus": [
    "M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2",
    "M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8z",
    "M19 8v6",
    "M22 11h-6",
  ],
  // lucide's `database` (设置页的存储分区): the stacked cylinder.
  database: [
    "M12 3c4.4 0 8 1.1 8 2.5S16.4 8 12 8 4 6.9 4 5.5 7.6 3 12 3z",
    "M4 5.5v6c0 1.4 3.6 2.5 8 2.5s8-1.1 8-2.5v-6",
    "M4 11.5v6c0 1.4 3.6 2.5 8 2.5s8-1.1 8-2.5v-6",
  ],
  // lucide's `at-sign`, `blocks`, `palette`, `monitor`, `sparkles`,
  // `file-text`, `sliders-horizontal` and `globe` (#713 navigation and
  // disclosure glyphs): the category/action vocabulary the settings tree and
  // the collapsible rows draw.
  "at-sign": [
    "M12 16a4 4 0 1 0 0-8 4 4 0 0 0 0 8z",
    "M16 8v5a3 3 0 0 0 6 0v-1a10 10 0 1 0-4 8",
  ],
  blocks: [
    "M10 22V7a1 1 0 0 0-1-1H4a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-5a1 1 0 0 0-1-1H2",
    "M15 2h6a1 1 0 0 1 1 1v6a1 1 0 0 1-1 1h-6a1 1 0 0 1-1-1V3a1 1 0 0 1 1-1z",
  ],
  palette: [
    "M12 22a1 1 0 0 1 0-20 10 9 0 0 1 10 9 5 5 0 0 1-5 5h-2.25a1.75 1.75 0 0 0-1.4 2.8l.3.4a1.75 1.75 0 0 1-1.4 2.8z",
    "M13.5 6.5h.01",
    "M17.5 10.5h.01",
    "M6.5 12.5h.01",
    "M8.5 7.5h.01",
  ],
  monitor: [
    "M4 3h16a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2z",
    "M8 21h8",
    "M12 17v4",
  ],
  sparkles: [
    "M11.017 2.814a1 1 0 0 1 1.966 0l1.051 5.558a2 2 0 0 0 1.594 1.594l5.558 1.051a1 1 0 0 1 0 1.966l-5.558 1.051a2 2 0 0 0-1.594 1.594l-1.051 5.558a1 1 0 0 1-1.966 0l-1.051-5.558a2 2 0 0 0-1.594-1.594l-5.558-1.051a1 1 0 0 1 0-1.966l5.558-1.051a2 2 0 0 0 1.594-1.594z",
    "M20 2v4",
    "M22 4h-4",
    "M4 18a2 2 0 1 0 0 4 2 2 0 0 0 0-4z",
  ],
  "file-text": [
    "M6 22a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h8a2.4 2.4 0 0 1 1.704.706l3.588 3.588A2.4 2.4 0 0 1 20 8v12a2 2 0 0 1-2 2z",
    "M14 2v5a1 1 0 0 0 1 1h5",
    "M10 9H8",
    "M16 13H8",
    "M16 17H8",
  ],
  "sliders-horizontal": [
    "M10 5H3",
    "M12 19H3",
    "M14 3v4",
    "M16 17v4",
    "M21 12h-9",
    "M21 19h-5",
    "M21 5h-7",
    "M8 10v4",
    "M8 12H3",
  ],
  globe: [
    "M12 22a10 10 0 1 0 0-20 10 10 0 0 0 0 20z",
    "M12 2a14.5 14.5 0 0 0 0 20 14.5 14.5 0 0 0 0-20",
    "M2 12h20",
  ],
  // lucide's `list-todo`: the team/access destination (a checklist with a box).
  "list-todo": [
    "M13 5h8",
    "M13 12h8",
    "M13 19h8",
    "M8 18l-2-2-2 2",
    "M4 4h6v6H4z",
  ],
};

export function Icon(props: { name: IconName; size?: number; tint: string }) {
  const size = props.size ?? 18;
  return (
    <Canvas
      // An icon is decoration beside its words: the press target or the text
      // carries the accessible name (`IconButton label`, the Button's label).
      // Without this the Canvas reads as an unnamed image on every row.
      accessibilityElementsHidden
      style={{ pointerEvents: "none", width: size, height: size }}
      draw={(cx: CanvasRenderingContext2D, { width }) => {
        cx.scale(width / 24, width / 24);
        cx.strokeStyle = props.tint;
        cx.fillStyle = props.tint;
        cx.lineWidth = 1.8;
        cx.lineCap = "round";
        cx.lineJoin = "round";
        if (props.name === "stop") {
          cx.beginPath();
          cx.roundRect(6, 6, 12, 12, 2.5);
          cx.fill();
          return;
        }
        if (props.name === "dots") {
          for (const x of [5, 12, 19]) {
            cx.beginPath();
            cx.arc(x, 12, 1.6, 0, Math.PI * 2);
            cx.fill();
          }
          return;
        }
        for (const path of paths[props.name]) {
          cx.stroke(new Path2D(path));
        }
      }}
    />
  );
}
