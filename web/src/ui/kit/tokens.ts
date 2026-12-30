// Keel UI kit tokens — the single typed surface every kit component reads.
//
// Two sources, and only two:
//   1. `web/theme.solid-glass.json` — anything that changes with appearance
//      (colors) or is a named radius. Read through `token()`, so appearance
//      switches re-render
//      with no per-component light/dark branch. Numeric keys of the theme's
//      `theme` section are design lengths; the rest are colors.
//   2. This file — the scale constants (space / typeScale / zIndex / motion /
//      lineHeight / weight). They never vary by appearance, so they are code.
//
// Scale values follow Keel's Editorial Workshop language (body 15, prose 17,
// radius 4/10/16/20, 4px spacing ladder). Screens and kit components MUST read these names; a raw
// hex color, a raw px font size or a raw z-index in a component is a gate
// failure (`scripts/kit-imports.mjs`).
import type { StyleProp, ViewStyle } from "nsh";
import { reduceMotion, token } from "nsh";

/** Appearance-dependent colors. Every getter reads a stock Solid Glass token
 * from `web/theme.solid-glass.json`; the few legacy names map onto the stock
 * semantic that replaced them. */
export const color = {
  get accent() {
    return token("accent");
  },
  get accentForeground() {
    return token("accent-foreground");
  },
  get background() {
    return token("background");
  },
  get border() {
    return token("border");
  },
  get brand() {
    return token("brand");
  },
  get brandForeground() {
    return token("brand-foreground");
  },
  get brandMuted() {
    return token("brand-muted");
  },
  get brandTint() {
    // Stock Solid Glass has no separate tint key; `brand-muted` is its wash.
    return token("brand-muted");
  },
  get card() {
    return token("card");
  },
  get cardForeground() {
    return token("card-foreground");
  },
  get chart1() {
    return token("chart-1");
  },
  get chart2() {
    return token("chart-2");
  },
  get chart3() {
    return token("chart-3");
  },
  get chart4() {
    return token("chart-4");
  },
  get chart5() {
    return token("chart-5");
  },
  get codeInline() {
    return token("code-inline");
  },
  get danger() {
    return token("destructive");
  },
  get dangerTint() {
    return alpha(token("destructive"), 0.12);
  },
  get destructive() {
    return token("destructive");
  },
  get destructiveForeground() {
    return token("primary-foreground");
  },
  get field() {
    return token("field");
  },
  get fieldEdge() {
    return token("field-edge");
  },
  get fieldRim() {
    return token("field-rim");
  },
  get focusLine() {
    return token("focus-line");
  },
  get foreground() {
    return token("foreground");
  },
  get glassContact() {
    return token("glass-contact");
  },
  get glassControl() {
    return token("glass-control");
  },
  get glassControlRim() {
    return token("glass-control-rim");
  },
  get glassEdge() {
    return token("glass-edge");
  },
  get glassInner() {
    return token("glass-inner");
  },
  get glassLift() {
    return token("glass-lift");
  },
  get glassRim() {
    return token("glass-rim");
  },
  get glassShade() {
    return token("glass-shade");
  },
  get glassState() {
    return token("glass-state");
  },
  get glassStateArmed() {
    return token("glass-state-armed");
  },
  get glassStateEdge() {
    return token("glass-state-edge");
  },
  get glassStateRim() {
    return token("glass-state-rim");
  },
  /** The muted ink a chrome surface uses over a system material. Stock Solid
   * Glass carries one secondary ink level, so this is `muted-foreground`; the
   * shell-material test still measures it over the material tint composited on
   * a white or black backdrop. */
  get shellMaterialMuted() {
    return token("muted-foreground");
  },
  get headerBorder() {
    return token("border");
  },
  get hover() {
    return token("hover");
  },
  get hoverFaint() {
    return token("hover-faint");
  },
  get info() {
    return token("link");
  },
  get infoTint() {
    return alpha(token("link"), 0.12);
  },
  get input() {
    return token("input");
  },
  get knob() {
    return token("knob");
  },
  get knobShade() {
    return token("knob-shade");
  },
  get link() {
    return token("link");
  },
  get mark() {
    return token("brand-muted");
  },
  get markForeground() {
    return token("foreground");
  },
  get muted() {
    return token("muted");
  },
  get mutedForeground() {
    return token("muted-foreground");
  },
  get panel() {
    return token("panel");
  },
  get popover() {
    return token("popover");
  },
  get popoverEdge() {
    return token("popover-edge");
  },
  get popoverForeground() {
    return token("popover-foreground");
  },
  get popoverUnder() {
    return token("popover-under");
  },
  get primary() {
    return token("primary");
  },
  /** The lines of light and shade inside a solid primary pane (vendor
   * `--primary-rim` / `--primary-under` / `--primary-inner` / `--primary-edge`). */
  get primaryEdge() {
    return token("primary-edge");
  },
  get primaryForeground() {
    return token("primary-foreground");
  },
  get primaryInner() {
    return token("primary-inner");
  },
  get primaryRim() {
    return token("primary-rim");
  },
  get primaryUnder() {
    return token("primary-under");
  },
  get ring() {
    return token("ring");
  },
  get secondary() {
    return token("secondary");
  },
  get secondaryForeground() {
    return token("secondary-foreground");
  },
  /** The selected-surface wash (a keyboard cursor, a chosen row): the
   * reference's `bg-menu-hover`, one step above `hover` so it stays legible. */
  get selected() {
    return token("accent");
  },
  get sidebar() {
    return token("sidebar");
  },
  get sidebarAccent() {
    return token("sidebar-accent");
  },
  get sidebarAccentForeground() {
    return token("sidebar-accent-foreground");
  },
  get sidebarBorder() {
    return token("sidebar-border");
  },
  get sidebarForeground() {
    return token("sidebar-foreground");
  },
  get sidebarPrimary() {
    return token("sidebar-primary");
  },
  get sidebarPrimaryForeground() {
    return token("sidebar-primary-foreground");
  },
  get sidebarRing() {
    return token("sidebar-ring");
  },
  get statusDone() {
    return token("status-done");
  },
  get statusInterrupted() {
    return token("status-interrupted");
  },
  get statusRunning() {
    return token("status-running");
  },
  get success() {
    return token("success");
  },
  get successTint() {
    return alpha(token("success"), 0.12);
  },
  get warning() {
    return token("status-interrupted");
  },
  get warningTint() {
    return alpha(token("status-interrupted"), 0.12);
  },
  /** A groove cut into the surface (an unchecked box, an empty switch track):
   * shade under the upper lip, light along the lower one. */
  get wellRim() {
    return token("well-rim");
  },
  get wellShade() {
    return token("well-shade");
  },
};

