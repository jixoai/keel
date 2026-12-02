// Media and layout: carousel, color picker, resizable panels, scroll area.
// The blocked entries (File Input, Image Cropper) are documented in the README;
// the NSH-native alternatives are host pickers and a transform-only crop frame.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { signal, Scroll, Text, View, windowSize } from "nsh";
import {
  Carousel as NativeCarousel,
  CarouselContent as NativeCarouselContent,
  CarouselItem as NativeCarouselItem,
  CarouselNext as NativeCarouselNext,
  CarouselPrevious as NativeCarouselPrevious,
  CarouselPagination as NativeCarouselPagination,
  CarouselPaginationItem as NativeCarouselPaginationItem,
  ColorPicker as NativeColorPicker,
  ColorArea as NativeColorArea,
  ColorSlider as NativeColorSlider,
  ColorField as NativeColorField,
  ColorSwatch as NativeColorSwatch,
  ColorEyeDropper as NativeColorEyeDropper,
  ResizablePanelGroup as NativeResizablePanelGroup,
  ResizablePanel as NativeResizablePanel,
  Scrollbar as NativeScrollbar,
} from "nsh/base";
import type { ViewRef } from "nsh";
import { Icon } from "./icons";
import { IconButton } from "./primitives";
import { alpha, color, radius, space, typeScale, weight } from "./tokens";
import { glassField, glassPopover, glassStateFill } from "./styles";

// ---------------------------------------------------------------------------
// Carousel

export function Carousel(props: {
  slides: { title: string; body?: string; tone?: "brand" | "success" | "warning" | "info" }[];
  index?: number;
  defaultValue?: number;
  onChange?: (index: number) => void;
  label?: string;
  height?: number;
  style?: StyleProp<ViewStyle>;
}) {
  const tone = (index: number) => {
    const tones = ["brand", "info", "success", "warning"] as const;
    return tones[index % tones.length];
  };
  return (
    <NativeCarousel
      index={props.index}
      defaultIndex={props.defaultValue}
      accessibilityLabel={props.label ?? "Featured"}
      onChange={(event: { index: number }) => props.onChange?.(event.index)}
      style={[{ flexDirection: "column", gap: space.md }, props.style ?? null]}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        <NativeCarouselPrevious
          accessibilityLabel="Previous slide"
          style={{
            width: 28,
            height: 28,
            borderRadius: radius.pill,
            ...glassField(),
            alignItems: "center",
            justifyContent: "center",
          }}
          hoverStyle={{ backgroundColor: color.hover }}
          disabledStyle={{ opacity: 0.4 }}
        >
          <Icon name="chevron-left" size={14} tint={color.foreground} />
        </NativeCarouselPrevious>
        <NativeCarouselContent style={{ flex: 1, overflow: "hidden", borderRadius: radius.lg }}>
          {props.slides.map((slide, index) => (
            <NativeCarouselItem
              accessibilityLabel={`${index + 1} of ${props.slides.length}: ${slide.title}`}
              style={{ width: "100%" }}
            >
              <View
                style={{
                  height: props.height ?? 132,
                  borderRadius: radius.lg,
                  ...glassStateFill(),
                  padding: space.xl,
                  flexDirection: "column",
                  gap: space.sm,
                  justifyContent: "center",
                  backgroundColor: alpha(color[tone(index)], 0.1),
                  borderWidth: 1,
                  borderColor: alpha(color[tone(index)], 0.28),
                }}
              >
                <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
                  <Icon name="sparkles" size={14} tint={color[tone(index)]} />
                  <Text style={{ fontSize: typeScale.xs, color: color[tone(index)], fontWeight: weight.semibold }}>
                    SLIDE {index + 1}
                  </Text>
                </View>
                <Text style={{ fontSize: typeScale.xl, fontWeight: weight.semibold, color: color.foreground }}>{slide.title}</Text>
                {slide.body !== undefined ? (
                  <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, lineHeight: 19 }}>{slide.body}</Text>
                ) : null}
              </View>
            </NativeCarouselItem>
          ))}
        </NativeCarouselContent>
        <NativeCarouselNext
          accessibilityLabel="Next slide"
          style={{
            width: 28,
            height: 28,
            borderRadius: radius.pill,
            ...glassField(),
            alignItems: "center",
            justifyContent: "center",
          }}
          hoverStyle={{ backgroundColor: color.hover }}
          disabledStyle={{ opacity: 0.4 }}
        >
          <Icon name="chevron-right" size={14} tint={color.foreground} />
        </NativeCarouselNext>
      </View>
      <NativeCarouselPagination
        accessibilityLabel="Choose a slide"
        indicatorStyle={{ backgroundColor: color.foreground, height: 2, bottom: 0, borderRadius: radius.pill }}
        style={{ flexDirection: "row", alignItems: "center", justifyContent: "center", gap: space.xs, height: 16 }}
      >
        {props.slides.map((_, index) => (
          <NativeCarouselPaginationItem
            index={index}
            accessibilityLabel={`Slide ${index + 1}`}
            style={{ width: 20, height: 16, alignItems: "center", justifyContent: "center" }}
          >
            <View
              style={{
                width: 14,
                height: 3,
                borderRadius: radius.pill,
                backgroundColor: color.mutedForeground,
                opacity: 0.5,
              }}
            />
          </NativeCarouselPaginationItem>
        ))}
      </NativeCarouselPagination>
    </NativeCarousel>
  );
}

