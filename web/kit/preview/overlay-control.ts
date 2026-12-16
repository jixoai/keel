// Preview-only overlay state control. The query parameter below is read by the
// canvas (and the single-item inspector) so a reviewer can force a real
// component's controlled `open` state from a reproducible URL; nothing here is
// imported by production screens.
//
// URL shape:
//   ?mode=canvas&theme=dark&overlay=Dialog:open
//   ?mode=canvas&overlay=Popover:open,DropdownMenu:closed
//
// Every overlay defaults to closed when no directive names it. A bare component
// name (`overlay=Dialog`) is shorthand for `open`; `closed` forces the controlled
// state back off even when the component's own trigger would open it.
export const PREVIEW_OVERLAY_QUERY_PARAM = "overlay";

export const PREVIEW_OVERLAY_NAMES = [
  "Dialog",
  "AlertDialog",
  "Sheet",
  "Popover",
  "DropdownMenu",
  "ContextMenu",
  "Tooltip",
  "Toast",
  "Select",
  "Combobox",
  "Command",
] as const;

export type PreviewOverlayName = typeof PREVIEW_OVERLAY_NAMES[number];
export type PreviewOverlayState = "default" | "open" | "closed";
export type PreviewOverlayControl = Partial<Record<PreviewOverlayName, boolean>>;

const OPEN_TOKENS = new Set(["open", "on", "true", "1", "show"]);
const CLOSED_TOKENS = new Set(["closed", "close", "off", "false", "0", "hide"]);

export function isPreviewOverlayName(value: string): value is PreviewOverlayName {
  return (PREVIEW_OVERLAY_NAMES as readonly string[]).includes(value);
}

/** Case-insensitive lookup used while parsing hand-written URLs. */
export function canonicalOverlayName(value: string): PreviewOverlayName | undefined {
  const needle = value.trim().toLowerCase();
  return PREVIEW_OVERLAY_NAMES.find((name) => name.toLowerCase() === needle);
}

/** Parse repeated or comma-separated `overlay` params into a canonical map. Invalid names/states are ignored. */
export function parseOverlayControl(search: string): PreviewOverlayControl {
  const raw = search.startsWith("?") ? search.slice(1) : search;
  const params = new URLSearchParams(raw);
  const control: PreviewOverlayControl = {};
  for (const value of params.getAll(PREVIEW_OVERLAY_QUERY_PARAM)) {
    for (const token of value.split(",")) {
      const [rawName, rawState] = token.split(":");
      const name = rawName ? canonicalOverlayName(rawName) : undefined;
      if (!name) continue;
      const state = (rawState ?? "open").trim().toLowerCase();
      if (OPEN_TOKENS.has(state)) control[name] = true;
      else if (CLOSED_TOKENS.has(state)) control[name] = false;
    }
  }
  return control;
}

/** `default` means no URL directive; the real component keeps its normal closed/uncontrolled behavior. */
export function overlayControlState(control: PreviewOverlayControl, name: PreviewOverlayName): PreviewOverlayState {
  const value = control[name];
  return value === undefined ? "default" : value ? "open" : "closed";
}

/** The value handed to the real component's controlled `open` prop; undefined leaves it uncontrolled. */
export function overlayControlOpen(control: PreviewOverlayControl, name: string): boolean | undefined {
  return isPreviewOverlayName(name) ? control[name] : undefined;
}

/** Immutable update used by the toolbar/inspector control. */
export function setOverlayControlState(
  control: PreviewOverlayControl,
  name: PreviewOverlayName,
  state: PreviewOverlayState,
): PreviewOverlayControl {
  const next: PreviewOverlayControl = { ...control };
  if (state === "default") delete next[name];
  else next[name] = state === "open";
  return next;
}

/** Stable, human-readable directive list in the canonical overlay order. */
export function formatOverlayControl(control: PreviewOverlayControl): string {
  return PREVIEW_OVERLAY_NAMES
    .filter((name) => control[name] !== undefined)
    .map((name) => `${name}:${control[name] ? "open" : "closed"}`)
    .join(",");
}

/** Rewrite only the `overlay` param, preserving every other query parameter and its order. */
export function overlaySearchWithState(
  search: string,
  name: PreviewOverlayName,
  state: PreviewOverlayState,
): string {
  const params = new URLSearchParams(search.startsWith("?") ? search.slice(1) : search);
  const next = setOverlayControlState(parseOverlayControl(search), name, state);
  params.delete(PREVIEW_OVERLAY_QUERY_PARAM);
  const base = params.toString();
  const directive = formatOverlayControl(next);
  const parts: string[] = [];
  if (base) parts.push(base);
  if (directive) parts.push(`${PREVIEW_OVERLAY_QUERY_PARAM}=${directive}`);
  return parts.length ? `?${parts.join("&")}` : "";
}

/**
 * Build both the absolute URL to write with `UrlScheme.setUrl` and the compact
 * path+query string shown in the preview control. Colons/commas stay literal so
 * `overlay=Dialog:open,Popover:closed` is readable and hand-editable.
 */
export function overlayUrlFor(
  currentUrl: string | null | undefined,
  name: PreviewOverlayName,
  state: PreviewOverlayState,
): { url: string; display: string } {
  const raw = currentUrl?.trim() ?? "";
  const absolute = /^[a-z][a-z0-9+.-]*:/i.test(raw);
  const parsed = new URL(raw || "/", "http://local");
  parsed.search = overlaySearchWithState(parsed.search, name, state);
  const display = `${parsed.pathname}${parsed.search}${parsed.hash}` || "/";
  return { url: absolute ? parsed.toString() : display, display };
}
