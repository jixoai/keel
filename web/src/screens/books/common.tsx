// Shared pieces of the 账簿 (books) shell — change keel-bot-identity-access,
// A4.4a.
//
// The shell's grammar: a 56px chapter band, a 280 identity index column (or the
// paper alone), a paper that is bands of rows separated by hairlines, and a
// sign-off bar for high-consequence saves. Everything here is composed from the
// kit's tokens and components; no element invents a colour, a radius or a
// control.
//
// Responsive contract (design §8): ≥1440 keeps the identity index column; 1024–
// 1439 is a full-width paper; 768–1023 folds the object summary into the paper;
// ≤767 is a single column with a 3-tab daily bottom bar (身份 / 记录 enter from
// the settings page) and 44px controls.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { Clipboard, Text, View, locale, windowSize } from "nsh";
import { t } from "nsh/i18n";
import {
  Avatar,
  Badge,
  Button,
  Empty,




  Skeleton,
  ScrollArea,
  Segmented,
  Table,
  TableBodyRow,
  TableHeaderRow,
  Td,
  Th,
  alpha,
  color,
  column,
  controlHeight,
  font,
  lineHeight,
  radius,
  rowHeight,
  space,
  touchTarget,
  touchTargetStyle as kitTouchTargetStyle,
  touchStyle as kitTouchStyle,
  typeScale,
  useMotion,
  weight,
  type BadgeVariant,
  type ButtonSize,
  corners,
  tracking,} from "../../ui/kit";
import { Icon, type IconName } from "../../ui/icons";
import { store } from "../../data/store";
import { riskLabel, type CapabilityRisk } from "../../data/permission-catalog";

// ---- measurements the shell owns ------------------------------------------

export const BOOK_BAND_HEIGHT_PX = 56;
export const BOOK_INDEX_WIDTH_PX = 280;
export const BOOK_SPINE_WIDTH_PX = 226;
export const BOOK_PAPER_MAX_WIDTH_PX = 1040;
export const BOOK_MATRIX_MAX_WIDTH_PX = 820;
export const BOOK_MOBILE_MAX_PX = 767;
export const BOOK_WIDE_MIN_PX = 1440;
export const BOOK_TOUCH_PX = touchTarget;
/** The one field height the shell's toolbars, filters and forms share: 34px on
 * a pointer layout, the 44px touch floor on a phone. A Select, an Input, a
 * range segment, a scope stamp and a form button all read this, so a row has
 * one height language instead of a ladder of 19/24/28/32/34 faces. */
export const BOOK_FIELD_HEIGHT_PX = controlHeight("field");
/** ≥1280: the records table keeps its 330px detail column; below it the same
 * detail is a right drawer so the table keeps its columns at 1024. */
export const BOOK_RECORDS_INLINE_MIN_PX = 1280;

/** ≤767: the single column with the bottom tab bar. */
export const isMobile = (): boolean => windowSize().width <= BOOK_MOBILE_MAX_PX;
/** ≥1440: the identity chapter keeps its 280px index column. */
export const isWide = (): boolean => windowSize().width >= BOOK_WIDE_MIN_PX;
/** <1024: the compact layouts (cards, a detail sheet) instead of wide tables. */
export const isNarrow = (): boolean => windowSize().width < 1024;
/** The records detail is inline (a third column) only on a wide desktop. */
export const recordsInline = (): boolean => windowSize().width >= BOOK_RECORDS_INLINE_MIN_PX;

/** A control that meets the 44px touch floor on a phone and keeps the kit's
 * own height elsewhere. A board surface inside a narrow host pane passes its
 * own `mobile` (`boardViewMobile()`) instead of the window's width. */
export const touchStyle = (mobile: boolean = isMobile()): StyleProp<ViewStyle> => kitTouchStyle(mobile);

/** A 44 × 44 square press target (a phone's icon button). */
export const touchSquare = (mobile: boolean = isMobile()): StyleProp<ViewStyle> => kitTouchTargetStyle(mobile);

/** The height of a field-row control on this layout. */
export const fieldHeight = (mobile: boolean = isMobile()): number => (mobile ? BOOK_TOUCH_PX : BOOK_FIELD_HEIGHT_PX);

/** The `height` prop for an Input/Select: `undefined` on a pointer layout (its
 * `size="field"` decides), the 44px floor on a phone. Never pass
 * `height: undefined` through `style`: NSH's later-wins merge would erase the
 * component's own height and collapse the field to its text line. */
export const fieldHeightProp = (mobile: boolean = isMobile()): number | undefined => (mobile ? BOOK_TOUCH_PX : undefined);

/** The focus ring at the kit's measured contrast (the kit's own helper is not
 * part of its public surface, so the same two values are repeated here: an
 * outline, not a shadow, and the foreground at 0.65). */
export const booksFocusStyle = (): StyleProp<ViewStyle> => ({
  outlineStyle: "solid",
  outlineWidth: 2,
  outlineColor: alpha(color.foreground, 0.65),
  outlineOffset: 0,
});

/** The live channel's own word. The books pages are static projections, so a
 * channel that was never opened is not a failure: it stays green 实时. A
 * channel that is connecting/reconnecting degrades to 重连中, and a deployment
 * whose transport is really offline says so. There is deliberately no gray
 * 「未连接」 badge on a page that never promised a stream. */