// ---------------------------------------------------------------------------
// Color picker

export function ColorPicker(props: {
  value?: string;
  defaultValue?: string;
  onChange?: (value: string) => void;
  label?: string;
  disabled?: boolean;
  presets?: string[];
  showEyeDropper?: boolean;
  style?: StyleProp<ViewStyle>;
}) {
  const presets = () => props.presets ?? ["#0ea5e9", "#22c55e", "#f59e0b", "#ef4444", "#a855f7", "#f8fafc"];
  return (
    <NativeColorPicker
      value={props.value}
      defaultValue={props.defaultValue ?? "#0ea5e9"}
      disabled={props.disabled}
      onChange={(event: { value: string }) => props.onChange?.(event.value)}
      style={[
        {
          width: 260,
          flexDirection: "column",
          gap: space.md,
          padding: space.md,
          borderRadius: radius.lg,
          ...glassField(),
        },
        props.style ?? null,
      ]}
    >
      <NativeColorArea
        accessibilityLabel={props.label ?? "Color area"}
        style={{ height: 132 }}
        panelStyle={{ borderRadius: radius.md }}
        thumbStyle={{ width: 14, height: 14, borderRadius: radius.pill, borderWidth: 2, borderColor: color.knob }}
        thumbClass="focus-visible:ring-2"
      />
      <NativeColorSlider
        channel="hue"
        accessibilityLabel="Hue"
        style={{ height: 22, justifyContent: "center" }}
        trackStyle={{ height: 10, borderRadius: radius.pill }}
        thumbStyle={{ width: 14, height: 14, borderRadius: radius.pill, borderWidth: 2, borderColor: color.knob }}
      />
      <NativeColorSlider
        channel="alpha"
        accessibilityLabel="Alpha"
        checkerboardColor={color.muted}
        style={{ height: 22, justifyContent: "center" }}
        trackStyle={{ height: 10, borderRadius: radius.pill }}
        thumbStyle={{ width: 14, height: 14, borderRadius: radius.pill, borderWidth: 2, borderColor: color.knob }}
      />
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        <NativeColorField
          format="hex"
          accessibilityLabel="Hex color"
          style={{
            flex: 1,
            height: 28,
            paddingHorizontal: space.sm,
            borderRadius: radius.sm,
            ...glassField(),
          }}
        />
        {props.showEyeDropper !== false ? (
          <NativeColorEyeDropper
            accessibilityLabel="Pick a color on screen"
            disabled={props.disabled}
            style={{
              width: 28,
              height: 28,
              borderRadius: radius.sm,
              ...glassStateFill(),
              alignItems: "center",
              justifyContent: "center",
            }}
            disabledStyle={{ opacity: 0.4 }}
          >
            <Icon name="pipette" size={14} tint={color.foreground} />
          </NativeColorEyeDropper>
        ) : null}
      </View>
      <View style={{ flexDirection: "row", gap: space.xs }}>
        {presets().map((preset) => (
          <NativeColorSwatch
            color={preset}
            accessibilityLabel={preset}
            style={{ width: 28, height: 24, borderRadius: radius.sm, borderWidth: 1, borderColor: color.glassEdge }}
            selectedStyle={{ outlineStyle: "solid", outlineWidth: 2, outlineColor: color.foreground }}
          />
        ))}
      </View>
    </NativeColorPicker>
  );
}

