// 记录 05 — change keel-bot-identity-access, A4.4a.
//
// The audit ledger's projection: one row per event, a filter bar (range, kind,
// result, free text over the actor/object), a detail panel and an export of
// exactly what is on screen. It is read-only: the ledger is the server's, this
// page never writes a second one.
//
// The read route (`GET /v1/audit/events`) has not landed; a deployment that
// answers 404/405/501 gets the 待接入 face, never a sample ledger. The
// development fixture serves the same read, so the whole surface (including
// its five states) is exercised on the fixture transport.
import { effect, keymap, platform, signal, Text, View, windowSize } from "nsh";
import { t, type TranslationKey } from "nsh/i18n";
import {
  Badge,
  Button,
  Input,
  ScrollArea,
  Segmented,
  Select,
  Sheet,
  Skeleton,
  Table,
  TableBodyRow,
  TableHeaderRow,
  Td,
  Th,
  color,
  font,
  radius,
  space,
  typeScale,
  weight,
  column,
  corners,
  overlayHeight,
  rowHeight,
} from "../../ui/kit";
import { Icon } from "../../ui/icons";
import { store } from "../../data/store";
import { botAccess } from "../../data/bots";
import { canReadRecords, identityAccess } from "../../data/identity-access";
import { capabilityLabel } from "../../data/permission-catalog";
import { Paper } from "./shell";
import { groupDisplayName, type AuditEventView, type AuditKind } from "../../data/identity";
import {
  BOOK_TOUCH_PX,
  FactLine,
  Hairline,
  PageEmpty,
  PageError,
  PageLoading,
  PagePermission,
  PageUnavailable,
  PressRow,
  SectionLabel,
  SheetHead,
  StateNote,
  copyText,
  fieldHeight,
  fieldHeightProp,
  formatWhen,
  isMobile,
  isNarrow,
  recordsInline,
  touchStyle,
} from "./common";

// The phone ledger's detail sheet: 72% of the window, never shorter than
// 520px, so the facts, the denial explanation and the related actions get one
// scroll below the header (the old 460px sheet cut Related at the footer).
/** The one track list the Records table and its loading skeleton share. */
export const RECORDS_COLUMNS = "144px minmax(0, 1fr) 104px";

const RECORD_SHEET_HEIGHT = 0.72;
const RECORD_SHEET_MIN_HEIGHT = 520;

const KIND_LABEL: Record<AuditKind, TranslationKey> = {
  login: "records.kind.login",
  grant: "records.kind.grant",
  deny: "records.kind.deny",
  "super-admin": "records.kind.superAdmin",
  relation: "records.kind.relation",
  invoke: "records.kind.invoke",
  account: "records.kind.account",
  team: "records.kind.team",
  other: "records.kind.other",
};

const RESULT_LABEL: Record<AuditEventView["result"], TranslationKey> = {
  ok: "records.result.ok",
  denied: "records.result.denied",
  error: "records.result.error",
};

const resultBadge = (event: AuditEventView) =>
  event.result === "ok" ? (
    <Badge variant="success" label={t(RESULT_LABEL.ok)} icon="check" style={{ alignSelf: "flex-start" }} />
  ) : event.result === "denied" ? (
    <Badge variant="destructive" label={t(RESULT_LABEL.denied)} icon="lock" style={{ alignSelf: "flex-start" }} />
  ) : (
    <Badge variant="destructive" label={t(RESULT_LABEL.error)} icon="alert" style={{ alignSelf: "flex-start" }} />
  );

/** A super-admin action carries its own badge: the ledger's reader must see
 * that a deployment-level role acted, not just "an admin". */
const superBadge = (event: AuditEventView) =>
  event.kind === "super-admin" ? (
    <Badge
      variant="info"
      label={t("records.kind.superAdmin")}
      accessibilityLabel={t("records.superAdminA11y")}
    />
  ) : null;

/** The one quiet word beside the record's own sentence: a super-admin marker
 * reads as part of the event, not as a second result badge stacked under the
 * result column. */
const superWord = (event: AuditEventView) =>
  event.kind === "super-admin" ? (
    <Text style={{ fontSize: typeScale.sm, color: color.info }}>{t("records.kind.superAdmin")}</Text>
  ) : null;

/** The missing key: the record's structured field first, then a `domain.key`
 * token in the sentence the server sent. */
const missingKeyOf = (event: AuditEventView): string | undefined => {
  if (event.capabilityKey) return event.capabilityKey;
  const match = (event.summary ?? "").match(/\b[a-z][a-z0-9_]*(?:\.[a-z][a-z0-9_]*)+\b/);
  return match?.[0];
};

/** The human line: the server's sentence when it sent one; otherwise the kind's
 * own word (never an invented sentence about what happened). */
