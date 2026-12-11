// C4 · AlertDialog — shadcn/ui `AlertDialog`: a modal that interrupts and asks,
// built on the native `nsh/base` Dialog layer (Escape/backdrop policy included)
// plus the kit's Button pair, so confirm/cancel look the same everywhere.
//
// NSH note: `nsh/base` also exports a native `AlertDialog` *module* (a system
// alert shown with `AlertDialog.show(...)`, promise-based, not part of the view
// tree). This component is the tree-native equivalent (testable in TUI, styleable
// with kit tokens); the native module stays available for platform-native
// alerts.
//
// Props
// | prop | type | default | notes |
// |---|---|---|---|
// | open | boolean? | true | shown while true |
// | title / description | string? | – | the question and its explanation |
// | confirmLabel | string? | "确认" | the primary action |
// | cancelLabel | string? | "取消" | the secondary action; omit to hide it |
// | destructive | boolean? | false | the confirm runs in the destructive face |
// | size | ButtonSize? | "default" | both actions' control size (a page may pass "field") |
// | onConfirm | () => void? | – | confirm pressed (the app closes the dialog) |
// | onCancel | () => void? | – | cancel / Escape / backdrop |
// | closeOnEscape / closeOnBackdropPress | boolean? | true | native close policy |
// | accessibilityLabel | string? | title | what screen readers call the alert |
// | testID | string? | – | `id:` selector for tests |
//
// States: open · destructive open · cancel-less (single action) · closed. TUI:
// the title, description and both actions are text rows; `press` on them fires
// `onConfirm` / `onCancel`.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { Scroll, safeAreaInsets, Text, View, windowSize } from "nsh";
import { Dialog as NativeDialog } from "nsh/base";
import { Icon } from "../../icons";
import { alpha, color, radius, space, typeScale, useMotion, weight } from "../tokens";
import { Button, type ButtonSize } from "./button";
import { glassBlur, glassPopover } from "./styles";

/** Where the footer stops being one row and stacks, shadcn's `sm` (`flex-col-reverse
 * gap-2 sm:flex-row sm:justify-end`): below it the two buttons would push each
 * other off a long-labelled dialog (`取消删除密钥 <name>` and its confirm). */
const ALERT_DIALOG_FOOTER_STACK_BELOW_PX = 640;

const footerStacked = () => windowSize().width < ALERT_DIALOG_FOOTER_STACK_BELOW_PX;

/** A phone's actions are full-width rows, so they meet the 44px touch floor
 * (the desktop pair keeps the control size's own height). */
const actionStyle = () => (footerStacked() ? { height: 44, minHeight: 44 } : undefined);

