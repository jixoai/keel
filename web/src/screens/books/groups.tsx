// 04 身份 · 权限组 — change keel-bot-identity-access, A4.4a.
//
// The matrix is the one authorization surface (design P2): every key is a row
// with its risk, its `domain.action` token and one scope stamp. A scope above
// the caller's own is disabled with its reason in words (not a tooltip), a
// built-in group is read-only with 另存为副本 as the way forward, and the save
// is a ledger: the diff, the signatory, the number of members affected, one
// explicit confirmation for every widened high-risk key, then 保存并登记 — and
// the server writes the record. Nothing here is a second truth: the draft is a
// comparison against the last server answer, and a save re-reads the group.
import { effect, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { tCount } from "../../ui/locale";
import {
  AlertDialog,
  Avatar,
  Badge,
  Button,
  Checkbox,
  Dialog,
  Field,
  Input,
  ScrollArea,
  Sheet,
  Table,
  TableBodyRow,
  TableHeaderRow,
  Td,
  Th,
  Tooltip,
  alpha,
  color,
  font,
  lineHeight,
  overlayHeight,
  radius,
  rowHeight,
  space,
  typeScale,
  weight,
  zIndex,
  bandHeight,
  box,
  column,
  corners,
  overlay,
  touchTarget,} from "../../ui/kit";
import { Icon, type IconName } from "../../ui/icons";
import { store } from "../../data/store";
import {
  canGrantGroupMembership,
  canGrantMembership,
  canManageGroups,
  identityAccess,
  ownScopeOf,
  type GroupChange,
} from "../../data/identity-access";
import {
  allCapabilityDomains,
  capabilityLabel,
  capabilityOf,
  isKnownKey,
  riskLabelOf,
  scopeCeilingOf,
  scopeDisabledReason,
  scopeLabel,
  scopesOf,
} from "../../data/permission-catalog";
import {
  groupDisplayName,
  groupPresetDescription,
  isSuperAdminGroup,
  type PermissionGroupDetail,
  type PermissionGroupSummary,
} from "../../data/identity";
import {
  BOOK_FIELD_HEIGHT_PX,
  BandHead,
  Hairline,
  PageEmpty,
  PageError,
  PageLoading,
  PagePermission,
  PressRow,
  RiskBadge,
  SheetHead,
  StateNote,
  ScopeStamp,
  accountKindLabel,
  fieldHeightProp,
  formatWhen,
  isMobile,
  touchStyle,
} from "./common";
import { BackToIndex } from "./shell";

// ---- the index -------------------------------------------------------------

const visibleGroups = (): PermissionGroupSummary[] => {
  const query = identityAccess.groupsQuery().trim().toLowerCase();
  const rows = identityAccess.groups();
  if (!query) return rows;
  return rows.filter((group) => group.name.toLowerCase().includes(query) || groupDisplayName(group.name, group.builtin).toLowerCase().includes(query));
};

/** The group the paper opens on at ≥1440 when the route names none: the first
 * editable group (a read-only built-in is a poor first impression), else the
 * first row. An empty list has no default and shows the welcome. */
export const preferredGroupId = (): string | null => {
  const rows = identityAccess.groups();
  return (rows.find((group) => !group.builtin) ?? rows[0])?.groupId ?? null;
};

const membersText = (count: number): string =>
  tCount("identity.groups.membersCount", "identity.groups.membersCountOne", count);

const groupGrantText = (group: PermissionGroupSummary): string => {
  const row = identityAccess.groups().find((entry) => entry.groupId === group.groupId);
  if (!row || row.grantCount === undefined) return t("identity.accounts.membersUnread");
  if (isSuperAdminGroup(group.name)) return t("identity.groups.allCapabilities", { count: row.grantCount });
  return t("identity.groups.itemsCount", { count: row.grantCount });
};

const groupCountsOf = (group: PermissionGroupSummary): string => {
  const row = identityAccess.groups().find((entry) => entry.groupId === group.groupId);
  const loading =
    identityAccess.groupsLoading() ||
    (group.groupId === identityAccess.groupDetailId() && identityAccess.groupDetailLoading());
  if (loading && (row === undefined || row.grantCount === undefined)) return t("identity.groups.reading");
  if (!row || row.memberCount === undefined) return t("identity.accounts.membersUnread");
  const unsaved = group.groupId === identityAccess.groupDetailId() ? identityAccess.groupChanges().length : 0;
  return t("identity.groups.grantSummary", { grants: groupGrantText(group), members: membersText(row.memberCount), unsaved: unsaved ? t("identity.groups.unsavedPart", { count: unsaved }) : "" });
};

function GroupIndexRow(props: { group: PermissionGroupSummary; selected: boolean }) {
  return (
    <PressRow
      testID={`group-row-${props.group.groupId}`}
      accessibilityLabel={t("identity.groups.open", { name: groupDisplayName(props.group.name, props.group.builtin) })}
      selected={props.selected}
      onPress={() => store.openIdentityObject("groups", props.group.groupId)}
      style={{ borderBottomWidth: 0, minHeight: rowHeight.index, borderRadius: radius.sm , ...corners()}}
    >
      <Avatar name={groupDisplayName(props.group.name, props.group.builtin)} size="sm" />
      <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: 1 }}>
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
          {groupDisplayName(props.group.name, props.group.builtin)}
        </Text>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
          {props.group.builtin ? t("identity.groups.builtinPrefix") : ""}
          {groupCountsOf(props.group)}
        </Text>
      </View>
      <If when={props.group.groupId === identityAccess.groupDetailId() && identityAccess.groupChanges().length > 0}>
        <Badge variant="warning" label={t("identity.groups.change")} />
      </If>
    </PressRow>
  );
}

/** The identity chapter's permission-group index (≥1440). */
export function GroupsIndex() {
  const all = () => identityAccess.groups();
  const busy = () => identityAccess.groupsLoading() || identityAccess.groupsError() !== null;
  return (
    <View style={{ flex: 1, minHeight: 0, flexDirection: "column" }}>
      <View style={{ padding: space.lg, gap: space.md, borderBottomWidth: 1, borderBottomColor: color.border }}>
        <Input
          testID="groups-search"
          value={identityAccess.groupsQuery()}
          onChange={(value) => identityAccess.groupsQuery.set(value)}
          placeholder={t("identity.accounts.searchGroups")}
          accessibilityLabel={t("identity.accounts.searchGroups")}
          size="field"
        />
      </View>
      <ScrollArea testID="groups-index-scroll" accessibilityLabel={t("identity.groups.listLabel")} style={{ flex: 1, minHeight: 0 }}>
        <View style={{ flexDirection: "column", padding: space.sm, gap: space.xxs }}>
          <If when={identityAccess.groupsLoading() && identityAccess.groups().length === 0}>
            <PageLoading rows={5} columns={GROUPS_COLUMNS} cells={5} aligns={["start", "start", "end", "end", "start"]} testID="groups-index-loading" />
          </If>
          <If when={!identityAccess.groupsLoading() && identityAccess.groupsError() !== null}>
            <If
              when={identityAccess.groupsError()?.status === 403}
              else={
                <PageError
                  title={t("identity.groups.loadErrorNamed")}
                  message={identityAccess.groupsError()?.message ?? ""}
                  onRetry={() => void identityAccess.loadGroups()}
                  retrying={identityAccess.groupsLoading()}
                  requestId={identityAccess.groupsError()?.requestId}
                />
              }
            >
              <PagePermission
                capability={capabilityLabel(identityAccess.groupsError()?.requiredKey ?? "permission.read")}
                capabilityKey={identityAccess.groupsError()?.requiredKey ?? "permission.read"}
              />
            </If>
          </If>
          <If when={!identityAccess.groupsLoading() && identityAccess.groupsError() === null && visibleGroups().length === 0}>
            <If when={all().length === 0}>
              <View testID="groups-index-empty" style={{ padding: space.lg }}>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                  {t("identity.groups.indexEmpty")}
                </Text>
              </View>
            </If>
            <If when={all().length > 0}>
              <PageEmpty icon="shield" title={t("identity.groups.noMatch")} description={t("identity.groups.nameTakenHint")} />
            </If>
          </If>
          <Each of={visibleGroups()} key={(group) => group.groupId}>
            {(group) => (
              <GroupIndexRow
                group={group()}
                selected={(store.routeObjectId() ?? preferredGroupId()) === group().groupId}
              />
            )}
          </Each>
        </View>
      </ScrollArea>
      <View style={{ padding: space.lg, borderTopWidth: 1, borderTopColor: color.border }}>
        <If when={!canManageGroups()}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.groups.readonlyMissing")}</Text>
        </If>
        <If when={canManageGroups() && busy()}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.groups.loadFirst")}</Text>
        </If>
        <If when={canManageGroups() && !busy() && all().length > 0}>
          <Button
            testID="groups-create"
            variant="outline"
            size="field"
            icon="plus"
            label={t("identity.group.create.title")}
            accessibilityLabel={t("identity.group.create.title")}
            onPress={() => createGroupDialog.set(true)}
            style={[{ alignSelf: "stretch" }, touchStyle()]}
          />
        </If>
      </View>
    </View>
  );
}

