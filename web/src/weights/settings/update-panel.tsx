// The 更新 card UI, composed from kit atoms (issue #717). Moved out of the
// settings screen; the SettingsUpdateWeight supplies the machine state and
// dispatches the check/install/save events through its port.
import type { JSX } from "nsh";
import { Text, View } from "nsh";
import {
  Alert,
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  Collapsible,
  Field,
  Input,
  Progress,
  Segmented,
  Skeleton,
  color,
  lineHeight,
  space,
  typeScale,
  weight,
  type SegmentedProps,
} from "../../ui/kit";
import { t } from "nsh/i18n";
import { can, permissionHint } from "../../data/permissions";
import {
  updateBusy,
  updateChannelDraft,
  updateError,
  updateIsBusyState,
  updateManifestDraft,
  updateMirrorDraft,
  updateProgressPercent,
  updateStatus,
  updateVersionLine,
  type UpdateState,
  type UpdateStatus,
} from "../../data/update";
import { bundleVersion, injectedVersion, versionLabel } from "../../data/build-info";
import type { UpdateStateName } from "./update.machine";

function Notice(props: { tone: "danger" | "warning"; title?: string; children?: JSX.Element; testID?: string }) {
  return (
    <Alert
      variant={props.tone === "danger" ? "destructive" : "warning"}
      title={props.title}
      testID={props.testID}
      accessibilityLabel={props.title}
    >
      {props.children}
    </Alert>
  );
}

function ErrorBlock(props: { text: string; onRetry?: () => void }) {
  return (
    <Notice tone="danger" title={t("settings.common.loadFailed")}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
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
        <If when={!!props.onRetry}>
          <Button variant="outline" size="sm" label={t("common.retry")} onPress={props.onRetry} />
        </If>
      </View>
    </Notice>
  );
}

const updateStateLabel = (state: UpdateState | undefined): string => {
  switch (state) {
    case "checking":
      return "正在检查";
    case "available":
      return "有新版本";
    case "up-to-date":
      return "已是最新";
    case "downloading":
      return "正在下载";
    case "verifying":
      return "正在校验";
    case "staging":
      return "准备安装";
    case "installing":
      return "正在安装";
    case "staged":
      return "已暂存";
    case "restart-required":
      return "等待重启";
    case "error":
      return "出错";
    default:
      return "未检查";
  }
};

const updateStateVariant = (state: UpdateState | undefined) => {
  switch (state) {
    case "available":
      return "info" as const;
    case "up-to-date":
      return "success" as const;
    case "staged":
    case "restart-required":
      return "warning" as const;
    case "error":
      return "destructive" as const;
    default:
      return "secondary" as const;
  }
};

const formatUpdateBytes = (bytes: number): string => {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 KB";
  if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  return `${Math.max(1, Math.round(bytes / 1024))} KB`;
};

const updateProgressLabel = (status: UpdateStatus | null): string => {
  switch (status?.state) {
    case "checking":
      return "正在读取 Release 清单…";
    case "downloading": {
      const progress = status.progress;
      if (progress?.total) {
        return `已下载 ${formatUpdateBytes(progress.received)} / ${formatUpdateBytes(progress.total)}`;
      }
      return "正在下载更新包…";
    }
    case "verifying":
      return "正在校验 SHA-256…";
    case "staging":
      return "正在准备安装文件…";
    case "installing":
      return "正在替换应用二进制…";
    case "restart-required":
      return "安装完成，正在请求重启…";
    default:
      return "";
  }
};

/** The channel options; built per render so `t()` follows a locale change
 * instead of evaluating once at module load (other panels build items in
 * render functions). */
const channelItems = (disabled: boolean): SegmentedProps["items"] => [
  { id: "stable", label: t("settings.update.channelStable"), disabled, testID: "settings-update-channel-stable" },
  { id: "alpha", label: t("settings.update.channelAlpha"), disabled, testID: "settings-update-channel-alpha" },
];

const channelName = (channel: "stable" | "alpha"): string =>
  channel === "alpha" ? t("settings.update.channelAlpha") : t("settings.update.channelStable");

