// Settings › 设备与 Sandbox — the Sandbox tab (change keel-work-ia C.4).
//
// The tab draws the device-bound sandbox tree: one group per Device, the device
// root first and every child indented under its parent. Each row states the
// address, parent, owner Bot and access — the four facts a reader needs to tell
// a root from a child and a policy row from an owner row. A row opens the
// detail panel, which is the ONE way to read one address (GET
// /v1/device-sandboxes/{address}).
//
// Five states, per DESIGN §5.5:
//   - loading: skeleton rows while the first read is in flight;
//   - empty: no sandboxes, with the CLI command that creates one;
//   - error: the load failed; loaded rows stay and an inline bar offers retry;
//   - permission: the account cannot read sandboxes; the tab is read-only and
//     names the missing key (a write surface would name sandbox.manage here);
//   - success: the tree.
//
// The detail panel's own five states are loading / error / not-found /
// permission / success. Not-found is the SAME face for a missing address and an
// address the caller cannot see: the server answers one 404 `sandbox_not_found`
// and the client must not distinguish, or the panel would confirm existence.
//
// NSH: reactive reads stay inside JSX / `<If>` / functions the JSX calls.
import { signal, Text, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import { KeelApiError } from "../data/http";
import { can, permissionHint, permissionsLoaded } from "../data/permissions";
import {
  loadDeviceSandboxes,
  loadSandboxDetail,
  sandboxAccessTokens,
  sandboxTransport,
  sandboxTree,
  UnreadableSandboxDocument,
  type TreeNode,
  type SandboxDetail,
  type SandboxView,
} from "../data/sandboxes";
import {
  Badge,
  Button,
  Card,
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyMedia,
  EmptyTitle,
  Separator,
  Sheet,
  Spinner,
  alpha,
  color,
  column,
  corners,
  font,
  iconSize,
  lineHeight,
  radius,
  space,
  step,
  typeScale,
  weight,
} from "../ui/kit";

// ---- state ----------------------------------------------------------------

type SandboxNotice = "permission" | "error" | null;

const treeState = signal<{ loading: boolean; sandboxes: SandboxView[]; notice: SandboxNotice; message: string | null }>({
  loading: true,
  sandboxes: [],
  notice: null,
  message: null,
});

type DetailNotice = "permission" | "error" | "notfound" | null;

const detailState = signal<{
  address: string | null;
  loading: boolean;
  detail: SandboxDetail | null;
  notice: DetailNotice;
}>({ address: null, loading: false, detail: null, notice: null });

let treeToken = 0;
let detailToken = 0;

const compact = (): boolean => windowSize().width < 640;

/** The one sentence an unreadable sandbox answers. A 404 (missing OR
 * invisible) and a 200 whose body is not a sandbox document both say "this
 * address cannot be shown" — `loadSandboxDetail` reports the unreadable body as
 * `UnreadableSandboxDocument`, exactly so it draws the shared face instead of a
 * retryable error. A transport/5xx failure stays an error, and a 403 names the
 * key. */
const detailFailure = (error: unknown): DetailNotice => {
  if (error instanceof UnreadableSandboxDocument) return "notfound";
  if (error instanceof KeelApiError) {
    if (error.status === 403 || error.status === 401) return "permission";
    if (error.status === 404 || error.code === "sandbox_not_found") return "notfound";
  }
  return "error";
};

export const loadSandboxTree = async (): Promise<void> => {
  const token = ++treeToken;
  treeState.set({ loading: true, sandboxes: treeState().sandboxes, notice: null, message: null });
  if (permissionsLoaded() && !can("sandbox.read")) {
    treeState.set({ loading: false, sandboxes: [], notice: "permission", message: null });
    return;
  }
  try {
    const sandboxes = await loadDeviceSandboxes(sandboxTransport());
    if (token !== treeToken) return;
    treeState.set({ loading: false, sandboxes, notice: null, message: null });
  } catch (error) {
    if (token !== treeToken) return;
    const notice: SandboxNotice =
      error instanceof KeelApiError && (error.status === 401 || error.status === 403) ? "permission" : "error";
    treeState.set({
      loading: false,
      sandboxes: treeState().sandboxes,
      notice,
      message: error instanceof Error ? error.message : null,
    });
  }
};

/** Open the detail panel for one address and read it. The address is the only
 * input: an address that does not exist and one the caller cannot see answer
 * the same face below. */
export const openSandboxDetail = async (address: string): Promise<void> => {
  const token = ++detailToken;
  detailState.set({ address, loading: true, detail: null, notice: null });
  if (permissionsLoaded() && !can("sandbox.read")) {
    detailState.set({ address, loading: false, detail: null, notice: "permission" });
    return;
  }
  try {
    const detail = await loadSandboxDetail(sandboxTransport(), address);
    if (token !== detailToken) return;
    detailState.set({ address, loading: false, detail, notice: null });
  } catch (error) {
    if (token !== detailToken) return;
    detailState.set({ address, loading: false, detail: null, notice: detailFailure(error) });
  }
};

export const closeSandboxDetail = (): void => {
  detailToken += 1;
  detailState.set({ address: null, loading: false, detail: null, notice: null });
};

/** Test seam: forget both reads between harness scenarios. */
export const resetSandboxesForTest = (): void => {
  treeToken += 1;
  detailToken += 1;
  treeState.set({ loading: true, sandboxes: [], notice: null, message: null });
  detailState.set({ address: null, loading: false, detail: null, notice: null });
};

// ---- tree -----------------------------------------------------------------

const accessLabel = (access: string): string => {
  const tokens = sandboxAccessTokens(access);
  if (tokens.length === 0) return t("settings.sandboxes.access.none");
  return tokens
    .map((token) =>
      token === "read"
        ? t("settings.sandboxes.access.read")
        : token === "write"
          ? t("settings.sandboxes.access.write")
          : token === "delete"
            ? t("settings.sandboxes.access.delete")
            : token,
    )
    .join(" · ");
};

/** One character's address identity: the root is `device://<id>`, a child is
 * `sandbox://<id>/<name>`. The trailing segment is what a human reads first. */
const addressName = (address: string): string => {
  const slash = address.lastIndexOf("/");
  return slash >= 0 && slash < address.length - 1 ? address.slice(slash + 1) : address;
};

function SandboxRow(props: { node: TreeNode }) {
  const root = () => props.node.sandbox.parentAddress === "";
  return (
    <View
      testID={`settings-sandbox-${props.node.sandbox.sandboxId}`}
      style={{
        flexDirection: "column",
        gap: space.xxs,
        paddingVertical: space.sm,
        marginLeft: props.node.depth * step.depth,
      }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
        <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>
          {root() ? t("settings.sandboxes.root") : addressName(props.node.sandbox.sandboxId)}
        </Text>
        <Badge
          testID={`settings-sandbox-access-${props.node.sandbox.sandboxId}`}
          variant={root() ? "info" : "secondary"}
          label={accessLabel(props.node.sandbox.access)}
        />
        <If when={props.node.sandbox.ownerBotId !== ""}>
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
            {t("settings.sandboxes.owner", { bot: props.node.sandbox.ownerBotId })}
          </Text>
        </If>
      </View>
      <Text
        style={{
          fontSize: typeScale.xs,
          fontFamily: font.mono,
          color: color.mutedForeground,
          userSelect: "text",
        }}
      >
        {props.node.sandbox.sandboxId}
      </Text>
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
        {root()
          ? t("settings.sandboxes.parentRoot")
          : t("settings.sandboxes.parent", { parent: props.node.sandbox.parentAddress })}
      </Text>
      <View style={{ flexDirection: "row", gap: space.sm }}>
        <Button
          variant="outline"
          size="sm"
          label={t("settings.sandboxes.detail")}
          accessibilityLabel={t("settings.sandboxes.detailOf", { address: props.node.sandbox.sandboxId })}
          onPress={() => void openSandboxDetail(props.node.sandbox.sandboxId)}
          testID={`settings-sandbox-detail-${props.node.sandbox.sandboxId}`}
        />
      </View>
    </View>
  );
}

function LoadingRows() {
  return (
    <View testID="settings-sandboxes-loading" style={{ flexDirection: "column", gap: space.sm, paddingVertical: space.md }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
        <Spinner size={iconSize.sm} tint={color.brand} />
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("settings.sandboxes.loading")}</Text>
      </View>
    </View>
  );
}

function Notice(props: { tone: "danger" | "warning"; text: string; testID?: string }) {
  return (
    <Card
      testID={props.testID}
      style={{
        gap: space.sm,
        padding: space.md,
        backgroundColor: props.tone === "danger" ? color.dangerTint : color.warningTint,
        borderColor: alpha(props.tone === "danger" ? color.danger : color.warning, 0.3),
      }}
    >
      <Text
        style={{
          flex: 1,
          fontSize: typeScale.sm,
          lineHeight: Math.round(typeScale.sm * lineHeight.normal),
          color: color.foreground,
        }}
      >
        {props.text}
      </Text>
    </Card>
  );
}

/** The Sandbox tab. It is mounted inside the Settings › 设备 card, beside the
 * device tab, and never writes: creating/updating/deleting a sandbox is the
 * CLI's C.3b surface until its own form ships. */
export function SandboxesSection() {
  const groups = () => sandboxTree(treeState().sandboxes);
  return (
    <View testID="settings-sandboxes" style={{ flexDirection: "column", gap: space.md }}>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, lineHeight: Math.round(typeScale.sm * lineHeight.normal) }}>
        {t("settings.sandboxes.description")}
      </Text>
      <If when={treeState().loading}>
        <LoadingRows />
      </If>
      <If when={!treeState().loading && treeState().notice === "permission"}>
        <Notice tone="warning" testID="settings-sandboxes-permission" text={permissionHint("sandbox.read")} />
      </If>
      <If when={!treeState().loading && treeState().notice === "error"}>
        <View style={{ flexDirection: "column", gap: space.sm }}>
          <Notice tone="danger" testID="settings-sandboxes-error" text={t("settings.sandboxes.error")} />
          <Button
            variant="outline"
            size="sm"
            label={t("settings.sandboxes.retry")}
            onPress={() => void loadSandboxTree()}
            testID="settings-sandboxes-retry"
          />
        </View>
      </If>
      <If when={!treeState().loading && treeState().notice === null && treeState().sandboxes.length === 0}>
        <Empty accessibilityLabel={t("settings.sandboxes.empty.title")} testID="settings-sandboxes-empty">
          <EmptyMedia icon="layers" tone="brand" />
          <EmptyTitle label={t("settings.sandboxes.empty.title")} />
          <EmptyDescription label={t("settings.sandboxes.empty.description")} />
          <EmptyContent>
            <Text
              style={{
                fontSize: typeScale.xs,
                fontFamily: font.mono,
                color: color.mutedForeground,
                userSelect: "text",
              }}
            >
              {t("settings.sandboxes.empty.command")}
            </Text>
          </EmptyContent>
        </Empty>
      </If>
      <If when={!treeState().loading && treeState().notice === null && treeState().sandboxes.length > 0}>
        <View testID="settings-sandboxes-tree" style={{ flexDirection: "column" }}>
          <Each of={groups()} key={(group) => group.deviceId}>
            {(group) => (
              <View testID={`settings-sandboxes-device-${group().deviceId}`} style={{ flexDirection: "column", gap: space.xxs }}>
                <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
                  <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
                    {t("settings.sandboxes.device", { device: group().deviceId })}
                  </Text>
                  <Badge variant="outline" label={t("settings.sandboxes.count", { count: group().nodes.length })} />
                </View>
                <Each of={group().nodes} key={(node) => node.sandbox.sandboxId}>
                  {(node) => <SandboxRow node={node()} />}
                </Each>
                <Separator />
              </View>
            )}
          </Each>
        </View>
      </If>
    </View>
  );
}