export function LiveBadge(props: { testID?: string }) {
  const offline = () => store.mode() === "offline";
  const status = () => store.connection().status;
  const degraded = () => !offline() && (status() === "connecting" || status() === "reconnecting");
  const label = () => (offline() ? "离线" : degraded() ? "重连中" : "实时");
  const variant = () => (offline() ? "destructive" : degraded() ? "warning" : "success");
  const icon = () => (offline() ? "wifi-off" : degraded() ? "refresh" : "wifi");
  return <Badge testID={props.testID ?? "books-live"} variant={variant()} label={label()} icon={icon()} />;
}

// ---- time / labels --------------------------------------------------------

const two = (value: number): string => (value < 10 ? `0${value}` : String(value));

/** 今天 14:12 / 昨天 18:04 / 11 月 18 日 / 2026 年 1 月 4 日. Built from local
 * getters (not a locale call) so every host prints the same words. */
export const formatWhen = (iso: string | undefined): string => {
  if (!iso) return "—";
  const at = new Date(iso);
  if (!Number.isFinite(at.getTime())) return "—";
  const now = new Date();
  const clock = `${two(at.getHours())}:${two(at.getMinutes())}`;
  const start = (date: Date) => new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime();
  const day = start(at);
  const today = start(now);
  const yesterday = today - 86_400_000;
  if (day === today) return t("time.today", { time: clock });
  if (day === yesterday) return t("time.yesterday", { time: clock });
  // `locale()` is the effective UI locale: it follows setLocale("en") and the
  // system's language, so a language switch changes dates without a reload.
  const tag = locale();
  if (at.getFullYear() === now.getFullYear()) {
    return new Intl.DateTimeFormat(tag, { month: "short", day: "numeric" }).format(at);
  }
  return new Intl.DateTimeFormat(tag, { year: "numeric", month: "short", day: "numeric" }).format(at);
};

/** 2026-11-02 — the one absolute date the facts use. */
export const formatDay = (iso: string | undefined): string => {
  if (!iso) return "—";
  const at = new Date(iso);
  if (!Number.isFinite(at.getTime())) return "—";
  return `${at.getFullYear()}-${two(at.getMonth() + 1)}-${two(at.getDate())}`;
};

/** 用户 / 精灵 / 服务 — the label only; `can()` decides what may be done. */
export const accountKindLabel = (kind: string | undefined): string =>
  kind === "bot"
    ? t("identity.kind.bot")
    : kind === "service"
      ? t("identity.kind.service")
      : kind === "human"
        ? t("identity.kind.human")
        : kind || t("identity.kind.unknown");

/** The avatar's letter: a Chinese name's last character reads better as a
 * mark than its pinyin initials. */
export const avatarLetter = (name: string | undefined): string => {
  const trimmed = (name ?? "").trim();
  if (!trimmed) return "?";
  const characters = [...trimmed];
  return characters[characters.length - 1] ?? "?";
};

/** A Bot/team name's first character: the mark a Bot avatar carries (客服一号 →
 * 客), not a two-character initials block that a 24px circle cannot hold. */
export const firstLetter = (name: string | undefined): string => {
  const trimmed = (name ?? "").trim();
  if (!trimmed) return "?";
  return [...trimmed][0] ?? "?";
};

/** The 账簿 avatar: one character, the same size ladder as the kit's. */
export function BookAvatar(props: { name: string; size?: "sm" | "default" | "lg" }) {
  const size = () => props.size ?? "sm";
  return (
    <Avatar
      name={props.name}
      size={size()}
      fallback={
        <Text
          style={{
            fontSize: size() === "lg" ? typeScale.base : size() === "default" ? typeScale.sm : typeScale["2xs"],
            fontWeight: weight.medium,
            color: color.mutedForeground,
          }}
        >
          {firstLetter(props.name)}
        </Text>
      }
    />
  );
}

export const copyText = async (text: string): Promise<boolean> => {
  try {
    await Clipboard.writeText(text);
    return true;
  } catch {
    return false;
  }
};

// ---- layout atoms ---------------------------------------------------------

export function Hairline(props: { style?: StyleProp<ViewStyle> }) {
  return <View style={[{ height: 1, alignSelf: "stretch", backgroundColor: color.border }, props.style ?? null]} />;
}

/** A quiet mono kicker: `04 / 身份 · 账号`. */
export function Kicker(props: { icon?: IconName; text: string; testID?: string }) {
  return (
    <View testID={props.testID} style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
      {props.icon ? <Icon name={props.icon} size={14} tint={color.mutedForeground} /> : null}
      <Text
        style={{
          fontFamily: font.mono,
          fontSize: typeScale.sm,
          letterSpacing: tracking.heading,
          color: color.mutedForeground,
        }}
      >
        {props.text}
      </Text>
    </View>
  );
}

/** The paper's head: kicker, the page's one H1, a purpose sentence, facts and
 * the primary actions. The H1 is the `title` role — 28/34, the same scale the
 * board header uses — not the 40/48 `display` scale reserved for a welcome or
 * empty-state sentence. On a phone the H1 drops to the 20/24 section scale
 * (the design's one responsive type exception); a caller that needs the title
 * scale on a phone too (the board header) asks for it explicitly. */
