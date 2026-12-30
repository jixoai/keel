// 04 身份 · 账号 — change keel-bot-identity-access, A4.4a.
//
// The index answers "who is here, what kind, in which groups, usable?" and the
// account page answers "what can this person do, and where does it come
// from?" — read-only, because authority is granted in a permission group (one
// concept, one entry point, design P2). Every action is offered only when the
// caller holds its key; the server refuses the write either way.
//
// What the API does not return is said, not guessed: the account listing has no
// "last activity" field, so the index derives it from the audit ledger when the
// reader may read records; without that read the column prints 「—」 once with a
// page note, never 「未记录」 on every row. An account whose group memberships
// could not be read shows "—", not "no groups".
import { effect, Text, View } from "nsh";
import { t, type TranslationKey } from "nsh/i18n";
import {
  AlertDialog,
  Avatar,
  Badge,
  Button,
  Dialog,
  Combobox,
  DropdownMenu,
  type MenuAction,
  Field,
  IconButton,
  Input,
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
  ScrollArea,
  Select,
  Table,
  TableBodyRow,
  TableHeaderRow,
  Tabs,
  Td,
  Th,
  Tooltip,
  color,
  font,
  lineHeight,
  radius,
  rowHeight,
  space,
  typeScale,
  weight,
  column,
  corners,
  overlay,} from "../../ui/kit";
import { store } from "../../data/store";
import { can } from "../../data/permissions";
import { botAccess } from "../../data/bots";
import {
  canCreateSpriteAccount,
  canGrantGroupMembership,
  canGrantMembership,
  canManageAccounts,
  canReadGroups,
  canResetCredentials,
  identityAccess,
} from "../../data/identity-access";
import { CAPABILITIES, capabilityLabel, groupCapabilities, scopeLabel } from "../../data/permission-catalog";
import {
  groupDisplayName,
  isSuperAdminGroup,
  type AccountKeyView,
  type AccountView,
  type BotView,
  type ModelRef,
  type PermissionGroupSummary,
  type PermissionScope,
} from "../../data/identity";
import {
  FactLine,
  Hairline,
  PageEmpty,
  PageError,
  PageLoading,
  PagePermission,
  PressRow,
  SectionLabel,
  SheetHead,
  StateNote,
  accountKindLabel,
  copyText,
  formatDay,
  formatWhen,
  isMobile,
  navigateAfterDialogClose,
  touchSquare,
  touchStyle,
} from "./common";
import { BackToIndex } from "./shell";
import { PersonaEditor } from "./persona-editor";
import { machine as accountSectionMachine } from "./accounts-section.machine";
import {
  createActionTarget,
  createCell,
  createFormDialog,
  createKeyedTarget,
  createSelection,
  createSheet,
  createToggle,
} from "./runtime";

type AccountSection = "overview" | "capabilities" | "groups" | "bots" | "security";

const ACCOUNT_SECTIONS: Array<{ id: AccountSection; num: string; labelKey: TranslationKey }> = [
  { id: "overview", num: "01", labelKey: "identity.accounts.tab.overview" },
  { id: "capabilities", num: "02", labelKey: "identity.accounts.tab.capabilities" },
  { id: "groups", num: "03", labelKey: "identity.accounts.tab.groups" },
  { id: "bots", num: "04", labelKey: "identity.accounts.tab.bots" },
  { id: "security", num: "05", labelKey: "identity.accounts.tab.security" },
];

const accountSection = createSelection(accountSectionMachine);

/** A one-time temporary password a reader can hand over. 14 characters from an
 * unambiguous alphabet (no O/0/I/l), prefixed so the server's 12-byte floor is
 * met even with a short suffix. */
export const temporaryPassword = (): string => {
  const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789";
  const bytes = new Uint8Array(14);
  const cryptoAny = globalThis.crypto as { getRandomValues?: (array: Uint8Array) => Uint8Array } | undefined;
  if (cryptoAny?.getRandomValues) cryptoAny.getRandomValues(bytes);
  else for (let index = 0; index < bytes.length; index += 1) bytes[index] = Math.floor(Math.random() * 256);
  let body = "";
  for (const byte of bytes) body += alphabet[byte % alphabet.length];
  return `Keel-${body}`;
};

// ---- the index -------------------------------------------------------------

const visibleAccounts = (): AccountView[] => {
  const query = identityAccess.accountsQuery().trim().toLowerCase();
  const kind = identityAccess.accountsKind();
  const status = identityAccess.accountsStatus();
  return identityAccess.accounts().filter((row) => {
    if (kind !== "all" && row.kind !== kind) return false;
    if (status === "active" && row.disabledAt) return false;
    if (status === "disabled" && !row.disabledAt) return false;
    if (!query) return true;
    const groups = (row as { groups?: PermissionGroupSummary[] }).groups ?? [];
    return [row.displayName, row.username, ...groups.flatMap((group) => [group.name, groupDisplayName(group.name, group.builtin)])]
      .filter((part): part is string => typeof part === "string")
      .some((part) => part.toLowerCase().includes(query));
  });
};

const groupTextOf = (row: AccountView): string => {
  const groups = (row as { groups?: PermissionGroupSummary[] }).groups;
  if (groups === undefined) return "—";
  if (groups.length === 0) return "—";
  return groups.map((group) => (group.builtin ? `${groupDisplayName(group.name, group.builtin)}${t("identity.group.builtinSuffix")}` : groupDisplayName(group.name, group.builtin))).join(" · ");
};

/** The account the paper opens on when the route names none: the reader's own
 * account when the index has it, otherwise the first row. Only a genuinely
 * empty index has no default and shows the welcome. */
export const preferredAccountId = (): string | null => {
  const rows = identityAccess.accounts();
  const me = store.identity()?.accountId;
  return (me ? rows.find((row) => row.accountId === me)?.accountId : undefined) ?? rows[0]?.accountId ?? null;
};

/** The role words the account header carries: a super admin is one deployment
 * role, and each membership is a role badge of its own. */
const roleBadgesOf = (row: AccountView | undefined, detail: { groups: PermissionGroupSummary[] } | null, superAdmin: boolean) => {
  const groups = (row as { groups?: PermissionGroupSummary[] } | undefined)?.groups ?? detail?.groups ?? [];
  if (superAdmin) return groups.filter((group) => !isSuperAdminGroup(group.name));
  return groups;
};

const statusBadge = (row: AccountView) =>
  row.disabledAt ? (
    <Badge variant="destructive" label={t("identity.status.disabled")} style={{ alignSelf: "flex-start" }} />
  ) : (
    <Badge variant="success" label={t("identity.status.active")} icon="check" style={{ alignSelf: "flex-start" }} />
  );

/** One row in the 280 index column (or the phone's card). */
function AccountIndexRow(props: { row: AccountView; selected: boolean }) {
  return (
    <PressRow
      testID={`account-row-${props.row.accountId}`}
      accessibilityLabel={t("identity.accounts.open", { name: props.row.displayName })}
      selected={props.selected}
      onPress={() => store.openIdentityObject("accounts", props.row.accountId)}
      style={{ borderBottomWidth: 0, minHeight: rowHeight.index, borderRadius: radius.sm , ...corners()}}
    >
      <Avatar name={props.row.displayName} size="sm" />
      <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: 1 }}>
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
          {props.row.displayName || props.row.username}
        </Text>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
          {props.row.username} · {accountKindLabel(props.row.kind)}
          {props.row.disabledAt ? t("identity.accounts.disabledSuffix") : ""}
        </Text>
      </View>
      <If when={props.row.isSuperAdmin}>
        <Badge variant="info" label={t("identity.group.name.superAdmin")} />
      </If>
    </PressRow>
  );
}

/** The identity chapter's left column: the segmented sub-page, one search, the
 * rows, and the one create action. ≥1440 only. */
export function AccountsIndex() {
  const all = () => identityAccess.accounts();
  const busy = () => identityAccess.accountsLoading() || identityAccess.accountsError() !== null;
  return (
    <View style={{ flex: 1, minHeight: 0, flexDirection: "column" }}>
      <View style={{ padding: space.lg, gap: space.md, borderBottomWidth: 1, borderBottomColor: color.border }}>
        <Input
          testID="accounts-search"
          value={identityAccess.accountsQuery()}
          onChange={(value) => identityAccess.accountsQuery.set(value)}
          placeholder={t("identity.accounts.searchPlaceholder")}
          accessibilityLabel={t("identity.accounts.searchLabel")}
          size="field"
        />
      </View>
      <ScrollArea testID="accounts-index-scroll" accessibilityLabel={t("identity.accounts.listLabel")} style={{ flex: 1, minHeight: 0 }}>
        <View style={{ flexDirection: "column", padding: space.sm, gap: space.xxs }}>
          <If when={identityAccess.accountsLoading() && identityAccess.accounts().length === 0}>
            <PageLoading rows={6} shape="rows" testID="accounts-index-loading" />
          </If>
          <If when={!identityAccess.accountsLoading() && identityAccess.accountsError() !== null}>
            <If
              when={identityAccess.accountsError()?.status === 403}
              else={
                <PageError
                  title={t("identity.accounts.loadError")}
                  message={identityAccess.accountsError()?.message ?? ""}
                  onRetry={() => void identityAccess.loadAccounts()}
                  retrying={identityAccess.accountsLoading()}
                  requestId={identityAccess.accountsError()?.requestId}
                />
              }
            >
              <PagePermission
                capability={capabilityLabel(identityAccess.accountsError()?.requiredKey ?? "account.read")}
                capabilityKey={identityAccess.accountsError()?.requiredKey ?? "account.read"}
              />
            </If>
          </If>
          <If when={!identityAccess.accountsLoading() && identityAccess.accountsError() === null && visibleAccounts().length === 0}>
            <If when={all().length === 0}>
              <View testID="accounts-index-empty" style={{ padding: space.lg }}>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                  {t("identity.accounts.indexEmpty")}
                </Text>
              </View>
            </If>
            <If when={all().length > 0}>
              <PageEmpty
                icon="users"
                title={t("identity.accounts.noMatch")}
                description={t("identity.accounts.noMatchHint")}
              />
            </If>
          </If>
          <Each of={visibleAccounts()} key={(row) => row.accountId}>
            {(row) => (
              <AccountIndexRow
                row={row()}
                selected={(store.routeObjectId() ?? preferredAccountId()) === row().accountId}
              />
            )}
          </Each>
        </View>
      </ScrollArea>
      <View style={{ padding: space.lg, gap: space.sm, borderTopWidth: 1, borderTopColor: color.border }}>
        <If when={identityAccess.accountsHasMore()}>
          <Button
            testID="accounts-load-more-index"
            variant="ghost"
            size="sm"
            label={t("identity.accounts.loadMore")}
            accessibilityLabel={t("identity.accounts.loadMoreLabel")}
            onPress={() => void identityAccess.loadMoreAccounts()}
            style={{ alignSelf: "stretch" }}
          />
        </If>
        <If when={!canManageAccounts()}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.accounts.readonlyMissing")}</Text>
        </If>
        <If when={canManageAccounts() && busy()}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.accounts.loadFirst")}</Text>
        </If>
        <If when={canManageAccounts() && !busy() && all().length > 0}>
          <Button
            testID="accounts-create"
            variant="outline"
            size="field"
            icon="plus"
            label={t("identity.accounts.new")}
            accessibilityLabel={t("identity.accounts.new")}
            onPress={() => openCreateAccount()}
            style={[{ alignSelf: "stretch" }, touchStyle()]}
          />
        </If>
      </View>
    </View>
  );
}