// ---- detail panel ---------------------------------------------------------

function DetailLine(props: { label: string; value: string; mono?: boolean; testID?: string }) {
  return (
    <View
      testID={props.testID}
      style={{
        flexDirection: compact() ? "column" : "row",
        alignItems: compact() ? "flex-start" : "baseline",
        gap: compact() ? space.xxs : space.md,
      }}
    >
      <Text style={{ width: compact() ? undefined : column.metric, fontSize: typeScale.xs, color: color.mutedForeground }}>
        {props.label}
      </Text>
      <Text
        style={{
          flex: 1,
          fontSize: props.mono ? typeScale.xs : typeScale.sm,
          fontFamily: props.mono ? font.mono : undefined,
          color: color.foreground,
          userSelect: "text",
        }}
      >
        {props.value}
      </Text>
    </View>
  );
}

function GrantsGroup(props: { title: string; testID: string; rows: { key: string; text: string }[] }) {
  return (
    <View testID={props.testID} style={{ flexDirection: "column", gap: space.xxs }}>
      <Text style={{ fontSize: typeScale.xs, fontWeight: weight.semibold, color: color.foreground }}>
        {props.title} · {props.rows.length}
      </Text>
      <If when={props.rows.length === 0}>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{t("settings.sandboxes.grants.none")}</Text>
      </If>
      <Each of={props.rows} key={(row) => row.key}>
        {(row) => (
          <Text
            testID={`${props.testID}-${row().key}`}
            style={{ fontSize: typeScale.xs, fontFamily: font.mono, color: color.mutedForeground, userSelect: "text" }}
          >
            {row().text}
          </Text>
        )}
      </Each>
    </View>
  );
}

