// The 密钥 section UI, composed from kit atoms (issue #717). Moved out of the
// settings screen into the settings domain so the SettingsSecretsWeight owns
// the form, the row previews and the delete question; every action is a
// machine event dispatched through the Weight's port and the state comes from
// the machine (no local signal here).
import type { JSX } from "nsh";
import { Text, View } from "nsh";
import { t } from "nsh/i18n";
import {
  Alert,
  AlertDialog,
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  Empty,
  Field,
  FieldGroup,
  Input,
  Label,
  Separator,
  Skeleton,
  color,
  corners,
  font,
  iconSize,
  lineHeight,
  radius,
  space,
  typeScale,
  weight,
  touchStyle as kitTouchStyle,
  touchTargetStyle,
  typeScale as kitTypeScale,
} from "../../ui/kit";
import { windowSize } from "nsh";
import { Icon } from "../../ui/icons";
import { store } from "../../data/store";
import { secretPreviewLabel } from "../../data/model-catalog";
import { formatTime } from "../../data/wire";
import type { SecretMeta } from "../../data/contract";
import type { SecretsState } from "./secrets.machine";

const mobile = (): boolean => windowSize().width <= 767;
const touchSquare = () => (mobile() ? touchTargetStyle(true) : null);
const touchStyle = () => kitTouchStyle(mobile());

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

