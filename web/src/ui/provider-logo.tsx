// ProviderLogo — one component for every surface that names a provider, so a
// vendor's mark is drawn from one source and an unknown id never borrows
// another vendor's identity.
//
// Props
// | prop | type | default | notes |
// |---|---|---|---|
// | providerId | string? | – | the document's provider id (aliases resolve in `provider-logos.ts`) |
// | logoFileId | string? | – | a reader-uploaded raster mark (a provider document's `logo.fileId`); it wins over the builtin mark |
// | size | "sm" \| "md" \| "lg" | "md" | 16 / 20 / 26 px, from `iconSize` and `box` tokens |
// | accessibilityLabel | string? | – | absent keeps the mark decorative (the adjacent text names the provider) |
// | testID | string? | – | `id:` selector for tests; a terminal fallback uses `<testID>-fallback` |
// | terminalFallback | {name,size,tint}? | – | the lucide mark a surface drew before the brand logo; terminal only |
// | style | StyleProp<ViewStyle>? | – | overrides |
//
// States: known id → the vendor's SVG (brand colours, or the mono mark in the
// scheme's ink) · unknown id / load error → one neutral placeholder · terminal
// target → no image: the surface's previous lucide mark when it names one,
// nothing otherwise. The image box is the same in every state, so a load or a
// failure
// never moves the row. The asset itself is an image file, not an icon glyph:
// `scripts/kit-icon-lint.mjs` scans screens for inline SVG paths, and this
// component imports assets so a screen never writes one.
import { colorScheme, Image, platform, signal, View } from "nsh";
import type { ImageAsset, StyleProp, ViewStyle } from "nsh";
import {
  providerLogoAssetOf,
  type ProviderLogoScheme,
  type ProviderLogoSize,
} from "../data/provider-logos";
import { Icon, type IconName } from "./icons";
import { StoredIcon } from "./stored-icon";
import { box, color, corners, iconSize, providerLogoPadding, radius } from "./kit";

/** The one box a size role means. It never depends on an asset's state: the
 * placeholder and the loaded image occupy exactly this square. */
export function providerLogoBox(size: ProviderLogoSize = "md"): number {
  return size === "sm" ? iconSize.md : size === "lg" ? box.mark : iconSize.xl;
}

/** The safe padding between the rounded box's edge and the mark's bounding box,
 * in points, from the token table. */
export function providerLogoPaddingOf(size: ProviderLogoSize = "md"): number {
  return providerLogoPadding[size];
}

/** The square the mark itself occupies: the box minus both safe-padding edges.
 * The placeholder and every load state keep this same footprint. */
export function providerLogoGraphicBox(size: ProviderLogoSize = "md"): number {
  return providerLogoBox(size) - providerLogoPaddingOf(size) * 2;
}

/** The two-layer geometry both render branches share: the rounded box and the
 * mark's safe-padded inner layer. */
export interface ProviderLogoLayout {
  /** The outer rounded box edge. */
  box: number;
  /** The inset on every edge (the safe-padding token). */
  padding: number;
  /** The inner mark edge (`box - 2 * padding`). */
  graphic: number;
}

export function providerLogoLayout(size: ProviderLogoSize = "md"): ProviderLogoLayout {
  return { box: providerLogoBox(size), padding: providerLogoPaddingOf(size), graphic: providerLogoGraphicBox(size) };
}

/** The placeholder glyph never exceeds the safe-padded inner layer: at the
 * smallest boxes the inner square is smaller than `iconSize.sm`, and the glyph
 * is capped to it so `overflow: hidden` cannot clip the placeholder. */
export function providerLogoGlyphSize(size: ProviderLogoSize = "md"): number {
  const preferred = size === "sm" ? iconSize.xs : size === "md" ? iconSize.sm : iconSize.md;
  return Math.min(preferred, providerLogoGraphicBox(size));
}

/** The rounded box radius (the shared compact control radius). */
function providerLogoRadius(_size: ProviderLogoSize): number {
  return radius.sm;
}

