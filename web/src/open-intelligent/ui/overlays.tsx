// Overlays: dialog, alert dialog, drawer (sheet), popover, tooltip, hover card
// and the toast face. nsh/base owns modal focus, Escape/back, dismissal and
// placement; these wrappers paint the solid-glass surface and compose headers.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { signal, Text, View, windowSize } from "nsh";
import {
  Dialog as NativeDialog,
  Sheet as NativeSheet,
  Popover as NativePopover,
  Tooltip as NativeTooltip,
  HoverCard as NativeHoverCard,
} from "nsh/base";
import { Button, IconButton } from "./primitives";
import { Icon, type IconName } from "./icons";
import { alpha, color, radius, space, typeScale, weight } from "./tokens";
import { glassPopover, glassState, popupSurface } from "./styles";

// ---------------------------------------------------------------------------
// Dialog

export function Dialog(props: {
  open?: boolean;
  defaultOpen?: boolean;
  onOpenChange?: (open: boolean) => void;
  trigger?: JSX.Element;
  title?: string;
  description?: string;
  children?: JSX.Element;
  footer?: JSX.Element;
  size?: "sm" | "default" | "lg";
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const internal = signal(props.defaultOpen ?? false);
  const isOpen = () => props.open ?? internal();
  const setOpen = (open: boolean) => {
    if (props.open === undefined) internal.set(open);
    props.onOpenChange?.(open);
  };
  const width = () => (props.size === "sm" ? 340 : props.size === "lg" ? 560 : 440);
  return (
    <View style={{ flexDirection: "column", gap: space.sm, alignItems: "flex-start" }}>
      {props.trigger !== undefined ? (
        <View style={{ alignSelf: "flex-start" }}>
          {props.trigger}
          <View
            role="button"
            accessibilityLabel={props.title ?? "Open dialog"}
            onPress={() => setOpen(true)}
            style={{ position: "absolute", top: 0, left: 0, right: 0, bottom: 0 }}
          />
        </View>
      ) : null}
      {isOpen() ? (
        <NativeDialog
          open
          animation="fade"
          accessibilityLabel={props.title}
          accessibilityDescription={props.description}
          onOpenChange={(event: { open: boolean; reason: string }) => {
            if (!event.open) setOpen(false);
          }}
          style={{
            position: "absolute",
            top: 0,
            right: 0,
            bottom: 0,
            left: 0,
            height: windowSize().height,
            alignItems: "center",
            justifyContent: "center",
            paddingHorizontal: space.lg,
            paddingVertical: space["2xl"],
            pointerEvents: "box-none",
          }}
          backdropStyle={{ backgroundColor: color.glassShade, backdropFilter: "blur(4px)" }}
          testID={props.testID}
        >
          <View
            style={[
              {
                width: width(),
                maxWidth: "92%",
                flexDirection: "column",
                gap: space.lg,
                padding: space["2xl"],
                borderRadius: radius.xl,
                ...glassPopover(),
              },
              props.style ?? null,
            ]}
          >
            <View style={{ flexDirection: "row", alignItems: "flex-start", gap: space.md }}>
              <View style={{ flex: 1, flexDirection: "column", gap: space.xs }}>
                {props.title !== undefined ? (
                  <Text style={{ fontSize: typeScale.xl, fontWeight: weight.semibold, color: color.foreground }}>{props.title}</Text>
                ) : null}
                {props.description !== undefined ? (
                  <Text style={{ fontSize: typeScale.caption, lineHeight: 20, color: color.mutedForeground }}>{props.description}</Text>
                ) : null}
              </View>
              <IconButton icon="x" label="Close" onPress={() => setOpen(false)} />
            </View>
            {props.children}
            {props.footer !== undefined ? (
              <View style={{ flexDirection: "row", justifyContent: "flex-end", gap: space.sm }}>{props.footer}</View>
            ) : null}
          </View>
        </NativeDialog>
      ) : null}
    </View>
  );
}

export function AlertDialog(props: {
  open?: boolean;
  defaultOpen?: boolean;
  onOpenChange?: (open: boolean) => void;
  trigger?: JSX.Element;
  title: string;
  description?: string;
  confirmLabel?: string;
  cancelLabel?: string;
  destructive?: boolean;
  onConfirm?: () => void;
  onCancel?: () => void;
  icon?: IconName;
  testID?: string;
}) {
  const internal = signal(props.defaultOpen ?? false);
  const isOpen = () => props.open ?? internal();
  const close = (confirmed: boolean) => {
    if (props.open === undefined) internal.set(false);
    props.onOpenChange?.(false);
    if (confirmed) props.onConfirm?.();
    else props.onCancel?.();
  };
  return (
    <View style={{ alignItems: "flex-start" }}>
      {props.trigger !== undefined ? (
        <View style={{ alignSelf: "flex-start" }}>
          {props.trigger}
          <View
            role="button"
            accessibilityLabel={props.title}
            onPress={() => (props.open === undefined ? internal.set(true) : props.onOpenChange?.(true))}
            style={{ position: "absolute", top: 0, left: 0, right: 0, bottom: 0 }}
          />
        </View>
      ) : null}
      {isOpen() ? (
        <NativeDialog
          open
          animation="fade"
          role="alertdialog"
          accessibilityLabel={props.title}
          accessibilityDescription={props.description}
          onOpenChange={(event: { open: boolean; reason: string }) => {
            if (!event.open) close(false);
          }}
          style={{
            position: "absolute",
            top: 0,
            right: 0,
            bottom: 0,
            left: 0,
            height: windowSize().height,
            alignItems: "center",
            justifyContent: "center",
            paddingHorizontal: space.lg,
            paddingVertical: space["2xl"],
            pointerEvents: "box-none",
          }}
          backdropStyle={{ backgroundColor: color.glassShade, backdropFilter: "blur(4px)" }}
          testID={props.testID}
        >
          <View
            style={{
              width: 400,
              maxWidth: "92%",
              flexDirection: "column",
              gap: space.lg,
              padding: space["2xl"],
              borderRadius: radius.xl,
              ...glassPopover(),
            }}
          >
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
              <View
                style={{
                  width: 36,
                  height: 36,
                  borderRadius: radius.pill,
                  backgroundColor: props.destructive ? color.dangerTint : color.infoTint,
                  alignItems: "center",
                  justifyContent: "center",
                }}
              >
                <Icon
                  name={props.icon ?? (props.destructive ? "alert-circle" : "info")}
                  size={18}
                  tint={props.destructive ? color.destructive : color.info}
                />
              </View>
              <Text style={{ flex: 1, fontSize: typeScale.lg, fontWeight: weight.semibold, color: color.foreground }}>{props.title}</Text>
            </View>
            {props.description !== undefined ? (
              <Text style={{ fontSize: typeScale.caption, lineHeight: 20, color: color.mutedForeground }}>{props.description}</Text>
            ) : null}
            <View style={{ flexDirection: "row", justifyContent: "flex-end", gap: space.sm }}>
              <Button variant="ghost" label={props.cancelLabel ?? "Cancel"} onPress={() => close(false)} />
              <Button
                variant={props.destructive ? "destructive" : "solid"}
                label={props.confirmLabel ?? "Confirm"}
                onPress={() => close(true)}
              />
            </View>
          </View>
        </NativeDialog>
      ) : null}
    </View>
  );
}

// ---------------------------------------------------------------------------
// Drawer (nsh/base Sheet)

export function Drawer(props: {
  open?: boolean;
  defaultOpen?: boolean;
  onOpenChange?: (open: boolean) => void;
  trigger?: JSX.Element;
  title?: string;
  description?: string;
  children?: JSX.Element;
  footer?: JSX.Element;
  side?: "top" | "bottom" | "left" | "right";
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const internal = signal(props.defaultOpen ?? false);
  const isOpen = () => props.open ?? internal();
  const setOpen = (open: boolean) => {
    if (props.open === undefined) internal.set(open);
    props.onOpenChange?.(open);
  };
  const panelSize = (): ViewStyle =>
    props.side === "left" || props.side === "right"
      ? { width: 360, maxWidth: "92%" as const }
      : { width: "100%" as const, maxHeight: "88%" as const };
  return (
    <View style={{ alignItems: "flex-start" }}>
      {props.trigger !== undefined ? (
        <View style={{ alignSelf: "flex-start" }}>
          {props.trigger}
          <View
            role="button"
            accessibilityLabel={props.title ?? "Open drawer"}
            onPress={() => setOpen(true)}
            style={{ position: "absolute", top: 0, left: 0, right: 0, bottom: 0 }}
          />
        </View>
      ) : null}
      <NativeSheet
        open={isOpen()}
        side={props.side ?? "bottom"}
        grabber={props.side === undefined || props.side === "bottom"}
        grabberStyle={{ width: 36, height: 4, borderRadius: radius.pill, backgroundColor: color.mutedForeground, alignSelf: "center", marginTop: space.sm }}
        accessibilityLabel={props.title}
        backdropStyle={{ backgroundColor: color.glassShade }}
        popupStyle={[
          {
            ...glassPopover(),
            borderRadius: 16,
            padding: space["2xl"],
            gap: space.lg,
            flexDirection: "column",
            ...panelSize(),
          },
          props.style ?? null,
        ]}
        footer={
          props.footer !== undefined ? (
            <View style={{ flexDirection: "row", justifyContent: "flex-end", gap: space.sm, paddingTop: space.md }}>{props.footer}</View>
          ) : undefined
        }
        onOpenChange={(event: { open: boolean; reason: string }) => setOpen(event.open)}
        testID={props.testID}
      >
        <View style={{ flexDirection: "row", alignItems: "flex-start", gap: space.md }}>
          <View style={{ flex: 1, flexDirection: "column", gap: space.xs }}>
            {props.title !== undefined ? (
              <Text style={{ fontSize: typeScale.lg, fontWeight: weight.semibold, color: color.foreground }}>{props.title}</Text>
            ) : null}
            {props.description !== undefined ? (
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{props.description}</Text>
            ) : null}
          </View>
          <IconButton icon="x" label="Close" onPress={() => setOpen(false)} />
        </View>
        {props.children}
      </NativeSheet>
    </View>
  );
}

// ---------------------------------------------------------------------------
// Popover

export function Popover(props: {
  open?: boolean;
  defaultOpen?: boolean;
  onOpenChange?: (open: boolean) => void;
  trigger: JSX.Element;
  title?: string;
  description?: string;
  children?: JSX.Element;
  footer?: JSX.Element;
  placement?: "top" | "bottom" | "left" | "right";
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <NativePopover
      open={props.open}
      defaultOpen={props.defaultOpen}
      placement={props.placement ?? "bottom"}
      trigger={props.trigger}
      popupStyle={[
        {
          ...glassPopover(),
          borderRadius: radius.lg,
          padding: space.lg,
          minWidth: 220,
          maxWidth: 340,
          gap: space.md,
          flexDirection: "column",
        },
        props.style ?? null,
      ]}
      onOpenChange={(event: { open: boolean }) => props.onOpenChange?.(event.open)}
    >
      {props.title !== undefined ? (
        <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>{props.title}</Text>
      ) : null}
      {props.description !== undefined ? (
        <Text style={{ fontSize: typeScale.sm, lineHeight: 19, color: color.mutedForeground }}>{props.description}</Text>
      ) : null}
      {props.children}
      {props.footer !== undefined ? (
        <View style={{ flexDirection: "row", justifyContent: "flex-end", gap: space.sm }}>{props.footer}</View>
      ) : null}
    </NativePopover>
  );
}

// ---------------------------------------------------------------------------
// Tooltip

export function Tooltip(props: {
  content: string;
  children: JSX.Element;
  placement?: "top" | "bottom" | "left" | "right";
  shortcut?: string;
  delay?: number;
}) {
  return (
    <View
      tooltip={
        <NativeTooltip
          placement={props.placement ?? "top"}
          delay={props.delay ?? 450}
          style={{
            ...glassPopover(),
            borderRadius: radius.sm,
            paddingHorizontal: space.sm,
            paddingVertical: space.xs,
            flexDirection: "row",
            alignItems: "center",
            gap: space.sm,
          }}
        >
          <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{props.content}</Text>
          {props.shortcut !== undefined ? (
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, marginLeft: space.sm }}>{props.shortcut}</Text>
          ) : null}
        </NativeTooltip>
      }
    >
      {props.children}
    </View>
  );
}