const kindLabel = (kind: string): string =>
  KIND_LABEL[kind as AuditKind] !== undefined ? t(KIND_LABEL[kind as AuditKind]) : kind;

const eventText = (event: AuditEventView): string =>
  event.summary ?? (event.action ? `${kindLabel(event.kind)} · ${event.action}` : kindLabel(event.kind));

const eventActor = (event: AuditEventView): string =>
  event.actorName
    ? event.actorKind === "bot"
      ? t("records.actorBot", { name: event.actorName })
      : event.actorName
    : "—";

const eventObject = (event: AuditEventView): string =>
  event.objectName ? (event.objectType ? `${event.objectName}` : event.objectName) : "—";

const kindFilterItems = () => [
  { value: "all", title: t("records.kind.all") },
  { value: "login", title: t("records.kind.login") },
  { value: "grant", title: t("records.kind.grant") },
  { value: "deny", title: t("records.kind.deny") },
  { value: "super-admin", title: t("records.kind.superAdmin") },
  { value: "relation", title: t("records.kind.relation") },
  { value: "invoke", title: t("records.kind.invoke") },
  { value: "account", title: t("records.kind.account") },
  { value: "team", title: t("records.kind.team") },
];

const deniedCount = (): number => identityAccess.records().filter((event) => event.result === "denied").length;
const superAdminCount = (): number => identityAccess.records().filter((event) => event.kind === "super-admin").length;

const csvOf = (events: AuditEventView[]): string => {
  const escape = (value: string): string => `"${value.replace(/"/g, '""')}"`;
  const rows = [
    [
      t("records.csv.time"),
      t("records.csv.kind"),
      t("records.csv.event"),
      t("records.csv.actor"),
      t("records.csv.object"),
      t("records.csv.result"),
      t("records.csv.request"),
    ],
    ...events.map((event) => [
      event.occurredAt ?? "",
      kindLabel(event.kind),
      eventText(event),
      eventActor(event),
      eventObject(event),
      t(RESULT_LABEL[event.result]),
      event.requestId ?? "",
    ]),
  ];
  return rows.map((row) => row.map(escape).join(",")).join("\n");
};

const exportNotice = signal<{ tone: "success" | "danger"; text: string } | null>(null);
const mobileFilter = signal<"kind" | "result" | null>(null);

const kindTitleOf = (kind: string): string =>
  kindFilterItems().find((item) => item.value === kind)?.title ?? t("records.kind.all");

const resultTitleOf = (result: string): string =>
  result === "ok"
    ? t("records.result.ok")
    : result === "denied"
      ? t("records.result.denied")
      : result === "error"
        ? t("records.result.error")
        : t("records.result.all");

function FilterStamp(props: { label: string; testID: string; onPress: () => void }) {
  return (
    <View
      testID={props.testID}
      role="button"
      focusable
      onPress={props.onPress}
      accessibilityLabel={t("records.filter.stampA11y", { label: props.label })}
      style={{
        flex: 1,
        minWidth: column.label,
        height: BOOK_TOUCH_PX,
        paddingHorizontal: space.md,
        flexDirection: "row",
        alignItems: "center",
        justifyContent: "space-between",
        gap: space.xs,
        borderRadius: radius.sm, ...corners(),
        borderWidth: 1,
        borderColor: color.fieldEdge,
        backgroundColor: color.field,
      }}
    >
      <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{props.label}</Text>
      <Icon name="chevron-down" size={12} tint={color.mutedForeground} />
    </View>
  );
}

/** The phone's two filter choices as one bottom sheet (44px rows). */
function RecordsFilterSheet() {
  const open = () => mobileFilter();
  const kindItems = () => kindFilterItems();
  const resultItems = [
    { value: "all", title: t("records.result.all") },
    { value: "ok", title: t("records.result.ok") },
    { value: "denied", title: t("records.result.denied") },
    { value: "error", title: t("records.result.error") },
  ];
  const close = () => mobileFilter.set(null);
  return (
    <Sheet
      testID="records-filter-sheet"
      open={open() !== null}
      side="bottom"
      style={{ height: overlayHeight.ledger }}
      title={open() === "kind" ? t("records.filter.title.kind") : t("records.filter.title.result")}
      onOpenChange={(event) => {
        if (!event.open) close();
      }}
      footer={
        <Button
          variant="outline"
          label={t("records.filter.done")}
          accessibilityLabel={t("records.filter.doneA11y")}
          onPress={close}
          style={touchStyle()}
        />
      }
    >
      <ScrollArea style={{ flex: 1, minHeight: 0 }}>
        <Each of={open() === "kind" ? kindItems() : resultItems} key={(item) => item.value}>
          {(item) => {
            const selected = () =>
              open() === "kind" ? identityAccess.recordsKind() === item().value : identityAccess.recordsResult() === item().value;
            return (
              <PressRow
                testID={`records-filter-${item().value}`}
                accessibilityLabel={item().title}
                selected={selected()}
                onPress={() => {
                  if (open() === "kind") identityAccess.setRecordsKind(item().value);
                  else identityAccess.setRecordsResult(item().value as "all" | "ok" | "denied" | "error");
                  close();
                }}
              >
                <Text style={{ fontSize: typeScale.base, color: color.foreground }}>{item().title}</Text>
                <If when={selected()}>
                  <Icon name="check" size={14} tint={color.primary} />
                </If>
              </PressRow>
            );
          }}
        </Each>
      </ScrollArea>
    </Sheet>
  );
}

