// C1 · Status — shadcn-nsh v0.20.0 `Status`: a quiet state mark, a round dot
// and a word, quieter than a Badge. Only a tone that carries meaning tints the
// dot and the word (`neutral` stays on the muted ink). The row, its 1-line
// word and the dot's circle are the kit's; `dotStyle` / `labelStyle` are the
// per-part overrides that replace upstream's `dotClass` / `labelClass`.
//
// Props
// | prop | type | default | notes |
// |---|---|---|---|
// | label | string | – | the word beside the dot |
// | tone | "neutral" \| "primary" \| "success" \| "warning" \| "destructive" \| "info" | "neutral" | dot + word tint; `destructive` is the theme's danger ink |
// | dotStyle / labelStyle | StyleProp? | – | per-part overrides |
// | style | StyleProp<ViewStyle>? | – | overrides the row |
// | accessibilityLabel | string? | label; "状态" when the label is empty | what screen readers say |
// | testID | string? | – | `id:` selector for tests |
//
// States: neutral (muted ink) · tinted tone (semantic ink) · empty (a dot with
// no word). TUI: the row is one text line, read by its label.
import type { StyleProp, TextStyle, ViewStyle } from "nsh";
import { Text, View } from "nsh";
import { color, space, typeScale, weight } from "../tokens";
import { corners } from "./styles";

export type StatusTone = "neutral" | "primary" | "success" | "warning" | "destructive" | "info";

/** The dot's diameter. A state dot is a 6px circle (upstream's 7px detail
 * mark, on the kit's 4px ladder); half of it is its corner. */
const STATUS_DOT_SIZE = 6;

/** The dot's and the word's tint: only a tone that matters tints them. */
const statusTint = (tone: StatusTone): string | undefined => {
  switch (tone) {
    case "primary":
      return color.primary;
    case "success":
      return color.success;
    case "warning":
      return color.warning;
    case "destructive":
      return color.destructive;
    case "info":
      return color.info;
    default:
      return undefined;
  }
};

/** A quiet state mark: a dot and a word, tinted only for a tone that matters. */
export function Status(props: {
  label: string;
  tone?: StatusTone;
  dotStyle?: StyleProp<ViewStyle>;
  labelStyle?: StyleProp<TextStyle>;
  style?: StyleProp<ViewStyle>;
  accessibilityLabel?: string;
  testID?: string;
}) {
  const tint = () => statusTint(props.tone ?? "neutral");
  const ink = () => tint() ?? color.mutedForeground;
  // A dot-only mark still needs a name for assistive tech; an explicit empty
  // accessibilityLabel stays empty (the caller asked for silence).
  const name = () => props.label || "状态";
  return (
    <View
      testID={props.testID}
      role="status"
      accessibilityLabel={props.accessibilityLabel ?? name()}
      style={[
        { flexDirection: "row", alignItems: "center", gap: space.sm },
        props.style ?? null,
      ]}
    >
      <View
        style={[
          {
            width: STATUS_DOT_SIZE,
            height: STATUS_DOT_SIZE,
            borderRadius: STATUS_DOT_SIZE / 2,
            ...corners(),
            backgroundColor: ink(),
          },
          props.dotStyle ?? null,
        ]}
      />
      <Text
        style={[
          {
            fontSize: typeScale.caption,
            fontWeight: tint() ? weight.medium : weight.regular,
            color: ink(),
            numberOfLines: 1,
          },
          props.labelStyle ?? null,
        ]}
      >
        {props.label}
      </Text>
    </View>
  );
}