/** The permission-group index as a page (1024–1439). */
export function GroupsPage() {
  const all = () => identityAccess.groups();
  const noData = () => (identityAccess.groupsLoading() || identityAccess.groupsError() !== null) && all().length === 0;
  const busy = () => identityAccess.groupsLoading() || identityAccess.groupsError() !== null;
  return (
    <ScrollArea testID="groups-page-scroll" accessibilityLabel={t("identity.accounts.tab.groups")} style={{ flex: 1, minHeight: 0 }}>
      <View style={{ flexDirection: "column", gap: space.lg }}>
        <SheetHead
          testID="groups-head"
          kicker={{ icon: "shield", text: t("identity.groups.kicker") }}
          title={t("identity.accounts.tab.groups")}
          description={t("identity.groups.page.description")}
          facts={
            noData()
              ? [{ label: t("identity.groups.totalLabel"), value: "—" }]
              : [
                  { label: t("identity.groups.totalLabel"), value: t("identity.groups.totalValue", { count: all().length }) },
                  {
                    label: "",
                    value: t("identity.groups.splitValue", { builtin: all().filter((group) => group.builtin).length, custom: all().filter((group) => !group.builtin).length }),
                  },
                ]
          }
          actions={
            canManageGroups() && all().length > 0 && !busy() ? (
              <Button
                testID="groups-create-page"
                size="field"
                icon="plus"
                label={t("identity.group.create.title")}
                accessibilityLabel={t("identity.group.create.title")}
                disabled={busy()}
                onPress={() => createGroupDialog.set(true)}
                style={touchStyle()}
              />
            ) : undefined
          }
        >
          <Input
            testID="groups-search-page"
            value={identityAccess.groupsQuery()}
            onChange={(value) => identityAccess.groupsQuery.set(value)}
            placeholder={t("identity.accounts.searchGroups")}
            accessibilityLabel={t("identity.accounts.searchGroups")}
            size="field"
            height={fieldHeightProp()}
          />
        </SheetHead>
        <If when={identityAccess.groupsLoading() && all().length === 0}>
          <PageLoading rows={6} columns={GROUPS_COLUMNS} cells={5} aligns={["start", "start", "end", "end", "start"]} testID="groups-loading" />
        </If>
        <If when={!identityAccess.groupsLoading() && identityAccess.groupsError() !== null}>
          <If when={identityAccess.groupsError()?.status === 403}>
            <PagePermission
              capability={capabilityLabel(identityAccess.groupsError()?.requiredKey ?? "permission.read")}
              capabilityKey={identityAccess.groupsError()?.requiredKey ?? "permission.read"}
            />
          </If>
          <If when={identityAccess.groupsError()?.status !== 403}>
            <PageError
              title={t("identity.groups.loadErrorNamed")}
              message={identityAccess.groupsError()?.message ?? ""}
              onRetry={() => void identityAccess.loadGroups()}
              retrying={identityAccess.groupsLoading()}
              testID="groups-error"
            />
          </If>
        </If>
        <If when={!identityAccess.groupsLoading() && identityAccess.groupsError() === null && all().length === 0}>
          <PageEmpty
            testID="groups-empty"
            icon="shield"
            title={t("identity.groups.emptyCustom")}
            description={t("identity.groups.emptyBuiltinBody")}
            primaryLabel={canManageGroups() ? t("identity.group.create.title") : undefined}
            onPrimary={canManageGroups() ? () => createGroupDialog.set(true) : undefined}
          />
        </If>
        <If when={!identityAccess.groupsLoading() && identityAccess.groupsError() === null && all().length > 0}>
          <If when={isMobile()} else={<GroupsTable />}>
            <GroupsCards />
          </If>
        </If>
      </View>
    </ScrollArea>
  );
}

/** The one track list the Groups table and its loading skeleton share. */
export const GROUPS_COLUMNS = "minmax(0, 1fr) 90px 90px 90px 130px";

function GroupsTable() {
  return (
    <Table testID="groups-table" bare columns={GROUPS_COLUMNS} accessibilityLabel={t("identity.groups.listLabel")}>
      <TableHeaderRow testID="groups-table-head">
        <Th><View testID="groups-head-cell-0" style={{ width: "100%", }}><Text testID="groups-head-col-0" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.groups.column.groups")}</Text></View></Th>
        <Th><View testID="groups-head-cell-1" style={{ width: "100%", }}><Text testID="groups-head-col-1" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.groups.column.type")}</Text></View></Th>
        <Th align="end"><View testID="groups-head-cell-2" style={{ width: "100%", alignItems: "flex-end", }}><Text testID="groups-head-col-2" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.groups.column.members")}</Text></View></Th>
        <Th align="end"><View testID="groups-head-cell-3" style={{ width: "100%", alignItems: "flex-end", }}><Text testID="groups-head-col-3" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.groups.column.capabilities")}</Text></View></Th>
        <Th><View testID="groups-head-cell-4" style={{ width: "100%", }}><Text testID="groups-head-col-4" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.groups.column.updated")}</Text></View></Th>
      </TableHeaderRow>
      <Each of={visibleGroups()} key={(group) => group.groupId}>
        {(group) => {
          const row = () => identityAccess.groups().find((entry) => entry.groupId === group().groupId);
          return (
            <TableBodyRow testID={`group-row-${group().groupId}`}>
              <Td>
                <PressRow
                  accessibilityLabel={t("identity.groups.open", { name: groupDisplayName(group().name, group().builtin) })}
                  onPress={() => store.openIdentityObject("groups", group().groupId)}
                  style={{ borderBottomWidth: 0, marginHorizontal: -space.lg, paddingHorizontal: space.lg, ...touchStyle() }}
                >
                  <Avatar name={groupDisplayName(group().name, group().builtin)} size="sm" />
                  <Text style={{ fontSize: typeScale.base, color: color.foreground }}>{groupDisplayName(group().name, group().builtin)}</Text>
                </PressRow>
              </Td>
              <Td>
                <Badge
                  variant={group().builtin ? "outline" : "secondary"}
                  label={group().builtin ? t("identity.groups.builtinGroup") : t("identity.groups.custom")}
                  style={{ alignSelf: "flex-start" }}
                />
              </Td>
              <Td align="end">
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                  {row()?.memberCount !== undefined ? membersText(row()?.memberCount ?? 0) : "—"}
                </Text>
              </Td>
              <Td align="end">
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                  {row()?.grantCount !== undefined ? t("identity.groups.itemsCount", { count: row()?.grantCount ?? 0 }) : "—"}
                </Text>
              </Td>
              <Td>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{formatWhen(group().updatedAt)}</Text>
              </Td>
            </TableBodyRow>
          );
        }}
      </Each>
    </Table>
  );
}