/** The records chapter. */
export function RecordsChapter() {
  const records = () => identityAccess.visibleRecords();
  const selected = () => records().find((event) => event.eventId === store.routeObjectId()) ?? null;
  const allowed = () => canReadRecords();
  // A 403 on the ledger read is the same wall as entering without the key:
  // the whole page becomes the permission face, so Export CSV and the filter
  // controls are not rendered as dead, clickable chrome above it.
  const forbidden = () => identityAccess.recordsError()?.status === 403;
  const permissionKey = () => identityAccess.recordsError()?.requiredKey ?? "audit.read";
  const quiet = () =>
    identityAccess.recordsUnavailable() ||
    identityAccess.recordsError() !== null ||
    (identityAccess.recordsLoading() && records().length === 0);
  /** The terminal's list walk: j/k move a list cursor and Enter opens it, so a
   * keyboard reader never has to Tab through three cells of every row. The
   * cursor is presentation state; the route stays the detail's only truth. */
  const recordsCursor = signal(0);
  effect(() => {
    const rows = records();
    const at = rows.findIndex((event) => event.eventId === store.routeObjectId());
    if (at >= 0) recordsCursor.set(at);
  });
  const cursor = () => {
    const rows = records();
    return rows.length ? Math.min(recordsCursor(), rows.length - 1) : 0;
  };
  const move = (delta: number) => {
    const rows = records();
    if (!rows.length) return;
    recordsCursor.set((cursor() + delta + rows.length) % rows.length);
  };
  keymap.bind("j", () => move(1), { when: "notEditing" });
  keymap.bind("down", () => move(1), { when: "notEditing" });
  keymap.bind("k", () => move(-1), { when: "notEditing" });
  keymap.bind("up", () => move(-1), { when: "notEditing" });
  keymap.bind(
    "enter",
    () => {
      const row = records()[cursor()];
      if (row) store.openRecord(row.eventId);
    },
    { when: "notEditing" },
  );
  effect(() => {
    if (allowed()) identityAccess.ensureRecords();
  });
  return (
    <View style={{ flex: 1, minHeight: 0, flexDirection: "column" }}>
      <If
        when={allowed() && !forbidden()}
        else={
          <Paper>
            <View style={{ flex: 1, minHeight: 0, justifyContent: "center" }}>
              <PagePermission capability={capabilityLabel(permissionKey())} capabilityKey={permissionKey()} />
            </View>
          </Paper>
        }
      >
        <Paper>
        <ScrollArea testID="records-page-scroll" accessibilityLabel={t("records.recordsA11y")} style={{ flex: 1, minHeight: 0 }}>
          <View style={{ flexDirection: "column", gap: space.lg }}>
            <SheetHead
              testID="records-head"
              kicker={{ icon: "activity", text: t("records.kicker") }}
              title={t("records.title")}
              badges={
                <If when={!quiet() && deniedCount() > 0}>
                  <Badge variant="destructive" label={t("records.badge.denied", { count: deniedCount() })} />
                </If>
              }
              description={t("records.description")}
              facts={
                quiet()
                  ? [{ label: t("records.fact.currentLabel"), value: "—" }]
                  : [
                      {
                        label: t("records.fact.currentLabel"),
                        value: t("records.fact.currentValue", { count: records().length }),
                      },
                      {
                        label: "",
                        value: t("records.fact.breakdown", {
                          denied: deniedCount(),
                          superAdmin: superAdminCount(),
                        }),
                      },
                    ]
              }
              actions={
                <Button
                  testID="records-export"
                  variant="outline"
                  size="field"
                  icon="download"
                  label={t("records.export")}
                  accessibilityLabel={t("records.export")}
                  disabled={quiet() || identityAccess.recordsLoading() || records().length === 0}
                  onPress={() => {
                    void copyText(csvOf(records())).then((ok) => {
                      exportNotice.set(
                        ok
                          ? { tone: "success", text: t("records.export.copied", { count: records().length }) }
                          : { tone: "danger", text: t("records.export.failed") },
                      );
                    });
                  }}
                  style={isMobile() ? { height: BOOK_TOUCH_PX, minHeight: BOOK_TOUCH_PX } : touchStyle()}
                />
              }
            />
            <If when={platform.idiom === "terminal"}>
              <View
                testID="records-keyboard-hint"
                role="button"
                focusable
                accessibilityLabel={t("records.keyboardHint")}
                onPress={() => move(1)}
                style={{ paddingVertical: space.xxs }}
              >
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{t("records.keyboardHint")}</Text>
              </View>
            </If>
            <If when={exportNotice() !== null}>
              <StateNote
                tone={exportNotice()?.tone === "success" ? "success" : "danger"}
                icon={exportNotice()?.tone === "success" ? "check" : "alert"}
                text={exportNotice()?.text ?? ""}
              />
            </If>

            <RecordsFilters />

            <If when={identityAccess.recordsUnavailable()}>
              <PageUnavailable
                testID="records-unavailable"
                icon="clock"
                title={t("records.unavailable.title")}
                description={t("records.unavailable.body")}
                action={
                  <>
                    <Button
                      label={t("records.unavailable.identity")}
                      accessibilityLabel={t("records.unavailable.identity")}
                      onPress={() => store.openChapter("identity")}
                      style={touchStyle()}
                    />
                    <Button
                      variant="outline"
                      label={t("records.unavailable.back")}
                      accessibilityLabel={t("records.unavailable.back")}
                      onPress={() => store.openChapter("workspace")}
                      style={touchStyle()}
                    />
                  </>
                }
              />
            </If>
            <If when={!identityAccess.recordsUnavailable() && identityAccess.recordsLoading() && identityAccess.records().length === 0}>
              <View style={{ flexDirection: "row", gap: space.lg, minHeight: 0 }}>
                <View style={{ flex: 1, minWidth: 0 }}>
                  <PageLoading rows={7} leading="none" columns={RECORDS_COLUMNS} cells={3} cardLines={1} testID="records-loading" />
                </View>
                {/* Desktop detail keeps its column while the ledger loads, so
                    the table does not jump 342px when the first row arrives. */}
                <If when={!isMobile()}>
                  <View
                    testID="records-loading-detail"
                    style={{ width: column.aside, flexShrink: 0, borderLeftWidth: 1, borderLeftColor: color.border, paddingLeft: space.lg }}
                  >
                    <Skeleton width="60%" height={10} accessibilityLabel={t("common.loading")} />
                  </View>
                </If>
              </View>
            </If>
            <If when={!identityAccess.recordsUnavailable() && !identityAccess.recordsLoading() && identityAccess.recordsError() !== null && identityAccess.recordsError()?.status !== 403}>
              <PageError
                title={t("records.error.title")}
                message={identityAccess.recordsError()?.message ?? ""}
                onRetry={() => void identityAccess.loadRecords()}
                retrying={identityAccess.recordsLoading()}
                requestId={identityAccess.recordsError()?.requestId}
                testID="records-error"
              />
            </If>
            <If when={!identityAccess.recordsUnavailable() && !identityAccess.recordsLoading() && identityAccess.recordsError() === null && records().length === 0}>
              <PageEmpty
                testID="records-empty"
                icon="activity"
                title={t("records.empty.title")}
                description={t("records.empty.body")}
                secondaryLabel={t("records.empty.back")}
                onSecondary={() => store.openChapter("workspace")}
              />
            </If>
            <If when={!identityAccess.recordsUnavailable() && !identityAccess.recordsLoading() && identityAccess.recordsError() === null && records().length > 0}>
              <If
                when={isNarrow()}
                else={
                  <If when={recordsInline()} else={<RecordsGrid selectedId={() => store.routeObjectId()} cursorId={() => records()[cursor()]?.eventId ?? null} inline={false} />}>
                    <RecordsGrid selectedId={() => store.routeObjectId()} cursorId={() => records()[cursor()]?.eventId ?? null} inline />
                  </If>
                }
              >
                <RecordsCards />
              </If>
            </If>
          </View>
        </ScrollArea>
        </Paper>
        <If when={!recordsInline()}>
          <RecordSheet event={() => selected()} />
        </If>
        <If when={isMobile()}>
          <RecordsFilterSheet />
        </If>
      </If>
    </View>
  );
}

