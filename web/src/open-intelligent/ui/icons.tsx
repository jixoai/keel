// Monochrome Lucide line icons on a 24x24 grid, drawn with Canvas paths. The
// tint is always a theme token so the catalog keeps one icon color language.
// Path data follows Lucide's MIT-licensed icon set (see NOTICE).
import { Canvas, type CanvasRenderingContext2D, Path2D } from "nsh";

export type IconName =
  | "plus" | "minus" | "x" | "check" | "search" | "chevron-down" | "chevron-up"
  | "chevron-left" | "chevron-right" | "chevrons-left" | "chevrons-right"
  | "arrow-right" | "arrow-up" | "arrow-down" | "calendar" | "clock" | "eye"
  | "eye-off" | "star" | "menu" | "more-horizontal" | "more-vertical" | "copy"
  | "external-link" | "info" | "alert-circle" | "check-circle" | "trash" | "upload"
  | "download" | "file" | "file-text" | "folder" | "folder-open" | "image"
  | "lock" | "unlock" | "user" | "users" | "settings" | "sliders" | "command"
  | "play" | "pause" | "refresh" | "filter" | "grid" | "list" | "sun" | "moon"
  | "palette" | "pipette" | "crop" | "rotate-cw" | "flip-horizontal" | "zoom-in"
  | "zoom-out" | "panel-left" | "panel-right" | "columns" | "rows" | "table"
  | "git-branch" | "code" | "terminal" | "link" | "mail" | "phone" | "tag"
  | "globe" | "home" | "book" | "type" | "bold" | "italic" | "underline"
  | "align-left" | "align-center" | "align-right" | "corner-down-left"
  | "maximize" | "minimize" | "circle" | "dot" | "stop" | "sparkles" | "layers"
  | "inbox" | "message" | "send" | "mouse-pointer" | "keyboard" | "zap" | "activity"
  | "bar-chart" | "pie-chart" | "trending-up" | "credit-card" | "shopping-cart"
  | "package" | "truck" | "map-pin" | "hash" | "at-sign" | "smile" | "shield"
  | "wifi" | "cloud" | "database" | "server" | "cpu" | "hard-drive" | "grip";

