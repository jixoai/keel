// L · ConversationColumn — one centered editorial reading surface, aligned with
// the transcript and its floating composer. Utility facts remain an opt-in pane.
//
// The visual contract is intentionally stable across viewport widths: up to
// 720px for prose, 32px desktop breathing room at 864px+, and the 390px host's
// 20px outer gutter. The 1280px shell no longer reserves the 384px inline rail
// or shifts the reading surface left: those constraints made a chat layout read
// like a dashboard rather than an editorial canvas.
//
// Breakpoints are read from `windowSize()` because NSH has no container query;
// a split-pane consumer passes its measured pane width explicitly.

import type { JSX, StyleProp, ViewStyle } from "nsh";
import { Scroll, Text, View, windowSize } from "nsh";
import { color, radius as kitRadius, typeScale, zIndex } from "../tokens";

/** One editorial measure for both welcome and transcript, across desktop widths. */
export const CONVERSATION_DRAFT_MAX_WIDTH_PX = 720;
/** The transcript does not expand with the shell; utility facts live in the pane. */
export const CONVERSATION_MEDIUM_MAX_WIDTH_PX = 720;
/** A reading column stays composed even when the viewport grows. */
export const CONVERSATION_WIDE_MAX_WIDTH_PX = 720;
/** The medium breakpoint (`@min-[864px]/conversation`). */
export const CONVERSATION_MEDIUM_MIN_VIEWPORT_PX = 864;
/** The wide breakpoint, where the rail becomes inline and the column shifts. */
export const CONVERSATION_WIDE_MIN_VIEWPORT_PX = 1280;
/** The leftward shift that makes room for the rail (`-translate-x-42`). */
export const CONVERSATION_WIDE_OFFSET_PX = 0;
/** `w-80`: the inline rail. */
export const CONVERSATION_STATUS_RAIL_WIDTH_PX = 320;
/** `max-h-[min(64dvh,32rem)]`: the rail's own ceiling (32rem). */
export const CONVERSATION_STATUS_RAIL_MAX_HEIGHT_PX = 512;
/** The rail's distance from the pane's right/top edges (`right-3 top-3`). */
export const CONVERSATION_STATUS_RAIL_INSET_PX = 12;

/** The 6rem/24rem insets: each side's padding, which is what keeps a narrow
 * enough pane from letting the column touch its edges (the reference's
 * `w-[calc(100%_-_6rem)]` / `w-[calc(100%_-_24rem)]`). */
export function conversationColumnInsetPx(event: {
  draft: boolean;
  windowWidthPx: number;
}): number {
  if (event.windowWidthPx < CONVERSATION_MEDIUM_MIN_VIEWPORT_PX) return 0;
  return event.draft ? 0 : 32;
}

/** The column's ceiling, or `null` for "full width" (the reference's `w-full`
 * under 864px). */
export function conversationColumnMaxWidthPx(event: {
  draft: boolean;
  windowWidthPx: number;
}): number | null {
  if (event.draft) return CONVERSATION_DRAFT_MAX_WIDTH_PX;
  if (event.windowWidthPx >= CONVERSATION_WIDE_MIN_VIEWPORT_PX)
    return CONVERSATION_WIDE_MAX_WIDTH_PX;
  if (event.windowWidthPx >= CONVERSATION_MEDIUM_MIN_VIEWPORT_PX)
    return CONVERSATION_MEDIUM_MAX_WIDTH_PX;
  return null;
}

/** The column's leftward shift: 168px only in the wide, non-draft layout of a
 * pane that actually carries an inline status rail. The reference keys the
 * offset off the status panel's layout and returns none for `"none"`
 * (`getConversationStatusPanelOffsetClassName`, conversationLayout.ts:43-50);
 * without a rail the shift would move the column 168px off the pane's centre
 * for a rail that is not there. */
export function conversationColumnOffsetPx(event: {
  draft: boolean;
  windowWidthPx: number;
  /** An inline status rail shares this pane's width budget (default `true`,
   * the reference's layout). A pane without one passes `false`. */
  rail?: boolean;
}): number {
  return !event.draft && (event.rail ?? true) && event.windowWidthPx >= CONVERSATION_WIDE_MIN_VIEWPORT_PX
    ? -CONVERSATION_WIDE_OFFSET_PX
    : 0;
}

