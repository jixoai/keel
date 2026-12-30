// The books chapters' content helpers (S2-A #528).
//
// The global chrome and primary navigation moved to the pinned Solid Glass
// `NativeShell` (App.tsx + books/nav-model.ts). This file now owns only the
// content grammar the chapters still share: the identity index column, the
// reading paper, the back affordance and the summary band. The old
// `PrimaryNav`/`BottomBar`/`BooksChrome` shell wrappers and their row, rail
// and tab styles are gone; no Keel shell chrome remains here.
import type { JSX } from "nsh";
import { Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, color, column, space, typeScale, weight } from "../../ui/kit";
import { isMobile, Kicker, touchStyle, BOOK_PAPER_MAX_WIDTH_PX } from "./common";

export type { ChapterId } from "./nav-model";

/** 身份章节的索引列，由纸面布局决定是否显示。 */
export function IndexColumn(props: { children?: JSX.Element; testID?: string }) {
  return (
    <View testID={props.testID ?? "identity-index"} style={{
      width: column.index, flexShrink: 0, minHeight: 0, flexDirection: "column",
      borderRightWidth: 1, borderRightColor: color.border, backgroundColor: color.hoverFaint,
    }}>{props.children}</View>
  );
}

/** 管理章节的阅读纸面；布局升级留在后续 slice。 */
export function Paper(props: { children?: JSX.Element; testID?: string; maxWidth?: number }) {
  return (
    <View testID={props.testID ?? "books-paper"} style={{ flex: 1, minWidth: 0, minHeight: 0, flexDirection: "column" }}>
      <View style={{
        flex: 1, minHeight: 0, width: "100%", maxWidth: props.maxWidth ?? BOOK_PAPER_MAX_WIDTH_PX,
        alignSelf: "center", paddingHorizontal: isMobile() ? space.lg : space["2xl"],
        paddingTop: space.lg, paddingBottom: isMobile() ? space.lg : space["2xl"], flexDirection: "column",
      }}>{props.children}</View>
    </View>
  );
}

export function BackToIndex(props: { label: string; onPress: () => void }) {
  return (
    <View style={{ flexDirection: "row", alignItems: "center", paddingBottom: space.sm }}>
      <Button testID="books-back" variant="ghost" size="sm" icon="chevron-left" label={props.label}
        accessibilityLabel={t("shell.back", { label: props.label })} onPress={props.onPress} style={touchStyle()} />
    </View>
  );
}

export function SummaryBand(props: { kicker: string; title: string; facts?: string[]; actions?: JSX.Element; testID?: string }) {
  return (
    <View testID={props.testID} style={{ flexDirection: "row", alignItems: "flex-start", gap: space.md,
      paddingBottom: space.md, borderBottomWidth: 1, borderBottomColor: color.border }}>
      <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: space.xxs }}>
        <Kicker text={props.kicker} />
        <Text style={{ fontSize: isMobile() ? typeScale.section : typeScale["2xl"], fontWeight: weight.semibold,
          color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>{props.title}</Text>
        <If when={!!props.facts?.length}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{props.facts?.join(" · ") ?? ""}</Text>
        </If>
      </View>
      <If when={!!props.actions}><View style={{ flexDirection: "row", gap: space.sm, flexShrink: 0 }}>{props.actions}</View></If>
    </View>
  );
}