function GroupsCards() {
  return (
    <View style={{ flexDirection: "column", gap: space.sm }}>
      <Each of={visibleGroups()} key={(group) => group.groupId}>
        {(group) => (
          <PressRow
            testID={`group-card-${group().groupId}`}
            accessibilityLabel={t("identity.groups.open", { name: groupDisplayName(group().name, group().builtin) })}
            onPress={() => store.openIdentityObject("groups", group().groupId)}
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
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
              <Avatar name={groupDisplayName(group().name, group().builtin)} size="sm" />
              <Text style={{ flex: 1, fontSize: typeScale.base, fontWeight: weight.medium, color: color.foreground }}>{groupDisplayName(group().name, group().builtin)}</Text>
              <Badge variant={group().builtin ? "outline" : "secondary"} label={group().builtin ? t("identity.groups.builtinGroup") : t("identity.groups.custom")} />
            </View>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{groupCountsOf(group())}</Text>
          </PressRow>
        )}
      </Each>
    </View>
  );
}

// ---- the group page ---------------------------------------------------------

const groupCopyDialog = signal(false);
const createGroupDialog = signal(false);
const addMemberDialog = signal(false);
const ledgerOpen = signal(false);
const scopeSheetKey = signal<string | null>(null);
const removeMemberRequest = signal<{ groupId: string; accountId: string; name: string } | null>(null);
const confirmHighRisk = signal<Record<string, boolean>>({});
const savedNotice = signal<string | null>(null);
const collapsedDomains = signal<Record<string, boolean>>({});

export function GroupPage(props: { groupId: string; showBack: boolean }) {
  const id = () => props.groupId;
  effect(() => {
    const groupId = id();
    if (identityAccess.groupDetailId() === groupId && identityAccess.groupDetail() !== null) return;
    void identityAccess.loadGroup(groupId);
    confirmHighRisk.set({});
    savedNotice.set(null);
  });
  const detail = () => identityAccess.groupDetail();
  const builtin = () => detail()?.group.builtin === true;
  const editable = () => canManageGroups() && !builtin();
  const name = () => groupDisplayName(detail()?.group.name ?? identityAccess.groups().find((row) => row.groupId === id())?.name ?? t("identity.accounts.tab.groups"), detail()?.group.builtin === true);
  return (
    <View style={{ flex: 1, minHeight: 0, flexDirection: "column" }}>
    <ScrollArea testID="group-page-scroll" accessibilityLabel={t("identity.groups.pageLabel", { name: name() })} style={{ flex: 1, minHeight: 0 }}>
      <View style={{ flexDirection: "column", gap: space.lg }}>
        <If when={props.showBack}>
          <BackToIndex label={t("identity.accounts.tab.groups")} onPress={() => store.closeIdentityObject()} />
        </If>
        <If when={identityAccess.groupDetailLoading() && detail() === null}>
          <PageLoading rows={6} shape="cards" testID="group-loading" />
        </If>
        <If when={identityAccess.groupDetailError() !== null}>
          <If when={identityAccess.groupDetailError()?.status === 403}>
            <PagePermission
              capability={capabilityLabel(identityAccess.groupDetailError()?.requiredKey ?? "permission.read")}
              capabilityKey={identityAccess.groupDetailError()?.requiredKey ?? "permission.read"}
            />
          </If>
          <If when={identityAccess.groupDetailError()?.status !== 403}>
            <PageError
              title={t("identity.groups.detailError")}
              message={identityAccess.groupDetailError()?.message ?? ""}
              onRetry={() => void identityAccess.loadGroup(id())}
              retrying={identityAccess.groupDetailLoading()}
              requestId={identityAccess.groupDetailError()?.requestId}
              testID="group-error"
            />
          </If>
        </If>
        <If when={detail() !== null && identityAccess.groupDetailError() === null}>
          <GroupHead groupId={id()} editable={editable()} builtin={builtin()} />
          <If when={builtin()}>
            <Text
              testID="group-preset-description"
              style={{
                fontSize: typeScale.sm,
                lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                color: color.mutedForeground,
              }}
            >
              {groupPresetDescription(detail()?.group.name, detail()?.group.description)}
            </Text>
          </If>
          <If when={savedNotice() !== null}>
            <StateNote tone="success" icon="check" text={savedNotice() ?? ""} testID="group-saved-notice">
              <View style={{ flexDirection: "row", gap: space.sm, flexWrap: "wrap", paddingTop: space.xs }}>
                <Button
                  variant="outline"
                  size="sm"
                  label={t("identity.groups.goRecords")}
                  accessibilityLabel={t("identity.groups.goRecords")}
                  onPress={() => store.openChapter("records")}
                  style={touchStyle()}
                />
                <Button
                  variant="link"
                  size="sm"
                  label={t("identity.groups.continueMembers")}
                  accessibilityLabel={t("identity.groups.continueMembers")}
                  onPress={() => addMemberDialog.set(true)}
                  style={touchStyle()}
                />
              </View>
            </StateNote>
          </If>
          <If when={identityAccess.groupSaveError() !== null}>
            <StateNote tone="danger" icon="alert" text={identityAccess.groupSaveError() ?? ""} testID="group-save-error" />
          </If>
          <If when={builtin()}>
            <StateNote
              tone="info"
              icon="lock"
              text={t("identity.group.builtinReadonly")}
            />
          </If>
          <If when={!builtin() && !canManageGroups()}>
            <StateNote tone="warning" icon="lock" text={t("identity.groups.readonlyMissingFull")} />
          </If>
          <GroupMatrix editable={editable()} builtin={builtin()} />
          <GroupChanges editable={editable()} />
          <GroupMembers groupId={id()} builtin={builtin()} />
        </If>
      </View>
    </ScrollArea>
    <If when={detail() !== null && identityAccess.groupDetailError() === null}>
      <View style={{ paddingTop: space.md }}>
        <GroupSignoff />
      </View>
    </If>
    </View>
  );
}

function GroupHead(props: { groupId: string; editable: boolean; builtin: boolean }) {
  const detail = () => identityAccess.groupDetail();
  const grants = () => detail()?.grants.length ?? 0;
  const changes = () => identityAccess.groupChanges();
  const full = () => isSuperAdminGroup(detail()?.group.name);
  const title = () => groupDisplayName(detail()?.group.name ?? t("identity.accounts.tab.groups"), detail()?.group.builtin === true);
  return (
    <SheetHead
      testID="group-head"
      kicker={{ icon: "shield", text: t("identity.groups.kicker") }}
      title={title()}
      badges={
        <>
          <Badge variant="outline" label={props.builtin ? t("identity.groups.builtinGroup") : t("identity.groups.custom")} />
          <Badge variant="secondary" label={t("identity.groups.membersBadge", { count: detail()?.members.length ?? 0 })} />
          <Badge variant="secondary" label={full() ? t("identity.groups.allCapabilities", { count: grants() }) : t("identity.groups.grantedCount", { count: grants() })} />
          <If when={changes().length > 0}>
            <Badge variant="warning" label={t("identity.groups.unsaved", { count: changes().length })} testID="group-unsaved-head" />
          </If>
        </>
      }
      description={t("identity.groups.additiveNote")}
      facts={[{ label: t("identity.groups.updated"), value: formatWhen(detail()?.group.updatedAt) }]}
      actions={
        <>
          <Button
            testID="group-records-link"
            variant="ghost"
            size="sm"
            label={t("identity.accounts.records")}
            accessibilityLabel={t("identity.groups.openRecords")}
            onPress={() => store.openChapter("records")}
            style={touchStyle()}
          />
          <Button
            testID="group-copy"
            variant="outline"
            size="sm"
            label={t("identity.groups.saveCopy")}
            accessibilityLabel={t("identity.groups.saveCopy")}
            disabled={!canManageGroups()}
            onPress={() => groupCopyDialog.set(true)}
            style={touchStyle()}
          />
        </>
      }
    />
  );
}

interface MatrixDomain {
  id: string;
  label: string;
  icon: string;
  items: Array<{ key: string; displayName: string; risk: string }>;
}