/** The account index as a page (1024–1439) — the full five-column table. */
export function AccountsPage() {
  const all = () => identityAccess.accounts();
  const people = () => all().filter((row) => row.kind === "human").length;
  const bots = () => all().filter((row) => row.kind === "bot").length;
  const services = () => all().filter((row) => row.kind === "service").length;
  const noData = () => (identityAccess.accountsLoading() || identityAccess.accountsError() !== null) && all().length === 0;
  const busy = () => identityAccess.accountsLoading() || identityAccess.accountsError() !== null;
  return (
    <ScrollArea testID="accounts-page-scroll" accessibilityLabel={t("identity.accounts.title")} style={{ flex: 1, minHeight: 0 }}>
      <View style={{ flexDirection: "column", gap: space.lg }}>
        <SheetHead
          testID="accounts-head"
          kicker={{ icon: "shield", text: t("identity.accounts.kicker") }}
          title={t("identity.accounts.title")}
          description={t("identity.accounts.description")}
          facts={[
            { label: t("identity.accounts.totalLabel"), value: noData() ? "—" : t("identity.accounts.totalValue", { count: all().length }) },
            {
              label: t("identity.accounts.compositionLabel"),
              value: noData() ? "—" : t("identity.accounts.compositionValue", { people: people(), bots: bots(), services: services() ? t("identity.accounts.servicesPart", { count: services() }) : "" }),
            },
          ]}
          actions={
            canManageAccounts() && all().length > 0 && !busy() ? (
              <Button
                testID="accounts-create-page"
                size="field"
                icon="plus"
                label={t("identity.accounts.new")}
                accessibilityLabel={t("identity.accounts.new")}
                disabled={busy()}
                onPress={() => openCreateAccount()}
                style={touchStyle()}
              />
            ) : undefined
          }
        >
          <View style={{ flexDirection: "row", gap: space.sm, flexWrap: "wrap", alignItems: "center" }}>
            <Input
              testID="accounts-search-page"
              value={identityAccess.accountsQuery()}
              onChange={(value) => identityAccess.accountsQuery.set(value)}
              placeholder={t("identity.accounts.searchPlaceholder")}
              accessibilityLabel={t("identity.accounts.searchLabel")}
              size="field"
              style={{ flex: 1, minWidth: column.node }}
            />
            <If
              when={isMobile()}
              else={
                <Select
                  testID="accounts-status-filter"
                  size="field"
                  items={[
                    { value: "all", title: t("identity.accounts.status.all") },
                    { value: "active", title: t("identity.status.active") },
                    { value: "disabled", title: t("identity.status.disabled") },
                  ]}
                  value={identityAccess.accountsStatus()}
                  onChange={(value) =>
                    identityAccess.accountsStatus.set((value as "all" | "active" | "disabled") ?? "all")
                  }
                  accessibilityLabel={t("identity.accounts.statusLabel")}
                  style={{ width: column.label }}
                />
              }
            >
              <View style={{ flexDirection: "row", gap: space.xs, width: "100%" }}>
                <Each
                  of={[
                    { value: "all", title: t("identity.accounts.status.allShort") },
                    { value: "active", title: t("identity.status.active") },
                    { value: "disabled", title: t("identity.status.disabled") },
                  ]}
                  key={(item) => item.value}
                >
                  {(item) => {
                    const active = () => identityAccess.accountsStatus() === item().value;
                    return (
                      <View
                        testID={`accounts-status-${item().value}`}
                        role="button"
                        focusable
                        onPress={() => identityAccess.accountsStatus.set(item().value as "all" | "active" | "disabled")}
                        accessibilityLabel={item().title}
                        accessibilityState={{ selected: active() }}
                        style={{
                          flex: 1,
                          height: rowHeight.base,
                          alignItems: "center",
                          justifyContent: "center",
                          borderRadius: radius.sm, ...corners(),
                          borderWidth: 1,
                          borderColor: active() ? color.border : color.input,
                          backgroundColor: active() ? color.selected : color.field,
                        }}
                      >
                        <Text style={{ fontSize: typeScale.sm, color: active() ? color.foreground : color.mutedForeground }}>
                          {item().title}
                        </Text>
                      </View>
                    );
                  }}
                </Each>
              </View>
            </If>
          </View>
        </SheetHead>

        <If when={identityAccess.accountsLoading() && all().length === 0}>
          <PageLoading rows={7} columns={ACCOUNTS_COLUMNS} cells={4} cardLines={[2, 2, 1, 1]} cardSecondHeight={typeScale.caption} cardIdentityGap={space.sm} cardMetaHeight={typeScale.brand} testID="accounts-loading" />
        </If>
        <If when={!identityAccess.accountsLoading() && identityAccess.accountsError() !== null}>
          <If when={identityAccess.accountsError()?.status === 403}>
            <PagePermission
              capability={capabilityLabel(identityAccess.accountsError()?.requiredKey ?? "account.read")}
              capabilityKey={identityAccess.accountsError()?.requiredKey ?? "account.read"}
            />
          </If>
          <If when={identityAccess.accountsError()?.status !== 403}>
            <PageError
              title={t("identity.accounts.loadError")}
              message={identityAccess.accountsError()?.message ?? ""}
              onRetry={() => void identityAccess.loadAccounts()}
              retrying={identityAccess.accountsLoading()}
              requestId={identityAccess.accountsError()?.requestId}
              testID="accounts-error"
            />
          </If>
        </If>
        <If when={!identityAccess.accountsLoading() && identityAccess.accountsError() === null && all().length === 0}>
          <PageEmpty
            testID="accounts-empty"
            icon="users"
            title={t("identity.accounts.emptyTitle")}
            description={t("identity.accounts.emptyBody")}
            primaryLabel={canManageAccounts() ? t("identity.accounts.new") : undefined}
            onPrimary={canManageAccounts() ? () => openCreateAccount() : undefined}
            secondaryLabel={canReadGroups() ? t("identity.accounts.emptyGroups") : undefined}
            onSecondary={canReadGroups() ? () => store.openIdentitySection("groups") : undefined}
          />
        </If>
        <If when={!identityAccess.accountsLoading() && identityAccess.accountsError() === null && all().length > 0}>
          <If when={isMobile()} else={<AccountsTable />}>
            <AccountsCards />
          </If>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, paddingTop: space.sm }}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
              {t("identity.accounts.shown", { visible: visibleAccounts().length, total: all().length })}
            </Text>
            <If when={identityAccess.accountsHasMore()}>
              <Button
                testID="accounts-load-more"
                variant="outline"
                size="sm"
                label={t("identity.accounts.loadMore")}
                accessibilityLabel={t("identity.accounts.loadMoreLabel")}
                onPress={() => void identityAccess.loadMoreAccounts()}
                style={[touchStyle(), { marginLeft: "auto" }]}
              />
            </If>
          </View>
          <If
            when={
              identityAccess.activityState() === "unavailable" ||
              identityAccess.activityState() === "forbidden" ||
              !can("audit.read")
            }
          >
            <Text
              testID="accounts-activity-note"
              style={{ fontSize: typeScale.sm, lineHeight: Math.round(typeScale.sm * lineHeight.normal), color: color.mutedForeground }}
            >
              {identityAccess.activityState() === "unavailable"
                ? t("identity.accounts.activityPending")
                : t("identity.accounts.activityForbidden")}
            </Text>
          </If>
        </If>
      </View>
    </ScrollArea>
  );
}

/** The one track list the Accounts table and its loading skeleton share. */
export const ACCOUNTS_COLUMNS = "minmax(0, 1fr) minmax(0, 1.2fr) 110px 120px";