export function SheetHead(props: {
  kicker?: { icon?: IconName; text: string };
  title: string;
  /** A leading mark (an object's avatar) beside the title. */
  leading?: JSX.Element;
  badges?: JSX.Element;
  description?: string;
  facts?: Array<{ label: string; value: string }>;
  actions?: JSX.Element;
  children?: JSX.Element;
  testID?: string;
  /** Keep the 28/34 title scale on a phone instead of dropping to 20/24. */
  titleScale?: "display" | "title";
  /** A board surface inside a narrow host pane passes its own mobile state. */
  mobile?: boolean;
}) {
  const mobile = () => props.mobile ?? isMobile();
  const titleSize = !mobile() || props.titleScale === "title" ? typeScale["2xl"] : typeScale.section;
  const titleLineHeight = Math.round(titleSize * lineHeight.tight);
  return (
    <View testID={props.testID} style={{ flexDirection: "column", gap: space.sm, paddingBottom: space.md }}>
      {props.kicker ? <Kicker icon={props.kicker.icon} text={props.kicker.text} /> : null}
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap", minWidth: 0 }}>
        {props.leading}
        <Text
          testID={props.testID ? `${props.testID}-title` : undefined}
          style={{
            fontSize: titleSize,
            lineHeight: titleLineHeight,
            fontWeight: weight.semibold,
            color: color.foreground,
            letterSpacing: tracking.display,
          }}
        >
          {props.title}
        </Text>
        {props.badges}
        {props.actions ? (
          <View
            testID={props.testID ? `${props.testID}-actions` : undefined}
            style={{
              // A phone gives the page's primary actions their own row: the
              // title keeps its full width instead of competing with a button
              // for the same line.
              marginLeft: mobile() ? 0 : "auto",
              width: mobile() ? "100%" : undefined,
              flexBasis: mobile() ? "100%" : undefined,
              flexDirection: "row",
              alignItems: "center",
              flexWrap: "wrap",
              justifyContent: mobile() ? "flex-end" : "flex-start",
              gap: space.sm,
            }}
          >
            {props.actions}
          </View>
        ) : null}
      </View>
      {props.description !== undefined && props.description !== "" ? (
        <Text style={{ fontSize: typeScale.sm, lineHeight: Math.round(typeScale.sm * lineHeight.normal), color: color.mutedForeground }}>
          {props.description}
        </Text>
      ) : null}
      {props.facts && props.facts.length ? (
        <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.md }}>
          <Each of={props.facts} key={(fact) => fact.label}>
            {(fact) => (
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                {fact().label} <Text style={{ color: color.foreground, fontWeight: weight.medium }}>{fact().value}</Text>
              </Text>
            )}
          </Each>
        </View>
      ) : null}
      {props.children}
    </View>
  );
}

/** A band's head: number + 20px title + a right-hand note/search. */
export function BandHead(props: { num: string; title: string; right?: JSX.Element; testID?: string }) {
  return (
    <View
      testID={props.testID}
      style={{
        flexDirection: "row",
        alignItems: "flex-end",
        gap: space.md,
        paddingTop: space.xs,
        paddingBottom: space.sm,
        borderBottomWidth: 1,
        borderBottomColor: color.border,
      }}
    >
      <Text style={{ fontFamily: font.mono, fontSize: typeScale.key, letterSpacing: tracking.mono, color: color.mutedForeground, paddingBottom: space.xxs }}>
        {props.num}
      </Text>
      <Text style={{ fontSize: typeScale.section, fontWeight: weight.semibold, color: color.foreground, letterSpacing: tracking.tight }}>
        {props.title}
      </Text>
      {props.right ? (
        <View style={{ marginLeft: "auto", flexDirection: "row", alignItems: "center", gap: space.md, flexShrink: 0 }}>
          {props.right}
        </View>
      ) : null}
    </View>
  );
}

/** A label with a hairline: `权限组 ───────── 改权限请去「身份 → 权限组」`.
 * When `onNotePress` is set the note is a real link (not a tooltip), so the
 * page keeps the object's one source of truth one tap away. On a phone the
 * note wraps to its own line: a long English sentence cannot share the row
 * with the label and the hairline without running past the viewport. */
export function SectionLabel(props: { text: string; note?: string; onNotePress?: () => void; testID?: string; mobile?: boolean }) {
  const mobile = () => props.mobile ?? isMobile();
  const note = () =>
    props.note ? (
      props.onNotePress ? (
        <Button
          variant="link"
          size="sm"
          label={props.note}
          accessibilityLabel={props.note}
          onPress={props.onNotePress}
          style={mobile() ? { alignSelf: "flex-start", maxWidth: "100%", minHeight: BOOK_TOUCH_PX } : undefined}
        />
      ) : (
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{props.note}</Text>
      )
    ) : null;
  return (
    <If
      when={mobile()}
      else={
        <View testID={props.testID} style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
          <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>{props.text}</Text>
          <Hairline style={{ flex: 1 }} />
          {note()}
        </View>
      }
    >
      <View testID={props.testID} style={{ flexDirection: "column", gap: space.xs }}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
          <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>{props.text}</Text>
          <Hairline style={{ flex: 1 }} />
        </View>
        {note()}
      </View>
    </If>
  );
}