function RecordsFilters() {
  const rangeItems = [
    { value: "today", title: t("records.range.today") },
    { value: "7d", title: t("records.range.7d") },
    { value: "30d", title: t("records.range.30d") },
  ];
  const resultItems = () => [
    { value: "all", title: t("records.result.all") },
    { value: "ok", title: t("records.result.ok") },
    { value: "denied", title: t("records.result.denied") },
    { value: "error", title: t("records.result.error") },
  ];
  return (
    <View style={{ flexDirection: "column", gap: space.sm }}>
      <View style={{ flexDirection: "row", gap: space.sm, alignItems: "center", flexWrap: "wrap" }}>
        <Segmented
          testID="records-range"
          accessibilityLabel={t("records.range.label")}
          itemAccessibilityPrefix={t("records.range.label")}
          size="field"
          height={fieldHeight()}
          items={rangeItems.map((item) => ({ id: item.value, label: item.title }))}
          value={identityAccess.recordsRange()}
          onSelect={(id) => identityAccess.setRecordsRange(id as "today" | "7d" | "30d")}
        />
        <If
          when={isMobile()}
          else={
            <>
              <Select
                testID="records-kind"
                size="field"
                items={kindFilterItems()}
                value={identityAccess.recordsKind()}
                onChange={(value) => identityAccess.setRecordsKind(value ?? "all")}
                accessibilityLabel={t("records.filter.kindA11y")}
                style={{ width: column.gauge }}
              />
              <Select
                testID="records-result"
                size="field"
                items={resultItems()}
                value={identityAccess.recordsResult()}
                onChange={(value) => identityAccess.setRecordsResult((value as "all" | "ok" | "denied" | "error") ?? "all")}
                accessibilityLabel={t("records.filter.resultA11y")}
                style={{ width: column.label }}
              />
            </>
          }
        >
          <FilterStamp
            label={kindTitleOf(identityAccess.recordsKind())}
            testID="records-kind-stamp"
            onPress={() => mobileFilter.set("kind")}
          />
          <FilterStamp
            label={resultTitleOf(identityAccess.recordsResult())}
            testID="records-result-stamp"
            onPress={() => mobileFilter.set("result")}
          />
        </If>
        <Input
          testID="records-search"
          value={identityAccess.recordsQuery()}
          onChange={(value) => identityAccess.recordsQuery.set(value)}
          placeholder={t("records.search.placeholder")}
          accessibilityLabel={t("records.search.placeholder")}
          size="field"
          height={fieldHeightProp()}
          style={{ flex: 1, minWidth: column.wide }}
        />
      </View>
      <Hairline />
    </View>
  );
}