function SecretRow(props: { secret: () => SecretMeta; onDelete: (name: string) => void; busy: () => boolean }) {
  return (
    <View
      style={{
        flexDirection: "column",
        gap: space.sm,
        padding: space.md,
        borderRadius: radius.md,
        ...corners(),
        borderWidth: 1,
        borderColor: color.border,
      }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap", minWidth: 0 }}>
        <Icon name="key" size={iconSize.sm} tint={color.mutedForeground} />
        <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>
          {props.secret().name}
        </Text>
        <Badge
          testID={`secret-preview-${props.secret().name}`}
          variant="secondary"
          label={secretPreviewLabel(props.secret().preview)}
        />
        <View style={{ flex: 1 }} />
        <Button
          variant="ghost"
          size="sm"
          icon="trash"
          label={mobile() ? undefined : t("settings.secrets.delete")}
          accessibilityLabel={t("settings.secrets.deleteA11y", { name: props.secret().name })}
          disabled={props.busy()}
          onPress={() => props.onDelete(props.secret().name)}
          style={[{ flexShrink: 0 }, mobile() ? touchSquare() : null]}
        />
      </View>
      <View style={{ flexDirection: mobile() ? "column" : "row", alignItems: mobile() ? "flex-start" : "baseline", gap: space.xs, flexWrap: "wrap", minWidth: 0 }}>
        <Text style={{ fontFamily: font.mono, fontSize: typeScale.xs, color: color.mutedForeground }}>
          secret:{props.secret().name}
        </Text>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          {t("settings.secrets.rowTimes", { created: formatTime(props.secret().createdAt), updated: formatTime(props.secret().updatedAt) })}
        </Text>
      </View>
    </View>
  );
}

function SecretRowsSkeleton() {
  return (
    <View
      testID="settings-secrets-loading"
      accessibilityLabel={t("settings.secrets.loading")}
      style={{ flexDirection: "column", gap: space.sm }}
    >
      <Each of={[0, 1, 2]} key={(index) => index}>
        {(index) => (
          <View
            testID={`settings-secrets-skeleton-${index()}`}
            style={{
              flexDirection: "column",
              gap: space.sm,
              padding: space.md,
              borderRadius: radius.md,
              ...corners(),
              borderWidth: 1,
              borderColor: color.border,
            }}
          >
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
              <Skeleton width={16} height={16} accessibilityLabel={t("settings.secrets.loading")} />
              <Skeleton width="36%" height={14} accessibilityLabel={t("settings.secrets.loading")} />
              <Skeleton width={96} height={18} radius={radius.pill} accessibilityLabel={t("settings.secrets.loading")} />
            </View>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
              <Skeleton width="54%" height={10} accessibilityLabel={t("settings.secrets.loading")} />
              <View style={{ flex: 1 }} />
              <Skeleton width={64} height={12} accessibilityLabel={t("settings.secrets.loading")} />
            </View>
          </View>
        )}
      </Each>
    </View>
  );
}

/** The section's visual body; the Weight supplies the machine state, the
 * controller-owned input getters and the event handlers. Every reactive read
 * is a getter the JSX calls. */
export function SecretsPanel(props: {
  state: () => SecretsState;
  available: () => boolean;
  loading: () => boolean;
  error: () => string | null;
  busy: () => boolean;
  actionError: () => string | null;
  name: () => string;
  value: () => string;
  confirming: () => string | null;
  onNameChange: (value: string) => void;
  onValueChange: (value: string) => void;
  onSubmit: () => void;
  onRetry: () => void;
  onDeleteRequest: (name: string) => void;
  onDeleteConfirm: () => void;
  onDeleteCancel: () => void;
}) {
  const reasonText = () => {
    const raw = store.secretsReason();
    if (!raw || /KEEL_SECRET_KEY/.test(raw)) return t("settings.secrets.unavailable.reason");
    return raw;
  };
  const isOverwrite = () =>
    store.secrets().some((item) => item.name === props.name().trim() && !!props.name().trim());
  const state = () => props.state();
  return (
    <View style={{ gap: space["3xl"] }}>
      <Card testID="settings-secrets">
        <CardHeader title={t("settings.secrets.title")} description={t("settings.secrets.description")} />
        <CardContent>
          <If when={state() === "unavailable"}>
            <Notice tone="warning" title={t("settings.secrets.unavailable.title")}>
              <Text
                style={{
                  fontSize: typeScale.sm,
                  lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                  color: color.foreground,
                }}
              >
                {reasonText()}
              </Text>
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
                {t("settings.secrets.unavailable.note")}
              </Text>
            </Notice>
          </If>
          <If when={state() === "loading"}>
            <SecretRowsSkeleton />
          </If>
          <If when={state() === "error"}>
            <ErrorBlock text={props.error() ?? ""} onRetry={props.onRetry} />
          </If>
          <If when={state() === "empty"}>
            <Empty accessibilityLabel={t("settings.secrets.empty.title")} icon="key" title={t("settings.secrets.empty.title")} description={t("settings.secrets.empty.body")} />
          </If>
          <If when={state() === "listing" || state() === "editing" || state() === "saving" || state() === "save-error" || state() === "delete-confirm"}>
            <Each of={store.secrets()} key={(secret) => secret.name}>
              {(secret) => <SecretRow secret={secret} onDelete={props.onDeleteRequest} busy={props.busy} />}
            </Each>
          </If>
          <Separator />
          <View style={{ gap: space.md }}>
            <Label label={state() === "unavailable" ? t("settings.secrets.form.writeUnavailable") : t("settings.secrets.form.write")} />
            <FieldGroup>
              <Field label={t("settings.secrets.form.name")} hint={t("settings.secrets.form.nameHint")}>
                <Input
                  testID="secret-name"
                  accessibilityLabel={t("settings.secrets.form.nameA11y")}
                  value={props.name()}
                  onChange={props.onNameChange}
                  placeholder={t("settings.secrets.form.namePlaceholder")}
                  maxLength={128}
                  disabled={state() === "unavailable"}
                  size="field"
                />
              </Field>
              <Field label={t("settings.secrets.form.value")} hint={t("settings.secrets.form.valueHint")}>
                <Input
                  testID="secret-value"
                  accessibilityLabel={t("settings.secrets.form.valueA11y")}
                  value={props.value()}
                  onChange={props.onValueChange}
                  placeholder={t("settings.secrets.form.valuePlaceholder")}
                  masked
                  maxLength={4096}
                  disabled={state() === "unavailable"}
                  size="field"
                />
              </Field>
            </FieldGroup>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
              <Button
                testID="settings-secret-save"
                icon="check"
                label={isOverwrite() ? t("settings.secrets.form.overwrite") : t("settings.secrets.form.save")}
                accessibilityLabel={t("settings.secrets.form.save")}
                loading={state() === "saving"}
                disabled={state() === "unavailable" || state() === "saving" || !props.name().trim() || !props.value()}
                onPress={props.onSubmit}
              />
              <If when={state() === "save-error"}>
                <Text style={{ fontSize: typeScale.sm, color: color.danger }}>
                  {props.actionError() ?? ""}
                </Text>
              </If>
            </View>
          </View>
        </CardContent>
      </Card>
      <AlertDialog
        testID="settings-secret-delete"
        open={props.confirming() !== null}
        title={t("settings.secrets.delete.title", { name: props.confirming() ?? "" })}
        description={t("settings.secrets.delete.body")}
        confirmLabel={t("settings.secrets.delete.confirm", { name: props.confirming() ?? "" })}
        cancelLabel={t("settings.secrets.delete.cancel", { name: props.confirming() ?? "" })}
        destructive
        onConfirm={props.onDeleteConfirm}
        onCancel={props.onDeleteCancel}
      />
    </View>
  );
}