/** 账号 / 权限组 — the identity chapter's one segmented control (the index
 * column on a wide screen, the page's top row below it). */
export function IdentitySegmented(props: { section: "accounts" | "groups"; groupCount?: number }) {
  return (
    <Segmented
      testID="identity-segment"
      accessibilityLabel={t("identity.segment.label")}
      style={{ alignSelf: "stretch" }}
      items={[
        { id: "accounts", label: t("identity.segment.accounts"), testID: "identity-segment-accounts" },
        { id: "groups", label: t("identity.segment.groups"), count: props.groupCount, testID: "identity-segment-groups" },
      ]}
      value={props.section}
      onChange={(id) => store.openIdentitySection(id as "accounts" | "groups")}
    />
  );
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
      focusStyle={booksFocusStyle()}
      style={[
        {
          flexDirection: "row",
          alignItems: "center",
          gap: space.md,
          minHeight: BOOK_TOUCH_PX,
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

/** The object page's spine at ≥1024: the object's identity, its facts, the
 * in-chapter index and the primary action. It is fixed while the paper scrolls,
 * so the reader always knows whose page this is and what remains. */
export function ObjectSpine(props: {
  testID?: string;
  kicker: { icon?: IconName; text: string };
  title: string;
  subtitle?: string;
  description?: string;
  facts?: Array<{ label: string; value: string }>;
  items: Array<{ id: string; num: string; label: string; count?: string }>;
  section: string;
  onSection: (id: string) => void;
  actions?: JSX.Element;
  footer?: JSX.Element;
  testIDPrefix?: string;
}) {
  return (
    <View
      testID={props.testID ?? "object-spine"}
      style={{
        width: isWide() ? BOOK_SPINE_WIDTH_PX : column.prose,
        flexShrink: 0,
        minHeight: 0,
        flexDirection: "column",
        borderRightWidth: 1,
        borderRightColor: color.border,
        // The spine is the route's page root inside the floating card: no
        // opaque page fill, so the card surface shows through (design §4).
      }}
    >
      <ScrollArea style={{ flex: 1, minHeight: 0 }}>
        <View style={{ paddingHorizontal: space.lg, paddingTop: space.lg, paddingBottom: space.md, gap: space.sm }}>
          <Kicker icon={props.kicker.icon} text={props.kicker.text} />
          <Text
            style={{
              fontSize: typeScale["2xl"],
              lineHeight: Math.round(typeScale["2xl"] * lineHeight.tight),
              fontWeight: weight.semibold,
              color: color.foreground,
              letterSpacing: tracking.tighter,
              numberOfLines: 2,
              textOverflow: "ellipsis",
            }}
          >
            {props.title}
          </Text>
          {props.subtitle ? (
            <Text
              style={{
                fontFamily: font.mono,
                fontSize: typeScale.key,
                color: color.mutedForeground,
                numberOfLines: 1,
                textOverflow: "ellipsis",
              }}
            >
              {props.subtitle}
            </Text>
          ) : null}
          {props.description ? (
            <Text style={{ fontSize: typeScale.sm, lineHeight: Math.round(typeScale.sm * lineHeight.normal), color: color.mutedForeground }}>
              {props.description}
            </Text>
          ) : null}
          {props.facts && props.facts.length ? (
            <View style={{ flexDirection: "column", gap: space.xs, paddingTop: space.xs }}>
              <Each of={props.facts} key={(fact) => fact.label}>
                {(fact) => (
                  <View style={{ flexDirection: "row", alignItems: "baseline", gap: space.sm }}>
                    <Text style={{ width: column.fact, flexShrink: 0, fontSize: typeScale.sm, color: color.mutedForeground }}>
                      {fact().label}
                    </Text>
                    <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.sm, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                      {fact().value}
                    </Text>
                  </View>
                )}
              </Each>
            </View>
          ) : null}
          <View style={{ flexDirection: "column", gap: 0, paddingTop: space.sm }}>
            <Each of={props.items} key={(item) => item.id}>
              {(item) => {
                const active = () => props.section === item().id;
                return (
                  <View
                    testID={props.testIDPrefix ? `${props.testIDPrefix}-${item().id}` : undefined}
                    role="button"
                    focusable
                    onPress={() => props.onSection(item().id)}
                    accessibilityLabel={t("identity.common.openSection", { label: item().label })}
                    accessibilityState={{ selected: active() }}
                    hoverStyle={active() ? undefined : { backgroundColor: color.hover }}
                    focusStyle={booksFocusStyle()}
                    style={{
                      flexDirection: "row",
                      alignItems: "center",
                      gap: space.sm,
                      minHeight: rowHeight.compact,
                      paddingHorizontal: space.xs,
                      borderLeftWidth: 2,
                      borderLeftColor: active() ? color.foreground : "transparent",
                    }}
                  >
                    <Text style={{ fontFamily: font.mono, fontSize: typeScale.key, color: color.mutedForeground }}>{item().num}</Text>
                    <Text style={{ fontSize: typeScale.sm, color: active() ? color.foreground : color.mutedForeground }}>
                      {item().label}
                    </Text>
                    {item().count ? (
                      <Text
                        style={{
                          marginLeft: "auto",
                          fontFamily: font.mono,
                          fontSize: typeScale.key,
                          color: color.mutedForeground,
                        }}
                      >
                        {item().count}
                      </Text>
                    ) : null}
                  </View>
                );
              }}
            </Each>
          </View>
        </View>
      </ScrollArea>
      {props.actions || props.footer ? (
        <View style={{ padding: space.lg, paddingTop: space.md, gap: space.md, borderTopWidth: 1, borderTopColor: color.border }}>
          {props.actions}
          {props.footer}
        </View>
      ) : null}
    </View>
  );
}

/** The index page's paper: 1040 max, 32px gutters, one column. The index pages
 * are not inside the shell's `Paper` (they own their scroll view), so they use
 * this same geometry directly. */
export function PaperBody(props: { children?: JSX.Element; testID?: string }) {
  return (
    <View
      testID={props.testID}
      style={{
        width: "100%",
        maxWidth: BOOK_PAPER_MAX_WIDTH_PX,
        alignSelf: "center",
        paddingHorizontal: isMobile() ? space.lg : space["2xl"],
        paddingTop: space.lg,
        paddingBottom: space["2xl"],
        flexDirection: "column",
        gap: space.lg,
      }}
    >
      {props.children}
    </View>
  );
}

/** Navigate one task after a Dialog closes. Removing a Dialog removes its NSH
 * history entry; Player.syncHistory answers with history.go(-1), which would pop
 * a route pushed in the same turn and send the page back to its index. */
export function navigateAfterDialogClose(open: () => void): void {
  setTimeout(open, 100);
}

/** A fact line: a fixed-width key and a value. By default the value stays one
 * line; `wrap` lets a consequence sentence continue instead of clipping on a
 * phone. */
export function FactLine(props: { label: string; value: string; mono?: boolean; wrap?: boolean }) {
  return (
    <View style={{ flexDirection: "row", alignItems: "baseline", gap: space.md, minWidth: 0 }}>
      <Text style={{ width: column.idWide, flexShrink: 0, fontSize: typeScale.sm, color: color.mutedForeground }}>{props.label}</Text>
      <Text
        style={{
          flex: 1,
          minWidth: 0,
          fontSize: props.mono ? typeScale.key : typeScale.sm,
          fontFamily: props.mono ? font.mono : undefined,
          color: color.foreground,
          ...(props.wrap ? {} : { numberOfLines: 1, textOverflow: "ellipsis" }),
        }}
      >
        {props.value}
      </Text>
    </View>
  );
}

const riskVariant = (risk: CapabilityRisk): BadgeVariant =>
  risk === "critical" ? "destructive" : risk === "high" ? "warning" : "outline";

/** 常规 / 敏感 / 高危 — an independent yellow→red scale, never the amber
 * "unsaved" wash. */
export function RiskBadge(props: { risk: CapabilityRisk; testID?: string }) {
  return <Badge testID={props.testID} variant={riskVariant(props.risk)} label={riskLabel(props.risk)} />;
}

/** The 32px scope stamp: a value + chevron in a bordered box. 未授予 is a true
 * dashed ghost; a granted scope is a filled stamp; a stamp the reader cannot
 * change carries a lock instead of the chevron. */
export function ScopeStamp(props: { label: string; unset?: boolean; disabled?: boolean; onPress?: () => void; testID?: string }) {
  const unset = () => props.unset === true;
  const ink = () => (unset() ? color.mutedForeground : props.disabled ? color.mutedForeground : color.foreground);
  return (
    <View
      testID={props.testID}
      role={props.onPress ? "button" : "text"}
      focusable={props.onPress !== undefined && !props.disabled}
      onPress={props.onPress !== undefined && !props.disabled ? props.onPress : undefined}
      accessibilityLabel={`${t("identity.common.scopeA11y", { label: props.label })}${unset() && props.label !== t("identity.scope.none") ? t("identity.common.scopeUnset") : ""}${props.disabled ? t("identity.common.scopeReadonly") : ""}`}
      accessibilityState={{ disabled: props.disabled === true }}
      hoverStyle={props.onPress && !props.disabled ? { borderColor: color.ring } : undefined}
      focusStyle={booksFocusStyle()}
      style={{
        height: fieldHeight(),
        minWidth: column.label,
        paddingHorizontal: space.sm,
        flexDirection: "row",
        alignItems: "center",
        justifyContent: "space-between",
        gap: space.xs,
        borderRadius: radius.sm, ...corners(),
        borderWidth: 1,
        borderStyle: unset() ? "dashed" : "solid",
        borderColor: unset() ? color.border : props.disabled ? color.border : color.fieldEdge,
        backgroundColor: unset() ? "transparent" : color.muted,
      }}
    >
      <Text style={{ fontSize: typeScale.sm, color: ink(), numberOfLines: 1, textOverflow: "ellipsis" }}>{props.label}</Text>
      <Icon
        name={props.disabled ? "lock" : "chevron-down"}
        size={props.disabled ? 11 : 12}
        tint={unset() ? color.mutedForeground : color.mutedForeground}
      />
    </View>
  );
}

/** An inline notice: the page's next step, not a toast. */
export function StateNote(props: { tone: "info" | "warning" | "danger" | "success"; icon?: IconName; children?: JSX.Element; text?: string; testID?: string }) {
  const face = () =>
    props.tone === "danger" ? color.dangerTint : props.tone === "warning" ? color.warningTint : props.tone === "success" ? color.successTint : color.infoTint;
  const ink = () =>
    props.tone === "danger" ? color.danger : props.tone === "warning" ? color.warning : props.tone === "success" ? color.success : color.info;
  return (
    <View
      testID={props.testID}
      accessibilityLabel={props.text}
      style={{
        flexDirection: "row",
        alignItems: "flex-start",
        gap: space.md,
        padding: space.md,
        borderRadius: radius.md, ...corners(),
        backgroundColor: face(),
        borderWidth: 1,
        borderColor: alpha(ink(), 0.3),
      }}
    >
      <Icon name={props.icon ?? "info"} size={14} tint={ink()} />
      <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: space.xxs }}>
        {props.text !== undefined ? (
          <Text style={{ fontSize: typeScale.sm, lineHeight: Math.round(typeScale.sm * lineHeight.normal), color: color.foreground }}>
            {props.text}
          </Text>
        ) : null}
        {props.children}
      </View>
    </View>
  );
}

// ---- the five states ------------------------------------------------------

/** Loading: a paper-shaped skeleton whose head and rows match the table's own
 * structure (a column-label band, then one block per column on each row). A
 * single text bar is not a table skeleton: it cannot show the row rhythm the
 * real data will take. */
export function PageLoading(props: {
  rows?: number;
  label?: string;
  testID?: string;
  /** A list with an avatar column (Bots/Teams/Accounts) keeps the 28px circle;
   * Records' three-column ledger has none, so it must not draw one. */
  leading?: "avatar" | "none";
  /** The real table's own track template (`Table columns="…"`): the skeleton
   * renders the same grid, so its columns cannot drift from the loaded table. */
  columns?: string;
  /** The number of tracks in `columns` (a template's minmax() contains spaces,
   * so the row cannot be split on whitespace). */
  cells?: number;
  /** Which tracks right-align their content (a numeric header/cell). */
  aligns?: Array<"start" | "end">;
  /** A phone renders cards; an identity index column renders flat rows. */
  shape?: "table" | "cards" | "rows";
  /** Extra text lines under the card's identity row (the real card's own
   * second block: mission / model / facts). */
  cardLines?: number | number[];
  /** Identity lines inside an avatar card (a group has one; a Bot or Team has
   * a title and its muted second line). */
  avatarLines?: 1 | 2;
  /** Text metrics of the card family's own lines (title / caption / meta). */
  cardSecondHeight?: number;
  cardIdentityGap?: number;
  cardMetaHeight?: number;
  /** A board surface inside a narrow host pane passes its own mobile state. */
  mobile?: boolean;
}) {
  const mobile = () => props.mobile ?? isMobile();
  const rows = () => Math.max(5, props.rows ?? 6);
  const label = () => props.label ?? t("common.loading");
  const avatar = () => props.leading !== "none";
  const cardRows = () => Math.min(rows(), 4);
  const cardLines = (index: number): number => {
    const lines = Array.isArray(props.cardLines) ? (props.cardLines[index] ?? 0) : (props.cardLines ?? 1);
    return Math.max(0, lines);
  };
  const avatarLines = (): number => Math.max(1, props.avatarLines ?? 2);
  const secondHeight = () => props.cardSecondHeight ?? typeScale["2xs"];
  const identityGap = () => props.cardIdentityGap ?? space.md;
  const metaHeight = () => props.cardMetaHeight ?? typeScale.base;
  const shape = (): "table" | "cards" | "rows" => props.shape ?? (mobile() ? "cards" : "table");
  // A detail loader without a table template still gets four equal text
  // tracks; a list passes its real template so geometry is shared, never px.
  const tracks = () => props.columns ?? "minmax(0, 1fr) minmax(0, 1fr) minmax(0, 1fr) 120px";
  const cells = () => props.cells ?? 4;
  // Center on the row without centering horizontally: the Skeleton itself
  // stretches (alignSelf: stretch), so a fixed-height wrapper keeps its bar at
  // the track's left edge and the row's vertical middle.
  const bar = (testID: string, align: "start" | "end" = "start", height: number = rowHeight.base) => (
    <View style={{ height, alignSelf: "stretch", justifyContent: "center", alignItems: align === "end" ? "flex-end" : "flex-start" }}>
      <View style={{ width: "60%" }}>
        <Skeleton testID={testID} width="100%" height={10} accessibilityLabel={label()} />
      </View>
    </View>
  );
  return (
    <View
      testID={props.testID}
      accessibilityLabel={label()}
      style={{ flexDirection: "column", gap: space.xl, paddingVertical: space.xl }}
    >
      <If when={shape() === "rows"}>
        <View testID="skeleton-rows" style={{ flexDirection: "column", gap: space.xxs }}>
          <Each of={Array.from({ length: rows() }, (_, index) => index)} key={(index) => index}>
            {(index) => (
              <View
                testID={`skeleton-index-row-${index()}`}
                style={{
                  flexDirection: "row",
                  alignItems: "center",
                  gap: space.sm,
                  minHeight: rowHeight.index,
                  paddingHorizontal: space.sm,
                  borderBottomWidth: 1,
                  borderBottomColor: color.border,
                }}
              >
                <Skeleton width={28} height={28} radius={radius.pill} accessibilityLabel={label()} />
                <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: space.xxs }}>
                  <Skeleton width="75%" height={10} accessibilityLabel={label()} />
                  <Skeleton width="50%" height={8} accessibilityLabel={label()} />
                </View>
              </View>
            )}
          </Each>
        </View>
      </If>
      <If when={shape() === "table"}>
        <Table bare testID="skeleton-table" columns={tracks()} accessibilityLabel={label()}>
          <TableHeaderRow testID="skeleton-head">
            <Each of={Array.from({ length: cells() }, (_, index) => index)} key={(index) => index}>
              {(index) => (
                <Th align={props.aligns?.[index()]}>
                  <View testID={`skeleton-head-cell-${index()}`} style={{ width: "100%" }}>
                    {bar(`skeleton-head-bar-${index()}`, props.aligns?.[index()], rowHeight.compact)}
                  </View>
                </Th>
              )}
            </Each>
          </TableHeaderRow>
          <Each of={Array.from({ length: rows() }, (_, index) => index)} key={(index) => index}>
            {(index) => (
              <TableBodyRow testID={`skeleton-row-${index()}`}>
                <Each of={Array.from({ length: cells() }, (_, column) => column)} key={(column) => column}>
                  {(column) => (
                    <Td>
                      <View style={{ height: rowHeight.base, justifyContent: "center" }}>
                        <If
                          when={column() === 0 && avatar()}
                          else={bar(`skeleton-row-${index()}-bar-${column()}`, props.aligns?.[column()])}
                        >
                          <View testID={`skeleton-row-${index()}-lead`} style={{ flexDirection: "row", alignItems: "center", gap: space.sm, minWidth: 0 }}>
                            <Skeleton width={28} height={28} radius={radius.pill} accessibilityLabel={label()} />
                            <View style={{ flex: 1, minWidth: 0 }}>
                              {bar(`skeleton-row-${index()}-bar-${column()}`, props.aligns?.[column()])}
                            </View>
                          </View>
                        </If>
                      </View>
                    </Td>
                  )}
                </Each>
              </TableBodyRow>
            )}
          </Each>
        </Table>
      </If>
      <If when={shape() === "cards"}>
        <View testID="skeleton-cards" style={{ flexDirection: "column", gap: space.sm }}>
          <Each of={Array.from({ length: cardRows() }, (_, index) => index)} key={(index) => index}>
            {(index) => (
              <View
                testID={`skeleton-card-${index()}`}
                style={{
                  flexDirection: "column",
                  gap: space.xs,
                  padding: space.md,
                  borderRadius: radius.md,
                  ...corners(),
                  borderWidth: 1,
                  borderColor: color.border,
                  minHeight: rowHeight.tall,
                }}
              >
                <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
                  <If when={avatar()}>
                    <Skeleton testID="skeleton-card-avatar" width={28} height={28} radius={radius.pill} accessibilityLabel={label()} />
                  </If>
                  <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: avatar() ? identityGap() : 0 }}>
                    <Skeleton width={avatar() ? "60%" : "75%"} height={typeScale.base} accessibilityLabel={label()} />
                    <If when={avatarLines() > 1}>
                      <Skeleton width={avatar() ? "40%" : "55%"} height={secondHeight()} accessibilityLabel={label()} />
                    </If>
                  </View>
                  <Skeleton width={64} height={18} radius={radius.pill} accessibilityLabel={label()} />
                </View>
                <View style={{ flexDirection: "column", gap: 0 }}>
                  <Each of={Array.from({ length: cardLines(index()) }, (_, line) => line)} key={(line) => line}>
                    {(line) => <Skeleton width={line() === 0 ? "85%" : "70%"} height={typeScale.base} accessibilityLabel={label()} />}
                  </Each>
                </View>
              </View>
            )}
          </Each>
        </View>
      </If>
    </View>
  );
}