/**
 * The global 4px-multiple spacing ladder. Every value is a multiple of 4, and
 * the names follow Gestalt proximity rather than magnitude:
 * - `xxs` / `xs` / `dense` / `sm`: within one unit and compact dense rows — an
 *   icon with its label, a badge's line box, a tight header stack, compact
 *   related-control gaps.
 * - `md`: the default gap between stacked controls and grouped items.
 * - `lg`: a subgroup inside a panel — header to body, title to description.
 * - `xl`: a panel or popup's outer padding; one nested layer must never use a
 *   larger inset than its container (outer `xl` → inner `lg` → `md` → `xs`).
 * - `2xl` / `3xl` / `4xl`: page sections, board-level rhythm, empty-state hero.
 * Use `space.md` for stacked controls, `space.xl` for panel/popup padding, and
 * `space["2xl"]`+ for section rhythm. Legacy names (`xxs`, `dense`, `sm`) stay
 * on the ladder so existing call sites never fall back to off-grid pixels.
 */
export const space = {
  none: 0,
  /** 4px — tightest intra-unit gap and badge vertical padding. */
  xxs: 4,
  /** 4px — the compressed dense-chrome step (alias on the 4px grid). */
  dense: 4,
  /** 4px — the unit step (toolbar gaps, chip padding, icon-label stack). */
  xs: 4,
  /** 4px — compact related-control gap and menu-row horizontal inset. */
  sm: 4,
  /** 8px — the default gap between stacked controls and grouped items. */
  md: 8,
  /** 12px — subgroup gap and inline groups inside a 16px panel. */
  lg: 12,
  /** 16px — panel, popup and card padding. */
  xl: 16,
  /** 24px — section rhythm inside a column. */
  "2xl": 24,
  /** 32px — page-level rhythm. */
  "3xl": 32,
  /** 40px — hero spacing on empty states. */
  "4xl": 40,
} as const;

