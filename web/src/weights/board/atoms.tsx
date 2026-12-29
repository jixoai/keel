// Board Weight atoms — the shared state surfaces the board Weights assemble
// from kit atoms only (issue #717, Keel-Weight). They mirror the books-shell
// atoms the board screens used, without importing a screen module: a Weight is
// built from sg/kit atoms or child Weights, never from `web/src/screens/**`.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { Clipboard, locale, Text, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import {
  Avatar,
  Badge,
  Button,
  Empty,
  Skeleton,
  ScrollArea,
  Table,
  TableBodyRow,
  TableHeaderRow,
  Td,
  Th,
  alpha,
  color,
  column,
  controlHeight,
  corners,
  font,
  lineHeight,
  radius,
  rowHeight,
  space,
  touchTarget,
  touchTargetStyle,
  touchStyle,
  typeScale,
  useMotion,
  weight,
  type BadgeVariant,
  type ButtonSize,
  tracking,
} from "../../ui/kit";
import { Icon, type IconName } from "../../ui/icons";
import { store } from "../../data/store";

export { touchStyle };

export const BOOK_PAPER_MAX_WIDTH_PX = 1040;
export const BOOK_TOUCH_PX = touchTarget;
export const BOOK_FIELD_HEIGHT_PX = controlHeight("field");
export const isMobile = (): boolean => windowSize().width <= 767;

const booksFocusStyle = (): StyleProp<ViewStyle> => ({
  outlineStyle: "solid",
  outlineWidth: 2,
  outlineColor: alpha(color.foreground, 0.65),
  outlineOffset: 0,
});

export const copyText = async (text: string): Promise<boolean> => {
  try {
    await Clipboard.writeText(text);
    return true;
  } catch {
    return false;
  }
};

export function Hairline(props: { style?: StyleProp<ViewStyle> }) {
  return <View style={[{ height: 1, alignSelf: "stretch", backgroundColor: color.border }, props.style ?? null]} />;
}

const two = (value: number): string => (value < 10 ? `0${value}` : String(value));

/** 今天 14:12 / 昨天 18:04 / 11 月 18 日 / 2026 年 1 月 4 日. */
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
  const tag = locale();
  if (at.getFullYear() === now.getFullYear()) {
    return new Intl.DateTimeFormat(tag, { month: "short", day: "numeric" }).format(at);
  }
  return new Intl.DateTimeFormat(tag, { year: "numeric", month: "short", day: "numeric" }).format(at);
};

export const firstLetter = (name: string | undefined): string => {
  const trimmed = (name ?? "").trim();
  if (!trimmed) return "?";
  return [...trimmed][0] ?? "?";
};

/** 账簿 avatar: one character on the kit's size ladder. */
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

/** The paper head: kicker, one H1, purpose sentence, facts and the actions. */
export function SheetHead(props: {
  kicker?: { icon?: IconName; text: string };
  title: string;
  leading?: JSX.Element;
  badges?: JSX.Element;
  description?: string;
  facts?: Array<{ label: string; value: string }>;
  actions?: JSX.Element;
  children?: JSX.Element;
  testID?: string;
  titleScale?: "display" | "title";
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

export function navigateAfterDialogClose(open: () => void): void {
  setTimeout(open, 100);
}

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

export function PageLoading(props: {
  rows?: number;
  label?: string;
  testID?: string;
  leading?: "avatar" | "none";
  columns?: string;
  cells?: number;
  aligns?: Array<"start" | "end">;
  shape?: "table" | "cards" | "rows";
  cardLines?: number | number[];
  avatarLines?: 1 | 2;
  cardSecondHeight?: number;
  cardIdentityGap?: number;
  cardMetaHeight?: number;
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
  const tracks = () => props.columns ?? "minmax(0, 1fr) minmax(0, 1fr) minmax(0, 1fr) 120px";
  const cells = () => props.cells ?? 4;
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
                <Each of={Array.from({ length: cells() }, (_, columnIndex) => columnIndex)} key={(columnIndex) => columnIndex}>
                  {(columnIndex) => (
                    <Td>
                      <View style={{ height: rowHeight.base, justifyContent: "center" }}>
                        <If
                          when={columnIndex() === 0 && avatar()}
                          else={bar(`skeleton-row-${index()}-bar-${columnIndex()}`, props.aligns?.[columnIndex()])}
                        >
                          <View testID={`skeleton-row-${index()}-lead`} style={{ flexDirection: "row", alignItems: "center", gap: space.sm, minWidth: 0 }}>
                            <Skeleton width={28} height={28} radius={radius.pill} accessibilityLabel={label()} />
                            <View style={{ flex: 1, minWidth: 0 }}>
                              {bar(`skeleton-row-${index()}-bar-${columnIndex()}`, props.aligns?.[columnIndex()])}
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
                  <Each of={Array.from({ length: cardLines(index()) }, (_, lineIndex) => lineIndex)} key={(lineIndex) => lineIndex}>
                    {(lineIndex) => <Skeleton width={lineIndex() === 0 ? "85%" : "70%"} height={metaHeight()} accessibilityLabel={label()} />}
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
            style={touchStyle(props.mobile === true)}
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
                style={touchStyle(props.mobile === true)}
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
                style={touchStyle(props.mobile === true)}
              />
            ) : null}
          </>
        ) : undefined
      }
    />
  );
}

export function PagePermission(props: {
  capability: string;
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
  mobile?: boolean;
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
              style={touchStyle(props.mobile === true)}
            />
            <Button
              testID="page-permission-copy"
              variant="outline"
              size={props.buttonSize}
              label={props.copyLabel ?? t("permission.page.copy")}
              accessibilityLabel={props.copyLabel ?? t("permission.page.copy")}
              onPress={copy}
              style={touchStyle(props.mobile === true)}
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