const paths: Record<IconName, string[]> = {
  plus: ["M5 12h14", "M12 5v14"],
  minus: ["M5 12h14"],
  x: ["M18 6 6 18", "m6 6 12 12"],
  check: ["M20 6 9 17l-5-5"],
  search: ["M11 19a8 8 0 1 0 0-16 8 8 0 0 0 0 16z", "m21 21-4.35-4.35"],
  "chevron-down": ["m6 9 6 6 6-6"],
  "chevron-up": ["m18 15-6-6-6 6"],
  "chevron-left": ["m15 18-6-6 6-6"],
  "chevron-right": ["m9 18 6-6-6-6"],
  "chevrons-left": ["m11 17-5-5 5-5", "m18 17-5-5 5-5"],
  "chevrons-right": ["m6 17 5-5-5-5", "m13 17 5-5-5-5"],
  "arrow-right": ["M5 12h14", "m12 5 7 7-7 7"],
  "arrow-up": ["M12 19V5", "m5 12 7-7 7 7"],
  "arrow-down": ["M12 5v14", "m19 12-7 7-7-7"],
  calendar: ["M8 2v4", "M16 2v4", "M3 10h18", "M5 4h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2z"],
  clock: ["M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18z", "M12 7v5l3 2"],
  eye: ["M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7-10-7-10-7z", "M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6z"],
  "eye-off": ["m3 3 18 18", "M10.6 10.6a2 2 0 0 0 2.8 2.8", "M9.9 5.2A10.5 10.5 0 0 1 12 5c6.5 0 10 7 10 7a17 17 0 0 1-3.2 4.1", "M6.1 6.1A17 17 0 0 0 2 12s3.5 7 10 7a10.4 10.4 0 0 0 4-.8"],
  star: ["M11.5 2.3a.5.5 0 0 1 1 0l2.3 4.7a2.1 2.1 0 0 0 1.6 1.2l5.2.8a.5.5 0 0 1 .3.9l-3.7 3.6a2.1 2.1 0 0 0-.6 1.9l.9 5.1a.5.5 0 0 1-.8.6l-4.6-2.4a2.1 2.1 0 0 0-2 0L6.4 21a.5.5 0 0 1-.8-.6l.9-5.1a2.1 2.1 0 0 0-.6-1.9L2.2 9.8a.5.5 0 0 1 .3-.9l5.2-.8a2.1 2.1 0 0 0 1.6-1.2z"],
  menu: ["M4 6h16", "M4 12h16", "M4 18h16"],
  "more-horizontal": ["M5 12h.01", "M12 12h.01", "M19 12h.01"],
  "more-vertical": ["M12 5v.01", "M12 12v.01", "M12 19v.01"],
  copy: ["M8 8h12v12H8z", "M16 8V4H4v12h4"],
  "external-link": ["M15 3h6v6", "M10 14 21 3", "M21 14v5a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5"],
  info: ["M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18z", "M12 16v-4", "M12 8h.01"],
  "alert-circle": ["M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18z", "M12 8v4", "M12 16h.01"],
  "check-circle": ["M21.8 10A10 10 0 1 1 17 3.3", "m9 11 3 3L22 4"],
  trash: ["M3 6h18", "M8 6V4h8v2", "M19 6l-1 14H6L5 6", "M10 11v6", "M14 11v6"],
  upload: ["M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4", "M17 8l-5-5-5 5", "M12 3v12"],
  download: ["M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4", "M7 10l5 5 5-5", "M12 15V3"],
  file: ["M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z", "M14 2v6h6"],
  "file-text": ["M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z", "M14 2v6h6", "M16 13H8", "M16 17H8", "M10 9H8"],
  folder: ["M4 4h5l2 2h9a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2z"],
  "folder-open": ["M6 14l1.5-4.5A2 2 0 0 1 9.4 8H21a1 1 0 0 1 1 1.2l-1.4 6.3a2 2 0 0 1-2 1.5H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h4l2 2h7a2 2 0 0 1 2 2v1"],
  image: ["M4 4h16v16H4z", "M8.5 10a1.5 1.5 0 1 0 0-3 1.5 1.5 0 0 0 0 3z", "M4 17l5-5 3 3 3-3 5 5"],
  lock: ["M5 11h14v10H5z", "M8 11V7a4 4 0 0 1 8 0v4"],
  unlock: ["M5 11h14v10H5z", "M8 11V7a4 4 0 0 1 7.5-2"],
  user: ["M20 21v-2a4 4 0 0 0-4-4H8a4 4 0 0 0-4 4v2", "M12 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8z"],
  users: ["M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2", "M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8z", "M22 21v-2a4 4 0 0 0-3-3.87", "M16 3.13a4 4 0 0 1 0 7.75"],
  settings: ["M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6z", "M19.4 15a1.7 1.7 0 0 0 .3 1.9l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.9-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.9.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.9 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.9l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.9.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.9-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.9V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"],
  sliders: ["M4 21v-7", "M4 10V3", "M12 21v-9", "M12 8V3", "M20 21v-5", "M20 12V3", "M1 14h6", "M9 8h6", "M17 16h6"],
  command: ["M18 3a3 3 0 0 0-3 3v12a3 3 0 1 0 3-3H6a3 3 0 1 0 3 3V6a3 3 0 1 0-3 3h12a3 3 0 0 0 0-6z"],
  play: ["M6 3l14 9-14 9z"],
  pause: ["M6 4h4v16H6z", "M14 4h4v16h-4z"],
  refresh: ["M21 12a9 9 0 1 1-3-6.7", "M21 3v6h-6"],
  filter: ["M22 3H2l8 9.5V19l4 2v-8.5z"],
  grid: ["M3 3h7v7H3z", "M14 3h7v7h-7z", "M14 14h7v7h-7z", "M3 14h7v7H3z"],
  list: ["M8 6h13", "M8 12h13", "M8 18h13", "M3 6h.01", "M3 12h.01", "M3 18h.01"],
  sun: ["M12 16a4 4 0 1 0 0-8 4 4 0 0 0 0 8z", "M12 2v2", "M12 20v2", "M4.9 4.9l1.4 1.4", "M17.7 17.7l1.4 1.4", "M2 12h2", "M20 12h2", "M4.9 19.1l1.4-1.4", "M17.7 6.3l1.4-1.4"],
  moon: ["M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8z"],
  palette: ["M12 21a9 9 0 1 1 9-9c0 2-1.5 3-3 3h-1.5a2 2 0 0 0-1.4 3.4 1.6 1.6 0 0 1-1.1 2.6z", "M13.5 6.5h.01", "M17.5 10.5h.01", "M8.5 7.5h.01", "M6.5 12.5h.01"],
  pipette: ["m2 22 1-1h3l9-9", "M3 21v-3l9-9", "m15 6 3.4-3.4a2.1 2.1 0 1 1 3 3L18 9l3 3-3 3-9-9 3-3z"],
  crop: ["M6 2v14a2 2 0 0 0 2 2h14", "M18 22V8a2 2 0 0 0-2-2H2"],
  "rotate-cw": ["M21 12a9 9 0 1 1-2.6-6.4", "M21 3v6h-6"],
  "flip-horizontal": ["M21 8v13H3V8", "M12 3v18", "m8 7-4 4 4 4", "m16 7 4 4-4 4"],
  "zoom-in": ["M11 19a8 8 0 1 0 0-16 8 8 0 0 0 0 16z", "m21 21-4.35-4.35", "M11 8v6", "M8 11h6"],
  "zoom-out": ["M11 19a8 8 0 1 0 0-16 8 8 0 0 0 0 16z", "m21 21-4.35-4.35", "M8 11h6"],
  "panel-left": ["M3 3h18v18H3z", "M9 3v18"],
  "panel-right": ["M3 3h18v18H3z", "M15 3v18"],
  columns: ["M3 3h18v18H3z", "M12 3v18"],
  rows: ["M3 3h18v18H3z", "M3 12h18"],
  table: ["M3 3h18v18H3z", "M3 9h18", "M3 15h18", "M9 3v18"],
  "git-branch": ["M6 3v12", "M18 9a3 3 0 1 0 0-6 3 3 0 0 0 0 6z", "M6 21a3 3 0 1 0 0-6 3 3 0 0 0 0 6z", "M18 9a9 9 0 0 1-9 9"],
  code: ["m16 18 6-6-6-6", "m8 6-6 6 6 6"],
  terminal: ["M4 5h16v14H4z", "m8 9 3 3-3 3", "M13 15h4"],
  link: ["M10 13a5 5 0 0 0 7 0l3-3a5 5 0 0 0-7-7l-1.5 1.5", "M14 11a5 5 0 0 0-7 0l-3 3a5 5 0 0 0 7 7l1.5-1.5"],
  mail: ["M4 4h16a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2z", "m22 6-10 7L2 6"],
  phone: ["M22 16.9v3a2 2 0 0 1-2.2 2 19.8 19.8 0 0 1-8.6-3.1 19.5 19.5 0 0 1-6-6A19.8 19.8 0 0 1 2.1 4.2 2 2 0 0 1 4.1 2h3a2 2 0 0 1 2 1.7c.1 1 .4 1.9.7 2.8a2 2 0 0 1-.5 2.1L8.1 9.9a16 16 0 0 0 6 6l1.3-1.3a2 2 0 0 1 2.1-.5c.9.3 1.8.6 2.8.7a2 2 0 0 1 1.7 2z"],
  tag: ["M20.6 13.4 12 22l-9-9V3h10l7.6 7.6a2 2 0 0 1 0 2.8z", "M7.5 7.5h.01"],
  globe: ["M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18z", "M3 12h18", "M12 3a15 15 0 0 1 0 18 15 15 0 0 1 0-18z"],
  home: ["m3 9 9-7 9 7v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z", "M9 22V12h6v10"],
  book: ["M4 19.5A2.5 2.5 0 0 1 6.5 17H20", "M6.5 2H20v20H6.5A2.5 2.5 0 0 1 4 19.5v-15A2.5 2.5 0 0 1 6.5 2z"],
  type: ["M4 7V4h16v3", "M9 20h6", "M12 4v16"],
  bold: ["M6 4h8a4 4 0 0 1 0 8H6z", "M6 12h9a4 4 0 0 1 0 8H6z"],
  italic: ["M19 4h-9", "M14 20H5", "M15 4 9 20"],
  underline: ["M6 4v6a6 6 0 0 0 12 0V4", "M4 20h16"],
  "align-left": ["M17 10H3", "M21 6H3", "M21 14H3", "M17 18H3"],
  "align-center": ["M18 10H6", "M21 6H3", "M21 14H3", "M18 18H6"],
  "align-right": ["M21 10H7", "M21 6H3", "M21 14H3", "M21 18H7"],
  "corner-down-left": ["M20 4v7a4 4 0 0 1-4 4H4", "m9 10-5 5 5 5"],
  maximize: ["M8 3H5a2 2 0 0 0-2 2v3", "M21 8V5a2 2 0 0 0-2-2h-3", "M3 16v3a2 2 0 0 0 2 2h3", "M16 21h3a2 2 0 0 0 2-2v-3"],
  minimize: ["M8 3v3a2 2 0 0 1-2 2H3", "M21 8h-3a2 2 0 0 1-2-2V3", "M3 16h3a2 2 0 0 1 2 2v3", "M16 21v-3a2 2 0 0 1 2-2h3"],
  circle: ["M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18z"],
  dot: ["M12 12h.01"],
  stop: ["M6 6h12v12H6z"],
  sparkles: ["M12 3l1.8 5.2L19 10l-5.2 1.8L12 17l-1.8-5.2L5 10l5.2-1.8z", "M19 16l.9 2.1L22 19l-2.1.9L19 22l-.9-2.1L16 19l2.1-.9z"],
  layers: ["m12 3 9 5-9 5-9-5z", "m3 13 9 5 9-5", "m3 18 9 5 9-5"],
  inbox: ["M22 12h-6l-2 3h-4l-2-3H2", "M5.5 5.1 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.5-6.9A2 2 0 0 0 16.8 4H7.2a2 2 0 0 0-1.7 1.1z"],
  message: ["M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"],
  send: ["m22 2-7 20-4-9-9-4z", "M22 2 11 13"],
  "mouse-pointer": ["m3 3 7.1 18.9 2.5-7.3 7.3-2.5z"],
  keyboard: ["M3 6h18a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H3a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2z", "M7 10h.01", "M11 10h.01", "M15 10h.01", "M19 10h.01", "M7 14h.01", "M11 14h.01", "M15 14h.01", "M19 14h.01", "M6 18h12"],
  zap: ["M13 2 3 14h9l-1 8 10-12h-9z"],
  activity: ["M22 12h-4l-3 9L9 3l-3 9H2"],
  "bar-chart": ["M12 20V10", "M18 20V4", "M6 20v-4"],
  "pie-chart": ["M21.2 15.9A10 10 0 1 1 8.1 2.8", "M22 12A10 10 0 0 0 12 2v10z"],
  "trending-up": ["m22 7-8.5 8.5-5-5L2 17", "M16 7h6v6"],
  "credit-card": ["M3 5h18a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H3a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2z", "M1 10h22"],
  "shopping-cart": ["M2 2h3l2.7 12.4a2 2 0 0 0 2 1.6h8.7a2 2 0 0 0 2-1.6L22 6H6", "M10 22a1 1 0 1 0 0-2 1 1 0 0 0 0 2z", "M19 22a1 1 0 1 0 0-2 1 1 0 0 0 0 2z"],
  package: ["m7.5 4.3 9 5.2", "M21 16V8a2 2 0 0 0-1-1.7l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.7l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16z", "m3.3 7 8.7 5 8.7-5", "M12 22V12"],
  truck: ["M1 3h15v13H1z", "M16 8h4l3 3v5h-7z", "M5.5 21a2 2 0 1 0 0-4 2 2 0 0 0 0 4z", "M18.5 21a2 2 0 1 0 0-4 2 2 0 0 0 0 4z"],
  "map-pin": ["M20 10c0 6-8 12-8 12s-8-6-8-12a8 8 0 0 1 16 0z", "M12 13a3 3 0 1 0 0-6 3 3 0 0 0 0 6z"],
  hash: ["M4 9h16", "M4 15h16", "M10 3 8 21", "M16 3l-2 18"],
  "at-sign": ["M12 16a4 4 0 1 0 0-8 4 4 0 0 0 0 8z", "M16 8v5a3 3 0 0 0 6 0v-1a10 10 0 1 0-4 8"],
  smile: ["M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18z", "M8 14s1.5 2 4 2 4-2 4-2", "M9 9h.01", "M15 9h.01"],
  shield: ["M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"],
  wifi: ["M2.5 9a15 15 0 0 1 19 0", "M6 12.5a10 10 0 0 1 12 0", "M9.5 16a5 5 0 0 1 5 0", "M12 19h.01"],
  cloud: ["M18 18a4 4 0 0 0 0-8 6 6 0 1 0-11.6 2A4 4 0 0 0 6 18z"],
  database: ["M12 8c4.4 0 8-1.3 8-3s-3.6-3-8-3-8 1.3-8 3 3.6 3 8 3z", "M20 12c0 1.7-3.6 3-8 3s-8-1.3-8-3", "M4 5v14c0 1.7 3.6 3 8 3s8-1.3 8-3V5"],
  server: ["M3 3h18v6H3z", "M3 15h18v6H3z", "M7 6h.01", "M7 18h.01"],
  cpu: ["M5 5h14v14H5z", "M9 1v4", "M15 1v4", "M9 19v4", "M15 19v4", "M1 9h4", "M1 15h4", "M19 9h4", "M19 15h4", "M9 9h6v6H9z"],
  "hard-drive": ["M4 4h16a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2z", "M6 16h.01", "M10 16h.01", "M22 12H2"],
  grip: ["M9 5h.01", "M9 12h.01", "M9 19h.01", "M15 5h.01", "M15 12h.01", "M15 19h.01"],
};

const filledIcons = new Set<IconName>(["star", "play", "dot", "stop", "circle"]);

export function Icon(props: {
  name: IconName;
  size?: number;
  tint: string;
  filled?: boolean;
  strokeWidth?: number;
}) {
  const size = props.size ?? 18;
  return (
    <Canvas
      style={{ pointerEvents: "none", width: size, height: size }}
      draw={(cx: CanvasRenderingContext2D, canvas: { width: number }) => {
        cx.scale(canvas.width / 24, canvas.width / 24);
        cx.strokeStyle = props.tint;
        cx.fillStyle = props.tint;
        cx.lineWidth = props.strokeWidth ?? 1.8;
        cx.lineCap = "round";
        cx.lineJoin = "round";
        if (props.filled || filledIcons.has(props.name)) {
          for (const path of paths[props.name]) cx.fill(new Path2D(path));
          return;
        }
        for (const path of paths[props.name]) cx.stroke(new Path2D(path));
      }}
    />
  );
}

/** An icon whose tint follows the current text color is not available through
 * Canvas; every call site passes a theme token explicitly. */
export const iconNames = Object.keys(paths) as IconName[];