/** Error: what failed, that the reader's edits (when any) are still there, one
 * retry, and the server's request id when it answered one. A screen with its
 * own locale keys passes the labels; the defaults keep the legacy Chinese face
 * for screens that have not moved yet. */
export function PageError(props: {
  title: string;
  message: string;
  onRetry?: () => void;
  retrying?: boolean;
  requestId?: string;
  testID?: string;
  requestLabel?: string;
  retryLabel?: string;
  retryingLabel?: string;
  retryA11y?: string;
  buttonSize?: ButtonSize;
  /** A board surface inside a narrow host pane passes its own mobile state. */
  mobile?: boolean;
}) {
  return (
    <Empty
      testID={props.testID}
      accessibilityLabel={props.title}
      icon="alert"
      title={props.title}
      description={props.message}
      action={
        props.onRetry ? (
          <Button
            testID={props.testID ? `${props.testID}-retry` : undefined}
            variant="outline"
            size={props.buttonSize}
            label={props.retrying ? (props.retryingLabel ?? t("common.retrying")) : (props.retryLabel ?? t("common.retry"))}
            loading={props.retrying}
            accessibilityLabel={props.retryA11y ?? t("common.retry")}
            onPress={props.onRetry}
            style={touchStyle(props.mobile)}
          />
        ) : undefined
      }
      children={
        props.requestId ? (
          <Text style={{ fontFamily: font.mono, fontSize: typeScale.sm, color: color.mutedForeground }}>
            {props.requestLabel ?? t("common.requestId")} {props.requestId}
          </Text>
        ) : undefined
      }
    />
  );
}