function DetailBody() {
  const detail = () => detailState().detail;
  return (
    <View testID="sandbox-detail" style={{ flexDirection: "column", gap: space.md }}>
      <DetailLine
        testID="sandbox-detail-address"
        label={t("settings.sandboxDetail.address")}
        value={detail()?.sandboxId ?? ""}
        mono
      />
      <DetailLine label={t("settings.sandboxDetail.device")} value={detail()?.deviceId ?? ""} mono />
      <DetailLine
        label={t("settings.sandboxDetail.parent")}
        value={detail()?.parentAddress === "" ? t("settings.sandboxes.root") : (detail()?.parentAddress ?? "")}
        mono={detail()?.parentAddress !== ""}
      />
      <DetailLine label={t("settings.sandboxDetail.owner")} value={detail()?.ownerBotId || "—"} mono />
      <DetailLine label={t("settings.sandboxDetail.access")} value={accessLabel(detail()?.access ?? "")} />
      <Separator />
      <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
        {t("settings.sandboxDetail.grants")}
      </Text>
      <GrantsGroup
        testID="sandbox-detail-grant-projects"
        title={t("settings.sandboxDetail.grants.projects")}
        rows={(detail()?.grants.projects ?? []).map((grant) => ({
          key: grant.projectId,
          text: `${grant.projectId} · ${accessLabel(grant.access)}`,
        }))}
      />
      <GrantsGroup
        testID="sandbox-detail-grant-bots"
        title={t("settings.sandboxDetail.grants.bots")}
        rows={(detail()?.grants.bots ?? []).map((grant) => ({
          key: grant.botId,
          text: `${grant.botId} · ${accessLabel(grant.access)}`,
        }))}
      />
      <GrantsGroup
        testID="sandbox-detail-grant-sessions"
        title={t("settings.sandboxDetail.grants.sessions")}
        rows={(detail()?.grants.sessions ?? []).map((grant) => ({ key: grant.sessionId, text: grant.sessionId }))}
      />
      <Separator />
      <View
        testID="sandbox-detail-effective"
        style={{
          flexDirection: "column",
          gap: space.xxs,
          padding: space.md,
          borderRadius: radius.md,
          ...corners(),
          backgroundColor: color.muted,
        }}
      >
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          {t("settings.sandboxDetail.effective")}
        </Text>
        <Text
          style={{
            fontSize: typeScale.sm,
            color: color.foreground,
            lineHeight: Math.round(typeScale.sm * lineHeight.normal),
          }}
        >
          {(detail()?.effectiveAccess ?? "") === ""
            ? t("settings.sandboxDetail.effective.none")
            : accessLabel(detail()?.effectiveAccess ?? "")}
        </Text>
      </View>
      <If when={detail()?.profile !== null}>
        <View testID="sandbox-detail-profile" style={{ flexDirection: "column", gap: space.xxs }}>
          <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
            {t("settings.sandboxDetail.profile")}
          </Text>
          <DetailLine label={t("settings.sandboxDetail.profile.kind")} value={detail()?.profile?.kind ?? ""} />
          <DetailLine
            label={t("settings.sandboxDetail.profile.mounts")}
            value={t("settings.sandboxDetail.profile.count", { count: detail()?.profile?.mountPoints.length ?? 0 })}
          />
          <DetailLine
            label={t("settings.sandboxDetail.profile.files")}
            value={`${detail()?.profile?.fileDefault ?? ""} · ${detail()?.profile?.fileRules ?? 0}`}
          />
          <DetailLine
            label={t("settings.sandboxDetail.profile.commands")}
            value={t("settings.sandboxDetail.profile.count", { count: detail()?.profile?.commands.length ?? 0 })}
          />
          <DetailLine
            label={t("settings.sandboxDetail.profile.env")}
            value={
              (detail()?.profile?.envKeys.length ?? 0) === 0
                ? "—"
                : (detail()?.profile?.envKeys ?? []).join(" · ")
            }
            mono
          />
          <DetailLine
            label={t("settings.sandboxDetail.profile.revision")}
            value={String(detail()?.profile?.revision ?? 0)}
          />
        </View>
      </If>
      <If when={detail()?.profile === null}>
        <Text testID="sandbox-detail-profile-unbound" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          {t("settings.sandboxDetail.profile.unbound")}
        </Text>
      </If>
    </View>
  );
}