/**
 * The 44px touch floor — the smallest press target a phone may carry.
 *
 * Pages never write `44`: a control that has to clear the floor passes the
 * kit's `touchStyle()` / `touchTargetStyle()` / `touchHeightProp()`
 * (`components/styles`), so the ladder and the floor stay one decision. The
 * contract is `docs/UI-ALIGNMENT.md` §4.
 */
export const touchTarget = 44;

/** Quiet Workshop 的持久布局角色。主导航固定而紧凑；二级会话索引仍可调整。
 * 原始需求：#228，2026-12-12。屏幕只读角色，不写壳层魔数。 */
export const workshop = {
  railWidth: 80,
  railEntryHeight: 64,
  headerHeight: 52,
  systemBarHeight: 52,
  welcomeMeasure: 600,
  suggestionWidth: 600,
  /** ≥768 is the tablet/desktop layout; ≤767 uses the single-column phone rules. */
  mobileMaxWidth: 767,
  /** The single phone gutter (≤767): workspace list, welcome, composer and
   * settings content share it instead of four different side insets. */
  mobileGutter: 20,
} as const;

/** The settings content column (S2-B): the shell's secondary column carries
 * the groups, the page owns the section tabs and the readable content. */
export const SETTINGS_CONTENT_MAX_WIDTH_PX = 896;
export const SETTINGS_BREADCRUMB_HEIGHT_PX = 48;

/** The settings navigation tree's docked column (issue #672): the two-level
 * group/section tree sits inside the floating card beside the reading column
 * at ≥1280. */
export const SETTINGS_NAV_WIDTH_PX = 280;

/** The dense-row heights the books paper uses for one-, two- and four-line
 * rows: a row that carries a name and a state reads `rowHeight.one`, a row
 * with a description reads `rowHeight.tall`. `rowHeight.base` is the 44px band
 * every list row already clears on a phone. */
export const rowHeight = {
  /** 48px — a single-line conversation index item. */
  session: 48,
  /** 56px — a two-line session index item. */
  sessionTall: 56,
  /** 56px — a decision action in the conversation. */
  decision: 56,
  /** 30px — the event/detail band (one mono line). */
  dense: 30,
  /** 32px — a status band inside a panel. */
  compact: 32,
  /** 38px — a change row (label + key). */
  line: 38,
  /** 40px — a header/legend band, and the books rail's entry row. */
  head: 40,
  /** 44px — one-row list bands and the touch floor's own row. */
  base: 44,
  /** 46px — a two-line capability row on a pointer layout. */
  two: 46,
  /** 52px — an index/object row (name + state). */
  index: 52,
  /** 56px — the chapter band and a mission row. */
  band: 56,
  /** 60px — a board queue row on a pointer layout (three lines). */
  task: 60,
  /** 92px — the same row on a phone (two lines plus its meta line). */
  board: 92,
  /** 64px — a run/job row (name + three facts). */
  tall: 64,
} as const;

/** The weight of a persistent row on the books paper: a chapter band, a
 * mission row, a two-line capability row. Distinct from `rowHeight` (a
 * transient list row) — these are the page's own bands. */
export const bandHeight = {
  /** 32px — a status strip. */
  strip: 32,
  /** 48px — a legend/toolbar band. */
  toolbar: 48,
  /** 52px — a scope chip band. */
  chip: 52,
  /** 56px — the chapter/mission band. */
  chapter: 56,
  /** 64px — the object band (a bot/team header row). */
  object: 64,
} as const;