/** The catalogue's domains, plus any stored key the catalogue does not know.
 * A grant is never hidden because this build has not heard of its key. */
const matrixDomains = (detail: PermissionGroupDetail | null): MatrixDomain[] => {
  const domains = allCapabilityDomains().map((domain) => ({
    id: domain.id,
    label: domain.label,
    icon: domain.icon,
    items: domain.items.map((item) => ({ key: item.key, displayName: capabilityLabel(item.key), risk: item.risk })),
  }));
  if (!detail) return domains;
  const seen = new Set(domains.flatMap((domain) => domain.items.map((item) => item.key)));
  for (const grant of detail.grants) {
    if (isKnownKey(grant.key) || seen.has(grant.key)) continue;
    seen.add(grant.key);
    const capability = capabilityOf(grant.key);
    const existing = domains.find((domain) => domain.id === capability.domain);
    const item = { key: grant.key, displayName: capabilityLabel(grant.key), risk: capability.risk };
    if (existing) existing.items.push(item);
    else domains.push({ id: capability.domain, label: capability.domain, icon: "layers", items: [item] });
  }
  return domains;
};

function GroupMatrix(props: { editable: boolean; builtin: boolean }) {
  const detail = () => identityAccess.groupDetail();
  const draft = () => identityAccess.groupDraft() ?? {};
  const query = () => identityAccess.groupSearch().trim().toLowerCase();
  const domains = () =>
    matrixDomains(detail()).filter((domain) => {
      if (!query()) return true;
      return (
        domain.label.toLowerCase().includes(query()) ||
        domain.items.some((item) => item.displayName.toLowerCase().includes(query()) || item.key.toLowerCase().includes(query()))
      );
    });
  const grantedOf = (domain: MatrixDomain): number =>
    domain.items.filter((item) => draft()[item.key] !== undefined).length;
  const isOpen = (domain: MatrixDomain): boolean => {
    if (query()) return true;
    const decided = collapsedDomains()[domain.id];
    if (decided !== undefined) return !decided;
    // A domain with grants starts open (the reader sees what is granted first);
    // an empty one folds away until they open it.
    return grantedOf(domain) > 0;
  };
  const toggle = (domain: MatrixDomain) => {
    collapsedDomains.update((map) => ({ ...map, [domain.id]: isOpen(domain) }));
  };
  return (
    <View testID="group-matrix" style={{ flexDirection: "column", gap: space.md }}>
      <BandHead
        num="04 / 02"
        title={t("identity.accounts.tab.capabilities")}
        right={
          <Input
            testID="group-capability-search"
            value={identityAccess.groupSearch()}
            onChange={(value) => identityAccess.groupSearch.set(value)}
            placeholder={t("identity.groups.searchCapabilitiesKey")}
            accessibilityLabel={t("identity.groups.searchCapabilities")}
            size="field"
            height={fieldHeightProp()}
            style={{ width: isMobile() ? column.scopeWide : column.fieldMax }}
          />
        }
      />
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("identity.groups.grantedCount", { count: Object.values(draft()).filter((scope) => scope !== undefined).length })}
          {identityAccess.groupChanges().length ? t("identity.groups.unsavedPart", { count: identityAccess.groupChanges().length }) : ""}
        </Text>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs }}>
          <View
            style={{
              width: box.legend.width,
              height: box.legend.height,
              borderRadius: radius.xs, ...corners(),
              borderWidth: 1,
              borderStyle: "dashed",
              borderColor: color.border,
            }}
          />
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.groups.notGranted")}</Text>
          <View
            style={{
              width: box.legend.width,
              height: box.legend.height,
              borderRadius: radius.xs, ...corners(),
              borderWidth: 1,
              borderColor: color.fieldEdge,
              backgroundColor: color.muted,
            }}
          />
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.groups.granted")}</Text>
        </View>
        <If when={!props.editable}>
          <Badge variant="outline" label={t("identity.groups.readonly")} />
        </If>
      </View>
      <If when={props.editable}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("identity.groups.ceilingHint")}
        </Text>
      </If>
      <If when={Object.values(draft()).filter((scope) => scope !== undefined).length === 0}>
        <StateNote
          testID="group-matrix-empty"
          tone="info"
          icon="info"
          text={t("identity.groups.emptyCapabilities")}
        />
      </If>
      <If when={!isMobile()}>
        <View
          style={{
            flexDirection: "row",
            gap: space.md,
            height: BOOK_FIELD_HEIGHT_PX,
            alignItems: "center",
            borderBottomWidth: 1,
            borderBottomColor: color.border,
            maxWidth: column.matrix,
          }}
        >
          <Text style={{ flex: 1, fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.groups.column.capabilities")}</Text>
          <Text style={{ width: column.risk, fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.groups.column.risk")}</Text>
          <Text style={{ width: column.key, fontSize: typeScale.sm, color: color.mutedForeground }}>KEY</Text>
          <Text style={{ width: column.scopeWide, fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.groups.column.scope")}</Text>
        </View>
      </If>
      <Each of={domains()} key={(domain) => domain.id}>
        {(domain) => (
          <View testID={`group-domain-${domain().id}`} style={{ flexDirection: "column", maxWidth: column.matrix }}>
            <PressRow
              accessibilityLabel={t("identity.groups.domainToggle", { action: isOpen(domain()) ? t("identity.groups.collapse") : t("identity.groups.expand"), domain: domain().label })}
              onPress={() => toggle(domain())}
              style={{
                borderBottomWidth: 0,
                minHeight: isMobile() ? touchTarget : box.row,
                paddingHorizontal: 0,
                position: "sticky",
                top: 0,
                zIndex: zIndex.sticky,
                backgroundColor: color.background,
              }}
            >
              <Icon name={domain().icon as IconName} size={14} tint={color.mutedForeground} />
              <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>{domain().label}</Text>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                {t("identity.groups.granted")} {grantedOf(domain())} / {domain().items.length}
              </Text>
              <View style={{ marginLeft: "auto" }}>
                <Icon name={isOpen(domain()) ? "chevron-down" : "chevron-right"} size={12} tint={color.mutedForeground} />
              </View>
            </PressRow>
            <If when={isOpen(domain())}>
              <Each of={domain().items} key={(item) => item.key}>
                {(item) => (
                  <CapabilityRow capability={item()} editable={props.editable} />
                )}
              </Each>
            </If>
            <Hairline />
          </View>
        )}
      </Each>
      <If when={domains().length === 0}>
        <PageEmpty
          icon="search"
          title={t("identity.groups.noCapabilityMatch")}
          description={t("identity.groups.noCapabilityHint")}
        />
      </If>
    </View>
  );
}

function CapabilityRow(props: {
  capability: { key: string; displayName: string; risk: string };
  editable: boolean;
}) {
  const draft = () => identityAccess.groupDraft() ?? {};
  const saved = () => identityAccess.groupSaved();
  const value = () => draft()[props.capability.key];
  const changed = () => saved()[props.capability.key] !== value();
  const held = () => ownScopeOf(props.capability.key);
  const ceiling = () => scopeCeilingOf(props.capability.key, held());
  const allowed = () => scopesOf(props.capability.key);
  const limited = () => {
    if (!props.editable) return false;
    if (held() === undefined) return true;
    const top = allowed()[allowed().length - 1];
    return top !== undefined && top !== ceiling();
  };
  // A key this build does not know is preserved as-is, never edited into one of
  // the catalogue's rows (the server would only refuse the write).
  const canEdit = () => props.editable && isKnownKey(props.capability.key);
  const microLabel = () => {
    if (!limited()) return "";
    if (held() === undefined) return t("identity.groups.missingCapability");
    return t("identity.groups.ceiling", { scope: scopeLabel(ceiling()) });
  };
  return (
    <View
      testID={`capability-row-${props.capability.key}`}
      style={{
        flexDirection: "column",
        gap: 0,
        borderTopWidth: 1,
        borderTopColor: color.border,
        paddingVertical: 0,
        backgroundColor: changed() ? alpha(color.warning, 0.06) : undefined,
      }}
    >
      <If when={!isMobile()} else={<CapabilityRowPhone capability={props.capability} canEdit={canEdit()} microLabel={microLabel()} />}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, minHeight: rowHeight.two }}>
          <View style={{ flex: 1, minWidth: 0, flexDirection: "row", alignItems: "baseline", gap: space.sm }}>
            <Text
              style={{
                flexShrink: 1,
                minWidth: 0,
                fontSize: typeScale.base,
                color: color.foreground,
                numberOfLines: 1,
                textOverflow: "ellipsis",
              }}
            >
              {props.capability.displayName}
              {changed() ? <Text style={{ color: color.warning }}>{t("identity.groups.dirtyMark")}</Text> : null}
            </Text>
            <If when={microLabel() !== ""}>
              <View tooltip={<Tooltip label={held() === undefined ? t("identity.groups.cannotGrant") : t("identity.groups.maxGrant", { scope: scopeLabel(ceiling()) })} />}>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1 }}>
                  {microLabel()}
                </Text>
              </View>
            </If>
            <If when={!isKnownKey(props.capability.key)}>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.groups.unknownCapability")}</Text>
            </If>
          </View>
          <View style={{ width: column.risk }}>
            <RiskBadge risk={capabilityOf(props.capability.key).risk} />
          </View>
          <Text
            style={{ width: column.key, fontFamily: font.mono, fontSize: typeScale.key, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}
          >
            {props.capability.key}
          </Text>
          <View style={{ width: column.scopeWide }}>
            <ScopeStamp
              testID={`capability-scope-${props.capability.key}`}
              label={scopeLabel(value())}
              unset={value() === undefined}
              disabled={!canEdit()}
              onPress={canEdit() ? () => scopeSheetKey.set(props.capability.key) : undefined}
            />
          </View>
        </View>
      </If>
    </View>
  );
}

/** The phone row: name + key + risk + the ceiling micro-label, then the 44px
 * scope control (a stamp that opens the bottom sheet; a wide table would scroll
 * sideways here). */
function CapabilityRowPhone(props: {
  capability: { key: string; displayName: string; risk: string };
  canEdit: boolean;
  microLabel: string;
}) {
  const value = () => (identityAccess.groupDraft() ?? {})[props.capability.key];
  return (
    <View style={{ flexDirection: "column", gap: space.sm, paddingVertical: space.xs }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        <View style={{ flex: 1, minWidth: 0 }}>
          <View style={{ flexDirection: "row", alignItems: "baseline", gap: space.sm, flexWrap: "wrap" }}>
            <Text style={{ fontSize: typeScale.base, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
              {props.capability.displayName}
            </Text>
            <If when={props.microLabel !== ""}>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{props.microLabel}</Text>
            </If>
          </View>
          <Text style={{ fontFamily: font.mono, fontSize: typeScale.key, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
            {props.capability.key}
          </Text>
        </View>
        <RiskBadge risk={capabilityOf(props.capability.key).risk} />
      </View>
      <If when={props.canEdit} else={<ScopeStamp label={scopeLabel(value())} unset={value() === undefined} disabled />}>
        <ScopeStamp
          testID={`capability-scope-${props.capability.key}`}
          label={t("identity.groups.scopeValue", { scope: scopeLabel(value()) })}
          unset={value() === undefined}
          onPress={() => scopeSheetKey.set(props.capability.key)}
        />
      </If>
    </View>
  );
}

/** The scope choice as a sheet (bottom on a phone, right on the desktop; 44px
 * rows, the reason in words under every locked option). */
function ScopeSheet() {
  const key = () => scopeSheetKey();
  const value = () => (key() ? (identityAccess.groupDraft() ?? {})[key()!] : undefined);
  const close = () => scopeSheetKey.set(null);
  return (
    <Sheet
      testID="capability-scope-sheet"
      open={key() !== null}
      side={isMobile() ? "bottom" : "right"}
      title={key() ? capabilityLabel(key()!) : t("identity.group.scope.title")}
      description={t("identity.groups.scopeHint")}
      style={isMobile() ? { height: overlayHeight.scope, maxHeight: "80%" } : undefined}
      onOpenChange={(event) => {
        if (!event.open) close();
      }}
      footer={<Button variant="outline" label={t("identity.groups.done")} accessibilityLabel={t("identity.groups.doneScope")} onPress={close} style={touchStyle()} />}
    >
      <ScrollArea style={{ flex: 1, minHeight: 0 }}>
      <View style={{ flexDirection: "column", gap: 0 }}>
        <ScopeChoice
          testID="scope-choice-unset"
          label={t("identity.scope.none")}
          selected={value() === undefined}
          onPress={() => { identityAccess.setDraftScope(key()!, undefined); close(); }}
        />
        <Each of={key() ? scopesOf(key()!) : []} key={(scope) => scope}>
          {(scope) => {
            const reason = () => (key() ? scopeDisabledReason(key()!, scope(), ownScopeOf(key()!)) : undefined);
            return (
              <ScopeChoice
                testID={`scope-choice-${scope()}`}
                label={scopeLabel(scope())}
                selected={value() === scope()}
                reason={reason()}
                onPress={() => {
                  if (reason()) return;
                  identityAccess.setDraftScope(key()!, scope());
                  close();
                }}
              />
            );
          }}
        </Each>
      </View>
      </ScrollArea>
    </Sheet>
  );
}

function ScopeChoice(props: { label: string; selected: boolean; reason?: string; onPress: () => void; testID?: string }) {
  const disabled = () => props.reason !== undefined && props.reason !== "";
  return (
    <PressRow
      testID={props.testID}
      accessibilityLabel={`${props.label}${props.reason ? `，${props.reason}` : ""}`}
      onPress={disabled() ? undefined : props.onPress}
      disabled={disabled()}
      selected={props.selected}
      style={[
        { borderBottomWidth: 1, minHeight: bandHeight.toolbar, alignItems: "flex-start", paddingVertical: space.sm },
        disabled() ? { opacity: 0.85 } : null,
      ]}
    >
      <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: space.xxs }}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
          <Text style={{ fontSize: typeScale.base, color: color.foreground }}>{props.label}</Text>
          <If when={props.selected}>
            <Icon name="check" size={14} tint={color.primary} />
          </If>
          <If when={disabled()}>
            <Icon name="lock" size={12} tint={color.mutedForeground} />
          </If>
        </View>
        <If when={props.reason !== undefined && props.reason !== ""}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{props.reason}</Text>
        </If>
      </View>
    </PressRow>
  );
}

const changeLabel = (change: GroupChange): string =>
  change.kind === "add" ? t("identity.groups.added") : change.kind === "raise" ? t("identity.groups.scopeRaised") : change.kind === "revoke" ? t("identity.groups.undo") : t("identity.groups.narrow");

function GroupChanges(props: { editable: boolean }) {
  const changes = () => identityAccess.groupChanges();
  const members = () => identityAccess.groupDetail()?.members.length ?? 0;
  return (
    <If when={changes().length > 0}>
      <View testID="group-changes" style={{ flexDirection: "column", gap: space.sm }}>
        <BandHead num="—" title={t("identity.groups.changes")} right={<Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.groups.reviewBefore")}</Text>} />
        <Each of={changes()} key={(change) => change.key}>
          {(change) => (
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, minHeight: rowHeight.compact, borderTopWidth: 1, borderTopColor: color.border }}>
              <View style={{ flex: 1, minWidth: 0 }}>
                <Text style={{ fontSize: typeScale.base, color: color.foreground }}>
                  {capabilityLabel(change().key)}
                </Text>
                <Text style={{ fontFamily: font.mono, fontSize: typeScale.key, color: color.mutedForeground }}>{change().key}</Text>
              </View>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                {scopeLabel(change().from)} → <Text style={{ color: color.foreground }}>{scopeLabel(change().to)}</Text>
              </Text>
              <Badge
                variant={change().kind === "add" || change().kind === "raise" ? "info" : "secondary"}
                label={changeLabel(change())}
              />
              <If when={change().highRisk}>
                <RiskBadge risk="critical" />
              </If>
            </View>
          )}
        </Each>
        <View style={{ flexDirection: "row", alignItems: "flex-start", gap: space.sm }}>
          <Icon name="alert" size={12} tint={color.mutedForeground} />
          <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.sm, lineHeight: Math.round(typeScale.sm * lineHeight.normal), color: color.mutedForeground }}>
            {t("identity.groups.impactHint", { count: members() })}
          </Text>
        </View>
        <If when={!props.editable}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.groups.registrationReadonly")}</Text>
        </If>
      </View>
    </If>
  );
}

/** The sign-off bar: who, how many, and the one save. It sits at the end of the
 * paper (the paper scrolls as one column; the bar is its last band). A built-in
 * or permission-limited group has no signatory at all: a read-only bar says why
 * and offers the one path forward (另存为副本). */
function GroupSignoff() {
  const changes = () => identityAccess.groupChanges();
  const dirty = () => changes().length > 0;
  const detail = () => identityAccess.groupDetail();
  const builtin = () => detail()?.group.builtin === true;
  const editable = () => canManageGroups() && !builtin();
  const me = () => store.identity();
  return (
    <If
      when={!editable()}
      else={
        <View
          testID="group-signoff"
          style={{
            flexDirection: "row",
            alignItems: "center",
            gap: space.md,
            paddingTop: space.md,
            borderTopWidth: 1,
            borderTopColor: color.border,
            flexWrap: "wrap",
          }}
        >
          <View style={{ flexDirection: "column", minWidth: 0 }}>
            <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>
              {t("identity.group.registrar", { name: me()?.displayName || me()?.username || t("identity.group.yourAccount") })} · {identityAccess.currentRoleLabel()}
            </Text>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.groups.registerLine")}</Text>
          </View>
          <If when={dirty()}>
            <Badge variant="warning" label={t("identity.groups.unsaved", { count: changes().length })} />
          </If>
          <If when={dirty() && changes().some((change) => change.highRisk)}>
            <Badge variant="destructive" label={t("identity.groups.highRiskCount", { count: changes().filter((change) => change.highRisk).length })} />
          </If>
          <If when={!dirty()}>
            <Badge testID="group-no-changes" variant="outline" label={t("identity.groups.noChanges")} />
          </If>
          <View style={{ marginLeft: "auto", flexDirection: "row", alignItems: "center", gap: space.sm }}>
            <If when={dirty()}>
              <Button
                testID="group-discard"
                variant="ghost"
                size="sm"
                label={t("identity.groups.discard")}
                accessibilityLabel={t("identity.groups.discardChanges")}
                onPress={() => identityAccess.discardDraft()}
                style={touchStyle()}
              />
            </If>
            <Button
              testID="group-save"
              variant={dirty() ? "default" : "outline"}
              size="field"
              icon="check"
              label={identityAccess.groupSaving() ? t("identity.groups.registering") : t("identity.groups.checkAndRegister")}
              accessibilityLabel={t("identity.groups.checkAndRegister")}
              disabled={!dirty() || identityAccess.groupSaving()}
              loading={identityAccess.groupSaving()}
              onPress={() => {
                confirmHighRisk.set({});
                ledgerOpen.set(true);
              }}
              style={touchStyle()}
            />
          </View>
        </View>
      }
    >
      <View
        testID="group-readonly-signoff"
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: space.md,
          paddingTop: space.md,
          borderTopWidth: 1,
          borderTopColor: color.border,
          flexWrap: "wrap",
        }}
      >
        <Icon name="lock" size={14} tint={color.mutedForeground} />
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {builtin() ? t("identity.groups.readonly.builtin") : t("identity.groups.readonly.missing")}
        </Text>
        <If when={builtin() && canManageGroups()}>
          <Button
            testID="group-readonly-copy"
            variant="outline"
            size="sm"
            label={t("identity.groups.saveCopy")}
            accessibilityLabel={t("identity.groups.saveCopy")}
            onPress={() => groupCopyDialog.set(true)}
            style={[touchStyle(), { marginLeft: "auto" }]}
          />
        </If>
      </View>
    </If>
  );
}