function DetailPanelBody() {
  return (
    <View style={{ flexDirection: "column", gap: space.md }}>
      <If when={detailState().loading}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, paddingVertical: space.md }}>
          <Spinner size={iconSize.sm} tint={color.brand} />
          <Text testID="sandbox-detail-loading" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {t("settings.sandboxDetail.loading")}
          </Text>
        </View>
      </If>
      <If when={!detailState().loading && detailState().notice === "notfound"}>
        <View testID="sandbox-detail-notfound" style={{ flexDirection: "column", gap: space.xs }}>
          <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
            {t("settings.sandboxDetail.notfound.title")}
          </Text>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, lineHeight: Math.round(typeScale.sm * lineHeight.normal) }}>
            {t("settings.sandboxDetail.notfound.body")}
          </Text>
        </View>
      </If>
      <If when={!detailState().loading && detailState().notice === "permission"}>
        <Notice tone="warning" testID="sandbox-detail-permission" text={permissionHint("sandbox.read")} />
      </If>
      <If when={!detailState().loading && detailState().notice === "error"}>
        <View style={{ flexDirection: "column", gap: space.sm }}>
          <Notice tone="danger" testID="sandbox-detail-error" text={t("settings.sandboxDetail.error")} />
          <Button
            variant="outline"
            size="sm"
            label={t("settings.sandboxDetail.retry")}
            onPress={() => {
              const address = detailState().address;
              if (address) void openSandboxDetail(address);
            }}
            testID="sandbox-detail-retry"
          />
        </View>
      </If>
      <If when={!detailState().loading && detailState().notice === null && detailState().detail !== null}>
        <DetailBody />
      </If>
    </View>
  );
}

/** The detail panel. Mounted once, beside the settings card; the tree and any
 * grant panel open it by address. */
export function SandboxDetailPanel() {
  return (
    <Sheet
      open={detailState().address !== null}
      side={compact() ? "bottom" : "right"}
      fullscreen={compact()}
      title={t("settings.sandboxDetail.title")}
      description={detailState().address ?? undefined}
      onOpenChange={(event) => {
        if (!event.open) closeSandboxDetail();
      }}
      testID="sandbox-detail-panel"
    >
      <DetailPanelBody />
    </Sheet>
  );
}