/** The drawer/dialog height the books shell opens on a phone. */
export const overlayHeight = {
  /** 360px — the capability-scope sheet. */
  scope: 360,
  /** 420px — the records ledger on a narrow layout. */
  ledger: 420,
  /** 460px — the records draw on a phone. */
  records: 460,
  /** 520px — a phone picker with a search field above. */
  picker: 520,
  /** 560px — a phone create-sheet (bot/team). */
  create: 560,
  /** 620px — the run inspector's sheet. */
  inspector: 620,
  /** 640px — a tall phone sheet (task panel). */
  tall: 640,
  /** 680px — the run's full sheet. */
  full: 680,
} as const;


/**
 * Named column widths for table-like rows. A page that needs a fixed column
 * reads a role (`column.wide`), never a magnitude (`160`): the name says what
 * the column is for, and a review can see the difference.
 */
export const column = {
  /** 44px — a two-digit sequence gutter (a task event's ordinal). */
  seq: 44,
  /** 60px — a phone's id/state column. */
  id: 60,
  /** 64px — the same column on a pointer layout. */
  idWide: 64,
  /** 96px — the board queue id/state column: the longest localized state
   * badge ("Needs reply") must not overlap the title. */
  boardId: 96,
  /** 92px — a phone's trailing time column. */
  time: 92,
  /** 96px — a metric's floor (a flag row, a sync counter). */
  metric: 96,
  /** 58px — the fact block's label gutter (a label · value pair). */
  fact: 58,
  /** 120px — a key/label column; the workspace title's floor. */
  label: 120,
  /** 140px — a compact field in a pair. */
  field: 140,
  /** 160px — a detail/time column; a form pair's floor. */
  wide: 160,
  /** 200px — a prose column beside an action. */
  prose: 200,
  /** 320px — an attachment card's bubble width. */
  attachment: 320,
  /** 330px — a facts side column beside a list. */
  aside: 330,
  /** 340px — the board task's inspector column. */
  inspector: 340,
  /** 180px — a run node's floor. */
  node: 180,
  /** 300px — a run node's ceiling. */
  nodemax: 300,
  /** 220px — an identity chapter rail's column. */
  rail: 220,
  /** 280px — an index/aside column beside a paper (the books index). */
  index: 280,
  /** 72px — a two-digit gutter (an event's sequence number). */
  micro: 72,
  /** 74px — a risk column. */
  risk: 74,
  /** 104px — a grant/effective column. */
  grant: 104,
  /** 110px — a source column. */
  source: 110,
  /** 130px — a gauge/timestamp column. */
  gauge: 130,
  /** 132px — an account-scope column. */
  scope: 132,
  /** 138px — a bot-grant column. */
  botGrant: 138,
  /** 150px — a scope label column. */
  scopeWide: 150,
  /** 168px — a key column. */
  key: 168,
  /** 170px — the run graph's fact column. */
  factWide: 170,
  /** 680px — a reading measure (a message thread). */
  reading: 680,
  /** 720px — a prose panel's width. */
  prosePanel: 720,
  /** 760px — a mission panel's width. */
  panel: 760,
  /** 820px — the permission matrix's width. */
  matrix: 820,
  /** 880px — a conversation thread's width. */
  thread: 880,
  /** 240px — a wide search box on a pointer layout. */
  searchWide: 240,
  /** 260px — a table's value column on a pointer layout. */
  valueWide: 260,
  /** 128px — a leading label column. */
  labelNarrow: 128,
  /** 120px — a dense filter's floor. */
  filter: 120,
  /** 140px — a filter/field pair's floor. */
  filterWide: 140,
  /** 260px — a scope list's ceiling on a phone (the groups change list). */
  ceiling: 260,
  /** 220px — a filter/select pair's upper bound. */
  fieldMax: 220,
} as const;

/**
 * The three resizable columns of the app shell (change keel-pane-resize, issue
 * #147): the left navigation (the chapter rail), the secondary navigation (the
 * session list) and the right extension rail. The default is the width a
 * column opens at (and returns to on a double-click); `min`/`max` are its
 * clamps. The pane width policy and the workspace shell read these roles — no
 * page writes a pane width.
 */
