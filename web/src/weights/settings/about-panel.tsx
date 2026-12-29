// The 关于 card UI (issue #717), moved out of the settings screen and carrying
// the #713 visual cleanup: brand block + KV grid + honest empty states
// (build-missing shows the local-build fact instead of a fake badge; absent
// runtime/online/origin facts are omitted, never placeholder text). The
// SettingsAboutWeight owns the load and the Update child Weight.
import type { JSX } from "nsh";
import { Text, View } from "nsh";
import { t } from "nsh/i18n";
import {
  Alert,
  Badge,
  Card,
  CardContent,
  Skeleton,
  box,
  column,
  color,
  corners,
  radius,
  space,
  typeScale,
  weight,
} from "../../ui/kit";
import { KeelMark } from "../../ui/keel-brand";
import { bundleVersion, injectedNshVersion, injectedVersion, versionLabel } from "../../data/build-info";

export interface HostInfo {
  version?: string;
  /** The nsh toolchain that produced this bundle (`nsh --version`). */
  nshVersion?: string;
  online?: boolean;
  userAgent?: string;
  origin?: string;
}

function AboutRow(props: { name: string; value?: string; children?: JSX.Element; testID?: string }) {
  return (
    <View
      testID={props.testID}
      style={{
        flexDirection: "row",
        alignItems: "baseline",
        gap: space.md,
        flexGrow: 1,
        flexBasis: column.rail,
        minWidth: 0,
      }}
    >
      <Text style={{ width: column.fact, flexShrink: 0, fontSize: typeScale.sm, color: color.mutedForeground }}>
        {props.name}
      </Text>
      <View style={{ flex: 1, minWidth: 0 }}>
        {props.value !== undefined ? (
          <Text style={{ fontSize: typeScale.base, color: color.foreground, userSelect: "text" }}>
            {props.value}
          </Text>
        ) : (
          props.children
        )}
      </View>
    </View>
  );
}

function ErrorBlock(props: { text: string }) {
  return (
    <Alert
      variant="destructive"
      title={t("settings.common.loadFailed")}
      accessibilityLabel={t("settings.common.loadFailed")}
    >
      <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{props.text}</Text>
    </Alert>
  );
}

export function AboutPanel(props: { info: () => HostInfo | null; error: () => string | null }) {
  const buildFact = (): string | null => {
    const nsh = props.info()?.nshVersion || injectedNshVersion();
    return nsh ? `NSH ${nsh}` : null;
  };
  const runtimeFact = (): string | null => props.info()?.userAgent?.trim() || null;
  const onlineFact = (): string | null => {
    const online = props.info()?.online;
    return online === undefined ? null : online ? t("settings.about.state.online") : t("settings.about.state.offline");
  };
  const originFact = (): string | null => props.info()?.origin?.trim() || null;
  return (
    <View testID="weight-settings-about-card" style={{ flexDirection: "column", gap: space.xl }}>
      <Card testID="settings-about">
        <CardContent style={{ paddingTop: space.lg, gap: space.xl }}>
          <View testID="settings-about-brand" style={{ flexDirection: "row", alignItems: "center", gap: space.lg }}>
            <View
              style={{
                width: box.brand,
                height: box.brand,
                borderRadius: radius.lg,
                ...corners(),
                alignItems: "center",
                justifyContent: "center",
                backgroundColor: color.brandTint,
                flexShrink: 0,
              }}
            >
              <KeelMark size={box.avatar} />
            </View>
            <View style={{ flex: 1, minWidth: 0, gap: space.xxs }}>
              <Text style={{ fontSize: typeScale.section, fontWeight: weight.bold, color: color.foreground }}>
                {t("settings.about.productName")}
              </Text>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                {t("settings.about.tagline")}
              </Text>
            </View>
            <Text
              testID="settings-about-version"
              style={{
                fontSize: typeScale.xl,
                fontWeight: weight.semibold,
                color: color.foreground,
                userSelect: "text",
                flexShrink: 0,
              }}
            >
              {versionLabel(props.info()?.version, bundleVersion(), injectedVersion())}
            </Text>
          </View>
          <If when={props.info() === null && !props.error()}>
            <Skeleton lines={3} accessibilityLabel="正在读取运行信息" />
          </If>
          <If when={!!props.error()}>
            <ErrorBlock text={`运行信息读取失败：${props.error() ?? ""}`} />
          </If>
          <If when={props.info() !== null}>
            <View
              testID="settings-about-facts"
              style={{ flexDirection: "row", flexWrap: "wrap", columnGap: space.xl, rowGap: space.lg }}
            >
              <AboutRow
                name={t("settings.about.version")}
                value={versionLabel(props.info()?.version, bundleVersion(), injectedVersion())}
              />
              <If when={buildFact() !== null}>
                <AboutRow name={t("settings.about.build")}>
                  <Badge
                    testID="settings-about-build"
                    variant="secondary"
                    style={{ alignSelf: "flex-start" }}
                    label={buildFact() ?? ""}
                  />
                </AboutRow>
              </If>
              <If when={buildFact() === null}>
                <AboutRow name={t("settings.about.build")} value={t("settings.about.localBuild")} />
              </If>
              <If when={onlineFact() !== null}>
                <AboutRow name={t("settings.about.online")} value={onlineFact() ?? ""} />
              </If>
              <If when={runtimeFact() !== null}>
                <AboutRow
                  name={t("settings.about.runtime")}
                  value={runtimeFact() ?? ""}
                  testID="settings-about-runtime"
                />
              </If>
              <If when={originFact() !== null}>
                <AboutRow name={t("settings.about.origin")} value={originFact() ?? ""} />
              </If>
            </View>
          </If>
        </CardContent>
      </Card>
    </View>
  );
}