// ---------------------------------------------------------------------------
// Resizable

export function Resizable(props: {
  left: JSX.Element;
  right: JSX.Element;
  leftSize?: number;
  rightSize?: number;
  axis?: "horizontal" | "vertical";
  label?: string;
  height?: number;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <NativeResizablePanelGroup
      axis={props.axis ?? "horizontal"}
      handleAccessibilityLabel={props.label ?? "Resize panels"}
      handleStyle={{ backgroundColor: color.border, borderRadius: radius.pill }}
      handleThumbStyle={{ backgroundColor: color.mutedForeground, borderRadius: radius.pill, width: 3, height: 24 }}
      style={[
        {
          height: props.height ?? 200,
          borderRadius: radius.lg,
          ...glassField(),
          overflow: "hidden",
        },
        props.style ?? null,
      ]}
    >
      <NativeResizablePanel size={props.leftSize ?? 220} minSize={140} style={{ padding: space.lg, flexDirection: "column", gap: space.sm }}>
        {props.left}
      </NativeResizablePanel>
      <NativeResizablePanel style={{ padding: space.lg, flexDirection: "column", gap: space.sm }}>
        {props.right}
      </NativeResizablePanel>
    </NativeResizablePanelGroup>
  );
}

// ---------------------------------------------------------------------------
// Scroll area

export function ScrollArea(props: {
  children?: JSX.Element;
  height?: number;
  horizontal?: boolean;
  label?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const scrollRef: { current: ViewRef | null } = { current: null };
  return (
    <Scroll
      horizontal={props.horizontal}
      ref={(node: ViewRef) => {
        scrollRef.current = node;
      }}
      scrollbar={{
        mode: "hover",
        vertical: {
          style: { backgroundColor: "transparent", width: 10 },
          thumbStyle: { backgroundColor: alpha(color.foreground, 0.25), borderRadius: radius.pill, width: 6 },
        },
        horizontal: {
          style: { backgroundColor: "transparent", height: 10 },
          thumbStyle: { backgroundColor: alpha(color.foreground, 0.25), borderRadius: radius.pill, height: 6 },
        },
      }}
      accessibilityLabel={props.label}
      style={[
        {
          height: props.height ?? 180,
          borderRadius: radius.lg,
          ...glassStateFill(),
          padding: space.md,
        },
        props.style ?? null,
      ]}
      contentStyle={{ flexDirection: "column", gap: space.sm }}
    >
      {props.children}
    </Scroll>
  );
}

// ---------------------------------------------------------------------------
// Placeholder for entries blocked on platform APIs (File Input, Image Cropper)

export function BlockedEntry(props: { title: string; reason: string; alternative: string; icon?: JSX.Element }) {
  // NSH wraps Text at a numeric max-width, not a percentage: a long reason in
  // a card would clip at the right edge (the upstream screenshots show it).
  // The measure follows the window so narrow hosts still get a readable column.
  const textWidth = (): number => Math.max(220, Math.min(760, windowSize().width - 340));
  return (
    <View
      style={{
        flexDirection: "column",
        gap: space.xs,
        padding: space.lg,
        borderRadius: radius.lg,
        borderWidth: 1,
        borderColor: alpha(color.warning, 0.3),
        backgroundColor: color.warningTint,
        alignSelf: "stretch",
        width: "100%",
        maxWidth: 900,
        minWidth: 0,
      }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        <Icon name="alert-circle" size={16} tint={color.warning} />
        <Text style={{ flexShrink: 1, minWidth: 0, fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>{props.title}</Text>
      </View>
      <Text style={{ maxWidth: textWidth(), flexShrink: 1, minWidth: 0, fontSize: typeScale.xs, color: color.mutedForeground, lineHeight: 16 }}>{props.reason}</Text>
      <Text style={{ maxWidth: textWidth(), flexShrink: 1, minWidth: 0, fontSize: typeScale.xs, color: color.foreground, lineHeight: 16 }}>NSH-native alternative: {props.alternative}</Text>
    </View>
  );
}