export function UpdatePanel(props: {
  state: () => UpdateStateName;
  native: () => boolean;
  hostVersion: () => string | undefined;
  advancedOpen: () => boolean;
  onAdvancedChange: (open: boolean) => void;
  onCheck: () => void;
  onInstall: () => void;
  onSave: () => void;
}) {
  const canRead = () => props.state() !== "permission" && can("update.read");
  const canManage = () => can("update.manage");
  const status = () => updateStatus();
  const busy = () => updateBusy() || updateIsBusyState(status());
  const failure = () => updateError() ?? (status()?.state === "error" ? status()?.error ?? null : null);
  const installable = () => !!status()?.updateAvailable && !!status()?.canInstall;
  const showProgress = () => updateIsBusyState(status()) || status()?.state === "restart-required";
  const hintStyle = () => ({
    fontSize: typeScale.sm,
    lineHeight: Math.round(typeScale.sm * lineHeight.normal),
    color: color.mutedForeground,
  });
  return (
    <Card testID="settings-update">
      <CardHeader title={t("settings.update.title")} description={t("settings.update.description")} />
      <CardContent>
        <If when={props.state() === "permission"}>
          <Text style={hintStyle()}>{permissionHint("update.read")}</Text>
        </If>
        <If when={props.state() !== "permission"}>
          <View style={{ gap: space.xl }}>
            <If when={!status() && props.state() !== "error"}>
              <Skeleton lines={3} accessibilityLabel="正在读取更新状态" />
            </If>
            <If when={props.state() === "error" || !!failure()}>
              <ErrorBlock text={failure() ?? ""} onRetry={props.onCheck} />
            </If>
            <If when={!status()}>
              <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
                <Button
                  testID="settings-update-check"
                  variant="outline"
                  size="sm"
                  icon="refresh"
                  label={busy() ? t("settings.update.busy") : t("settings.update.check")}
                  accessibilityLabel={t("settings.update.checkA11y")}
                  disabled={!canRead() || busy()}
                  onPress={props.onCheck}
                />
              </View>
            </If>
            <If when={!!status()}>
              <View style={{ gap: space.lg }}>
                <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
                  <Text
                    testID="settings-update-version"
                    style={{
                      fontSize: typeScale.base,
                      fontWeight: weight.semibold,
                      color: color.foreground,
                      userSelect: "text",
                    }}
                  >
                    {updateVersionLine(status(), versionLabel(props.hostVersion(), bundleVersion(), injectedVersion()))}
                  </Text>
                  <Badge variant={updateStateVariant(status()?.state)} label={updateStateLabel(status()?.state)} />
                  <If when={status()?.prerelease === true}>
                    <Badge
                      testID="settings-update-prerelease"
                      variant="warning"
                      label={t("settings.update.prereleaseBadge")}
                    />
                  </If>
                  <View style={{ flex: 1 }} />
                  <Button
                    testID="settings-update-check"
                    variant={status()?.updateAvailable ? "default" : "outline"}
                    size="sm"
                    icon="refresh"
                    label={busy() ? t("settings.update.busy") : t("settings.update.check")}
                    accessibilityLabel={t("settings.update.checkA11y")}
                    disabled={!canRead() || busy()}
                    onPress={props.onCheck}
                  />
                </View>
                <If when={props.native()}>
                  <Text style={hintStyle()}>
                    当前运行在 NSH 原生宿主，更新由 nsh/updater 签名清单处理；镜像地址由 nsh.json 的 updater 配置决定。
                  </Text>
                </If>
                {/* The active channel is a first-screen fact: it sits in the card
                    body, never inside the advanced disclosure. A holder of
                    update.manage gets the Stable/Alpha segmented control, which
                    persists the channel and re-checks at once; a read-only
                    account sees the channel named but no switch. */}
                <View testID="settings-update-channel-row" style={{ gap: space.sm }}>
                  <View
                    style={{
                      flexDirection: "row",
                      alignItems: "center",
                      gap: space.md,
                      flexWrap: "wrap",
                    }}
                  >
                    <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>
                      {t("settings.update.channelLabel")}
                    </Text>
                    <View style={{ flex: 1 }} />
                    <If when={canManage()}>
                      <Segmented
                        testID="settings-update-channel"
                        accessibilityLabel={t("settings.update.channelA11y")}
                        value={updateChannelDraft()}
                        items={channelItems(busy())}
                        onChange={(value) => {
                          if (value !== "stable" && value !== "alpha") return;
                          if (value === updateChannelDraft()) return;
                          updateChannelDraft.set(value);
                          // One switch = PUT channel + immediate re-check through
                          // the existing save-settings machine port.
                          props.onSave();
                        }}
                      />
                    </If>
                  </View>
                  <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
                    {/* Optimistic UI: the badge and the selected segment read the
                        draft so a press shows the chosen lane at once; the save +
                        re-check then confirms it (setUpdateStatus syncs the draft
                        from the answered channel) and a failed save restores the
                        draft from the last status (`restoreChannelDraft`). */}
                    <Badge
                      testID="settings-update-channel-current"
                      variant={updateChannelDraft() === "alpha" ? "warning" : "secondary"}
                      label={t("settings.update.channelCurrent", { channel: channelName(updateChannelDraft()) })}
                    />
                  </View>
                  <Text style={hintStyle()}>{t("settings.update.channelHint")}</Text>
                  <If when={!canManage()}>
                    <Text testID="settings-update-channel-readonly" style={hintStyle()}>
                      {t("settings.update.channelReadOnly")}
                    </Text>
                  </If>
                </View>
                <If when={showProgress()}>
                  <View style={{ gap: space.xs }}>
                    <Progress testID="settings-update-progress" value={updateProgressPercent(status()) / 100} label="更新进度" />
                    <Text style={hintStyle()}>{updateProgressLabel(status())}</Text>
                  </View>
                </If>
                <If when={!!status()?.notes}>
                  <View style={{ gap: space.xs }}>
                    <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>更新说明</Text>
                    <Text
                      testID="settings-update-notes"
                      style={{
                        fontSize: typeScale.sm,
                        lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                        color: color.foreground,
                        userSelect: "text",
                      }}
                    >
                      {status()?.notes ?? ""}
                    </Text>
                  </View>
                </If>
                <If when={installable()}>
                  <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
                    <Button
                      testID="settings-update-install"
                      variant="default"
                      size="sm"
                      icon="download"
                      label={status()?.restartRequired ? "重新安装并重启" : "下载并安装"}
                      accessibilityLabel="下载并安装更新"
                      disabled={busy() || !canManage()}
                      onPress={props.onInstall}
                    />
                    <If when={!canManage()}>
                      <Text style={hintStyle()}>需要 update.manage 权限。</Text>
                    </If>
                  </View>
                </If>
                <If when={!!status()?.updateAvailable && !status()?.canInstall}>
                  <Text style={hintStyle()}>
                    这个版本没有当前平台的安装包，或该平台不支持自动安装；请到 Release 页面手动下载。
                  </Text>
                </If>
                <If when={!!status()?.restartRequired || !!status()?.installed}>
                  <Text testID="settings-update-restart" style={hintStyle()}>
                    新版本已写入磁盘，应用正在请求重启；如果窗口没有自动回来，请手动重新打开 Keel。
                  </Text>
                </If>
                <If when={!props.native() && canManage()}>
                  {/* sg-v2.11.0: nested in the settings-update CardContent —
                      bare, no second face. */}
                  <Collapsible
                    variant="bare"
                    open={props.advancedOpen()}
                    accessibilityLabel={t("settings.update.advancedA11y")}
                    title={t("settings.update.mirrorTitle")}
                    description={t("settings.update.mirrorDescription")}
                    icon="globe"
                    testID="settings-update-advanced"
                    onOpenChange={props.onAdvancedChange}
                  >
                    <View style={{ gap: space.md }}>
                      <Field
                        label="镜像地址"
                        hint="gh-proxy 前缀（如 https://gh-proxy.com）或 {url} 模板（如 https://proxy.example/?url={url}）。只接受 HTTPS，回环地址除外。"
                      >
                        <Input
                          testID="settings-update-mirror"
                          accessibilityLabel="更新镜像地址"
                          value={updateMirrorDraft()}
                          placeholder="https://gh-proxy.com"
                          size="field"
                          onChange={(value) => updateMirrorDraft.set(value)}
                        />
                      </Field>
                      <Field
                        label="清单地址（可选）"
                        hint="默认使用项目 Release 页；也可以填自建 manifest（Release 页、GitHub API JSON 或自定义 JSON）。"
                      >
                        <Input
                          testID="settings-update-manifest"
                          accessibilityLabel="更新清单地址"
                          value={updateManifestDraft()}
                          placeholder="https://github.com/jixoai/keel/releases/latest"
                          size="field"
                          onChange={(value) => updateManifestDraft.set(value)}
                        />
                      </Field>
                      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
                        <Button
                          testID="settings-update-save"
                          variant="outline"
                          size="sm"
                          label={updateBusy() ? "保存中…" : "保存并重新检查"}
                          accessibilityLabel="保存更新设置"
                          disabled={busy()}
                          onPress={props.onSave}
                        />
                        <Text style={hintStyle()}>留空表示直连；保存后立即生效。</Text>
                      </View>
                    </View>
                  </Collapsible>
                </If>
              </View>
            </If>
          </View>
        </If>
      </CardContent>
    </Card>
  );
}
