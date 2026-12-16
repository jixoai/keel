// C4 · Dialog — shadcn/ui `Dialog` (+ Header / Title / Description / Footer) on
// NSH's native `nsh/base` Dialog: Escape / backdrop / (iOS) swipe closing, the
// modal layer and its semantics are the runtime's; the kit carries the popup
// card, its fixed header, its body and the footer row.
//
// Frame: the card is a flex column — header (title / description / close), body
// (an optional fixed left nav beside the one Scroll) and footer. Only the body
// Scroll scrolls, so a long form keeps its title and actions in place. The card
// is content-sized; it shrinks against the window cap only when the body would
// pass it (or `fill` asks for the whole surface).
//
// Placement: NSH gives the dialog layer a plain `position: fixed; inset: 0`
// box with no flex parent, so the popup would land in the top-left corner. The
// native popup here is a transparent full-window flex container with
// `pointerEvents="box-none"` (presses outside the card fall through to the
// backdrop); the visible card is its single child, centered on both axes. This
// is the wrapper form the runtime supports: no transform is used, so the
// native open/close animation cannot overwrite the centering, and the card's
// width / height / scrolling are its own.
//
// Props
// | prop | type | default | notes |
// |---|---|---|---|
// | open | boolean? | true | shown while true (the app owns it) |
// | onOpenChange | (e) => void? | – | reports a close attempt: set `open` from it |
// | title / description | string? | – | header stack inside the popup |
// | children | JSX.Element? | – | the body (the only scrolling region) |
// | footer | JSX.Element? | – | fixed action row (right-aligned Buttons) |
// | nav | JSX.Element? | – | fixed left navigation inside the body |
// | navWidth | number? | 200 | the navigation column's width |
// | size | "sm" \| "default" \| "lg" | "default" | 360 / 440 / 560 px (capped at 90%) |
// | showClose | boolean? | true | an × in the corner (closes via `onOpenChange`) |
// | closeOnEscape / closeOnBackdropPress | boolean? | true | native close policy |
// | fill | boolean? | false | the card takes the surface; the body takes the rest |
// | accessibilityLabel | string? | title | what screen readers call the modal |
// | testID | string? | – | `id:` selector for tests (`-card`, `-header`, `-body`, `-scroll`, `-nav`, `-footer`, `-backdrop`) |
//
// States: open · closing (native exit) · closed (`open={false}` renders
// nothing) · with/without footer · with/without nav · content-sized · bounded
// (`maxHeight` / `fill`, the body scrolls). TUI: the popup renders as a block
// with the title/description/body text; `app.layout` reads each region.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { Scroll, safeAreaInsets, Text, View, windowSize } from "nsh";
import { Dialog as NativeDialog, Button as NativeButton } from "nsh/base";
import { Icon } from "../../icons";
import { color, radius, space, typeScale, useMotion, weight } from "../tokens";
import { disabledOpacity, focusRing, glassBlur, glassPopover } from "./styles";

export type DialogSize = "sm" | "default" | "lg";

const dialogWidth = (size: DialogSize): number => (size === "sm" ? 360 : size === "lg" ? 560 : 440);