function RecordsGrid(props: { selectedId: () => string | null; cursorId?: () => string | null; inline: boolean }) {
  const events = () => identityAccess.visibleRecords();
  // With a ledger on screen, the detail pane opens on the first (newest) row
  // instead of leaving 310px of empty paper; only a truly empty ledger has no
  // selection.
  const selected = () => events().find((event) => event.eventId === props.selectedId()) ?? events()[0] ?? null;
  return (
    <View style={{ flexDirection: "row", gap: space.lg, minHeight: 0 }}>
      <View style={{ flex: 1, minWidth: 0 }}>
        <Table testID="records-table" bare columns={RECORDS_COLUMNS} accessibilityLabel={t("records.table.a11y")}>
          <TableHeaderRow testID="records-table-head">
            <Th><View testID="records-head-cell-0" style={{ width: "100%", }}><Text testID="records-head-col-0" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("records.table.time")}</Text></View></Th>
            <Th><View testID="records-head-cell-1" style={{ width: "100%", }}><Text testID="records-head-col-1" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("records.table.event")}</Text></View></Th>
            <Th><View testID="records-head-cell-2" style={{ width: "100%", }}><Text testID="records-head-col-2" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("records.table.result")}</Text></View></Th>
          </TableHeaderRow>
          <Each of={events()} key={(event) => event.eventId}>
            {(event) => {
              // The detail pane opens on the first row by default, and two
              // events can share the same sentence; the row itself must say
              // which one is open. Paint every cell (not only the pressable
              // event cell) and add a left accent so the selection reads as a
              // row, like the 390 card's selected face.
              const isSelected = () => selected()?.eventId === event().eventId;
              const isCursor = () => (props.cursorId ? props.cursorId() === event().eventId : isSelected());
              const rowFill = () => (isSelected() ? { backgroundColor: color.selected } : null);
              return (
              <TableBodyRow testID={`record-row-${event().eventId}`} striped={isSelected()}>
                {/* kit-size: allow-raw-hairline the selected row's 3px accent bar */}
                <Td style={[rowFill(), isSelected() ? { borderLeftWidth: 3, borderLeftColor: color.primary } : null]}>
                  <PressRow
                    testID={`record-time-${event().eventId}`}
                    accessibilityLabel={t("records.row.openA11y", { text: eventText(event()) })}
                    onPress={() => store.openRecord(event().eventId)}
                    // The whole row opens the record: time and result are the
                    // same target as the event cell, not dead ends at 1280.
                    style={{ borderBottomWidth: 0, marginHorizontal: -space.lg, paddingHorizontal: space.lg, minHeight: rowHeight.compact, ...touchStyle() }}
                  >
                    <View style={{ flexDirection: "row", alignItems: "center", gap: space.xxs, minWidth: 0 }}>
                      {platform.idiom === "terminal" ? (
                        <Text
                          testID={isCursor() ? `record-row-marker-${event().eventId}` : undefined}
                          style={{ width: space.sm, fontFamily: font.mono, fontSize: typeScale.sm, color: color.primary }}
                        >
                          {isCursor() ? "›" : ""}
                        </Text>
                      ) : null}
                      <Text
                        testID={isSelected() ? `record-row-selected-${event().eventId}` : undefined}
                        style={{
                          flexShrink: 1,
                          fontFamily: font.mono,
                          fontSize: typeScale.sm,
                          color: color.mutedForeground,
                          numberOfLines: 1,
                        }}
                      >
                        {formatWhen(event().occurredAt)}
                      </Text>
                    </View>
                  </PressRow>
                </Td>
                <Td style={rowFill()}>
                  <PressRow
                    accessibilityLabel={t("records.row.openA11y", { text: eventText(event()) })}
                    onPress={() => store.openRecord(event().eventId)}
                    // The detail pane names the open record; the row fill lives
                    // on the cells, so the nested pressable keeps no tint of
                    // its own (a cell-only tint was the regression).
                    style={{ borderBottomWidth: 0, marginHorizontal: -space.lg, paddingHorizontal: space.lg, ...touchStyle() }}
                  >
                    <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: 1 }}>
                      <Text
                        style={{
                          minWidth: 0,
                          fontSize: typeScale.sm,
                          color: event().result === "denied" ? color.danger : color.foreground,
                          numberOfLines: 2,
                          textOverflow: "ellipsis",
                        }}
                      >
                        {eventText(event())}
                      </Text>
                      <View style={{ flexDirection: "row", alignItems: "center", flexWrap: "wrap", columnGap: space.xs, rowGap: 0, minWidth: 0 }}>
                        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                          {eventActor(event())}
                        </Text>
                        {/* kit-icon: allow-symbol-child the actor→object relation arrow is prose punctuation, not an icon */}
                        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>→</Text>
                        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                          {eventObject(event())}
                        </Text>
                        {superWord(event())}
                      </View>
                    </View>
                  </PressRow>
                </Td>
                <Td style={rowFill()}>
                  <PressRow
                    testID={`record-result-${event().eventId}`}
                    accessibilityLabel={t("records.row.openA11y", { text: eventText(event()) })}
                    onPress={() => store.openRecord(event().eventId)}
                    style={{ borderBottomWidth: 0, marginHorizontal: -space.lg, paddingHorizontal: space.lg, minHeight: rowHeight.compact, ...touchStyle() }}
                  >
                    {resultBadge(event())}
                  </PressRow>
                </Td>
              </TableBodyRow>
              );
            }}
          </Each>
        </Table>
        <View style={{ flexDirection: "row", alignItems: "center", paddingTop: space.sm, gap: space.md }}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {t("records.shown", { count: events().length })}
          </Text>
          <If when={identityAccess.recordsHasMore()}>
            <Text style={{ marginLeft: "auto", fontSize: typeScale.sm, color: color.mutedForeground }}>{t("records.more")}</Text>
          </If>
        </View>
      </View>
      <If when={props.inline}>
        <View style={{ width: column.aside, flexShrink: 0, borderLeftWidth: 1, borderLeftColor: color.border, paddingLeft: space.lg }}>
          <If
            when={selected() !== null}
            else={
              <View style={{ flexDirection: "column", gap: space.sm, paddingVertical: space.lg }}>
                <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
                  {t("records.noMatch.title")}
                </Text>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("records.noMatch.body")}</Text>
              </View>
            }
          >
            <RecordDetail event={() => selected()!} />
          </If>
        </View>
      </If>
    </View>
  );
}