export const paneWidth = {
  /** 208px default · 168px floor · 320px ceiling — the left navigation. */
  leftNav: { default: 208, min: 168, max: 320 },
  /** 296px default · 264px floor · 400px ceiling — the session index. */
  secondaryNav: { default: 296, min: 264, max: 400 },
  /** 240px floor · 560px ceiling — the right extension rail (its default is a
   * share of the shell, `paneMaxRatio.extensionRailDefault`). */
  extensionRail: { min: 240, max: 560 },
} as const;

/**
 * The share ceilings of the resizable columns (the reference app's maxima) and
 * the extension rail's opening share. Ratios, not pixels: they follow the
 * shell's measured width.
 */
export const paneMaxRatio = {
  /** The secondary navigation never takes more than half the shell. */
  secondaryNav: 0.5,
  /** The extension rail never takes more than 65% of the shell. */
  extensionRail: 0.65,
  /** The extension rail opens at 45% of the shell (zcode's `SidePane`). */
  extensionRailDefault: 0.45,
} as const;

/**
 * Named box measurements the chrome itself draws (not controls: those read
 * `iconSize`, `typeScale` or `controlHeight`). The role names the thing, so a
 * page never carries a bare `48`.
 */
export const box = {
  /** 2px — a rail, an indicator bar, a divider's thickness. */
  bar: 2,
  /** 3px — the selected conversation row's jade rail. */
  selectionRail: 3,
  /** 6px — an inline status dot. */
  dot: 6,
  /** 10px — the themed scrollbar's thickness. */
  scrollbar: 10,
  /** 14px — a notification counter's floor. */
  counter: 14,
  /** 18 × 10px — the permission matrix legend's swatch. */
  legend: { width: 18, height: 10 },
  /** 20 × 20 — a compact inline glyph tile beside a caption. */
  glyph: 20,
  /** 22 × 22 — a small row's leading mark (an attachment kind). */
  chip: 22,
  /** 24 × 24 — a medium inline tile (a tool card's glyph). */
  tile: 24,
  /** 26 × 26 — a tool card's leading mark. */
  mark: 26,
  /** 28 × 28 — a dense avatar/index tile (a list row's identity chip). */
  avatar: 28,
  /** 30 × 30 — an icon button beside a field. */
  action: 30,
  /** 40 × 28 — a window control (a titlebar button). */
  windowControl: 40,
  /** 36px — a form row's band (a checkbox's tap height beside its label). */
  row: 36,
  /** 48px — a round mark tile (the success state's check). */
  success: 48,
  /** 96px — an empty thumbnail's block. */
  thumbEmpty: 96,
  /** 128px — an editor's bare floor. */
  editor: 128,
  /** 150px — an editor/preview's floor. */
  preview: 150,
  /** 158px — an attached image's preview height. */
  thumb: 158,
  /** 240px — a preview/pane's scroll ceiling (a resource view). */
  panelPreview: 240,
  /** 32px — the books paper's outer gutter (a timeline subtracts it). */
  gutter: 32,
  /** 40px — the About page's brand mark tile. */
  brand: 40,
  /** 640px — an add-flow panel's width. */
  panel: 640,
} as const;

/** Absolute offsets for an SVG-like layout (the run graph's ticks and
 * captions): a positioned element reads a role, never a bare 4/13/170. */
export const offset = {
  /** 2px — a caption's baseline nudge above its line. */
  caption: 2,
  /** 3px — a badge's inset from a corner. */
  badge: 3,
  /** 4px — the gap between a mark and its caption. */
  inset: 4,
  /** 13px — a caption's drop below its edge (the graph's row height). */
  edge: 13,
  /** 16px — a card's top inset inside its lane. */
  lane: 16,
  /** 22px — a tick label's centring on its gridline. */
  tick: 22,
  /** 46px — a last tick's label width (the graph's trailing measure). */
  lastTick: 46,
  /** 170px — the run graph's fact column width. */
  fact: 170,
} as const;