// ---------------------------------------------------------------------------
// Hover card

export function HoverCard(props: {
  trigger: JSX.Element;
  title?: string;
  subtitle?: string;
  children?: JSX.Element;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <NativeHoverCard
      trigger={props.trigger}
      openDelay={300}
      closeDelay={180}
      popupStyle={[
        {
          ...glassPopover(),
          borderRadius: radius.lg,
          padding: space.lg,
          width: 280,
          gap: space.sm,
          flexDirection: "column",
        },
        props.style ?? null,
      ]}
    >
      {props.title !== undefined ? (
        <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>{props.title}</Text>
      ) : null}
      {props.subtitle !== undefined ? (
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{props.subtitle}</Text>
      ) : null}
      {props.children}
    </NativeHoverCard>
  );
}

// ---------------------------------------------------------------------------
// Toast face (the demo owns the stack)

export type ToastTone = "default" | "success" | "warning" | "danger" | "info";

export function Toast(props: {
  title: string;
  description?: string;
  tone?: ToastTone;
  icon?: IconName;
  action?: JSX.Element;
  onDismiss?: () => void;
  style?: StyleProp<ViewStyle>;
}) {
  const tone = () =>
    props.tone === "success" ? color.success
      : props.tone === "warning" ? color.warning
      : props.tone === "danger" ? color.destructive
      : props.tone === "info" ? color.info
      : color.foreground;
  const face = () =>
    props.tone === "success" ? color.successTint
      : props.tone === "warning" ? color.warningTint
      : props.tone === "danger" ? color.dangerTint
      : props.tone === "info" ? color.infoTint
      : color.glassState;
  return (
    <View
      role="alert"
      accessibilityLabel={`${props.title}${props.description ? `. ${props.description}` : ""}`}
      style={[
        {
          ...glassPopover(),
          width: 340,
          borderRadius: radius.lg,
          padding: space.lg,
          flexDirection: "row",
          gap: space.md,
          alignItems: "flex-start",
        },
        props.style ?? null,
      ]}
    >
      <View
        style={{
          width: 24,
          height: 24,
          borderRadius: radius.pill,
          backgroundColor: face(),
          alignItems: "center",
          justifyContent: "center",
        }}
      >
        <Icon name={props.icon ?? (props.tone === "success" ? "check-circle" : props.tone === "danger" ? "alert-circle" : "info")} size={14} tint={tone()} />
      </View>
      <View style={{ flex: 1, flexDirection: "column", gap: space.xxs }}>
        <Text style={{ fontSize: typeScale.base, fontWeight: weight.medium, color: color.foreground }}>{props.title}</Text>
        {props.description !== undefined ? (
          <Text style={{ fontSize: typeScale.sm, lineHeight: 19, color: color.mutedForeground }}>{props.description}</Text>
        ) : null}
      </View>
      {props.action}
      {props.onDismiss !== undefined ? <IconButton icon="x" label="Dismiss" size="sm" onPress={props.onDismiss} /> : null}
    </View>
  );
}

/** A small preset stack for demos: the caller keeps the list. */
export function ToastStack(props: { children?: JSX.Element; style?: StyleProp<ViewStyle> }) {
  return (
    <View style={[{ flexDirection: "column", gap: space.sm, alignItems: "flex-end" }, props.style ?? null]}>{props.children}</View>
  );
}

export { glassState, popupSurface };