function RecordDetail(props: { event: () => AuditEventView; showActions?: boolean }) {
  const event = () => props.event();
  const missingKey = () => missingKeyOf(event());
  const capability = () => (missingKey() ? capabilityLabel(missingKey()!) : undefined);
  interface RecordLink {
    label: string;
    testID: string;
    icon: "external" | "play" | "user-plus";
    run: () => void;
  }
  const objectLinks = (): RecordLink[] => {
    const objectId = event().objectId;
    const links: RecordLink[] = [];
    if (objectId) {
      switch (event().objectType) {
        case "权限组":
          links.push({ label: t("records.action.openGroup"), testID: "record-open-object", icon: "external", run: () => store.openIdentityObject("groups", objectId) });
          break;
        case "Bot":
          links.push({ label: t("records.action.openBot"), testID: "record-open-object", icon: "external", run: () => store.openBot(objectId) });
          break;
        case "账号":
          links.push({ label: t("records.action.openAccount"), testID: "record-open-object", icon: "external", run: () => store.openIdentityObject("accounts", objectId) });
          break;
        case "团队":
          links.push({ label: t("records.action.openTeam"), testID: "record-open-object", icon: "external", run: () => store.openTeam(objectId) });
          break;
        case "会话":
          links.push({
            label: t("records.action.openSession"),
            testID: "record-open-object",
            icon: "external",
            run: () => {
              store.openChapter("workspace");
              void store.openSession(objectId);
            },
          });
          break;
        default:
          break;
      }
    }
    if (event().teamId && event().runId) {
      const teamId = event().teamId!;
      const runId = event().runId!;
      links.push({ label: t("records.action.openRun"), testID: "record-open-run", icon: "play", run: () => store.openTeamRun(teamId, runId) });
    }
    if (event().objectOwnerId && event().objectType !== "账号") {
      const ownerId = event().objectOwnerId!;
      links.push({
        label: t("records.action.openOwner"),
        testID: "record-open-owner",
        icon: "user-plus",
        run: () => store.openIdentityObject("accounts", ownerId),
      });
    }
    return links;
  };
  // The record may name the object without naming its owner. Resolve a Bot or
  // account already in the reader's index so the detail still answers 「找谁」.
  const ownerName = () => {
    if (event().objectOwnerName) return event().objectOwnerName;
    if (!event().objectId) return undefined;
    if (event().objectType === "Bot") {
      const bot = botAccess.bots().find((entry) => entry.botId === event().objectId);
      const account = identityAccess.accounts().find((entry) => entry.accountId === bot?.accountId);
      return account?.displayName || account?.username;
    }
    if (event().objectType === "账号") {
      const account = identityAccess.accounts().find((entry) => entry.accountId === event().objectId);
      return account?.displayName || account?.username;
    }
    if (event().objectType === "权限组") return t("identity.group.name.superAdmin");
    return undefined;
  };
  const grantable = () => (event().grantableBy ?? []).map((name) => groupDisplayName(name));
  const grantableText = () =>
    grantable().length
      ? t("records.denial.grantable", { names: grantable().join(t("records.denial.separator")) })
      : ownerName()
        ? t("records.denial.grantable", {
            names: t("records.denial.grantableOwner", { owner: ownerName()! }),
          })
        : t("records.denial.grantable", { names: t("records.denial.grantableFallback") });
  return (
    <View testID="record-detail" style={{ flexDirection: "column", gap: space.md, paddingBottom: space.lg }}>
      <View style={{ flexDirection: "row", alignItems: "flex-start", gap: space.sm, flexWrap: "wrap" }}>
        <Text style={{ flexShrink: 1, minWidth: 0, fontSize: typeScale.caption, fontWeight: weight.semibold, color: color.foreground }}>
          {eventText(event())}
        </Text>
        {resultBadge(event())}
        {superBadge(event())}
      </View>
      <View style={{ flexDirection: "column", gap: space.sm }}>
        <SectionLabel text={t("records.detail.facts")} />
        <View style={{ flexDirection: "column", gap: space.sm }}>
          <FactLine label={t("records.fact.time")} value={formatWhen(event().occurredAt)} />
          <FactLine label={t("records.fact.type")} value={kindLabel(event().kind)} />
          <FactLine label={t("records.fact.actor")} value={eventActor(event())} />
          <FactLine label={t("records.fact.object")} value={eventObject(event())} />
          <FactLine label={t("records.fact.result")} value={t(RESULT_LABEL[event().result])} />
          <If when={!!event().requestId}>
            <FactLine label={t("records.fact.request")} value={event().requestId ?? ""} mono />
          </If>
          <If when={!!event().source}>
            <FactLine label={t("records.fact.source")} value={event().source ?? ""} mono />
          </If>
        </View>
      </View>
      <If when={event().result === "denied"}>
        <View style={{ flexDirection: "column", gap: space.sm }}>
          <SectionLabel text={t("records.detail.denial")} />
          <StateNote testID="record-denied-reason" tone="danger" icon="lock" text={t("records.denial.body")}>
            <View style={{ flexDirection: "column", gap: space.xs, paddingTop: space.xs }}>
              <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>
                {missingKey()
                  ? t("records.denial.capability", {
                      capability: capability() ?? missingKey()!,
                      key: missingKey()!,
                    })
                  : t("records.denial.capabilityNone")}
              </Text>
              <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>
                {t("records.denial.owner", {
                  owner: ownerName() || t("records.denial.ownerNone"),
                })}
              </Text>
              <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{grantableText()}</Text>
            </View>
          </StateNote>
        </View>
      </If>
      <If when={props.showActions !== false}>
        <View style={{ flexDirection: "column", gap: space.sm }}>
          <SectionLabel text={t("records.detail.related")} />
          <View style={{ flexDirection: "row", gap: space.sm, flexWrap: "wrap" }}>
            <Each of={objectLinks()} key={(link) => link.testID}>
              {(link) => (
                <Button
                  testID={link().testID}
                  variant="outline"
                  size="sm"
                  icon={link().icon}
                  label={link().label}
                  accessibilityLabel={link().label}
                  onPress={() => link().run()}
                  style={touchStyle()}
                />
              )}
            </Each>
            <If when={!!event().requestId}>
              <Button
                variant="outline"
                size="sm"
                icon="copy"
                label={t("records.action.copyRequest")}
                accessibilityLabel={t("records.action.copyRequestA11y")}
                onPress={() => void copyText(event().requestId ?? "")}
                style={touchStyle()}
              />
            </If>
            <Button
              variant="link"
              size="sm"
              label={t("records.action.filterActor")}
              accessibilityLabel={t("records.action.filterActorA11y")}
              onPress={() => identityAccess.recordsQuery.set(event().actorName ?? "")}
              style={touchStyle()}
            />
          </View>
        </View>
      </If>
    </View>
  );
}