function AccountsTable() {
  return (
    <Table
      testID="accounts-table"
      bare
      columns={ACCOUNTS_COLUMNS}
      accessibilityLabel={t("identity.accounts.listLabel")}
    >
      <TableHeaderRow testID="accounts-table-head">
        <Th><View testID="accounts-head-cell-0" style={{ width: "100%", }}><Text testID="accounts-head-col-0" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.accounts.column.account")}</Text></View></Th>
        <Th><View testID="accounts-head-cell-1" style={{ width: "100%", }}><Text testID="accounts-head-col-1" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.accounts.column.groups")}</Text></View></Th>
        <Th><View testID="accounts-head-cell-2" style={{ width: "100%", }}><Text testID="accounts-head-col-2" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.accounts.column.status")}</Text></View></Th>
        <Th><View testID="accounts-head-cell-3" style={{ width: "100%", }}><Text testID="accounts-head-col-3" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.accounts.column.lastActivity")}</Text></View></Th>
      </TableHeaderRow>
      <Each of={visibleAccounts()} key={(row) => row.accountId}>
        {(row) => (
          <TableBodyRow testID={`account-row-${row().accountId}`}>
            <Td>
              <PressRow
                accessibilityLabel={t("identity.accounts.open", { name: row().displayName })}
                onPress={() => store.openIdentityObject("accounts", row().accountId)}
                style={{ borderBottomWidth: 0, marginHorizontal: -space.lg, paddingHorizontal: space.lg, ...touchStyle() }}
              >
                <Avatar name={row().displayName} size="sm" />
                <View style={{ flexDirection: "column", minWidth: 0 }}>
                  <Text style={{ fontSize: typeScale.base, fontWeight: weight.medium, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                    {row().displayName || row().username}
                  </Text>
                  <Text style={{ fontFamily: font.mono, fontSize: typeScale.key, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                    {row().username} · {accountKindLabel(row().kind)}
                  </Text>
                </View>
              </PressRow>
            </Td>
            <Td>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                {groupTextOf(row())}
              </Text>
            </Td>
            <Td>{statusBadge(row())}</Td>
            <Td>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                {formatWhen(identityAccess.lastActivityOf(row())?.occurredAt)}
              </Text>
            </Td>
          </TableBodyRow>
        )}
      </Each>
    </Table>
  );
}

function AccountsCards() {
  return (
    <View style={{ flexDirection: "column", gap: space.sm }}>
      <Each of={visibleAccounts()} key={(row) => row.accountId}>
        {(row) => (
          <PressRow
            testID={`account-card-${row().accountId}`}
            accessibilityLabel={t("identity.accounts.open", { name: row().displayName })}
            onPress={() => store.openIdentityObject("accounts", row().accountId)}
            style={{
              flexDirection: "column",
              alignItems: "stretch",
              gap: space.xs,
              padding: space.md,
              borderRadius: radius.md, ...corners(),
              borderWidth: 1,
              borderColor: color.border,
              borderBottomWidth: 1,
              minHeight: rowHeight.tall,
            }}
          >
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
              <Avatar name={row().displayName} size="sm" />
              <View style={{ flex: 1, minWidth: 0 }}>
                <Text style={{ fontSize: typeScale.base, fontWeight: weight.medium, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                  {row().displayName || row().username}
                </Text>
                <Text style={{ fontFamily: font.mono, fontSize: typeScale.key, color: color.mutedForeground }}>
                  {row().username} · {accountKindLabel(row().kind)}
                </Text>
              </View>
              {statusBadge(row())}
            </View>
            {/* Group and activity are separate facts: one line let the English
                activity tail truncate to “last Today 1…”, so a phone card now
                gives each fact its own line. */}
            <View style={{ flexDirection: "column", gap: 1 }}>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                {groupTextOf(row())}
              </Text>
              <If when={identityAccess.lastActivityOf(row()) !== undefined}>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1 }}>
                  {t("identity.accounts.lastActive", { when: formatWhen(identityAccess.lastActivityOf(row())?.occurredAt) })}
                </Text>
              </If>
            </View>
          </PressRow>
        )}
      </Each>
    </View>
  );
}

// ---- the account page -------------------------------------------------------

const effectiveOf = (accountId: string): Array<{ key: string; scope: PermissionScope; sources: string[] }> => {
  const detail = identityAccess.accountDetail();
  if (!detail || detail.account.accountId !== accountId) return [];
  // A deployment administrator is short-circuited to every key by the server;
  // showing the union of its groups would understate what it can do.
  if (detail.account.isSuperAdmin) {
    return CAPABILITIES.map((capability) => ({
      key: capability.key,
      scope: "all" as PermissionScope,
      sources: [t("identity.group.name.superAdmin")],
    }));
  }
  const map = new Map<string, { scope: PermissionScope; sources: string[] }>();
  for (const group of detail.groups) {
    const groupDetail = identityAccess.groupDetailOf(group.groupId);
    if (!groupDetail) continue;
    for (const grant of groupDetail.grants) {
      const previous = map.get(grant.key);
      if (!previous) {
        map.set(grant.key, { scope: grant.scope, sources: [groupDisplayName(group.name, group.builtin)] });
        continue;
      }
      if (scopeIndex(grant.scope) > scopeIndex(previous.scope)) previous.scope = grant.scope;
      const label = groupDisplayName(group.name, group.builtin);
      if (!previous.sources.includes(label)) previous.sources.push(label);
    }
  }
  return [...map.entries()].map(([key, value]) => ({ key, ...value }));
};

const scopeIndex = (scope: PermissionScope): number => ["own", "team", "tenant", "all"].indexOf(scope);

const ACTIVE_ACCOUNT = createCell<string | null>(null);

/** The account page. It loads its detail and the account's Bots; the index's
 * row is patched from the same answer, so the two cannot disagree. */
export function AccountPage(props: { accountId: string; showBack: boolean }) {
  const id = () => props.accountId;
  effect(() => {
    const accountId = id();
    if (ACTIVE_ACCOUNT() === accountId) return;
    ACTIVE_ACCOUNT.set(accountId);
    accountSection.set("overview");
    void identityAccess.loadAccount(accountId);
    void identityAccess.loadAccountBots(accountId);
  });
  const detail = () => identityAccess.accountDetail();
  const row = () => identityAccess.accounts().find((entry) => entry.accountId === id());
  const name = () => detail()?.account.displayName || row()?.displayName || row()?.username || t("identity.accounts.unknownName");
  const disabled = () => !!detail()?.account.disabledAt;
  const superAdmin = () => detail()?.account.isSuperAdmin === true;
  const botAccount = () => (detail()?.account.kind ?? row()?.kind) === "bot";
  return (
    <ScrollArea testID="account-page-scroll" accessibilityLabel={t("identity.accounts.pageLabel", { name: name() })} style={{ flex: 1, minHeight: 0 }}>
      <View style={{ flexDirection: "column", gap: space.lg }}>
        <If when={props.showBack}>
          <BackToIndex label={t("identity.accounts.unknownName")} onPress={() => store.closeIdentityObject()} />
        </If>
        <If when={identityAccess.accountDetailLoading() && detail() === null}>
          <PageLoading rows={5} shape="cards" cardLines={2} testID="account-loading" />
        </If>
        <If when={identityAccess.accountDetailError() !== null}>
          <If when={identityAccess.accountDetailError()?.status === 403}>
            <PagePermission
              capability={capabilityLabel(identityAccess.accountDetailError()?.requiredKey ?? "account.read")}
              capabilityKey={identityAccess.accountDetailError()?.requiredKey ?? "account.read"}
            />
          </If>
          <If when={identityAccess.accountDetailError()?.status !== 403}>
            <PageError
              title={t("identity.accounts.detailError")}
              message={identityAccess.accountDetailError()?.message ?? ""}
              onRetry={() => void identityAccess.loadAccount(id())}
              retrying={identityAccess.accountDetailLoading()}
              requestId={identityAccess.accountDetailError()?.requestId}
              testID="account-error"
            />
          </If>
        </If>
        <If when={detail() !== null && identityAccess.accountDetailError() === null}>
          <AccountHead accountId={id()} name={name()} disabled={disabled()} superAdmin={superAdmin()} botAccount={botAccount()} />
          <AccountSectionIndex />
          <Hairline />
          <View>
            <If when={accountSection() === "overview"}>
              <AccountOverview accountId={id()} />
            </If>
            <If when={accountSection() === "capabilities"}>
              <AccountCapabilities accountId={id()} />
            </If>
            <If when={accountSection() === "groups"}>
              <AccountGroups accountId={id()} />
            </If>
            <If when={accountSection() === "bots"}>
              <AccountBots accountId={id()} />
            </If>
            <If when={accountSection() === "security"}>
              <AccountSecurity accountId={id()} name={name()} kind={detail()?.account.kind ?? ""} disabled={disabled()} superAdmin={superAdmin()} botAccount={botAccount()} />
            </If>
          </View>
        </If>
      </View>
    </ScrollArea>
  );
}

function AccountHead(props: { accountId: string; name: string; disabled: boolean; superAdmin: boolean; botAccount: boolean }) {
  const detail = () => identityAccess.accountDetail();
  /** The row menu: enable (checked) or disable this account, both behind the
   * page's own confirmation. sg renders the row face from this data. */
  const accountMenuItems = (): MenuAction[] => [
    {
      id: "account:toggle-disabled",
      label: props.disabled ? t("identity.accounts.enable") : t("identity.accounts.disable"),
      icon: props.disabled ? "check" : "lock",
      destructive: !props.disabled,
      checked: props.disabled,
      onSelect: () => {
        if (props.disabled) void identityAccess.setAccountDisabled(props.accountId, false);
        else disableAccountRequest.set({ accountId: props.accountId, name: props.name });
      },
    },
  ];
  const row = () => identityAccess.accounts().find((entry) => entry.accountId === props.accountId);
  const groups = () => detail()?.groups ?? [];
  const roles = () => roleBadgesOf(row(), detail(), props.superAdmin);
  return (
    <SheetHead
      testID="account-head"
      kicker={{ icon: "shield", text: t("identity.accounts.kicker") }}
      leading={<Avatar name={props.name} size="lg" />}
      title={props.name}
      badges={
        <>
          <Badge variant="outline" label={accountKindLabel(detail()?.account.kind)} />
          <If when={props.superAdmin}>
            <Badge variant="info" label={t("identity.group.name.superAdmin")} />
          </If>
          <Each of={roles().slice(0, 2)} key={(group) => group.groupId}>
            {(group) => <Badge variant="secondary" label={groupDisplayName(group().name, group().builtin)} />}
          </Each>
          <If when={roles().length > 2}>
            <Tooltip content={roles().map((group) => groupDisplayName(group.name, group.builtin)).join("、")}>
              <Badge variant="outline" label={`+${roles().length - 2}`} accessibilityLabel={t("identity.accounts.moreRoles", { count: roles().length - 2 })} />
            </Tooltip>
          </If>
          <If when={props.disabled} else={<Badge variant="success" label={t("identity.status.active")} icon="check" />}>
            <Badge variant="destructive" label={t("identity.status.disabled")} />
          </If>
        </>
      }
      description={t("identity.accounts.groupsCount", { username: detail()?.account.username ?? "—", count: groups().length })}
      facts={[
        { label: t("identity.accounts.createdAt"), value: formatDay(detail()?.account.createdAt) },
        { label: t("identity.accounts.updatedAt"), value: formatWhen(detail()?.account.updatedAt) },
      ]}
      actions={
        <>
          <If when={props.superAdmin}>
            <Text testID="account-superadmin-identity-note" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
              {t("identity.accounts.identityByDeployment")}
            </Text>
          </If>
          <If when={!props.superAdmin && canGrantMembership()}>
            <Button
              testID="account-add-group-head"
              size="field"
              icon="user-plus"
              label={t("identity.accounts.addGroup")}
              accessibilityLabel={t("identity.accounts.addGroup")}
              onPress={() => addGroupDialog.set(true)}
              style={touchStyle()}
            />
          </If>
          <If when={!props.superAdmin && can("account.manage")}>
            <DropdownMenu
              testID="account-more"
              accessibilityLabel={t("identity.accounts.more")}
              align="end"
              trigger={
                <IconButton
                  testID="account-more-trigger"
                  icon="dots"
                  label={t("identity.accounts.more")}
                  style={touchSquare()}
                />
              }
              items={accountMenuItems()}
            />
          </If>
        </>
      }
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
        <Button
          testID="account-records-link-inline"
          variant="link"
          size="sm"
          label={t("identity.accounts.records")}
          accessibilityLabel={t("identity.accounts.viewRecords")}
          onPress={() => store.openChapter("records")}
          style={touchStyle()}
        />
      </View>
    </SheetHead>
  );
}

function AccountSectionIndex() {
  return (
    <View
      testID="account-sections"
      style={{ flexDirection: "row", gap: space.xs, flexWrap: "wrap", alignItems: "center" }}
    >
      <Each of={ACCOUNT_SECTIONS} key={(section) => section.id}>
        {(section) => {
          const active = () => accountSection() === section().id;
          return (
            <Button
              testID={`account-section-${section().id}`}
              variant="ghost"
              size="sm"
              label={`${section().num} ${t(section().labelKey)}`}
              accessibilityLabel={t("identity.accounts.sectionLabel", { section: t(section().labelKey) })}
              selected={active()}
              onPress={() => accountSection.set(section().id)}
              style={[
                { paddingHorizontal: space.md },
                touchStyle(),
                active() ? { backgroundColor: color.selected } : null,
              ]}
            />
          );
        }}
      </Each>
    </View>
  );
}

function AccountOverview(props: { accountId: string }) {
  const detail = () => identityAccess.accountDetail();
  const groups = () => detail()?.groups ?? [];
  const bots = () => identityAccess.accountBots();
  const effective = () => effectiveOf(props.accountId);
  const superAdmin = () => detail()?.account.isSuperAdmin === true;
  const lastActivity = () => {
    const row = identityAccess.accounts().find((entry) => entry.accountId === props.accountId);
    return row ? identityAccess.lastActivityOf(row) : undefined;
  };
  return (
    <View style={{ flexDirection: "column", gap: space["2xl"] }}>
      <View testID="account-summary" style={{ flexDirection: "column", gap: space.xs }}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.accounts.summary")}</Text>
        <View style={{ flexDirection: "row", alignItems: "baseline", gap: space.sm, flexWrap: "wrap" }}>
          <Text style={{ fontSize: typeScale.lg, fontWeight: weight.medium, color: color.foreground }}>
            {t("identity.accounts.groupsOwned", { count: groups().length })}
          </Text>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>·</Text>
          <Text style={{ fontSize: typeScale.lg, fontWeight: weight.medium, color: color.foreground }}>
            {identityAccess.accountBotsLoaded() ? t("identity.accounts.botsCount", { count: bots().length }) : t("identity.accounts.botsUnread")}
          </Text>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>·</Text>
          <Text style={{ fontSize: typeScale.lg, fontWeight: weight.medium, color: color.foreground }}>
            {superAdmin() ? t("identity.accounts.allCapabilities", { count: effective().length }) : t("identity.accounts.effectiveCount", { count: effective().length })}
          </Text>
        </View>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {lastActivity() ? t("identity.accounts.lastActivityLine", { when: formatWhen(lastActivity()?.occurredAt), summary: lastActivity()?.summary ?? t("identity.accounts.hasRecord") }) : t("identity.accounts.activityNone")}
        </Text>
      </View>
      <View style={{ flexDirection: "column", gap: space.md }}>
        <SectionLabel
          text={t("identity.accounts.tab.groups")}
          note={t("identity.accounts.changeGroupNote")}
          onNotePress={canReadGroups() ? () => store.openIdentitySection("groups") : undefined}
        />
        <If when={groups().length === 0}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {t("identity.accounts.groupsEmptyInline")}
          </Text>
        </If>
        <View style={{ flexDirection: "row", gap: space.sm, flexWrap: "wrap" }}>
          <Each of={groups()} key={(group) => group.groupId}>
            {(group) => (
              <Badge
                variant={group().builtin ? "outline" : "secondary"}
                label={group().builtin ? t("identity.accounts.builtinGroup", { name: groupDisplayName(group().name, group().builtin) }) : groupDisplayName(group().name, group().builtin)}
              />
            )}
          </Each>
        </View>
      </View>
      <View style={{ flexDirection: "column", gap: space.md }}>
        <SectionLabel
          text={t("identity.accounts.botsOwned")}
          note={t("identity.accounts.botsManagedNote")}
          onNotePress={() => store.openRoster()}
        />
        <If when={identityAccess.accountBotsError() !== null}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {identityAccess.accountBotsError()?.message}
          </Text>
        </If>
        <If when={identityAccess.accountBotsError() === null && bots().length === 0}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.accounts.botsEmptyInline")}</Text>
        </If>
        <Each of={bots().slice(0, 3)} key={(bot) => bot.botId}>
          {(bot) => <BotRow bot={bot()} />}
        </Each>
        <If when={bots().length > 3}>
          <Button
            variant="link"
            size="sm"
            label={t("identity.accounts.viewAllBots", { count: bots().length })}
            accessibilityLabel={t("identity.accounts.openEmployees")}
            onPress={() => store.openRoster()}
            style={touchStyle()}
          />
        </If>
      </View>
      <StateNote
        tone={detail()?.account.isSuperAdmin ? "info" : detail()?.account.disabledAt ? "danger" : "info"}
        icon={detail()?.account.isSuperAdmin ? "shield" : detail()?.account.disabledAt ? "lock" : "info"}
        text={
          detail()?.account.isSuperAdmin
            ? t("identity.accounts.noteSuper")
            : detail()?.account.disabledAt
              ? t("identity.accounts.noteDisabled")
              : t("identity.accounts.noteActive")
        }
      />
    </View>
  );
}

function BotRow(props: { bot: BotView }) {
  return (
    <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, minHeight: rowHeight.head, borderBottomWidth: 1, borderBottomColor: color.border }}>
      <Avatar name={props.bot.name} size={24} />
      <View style={{ flex: 1, minWidth: 0 }}>
        <Text style={{ fontSize: typeScale.base, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>{props.bot.name}</Text>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {props.bot.modelKind || t("identity.accounts.modelUnknown")} · {props.bot.defaultModel.modelId || t("identity.accounts.defaultModelUnset")}
        </Text>
      </View>
      <If when={props.bot.archived}>
        <Badge variant="outline" label={t("identity.accounts.archived")} />
      </If>
    </View>
  );
}

function AccountCapabilities(props: { accountId: string }) {
  const effective = () => effectiveOf(props.accountId);
  const domains = () => groupCapabilities(effective().map((entry) => entry.key));
  const detail = () => identityAccess.accountDetail();
  const unread = () => (detail()?.groups ?? []).filter((group) => !identityAccess.groupDetailOf(group.groupId)).length;
  return (
    <View testID="account-capabilities" style={{ flexDirection: "column", gap: space.lg }}>
      <StateNote
        tone="info"
        icon="shield"
        text={
          detail()?.account.isSuperAdmin
            ? t("identity.accounts.superShortcut", { count: effective().length })
            : t("identity.accounts.effectiveNote")
        }
      />
      <If when={unread() > 0}>
        <StateNote
          tone="warning"
          icon="alert"
          text={t("identity.accounts.unreadGroups", { count: unread() })}
        />
      </If>
      <If when={effective().length === 0} else={<CapabilityDomains domains={domains} sources />}>
        <PageEmpty
          icon="shield"
          title={t("identity.accounts.capabilitiesEmptyTitle")}
          description={t("identity.accounts.capabilitiesEmptyBody")}
          primaryLabel={detail()?.account.isSuperAdmin !== true && canGrantMembership() ? t("identity.accounts.addGroup") : undefined}
          onPrimary={detail()?.account.isSuperAdmin !== true && canGrantMembership() ? () => addGroupDialog.set(true) : undefined}
        />
      </If>
    </View>
  );
}

function SourceCell(props: { sources: string[] }) {
  if (props.sources.length === 0) {
    return <Text style={{ width: column.field, fontSize: typeScale.sm, color: color.mutedForeground }}>—</Text>;
  }
  const head = props.sources[0];
  const extra = props.sources.length - 1;
  return (
    <Tooltip content={props.sources.join("、")}>
      {/* sg names the bubble, not the anchor: the readable name stays on the
          anchor (a no-paint a11y attribute on the same layout view). */}
      <View
        accessibilityLabel={t("identity.accounts.sourcesLabel", { sources: props.sources.join(" · ") })}
        style={{ width: column.field, flexDirection: "row", alignItems: "center", gap: space.xxs, minWidth: 0 }}
      >
        <Text style={{ flexShrink: 1, minWidth: 0, fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
          {head}
        </Text>
        {extra > 0 ? (
          <Text testID={`source-more-${head}`} style={{ flexShrink: 0, fontSize: typeScale.sm, color: color.mutedForeground }}>
            +{extra}
          </Text>
        ) : null}
      </View>
    </Tooltip>
  );
}

function CapabilityDomains(props: {
  domains: () => Array<{ id: string; label: string; icon: string; items: Array<{ key: string; displayName: string; risk: string }> }>;
  sources: boolean;
}) {
  const sourceOf = (key: string): string[] => {
    const found = effectiveOf(ACTIVE_ACCOUNT() ?? "").find((entry) => entry.key === key);
    return found ? found.sources : [];
  };
  const scopeOfKey = (key: string): PermissionScope | undefined =>
    effectiveOf(ACTIVE_ACCOUNT() ?? "").find((entry) => entry.key === key)?.scope;
  return (
    <View style={{ flexDirection: "column", gap: space.lg }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, paddingBottom: space.xs, borderBottomWidth: 1, borderBottomColor: color.border }}>
        <Text style={{ flex: 1, fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.accounts.capabilityHeader")}</Text>
        <Text style={{ width: column.source, fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.accounts.scopeHeader")}</Text>
        <Text style={{ width: column.field, fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.accounts.sourceHeader")}</Text>
      </View>
      <Each of={props.domains()} key={(domain) => domain.id}>
        {(domain) => (
          <View style={{ flexDirection: "column" }}>
            <View style={{ flexDirection: "row", alignItems: "baseline", gap: space.md, paddingBottom: space.xs }}>
              <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>{domain().label}</Text>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.accounts.itemsCount", { count: domain().items.length })}</Text>
            </View>
            <Each of={domain().items} key={(item) => item.key}>
              {(item) => (
                <View
                  style={{
                    flexDirection: "row",
                    alignItems: "center",
                    gap: space.md,
                    minHeight: rowHeight.head,
                    borderTopWidth: 1,
                    borderTopColor: color.border,
                  }}
                >
                  <View style={{ flex: 1, minWidth: 0 }}>
                    <Text style={{ fontSize: typeScale.base, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                      {capabilityLabel(item().key)}
                    </Text>
                    <Text style={{ fontFamily: font.mono, fontSize: typeScale.key, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                      {item().key}
                    </Text>
                  </View>
                  <Text style={{ width: column.source, fontSize: typeScale.sm, color: color.foreground }}>{scopeLabel(scopeOfKey(item().key))}</Text>
                  {props.sources ? <SourceCell sources={sourceOf(item().key)} /> : <View style={{ width: column.field }} />}
                </View>
              )}
            </Each>
          </View>
        )}
      </Each>
    </View>
  );
}

function AccountGroups(props: { accountId: string }) {
  const detail = () => identityAccess.accountDetail();
  const groups = () => detail()?.groups ?? [];
  const superAdmin = () => detail()?.account.isSuperAdmin === true;
  return (
    <View testID="account-groups" style={{ flexDirection: "column", gap: space.lg }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
        <Text style={{ fontSize: typeScale.base, fontWeight: weight.medium, color: color.foreground }}>
          {t("identity.accounts.groupsOwned", { count: groups().length })}
        </Text>
        <If
          when={!superAdmin() && canGrantMembership()}
          else={
            <Text style={{ marginLeft: "auto", fontSize: typeScale.sm, color: color.mutedForeground }}>
              {superAdmin() ? t("identity.accounts.superIdentityNote") : t("identity.accounts.grantMissing")}
            </Text>
          }
        >
          <Button
            testID="account-add-group"
            size="sm"
            icon="user-plus"
            label={t("identity.accounts.addGroup")}
            accessibilityLabel={t("identity.accounts.addGroup")}
            onPress={() => addGroupDialog.set(true)}
            style={[touchStyle(), { marginLeft: "auto" }]}
          />
        </If>
      </View>
      <StateNote tone="info" icon="info" text={t("identity.accounts.groupsNote")} />
      <If when={groups().length === 0}>
        <PageEmpty
          icon="shield"
          title={t("identity.accounts.groupsEmptyTitle")}
          description={t("identity.accounts.groupsEmptyBody")}
          primaryLabel={!superAdmin() && canGrantMembership() ? t("identity.accounts.addGroup") : undefined}
          onPrimary={!superAdmin() && canGrantMembership() ? () => addGroupDialog.set(true) : undefined}
        />
      </If>
      <Each of={groups()} key={(group) => group.groupId}>
        {(group) => {
          const known = () => identityAccess.groupDetailOf(group().groupId);
          return (
            <View
              style={{
                flexDirection: "row",
                alignItems: "center",
                gap: space.md,
                minHeight: rowHeight.base,
                borderTopWidth: 1,
                borderTopColor: color.border,
              }}
            >
              <View style={{ flex: 1, minWidth: 0 }}>
                <Text style={{ fontSize: typeScale.base, color: color.foreground }}>
                  {groupDisplayName(group().name, group().builtin)}
                  {group().builtin ? <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.accounts.builtinTag")}</Text> : null}
                </Text>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                  {known() ? t("identity.accounts.membersAndGrants", { members: known()!.members.length, grants: known()!.grants.length }) : t("identity.accounts.membersUnread")}
                </Text>
              </View>
              <Button
                variant="ghost"
                size="sm"
                label={t("identity.accounts.view")}
                accessibilityLabel={t("identity.accounts.openGroup", { name: groupDisplayName(group().name, group().builtin) })}
                onPress={() => store.openIdentityObject("groups", group().groupId)}
              />
              <If when={canGrantGroupMembership(known())}>
                <Button
                  variant="ghost"
                  size="sm"
                  label={t("identity.group.members.remove")}
                  accessibilityLabel={`${t("identity.group.members.remove")} ${groupDisplayName(group().name, group().builtin)}`}
                  onPress={() => removeGroupRequest.set({ accountId: props.accountId, groupId: group().groupId, name: groupDisplayName(group().name, group().builtin) })}
                  style={touchStyle()}
                />
              </If>
            </View>
          );
        }}
      </Each>
      <If when={!canGrantMembership() && !superAdmin()}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("identity.accounts.membersReadonly")}
        </Text>
      </If>
    </View>
  );
}

function AccountBots(props: { accountId: string }) {
  const bots = () => identityAccess.accountBots();
  return (
    <View testID="account-bots" style={{ flexDirection: "column", gap: space.lg }}>
      <StateNote tone="info" icon="bot" text={t("identity.accounts.botsNote")} />
      <If when={identityAccess.accountBotsError() !== null}>
        <PageError
          title={t("identity.accounts.botsError")}
          message={identityAccess.accountBotsError()?.message ?? ""}
          onRetry={() => void identityAccess.loadAccountBots(props.accountId)}
          requestId={identityAccess.accountBotsError()?.requestId}
        />
      </If>
      <If when={identityAccess.accountBotsError() === null && bots().length === 0}>
        <PageEmpty
          icon="bot"
          title={t("identity.accounts.botsEmptyTitle")}
          description={t("identity.accounts.botsEmptyBody")}
          secondaryLabel={t("identity.accounts.goEmployees")}
          onSecondary={() => store.openRoster()}
        />
      </If>
      <Each of={bots()} key={(bot) => bot.botId}>
        {(bot) => <BotRow bot={bot()} />}
      </Each>
    </View>
  );
}

function AccountSecurity(props: { accountId: string; name: string; kind: string; disabled: boolean; superAdmin: boolean; botAccount: boolean }) {
  const error = () => identityAccess.accountActionError();
  const busy = () => identityAccess.accountActionBusy() === props.accountId;
  return (
    <View testID="account-security" style={{ flexDirection: "column", gap: space.lg }}>
      <View style={{ flexDirection: "column", gap: space.md }}>
        <SectionLabel text={t("identity.accounts.status")} />
        <FactLine label={t("identity.accounts.current")} value={props.disabled ? t("identity.status.disabled") : t("identity.status.active")} />
        <FactLine label={t("identity.accounts.impact")} value={t("identity.accounts.impactBody")} wrap />
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
          <If when={props.superAdmin}>
            <Button
              testID="account-disable"
              variant="outline"
              label={t("identity.accounts.disable")}
              accessibilityLabel={t("identity.accounts.disable")}
              disabled
              style={touchStyle()}
            />
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.accounts.superProtected")}</Text>
          </If>
          <If
            when={!props.superAdmin && can("account.manage")}
            else={
              <If when={!props.superAdmin}>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.accounts.statusMissing")}</Text>
              </If>
            }
          >
            <Button
              testID="account-disable"
              variant={props.disabled ? "outline" : "destructive"}
              label={props.disabled ? t("identity.accounts.enable") : t("identity.accounts.disable")}
              accessibilityLabel={props.disabled ? t("identity.accounts.enable") : t("identity.accounts.disable")}
              loading={busy()}
              onPress={() => {
                if (props.disabled) void identityAccess.setAccountDisabled(props.accountId, false);
                else disableAccountRequest.set({ accountId: props.accountId, name: props.name });
              }}
              style={touchStyle()}
            />
          </If>
        </View>
      </View>
      <Hairline />
      <View style={{ flexDirection: "column", gap: space.md }}>
        <SectionLabel text={t("identity.accounts.password")} />
        <If when={props.superAdmin}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {t("identity.accounts.superPasswordNote")}
          </Text>
        </If>
        <If when={!props.superAdmin && props.botAccount}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {t("identity.accounts.botPasswordNote")}
          </Text>
        </If>
        <If when={!props.superAdmin && props.kind === "service"}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {t("identity.accounts.servicePasswordNote")}
          </Text>
        </If>
        <If
          when={!props.superAdmin && !props.botAccount && props.kind !== "service" && canResetCredentials()}
          else={
            <If when={!props.superAdmin && !props.botAccount && props.kind !== "service"}>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.accounts.resetMissing")}</Text>
            </If>
          }
        >
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
            <Button
              testID="account-reset"
              variant="outline"
              label={t("identity.accounts.resetPassword")}
              accessibilityLabel={t("identity.accounts.resetPassword")}
              onPress={() => resetPasswordRequest.set({ accountId: props.accountId, name: props.name })}
              style={touchStyle()}
            />
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
              {t("identity.accounts.resetHint")}
            </Text>
          </View>
        </If>
      </View>
      <If when={props.kind === "service"}>
        <Hairline />
        <AccountKeysPanel accountId={props.accountId} name={props.name} disabled={props.disabled} />
      </If>
      <If when={error() !== null}>
        <StateNote tone="danger" icon="alert" text={error() ?? ""} />
      </If>
    </View>
  );
}

// ---- account-level service keys (keel-account-api-keys) --------------------

function AccountKeysPanel(props: { accountId: string; name: string; disabled: boolean }) {
  const manage = () => can("account.manage");
  effect(() => {
    if (!manage()) return;
    if (identityAccess.accountKeysAccountId() === props.accountId) return;
    void identityAccess.loadAccountKeys(props.accountId);
  });
  const keys = () => identityAccess.accountKeys();
  const active = () => keys().filter((key) => !key.revokedAt);
  const revoked = () => keys().filter((key) => key.revokedAt);
  return (
    <View testID="account-keys" style={{ flexDirection: "column", gap: space.md }}>
      <SectionLabel text={t("identity.account.keys.title")} note={t("identity.account.keys.hint")} />
      <If
        when={manage()}
        else={
          <StateNote
            tone="warning"
            icon="lock"
            text={t("identity.account.keys.permission")}
          />
        }
      >
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {t("identity.account.keys.count", { active: String(active().length), revoked: String(revoked().length) })}
          </Text>
          <Button
            testID="account-key-issue"
            size={isMobile() ? "lg" : "sm"}
            label={t("identity.account.keys.issue")}
            accessibilityLabel={t("identity.account.keys.issue")}
            disabled={props.disabled}
            onPress={() => {
              accountKeyIssueLabel.set("");
              accountKeyIssueOpen.set(true);
            }}
            style={{ marginLeft: "auto", ...touchStyle() }}
          />
        </View>
        <Text style={{ fontSize: typeScale.sm, lineHeight: Math.round(typeScale.sm * lineHeight.normal), color: color.mutedForeground }}>
          {t("identity.account.keys.body")}
        </Text>
        <If when={identityAccess.accountKeysError() !== null}>
          <If when={identityAccess.accountKeysError()?.status === 403} else={<PageError
            title={t("identity.account.keys.errorTitle")}
            message={identityAccess.accountKeysError()?.message ?? ""}
            requestId={identityAccess.accountKeysError()?.requestId}
            onRetry={() => void identityAccess.loadAccountKeys(props.accountId)}
            retrying={identityAccess.accountKeysLoading()}
            testID="account-keys-error"
          />}>
            <PagePermission
              capability={capabilityLabel(identityAccess.accountKeysError()?.requiredKey ?? "account.manage")}
              capabilityKey={identityAccess.accountKeysError()?.requiredKey ?? "account.manage"}
            />
          </If>
        </If>
        <If when={identityAccess.accountKeysLoading() && !identityAccess.accountKeysLoaded()}>
          <PageLoading rows={3} testID="account-keys-loading" />
        </If>
        <If when={identityAccess.accountKeysLoaded() && identityAccess.accountKeysError() === null && keys().length === 0}>
          <PageEmpty
            icon="key"
            title={t("identity.account.keys.emptyTitle")}
            description={t("identity.account.keys.emptyBody")}
            primaryLabel={t("identity.account.keys.issue")}
            onPrimary={() => {
              accountKeyIssueLabel.set("");
              accountKeyIssueOpen.set(true);
            }}
          />
        </If>
        <If when={keys().length > 0}>
          <View style={{ flexDirection: "column" }}>
            <Each of={keys()} key={(key) => key.keyId}>
              {(key) => <AccountKeyRow keyView={key()} accountId={props.accountId} />}
            </Each>
          </View>
        </If>
      </If>
    </View>
  );
}

function AccountKeyRow(props: { keyView: AccountKeyView; accountId: string }) {
  const revoked = () => !!props.keyView.revokedAt;
  return (
    <View
      testID={`account-key-${props.keyView.keyId}`}
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: space.md,
        minHeight: rowHeight.index,
        borderTopWidth: 1,
        borderTopColor: color.border,
        opacity: revoked() ? 0.6 : 1,
      }}
    >
      <View style={{ flex: 1, minWidth: 0 }}>
        <Text style={{ fontSize: typeScale.base, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
          {props.keyView.label || t("identity.account.keys.unnamed")}
        </Text>
        <Text style={{ fontFamily: font.mono, fontSize: typeScale.key, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
          {props.keyView.prefix}… · {t("identity.account.keys.lastUsed", { when: formatWhen(props.keyView.lastUsedAt) })}
        </Text>
      </View>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
        {t("identity.account.keys.created", { when: formatWhen(props.keyView.createdAt) })}
      </Text>
      <If when={revoked()} else={
        <Button
          testID={`account-key-revoke-${props.keyView.keyId}`}
          variant="ghost"
          size="sm"
          label={t("identity.account.keys.revoke")}
          accessibilityLabel={`${t("identity.account.keys.revoke")} ${props.keyView.label}`}
          onPress={() => accountKeyRevoke.set({ accountId: props.accountId, keyId: props.keyView.keyId, label: props.keyView.label })}
          style={touchStyle()}
        />
      }>
        <Badge variant="secondary" label={t("identity.account.keys.revoked")} />
      </If>
    </View>
  );
}

function AccountKeyIssueDialog(props: { accountId: string; name: string }) {
  return (
    <Dialog
      testID="account-key-issue-dialog"
      open={accountKeyIssueOpen()}
      title={t("identity.account.keys.issueTitle")}
      description={t("identity.account.keys.issueDescription", { name: props.name })}
      onOpenChange={(open) => {
        if (!open) accountKeyIssueOpen.set(false);
      }}
      footer={
        <>
          <Button variant="outline" label={t("common.cancel")} accessibilityLabel={t("common.cancel")} onPress={() => accountKeyIssueOpen.set(false)} style={touchStyle()} />
          <Button
            testID="account-key-issue-confirm"
            label={identityAccess.accountKeyBusy() === "issue" ? t("identity.account.keys.issuing") : t("identity.account.keys.issue")}
            accessibilityLabel={t("identity.account.keys.issue")}
            loading={identityAccess.accountKeyBusy() === "issue"}
            onPress={() => {
              void identityAccess.issueAccountKey(props.accountId, accountKeyIssueLabel()).then((ok) => {
                if (ok) accountKeyIssueOpen.set(false);
              });
            }}
            style={touchStyle()}
          />
        </>
      }
    >
      <View style={{ flexDirection: "column", gap: space.sm }}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.account.keys.label")}</Text>
        <Input
          testID="account-key-issue-label"
          value={accountKeyIssueLabel()}
          onChange={accountKeyIssueLabel.set}
          placeholder={t("identity.account.keys.labelPlaceholder")}
          accessibilityLabel={t("identity.account.keys.label")}
          size="field"
        />
        <If when={identityAccess.accountActionError() !== null}>
          <StateNote tone="danger" icon="alert" text={identityAccess.accountActionError() ?? ""} />
        </If>
      </View>
    </Dialog>
  );
}

function AccountKeyIssuedDialog() {
  const issued = () => identityAccess.issuedAccountKey();
  const copied = () => accountKeyCopied();
  return (
    <Dialog
      testID="account-key-issued-dialog"
      open={issued() !== null}
      title={t("identity.account.keys.issuedTitle")}
      description={t("identity.account.keys.issuedDescription")}
      onOpenChange={(open) => {
        if (!open) {
          identityAccess.closeIssuedAccountKey();
          accountKeyCopied.set(false);
        }
      }}
      footer={
        <Button
          testID="account-key-issued-done"
          label={t("identity.account.keys.saved")}
          accessibilityLabel={t("identity.account.keys.saved")}
          onPress={() => {
            identityAccess.closeIssuedAccountKey();
            accountKeyCopied.set(false);
          }}
          style={touchStyle()}
        />
      }
    >
      <View style={{ flexDirection: "column", gap: space.md }}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {issued()?.key.label || t("identity.account.keys.unnamed")} · {t("identity.account.keys.prefix", { prefix: issued()?.key.prefix ?? "" })}
        </Text>
        {/* Retained-migration gap: sg InputGroupInput has no readonly/maxLength/style
            contract, so the one-time plaintext uses the sg-backed kit Input + a trailing copy Button. */}
        <Input
          testID="account-key-issued-plaintext"
          value={issued()?.plaintext ?? ""}
          readonly
          accessibilityLabel={t("identity.account.keys.issuedTitle")}
          trailing={
            <Button
              testID="account-key-issued-copy"
              variant="ghost"
              size="sm"
              icon="copy"
              label={t("identity.account.keys.copy")}
              accessibilityLabel={t("identity.account.keys.copy")}
              onPress={() => {
                void copyText(issued()?.plaintext ?? "").then((ok) => accountKeyCopied.set(ok));
              }}
            />
          }
        />
        <If when={copied()}>
          <Text style={{ fontSize: typeScale.sm, color: color.success }}>{t("identity.account.keys.copied")}</Text>
        </If>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{issued()?.notice}</Text>
      </View>
    </Dialog>
  );
}

function AccountKeyRevokeDialog() {
  const target = () => accountKeyRevoke();
  return (
    <AlertDialog
      testID="account-key-revoke-dialog"
      open={target() !== null}
      title={t("identity.account.keys.revokeTitle")}
      description={t("identity.account.keys.revokeDescription", { label: target()?.label || t("identity.account.keys.unnamed") })}
      confirmLabel={t("identity.account.keys.revoke")}
      cancelLabel={t("common.cancel")}
      destructive
      onConfirm={() => {
        const current = target();
        if (!current) return;
        accountKeyRevoke.set(null);
        void identityAccess.revokeAccountKey(current.accountId, current.keyId);
      }}
    />
  );
}

// ---- dialogs (module-level so a route change keeps them closed) -------------

type AccountKind = "human" | "bot" | "service";

/** A 精灵 is a real Bot plus its account: the tab uses the same four-key
 * predicate as the Bot chapter's inline create (`bot.create` + account/role/
 * profile document keys). */
const canStoreSpriteProfile = canCreateSpriteAccount;

/** A 精灵 is a real Bot plus its account. The fixture has no identity event
 * stream, so a create must refresh both projections itself or the Bot index
 * keeps showing the pre-create list. */
const refreshSpriteIndexes = async (): Promise<void> => {
  await Promise.all([
    identityAccess.loadAccounts(),
    can("bot.read") ? botAccess.loadBots() : Promise.resolve(),
  ]);
};

/** The one-time result of a successful account create (controller input). */
interface CreatedAccount {
  name: string;
  kind: AccountKind;
  password: string;
  accountId: string;
  botId?: string;
  plaintext?: string;
  keyPrefix?: string;
  keyError?: string | null;
}

const createAccountDialog = createFormDialog<CreatedAccount>();
const createAccountFixedKind = createCell<AccountKind | null>(null);
const addGroupDialog = createSheet();
const removeGroupRequest = createKeyedTarget<{ accountId: string; groupId: string; name: string }>();
const disableAccountRequest = createKeyedTarget<{ accountId: string; name: string }>();
const resetPasswordRequest = createKeyedTarget<{ accountId: string; name: string }>();
const accountKeyIssueOpen = createSheet();
const accountKeyIssueLabel = createCell("");
const accountKeyRevoke = createKeyedTarget<{ accountId: string; keyId: string; label: string }>();
const accountKeyCopied = createToggle();
const accountCreatedKeyCopied = createToggle();

/** Open the one account dialog. `kind` fixes the type and hides the tabs; the
 * Bot chapter uses it to create a 精灵 without forking the form. */
export function openCreateAccount(kind?: AccountKind) {
  createAccountFixedKind.set(kind ?? null);
  createAccountDialog.syncOpen(true);
}

/** 新建账号: one form for 用户 / 精灵 / 服务. A human gets a generated temporary
 * password shown once. 精灵 creates a real Bot (inline account + persona +
 * model) and issues a Bot-bound key; 服务 creates an account and its first
 * account-level key in one server transaction. Neither key-based kind takes a
 * password, and no kind claims a credential the server did not return. */
export function CreateAccountDialog() {
  const username = createCell("");
  const displayName = createCell("");
  const kind = createCell<AccountKind>("human");
  const password = createCell("");
  const personaName = createCell("");
  const persona = createCell("");
  const spriteKind = createCell("text");
  const spriteModel = createCell("");
  const busy = () => createAccountDialog.busy();
  const error = () => createAccountDialog.errorText();
  const created = () => createAccountDialog.result();
  const fixedKind = () => createAccountFixedKind();
  const open = () => createAccountDialog.open();
  const reset = () => {
    username.set("");
    displayName.set("");
    kind.set(fixedKind() ?? "human");
    password.set(temporaryPassword());
    personaName.set("");
    persona.set("");
    spriteKind.set("text");
    spriteModel.set("");
    createAccountDialog.clearInputs();
    accountCreatedKeyCopied.set(false);
    identityAccess.accountActionError.set(null);
  };
  const close = () => {
    // A pending create owns the dialog; the form-dialog machine rejects close
    // while busy, so close+reopen cannot race two submissions.
    if (busy()) return;
    createAccountDialog.close();
    accountCreatedKeyCopied.set(false);
  };
  // The Bot path needs a runnable default model; load the registry when that
  // kind becomes visible rather than at app boot.
  effect(() => {
    if (createAccountDialog.open() && kind() === "bot" && !store.registryLoaded() && !store.modelsError()) {
      void store.loadRegistry();
    }
  });
  // Opening the dialog starts a clean form: a previous success's one-time
  // credential must never reappear behind a new attempt.
  let wasOpen = false;
  effect(() => {
    const openNow = createAccountDialog.open();
    if (openNow && !wasOpen) reset();
    wasOpen = openNow;
  });
  const spriteModelItems = () =>
    store
      .models()
      .filter((model) => model.selectable !== false && model.executable !== false)
      .map((model) => ({
        value: `${model.providerId}/${model.modelId}`,
        title: `${model.modelId} · ${model.providerId}`,
        group: model.providerId,
      }));
  const spriteModelOf = (key: string): ModelRef | undefined => {
    const [providerId, modelId] = key.split("/");
    return providerId && modelId ? { providerId, modelId } : undefined;
  };
  const submit = async () => {
    if (busy()) return;
    // Capture the submitted values before the writes: the form is disabled
    // while busy, and a late re-read of a signal must not describe a different
    // kind/password/persona than the one the server received.
    const submittedKind = kind();
    const submittedUsername = username().trim();
    const submittedDisplayName = displayName().trim();
    const submittedPassword = password();
    const submittedPersonaName = personaName().trim();
    const submittedPersona = persona().trim();
    const submittedSpriteKind = spriteKind();
    const submittedSpriteModel = spriteModelOf(spriteModel());
    if (!submittedUsername) {
      createAccountDialog.invalid(t("identity.account.create.error.usernameRequired"));
      return;
    }
    if (submittedKind === "human" && Array.from(submittedPassword).length < 8) {
      createAccountDialog.invalid(t("identity.account.create.error.passwordLength"));
      return;
    }
    if (submittedKind === "bot" && !submittedPersona) {
      createAccountDialog.invalid(t("identity.account.create.error.personaRequired"));
      return;
    }
    if (submittedKind === "bot" && !canStoreSpriteProfile()) {
      createAccountDialog.invalid(t("identity.account.create.error.profileCapability"));
      return;
    }
    if (submittedKind === "bot" && !submittedSpriteModel) {
      createAccountDialog.invalid(t("identity.account.create.error.modelRequired"));
      return;
    }
    createAccountDialog.begin();
    if (submittedKind === "bot") {
      const outcome = await identityAccess.createSprite({
        username: submittedUsername,
        displayName: submittedDisplayName || undefined,
        personaName: submittedPersonaName || undefined,
        persona: submittedPersona,
        modelKind: submittedSpriteKind,
        defaultModel: submittedSpriteModel!,
      });
      if (outcome.ok || outcome.step === "key") await refreshSpriteIndexes();
      if (!outcome.ok) {
        if (outcome.step === "key") {
          createAccountDialog.succeed({
            name: submittedDisplayName || submittedUsername,
            kind: "bot",
            password: "",
            accountId: outcome.accountId ?? "",
            botId: outcome.botId,
            keyError: t("identity.account.create.spriteKeyFailed", { message: outcome.message }),
          });
          return;
        }
        createAccountDialog.fail(outcome.message || t("identity.account.create.error.generic"));
        return;
      }
      createAccountDialog.succeed({
        name: submittedDisplayName || submittedUsername,
        kind: "bot",
        password: "",
        accountId: outcome.accountId,
        botId: outcome.botId,
        plaintext: outcome.issuedKey.plaintext,
        keyPrefix: outcome.issuedKey.key.prefix,
        keyError: null,
      });
      return;
    }
    const result = await identityAccess.createAccount({
      username: submittedUsername,
      displayName: submittedDisplayName || undefined,
      kind: submittedKind,
      ...(submittedKind === "human" ? { password: submittedPassword } : {}),
      ...(submittedKind === "service" ? { issueKey: true } : {}),
    });
    if (!result) {
      const failure = identityAccess.accountActionFailure();
      const issue = failure?.issues?.find((entry) => entry.field === "username");
      // The server's prose is English; map its stable code back to the form's
      // language. Other failures keep their server/field message.
      const mapped =
        failure?.code === "username_taken"
          ? t("identity.account.create.usernameTaken")
          : failure?.code === "invalid_username" && issue
            ? t("identity.account.create.usernameInvalid")
            : undefined;
      createAccountDialog.fail(mapped ?? issue?.message ?? identityAccess.accountActionError() ?? t("identity.account.create.error.generic"));
      return;
    }
    const account = result.account;
    createAccountDialog.succeed({
      name: account.displayName || account.username,
      kind: submittedKind,
      password: submittedPassword,
      accountId: account.accountId,
      plaintext: result.issuedKey?.plaintext,
      keyPrefix: result.issuedKey?.key.prefix,
      keyError:
        submittedKind === "service" && !result.issuedKey
          ? t("identity.account.create.serviceKeyMissing")
          : null,
    });
  };
  const retrySpriteKey = async () => {
    const current = created();
    if (!current?.botId) return;
    const issued = await identityAccess.issueSpriteKey(current.botId);
    if (issued) {
      createAccountDialog.updateResult({ ...current, plaintext: issued.plaintext, keyPrefix: issued.key.prefix, keyError: null });
    } else {
      createAccountDialog.updateResult({ ...current, keyError: identityAccess.accountActionError() ?? t("identity.account.create.error.generic") });
    }
  };
  return (
    <Dialog
      testID="account-create-dialog"
      open={open()}
      onOpenChange={(open) => {
        if (!open) close();
      }}
      title={created() ? t("identity.account.create.successTitle") : t("identity.account.create.title")}
      description={created() ? t("identity.account.create.successDescription") : t("identity.account.create.description")}
      footer={
        created() ? (
          <>
            <Button variant="outline" label={t("common.close")} accessibilityLabel={t("common.close")} onPress={close} style={touchStyle()} />
            <Button
              label={t("identity.account.create.view")}
              accessibilityLabel={t("identity.account.create.view")}
              onPress={() => {
                const accountId = created()?.accountId ?? "";
                close();
                if (accountId) navigateAfterDialogClose(() => store.openIdentityObject("accounts", accountId));
              }}
              style={touchStyle()}
            />
          </>
        ) : (
          <>
            <Button variant="ghost" label={t("common.cancel")} accessibilityLabel={t("common.cancel")} disabled={busy()} onPress={close} style={touchStyle()} />
            <Button
              testID="account-create-submit"
              label={busy() ? t("identity.account.create.creating") : t("identity.account.create.submit")}
              accessibilityLabel={t("identity.account.create.submit")}
              loading={busy()}
              disabled={
                busy() ||
                !username().trim() ||
                (kind() === "human" && Array.from(password()).length < 8) ||
                (kind() === "bot" && (!persona().trim() || !spriteModelOf(spriteModel())))
              }
              onPress={() => void submit()}
              style={touchStyle()}
            />
          </>
        )
      }
    >
      <If when={created() !== null} else={<CreateAccountForm username={username} displayName={displayName} kind={kind} fixedKind={fixedKind} password={password} personaName={personaName} persona={persona} spriteKind={spriteKind} spriteModel={spriteModel} spriteModelItems={spriteModelItems} error={error} busy={busy} />}>
        <View style={{ flexDirection: "column", gap: space.md }}>
          <Text style={{ fontSize: typeScale.base, color: color.foreground }}>
            {t("identity.account.create.successBody", { name: created()?.name ?? "" })}
          </Text>
          <If when={created()?.kind === "human"}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.account.create.tempPassword")}</Text>
            <View
              style={{
                padding: space.md,
                borderRadius: radius.md, ...corners(),
                borderWidth: 1,
                borderColor: color.border,
                backgroundColor: color.muted,
              }}
            >
              <Text style={{ fontFamily: font.mono, fontSize: typeScale.caption, color: color.foreground, userSelect: "text" }}>
                {created()?.password ?? ""}
              </Text>
            </View>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.account.create.tempPasswordNote")}</Text>
          </If>
          <If when={created()?.kind === "bot" || created()?.kind === "service"}>
            <If
              when={created()?.plaintext !== undefined}
              else={
                <View style={{ flexDirection: "column", gap: space.sm }}>
                  <StateNote tone="warning" icon="alert" text={created()?.keyError ?? t("identity.account.create.serviceKeyMissing")} />
                  <If when={created()?.kind === "bot" && created()?.botId !== undefined}>
                    <Button
                      testID="account-create-key-retry"
                      variant="outline"
                      label={t("identity.account.create.retryKey")}
                      accessibilityLabel={t("identity.account.create.retryKey")}
                      onPress={() => void retrySpriteKey()}
                      style={touchStyle()}
                    />
                  </If>
                </View>
              }
            >
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.account.create.keyOnce")}</Text>
              <View testID="account-create-issued-key">
                <Input
                  testID="account-create-issued-key-value"
                  value={created()?.plaintext ?? ""}
                  readonly
                  accessibilityLabel={t("identity.account.create.keyOnce")}
                  trailing={
                    <Button
                      testID="account-create-copy-key"
                      variant="ghost"
                      size="sm"
                      icon="copy"
                      label={t("identity.account.create.copyKey")}
                      accessibilityLabel={t("identity.account.create.copyKey")}
                      onPress={() => {
                        void copyText(created()?.plaintext ?? "").then((ok) => accountCreatedKeyCopied.set(ok));
                      }}
                    />
                  }
                />
              </View>
              <If when={accountCreatedKeyCopied()}>
                <Text style={{ fontSize: typeScale.sm, color: color.success }}>{t("identity.account.keys.copied")}</Text>
              </If>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.account.create.keyNote")}</Text>
            </If>
          </If>
          <If when={created()?.keyError && created()?.plaintext !== undefined}>
            <StateNote tone="warning" icon="alert" text={created()?.keyError ?? ""} />
          </If>
        </View>
      </If>
    </Dialog>
  );
}

function CreateAccountForm(props: {
  username: { (): string; set: (value: string) => void };
  displayName: { (): string; set: (value: string) => void };
  kind: { (): AccountKind; set: (value: AccountKind) => void };
  fixedKind: { (): AccountKind | null };
  password: { (): string; set: (value: string) => void };
  personaName: { (): string; set: (value: string) => void };
  persona: { (): string; set: (value: string) => void };
  spriteKind: { (): string; set: (value: string) => void };
  spriteModel: { (): string; set: (value: string) => void };
  spriteModelItems: () => Array<{ value: string; title: string; group?: string }>;
  error: { (): string | null };
  busy: { (): boolean };
}) {
  const fixed = () => props.fixedKind() !== null;
  return (
    <View style={{ flexDirection: "column", gap: space.md }}>
      <If when={fixed()}>
        <StateNote tone="info" icon="info" text={t("identity.account.create.fixedSprite")} />
      </If>
      <If when={!fixed()}>
        <Tabs
          testID="account-create-kind"
          accessibilityLabel={t("identity.account.create.kind")}
          value={props.kind()}
          onChange={(id) => props.kind.set(id as "human" | "bot" | "service")}
          items={[
            { id: "human", label: t("identity.kind.human"), disabled: props.busy(), testID: "account-create-kind-human" },
            {
              id: "bot",
              label: t("identity.kind.bot"),
              disabled: props.busy() || !canStoreSpriteProfile(),
              testID: "account-create-kind-bot",
            },
            { id: "service", label: t("identity.kind.service"), disabled: props.busy(), testID: "account-create-kind-service" },
          ]}
        />
      </If>
      <If when={!canStoreSpriteProfile()}>
        <StateNote tone="info" icon="info" text={t("identity.account.create.spriteNeedsProfile")} />
      </If>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
        {t("identity.account.create.kindHint")}
      </Text>
      <Field label={t("identity.account.create.username")} required hint={t("identity.account.create.usernameHint")}>
        <Input
          testID="account-create-username"
          disabled={props.busy()}
          value={props.username()}
          onChange={(value) => props.username.set(value)}
          placeholder={t("identity.account.create.usernamePlaceholder")}
          accessibilityLabel={t("identity.account.create.username")}
          size="field"
        />
      </Field>
      <Field label={t("identity.account.create.displayName")} hint={t("identity.account.create.displayNameHint")}>
        <Input
          testID="account-create-name"
          disabled={props.busy()}
          value={props.displayName()}
          onChange={(value) => props.displayName.set(value)}
          placeholder={t("identity.account.create.displayNamePlaceholder")}
          accessibilityLabel={t("identity.account.create.displayName")}
          size="field"
        />
      </Field>
      <If when={props.kind() === "human"}>
        <Field label={t("identity.account.create.password")} hint={t("identity.account.create.passwordHint")}>
          <InputGroup orientation="inline">
            <InputGroupInput
              testID="account-create-password"
              disabled={props.busy()}
              value={props.password()}
              onChange={(value) => props.password.set(value)}
              accessibilityLabel={t("identity.account.create.password")}
            />
            <InputGroupAddon align="inline-end">
              <Button
                variant="outline"
                size="sm"
                label={t("identity.account.create.regenerate")}
                accessibilityLabel={t("identity.account.create.regenerate")}
                disabled={props.busy()}
                onPress={() => props.password.set(temporaryPassword())}
              />
            </InputGroupAddon>
          </InputGroup>
        </Field>
      </If>
      <If when={props.kind() === "bot"}>
        <Field label={t("identity.account.create.personaName")} hint={t("identity.account.create.personaNameHint")}>
          <Input
            testID="account-create-persona-name"
            disabled={props.busy()}
            value={props.personaName()}
            onChange={(value) => props.personaName.set(value)}
            placeholder={props.displayName() || props.username()}
            accessibilityLabel={t("identity.account.create.personaName")}
            size="field"
          />
        </Field>
        <Field label={t("identity.account.create.persona")} hint={t("identity.account.create.personaHint")} required>
          <PersonaEditor
            value={props.persona}
            onChange={props.persona.set}
            placeholder={t("identity.account.create.personaPlaceholder")}
            testID="account-create-persona"
            disabled={props.busy()}
          />
        </Field>
        <Field label={t("identity.bot.create.modelKind")}>
          <Select
            testID="account-create-model-kind"
            size="field"
            items={[
              { value: "text", title: t("identity.modelKind.text") },
              { value: "image", title: t("identity.modelKind.image") },
              { value: "decision", title: t("identity.modelKind.decision") },
              { value: "realtime", title: t("identity.modelKind.realtime") },
            ]}
            value={props.spriteKind()}
            onChange={(value) => props.spriteKind.set(value ?? "text")}
            accessibilityLabel={t("identity.bot.create.modelKind")}
          />
        </Field>
        <Field
          label={t("identity.bot.create.defaultModel")}
          hint={props.spriteModelItems().length === 0 ? t("identity.bot.create.defaultModelHint") : undefined}
        >
          <Combobox
            testID="account-create-model"
            inputTestID="account-create-model-input"
            size="field"
            items={props.spriteModelItems()}
            value={props.spriteModel() ? [props.spriteModel()] : []}
            disabled={props.spriteModelItems().length === 0}
            onChange={(values) => props.spriteModel.set(values[0] ?? "")}
            cleanable={false}
            accessibilityLabel={t("identity.bot.create.defaultModel")}
          />
        </Field>
      </If>
      <If when={props.error() !== null}>
        <StateNote tone="danger" icon="alert" text={props.error() ?? ""} />
      </If>
    </View>
  );
}

/** 加入权限组: every group the account is not in, with its member count. */
export function AddGroupDialog(props: { accountId: string }) {
  const query = createCell("");
  const action = createActionTarget<string>();
  const busy = () => action.target();
  const error = () => action.errorText();
  const joined = () => new Set((identityAccess.accountDetail()?.groups ?? []).map((group) => group.groupId));
  const rows = () =>
    identityAccess.groups().filter((group) => {
      if (joined().has(group.groupId)) return false;
      // The server refuses a membership whose group carries a grant the caller
      // cannot grant; a group whose detail is unread is unknown, not allowed.
      if (!canGrantGroupMembership(identityAccess.groupDetailOf(group.groupId))) return false;
      const text = query().trim().toLowerCase();
      return !text || group.name.toLowerCase().includes(text) || groupDisplayName(group.name, group.builtin).toLowerCase().includes(text);
    });
  const close = () => addGroupDialog.set(false);
  const add = async (groupId: string) => {
    action.start(groupId);
    const ok = await identityAccess.addAccountGroup(props.accountId, groupId);
    if (ok) {
      action.finish();
      close();
    } else action.fail(identityAccess.accountActionError() ?? t("identity.accounts.addGroupFailed"));
  };
  return (
    <Dialog
      testID="account-add-group-dialog"
      open={addGroupDialog()}
      onOpenChange={(open) => {
        if (!open) close();
      }}
      title={t("identity.accounts.addGroup")}
      description={t("identity.accounts.addGroupHint")}
      maxHeight={isMobile() ? overlay.search : overlay.picker}
      footer={<Button variant="ghost" label={t("identity.accounts.close")} accessibilityLabel={t("identity.accounts.closeAddGroup")} onPress={close} style={touchStyle()} />}
    >
      <Input
        testID="account-add-group-search"
        value={query()}
        onChange={(value) => query.set(value)}
        placeholder={t("identity.accounts.searchGroups")}
        accessibilityLabel={t("identity.accounts.searchGroups")}
        size="field"
      />
      <If when={rows().length === 0}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("identity.accounts.addGroupEmpty")}
        </Text>
      </If>
      <View style={{ flexDirection: "column" }}>
        <Each of={rows()} key={(group) => group.groupId}>
          {(group) => (
            <PressRow
              testID={`account-add-group-${group().groupId}`}
              accessibilityLabel={t("identity.accounts.joinGroupNamed", { name: groupDisplayName(group().name, group().builtin) })}
              onPress={() => void add(group().groupId)}
              disabled={action.busy()}
            >
              <View style={{ flex: 1, minWidth: 0 }}>
                <Text style={{ fontSize: typeScale.base, color: color.foreground }}>
                  {groupDisplayName(group().name, group().builtin)}
                  {group().builtin ? <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.accounts.builtinTag")}</Text> : null}
                </Text>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                  {group().memberCount !== undefined ? t("identity.accounts.membersAndGrants", { members: group().memberCount ?? 0, grants: group().grantCount ?? 0 }) : t("identity.accounts.membersUnread")}
                </Text>
              </View>
              <If when={busy() === group().groupId} else={<Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.accounts.join")}</Text>}>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.accounts.joining")}</Text>
              </If>
            </PressRow>
          )}
        </Each>
      </View>
      <If when={error() !== null}>
        <StateNote tone="danger" icon="alert" text={error() ?? ""} />
      </If>
    </Dialog>
  );
}

/** The three confirmations the account page raises: disable, remove a group
 * membership, reset a password (with its one-time result). */
export function AccountConfirmations() {
  const disable = () => disableAccountRequest();
  const remove = () => removeGroupRequest();
  return (
    <>
      <AlertDialog
        testID="account-disable-dialog"
        open={disable() !== null}
        title={t("identity.accounts.disableTitle")}
        description={t("identity.accounts.disableBody", { name: disable()?.name ?? "" })}
        confirmLabel={t("identity.accounts.disableConfirm")}
        cancelLabel={t("common.cancel")}
        destructive
        onConfirm={() => {
          const request = disable();
          disableAccountRequest.set(null);
          if (request) void identityAccess.setAccountDisabled(request.accountId, true, t("identity.accounts.disableAudit"));
        }}
        onCancel={() => disableAccountRequest.set(null)}
      />
      <AlertDialog
        testID="account-remove-group-dialog"
        open={remove() !== null}
        title={t("identity.accounts.removeGroupTitle")}
        description={t("identity.accounts.removeGroupBody", { name: remove()?.name ?? "" })}
        confirmLabel={t("identity.accounts.removeGroupConfirm")}
        cancelLabel={t("common.cancel")}
        destructive
        onConfirm={() => {
          const request = remove();
          removeGroupRequest.set(null);
          if (request) void identityAccess.removeAccountGroup(request.accountId, request.groupId);
        }}
        onCancel={() => removeGroupRequest.set(null)}
      />
      <ResetPasswordDialog />
      <AddGroupDialog accountId={identityAccess.accountDetailId() ?? ""} />
      <AccountKeyIssueDialog
        accountId={identityAccess.accountDetailId() ?? ""}
        name={identityAccess.accountDetail()?.account.displayName ?? ""}
      />
      <AccountKeyIssuedDialog />
      <AccountKeyRevokeDialog />
    </>
  );
}

function ResetPasswordDialog() {
  const request = () => resetPasswordRequest();
  const password = createCell("");
  const dialog = createFormDialog<string>();
  const busy = () => dialog.busy();
  const done = () => dialog.done();
  const error = () => dialog.errorText();
  let seededFor: string | null = null;
  // Seed the one-time value when a new target opens the dialog (never during
  // render: this is a write, and it belongs in an effect).
  effect(() => {
    const target = request();
    if (!target) return;
    dialog.syncOpen(true);
    if (target.accountId === seededFor) return;
    seededFor = target.accountId;
    password.set(temporaryPassword());
    dialog.clearInputs();
  });
  const close = () => {
    resetPasswordRequest.set(null);
    seededFor = null;
    dialog.reset();
  };
  const submit = async () => {
    const target = request();
    if (!target || busy()) return;
    dialog.begin();
    const ok = await identityAccess.resetAccountPassword(target.accountId, password());
    if (ok) dialog.succeed(password());
    else dialog.fail(identityAccess.accountActionError() ?? t("identity.accounts.resetFailed"));
  };
  return (
    <Dialog
      testID="account-reset-dialog"
      open={request() !== null && dialog.open()}
      onOpenChange={(open) => {
        if (!open) close();
      }}
      title={done() ? t("identity.accounts.resetDoneTitle") : t("identity.accounts.resetTitle", { name: request()?.name ?? "" })}
      description={done() ? t("identity.accounts.resetDoneBody") : t("identity.accounts.resetBody")}
      footer={
        done() ? (
          <Button label={t("identity.accounts.saved")} accessibilityLabel={t("identity.accounts.savedPassword")} onPress={close} style={touchStyle()} />
        ) : (
          <>
            <Button variant="ghost" label={t("common.cancel")} accessibilityLabel={t("identity.accounts.cancelReset")} onPress={close} style={touchStyle()} />
            <Button
              testID="account-reset-submit"
              label={busy() ? t("identity.accounts.resetting") : t("identity.accounts.resetConfirm")}
              accessibilityLabel={t("identity.accounts.resetConfirmLabel")}
              loading={busy()}
              disabled={busy()}
              onPress={() => void submit()}
              style={touchStyle()}
            />
          </>
        )
      }
    >
      <If when={done()} else={
        <View style={{ flexDirection: "column", gap: space.md }}>
          <Field label={t("identity.accounts.tempPassword")} hint={t("identity.accounts.tempPasswordHint")}>
            <InputGroup orientation="inline">
              <InputGroupInput
                testID="account-reset-password"
                value={password()}
                onChange={(value) => password.set(value)}
                accessibilityLabel={t("identity.accounts.tempPassword")}
              />
              <InputGroupAddon align="inline-end">
                <Button
                  variant="outline"
                  size="sm"
                  label={t("identity.accounts.regenerate")}
                  accessibilityLabel={t("identity.accounts.regenerateLabel")}
                  onPress={() => password.set(temporaryPassword())}
                />
              </InputGroupAddon>
            </InputGroup>
          </Field>
          <If when={error() !== null}>
            <StateNote tone="danger" icon="alert" text={error() ?? ""} />
          </If>
        </View>
      }>
        <View style={{ flexDirection: "column", gap: space.md }}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.account.create.tempPassword")}</Text>
          <View
            style={{
              padding: space.md,
              borderRadius: radius.md, ...corners(),
              borderWidth: 1,
              borderColor: color.border,
              backgroundColor: color.muted,
            }}
          >
            <Text style={{ fontFamily: font.mono, fontSize: typeScale.caption, color: color.foreground, userSelect: "text" }}>
              {password()}
            </Text>
          </View>
        </View>
      </If>
    </Dialog>
  );
}

/** The account page's empty paper (wide layout, nothing chosen yet). */
export function AccountsWelcome() {
  const empty = () => identityAccess.accounts().length === 0 && !identityAccess.accountsLoading();
  return (
    <PageEmpty
      testID="accounts-welcome"
      icon="shield"
      title={empty() ? t("identity.accounts.emptyTitle") : t("identity.accounts.selectTitle")}
      description={
        empty()
          ? t("identity.accounts.selectEmptyBody")
          : t("identity.accounts.selectBody")
      }
      primaryLabel={canManageAccounts() ? t("identity.accounts.new") : undefined}
      onPrimary={canManageAccounts() ? () => openCreateAccount() : undefined}
      secondaryLabel={empty() && canReadGroups() ? t("identity.accounts.emptyGroups") : undefined}
      onSecondary={empty() && canReadGroups() ? () => store.openIdentitySection("groups") : undefined}
    />
  );
}
