// A stored icon image (change keel-icon-image-storage).
//
// The persisted fact is a `fileId`; this component is the one consumer path.
// It resolves the id to a fixture image URL or the platform blob route, and
// mints the `file:<id>` web ticket an <Image> source needs on a live server.
// It never draws a text/pattern recipe.
import { cleanup, effect, Image, platform, signal, View } from "nsh";
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { appendWebTicket, cachedFileWebTicket, fileWebTicket } from "../data/attachments";
import { iconBlobUrl, requiresFileTicket } from "../data/blob-image";
import { store } from "../data/store";
import { color, radius, corners } from "./kit";

/** Test-only host seam, following the repository's `...ForTest` convention.
 * No product module, fixture transport, stored row or network answer imports or
 * calls the setter: only `work-icon-tickets.harness.tsx` does. The terminal
 * host draws no image bytes, so that TUI harness flips this to mount the real
 * desktop <Image> path and the list's prefetch gate. `null` restores the
 * platform rule. */
let imageHostOverride: boolean | null = null;

export function setStoredIconImagesForTest(enabled: boolean | null): void {
  imageHostOverride = enabled;
}

export function storedIconImagesEnabled(): boolean {
  return imageHostOverride ?? platform.idiom !== "terminal";
}

export function StoredIcon(props: {
  fileId?: string | null;
  size?: number;
  shape?: "rounded" | "circle" | "square";
  fallback?: JSX.Element;
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const size = () => props.size ?? 32;
  /** A fixture/data URL is known synchronously. A live blob URL needs a
   * `file:` ticket, but a list-level prefetch may already have cached it; then
   * the ticketed source is known synchronously too and the image mounts on the
   * first frame. Starting null and mounting <Image> from an effect re-rendered
   * a session row just after `waitFor` and swallowed a row click. */
  const immediateSrc = (): string | null => {
    if (!storedIconImagesEnabled()) return null;
    const fileId = props.fileId ?? "";
    if (!fileId) return null;
    const url = iconBlobUrl(fileId);
    if (!requiresFileTicket(url)) return url;
    const ticket = cachedFileWebTicket(fileId);
    return ticket ? appendWebTicket(url, ticket) : null;
  };
  const src = signal<string | null>(immediateSrc());
  /** A source that failed to load falls back for the rest of the mount (a
   * broken file does not become good by re-rendering), so a provider logo can
   * honestly show the vendor mark instead of a broken tile. */
  const failed = signal(false);
  /** The terminal host draws no image bytes: its honest projection is the
   * letter/glyph fallback (the stored image is still the persisted fact). */
  const shown = () => (storedIconImagesEnabled() && !failed() ? src() : null);
  const borderRadius = () =>
    props.shape === "circle" ? radius.pill : props.shape === "square" ? 0 : radius.md;
  effect(() => {
    const fileId = props.fileId ?? "";
    // A new file is a new load: the previous file's failure does not apply.
    if (failed()) failed.set(false);
    if (!fileId || !storedIconImagesEnabled()) {
      src.set(null);
      return;
    }
    const base = iconBlobUrl(fileId);
    if (!requiresFileTicket(base)) {
      src.set(base);
      return;
    }
    const cached = cachedFileWebTicket(fileId);
    if (cached) {
      src.set(appendWebTicket(base, cached));
      return;
    }
    let live = true;
    cleanup(() => {
      live = false;
    });
    void fileWebTicket(fileId, (audience) => store.webTicket(audience))
      .then((ticket) => {
        if (live) src.set(appendWebTicket(base, ticket));
      })
      .catch(() => {
        // A local-only deployment mints no ticket; the anonymous URL is that
        // mode's policy (same rule as attachment thumbnails).
        if (live) src.set(base);
      });
  });
  return (
    <View
      style={{
        width: size(),
        height: size(),
        flexShrink: 0,
        borderRadius: borderRadius(),
        ...corners(),
        overflow: "hidden",
        alignItems: "center",
        justifyContent: "center",
        ...(props.style ?? {}),
      }}
    >
      {shown() ? (
        <Image
          testID={props.testID}
          src={shown() ?? undefined}
          accessibilityLabel={props.accessibilityLabel}
          onError={() => failed.set(true)}
          style={{ width: "100%", height: "100%" }}
        />
      ) : (
        props.fallback ?? (
          <View
            testID={props.testID ? `${props.testID}-fallback` : undefined}
            style={{
              width: "100%",
              height: "100%",
              alignItems: "center",
              justifyContent: "center",
              backgroundColor: color.brandMuted,
            }}
          />
        )
      )}
    </View>
  );
}