export interface ProviderLogoView {
  kind: "logo" | "placeholder";
  /** The vendor's readable name (empty for an unknown id). */
  name: string;
  /** The square's edge, in points, from `providerLogoBox`. */
  box: number;
  /** The safe padding on every edge, from `providerLogoPaddingOf`. */
  padding: number;
  /** The inner mark edge, from `providerLogoGraphicBox`. */
  graphic: number;
  /** Present only for `kind: "logo"`. */
  asset?: ImageAsset;
  /** Present only for `kind: "logo"`; keyed into the failure set. */
  url?: string;
}

/** The pure decision the component renders: a known, working asset or the one
 * neutral placeholder. `failed` lets a load error fall back without changing
 * the box (the no-layout-shift contract). */
export function providerLogoView(
  providerId: string | null | undefined,
  scheme: ProviderLogoScheme,
  size: ProviderLogoSize = "md",
  failed: (url: string) => boolean = () => false,
): ProviderLogoView {
  const resolved = providerLogoAssetOf(providerId, scheme);
  const layout = providerLogoLayout(size);
  if (resolved === undefined || failed(resolved.asset.url)) {
    return { kind: "placeholder", name: resolved?.entry.name ?? "", ...layout };
  }
  return {
    kind: "logo",
    name: resolved.entry.name,
    ...layout,
    asset: resolved.asset,
    url: resolved.asset.url,
  };
}

/** Assets that failed to load stay failed for the session: a broken file does
 * not become good by re-rendering, and the placeholder must remain. */
const failedAssets = signal<Record<string, true>>({});
const loadedAssets = signal<Record<string, true>>({});

const markFailed = (url: string) => {
  const failed = failedAssets();
  if (Object.hasOwn(failed, url) && failed[url] === true) return;
  failedAssets.set({ ...failed, [url]: true });
};
const markLoaded = (url: string) => {
  const loaded = loadedAssets();
  if (Object.hasOwn(loaded, url) && loaded[url] === true) return;
  loadedAssets.set({ ...loaded, [url]: true });
};

/** What a terminal draws instead: the lucide mark a surface used before the
 * brand logo. A terminal cannot show the image, and losing the icon entirely
 * would be a visible regression, so the surface names its previous glyph. */
export interface ProviderLogoTerminalFallback {
  readonly name: IconName;
  readonly size?: number;
  readonly tint: string;
}

/** The terminal's decision: the surface's previous lucide mark when it names
 * one, nothing otherwise. Pure so the TUI branch is testable without drawing
 * (the terminal view tree drops a canvas-only box). */
export type ProviderLogoTerminalView =
  | { readonly kind: "fallback"; readonly fallback: ProviderLogoTerminalFallback }
  | { readonly kind: "none" };

export function providerLogoTerminalView(
  fallback: ProviderLogoTerminalFallback | undefined,
): ProviderLogoTerminalView {
  return fallback === undefined ? { kind: "none" } : { kind: "fallback", fallback };
}

