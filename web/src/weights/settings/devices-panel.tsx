// Settings › 设备与 Sandbox (change keel-work-ia C.3b/C.4; issues #195, #252).
//
// Two tabs, one section:
//
//   设备    the tenant's SSH devices: status, SSH address, source, root
//           address, probe and removal. The removal dialog is deliberately
//           small: it reads the server's dependency plan
//           (GET /v1/devices/{id}/dependencies) and renders exactly that list.
//           Confirm sends `?force=true` through the same server path; cancel
//           closes the dialog and leaves the device untouched.
//    Sandbox the device-bound sandbox tree and the sandbox detail panel
//           (screens/sandbox-tree). The tab never creates or deletes a
//           sandbox: that is the C.3b CLI surface, and the empty state names
//           the command instead of faking a form.
//
// Five states are drawn for each tab:
//   - loading: a spinner row while the first list / the plan is in flight;
//   - empty: no devices yet, with the CLI command that adds one;
//   - error: the load failed; the message is a sentence, retry is offered;
//   - permission: the account cannot read devices (or cannot manage them);
//     writes are disabled with the required key named;
//   - success: the rows, and a sentence naming the device that was removed.
//
// Device row facts come only from the server's projection. `source` is read
// when the server sends it and reads 未记录 otherwise; the merged device view
// does not carry it yet, and inventing 手动 would be a guess.
//
// NSH: reactive reads stay inside JSX / `<If>` / functions the JSX calls. The
// harness seam (`setDevicesFetch`) answers the reads and the writes without a
// network; the product leaves it null and uses same-origin fetch.
import type { JSX } from "nsh";
import { cleanup, effect, Text, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import { KeelApiError, KeelHttp, type FetchLike } from "../../data/http";
import { apiBase } from "../../data/native-origin";
import {
  addDevice,
  loadDeviceDependencies,
  loadDevices,
  probeDevice,
  removeDevice,
  type DeviceDependencies,
  type DeviceView,
} from "../../data/devices";
import { can, permissionHint, permissionsLoaded } from "../../data/permissions";
import {
  Alert,
  AlertDialog,
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  Dialog,
  Empty,
  Field,
  Input,
  Segmented,
  Separator,
  Spinner,
  Switch,
  alpha,
  color,
  column,
  font,
  iconSize,
  lineHeight,
  space,
  typeScale,
  weight,
} from "../../ui/kit";
// ui-composition: allow-weights-reverse-import the sandbox tree panel is still owned by screens/sandbox-tree.tsx (misc cleanup lane); devices Weight composes it until that lane moves it
import { SandboxDetailPanel, SandboxesSection, loadSandboxTree, resetSandboxesForTest } from "../../screens/sandbox-tree";
import {
  createBusy,
  createCell,
  createErrorField,
  createKeyed,
  createNotice,
  createSelection,
  createSheet,
  createWeightController,
} from "./runtime";
import { machine as devicesTabMachine, type DevicesTabState } from "./devices-tab.machine";
import { machine as devicesMachine, type DevicesEvent, type DevicesState } from "./devices.machine";
import { machine as deviceRemovalMachine, type DeviceRemovalEvent, type DeviceRemovalState } from "./device-removal.machine";

// ---- transport seam -------------------------------------------------------

let devicesClient: KeelHttp | null = null;
let devicesFetch: FetchLike | null = null;

/** Test/host seam. The product never calls it: a real run uses the platform's
 * same-origin fetch (absolute on the native shell). The TUI harness has no
 * origin for a relative URL, so it installs a stub here. */
export const setDevicesFetch = (fetchImpl: FetchLike | null): void => {
  devicesFetch = fetchImpl;
  devicesClient = null;
};

const devicesTransport = (): KeelHttp => (devicesClient ??= new KeelHttp(apiBase(), devicesFetch ?? undefined));

// ---- state ----------------------------------------------------------------

type DevicesNotice = "permission" | "error" | null;

/** The device list's load/permission/error/empty/ready face is the
 * `settings.devices` machine state; the rows are a controller input payload
 * read only in the ready/empty faces. */
const devicesController = createWeightController<DevicesState, DevicesEvent>(devicesMachine);
const devicesRows = createCell<DeviceView[]>([]);

export const devicesState = (): { loading: boolean; devices: DeviceView[]; notice: DevicesNotice } => {
  const state = devicesController.state();
  return {
    loading: state === "loading",
    devices: state === "ready" ? devicesRows() : [],
    notice: state === "permission" ? "permission" : state === "error" ? "error" : null,
  };
};
/** The last successful removal, shown as one success sentence: the
 * hidden/success face is the `settings.notice` machine state. */
const removedNotice = createNotice<string>();

/** The device whose removal dialog is open (null = closed): the open/closed
 * face is `settings.sheet`'s state, the device is the keyed payload. */
const removingDevice = createKeyed<DeviceView>();

interface RemovalState {
  loading: boolean;
  error: boolean;
  plan: DeviceDependencies | null;
  removing: boolean;
  removeError: string | null;
}

/** The removal dialog's read/plan/remove face is the `settings.device-removal`
 * machine state; the server plan and the failure sentence are controller
 * input payloads read only in the states that show them. */
const removalController = createWeightController<DeviceRemovalState, DeviceRemovalEvent>(deviceRemovalMachine);
const removalPlan = createCell<DeviceDependencies | null>(null);
const removalErrorMessage = createCell<string | null>(null);
const removalState = (): RemovalState => {
  const state = removalController.state();
  return {
    loading: state === "loading" || state === "reconciling",
    error: state === "load-error" || state === "reconcile-error",
    plan: state === "ready" || state === "remove-error" || state === "removing" ? removalPlan() : null,
    removing: state === "removing",
    removeError:
      state === "remove-error" || state === "reconciling" || state === "reconcile-error" ? removalErrorMessage() : null,
  };
};

/** The open tab. 设备 is the default: it is what a reader comes to this
 * section for, and the sandbox tree is a drill-in. The selection is the
 * `settings.devices-tab` machine's state. */
type DevicesTab = DevicesTabState;
const devicesTab = createSelection<DevicesTab>(devicesTabMachine);

/** The probe in flight, by device id (null = none): the sheet machine's
 * open/closed face with the device id as payload; a failed probe keeps the row
 * and states the failure inline with a retry (DESIGN §5.5 five states). */
const probing = createKeyed<string>();
/** A failed probe's row message: presence is the sheet machine's keyed face
 * (null when closed), the record is payload read only while shown. */
const probeFailure = createKeyed<{ deviceId: string; message: string }>();

interface AddDeviceDraft {
  name: string;
  sshAddress: string;
  skipProbe: boolean;
}

const closedDraft = (): AddDeviceDraft => ({ name: "", sshAddress: "", skipProbe: false });
/** Add-device dialog: open/closed is `settings.sheet`, fields are the draft
 * payload; submitting/error are machine states (`settings.action` busy and
 * `settings.notice` danger). */
const addDeviceOpen = createSheet(false);
const addDeviceDraft = createCell<AddDeviceDraft>(closedDraft());
const addDeviceBusy = createBusy();
const addDeviceError = createErrorField();

let loadToken = 0;

export const loadDeviceSection = async () => {
  const token = ++loadToken;
  devicesController.dispatch({ type: "load" });
  if (permissionsLoaded() && !can("device.read")) {
    devicesRows.set([]);
    devicesController.dispatch({ type: "permission" });
    return;
  }
  try {
    const devices = await loadDevices(devicesTransport());
    if (token !== loadToken) return;
    devicesRows.set(devices);
    devicesController.dispatch({ type: "loaded", deviceCount: devices.length });
  } catch (error) {
    if (token !== loadToken) return;
    devicesRows.set([]);
    const permission = error instanceof KeelApiError && (error.status === 401 || error.status === 403);
    devicesController.dispatch({ type: permission ? "permission" : "failed" });
  }
};

const loadRemovalPlan = async (device: DeviceView) => {
  removalPlan.set(null);
  removalErrorMessage.set(null);
  removalController.dispatch({ type: "request" });
  try {
    const plan = await loadDeviceDependencies(devicesTransport(), device.deviceId);
    if (removingDevice()?.deviceId !== device.deviceId) return;
    removalPlan.set(plan);
    removalController.dispatch({ type: "plan/loaded" });
  } catch {
    if (removingDevice()?.deviceId !== device.deviceId) return;
    removalPlan.set(null);
    removalController.dispatch({ type: "plan/failed" });
  }
};

const openRemovalDialog = (device: DeviceView) => {
  removedNotice.set(null);
  removingDevice.set(device);
  void loadRemovalPlan(device);
};

const closeRemovalDialog = () => {
  if (removalState().removing) return;
  removingDevice.set(null);
  removalPlan.set(null);
  removalErrorMessage.set(null);
  removalController.dispatch({ type: "reset" });
};

const confirmRemoval = async () => {
  const device = removingDevice();
  const state = removalState();
  if (!device || state.loading || state.removing || state.plan === null) return;
  removalErrorMessage.set(null);
  removalController.dispatch({ type: "remove/start" });
  try {
    // The hash is the list the dialog rendered. The server recomputes the plan
    // inside the delete transaction and refuses a changed list; this call never
    // carries a plan assembled here.
    await removeDevice(devicesTransport(), device.deviceId, true, state.plan.planHash);
    removingDevice.set(null);
    removalPlan.set(null);
    removalErrorMessage.set(null);
    removalController.dispatch({ type: "remove/succeeded" });
    removedNotice.set(t("settings.devices.removed", { name: device.name || device.deviceId }));
    await loadDeviceSection();
  } catch (error) {
    if (error instanceof KeelApiError && error.status === 409) {
      // The plan changed under the dialog. Reload the server's list instead of
      // keeping a stale one; the user reviews and confirms again.
      removalPlan.set(null);
      removalErrorMessage.set(t("settings.devices.dialog.changed"));
      removalController.dispatch({ type: "remove/conflict" });
      try {
        const plan = await loadDeviceDependencies(devicesTransport(), device.deviceId);
        removalPlan.set(plan);
        removalErrorMessage.set(t("settings.devices.dialog.changed"));
        removalController.dispatch({ type: "reconcile/loaded" });
      } catch {
        removalPlan.set(null);
        removalErrorMessage.set(t("settings.devices.dialog.changed"));
        removalController.dispatch({ type: "reconcile/failed" });
      }
      return;
    }
    const message =
      error instanceof KeelApiError && (error.status === 401 || error.status === 403)
        ? permissionHint("device.manage")
        : t("settings.devices.dialog.removeFailed");
    removalErrorMessage.set(message);
    removalController.dispatch({ type: "remove/failed" });
  }
};

// ---- rendering helpers ----------------------------------------------------

const runProbe = async (device: DeviceView) => {
  if (probing() !== null) return;
  probeFailure.set(null);
  probing.set(device.deviceId);
  try {
    const updated = await probeDevice(devicesTransport(), device.deviceId);
    const rows = devicesRows().map((row) => (row.deviceId === updated.deviceId ? updated : row));
    devicesRows.set(rows);
    devicesController.dispatch({ type: "loaded", deviceCount: rows.length });
  } catch (error) {
    // The probe failed; the row stays and states the failure inline. A 4xx/5xx
    // with the typed code is the server's sentence; a network failure keeps its
    // own message.
    const message =
      error instanceof KeelApiError
        ? error.message || t("settings.devices.probeFailed")
        : t("settings.devices.probeFailed");
    probeFailure.set({ deviceId: device.deviceId, message });
  } finally {
    probing.set(null);
  }
};

const openAddDevice = () => {
  addDeviceDraft.set(closedDraft());
  addDeviceError.set(null);
  addDeviceBusy.set(false);
  addDeviceOpen.set(true);
};

const closeAddDevice = () => {
  if (addDeviceBusy()) return;
  addDeviceOpen.set(false);
};

const submitAddDevice = async () => {
  const draft = addDeviceDraft();
  if (addDeviceBusy()) return;
  const name = draft.name.trim();
  const sshAddress = draft.sshAddress.trim();
  if (!name || !sshAddress) {
    addDeviceError.set(t("settings.devices.add.required"));
    return;
  }
  addDeviceError.set(null);
  addDeviceBusy.set(true);
  try {
    await addDevice(devicesTransport(), { name, sshAddress, skipProbe: draft.skipProbe });
    addDeviceOpen.set(false);
    addDeviceDraft.set(closedDraft());
    addDeviceError.set(null);
    addDeviceBusy.set(false);
    await loadDeviceSection();
    await loadSandboxTree();
  } catch (error) {
    const message =
      error instanceof KeelApiError
        ? t("settings.devices.add.failed", { message: error.message || error.code || "error" })
        : t("settings.devices.add.failed", {
            message: error instanceof Error ? error.message : String(error),
          });
    addDeviceError.set(message);
    addDeviceBusy.set(false);
  }
};

const reasonText = (reason: string): string => {
  switch (reason) {
    case "device_root":
      return t("settings.devices.reason.deviceRoot");
    case "child_sandbox":
      return t("settings.devices.reason.childSandbox");
    case "session_uses_sandbox":
      return t("settings.devices.reason.sessionUsesSandbox");
    case "project_grant":
      return t("settings.devices.reason.projectGrant");
    case "bot_grant":
      return t("settings.devices.reason.botGrant");
    default:
      // An unknown token is shown verbatim: the server added a reason and the
      // dialog must not hide it behind a generic sentence.
      return reason;
  }
};

const sourceText = (source: string | undefined): string => {
  switch (source) {
    case "local":
      return t("settings.devices.source.local");
    case "ssh-config":
      return t("settings.devices.source.sshConfig");
    case "manual":
      return t("settings.devices.source.manual");
    default:
      return t("settings.devices.source.unknown");
  }
};

const statusTone = (status: string): "success" | "warning" | "secondary" => {
  if (status === "online") return "success";
  if (status === "offline") return "warning";
  return "secondary";
};

const statusText = (status: string): string => {
  if (status === "online") return t("settings.devices.status.online");
  if (status === "offline") return t("settings.devices.status.offline");
  return t("settings.devices.status.unverified");
};

const STACKED_MAX_WINDOW_PX = 640;
const stacked = (): boolean => windowSize().width < STACKED_MAX_WINDOW_PX;

function LoadingRow(props: { text: string; testID?: string }) {
  return (
    <View
      testID={props.testID}
      style={{ flexDirection: "row", alignItems: "center", gap: space.md, paddingVertical: space.sm }}
    >
      <Spinner size={iconSize.sm} tint={color.brand} />
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{props.text}</Text>
    </View>
  );
}

function DeviceNotice(props: { tone: "danger" | "warning"; text: string; testID?: string }) {
  return (
    <Alert
      variant={props.tone === "danger" ? "destructive" : "warning"}
      testID={props.testID}
      title={props.text}
    />
  );
}

function InfoLine(props: { label: string; value: string; mono?: boolean; testID?: string }) {
  return (
    <View
      testID={props.testID}
      style={{ flexDirection: stacked() ? "column" : "row", gap: stacked() ? space.xxs : space.md, alignItems: stacked() ? "flex-start" : "baseline" }}
    >
      <Text style={{ width: stacked() ? undefined : column.metric, fontSize: typeScale.xs, color: color.mutedForeground }}>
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

/** One device row. Probe and removal are offered only with device.manage; a
 * read-only account still sees the device and the required key. A failed probe
 * keeps the row and states the failure inline with a retry. */
function DeviceRow(props: { device: DeviceView }) {
  const canManage = () => can("device.manage");
  const busy = () => probing() === props.device.deviceId;
  const failure = () => (probeFailure()?.deviceId === props.device.deviceId ? probeFailure()!.message : null);
  return (
    <View
      testID={`settings-device-${props.device.deviceId}`}
      style={{
        flexDirection: "column",
        gap: space.sm,
        paddingVertical: space.md,
      }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
        <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>
          {props.device.name || props.device.deviceId}
        </Text>
        <Badge
          testID={`settings-device-status-${props.device.deviceId}`}
          variant={statusTone(props.device.status)}
          label={statusText(props.device.status)}
        />
        <Badge
          variant={props.device.probed ? "outline" : "warning"}
          label={props.device.probed ? t("settings.devices.probed") : t("settings.devices.unverified")}
        />
      </View>
      <InfoLine label={t("settings.devices.id")} value={props.device.deviceId} mono />
      <InfoLine label={t("settings.devices.sshAddress")} value={props.device.sshAddress} mono />
      <InfoLine
        testID={`settings-device-source-${props.device.deviceId}`}
        label={t("settings.devices.source")}
        value={sourceText(props.device.source)}
      />
      <InfoLine label={t("settings.devices.rootSandbox")} value={props.device.rootAddress} mono />
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
        <Button
          variant="outline"
          size="sm"
          label={t("settings.devices.probe")}
          accessibilityLabel={t("settings.devices.probeDevice", { name: props.device.name || props.device.deviceId })}
          disabled={!canManage() || probing() !== null}
          loading={busy()}
          onPress={() => void runProbe(props.device)}
          testID={`settings-device-probe-${props.device.deviceId}`}
        />
        <Button
          variant="outline"
          size="sm"
          label={t("settings.devices.remove")}
          accessibilityLabel={t("settings.devices.removeDevice", { name: props.device.name || props.device.deviceId })}
          disabled={!canManage()}
          onPress={() => openRemovalDialog(props.device)}
          testID={`settings-device-remove-${props.device.deviceId}`}
        />
        <If when={!canManage()}>
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
            {t("settings.devices.readOnly", { key: "device.manage" })}
          </Text>
        </If>
      </View>
      <If when={failure() !== null}>
        <View
          testID={`settings-device-probe-failure-${props.device.deviceId}`}
          style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}
        >
          <Text style={{ flex: 1, fontSize: typeScale.xs, color: color.danger }}>
            {t("settings.devices.probeFailure", { message: failure() ?? "" })}
          </Text>
          <Button
            variant="outline"
            size="sm"
            label={t("settings.devices.retry")}
            onPress={() => void runProbe(props.device)}
            testID={`settings-device-probe-retry-${props.device.deviceId}`}
          />
        </View>
      </If>
      <Separator />
    </View>
  );
}

/** One sandbox row in the dialog. */
function SandboxDependencyRow(props: { sandbox: DeviceDependencies["sandboxes"][number] }) {
  return (
    <View
      testID={`settings-devices-dialog-sandbox-${props.sandbox.sandboxId}`}
      style={{ flexDirection: "column", gap: space.xxs, paddingVertical: space.xxs }}
    >
      <Text
        style={{
          fontSize: typeScale.xs,
          fontFamily: font.mono,
          color: color.foreground,
          userSelect: "text",
        }}
      >
        {props.sandbox.sandboxId}
      </Text>
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
        {props.sandbox.role === "root" ? t("settings.devices.role.root") : t("settings.devices.role.child")}
        {" · "}
        {reasonText(props.sandbox.reason)}
      </Text>
    </View>
  );
}

function DependencyGroup(props: { title: string; count: number; testID?: string; children?: JSX.Element }) {
  return (
    <View testID={props.testID} style={{ flexDirection: "column", gap: space.xs }}>
      <Text style={{ fontSize: typeScale.xs, fontWeight: weight.semibold, color: color.foreground }}>
        {props.title} · {props.count}
      </Text>
      {props.children}
    </View>
  );
}

function RemovalPlan() {
  const plan = () => removalState().plan;
  return (
    <View
      testID="settings-devices-dialog-plan"
      style={{
        flexDirection: "column",
        gap: space.sm,
      }}
    >
      <Text
        testID="settings-devices-dialog-blocking"
        style={{ fontSize: typeScale.sm, color: color.foreground, lineHeight: Math.round(typeScale.sm * lineHeight.normal) }}
      >
        {plan()?.blocking ? t("settings.devices.dialog.blocking") : t("settings.devices.dialog.nonBlocking")}
      </Text>
      <If when={(plan()?.sandboxes.length ?? 0) > 0}>
        <DependencyGroup
          title={t("settings.devices.dialog.sandboxes")}
          count={plan()?.sandboxes.length ?? 0}
          testID="settings-devices-dialog-sandboxes"
        >
          {plan()?.sandboxes.map((sandbox) => (
            <SandboxDependencyRow sandbox={sandbox} />
          ))}
        </DependencyGroup>
      </If>
      <If when={(plan()?.sessions.length ?? 0) > 0}>
        <DependencyGroup
          title={t("settings.devices.dialog.sessions")}
          count={plan()?.sessions.length ?? 0}
          testID="settings-devices-dialog-sessions"
        >
          {plan()?.sessions.map((session) => (
            <Text
              testID={`settings-devices-dialog-session-${session.sessionId}`}
              style={{ fontSize: typeScale.xs, color: color.foreground, lineHeight: Math.round(typeScale.xs * lineHeight.normal) }}
            >
              {t("settings.devices.dialog.sessionRow", {
                session: session.sessionId,
                sandbox: session.sandboxId,
                reason: reasonText(session.reason),
              })}
            </Text>
          ))}
        </DependencyGroup>
      </If>
      <If when={(plan()?.projectGrants.length ?? 0) > 0}>
        <DependencyGroup
          title={t("settings.devices.dialog.projectGrants")}
          count={plan()?.projectGrants.length ?? 0}
          testID="settings-devices-dialog-project-grants"
        >
          {plan()?.projectGrants.map((grant) => (
            <Text
              testID={`settings-devices-dialog-project-grant-${grant.projectId}-${grant.sandboxId}`}
              style={{ fontSize: typeScale.xs, color: color.foreground }}
            >
              {t("settings.devices.dialog.projectGrantRow", {
                project: grant.projectId,
                sandbox: grant.sandboxId,
                reason: reasonText(grant.reason),
              })}
            </Text>
          ))}
        </DependencyGroup>
      </If>
      <If when={(plan()?.botGrants.length ?? 0) > 0}>
        <DependencyGroup
          title={t("settings.devices.dialog.botGrants")}
          count={plan()?.botGrants.length ?? 0}
          testID="settings-devices-dialog-bot-grants"
        >
          {plan()?.botGrants.map((grant) => (
            <Text
              testID={`settings-devices-dialog-bot-grant-${grant.botId}-${grant.sandboxId}`}
              style={{ fontSize: typeScale.xs, color: color.foreground }}
            >
              {t("settings.devices.dialog.botGrantRow", {
                bot: grant.botId,
                sandbox: grant.sandboxId,
                reason: reasonText(grant.reason),
              })}
            </Text>
          ))}
        </DependencyGroup>
      </If>
    </View>
  );
}

/** The removal dialog. Confirm is the force path; cancel leaves everything. */
function RemovalDialog() {
  const open = () => removingDevice() !== null;
  const device = () => removingDevice();
  return (
    <AlertDialog
      open={open()}
      testID="settings-devices-dialog"
      destructive
      title={t("settings.devices.dialog.title", { name: device()?.name || device()?.deviceId || "" })}
      description={t("settings.devices.dialog.description")}
      confirmLabel={
        removalState().loading ? t("common.loading") : t("settings.devices.dialog.confirm")
      }
      cancelLabel={t("settings.devices.dialog.cancel")}
      onConfirm={() => void confirmRemoval()}
      onCancel={closeRemovalDialog}
    >
      <If when={removalState().loading}>
        <LoadingRow text={t("settings.devices.dialog.loading")} testID="settings-devices-dialog-loading" />
      </If>
      <If when={!removalState().loading && removalState().error}>
        <View style={{ flexDirection: "column", gap: space.sm }}>
          <Text
            testID="settings-devices-dialog-error"
            style={{ fontSize: typeScale.sm, color: color.foreground }}
          >
            {t("settings.devices.dialog.loadFailed")}
          </Text>
          <Button
            variant="outline"
            size="sm"
            label={t("settings.devices.retry")}
            onPress={() => {
              const current = removingDevice();
              if (current) void loadRemovalPlan(current);
            }}
            testID="settings-devices-dialog-retry"
          />
        </View>
      </If>
      <If when={!removalState().loading && !removalState().error && removalState().plan !== null}>
        <RemovalPlan />
      </If>
      <If when={removalState().removeError !== null}>
        <Text
          testID="settings-devices-dialog-remove-error"
          style={{ fontSize: typeScale.sm, color: color.danger, lineHeight: Math.round(typeScale.sm * lineHeight.normal) }}
        >
          {removalState().removeError ?? ""}
        </Text>
      </If>
    </AlertDialog>
  );
}

// ---- the section ----------------------------------------------------------

/** The add-device dialog: name + SSH address + an explicit skip-probe switch.
 * The server probes by default; skipping is visible in the same dialog, and an
 * admitted-but-unverified device states that fact on its row afterwards. */
function AddDeviceDialog() {
  const draft = () => addDeviceDraft();
  const busy = () => addDeviceBusy();
  const error = () => addDeviceError();
  return (
    <Dialog
      open={addDeviceOpen()}
      testID="settings-devices-add"
      title={t("settings.devices.add.title")}
      description={t("settings.devices.add.description")}
      onOpenChange={(open) => {
        if (!open) closeAddDevice();
      }}
      footer={
        <View style={{ flexDirection: "row", gap: space.sm }}>
          <Button
            variant="outline"
            size="sm"
            label={t("settings.devices.add.cancel")}
            disabled={busy()}
            onPress={closeAddDevice}
            testID="settings-devices-add-cancel"
          />
          <Button
            size="sm"
            label={t("settings.devices.add.submit")}
            loading={busy()}
            disabled={busy()}
            onPress={() => void submitAddDevice()}
            testID="settings-devices-add-submit"
          />
        </View>
      }
    >
      <View style={{ flexDirection: "column", gap: space.md }}>
        <Field label={t("settings.devices.add.name")}>
          <Input
            value={draft().name}
            onChange={(value) => addDeviceDraft.set({ ...draft(), name: value })}
            placeholder={t("settings.devices.add.namePlaceholder")}
            disabled={busy()}
            size="field"
            testID="settings-devices-add-name"
          />
        </Field>
        <Field label={t("settings.devices.add.address")} hint={t("settings.devices.add.addressHint")}>
          <Input
            value={draft().sshAddress}
            onChange={(value) => addDeviceDraft.set({ ...draft(), sshAddress: value })}
            placeholder="ssh://user@host:port"
            disabled={busy()}
            size="field"
            testID="settings-devices-add-address"
          />
        </Field>
        <Switch
          label={t("settings.devices.add.skipProbe")}
          detail={t("settings.devices.add.skipProbeHint")}
          checked={draft().skipProbe}
          onChange={(checked) => addDeviceDraft.set({ ...draft(), skipProbe: checked })}
          disabled={busy()}
          testID="settings-devices-add-skip"
        />
        <If when={error() !== null}>
          <Text testID="settings-devices-add-error" style={{ fontSize: typeScale.sm, color: color.danger }}>
            {error() ?? ""}
          </Text>
        </If>
      </View>
    </Dialog>
  );
}

export function DevicesSection() {
  effect(() => {
    const timer = setTimeout(() => void loadDeviceSection(), 0);
    cleanup(() => clearTimeout(timer));
  });
  // The sandbox tree is a second read and only runs while its tab is open, so
  // the device tab's cost is unchanged.
  effect(() => {
    if (devicesTab() !== "sandboxes") return;
    const timer = setTimeout(() => void loadSandboxTree(), 0);
    cleanup(() => clearTimeout(timer));
  });

  const notice = () => devicesState().notice;
  const devices = () => devicesState().devices;
  return (
    <View style={{ flexDirection: "column", gap: space.md }}>
      <Card testID="settings-devices">
        <CardHeader
          title={t("settings.devices.title")}
          description={t("settings.devices.description")}
          action={
            <View style={{ flexDirection: "row", gap: space.sm }}>
              <If when={can("device.manage")}>
                <Button
                  variant="outline"
                  size="sm"
                  icon="plus"
                  label={t("settings.devices.add.open")}
                  onPress={openAddDevice}
                  testID="settings-devices-add-open"
                />
              </If>
              <Button
                variant="outline"
                size="sm"
                label={t("settings.devices.refresh")}
                accessibilityLabel={t("settings.devices.refreshLabel")}
                onPress={() => {
                  void loadDeviceSection();
                  if (devicesTab() === "sandboxes") void loadSandboxTree();
                }}
                testID="settings-devices-refresh"
              />
            </View>
          }
        />
        <CardContent>
          <Segmented
            testID="settings-devices-tabs"
            accessibilityLabel={t("settings.devices.tabsLabel")}
            value={devicesTab()}
            items={[
              { id: "devices", label: t("settings.devices.tab.devices"), testID: "settings-devices-tabs-devices" },
              { id: "sandboxes", label: t("settings.devices.tab.sandboxes"), testID: "settings-devices-tabs-sandboxes" },
            ]}
            onChange={(id) => devicesTab.set(id as DevicesTab)}
          />
          <If when={devicesTab() === "devices"}>
            <View style={{ flexDirection: "column", gap: space.md }}>
              <If when={devicesState().loading}>
                <LoadingRow text={t("settings.devices.loading")} testID="settings-devices-loading" />
              </If>
              <If when={!devicesState().loading && notice() === "permission"}>
                <DeviceNotice
                  tone="warning"
                  testID="settings-devices-permission"
                  text={t("settings.devices.permission", { key: "device.read" })}
                />
              </If>
              <If when={!devicesState().loading && notice() === "error"}>
                <View style={{ flexDirection: "column", gap: space.sm }}>
                  <DeviceNotice tone="danger" testID="settings-devices-error" text={t("settings.devices.error")} />
                  <Button
                    variant="outline"
                    size="sm"
                    label={t("settings.devices.retry")}
                    onPress={() => void loadDeviceSection()}
                    testID="settings-devices-retry"
                  />
                </View>
              </If>
              <If when={!devicesState().loading && notice() === null && devices().length === 0}>
                <Empty accessibilityLabel={t("settings.devices.empty.title")} testID="settings-devices-empty" icon="wifi" title={t("settings.devices.empty.title")} description={t("settings.devices.empty.description")} action={<><View style={{ flexDirection: "column", alignItems: "center", gap: space.sm }}>
                      <If when={can("device.manage")}>
                        <Button
                          icon="plus"
                          size="sm"
                          label={t("settings.devices.add.open")}
                          onPress={openAddDevice}
                          testID="settings-devices-empty-add-open"
                        />
                      </If>
                      <Text
                        style={{
                          fontSize: typeScale.xs,
                          fontFamily: font.mono,
                          color: color.mutedForeground,
                          userSelect: "text",
                        }}
                      >
                        {t("settings.devices.empty.command")}
                      </Text>
                    </View></>} />
              </If>
              <If when={!devicesState().loading && notice() === null && devices().length > 0}>
                <View testID="settings-devices-list" style={{ flexDirection: "column" }}>
                  {devices().map((device) => (
                    <DeviceRow device={device} />
                  ))}
                </View>
              </If>
              <If when={removedNotice() !== null}>
                <Text
                  testID="settings-devices-removed"
                  style={{
                    marginTop: space.md,
                    fontSize: typeScale.sm,
                    color: color.success,
                    lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                  }}
                >
                  {removedNotice() ?? ""}
                </Text>
              </If>
            </View>
          </If>
          <If when={devicesTab() === "sandboxes"}>
            <SandboxesSection />
          </If>
        </CardContent>
        <RemovalDialog />
        <AddDeviceDialog />
      </Card>
      <SandboxDetailPanel />
    </View>
  );
}

/** Test seam: reset the tab, probe and add-dialog state between harness
 * scenarios. The device list and the sandbox tree have their own loaders. */
export const resetDevicesSectionForTest = (): void => {
  loadToken += 1;
  devicesTab.set("devices");
  probing.set(null);
  probeFailure.set(null);
  addDeviceOpen.set(false);
  addDeviceDraft.set(closedDraft());
  addDeviceError.set(null);
  addDeviceBusy.set(false);
  devicesRows.set([]);
  devicesController.dispatch({ type: "reset" });
  removedNotice.set(null);
  removingDevice.set(null);
  removalPlan.set(null);
  removalErrorMessage.set(null);
  removalController.dispatch({ type: "reset" });
  resetSandboxesForTest();
};