/** Per-depth indentation: a task event's tree step (14px) and a run graph
 * lane's rhythm. A page multiplies a depth by this, never by a literal. */
export const step = {
  /** 14px — a nested row's indent under its parent. */
  depth: 14,
} as const;

/**
 * Overlay height caps (a `Dialog`/`Sheet`'s `maxHeight`). A dialog picks one of
 * these roles instead of writing `720`.
 */
export const overlay = {
  /** 380px — a compact picker popover. */
  compact: 380,
  /** 400px — a list-only dialog (a picker with no preview). */
  list: 400,
  /** 520px — a phone picker with a search field above. */
  search: 520,
  /** 560px — a phone's bottom-sheet picker. */
  sheet: 560,
  /** 600px — a model picker's dialog. */
  picker: 600,
  /** 640px — a short dialog (a picker, a replace-default form). */
  dialog: 640,
  /** 720px — a form dialog (a provider editor). */
  form: 720,
  /** 760px — a tall settings dialog. */
  settings: 760,
  /** 780px — a tall form (the add-provider flow). */
  tall: 780,
} as const;

/**
 * Radius has two layers: the plain ladder for kit components, and the three
 * semantic roles that `web/theme.solid-glass.json` owns (so the design can
 * retune the finishes without touching components).
 */
export const radius = {
  none: 0,
  /** 1px — a hairline bar's softened end (a 2px active-tab indicator). */
  hairline: 1,
  xs: 4,
  /** 8px — chips and dense menu rows. */
  sm: 8,
  /** 10px — buttons, inputs and controls. */
  md: 10,
  /** 12px — secondary utility surfaces. */
  lg: 12,
  /** 16px — floating composer and panels. */
  xl: 16,
  /** 20px — dialogs and large decision surfaces. */
  "2xl": 20,
  pill: 9999,
  /** Semantic roles from the theme file. */
  get inset() {
    return token("radius");
  },
  get card() {
    return token("radius-card");
  },
  get control() {
    return token("radius-control");
  },
} as const;

/**
 * Type scale in px, following the zcode reference (`--ui-font-size` = 14).
 * `typeScale.base` is the body default; `caption` is the muted second line.
 */
export const typeScale = {
  "2xs": 10,
  xs: 11,
  /** 11px — mono keys and stamp labels, never Chinese prose. */
  key: 11,
  sm: 12,
  /** 13px — muted row metadata. */
  caption: 13,
  /** 16px — the system-bar wordmark. */
  brand: 16,
  /** 15px — Chinese body copy and session-index titles. */
  base: 15,
  /** 17px — editorial column titles / welcome description; the conversation
   * assistant Markdown body uses `base` (15px, issue #743). */
  prose: 17,
  lg: 18,
  xl: 20,
  /** 20px — a section title. */
  section: 20,
  "2xl": 28,
  "3xl": 40,
} as const;

/** Letter spacing (CSS `letter-spacing`) for the product's stamps: a mono
 * column header or a small-caps kicker reads a role, never a bare 0.6. */
export const tracking = {
  /** 0.2 — a dense inline label. */
  inline: 0.2,
  /** 0.3 — a stamped caption. */
  caption: 0.3,
  /** 0.4 — a mono column key. */
  column: 0.4,
  /** 0.5 — a small-caps heading. */
  heading: 0.5,
  /** 0.6 — a mono table header. */
  header: 0.6,
  /** 1.4 — a wide-tracked stamp (a plugin's label). */
  wide: 1.4,
  /** 1.28px — 0.08em tracking on the 16px system-bar wordmark. */
  brand: 1.28,
  /** -0.2 — a large heading's optical tightening. */
  tight: -0.2,
  /** -0.3 — a section title's optical tightening. */
  tighter: -0.3,
  /** -0.4 — a display numeral's optical tightening. */
  display: -0.4,
  /** 1 — a mono legend's unit tracking. */
  mono: 1,
} as const;

/** Unitless line heights, paired with `typeScale`. */
export const lineHeight = {
  tight: 1.2,
  snug: 1.35,
  /** 1.45 — a mono code preview's leading (denser than body, looser than snug). */
  code: 1.45,
  normal: 1.6,
  prose: 1.7,
  relaxed: 1.7,
} as const;