export interface ConversationColumnProps {
  /** The draft/empty state: `max-w-2xl`, no shift (the reference's centered
   * draft layout). */
  draft?: boolean;
  /** The pane has an inline status rail in its width budget (default `true`):
   * the 1280px layout then shifts the column left by 168px to make room for it.
   * Pass `false` for a pane whose status surface is not an inline rail (a
   * side pane, a chip), and the column stays centred. */
  rail?: boolean;
  /** A viewport width other than the window's (a gallery or a test). */
  windowWidthPx?: number;
  children: JSX.Element;
  style?: StyleProp<ViewStyle>;
  testID?: string;
}

/** The centered column the conversation's messages, header and composer
 * align to. */
export function ConversationColumn(props: ConversationColumnProps) {
  const viewportWidthPx = () => props.windowWidthPx ?? windowSize().width;
  const geometry = () => ({
    draft: props.draft ?? false,
    windowWidthPx: viewportWidthPx(),
    rail: props.rail ?? true,
  });
  return (
    <View
      testID={props.testID}
      style={[
        {
          width: "100%",
          flexDirection: "column",
          paddingHorizontal: conversationColumnInsetPx(geometry()),
        },
        props.style ?? null,
      ]}
    >
      <View
        style={{
          width: "100%",
          maxWidth: conversationColumnMaxWidthPx(geometry()) ?? undefined,
          marginHorizontal: "auto",
          translate: [conversationColumnOffsetPx(geometry()), 0],
        }}
      >
        {props.children}
      </View>
    </View>
  );
}

export interface ConversationStatusRailProps {
  /** `auto` (the default): the 320px rail from 1280px up, the compact chip
   * below it. `inline` / `mini` force one of the two. */
  variant?: "auto" | "inline" | "mini";
  /** The chip's headline (mini only; the rail shows its children). */
  label?: string;
  children?: JSX.Element;
  style?: StyleProp<ViewStyle>;
  testID?: string;
}

/** The conversation's status surface: a rail pinned to the pane's top right
 * from 1280px up, a compact chip under it. Render it inside a positioned
 * container (the pane), next to the column. */
export function ConversationStatusRail(props: ConversationStatusRailProps) {
  const inline = () =>
    props.variant === "inline" ||
    (props.variant !== "mini" && windowSize().width >= CONVERSATION_WIDE_MIN_VIEWPORT_PX);
  return (
    <If
      when={inline()}
      else={
        <View
          testID={props.testID}
          style={[
            {
              flexDirection: "row",
              alignItems: "center",
              gap: 6,
              height: 34,
              paddingHorizontal: 12,
              borderRadius: kitRadius.pill,
              borderCurve: "continuous",
              borderWidth: 1,
              borderColor: color.border,
              backgroundColor: color.panel,
              maxWidth: CONVERSATION_STATUS_RAIL_WIDTH_PX,
            },
            props.style ?? null,
          ]}
        >
          <If when={props.label}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
              {props.label ?? ""}
            </Text>
          </If>
          {props.children}
        </View>
      }
    >
      <View
        testID={props.testID}
        style={[
          {
            position: "absolute",
            top: CONVERSATION_STATUS_RAIL_INSET_PX,
            right: CONVERSATION_STATUS_RAIL_INSET_PX,
            width: CONVERSATION_STATUS_RAIL_WIDTH_PX,
            maxHeight: CONVERSATION_STATUS_RAIL_MAX_HEIGHT_PX,
            borderRadius: kitRadius.lg,
            borderCurve: "continuous",
            borderWidth: 1,
            borderColor: color.popoverEdge,
            backgroundColor: color.popover,
            padding: 12,
            zIndex: zIndex.content,
          },
          props.style ?? null,
        ]}
      >
        <Scroll style={{ flexGrow: 1 }}>{props.children}</Scroll>
      </View>
    </If>
  );
}