function RecordsCards() {
  const events = () => identityAccess.visibleRecords();
  return (
    <View style={{ flexDirection: "column", gap: space.sm }}>
      <Each of={events()} key={(event) => event.eventId}>
        {(event) => (
          <PressRow
            testID={`record-card-${event().eventId}`}
            accessibilityLabel={t("records.row.openA11y", { text: eventText(event()) })}
            selected={store.routeObjectId() === event().eventId}
            onPress={() => store.openRecord(event().eventId)}
            style={{
              flexDirection: "column",
              alignItems: "stretch",
              gap: space.xs,
              padding: space.md,
              borderRadius: radius.md, ...corners(),
              borderWidth: 1,
              borderColor: color.border,
              minHeight: rowHeight.tall,
            }}
          >
            <View style={{ flexDirection: "row", alignItems: "flex-start", gap: space.sm }}>
              <Text
                style={{
                  flex: 1,
                  minWidth: 0,
                  fontSize: typeScale.sm,
                  color: event().result === "denied" ? color.danger : color.foreground,
                  numberOfLines: 2,
                  textOverflow: "ellipsis",
                }}
              >
                {eventText(event())}
              </Text>
              {resultBadge(event())}
            </View>
            <View style={{ flexDirection: "row", alignItems: "center", flexWrap: "wrap", columnGap: space.xs, rowGap: 0, minWidth: 0 }}>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                {t("records.card.meta", {
                  when: formatWhen(event().occurredAt),
                  actor: eventActor(event()),
                  object: eventObject(event()),
                })}
              </Text>
              {superWord(event())}
            </View>
          </PressRow>
        )}
      </Each>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, paddingTop: space.xs }}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("records.shown", { count: events().length })}
        </Text>
        <If when={identityAccess.recordsHasMore()}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("records.more")}</Text>
        </If>
      </View>
    </View>
  );
}