/** Empty: a purpose-built invitation with the one next action. */
export function PageEmpty(props: {
  icon: IconName;
  title: string;
  description: string;
  primaryLabel?: string;
  onPrimary?: () => void;
  secondaryLabel?: string;
  onSecondary?: () => void;
  testID?: string;
  primaryTestID?: string;
  secondaryTestID?: string;
  buttonSize?: ButtonSize;
  /** A board surface inside a narrow host pane passes its own mobile state. */
  mobile?: boolean;
}) {
  return (
    <Empty
      testID={props.testID}
      accessibilityLabel={props.title}
      icon={props.icon}
      title={props.title}
      description={props.description}
      action={
        props.primaryLabel || props.secondaryLabel ? (
          <>
            {props.primaryLabel && props.onPrimary ? (
              <Button
                testID={props.primaryTestID}
                size={props.buttonSize}
                label={props.primaryLabel}
                accessibilityLabel={props.primaryLabel}
                onPress={props.onPrimary}
                style={touchStyle(props.mobile)}
              />
            ) : null}
            {props.secondaryLabel && props.onSecondary ? (
              <Button
                testID={props.secondaryTestID}
                variant="outline"
                size={props.buttonSize}
                label={props.secondaryLabel}
                accessibilityLabel={props.secondaryLabel}
                onPress={props.onSecondary}
                style={touchStyle(props.mobile)}
              />
            ) : null}
          </>
        ) : undefined
      }
    />
  );
}