/** 登记前账本: the diff, the signatory, the affected members and one explicit
 * tick per widened high-risk key. The confirm stays disabled until every tick is
 * there. */
function LedgerSheet() {
  const changes = () => identityAccess.groupChanges();
  const high = () => changes().filter((change) => change.highRisk);
  const allTicked = () => high().every((change) => confirmHighRisk()[change.key] === true);
  const members = () => identityAccess.groupDetail()?.members.length ?? 0;
  const me = () => store.identity();
  const close = () => ledgerOpen.set(false);
  const submit = async () => {
    const result = await identityAccess.saveGroupDraft();
    if (result.ok) {
      ledgerOpen.set(false);
      savedNotice.set(t("identity.groups.registered", { applied: result.applied }));
      confirmHighRisk.set({});
    }
  };
  return (
    <Sheet
      testID="group-ledger-sheet"
      open={ledgerOpen()}
      side={isMobile() ? "bottom" : "right"}
      style={isMobile() ? { height: overlayHeight.picker, maxHeight: "88%" } : undefined}
      title={t("identity.groups.confirmChanges", { count: changes().length })}
      description={t("identity.groups.confirmHint")}
      onOpenChange={(event) => {
        if (!event.open) close();
      }}
      footer={
        <>
          <Button variant="outline" label={t("common.cancel")} accessibilityLabel={t("identity.groups.cancelRegister")} onPress={close} style={touchStyle()} />
          <Button
            testID="group-ledger-confirm"
            variant={allTicked() ? "default" : "outline"}
            label={identityAccess.groupSaving() ? t("identity.groups.registering") : t("identity.groups.confirmRegister")}
            accessibilityLabel={t("identity.groups.confirmRegister")}
            loading={identityAccess.groupSaving()}
            disabled={!allTicked() || identityAccess.groupSaving()}
            onPress={() => void submit()}
            style={touchStyle()}
          />
        </>
      }
    >
      <ScrollArea style={{ flex: 1, minHeight: 0 }}>
      <View style={{ flexDirection: "column", gap: space.md }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
        <If when={high().length > 0} else={<Badge variant="outline" label={t("identity.groups.noHighRisk")} />}>
          <Badge variant="destructive" label={t("identity.groups.highRiskCount", { count: high().length })} />
        </If>
      </View>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
        {t("identity.group.registrar", { name: me()?.displayName || me()?.username || t("identity.group.yourAccount") })} · {identityAccess.currentRoleLabel()}
      </Text>
      <ScrollArea maxHeight={isMobile() ? column.ceiling : overlayHeight.scope} style={{ flexDirection: "column" }}>
        <Each of={changes()} key={(change) => change.key}>
          {(change) => (
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, minHeight: box.row, borderTopWidth: 1, borderTopColor: color.border }}>
              <View style={{ flex: 1, minWidth: 0 }}>
                <Text style={{ fontSize: typeScale.base, color: color.foreground }}>{capabilityLabel(change().key)}</Text>
                <Text style={{ fontFamily: font.mono, fontSize: typeScale.key, color: color.mutedForeground }}>{change().key}</Text>
              </View>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                {scopeLabel(change().from)} → <Text style={{ color: color.foreground }}>{scopeLabel(change().to)}</Text>
              </Text>
              <Badge variant={change().kind === "add" || change().kind === "raise" ? "info" : "secondary"} label={changeLabel(change())} />
              <If when={change().highRisk}>
                <Badge variant="destructive" label={t("identity.risk.critical")} />
              </If>
            </View>
          )}
        </Each>
      </ScrollArea>
      <StateNote tone="info" icon="info" text={t("identity.groups.impactLine", { count: members() })} />
      <Each of={high()} key={(change) => change.key}>
        {(change) => {
          const target = () =>
            t("identity.groups.highRiskItem", { capability: capabilityLabel(change().key), scope: scopeLabel(change().to) });
          return (
            <Checkbox
              testID={`group-high-risk-${change().key}`}
              checked={confirmHighRisk()[change().key] === true}
              onChange={(checked) => confirmHighRisk.update((map) => ({ ...map, [change().key]: checked }))}
              label={t("identity.groups.confirmHighRisk", { target: target() })}
              style={touchStyle()}
            />
          );
        }}
      </Each>
      <If when={high().length > 0 && !allTicked()}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.groups.checkToRegister")}</Text>
      </If>
      <If when={identityAccess.groupSaveError() !== null}>
        <StateNote tone="danger" icon="alert" text={identityAccess.groupSaveError() ?? ""} />
      </If>
      </View>
      </ScrollArea>
    </Sheet>
  );
}