export const weight = {
  regular: 400,
  medium: 500,
  semibold: 600,
  bold: 700,
} as const;

/** ProviderLogo's safe padding inside its rounded box, in px: the graphic sits
 * this far inside every edge so the box's rounded corner never clips the mark.
 * The box keeps its footprint; only the inner mark shrinks. */
export const providerLogoPadding = {
  sm: 4,
  md: 4,
  lg: 5,
} as const;

/** Icon box sizes, in px. */
export const iconSize = {
  xs: 12,
  sm: 14,
  md: 16,
  lg: 18,
  xl: 20,
  "2xl": 24,
} as const;

/**
 * Layering. Components never write a number: the shell owns the layer order, so
 * a tooltip always beats a popover and a dialog always beats the dock.
 */
export const zIndex = {
  base: 0,
  content: 10,
  header: 20,
  sticky: 30,
  backdrop: 40,
  sheet: 50,
  dialog: 60,
  popover: 70,
  dropdown: 80,
  tooltip: 90,
  toast: 100,
} as const;

/**
 * Motion. Durations are ms; `press`/`settle` are the two NSH spring presets the
 * shell has always used (gesture feedback vs. layout settling). `fast` is the
 * default for hover/press feedback, `base` for panel transitions.
 */
export const motion = {
  instant: 0,
  fast: 120,
  base: 180,
  slow: 260,
  stream: 90,
  ease: {
    standard: "cubic-bezier(0.2, 0, 0, 1)",
    emphasis: "cubic-bezier(0.3, 0, 0, 1.1)",
    exit: "cubic-bezier(0.4, 0, 1, 1)",
  },
  press: { stiffness: 560, damping: 38 },
  settle: { stiffness: 320, damping: 30 },
} as const;

/** The one transition vocabulary an interactive primitive may animate. Motion
 * is feedback, not decoration: a press moves `transform`/`opacity`, never a
 * layout box. */
export type MotionProperty = "opacity" | "transform" | "opacity, transform";

/** What a motion-aware call site reads once per render. `reduceMotion()` is a
 * reactive accessor, so the returned gate and fragments follow a system change
 * with no per-component listener. Under reduced motion durations collapse to
 * zero and press/lift fragments drop their transform; colour, focus and the
 * interaction itself stay intact. */
export const useMotion = () => {
  const reduced = reduceMotion();
  return {
    reduced,
    /** A style fragment for the properties that carry feedback. */
    transition: (
      property: MotionProperty = "opacity, transform",
      duration: number = motion.fast,
    ): StyleProp<ViewStyle> => ({
      transitionProperty: property,
      transitionDuration: reduced ? motion.instant : duration,
      transitionTimingFunction: reduced ? undefined : motion.ease.standard,
    }),
    /** The pressed face: a small scale plus the caller's opacity. */
    active: (scale: number = 0.98, opacity: number = 0.9): StyleProp<ViewStyle> =>
      reduced ? { opacity } : { opacity, transform: `scale(${scale})` },
    /** The hover face for a surface with no click action: a 1px lift. */
    lift: (distance: number = 1): StyleProp<ViewStyle> =>
      reduced ? null : { transform: `translateY(-${distance}px)` },
    /** The modal layer's enter/exit: NSH's own fade, or none when reduced. */
    overlayAnimation: (): "fade" | "none" => (reduced ? "none" : "fade"),
  };
};

/**
 * The monospace stack. There is deliberately no `sans` here: the `font-sans`
 * in `web/theme.solid-glass.json` (published as `theme.json`; `web/theme.json`
 * is rollback-only) is NSH's default face, not `token()`; no second source.
 */
export const font = {
  get mono() {
    return token("font-mono");
  },
} as const;

/** `color` at opacity `a`: the only sanctioned way to derive a color. */
export const alpha = (c: string, a: number) =>
  `color-mix(in srgb, ${c} ${Math.round(a * 100)}%, transparent)`;