/** 权限不足 (a page the reader reached without the capability). Four parts:
 * what happened, what is missing, who to ask, and the next step. A localized
 * screen passes title/description/request/backLabel/copyLabel/technicalDetail
 * and an account name; the defaults keep the legacy Chinese face. */
export function PagePermission(props: {
  /** What the page needs, in words: 「查看账号」. */
  capability: string;
  /** The technical key, shown under 技术详情 only. */
  capabilityKey?: string;
  testID?: string;
  onCopyRequest?: () => void;
  title?: string;
  description?: string;
  request?: string;
  backLabel?: string;
  copyLabel?: string;
  technicalDetail?: string;
  accountName?: string;
  buttonSize?: ButtonSize;
  /** Board permission faces inside a narrow host pane pass the runtime mobile. */
  mobile?: boolean;
  /** Override the default workspace back (the board goes through its runtime). */
  onBack?: () => void;
}) {
  const account = () => props.accountName || store.identity()?.displayName || store.identity()?.username || t("permission.page.accountFallback");
  const request = () =>
    props.request ??
    (props.capabilityKey
      ? t("permission.page.requestWithKey", { capability: props.capability, key: props.capabilityKey, account: account() })
      : t("permission.page.request", { capability: props.capability, account: account() }));
  const copy = () => {
    void copyText(request());
    props.onCopyRequest?.();
  };
  const title = () => props.title ?? t("permission.page.title");
  return (
    <Empty
      testID={props.testID ?? "page-permission"}
      accessibilityLabel={title()}
      style={{ width: "100%", maxWidth: "100%", alignSelf: "center" }}
      icon="lock"
      title={title()}
      description={
        props.description ??
        t("permission.page.description", { capability: props.capability, account: account() })
      }
      action={
        <View style={{ flexDirection: "column", alignItems: "center", gap: space.sm }}>
          <View style={{ flexDirection: "row", flexWrap: "wrap", justifyContent: "center", gap: space.sm }}>
            <Button
              testID="page-permission-back"
              size={props.buttonSize}
              label={props.backLabel ?? t("permission.page.back")}
              accessibilityLabel={props.backLabel ?? t("permission.page.back")}
              onPress={() => (props.onBack ? props.onBack() : store.openChapter("workspace"))}
              style={touchStyle(props.mobile)}
            />
            <Button
              testID="page-permission-copy"
              variant="outline"
              size={props.buttonSize}
              label={props.copyLabel ?? t("permission.page.copy")}
              accessibilityLabel={props.copyLabel ?? t("permission.page.copy")}
              onPress={copy}
              style={touchStyle(props.mobile)}
            />
          </View>
          <If when={!!props.capabilityKey}>
            <Text style={{ fontFamily: font.mono, fontSize: typeScale.sm, color: color.mutedForeground }}>
              {props.technicalDetail ?? t("permission.page.technical", { key: props.capabilityKey ?? "" })}
            </Text>
          </If>
        </View>
      }
    />
  );
}

/** 待接入: a surface whose read route has not landed. It says so, and it never
 * shows a sample row in its place. */
export function PageUnavailable(props: {
  title: string;
  description: string;
  icon?: IconName;
  testID?: string;
  action?: JSX.Element;
  children?: JSX.Element;
}) {
  return (
    <Empty
      testID={props.testID}
      accessibilityLabel={props.title}
      icon={props.icon ?? "clock"}
      title={props.title}
      description={props.description}
      action={props.action}
      children={props.children}
    />
  );
}