/** 成员: the roster with the account names the index already read. Membership
 * is the editable part of a built-in group, so `builtin` does not disable it. */
function GroupMembers(props: { groupId: string; builtin: boolean }) {
  const detail = () => identityAccess.groupDetail();
  const members = () => detail()?.members ?? [];
  const rowOf = (accountId: string) => identityAccess.accounts().find((account) => account.accountId === accountId);
  const editable = () => canGrantGroupMembership(detail() ?? undefined);
  const grantReason = () =>
    !canGrantMembership()
      ? t("identity.group.members.readonly")
      : t("identity.group.members.noGrantScope");
  return (
    <View testID="group-members" style={{ flexDirection: "column", gap: space.md }}>
      <BandHead
        num="04 / 03"
        title={t("identity.group.members.title")}
        right={
          editable() ? (
            <Button
              testID="group-add-member"
              variant="outline"
              size="sm"
              icon="user-plus"
              label={t("identity.group.members.add")}
              accessibilityLabel={t("identity.group.members.add")}
              onPress={() => addMemberDialog.set(true)}
              style={touchStyle()}
            />
          ) : !isMobile() ? (
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
              {grantReason()}
            </Text>
          ) : undefined
        }
      />
      {/* A phone has no room beside the heading: give the refusal its own
          wrapping line instead of clipping it at the edge. */}
      <If when={!editable() && isMobile()}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {grantReason()}
        </Text>
      </If>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
        {t("identity.group.members.summary", { count: members().length })}
      </Text>
      <If when={editable() && props.builtin}>
        <StateNote tone="info" icon="info" text={t("identity.group.membersEditable")} />
      </If>
      <If when={members().length === 0}>
        <PageEmpty
          icon="users"
          title={t("identity.group.members.emptyTitle")}
          description={t("identity.group.members.emptyDescription")}
          primaryLabel={editable() ? t("identity.group.members.add") : undefined}
          onPrimary={editable() ? () => addMemberDialog.set(true) : undefined}
        />
      </If>
      <Each of={members()} key={(member) => member.accountId}>
        {(member) => {
          const account = rowOf(member().accountId);
          const name = account?.displayName || account?.username || member().accountId;
          return (
            <View
              testID={`group-member-${member().accountId}`}
              style={{ flexDirection: "row", alignItems: "center", gap: space.md, minHeight: rowHeight.base, borderTopWidth: 1, borderTopColor: color.border }}
            >
              <Avatar name={name} size="sm" />
              <View style={{ flex: 1, minWidth: 0 }}>
                <Text style={{ fontSize: typeScale.base, color: color.foreground }}>{name}</Text>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                  {account ? `${account.username} · ${accountKindLabel(account.kind)}` : t("identity.group.members.accountMissing")}
                  {member().createdAt ? t("identity.group.members.joinedAt", { when: formatWhen(member().createdAt) }) : ""}
                </Text>
              </View>
              <If when={editable()}>
                <Button
                  variant="ghost"
                  size="sm"
                  label={t("identity.group.members.remove")}
                  accessibilityLabel={`${t("identity.group.members.remove")} ${name}`}
                  onPress={() => removeMemberRequest.set({ groupId: props.groupId, accountId: member().accountId, name })}
                  style={touchStyle()}
                />
              </If>
            </View>
          );
        }}
      </Each>
      <If when={identityAccess.groupActionError() !== null}>
        <StateNote tone="danger" icon="alert" text={identityAccess.groupActionError() ?? ""} />
      </If>
    </View>
  );
}