export function AlertDialog(props: {
  open?: boolean;
  title?: string;
  description?: string;
  children?: JSX.Element;
  confirmLabel?: string;
  cancelLabel?: string;
  destructive?: boolean;
  size?: ButtonSize;
  onConfirm?: () => void;
  onCancel?: () => void;
  closeOnEscape?: boolean;
  closeOnBackdropPress?: boolean;
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const insets = safeAreaInsets();
  const feedback = useMotion();
  // A max-height is not carried through the style pipeline; the fixed-height
  // Scroll viewport centers short cards and scrolls a tall one.
  const cardMaxHeight = () => Math.max(200, Math.round(windowSize().height * 0.9) - space["2xl"]);
  return (
    <NativeDialog
      open={props.open ?? true}
      testID={props.testID}
      animation={feedback.overlayAnimation()}
      closeOnEscape={props.closeOnEscape ?? true}
      closeOnBackdropPress={props.closeOnBackdropPress ?? true}
      onOpenChange={() => props.onCancel?.()}
      // One scrim for every modal: the theme's shade at full strength (60%
      // black in the dark appearance) and the reference's `backdrop-blur-xs`.
      backdropStyle={{ backgroundColor: color.glassShade, backdropFilter: glassBlur("blur(4px)") }}
      // The native layer has no placement and no flex parent: the popup is a
      // transparent full-window wrapper that centers its card. `box-none`
      // leaves the margin's presses to the backdrop.
      style={{
        position: "absolute",
        top: 0,
        right: 0,
        bottom: 0,
        left: 0,
        // A definite height lets the card's own max-height resolve against it
        // (a percentage cap of an inset-only box is indefinite in layout).
        height: windowSize().height,
        alignItems: "center",
        justifyContent: "center",
        paddingHorizontal: space.lg,
        paddingVertical: space["2xl"],
        pointerEvents: "box-none",
      }}
    >
      <View
        style={{
          width: "100%",
          height: cardMaxHeight(),
          minHeight: 0,
          flexShrink: 0,
          overflow: "hidden",
          pointerEvents: "box-none",
          alignItems: "center",
          justifyContent: "center",
        }}
      >
      <Scroll
        centerContent
        style={{ flex: 1, width: "100%", pointerEvents: "box-none" }}
        contentStyle={{
          flexDirection: "column",
          alignItems: "center",
          justifyContent: "center",
          width: "100%",
          minHeight: "100%",
          pointerEvents: "none",
        }}
      >
      <View
        testID={props.testID !== undefined ? `${props.testID}-card` : undefined}
        style={[
          {
            width: "100%",
            maxWidth: 400,
            minWidth: 0,
            pointerEvents: "auto",
            flexDirection: "column",
            gap: space.lg,
            padding: space.xl,
            paddingBottom: space.xl + insets().bottom,
            borderRadius: radius.xl,
            borderCurve: "continuous",
            ...glassPopover(),
            overflow: "hidden",
          },
          props.style ?? null,
        ]}
      >
      <View
        role="alert"
        accessibilityLabel={props.accessibilityLabel ?? props.title}
        style={{ flexDirection: "column", gap: space.lg }}
      >
      <View style={{ flexDirection: "row", alignItems: "flex-start", gap: space.md }}>
        <View
          style={{
            width: 28,
            height: 28,
            borderRadius: radius.pill,
            borderCurve: "continuous",
            alignItems: "center",
            justifyContent: "center",
            backgroundColor: props.destructive ? color.dangerTint : color.infoTint,
          }}
        >
          <Icon
            name={props.destructive ? "alert" : "message"}
            size={15}
            tint={props.destructive ? color.danger : color.info}
          />
        </View>
        <View style={{ flex: 1, flexDirection: "column", gap: space.xs }}>
          {props.title !== undefined ? (
            <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.popoverForeground }}>
              {props.title}
            </Text>
          ) : null}
          {props.description !== undefined ? (
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{props.description}</Text>
          ) : null}
        </View>
      </View>
      <View style={{ flexDirection: "column", gap: space.md }}>{props.children}</View>
      <View
        style={{
          flexDirection: footerStacked() ? "column-reverse" : "row",
          // A row keeps its line only while both labels fit: a long question
          // (`确认删除密钥 <name>`) wraps the second button onto its own line
          // instead of pushing the first one out of the dialog.
          flexWrap: footerStacked() ? undefined : "wrap",
          alignItems: footerStacked() ? "stretch" : undefined,
          justifyContent: footerStacked() ? undefined : "flex-end",
          gap: footerStacked() ? space.sm : space.md,
        }}
      >
        {props.cancelLabel !== undefined ? (
          <Button
            variant="outline"
            size={props.size}
            label={props.cancelLabel}
            onPress={() => {
              props.onCancel?.();
            }}
            testID={props.testID !== undefined ? `${props.testID}-cancel` : undefined}
            style={actionStyle()}
          />
        ) : null}
        <Button
          variant={props.destructive ? "destructive" : "default"}
          size={props.size}
          label={props.confirmLabel ?? "确认"}
          onPress={props.onConfirm}
          testID={props.testID !== undefined ? `${props.testID}-confirm` : undefined}
          style={actionStyle()}
        />
      </View>
      </View>
      </View>
      </Scroll>
      </View>
    </NativeDialog>
  );
}