export function ProviderLogo(props: {
  providerId?: string | null;
  size?: ProviderLogoSize;
  /** A stored raster image (the provider document's `logo.fileId`). It is
   * drawn through the identity-image consumer, and a load failure falls back
   * to the builtin vendor mark, never a broken tile. */
  logoFileId?: string | null;
  accessibilityLabel?: string;
  testID?: string;
  terminalFallback?: ProviderLogoTerminalFallback;
  style?: StyleProp<ViewStyle>;
}) {
  // A terminal cannot draw the image. Surfaces that used a lucide mark before
  // keep it (no visible TUI regression); without one, the terminal shows
  // nothing rather than a stand-in glyph that would read as noise beside the
  // provider's own name.
  if (platform.idiom === "terminal") {
    const terminal = providerLogoTerminalView(props.terminalFallback);
    if (terminal.kind === "none") return null;
    return (
      <View testID={props.testID === undefined ? undefined : `${props.testID}-fallback`}>
        <Icon name={terminal.fallback.name} size={terminal.fallback.size} tint={terminal.fallback.tint} />
      </View>
    );
  }
  const size = () => props.size ?? "md";
  const scheme = (): ProviderLogoScheme => (colorScheme() === "dark" ? "dark" : "light");
  const view = () =>
    providerLogoView(props.providerId, scheme(), size(), (url) => {
      const failed = failedAssets();
      return Object.hasOwn(failed, url) && failed[url] === true;
    });
  /** The builtin mark layer (placeholder glyph or vendor SVG), sized to the
   * safe-padded graphic box so it never touches the rounded box's corner. */
  const showsImage = () => view().kind === "logo";
  const loaded = () => {
    const url = view().url;
    if (url === undefined) return false;
    const loadedSet = loadedAssets();
    return Object.hasOwn(loadedSet, url) && loadedSet[url] === true;
  };
  const graphic = () => (
    <View
      testID={props.testID === undefined ? undefined : `${props.testID}-mark`}
      style={{
        width: view().graphic,
        height: view().graphic,
        flexShrink: 0,
        alignItems: "center",
        justifyContent: "center",
        overflow: "hidden",
      }}
    >
      <If when={!showsImage() || !loaded()}>
        <Icon name="layers" size={providerLogoGlyphSize(size())} tint={color.mutedForeground} />
      </If>
      <If when={showsImage()}>
        <Image
          src={view().asset as ImageAsset}
          accessibilityElementsHidden
          // The SVG is vector: it is crisp at every DPI; the fixed box above
          // makes loading unable to shift the row.
          fadeDuration={0}
          onLoad={() => {
            const url = view().url;
            if (url !== undefined) markLoaded(url);
          }}
          onError={() => {
            const url = view().url;
            if (url !== undefined) markFailed(url);
          }}
          style={{
            width: "100%",
            height: "100%",
            objectFit: "contain",
          }}
        />
      </If>
    </View>
  );
  const builtinBox = () => (
    <View
      testID={props.testID}
      accessibilityLabel={props.accessibilityLabel}
      accessibilityElementsHidden={props.accessibilityLabel === undefined}
      style={[
        {
          width: view().box,
          height: view().box,
          flexShrink: 0,
          alignItems: "center",
          justifyContent: "center",
          overflow: "hidden",
          borderRadius: providerLogoRadius(size()),
          ...corners(),
          backgroundColor: color.muted,
        },
        props.style ?? null,
      ]}
    >
      {graphic()}
    </View>
  );
  const customLogo = () => (props.logoFileId ?? "").trim();
  // A custom mark goes through the one identity-image consumer (`StoredIcon`):
  // it resolves the fileId to a fixture URL or the live blob route and mints
  // the web ticket. The uploaded raster sits in the same safe-padded inner
  // layer; a failed load renders the builtin mark in the same box.
  if (customLogo() !== "") {
    return (
      <View
        testID={props.testID}
        accessibilityLabel={props.accessibilityLabel}
        accessibilityElementsHidden={props.accessibilityLabel === undefined}
        style={[
          {
            width: providerLogoBox(size()),
            height: providerLogoBox(size()),
            flexShrink: 0,
            alignItems: "center",
            justifyContent: "center",
            overflow: "hidden",
            borderRadius: providerLogoRadius(size()),
            ...corners(),
            backgroundColor: color.muted,
          },
          props.style ?? null,
        ]}
      >
        <View
          testID={props.testID === undefined ? undefined : `${props.testID}-mark`}
          style={{
            width: providerLogoGraphicBox(size()),
            height: providerLogoGraphicBox(size()),
            flexShrink: 0,
            alignItems: "center",
            justifyContent: "center",
            overflow: "hidden",
          }}
        >
          <StoredIcon
            fileId={customLogo()}
            size={providerLogoGraphicBox(size())}
            shape="rounded"
            testID={props.testID === undefined ? undefined : `${props.testID}-image`}
            fallback={graphic()}
          />
        </View>
      </View>
    );
  }
  return builtinBox();
}
