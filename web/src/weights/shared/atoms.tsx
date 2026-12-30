// Shared Weight atoms — the small layout/press surfaces several Weight domains
// assemble from kit atoms only (issue #717 cleanup lane). They live under
// `weights/` (never importing a screen module): a Weight is built from sg/kit
// atoms or child Weights. The settings domain consumes them here; the books
// lane's own copy can re-export this layer when its cleanup rebases.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { Text, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import {
  Badge,
  Button,
  PANE_BREAKPOINT_TABLET_PX,
  alpha,
  color,
  space,
  touchHeightProp,
  touchTarget,
  touchTargetStyle as kitTouchTargetStyle,
  touchStyle as kitTouchStyle,
  useMotion,
  type BadgeVariant,
} from "../../ui/kit";
import { store } from "../../data/store";

export const WEIGHT_TOUCH_PX = touchTarget;

/** ≤767 (the tablet breakpoint minus one): the single-column phone layout. */
export const WEIGHT_MOBILE_MAX_WINDOW_PX = PANE_BREAKPOINT_TABLET_PX - 1;
export const isMobile = (): boolean => windowSize().width <= WEIGHT_MOBILE_MAX_WINDOW_PX;
export const touchStyle = (mobile: boolean = isMobile()): StyleProp<ViewStyle> => kitTouchStyle(mobile);
export const touchSquare = (mobile: boolean = isMobile()): StyleProp<ViewStyle> => kitTouchTargetStyle(mobile);
export { touchHeightProp };

const focusStyle = (): StyleProp<ViewStyle> => ({
  outlineStyle: "solid",
  outlineWidth: 2,
  outlineColor: alpha(color.foreground, 0.65),
  outlineOffset: 0,
});

/** The live channel's own word (settings sections are static projections: a
 * channel never opened stays live; connecting/degrading says reconnecting;
 * offline says offline). Copy comes from the shared locale keys, never a
 * hardcoded sentence. */
export function LiveBadge(props: { testID?: string }) {
  const offline = () => store.mode() === "offline";
  const status = () => store.connection().status;
  const degraded = () => !offline() && (status() === "connecting" || status() === "reconnecting");
  const label = () =>
    offline() ? t("settings.about.state.offline") : degraded() ? t("board.live.reconnecting") : t("board.live.live");
  const variant = (): BadgeVariant => (offline() ? "destructive" : degraded() ? "warning" : "success");
  const icon = () => (offline() ? "wifi-off" : degraded() ? "refresh" : "wifi");
  return <Badge testID={props.testID ?? "books-live"} variant={variant()} label={label()} icon={icon()} />;
}

/** A pressable row: the whole row is the target (≥44px), keyboard-reachable,
 * with the kit's hover/selected/focus faces. */
export function PressRow(props: {
  onPress?: () => void;
  children?: JSX.Element;
  selected?: boolean;
  disabled?: boolean;
  accessibilityLabel: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const feedback = useMotion();
  return (
    <View
      testID={props.testID}
      role="button"
      focusable={props.onPress !== undefined && !props.disabled}
      onPress={props.onPress !== undefined && !props.disabled ? props.onPress : undefined}
      accessibilityLabel={props.accessibilityLabel}
      accessibilityState={{ disabled: props.disabled === true, selected: props.selected === true }}
      hoverStyle={props.onPress !== undefined && !props.disabled ? { backgroundColor: color.hover } : undefined}
      activeStyle={props.onPress !== undefined && !props.disabled ? feedback.active(0.996, 0.92) : undefined}
      selectedStyle={{ backgroundColor: color.selected }}
      focusStyle={focusStyle()}
      style={[
        {
          flexDirection: "row",
          alignItems: "center",
          gap: space.md,
          minHeight: WEIGHT_TOUCH_PX,
          paddingHorizontal: space.sm,
          borderBottomWidth: 1,
          borderBottomColor: color.border,
        },
        feedback.transition(),
        props.disabled ? { opacity: 0.5 } : null,
        props.style ?? null,
      ]}
    >
      {props.children}
    </View>
  );
}

/** Unused-import guard: Button/Text kept for consumers that re-export atoms. */
export const atomTypes = { Button, Text };
