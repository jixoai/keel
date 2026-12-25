// A live preview of an icon composition (change keel-icon-image-storage).
//
// The New Project sheet and the Bot avatar editor both show what will be saved:
// the same `renderIdentityIcon` path that produces the uploaded blob, rendered
// into an <Image>. The previous preview stays visible while a new composition
// is being rendered, so editing never flashes back to a default mark.
//
// The palette belongs to `renderIdentityIcon` (issue #327): the preview takes no
// palette prop, so it cannot drift from the save path or bake in the current
// light/dark tokens.
import { cleanup, effect, Image, platform, signal, Text, View } from "nsh";
import type { JSX } from "nsh";
import { renderIdentityIcon, type IconRecipe } from "../data/icon-image";
import { color, radius, typeScale, weight } from "./kit";

/** Encode a rendered blob as a data URL. A preview is small and short-lived;
 * a data URL avoids object-URL lifetimes and works on every host with an
 * <Image>. */
async function dataUrlOf(blob: Blob): Promise<string> {
  const bytes = new Uint8Array(await blob.arrayBuffer());
  let binary = "";
  for (const byte of bytes) binary += String.fromCharCode(byte);
  return `data:${blob.type || "image/png"};base64,${btoa(binary)}`;
}

export function IconPreview(props: {
  /** A thunk keeps the preview reactive: the editor's draft is signal-backed,
   * and the effect subscribes by calling this, not by snapshotting props. */
  recipe: IconRecipe | (() => IconRecipe);
  size?: number;
  shape?: "rounded" | "circle" | "square";
  fallback?: JSX.Element;
  accessibilityLabel?: string;
  testID?: string;
  imageTestID?: string;
}) {
  const size = props.size ?? 48;
  const src = signal<string | null>(null);
  const currentRecipe = (): IconRecipe => (typeof props.recipe === "function" ? props.recipe() : props.recipe);
  let generation = 0;
  effect(() => {
    // Calling the thunk reads the editor signals, so a draft edit re-runs this.
    const source = currentRecipe();
    const recipe: IconRecipe = {
      text: source.text,
      fontSize: source.fontSize,
      displaySize: source.displaySize,
      pattern: source.pattern,
      gradientStart: source.gradientStart,
      gradientEnd: source.gradientEnd,
      gradientAngle: source.gradientAngle,
      shape: source.shape,
    };
    const mine = ++generation;
    if (platform.idiom === "terminal") return; // the terminal draws no images
    void renderIdentityIcon(recipe)
      .then(async (blob) => {
        if (mine !== generation) return;
        const url = await dataUrlOf(blob);
        if (mine !== generation) return;
        src.set(url);
      })
      .catch(() => {
        /* keep the last good preview; the save path reports the real error */
      });
    cleanup(() => {
      generation += 1;
    });
  });
  const borderRadius = () =>
    props.shape === "circle" ? radius.pill : props.shape === "square" ? 0 : radius.md;
  return (
    <View
      testID={props.testID}
      accessibilityLabel={props.accessibilityLabel}
      style={{ width: size, height: size, flexShrink: 0, borderRadius: borderRadius(), overflow: "hidden" }}
    >
      {src() ? (
        <Image
          testID={props.imageTestID}
          src={src() ?? undefined}
          accessibilityLabel={props.accessibilityLabel}
          style={{ width: "100%", height: "100%" }}
        />
      ) : (
        /* A transient placeholder while the first render runs (or a host that
         * draws no images). It is never the saved artifact. */
        props.fallback ?? (
          <View
            style={{
              width: "100%",
              height: "100%",
              alignItems: "center",
              justifyContent: "center",
              backgroundColor: color.brandMuted,
            }}
          >
            <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
              {(currentRecipe().text ?? "").trim().slice(0, 1) || "?"}
            </Text>
          </View>
        )
      )}
    </View>
  );
}