export function Dialog(props: {
  open?: boolean;
  onOpenChange?: (event: { open: boolean; reason: "cancel" | "backdropPress" | "swipe" }) => void;
  onClose?: () => void;
  title?: string;
  description?: string;
  children?: JSX.Element;
  footer?: JSX.Element;
  /** Fixed left navigation inside the body; only the right body scrolls. */
  nav?: JSX.Element;
  /** The navigation column's width; 200 by default (nav only). */
  navWidth?: number;
  size?: DialogSize;
  showClose?: boolean;
  closeOnEscape?: boolean;
  closeOnBackdropPress?: boolean;
  /** The card takes the surface and the body takes its remaining height (a
   * fullscreen surface): a `flex: 1` child can fill the body. */
  fill?: boolean;
  maxHeight?: number;
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const insets = safeAreaInsets();
  const feedback = useMotion();
  const part = (name: string) => (props.testID !== undefined ? `${props.testID}-${name}` : undefined);
  // A max-height is not carried through NSH's style pipeline on every target.
  // The card therefore sits in a fixed-height viewport too: its own height
  // stays content-sized, and `flexShrink: 1` only lets it shrink when the
  // content would pass the cap. Short dialogs stay compact; a tall one gives
  // the body Scroll the remaining room. (`maxHeight` is what bounds the
  // viewport on the TUI, where an explicit height on a container of content
  // is not honored; `height` bounds it on the native and web hosts.)
  const cardMaxHeight = () => {
    const windowCap = Math.max(240, Math.round(windowSize().height * 0.9) - space["2xl"]);
    return props.maxHeight === undefined ? windowCap : Math.min(props.maxHeight, windowCap);
  };
  // A bounded dialog (an explicit maxHeight or fill) gets a definite card
  // height, so the body Scroll gets a definite remainder on every host. The
  // TUI does not honor flex-grow/shrink against a content-sized ancestor; the
  // explicit height is what makes header/body/footer a real column there.
  const bounded = () => props.fill === true || props.maxHeight !== undefined;
  return (
    <NativeDialog
      open={props.open ?? true}
      testID={props.testID}
      // Fade, not the native slide: the popup is the full-window centering
      // wrapper, and sliding that wrapper would move the scrim's card from the
      // bottom edge instead of floating it in place. Reduced motion asks the
      // native layer for the same enter/exit without the fade.
      animation={feedback.overlayAnimation()}
      closeOnEscape={props.closeOnEscape ?? true}
      closeOnBackdropPress={props.closeOnBackdropPress ?? true}
      onOpenChange={(event) => props.onOpenChange?.(event)}
      onClose={props.onClose}
      // The scrim: the theme's own shade at full strength (60% black in the
      // dark appearance), plus the reference's `backdrop-blur-xs` so what is
      // behind the modal visibly recedes instead of merely dimming.
      backdropStyle={{ backgroundColor: color.glassShade, backdropFilter: glassBlur("blur(4px)") }}
      backdropTestID={part("backdrop")}
      style={{
        position: "absolute",
        top: 0,
        right: 0,
        bottom: 0,
        left: 0,
        // A definite height lets the card's flex-shrink cap resolve against it
        // (a percentage cap of an inset-only box is indefinite in layout).
        height: windowSize().height,
        alignItems: "center",
        justifyContent: "center",
        paddingHorizontal: space.lg,
        paddingVertical: space["2xl"],
        // The wrapper draws nothing and only its card takes presses: a press
        // on the transparent margin is the backdrop's (close) press.
        pointerEvents: "box-none",
      }}
    >
      <View
        testID={part("viewport")}
        style={{
          width: "100%",
          // `height` bounds the native/web hosts; `maxHeight` the TUI.
          height: cardMaxHeight(),
          maxHeight: cardMaxHeight(),
          minHeight: 0,
          flexShrink: 0,
          overflow: "hidden",
          pointerEvents: "box-none",
          alignItems: "center",
          justifyContent: "center",
        }}
      >
        <View
          testID={part("card")}
          role="region"
          accessibilityLabel={props.accessibilityLabel ?? props.title}
          style={[
            {
              width: "100%",
              maxWidth: dialogWidth(props.size ?? "default"),
              minWidth: 0,
              // Content-sized; the viewport cap above only starts shrinking it
              // once the body no longer fits.
              flexShrink: 1,
              minHeight: 0,
              pointerEvents: "auto",
              flexDirection: "column",
              // Gestalt nesting: 16px outer padding frames 12px section gaps
              // (header/body/footer), which in turn frame 8px group gaps.
              gap: space.lg,
              padding: space.xl,
              // A phone's bottom safe area is inside the dialog layer; the card
              // keeps its last action above the home indicator, and the footer
              // is outside the body Scroll so it never scrolls away.
              paddingBottom: space.xl + insets().bottom,
              borderRadius: radius.xl,
              borderCurve: "continuous",
              ...glassPopover(),
              overflow: "hidden",
              // `fill` needs a definite card; an explicit `maxHeight` only
              // caps a content-sized card, so a short form stays compact and a
              // long body scrolls inside the cap. (`height` is reserved for
              // `fill`; the TUI honors the max cap on this pipeline.)
              ...(props.fill === true ? { height: cardMaxHeight() } : null),
              ...(props.maxHeight !== undefined && props.fill !== true
                ? { maxHeight: cardMaxHeight() }
                : null),
            },
            props.style ?? null,
          ]}
        >
          <View
            testID={part("header")}
            style={{ flexDirection: "column", flexShrink: 0 }}
          >
            <View style={{ flexDirection: "row", alignItems: "flex-start", gap: space.md }}>
              <View style={{ flex: 1, flexDirection: "column", gap: space.xs }}>
                {props.title !== undefined ? (
                  <Text style={{ fontSize: typeScale.lg, fontWeight: weight.semibold, color: color.popoverForeground }}>
                    {props.title}
                  </Text>
                ) : null}
                {props.description !== undefined ? (
                  <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{props.description}</Text>
                ) : null}
              </View>
              {(props.showClose ?? true) ? (
                <NativeButton
                  accessibilityLabel="关闭"
                  onPress={() => props.onOpenChange?.({ open: false, reason: "cancel" })}
                  hoverStyle={{ backgroundColor: color.hover }}
                  focusStyle={focusRing()}
                  disabledStyle={{ opacity: disabledOpacity }}
                  style={{
                    width: 24,
                    height: 24,
                    alignItems: "center",
                    justifyContent: "center",
                    borderRadius: radius.sm,
                    borderCurve: "continuous",
                  }}
                >
                  <Icon name="x" size={14} tint={color.mutedForeground} />
                </NativeButton>
              ) : null}
            </View>
          </View>
          <View
            testID={part("body")}
            style={{
              flexDirection: "row",
              ...(bounded() ? { flex: 1 } : { flexGrow: 1, flexBasis: "auto" }),
              flexShrink: 1,
              minHeight: 0,
              gap: space.lg,
            }}
          >
            {props.nav !== undefined ? (
              // Flat, not wrapped in a Scroll: the navigation stays put while
              // only the right-hand body scrolls.
              <View
                testID={part("nav")}
                style={{
                  width: props.navWidth ?? 200,
                  flexShrink: 0,
                  flexDirection: "column",
                  gap: space.md,
                }}
              >
                {props.nav}
              </View>
            ) : null}
            <Scroll
              // `-scroll` is the body's scroll target kept from the whole-card
              // Scroll; `-body` names the body region around it.
              testID={part("scroll")}
              scrollbar
              style={{
                ...(bounded() ? { flex: 1 } : { flexGrow: 1, flexBasis: "auto" }),
                flexShrink: 1,
                minWidth: 0,
                minHeight: 0,
              }}
              contentStyle={{ flexDirection: "column", gap: space.md, flexShrink: 0 }}
            >
              {props.children}
            </Scroll>
          </View>
          {props.footer !== undefined ? (
            <View
              testID={part("footer")}
              style={{
                flexDirection: "row",
                flexShrink: 0,
                // The footer is one action row: every action sits on one
                // baseline, and a narrow phone wraps a long destructive label
                // onto its own line instead of forcing it off the card.
                alignItems: "center",
                justifyContent: "flex-end",
                flexWrap: "wrap",
                columnGap: space.md,
                rowGap: space.sm,
              }}
            >
              {props.footer}
            </View>
          ) : null}
        </View>
      </View>
    </NativeDialog>
  );
}