/** The phone's detail: a bottom sheet over the list (the row stays visible
 * behind it); closing clears the choice without changing the filters. */
function RecordSheet(props: { event: () => AuditEventView | null }) {
  return (
    <Sheet
      testID="record-sheet"
      open={props.event() !== null}
      side={isMobile() || isNarrow() ? "bottom" : "right"}
      style={
        isMobile() || isNarrow()
          ? {
              // The ledger's detail is taller than a filter sheet: facts,
              // denial explanation and related actions need one scroll below
              // the header. 72% of the window keeps the footer above the home
              // indicator and gives the last section room at 844px.
              height: Math.max(RECORD_SHEET_MIN_HEIGHT, Math.round(windowSize().height * RECORD_SHEET_HEIGHT)),
              maxHeight: "80%",
            }
          : undefined
      }
      title={t("records.detail.title")}
      onOpenChange={(event) => {
        if (!event.open) store.openRecord(null);
      }}
      footer={
        <Button
          variant="outline"
          label={t("common.close")}
          accessibilityLabel={t("records.detail.closeA11y")}
          onPress={() => store.openRecord(null)}
          style={touchStyle()}
        />
      }
    >
      <ScrollArea style={{ flex: 1, minHeight: 0 }}>
        <If when={props.event() !== null}>
          <RecordDetail event={() => props.event() as AuditEventView} />
        </If>
      </ScrollArea>
    </Sheet>
  );
}
