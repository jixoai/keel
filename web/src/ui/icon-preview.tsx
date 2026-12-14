// A live preview of an icon composition (change keel-icon-image-storage).
//
// The New Project sheet and the Bot avatar editor both show what will be saved:
// the same `renderIconImage` path that produces the uploaded blob, rendered into
// an <Image>. The previous preview stays visible while a new composition is
// being rendered, so editing never flashes back to a default mark.
import { cleanup, effect, Image, platform, signal, Text, View } from "nsh";
import type { JSX } from "nsh";
import { renderIconImage, type IconPalette, type IconRecipe } from "../data/icon-image";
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
  recipe: IconRecipe;
  palette: IconPalette;
  size?: number;
  shape?: "rounded" | "circle" | "square";
  fallback?: JSX.Element;
  accessibilityLabel?: string;
  testID?: string;
  imageTestID?: string;
}) {
  const size = props.size ?? 48;
  const src = signal<string | null>(null);
  let generation = 0;
  effect(() => {
    // Read every composition field so a draft edit re-runs this effect.
    const recipe: IconRecipe = {
      text: props.recipe.text,
      fontSize: props.recipe.fontSize,
      displaySize: props.recipe.displaySize,
      pattern: props.recipe.pattern,
      gradientStart: props.recipe.gradientStart,
      gradientEnd: props.recipe.gradientEnd,
      gradientAngle: props.recipe.gradientAngle,
      shape: props.recipe.shape,
    };
    const palette = props.palette;
    const mine = ++generation;
    if (platform.idiom === "terminal") return; // the terminal draws no images
    void renderIconImage(recipe, palette)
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
              {(props.recipe.text ?? "").trim().slice(0, 1) || "?"}
            </Text>
          </View>
        )
      )}
    </View>
  );
}