/** 添加成员: accounts not already in the group, with their own groups as a
 * duplicate guard. */
function AddMemberDialog(props: { groupId: string }) {
  const query = signal("");
  const busy = signal<string | null>(null);
  const error = signal<string | null>(null);
  const members = () => new Set((identityAccess.groupDetail()?.members ?? []).map((member) => member.accountId));
  const rows = () =>
    identityAccess.accounts().filter((account) => {
      if (members().has(account.accountId)) return false;
      const text = query().trim().toLowerCase();
      return !text || [account.displayName, account.username].some((part) => part.toLowerCase().includes(text));
    });
  const close = () => addMemberDialog.set(false);
  const add = async (accountId: string) => {
    busy.set(accountId);
    error.set(null);
    const ok = await identityAccess.addGroupMember(props.groupId, accountId);
    busy.set(null);
    if (ok) close();
    else error.set(identityAccess.groupActionError() ?? t("identity.group.members.addFailed"));
  };
  return (
    <Dialog
      testID="group-add-member-dialog"
      open={addMemberDialog()}
      onOpenChange={(event) => {
        if (!event.open) close();
      }}
      title={t("identity.group.members.addDialogTitle")}
      description={t("identity.group.members.addDialogDescription")}
      maxHeight={isMobile() ? overlay.search : overlay.picker}
      footer={<Button variant="ghost" label={t("common.close")} accessibilityLabel={t("common.close")} onPress={close} style={touchStyle()} />}
    >
      <Input
        testID="group-add-member-search"
        value={query()}
        onChange={(value) => query.set(value)}
        placeholder={t("identity.group.members.search")}
        accessibilityLabel={t("identity.group.members.search")}
        size="field"
        height={fieldHeightProp()}
      />
      <If when={rows().length === 0}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("identity.group.members.none")}</Text>
      </If>
      <View style={{ flexDirection: "column" }}>
        <Each of={rows()} key={(account) => account.accountId}>
          {(account) => (
            <PressRow
              testID={`group-add-member-${account().accountId}`}
              accessibilityLabel={`${t("identity.group.members.add")} ${account().displayName}`}
              onPress={() => void add(account().accountId)}
              disabled={busy() !== null}
            >
              <Avatar name={account().displayName} size="sm" />
              <View style={{ flex: 1, minWidth: 0 }}>
                <Text style={{ fontSize: typeScale.base, color: color.foreground }}>
                  {account().displayName || account().username}
                </Text>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                  {account().username} · {accountKindLabel(account().kind)}
                </Text>
              </View>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                {busy() === account().accountId
                  ? t("identity.group.members.adding")
                  : t("identity.group.members.addingAction")}
              </Text>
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

/** 新建权限组 / 另存为副本 — the two create paths. A preset is copied through
 * the existing grant writes: the new group starts with the preset's grants and
 * no members. */
function CreateGroupDialog() {
  const name = signal("");
  const presetId = signal<string | null>(null);
  const busy = signal(false);
  const error = signal<string | null>(null);
  const close = () => createGroupDialog.set(false);
  // A preset without a readable detail cannot be copied: its grant list is
  // unknown, so it is not offered (and a stale selection is refused below)
  // rather than silently creating an empty group.
  const presets = () =>
    identityAccess.groups().filter(
      (group) => group.builtin && identityAccess.groupDetailOf(group.groupId) !== undefined,
    );
  const descriptionOf = (group: PermissionGroupSummary) =>
    groupPresetDescription(group.name, group.description);
  const submit = async () => {
    if (!name().trim() || busy()) return;
    busy.set(true);
    error.set(null);
    const selected = presetId();
    const source = selected ? identityAccess.groupDetailOf(selected) : undefined;
    if (selected && !source) {
      busy.set(false);
      error.set(t("identity.group.presets.detailUnavailable"));
      return;
    }
    const group = source
      ? await identityAccess.copyGroupAs(source, name().trim())
      : await identityAccess.createGroup(name().trim());
    busy.set(false);
    if (group) {
      close();
      name.set("");
      presetId.set(null);
      store.openIdentityObject("groups", group.groupId);
    } else {
      error.set(identityAccess.groupActionError() ?? t("identity.group.create.failed"));
    }
  };
  return (
    <Dialog
      testID="group-create-dialog"
      open={createGroupDialog()}
      onOpenChange={(event) => {
        if (!event.open) close();
      }}
      title={t("identity.group.create.title")}
      description={t("identity.group.create.description")}
      maxHeight={isMobile() ? overlay.search : overlay.picker}
      footer={
        <>
          <Button variant="ghost" label={t("common.cancel")} accessibilityLabel={t("common.cancel")} onPress={close} style={touchStyle()} />
          <Button
            testID="group-create-submit"
            label={busy() ? t("identity.group.create.creating") : t("identity.group.create.submit")}
            accessibilityLabel={t("identity.group.create.submit")}
            loading={busy()}
            disabled={busy() || !name().trim()}
            onPress={() => void submit()}
            style={touchStyle()}
          />
        </>
      }
    >
      <Field label={t("identity.group.create.name")} required>
        <Input
          testID="group-create-name"
          value={name()}
          onChange={(value) => name.set(value)}
          placeholder={t("identity.group.create.namePlaceholder")}
          accessibilityLabel={t("identity.group.create.name")}
          size="field"
          height={fieldHeightProp()}
        />
      </Field>
      <Field label={t("identity.group.presets.title")} hint={t("identity.group.presets.copyNote")}>
        <View style={{ flexDirection: "column" }}>
          <View style={{ flexDirection: "column", gap: space.xs }}>
            <PressRow
              testID="group-create-preset-blank"
              accessibilityLabel={t("identity.group.presets.blank")}
              selected={presetId() === null}
              onPress={() => presetId.set(null)}
              style={{ borderBottomWidth: 0, borderRadius: radius.sm , ...corners()}}
            >
              <View style={{ flex: 1, minWidth: 0 }}>
                <Text style={{ fontSize: typeScale.base, color: color.foreground }}>{t("identity.group.presets.blank")}</Text>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                  {t("identity.group.presets.blankDescription")}
                </Text>
              </View>
            </PressRow>
            <Each of={presets()} key={(group) => group.groupId}>
              {(group) => (
                <PressRow
                  testID={`group-create-preset-${group().groupId}`}
                  accessibilityLabel={groupDisplayName(group().name, group().builtin)}
                  selected={presetId() === group().groupId}
                  onPress={() => presetId.set(group().groupId)}
                  style={{ borderBottomWidth: 0, borderRadius: radius.sm , ...corners()}}
                >
                  <View style={{ flex: 1, minWidth: 0 }}>
                    <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
                      <Text style={{ fontSize: typeScale.base, color: color.foreground }}>{groupDisplayName(group().name, group().builtin)}</Text>
                      <Badge variant="outline" label={t("identity.group.presets.builtinTag")} />
                    </View>
                    <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{descriptionOf(group())}</Text>
                    <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                      {t("identity.group.presets.grantCount", { count: group().grantCount ?? 0 })}
                    </Text>
                  </View>
                </PressRow>
              )}
            </Each>
          </View>
        </View>
      </Field>
      <If when={error() !== null}>
        <StateNote tone="danger" icon="alert" text={error() ?? ""} />
      </If>
    </Dialog>
  );
}

function CopyGroupDialog(props: { groupId: string }) {
  const name = signal("");
  const busy = signal(false);
  const error = signal<string | null>(null);
  const source = () => identityAccess.groupDetail();
  let seededFor: string | null = null;
  effect(() => {
    const detail = source();
    if (!detail || detail.group.groupId !== props.groupId || seededFor === detail.group.groupId) return;
    seededFor = detail.group.groupId;
    name.set(t("identity.groups.copyNameValue", { name: groupDisplayName(detail.group.name, detail.group.builtin) }));
  });
  const close = () => groupCopyDialog.set(false);
  const submit = async () => {
    const detail = source();
    if (!detail || !name().trim() || busy()) return;
    busy.set(true);
    error.set(null);
    const created = await identityAccess.copyGroupAs(detail, name().trim());
    busy.set(false);
    if (created) {
      close();
      store.openIdentityObject("groups", created.groupId);
    } else {
      error.set(identityAccess.groupActionError() ?? t("identity.groups.copyFailed"));
    }
  };
  return (
    <Dialog
      testID="group-copy-dialog"
      open={groupCopyDialog()}
      onOpenChange={(event) => {
        if (!event.open) close();
      }}
      title={t("identity.groups.saveCopy")}
      description={t("identity.groups.copyHint")}
      footer={
        <>
          <Button variant="ghost" label={t("common.cancel")} accessibilityLabel={t("identity.groups.cancelCopy")} onPress={close} style={touchStyle()} />
          <Button
            testID="group-copy-submit"
            label={busy() ? t("identity.groups.copying") : t("identity.groups.copyCreate")}
            accessibilityLabel={t("identity.groups.copyCreate")}
            loading={busy()}
            disabled={busy() || !name().trim()}
            onPress={() => void submit()}
            style={touchStyle()}
          />
        </>
      }
    >
      <Field label={t("identity.groups.copyName")} required>
        <Input
          testID="group-copy-name"
          value={name()}
          onChange={(value) => name.set(value)}
          accessibilityLabel={t("identity.groups.copyName")}
          size="field"
          height={fieldHeightProp()}
        />
      </Field>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
        {t("identity.groups.copyPresetHint")}
      </Text>
      <If when={error() !== null}>
        <StateNote tone="danger" icon="alert" text={error() ?? ""} />
      </If>
    </Dialog>
  );
}

/** Every dialog the chapter can raise, mounted once by the identity chapter (the
 * index's 新建权限组 works whether or not a group page is open). */
export function GroupDialogs() {
  const groupId = () => identityAccess.groupDetailId() ?? "";
  const remove = () => removeMemberRequest();
  return (
    <>
      <AlertDialog
        testID="group-remove-member-dialog"
        open={remove() !== null}
        title={t("identity.group.members.removeTitle")}
        description={t("identity.group.members.removeDescription", { name: remove()?.name ?? "" })}
        confirmLabel={t("identity.group.members.removeConfirm")}
        cancelLabel={t("common.cancel")}
        destructive
        onConfirm={() => {
          const request = remove();
          removeMemberRequest.set(null);
          if (request) void identityAccess.removeGroupMember(request.groupId, request.accountId);
        }}
        onCancel={() => removeMemberRequest.set(null)}
      />
      <AddMemberDialog groupId={groupId()} />
      <LedgerSheet />
      <ScopeSheet />
      <CreateGroupDialog />
      <CopyGroupDialog groupId={groupId()} />
    </>
  );
}

/** The group page's empty paper (wide layout). */
export function GroupsWelcome() {
  const empty = () => identityAccess.groups().length === 0 && !identityAccess.groupsLoading();
  return (
    <PageEmpty
      testID="groups-welcome"
      icon="shield"
      title={empty() ? t("identity.groups.emptyTitle") : t("identity.groups.selectTitle")}
      description={
        empty()
          ? t("identity.groups.builtinNote")
          : t("identity.groups.selectBody")
      }
      primaryLabel={canManageGroups() ? t("identity.group.create.title") : undefined}
      onPrimary={canManageGroups() ? () => createGroupDialog.set(true) : undefined}
    />
  );
}

/** Mounted by the chapter: the group page's paper. Its dialogs live at the
 * chapter level (`GroupDialogs`), so the index's create action works too. */
export function GroupSurface(props: { groupId: string; showBack: boolean }) {
  return (
    <View style={{ flex: 1, minHeight: 0 }}>
      <GroupPage groupId={props.groupId} showBack={props.showBack} />
    </View>
  );
}

